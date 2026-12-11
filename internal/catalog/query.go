package catalog

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/biskyt/voddownloader/internal/naming"
	"github.com/biskyt/voddownloader/internal/provider"
	"github.com/biskyt/voddownloader/internal/store"
)

// Item is a movie or series as the API returns it.
type Item struct {
	ProviderID int64  `json:"provider_id"`
	Kind       string `json:"kind"`
	ID         string `json:"id"`
	Name       string `json:"name"`
	Title      string `json:"title"`
	Year       int    `json:"year"`
	CategoryID string `json:"category_id"`
	Category   string `json:"category"`
	Poster     string `json:"poster"`
	Rating     string `json:"rating"`
	Plot       string `json:"plot,omitempty"`
	Ext        string `json:"-"`
	StreamURL  string `json:"-"`
	// InLibrary is "yes", "partial" (some episodes of a series) or "".
	InLibrary string `json:"in_library"`
}

// Category is a category with its item count.
type Category struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Count int    `json:"count"`
}

const itemSelect = `SELECT i.provider_id, i.kind, i.remote_id, i.name, i.year, i.category_id,
	coalesce(c.name, ''), i.poster, i.rating, i.plot, i.ext, i.stream_url
	FROM items i LEFT JOIN categories c
	ON c.provider_id=i.provider_id AND c.kind=i.kind AND c.id=i.category_id`

func scanItems(rows *sql.Rows) ([]*Item, error) {
	defer rows.Close()
	out := []*Item{}
	for rows.Next() {
		it := &Item{}
		if err := rows.Scan(&it.ProviderID, &it.Kind, &it.ID, &it.Name, &it.Year, &it.CategoryID,
			&it.Category, &it.Poster, &it.Rating, &it.Plot, &it.Ext, &it.StreamURL); err != nil {
			return nil, err
		}
		var y int
		it.Title, y = naming.CleanTitle(it.Name)
		if it.Year == 0 {
			it.Year = y
		}
		out = append(out, it)
	}
	return out, rows.Err()
}

// Library checks if items already exist on disk.
type Library struct {
	TVDir, MovieDir string
}

// Library returns the library folders from the settings.
func (s *Service) Library() Library {
	return Library{TVDir: s.st.Setting(store.SettingTVDir), MovieDir: s.st.Setting(store.SettingMovieDir)}
}

func dirHasFiles(dir string) bool {
	f, err := os.Open(dir)
	if err != nil {
		return false
	}
	defer f.Close()
	names, _ := f.Readdirnames(1)
	return len(names) > 0
}

// Mark sets InLibrary on each item.
func (l Library) Mark(items []*Item) {
	for _, it := range items {
		if it.Kind == "movie" {
			if dirHasFiles(filepath.Join(l.MovieDir, naming.MovieTitle(it.Title, it.Year))) {
				it.InLibrary = "yes"
			}
		} else if dirHasFiles(naming.SeriesDir(l.TVDir, it.Title)) {
			it.InLibrary = "partial"
		}
	}
}

var episodeFileRe = regexp.MustCompile(`(?i)S(\d{1,3})E(\d{1,4})`)
var videoExts = map[string]bool{".mkv": true, ".mp4": true, ".avi": true, ".m4v": true, ".mov": true,
	".ts": true, ".wmv": true, ".mpg": true, ".webm": true, ".flv": true}

// Episodes returns the path of each episode of a series that exists on
// disk, by "season/episode" key. It finds files from this app and from
// Sonarr, which uses names such as "Show - S01E02 - Title.mkv".
func (l Library) Episodes(series string) map[string]string {
	out := map[string]string{}
	root := naming.SeriesDir(l.TVDir, series)
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !videoExts[strings.ToLower(filepath.Ext(p))] {
			return nil
		}
		for _, m := range episodeFileRe.FindAllStringSubmatch(d.Name(), -1) {
			var se, ep int
			fmt.Sscanf(m[1], "%d", &se)
			fmt.Sscanf(m[2], "%d", &ep)
			key := fmt.Sprintf("%d/%d", se, ep)
			if _, ok := out[key]; !ok {
				out[key] = p
			}
		}
		return nil
	})
	return out
}

// firstVideo returns the largest video file in dir, or "".
func firstVideo(dir string) string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return ""
	}
	best, size := "", int64(-1)
	for _, e := range entries {
		if e.IsDir() || !videoExts[strings.ToLower(filepath.Ext(e.Name()))] {
			continue
		}
		if fi, err := e.Info(); err == nil && fi.Size() > size {
			best, size = filepath.Join(dir, e.Name()), fi.Size()
		}
	}
	return best
}

// SearchResult holds the movies and series that match a query.
type SearchResult struct {
	Query  string  `json:"query"`
	Movies []*Item `json:"movies"`
	Series []*Item `json:"series"`
	TookMS int64   `json:"took_ms"`
}

// Search returns all movies and series whose names match every word of q.
func (s *Service) Search(pid int64, q string) (*SearchResult, error) {
	start := time.Now()
	res := &SearchResult{Query: q, Movies: []*Item{}, Series: []*Item{}}
	fq := ftsQuery(q)
	if fq == "" {
		return res, nil
	}
	rows, err := s.st.DB.Query(itemSelect+`
		JOIN items_fts f ON f.rowid = i.rowid
		WHERE items_fts MATCH ? AND i.provider_id = ?
		ORDER BY f.rank, i.name LIMIT 20000`, fq, pid)
	if err != nil {
		return nil, err
	}
	items, err := scanItems(rows)
	if err != nil {
		return nil, err
	}
	s.Library().Mark(items)
	for _, it := range items {
		if it.Kind == "movie" {
			res.Movies = append(res.Movies, it)
		} else {
			res.Series = append(res.Series, it)
		}
	}
	res.TookMS = time.Since(start).Milliseconds()
	return res, nil
}

// Categories returns the categories of one kind.
func (s *Service) Categories(pid int64, kind string) ([]Category, error) {
	rows, err := s.st.DB.Query(`SELECT id, name, kind, item_count FROM categories
		WHERE provider_id=? AND kind=? AND item_count > 0 ORDER BY rowid`, pid, kind)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Category{}
	for rows.Next() {
		var c Category
		if err := rows.Scan(&c.ID, &c.Name, &c.Kind, &c.Count); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// CategoryItems returns one page of items in a category. The sort is
// "name" or "added" (newest first).
func (s *Service) CategoryItems(pid int64, kind, cat, sortBy string, offset, limit int) ([]*Item, int, error) {
	var total int
	if err := s.st.DB.QueryRow(`SELECT count(*) FROM items WHERE provider_id=? AND kind=? AND category_id=?`,
		pid, kind, cat).Scan(&total); err != nil {
		return nil, 0, err
	}
	order := "i.clean_name COLLATE NOCASE"
	if sortBy == "added" {
		order = "i.added DESC, i.clean_name COLLATE NOCASE"
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	rows, err := s.st.DB.Query(itemSelect+` WHERE i.provider_id=? AND i.kind=? AND i.category_id=?
		ORDER BY `+order+` LIMIT ? OFFSET ?`, pid, kind, cat, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	items, err := scanItems(rows)
	if err != nil {
		return nil, 0, err
	}
	s.Library().Mark(items)
	return items, total, nil
}

// GetItem returns one catalogue item.
func (s *Service) GetItem(pid int64, kind, id string) (*Item, error) {
	rows, err := s.st.DB.Query(itemSelect+` WHERE i.provider_id=? AND i.kind=? AND i.remote_id=?`, pid, kind, id)
	if err != nil {
		return nil, err
	}
	items, err := scanItems(rows)
	if err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, ErrNotFound
	}
	return items[0], nil
}

// MovieDetail is the detail screen of a movie.
type MovieDetail struct {
	Item      *Item               `json:"item"`
	Info      *provider.MovieInfo `json:"info"`
	Path      string              `json:"path"`
	LocalPath string              `json:"local_path,omitempty"`
	InfoError string              `json:"info_error,omitempty"`
}

// Movie returns the detail of a movie. The URL in Info has credentials and
// is not sent to the browser.
func (s *Service) Movie(ctx context.Context, pid int64, id string) (*MovieDetail, error) {
	it, err := s.GetItem(pid, "movie", id)
	if err != nil {
		return nil, err
	}
	p, err := s.st.Provider(pid)
	if err != nil {
		return nil, err
	}
	d := &MovieDetail{Item: it}
	if p.Type == "xtream" {
		v, err := s.cached(fmt.Sprintf("movie/%d/%s", pid, id), 10*time.Minute, func() (any, error) {
			x, err := Xtream(p)
			if err != nil {
				return nil, err
			}
			return x.MovieInfo(ctx, id)
		})
		if err == nil {
			d.Info = v.(*provider.MovieInfo)
		} else {
			d.InfoError = err.Error()
		}
	}
	if d.Info == nil {
		d.Info = &provider.MovieInfo{Name: it.Name, Plot: it.Plot, Poster: it.Poster, Rating: it.Rating, Ext: it.Ext}
		if p.Type == "xtream" {
			if x, err := Xtream(p); err == nil {
				d.Info.URL = x.MovieURL(id, it.Ext)
			}
		} else {
			d.Info.URL = it.StreamURL
		}
	}
	if d.Info.Poster == "" {
		d.Info.Poster = it.Poster
	}
	if d.Info.Ext == "" {
		d.Info.Ext = it.Ext
	}
	if y := naming.ParseYear(d.Info.Released); it.Year == 0 && y > 0 {
		it.Year = y
	}
	lib := s.Library()
	d.Path = naming.MoviePath(lib.MovieDir, it.Title, it.Year, d.Info.Ext)
	lib.Mark([]*Item{it})
	if _, err := os.Stat(d.Path); err == nil {
		it.InLibrary = "yes"
		d.LocalPath = d.Path
	} else if it.InLibrary == "yes" {
		d.LocalPath = firstVideo(filepath.Dir(d.Path))
	}
	return d, nil
}

// SeriesDetail is the detail screen of a series.
type SeriesDetail struct {
	Item *Item                `json:"item"`
	Info *provider.SeriesInfo `json:"info"`
	// OnDisk holds the path of each episode on disk, by "season/episode".
	OnDisk map[string]string `json:"on_disk"`
	Folder string            `json:"folder"`
}

// Series returns the detail of a series with its seasons and episodes.
func (s *Service) Series(ctx context.Context, pid int64, id string) (*SeriesDetail, error) {
	it, err := s.GetItem(pid, "series", id)
	if err != nil {
		return nil, err
	}
	info, err := s.SeriesInfo(ctx, pid, id)
	if err != nil {
		return nil, err
	}
	if info.Plot == "" {
		info.Plot = it.Plot
	}
	if info.Cover == "" {
		info.Cover = it.Poster
	}
	lib := s.Library()
	lib.Mark([]*Item{it})
	return &SeriesDetail{Item: it, Info: info, OnDisk: lib.Episodes(it.Title),
		Folder: naming.SeriesDir(lib.TVDir, it.Title)}, nil
}

// SeriesInfo returns seasons and episodes, with stream URLs, from a short
// cache or from the provider.
func (s *Service) SeriesInfo(ctx context.Context, pid int64, id string) (*provider.SeriesInfo, error) {
	p, err := s.st.Provider(pid)
	if err != nil {
		return nil, err
	}
	v, err := s.cached(fmt.Sprintf("series/%d/%s", pid, id), 10*time.Minute, func() (any, error) {
		if p.Type == "xtream" {
			x, err := Xtream(p)
			if err != nil {
				return nil, err
			}
			return x.SeriesInfo(ctx, id)
		}
		return s.m3uSeries(pid, id)
	})
	if err != nil {
		return nil, err
	}
	return v.(*provider.SeriesInfo), nil
}

func (s *Service) m3uSeries(pid int64, id string) (*provider.SeriesInfo, error) {
	rows, err := s.st.DB.Query(`SELECT season, episode, title, ext, url, poster FROM m3u_episodes
		WHERE provider_id=? AND series_id=?`, pid, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	seasons := map[int]*provider.Season{}
	for rows.Next() {
		e := &provider.Episode{}
		if err := rows.Scan(&e.Season, &e.Episode, &e.Title, &e.Ext, &e.URL, &e.Image); err != nil {
			return nil, err
		}
		e.ID = fmt.Sprintf("%s-%d-%d", id, e.Season, e.Episode)
		sn := seasons[e.Season]
		if sn == nil {
			sn = &provider.Season{Number: e.Season}
			seasons[e.Season] = sn
		}
		sn.Episodes = append(sn.Episodes, e)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return &provider.SeriesInfo{Seasons: provider.SortSeasons(seasons)}, nil
}

// IsNotFound reports if err means that an item does not exist.
func IsNotFound(err error) bool {
	return errors.Is(err, ErrNotFound) || errors.Is(err, store.ErrNotFound)
}
