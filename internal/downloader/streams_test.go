package downloader

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/biskyt/voddownloader/internal/store"
)

func TestStreamPreemptsDownload(t *testing.T) {
	streamGrace = 200 * time.Millisecond
	defer func() { streamGrace = 60 * time.Second }()

	// A slow server: the download stays active until the test ends.
	block := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "1000000")
		w.Write(make([]byte, 1000))
		w.(http.Flusher).Flush()
		select {
		case <-block:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(block)

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &store.Provider{Name: "m", Type: "m3u", URL: "x", MaxConnections: 1}
	st.SaveProvider(p)
	m := New(st)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	m.Add([]Request{{ProviderID: p.ID, Kind: "movie", Title: "Big", URL: srv.URL + "/a.mkv", DestPath: filepath.Join(dir, "m", "A.mkv")}})
	waitFor(t, 5*time.Second, func() bool { return m.ActiveCount() == 1 })

	// No free connection: without preempt, the stream is refused.
	_, busy, err := m.AcquireStream("1/movie/x", p, false)
	if !errors.Is(err, ErrBusy) || len(busy) != 1 || busy[0].Title != "Big" {
		t.Fatalf("err=%v busy=%+v", err, busy)
	}
	// With preempt, the download stops and goes back to the queue.
	release, _, err := m.AcquireStream("1/movie/x", p, true)
	if err != nil {
		t.Fatal(err)
	}
	if m.ActiveCount() != 0 {
		t.Fatal("the download still runs")
	}
	var status string
	st.DB.QueryRow(`SELECT status FROM downloads`).Scan(&status)
	if status != StatusQueued {
		t.Fatalf("status = %s, want queued", status)
	}
	// A second request for the same stream shares the slot.
	release2, _, err := m.AcquireStream("1/movie/x", p, false)
	if err != nil {
		t.Fatalf("second request for the same stream: %v", err)
	}
	// While the stream holds the slot, the download does not start again.
	m.Wake()
	time.Sleep(300 * time.Millisecond)
	if m.ActiveCount() != 0 {
		t.Fatal("the download started while the stream ran")
	}
	release()
	release2()
	// After the grace time, the download continues.
	waitFor(t, 5*time.Second, func() bool { return m.ActiveCount() == 1 && m.StreamCount() == 0 })
}
