package downloader

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/biskyt/voddownloader/internal/provider"
	"github.com/biskyt/voddownloader/internal/store"
)

func TestQueueOrderAndRetry(t *testing.T) {
	data := bytes.Repeat([]byte("x"), 100000)
	var fails atomic.Int32
	var mu sync.Mutex
	var order []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/flaky.mkv" && fails.Add(1) == 1 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		if r.URL.Path == "/sub.srt" {
			w.Write([]byte("1\n"))
			return
		}
		mu.Lock()
		order = append(order, r.URL.Path)
		mu.Unlock()
		http.ServeContent(w, r, "v.mkv", time.Time{}, bytes.NewReader(data))
	}))
	defer srv.Close()

	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	p := &store.Provider{Name: "m", Type: "m3u", URL: "x", MaxConnections: 1}
	if err := st.SaveProvider(p); err != nil {
		t.Fatal(err)
	}
	st.SetSetting(store.SettingRetryMinutes, "1")

	m := New(st)
	tv := filepath.Join(dir, "tv", "Show", "Season 01")
	reqs := []Request{
		{ProviderID: p.ID, Kind: "episode", Season: 1, Episode: 2, URL: srv.URL + "/e2.mkv", DestPath: filepath.Join(tv, "S01E02.mkv")},
		{ProviderID: p.ID, Kind: "episode", Season: 1, Episode: 1, URL: srv.URL + "/e1.mkv", DestPath: filepath.Join(tv, "S01E01.mkv"),
			Subtitles: []provider.Subtitle{{URL: srv.URL + "/sub.srt", Lang: "en", Forced: true, Ext: "srt"}, {URL: srv.URL + "/sub.srt", Lang: "de", Ext: "srt"}}},
	}
	if res, err := m.Add(reqs); err != nil || res.Added != 2 {
		t.Fatalf("add: %+v %v", res, err)
	}
	if res, _ := m.Add(reqs[:1]); res.Skipped != 1 {
		t.Fatalf("want duplicate skipped, got %+v", res)
	}
	flaky := Request{ProviderID: p.ID, Kind: "movie", URL: srv.URL + "/flaky.mkv", DestPath: filepath.Join(dir, "movies", "F (2000)", "F (2000).mkv")}
	if _, err := m.Add([]Request{flaky}); err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)
	waitFor(t, 10*time.Second, func() bool {
		var n int
		st.DB.QueryRow(`SELECT count(*) FROM downloads WHERE status='done'`).Scan(&n)
		return n == 2
	})
	mu.Lock()
	got := append([]string(nil), order...)
	mu.Unlock()
	if len(got) < 2 || got[0] != "/e1.mkv" || got[1] != "/e2.mkv" {
		t.Fatalf("download order = %v, want episode 1 first", got)
	}
	fi, err := os.Stat(filepath.Join(tv, "S01E01.mkv"))
	if err != nil || fi.Size() != int64(len(data)) {
		t.Fatalf("stat: %v", err)
	}
	if fi.Mode().Perm() != 0o777 {
		t.Errorf("file mode = %v, want 0777", fi.Mode().Perm())
	}
	if di, _ := os.Stat(tv); di.Mode().Perm() != 0o777 {
		t.Errorf("folder mode = %v, want 0777", di.Mode().Perm())
	}
	if _, err := os.Stat(filepath.Join(tv, "S01E01.en.forced.srt")); err != nil {
		t.Errorf("forced subtitle missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(tv, "S01E01.de.srt")); err == nil {
		t.Error("a subtitle that is not forced was downloaded")
	}

	// The flaky movie failed once and waits for a retry.
	var status, msg string
	var attempts int
	waitFor(t, 10*time.Second, func() bool {
		st.DB.QueryRow(`SELECT status, error, attempts FROM downloads WHERE kind='movie'`).Scan(&status, &msg, &attempts)
		return attempts > 0
	})
	if status != "queued" || attempts != 1 || msg == "" {
		t.Fatalf("flaky movie: status=%s attempts=%d err=%q", status, attempts, msg)
	}
	// Remove the wait, so the retry runs now.
	m.mu.Lock()
	m.notBefore = map[int64]int64{}
	m.mu.Unlock()
	m.Wake()
	waitFor(t, 10*time.Second, func() bool {
		var n int
		st.DB.QueryRow(`SELECT count(*) FROM downloads WHERE status='done'`).Scan(&n)
		return n == 3
	})
}

func TestRetryDelay(t *testing.T) {
	for attempts, want := range map[int]int64{1: 120, 2: 240, 3: 480, 10: 3600} {
		if got := retryDelay(2, attempts); got != want {
			t.Errorf("retryDelay(2, %d) = %d, want %d", attempts, got, want)
		}
	}
}

func waitFor(t *testing.T, d time.Duration, fn func() bool) {
	t.Helper()
	end := time.Now().Add(d)
	for time.Now().Before(end) {
		if fn() {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatal("timeout")
}
