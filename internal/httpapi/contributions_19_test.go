package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/go-jose/go-jose/v4"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
)

// at is the value at a dotted path of a decoded answer, as a contribution's
// show names one; in the tests, a number names a list's row.
func at(v any, path string) any {
	if path == "" {
		return v
	}
	for _, name := range strings.Split(path, ".") {
		if list, ok := v.([]any); ok {
			i, err := strconv.Atoi(name)
			if err != nil || i < 0 || i >= len(list) {
				return nil
			}
			v = list[i]
			continue
		}
		obj, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		v = obj[name]
	}
	return v
}

// filledPath is a declared path, its values given as a slot or a card gives
// them: mapped as their values say, a path's placeholder filled, a query's
// value added.
func filledPath(path string, params []appsValue, given map[string]string) string {
	q := url.Values{}
	for _, p := range params {
		v, ok := given[p.Name]
		if !ok {
			continue
		}
		if sent, mapped := p.Values[v]; mapped {
			v = sent
		}
		if p.In == "query" {
			q.Set(p.Name, v)
			continue
		}
		path = strings.ReplaceAll(path, "{"+p.Name+"}", url.PathEscape(v))
	}
	if len(q) > 0 {
		path += "?" + q.Encode()
	}
	return path
}

// handed is what each slot hands over in the tests: the words "si", and the
// library's Sintel, a movie of TMDB id 45745.
var handed = map[string]string{"search.words": "si", "title.kind": "movie", "title.tmdb": "45745", "title.id": "lib-sintel"}

// givenFor are the values a contribution's read is given: from what its slot
// hands over, or, for a page for one thing, from a card that opens Big Buck
// Bunny's.
func givenFor(c contribution) map[string]string {
	out := map[string]string{}
	for _, p := range c.Params {
		if p.From != "" {
			out[p.Name] = handed[p.From]
		}
	}
	if c.Slot == "detail" {
		out["kind"], out["tmdb"] = "movie", "10378"
	}
	return out
}

type declaredCall struct{ method, path, body string }

// declaredCalls are the calls the section declares, filled: every read, a
// row's read, every action's call, and a picture.
func declaredCalls() (calls []declaredCall) {
	for _, c := range appsSectionDoc().Contributions {
		if c.Read != nil {
			calls = append(calls, declaredCall{http.MethodGet, filledPath(c.Read.Path, c.Params, givenFor(c)), ""})
		}
		for _, r := range c.Show.Rows {
			if r.Read != nil {
				calls = append(calls, declaredCall{http.MethodGet, r.Read.Path, ""})
			}
		}
		actions := c.Show.Actions
		if c.Show.Row != nil {
			actions = append(actions, c.Show.Row.Actions...)
		}
		for _, a := range actions {
			body, _ := json.Marshal(map[string]any{"kind": "movie", "tmdb": 10378})
			calls = append(calls, declaredCall{a.Call.Method, a.Call.Path, string(body)})
		}
	}
	return append(calls, declaredCall{http.MethodGet, app.AppsPictures + "bbb-poster.png", ""})
}

// 19.3: the descriptor of version 2 is served at its own path, beside the
// one of version 1, which is served as it always was — no capabilityVersion,
// no extends — for a platform that knows no other. Apart from those two,
// both say the same, word for word.
func TestApps19TheDescriptorOfVersion2IsServedBesideVersion1(t *testing.T) {
	cfg := config.Config{PlatformURL: testPlatform}
	h := (&Server{cfg: cfg, svc: app.New(cfg, nil, nil, nil, nil, nil, nil)}).Handler()
	get := func(path string) map[string]any {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "application/json" {
			t.Fatalf("GET %s: %d %s", path, rec.Code, rec.Header().Get("Content-Type"))
		}
		var d map[string]any
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
			t.Fatal(err)
		}
		return d
	}
	v1, v2 := get("/.well-known/zaentrum-capability.json"), get("/.well-known/zaentrum-capability-v2.json")
	for _, part := range []string{"capabilityVersion", "extends"} {
		if _, ok := v1[part]; ok {
			t.Errorf("the descriptor of version 1 has %s, which only version 2 has", part)
		}
	}
	if v2["capabilityVersion"] != float64(2) || v2["service"] != "acquire" || v2["kind"] != "addon" {
		t.Errorf("the descriptor of version 2 names itself %v %v %v", v2["capabilityVersion"], v2["service"], v2["kind"])
	}
	if chino, _ := at(v2, "extends.chino").(map[string]any); chino == nil || chino["schema"] != float64(1) || chino["pictures"] != app.AppsPictures {
		t.Errorf("extends.chino is %v", at(v2, "extends"))
	}
	delete(v2, "capabilityVersion")
	delete(v2, "extends")
	a, _ := json.Marshal(v1)
	b, _ := json.Marshal(v2)
	if string(a) != string(b) {
		t.Errorf("the descriptors differ beyond the version and extends:\n%s\n%s", a, b)
	}
}

// The words of schema 1 (19.3): a key, a value's name, the tones and states
// of the design system.
var (
	contributionKey = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
	valueName       = regexp.MustCompile(`^[a-z][A-Za-z0-9]{0,31}$`)
	tones           = []string{"neutral", "blue", "green", "amber"}
	states          = []string{"neutral", "information", "success", "warning", "error"}
	// palette is the portal's palette of icons (src/lib/icons.tsx), as
	// portal-api's validator holds a page's icon to it.
	palette = []string{"library", "radar", "download", "tv", "music", "clapperboard", "settings", "layout-grid", "server",
		"boxes", "globe", "wrench", "file-text", "image", "list-video", "users", "gauge", "database", "puzzle"}
	allStates = []string{app.StateHeld, app.StateAwaiting, app.StateAsked, app.StateComing, app.StateDeclined}
)

// 19.3.5: acquire's section is within the limits portal-api holds it to at
// install — per addon one search group, two title sections, two pages, four
// pages for one thing and nine in all; the texts' lengths as written,
// placeholders and all; a badge of 12 characters at the most in every word
// it maps to — and each of its two pages has an icon of the portal's palette,
// pinned: a globe for discover, a list for the requests. Key shapes and the
// rest are portal-api's, and are proven with its own validator by hand (the
// pull request says how).
func TestApps19TheSectionIsWithinItsLimits(t *testing.T) {
	sec := appsSectionDoc()
	if sec.Schema != 1 || sec.Pictures != app.AppsPictures {
		t.Fatalf("schema %d, pictures %q", sec.Schema, sec.Pictures)
	}
	got := map[string]string{}
	bySlot := map[string]int{}
	details := map[string]contribution{}
	icons := map[string]string{}
	for _, c := range sec.Contributions {
		if _, twice := got[c.Key]; twice || !contributionKey.MatchString(c.Key) {
			t.Errorf("the key %q is twice, or no key", c.Key)
		}
		got[c.Key] = c.Slot + " " + c.Show.Template
		bySlot[c.Slot]++
		if c.Slot == "detail" {
			details[c.Key] = c
		}
		if c.Slot == "page" {
			icons[c.Key] = c.Icon
		} else if c.Icon != "" {
			t.Errorf("%q goes to %s and names an icon", c.Key, c.Slot)
		}
		if c.Role != "" {
			t.Errorf("%q is for %q alone: every contribution is for everyone, and names go to admins by the answer", c.Key, c.Role)
		}
	}
	want := map[string]string{"find": "search.group cards", "this-title": "title.section facts", "similar": "title.section cards",
		"discover": "page rows", "requests": "page list", "title": "detail detail"}
	if len(got) != len(want) {
		t.Errorf("the contributions: %v", got)
	}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%q is %q, want %q", k, got[k], w)
		}
	}
	for slot, most := range map[string]int{"search.group": 1, "title.section": 2, "page": 2, "detail": 4} {
		if bySlot[slot] > most {
			t.Errorf("%d contributions to %s, and %d at the most", bySlot[slot], slot, most)
		}
	}
	if n := len(sec.Contributions); n > 9 {
		t.Errorf("%d contributions, and 9 at the most", n)
	}
	if icons["discover"] != "globe" || icons["requests"] != "list-video" {
		t.Errorf("the pages' icons: %v", icons)
	}
	for k, icon := range icons {
		if !slices.Contains(palette, icon) || icon == "puzzle" {
			t.Errorf("%q's icon %q is no name of the portal's palette, or its default", k, icon)
		}
	}

	long := func(what, s string, most int) {
		t.Helper()
		if n := utf8.RuneCountInString(s); n > most {
			t.Errorf("%s %q has %d characters, and %d at the most", what, s, n, most)
		}
	}
	words := func(what string, m map[string]string, most int) {
		t.Helper()
		for _, w := range m {
			long(what, w, most)
		}
	}
	// Every state a title reads in has its words on a badge, in a status and
	// in a fact, and its tone and state.
	everyState := func(what string, m map[string]string, among []string) {
		t.Helper()
		for _, s := range allStates {
			if m[s] == "" {
				t.Errorf("%s says nothing of the state %q", what, s)
			}
			if among != nil && !slices.Contains(among, m[s]) {
				t.Errorf("%s maps %q to %q, which is none of %v", what, s, m[s], among)
			}
		}
	}
	status := func(s *appsStatus) {
		if s == nil {
			return
		}
		long("a status", s.Text, 24)
		words("a status", s.Values, 24)
		everyState("a status", s.Values, nil)
		everyState("a status's states", s.States, states)
	}
	facts := func(fs []appsFact, most int) {
		if len(fs) > 6 {
			t.Errorf("%d facts, and 6 at the most", len(fs))
		}
		for _, f := range fs {
			long("a fact's label", f.Label, 24)
			long("a fact's text", f.Text, most)
			words("a fact's text", f.Values, most)
		}
	}
	var opens []*appsOpen
	card := func(c *appsCard) {
		if c == nil {
			t.Error("a template of cards with no card")
			return
		}
		long("a card's title", c.Title, 80)
		long("a card's line", c.Line, 40)
		if c.Badge != nil {
			long("a badge", c.Badge.Text, 12)
			words("a badge", c.Badge.Values, 12)
			everyState("a badge", c.Badge.Values, nil)
			everyState("a badge's tones", c.Badge.Tones, tones)
		}
		opens = append(opens, c.Open)
	}
	actions := func(as []appsAction) {
		if len(as) > 3 {
			t.Errorf("%d actions, and 3 at the most", len(as))
		}
		for _, a := range as {
			long("an action's label", a.Label, 24)
			if a.Confirm != nil {
				long("a question", a.Confirm.Text, 200)
			}
			if a.Done == nil || a.Done.Toast == "" {
				t.Errorf("the action %q says nothing when done", a.Key)
			} else {
				long("a toast", a.Done.Toast, 120)
			}
			if a.Call.Method != http.MethodPost || !strings.HasPrefix(a.Call.Path, "/api/apps/") {
				t.Errorf("the action %q calls %s %s: an action is a POST of the apps' routes", a.Key, a.Call.Method, a.Call.Path)
			}
			for _, p := range a.Params {
				if _, ok := a.With[p.Name]; !ok {
					t.Errorf("the action %q gives no %q", a.Key, p.Name)
				}
			}
		}
	}
	for _, c := range sec.Contributions {
		long("a title", c.Title, 40)
		if c.Slot != "detail" && strings.TrimSpace(c.Title) == "" {
			t.Errorf("%q goes to %s and has no title", c.Key, c.Slot)
		}
		for _, p := range c.Params {
			if !valueName.MatchString(p.Name) {
				t.Errorf("%q takes a value named %q", c.Key, p.Name)
			}
		}
		s := c.Show
		long("an empty", s.Empty, 120)
		if len(s.Rows) > 6 || len(s.Sections) > 4 {
			t.Errorf("%q: %d rows, %d sections", c.Key, len(s.Rows), len(s.Sections))
		}
		// A page whose rows each have a read names no read of its own.
		if len(s.Rows) > 0 && c.Read != nil {
			t.Errorf("%q has a read, and each of its rows one", c.Key)
		}
		if s.Template == "detail" {
			long("a page's title", s.Title, 120)
			long("a page's text", s.Text, 600)
			facts(s.Facts, 40)
		} else {
			facts(s.Facts, 80)
		}
		if s.Template == "cards" {
			card(s.Card)
		}
		for _, r := range s.Rows {
			long("a row's title", r.Title, 40)
			card(r.Card)
		}
		for _, g := range s.Sections {
			long("a section's title", g.Title, 40)
			if g.When != nil {
				t.Errorf("%q: a section of a page for one thing takes no when", c.Key)
			}
			card(g.Card)
		}
		if s.Row != nil {
			long("a row's title", s.Row.Title, 80)
			long("a row's line", s.Row.Line, 40)
			long("a row's note", s.Row.Note, 80)
			opens = append(opens, s.Row.Open)
			actions(s.Row.Actions)
			status(s.Row.Status)
		}
		status(s.Status)
		actions(s.Actions)
	}
	// Every open opens a library title by the catalog's id, else a page for
	// one thing of acquire's, with every value it takes.
	for _, o := range opens {
		if o == nil || o.Item != "{libraryId}" || o.Else == nil {
			t.Errorf("an open is %+v", o)
			continue
		}
		for ; o != nil; o = o.Else {
			if o.Key == "" {
				continue
			}
			d, ok := details[o.Key]
			if !ok {
				t.Errorf("an open names %q, which is no page for one thing of acquire's", o.Key)
				continue
			}
			for _, p := range d.Params {
				if _, ok := o.With[p.Name]; !ok {
					t.Errorf("an open of %q leaves out %q", o.Key, p.Name)
				}
			}
		}
	}
}

// 19.C5: every call the section declares — each read, a row's read, the
// action's call and a picture — is a route of acquire under /api/apps/, and
// takes a pass and nothing else: no pass, a pass for another addon, a token
// of another kind are refused, 401, with one fixed sentence. Every route
// under /api/apps/ is one the section names.
func TestApps19EveryCallTheSectionDeclaresIsARouteThatTakesThePass(t *testing.T) {
	p := newPortal(t)
	now := time.Unix(1_800_000_000, 0)
	h := passServer(p, "", &now)
	other := passOf(t, p.keys[0], kid(p.keys[0]), jose.ES256, claimsAt(now, map[string]any{"aud": "sample"}))

	routes := map[string]bool{}
	_ = chi.Walk(h.(chi.Routes), func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		if strings.HasPrefix(route, "/api/apps/") {
			routes[method+" "+route] = true
		}
		return nil
	})
	named := map[string]bool{}
	for _, c := range declaredCalls() {
		if !strings.HasPrefix(c.path, "/api/apps/") {
			t.Errorf("%s %s is not under /api/apps/, where every route takes the pass", c.method, c.path)
		}
		matched := false
		for r := range routes {
			if routeMatches(r, c.method+" "+strings.SplitN(c.path, "?", 2)[0]) {
				named[r], matched = true, true
			}
		}
		if !matched {
			t.Errorf("%s %s is no route of acquire", c.method, c.path)
		}
		for name, bearer := range map[string]string{"no pass": "", "another addon's": other, "not a pass": "not-a-token"} {
			req := httptest.NewRequest(c.method, c.path, strings.NewReader(c.body))
			if bearer != "" {
				req.Header.Set("Authorization", "Bearer "+bearer)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusUnauthorized || strings.TrimSpace(rec.Body.String()) != passRefused {
				t.Errorf("%s %s with %s: %d %s", c.method, c.path, name, rec.Code, rec.Body)
			}
		}
	}
	var unnamed []string
	for r := range routes {
		if !named[r] {
			unnamed = append(unnamed, r)
		}
	}
	sort.Strings(unnamed)
	if len(unnamed) > 0 {
		t.Errorf("routes of the apps the section names nowhere: %v", unnamed)
	}
}

// routeMatches reports whether a chi route ("GET /api/apps/titles/{kind}/{tmdb}")
// takes a call ("GET /api/apps/titles/movie/10378").
func routeMatches(route, call string) bool {
	rp, cp := strings.Split(route, "/"), strings.Split(call, "/")
	if len(rp) != len(cp) {
		return false
	}
	for i := range rp {
		if strings.HasPrefix(rp[i], "{") && strings.HasSuffix(rp[i], "}") && cp[i] != "" {
			continue
		}
		if rp[i] != cp[i] {
			return false
		}
	}
	return true
}
