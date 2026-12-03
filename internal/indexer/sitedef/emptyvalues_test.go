package sitedef

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/laedeli/acquire/internal/indexer"
)

// ── a filter on nothing ────────────────────────────────────────────────────

// Every filter leaves nothing as nothing, without an error; append and
// prepend add their text, and an expression that matches the empty value
// replaces it, as the format's reference has them.
func TestAFilterOnNothingLeavesNothing(t *testing.T) {
	fixedNow(t)
	args := map[string][]string{
		"querystring": {"id"}, "dateparse": {"yyyy/MM/dd HH:mm zzz"}, "timeparse": {"HH:mm"},
		"regexp": {`(\d+)`}, "re_replace": {`x`, "y"}, "split": {"|", "x"}, "replace": {"a", "b"},
		"trim": {}, "prepend": {"pre-"}, "append": {"-post"}, "diacritics": {"replace"},
		"jsonjoinarray": {"$.tags", ","}, "validate": {"a, b"},
	}
	want := map[string]string{"prepend": "pre-", "append": "-post"}
	for name := range filterNames {
		for _, in := range []string{"", "   "} {
			if in != "" && name != "dateparse" && name != "timeparse" && name != "timeago" && name != "reltime" &&
				name != "fuzzytime" && name != "jsonjoinarray" {
				continue
			}
			got, err := applyFilters(in, []Filter{{Name: name, Args: args[name]}}, testVars())
			w := want[name]
			if in != "" {
				w = ""
			}
			if err != nil || got != w {
				t.Errorf("%s on %q = %q, %v; want %q", name, in, got, err, w)
			}
		}
	}
	if got, err := applyFilters("", []Filter{{Name: "re_replace", Args: []string{"^$", "none"}}}, testVars()); err != nil || got != "none" {
		t.Errorf("an expression that matches nothing: %q, %v", got, err)
	}
}

// A date its layout does not read goes on as it was, for the date field to
// read as any date.
func TestADateTheLayoutDoesNotReadGoesOn(t *testing.T) {
	fixedNow(t)
	got, err := applyFilters("30 Nov 2026 10:00", []Filter{{Name: "dateparse", Args: []string{"yyyy-MM-dd HH:mm"}}}, testVars())
	if err != nil || got != "30 Nov 2026 10:00" {
		t.Fatalf("got %q, %v", got, err)
	}
}

// A date in two parts, the second for the rows the first is not on: a row
// without the first reads its date from the second.
const twoPartDateDefinition = `---
id: synthetic-two-part-date
name: Synthetic Two Part Date
links:
  - LINK
caps:
  categorymappings:
    - {id: 1, cat: TV/Anime, desc: "Anime"}
  modes:
    search: [q]
settings: []
search:
  paths:
    - path: list
  rows:
    selector: tr.r
  fields:
    category:
      text: 1
    title:
      selector: a.t
    magnet:
      selector: a.m
      attribute: href
    date_day:
      selector: td.when:contains("Today")
      optional: true
      filters:
        - name: fuzzytime
    date_stamp_raw:
      selector: td.stamp
      optional: true
      filters:
        - name: regexp
          args: "(\\d{4}/\\d{1,2}/\\d{1,2} \\d{1,2}:\\d{2})"
    date_stamp:
      text: "{{ if .Result.date_stamp_raw }}{{ .Result.date_stamp_raw }} +08:00{{ else }}{{ end }}"
      filters:
        - name: dateparse
          args: "yyyy/MM/dd HH:mm zzz"
    date:
      text: "{{ or .Result.date_stamp .Result.date_day }}"
    size:
      text: 1 GB
    seeders:
      text: 1
`

func TestARowWithoutAnOptionalPartKeepsItsDate(t *testing.T) {
	fixedNow(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<table>
<tr class="r"><td><a class="t">First Item 01</a><a class="m" href="magnet:?xt=urn:btih:1111111111111111111111111111111111111111">m</a></td><td class="stamp">2026/11/29 20:30</td></tr>
<tr class="r"><td class="when">Today 09:30</td><td><a class="t">Second Item 02</a><a class="m" href="magnet:?xt=urn:btih:2222222222222222222222222222222222222222">m</a></td></tr>
</table>`)
	}))
	defer srv.Close()
	site := newTestSite(t, defFor(t, twoPartDateDefinition, srv.URL), srv.URL, nil)
	rows, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows: %v %v", titles(rows), err)
	}
	if got := rows[0].Date.UTC().Format("2006-01-02T15:04"); got != "2026-11-29T12:30" {
		t.Errorf("the first row's date: %s", got)
	}
	if got := rows[1].Date.UTC().Format("2006-01-02T15:04"); got != "2026-11-30T09:30" {
		t.Errorf("the second row's date: %s", got)
	}
}
