package sitedef

import (
	"strings"
	"testing"
	"time"
)

func fixedNow(t *testing.T) time.Time {
	t.Helper()
	at := time.Date(2026, 11, 30, 18, 0, 0, 0, time.UTC)
	prev := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = prev })
	return at
}

func TestFilters(t *testing.T) {
	fixedNow(t)
	cases := []struct {
		name  string
		args  []string
		in    string
		want  string
		fails bool
	}{
		{name: "querystring", args: []string{"id"}, in: "details.php?id=42&x=1", want: "42"},
		{name: "querystring", args: []string{"id"}, in: "https://site.test/a?b=1", want: ""},
		{name: "regexp", args: []string{`(\d+) seeders`}, in: "12 seeders, 3 peers", want: "12"},
		{name: "regexp", args: []string{`(\d+) leechers`}, in: "12 seeders", want: ""},
		// .NET's syntax: a look-behind.
		{name: "regexp", args: []string{`(?<=id=)(\d+)`}, in: "x?id=77", want: "77"},
		{name: "re_replace", args: []string{`(?i)\bS(\d)E(\d)\b`, "S0$1E0$2"}, in: "show s1e2", want: "show S01E02"},
		{name: "re_replace", args: []string{`^(?!x)(.+)$`, "[$1]"}, in: "abc", want: "[abc]"},
		{name: "re_replace", args: []string{`(?<word>\w+)`, "${word}!"}, in: "hi", want: "hi!"},
		{name: "re_replace", args: []string{`[\p{IsCyrillic}]+\s*`, ""}, in: "Название Title", want: "Title"},
		{name: "split", args: []string{"/", "1"}, in: "a/b/c", want: "b"},
		{name: "split", args: []string{"=", "-1"}, in: "browse.php?cat=5", want: "5"},
		{name: "split", args: []string{"|", "9"}, in: "a|b", want: ""},
		{name: "split", args: []string{"|", "x"}, in: "a|b", fails: true},
		{name: "replace", args: []string{"GB", "GiB"}, in: "1 GB", want: "1 GiB"},
		{name: "trim", in: "  x  ", want: "x"},
		{name: "trim", args: []string{"[]"}, in: "[x]", want: "x"},
		{name: "prepend", args: []string{"https://"}, in: "site.test", want: "https://site.test"},
		{name: "append", args: []string{" -00:00"}, in: "2026-11-30 12:00", want: "2026-11-30 12:00 -00:00"},
		{name: "tolower", in: "AbC", want: "abc"},
		{name: "toupper", in: "AbC", want: "ABC"},
		{name: "urldecode", in: "a%20b%2Bc", want: "a b+c"},
		{name: "urlencode", in: "a b&c", want: "a+b%26c"},
		{name: "htmldecode", in: "a &amp; b &lt;c&gt;", want: "a & b <c>"},
		{name: "htmlencode", in: "a & <b>", want: "a &amp; &lt;b&gt;"},
		{name: "validfilename", in: `a:b/c?d`, want: "a_b_c_d"},
		{name: "diacritics", args: []string{"replace"}, in: "Crème brûlée", want: "Creme brulee"},
		{name: "jsonjoinarray", args: []string{"$.tags", ", "}, in: `{"tags":["a","b",3]}`, want: "a, b, 3"},
		{name: "jsonjoinarray", args: []string{"$", "|"}, in: `["x","y"]`, want: "x|y"},
		{name: "jsonjoinarray", args: []string{"$", "|"}, in: `not json`, fails: true},
		{name: "validate", args: []string{"Action, Drama, Comedy"}, in: "drama/comedy/thriller", want: "drama,comedy"},
		{name: "dateparse", args: []string{"yyyy-MM-dd HH:mm zzz"}, in: "2026-11-30 12:05 -00:00", want: "2026-11-30T12:05:00Z"},
		{name: "dateparse", args: []string{"dd.MM.yyyy HH:mm"}, in: "01.02.2026 07:08", want: "2026-02-01T07:08:00Z"},
		{name: "dateparse", args: []string{"MMM d, yyyy h:mm tt"}, in: "Nov 3, 2026 2:30 PM", want: "2026-11-03T14:30:00Z"},
		{name: "dateparse", args: []string{"MM/dd/yyyy HH:mm:ss zzz"}, in: "10/18/2026 00:34:50 +02:00", want: "2026-10-17T22:34:50Z"},
		{name: "dateparse", args: []string{"2006-01-02"}, in: "2026-05-04", want: "2026-05-04T00:00:00Z"}, // Go's own layout
		{name: "dateparse", args: []string{"yyyy-MM-dd"}, in: "yesterday", want: "yesterday"},             // passed on as it was
		{name: "timeparse", args: []string{"yyyy-MM-dd"}, in: "2026-05-04", want: "2026-05-04T00:00:00Z"},
		{name: "timeago", in: "3 hours ago", want: "2026-11-30T15:00:00Z"},
		{name: "reltime", in: "1 day, 2 hours", want: "2026-11-29T16:00:00Z"},
		{name: "timeago", in: "an hour ago", want: "2026-11-30T17:00:00Z"},
		{name: "timeago", in: "soon", fails: true},
		{name: "fuzzytime", in: "Today 09:30", want: "2026-11-30T09:30:00Z"},
		{name: "fuzzytime", in: "yesterday 23:15", want: "2026-11-29T23:15:00Z"},
		{name: "fuzzytime", in: "2 weeks ago", want: "2026-11-16T18:00:00Z"},
		{name: "fuzzytime", in: "2026-01-02 03:04:05", want: "2026-01-02T03:04:05Z"},
		{name: "hexdump", in: "same", want: "same"},
		{name: "strdump", in: "same", want: "same"},
	}
	for _, c := range cases {
		got, err := applyFilters(c.in, []Filter{{Name: c.name, Args: c.args}}, testVars())
		if c.fails {
			if err == nil {
				t.Errorf("%s(%v) on %q = %q, want an error", c.name, c.args, c.in, got)
			}
			continue
		}
		if err != nil {
			t.Errorf("%s(%v) on %q: %v", c.name, c.args, c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s(%v) on %q = %q, want %q", c.name, c.args, c.in, got, c.want)
		}
	}
}

func TestFilterArgsAreTemplatesAndFiltersChain(t *testing.T) {
	v := testVars()
	v.Result["year"] = "2024"
	got, err := applyFilters("A Title", []Filter{
		{Name: "append", Args: []string{" ({{ .Result.year }})"}},
		{Name: "re_replace", Args: []string{`\s+`, "."}},
		{Name: "toupper"},
	}, v)
	if err != nil || got != "A.TITLE.(2024)" {
		t.Fatalf("chain = %q, %v", got, err)
	}
}

func TestEveryFilterNameIsKnown(t *testing.T) {
	for name := range filterNames {
		if _, err := applyFilter(name, "x", []string{"a", "0"}, nil); err != nil && strings.Contains(err.Error(), "does not know") {
			t.Errorf("%s is listed but not implemented", name)
		}
	}
	if knownFilter("nosuch") {
		t.Fatal("an unknown filter is known")
	}
}

func TestBadExpressionsFailAndRunawayOnesStop(t *testing.T) {
	if _, err := applyFilters("x", []Filter{{Name: "regexp", Args: []string{"(unclosed"}}}, testVars()); err == nil {
		t.Fatal("a bad expression ran")
	}
	re, err := compileRegex(`^(a+)+$`)
	if err != nil {
		t.Fatal(err)
	}
	if re.MatchTimeout != regexTimeout {
		t.Fatalf("no time limit on a match: %v", re.MatchTimeout)
	}
}

func TestUnicodeBlocks(t *testing.T) {
	cases := map[string]string{
		`[\p{IsCyrillic}\W]+`: `[\u0400-\u04FF\W]+`,
		`\p{IsCyrillic}+`:     `[\u0400-\u04FF]+`,
		`\P{IsCyrillic}`:      `[^\u0400-\u04FF]`,
		`\p{L}`:               `\p{L}`,
		`\\p{IsCyrillic}`:     `\\p{IsCyrillic}`,
	}
	for in, want := range cases {
		if got := unicodeBlocks(in); got != want {
			t.Errorf("unicodeBlocks(%s) = %s, want %s", in, got, want)
		}
	}
}
