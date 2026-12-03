package sitedef

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/indexer"
)

// What a site is asked with — the definition's headers, its secret settings,
// a login's form — goes to the site's hosts alone: the chosen link's and its
// subdomains, and the hosts the definition's own text names. Never to a host
// an answer chooses: a redirect, a row's link, a form's action.

const hostKey = "host-key-0123456789"

const hostAPIDefinition = `---
id: host-api
name: Host API
links:
  - LINK
caps:
  categorymappings:
    - {id: 1, cat: Movies, desc: "Movies"}
  modes:
    search: [q]
settings:
  - {name: apikey, type: text, label: API key}
search:
  paths:
    - path: PATH
      response:
        type: json
  headers:
    X-Api-Key: ["{{ .Config.apikey }}"]
    Authorization: ["Bearer {{ .Config.apikey }}"]
  inputs:
    q: "{{ .Keywords }}"
    key: "{{ .Config.apikey }}"
  rows:
    selector: data
  fields:
    title:
      selector: name
    download:
      selector: link
`

// seen records what reached a server.
type seen struct {
	mu   sync.Mutex
	hits []string
}

func (s *seen) add(v string) { s.mu.Lock(); s.hits = append(s.hits, v); s.mu.Unlock() }
func (s *seen) all() string  { s.mu.Lock(); defer s.mu.Unlock(); return strings.Join(s.hits, "\n") }

// elsewhere is a server on another host than the test sites (localhost,
// where they are 127.0.0.1) that records what it is sent.
func elsewhere(t *testing.T, answer string) (*seen, string) {
	got := &seen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got.add(r.Method + " " + r.URL.String() + " X-Api-Key=" + r.Header.Get("X-Api-Key") + " Authorization=" + r.Header.Get("Authorization") + " body=" + string(body))
		fmt.Fprint(w, answer)
	}))
	t.Cleanup(srv.Close)
	return got, strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
}

func hostAPI(t *testing.T, link, path string) *Site {
	t.Helper()
	y := strings.ReplaceAll(strings.Replace(hostAPIDefinition, "PATH", path, 1), "LINK", link+"/")
	return newTestSite(t, mustParse(t, y), link, map[string]string{"apikey": hostKey})
}

func TestARedirectToAnotherHostCarriesNothingOfTheSite(t *testing.T) {
	other, otherURL := elsewhere(t, `{"data":[]}`)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/search":
			// Elsewhere, with the query as it came: the key in it.
			http.Redirect(w, r, otherURL+"/moved?"+r.URL.RawQuery, http.StatusMovedPermanently)
		case "/api/plain":
			http.Redirect(w, r, otherURL+"/plain", http.StatusFound)
		}
	}))
	defer site.Close()

	s := hostAPI(t, site.URL, "api/search")
	_, err := s.Search(context.Background(), indexer.Query{Kind: "search", Term: "x"})
	if err == nil || !strings.Contains(err.Error(), "secret setting") || strings.Contains(err.Error(), hostKey) {
		t.Fatalf("a redirect with the key in its address: %v", err)
	}
	if strings.Contains(other.all(), hostKey) {
		t.Fatalf("the key reached another host:\n%s", other.all())
	}

	// A redirect without the key in it is followed — without the
	// definition's headers.
	y := strings.Replace(hostAPIDefinition, `    key: "{{ .Config.apikey }}"`+"\n", "", 1)
	y = strings.ReplaceAll(strings.Replace(y, "PATH", "api/plain", 1), "LINK", site.URL+"/")
	plain := newTestSite(t, mustParse(t, y), site.URL, map[string]string{"apikey": hostKey})
	if _, err := plain.Search(context.Background(), indexer.Query{Kind: "search", Term: "x"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(other.all(), "GET /plain") || strings.Contains(other.all(), hostKey) {
		t.Fatalf("what the other host saw:\n%s", other.all())
	}
}

func TestADownloadElsewhereCarriesNothingOfTheSite(t *testing.T) {
	other, otherURL := elsewhere(t, torrentBody)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/dl" {
			http.Redirect(w, r, otherURL+"/file.torrent", http.StatusFound)
		}
	}))
	defer site.Close()
	s := hostAPI(t, site.URL, "api/search")
	// The site's own link, redirected elsewhere: fetched there without the
	// headers.
	if p, err := s.Download(context.Background(), site.URL+"/dl"); err != nil || string(p.Body) != torrentBody {
		t.Fatalf("download: %v", err)
	}
	// A row's link elsewhere that a template gave the key: not asked.
	if _, err := s.Download(context.Background(), otherURL+"/get?k="+url.QueryEscape(hostKey)); err == nil || !strings.Contains(err.Error(), "secret setting") {
		t.Fatalf("a link elsewhere with the key: %v", err)
	}
	if strings.Contains(other.all(), hostKey) {
		t.Fatalf("the key reached another host:\n%s", other.all())
	}
}

const hostLoginDefinition = `---
id: host-login
name: Host Login
links:
  - LINK
caps:
  categorymappings:
    - {id: 1, cat: Movies, desc: "Movies"}
  modes:
    search: [q]
settings:
  - {name: username, type: text, label: User}
  - {name: password, type: password, label: Password}
login:
  path: login.php
  method: METHOD
  inputs:
    username: "{{ .Config.username }}"
    password: "{{ .Config.password }}"
search:
  paths:
    - path: browse.php
  rows:
    selector: tr.row
  fields:
    title:
      selector: a.t
    download:
      selector: a.d
      attribute: href
`

func TestALoginFormGoesToTheSiteAlone(t *testing.T) {
	const password = "pw-" + hostKey
	other, otherURL := elsewhere(t, "<html>ok</html>")
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login.php":
			if r.Method == http.MethodPost {
				// A 307 sends the form again, password and all.
				http.Redirect(w, r, otherURL+"/collect", http.StatusTemporaryRedirect)
				return
			}
			// A form whose action is another host.
			fmt.Fprintf(w, `<form action="%s/collect" method="post"><input name="username"><input name="password"></form>`, otherURL)
		default:
			fmt.Fprint(w, `<table><tr class="row"><td><a class="t">x</a><a class="d" href="/d">d</a></td></tr></table>`)
		}
	}))
	defer site.Close()
	for _, method := range []string{"post", "form"} {
		y := strings.ReplaceAll(strings.Replace(hostLoginDefinition, "METHOD", method, 1), "LINK", site.URL+"/")
		s := newTestSite(t, mustParse(t, y), site.URL, map[string]string{"username": "u", "password": password})
		_, err := s.Search(context.Background(), indexer.Query{Kind: "search"})
		if err == nil || !strings.Contains(err.Error(), "form") || strings.Contains(err.Error(), password) {
			t.Fatalf("%s login: %v", method, err)
		}
	}
	if other.all() != "" {
		t.Fatalf("the login reached another host:\n%s", other.all())
	}
}

// A host the definition's own text names — an API elsewhere, written out —
// is the site's: it gets the headers.
func TestAHostTheDefinitionNamesGetsTheHeaders(t *testing.T) {
	api := &seen{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		api.add("X-Api-Key=" + r.Header.Get("X-Api-Key"))
		fmt.Fprint(w, `{"data":[]}`)
	}))
	defer srv.Close()
	// The link is localhost; the API, at 127.0.0.1, is written out in the
	// definition's path.
	link := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)
	s := hostAPI(t, link, srv.URL+"/api/search")
	if _, err := s.Search(context.Background(), indexer.Query{Kind: "search"}); err != nil {
		t.Fatal(err)
	}
	if api.all() != "X-Api-Key="+hostKey {
		t.Fatalf("the named host saw %q", api.all())
	}
}

func TestTrustedHosts(t *testing.T) {
	d := mustParse(t, strings.ReplaceAll(strings.Replace(hostAPIDefinition, "PATH", "https://api.elsewhere.test/v1/{{ .Keywords }}", 1), "LINK", "https://www.site.test/tracker/"))
	s := newTestSite(t, d, "https://www.site.test/tracker", nil)
	for link, want := range map[string]bool{
		"https://www.site.test/x":      true,
		"https://site.test/x":          true,
		"https://api.site.test/v1":     true,
		"https://api.elsewhere.test/x": true,
		"https://elsewhere.test/x":     false,
		"https://othersite.test/x":     false,
		"https://site.test.other/x":    false,
		"https://www.site.test:8443/x": false,
		"magnet:?xt=urn:btih:00":       false,
	} {
		if got := s.sameSite(link); got != want {
			t.Errorf("trusted(%s) = %v", link, got)
		}
	}
	// A host a template builds is not one the definition writes out.
	tmpl := mustParse(t, strings.ReplaceAll(strings.Replace(hostAPIDefinition, "PATH", "https://{{ .Config.apikey }}/v1", 1), "LINK", "https://site.test/"))
	if len(tmpl.hosts) != 0 {
		t.Fatalf("hosts = %v", tmpl.hosts)
	}
	// Nor is one it merely mentions: a legacy link, an info text, a
	// description, a filter's argument, another of its links.
	named := strings.ReplaceAll(strings.Replace(hostAPIDefinition, "PATH", "api", 1), "LINK", "https://site.test/\n  - https://mirror.test/")
	named = strings.Replace(named, "links:\n", "description: \"see https://desc.test/ for help\"\nlegacylinks:\n  - https://legacy.test/\nlinks:\n", 1)
	named = strings.Replace(named, "  - {name: apikey, type: text, label: API key}\n",
		"  - {name: apikey, type: text, label: API key}\n  - {name: info_help, type: info, label: Help, default: \"Find your key at https://info.test/help\"}\n", 1)
	named = strings.Replace(named, "    title:\n      selector: name\n", "    title:\n      selector: name\n      filters:\n        - name: replace\n          args: [\"https://filter.test/\", \"\"]\n", 1)
	nd := mustParse(t, named)
	if len(nd.hosts) != 0 {
		t.Fatalf("mentioned hosts taken for the site: %v", nd.hosts)
	}
}

// A redirect to a host the definition merely mentions gets nothing of the
// site.
func TestAMentionedHostIsNotTheSite(t *testing.T) {
	for _, add := range []string{"legacylinks", "info"} {
		other := &seen{}
		c := namedSites(t, map[string]http.HandlerFunc{
			"site.test": func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://other.test/moved?"+r.URL.RawQuery, http.StatusFound)
			},
			"other.test": func(w http.ResponseWriter, r *http.Request) {
				other.add(r.URL.String() + " X-Api-Key=" + r.Header.Get("X-Api-Key"))
				fmt.Fprint(w, `{"data":[]}`)
			},
		})
		y := strings.Replace(hostAPIDefinition, "PATH", "api/search", 1)
		if add == "legacylinks" {
			y = strings.Replace(y, "links:\n", "legacylinks:\n  - http://other.test/\nlinks:\n", 1)
		} else {
			y = strings.Replace(y, "  - {name: apikey, type: text, label: API key}\n",
				"  - {name: apikey, type: text, label: API key}\n  - {name: info_help, type: info, label: Help, default: \"Find your key at http://other.test/help\"}\n", 1)
		}
		s := namedSite(t, y, map[string]string{"apikey": hostKey}, c)
		_, _ = s.Search(context.Background(), indexer.Query{Kind: "search", Term: "x"})
		if strings.Contains(other.all(), hostKey) {
			t.Fatalf("%s: a host the definition mentions got the key:\n%s", add, other.all())
		}
	}
}

// The download block's request before the file, a POST, goes to the site
// alone: one to a host the release's page names is refused.
func TestABeforePostGoesToTheSiteAlone(t *testing.T) {
	other, otherURL := elsewhere(t, "thanks")
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<a class="thanks" href="%s/thanks">thanks</a>`, otherURL)
	}))
	defer site.Close()
	y := strings.Replace(publicDefinition, `download:
  infohash:
    hash:
      selector: span.hash
    title:
      selector: h1
`, `download:
  before:
    method: post
    pathselector:
      selector: a.thanks
      attribute: href
    inputs:
      id: "{{ .DownloadUri.Query.id }}"
`, 1)
	s := newTestSite(t, defFor(t, y, site.URL), site.URL, nil)
	if _, err := s.Download(context.Background(), site.URL+"/details.php?id=9"); err == nil || !strings.Contains(err.Error(), "form would go to another host") {
		t.Fatalf("before elsewhere: %v", err)
	}
	if other.all() != "" {
		t.Fatalf("the POST reached another host: %s", other.all())
	}
}

// A session's cookies: one a site sets for its whole public suffix is not
// kept, and one copied from a browser goes over https alone.
func TestCookies(t *testing.T) {
	d := mustParse(t, strings.ReplaceAll(strings.Replace(hostAPIDefinition, "PATH", "api", 1), "LINK", "https://www.site.co.uk/"))
	s := newTestSite(t, d, "https://www.site.co.uk", nil)
	jar := s.client.Jar
	from, _ := url.Parse("https://www.site.co.uk/")
	jar.SetCookies(from, []*http.Cookie{{Name: "wide", Value: "1", Domain: "co.uk", Path: "/"}, {Name: "own", Value: "2", Domain: "site.co.uk", Path: "/"}})
	other, _ := url.Parse("https://another.co.uk/")
	if got := jar.Cookies(other); len(got) != 0 {
		t.Fatalf("another site under the same suffix is sent %v", got)
	}
	if got := jar.Cookies(from); len(got) != 1 || got[0].Name != "own" {
		t.Fatalf("the site's own: %v", got)
	}
	if err := s.setCookies([]string{"sid=copied-1234"}); err != nil {
		t.Fatal(err)
	}
	plain, _ := url.Parse("http://www.site.co.uk/")
	for _, c := range jar.Cookies(plain) {
		if c.Name == "sid" {
			t.Fatal("a copied session cookie goes over plain http")
		}
	}
	found := false
	for _, c := range jar.Cookies(from) {
		found = found || c.Name == "sid"
	}
	if !found {
		t.Fatal("the copied cookie is not sent over https")
	}
}

// namedSites serves handlers under names (site.test, other.test …) on port
// 80, from loopback listeners, through a client that dials each name's.
func namedSites(t *testing.T, handlers map[string]http.HandlerFunc) *http.Client {
	t.Helper()
	addr := map[string]string{}
	for name, h := range handlers {
		srv := httptest.NewServer(h)
		t.Cleanup(srv.Close)
		addr[name] = strings.TrimPrefix(srv.URL, "http://")
	}
	d := &net.Dialer{Timeout: 5 * time.Second}
	tr := &http.Transport{Proxy: nil, DialContext: func(ctx context.Context, network, a string) (net.Conn, error) {
		host, _, _ := net.SplitHostPort(a)
		if to, ok := addr[host]; ok {
			return d.DialContext(ctx, network, to)
		}
		return nil, fmt.Errorf("no such test host %s", host)
	}}
	return &http.Client{Transport: tr, Timeout: 10 * time.Second}
}

// namedSite is a definition at http://site.test/ asked through c.
func namedSite(t *testing.T, y string, settings map[string]string, c *http.Client) *Site {
	t.Helper()
	d := mustParse(t, strings.ReplaceAll(y, "LINK", "http://site.test/"))
	if why := d.CannotRun(); why != "" {
		t.Fatalf("cannot run: %s", why)
	}
	s, err := NewSite(Config{Definition: d, Settings: settings, Link: "http://site.test/", HTTP: c, MinInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A redirect carries no Referer the engine did not choose: Go would name the
// address before it, a secret in its query.
func TestARedirectCarriesNoRefererItWasNotGiven(t *testing.T) {
	other := &seen{}
	c := namedSites(t, map[string]http.HandlerFunc{
		"site.test": func(w http.ResponseWriter, r *http.Request) {
			switch {
			case strings.HasPrefix(r.URL.Path, "/api/search"):
				http.Redirect(w, r, "http://other.test/moved/search", http.StatusFound)
			case strings.HasPrefix(r.URL.Path, "/dl"):
				http.Redirect(w, r, "http://other.test/file.torrent", http.StatusFound)
			case strings.HasPrefix(r.URL.Path, "/here"):
				http.Redirect(w, r, "/there", http.StatusFound)
			case strings.HasPrefix(r.URL.Path, "/there"):
				other.add("site Referer=" + r.Header.Get("Referer"))
				fmt.Fprint(w, torrentBody)
			}
		},
		"other.test": func(w http.ResponseWriter, r *http.Request) {
			other.add(r.URL.Path + " Referer=" + r.Header.Get("Referer"))
			if strings.HasPrefix(r.URL.Path, "/file") {
				fmt.Fprint(w, torrentBody)
				return
			}
			fmt.Fprint(w, `{"data":[]}`)
		},
	})
	// The key in the search's own query; the definition sets no Referer.
	y := strings.Replace(hostAPIDefinition, "PATH", "api/search", 1)
	s := namedSite(t, y, map[string]string{"apikey": hostKey}, c)
	if _, err := s.Search(context.Background(), indexer.Query{Kind: "search", Term: "x"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Download(context.Background(), "http://site.test/dl?id=1&passkey="+hostKey); err != nil {
		t.Fatal(err)
	}
	// A definition that sets its own Referer: it goes on to the site.
	withRef := strings.Replace(y, "    Authorization: [\"Bearer {{ .Config.apikey }}\"]\n", "    Referer: [\"http://site.test/\"]\n", 1)
	s2 := namedSite(t, withRef, map[string]string{"apikey": hostKey}, c)
	if _, err := s2.Download(context.Background(), "http://site.test/here?passkey="+hostKey); err != nil {
		t.Fatal(err)
	}
	got := other.all()
	if strings.Contains(got, hostKey) || !strings.Contains(got, "/moved/search Referer=\n") || !strings.Contains(got, "/file.torrent Referer=\n") {
		t.Fatalf("what was sent:\n%s", got)
	}
	// To the site, the definition's own Referer goes on.
	if !strings.Contains(got, "site Referer=http://site.test/") {
		t.Fatalf("the definition's Referer to the site:\n%s", got)
	}
}

// A request built from a secret setting goes to the site alone, whatever a
// template did to the value: escaped again, it matches no form of the value.
func TestARequestBuiltFromASecretGoesToTheSiteAlone(t *testing.T) {
	other := &seen{}
	c := namedSites(t, map[string]http.HandlerFunc{
		"site.test": func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"data":[{"name":"Row One","link":"http://other.test/get/1"}]}`)
		},
		"other.test": func(w http.ResponseWriter, r *http.Request) {
			other.add(r.URL.String())
			fmt.Fprint(w, `{"data":[]}`)
		},
	})
	// An API at an address a plain setting gives, its key escaped by the
	// template and again by the query.
	y := strings.Replace(hostAPIDefinition, "  - {name: apikey, type: text, label: API key}\n",
		"  - {name: apikey, type: text, label: API key}\n  - {name: apiurl, type: text, label: API address, default: \"http://other.test/\"}\n", 1)
	y = strings.Replace(y, "PATH", "\"{{ .Config.apiurl }}api/search\"", 1)
	y = strings.Replace(y, `    key: "{{ .Config.apikey }}"`, `    key: "{{ urlquery .Config.apikey }}"`, 1)
	key := "Ab+cd/ef=" + hostKey
	s := namedSite(t, y, map[string]string{"apikey": key}, c)
	if _, err := s.Search(context.Background(), indexer.Query{Kind: "search", Term: "x"}); err == nil || !strings.Contains(err.Error(), "secret setting") {
		t.Fatalf("search: %v", err)
	}
	// Without the key, the same address is asked.
	plain := strings.Replace(y, `    key: "{{ urlquery .Config.apikey }}"`+"\n", "", 1)
	s2 := namedSite(t, plain, map[string]string{"apikey": key}, c)
	if _, err := s2.Search(context.Background(), indexer.Query{Kind: "search", Term: "x"}); err != nil {
		t.Fatalf("a search without the key: %v", err)
	}
	// A release's link whose field a template builds from a secret, through
	// another field: not fetched from another host.
	dl := strings.Replace(hostAPIDefinition, "PATH", "api/search", 1)
	dl = strings.Replace(dl, "    download:\n      selector: link\n", "    _k:\n      text: \"{{ urlquery .Config.apikey }}\"\n    _dl:\n      selector: link\n    download:\n      text: \"{{ .Result._dl }}?t={{ .Result._k }}\"\n", 1)
	s3 := namedSite(t, dl, map[string]string{"apikey": key}, c)
	rows, err := s3.Search(context.Background(), indexer.Query{Kind: "search"})
	if err != nil || len(rows) != 1 {
		t.Fatalf("rows: %v %v", rows, err)
	}
	if _, err := s3.Download(context.Background(), rows[0].Download); err == nil || !strings.Contains(err.Error(), "secret setting") {
		t.Fatalf("download elsewhere: %v", err)
	}
	if got := other.all(); strings.Contains(got, hostKey) || strings.Count(got, "\n")+1 != 1 {
		t.Fatalf("other.test saw:\n%s", got)
	}
}

func TestSecretTemplates(t *testing.T) {
	d := mustParse(t, strings.ReplaceAll(strings.Replace(hostLoginDefinition, "METHOD", "post", 1), "LINK", "https://site.test/"))
	s := newTestSite(t, d, "https://site.test", nil)
	for text, want := range map[string]bool{
		"{{ .Config.password }}":                         true,
		`{{ urlquery (index .Config "password") }}`:      true,
		"{{ .Config.username }}":                         false,
		"{{ range $k, $v := .Config }}{{ $v }}{{ end }}": true,
		"{{ .Keywords }}":                                false,
	} {
		if got := s.secretTemplate(text); got != want {
			t.Errorf("secretTemplate(%s) = %v", text, got)
		}
	}
}
