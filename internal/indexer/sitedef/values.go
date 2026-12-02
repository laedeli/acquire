package sitedef

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

// normalizeSpace collapses every run of white space — the no-break space
// included — into one space and trims the ends, as the format reads a
// selector's text before its filters.
func normalizeSpace(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	return b.String()
}

// sizeUnits are the multipliers of a size's unit, by the unit in lower case:
// binary, as sites mean them, in the spellings they write.
var sizeUnits = map[string]float64{
	"": 1, "b": 1, "byte": 1, "bytes": 1, "o": 1, "octets": 1,
	"k": 1 << 10, "kb": 1 << 10, "kib": 1 << 10, "ko": 1 << 10, "кб": 1 << 10,
	"m": 1 << 20, "mb": 1 << 20, "mib": 1 << 20, "mo": 1 << 20, "мб": 1 << 20,
	"g": 1 << 30, "gb": 1 << 30, "gib": 1 << 30, "go": 1 << 30, "гб": 1 << 30,
	"t": 1 << 40, "tb": 1 << 40, "tib": 1 << 40, "to": 1 << 40, "тб": 1 << 40,
	"p": 1 << 50, "pb": 1 << 50, "pib": 1 << 50,
}

var sizeRE = regexp.MustCompile(`(?i)([0-9][0-9.,\s]*)\s*([a-zа-я]*)`)

// parseSize reads a size as sites write it — 1.5 GB, 700 MiB, 1,5 Go,
// 1234567 — in bytes; 0 when it is none.
func parseSize(s string) int64 {
	m := sizeRE.FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	n := parseDecimal(m[1])
	mult, ok := sizeUnits[strings.ToLower(m[2])]
	if !ok {
		mult = 1
	}
	v := n * mult
	if v <= 0 || v > math.MaxInt64/2 {
		return 0
	}
	return int64(math.Round(v))
}

// parseDecimal reads a number whose decimal mark may be a point or a comma:
// commas count as points, and of several points only the last one is the
// decimal mark (1.234.567,8 is 1234567.8).
func parseDecimal(s string) float64 {
	s = strings.Map(func(r rune) rune {
		switch {
		case r >= '0' && r <= '9', r == '.':
			return r
		case r == ',':
			return '.'
		}
		return -1
	}, s)
	if i := strings.LastIndexByte(s, '.'); i >= 0 {
		s = strings.ReplaceAll(s[:i], ".", "") + s[i:]
	}
	f, _ := strconv.ParseFloat(strings.Trim(s, "."), 64)
	return f
}

var countRE = regexp.MustCompile(`\d[\d.,\x{00A0} ]*`)

// parseCount reads a whole number as sites write it — 1,234, 1.234, 1 234 —
// its groups of three after a separator being thousands, anything else a
// decimal mark that ends it (2.5 is 2); 0 when it has no digit.
func parseCount(s string) int {
	parts := strings.FieldsFunc(countRE.FindString(s), func(r rune) bool {
		return r == '.' || r == ',' || r == ' ' || r == '\u00a0'
	})
	if len(parts) == 0 {
		return 0
	}
	digits := parts[0]
	for _, p := range parts[1:] {
		if len(p) != 3 {
			break
		}
		digits += p
	}
	n, _ := strconv.Atoi(digits)
	return n
}

// parseFactor reads a ratio or a volume factor (0.5, 0,5, 50%).
func parseFactor(s string) float64 {
	s = strings.TrimSpace(s)
	pct := strings.HasSuffix(s, "%")
	f := parseDecimal(strings.TrimSuffix(s, "%"))
	if pct {
		f /= 100
	}
	return f
}

var imdbRE = regexp.MustCompile(`(?i)tt(\d{1,10})`)

// imdbID is an IMDb id as a site writes it — tt0012345, 0012345, 12345, or a
// link to the title — in IMDb's own form; "" when it is none.
func imdbID(s string) string {
	s = strings.TrimSpace(s)
	digits := ""
	if m := imdbRE.FindStringSubmatch(s); m != nil {
		digits = m[1]
	} else if s != "" && strings.Trim(s, "0123456789") == "" {
		digits = s
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	if err != nil || n <= 0 {
		return ""
	}
	return fmt.Sprintf("tt%07d", n)
}

// numericID is a database id (TVDB, TMDB): its digits, 0 when it has none.
func numericID(s string) int64 {
	var b strings.Builder
	for _, r := range strings.TrimSpace(s) {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 {
			break
		}
	}
	n, _ := strconv.ParseInt(b.String(), 10, 64)
	return n
}

var infoHashRE = regexp.MustCompile(`(?i)\b([0-9a-f]{40})\b`)

// infoHash is a torrent's info hash in lower-case hex; "" when s holds none.
func infoHash(s string) string {
	if m := infoHashRE.FindStringSubmatch(s); m != nil {
		return strings.ToLower(m[1])
	}
	return ""
}
