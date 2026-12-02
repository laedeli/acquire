package sitedef

import (
	"errors"
	"strings"
	"testing"
)

// minimal is the least a definition needs; tests add to it.
const minimal = `
id: example
name: Example
description: a synthetic site
language: en-US
type: public
encoding: UTF-8
links:
  - https://site.test/
caps:
  categorymappings:
    - {id: 1, cat: Movies/HD, desc: "Movies HD"}
    - {id: 2, cat: TV/HD, desc: "TV HD"}
    - {id: 3, cat: TV/SD, desc: "TV SD"}
    - {id: 9, cat: Audio, desc: "Music"}
  modes:
    search: [q]
    tv-search: [q, season, ep, tvdbid]
    movie-search: [q, imdbid]
settings: []
search:
  paths:
    - path: browse.php
  rows:
    selector: tr.row
  fields:
    title:
      selector: a.title
    download:
      selector: a.dl
      attribute: href
    size:
      text: 1 GB
    seeders:
      text: 1
`

func mustParse(t *testing.T, y string) *Definition {
	t.Helper()
	d, err := Parse([]byte(y))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	return d
}

func TestParseMinimal(t *testing.T) {
	d := mustParse(t, minimal)
	if d.CannotRun() != "" {
		t.Fatalf("cannot run: %s", d.CannotRun())
	}
	if d.ID != "example" || d.Links[0] != "https://site.test/" || len(d.Search.Fields) != 4 || d.HasLogin() || d.Paged() {
		t.Fatalf("parsed: %+v", d)
	}
	// Fields keep their order.
	var names []string
	for _, f := range d.Search.Fields {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "title,download,size,seeders" {
		t.Fatalf("field order: %v", names)
	}
}

func TestParseRefusesWhatCannotBeRead(t *testing.T) {
	cases := map[string]string{
		"not yaml":      "id: [unclosed",
		"not a mapping": "- a\n- b",
		"no id":         strings.Replace(minimal, "id: example", "", 1),
		"no links":      strings.Replace(minimal, "  - https://site.test/", "", 1),
		"bad link":      strings.Replace(minimal, "https://site.test/", "ftp://site.test/", 1),
		"no path":       strings.Replace(minimal, "    - path: browse.php", "", 1),
		"no rows":       strings.Replace(minimal, "    selector: tr.row", "", 1),
		"no title":      strings.Replace(minimal, "    title:\n      selector: a.title\n", "", 1),
		"no download":   strings.Replace(minimal, "    download:\n      selector: a.dl\n      attribute: href\n", "", 1),
		"setting twice": strings.Replace(minimal, "settings: []", "settings:\n  - {name: a, type: text}\n  - {name: a, type: text}", 1),
		"too large":     minimal + "# " + strings.Repeat("x", maxDefinitionBytes),
		"wrong shapes":  strings.Replace(minimal, "settings: []", "settings: {a: b}", 1),
	}
	for name, y := range cases {
		_, err := Parse([]byte(y))
		var ie *InvalidError
		if !errors.As(err, &ie) || len(ie.Problems) == 0 {
			t.Errorf("%s: %v, want an InvalidError", name, err)
		}
	}
}

func TestParseReadsWhatTheFormatWritesLoosely(t *testing.T) {
	// A byte order mark, and JSON's escaped slash in a double-quoted string.
	y := "\xef\xbb\xbf" + strings.Replace(minimal, "      selector: a.title", `      selector: a.title
      filters:
        - name: replace
          args: ["N\/A", ""]`, 1)
	d := mustParse(t, y)
	if got := d.Search.Fields[0].Block.Filters[0].Args[0]; got != "N/A" {
		t.Fatalf(`\/ read as %q`, got)
	}
	if got := string(lenientYAML([]byte(`a: "x\\/y" b: "x\/y"`))); got != `a: "x\\/y" b: "x/y"` {
		t.Fatalf("lenient = %s", got)
	}
}

// What the engine refuses or does not know is read, not run, and says why.
func TestCannotRunReasons(t *testing.T) {
	cases := []struct {
		name, change, reason string
	}{
		{"captcha", "login:\n  method: form\n  path: login.php\n  captcha:\n    type: image\n    selector: img\n    input: code\n",
			"captcha"},
		{"bot challenge", "settings:\n  - {name: info_flaresolverr, type: info_flaresolverr}\n", "bot challenge"},
		{"browser user agent", "settings:\n  - {name: useragent, type: text}\n  - {name: info_useragent, type: info_useragent}\n", "user agent"},
		{"unknown setting type", "settings:\n  - {name: x, type: slider}\n", `type "slider"`},
		{"unknown login method", "login:\n  method: oneurl\n  path: x\n", `login method "oneurl"`},
		{"unknown key", "magic: true\n", "magic (line"},
		{"unknown nested key", "login:\n  method: post\n  path: x\n  sorcery: 1\n", "login.sorcery"},
		{"bad template", "search:\n  paths:\n    - path: \"{{ if .Keywords }}\"\n  rows: {selector: tr}\n  fields:\n    title: {selector: a}\n    download: {selector: a}\n", "does not parse"},
		{"unknown template function", "search:\n  paths:\n    - path: \"{{ shout .Keywords }}\"\n  rows: {selector: tr}\n  fields:\n    title: {selector: a}\n    download: {selector: a}\n", "does not parse"},
	}
	for _, c := range cases {
		y := minimal
		if strings.HasPrefix(c.change, "settings:") {
			y = strings.Replace(y, "settings: []\n", c.change, 1)
		} else if strings.HasPrefix(c.change, "search:") {
			y = y[:strings.Index(y, "\nsearch:")+1] + c.change
		} else {
			y += c.change
		}
		d := mustParse(t, y)
		if !strings.Contains(d.CannotRun(), c.reason) {
			t.Errorf("%s: cannot run = %q, want it to say %q", c.name, d.CannotRun(), c.reason)
		}
	}
}

func TestCannotRunFieldsFiltersExpressionsSelectors(t *testing.T) {
	field := func(block string) string {
		return strings.Replace(minimal, "    seeders:\n      text: 1\n", "    seeders:\n      text: 1\n"+block, 1)
	}
	cases := map[string]struct{ y, reason string }{
		"unknown filter":         {field("    _x:\n      text: a\n      filters:\n        - name: rot13\n"), `filter "rot13"`},
		"unknown row filter":     {strings.Replace(minimal, "    selector: tr.row\n", "    selector: tr.row\n    filters:\n      - name: ormatch\n", 1), `filter "ormatch"`},
		"unknown required field": {field("    wizardry:\n      text: a\n"), `field "wizardry"`},
		"unknown modifier":       {field("    title|prepend:\n      text: a\n"), `modifier "prepend"`},
		"bad expression":         {field("    _x:\n      text: a\n      filters:\n        - name: regexp\n          args: \"(unclosed\"\n"), "does not compile"},
		"bad date format":        {field("    _x:\n      text: a\n      filters:\n        - name: dateparse\n          args: \"yyyy 'open\"\n"), "unclosed quote"},
		"bad selector":           {field("    _x:\n      selector: \"td:nth-child(\"\n"), "does not parse"},
		"bad case selector":      {field("    _x:\n      selector: td\n      case:\n        \"a[\": 1\n"), "does not parse"},
		"unknown response":       {strings.Replace(minimal, "    - path: browse.php\n", "    - path: browse.php\n      response:\n        type: csv\n", 1), `"csv"`},
	}
	for name, c := range cases {
		d := mustParse(t, c.y)
		if !strings.Contains(d.CannotRun(), c.reason) {
			t.Errorf("%s: cannot run = %q, want it to say %q", name, d.CannotRun(), c.reason)
		}
	}
	// What the format allows runs: a variable field, a known field with a
	// suffix, an optional unknown one, a selector the selector engine is
	// taught (:scope, an unquoted :contains), \p{IsBlock}.
	d := mustParse(t, field(`    _hidden:
      text: a
    title_raw:
      selector: ":scope > a"
    novelty:
      text: x
      optional: true
    _c:
      selector: "td:contains(two words)"
      optional: true
    _cyr:
      text: x
      filters:
        - name: re_replace
          args: ["[\\p{IsCyrillic}]", ""]
`))
	if d.CannotRun() != "" {
		t.Fatalf("cannot run: %s", d.CannotRun())
	}
}

func TestPagedAndJSON(t *testing.T) {
	d := mustParse(t, strings.Replace(minimal, "    - path: browse.php\n", "    - path: browse.php\n      inputs:\n        page: \"{{ .Query.Offset }}\"\n      response:\n        type: json\n", 1))
	if !d.Paged() || !d.json {
		t.Fatalf("paged %v json %v", d.Paged(), d.json)
	}
}

func TestCapsAndCategories(t *testing.T) {
	d := mustParse(t, minimal)
	c := d.SourceCaps()
	if !c.Search.Available || !c.TVSearch.Available || !c.MovieSearch.Available {
		t.Fatalf("modes: %+v", c)
	}
	if !c.AcceptsTVDBID() || !c.AcceptsSeasonEp() || !c.AcceptsMovieIMDBID() {
		t.Fatalf("params: %+v", c)
	}
	var ids []int
	for _, cat := range c.Categories {
		ids = append(ids, cat.ID)
		for _, s := range cat.Subcats {
			ids = append(ids, s.ID)
		}
	}
	if len(ids) != 6 || ids[0] != 2000 || ids[1] != 2040 || ids[2] != 3000 || ids[3] != 5000 || ids[4] != 5030 || ids[5] != 5040 {
		t.Fatalf("categories: %v", ids)
	}
	// A parent takes its children; a child itself; none is none.
	if got := strings.Join(d.siteCategories([]int{5000}), ","); got != "2,3" {
		t.Errorf("TV = %s", got)
	}
	if got := strings.Join(d.siteCategories([]int{2040, 5030}), ","); got != "1,3" {
		t.Errorf("Movies/HD and TV/SD = %s", got)
	}
	if got := d.siteCategories(nil); len(got) != 0 {
		t.Errorf("no scope = %v", got)
	}
	if got := d.standardOf("2", false); len(got) != 1 || got[0] != 5040 {
		t.Errorf("site 2 = %v", got)
	}
	if got := d.standardOf("tv sd", true); len(got) != 1 || got[0] != 5030 {
		t.Errorf("by desc = %v", got)
	}
	// The older form: categories as a mapping.
	old := mustParse(t, strings.Replace(minimal, "  categorymappings:\n    - {id: 1, cat: Movies/HD, desc: \"Movies HD\"}\n    - {id: 2, cat: TV/HD, desc: \"TV HD\"}\n    - {id: 3, cat: TV/SD, desc: \"TV SD\"}\n    - {id: 9, cat: Audio, desc: \"Music\"}\n",
		"  categories:\n    7: TV/Anime\n", 1))
	if got := old.standardOf("7", false); len(got) != 1 || got[0] != 5070 {
		t.Errorf("old form = %v", got)
	}
	// Without tv-search and movie-search, only search.
	plain := mustParse(t, strings.Replace(minimal, "    tv-search: [q, season, ep, tvdbid]\n    movie-search: [q, imdbid]\n", "", 1))
	if pc := plain.SourceCaps(); pc.TVSearch.Available || pc.MovieSearch.Available || !pc.Search.Available {
		t.Errorf("modes: %+v", pc)
	}
}

func TestIsSecret(t *testing.T) {
	secret := []Setting{{Name: "password", Type: "password"}, {Name: "cookie", Type: "text"}, {Name: "apikey", Type: "text"},
		{Name: "passkey", Type: "text"}, {Name: "rsskey", Type: "text"}, {Name: "pid", Type: "text"}, {Name: "token", Type: "text"},
		// A name that does not say is a secret: a pin, a code, a word.
		{Name: "pin", Type: "text"}, {Name: "2facode", Type: "text"}, {Name: "staffpass", Type: "text"}, {Name: "csrf_token", Type: "text"},
		{Name: "phrase", Type: "text"}, {Name: "username", Type: "password"}}
	plain := []Setting{{Name: "username", Type: "text"}, {Name: "User", Type: "text"}, {Name: "email", Type: "text"},
		{Name: "api-url", Type: "text"}, {Name: "apiurl", Type: "text"}, {Name: "uploader", Type: "text"}, {Name: "sub_lang", Type: "text"},
		{Name: "sort", Type: "select"}, {Name: "freeleech", Type: "checkbox"}, {Name: "apikey", Type: "checkbox"}, {Name: "info_key", Type: "info"}}
	for _, s := range secret {
		if !IsSecret(s) {
			t.Errorf("%+v is not secret", s)
		}
	}
	for _, s := range plain {
		if IsSecret(s) {
			t.Errorf("%+v is secret", s)
		}
	}
}
