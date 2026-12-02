package sitedef

import (
	"testing"
	"time"
)

func TestParseSize(t *testing.T) {
	cases := map[string]int64{
		"1.5 GB":      1610612736,
		"1,5 GiB":     1610612736,
		"700 MB":      734003200,
		"700MiB":      734003200,
		"2 TB":        2199023255552,
		"512 KB":      524288,
		"1234567":     1234567,
		"1 234 567 B": 1234567,
		"3,2 Go":      3435973837,
		"1.234,5 MB":  1294467072,
		"":            0,
		"n/a":         0,
	}
	for in, want := range cases {
		if got := parseSize(in); got != want {
			t.Errorf("parseSize(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseCount(t *testing.T) {
	cases := map[string]int{"12": 12, "1,234": 1234, "1.234": 1234, "1 234": 1234, "2.5": 2, "": 0, "-": 0, "seeders: 7": 7}
	for in, want := range cases {
		if got := parseCount(in); got != want {
			t.Errorf("parseCount(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseFactor(t *testing.T) {
	cases := map[string]float64{"0.5": 0.5, "0,5": 0.5, "50%": 0.5, "1": 1, "2": 2}
	for in, want := range cases {
		if got := parseFactor(in); got != want {
			t.Errorf("parseFactor(%q) = %v, want %v", in, got, want)
		}
	}
}

func TestIDs(t *testing.T) {
	for in, want := range map[string]string{
		"tt0012345": "tt0012345", "0012345": "tt0012345", "12345": "tt0012345",
		"https://imdb.test/title/tt1234567/": "tt1234567", "": "", "none": "",
	} {
		if got := imdbID(in); got != want {
			t.Errorf("imdbID(%q) = %q, want %q", in, got, want)
		}
	}
	if numericID("tvdb 81189 x") != 81189 || numericID("") != 0 {
		t.Error("numericID")
	}
	h := "ABCDEF0123456789ABCDEF0123456789ABCDEF01"
	if infoHash("magnet:?xt=urn:btih:"+h+"&dn=x") != "abcdef0123456789abcdef0123456789abcdef01" || infoHash("short") != "" {
		t.Error("infoHash")
	}
}

func TestNormalizeSpace(t *testing.T) {
	if got := normalizeSpace("  a \n\t b\u00a0\u00a0c  "); got != "a b c" {
		t.Fatalf("normalizeSpace = %q", got)
	}
}

func TestDateLayout(t *testing.T) {
	cases := map[string]string{
		"yyyy-MM-dd HH:mm:ss":           "2006-01-02 15:04:05",
		"dd.MM.yyyy":                    "02.01.2006",
		"ddd, dd MMM yyyy HH:mm:ss zzz": "Mon, 02 Jan 2006 15:04:05 -07:00",
		"MMMM d, yyyy h:mm tt":          "January 2, 2006 3:04 PM",
		"yyyy-MM-dd'T'HH:mm:ss.fffK":    "2006-01-02T15:04:05.000Z07:00",
		"d 'de' MMMM yyyy":              "2 de January 2006",
		"2006-01-02 15:04":              "2006-01-02 15:04",
	}
	for in, want := range cases {
		got, err := dateLayout(in)
		if err != nil || got != want {
			t.Errorf("dateLayout(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := dateLayout("yyyy 'open"); err == nil {
		t.Error("an unclosed quote was read")
	}
}

func TestParseDate(t *testing.T) {
	at := fixedNow(t)
	cases := map[string]time.Time{
		"1764504000":                      time.Unix(1764504000, 0).UTC(),
		"1764504000000":                   time.Unix(1764504000, 0).UTC(),
		"2026-11-30T12:00:00Z":            time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		"2026-11-30T14:00:00+02:00":       time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		"Mon, 30 Nov 2026 12:00:00 +0000": time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		"2026-11-30 12:00:00":             time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		"11/30/2026 12:00:00":             time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		"30.11.2026 12:00":                time.Date(2026, 11, 30, 12, 0, 0, 0, time.UTC),
		"2 hours ago":                     at.Add(-2 * time.Hour),
		"yesterday":                       time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC),
	}
	for in, want := range cases {
		got, ok := parseDate(in)
		if !ok || !got.Equal(want) {
			t.Errorf("parseDate(%q) = %v, %v; want %v", in, got, ok, want)
		}
	}
	if _, ok := parseDate("not a date"); ok {
		t.Error("nonsense read as a date")
	}
}
