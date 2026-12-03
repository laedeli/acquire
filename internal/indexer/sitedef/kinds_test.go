package sitedef

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/indexer"
)

// Only a login the site refuses explicitly is about the settings. A refused
// or missing release file is that release's; a refused search, a login page
// that is not one, a maintenance page back the source off.

func TestAReleaseFileFailureIsTheReleases(t *testing.T) {
	ts, srv := newTracker(t)
	trackerURL, _ := url.Parse(srv.URL)
	proxy := httputil.NewSingleHostReverseProxy(trackerURL)
	special := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/limit":
			http.Error(w, "You have reached your download limit for today", http.StatusForbidden)
		case "/blocked":
			w.WriteHeader(http.StatusForbidden)
			fmt.Fprint(w, "<html><title>Access Denied</title>Request blocked. Reference #18.abc</html>")
		case "/gone":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<html><body>Torrent not found.</body></html>")
		case "/missing":
			http.NotFound(w, r)
		case "/wait":
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><head><title>One moment, please...</title></head><body><script>/* check */</script></body></html>`)
		case "/magnet":
			fmt.Fprint(w, "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567")
		default:
			proxy.ServeHTTP(w, r)
		}
	}))
	defer special.Close()
	// The tracker, with special answers on paths of its own.
	site := newTestSite(t, defFor(t, trackerDefinition, special.URL), special.URL, trackerSettings())
	ctx := context.Background()
	if _, err := site.Search(ctx, indexer.Query{Kind: "search"}); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]indexer.Kind{
		"/limit": indexer.KindOther, "/blocked": indexer.KindOther, "/gone": indexer.KindOther, "/missing": indexer.KindOther,
		"/wait": indexer.KindUnavailable,
	} {
		_, err := site.Download(ctx, special.URL+path)
		if err == nil || indexer.KindOf(err) != want {
			t.Errorf("%s: %v (kind %v), want kind %v", path, err, indexer.KindOf(err), want)
		}
	}
	if p, err := site.Download(ctx, special.URL+"/magnet"); err != nil || !strings.HasPrefix(p.Magnet, "magnet:?") {
		t.Errorf("a magnet as the answer: %+v %v", p, err)
	}
	if ts.logins != 1 {
		t.Fatalf("a release's failure logged in again: %d logins", ts.logins)
	}
}

func TestARefusedSearchBacksOff(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "Forbidden", http.StatusForbidden)
	}))
	defer srv.Close()
	site := newTestSite(t, defFor(t, publicDefinition, srv.URL), srv.URL, nil)
	_, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
	if indexer.KindOf(err) != indexer.KindUnavailable || !strings.Contains(err.Error(), "HTTP 403") {
		t.Fatalf("a 403 on a search: %v (kind %v)", err, indexer.KindOf(err))
	}
}

func TestALoginPageThatIsNoneBacksOff(t *testing.T) {
	for name, page := range map[string]string{
		"interstitial": `<html><head><title>One moment, please...</title></head><body><script>/* js check */</script></body></html>`,
		"no form":      `<html><body>We are changing things. Back soon.</body></html>`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { fmt.Fprint(w, page) }))
		y := strings.Replace(hostLoginDefinition, "METHOD", "form", 1)
		site := newTestSite(t, defFor(t, y, srv.URL), srv.URL, map[string]string{"username": "u", "password": "p-secret-1"})
		for i := 0; i < 4; i++ {
			_, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
			if indexer.KindOf(err) != indexer.KindUnavailable || strings.HasPrefix(err.Error(), LoginFailed) {
				t.Fatalf("%s, try %d: %v (kind %v)", name, i+1, err, indexer.KindOf(err))
			}
		}
		srv.Close()
	}
}

// A release file answered with the login page logs in again once, and is
// then fetched.
func TestAFileAnsweredWithTheLoginPageLogsInAgain(t *testing.T) {
	ts, srv := newTracker(t)
	site := newTestSite(t, defFor(t, trackerDefinition, srv.URL), srv.URL, trackerSettings())
	ctx := context.Background()
	if _, err := site.Search(ctx, indexer.Query{Kind: "search"}); err != nil {
		t.Fatal(err)
	}
	ts.mu.Lock()
	ts.sessions = map[string]bool{}
	ts.mu.Unlock()
	p, err := site.Download(ctx, srv.URL+"/download.php?id=1&passkey="+testPasskey)
	if err != nil || string(p.Body) != torrentBody || ts.logins != 2 {
		t.Fatalf("download: %v, %d logins", err, ts.logins)
	}
}

// A release's guid is its page when the definition reads one, else a hash —
// never its download link, which may carry the passkey.
func TestAGuidIsNeverTheDownloadLink(t *testing.T) {
	r := Row{Title: "x", Download: "https://site.test/download.php?id=1&passkey=" + testPasskey}
	rel := r.Release(1, "site")
	if strings.Contains(rel.GUID, testPasskey) || len(rel.GUID) != 64 || strings.Contains(rel.GUID, "download") {
		t.Fatalf("guid = %q", rel.GUID)
	}
	if again := r.Release(1, "site"); again.GUID != rel.GUID {
		t.Fatal("the same row has two guids")
	}
	r.Details = "https://site.test/details.php?id=1"
	if rel := r.Release(1, "site"); rel.GUID != r.Details || rel.Details != r.Details {
		t.Fatalf("with details: %+v", rel)
	}
	m := Row{Title: "x", Magnet: "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&tr=https%3A%2F%2Ft.test%2F" + testPasskey}
	if rel := m.Release(1, "site"); strings.Contains(rel.GUID, testPasskey) || strings.Contains(rel.GUID, "magnet") {
		t.Fatalf("magnet guid = %q", rel.GUID)
	}
}
