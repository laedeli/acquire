package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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
