package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// A title's page, as GET /api/discover/movie/{id} and /tv/{id} answer it:
// TMDB faked by a server of its own that counts what it is asked.

// fakeTMDB answers a movie, two series and a failure; anything else is a
// title TMDB does not know.
type fakeTMDB struct {
	*httptest.Server
	mu   sync.Mutex
	hits map[string]int
}

func (f *fakeTMDB) asked(path string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.hits[path]
}

func newFakeTMDB(t *testing.T) *fakeTMDB {
	t.Helper()
	f := &fakeTMDB{hits: map[string]int{}}
	cast := []map[string]any{{"name": "Ada Example", "character": "The Keeper", "profile_path": "/ada.jpg"},
		{"name": "Ben Example", "character": "The Ferryman", "profile_path": nil}}
	bodies := map[string]map[string]any{
		"/movie/990200": {"id": 990200, "title": "Example Lantern Film", "release_date": "2025-03-14", "runtime": 118,
			"overview": "A keeper of lanterns walks.", "poster_path": "/poster.jpg", "backdrop_path": "/backdrop.jpg",
			"genres": []map[string]any{{"name": "Drama"}}, "vote_average": 7.4,
			"credits": map[string]any{"cast": cast, "crew": []map[string]any{{"name": "Ida Director", "job": "Director"}}},
			"videos":  map[string]any{"results": []map[string]any{{"site": "YouTube", "type": "Trailer", "key": "officialKey", "official": true}}},
			"recommendations": map[string]any{"results": []map[string]any{
				{"id": 990201, "media_type": "movie", "title": "Example Held Film", "release_date": "2021-05-05", "poster_path": "/held.jpg"}}},
			"similar": map[string]any{"results": []map[string]any{{"id": 990202, "title": "Example Plain Film"}}}},
		"/tv/990300": {"id": 990300, "name": "Example Harbour Show", "first_air_date": "2023-09-01", "status": "Returning Series",
			"number_of_seasons": 3, "number_of_episodes": 26, "created_by": []map[string]any{{"name": "Mara Maker"}},
			"credits": map[string]any{"cast": cast},
			"seasons": []map[string]any{
				{"season_number": 0, "name": "Specials", "episode_count": 2, "air_date": "2024-12-24"},
				{"season_number": 1, "name": "Season 1", "episode_count": 10, "air_date": "2023-09-01"},
				{"season_number": 2, "name": "Season 2", "episode_count": 8, "air_date": "2024-09-06"},
				{"season_number": 3, "name": "Season 3", "episode_count": 8, "air_date": "2099-10-02"},
			}},
		"/movie/990201": {"id": 990201, "title": "Example Held Film", "release_date": "2021-05-05"},
		// specials announced, none aired: left out
		"/tv/990301": {"id": 990301, "name": "Example Quiet Show", "seasons": []map[string]any{
			{"season_number": 0, "name": "Specials", "episode_count": 1, "air_date": "2099-01-01"},
			{"season_number": 1, "name": "Season 1", "episode_count": 6, "air_date": "2022-01-01"},
		}},
	}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.hits[r.URL.Path]++
		f.mu.Unlock()
		if r.URL.Path == "/movie/990500" {
			http.Error(w, `{"status_code":11,"status_message":"Internal error."}`, http.StatusInternalServerError)
			return
		}
		body, ok := bodies[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status_code":34,"status_message":"The resource you requested could not be found."}`))
			return
		}
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(f.Close)
	return f
}

var detailsCfg = config.Config{AdminRole: "acquire-admin", UserRole: "acquire-user"}

// detailsServer is the API with auth off (every caller an admin), no store,
// TMDB at fake under key, and the catalog at catalogURL ("" for none).
func detailsServer(fake *fakeTMDB, key, catalogURL string, st *store.Store) *Server {
	tm := tmdb.New(key, "en-US")
	tm.HTTP, tm.BaseURL = fake.Client(), fake.URL
	var kc *katalog.Client
	if catalogURL != "" {
		kc = katalog.New("", catalogURL, nil)
	}
	return NewServer(detailsCfg, app.New(detailsCfg, st, nil, kc, tm, nil, nil), st, nil)
}

const fakeV4 = "eyJhbGciOiJIUzI1NiJ9.fake.v4token"

func page(t *testing.T, h http.Handler, target string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	return call(t, h, http.MethodGet, target, "")
}

// A movie's page: TMDB's facts, cast, director and trailer, and acquire's
// state of it — here none: no store, no catalog.
func TestTitlePageOfAMovie(t *testing.T) {
	h := detailsServer(newFakeTMDB(t), fakeV4, "", nil).Handler()
	w, got := page(t, h, "/api/discover/movie/990200")
	if w.Code != http.StatusOK {
		t.Fatalf("-> %d %s", w.Code, w.Body.String())
	}
	if got["mediaType"] != "movie" || got["title"] != "Example Lantern Film" || got["year"] != float64(2025) || got["runtime"] != float64(118) ||
		got["posterUrl"] != "https://image.tmdb.org/t/p/w342/poster.jpg" || got["backdropUrl"] != "https://image.tmdb.org/t/p/w1280/backdrop.jpg" ||
		got["trailerKey"] != "officialKey" {
		t.Errorf("facts: %s", w.Body.String())
	}
	if cast, _ := got["cast"].([]any); len(cast) != 2 || cast[0].(map[string]any)["profileUrl"] != "https://image.tmdb.org/t/p/w185/ada.jpg" {
		t.Errorf("cast: %v", got["cast"])
	}
	if d, _ := got["directors"].([]any); len(d) != 1 || d[0] != "Ida Director" {
		t.Errorf("directors: %v", got["directors"])
	}
	if _, ok := got["seasons"]; ok {
		t.Errorf("a movie with seasons: %v", got["seasons"])
	}
	// The titles it points to, as a discovery card shows them.
	if r, _ := got["recommendations"].([]any); len(r) != 1 || r[0].(map[string]any)["tmdbId"] != float64(990201) ||
		r[0].(map[string]any)["mediaType"] != "movie" || r[0].(map[string]any)["title"] != "Example Held Film" ||
		r[0].(map[string]any)["year"] != float64(2021) || r[0].(map[string]any)["posterUrl"] != "https://image.tmdb.org/t/p/w342/held.jpg" {
		t.Errorf("recommendations: %v", got["recommendations"])
	}
	if s, _ := got["similar"].([]any); len(s) != 1 || s[0].(map[string]any)["title"] != "Example Plain Film" || s[0].(map[string]any)["posterUrl"] != "" {
		t.Errorf("similar: %v", got["similar"])
	}
	if got["request"] != nil || got["canRequest"] != true || got["inLibrary"] != false || got["libraryState"] != "unknown" {
		t.Errorf("acquire's side: %s", w.Body.String())
	}
	if a, _ := got["acquire"].(map[string]any); a == nil || a["tracked"] != false {
		t.Errorf("acquire: %v", got["acquire"])
	}
}

// A series' page lists its seasons in order, specials last and only once some
// of them aired, each with acquire's state of it (none here).
func TestTitlePageOfASeries(t *testing.T) {
	h := detailsServer(newFakeTMDB(t), fakeV4, "", nil).Handler()
	w, got := page(t, h, "/api/discover/tv/990300")
	if w.Code != http.StatusOK || got["mediaType"] != "series" || got["seasonCount"] != float64(3) || got["episodeCount"] != float64(26) {
		t.Fatalf("-> %d %s", w.Code, w.Body.String())
	}
	if c, _ := got["creators"].([]any); len(c) != 1 || c[0] != "Mara Maker" {
		t.Errorf("creators: %v", got["creators"])
	}
	if r, ok := got["recommendations"].([]any); !ok || len(r) != 0 {
		t.Errorf("no recommendations: %v, want an empty list", got["recommendations"])
	}
	seasons, _ := got["seasons"].([]any)
	var order []float64
	for _, s := range seasons {
		s := s.(map[string]any)
		order = append(order, s["number"].(float64))
		if s["acquire"] != nil {
			t.Errorf("season %v of an untracked series: %v", s["number"], s["acquire"])
		}
		if (s["number"] == float64(0)) != (s["special"] == true) {
			t.Errorf("season %v special: %v", s["number"], s["special"])
		}
	}
	if len(order) != 4 || order[0] != 1 || order[1] != 2 || order[2] != 3 || order[3] != 0 {
		t.Errorf("seasons in the order %v, want 1 2 3 and the specials", order)
	}
	_, quiet := page(t, h, "/api/discover/tv/990301")
	if seasons, _ := quiet["seasons"].([]any); len(seasons) != 1 || seasons[0].(map[string]any)["number"] != float64(1) {
		t.Errorf("specials that have not aired: %v", quiet["seasons"])
	}
}

// What cannot be answered says why: a title TMDB does not know, TMDB failing
// or out of reach — never with the address asked, which can carry a v3 key —,
// no TMDB key, an id that is not one.
func TestTitlePageErrors(t *testing.T) {
	fake := newFakeTMDB(t)
	h := detailsServer(fake, fakeV4, "", nil).Handler()
	for target, want := range map[string]struct {
		code int
		says string
	}{
		"/api/discover/movie/990404": {http.StatusNotFound, "TMDB does not know movie 990404"},
		"/api/discover/tv/990404":    {http.StatusNotFound, "TMDB does not know series 990404"},
		"/api/discover/movie/990500": {http.StatusBadGateway, "TMDB answered HTTP 500 for movie 990500"},
		"/api/discover/movie/abc":    {http.StatusBadRequest, "positive number"},
		"/api/discover/movie/0":      {http.StatusBadRequest, "positive number"},
		"/api/discover/person/1":     {http.StatusNotFound, "no such endpoint"},
	} {
		w, _ := page(t, h, target)
		if w.Code != want.code || !strings.Contains(w.Body.String(), want.says) {
			t.Errorf("GET %s -> %d %q, want %d %q", target, w.Code, w.Body.String(), want.code, want.says)
		}
	}

	off := detailsServer(fake, "", "", nil).Handler()
	if w, _ := page(t, off, "/api/discover/movie/990200"); w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "TMDB_API_KEY") {
		t.Errorf("without a key -> %d %q", w.Code, w.Body.String())
	}

	// TMDB out of reach, asked with a v3 key in the address.
	gone := newFakeTMDB(t)
	gone.Close()
	const v3 = "0123456789abcdef0123456789abcdef"
	w, _ := page(t, detailsServer(gone, v3, "", nil).Handler(), "/api/discover/tv/990300")
	if w.Code != http.StatusBadGateway || !strings.Contains(w.Body.String(), "TMDB did not answer for series 990300") ||
		strings.Contains(w.Body.String(), v3) || strings.Contains(w.Body.String(), "api_key") {
		t.Errorf("TMDB out of reach -> %d %q", w.Code, w.Body.String())
	}
}

// TMDB is asked once for a title while its details are kept, by anyone's
// visit; a failure is not kept.
func TestTitlePageAsksTMDBOnce(t *testing.T) {
	fake := newFakeTMDB(t)
	h := detailsServer(fake, fakeV4, "", nil).Handler()
	for i := 0; i < 3; i++ {
		if w, _ := page(t, h, "/api/discover/movie/990200"); w.Code != http.StatusOK {
			t.Fatalf("visit %d -> %d", i, w.Code)
		}
	}
	page(t, h, "/api/discover/tv/990300")
	page(t, h, "/api/discover/tv/990300")
	page(t, h, "/api/discover/movie/990500")
	page(t, h, "/api/discover/movie/990500")
	if fake.asked("/movie/990200") != 1 || fake.asked("/tv/990300") != 1 {
		t.Errorf("TMDB asked %d times for the movie, %d for the series; want once each", fake.asked("/movie/990200"), fake.asked("/tv/990300"))
	}
	if fake.asked("/movie/990500") != 2 {
		t.Errorf("a failure was kept: asked %d times", fake.asked("/movie/990500"))
	}
}

// The routes are in the signed-in part of the API, as discover is; whether
// the page offers a request follows POST /api/wanted's rule — the user role
// or an admin — and the discovery card's: not for a title the library holds.
func TestTitlePageRoutesAndRoles(t *testing.T) {
	fake := newFakeTMDB(t)
	signedIn := NewServer(config.Config{OIDCIssuer: "https://sso.example.org/realms/example"}, app.New(config.Config{}, nil, nil, nil, nil, nil, nil), nil, nil)
	for _, target := range []string{"/api/discover/movie/990200", "/api/discover/tv/990300"} {
		if w, _ := page(t, signedIn.Handler(), target); w.Code != http.StatusUnauthorized {
			t.Errorf("GET %s without a bearer -> %d, want 401", target, w.Code)
		}
	}

	catalog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") == "Example Harbour Show" {
			_, _ = w.Write([]byte(`{"items":[{"title":"Example Harbour Show"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"items":[]}`))
	}))
	defer catalog.Close()
	s := detailsServer(fake, fakeV4, catalog.URL, nil)
	as := func(handler http.HandlerFunc, id string, roles ...string) map[string]any {
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("tmdbId", id)
		ctx := context.WithValue(context.WithValue(context.Background(), roleKey, roles), subKey, "someone")
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest(http.MethodGet, "/", nil).WithContext(context.WithValue(ctx, chi.RouteCtxKey, rctx)))
		var out map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &out); w.Code != http.StatusOK || err != nil {
			t.Fatalf("-> %d %s", w.Code, w.Body.String())
		}
		return out
	}
	for _, c := range []struct {
		roles []string
		want  bool
	}{{nil, false}, {[]string{"someone-else"}, false}, {[]string{"acquire-user"}, true}, {[]string{"acquire-admin"}, true}} {
		if got := as(s.discoverMovie, "990200", c.roles...); got["canRequest"] != c.want || got["libraryState"] != "not-in-library" {
			t.Errorf("roles %v: canRequest %v (%v), want %v", c.roles, got["canRequest"], got["libraryState"], c.want)
		}
	}
	if got := as(s.discoverSeries, "990300", "acquire-admin"); got["canRequest"] != false || got["inLibrary"] != true || got["libraryState"] != "in-library" {
		t.Errorf("a title the library holds: canRequest %v, inLibrary %v", got["canRequest"], got["inLibrary"])
	}
}

// A title's page says what acquire holds or wants of it, from its own
// records: the request there is and its state, and a tracked title's targets
// season by season — held, on the way, missing, not aired yet; a movie's one
// target —; a title acquire has no record of is not tracked.
func TestTitlePageSaysWhatAcquireHolds(t *testing.T) {
	_, st := testServer(t)
	ctx := context.Background()
	s := detailsServer(newFakeTMDB(t), fakeV4, "", st)
	h := s.Handler()

	// A series acquire tracks: three episodes of season 1, two of season 2
	// aired, one of season 3 to come.
	series := "series:990300"
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990300, Kind: "series", Title: "Example Harbour Show", Monitored: true}); err != nil {
		t.Fatal(err)
	}
	aired, coming := time.Now().Add(-30*24*time.Hour), time.Now().Add(30*24*time.Hour)
	for _, e := range []struct {
		season, episode int
		air             time.Time
	}{{1, 1, aired}, {1, 2, aired}, {1, 3, aired}, {2, 1, aired}, {2, 2, aired}, {3, 1, coming}} {
		sn, ep, air := e.season, e.episode, e.air
		id := store.TargetID(series, &sn, &ep)
		if err := st.UpsertTarget(ctx, store.Target{ID: id, TitleID: series, Kind: "episode", SeasonNumber: &sn, EpisodeNumber: &ep,
			AirDate: &air, Monitored: true, State: "wanted"}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetAirWindow(ctx, id, &air, 0); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.ApplySeriesHoldings(ctx, series, "catalog-1", "default", []store.HeldEpisode{
		{Season: 1, Episode: 1, ItemID: "item-1", Playable: true}, {Season: 1, Episode: 2, ItemID: "item-2"},
		{Season: 2, Episode: 1, ItemID: "item-3", Playable: true}}); err != nil {
		t.Fatal(err)
	}
	s1e3, s2e2 := 3, 2
	one, two := 1, 2
	for id, state := range map[string]string{store.TargetID(series, &one, &s1e3): "grabbed", store.TargetID(series, &two, &s2e2): "failed"} {
		if _, err := st.SetTargetState(ctx, id, nil, state, state); err != nil {
			t.Fatal(err)
		}
	}
	// An admin's request follows it: approved at once, following.
	if w, _ := call(t, h, http.MethodPost, "/api/wanted", `{"tmdbId":990300,"mediaType":"series","title":"Example Harbour Show"}`); w.Code != http.StatusCreated {
		t.Fatalf("the admin's request -> %d %s", w.Code, w.Body.String())
	}

	w, got := page(t, h, "/api/discover/tv/990300")
	if w.Code != http.StatusOK {
		t.Fatalf("-> %d %s", w.Code, w.Body.String())
	}
	req, _ := got["request"].(map[string]any)
	if req == nil || req["status"] != "following" || req["approval"] != "approved" || req["detail"] == "" || req["mine"] != false {
		t.Errorf("the request: %v", got["request"])
	}
	a, _ := got["acquire"].(map[string]any)
	if a == nil || a["tracked"] != true || a["titleId"] != series || a["monitored"] != true || a["followed"] != true || a["holdingsKnown"] != true {
		t.Fatalf("acquire: %v", got["acquire"])
	}
	for k, want := range map[string]float64{"episodes": 6, "held": 3, "playable": 2, "onTheWay": 1, "missing": 1, "failed": 1, "unaired": 1} {
		if a[k] != want {
			t.Errorf("acquire.%s = %v, want %v", k, a[k], want)
		}
	}
	want := map[float64]map[string]float64{
		1: {"episodes": 3, "held": 2, "playable": 1, "onTheWay": 1, "missing": 0, "unaired": 0},
		2: {"episodes": 2, "held": 1, "playable": 1, "onTheWay": 0, "missing": 1, "failed": 1},
		3: {"episodes": 1, "held": 0, "missing": 0, "unaired": 1},
	}
	for _, x := range got["seasons"].([]any) {
		season := x.(map[string]any)
		n := season["number"].(float64)
		of, _ := season["acquire"].(map[string]any)
		if n == 0 {
			if of != nil {
				t.Errorf("specials with acquire's state: %v", of)
			}
			continue
		}
		if of == nil {
			t.Errorf("season %v without acquire's state", n)
			continue
		}
		for k, v := range want[n] {
			if of[k] != v {
				t.Errorf("season %v: %s = %v, want %v", n, k, of[k], v)
			}
		}
	}

	// A user's request for a movie acquire did not track awaits approval:
	// the title is the request's, held for it, nothing of it monitored.
	asUser := func(handler http.HandlerFunc, target, id, body string) map[string]any {
		rctx := chi.NewRouteContext()
		rctx.URLParams.Add("tmdbId", id)
		rctx2 := context.WithValue(context.WithValue(context.WithValue(ctx, roleKey, []string{"acquire-user"}), subKey, "user-1"), chi.RouteCtxKey, rctx)
		w := httptest.NewRecorder()
		handler(w, httptest.NewRequest(http.MethodGet, target, strings.NewReader(body)).WithContext(rctx2))
		var out map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &out)
		if w.Code >= 300 {
			t.Fatalf("%s -> %d %s", target, w.Code, w.Body.String())
		}
		return out
	}
	asUser(s.createWanted, "/api/wanted", "", `{"tmdbId":990200,"mediaType":"movie","title":"Example Lantern Film","year":2025}`)
	movie := asUser(s.discoverMovie, "/api/discover/movie/990200", "990200", "")
	if req, _ := movie["request"].(map[string]any); req == nil || req["status"] != "awaiting" || req["approval"] != "awaiting" || req["mine"] != true {
		t.Errorf("the user's own request: %v", movie["request"])
	}
	if a, _ := movie["acquire"].(map[string]any); a == nil || a["tracked"] != true || a["heldForApproval"] != true || a["monitored"] != false ||
		a["episodes"] != float64(0) || a["movie"] != nil {
		t.Errorf("a movie awaiting approval: %v", movie["acquire"])
	}
	if movie["canRequest"] != true {
		t.Errorf("canRequest %v: the card's rule does not look at the request there is", movie["canRequest"])
	}

	// A movie the library holds: its one target, held and playable.
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990201, Kind: "movie", Title: "Example Held Film", Monitored: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyMovieHolding(ctx, "movie:990201", "catalog-2", "default", &store.HeldEpisode{ItemID: "item-9", Playable: true}); err != nil {
		t.Fatal(err)
	}
	_, held := page(t, h, "/api/discover/movie/990201")
	if a, _ := held["acquire"].(map[string]any); a == nil || a["held"] != float64(1) || a["episodes"] != float64(1) ||
		a["movie"].(map[string]any)["state"] != "held" || a["movie"].(map[string]any)["playable"] != true || held["request"] != nil {
		t.Errorf("a held movie: %v, request %v", held["acquire"], held["request"])
	}

	// A series acquire has no record of.
	_, quiet := page(t, h, "/api/discover/tv/990301")
	if a, _ := quiet["acquire"].(map[string]any); a == nil || a["tracked"] != false || quiet["request"] != nil {
		t.Errorf("an untracked series: %v, request %v", quiet["acquire"], quiet["request"])
	}
}
