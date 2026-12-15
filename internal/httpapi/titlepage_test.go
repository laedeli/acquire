package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/store"
)

// GET /api/titles/{id} is routed in the signed-in part of the API: without a
// sign-in it answers 401, and a user reads it as an admin does.
func TestTitleIsRoutedForTheSignedIn(t *testing.T) {
	if !realRoutes(t)["GET /api/titles/{id}"] {
		t.Fatal("GET /api/titles/{id} is not routed")
	}
	signedIn := NewServer(config.Config{OIDCIssuer: "https://sso.example.org/realms/example"}, app.New(config.Config{}, nil, nil, nil, nil, nil, nil), nil, nil)
	if w := request(signedIn.Handler(), http.MethodGet, "/api/titles/series:990951"); w.Code != http.StatusUnauthorized {
		t.Errorf("GET /api/titles/series:990951 without a sign-in -> %d, want 401", w.Code)
	}
}

func getTitleAs(s *Server, id string, roles ...string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, "/api/titles/"+id, nil)
	rc := chi.NewRouteContext()
	rc.URLParams.Add("id", id)
	ctx := context.WithValue(r.Context(), chi.RouteCtxKey, rc)
	ctx = context.WithValue(ctx, roleKey, roles)
	w := httptest.NewRecorder()
	s.getTitle(w, r.WithContext(ctx))
	return w
}

// A tracked series' page: the title as the library lists it, its seasons and
// targets, for a user and for an admin alike; a title that does not exist is a
// 404 that says so, and a title with no TMDB id has its page with nothing of
// TMDB on it.
func TestTitleAnswersATrackedTitlesPage(t *testing.T) {
	s, st := testServer(t)
	ctx := context.Background()
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990951, Kind: "series", Title: "The Quiet Harbour", SortTitle: "quiet harbour", Year: 2021, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	for ep := 1; ep <= 2; ep++ {
		season, e := 1, ep
		if err := st.UpsertTarget(ctx, store.Target{ID: store.TargetID("series:990951", &season, &e), TitleID: "series:990951", Kind: "episode",
			SeasonNumber: &season, EpisodeNumber: &e, Monitored: true, State: "wanted"}); err != nil {
			t.Fatal(err)
		}
	}
	for role, roles := range map[string][]string{"user": {"zaentrum-user"}, "admin": {"zaentrum-admin"}} {
		w := getTitleAs(s, "series:990951", roles...)
		if w.Code != http.StatusOK {
			t.Fatalf("as %s: %d %s", role, w.Code, w.Body.String())
		}
		var got struct {
			Title     map[string]any   `json:"title"`
			Seasons   []map[string]any `json:"seasons"`
			Targets   []map[string]any `json:"targets"`
			Page      any              `json:"page"`
			PageState string           `json:"pageState"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatalf("as %s: %v: %s", role, err, w.Body.String())
		}
		if got.Title["title"] != "The Quiet Harbour" || got.Title["status"] != store.TitleUnknown ||
			len(got.Seasons) != 1 || got.Seasons[0]["season"] != 1.0 || got.Seasons[0]["episodes"] != 2.0 || got.Seasons[0]["read"] != true ||
			len(got.Targets) != 2 || got.Targets[0]["status"] != "upcoming" || got.Targets[0]["progress"] != nil || got.Targets[0]["result"] != "" ||
			got.Page != nil || got.PageState != app.PageOff {
			t.Errorf("as %s: %s", role, w.Body.String())
		}
	}

	if w := getTitleAs(s, "series:1", "zaentrum-user"); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "no such title") {
		t.Errorf("a title not tracked: %d %s, want 404", w.Code, w.Body.String())
	}
	// through the router, as the console calls it; the id carries a colon
	if w, body := call(t, s.Handler(), http.MethodGet, "/api/titles/series:990951", ""); w.Code != http.StatusOK || body["title"] == nil {
		t.Errorf("GET /api/titles/series:990951 -> %d %s", w.Code, w.Body.String())
	}
	// and as the console writes it, the colon escaped
	if w, body := call(t, s.Handler(), http.MethodGet, "/api/titles/series%3A990951", ""); w.Code != http.StatusOK || body["title"] == nil {
		t.Errorf("GET /api/titles/series%%3A990951 -> %d %s", w.Code, w.Body.String())
	}
	if w, _ := call(t, s.Handler(), http.MethodGet, "/api/titles/nothing", ""); w.Code != http.StatusNotFound {
		t.Errorf("GET /api/titles/nothing -> %d, want 404", w.Code)
	}
}

// When the title cannot be read the client gets a fixed sentence, never the
// database's own error, which can name its user and address.
func TestTitleFailsWithAFixedSentence(t *testing.T) {
	s, st := testServer(t)
	st.Close()
	w := getTitleAs(s, "series:990951", "zaentrum-user")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("%d %s, want 500", w.Code, w.Body.String())
	}
	if got := strings.TrimSpace(w.Body.String()); got != titleFailed {
		t.Errorf("body %q, want %q", got, titleFailed)
	}
}

// seedRoleTitle is a series with a request asked for by a named person and a
// grab bound to its one episode: what only an admin may read of its page.
func seedRoleTitle(t *testing.T, s *Server, st *store.Store) string {
	t.Helper()
	ctx := context.Background()
	const id = "series:990961"
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990961, Kind: "series", Title: "The Paper Lantern", SortTitle: "paper lantern", Year: 2022, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	season, ep := 1, 1
	target := store.TargetID(id, &season, &ep)
	if err := st.UpsertTarget(ctx, store.Target{ID: target, TitleID: id, Kind: "episode", SeasonNumber: &season, EpisodeNumber: &ep, Monitored: true, State: "wanted"}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.svc.Request(ctx, store.Wanted{TMDBID: 990961, MediaType: "tv", Title: "The Paper Lantern", Year: 2022},
		app.Requester{Sub: "asker-1", Name: "Ada Example"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ReserveTargetGrab(ctx, store.TargetGrab{ID: "tg_role", TitleID: id, ReleaseTitle: "The.Paper.Lantern.S01E01.1080p", Via: "pick"}, target, []string{target}); err != nil {
		t.Fatal(err)
	}
	return id
}

// The role gate of GET /api/titles/{id}, at the handler: who asked for the
// request, and each target's newest grabs, are an admin's; a user reads the
// page without them (no key at all, not an empty one); nobody signed in reads
// nothing.
func TestTitleShowsRequesterAndGrabsToAnAdminAlone(t *testing.T) {
	s, st := testServer(t)
	id := seedRoleTitle(t, s, st)

	read := func(roles ...string) (string, map[string]any) {
		t.Helper()
		w := getTitleAs(s, id, roles...)
		if w.Code != http.StatusOK {
			t.Fatalf("roles %v: %d %s", roles, w.Code, w.Body.String())
		}
		var page map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &page); err != nil {
			t.Fatal(err)
		}
		return w.Body.String(), page
	}
	targetOf := func(page map[string]any) map[string]any {
		t.Helper()
		targets, _ := page["targets"].([]any)
		if len(targets) != 1 {
			t.Fatalf("targets %v, want one", page["targets"])
		}
		return targets[0].(map[string]any)
	}

	body, page := read("zaentrum-admin")
	req, _ := page["request"].(map[string]any)
	if req == nil || req["requestedByName"] != "Ada Example" {
		t.Errorf("an admin reads who asked: %s", body)
	}
	if grabs, _ := targetOf(page)["grabs"].([]any); len(grabs) != 1 {
		t.Errorf("an admin reads the target's grabs: %s", body)
	}

	for _, roles := range [][]string{{"zaentrum-user"}, {}} {
		body, page := read(roles...)
		req, _ := page["request"].(map[string]any)
		if req == nil {
			t.Fatalf("roles %v: the request is there for everyone: %s", roles, body)
		}
		if _, has := req["requestedByName"]; has {
			t.Errorf("roles %v: a user reads who asked: %s", roles, body)
		}
		if _, has := req["requestedVia"]; has {
			t.Errorf("roles %v: a user reads where the request came from: %s", roles, body)
		}
		if _, has := targetOf(page)["grabs"]; has {
			t.Errorf("roles %v: a user reads the target's grabs: %s", roles, body)
		}
		if strings.Contains(body, "Ada Example") || strings.Contains(body, "The.Paper.Lantern.S01E01") {
			t.Errorf("roles %v: the body names the asker or a release: %s", roles, body)
		}
	}

	// signed in is a must
	signedIn := NewServer(config.Config{OIDCIssuer: "https://sso.example.org/realms/example"}, s.svc, st, nil)
	if w := request(signedIn.Handler(), http.MethodGet, "/api/titles/"+id); w.Code != http.StatusUnauthorized || strings.Contains(w.Body.String(), "Ada Example") {
		t.Errorf("without a sign-in: %d %s, want 401", w.Code, w.Body.String())
	}
}

// getByPath calls the router with a path as a client writes it: raw is the
// escaped path, as the server receives it, and what net/http makes of it
// (Path, RawPath) is what the router sees.
func getByPath(t *testing.T, s *Server, raw string) *httptest.ResponseRecorder {
	t.Helper()
	u, err := url.ParseRequestURI(raw)
	if err != nil {
		// an invalid escape never reaches a handler: net/http refuses it with
		// 400 first; the router is shown what it would carry
		u = &url.URL{Path: raw, RawPath: raw}
	}
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r.URL, r.RequestURI = u, raw
	w := httptest.NewRecorder()
	s.Handler().ServeHTTP(w, r)
	return w
}

// An id in a path is unescaped exactly once, the same way for a title and a
// target: %3A is a colon, %253A is the three characters %3A and finds
// nothing, and what cannot be an id — a NUL byte, an invalid escape, bytes
// that are not UTF-8, a control character, an empty or very long id — is a
// 404, never a 500.
func TestAnIdInAPathIsUnescapedOnce(t *testing.T) {
	s, st := testServer(t)
	id := seedRoleTitle(t, s, st)
	season, ep := 1, 1
	target := store.TargetID(id, &season, &ep)

	for path, want := range map[string]int{
		"/api/titles/series:990961":                         http.StatusOK,
		"/api/titles/series%3A990961":                       http.StatusOK,
		"/api/titles/series%3a990961":                       http.StatusOK,
		"/api/titles/series%253A990961":                     http.StatusNotFound, // once: the id is series%3A990961
		"/api/titles/series%25253A1":                        http.StatusNotFound,
		"/api/titles/series%3A990961%00":                    http.StatusNotFound,
		"/api/titles/series%00":                             http.StatusNotFound,
		"/api/titles/%00":                                   http.StatusNotFound,
		"/api/titles/series%zz":                             http.StatusNotFound,
		"/api/titles/series%3":                              http.StatusNotFound,
		"/api/titles/series%ff":                             http.StatusNotFound, // not UTF-8
		"/api/titles/series%0A990961":                       http.StatusNotFound, // a control character
		"/api/titles/" + strings.Repeat("a", maxIDLength+1): http.StatusNotFound,
		"/api/titles/..%2F..%2Fapi%2Fstatus":                http.StatusNotFound,
		"/api/titles/series%27%3B--":                        http.StatusNotFound,
	} {
		if w := getByPath(t, s, path); w.Code != want {
			t.Errorf("GET %s -> %d %s, want %d", path, w.Code, strings.TrimSpace(w.Body.String()), want)
		}
	}

	// the targets' calls read the id the same way; an admin's (auth is off
	// here, every caller is one)
	enc := strings.ReplaceAll(target, ":", "%3A")
	for path, want := range map[string]int{
		"/api/targets/" + target: http.StatusOK,
		"/api/targets/" + enc:    http.StatusOK,
		"/api/targets/" + strings.ReplaceAll(target, ":", "%253A"): http.StatusNotFound,
		"/api/targets/" + enc + "%00":                              http.StatusNotFound,
		"/api/targets/%00":                                         http.StatusNotFound,
		"/api/targets/series%zz":                                   http.StatusNotFound,
		"/api/targets/series%ff":                                   http.StatusNotFound,
	} {
		if w := getByPath(t, s, path); w.Code != want {
			t.Errorf("GET %s -> %d %s, want %d", path, w.Code, strings.TrimSpace(w.Body.String()), want)
		}
	}
	for _, id := range []string{"%00", "series%00", "series%zz", "series%ff"} {
		for _, suffix := range []string{"/search", "/pick"} {
			method, body := http.MethodGet, ""
			if suffix == "/pick" {
				method, body = http.MethodPost, `{"release":"x","source":"y"}`
			}
			u, err := url.ParseRequestURI("/api/targets/" + id + suffix)
			if err != nil {
				u = &url.URL{Path: "/api/targets/" + id + suffix, RawPath: "/api/targets/" + id + suffix}
			}
			r := httptest.NewRequest(method, "/", strings.NewReader(body))
			r.URL = u
			w := httptest.NewRecorder()
			s.Handler().ServeHTTP(w, r)
			if w.Code != http.StatusNotFound {
				t.Errorf("%s /api/targets/%s%s -> %d %s, want 404", method, id, suffix, w.Code, strings.TrimSpace(w.Body.String()))
			}
		}
	}
	// the escaped colon reaches the target's search and pick routes as it does
	// the read: past the id, to the real work (no source is set up here)
	if w := getByPath(t, s, "/api/targets/"+enc+"/search"); w.Code == http.StatusNotFound {
		t.Errorf("GET /api/targets/%s/search -> %d, want the id to be found", enc, w.Code)
	}
}
