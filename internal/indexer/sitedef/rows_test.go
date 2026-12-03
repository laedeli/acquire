package sitedef

import (
	"encoding/json"
	"net/url"
	"strings"
	"testing"
	"time"
)

const page = `<html><body>
<div id="stats">Total: 3 results</div>
<table id="list">
<tr class="head"><td colspan="5"><b>Added 29.11.2026</b></td></tr>
<tr class="row free">
  <td><a href="browse.php?cat=2"><img alt="TV"></a></td>
  <td><a class="title" href="details.php?id=11">A Show S01E02 1080p <span class="tag">NEW</span></a></td>
  <td><a class="dl" href="download.php?id=11">get</a> <a href="magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&amp;dn=x">m</a></td>
  <td class="size">1.5&nbsp;GB</td><td class="s">12</td><td class="l">3</td>
</tr>
<tr class="row">
  <td><a href="browse.php?cat=1"><img alt="Movie"></a></td>
  <td><a class="title" href="details.php?id=12">A Movie 2024 2160p</a></td>
  <td><a class="dl" href="/download.php?id=12">get</a></td>
  <td class="size">40 GiB</td><td class="s"></td><td class="l">1,204</td>
</tr>
</table></body></html>`

func TestHTMLValues(t *testing.T) {
	d, err := parseHTML([]byte(page))
	if err != nil {
		t.Fatal(err)
	}
	rows, err := htmlRows(d, Rows{Selector: "tr.row"}, testVars())
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows: %d %v", len(rows), err)
	}
	row := rows[0]
	cases := []struct {
		name string
		b    Selector
		want string
		ok   bool
	}{
		{"text", Selector{Selector: "a.title"}, "A Show S01E02 1080p NEW", true},
		{"remove", Selector{Selector: "a.title", Remove: "span"}, "A Show S01E02 1080p", true},
		{"attribute", Selector{Selector: "a.dl", Attribute: "href"}, "download.php?id=11", true},
		{"attribute, any case", Selector{Selector: "a.dl", Attribute: "HREF"}, "download.php?id=11", true},
		{"missing attribute", Selector{Selector: "a.dl", Attribute: "title"}, "", false},
		{"nth-child", Selector{Selector: "td:nth-child(5)"}, "12", true},
		{"no-break space", Selector{Selector: "td.size"}, "1.5 GB", true},
		{"contains", Selector{Selector: `td:contains("GB")`}, "1.5 GB", true},
		{"contains unquoted", Selector{Selector: `a:contains(1080p NEW)`}, "A Show S01E02 1080p NEW", true},
		{"has", Selector{Selector: `td:has(img[alt="TV"])`}, "", true},
		{"not found", Selector{Selector: "td.nothing"}, "", false},
		{"optional default", Selector{Selector: "td.nothing", Optional: true, Default: Scalar{Set: true, Value: "0"}}, "0", true},
		{"default template", Selector{Selector: "td.nothing", Default: Scalar{Set: true, Value: "{{ .Result.files }} file"}}, "1 file", true},
		{"text template", Selector{Text: Scalar{Set: true, Value: "{{ .Config.sort }}"}}, "seeders", true},
		{"case", Selector{Case: Pairs{{"tr.vip", "2"}, {"tr.free", "0"}, {"*", "1"}}}, "0", true},
		{"case on a descendant", Selector{Case: Pairs{{"span.tag", "new"}, {"*", "old"}}}, "new", true},
		{"case fallback", Selector{Case: Pairs{{"tr.vip", "2"}, {"*", "{{ .True }}"}}}, "True", true},
		{"case no match", Selector{Case: Pairs{{"tr.vip", "2"}}}, "", false},
		{":root reads the document", Selector{Selector: ":root div#stats"}, "Total: 3 results", true},
		{":root alone", Selector{Selector: ":root", Filters: []Filter{{Name: "regexp", Args: []string{`Total: (\d+)`}}}}, "3", true},
		{":scope", Selector{Selector: ":scope > td.s"}, "12", true},
		{"filters", Selector{Selector: "a.dl", Attribute: "href", Filters: []Filter{{Name: "querystring", Args: []string{"id"}}}}, "11", true},
	}
	for _, c := range cases {
		got, ok, err := htmlValue(row, &c.b, testVars())
		if err != nil {
			t.Errorf("%s: %v", c.name, err)
			continue
		}
		if ok != c.ok || got != c.want {
			t.Errorf("%s = %q, %v; want %q, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	// remove read a copy: the row still holds its tag.
	if got, _, _ := htmlValue(row, &Selector{Selector: "span.tag"}, testVars()); got != "NEW" {
		t.Errorf("remove changed the row: %q", got)
	}
}

func TestReadRowAndRelease(t *testing.T) {
	def := mustParse(t, strings.Replace(minimal, `  fields:
    title:
      selector: a.title
    download:
      selector: a.dl
      attribute: href
    size:
      text: 1 GB
    seeders:
      text: 1
`, `  fields:
    category:
      selector: td a[href*="cat="]
      attribute: href
      filters:
        - name: querystring
          args: cat
    title_raw:
      selector: a.title
      remove: span
    title:
      text: "{{ .Result.title_raw }} GROUP"
    details:
      selector: a.title
      attribute: href
    download:
      selector: a.dl
      attribute: href
    magnet:
      selector: a[href^="magnet:"]
      attribute: href
      optional: true
    size:
      selector: td.size
    seeders:
      selector: td.s
    leechers:
      selector: td.l
    date:
      text: "2026-11-30 12:00 +01:00"
      filters:
        - name: dateparse
          args: "yyyy-MM-dd HH:mm zzz"
    downloadvolumefactor:
      case:
        tr.free: 0
        "*": 1
    imdbid:
      text: tt0012345
    description|append:
      text: " more"
`, 1))
	if def.CannotRun() != "" {
		t.Fatal(def.CannotRun())
	}
	d, _ := parseHTML([]byte(page))
	rows, _ := htmlRows(d, def.Search.Rows, testVars())
	base, _ := url.Parse("https://site.test/tracker/")
	v := testVars().withResult()
	r, err := def.readRow(func(b *Selector, v *Vars) (string, bool, error) { return htmlValue(rows[0], b, v) }, v, base)
	if err != nil {
		t.Fatal(err)
	}
	if r.Title != "A Show S01E02 1080p GROUP" || r.Details != "https://site.test/tracker/details.php?id=11" ||
		r.Download != "https://site.test/tracker/download.php?id=11" || r.Size != 1610612736 || r.Seeders != 12 ||
		r.Leechers != 3 || r.DownloadFactor != 0 || r.IMDBID != "tt0012345" || r.Description != " more" ||
		len(r.Categories) != 1 || r.Categories[0] != 5040 || !r.Date.Equal(time.Date(2026, 11, 30, 11, 0, 0, 0, time.UTC)) ||
		!strings.HasPrefix(r.Magnet, "magnet:?xt=urn:btih:0123") {
		t.Fatalf("row: %+v", r)
	}
	if v.Result["title_raw"] != "A Show S01E02 1080p" {
		t.Fatalf("result vars: %v", v.Result)
	}
	rel := r.Release(7, "example")
	if rel.Protocol != "torrent" || rel.IndexerID != 7 || rel.Indexer != "example" || rel.Peers != 15 ||
		rel.GUID != r.Details || rel.InfoHash != "0123456789abcdef0123456789abcdef01234567" || rel.Source() != r.Magnet {
		t.Fatalf("release: %+v", rel)
	}
	// The second row: an absolute path, an empty seeders cell, thousands.
	r2, err := def.readRow(func(b *Selector, v *Vars) (string, bool, error) { return htmlValue(rows[1], b, v) }, testVars().withResult(), base)
	if err != nil {
		t.Fatal(err)
	}
	if r2.Download != "https://site.test/download.php?id=12" || r2.Seeders != 0 || r2.Leechers != 1204 || r2.DownloadFactor != 1 ||
		r2.Magnet != "" || r2.Categories[0] != 2040 || r2.Size != 40<<30 {
		t.Fatalf("row 2: %+v", r2)
	}
	// A field that finds nothing is empty, optional or not: the row stands.
	missing := *def
	missing.Search.Fields = append(append(Fields(nil), def.Search.Fields...), NamedSelector{Name: "grabs", Block: Selector{Selector: "td.none"}})
	if r, err := missing.readRow(func(b *Selector, v *Vars) (string, bool, error) { return htmlValue(rows[0], b, v) }, testVars().withResult(), base); err != nil || r.Grabs != 0 || r.Seeders != 12 {
		t.Fatalf("a field that found nothing: %+v %v", r, err)
	}
	// A row without its title is no release, and says why.
	untitled := *def
	untitled.Search.Fields = append(Fields(nil), def.Search.Fields...)
	for i := range untitled.Search.Fields {
		if untitled.Search.Fields[i].Name == "title" {
			untitled.Search.Fields[i].Block = Selector{Selector: "td.none"}
		}
	}
	_, err = untitled.readRow(func(b *Selector, v *Vars) (string, bool, error) { return htmlValue(rows[0], b, v) }, testVars().withResult(), base)
	if err == nil || err.Error() != "no title: field title: its selector matched nothing" {
		t.Fatalf("a row without its title: %v", err)
	}
}

func TestRowsAfterAndDateHeaders(t *testing.T) {
	const twoLine = `<table>
<tr class="date"><td>Torrents added 28.11.2026</td></tr>
<tr class="a"><td><a class="t">First</a></td></tr><tr class="b"><td class="s">5</td></tr>
<tr class="date"><td>Torrents added 29.11.2026</td></tr>
<tr class="a"><td><a class="t">Second</a></td></tr><tr class="b"><td class="s">7</td></tr>
</table>`
	d, _ := parseHTML([]byte(twoLine))
	rows, err := htmlRows(d, Rows{Selector: "tr.a, tr.b", After: 1}, testVars())
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows: %d %v", len(rows), err)
	}
	if got, _, _ := htmlValue(rows[1], &Selector{Selector: "td.s"}, testVars()); got != "7" {
		t.Fatalf("joined row reads %q", got)
	}
	hdr := &Selector{Selector: "tr.date td", Filters: []Filter{{Name: "replace", Args: []string{"Torrents added ", ""}}, {Name: "dateparse", Args: []string{"dd.MM.yyyy"}}}}
	dates := dateHeaders(rows, hdr, testVars())
	if at, ok := dates[rows[1]]; !ok || !at.Equal(time.Date(2026, 11, 29, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("date header: %v %v", at, ok)
	}
	if at, ok := dates[rows[0]]; !ok || at.Day() != 28 {
		t.Fatalf("first date header: %v %v", at, ok)
	}
}

func TestXML(t *testing.T) {
	const feed = `<?xml version="1.0" encoding="UTF-8"?>
<rss xmlns:tv="urn:x"><channel>
<item><title>Feed Item S02E03</title><tv:raw_title>Feed Item S02E03 720p</tv:raw_title><link>https://site.test/get/5</link>
<pubDate>Mon, 30 Nov 2026 12:00:00 +0000</pubDate><enclosure url="https://site.test/f/5.torrent" length="99"/></item>
</channel></rss>`
	d, err := parseXML([]byte(feed))
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := htmlRows(d, Rows{Selector: "rss > channel > item"}, testVars())
	if len(rows) != 1 {
		t.Fatalf("rows: %d", len(rows))
	}
	for sel, want := range map[string]string{"raw_title": "Feed Item S02E03 720p", "pubDate": "Mon, 30 Nov 2026 12:00:00 +0000", "link": "https://site.test/get/5"} {
		if got, ok, err := htmlValue(rows[0], &Selector{Selector: sel}, testVars()); !ok || err != nil || got != want {
			t.Errorf("%s = %q %v %v", sel, got, ok, err)
		}
	}
	if got, _, _ := htmlValue(rows[0], &Selector{Selector: "enclosure", Attribute: "url"}, testVars()); got != "https://site.test/f/5.torrent" {
		t.Errorf("enclosure = %q", got)
	}
	if _, err := parseXML([]byte("<<<")); err == nil {
		t.Error("nonsense read as XML")
	}
}

const jsonAnswer = `{"meta":{"total":2},"data":[
 {"id":"1","attributes":{"name":"One","size":1073741824,"seeders":4,"leechers":1,"created_at":"2026-10-18T00:34:50.000000Z",
  "internal":true,"files":[{"name":"one.mkv"}],"genres":["Drama","Comedy"],"promo":{"factor":"0.5"},"imdb":12345,"nothing":null}},
 {"id":"2","attributes":{"name":"Two","size":"2 GB","seeders":0,"leechers":0,"created_at":"2026-10-18 01:02:03",
  "internal":false,"files":[],"genres":[],"promo":{"factor":"1"}}}
],"movies":[{"title":"Film","year":2024,"torrents":[{"q":"720p","hash":"a"},{"q":"1080p","hash":"b"}]},{"title":"Bare"}]}`

func parseJSONDoc(t *testing.T, s string) any {
	t.Helper()
	var root any
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	if err := dec.Decode(&root); err != nil {
		t.Fatal(err)
	}
	return root
}

func TestJSONRowsAndValues(t *testing.T) {
	root := parseJSONDoc(t, jsonAnswer)
	rows, err := jsonRows(root, Rows{Selector: "data", Attribute: "attributes"}, testVars())
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows: %d %v", len(rows), err)
	}
	r := rows[0]
	cases := map[string]string{
		"name":             "One",
		"size":             "1073741824",
		"files[0].name":    "one.mkv",
		"promo.factor":     "0.5",
		"internal":         "True",
		"created_at":       "10/18/2026 00:34:50", // as the format's original reader printed a time
		"genres":           `["Drama","Comedy"]`,
		"..id":             "1",
		"nothing":          "",
		"$.meta.total":     "",
		"name:contains(n)": "One",
	}
	for sel, want := range cases {
		got, ok, err := jsonValue(r.tok, r.parent, &Selector{Selector: sel}, testVars())
		if err != nil {
			t.Errorf("%s: %v", sel, err)
			continue
		}
		if sel == "$.meta.total" {
			// $ is the row itself, not the answer.
			if ok {
				t.Errorf("$ read the answer from a row: %q", got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("%s = %q %v, want %q", sel, got, ok, want)
		}
	}
	if _, ok, _ := jsonValue(r.tok, r.parent, &Selector{Selector: "name:contains(zzz)"}, testVars()); ok {
		t.Error("a filter that drops the value kept it")
	}
	if _, ok, _ := jsonValue(r.tok, r.parent, &Selector{Selector: "missing.key"}, testVars()); ok {
		t.Error("a missing key was found")
	}
	got, _, _ := jsonValue(r.tok, r.parent, &Selector{Selector: "internal", Case: Pairs{{"False", "{{ .False }}"}, {"True", "{{ .True }}"}}}, testVars())
	if got != "True" {
		t.Errorf("case = %q", got)
	}
	got, _, _ = jsonValue(r.tok, r.parent, &Selector{Selector: "genres", Filters: []Filter{{Name: "jsonjoinarray", Args: []string{"$", ", "}}}}, testVars())
	if got != "Drama, Comedy" {
		t.Errorf("jsonjoinarray = %q", got)
	}

	// Filters on the rows: :not, :has, :contains.
	kept, _ := jsonRows(root, Rows{Selector: "data:not(attributes.promo.factor:contains(1))"}, testVars())
	if len(kept) != 1 {
		t.Errorf(":not kept %d", len(kept))
	}
	kept, _ = jsonRows(root, Rows{Selector: "data:has(attributes.files[0])"}, testVars())
	if len(kept) != 1 {
		t.Errorf(":has kept %d", len(kept))
	}
	// rows.multiple: a row per item, its parent's keys by ..; a row
	// without the attribute is no result.
	multi, _ := jsonRows(root, Rows{Selector: "movies", Attribute: "torrents", Multiple: true}, testVars())
	if len(multi) != 2 {
		t.Fatalf("multiple: %d", len(multi))
	}
	if got, _, _ := jsonValue(multi[1].tok, multi[1].parent, &Selector{Selector: "..title"}, testVars()); got != "Film" {
		t.Errorf("..title = %q", got)
	}
	if got, _, _ := jsonValue(multi[1].tok, multi[1].parent, &Selector{Selector: "q"}, testVars()); got != "1080p" {
		t.Errorf("q = %q", got)
	}
	// The root as rows, and an index from it.
	arr := parseJSONDoc(t, `[{"id":5},{"id":6}]`)
	if rs, _ := jsonRows(arr, Rows{Selector: "$"}, testVars()); len(rs) != 2 {
		t.Errorf("$ rows: %d", len(rs))
	}
	if v, ok := jsonPath(arr, nil, "$[1].id"); !ok || jsonText(v) != "6" {
		t.Errorf("$[1].id = %v %v", v, ok)
	}
	if _, err := parseJSONSel("data:wiggle(x)"); err == nil {
		t.Error("an unknown JSON filter parsed")
	}
	if _, err := parseJSONSel("data:not(x"); err == nil {
		t.Error("an unclosed JSON filter parsed")
	}
}

func TestAndMatch(t *testing.T) {
	if !andMatch("Some.Show.S01E02.1080p", "some show S01E02", 0) {
		t.Error("every word is there")
	}
	if andMatch("Some.Show.S01E03", "some show S01E02", 0) {
		t.Error("a word is missing")
	}
	if !andMatch("Some.Show.S01E03", "some show S01E02", 9) {
		t.Error("the limit reads the first characters only")
	}
	if !andMatch("anything", "", 0) {
		t.Error("no keywords drop nothing")
	}
}
