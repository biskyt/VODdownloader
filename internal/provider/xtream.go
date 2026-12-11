package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Xtream is a client for the Xtream Codes player API.
type Xtream struct {
	Base      string // scheme://host[:port][/path], no trailing slash
	Username  string
	Password  string
	UserAgent string
	HTTP      *http.Client
}

// NormaliseXtreamURL removes the API file name and the trailing slash from
// a provider URL.
func NormaliseXtreamURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return "", fmt.Errorf("invalid URL %q", raw)
	}
	p := u.Path
	for _, f := range []string{"player_api.php", "get.php", "panel_api.php", "xmltv.php"} {
		p = strings.TrimSuffix(p, f)
	}
	u.Path = strings.TrimRight(p, "/")
	u.RawQuery, u.Fragment = "", ""
	return u.String(), nil
}

// NewXtream returns a new client.
func NewXtream(base, user, pass, ua string) (*Xtream, error) {
	b, err := NormaliseXtreamURL(base)
	if err != nil {
		return nil, err
	}
	if ua == "" {
		ua = DefaultUserAgent
	}
	return &Xtream{Base: b, Username: user, Password: pass, UserAgent: ua,
		HTTP: NewHTTPClient(10 * time.Minute)}, nil
}

// redact removes the credentials from an error message.
func (x *Xtream) redact(err error) error {
	if err == nil {
		return nil
	}
	s := err.Error()
	if x.Password != "" {
		s = strings.ReplaceAll(s, url.QueryEscape(x.Password), "***")
		s = strings.ReplaceAll(s, x.Password, "***")
	}
	return fmt.Errorf("%s", s)
}

func (x *Xtream) get(ctx context.Context, action string, params url.Values) (io.ReadCloser, error) {
	q := url.Values{}
	q.Set("username", x.Username)
	q.Set("password", x.Password)
	if action != "" {
		q.Set("action", action)
	}
	for k, v := range params {
		q[k] = v
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, x.Base+"/player_api.php?"+q.Encode(), nil)
	if err != nil {
		return nil, x.redact(err)
	}
	req.Header.Set("User-Agent", x.UserAgent)
	resp, err := x.HTTP.Do(req)
	if err != nil {
		return nil, x.redact(err)
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("provider returned HTTP %d for %s", resp.StatusCode, action)
	}
	return resp.Body, nil
}

func (x *Xtream) getJSON(ctx context.Context, action string, params url.Values, v any) error {
	body, err := x.get(ctx, action, params)
	if err != nil {
		return err
	}
	defer body.Close()
	if err := json.NewDecoder(body).Decode(v); err != nil {
		return fmt.Errorf("decode %s: %w", action, x.redact(err))
	}
	return nil
}

// AccountInfo is the user_info block of the API.
type AccountInfo struct {
	Status         string `json:"status"`
	ExpDate        string `json:"exp_date"`
	MaxConnections string `json:"max_connections"`
	ActiveCons     string `json:"active_cons"`
	Message        string `json:"message"`
}

// Account checks the credentials and returns the account information.
func (x *Xtream) Account(ctx context.Context) (*AccountInfo, error) {
	var r struct {
		UserInfo struct {
			Auth           flex `json:"auth"`
			Status         flex `json:"status"`
			ExpDate        flex `json:"exp_date"`
			MaxConnections flex `json:"max_connections"`
			ActiveCons     flex `json:"active_cons"`
			Message        flex `json:"message"`
		} `json:"user_info"`
	}
	if err := x.getJSON(ctx, "", nil, &r); err != nil {
		return nil, err
	}
	if r.UserInfo.Auth.String() == "0" || r.UserInfo.Status.String() == "" {
		return nil, fmt.Errorf("authentication failed")
	}
	info := &AccountInfo{
		Status:         r.UserInfo.Status.String(),
		MaxConnections: r.UserInfo.MaxConnections.String(),
		ActiveCons:     r.UserInfo.ActiveCons.String(),
		Message:        r.UserInfo.Message.String(),
	}
	if ts := r.UserInfo.ExpDate.Int64(); ts > 0 {
		info.ExpDate = time.Unix(ts, 0).UTC().Format("2006-01-02")
	}
	return info, nil
}

// Categories returns the movie or series categories.
func (x *Xtream) Categories(ctx context.Context, kind string) ([]Category, error) {
	action := "get_vod_categories"
	if kind == "series" {
		action = "get_series_categories"
	}
	var raw []struct {
		ID   flex `json:"category_id"`
		Name flex `json:"category_name"`
	}
	if err := x.getJSON(ctx, action, nil, &raw); err != nil {
		return nil, err
	}
	out := make([]Category, 0, len(raw))
	for _, r := range raw {
		out = append(out, Category{ID: r.ID.String(), Name: r.Name.String(), Kind: kind})
	}
	return out, nil
}

// streamArray decodes a large JSON array one element at a time. This keeps
// memory use low on a Raspberry Pi.
func streamArray[T any](r io.Reader, fn func(*T) error) error {
	dec := json.NewDecoder(r)
	tok, err := dec.Token()
	if err != nil {
		return err
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		// Some panels return {} when a list is empty.
		return nil
	}
	for dec.More() {
		var v T
		if err := dec.Decode(&v); err != nil {
			return err
		}
		if err := fn(&v); err != nil {
			return err
		}
	}
	return nil
}

type vodStream struct {
	StreamID   flex     `json:"stream_id"`
	Name       flex     `json:"name"`
	Icon       flex     `json:"stream_icon"`
	Rating     flex     `json:"rating"`
	Added      flex     `json:"added"`
	Category   flex     `json:"category_id"`
	Ext        flex     `json:"container_extension"`
	Year       flex     `json:"year"`
	Release    flex     `json:"releasedate"`
	Plot       flex     `json:"plot"`
	Categories flexList `json:"category_ids"`
}

type seriesStream struct {
	SeriesID flex `json:"series_id"`
	Name     flex `json:"name"`
	Cover    flex `json:"cover"`
	Plot     flex `json:"plot"`
	Rating   flex `json:"rating"`
	Category flex `json:"category_id"`
	Year     flex `json:"year"`
	Release  flex `json:"releaseDate"`
	Release2 flex `json:"release_date"`
	Modified flex `json:"last_modified"`
}

// Items calls fn for each movie or series in the catalogue.
func (x *Xtream) Items(ctx context.Context, kind string, fn func(Item) error) error {
	if kind == "movie" {
		body, err := x.get(ctx, "get_vod_streams", nil)
		if err != nil {
			return err
		}
		defer body.Close()
		err = streamArray(body, func(v *vodStream) error {
			cat := v.Category.String()
			if cat == "" {
				cat = v.Categories.First()
			}
			year := v.Year.Int()
			if year == 0 {
				year = yearOf(v.Release.String())
			}
			return fn(Item{Kind: "movie", RemoteID: v.StreamID.String(), Name: v.Name.String(),
				Year: year, CategoryID: cat, Poster: v.Icon.String(), Rating: v.Rating.String(),
				Plot: v.Plot.String(), Ext: v.Ext.String(), Added: v.Added.Int64()})
		})
		return x.redact(err)
	}
	body, err := x.get(ctx, "get_series", nil)
	if err != nil {
		return err
	}
	defer body.Close()
	err = streamArray(body, func(v *seriesStream) error {
		year := v.Year.Int()
		if year == 0 {
			year = yearOf(v.Release.String())
		}
		if year == 0 {
			year = yearOf(v.Release2.String())
		}
		return fn(Item{Kind: "series", RemoteID: v.SeriesID.String(), Name: v.Name.String(),
			Year: year, CategoryID: v.Category.String(), Poster: v.Cover.String(),
			Rating: v.Rating.String(), Plot: v.Plot.String(), Added: v.Modified.Int64()})
	})
	return x.redact(err)
}

func yearOf(s string) int {
	s = strings.TrimSpace(s)
	if len(s) < 4 {
		return 0
	}
	y, err := strconv.Atoi(s[:4])
	if err != nil || y < 1880 || y > 2100 {
		return 0
	}
	return y
}

// MovieURL returns the stream URL of a movie.
func (x *Xtream) MovieURL(id, ext string) string {
	if ext == "" {
		ext = "mp4"
	}
	return fmt.Sprintf("%s/movie/%s/%s/%s.%s", x.Base, url.PathEscape(x.Username), url.PathEscape(x.Password), id, ext)
}

// EpisodeURL returns the stream URL of an episode.
func (x *Xtream) EpisodeURL(id, ext string) string {
	if ext == "" {
		ext = "mp4"
	}
	return fmt.Sprintf("%s/series/%s/%s/%s.%s", x.Base, url.PathEscape(x.Username), url.PathEscape(x.Password), id, ext)
}

type infoBlock struct {
	Name      flex            `json:"name"`
	OName     flex            `json:"o_name"`
	Plot      flex            `json:"plot"`
	Desc      flex            `json:"description"`
	Image     flex            `json:"movie_image"`
	Cover     flex            `json:"cover"`
	CoverBig  flex            `json:"cover_big"`
	Backdrop  flexList        `json:"backdrop_path"`
	Genre     flex            `json:"genre"`
	Cast      flex            `json:"cast"`
	Actors    flex            `json:"actors"`
	Director  flex            `json:"director"`
	Rating    flex            `json:"rating"`
	Release   flex            `json:"releasedate"`
	Release2  flex            `json:"releaseDate"`
	Release3  flex            `json:"release_date"`
	AirDate   flex            `json:"air_date"`
	Duration  flex            `json:"duration"`
	Trailer   flex            `json:"youtube_trailer"`
	Subtitles json.RawMessage `json:"subtitles"`
}

func first(vals ...flex) string {
	for _, v := range vals {
		if s := v.String(); s != "" {
			return s
		}
	}
	return ""
}

// decodeObject decodes an object that a panel can send as [] when empty.
func decodeObject(raw json.RawMessage, v any) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '{' {
		return
	}
	_ = json.Unmarshal(raw, v)
}

// MovieInfo returns the detail of a movie.
func (x *Xtream) MovieInfo(ctx context.Context, id string) (*MovieInfo, error) {
	var r struct {
		Info      json.RawMessage `json:"info"`
		MovieData json.RawMessage `json:"movie_data"`
	}
	if err := x.getJSON(ctx, "get_vod_info", url.Values{"vod_id": {id}}, &r); err != nil {
		return nil, err
	}
	var info infoBlock
	decodeObject(r.Info, &info)
	var md struct {
		Name      flex            `json:"name"`
		Ext       flex            `json:"container_extension"`
		Subtitles json.RawMessage `json:"subtitles"`
	}
	decodeObject(r.MovieData, &md)
	mi := &MovieInfo{
		Name:     first(md.Name, info.Name, info.OName),
		Plot:     first(info.Plot, info.Desc),
		Poster:   first(info.Image, info.Cover, info.CoverBig),
		Backdrop: info.Backdrop.First(),
		Genre:    info.Genre.String(),
		Cast:     first(info.Cast, info.Actors),
		Director: info.Director.String(),
		Rating:   info.Rating.String(),
		Released: first(info.Release, info.Release2, info.Release3),
		Duration: info.Duration.String(),
		Trailer:  info.Trailer.String(),
		Ext:      md.Ext.String(),
	}
	mi.Subtitles = append(parseSubtitles(info.Subtitles), parseSubtitles(md.Subtitles)...)
	mi.URL = x.MovieURL(id, mi.Ext)
	return mi, nil
}

type xtreamEpisode struct {
	ID        flex            `json:"id"`
	Num       flex            `json:"episode_num"`
	Title     flex            `json:"title"`
	Ext       flex            `json:"container_extension"`
	Season    flex            `json:"season"`
	Info      json.RawMessage `json:"info"`
	Subtitles json.RawMessage `json:"subtitles"`
}

// SeriesInfo returns the detail of a series with its seasons and episodes.
func (x *Xtream) SeriesInfo(ctx context.Context, id string) (*SeriesInfo, error) {
	var r struct {
		Seasons  json.RawMessage `json:"seasons"`
		Info     json.RawMessage `json:"info"`
		Episodes json.RawMessage `json:"episodes"`
	}
	if err := x.getJSON(ctx, "get_series_info", url.Values{"series_id": {id}}, &r); err != nil {
		return nil, err
	}
	var info infoBlock
	decodeObject(r.Info, &info)
	si := &SeriesInfo{
		Name:     first(info.Name, info.OName),
		Plot:     first(info.Plot, info.Desc),
		Cover:    first(info.Cover, info.CoverBig, info.Image),
		Backdrop: info.Backdrop.First(),
		Genre:    info.Genre.String(),
		Cast:     first(info.Cast, info.Actors),
		Director: info.Director.String(),
		Rating:   info.Rating.String(),
		Released: first(info.Release, info.Release2, info.Release3),
		Trailer:  info.Trailer.String(),
	}

	seasons := map[int]*Season{}
	var rawSeasons []struct {
		Number   flex `json:"season_number"`
		Name     flex `json:"name"`
		Cover    flex `json:"cover"`
		CoverBig flex `json:"cover_big"`
		Overview flex `json:"overview"`
		AirDate  flex `json:"air_date"`
	}
	if b := bytes.TrimSpace(r.Seasons); len(b) > 0 && b[0] == '[' {
		_ = json.Unmarshal(b, &rawSeasons)
	}
	for _, s := range rawSeasons {
		n := s.Number.Int()
		seasons[n] = &Season{Number: n, Name: s.Name.String(), Cover: first(s.CoverBig, s.Cover),
			Overview: s.Overview.String(), AirDate: s.AirDate.String()}
	}

	// Episodes are a map of season to list, or on some panels a list of lists.
	var lists [][]xtreamEpisode
	b := bytes.TrimSpace(r.Episodes)
	if len(b) > 0 && b[0] == '{' {
		var m map[string][]xtreamEpisode
		if err := json.Unmarshal(b, &m); err != nil {
			return nil, fmt.Errorf("decode episodes: %w", err)
		}
		for _, l := range m {
			lists = append(lists, l)
		}
	} else if len(b) > 0 && b[0] == '[' {
		if err := json.Unmarshal(b, &lists); err != nil {
			return nil, fmt.Errorf("decode episodes: %w", err)
		}
	}
	for _, l := range lists {
		for _, e := range l {
			var ei infoBlock
			decodeObject(e.Info, &ei)
			ep := &Episode{
				ID:       e.ID.String(),
				Season:   e.Season.Int(),
				Episode:  e.Num.Int(),
				Title:    EpisodeTitle(e.Title.String(), e.Num.Int()),
				Plot:     first(ei.Plot, ei.Desc),
				Image:    first(ei.Image, ei.Cover),
				Duration: ei.Duration.String(),
				AirDate:  first(ei.Release, ei.Release2, ei.AirDate),
				Ext:      e.Ext.String(),
			}
			ep.Subtitles = append(parseSubtitles(ei.Subtitles), parseSubtitles(e.Subtitles)...)
			ep.URL = x.EpisodeURL(ep.ID, ep.Ext)
			s := seasons[ep.Season]
			if s == nil {
				s = &Season{Number: ep.Season}
				seasons[ep.Season] = s
			}
			s.Episodes = append(s.Episodes, ep)
		}
	}
	si.Seasons = SortSeasons(seasons)
	return si, nil
}

// SortSeasons returns the seasons that have episodes, in order, with the
// episodes in order.
func SortSeasons(m map[int]*Season) []*Season {
	out := make([]*Season, 0, len(m))
	for _, s := range m {
		if len(s.Episodes) == 0 {
			continue
		}
		sort.SliceStable(s.Episodes, func(i, j int) bool { return s.Episodes[i].Episode < s.Episodes[j].Episode })
		if s.Name == "" {
			s.Name = fmt.Sprintf("Season %d", s.Number)
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	return out
}
