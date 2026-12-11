package downloader

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/biskyt/voddownloader/internal/provider"
	"github.com/biskyt/voddownloader/internal/store"
)

func TestRemoveEmptyDirs(t *testing.T) {
	root := t.TempDir()
	tv := filepath.Join(root, "tvshows")
	season1 := filepath.Join(tv, "Show", "Season 01")
	season2 := filepath.Join(tv, "Show", "Season 02")
	for _, d := range []string{season1, season2} {
		if err := os.MkdirAll(d, 0o777); err != nil {
			t.Fatal(err)
		}
	}
	// A file that was there before must stay, with its folders.
	if err := os.WriteFile(filepath.Join(season1, "S01E01.mkv"), []byte("x"), 0o666); err != nil {
		t.Fatal(err)
	}
	removeEmptyDirs(season2, []string{tv})
	if _, err := os.Stat(season2); !os.IsNotExist(err) {
		t.Error("empty season folder was not removed")
	}
	if _, err := os.Stat(filepath.Join(season1, "S01E01.mkv")); err != nil {
		t.Error("pre-existing file was removed")
	}
	removeEmptyDirs(season1, []string{tv})
	if _, err := os.Stat(season1); err != nil {
		t.Error("a folder with a file was removed")
	}

	// The library root stays, also when it is empty.
	empty := filepath.Join(tv, "Other", "Season 01")
	os.MkdirAll(empty, 0o777)
	removeEmptyDirs(empty, []string{tv})
	if _, err := os.Stat(filepath.Join(tv, "Other")); !os.IsNotExist(err) {
		t.Error("empty series folder was not removed")
	}
	if _, err := os.Stat(tv); err != nil {
		t.Error("library root was removed")
	}

	// A folder outside the library roots is never removed.
	outside := filepath.Join(root, "elsewhere", "x")
	os.MkdirAll(outside, 0o777)
	removeEmptyDirs(outside, []string{tv})
	if _, err := os.Stat(outside); err != nil {
		t.Error("folder outside the library was removed")
	}
}

func TestSubtitleBeforeVideoAndCancelCleanup(t *testing.T) {
	dir := t.TempDir()
	movies := filepath.Join(dir, "movies")
	dest := filepath.Join(movies, "A (2000)", "A (2000).mkv")
	var videoSeenEarly atomic.Bool
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sub.srt":
			if _, err := os.Stat(dest); err == nil {
				videoSeenEarly.Store(true)
			}
			w.Write([]byte("1\n"))
		case "/slow.mkv":
			w.Header().Set("Content-Length", "1000000")
			w.Write(make([]byte, 1000))
			w.(http.Flusher).Flush()
			<-release
		default:
			http.ServeContent(w, r, "v.mkv", time.Time{}, bytes.NewReader(make([]byte, 5000)))
		}
	}))
	defer srv.Close()
	defer close(release)

	st, err := store.Open(filepath.Join(dir, "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	st.SetSetting(store.SettingMovieDir, movies)
	st.SetSetting(store.SettingTVDir, filepath.Join(dir, "tv"))
	p := &store.Provider{Name: "m", Type: "m3u", URL: "x", MaxConnections: 2}
	st.SaveProvider(p)
	m := New(st)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go m.Run(ctx)

	subs := []provider.Subtitle{{URL: srv.URL + "/sub.srt", Lang: "en", Forced: true, Ext: "srt"}}
	m.Add([]Request{{ProviderID: p.ID, Kind: "movie", URL: srv.URL + "/a.mkv", DestPath: dest, Subtitles: subs}})
	waitFor(t, 5*time.Second, func() bool { _, err := os.Stat(dest); return err == nil })
	if videoSeenEarly.Load() {
		t.Error("the video was renamed before the subtitle download")
	}

	// Cancel a running download: the part file and the empty folders go.
	slow := filepath.Join(movies, "B (2001)", "B (2001).mkv")
	m.Add([]Request{{ProviderID: p.ID, Kind: "movie", URL: srv.URL + "/slow.mkv", DestPath: slow}})
	waitFor(t, 5*time.Second, func() bool { _, err := os.Stat(slow + partExt); return err == nil })
	var id int64
	st.DB.QueryRow(`SELECT id FROM downloads WHERE dest_path=?`, slow).Scan(&id)
	if err := m.Action(id, "cancel"); err != nil {
		t.Fatal(err)
	}
	waitFor(t, 5*time.Second, func() bool {
		_, err := os.Stat(filepath.Dir(slow))
		return os.IsNotExist(err)
	})
	if _, err := os.Stat(dest); err != nil {
		t.Error("the other movie was removed")
	}
	if _, err := os.Stat(movies); err != nil {
		t.Error("the movie root was removed")
	}
}
