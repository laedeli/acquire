package sitedef

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// dateOut is how a date filter writes the date it read, for the date field
// (or a later filter) to read again.
const dateOut = time.RFC3339

// now is the clock relative dates count back from; tests set it.
var now = func() time.Time { return time.Now().UTC() }

// The marks a converted layout holds where a form has variants: a zone offset
// (z, zz, zzz) and the AM/PM designator (tt). They are never in a layout
// handed to Go.
const (
	zoneMark = "\x01"
	pmMark   = "\x02"
)

// dotnetTokens are the parts of a .NET custom date format and Go's layout for
// each, longest first so yyyy is not read as yy twice.
var dotnetTokens = []struct{ net, goLayout string }{
	{"yyyy", "2006"}, {"yyy", "2006"}, {"yy", "06"},
	{"MMMM", "January"}, {"MMM", "Jan"}, {"MM", "01"}, {"M", "1"},
	{"dddd", "Monday"}, {"ddd", "Mon"}, {"dd", "02"}, {"d", "2"},
	{"HH", "15"}, {"H", "15"}, {"hh", "03"}, {"h", "3"},
	{"mm", "04"}, {"m", "4"}, {"ss", "05"}, {"s", "5"},
	{"fffffff", "0000000"}, {"ffffff", "000000"}, {"fffff", "00000"}, {"ffff", "0000"}, {"fff", "000"}, {"ff", "00"}, {"f", "0"},
	{"FFFFFFF", "9999999"}, {"FFFFFF", "999999"}, {"FFFFF", "99999"}, {"FFFF", "9999"}, {"FFF", "999"}, {"FF", "99"}, {"F", "9"},
	{"tt", pmMark}, {"t", pmMark},
	{"zzz", zoneMark}, {"zz", zoneMark}, {"z", zoneMark}, {"K", "Z07:00"},
}

// zoneForms are the ways a zone offset is written that the format reads for
// z, zz and zzz alike: +08:00, +0800 and a bare hour, +08. pmForms are the
// designator in either case: the format matches it ignoring case.
var (
	zoneForms = []string{"-07:00", "-0700", "-07"}
	pmForms   = []string{"PM", "pm"}
)

// goLayoutRE tells a layout already written as Go's (an older form of the
// format): it holds Go's reference date's numbers.
var goLayoutRE = regexp.MustCompile(`2006|Jan|15:04|-0700|-07:00|MST`)

// dateLayout turns the format's date format into Go's layout, its zone
// offset written +08:00 and its designator PM. A format with Go's reference
// numbers in it is Go's already.
func dateLayout(format string) (string, error) {
	l, _, err := convertLayout(format)
	if err != nil {
		return "", err
	}
	return strings.NewReplacer(zoneMark, zoneForms[0], pmMark, pmForms[0]).Replace(l), nil
}

// layoutsFor are the Go layouts a value of the format's date format may
// match: one for each way of writing its zone offset and designator.
// twoDigitYear tells a format whose year is yy.
func layoutsFor(format string) (layouts []string, twoDigitYear bool, err error) {
	l, twoDigitYear, err := convertLayout(format)
	if err != nil {
		return nil, false, err
	}
	zones, pms := []string{""}, []string{""}
	if strings.Contains(l, zoneMark) {
		zones = zoneForms
	}
	if strings.Contains(l, pmMark) {
		pms = pmForms
	}
	for _, z := range zones {
		for _, p := range pms {
			layouts = append(layouts, strings.NewReplacer(zoneMark, z, pmMark, p).Replace(l))
		}
	}
	return layouts, twoDigitYear, nil
}

// convertLayout turns the format's date format into Go's layout with the
// marks of its variants.
func convertLayout(format string) (string, bool, error) {
	if goLayoutRE.MatchString(format) {
		return format, false, nil
	}
	twoDigitYear := false
	var b strings.Builder
	for i := 0; i < len(format); {
		c := format[i]
		switch {
		case c == '\'' || c == '"':
			end := strings.IndexByte(format[i+1:], c)
			if end < 0 {
				return "", false, fmt.Errorf("the date format %q has an unclosed quote", format)
			}
			b.WriteString(format[i+1 : i+1+end])
			i += end + 2
			continue
		case c == '\\' && i+1 < len(format):
			b.WriteByte(format[i+1])
			i += 2
			continue
		}
		matched := false
		for _, t := range dotnetTokens {
			if strings.HasPrefix(format[i:], t.net) {
				twoDigitYear = twoDigitYear || t.net == "yy"
				b.WriteString(t.goLayout)
				i += len(t.net)
				matched = true
				break
			}
		}
		if !matched {
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), twoDigitYear, nil
}

// parseWithLayout reads a date by the format's date format (dateparse).
func parseWithLayout(value, format string) (time.Time, error) {
	layouts, twoDigitYear, err := layoutsFor(format)
	if err != nil {
		return time.Time{}, err
	}
	var t time.Time
	layout := ""
	for _, l := range layouts {
		if t, err = time.Parse(l, strings.TrimSpace(value)); err == nil {
			layout = l
			break
		}
	}
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is not a date as %q", clip(value, 60), format)
	}
	if twoDigitYear && t.Year() >= 2050 {
		// The format reads a two-digit year from 1950 to 2049; Go, to 2068.
		t = t.AddDate(-100, 0, 0)
	}
	if !strings.ContainsAny(layout, "2") {
		// A time of day alone: today's.
		n := now()
		t = time.Date(n.Year(), n.Month(), n.Day(), t.Hour(), t.Minute(), t.Second(), 0, t.Location())
	}
	if t.Year() == 0 {
		// No year written: this year's, or last year's for a date ahead.
		n := now()
		t = t.AddDate(n.Year(), 0, 0)
		if t.After(n.Add(48 * time.Hour)) {
			t = t.AddDate(-1, 0, 0)
		}
	}
	return t.UTC(), nil
}

var agoUnits = []struct {
	re *regexp.Regexp
	d  time.Duration
}{
	{regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(?:years?|yrs?|y)\b`), 365 * 24 * time.Hour},
	{regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(?:months?|mos?)\b`), 30 * 24 * time.Hour},
	{regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(?:weeks?|wks?|w)\b`), 7 * 24 * time.Hour},
	{regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(?:days?|d)\b`), 24 * time.Hour},
	{regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(?:hours?|hrs?|h)\b`), time.Hour},
	{regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(?:minutes?|mins?|m)\b`), time.Minute},
	{regexp.MustCompile(`(?i)(\d+(?:[.,]\d+)?)\s*(?:seconds?|secs?|s)\b`), time.Second},
}

var articleRE = regexp.MustCompile(`(?i)\b(an?|one)\s+(year|month|week|day|hour|minute|min|second|sec)\b`)

// timeAgo reads a relative date — 3 hours ago, 1 day 2 h, a minute ago, now —
// as the moment it names (timeago, reltime).
func timeAgo(value string) (time.Time, error) {
	v := strings.ToLower(strings.TrimSpace(value))
	switch v {
	case "now", "just now", "right now", "moments ago", "a moment ago", "seconds ago":
		return now(), nil
	case "today":
		return midnight(now()), nil
	case "yesterday":
		return midnight(now()).AddDate(0, 0, -1), nil
	}
	v = articleRE.ReplaceAllString(v, "1 $2")
	var total time.Duration
	found := false
	for _, u := range agoUnits {
		for _, m := range u.re.FindAllStringSubmatch(v, -1) {
			f := parseDecimal(m[1])
			total += time.Duration(f * float64(u.d))
			found = true
		}
		v = u.re.ReplaceAllString(v, " ")
	}
	if !found {
		return time.Time{}, fmt.Errorf("%q is not a time ago", clip(value, 60))
	}
	return now().Add(-total), nil
}

func midnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
}

var dayTimeRE = regexp.MustCompile(`(?i)^(today|yesterday)[\s,at]*(\d{1,2}):(\d{2})(?::(\d{2}))?\s*(am|pm)?$`)

// fuzzyTime reads a date written loosely: relative, today or yesterday at a
// time, or a common absolute form (fuzzytime).
func fuzzyTime(value string) (time.Time, error) {
	v := strings.TrimSpace(value)
	if m := dayTimeRE.FindStringSubmatch(v); m != nil {
		day := midnight(now())
		if strings.EqualFold(m[1], "yesterday") {
			day = day.AddDate(0, 0, -1)
		}
		h, _ := strconv.Atoi(m[2])
		mi, _ := strconv.Atoi(m[3])
		s, _ := strconv.Atoi(m[4])
		if strings.EqualFold(m[5], "pm") && h < 12 {
			h += 12
		}
		if strings.EqualFold(m[5], "am") && h == 12 {
			h = 0
		}
		return day.Add(time.Duration(h)*time.Hour + time.Duration(mi)*time.Minute + time.Duration(s)*time.Second), nil
	}
	if t, err := timeAgo(v); err == nil {
		return t, nil
	}
	if t, ok := parseDate(v); ok {
		return t, nil
	}
	return time.Time{}, fmt.Errorf("%q is not a date", clip(value, 60))
}

// dateLayouts are the absolute forms a date field is read in when no filter
// parsed it: the ones sites and the format's filters write most.
var dateLayouts = []string{
	time.RFC3339Nano, time.RFC3339, time.RFC1123Z, time.RFC1123, time.RFC822Z, time.RFC822, time.RFC850,
	"Mon, 2 Jan 2006 15:04:05 -0700", "Mon, 2 Jan 2006 15:04:05 MST",
	"2006-01-02T15:04:05", "2006-01-02T15:04:05.999999999", "2006-01-02 15:04:05 -07:00", "2006-01-02 15:04:05 -0700",
	"2006-01-02 15:04:05", "2006-01-02 15:04", "2006-01-02",
	"01/02/2006 15:04:05", "01/02/2006 15:04:05 -07:00", "1/2/2006 3:04:05 PM", "01/02/2006",
	"02.01.2006 15:04:05", "02.01.2006 15:04", "02.01.2006",
	"2006/01/02 15:04:05", "2006/01/02 15:04", "2006/01/02",
	"Jan 2 2006", "Jan 2, 2006", "January 2, 2006", "2 Jan 2006", "2 January 2006", "02 Jan 2006 15:04",
	"Jan 2 2006, 15:04", "2006-01-02T15:04:05Z07:00",
}

// parseDate reads a date field: a Unix time, a relative date, or one of the
// common absolute forms, in UTC when it names no zone.
func parseDate(value string) (time.Time, bool) {
	v := strings.TrimSpace(value)
	if v == "" {
		return time.Time{}, false
	}
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && len(v) >= 9 {
		if len(v) >= 13 {
			return time.UnixMilli(n).UTC(), true
		}
		return time.Unix(n, 0).UTC(), true
	}
	if f, err := strconv.ParseFloat(v, 64); err == nil && len(v) >= 9 && strings.Contains(v, ".") {
		return time.Unix(int64(f), 0).UTC(), true
	}
	for _, l := range dateLayouts {
		if t, err := time.Parse(l, v); err == nil {
			return t.UTC(), true
		}
	}
	if t, err := timeAgo(v); err == nil {
		return t, true
	}
	return time.Time{}, false
}
