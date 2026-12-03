package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/laedeli/acquire/internal/indexer"
	"github.com/laedeli/acquire/internal/indexer/sitedef"
	"github.com/laedeli/acquire/internal/store"
)

// A synthetic site of our own: a login form, a session cookie, a list only a
// session sees, release files only a session and the passkey fetch.

const (
	siteUser     = "alice"
	sitePassword = "pw-Hidden-4711"
	sitePasskey  = "pk-feedfacecafe0001"
	siteTorrent  = "d8:announce19:http://tracker.test4:infod4:name4:teste"
)

type fakeTracker struct {
	mu        sync.Mutex
	logins    int
	sessions  map[string]bool
	downloads []string // the session each download came with
	challenge bool
}

func (f *fakeTracker) serve(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		_ = r.ParseForm()
		if f.challenge {
			w.WriteHeader(http.StatusServiceUnavailable)
			fmt.Fprint(w, `<html><head><title>Just a moment...</title></head><body>challenge-platform</body></html>`)
			return
		}
		sid := ""
		if c, err := r.Cookie("sid"); err == nil && f.sessions[c.Value] {
			sid = c.Value
		}
		switch r.URL.Path {
		case "/login.php":
			fmt.Fprint(w, `<form action="takelogin.php" method="post"><input name="username"><input name="password" type="password"></form>`)
		case "/takelogin.php":
			if r.PostForm.Get("username") != siteUser || r.PostForm.Get("password") != sitePassword {
				fmt.Fprintf(w, `<div class="error">Login failed for %s with %s</div>`, r.PostForm.Get("username"), r.PostForm.Get("password"))
				return
			}
			f.logins++
			id := fmt.Sprintf("s%d", f.logins)
			f.sessions[id] = true
			http.SetCookie(w, &http.Cookie{Name: "sid", Value: id, Path: "/"})
			http.Redirect(w, r, "/index.php", http.StatusFound)
		case "/index.php":
			if sid != "" {
				fmt.Fprint(w, `<a href="logout.php">out</a>`)
			}
		case "/browse.php":
			if sid == "" {
				http.Redirect(w, r, "/login.php", http.StatusFound)
				return
			}
			q := strings.ToLower(r.Form.Get("q"))
			var b strings.Builder
			b.WriteString(`<a href="logout.php">out</a><table>`)
			for i, title := range []string{"Sample Show S01E01 1080p WEB", "Sample Show S01E02 1080p WEB", "Example Film 2024 1080p BluRay"} {
				if q != "" && !strings.Contains(strings.ToLower(title), q) {
					continue
				}
				fmt.Fprintf(&b, `<tr class="row"><td><a class="t" href="details.php?id=%d">%s</a></td><td><a class="dl" href="download.php?id=%d">dl</a></td><td class="s">%d</td><td class="c">%d</td></tr>`,
					i+1, title, i+1, 10+i, map[bool]int{true: 2, false: 1}[strings.Contains(title, "Show")])
			}
			b.WriteString(`</table>`)
			fmt.Fprint(w, b.String())
		case "/download.php":
			if sid == "" {
				http.Redirect(w, r, "/login.php", http.StatusFound)
				return
			}
			if r.Form.Get("passkey") != sitePasskey {
				http.Error(w, "wrong passkey", http.StatusForbidden)
				return
			}
			f.downloads = append(f.downloads, sid)
			fmt.Fprint(w, siteTorrent)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newFakeTracker() *fakeTracker { return &fakeTracker{sessions: map[string]bool{}} }

const siteDefinition = `---
id: synthetic-site
name: Synthetic Site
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
  modes:
    search: [q]
    tv-search: [q, season, ep]
    movie-search: [q]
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
  - {name: info_note, type: info, label: Note, default: "Keep your ratio up."}
login:
  path: login.php
  method: form
  inputs:
    username: "{{ .Config.username }}"
    password: "{{ .Config.password }}"
  error:
    - selector: div.error
  test:
    path: index.php
    selector: a[href="logout.php"]
search:
  paths:
    - path: browse.php
  inputs:
    q: "{{ .Keywords }}"
    sort: "{{ .Config.sort }}"
  rows:
    selector: tr.row
  fields:
    category:
      selector: td.c
    title:
      selector: a.t
    details:
      selector: a.t
      attribute: href
    _dl:
      selector: a.dl
      attribute: href
    download:
      text: "{{ .Result._dl }}&passkey={{ .Config.passkey }}"
    size:
      text: 2 GB
    seeders:
      selector: td.s
`

func siteYAML(link string) string { return strings.ReplaceAll(siteDefinition, "LINK", link+"/") }

func siteSettings() map[string]SettingInput {
	return map[string]SettingInput{
		"username": {Present: true, Value: siteUser},
		"password": {Present: true, Value: sitePassword},
		"passkey":  {Present: true, Value: sitePasskey},
	}
}

// captureLog collects what acquire logs during a test.
func captureLog(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	var mu sync.Mutex
	prev := log.Writer()
	log.SetOutput(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	}))
	t.Cleanup(func() { log.SetOutput(prev) })
	return &buf
}

type writerFunc func([]byte) (int, error)

func (w writerFunc) Write(p []byte) (int, error) { return w(p) }

func noSecrets(t *testing.T, what string, v any) {
	t.Helper()
	var text string
	switch x := v.(type) {
	case string:
		text = x
	default:
		b, _ := json.Marshal(v)
		text = string(b)
	}
	for _, s := range []string{sitePassword, sitePasskey} {
		if strings.Contains(text, s) {
			t.Fatalf("%s shows a secret: %s", what, text)
		}
	}
}

// ── without a database ─────────────────────────────────────────────────────

func TestSettingInput(t *testing.T) {
	var in struct {
		S map[string]SettingInput `json:"s"`
	}
	if err := json.Unmarshal([]byte(`{"s":{"a":"x","b":true,"c":3,"d":{"clear":true},"e":null}}`), &in); err != nil {
		t.Fatal(err)
	}
	if in.S["a"] != (SettingInput{Present: true, Value: "x"}) || in.S["b"].Value != "true" || in.S["c"].Value != "3" ||
		!in.S["d"].Clear || in.S["e"].Present {
		t.Fatalf("settings: %+v", in.S)
	}
	if err := json.Unmarshal([]byte(`{"s":{"a":[1]}}`), &in); err == nil {
		t.Fatal("a list read as a setting")
	}
}

func TestValidateDefinitionSource(t *testing.T) {
	s := testService()
	ctx := context.Background()
	def, err := sitedef.Parse([]byte(siteYAML("https://site.test")))
	if err != nil {
		t.Fatal(err)
	}
	stored := store.Indexer{ID: 9, Kind: store.KindDefinition, Name: "Synthetic Site", BaseURL: "https://site.test/",
		Definition: siteYAML("https://site.test"), Enabled: true, Settings: map[string]string{"username": siteUser},
		Secrets: map[string]store.SealedSetting{"password": {CT: []byte("x")}}}

	// The name and the link default to the definition's; a new source that
	// logs in and is sent no setting starts off.
	ix, secrets, fe := s.validateDefinitionSource(ctx, SourceInput{Definition: siteYAML("https://site.test")}, def, nil, nil)
	if len(fe) > 0 || ix.Name != "Synthetic Site" || ix.BaseURL != "https://site.test/" || ix.Enabled || ix.Protocol != "torrent" ||
		ix.Kind != store.KindDefinition || ix.APIPath != "" || len(secrets) != 0 || ix.Categories.TV[0] != 5000 {
		t.Fatalf("defaults: %+v %v %+v", ix, secrets, fe)
	}
	// Plain settings stored as they are, secret ones to seal.
	ix, secrets, fe = s.validateDefinitionSource(ctx, SourceInput{Settings: map[string]SettingInput{
		"username": {Present: true, Value: "bob"}, "password": {Present: true, Value: "pw"}, "sort": {Present: true, Value: "seeders"},
	}}, def, nil, nil)
	if len(fe) > 0 || ix.Settings["username"] != "bob" || ix.Settings["sort"] != "seeders" || *secrets["password"] != "pw" ||
		ix.Settings["password"] != "" || !ix.Enabled {
		t.Fatalf("settings: %+v %v %+v", ix.Settings, secrets, fe)
	}

	cases := []struct {
		name    string
		in      SourceInput
		current *store.Indexer
		fields  string
	}{
		{name: "link not the definition's", in: SourceInput{Link: "https://elsewhere.test/"}, fields: "link"},
		{name: "link refused", in: SourceInput{Link: "https://site.blocked.test/"}, fields: "link"},
		{name: "unknown setting", in: SourceInput{Settings: map[string]SettingInput{"nope": {Present: true, Value: "x"}}}, fields: "settings.nope"},
		{name: "not an option", in: SourceInput{Settings: map[string]SettingInput{"sort": {Present: true, Value: "size"}}}, fields: "settings.sort"},
		{name: "info is no setting", in: SourceInput{Settings: map[string]SettingInput{"info_note": {Present: true, Value: "x"}}}, fields: "settings.info_note"},
		{name: "control characters", in: SourceInput{Settings: map[string]SettingInput{"username": {Present: true, Value: "a\x00b"}}}, fields: "settings.username"},
		{name: "name taken", in: SourceInput{Name: "taken"}, fields: "name"},
		{name: "priority", in: SourceInput{Priority: intp(5000)}, fields: "priority"},
		// A stored secret goes only to the link and by the definition it
		// was saved with.
		{name: "same link and definition keep the secret", in: SourceInput{Name: "Synthetic Site"}, current: &stored},
		{name: "a new definition needs the secret again", in: SourceInput{Definition: siteYAML("https://site.test") + "\n# changed\n"}, current: &stored, fields: "settings.password"},
		{name: "a new definition with the secret again", in: SourceInput{Definition: siteYAML("https://site.test") + "\n# changed\n",
			Settings: map[string]SettingInput{"password": {Present: true, Value: "pw"}}}, current: &stored},
		{name: "a new definition with the secret cleared", in: SourceInput{Definition: siteYAML("https://site.test") + "\n# changed\n",
			Settings: map[string]SettingInput{"password": {Present: true, Clear: true}}}, current: &stored},
	}
	existing := []store.Indexer{{ID: 3, Name: "taken"}}
	for _, c := range cases {
		_, _, fe := s.validateDefinitionSource(ctx, c.in, def, existing, c.current)
		if got := fieldsOf(fe); got != c.fields {
			t.Errorf("%s: fields = %q, want %q (%+v)", c.name, got, c.fields, fe)
		}
	}

	// A definition the engine cannot run is stored off; turning it on is
	// refused, and says why.
	captcha, err := sitedef.Parse([]byte(strings.Replace(siteYAML("https://site.test"), "  method: form\n", "  method: form\n  captcha:\n    type: image\n    selector: img\n    input: code\n", 1)))
	if err != nil {
		t.Fatal(err)
	}
	ix, _, fe = s.validateDefinitionSource(ctx, SourceInput{Settings: siteSettings()}, captcha, nil, nil)
	if len(fe) > 0 || ix.Enabled {
		t.Fatalf("captcha: %+v %+v", ix, fe)
	}
	on := true
	_, _, fe = s.validateDefinitionSource(ctx, SourceInput{Enabled: &on}, captcha, nil, nil)
	if fieldsOf(fe) != "enabled" || !strings.Contains(fe[0].Message, "cannot run here: its login asks for a captcha") {
		t.Fatalf("enable captcha: %+v", fe)
	}
}

// ── end to end over a real database ────────────────────────────────────────

func definitionService(t *testing.T, gw *fakeGateway) *Service {
	t.Helper()
	svc := e2eService(t, gw, testBox(t))
	svc.siteInterval = time.Millisecond
	// The synthetic sites run on the loopback.
	svc.AllowSiteAddresses(func(string) bool { return true })
	return svc
}

func TestDefinitionSourceEndToEnd(t *testing.T) {
	logs := captureLog(t)
	gw := &fakeGateway{}
	svc := definitionService(t, gw)
	ctx := context.Background()
	tracker := newFakeTracker()
	srv := tracker.serve(t)

	// Added from the definition with its settings: on, its caps from the
	// definition, its secrets stored and never shown.
	created, err := svc.CreateSource(ctx, SourceInput{Definition: siteYAML(srv.URL), Settings: siteSettings()}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	v := created.SourceView
	if v.Kind != "definition" || v.Name != "Synthetic Site" || v.Protocol != "torrent" || v.BaseURL != srv.URL+"/" || !v.Enabled ||
		v.Health.State != "ok" || v.Caps == nil || !v.Caps.TVSearch.Available || v.Definition == nil || v.Definition.Login != "form" {
		t.Fatalf("created: %+v", v)
	}
	form := map[string]SettingView{}
	for _, f := range v.Definition.Settings {
		form[f.Name] = f
	}
	if !form["password"].Secret || !form["password"].Set || form["password"].Value != nil || form["password"].UpdatedAt == nil ||
		!form["passkey"].Secret || form["username"].Secret || *form["username"].Value != siteUser || *form["sort"].Value != "added" ||
		len(form["sort"].Options) != 2 || form["info_note"].Default != "Keep your ratio up." || form["info_note"].Value != nil {
		t.Fatalf("settings form: %+v", v.Definition.Settings)
	}
	noSecrets(t, "the created source", created)
	if got, err := svc.GetSource(ctx, v.ID); err != nil || got.ID != v.ID {
		t.Fatalf("get: %v", err)
	}
	stored, _ := svc.st.GetIndexer(ctx, v.ID)
	noSecrets(t, "the stored row", map[string]any{"settings": stored.Settings, "definition": stored.Definition})

	// The test logs in and lists what is newest.
	res, err := svc.TestStoredSource(ctx, v.ID)
	if err != nil || !res.OK || res.Login != "logged in" || res.Items != 3 || len(res.Titles) != 3 ||
		res.Message != "logged in; a search without keywords found 3 releases" {
		t.Fatalf("test: %+v %v", res, err)
	}
	noSecrets(t, "the test", res)

	// A manual search through the source's session.
	found, err := svc.Search(ctx, "Sample Show", nil)
	if err != nil || len(found.Candidates) != 2 || len(found.Incomplete) != 0 {
		t.Fatalf("search: %+v %v", found, err)
	}
	c := found.Candidates[0]
	// What is shown of where it comes from is its page, never the download
	// link.
	if c.Indexer != "Synthetic Site" || c.Protocol != "torrent" || c.IndexerID != v.ID || !strings.Contains(c.Source, "details.php?id=") ||
		c.GUID != c.Source {
		t.Fatalf("candidate: %+v", c)
	}
	noSecrets(t, "the search", found)
	if tracker.logins != 1 {
		// The test's login opened the session the search goes on with.
		t.Fatalf("logins: %d", tracker.logins)
	}

	// Grabbed: the file fetched with the session and handed over as
	// content; the passkey reaches neither the gateway nor the grab.
	if _, err := svc.CreateClient(ctx, ClientInput{Type: "qbittorrent", BaseURL: "http://worker:8080", Auth: "none"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.st.CreateWanted(ctx, store.Wanted{ID: "w_def", Title: "Sample Show", MediaType: "movie"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.GrabCandidate(ctx, "w_def", c); err != nil {
		t.Fatal(err)
	}
	adds := gw.added()
	if len(adds) != 1 {
		t.Fatalf("adds: %d", len(adds))
	}
	payload, _ := base64.StdEncoding.DecodeString(fmt.Sprint(adds[0]["payload_b64"]))
	if string(payload) != siteTorrent || adds[0]["source"] != nil && adds[0]["source"] != "" {
		t.Fatalf("add: %v", adds[0])
	}
	if !strings.HasSuffix(fmt.Sprint(adds[0]["payload_name"]), ".torrent") {
		t.Fatalf("payload name: %v", adds[0]["payload_name"])
	}
	noSecrets(t, "the gateway's add", adds)
	if len(tracker.downloads) != 1 || tracker.downloads[0] == "" {
		t.Fatalf("the file was not fetched with the session: %v", tracker.downloads)
	}
	g, err := svc.st.LatestGrab(ctx, "w_def")
	if err != nil {
		t.Fatal(err)
	}
	noSecrets(t, "the grab", g.Source)
	if !strings.Contains(g.Source, "details.php?id=") || storedGUID(t, "w_def") != g.Source {
		t.Fatalf("grab source: %q", g.Source)
	}

	// Settings changed: the session starts afresh, the secrets stay.
	upd, err := svc.UpdateSource(ctx, v.ID, SourceInput{Settings: map[string]SettingInput{"sort": {Present: true, Value: "seeders"}}}, 0, "admin")
	if err != nil || upd.Revision == v.Revision {
		t.Fatalf("update: %+v %v", upd, err)
	}
	if res, _ := svc.TestStoredSource(ctx, v.ID); !res.OK {
		t.Fatalf("test after the update: %+v", res)
	}
	noSecrets(t, "the log", logs.String())
}

func TestDefinitionSourcesFailingOneByOne(t *testing.T) {
	logs := captureLog(t)
	svc := definitionService(t, &fakeGateway{})
	var clockMu sync.Mutex
	at := time.Now()
	svc.now = func() time.Time { clockMu.Lock(); defer clockMu.Unlock(); return at }
	ctx := context.Background()
	good := newFakeTracker()
	goodSrv := good.serve(t)
	if _, err := svc.CreateSource(ctx, SourceInput{Definition: siteYAML(goodSrv.URL), Settings: siteSettings()}, "admin"); err != nil {
		t.Fatal(err)
	}

	// One that answers with a bot challenge: it backs off, and says so.
	walled := newFakeTracker()
	walled.challenge = true
	walledSrv := walled.serve(t)
	w, err := svc.CreateSource(ctx, SourceInput{Name: "walled", Definition: siteYAML(walledSrv.URL), Settings: siteSettings()}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	// One whose login fails: it is turned off, and says so.
	wrong := siteSettings()
	wrong["password"] = SettingInput{Present: true, Value: "not-the-password"}
	lockedSrv := newFakeTracker().serve(t)
	l, err := svc.CreateSource(ctx, SourceInput{Name: "locked", Definition: siteYAML(lockedSrv.URL), Settings: wrong}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	// One the engine cannot run: stored off, said, never asked.
	captchaSrv := newFakeTracker().serve(t)
	capY := strings.Replace(siteYAML(captchaSrv.URL), "  method: form\n", "  method: form\n  captcha:\n    type: image\n    selector: img\n    input: code\n", 1)
	cr, err := svc.CreateSource(ctx, SourceInput{Name: "captcha", Definition: capY, Settings: siteSettings()}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if cr.Enabled || cr.Health.State != "cannot-run" || !strings.Contains(cr.Health.Detail, "cannot run here: its login asks for a captcha") {
		t.Fatalf("captcha source: %+v", cr.SourceView)
	}
	on := true
	var ve *ValidationError
	if _, err := svc.UpdateSource(ctx, cr.ID, SourceInput{Enabled: &on}, cr.Revision, "admin"); !errors.As(err, &ve) || ve.Fields[0].Field != "enabled" {
		t.Fatalf("enabling a definition that cannot run: %v", err)
	}

	found, err := svc.Search(ctx, "Example Film", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(found.Candidates) != 1 || found.Candidates[0].Indexer != "Synthetic Site" {
		t.Fatalf("candidates: %+v", found.Candidates)
	}
	if strings.Join(found.Incomplete, ",") != "locked,walled" {
		t.Fatalf("incomplete: %v", found.Incomplete)
	}
	list, err := svc.ListSources(ctx)
	if err != nil {
		t.Fatal(err)
	}
	states := map[string]SourceView{}
	for _, s := range list.Sources {
		states[s.Name] = s
	}
	if s := states["walled"]; s.Health.State != "backoff" || !strings.Contains(s.Health.LastError, "bot challenge") || s.Health.BackoffUntil == nil {
		t.Fatalf("walled: %+v", s.Health)
	}
	// One refused login backs it off; three in a row over an hour turn it
	// off, naming the settings to check.
	if s := states["locked"]; !s.Enabled || s.Health.State != "backoff" || !strings.Contains(s.Health.LastError, "logging in failed (1 in a row;") {
		t.Fatalf("locked after one login: %+v %+v", s.Enabled, s.Health)
	}
	for i := 0; i < 2; i++ {
		clockMu.Lock()
		at = at.Add(30 * time.Minute)
		clockMu.Unlock()
		if res, err := svc.TestStoredSource(ctx, l.ID); err != nil || res.Login != "failed" {
			t.Fatalf("test %d: %+v %v", i, res, err)
		}
	}
	list, _ = svc.ListSources(ctx)
	for _, s := range list.Sources {
		states[s.Name] = s
	}
	if s := states["locked"]; s.Enabled || s.Health.State != "login" || !strings.HasPrefix(s.Health.Detail, sitedef.LoginFailed+" 3 times in a row") ||
		!strings.Contains(s.Health.Detail, "Login failed for alice") || !strings.Contains(s.Health.Detail, "check the settings username and password") ||
		!strings.HasSuffix(s.Health.Detail, "disabled until its settings are fixed") {
		t.Fatalf("locked: %+v %+v", s.Enabled, s.Health)
	}
	noSecrets(t, "the locked source", states["locked"])
	if strings.Contains(logs.String(), "not-the-password") || strings.Contains(fmt.Sprint(states["locked"]), "not-the-password") {
		t.Fatal("a wrong password was echoed")
	}
	if s := states["captcha"]; s.Health.State != "cannot-run" {
		t.Fatalf("captcha: %+v", s.Health)
	}
	if w.ID == 0 || l.ID == 0 {
		t.Fatal("not created")
	}
	// The fleet's summary names the one that is waiting.
	sum := svc.sourceSummary(ctx)
	if sum.Usable["torrent"] != 1 {
		t.Fatalf("summary: %+v", sum)
	}
	noSecrets(t, "the log", logs.String())
}

// A definition that cannot be read is refused with every reason.
func TestUnreadableDefinitionIsRefused(t *testing.T) {
	svc := definitionService(t, &fakeGateway{})
	_, err := svc.CreateSource(context.Background(), SourceInput{Definition: "id: x\nname: y\n"}, "admin")
	var de *DefinitionError
	if !errors.As(err, &de) || len(de.Problems) < 3 {
		t.Fatalf("err = %v", err)
	}
}

// A magnet from a definition source goes to the client as the magnet.
func TestDefinitionMagnetGoesAsAMagnet(t *testing.T) {
	gw := &fakeGateway{}
	svc := definitionService(t, gw)
	ctx := context.Background()
	const hash = "0123456789abcdef0123456789abcdef01234567"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `<ul><li><a href="item/1" data-hash="`+hash+`">Public Item S01E01</a></li></ul>`)
	}))
	defer srv.Close()
	y := `---
id: synthetic-public
name: Synthetic Public
description: a made-up public site
language: en-US
type: public
encoding: UTF-8
links:
  - ` + srv.URL + `/
caps:
  categories:
    tv: TV
  modes:
    search: [q]
settings: []
search:
  paths:
    - path: list
  rows:
    selector: li
  fields:
    title:
      selector: a
    details:
      selector: a
      attribute: href
    infohash:
      selector: a
      attribute: data-hash
    size:
      text: 1 GB
    seeders:
      text: 4
    category:
      text: tv
`
	if _, err := svc.CreateSource(ctx, SourceInput{Definition: y}, "admin"); err != nil {
		t.Fatal(err)
	}
	found, err := svc.Search(ctx, "Public Item", nil)
	if err != nil || len(found.Candidates) != 1 || !strings.HasSuffix(found.Candidates[0].Source, "/item/1") {
		t.Fatalf("search: %+v %v", found, err)
	}
	if _, err := svc.CreateClient(ctx, ClientInput{Type: "qbittorrent", BaseURL: "http://worker:8080", Auth: "none"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.st.CreateWanted(ctx, store.Wanted{ID: "w_mag", Title: "Public Item", MediaType: "movie"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.GrabCandidate(ctx, "w_mag", found.Candidates[0]); err != nil {
		t.Fatal(err)
	}
	add := gw.added()[0]
	if src := fmt.Sprint(add["source"]); !strings.HasPrefix(src, "magnet:?") || !strings.Contains(src, hash) || add["payload_b64"] != nil && add["payload_b64"] != "" {
		t.Fatalf("add: %v", add)
	}
}

// A site's answers cannot make acquire reach an address that is not public:
// a row whose link is a loopback address is not fetched, and its grab fails
// as a bad release, the source left on.
func TestDefinitionRowCannotReachInside(t *testing.T) {
	gw := &fakeGateway{}
	svc := definitionService(t, gw)
	ctx := context.Background()
	inside := &struct {
		sync.Mutex
		hits []string
	}{}
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		inside.Lock()
		inside.hits = append(inside.hits, r.URL.String())
		inside.Unlock()
		fmt.Fprint(w, siteTorrent)
	}))
	defer internal.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<ul><li><a href="/item/1">Inside Item S01E01</a><a class="dl" href="%s/admin/export?all=1">dl</a></li></ul>`, internal.URL)
	}))
	defer site.Close()
	// Only the site's own address is let through, as a public one would be.
	allowed := strings.TrimPrefix(site.URL, "http://")
	svc.AllowSiteAddresses(func(hp string) bool { return hp == allowed })
	y := `---
id: synthetic-inside
name: Synthetic Inside
description: a made-up site whose rows link inside
language: en-US
type: public
encoding: UTF-8
links:
  - ` + site.URL + `/
caps:
  categories:
    tv: TV
  modes:
    search: [q]
settings: []
search:
  paths:
    - path: list
  rows:
    selector: li
  fields:
    title:
      selector: a
    details:
      selector: a
      attribute: href
    download:
      selector: a.dl
      attribute: href
    size:
      text: 1 GB
    seeders:
      text: 4
    category:
      text: tv
`
	created, err := svc.CreateSource(ctx, SourceInput{Definition: y}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	found, err := svc.Search(ctx, "Inside Item", nil)
	if err != nil || len(found.Candidates) != 1 {
		t.Fatalf("search: %+v %v", found, err)
	}
	if _, err := svc.CreateClient(ctx, ClientInput{Type: "qbittorrent", BaseURL: "http://worker:8080", Auth: "none"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.st.CreateWanted(ctx, store.Wanted{ID: "w_inside", Title: "Inside Item", MediaType: "movie"}); err != nil {
		t.Fatal(err)
	}
	err = svc.GrabCandidate(ctx, "w_inside", found.Candidates[0])
	if err == nil || !strings.Contains(err.Error(), "not a public address") {
		t.Fatalf("grab: %v", err)
	}
	if len(inside.hits) != 0 || len(gw.added()) != 0 {
		t.Fatalf("the inside was reached: %v, adds %d", inside.hits, len(gw.added()))
	}
	if ix, _ := svc.st.GetIndexer(ctx, created.ID); !ix.Enabled {
		t.Fatalf("one release turned the source off: %+v", ix)
	}
	// A definition source's link must be public itself.
	other := strings.Replace(y, "id: synthetic-inside", "id: synthetic-inside-2", 1)
	other = strings.Replace(other, site.URL, internal.URL, -1)
	var ve *ValidationError
	if _, err := svc.CreateSource(ctx, SourceInput{Name: "inside two", Definition: other}, "admin"); !errors.As(err, &ve) || ve.Fields[0].Field != "link" {
		t.Fatalf("a loopback link: %v", err)
	}
}

// A request given up on while it waited its turn never reached the site: it
// is not held against the source.
func TestARequestNotSentIsNotTheSourcesFailure(t *testing.T) {
	svc := definitionService(t, &fakeGateway{})
	ctx := context.Background()
	srv := newFakeTracker().serve(t)
	created, err := svc.CreateSource(ctx, SourceInput{Definition: siteYAML(srv.URL), Settings: siteSettings()}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	src := indexer.Source{ID: created.ID, Name: created.Name}
	svc.recordOutcome(ctx, src, &indexer.Error{Kind: indexer.KindNotSent, Msg: "the request was not sent"})
	if ix, _ := svc.st.GetIndexer(ctx, created.ID); ix.Failures != 0 || ix.BackoffUntil != nil || ix.LastError != "" {
		t.Fatalf("a request not sent was counted: %+v", ix)
	}
}

// One release's file failing — refused, gone, a waiting page — never turns
// its source off: the release is rejected, or the source backs off.
func TestOneReleaseNeverTurnsItsSourceOff(t *testing.T) {
	for _, c := range []struct {
		name string
		h    func(w http.ResponseWriter)
	}{
		{"403 download limit", func(w http.ResponseWriter) {
			http.Error(w, "You have reached your daily download limit", http.StatusForbidden)
		}},
		{"200 html torrent gone", func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<html><body>Torrent not found.</body></html>")
		}},
		{"200 waiting page", func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, `<html><head><title>One moment, please...</title></head><body><script>/* check */</script></body></html>`)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc := definitionService(t, &fakeGateway{})
			ctx := context.Background()
			tracker := newFakeTracker()
			inner := tracker.serve(t)
			outer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/download.php" && r.URL.Query().Get("id") == "1" {
					c.h(w)
					return
				}
				proxyTo(w, r, inner.URL)
			}))
			defer outer.Close()
			created, err := svc.CreateSource(ctx, SourceInput{Definition: siteYAML(outer.URL), Settings: siteSettings()}, "admin")
			if err != nil {
				t.Fatal(err)
			}
			found, err := svc.Search(ctx, "Sample Show S01E01", nil)
			if err != nil || len(found.Candidates) == 0 {
				t.Fatalf("search: %+v %v", found, err)
			}
			if _, err := svc.CreateClient(ctx, ClientInput{Type: "qbittorrent", BaseURL: "http://worker:8080", Auth: "none"}, "admin"); err != nil {
				t.Fatal(err)
			}
			if err := svc.st.CreateWanted(ctx, store.Wanted{ID: "w_one", Title: "Sample Show", MediaType: "movie"}); err != nil {
				t.Fatal(err)
			}
			err = svc.GrabCandidate(ctx, "w_one", found.Candidates[0])
			if err == nil {
				t.Fatal("the grab went through")
			}
			ix, _ := svc.st.GetIndexer(ctx, created.ID)
			if !ix.Enabled {
				t.Fatalf("one release turned the source off: %q", ix.LastError)
			}
		})
	}
}

// proxyTo answers a request with what base answers it.
func proxyTo(w http.ResponseWriter, r *http.Request, base string) {
	req, _ := http.NewRequestWithContext(r.Context(), r.Method, base+r.URL.RequestURI(), r.Body)
	req.Header = r.Header.Clone()
	resp, err := (&http.Transport{}).RoundTrip(req)
	if err != nil {
		http.Error(w, err.Error(), http.StatusBadGateway)
		return
	}
	defer resp.Body.Close()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}

// A definition source's download link is the site's to keep: what the API
// answers and the grab stores carry neither it nor a secret setting — a guid
// is the release's page or a hash, a source shown is the release's page or
// nothing.
func TestDefinitionLinksShownAndStored(t *testing.T) {
	svc := definitionService(t, &fakeGateway{})
	ctx := context.Background()
	srv := newFakeTracker().serve(t)
	// Without a details field: nothing names the release's page.
	y := strings.Replace(siteYAML(srv.URL), "    details:\n      selector: a.t\n      attribute: href\n", "", 1)
	if _, err := svc.CreateSource(ctx, SourceInput{Definition: y, Settings: siteSettings()}, "admin"); err != nil {
		t.Fatal(err)
	}
	found, err := svc.Search(ctx, "Sample Show", nil)
	if err != nil || len(found.Candidates) == 0 {
		t.Fatalf("search: %+v %v", found, err)
	}
	noSecrets(t, "the candidates", found)
	c := found.Candidates[0]
	if c.Source != "" || strings.Contains(c.GUID, "download.php") || len(c.GUID) != 64 {
		t.Fatalf("candidate source %q guid %q", c.Source, c.GUID)
	}
	if _, err := svc.CreateClient(ctx, ClientInput{Type: "qbittorrent", BaseURL: "http://worker:8080", Auth: "none"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.st.CreateWanted(ctx, store.Wanted{ID: "w_links", Title: "Sample Show", MediaType: "movie"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.GrabCandidate(ctx, "w_links", c); err != nil {
		t.Fatal(err)
	}
	g, err := svc.st.LatestGrab(ctx, "w_links")
	if err != nil {
		t.Fatal(err)
	}
	noSecrets(t, "the grab", g)
	if guid := storedGUID(t, "w_links"); g.Source != "" || strings.Contains(guid, "download.php") || len(guid) != 64 {
		t.Fatalf("grab source %q guid %q", g.Source, guid)
	}
}

// A link is redacted with the secrets of the source as it is stored, whether
// or not this process opened its site: after an edit, after a restart.
func TestRedactionReadsTheStoredSource(t *testing.T) {
	svc := definitionService(t, &fakeGateway{})
	ctx := context.Background()
	srv := newFakeTracker().serve(t)
	created, err := svc.CreateSource(ctx, SourceInput{Definition: siteYAML(srv.URL), Settings: siteSettings()}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	svc.sites.drop(created.ID)
	link := srv.URL + "/download/" + sitePasskey + "/file.torrent?id=1"
	red := svc.redactor(ctx)
	if got := red.link(created.ID, link); strings.Contains(got, sitePasskey) {
		t.Fatalf("redacted: %s", got)
	}
	if got := red.shown(created.ID, true, link, ""); got != "" {
		t.Fatalf("shown: %q", got)
	}
	if got := red.shown(created.ID, true, link, srv.URL+"/details.php?id=1"); got != srv.URL+"/details.php?id=1" {
		t.Fatalf("shown with details: %q", got)
	}
	// The stored source tells a definition's release even when the caller
	// does not.
	if got := red.shown(created.ID, false, link, ""); got != "" {
		t.Fatalf("shown, the kind not given: %q", got)
	}
	// It fails closed: with the source unreadable — the store failing here,
	// gone in life —, nothing of a definition's release is shown, and a guid
	// only when it is a hash.
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	blind := svc.redactor(cctx)
	hash := strings.Repeat("ab", 32)
	if got := blind.shown(created.ID, true, link, srv.URL+"/details.php?id=1"); got != "" {
		t.Fatalf("shown, the source unreadable: %q", got)
	}
	if blind.guid(created.ID, true, srv.URL+"/details.php?id=1") != "" || blind.guid(created.ID, true, hash) != hash {
		t.Fatal("a guid of a release whose source is unreadable")
	}
}

// A release a definition source offered is fetched by that source's
// definition alone: once the source is deleted, its grab is refused and
// nothing reaches the release's link — never fetched as a plain link, which
// the policy for an admin's addresses would let reach inside.
func TestADeletedDefinitionSourcesReleaseIsRefused(t *testing.T) {
	gw := &fakeGateway{}
	svc := definitionService(t, gw)
	ctx := context.Background()
	var mu sync.Mutex
	var hits []string
	internal := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		hits = append(hits, r.Method+" "+r.URL.String())
		mu.Unlock()
		fmt.Fprint(w, siteTorrent)
	}))
	defer internal.Close()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `<ul><li><a href="/item/1">Inside Item S01E01</a><a class="dl" href="%s/admin/export?all=1">dl</a></li></ul>`, internal.URL)
	}))
	defer site.Close()
	allowed := strings.TrimPrefix(site.URL, "http://")
	svc.AllowSiteAddresses(func(hp string) bool { return hp == allowed })
	y := `---
id: synthetic-inside
name: Synthetic Inside
links:
  - ` + site.URL + `/
caps:
  categories:
    tv: TV
  modes:
    search: [q]
settings: []
search:
  paths:
    - path: list
  rows:
    selector: li
  fields:
    title:
      selector: a
    details:
      selector: a
      attribute: href
    download:
      selector: a.dl
      attribute: href
    size:
      text: 1 GB
    seeders:
      text: 4
    category:
      text: tv
`
	created, err := svc.CreateSource(ctx, SourceInput{Definition: y}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	found, err := svc.Search(ctx, "Inside Item", nil)
	if err != nil || len(found.Candidates) != 1 {
		t.Fatalf("search: %+v %v", found, err)
	}
	if _, err := svc.CreateClient(ctx, ClientInput{Type: "qbittorrent", BaseURL: "http://worker:8080", Auth: "none"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.st.CreateWanted(ctx, store.Wanted{ID: "w_del", Title: "Inside Item", MediaType: "movie"}); err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteSource(ctx, created.ID, 0, "admin"); err != nil {
		t.Fatal(err)
	}
	err = svc.GrabCandidate(ctx, "w_del", found.Candidates[0])
	if err == nil || !strings.Contains(err.Error(), "its search source was removed") {
		t.Fatalf("grab: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(hits) != 0 || len(gw.added()) != 0 {
		t.Fatalf("the release's link was reached: %v, adds %d", hits, len(gw.added()))
	}
	if _, err := svc.st.LatestGrab(ctx, "w_del"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a grab was stored: %v", err)
	}
}

// storedGUID is the release guid a request's grab stored.
func storedGUID(t *testing.T, wantedID string) string {
	t.Helper()
	pool, err := pgxpool.New(context.Background(), os.Getenv("TEST_DSN"))
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var guid string
	if err := pool.QueryRow(context.Background(),
		`SELECT release_guid FROM acquire_app_test.grabs WHERE wanted_id=$1`, wantedID).Scan(&guid); err != nil {
		t.Fatal(err)
	}
	noSecrets(t, "the stored guid", guid)
	return guid
}

// A source that backs off is not logged in to for a release file: the grab
// fails as the source backing off, nothing reaches the site, and the source
// takes no further failure from it.
func TestADefinitionSourceBackingOffIsNotLoggedInToForAFile(t *testing.T) {
	gw := &fakeGateway{}
	svc := definitionService(t, gw)
	ctx := context.Background()
	tracker := newFakeTracker()
	srv := tracker.serve(t)
	created, err := svc.CreateSource(ctx, SourceInput{Definition: siteYAML(srv.URL), Settings: siteSettings()}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	found, err := svc.Search(ctx, "Example Film", nil)
	if err != nil || len(found.Candidates) != 1 {
		t.Fatalf("search: %+v %v", found, err)
	}
	if _, err := svc.CreateClient(ctx, ClientInput{Type: "qbittorrent", BaseURL: "http://worker:8080", Auth: "none"}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := svc.st.CreateWanted(ctx, store.Wanted{ID: "w_wait", Title: "Example Film", MediaType: "movie"}); err != nil {
		t.Fatal(err)
	}
	// The session goes, and the source backs off (a later search found the
	// site in maintenance, say).
	tracker.mu.Lock()
	tracker.sessions = map[string]bool{}
	logins, downloads := tracker.logins, len(tracker.downloads)
	tracker.mu.Unlock()
	if err := svc.st.IndexerFailed(ctx, created.ID, "the site is in maintenance — backing off", true, time.Hour, time.Hour); err != nil {
		t.Fatal(err)
	}
	before, err := svc.st.GetIndexer(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	err = svc.GrabCandidate(ctx, "w_wait", found.Candidates[0])
	if err == nil || !strings.Contains(err.Error(), "the source is backing off until") {
		t.Fatalf("grab while the source backs off: %v", err)
	}
	tracker.mu.Lock()
	defer tracker.mu.Unlock()
	if tracker.logins != logins || len(tracker.downloads) != downloads || len(gw.added()) != 0 {
		t.Fatalf("the site was asked: logins %d → %d, downloads %d → %d, adds %d", logins, tracker.logins, downloads, len(tracker.downloads), len(gw.added()))
	}
	after, err := svc.st.GetIndexer(ctx, created.ID)
	if err != nil || !after.Enabled || after.Failures != before.Failures {
		t.Fatalf("the source took the grab as a failure: %+v → %+v %v", before, after, err)
	}
}
