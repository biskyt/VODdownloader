// Command mockxtream is a fake Xtream Codes server for development and
// tests. It serves a generated catalogue and small fake video files.
//
//	go run ./cmd/mockxtream -listen :8090
//
// Use the URL http://localhost:8090 with user name "demo" and password "demo".
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"
)

var words = []string{"Shadow", "River", "Last", "Night", "Empire", "Silent", "Star", "Hunter", "Garden",
	"Winter", "Code", "Ocean", "Iron", "Secret", "Lost", "City", "Dream", "Fire", "Glass", "Echo"}

type movie struct {
	ID       int
	Name     string
	Cat      string
	Year     int
	Ext      string
	Subtitle bool
}

type series struct {
	ID      int
	Name    string
	Cat     string
	Year    int
	Seasons int
	Eps     int
}

func main() {
	addr := flag.String("listen", ":8090", "listen address")
	nMovies := flag.Int("movies", 3000, "number of movies")
	nSeries := flag.Int("series", 800, "number of series")
	size := flag.Int("size", 4<<20, "size of each fake video file in bytes")
	rate := flag.Int("rate", 2<<20, "bytes per second for each download, 0 for no limit")
	flag.Parse()

	r := rand.New(rand.NewSource(1))
	name := func() string {
		n := 1 + r.Intn(3)
		var parts []string
		for i := 0; i < n; i++ {
			parts = append(parts, words[r.Intn(len(words))])
		}
		return "The " + strings.Join(parts, " ")
	}
	vodCats := [][2]string{{"1", "EN | Action"}, {"2", "EN | Comedy"}, {"3", "DE | Action"}, {"4", "DE | Drama"}, {"5", "4K Movies"}}
	serCats := [][2]string{{"11", "EN | Drama Series"}, {"12", "EN | Kids"}, {"13", "DE | Serien"}}
	prefix := map[string]string{"1": "EN - ", "2": "EN - ", "3": "DE - ", "4": "DE - ", "5": "4K - ",
		"11": "EN - ", "12": "EN - ", "13": "DE - "}

	var movies []movie
	for i := 1; i <= *nMovies; i++ {
		c := vodCats[r.Intn(len(vodCats))][0]
		y := 1970 + r.Intn(56)
		movies = append(movies, movie{ID: 1000 + i, Name: fmt.Sprintf("%s%s (%d)", prefix[c], name(), y),
			Cat: c, Year: y, Ext: []string{"mkv", "mp4"}[r.Intn(2)], Subtitle: r.Intn(4) == 0})
	}
	// Two copies of one title in different languages, as real providers have.
	movies = append(movies, movie{ID: 99001, Name: "EN - Inception (2010)", Cat: "1", Year: 2010, Ext: "mkv", Subtitle: true},
		movie{ID: 99002, Name: "DE - Inception (2010)", Cat: "3", Year: 2010, Ext: "mkv"})
	var shows []series
	for i := 1; i <= *nSeries; i++ {
		c := serCats[r.Intn(len(serCats))][0]
		shows = append(shows, series{ID: 5000 + i, Name: prefix[c] + name(), Cat: c, Year: 1990 + r.Intn(36),
			Seasons: 1 + r.Intn(5), Eps: 4 + r.Intn(9)})
	}
	shows = append(shows, series{ID: 98001, Name: "EN - Breaking Point", Cat: "11", Year: 2008, Seasons: 3, Eps: 6},
		series{ID: 98002, Name: "DE - Breaking Point", Cat: "13", Year: 2008, Seasons: 2, Eps: 6})

	byID := map[int]series{}
	for _, s := range shows {
		byID[s.ID] = s
	}
	host := ""
	video := bytes.Repeat([]byte{0x47}, *size)
	srt := []byte("1\n00:00:01,000 --> 00:00:03,000\nForced subtitle line\n")

	http.HandleFunc("/player_api.php", func(w http.ResponseWriter, req *http.Request) {
		q := req.URL.Query()
		if q.Get("username") != "demo" || q.Get("password") != "demo" {
			json.NewEncoder(w).Encode(map[string]any{"user_info": map[string]any{"auth": 0}})
			return
		}
		host = "http://" + req.Host
		var out any
		switch q.Get("action") {
		case "":
			out = map[string]any{"user_info": map[string]any{"auth": 1, "status": "Active",
				"exp_date": strconv.FormatInt(time.Now().AddDate(1, 0, 0).Unix(), 10), "max_connections": "2", "active_cons": "0"}}
		case "get_vod_categories":
			l := []map[string]any{}
			for _, c := range vodCats {
				l = append(l, map[string]any{"category_id": c[0], "category_name": c[1], "parent_id": 0})
			}
			out = l
		case "get_series_categories":
			l := []map[string]any{}
			for _, c := range serCats {
				l = append(l, map[string]any{"category_id": c[0], "category_name": c[1], "parent_id": 0})
			}
			out = l
		case "get_vod_streams":
			l := []map[string]any{}
			for i, m := range movies {
				l = append(l, map[string]any{"num": i + 1, "name": m.Name, "stream_type": "movie", "stream_id": m.ID,
					"stream_icon": fmt.Sprintf("https://picsum.photos/seed/m%d/300/450", m.ID), "rating": "7.1",
					"added": strconv.Itoa(1700000000 + i*1000), "category_id": m.Cat, "container_extension": m.Ext})
			}
			out = l
		case "get_series":
			l := []map[string]any{}
			for i, s := range shows {
				l = append(l, map[string]any{"num": i + 1, "name": s.Name, "series_id": s.ID,
					"cover": fmt.Sprintf("https://picsum.photos/seed/s%d/300/450", s.ID), "plot": "A generated test series.",
					"releaseDate": fmt.Sprintf("%d-01-01", s.Year), "rating": "8", "category_id": s.Cat,
					"last_modified": strconv.Itoa(1700000000 + i*1000)})
			}
			out = l
		case "get_vod_info":
			id, _ := strconv.Atoi(q.Get("vod_id"))
			for _, m := range movies {
				if m.ID == id {
					info := map[string]any{"name": m.Name, "plot": "A generated test movie about " + strings.ToLower(m.Name) + ".",
						"movie_image":   fmt.Sprintf("https://picsum.photos/seed/m%d/300/450", m.ID),
						"backdrop_path": []string{fmt.Sprintf("https://picsum.photos/seed/b%d/1280/720", m.ID)},
						"genre":         "Action, Drama", "cast": "Actor One, Actor Two", "director": "A. Director",
						"releasedate": fmt.Sprintf("%d-05-01", m.Year), "duration": "01:52:00", "rating": "7.1"}
					if m.Subtitle {
						info["subtitles"] = []map[string]any{
							{"url": fmt.Sprintf("%s/subs/%d.en.forced.srt", host, m.ID), "language": "English", "forced": true},
							{"url": fmt.Sprintf("%s/subs/%d.de.srt", host, m.ID), "language": "German"},
						}
					}
					out = map[string]any{"info": info, "movie_data": map[string]any{"stream_id": m.ID, "name": m.Name,
						"category_id": m.Cat, "container_extension": m.Ext}}
				}
			}
			if out == nil {
				out = map[string]any{"info": []any{}, "movie_data": []any{}}
			}
		case "get_series_info":
			id, _ := strconv.Atoi(q.Get("series_id"))
			s, ok := byID[id]
			if !ok {
				out = map[string]any{"seasons": []any{}, "info": []any{}, "episodes": []any{}}
				break
			}
			seasons := []map[string]any{}
			eps := map[string][]map[string]any{}
			for sn := 1; sn <= s.Seasons; sn++ {
				seasons = append(seasons, map[string]any{"season_number": sn, "name": fmt.Sprintf("Season %d", sn),
					"episode_count": s.Eps, "air_date": fmt.Sprintf("%d-09-01", s.Year+sn-1)})
				for e := 1; e <= s.Eps; e++ {
					eid := s.ID*1000 + sn*100 + e
					ep := map[string]any{"id": strconv.Itoa(eid), "episode_num": e, "title": fmt.Sprintf("%s - S%02dE%02d - Chapter %d", s.Name, sn, e, e),
						"container_extension": "mkv", "season": sn,
						"info": map[string]any{"plot": "Episode plot text.", "duration": "00:45:00",
							"movie_image": fmt.Sprintf("https://picsum.photos/seed/e%d/400/225", eid)}}
					if e == 1 {
						ep["info"].(map[string]any)["subtitles"] = []map[string]any{
							{"url": fmt.Sprintf("%s/subs/%d.forced.srt", host, eid), "label": "English (Forced)"}}
					}
					eps[strconv.Itoa(sn)] = append(eps[strconv.Itoa(sn)], ep)
				}
			}
			out = map[string]any{"seasons": seasons, "episodes": eps, "info": map[string]any{"name": s.Name,
				"cover": fmt.Sprintf("https://picsum.photos/seed/s%d/300/450", s.ID), "plot": "A generated test series with several seasons.",
				"genre": "Drama", "cast": "Actor One", "releaseDate": fmt.Sprintf("%d-01-01", s.Year), "rating": "8",
				"backdrop_path": []string{fmt.Sprintf("https://picsum.photos/seed/sb%d/1280/720", s.ID)}}}
		default:
			out = []any{}
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(out)
	})
	serveVideo := func(w http.ResponseWriter, req *http.Request) {
		parts := strings.Split(req.URL.Path, "/")
		if len(parts) < 5 || parts[2] != "demo" || parts[3] != "demo" {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "video/x-matroska")
		var rd = bytes.NewReader(video)
		if *rate > 0 {
			http.ServeContent(&slowWriter{ResponseWriter: w, rate: *rate}, req, "v.mkv", time.Time{}, rd)
			return
		}
		http.ServeContent(w, req, "v.mkv", time.Time{}, rd)
	}
	http.HandleFunc("/movie/", serveVideo)
	http.HandleFunc("/series/", serveVideo)
	http.HandleFunc("/subs/", func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "application/x-subrip")
		w.Write(srt)
	})
	log.Printf("mock Xtream server on %s: %d movies, %d series (user demo, password demo)", *addr, len(movies), len(shows))
	log.Fatal(http.ListenAndServe(*addr, nil))
}

// slowWriter limits the write speed, so that progress is visible.
type slowWriter struct {
	http.ResponseWriter
	rate int
}

func (s *slowWriter) Write(p []byte) (int, error) {
	total := 0
	for len(p) > 0 {
		n := len(p)
		if chunk := s.rate / 10; n > chunk {
			n = chunk
		}
		w, err := s.ResponseWriter.Write(p[:n])
		total += w
		if err != nil {
			return total, err
		}
		if f, ok := s.ResponseWriter.(http.Flusher); ok {
			f.Flush()
		}
		p = p[n:]
		time.Sleep(time.Duration(n) * time.Second / time.Duration(s.rate))
	}
	return total, nil
}
