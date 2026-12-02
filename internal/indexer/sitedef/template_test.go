package sitedef

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func testVars() *Vars {
	v := newVars(map[string]string{"sort": "seeders", "filter-id": "2", "2fa": "otp", "freeleech": "True", "off": ""})
	v.Keywords = "some show S01E02"
	v.Query["Keywords"] = "Some Show S01E02"
	v.Query["Type"] = "tvsearch"
	v.Query["IMDBIDShort"] = "0012345"
	v.Categories = []string{"5", "7"}
	v.Result["files"] = "1"
	v.Result["title_raw"] = "A.Title.2024"
	return v
}

func TestTemplates(t *testing.T) {
	cases := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"{{ .Keywords }}", "some show S01E02"},
		{"{{ .Query.Keywords }}", "Some Show S01E02"},
		{"{{ .Config.sort }}", "seeders"},
		// A setting name with a hyphen, or that starts with a digit.
		{"{{ .Config.filter-id }}", "2"},
		{"{{ .Config.2fa }}", "otp"},
		{"{{ if .Config.freeleech }}yes{{ else }}no{{ end }}", "yes"},
		{"{{ if .Config.off }}yes{{ else }}no{{ end }}", "no"},
		// What is not given is "", which .False is.
		{"{{ if .Query.IMDBID }}id{{ else }}none{{ end }}", "none"},
		{"{{ if eq .Query.IMDBID .False }}unset{{ end }}", "unset"},
		{"{{ .Query.Missing }}|{{ .Config.missing }}|{{ .Result.missing }}", "||"},
		{"{{ .True }}", "True"},
		{"{{ range .Categories }}c[]={{.}}&{{end}}", "c[]=5&c[]=7&"},
		{`{{ join .Categories "," }}`, "5,7"},
		{`{{ join .Categories " OR " }}`, "5 OR 7"},
		{`{{ if eq .Query.Type "tvsearch" }}tv{{ end }}`, "tv"},
		{`{{ if ne .Query.Type "movie" }}not movie{{ end }}`, "not movie"},
		// eq compares as text: a bare number, a string.
		{`{{ if eq .Result.files 1 }}one{{ end }}`, "one"},
		{`{{ if or (eq .Query.Type "movie") (eq .Query.Type "tvsearch") }}typed{{ end }}`, "typed"},
		{`{{ if and .Keywords (eq .Config.sort "seeders") }}both{{ end }}`, "both"},
		{`{{ or .Result.nothing .Result.title_raw }}`, "A.Title.2024"},
		// A string literal is read as the format writes it: \s stays.
		{`{{ re_replace .Keywords "\s+" "-" }}`, "some-show-S01E02"},
		{`{{ re_replace .Keywords "[\s]+" "+" }}`, "some+show+S01E02"},
		{`{{ re_replace .Keywords "(?i)\bs(\d+)e(\d+)\b" "$1x$2" }}`, "some show 01x02"},
		{`{{ re_replace .Query.Keywords "(.).*" "$1" }}`, "S"},
		{`{{ .Query.IMDBIDShort }}`, "0012345"},
		// An escaped quote inside a literal.
		{`{{ if eq .Config.sort "say \"hi\"" }}x{{ else }}y{{ end }}`, "y"},
	}
	for _, c := range cases {
		got, err := render(c.in, testVars())
		if err != nil {
			t.Errorf("%s: %v", c.in, err)
			continue
		}
		if got != c.want {
			t.Errorf("%s = %q, want %q", c.in, got, c.want)
		}
	}
	year, _ := render("{{ .Today.Year }}", testVars())
	if year != strconv.Itoa(time.Now().UTC().Year()) {
		t.Errorf("Today.Year = %q", year)
	}
}

func TestTemplateErrors(t *testing.T) {
	for _, bad := range []string{"{{ if .Keywords }}open", "{{ nosuchfunc .Keywords }}", "{{ .Keywords "} {
		if _, err := compileTemplate(bad); err == nil {
			t.Errorf("%q compiled", bad)
		}
	}
	// An unknown top-level variable fails at run time.
	if _, err := render("{{ .Nothing.Here }}", testVars()); err == nil {
		t.Error("an unknown variable rendered")
	}
}

func TestRewriteTemplateKeepsLiteralsAndRenamesOddNames(t *testing.T) {
	got := rewriteTemplate(`a {{ re_replace .Config.my-sort "\d" "}}" }} b`)
	want := `a {{ re_replace (index .Config "my-sort") "\\d" "}}" }} b`
	if got != want {
		t.Fatalf("rewrite = %s\nwant      %s", got, want)
	}
	if !strings.Contains(rewriteTemplate(`{{ .Result._internal }}`), ".Result._internal") {
		t.Fatal("an underscore name was rewritten")
	}
}

// A template cannot run without bound: a range over a number cannot run
// here, a printf asking for megabytes fails, and no template writes past 64
// KiB.
func TestTemplatesAreBounded(t *testing.T) {
	d := mustParse(t, strings.Replace(minimal, "    title:\n      selector: a.title\n", "    title:\n      text: \"{{ range 20000000 }}x{{ end }}\"\n", 1))
	if !strings.Contains(d.CannotRun(), "ranges over something that is not a list") {
		t.Fatalf("cannot run = %q", d.CannotRun())
	}
	for _, tmpl := range []string{
		`{{ printf "%020000000d" 1 }}`,
		`{{ printf "%.99999f" 1.0 }}`,
		`{{ printf "%*d" 20000000 1 }}`,
	} {
		if out, err := render(tmpl, testVars()); err == nil || len(out) > 0 {
			t.Errorf("%s rendered %d bytes, %v", tmpl, len(out), err)
		}
	}
	if out, err := render(`{{ printf "%05d|%-3s|%.2f" 7 "a" 1.5 }}`, testVars()); err != nil || out != "00007|a  |1.50" {
		t.Errorf("an ordinary printf: %q %v", out, err)
	}
	v := testVars()
	v.Categories = make([]string, 70000)
	if _, err := render(`{{ range .Categories }}x{{ end }}`, v); err == nil || !strings.Contains(err.Error(), "more than 64 KiB") {
		t.Errorf("70000 bytes out: %v", err)
	}
	if out, err := render(`{{ range $i, $c := .Categories }}{{ end }}{{ range .Categories }}{{ end }}ok`, testVars()); err != nil || out != "ok" {
		t.Errorf("ranges over lists: %q %v", out, err)
	}
}
