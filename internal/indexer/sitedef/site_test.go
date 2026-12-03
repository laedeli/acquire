package sitedef

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/text/encoding/htmlindex"

	"github.com/laedeli/acquire/internal/indexer"
	"github.com/laedeli/acquire/internal/release"
)

// A synthetic tracker: a login form with a token, a session cookie, a list
// of releases that only a session sees, release files only a session and the
// passkey fetch. Everything about it is made up for these tests.

const (
	testUser     = "alice"
	testPassword = "pw-Secret-4711"
	testPasskey  = "pk0123456789abcdef"
	testCookie   = "sid=preset-session"
	testAPIKey   = "api-key-7a7a7a7a"
	torrentBody  = "d8:announce19:http://tracker.test4:infod4:name4:teste"
)

type catalogRow struct {
	id      int
	cat     int
	title   string
	imdb    string
	size    string
	seeders int
}

var catalog = []catalogRow{
	{1, 2, "Sample Show S01E01 1080p WEB", "", "1.4 GB", 30},
	{2, 2, "Sample Show S01E02 1080p WEB", "", "1.5 GB", 25},
	{3, 2, "Sample Show S02E01 720p HDTV", "", "800 MB", 5},
	{4, 1, "Example Film 2024 2160p", "0012345", "40 GB", 50},
	{5, 3, "Tune Album 2020 FLAC", "", "500 MB", 2},
}

type trackerSite struct {
	mu        sync.Mutex
	sessions  map[string]bool
	logins    int
	thanks    int
	expireNow bool // the next search finds every session gone
	requests  []*http.Request
	queries   []url.Values
}

func newTracker(t *testing.T) (*trackerSite, *httptest.Server) {
	ts := &trackerSite{sessions: map[string]bool{"preset-session": true}}
	srv := httptest.NewServer(http.HandlerFunc(ts.serve))
	t.Cleanup(srv.Close)
	return ts, srv
}

func (ts *trackerSite) session(r *http.Request) bool {
	c, err := r.Cookie("sid")
	return err == nil && ts.sessions[c.Value]
}

func (ts *trackerSite) serve(w http.ResponseWriter, r *http.Request) {
	ts.mu.Lock()
	defer ts.mu.Unlock()
	_ = r.ParseForm()
	ts.requests = append(ts.requests, r)
	switch r.URL.Path {
	case "/login.php":
		fmt.Fprint(w, `<html><body><form id="login" action="takelogin.php" method="post">
<input type="hidden" name="token" value="tok-77"><input name="username"><input type="password" name="password">
<input type="checkbox" name="remember" value="yes" checked><input type="submit" value="go"></form></body></html>`)
	case "/takelogin.php":
		if r.Method != http.MethodPost || r.PostForm.Get("token") != "tok-77" || r.PostForm.Get("remember") != "yes" {
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		if r.PostForm.Get("username") != testUser || r.PostForm.Get("password") != testPassword {
			fmt.Fprintf(w, `<html><body><div class="error">Wrong password for %s: %s</div></body></html>`,
				r.PostForm.Get("username"), r.PostForm.Get("password"))
			return
		}
		ts.logins++
		sid := "s" + strconv.Itoa(ts.logins)
		ts.sessions[sid] = true
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: sid, Path: "/"})
		http.Redirect(w, r, "/index.php", http.StatusFound)
	case "/index.php":
		if ts.session(r) {
			fmt.Fprint(w, `<html><body><a href="logout.php">log out</a></body></html>`)
			return
		}
		fmt.Fprint(w, `<html><body><a href="login.php">log in</a></body></html>`)
	case "/browse.php":
		if ts.expireNow {
			ts.expireNow = false
			ts.sessions = map[string]bool{}
		}
		if !ts.session(r) {
			http.Redirect(w, r, "/login.php", http.StatusFound)
			return
		}
		ts.queries = append(ts.queries, r.Form)
		ts.list(w, r.Form)
	case "/download.php":
		if !ts.session(r) {
			http.Redirect(w, r, "/login.php", http.StatusFound)
			return
		}
		if r.Form.Get("passkey") != testPasskey {
			http.Error(w, "wrong passkey", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "application/x-bittorrent")
		w.Header().Set("Content-Disposition", `attachment; filename="release-`+r.Form.Get("id")+`.torrent"`)
		fmt.Fprint(w, torrentBody)
	default:
		http.NotFound(w, r)
	}
}

// list answers a search: rows whose title holds every word asked for, of the
// categories asked for, by IMDb id when one is asked, three at a time from
// the offset.
func (ts *trackerSite) list(w http.ResponseWriter, f url.Values) {
	var rows []catalogRow
	words := strings.Fields(strings.ToLower(f.Get("q")))
	for _, c := range catalog {
		if f.Get("c"+strconv.Itoa(c.cat)) == "" && hasCats(f) {
			continue
		}
		if imdb := f.Get("imdb"); imdb != "" && imdb != c.imdb {
			continue
		}
		keep := true
		for _, w := range words {
			keep = keep && strings.Contains(strings.ToLower(c.title), w)
		}
		if keep {
			rows = append(rows, c)
		}
	}
	off, _ := strconv.Atoi(f.Get("offset"))
	if off > len(rows) {
		off = len(rows)
	}
	rows = rows[off:min(off+3, len(rows))]
	var b strings.Builder
	b.WriteString(`<html><body><a href="logout.php">log out</a><table id="list"><tr class="head"><td>cat</td><td>name</td></tr>`)
	for _, c := range rows {
		fmt.Fprintf(&b, `<tr class="row%s"><td><a href="browse.php?cat=%d">c</a></td><td><a class="title" href="details.php?id=%d">%s</a></td>
<td><a class="dl" href="download.php?id=%d">dl</a></td><td class="size">%s</td><td class="s">%d</td><td class="l">1</td>
<td class="added">2026-11-%02d 12:00</td><td class="imdb">%s</td></tr>`,
			map[bool]string{true: " free", false: ""}[c.id == 2], c.cat, c.id, c.title, c.id, c.size, c.seeders, 20+c.id, c.imdb)
	}
	b.WriteString(`</table></body></html>`)
	fmt.Fprint(w, b.String())
}

func hasCats(f url.Values) bool {
	for k := range f {
		if len(k) == 2 && k[0] == 'c' {
			return true
		}
	}
	return false
}

// trackerDefinition is the synthetic tracker's definition: a form login with
// a token read off the login page, a passkey in the release's link, typed
// searches, a page further by .Query.Offset.
const trackerDefinition = `---
id: synthetic-tracker
name: Synthetic Tracker
description: a made-up tracker for tests
language: en-US
type: private
encoding: UTF-8
links:
  - LINK
caps:
  categorymappings:
    - {id: 1, cat: Movies/HD, desc: "Movies"}
    - {id: 2, cat: TV/HD, desc: "TV"}
    - {id: 3, cat: Audio, desc: "Music"}
  modes:
    search: [q]
    tv-search: [q, season, ep]
    movie-search: [q, imdbid]
settings:
  - {name: username, type: text, label: Username}
  - {name: password, type: password, label: Password}
  - {name: passkey, type: text, label: Passkey}
  - name: sort
    type: select
    label: Sort
    default: added
    options:
      added: newest first
      seeders: most seeded first
  - {name: freeleech, type: checkbox, label: Free only, default: false}
  - {name: info_note, type: info, label: Note, default: "Keep your ratio up."}
login:
  path: login.php
  method: form
  form: form#login
  inputs:
    username: "{{ .Config.username }}"
    password: "{{ .Config.password }}"
  selectorinputs:
    token:
      selector: input[name="token"]
      attribute: value
  error:
    - selector: div.error
  test:
    path: index.php
    selector: a[href="logout.php"]
search:
  paths:
    - path: browse.php
  inputs:
    $raw: "{{ range .Categories }}c{{.}}=1&{{end}}"
    q: "{{ .Keywords }}"
    imdb: "{{ .Query.IMDBIDShort }}"
    sort: "{{ .Config.sort }}"
    free: "{{ if .Config.freeleech }}1{{ else }}{{ end }}"
    offset: "{{ .Query.Offset }}"
  keywordsfilters:
    - name: re_replace
      args: ["\\.", " "]
  rows:
    selector: table#list tr.row
    filters:
      - name: andmatch
  fields:
    category:
      selector: a[href*="cat="]
      attribute: href
      filters:
        - name: querystring
          args: cat
    title:
      selector: a.title
    details:
      selector: a.title
      attribute: href
    _dl:
      selector: a.dl
      attribute: href
    download:
      text: "{{ .Result._dl }}&passkey={{ .Config.passkey }}"
    size:
      selector: td.size
    seeders:
      selector: td.s
    leechers:
      selector: td.l
    date:
      selector: td.added
      filters:
        - name: append
          args: " +00:00"
        - name: dateparse
          args: "yyyy-MM-dd HH:mm zzz"
    imdbid:
      selector: td.imdb
      optional: true
    downloadvolumefactor:
      case:
        tr.free: 0
        "*": 1
    uploadvolumefactor:
      text: 1
`

func defFor(t *testing.T, y, link string) *Definition {
	t.Helper()
	return mustParse(t, strings.ReplaceAll(y, "LINK", link+"/"))
}

func newTestSite(t *testing.T, d *Definition, link string, settings map[string]string) *Site {
	t.Helper()
	s, err := NewSite(Config{Definition: d, Settings: settings, Link: link + "/", MinInterval: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func trackerSettings() map[string]string {
	return map[string]string{"username": testUser, "password": testPassword, "passkey": testPasskey, "sort": "seeders", "freeleech": "false"}
}

func titles(rows []Row) string {
	var out []string
	for _, r := range rows {
		out = append(out, r.Title)
	}
	return strings.Join(out, " | ")
}

func TestTrackerLogsInSearchesAndFetchesWithItsSession(t *testing.T) {
	ts, srv := newTracker(t)
	site := newTestSite(t, defFor(t, trackerDefinition, srv.URL), srv.URL, trackerSettings())
	ctx := context.Background()

	// A free-text search: the login first, then the list.
	rows, err := site.Search(ctx, indexer.Query{Kind: "search", Term: "Sample.Show", Cats: []int{5000}})
	if err != nil {
		t.Fatal(err)
	}
	if ts.logins != 1 || !site.LoggedIn() {
		t.Fatalf("logins = %d", ts.logins)
	}
	if got := titles(rows); got != "Sample Show S01E01 1080p WEB | Sample Show S01E02 1080p WEB | Sample Show S02E01 720p HDTV" {
		t.Fatalf("rows: %s", got)
	}
	q := ts.queries[0]
	if q.Get("q") != "Sample Show" || q.Get("c2") != "1" || q.Get("c1") != "" || q.Get("sort") != "seeders" || q.Has("free") {
		t.Fatalf("the search asked %v", q)
	}
	r := rows[1]
	if r.Download != srv.URL+"/download.php?id=2&passkey="+testPasskey || r.Details != srv.URL+"/details.php?id=2" ||
		r.Size != 1610612736 || r.Seeders != 25 || r.Leechers != 1 || r.DownloadFactor != 0 ||
		!r.Date.Equal(time.Date(2026, 11, 22, 12, 0, 0, 0, time.UTC)) || r.Categories[0] != 5040 {
		t.Fatalf("row: %+v", r)
	}
	// The passkey never shows.
	if red := site.Redact(r.Download); strings.Contains(red, testPasskey) || !strings.Contains(red, "passkey=…") {
		t.Fatalf("redacted: %s", red)
	}

	// The release file, fetched with the session.
	p, err := site.Download(ctx, r.Download)
	if err != nil {
		t.Fatal(err)
	}
	if string(p.Body) != torrentBody || p.Name != "release-2.torrent" || p.Magnet != "" {
		t.Fatalf("payload: %+v", p)
	}
	last := ts.requests[len(ts.requests)-1]
	if c, err := last.Cookie("sid"); err != nil || c.Value != "s1" {
		t.Fatalf("the download went without the session: %v", err)
	}
	if ts.logins != 1 {
		t.Fatalf("the download logged in again: %d", ts.logins)
	}
}

func TestTrackerTypedSearches(t *testing.T) {
	ts, srv := newTracker(t)
	site := newTestSite(t, defFor(t, trackerDefinition, srv.URL), srv.URL, trackerSettings())
	ctx := context.Background()
	season, ep := 1, 2

	rows, err := site.Search(ctx, indexer.Query{Kind: "tvsearch", Term: "Sample Show", Season: &season, Episode: &ep, Cats: []int{5000}})
	if err != nil || titles(rows) != "Sample Show S01E02 1080p WEB" {
		t.Fatalf("tv-search: %s %v", titles(rows), err)
	}
	if q := ts.queries[len(ts.queries)-1]; q.Get("q") != "Sample Show S01E02" {
		t.Fatalf("tv-search asked %v", q)
	}
	rows, err = site.Search(ctx, indexer.Query{Kind: "movie", IMDBID: "tt0012345", Cats: []int{2000}})
	if err != nil || titles(rows) != "Example Film 2024 2160p" {
		t.Fatalf("movie-search: %s %v", titles(rows), err)
	}
	if q := ts.queries[len(ts.queries)-1]; q.Get("imdb") != "0012345" || q.Get("q") != "" || q.Get("c1") != "1" {
		t.Fatalf("movie-search asked %v", q)
	}
	if rows[0].IMDBID != "tt0012345" {
		t.Fatalf("imdb: %+v", rows[0])
	}
	// No keywords: the newest of every category.
	rows, err = site.Search(ctx, indexer.Query{Kind: "search"})
	if err != nil || len(rows) != 3 {
		t.Fatalf("no keywords: %s %v", titles(rows), err)
	}
	// The caps say what the modes are.
	if c := site.Definition().SourceCaps(); !c.AcceptsSeasonEp() || !c.AcceptsMovieIMDBID() || c.AcceptsTVDBID() {
		t.Fatalf("caps: %+v", c)
	}
}

func TestTrackerPagesByOffset(t *testing.T) {
	ts, srv := newTracker(t)
	site := newTestSite(t, defFor(t, trackerDefinition, srv.URL), srv.URL, trackerSettings())
	ctx := context.Background()
	first, err := site.Search(ctx, indexer.Query{Kind: "search", Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	second, err := site.Search(ctx, indexer.Query{Kind: "search", Limit: 3, Offset: 3})
	if err != nil {
		t.Fatal(err)
	}
	if titles(first) != "Sample Show S01E01 1080p WEB | Sample Show S01E02 1080p WEB | Sample Show S02E01 720p HDTV" ||
		titles(second) != "Example Film 2024 2160p | Tune Album 2020 FLAC" {
		t.Fatalf("pages: %s // %s", titles(first), titles(second))
	}
	if ts.queries[1].Get("offset") != "3" {
		t.Fatalf("offset asked: %v", ts.queries[1])
	}
	// A definition that names no offset has no later page, and asks nothing.
	unpaged := strings.Replace(trackerDefinition, "    offset: \"{{ .Query.Offset }}\"\n", "", 1)
	s2 := newTestSite(t, defFor(t, unpaged, srv.URL), srv.URL, trackerSettings())
	before := len(ts.requests)
	rows, err := s2.Search(ctx, indexer.Query{Kind: "search", Offset: 3})
	if err != nil || len(rows) != 0 || len(ts.requests) != before {
		t.Fatalf("an unpaged definition asked for page two: %d rows, %d requests, %v", len(rows), len(ts.requests)-before, err)
	}
}

func TestTrackerLogsInAgainWhenTheSessionIsGone(t *testing.T) {
	ts, srv := newTracker(t)
	site := newTestSite(t, defFor(t, trackerDefinition, srv.URL), srv.URL, trackerSettings())
	ctx := context.Background()
	if _, err := site.Search(ctx, indexer.Query{Kind: "search"}); err != nil {
		t.Fatal(err)
	}
	ts.mu.Lock()
	ts.expireNow = true
	ts.mu.Unlock()
	rows, err := site.Search(ctx, indexer.Query{Kind: "search", Term: "Tune"})
	if err != nil || titles(rows) != "Tune Album 2020 FLAC" {
		t.Fatalf("after the session went: %s %v", titles(rows), err)
	}
	if ts.logins != 2 {
		t.Fatalf("logins = %d, want 2", ts.logins)
	}
	// A download answered as logged out logs in again too.
	ts.mu.Lock()
	ts.sessions = map[string]bool{}
	ts.mu.Unlock()
	p, err := site.Download(ctx, srv.URL+"/download.php?id=5&passkey="+testPasskey)
	if err != nil || string(p.Body) != torrentBody || ts.logins != 3 {
		t.Fatalf("download after the session went: %v, logins %d", err, ts.logins)
	}
}

func TestTrackerLoginFailureSaysWhatTheSiteSaidWithoutThePassword(t *testing.T) {
	ts, srv := newTracker(t)
	settings := trackerSettings()
	settings["password"] = "wrong-Password-99"
	c := newTestClock()
	site, err := NewSite(Config{Definition: defFor(t, trackerDefinition, srv.URL), Settings: settings, Link: srv.URL + "/", MinInterval: time.Millisecond, Now: c.now})
	if err != nil {
		t.Fatal(err)
	}
	// The first refusals back the source off; the third in a row, an hour
	// after the first, turns it off, naming the settings to check.
	for i := 1; i <= 3; i++ {
		if i > 1 {
			c.add(30 * time.Minute)
		}
		_, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
		want := indexer.KindUnavailable
		if i == 3 {
			want = indexer.KindCredentials
		}
		if err == nil || indexer.KindOf(err) != want {
			t.Fatalf("login %d: %v (kind %v)", i, err, indexer.KindOf(err))
		}
		if !strings.HasPrefix(err.Error(), LoginFailed) || !strings.Contains(err.Error(), "Wrong password for alice") ||
			strings.Contains(err.Error(), "wrong-Password-99") {
			t.Fatalf("message: %s", err)
		}
		if i == 3 && !strings.Contains(err.Error(), "3 times in a row") || i == 3 && !strings.Contains(err.Error(), "check the settings username and password") {
			t.Fatalf("third: %s", err)
		}
	}
	if ts.logins != 0 || site.LoggedIn() {
		t.Fatal("logged in with a wrong password")
	}
	res := site.Test(context.Background())
	if res.Login != "failed" || res.Error == "" || strings.Contains(res.Message, "wrong-Password-99") {
		t.Fatalf("test: %+v", res)
	}
}

func TestTrackerTestSaysWhatHappened(t *testing.T) {
	_, srv := newTracker(t)
	site := newTestSite(t, defFor(t, trackerDefinition, srv.URL), srv.URL, trackerSettings())
	res := site.Test(context.Background())
	if res.Error != "" || res.Login != "logged in" || res.Rows != 3 || len(res.Titles) != 3 ||
		res.Message != "logged in; a search without keywords found 3 releases" {
		t.Fatalf("test: %+v", res)
	}
}

// The same tracker with a cookie copied from a browser.
func TestCookieLogin(t *testing.T) {
	ts, srv := newTracker(t)
	cookieDef := strings.Replace(trackerDefinition, `login:
  path: login.php
  method: form
  form: form#login
  inputs:
    username: "{{ .Config.username }}"
    password: "{{ .Config.password }}"
  selectorinputs:
    token:
      selector: input[name="token"]
      attribute: value
  error:
    - selector: div.error
`, `login:
  method: cookie
  inputs:
    cookie: "{{ .Config.cookie }}"
`, 1)
	cookieDef = strings.Replace(cookieDef, "  - {name: username, type: text, label: Username}\n", "  - {name: cookie, type: text, label: Cookie}\n  - {name: info_cookie, type: info_cookie}\n", 1)
	d := defFor(t, cookieDef, srv.URL)
	if d.CannotRun() != "" {
		t.Fatal(d.CannotRun())
	}
	site := newTestSite(t, d, srv.URL, map[string]string{"cookie": testCookie + "; lang=en", "passkey": testPasskey})
	rows, err := site.Search(context.Background(), indexer.Query{Kind: "search", Term: "Example"})
	if err != nil || titles(rows) != "Example Film 2024 2160p" || ts.logins != 0 {
		t.Fatalf("cookie search: %s %v", titles(rows), err)
	}
	// A cookie that opens no session fails the login, and says so.
	stale := newTestSite(t, d, srv.URL, map[string]string{"cookie": "sid=gone-cookie-value"})
	_, err = stale.Search(context.Background(), indexer.Query{Kind: "search"})
	if err == nil || !strings.Contains(err.Error(), "cookie does not open a session") || strings.Contains(err.Error(), "gone-cookie-value") {
		t.Fatalf("stale cookie: %v", err)
	}
}

// ── a JSON API with an API key ─────────────────────────────────────────────

const apiDefinition = `---
id: synthetic-api
name: Synthetic API
description: a made-up JSON API for tests
language: en-US
type: private
encoding: UTF-8
links:
  - LINK
caps:
  categorymappings:
    - {id: 1, cat: Movies, desc: "Movies"}
    - {id: 2, cat: TV, desc: "TV"}
  modes:
    search: [q]
    tv-search: [q, season, ep, tvdbid]
    movie-search: [q, imdbid]
settings:
  - {name: apikey, type: text, label: API key}
login:
  path: api/torrents
  method: get
  error:
    - selector: :root:contains("account disabled")
search:
  paths:
    - path: api/torrents
      response:
        type: json
  headers:
    Authorization: ["Bearer {{ .Config.apikey }}"]
  inputs:
    $raw: "{{ range .Categories }}&cat[]={{.}}{{end}}"
    name: "{{ .Keywords }}"
    tvdb: "{{ .Query.TVDBID }}"
    season: "{{ .Query.Season }}"
    episode: "{{ .Query.Ep }}"
  rows:
    selector: data
    attribute: attributes
    count:
      selector: meta.total
  fields:
    category:
      selector: category_id
    title:
      selector: name
    details:
      selector: details_link
    download:
      selector: download_link
    size:
      selector: size
    seeders:
      selector: seeders
    leechers:
      selector: leechers
    tvdbid:
      selector: tvdb_id
    _internal:
      selector: internal
      case:
        False: "{{ .False }}"
        True: "{{ .True }}"
    description:
      text: "{{ if .Result._internal }}internal{{ else }}external{{ end }}"
    date:
      selector: created_at
      filters:
        - name: append
          args: " +00:00"
        - name: dateparse
          args: "MM/dd/yyyy HH:mm:ss zzz"
`

func newAPI(t *testing.T) (*[]url.Values, *httptest.Server) {
	var asked []url.Values
	var mu sync.Mutex
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if r.Header.Get("Authorization") == "Bearer disabled-key-1111" {
			fmt.Fprint(w, `{"message":"account disabled"}`)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+testAPIKey {
			http.Error(w, `{"message":"Unauthenticated."}`, http.StatusUnauthorized)
			return
		}
		switch {
		case r.URL.Path == "/api/torrents":
			asked = append(asked, r.URL.Query())
			if r.URL.Query().Get("name") == "nothing" {
				fmt.Fprint(w, `{"data":[],"meta":{"total":0}}`)
				return
			}
			fmt.Fprintf(w, `{"data":[
 {"type":"torrent","id":"1","attributes":{"name":"Sample Show S03E04 2160p","category_id":2,"size":4294967296,"seeders":9,"leechers":2,
  "tvdb_id":81000,"internal":true,"created_at":"2026-11-30T08:15:00.000000Z","details_link":"%[1]s/torrents/1","download_link":"%[1]s/download/1.%[2]s"}},
 {"type":"torrent","id":"2","attributes":{"name":"Sample Show S03E05 2160p","category_id":2,"size":4294967296,"seeders":3,"leechers":0,
  "tvdb_id":81000,"internal":false,"created_at":"2026-11-30T09:15:00.000000Z","details_link":"%[1]s/torrents/2","download_link":"%[1]s/download/2.%[2]s"}}
],"meta":{"total":2}}`, srv.URL, testAPIKey)
		case strings.HasPrefix(r.URL.Path, "/download/"):
			if !strings.HasSuffix(r.URL.Path, "."+testAPIKey) {
				http.Error(w, "no", http.StatusForbidden)
				return
			}
			fmt.Fprint(w, torrentBody)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return &asked, srv
}

func TestJSONAPIWithAnAPIKey(t *testing.T) {
	asked, srv := newAPI(t)
	site := newTestSite(t, defFor(t, apiDefinition, srv.URL), srv.URL, map[string]string{"apikey": testAPIKey})
	ctx := context.Background()
	season, ep := 3, 4
	rows, err := site.Search(ctx, indexer.Query{Kind: "tvsearch", TVDBID: 81000, Season: &season, Episode: &ep, Cats: []int{5000}})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 2 {
		t.Fatalf("rows: %s", titles(rows))
	}
	q := (*asked)[len(*asked)-1]
	if q.Get("tvdb") != "81000" || q.Get("season") != "3" || q.Get("episode") != "4" || q.Get("name") != "S03E04" || q.Get("cat[]") != "2" {
		t.Fatalf("asked %v", q)
	}
	r := rows[0]
	if r.TVDBID != 81000 || r.Size != 4<<30 || r.Seeders != 9 || r.Description != "internal" || rows[1].Description != "external" ||
		!r.Date.Equal(time.Date(2026, 11, 30, 8, 15, 0, 0, time.UTC)) || r.Categories[0] != 5000 {
		t.Fatalf("row: %+v", r)
	}
	if red := site.Redact(r.Download); strings.Contains(red, testAPIKey) {
		t.Fatalf("the key shows: %s", red)
	}
	p, err := site.Download(ctx, r.Download)
	if err != nil || string(p.Body) != torrentBody {
		t.Fatalf("download: %v", err)
	}
	// The key in the definition's header goes to the site alone, never to a
	// file elsewhere.
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			http.Error(w, "a header reached another host", http.StatusTeapot)
			return
		}
		fmt.Fprint(w, torrentBody)
	}))
	defer other.Close()
	if p, err := site.Download(ctx, strings.Replace(other.URL, "127.0.0.1", "localhost", 1)+"/file.torrent"); err != nil || string(p.Body) != torrentBody {
		t.Fatalf("download elsewhere: %v", err)
	}
	// Nothing found is nothing, not an error.
	none, err := site.Search(ctx, indexer.Query{Kind: "search", Term: "nothing"})
	if err != nil || len(none) != 0 {
		t.Fatalf("nothing: %v %v", none, err)
	}
	// A key the API answers 401 backs the source off, however long: a
	// status says nothing the definition spells out.
	c := newTestClock()
	keyed := func(key string) *Site {
		s, err := NewSite(Config{Definition: defFor(t, apiDefinition, srv.URL), Settings: map[string]string{"apikey": key},
			Link: srv.URL + "/", MinInterval: time.Millisecond, Now: c.now})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	bad := keyed("wrong-key-0000")
	for i := 0; i < 4; i++ {
		_, err = bad.Search(ctx, indexer.Query{Kind: "search"})
		if indexer.KindOf(err) != indexer.KindUnavailable || !strings.Contains(err.Error(), "HTTP 401") || strings.Contains(err.Error(), "wrong-key-0000") {
			t.Fatalf("wrong key, try %d: %v", i+1, err)
		}
		c.add(30 * time.Minute)
	}
	// A key the API answers with the definition's error fails the login:
	// three times over an hour turn the source off.
	off := keyed("disabled-key-1111")
	for i := 0; i < 3; i++ {
		_, err = off.Search(ctx, indexer.Query{Kind: "search"})
		c.add(30 * time.Minute)
	}
	if indexer.KindOf(err) != indexer.KindCredentials || !strings.HasPrefix(err.Error(), LoginFailed) || strings.Contains(err.Error(), "disabled-key-1111") ||
		!strings.Contains(err.Error(), "check the setting apikey") {
		t.Fatalf("disabled key: %v", err)
	}
}

// ── what the engine refuses ────────────────────────────────────────────────

func TestCaptchaDefinitionCannotRunAndSaysSo(t *testing.T) {
	ts, srv := newTracker(t)
	y := strings.Replace(trackerDefinition, "  form: form#login\n", "  form: form#login\n  captcha:\n    type: image\n    selector: img.captcha\n    input: code\n", 1)
	d := defFor(t, y, srv.URL)
	if !strings.Contains(d.CannotRun(), "captcha") {
		t.Fatalf("cannot run = %q", d.CannotRun())
	}
	site := newTestSite(t, d, srv.URL, trackerSettings())
	_, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
	if err == nil || !strings.HasPrefix(err.Error(), "cannot run here: ") {
		t.Fatalf("search: %v", err)
	}
	if _, err := site.Download(context.Background(), srv.URL+"/download.php?id=1"); err == nil {
		t.Fatal("a definition that cannot run fetched a file")
	}
	if res := site.Test(context.Background()); !strings.HasPrefix(res.Message, "cannot run here: ") {
		t.Fatalf("test: %+v", res)
	}
	if len(ts.requests) != 0 {
		t.Fatalf("a definition that cannot run asked the site %d times", len(ts.requests))
	}
}

const publicDefinition = `---
id: synthetic-public
name: Synthetic Public
description: a made-up public site for tests
language: en-US
type: public
encoding: UTF-8
requestDelay: 0.2
links:
  - LINK
caps:
  categories:
    tv: TV
  modes:
    search: [q]
settings: []
search:
  paths:
    - path: list
  inputs:
    q: "{{ .Keywords }}"
  rows:
    selector: li
  fields:
    title:
      selector: a
    details:
      selector: a
      attribute: href
    download:
      selector: a
      attribute: href
    infohash:
      selector: a
      attribute: data-hash
      optional: true
    size:
      text: 1 GB
    seeders:
      text: 1
    category:
      text: tv
download:
  infohash:
    hash:
      selector: span.hash
    title:
      selector: h1
`

func TestBotChallengeBacksOffAndSaysSo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Server", "edge")
		w.WriteHeader(http.StatusServiceUnavailable)
		fmt.Fprint(w, `<html><head><title>Just a moment...</title></head><body><script src="/cdn-cgi/challenge-platform/x.js"></script></body></html>`)
	}))
	defer srv.Close()
	site := newTestSite(t, defFor(t, publicDefinition, srv.URL), srv.URL, nil)
	_, err := site.Search(context.Background(), indexer.Query{Kind: "search"})
	if indexer.KindOf(err) != indexer.KindUnavailable || !strings.Contains(err.Error(), "bot challenge") {
		t.Fatalf("challenge: %v (kind %v)", err, indexer.KindOf(err))
	}
	// A challenge marked in a header alone is one too.
	hdr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("cf-mitigated", "challenge")
		w.WriteHeader(http.StatusForbidden)
	}))
	defer hdr.Close()
	site2 := newTestSite(t, defFor(t, publicDefinition, hdr.URL), hdr.URL, nil)
	if _, err := site2.Search(context.Background(), indexer.Query{Kind: "search"}); !strings.Contains(fmt.Sprint(err), "bot challenge") {
		t.Fatalf("header challenge: %v", err)
	}
}

func TestMagnetFromAnInfoHashAndPacing(t *testing.T) {
	const hash = "0123456789ABCDEF0123456789ABCDEF01234567"
	var at []time.Time
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		at = append(at, time.Now())
		mu.Unlock()
		switch r.URL.Path {
		case "/list":
			fmt.Fprint(w, `<ul><li><a href="item/1">Plain Item One</a></li><li><a href="item/2" data-hash="`+hash+`">Hashed Item Two</a></li></ul>`)
		case "/item/1":
			fmt.Fprint(w, `<h1>Plain Item One</h1><span class="hash">`+hash+`</span>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	site := newTestSite(t, defFor(t, publicDefinition, srv.URL), srv.URL, nil)
	ctx := context.Background()
	rows, err := site.Search(ctx, indexer.Query{Kind: "search"})
	if err != nil || len(rows) != 2 {
		t.Fatalf("rows: %s %v", titles(rows), err)
	}
	// A row with an info hash and no file is a magnet without any fetch.
	if rows[1].InfoHash != strings.ToLower(hash) {
		t.Fatalf("infohash: %+v", rows[1])
	}
	hashed := rows[1]
	hashed.Download = ""
	rel := hashed.Release(3, "public")
	if src := rel.Source(); !strings.HasPrefix(src, "magnet:?") || !strings.Contains(src, strings.ToLower(hash)) || !strings.Contains(src, "Hashed+Item+Two") {
		t.Fatalf("source: %s", src)
	}
	// The download block's infohash: a magnet from the item's page.
	p, err := site.Download(ctx, rows[0].Download)
	if err != nil {
		t.Fatal(err)
	}
	if p.Magnet != "magnet:?dn=Plain+Item+One&xt=urn%3Abtih%3A"+strings.ToLower(hash) || p.Body != nil {
		t.Fatalf("magnet: %+v", p)
	}
	// requestDelay 0.2: the two requests were that far apart at least.
	if len(at) != 2 || at[1].Sub(at[0]) < 190*time.Millisecond {
		t.Fatalf("requests at %v", at)
	}
}

func TestDownloadBeforeAndSelectors(t *testing.T) {
	var thanked bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		switch r.URL.Path {
		case "/thanks.php":
			thanked = r.Method == http.MethodPost && r.PostForm.Get("id") == "9"
		case "/details.php":
			fmt.Fprint(w, `<a class="other" href="x">x</a><a class="real" href="files/9.torrent?k=1">file</a>`)
		case "/files/9.torrent":
			if !thanked {
				http.Error(w, "say thanks first", http.StatusForbidden)
				return
			}
			fmt.Fprint(w, torrentBody)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	y := strings.Replace(publicDefinition, `download:
  infohash:
    hash:
      selector: span.hash
    title:
      selector: h1
`, `download:
  before:
    path: thanks.php
    method: post
    inputs:
      id: "{{ .DownloadUri.Query.id }}"
  selectors:
    - selector: a.missing
      attribute: href
    - selector: a.real
      attribute: href
`, 1)
	site := newTestSite(t, defFor(t, y, srv.URL), srv.URL, nil)
	p, err := site.Download(context.Background(), srv.URL+"/details.php?id=9")
	if err != nil || string(p.Body) != torrentBody || !thanked {
		t.Fatalf("download: %v thanked %v", err, thanked)
	}
}

// One site failing never fails a search across sources.
func TestOneSiteFailingWhileAnotherAnswers(t *testing.T) {
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusInternalServerError)
	}))
	defer down.Close()
	_, srv := newTracker(t)
	good := newTestSite(t, defFor(t, trackerDefinition, srv.URL), srv.URL, trackerSettings())
	bad := newTestSite(t, defFor(t, publicDefinition, down.URL), down.URL, nil)
	sources := []indexer.Source{
		{ID: 1, Name: "down", Protocol: Protocol, Caps: bad.Definition().SourceCaps(), Runner: Runner{Site: bad, ID: 1, Name: "down"}},
		{ID: 2, Name: "up", Protocol: Protocol, Caps: good.Definition().SourceCaps(), Runner: Runner{Site: good, ID: 2, Name: "up"}},
	}
	client := &indexer.Client{}
	var failed []string
	var mu sync.Mutex
	engine := &indexer.Engine{Ask: func(ctx context.Context, src indexer.Source, q indexer.Query) ([]release.Release, error) {
		items, err := client.Search(ctx, src, q)
		if err != nil {
			mu.Lock()
			failed = append(failed, src.Name+": "+err.Error())
			mu.Unlock()
		}
		return items, err
	}}
	results, err := engine.Search(context.Background(), indexer.Target{Title: "Example Film", Kind: "movie", Year: 2024}, sources)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Indexer != "up" || results[0].Protocol != "torrent" {
		t.Fatalf("results: %+v", results)
	}
	if len(failed) != 1 || !strings.Contains(failed[0], "HTTP 500") {
		t.Fatalf("failed: %v", failed)
	}
}

func TestSecretsStayOutOfErrors(t *testing.T) {
	// A site that echoes everything it is sent back in its error page.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		http.Error(w, "unknown request "+r.URL.String()+" "+r.Header.Get("Authorization"), http.StatusTeapot)
	}))
	defer srv.Close()
	y := strings.Replace(apiDefinition, "login:\n  path: api/torrents\n  method: get\n  error:\n    - selector: :root:contains(\"account disabled\")\n", "", 1)
	site := newTestSite(t, defFor(t, y, srv.URL), srv.URL, map[string]string{"apikey": testAPIKey})
	_, err := site.Search(context.Background(), indexer.Query{Kind: "search", Term: testAPIKey})
	if err == nil || strings.Contains(err.Error(), testAPIKey) {
		t.Fatalf("error: %v", err)
	}
	_, err = site.Download(context.Background(), srv.URL+"/download/1."+testAPIKey)
	if err == nil || strings.Contains(err.Error(), testAPIKey) {
		t.Fatalf("download error: %v", err)
	}
	// An address that cannot be reached carries the key in its URL; the
	// error does not.
	gone := newTestSite(t, defFor(t, y, "http://127.0.0.1:1"), "http://127.0.0.1:1", map[string]string{"apikey": testAPIKey})
	_, err = gone.Download(context.Background(), "http://127.0.0.1:1/download/1."+testAPIKey)
	if err == nil || strings.Contains(err.Error(), testAPIKey) || indexer.KindOf(err) != indexer.KindUnavailable {
		t.Fatalf("unreachable: %v", err)
	}
}

func TestAddressPolicyIsAskedForEveryRequest(t *testing.T) {
	_, srv := newTracker(t)
	var checked []string
	site, err := NewSite(Config{Definition: defFor(t, trackerDefinition, srv.URL), Settings: trackerSettings(), Link: srv.URL + "/",
		MinInterval: time.Millisecond, Check: func(raw string) error {
			checked = append(checked, raw)
			if strings.Contains(raw, "download.php") {
				return errors.New("refused by the policy")
			}
			return nil
		}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := site.Search(context.Background(), indexer.Query{Kind: "search"}); err != nil {
		t.Fatal(err)
	}
	if len(checked) < 4 {
		t.Fatalf("checked only %v", checked)
	}
	if _, err := site.Download(context.Background(), srv.URL+"/download.php?id=1"); err == nil || !strings.Contains(err.Error(), "refused") {
		t.Fatalf("download past the policy: %v", err)
	}
}

func TestPaceSpacesRequestsToOneHost(t *testing.T) {
	ctx := context.Background()
	start := time.Now()
	for i := 0; i < 3; i++ {
		if err := pace(ctx, "pace.test", 50*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if d := time.Since(start); d < 95*time.Millisecond {
		t.Fatalf("three requests in %v", d)
	}
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	_ = pace(ctx, "pace2.test", time.Hour)
	if err := pace(cctx, "pace2.test", time.Hour); err == nil {
		t.Fatal("a cancelled wait went on")
	}
}

// A site in another character set: its answers read into UTF-8, the keywords
// sent in its own.
func TestSiteInAnotherCharacterSet(t *testing.T) {
	enc, err := htmlindex.Get("windows-1251")
	if err != nil {
		t.Fatal(err)
	}
	const word = "\u041f\u0440\u0438\u043c\u0435\u0440" // a Cyrillic word
	var asked string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.RawQuery
		page, _ := enc.NewEncoder().String(`<ul><li><a href="t/1">` + word + ` S01E01</a></li></ul>`)
		w.Header().Set("Content-Type", "text/html; charset=windows-1251")
		fmt.Fprint(w, page)
	}))
	defer srv.Close()
	y := strings.Replace(publicDefinition, "encoding: UTF-8", "encoding: windows-1251", 1)
	y = strings.Replace(y, "requestDelay: 0.2\n", "", 1)
	site := newTestSite(t, defFor(t, y, srv.URL), srv.URL, nil)
	rows, err := site.Search(context.Background(), indexer.Query{Kind: "search", Term: word})
	if err != nil || len(rows) != 1 || rows[0].Title != word+" S01E01" {
		t.Fatalf("rows: %s %v", titles(rows), err)
	}
	want, _ := enc.NewEncoder().String(word)
	if asked != "q="+url.QueryEscape(want) {
		t.Fatalf("asked %q, want the keyword in windows-1251", asked)
	}
}
