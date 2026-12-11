package naming

import (
	"path/filepath"
	"testing"
)

func TestCleanTitle(t *testing.T) {
	if err := SetPrefixPattern(`^\s*(\[[^\]]{1,12}\]|\|[^|]{1,12}\||[A-Z]{2,3}(-[A-Z0-9]{1,4})?\s*[|▎]|[A-Z0-9]{2,4}(-[A-Z0-9]{1,4})?\s+-\s+)\s*`); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		in   string
		name string
		year int
	}{
		{"EN - The Matrix (1999)", "The Matrix", 1999},
		{"|DE| Der Schuh des Manitu (2001)", "Der Schuh des Manitu", 2001},
		{"[UK] Line of Duty", "Line of Duty", 0},
		{"EN| Dune Part Two 2024", "Dune Part Two", 2024},
		{"4K-EN - Oppenheimer (2023)", "Oppenheimer", 2023},
		{"CSI: Miami", "CSI: Miami", 0},
		{"24: Legacy", "24: Legacy", 0},
		{"1917 (2019)", "1917", 2019},
		{"Blade Runner 2049 (2017)", "Blade Runner 2049", 2017},
	}
	for _, c := range cases {
		name, year := CleanTitle(c.in)
		if name != c.name || year != c.year {
			t.Errorf("CleanTitle(%q) = %q, %d; want %q, %d", c.in, name, year, c.name, c.year)
		}
	}
}

func TestPaths(t *testing.T) {
	got := EpisodePath("/mediaroot/tvshows", "Doctor Who: Specials", 1, 2, "MKV")
	want := filepath.FromSlash("/mediaroot/tvshows/Doctor Who - Specials/Season 01/S01E02.mkv")
	if got != want {
		t.Errorf("EpisodePath = %q, want %q", got, want)
	}
	got = MoviePath("/mediaroot/movies", "What If?", 2010, "")
	want = filepath.FromSlash("/mediaroot/movies/What If (2010)/What If (2010).mp4")
	if got != want {
		t.Errorf("MoviePath = %q, want %q", got, want)
	}
	if got := SubtitlePath("/m/A (2000)/A (2000).mkv", "EN", true, "srt"); got != "/m/A (2000)/A (2000).en.forced.srt" {
		t.Errorf("SubtitlePath = %q", got)
	}
}
