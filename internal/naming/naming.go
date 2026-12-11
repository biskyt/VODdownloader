// Package naming makes clean titles and Plex/Kodi library paths.
package naming

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var (
	yearParen   = regexp.MustCompile(`\s*[\(\[]((?:19|20)\d{2})[\)\]]\s*`)
	yearTrail   = regexp.MustCompile(`\s+-?\s*((?:19|20)\d{2})\s*$`)
	multiSpace  = regexp.MustCompile(`\s+`)
	badFileChar = strings.NewReplacer(
		"/", "-", "\\", "-", ":", " -", "*", "", "?", "", "\"", "'",
		"<", "", ">", "", "|", "-", "\x00", "",
	)
	sxxexx = regexp.MustCompile(`(?i)\bS(\d{1,3})\s*E(\d{1,4})\b`)

	prefixMu  sync.RWMutex
	prefixRe  *regexp.Regexp
	prefixSrc string
)

// SetPrefixPattern sets the regular expression that removes provider
// prefixes such as "EN - " or "|DE|" from titles. An invalid pattern returns
// an error and keeps the old pattern.
func SetPrefixPattern(expr string) error {
	prefixMu.Lock()
	defer prefixMu.Unlock()
	if expr == prefixSrc {
		return nil
	}
	if expr == "" {
		prefixRe, prefixSrc = nil, ""
		return nil
	}
	re, err := regexp.Compile(expr)
	if err != nil {
		return err
	}
	prefixRe, prefixSrc = re, expr
	return nil
}

// ValidatePattern checks a prefix pattern.
func ValidatePattern(expr string) error {
	if expr == "" {
		return nil
	}
	_, err := regexp.Compile(expr)
	return err
}

func stripPrefix(s string) string {
	prefixMu.RLock()
	re := prefixRe
	prefixMu.RUnlock()
	if re == nil {
		return s
	}
	// Some providers use more than one prefix, for example "|EN| 4K - Title".
	for i := 0; i < 3; i++ {
		loc := re.FindStringIndex(s)
		if loc == nil || loc[1] == 0 || loc[1] >= len(s) {
			break
		}
		s = s[loc[1]:]
	}
	return s
}

// CleanTitle removes provider prefixes and a year from a title. It returns
// the clean title and the year (0 when there is no year).
func CleanTitle(raw string) (string, int) {
	s := strings.TrimSpace(raw)
	s = stripPrefix(s)
	year := 0
	if m := yearParen.FindStringSubmatchIndex(s); m != nil {
		year, _ = strconv.Atoi(s[m[2]:m[3]])
		s = s[:m[0]] + " " + s[m[1]:]
	} else if m := yearTrail.FindStringSubmatchIndex(s); m != nil && m[0] > 0 {
		year, _ = strconv.Atoi(s[m[2]:m[3]])
		s = s[:m[0]]
	}
	s = multiSpace.ReplaceAllString(strings.TrimSpace(s), " ")
	s = strings.Trim(s, " -_.")
	if s == "" {
		s = strings.TrimSpace(raw)
	}
	return s, year
}

// ParseYear gets a year from a date or year string such as "2019-05-01".
func ParseYear(s string) int {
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

// ParseEpisode finds an SxxEyy marker in a name.
func ParseEpisode(name string) (season, episode int, ok bool) {
	m := sxxexx.FindStringSubmatch(name)
	if m == nil {
		return 0, 0, false
	}
	season, _ = strconv.Atoi(m[1])
	episode, _ = strconv.Atoi(m[2])
	return season, episode, true
}

// SeriesNameFromEpisode removes the SxxEyy marker and the text after it.
func SeriesNameFromEpisode(name string) string {
	loc := sxxexx.FindStringIndex(name)
	if loc == nil {
		return name
	}
	return strings.Trim(strings.TrimSpace(name[:loc[0]]), " -_.")
}

// SafeName makes a string safe for use as a file or folder name.
func SafeName(s string) string {
	s = badFileChar.Replace(s)
	s = multiSpace.ReplaceAllString(s, " ")
	s = strings.TrimSpace(s)
	// Windows and SMB shares do not accept trailing dots or spaces.
	s = strings.TrimRight(s, ". ")
	if s == "" {
		s = "Unknown"
	}
	if len(s) > 200 {
		s = strings.TrimSpace(s[:200])
	}
	return s
}

// NormaliseExt returns a file extension without a dot. The default is mp4.
func NormaliseExt(ext string) string {
	ext = strings.ToLower(strings.TrimPrefix(strings.TrimSpace(ext), "."))
	if ext == "" || len(ext) > 5 || strings.ContainsAny(ext, "/\\?&=") {
		return "mp4"
	}
	return ext
}

// MovieTitle returns "Name (Year)" or "Name" when the year is not known.
func MovieTitle(name string, year int) string {
	if year > 0 {
		return fmt.Sprintf("%s (%d)", SafeName(name), year)
	}
	return SafeName(name)
}

// MoviePath returns {root}/{Name (Year)}/{Name (Year)}.{ext}.
func MoviePath(root, name string, year int, ext string) string {
	t := MovieTitle(name, year)
	return filepath.Join(root, t, t+"."+NormaliseExt(ext))
}

// SeriesDir returns {root}/{Series name}.
func SeriesDir(root, series string) string {
	return filepath.Join(root, SafeName(series))
}

// EpisodePath returns {root}/{Series}/Season {NN}/S{NN}E{NN}.{ext}.
func EpisodePath(root, series string, season, episode int, ext string) string {
	return filepath.Join(SeriesDir(root, series),
		fmt.Sprintf("Season %02d", season),
		fmt.Sprintf("S%02dE%02d.%s", season, episode, NormaliseExt(ext)))
}

// SubtitlePath returns the path of a subtitle file next to a video file,
// for example "S01E01.en.forced.srt".
func SubtitlePath(videoPath, lang string, forced bool, ext string) string {
	base := strings.TrimSuffix(videoPath, filepath.Ext(videoPath))
	lang = strings.ToLower(SafeName(lang))
	if lang == "unknown" || lang == "" {
		lang = "und"
	}
	ext = strings.ToLower(strings.TrimPrefix(ext, "."))
	if ext == "" {
		ext = "srt"
	}
	if forced {
		return fmt.Sprintf("%s.%s.forced.%s", base, lang, ext)
	}
	return fmt.Sprintf("%s.%s.%s", base, lang, ext)
}
