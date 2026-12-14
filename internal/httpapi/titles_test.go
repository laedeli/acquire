package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/store"
)

// GET /api/titles is routed, in the signed-in part of the API as
// GET /api/series is: without a sign-in it answers 401.
func TestTitlesIsRoutedForTheSignedIn(t *testing.T) {
	if !realRoutes(t)["GET /api/titles"] {
		t.Fatal("GET /api/titles is not routed")
	}
	signedIn := NewServer(config.Config{OIDCIssuer: "https://sso.example.org/realms/example"}, app.New(config.Config{}, nil, nil, nil, nil, nil, nil), nil, nil)
	for _, target := range []string{"/api/titles", "/api/series"} {
		if w := request(signedIn.Handler(), http.MethodGet, target); w.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without a sign-in -> %d, want 401", target, w.Code)
		}
	}
}

// Anyone signed in reads the library's list, an admin or not: every
// tracked title, a row of the fields the library view reads, one fact each.
func TestTitlesAnswerTheLibrarysRows(t *testing.T) {
	s, st := testServer(t)
	ctx := context.Background()
	for _, tt := range []store.Title{
		{TMDBID: 990951, Kind: "series", Title: "The Quiet Harbour", SortTitle: "quiet harbour", Year: 2021, Monitored: true, Status: "continuing"},
		{TMDBID: 990952, Kind: "movie", Title: "Down East", SortTitle: "down east", Year: 2019, Monitored: true},
	} {
		if err := st.UpsertTitle(ctx, tt); err != nil {
			t.Fatal(err)
		}
	}
	movie := store.TitleID("movie", 990952)
	if err := st.UpsertTarget(ctx, store.Target{ID: store.TargetID(movie, nil, nil), TitleID: movie, Kind: "movie", Monitored: true, State: "wanted"}); err != nil {
		t.Fatal(err)
	}

	wantKeys := []string{"episodes", "failed", "followed", "held", "holdingsAt", "holdingsKnown", "kind", "missing",
		"monitored", "nextAirAt", "onTheWay", "runs", "seasonsMissing", "status", "title", "titleId", "tmdbId", "tvdbId", "upcoming", "year"}
	for role, roles := range map[string][]string{"user": {"zaentrum-user"}, "admin": {"zaentrum-admin"}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodGet, "/api/titles", nil)
		s.listTitles(w, r.WithContext(context.WithValue(r.Context(), roleKey, roles)))
		if w.Code != http.StatusOK {
			t.Fatalf("as %s: %d %s", role, w.Code, w.Body.String())
		}
		var got map[string][]map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || len(got) != 1 || len(got["titles"]) != 2 {
			t.Fatalf("as %s: %s (%v)", role, w.Body.String(), err)
		}
		for _, row := range got["titles"] {
			var keys []string
			for k := range row {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			if !slices.Equal(keys, wantKeys) {
				t.Errorf("as %s: a row's fields %v, want %v", role, keys, wantKeys)
			}
		}
		first, second := got["titles"][0], got["titles"][1]
		if first["title"] != "Down East" || first["kind"] != "movie" || first["episodes"] != 1.0 || first["runs"] != "" || first["status"] != store.TitleUnknown {
			t.Errorf("as %s: the movie %v", role, first)
		}
		if second["title"] != "The Quiet Harbour" || second["kind"] != "series" || second["runs"] != store.RunsRunning ||
			second["status"] != store.TitleNotRead || second["nextAirAt"] != nil {
			t.Errorf("as %s: the series %v", role, second)
		}
		if s, ok := second["seasonsMissing"].([]any); !ok || len(s) != 0 {
			t.Errorf("as %s: seasons missing %v, want an empty list", role, second["seasonsMissing"])
		}
	}
	// and through the router, as the console calls it
	if w, body := call(t, s.Handler(), http.MethodGet, "/api/titles", ""); w.Code != http.StatusOK || len(body["titles"].([]any)) != 2 {
		t.Errorf("GET /api/titles -> %d %s", w.Code, w.Body.String())
	}
}

// When the titles cannot be read the client gets a fixed sentence, never
// the database's own error, which can name its user and address.
func TestTitlesFailWithAFixedSentence(t *testing.T) {
	s, st := testServer(t)
	st.Close()
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodGet, "/api/titles", nil)
	s.listTitles(w, r.WithContext(context.WithValue(r.Context(), roleKey, []string{"zaentrum-user"})))
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("%d %s, want 500", w.Code, w.Body.String())
	}
	if got := strings.TrimSpace(w.Body.String()); got != titlesFailed {
		t.Errorf("body %q, want %q", got, titlesFailed)
	}
}
