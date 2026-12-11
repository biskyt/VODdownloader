package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const playlist = `#EXTM3U
#EXTINF:-1 tvg-id="x" tvg-name="News" group-title="News",Live News
https://example.com/live/stream.m3u8
#EXTINF:833 tvg-type="movie" tvg-logo="https://example.com/a.jpg" year="1906" group-title="Docs",Trip Down Market Street, A (1906)
https://archive.org/download/a/a.mp4
#EXTINF:-1 group-title="Shows",My Show S01E02 Second
http://host/series/u/p/123.mkv
#EXTINF:-1 group-title="Shows",My Show S01 E01
http://host/series/u/p/122.mkv
`

func TestParseM3U(t *testing.T) {
	c, err := ParseM3U(strings.NewReader(playlist))
	if err != nil {
		t.Fatal(err)
	}
	var movies, series int
	for _, it := range c.Items {
		if it.Kind == "movie" {
			movies++
			if it.Name != "Trip Down Market Street, A (1906)" || it.Year != 1906 || it.CategoryID != "Docs" {
				t.Errorf("movie = %+v", it)
			}
		} else {
			series++
			if it.Name != "My Show" {
				t.Errorf("series name = %q", it.Name)
			}
		}
	}
	if movies != 1 || series != 1 || len(c.Episodes) != 2 {
		t.Fatalf("movies=%d series=%d episodes=%d", movies, series, len(c.Episodes))
	}
}

func TestEpisodeTitle(t *testing.T) {
	if got := EpisodeTitle("EN - Show - S01E02 - The Name", 2); got != "The Name" {
		t.Errorf("got %q", got)
	}
	if got := EpisodeTitle("Show S01E02", 2); got != "Episode 2" {
		t.Errorf("got %q", got)
	}
}

func TestXtream(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("username") != "u" || q.Get("password") != "p@ss" {
			w.Write([]byte(`{"user_info":{"auth":0}}`))
			return
		}
		switch q.Get("action") {
		case "get_vod_streams":
			// Mixed value types, as real panels send.
			w.Write([]byte(`[{"stream_id":1,"name":"EN - A (2001)","category_id":"5","container_extension":"mkv","added":"1700000000"},
				{"stream_id":"2","name":"B","category_id":null,"category_ids":[7],"rating":8.5}]`))
		case "get_series_info":
			w.Write([]byte(`{"seasons":[],"info":{"name":"S","backdrop_path":["http://x/b.jpg"]},
				"episodes":{"2":[{"id":"20","episode_num":"1","title":"S - S02E01 - Two","container_extension":"mp4","season":2,
				"info":{"subtitles":[{"url":"http://x/s.forced.srt","language":"English"}]}}],
				"1":[{"id":"11","episode_num":2,"title":"","container_extension":"mkv","season":"1","info":[]},
				{"id":"10","episode_num":1,"title":"One","container_extension":"mkv","season":1}]}}`))
		}
	}))
	defer srv.Close()
	x, err := NewXtream(srv.URL+"/player_api.php", "u", "p@ss", "")
	if err != nil {
		t.Fatal(err)
	}
	var items []Item
	if err := x.Items(context.Background(), "movie", func(it Item) error { items = append(items, it); return nil }); err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].RemoteID != "1" || items[1].CategoryID != "7" || items[1].Rating != "8.5" {
		t.Fatalf("items = %+v", items)
	}
	si, err := x.SeriesInfo(context.Background(), "9")
	if err != nil {
		t.Fatal(err)
	}
	if len(si.Seasons) != 2 || si.Seasons[0].Number != 1 || si.Seasons[0].Episodes[0].ID != "10" {
		t.Fatalf("seasons = %+v", si.Seasons)
	}
	ep := si.Seasons[1].Episodes[0]
	if ep.Title != "Two" || len(ep.Subtitles) != 1 || !ep.Subtitles[0].Forced || ep.Subtitles[0].Lang != "en" {
		t.Fatalf("episode = %+v", ep)
	}
	if !strings.HasSuffix(ep.URL, "/series/u/p@ss/20.mp4") {
		t.Errorf("url = %s", ep.URL)
	}
	if _, err := (&Xtream{Base: srv.URL, Username: "u", Password: "bad", HTTP: http.DefaultClient}).Account(context.Background()); err == nil {
		t.Error("want an authentication error")
	}
}
