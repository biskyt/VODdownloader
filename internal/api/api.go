// Package api is the HTTP API and the web UI server.
package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/biskyt/voddownloader/internal/catalog"
	"github.com/biskyt/voddownloader/internal/downloader"
	"github.com/biskyt/voddownloader/internal/naming"
	"github.com/biskyt/voddownloader/internal/netinfo"
	"github.com/biskyt/voddownloader/internal/provider"
	"github.com/biskyt/voddownloader/internal/store"
)

// Server holds the dependencies of the HTTP handlers.
type Server struct {
	St      *store.Store
	Cat     *catalog.Service
	DL      *downloader.Manager
	Net     *netinfo.Checker
	Static  fs.FS
	Version string
	img     *http.Client
	imgSem  chan struct{}
}

// Handler returns the HTTP handler.
func (s *Server) Handler() http.Handler {
	s.img = &http.Client{Timeout: 20 * time.Second}
	s.imgSem = make(chan struct{}, 8)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/status", s.status)
	mux.HandleFunc("GET /api/providers", s.listProviders)
	mux.HandleFunc("POST /api/providers", s.saveProvider)
	mux.HandleFunc("POST /api/providers/test", s.testProvider)
	mux.HandleFunc("PUT /api/providers/{id}", s.saveProvider)
	mux.HandleFunc("DELETE /api/providers/{id}", s.deleteProvider)
	mux.HandleFunc("POST /api/providers/{id}/refresh", s.refreshProvider)
	mux.HandleFunc("POST /api/providers/{id}/activate", s.activateProvider)
	mux.HandleFunc("GET /api/settings", s.getSettings)
	mux.HandleFunc("PUT /api/settings", s.putSettings)
	mux.HandleFunc("GET /api/search", s.search)
	mux.HandleFunc("GET /api/categories", s.categories)
	mux.HandleFunc("GET /api/category-items", s.categoryItems)
	mux.HandleFunc("GET /api/movies/{id}", s.movie)
	mux.HandleFunc("GET /api/series/{id}", s.series)
	mux.HandleFunc("GET /api/downloads", s.listDownloads)
	mux.HandleFunc("POST /api/downloads", s.addDownload)
	mux.HandleFunc("POST /api/downloads/bulk/{action}", s.bulkDownloads)
	mux.HandleFunc("POST /api/downloads/{id}/{action}", s.downloadAction)
	mux.HandleFunc("GET /api/img", s.image)
	mux.HandleFunc("GET /api/ip", s.externalIP)
	mux.HandleFunc("POST /api/stream/reserve", s.reserveStream)
	mux.HandleFunc("GET /api/stream/{pid}/movie/{id}/{name}", s.stream)
	mux.HandleFunc("HEAD /api/stream/{pid}/movie/{id}/{name}", s.stream)
	mux.HandleFunc("GET /api/stream/{pid}/episode/{sid}/{eid}/{name}", s.stream)
	mux.HandleFunc("HEAD /api/stream/{pid}/episode/{sid}/{eid}/{name}", s.stream)
	mux.HandleFunc("GET /api/local/{name}", s.localFile)
	mux.HandleFunc("HEAD /api/local/{name}", s.localFile)
	mux.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) {
		writeErr(w, http.StatusNotFound, errors.New("no such API endpoint"))
	})
	mux.Handle("/", s.spa())
	return logRequests(mux)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		next.ServeHTTP(w, r)
		if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/img" && r.URL.Path != "/api/status" &&
			!(r.Method == http.MethodGet && r.URL.Path == "/api/downloads") {
			slog.Debug("request", "method", r.Method, "path", r.URL.Path, "took", time.Since(start).Round(time.Millisecond))
		}
	})
}

// spa serves the built front end. An unknown path returns index.html so
// that the client-side router can handle it.
func (s *Server) spa() http.Handler {
	files := http.FileServer(http.FS(s.Static))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if p == "" {
			p = "index.html"
		}
		if _, err := fs.Stat(s.Static, p); err != nil {
			r = r.Clone(r.Context())
			r.URL.Path = "/"
			p = "index.html"
		}
		if strings.HasPrefix(p, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		files.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		slog.Debug("write response", "err", err)
	}
}

func writeErr(w http.ResponseWriter, code int, err error) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": err.Error()})
}

func serverErr(w http.ResponseWriter, err error) {
	if catalog.IsNotFound(err) {
		writeErr(w, http.StatusNotFound, err)
		return
	}
	slog.Error("request failed", "err", err)
	writeErr(w, http.StatusInternalServerError, err)
}

func readJSON(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("invalid request body: %w", err)
	}
	return nil
}

func pathID(r *http.Request) (int64, error) {
	return strconv.ParseInt(r.PathValue("id"), 10, 64)
}

// providerID returns the provider in the "provider" query value, or the
// active provider.
func (s *Server) providerID(r *http.Request) int64 {
	if v := r.URL.Query().Get("provider"); v != "" {
		if id, err := strconv.ParseInt(v, 10, 64); err == nil {
			return id
		}
	}
	return s.activeProvider()
}

// activeProvider returns the selected provider, or the first provider.
func (s *Server) activeProvider() int64 {
	id, _ := strconv.ParseInt(s.St.Setting(store.SettingActiveProvider), 10, 64)
	if id == 0 {
		if ps, err := s.St.Providers(); err == nil && len(ps) > 0 {
			id = ps[0].ID
		}
	}
	return id
}

type providerView struct {
	*store.Provider
	HasPassword bool                  `json:"has_password"`
	Active      bool                  `json:"active"`
	Refresh     catalog.RefreshStatus `json:"refresh"`
	Movies      int                   `json:"movies"`
	Series      int                   `json:"series"`
}

func (s *Server) providerViews() ([]providerView, error) {
	ps, err := s.St.Providers()
	if err != nil {
		return nil, err
	}
	counts := map[int64][2]int{}
	rows, err := s.St.DB.Query(`SELECT provider_id, sum(kind='movie'), sum(kind='series') FROM items GROUP BY provider_id`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id int64
		var m, se int
		if err := rows.Scan(&id, &m, &se); err == nil {
			counts[id] = [2]int{m, se}
		}
	}
	rows.Close()
	active := s.activeProvider()
	out := make([]providerView, 0, len(ps))
	for _, p := range ps {
		v := providerView{Provider: p, HasPassword: p.Password != "", Active: p.ID == active,
			Refresh: s.Cat.Status(p.ID), Movies: counts[p.ID][0], Series: counts[p.ID][1]}
		cp := *p
		cp.Password = ""
		v.Provider = &cp
		out = append(out, v)
	}
	return out, nil
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	pv, err := s.providerViews()
	if err != nil {
		serverErr(w, err)
		return
	}
	counts := map[string]int{}
	rows, err := s.St.DB.Query(`SELECT status, count(*) FROM downloads GROUP BY status`)
	if err != nil {
		serverErr(w, err)
		return
	}
	for rows.Next() {
		var st string
		var n int
		if rows.Scan(&st, &n) == nil {
			counts[st] = n
		}
	}
	rows.Close()
	writeJSON(w, map[string]any{
		"version":   s.Version,
		"providers": pv,
		"queue":     counts,
		"paused":    s.DL.Paused(),
		"active":    s.DL.ActiveCount(),
		"speed":     s.DL.TotalSpeed(),
		"streams":   s.DL.StreamCount(),
	})
}

func (s *Server) listProviders(w http.ResponseWriter, r *http.Request) {
	pv, err := s.providerViews()
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, pv)
}

func validateProvider(p *store.Provider) error {
	p.Name = strings.TrimSpace(p.Name)
	p.URL = strings.TrimSpace(p.URL)
	p.Username = strings.TrimSpace(p.Username)
	if p.Name == "" {
		return errors.New("name is required")
	}
	switch p.Type {
	case "xtream":
		if p.Username == "" {
			return errors.New("user name is required")
		}
		u, err := provider.NormaliseXtreamURL(p.URL)
		if err != nil {
			return err
		}
		p.URL = u
	case "m3u":
		if p.URL == "" {
			return errors.New("playlist URL is required")
		}
	default:
		return errors.New("type must be xtream or m3u")
	}
	if p.MaxConnections < 1 {
		p.MaxConnections = 1
	}
	if p.MaxConnections > 20 {
		p.MaxConnections = 20
	}
	return nil
}

func (s *Server) saveProvider(w http.ResponseWriter, r *http.Request) {
	var p store.Provider
	if err := readJSON(r, &p); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	isNew := r.Method == http.MethodPost
	if !isNew {
		id, err := pathID(r)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		old, err := s.St.Provider(id)
		if err != nil {
			serverErr(w, err)
			return
		}
		p.ID = id
		if p.Type == "" {
			p.Type = old.Type
		}
	} else {
		p.ID = 0
		if p.Type == "xtream" && p.Password == "" {
			writeErr(w, http.StatusBadRequest, errors.New("password is required"))
			return
		}
	}
	if err := validateProvider(&p); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.St.SaveProvider(&p); err != nil {
		serverErr(w, err)
		return
	}
	if isNew {
		if s.St.Setting(store.SettingActiveProvider) == "" {
			_ = s.St.SetSetting(store.SettingActiveProvider, strconv.FormatInt(p.ID, 10))
		}
		s.Cat.RefreshAsync(p.ID)
	}
	s.DL.Wake()
	p.Password = ""
	writeJSON(w, p)
}

func (s *Server) testProvider(w http.ResponseWriter, r *http.Request) {
	var p store.Provider
	if err := readJSON(r, &p); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if p.ID > 0 && p.Password == "" {
		if old, err := s.St.Provider(p.ID); err == nil {
			p.Password = old.Password
		}
	}
	if p.Name == "" {
		p.Name = "test"
	}
	if err := validateProvider(&p); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	if p.Type == "xtream" {
		x, err := catalog.Xtream(&p)
		if err != nil {
			writeErr(w, http.StatusBadRequest, err)
			return
		}
		info, err := x.Account(ctx)
		if err != nil {
			writeErr(w, http.StatusBadGateway, err)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "account": info})
		return
	}
	rc, err := provider.OpenM3U(ctx, p.URL, p.UserAgent)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	defer rc.Close()
	c, err := provider.ParseM3U(rc)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err)
		return
	}
	movies, series := 0, 0
	for _, it := range c.Items {
		if it.Kind == "movie" {
			movies++
		} else {
			series++
		}
	}
	writeJSON(w, map[string]any{"ok": true, "movies": movies, "series": series, "episodes": len(c.Episodes)})
}

func (s *Server) deleteProvider(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.St.DeleteProvider(id); err != nil {
		serverErr(w, err)
		return
	}
	if s.St.Setting(store.SettingActiveProvider) == strconv.FormatInt(id, 10) {
		_ = s.St.SetSetting(store.SettingActiveProvider, "")
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) refreshProvider(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if _, err := s.St.Provider(id); err != nil {
		serverErr(w, err)
		return
	}
	started := s.Cat.RefreshAsync(id)
	writeJSON(w, map[string]bool{"started": started})
}

func (s *Server) activateProvider(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if _, err := s.St.Provider(id); err != nil {
		serverErr(w, err)
		return
	}
	if err := s.St.SetSetting(store.SettingActiveProvider, strconv.FormatInt(id, 10)); err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

var editableSettings = []string{store.SettingTVDir, store.SettingMovieDir, store.SettingRefreshHours,
	store.SettingStripPrefix, store.SettingRetries, store.SettingRetryMinutes}

func (s *Server) getSettings(w http.ResponseWriter, r *http.Request) {
	all, err := s.St.Settings()
	if err != nil {
		serverErr(w, err)
		return
	}
	out := map[string]any{}
	for _, k := range editableSettings {
		out[k] = all[k]
	}
	out["default_strip_prefix_regex"] = store.DefaultStripPrefixExpr
	out["dir_status"] = map[string]string{
		store.SettingTVDir:    checkDir(all[store.SettingTVDir]),
		store.SettingMovieDir: checkDir(all[store.SettingMovieDir]),
	}
	writeJSON(w, out)
}

// checkDir returns "" when the app can write to dir, or a problem.
func checkDir(dir string) string {
	if !filepath.IsAbs(dir) {
		return "path must be absolute"
	}
	if err := downloader.MkdirAll(dir); err != nil {
		return err.Error()
	}
	f, err := os.CreateTemp(dir, ".voddl-write-test-*")
	if err != nil {
		return "not writable: " + err.Error()
	}
	f.Close()
	os.Remove(f.Name())
	return ""
}

func (s *Server) putSettings(w http.ResponseWriter, r *http.Request) {
	var in map[string]string
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	for k, v := range in {
		v = strings.TrimSpace(v)
		switch k {
		case store.SettingTVDir, store.SettingMovieDir:
			if !filepath.IsAbs(v) {
				writeErr(w, http.StatusBadRequest, fmt.Errorf("%s must be an absolute path", k))
				return
			}
			v = filepath.Clean(v)
		case store.SettingRefreshHours, store.SettingRetries, store.SettingRetryMinutes:
			n, err := strconv.Atoi(v)
			if err != nil || n < 0 || n > 1000 {
				writeErr(w, http.StatusBadRequest, fmt.Errorf("%s must be a number from 0 to 1000", k))
				return
			}
		case store.SettingStripPrefix:
			if err := naming.ValidatePattern(v); err != nil {
				writeErr(w, http.StatusBadRequest, fmt.Errorf("invalid pattern: %w", err))
				return
			}
		default:
			writeErr(w, http.StatusBadRequest, fmt.Errorf("unknown setting %q", k))
			return
		}
		if err := s.St.SetSetting(k, v); err != nil {
			serverErr(w, err)
			return
		}
		if k == store.SettingStripPrefix {
			_ = naming.SetPrefixPattern(v)
		}
	}
	s.getSettings(w, r)
}

func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	res, err := s.Cat.Search(s.providerID(r), r.URL.Query().Get("q"))
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, res)
}

func (s *Server) categories(w http.ResponseWriter, r *http.Request) {
	kind := r.URL.Query().Get("kind")
	if kind != "series" {
		kind = "movie"
	}
	c, err := s.Cat.Categories(s.providerID(r), kind)
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, c)
}

func (s *Server) categoryItems(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	kind := q.Get("kind")
	if kind != "series" {
		kind = "movie"
	}
	offset, _ := strconv.Atoi(q.Get("offset"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	items, total, err := s.Cat.CategoryItems(s.providerID(r), kind, q.Get("cat"), q.Get("sort"), offset, limit)
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, map[string]any{"items": items, "total": total})
}

func (s *Server) movie(w http.ResponseWriter, r *http.Request) {
	pid := s.providerID(r)
	d, err := s.Cat.Movie(r.Context(), pid, r.PathValue("id"))
	if err != nil {
		serverErr(w, err)
		return
	}
	queued, _ := s.DL.QueuedKeys(pid, "movie")
	writeJSON(w, map[string]any{"detail": d, "queue_status": queued[d.Item.ID]})
}

func (s *Server) series(w http.ResponseWriter, r *http.Request) {
	pid := s.providerID(r)
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	d, err := s.Cat.Series(ctx, pid, r.PathValue("id"))
	if err != nil {
		serverErr(w, err)
		return
	}
	queued, _ := s.DL.QueuedKeys(pid, "episode")
	eq := map[string]string{}
	for _, sn := range d.Info.Seasons {
		for _, e := range sn.Episodes {
			if st, ok := queued[e.ID]; ok {
				eq[e.ID] = st
			}
		}
	}
	writeJSON(w, map[string]any{"detail": d, "queue_status": eq})
}

type addRequest struct {
	ProviderID int64    `json:"provider_id"`
	Kind       string   `json:"kind"`
	ID         string   `json:"id"`
	EpisodeIDs []string `json:"episode_ids"`
}

func (s *Server) addDownload(w http.ResponseWriter, r *http.Request) {
	var in addRequest
	if err := readJSON(r, &in); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if in.ProviderID == 0 {
		in.ProviderID = s.providerID(r)
	}
	lib := s.Cat.Library()
	var reqs []downloader.Request
	switch in.Kind {
	case "movie":
		d, err := s.Cat.Movie(r.Context(), in.ProviderID, in.ID)
		if err != nil {
			serverErr(w, err)
			return
		}
		reqs = append(reqs, downloader.Request{
			ProviderID: in.ProviderID, Kind: "movie", RemoteID: in.ID, Title: d.Item.Title,
			Year: d.Item.Year, Poster: d.Item.Poster, URL: d.Info.URL, DestPath: d.Path,
			Subtitles: d.Info.Subtitles,
		})
	case "series":
		it, err := s.Cat.GetItem(in.ProviderID, "series", in.ID)
		if err != nil {
			serverErr(w, err)
			return
		}
		info, err := s.Cat.SeriesInfo(r.Context(), in.ProviderID, in.ID)
		if err != nil {
			serverErr(w, err)
			return
		}
		want := map[string]bool{}
		for _, id := range in.EpisodeIDs {
			want[id] = true
		}
		for _, sn := range info.Seasons {
			for _, e := range sn.Episodes {
				if !want[e.ID] {
					continue
				}
				title := e.Title
				if title == "" {
					title = fmt.Sprintf("Episode %d", e.Episode)
				}
				reqs = append(reqs, downloader.Request{
					ProviderID: in.ProviderID, Kind: "episode", RemoteID: e.ID, ParentID: in.ID,
					Title: title, SeriesName: it.Title, Season: sn.Number, Episode: e.Episode,
					Year: it.Year, Poster: it.Poster, URL: e.URL,
					DestPath:  naming.EpisodePath(lib.TVDir, it.Title, sn.Number, e.Episode, e.Ext),
					Subtitles: e.Subtitles,
				})
			}
		}
	default:
		writeErr(w, http.StatusBadRequest, errors.New("kind must be movie or series"))
		return
	}
	res, err := s.DL.Add(reqs)
	if errors.Is(err, downloader.ErrNoRequests) {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, res)
}

func (s *Server) listDownloads(w http.ResponseWriter, r *http.Request) {
	list, err := s.DL.List(r.URL.Query().Get("filter"))
	if err != nil {
		serverErr(w, err)
		return
	}
	writeJSON(w, list)
}

func (s *Server) downloadAction(w http.ResponseWriter, r *http.Request) {
	id, err := pathID(r)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	if err := s.DL.Action(id, r.PathValue("action")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

func (s *Server) bulkDownloads(w http.ResponseWriter, r *http.Request) {
	if err := s.DL.BulkAction(r.PathValue("action")); err != nil {
		writeErr(w, http.StatusBadRequest, err)
		return
	}
	writeJSON(w, map[string]bool{"ok": true})
}

// externalIP returns the external IP address and country of the app.
// With refresh=1 it does a new lookup.
func (s *Server) externalIP(w http.ResponseWriter, r *http.Request) {
	if s.Net == nil {
		writeErr(w, http.StatusNotFound, errors.New("IP lookup is off"))
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 40*time.Second)
	defer cancel()
	writeJSON(w, s.Net.Get(ctx, r.URL.Query().Get("refresh") == "1"))
}

// image fetches a poster for the browser. This prevents mixed-content
// blocks when the UI uses HTTPS and the provider serves images over HTTP.
func (s *Server) image(w http.ResponseWriter, r *http.Request) {
	u := r.URL.Query().Get("u")
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		http.Error(w, "bad url", http.StatusBadRequest)
		return
	}
	select {
	case s.imgSem <- struct{}{}:
		defer func() { <-s.imgSem }()
	case <-r.Context().Done():
		return
	}
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, u, nil)
	if err != nil {
		http.Error(w, "bad url", http.StatusBadRequest)
		return
	}
	req.Header.Set("User-Agent", provider.DefaultUserAgent)
	resp, err := s.img.Do(req)
	if err != nil {
		http.Error(w, "fetch failed", http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	ct := resp.Header.Get("Content-Type")
	if resp.StatusCode != http.StatusOK || !strings.HasPrefix(ct, "image/") {
		http.Error(w, "not an image", http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=604800")
	_, _ = io.Copy(w, io.LimitReader(resp.Body, 10<<20))
}
