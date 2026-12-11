// Package provider reads VOD catalogues from Xtream Codes and M3U sources.
package provider

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultUserAgent is sent when a provider has no user agent of its own.
// Many IPTV panels refuse unknown clients, so this looks like a media player.
const DefaultUserAgent = "VLC/3.0.20 LibVLC/3.0.20"

// Category is a movie or series category.
type Category struct {
	ID   string
	Name string
	Kind string // movie or series
}

// Item is one movie or series in a catalogue.
type Item struct {
	Kind       string // movie or series
	RemoteID   string
	Name       string
	Year       int
	CategoryID string
	Poster     string
	Rating     string
	Plot       string
	Ext        string
	StreamURL  string // movies from M3U only
	Added      int64
}

// Episode is one episode of a series.
type Episode struct {
	ID        string     `json:"id"`
	Season    int        `json:"season"`
	Episode   int        `json:"episode"`
	Title     string     `json:"title"`
	Plot      string     `json:"plot,omitempty"`
	Image     string     `json:"image,omitempty"`
	Duration  string     `json:"duration,omitempty"`
	AirDate   string     `json:"air_date,omitempty"`
	Ext       string     `json:"ext"`
	URL       string     `json:"-"`
	Subtitles []Subtitle `json:"subtitles,omitempty"`
}

// Season is one season of a series.
type Season struct {
	Number   int        `json:"number"`
	Name     string     `json:"name"`
	Cover    string     `json:"cover,omitempty"`
	Overview string     `json:"overview,omitempty"`
	AirDate  string     `json:"air_date,omitempty"`
	Episodes []*Episode `json:"episodes"`
}

// SeriesInfo is the detail of a series.
type SeriesInfo struct {
	Name     string    `json:"name"`
	Plot     string    `json:"plot"`
	Cover    string    `json:"cover"`
	Backdrop string    `json:"backdrop,omitempty"`
	Genre    string    `json:"genre,omitempty"`
	Cast     string    `json:"cast,omitempty"`
	Director string    `json:"director,omitempty"`
	Rating   string    `json:"rating,omitempty"`
	Released string    `json:"released,omitempty"`
	Trailer  string    `json:"trailer,omitempty"`
	Seasons  []*Season `json:"seasons"`
}

// MovieInfo is the detail of a movie.
type MovieInfo struct {
	Name      string     `json:"name"`
	Plot      string     `json:"plot"`
	Poster    string     `json:"poster"`
	Backdrop  string     `json:"backdrop,omitempty"`
	Genre     string     `json:"genre,omitempty"`
	Cast      string     `json:"cast,omitempty"`
	Director  string     `json:"director,omitempty"`
	Rating    string     `json:"rating,omitempty"`
	Released  string     `json:"released,omitempty"`
	Duration  string     `json:"duration,omitempty"`
	Trailer   string     `json:"trailer,omitempty"`
	Ext       string     `json:"ext"`
	URL       string     `json:"-"`
	Subtitles []Subtitle `json:"subtitles,omitempty"`
}

// Subtitle is a subtitle file that the provider supplies.
type Subtitle struct {
	URL    string `json:"url"`
	Lang   string `json:"lang"`
	Forced bool   `json:"forced"`
	Ext    string `json:"ext"`
}

// NewHTTPClient returns an HTTP client for catalogue requests.
func NewHTTPClient(timeout time.Duration) *http.Client {
	return &http.Client{Timeout: timeout}
}

// flex is a JSON value that can be a string, a number, a bool or null.
// Xtream panels are not consistent about value types.
type flex string

func (f *flex) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	switch {
	case len(b) == 0 || bytes.Equal(b, []byte("null")):
		*f = ""
	case b[0] == '"':
		var s string
		if err := json.Unmarshal(b, &s); err != nil {
			return err
		}
		*f = flex(s)
	case b[0] == '[' || b[0] == '{':
		// Some panels send [] for an empty value.
		*f = ""
	default:
		*f = flex(string(b))
	}
	return nil
}

func (f flex) String() string { return strings.TrimSpace(string(f)) }

func (f flex) Int() int {
	s := f.String()
	if i := strings.IndexAny(s, "."); i >= 0 {
		s = s[:i]
	}
	n, _ := strconv.Atoi(s)
	return n
}

func (f flex) Int64() int64 {
	n, _ := strconv.ParseInt(f.String(), 10, 64)
	return n
}

// flexList is a JSON value that can be a list of strings or one string.
type flexList []string

func (f *flexList) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) > 0 && b[0] == '[' {
		var raw []flex
		if err := json.Unmarshal(b, &raw); err != nil {
			return nil
		}
		for _, r := range raw {
			if s := r.String(); s != "" {
				*f = append(*f, s)
			}
		}
		return nil
	}
	var s flex
	if err := s.UnmarshalJSON(b); err != nil {
		return err
	}
	if s.String() != "" {
		*f = flexList{s.String()}
	}
	return nil
}

func (f flexList) First() string {
	if len(f) == 0 {
		return ""
	}
	return f[0]
}

// parseSubtitles reads a "subtitles" value. Panels that support external
// subtitles use different formats, so this accepts a list of strings or a
// list of objects with common field names.
func parseSubtitles(raw json.RawMessage) []Subtitle {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || raw[0] != '[' {
		return nil
	}
	var list []json.RawMessage
	if json.Unmarshal(raw, &list) != nil {
		return nil
	}
	var out []Subtitle
	for _, el := range list {
		var s Subtitle
		var str string
		if json.Unmarshal(el, &str) == nil {
			s.URL = str
		} else {
			var m map[string]flex
			if json.Unmarshal(el, &m) != nil {
				continue
			}
			for _, k := range []string{"url", "file", "link", "path", "src"} {
				if v := m[k].String(); v != "" {
					s.URL = v
					break
				}
			}
			for _, k := range []string{"lang", "language", "code", "srclang", "label", "name", "title"} {
				if v := m[k].String(); v != "" {
					s.Lang = v
					break
				}
			}
			switch strings.ToLower(m["forced"].String()) {
			case "1", "true", "yes":
				s.Forced = true
			}
			label := strings.ToLower(m["label"].String() + " " + m["name"].String() + " " + m["title"].String())
			if strings.Contains(label, "forced") {
				s.Forced = true
			}
		}
		if s.URL == "" || !strings.HasPrefix(s.URL, "http") {
			continue
		}
		if strings.Contains(strings.ToLower(s.URL), "forced") {
			s.Forced = true
		}
		s.Ext = "srt"
		lower := strings.ToLower(strings.SplitN(s.URL, "?", 2)[0])
		for _, e := range []string{".vtt", ".ass", ".ssa", ".sub"} {
			if strings.HasSuffix(lower, e) {
				s.Ext = e[1:]
			}
		}
		if s.Lang == "" {
			s.Lang = "und"
		}
		s.Lang = langCode(s.Lang)
		out = append(out, s)
	}
	return out
}

var langNames = map[string]string{
	"english": "en", "german": "de", "deutsch": "de", "french": "fr", "français": "fr",
	"spanish": "es", "español": "es", "italian": "it", "dutch": "nl", "portuguese": "pt",
	"polish": "pl", "swedish": "sv", "danish": "da", "norwegian": "no", "finnish": "fi",
	"turkish": "tr", "arabic": "ar", "russian": "ru", "greek": "el",
}

func langCode(s string) string {
	l := strings.ToLower(strings.TrimSpace(strings.ReplaceAll(s, "forced", "")))
	l = strings.Trim(l, " ()[]-_")
	if c, ok := langNames[l]; ok {
		return c
	}
	for name, c := range langNames {
		if strings.HasPrefix(l, name) {
			return c
		}
	}
	if len(l) >= 2 && len(l) <= 3 {
		return l
	}
	return "und"
}
