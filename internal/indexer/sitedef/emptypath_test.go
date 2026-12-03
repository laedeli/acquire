package sitedef

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/indexer"
)

// A search path that renders to nothing without search words is the site's
// own page: the link itself, as the format's reference reads it. With words
// it is the path the template builds.
func TestAnEmptySearchPathIsTheSitesPage(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.RequestURI())
		fmt.Fprint(w, `<ul><li><a href="/dl/1.torrent" data-hash="0123456789abcdef0123456789abcdef01234567">Some.Show.S01E01.1080p</a></li></ul>`)
	}))
	defer srv.Close()
	y := strings.Replace(publicDefinition, "    - path: list\n", "    - path: \"{{ if .Keywords }}find?q={{ .Keywords }}{{ else }}{{ end }}\"\n", 1)
	if y == publicDefinition {
		t.Fatal("the test definition did not change")
	}
	site := newTestSite(t, defFor(t, y, srv.URL), srv.URL, nil)
	rows, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("without words: %d rows, %v", len(rows), err)
	}
	if _, err := site.Search(context.Background(), indexer.Query{Kind: "search", Term: "some show"}); err != nil {
		t.Fatalf("with words: %v", err)
	}
	if len(asked) != 2 || !strings.HasPrefix(asked[0], "/") || strings.HasPrefix(asked[0], "/find") || !strings.HasPrefix(asked[1], "/find?q=some") {
		t.Fatalf("asked %v; want the site's page, then /find?q=…", asked)
	}
}
