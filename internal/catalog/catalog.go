// Package catalog keeps a local copy of each provider catalogue and answers
// search, browse and detail requests.
package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/biskyt/voddownloader/internal/naming"
	"github.com/biskyt/voddownloader/internal/provider"
	"github.com/biskyt/voddownloader/internal/store"
)

// RefreshStatus is the state of a catalogue refresh.
type RefreshStatus struct {
	Running bool   `json:"running"`
	Stage   string `json:"stage"`
	Movies  int    `json:"movies"`
	Series  int    `json:"series"`
	Error   string `json:"error,omitempty"`
}

// Service is the catalogue service.
type Service struct {
	st *store.Store

	mu      sync.Mutex
	status  map[int64]*RefreshStatus
	cacheMu sync.Mutex
	cache   map[string]cacheEntry
}

type cacheEntry struct {
	at time.Time
	v  any
}

// New returns a catalogue service.
func New(st *store.Store) *Service {
	return &Service{st: st, status: map[int64]*RefreshStatus{}, cache: map[string]cacheEntry{}}
}

// Status returns the refresh status of a provider.
func (s *Service) Status(id int64) RefreshStatus {
	s.mu.Lock()
	defer s.mu.Unlock()
	if st, ok := s.status[id]; ok {
		return *st
	}
	return RefreshStatus{}
}

func (s *Service) setStatus(id int64, fn func(*RefreshStatus)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.status[id]
	if !ok {
		st = &RefreshStatus{}
		s.status[id] = st
	}
	fn(st)
}

// Xtream returns an API client for a provider.
func Xtream(p *store.Provider) (*provider.Xtream, error) {
	return provider.NewXtream(p.URL, p.Username, p.Password, p.UserAgent)
}

// RefreshAsync starts a refresh in the background. It returns false if a
// refresh of this provider is already running.
func (s *Service) RefreshAsync(id int64) bool {
	s.mu.Lock()
	if st, ok := s.status[id]; ok && st.Running {
		s.mu.Unlock()
		return false
	}
	s.status[id] = &RefreshStatus{Running: true, Stage: "starting"}
	s.mu.Unlock()
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Minute)
		defer cancel()
		if err := s.refresh(ctx, id); err != nil {
			slog.Error("catalogue refresh failed", "provider", id, "err", err)
		}
	}()
	return true
}

func (s *Service) refresh(ctx context.Context, id int64) (err error) {
	start := time.Now()
	defer func() {
		msg := ""
		if err != nil {
			msg = err.Error()
		}
		s.setStatus(id, func(r *RefreshStatus) {
			r.Running = false
			r.Error = msg
			if err == nil {
				r.Stage = "done"
			} else {
				r.Stage = "failed"
			}
		})
		_ = s.st.SetRefreshResult(id, time.Now().Unix(), msg)
		s.clearCache()
	}()
	p, err := s.st.Provider(id)
	if err != nil {
		return err
	}
	switch p.Type {
	case "xtream":
		err = s.refreshXtream(ctx, p)
	case "m3u":
		err = s.refreshM3U(ctx, p)
	default:
		err = fmt.Errorf("unknown provider type %q", p.Type)
	}
	if err == nil {
		st := s.Status(id)
		slog.Info("catalogue refreshed", "provider", p.Name, "movies", st.Movies, "series", st.Series,
			"took", time.Since(start).Round(time.Millisecond))
	}
	return err
}

func (s *Service) refreshXtream(ctx context.Context, p *store.Provider) error {
	x, err := Xtream(p)
	if err != nil {
		return err
	}
	// Get everything before the database transaction starts, so that a
	// provider failure does not remove the old catalogue.
	var cats []provider.Category
	for _, kind := range []string{"movie", "series"} {
		s.setStatus(p.ID, func(r *RefreshStatus) { r.Stage = "loading " + kind + " categories" })
		c, err := x.Categories(ctx, kind)
		if err != nil {
			return err
		}
		cats = append(cats, c...)
	}
	var items []provider.Item
	for _, kind := range []string{"movie", "series"} {
		s.setStatus(p.ID, func(r *RefreshStatus) { r.Stage = "loading " + kind + " list" })
		n := 0
		err := x.Items(ctx, kind, func(it provider.Item) error {
			items = append(items, it)
			n++
			if n%5000 == 0 {
				s.setStatus(p.ID, func(r *RefreshStatus) {
					if kind == "movie" {
						r.Movies = n
					} else {
						r.Series = n
					}
				})
			}
			return nil
		})
		if err != nil {
			return err
		}
	}
	return s.save(p.ID, cats, items, nil)
}

func (s *Service) refreshM3U(ctx context.Context, p *store.Provider) error {
	s.setStatus(p.ID, func(r *RefreshStatus) { r.Stage = "loading playlist" })
	rc, err := provider.OpenM3U(ctx, p.URL, p.UserAgent)
	if err != nil {
		return err
	}
	defer rc.Close()
	s.setStatus(p.ID, func(r *RefreshStatus) { r.Stage = "reading playlist" })
	c, err := provider.ParseM3U(rc)
	if err != nil {
		return err
	}
	return s.save(p.ID, c.Categories, c.Items, c.Episodes)
}

func (s *Service) save(pid int64, cats []provider.Category, items []provider.Item, eps []provider.M3UEpisode) error {
	s.setStatus(pid, func(r *RefreshStatus) { r.Stage = "saving" })
	tx, err := s.st.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM categories WHERE provider_id=?`,
		`DELETE FROM items WHERE provider_id=?`,
		`DELETE FROM m3u_episodes WHERE provider_id=?`,
	} {
		if _, err := tx.Exec(q, pid); err != nil {
			return err
		}
	}
	cstmt, err := tx.Prepare(`INSERT OR IGNORE INTO categories(provider_id,kind,id,name) VALUES(?,?,?,?)`)
	if err != nil {
		return err
	}
	defer cstmt.Close()
	for _, c := range cats {
		if _, err := cstmt.Exec(pid, c.Kind, c.ID, c.Name); err != nil {
			return err
		}
	}
	istmt, err := tx.Prepare(`INSERT OR IGNORE INTO items(provider_id,kind,remote_id,name,clean_name,year,
		category_id,poster,rating,plot,ext,stream_url,added) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`)
	if err != nil {
		return err
	}
	defer istmt.Close()
	movies, series := 0, 0
	for _, it := range items {
		if it.RemoteID == "" || it.Name == "" {
			continue
		}
		clean, y := naming.CleanTitle(it.Name)
		if it.Year == 0 {
			it.Year = y
		}
		if _, err := istmt.Exec(pid, it.Kind, it.RemoteID, it.Name, clean, it.Year, it.CategoryID,
			it.Poster, it.Rating, it.Plot, it.Ext, it.StreamURL, it.Added); err != nil {
			return err
		}
		if it.Kind == "movie" {
			movies++
		} else {
			series++
		}
	}
	if len(eps) > 0 {
		estmt, err := tx.Prepare(`INSERT INTO m3u_episodes(provider_id,series_id,season,episode,title,ext,url,poster)
			VALUES(?,?,?,?,?,?,?,?)`)
		if err != nil {
			return err
		}
		defer estmt.Close()
		for _, e := range eps {
			if _, err := estmt.Exec(pid, e.SeriesID, e.Season, e.Episode, e.Title, e.Ext, e.URL, e.Poster); err != nil {
				return err
			}
		}
	}
	// Items with a category that the provider did not list go in "Other".
	if _, err := tx.Exec(`INSERT OR IGNORE INTO categories(provider_id,kind,id,name)
		SELECT DISTINCT provider_id, kind, category_id, CASE WHEN category_id='' THEN 'Other' ELSE 'Category '||category_id END
		FROM items WHERE provider_id=? AND category_id NOT IN (SELECT id FROM categories c WHERE c.provider_id=items.provider_id AND c.kind=items.kind)`, pid); err != nil {
		return err
	}
	if _, err := tx.Exec(`UPDATE categories SET item_count=(SELECT count(*) FROM items i
		WHERE i.provider_id=categories.provider_id AND i.kind=categories.kind AND i.category_id=categories.id)
		WHERE provider_id=?`, pid); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.setStatus(pid, func(r *RefreshStatus) { r.Movies, r.Series = movies, series })
	return nil
}

func (s *Service) clearCache() {
	s.cacheMu.Lock()
	s.cache = map[string]cacheEntry{}
	s.cacheMu.Unlock()
}

func (s *Service) cached(key string, ttl time.Duration, fn func() (any, error)) (any, error) {
	s.cacheMu.Lock()
	if e, ok := s.cache[key]; ok && time.Since(e.at) < ttl {
		s.cacheMu.Unlock()
		return e.v, nil
	}
	s.cacheMu.Unlock()
	v, err := fn()
	if err != nil {
		return nil, err
	}
	s.cacheMu.Lock()
	s.cache[key] = cacheEntry{at: time.Now(), v: v}
	s.cacheMu.Unlock()
	return v, nil
}

// ErrNotFound is returned when an item does not exist.
var ErrNotFound = errors.New("not found")

// RefreshDue refreshes each provider whose catalogue is older than the
// refresh interval.
func (s *Service) RefreshDue() {
	hours := s.st.SettingInt(store.SettingRefreshHours)
	ps, err := s.st.Providers()
	if err != nil {
		return
	}
	for _, p := range ps {
		age := time.Since(time.Unix(p.LastRefresh, 0))
		if p.LastRefresh == 0 || (hours > 0 && age > time.Duration(hours)*time.Hour) {
			// After a failure, wait one hour before the next attempt.
			if p.RefreshError != "" && s.Status(p.ID).Stage == "failed" {
				continue
			}
			s.RefreshAsync(p.ID)
		}
	}
}

// Scheduler checks for due refreshes until ctx ends.
func (s *Service) Scheduler(ctx context.Context) {
	s.RefreshDue()
	t := time.NewTicker(15 * time.Minute)
	defer t.Stop()
	failedReset := time.NewTicker(time.Hour)
	defer failedReset.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-failedReset.C:
			s.mu.Lock()
			for _, st := range s.status {
				if st.Stage == "failed" {
					st.Stage = "retry"
				}
			}
			s.mu.Unlock()
		case <-t.C:
			s.RefreshDue()
		}
	}
}

func nullStr(ns sql.NullString) string {
	if ns.Valid {
		return ns.String
	}
	return ""
}

// ftsQuery turns user text into an FTS5 query where every word must match
// as a prefix.
func ftsQuery(q string) string {
	var parts []string
	for _, w := range strings.FieldsFunc(strings.ToLower(q), func(r rune) bool {
		return !(r == '\'' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r > 127)
	}) {
		w = strings.Trim(w, "'")
		if w == "" {
			continue
		}
		parts = append(parts, `"`+strings.ReplaceAll(w, `"`, `""`)+`"*`)
	}
	return strings.Join(parts, " ")
}
