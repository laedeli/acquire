package sitedef

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/laedeli/acquire/internal/indexer"
)

// ── what a row cannot do without ───────────────────────────────────────────

// A JSON answer whose rows lack a field that is not optional: the rows stand,
// the field empty; only a row without a title, or without anything to fetch,
// is no release.
const jsonRowsDefinition = `---
id: synthetic-json-rows
name: Synthetic JSON Rows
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
    - path: api/list
      response:
        type: json
  rows:
    selector: items
  fields:
    category:
      text: 1
    title:
      selector: name
    details:
      selector: page
    infohash:
      selector: hash
    description:
      selector: tag.locale.en
    poster:
      selector: cover
    grabs:
      selector: downloads
    size:
      selector: size
      optional: true
      default: 0 B
    seeders:
      selector: seeders
`

func TestAJSONRowStandsByWhatItCannotDoWithout(t *testing.T) {
	answer := `{"items":[
 {"name":"First Item 01","page":"/item/1","hash":"1111111111111111111111111111111111111111","tag":{"locale":{"en":"Anime"}},"size":"1 GB","seeders":3,"downloads":7},
 {"name":"Second Item 02","hash":"2222222222222222222222222222222222222222","tag":{"locale":{}},"seeders":1},
 {"name":"Third Item 03","hash":"3333333333333333333333333333333333333333","seeders":0},
 {"hash":"4444444444444444444444444444444444444444","seeders":9},
 {"name":"Nothing To Fetch 05","seeders":9}
]}`
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		fmt.Fprint(w, answer)
	}))
	defer srv.Close()
	site := newTestSite(t, defFor(t, jsonRowsDefinition, srv.URL), srv.URL, nil)
	rows, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
	if err != nil || titles(rows) != "First Item 01 | Second Item 02 | Third Item 03" {
		t.Fatalf("rows: %q %v", titles(rows), err)
	}
	if rows[0].Description != "Anime" || rows[0].Grabs != 7 || rows[0].Size != 1<<30 || rows[0].Details == "" {
		t.Errorf("the first row: %+v", rows[0])
	}
	if r := rows[1]; r.Description != "" || r.Grabs != 0 || r.Size != 0 || r.Details != "" || r.Seeders != 1 {
		t.Errorf("the second row: %+v", r)
	}
	if rel := rows[2].Release(1, "x"); rel.GUID != hashOf(rows[2].InfoHash) {
		t.Errorf("a row without its page: guid %q", rel.GUID)
	}

	// When no row has what it cannot do without, the search says why.
	mu.Lock()
	answer = `{"items":[{"hash":"4444444444444444444444444444444444444444"},{"hash":"5555555555555555555555555555555555555555"}]}`
	mu.Unlock()
	_, err = site.Search(context.Background(), indexer.Query{Kind: "search", Term: "again"})
	if err == nil || !strings.Contains(err.Error(), "2 row(s) found, none could be read: no title: field title: its selector matched nothing") {
		t.Fatalf("no titles: %v", err)
	}
}

// The rows of a page stand the same way: a field that finds nothing is empty.
func TestAPageRowStandsByWhatItCannotDoWithout(t *testing.T) {
	y := strings.NewReplacer("synthetic-json-rows", "synthetic-page-rows", "Synthetic JSON Rows", "Synthetic Page Rows",
		"    - path: api/list\n      response:\n        type: json\n", "    - path: list\n",
		"    selector: items\n", "    selector: tr.r\n",
		"selector: name\n", "selector: a.t\n",
		"    details:\n      selector: page\n", "    details:\n      selector: a.t\n      attribute: href\n",
		"selector: hash\n", "selector: td.h\n", "selector: tag.locale.en\n", "selector: td.tag\n",
		"selector: cover\n", "selector: img\n      attribute: src\n", "selector: downloads\n", "selector: td.g\n",
		"selector: size\n", "selector: td.size\n", "selector: seeders\n", "selector: td.s\n").Replace(jsonRowsDefinition)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<table>
<tr class="r"><td><a class="t" href="/item/1">First Item 01</a></td><td class="h">1111111111111111111111111111111111111111</td><td class="tag">Anime</td><td class="g">7</td><td class="s">3</td></tr>
<tr class="r"><td><a class="t">Second Item 02</a></td><td class="h">2222222222222222222222222222222222222222</td><td class="s">1</td></tr>
<tr class="r"><td class="h">4444444444444444444444444444444444444444</td><td class="s">9</td></tr>
<tr class="r"><td><a class="t">Nothing To Fetch 05</a></td><td class="s">9</td></tr>
</table>`)
	}))
	defer srv.Close()
	site := newTestSite(t, defFor(t, y, srv.URL), srv.URL, nil)
	rows, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
	if err != nil || titles(rows) != "First Item 01 | Second Item 02" {
		t.Fatalf("rows: %q %v", titles(rows), err)
	}
	if r := rows[1]; r.Description != "" || r.Grabs != 0 || r.Details != "" || r.Poster != "" || r.Seeders != 1 {
		t.Errorf("the second row: %+v", r)
	}
}
