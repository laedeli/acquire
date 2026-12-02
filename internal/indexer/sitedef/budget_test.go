package sitedef

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/indexer"
)

// One hostile or broken answer cannot hold a search: its size, its rows, the
// time its expressions take and the time it takes at all are bounded, and a
// fault in reading it is that source's error.

const regexDefinition = `---
id: regex-site
name: Regex Site
links:
  - LINK
caps:
  categorymappings:
    - {id: 1, cat: Movies, desc: "Movies"}
  modes:
    search: [q]
search:
  paths:
    - path: api
      response:
        type: json
  rows:
    selector: data
  fields:
    title:
      selector: name
      filters:
        - name: regexp
          args: "^(\\w+\\s?)+$"
    download:
      selector: link
`

// evilRows answers rows whose titles make an innocent expression backtrack.
func evilRows(t *testing.T, n int) string {
	evil := strings.Repeat("word ", 8) + strings.Repeat("a", 30) + "!"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var rows []string
		for i := 0; i < n; i++ {
			rows = append(rows, fmt.Sprintf(`{"name":%q,"link":"/d/%d"}`, evil, i))
		}
		fmt.Fprintf(w, `{"data":[%s]}`, strings.Join(rows, ","))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func TestExpressionsSpendABudgetPerSearch(t *testing.T) {
	link := evilRows(t, 8)
	site := newTestSite(t, defFor(t, regexDefinition, link), link, nil)
	start := time.Now()
	_, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
	if d := time.Since(start); d > regexBudget+2*regexTimeout {
		t.Fatalf("eight rows took %v, past the budget", d)
	}
	if err == nil {
		t.Fatal("rows read past a spent budget")
	}
	// A deadline stops it between fields, a match at most later.
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	start = time.Now()
	_, _ = site.Search(ctx, indexer.Query{Kind: "search"})
	if d := time.Since(start); d > 300*time.Millisecond+regexTimeout+500*time.Millisecond {
		t.Fatalf("a 300 ms search ran %v", d)
	}
}

// The runner answers by its deadline whatever the site's answer still costs.
func TestTheRunnerAnswersByItsDeadline(t *testing.T) {
	link := evilRows(t, 4)
	site := newTestSite(t, defFor(t, regexDefinition, link), link, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := Runner{Site: site, ID: 1, Name: "regex"}.Search(ctx, indexer.Query{Kind: "search"})
	if d := time.Since(start); d > 600*time.Millisecond {
		t.Fatalf("the runner answered after %v", d)
	}
	if indexer.KindOf(err) != indexer.KindUnavailable || !strings.Contains(err.Error(), "did not answer") {
		t.Fatalf("err = %v", err)
	}
}

func TestAnAnswerIsBoundedInSizeAndRows(t *testing.T) {
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/list" && r.URL.Query().Get("q") == "big" {
			fmt.Fprint(w, "<ul>"+strings.Repeat("x", 3<<20)+"</ul>")
			return
		}
		var b strings.Builder
		b.WriteString("<ul>")
		for i := 0; i < 1500; i++ {
			fmt.Fprintf(&b, `<li><a href="i/%d">Row %d</a></li>`, i, i)
		}
		b.WriteString("</ul>")
		fmt.Fprint(w, b.String())
	}))
	defer big.Close()
	y := strings.Replace(publicDefinition, "requestDelay: 0.2\n", "", 1)
	site := newTestSite(t, defFor(t, y, big.URL), big.URL, nil)
	rows, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
	if err != nil || len(rows) != maxRows {
		t.Fatalf("rows: %d %v", len(rows), err)
	}
	if _, err := site.Search(context.Background(), indexer.Query{Kind: "search", Term: "big"}); err == nil || !strings.Contains(err.Error(), "larger than 2 MiB") {
		t.Fatalf("a 3 MiB answer: %v", err)
	}
}

// Date headers are found in one pass: a thousand rows under one header,
// far below it, are read in a moment.
func TestDateHeadersInOnePass(t *testing.T) {
	var b strings.Builder
	b.WriteString(`<table><tr class="date"><td>Added 29.11.2026</td></tr>`)
	for i := 0; i < maxRows; i++ {
		b.WriteString(strings.Repeat(`<tr class="filler"><td><span>x</span></td></tr>`, 20))
		fmt.Fprintf(&b, `<tr class="row"><td><a>Row %d</a></td></tr>`, i)
	}
	b.WriteString("</table>")
	d, err := parseHTML([]byte(b.String()))
	if err != nil {
		t.Fatal(err)
	}
	rows, _ := htmlRows(d, Rows{Selector: "tr.row"}, testVars())
	hdr := &Selector{Selector: "tr.date td", Filters: []Filter{{Name: "replace", Args: []string{"Added ", ""}}, {Name: "dateparse", Args: []string{"dd.MM.yyyy"}}}}
	start := time.Now()
	dates := dateHeaders(rows, hdr, testVars())
	if el := time.Since(start); el > time.Second {
		t.Fatalf("date headers took %v", el)
	}
	if len(dates) != maxRows || dates[rows[maxRows-1]].Day() != 29 {
		t.Fatalf("dates: %d", len(dates))
	}
}

// A fault while running a definition is that call's error, not the
// process's: a site without its client panics inside, and says so.
func TestAFaultIsTheSourcesError(t *testing.T) {
	d := mustParse(t, strings.ReplaceAll(publicDefinition, "LINK", "https://site.test/"))
	link, _ := url.Parse("https://site.test/")
	broken := &Site{def: d, link: link, config: map[string]string{}, interval: time.Millisecond}
	if _, err := broken.Search(context.Background(), indexer.Query{Kind: "search"}); err == nil || !strings.Contains(err.Error(), "engine failed") {
		t.Fatalf("search: %v", err)
	}
	if _, err := broken.Download(context.Background(), "https://site.test/item/1"); err == nil || !strings.Contains(err.Error(), "engine failed") {
		t.Fatalf("download: %v", err)
	}
	if res := broken.Test(context.Background()); !strings.Contains(res.Error, "engine failed") {
		t.Fatalf("test: %+v", res)
	}
}

// A request that gives up while it waits its turn leaves no turn behind it:
// thirty that give up do not make the next one wait for them.
func TestPaceKeepsNoTurnOfAWaitGivenUp(t *testing.T) {
	const host = "pace-given-up.test"
	var wg sync.WaitGroup
	var notSent atomic.Int32
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
			defer cancel()
			if err := pace(ctx, host, 100*time.Millisecond); indexer.KindOf(err) == indexer.KindNotSent {
				notSent.Add(1)
			}
		}()
	}
	wg.Wait()
	if notSent.Load() == 0 {
		t.Fatal("thirty requests in 300 ms went at 100 ms apart")
	}
	start := time.Now()
	if err := pace(context.Background(), host, 100*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(start); d > 150*time.Millisecond {
		t.Fatalf("the next request waited %v for turns no request took", d)
	}
}

// A request waiting for another login of the site watches its own context.
func TestAWaitForALoginWatchesItsContext(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login.php" {
			<-release
		}
		fmt.Fprint(w, `<table></table>`)
	}))
	defer srv.Close()
	defer close(release)
	y := strings.ReplaceAll(strings.Replace(hostLoginDefinition, "METHOD", "post", 1), "LINK", srv.URL+"/")
	s := newTestSite(t, mustParse(t, y), srv.URL, map[string]string{"username": "u", "password": "p"})
	go func() { _, _ = s.Search(context.Background(), indexer.Query{Kind: "search"}) }()
	time.Sleep(50 * time.Millisecond)
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := s.Search(ctx, indexer.Query{Kind: "search"})
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Fatalf("a search waited %v on another's login", d)
	}
	if indexer.KindOf(err) != indexer.KindNotSent {
		t.Fatalf("err = %v", err)
	}
}
