package provider

import (
	"bufio"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// M3UEpisode is a series episode found in an M3U playlist.
type M3UEpisode struct {
	SeriesID string
	Season   int
	Episode  int
	Title    string
	Ext      string
	URL      string
	Poster   string
}

// M3UCatalogue is the VOD content of a playlist. Live channels are ignored.
type M3UCatalogue struct {
	Categories []Category
	Items      []Item
	Episodes   []M3UEpisode
}

var (
	attrRe   = regexp.MustCompile(`([a-zA-Z0-9_-]+)="([^"]*)"`)
	sxxexxRe = regexp.MustCompile(`(?i)\bS(\d{1,3})\s*E(\d{1,4})\b`)
	videoExt = map[string]bool{"mp4": true, "mkv": true, "avi": true, "m4v": true, "mov": true,
		"wmv": true, "mpg": true, "mpeg": true, "webm": true, "flv": true, "ogv": true}
)

func shortHash(s string) string {
	h := sha1.Sum([]byte(s))
	return hex.EncodeToString(h[:8])
}

// EpisodeTitle removes the series name and the SxxEyy code that many
// providers put in an episode title, for example "EN - Show - S01E02 - Name".
func EpisodeTitle(title string, episode int) string {
	if loc := sxxexxRe.FindStringIndex(title); loc != nil {
		title = strings.Trim(strings.TrimSpace(title[loc[1]:]), " -_.|:")
	}
	if title == "" {
		return fmt.Sprintf("Episode %d", episode)
	}
	return title
}

// OpenM3U opens a playlist from an http(s) URL or a local file path.
func OpenM3U(ctx context.Context, src, ua string) (io.ReadCloser, error) {
	if strings.HasPrefix(src, "http://") || strings.HasPrefix(src, "https://") {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, src, nil)
		if err != nil {
			return nil, err
		}
		if ua == "" {
			ua = DefaultUserAgent
		}
		req.Header.Set("User-Agent", ua)
		resp, err := NewHTTPClient(10 * time.Minute).Do(req)
		if err != nil {
			return nil, err
		}
		if resp.StatusCode != http.StatusOK {
			resp.Body.Close()
			return nil, fmt.Errorf("playlist returned HTTP %d", resp.StatusCode)
		}
		return resp.Body, nil
	}
	return os.Open(strings.TrimPrefix(src, "file://"))
}

// ParseM3U reads the movies and series from a playlist.
func ParseM3U(r io.Reader) (*M3UCatalogue, error) {
	cat := &M3UCatalogue{}
	seenCat := map[string]bool{}
	seenItem := map[string]bool{}
	sc := bufio.NewScanner(r)
	sc.Buffer(make([]byte, 1024*1024), 16*1024*1024)

	var attrs map[string]string
	var title string
	have := false
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#EXTINF") {
			attrs, title = parseExtinf(line)
			have = true
			continue
		}
		if strings.HasPrefix(line, "#EXTGRP:") && have {
			if attrs["group-title"] == "" {
				attrs["group-title"] = strings.TrimSpace(line[len("#EXTGRP:"):])
			}
			continue
		}
		if strings.HasPrefix(line, "#") || !have {
			continue
		}
		have = false
		addEntry(cat, attrs, title, line, seenCat, seenItem)
	}
	return cat, sc.Err()
}

func parseExtinf(line string) (map[string]string, string) {
	attrs := map[string]string{}
	// The title follows the first comma that is not inside quotes. A title
	// can contain commas.
	inQuote := false
	split := -1
	for i, c := range line {
		if c == '"' {
			inQuote = !inQuote
		} else if c == ',' && !inQuote {
			split = i
			break
		}
	}
	head, title := line, ""
	if split >= 0 {
		head, title = line[:split], strings.TrimSpace(line[split+1:])
	}
	for _, m := range attrRe.FindAllStringSubmatch(head, -1) {
		attrs[strings.ToLower(m[1])] = m[2]
	}
	if title == "" {
		title = attrs["tvg-name"]
	}
	return attrs, title
}

// entryKind decides if a playlist entry is a movie, a series episode or a
// live channel.
func entryKind(attrs map[string]string, title, rawURL string) (kind, ext string) {
	u, err := url.Parse(rawURL)
	p := rawURL
	if err == nil {
		p = u.Path
	}
	ext = strings.ToLower(strings.TrimPrefix(path.Ext(p), "."))
	t := strings.ToLower(attrs["tvg-type"])
	switch {
	case t == "movie" || t == "movies" || t == "vod":
		kind = "movie"
	case t == "series" || t == "tv" || t == "episode":
		kind = "episode"
	case t == "live":
		return "live", ext
	case strings.Contains(p, "/series/"):
		kind = "episode"
	case strings.Contains(p, "/movie/"):
		kind = "movie"
	case videoExt[ext]:
		kind = "movie"
	default:
		return "live", ext
	}
	if kind == "movie" && sxxexxRe.MatchString(title) {
		kind = "episode"
	}
	if kind == "episode" && !sxxexxRe.MatchString(title) {
		kind = "movie"
	}
	if !videoExt[ext] {
		ext = "mp4"
	}
	return kind, ext
}

func addEntry(cat *M3UCatalogue, attrs map[string]string, title, rawURL string, seenCat, seenItem map[string]bool) {
	kind, ext := entryKind(attrs, title, rawURL)
	if kind == "live" {
		return
	}
	group := strings.TrimSpace(attrs["group-title"])
	if group == "" {
		group = "Uncategorised"
	}
	catKind := "movie"
	if kind == "episode" {
		catKind = "series"
	}
	if key := catKind + "|" + group; !seenCat[key] {
		seenCat[key] = true
		cat.Categories = append(cat.Categories, Category{ID: group, Name: group, Kind: catKind})
	}
	poster := attrs["tvg-logo"]
	year, _ := strconv.Atoi(attrs["year"])

	if kind == "movie" {
		id := shortHash(rawURL)
		if seenItem["m"+id] {
			return
		}
		seenItem["m"+id] = true
		cat.Items = append(cat.Items, Item{Kind: "movie", RemoteID: id, Name: title, Year: year,
			CategoryID: group, Poster: poster, Ext: ext, StreamURL: rawURL})
		return
	}

	m := sxxexxRe.FindStringSubmatchIndex(title)
	season, _ := strconv.Atoi(title[m[2]:m[3]])
	episode, _ := strconv.Atoi(title[m[4]:m[5]])
	series := strings.Trim(strings.TrimSpace(title[:m[0]]), " -_.|")
	if series == "" {
		series = title
	}
	epTitle := strings.Trim(strings.TrimSpace(title[m[1]:]), " -_.|")
	if epTitle == "" {
		epTitle = fmt.Sprintf("Episode %d", episode)
	}
	sid := shortHash(group + "|" + strings.ToLower(series))
	if !seenItem["s"+sid] {
		seenItem["s"+sid] = true
		cat.Items = append(cat.Items, Item{Kind: "series", RemoteID: sid, Name: series, Year: year,
			CategoryID: group, Poster: poster})
	}
	cat.Episodes = append(cat.Episodes, M3UEpisode{SeriesID: sid, Season: season, Episode: episode,
		Title: epTitle, Ext: ext, URL: rawURL, Poster: poster})
}
