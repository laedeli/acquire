package httpapi

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"

	"github.com/go-jose/go-jose/v4"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// The people of these tests: three users and an admin, by their subjects.
// Only the first was ever named, by the token of the console's sign-in it
// once asked with; a pass names nobody.
const (
	userA  = "user-a"
	userB  = "user-b"
	userC  = "user-c"
	admin1 = "admin-1"
	nameA  = "Person A"
)

// standInTitle is a title as the stand-in for TMDB knows it: the reference
// demo's open titles, and invented ones.
type standInTitle struct {
	kind   string // movie or tv, as TMDB says
	id     int64
	title  string
	date   string
	poster string
	recs   []int64
}

var standInTitles = []standInTitle{
	{"movie", 10378, "Big Buck Bunny", "2008-04-10", "/big-buck-bunny.png", []int64{45745, 9761}},
	{"movie", 9761, "Elephants Dream", "2006-03-24", "/elephants-dream.png", []int64{10378}},
	{"movie", 45745, "Sintel", "2010-09-27", "/sintel.png", []int64{10378, 9761, 133701, 33050}},
	{"movie", 133701, "Tears of Steel", "2012-09-26", "/tears-of-steel.png", nil},
	{"movie", 593048, "Spring", "2019-04-04", "/spring.png", nil},
	{"movie", 615324, "HERO", "2018-04-16", "/hero.png", nil},
	{"movie", 457784, "Agent 327: Operation Barbershop", "2017-05-15", "/agent-327.png", nil},
	{"tv", 33050, "Pioneer One", "2010-06-16", "/pioneer-one.png", []int64{45745}},
	{"movie", 990200, "Example Lantern Film", "", "/example-lantern.png", nil},
	{"movie", 990201, "Example Quiet Film", "", "/example-quiet.png", nil},
	// Invented titles whose words are no plain text as TMDB has them: a mark
	// that turns the text around, a line break and a tab, a joiner of the
	// text's own; and one too long for any field.
	{"movie", 990202, "Example\u202e Mirror\nFilm\twith\u2067 Marks", "2021-01-01", "/example-mirror.png", nil},
	{"movie", 990203, strings.Repeat("Example Very Long Film Title ", 6), "2022-02-02", "/example-long.png", nil},
	{"movie", 990204, "Example Ro\u200dse Film", "2023-03-03", "/example-rose.png", nil},
}

func standInByID(id int64) standInTitle {
	for _, t := range standInTitles {
		if t.id == id {
			return t
		}
	}
	return standInTitle{}
}

// entry is a title as TMDB lists one: in a search, a list, or what it
// recommends with another.
func (t standInTitle) entry(date string) map[string]any {
	e := map[string]any{"id": t.id, "media_type": t.kind, "poster_path": t.poster}
	if t.kind == "tv" {
		e["name"], e["first_air_date"] = t.title, date
	} else {
		e["title"], e["release_date"] = t.title, date
	}
	return e
}

// pngOf is a poster: two wide and three high.
func pngOf(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 3))); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// standInTMDB answers what acquire asks TMDB for the apps: a search, a
// title's details with the titles it recommends, the three lists, and the
// posters; anything else is 404. It counts the posters read.
func standInTMDB(t *testing.T) (*httptest.Server, func() int) {
	t.Helper()
	poster := pngOf(t)
	var mu sync.Mutex
	posters := 0
	day := func(d time.Duration) string { return time.Now().UTC().Add(d).Format("2006-01-02") }
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		list := func(entries ...map[string]any) {
			_ = json.NewEncoder(w).Encode(map[string]any{"page": 1, "results": entries})
		}
		path := r.URL.Path
		switch {
		case path == "/search/multi":
			list(standInByID(45745).entry("2010-09-27"), standInByID(10378).entry("2008-04-10"),
				standInByID(33050).entry("2010-06-16"), map[string]any{"id": 1, "media_type": "person", "name": "Someone"})
			return
		case path == "/trending/all/week":
			list(standInByID(45745).entry("2010-09-27"), standInByID(33050).entry("2010-06-16"), standInByID(593048).entry("2019-04-04"))
			return
		case path == "/movie/now_playing":
			e1, e2 := standInByID(615324).entry("2018-04-16"), standInByID(457784).entry("2017-05-15")
			delete(e1, "media_type")
			delete(e2, "media_type")
			list(e1, e2)
			return
		case path == "/movie/upcoming":
			// Coming soon: one ahead, one past, one with no day.
			ahead, past, undated := standInByID(990200).entry(day(30*24*time.Hour)), standInByID(133701).entry("2012-09-26"), standInByID(990201).entry("")
			for _, e := range []map[string]any{ahead, past, undated} {
				delete(e, "media_type")
			}
			list(ahead, past, undated)
			return
		case strings.HasPrefix(path, "/t/p/w342/"):
			name := strings.TrimPrefix(path, "/t/p/w342/")
			for _, st := range standInTitles {
				if "/"+name == st.poster {
					mu.Lock()
					posters++
					mu.Unlock()
					w.Header().Set("Content-Type", "image/png")
					_, _ = w.Write(poster)
					return
				}
			}
		case strings.HasPrefix(path, "/movie/"), strings.HasPrefix(path, "/tv/"):
			kind, id := "movie", strings.TrimPrefix(path, "/movie/")
			if strings.HasPrefix(path, "/tv/") {
				kind, id = "tv", strings.TrimPrefix(path, "/tv/")
			}
			for _, st := range standInTitles {
				if st.kind != kind || id != itoa64(st.id) {
					continue
				}
				d := st.entry(st.date)
				d["overview"] = "An open film of the reference demo."
				if st.id == 990203 {
					d["overview"] = strings.Repeat("An invented film's very long description. ", 20)
					d["genres"] = []map[string]any{{"id": 1, "name": "Example Genre One"}, {"id": 2, "name": "Example Genre Two"},
						{"id": 3, "name": "Example Genre Three"}}
				}
				if d["genres"] == nil {
					d["genres"] = []map[string]any{{"id": 16, "name": "Animation"}}
				}
				if kind == "tv" {
					d["number_of_seasons"], d["number_of_episodes"] = 1, 6
					d["seasons"] = []map[string]any{{"season_number": 1, "name": "Season 1", "episode_count": 6, "air_date": st.date}}
				} else {
					d["runtime"] = 14
				}
				var recs []map[string]any
				for _, rid := range st.recs {
					recs = append(recs, standInByID(rid).entry(standInByID(rid).date))
				}
				d["recommendations"] = map[string]any{"results": recs}
				d["similar"] = map[string]any{"results": []any{}}
				_ = json.NewEncoder(w).Encode(d)
				return
			}
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"status_code":34,"status_message":"The resource you requested could not be found."}`))
	}))
	t.Cleanup(srv.Close)
	return srv, func() int { mu.Lock(); defer mu.Unlock(); return posters }
}

func itoa64(n int64) string { return strconv.FormatInt(n, 10) }

// standInCatalog is the catalog's list of what the library holds: Sintel,
// as the item lib-sintel. A lookup by identity holds nothing.
func standInCatalog(t *testing.T) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/v1/holdings" || q.Get("page") == "" {
			http.NotFound(w, r)
			return
		}
		items := []map[string]any{}
		if q.Get("type") == "movie" {
			items = append(items, map[string]any{"itemId": "lib-sintel", "title": "Sintel", "year": 2010, "externalIds": map[string]string{"tmdb": "45745"}})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items, "page": 1, "pageSize": 1000, "total": len(items)})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// appsRig is acquire over a store in a schema of its own, with TMDB and the
// catalog stood in for, and passes of a stand-in portal-api for whom a test
// names.
type appsRig struct {
	t       *testing.T
	h       http.Handler
	st      *store.Store
	svc     *app.Service
	key     *ecdsa.PrivateKey
	now     time.Time
	posters func() int
}

func newAppsRig(t *testing.T) *appsRig {
	t.Helper()
	return newAppsRigOver(t, nil)
}

// newAppsRigOver is an appsRig whose TMDB is tm; nil for the stand-in.
func newAppsRigOver(t *testing.T, tm *tmdb.Client) *appsRig {
	t.Helper()
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set; skipping database tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `DROP SCHEMA IF EXISTS acquire_httpapi_apps_test CASCADE; CREATE SCHEMA acquire_httpapi_apps_test;`); err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	st, err := store.New(ctx, dsn+sep+"search_path=acquire_httpapi_apps_test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)

	fake, posters := standInTMDB(t)
	if tm == nil {
		tm = tmdb.New("test-key", "en-US")
		tm.HTTP, tm.BaseURL, tm.ImageBase = fake.Client(), fake.URL, fake.URL+"/t/p/"
	}
	kc := katalog.New("", standInCatalog(t).URL, nil)
	p := newPortal(t)
	cfg := config.Config{AdminRole: "zaentrum-admin", UserRole: "zaentrum-user", PortalAPIURL: p.srv.URL, PlatformURL: testPlatform}
	svc := app.New(cfg, st, nil, kc, tm, nil, nil)
	if err := svc.SeedSettings(ctx); err != nil {
		t.Fatal(err)
	}
	if err := svc.ReadLibraryIndex(ctx); err != nil {
		t.Fatal(err)
	}
	s := NewServer(cfg, svc, st, nil)
	now := time.Now()
	s.pass.now = func() time.Time { return now }
	return &appsRig{t: t, h: s.Handler(), st: st, svc: svc, key: p.keys[0], now: now, posters: posters}
}

// passFor is a pass for sub; an admin's for admin1.
func (e *appsRig) passFor(sub string) string {
	role := "user"
	if sub == admin1 {
		role = "admin"
	}
	return passOf(e.t, e.key, kid(e.key), jose.ES256, claimsAt(e.now, map[string]any{"sub": sub, "role": role}))
}

// do makes a call portal-api would make for sub ("" for none, with no pass).
func (e *appsRig) do(sub, method, target, body string) *httptest.ResponseRecorder {
	e.t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if sub != "" {
		req.Header.Set("Authorization", "Bearer "+e.passFor(sub))
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// read is a read for sub, decoded as portal-api decodes it; its body too.
func (e *appsRig) read(sub, target string) (any, string) {
	e.t.Helper()
	rec := e.do(sub, http.MethodGet, target, "")
	if rec.Code != http.StatusOK {
		e.t.Fatalf("GET %s for %s: %d %s", target, sub, rec.Code, rec.Body)
	}
	var v any
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		e.t.Fatalf("GET %s answered no JSON: %v", target, err)
	}
	return v, rec.Body.String()
}

// ask is the action request for sub.
func (e *appsRig) ask(sub, kind string, tmdbID int64) (int, map[string]any) {
	e.t.Helper()
	rec := e.do(sub, http.MethodPost, "/api/apps/requests", `{"kind":"`+kind+`","tmdb":`+itoa64(tmdbID)+`}`)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// byTitle is the row of a list with a title.
func byTitle(list any, title string) map[string]any {
	rows, _ := list.([]any)
	for _, r := range rows {
		if m, _ := r.(map[string]any); m["title"] == title {
			return m
		}
	}
	return nil
}

func titlesOf(list any) []string {
	var out []string
	rows, _ := list.([]any)
	for _, r := range rows {
		out = append(out, at(r, "title").(string))
	}
	return out
}

// seed is what was asked before the apps: Person A asked for Elephants Dream
// in the console, signed in with a token that names them.
func (e *appsRig) seed() {
	e.t.Helper()
	_, _, err := e.svc.Request(context.Background(), store.Wanted{TMDBID: 9761, MediaType: "movie", Title: "Elephants Dream", Year: 2006,
		PosterURL: "https://image.tmdb.org/t/p/w342/elephants-dream.png"},
		app.Requester{Sub: userA, Name: nameA})
	if err != nil {
		e.t.Fatal(err)
	}
}

// 19.C5, chapter 19: every route of the apps answers the person the pass
// names — the action asks for a title for them, and their requests page is
// theirs. Another person's pass is answered what is theirs: the requests
// they asked for, whether they asked for a title, whether they may. Who
// asked, by name, goes to an admin alone: no answer to a user names anyone,
// their own name included, as in the console.
func TestApps19EachPersonIsAnsweredWhatIsTheirs(t *testing.T) {
	e := newAppsRig(t)
	e.seed()

	// The action: Person A asks for Big Buck Bunny; asking again answers the
	// request there is; B asks for it too, and is among who asked.
	code, out := e.ask(userA, "movie", 10378)
	if code != http.StatusCreated || out["title"] != "Big Buck Bunny" || out["state"] != app.StateAwaiting || out["created"] != true {
		t.Fatalf("A asks for Big Buck Bunny: %d %v", code, out)
	}
	if code, out = e.ask(userA, "movie", 10378); code != http.StatusOK || out["created"] != false {
		t.Errorf("A asks again: %d %v", code, out)
	}
	if code, out = e.ask(userB, "movie", 10378); code != http.StatusOK || out["created"] != false || out["state"] != app.StateAwaiting {
		t.Errorf("B asks for it too: %d %v", code, out)
	}
	if code, _ = e.ask(userB, "series", 33050); code != http.StatusCreated {
		t.Fatalf("B asks for Pioneer One: %d", code)
	}

	// The requests page: each person's own; an admin's everyone's, named.
	for sub, want := range map[string][]string{
		userA:  {"Big Buck Bunny", "Elephants Dream"},
		userB:  {"Pioneer One", "Big Buck Bunny"},
		userC:  nil,
		admin1: {"Pioneer One", "Big Buck Bunny", "Elephants Dream"},
	} {
		v, _ := e.read(sub, "/api/apps/requests")
		if got := titlesOf(at(v, "requests")); !slices.Equal(got, want) {
			t.Errorf("%s's requests: %v, want %v", sub, got, want)
		}
		if l, ok := at(v, "requests").([]any); !ok || (want == nil && len(l) != 0) {
			t.Errorf("%s's requests are no list: %v", sub, v)
		}
	}
	v, _ := e.read(admin1, "/api/apps/requests")
	// The note is the names alone; how many more asked is the row's own field
	// (nobody named: no note, the count alone).
	for title, by := range map[string]struct {
		note string
		more float64
	}{"Elephants Dream": {nameA, 0}, "Big Buck Bunny": {nameA, 1}, "Pioneer One": {"", 1}} {
		row := byTitle(at(v, "requests"), title)
		if row == nil || (row["note"] == nil && by.note != "") || (row["note"] != nil && row["note"] != by.note) ||
			row["more"] != by.more || row["state"] != app.StateAwaiting || row["askedAt"] == nil {
			t.Errorf("the admin's row of %s: %v, want %q and %v more", title, row, by.note, by.more)
		}
	}

	// One title's page, for each.
	for sub, want := range map[string]struct{ mine, canAsk bool }{
		userA: {true, false}, userB: {true, false}, userC: {false, true}, admin1: {false, true},
	} {
		v, _ := e.read(sub, "/api/apps/titles/movie/10378")
		if at(v, "state") != app.StateAwaiting || at(v, "mine") != want.mine || at(v, "canAsk") != want.canAsk || at(v, "askedAt") == nil {
			t.Errorf("Big Buck Bunny's page for %s: %v", sub, v)
		}
		if by := at(v, "askedBy"); (sub == admin1) != (by != nil) {
			t.Errorf("Big Buck Bunny's page for %s says who asked: %v", sub, by)
		}
	}
	if v, _ := e.read(admin1, "/api/apps/titles/movie/10378"); fmt.Sprint(at(v, "askedBy")) != "["+nameA+"]" || at(v, "more") != 1.0 {
		t.Errorf("an admin is told who asked: %v and %v more", at(v, "askedBy"), at(v, "more"))
	}

	// A library title's page: the request's state for everyone, who asked
	// for an admin alone.
	for sub, mine := range map[string]bool{userA: true, userC: false, admin1: false} {
		v, _ := e.read(sub, "/api/apps/library/movie/10378")
		if at(v, "requested") != app.StateAwaiting || at(v, "mine") != mine || (sub == admin1) != (at(v, "askedBy") != nil) {
			t.Errorf("the section on Big Buck Bunny for %s: %v", sub, v)
		}
	}

	// No answer to a user names anyone.
	for _, sub := range []string{userA, userB, userC} {
		for _, target := range []string{"/api/apps/requests", "/api/apps/titles/movie/10378", "/api/apps/titles/movie/9761",
			"/api/apps/titles/series/33050", "/api/apps/library/movie/10378", "/api/apps/library/movie/45745", "/api/apps/find?q=si"} {
			if _, body := e.read(sub, target); strings.Contains(body, nameA) || strings.Contains(body, "askedBy") ||
				strings.Contains(body, `"more"`) {
				t.Errorf("GET %s for %s names who asked: %s", target, sub, body)
			}
		}
	}

	// Declined: an admin declines Pioneer One. A user is refused it, and
	// offered no request; an admin asking approves it.
	w, err := e.st.FindRequestFor(context.Background(), 33050, []string{"series", "tv"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.DeclineRequest(context.Background(), w.ID, admin1); err != nil {
		t.Fatal(err)
	}
	if code, _ := e.ask(userA, "series", 33050); code != http.StatusConflict {
		t.Errorf("A asks for a declined title: %d", code)
	}
	if v, _ := e.read(userC, "/api/apps/titles/series/33050"); at(v, "state") != app.StateDeclined || at(v, "canAsk") != false || at(v, "length") != "1 season" {
		t.Errorf("a declined title's page for a user: %v", v)
	}
	if v, _ := e.read(admin1, "/api/apps/titles/series/33050"); at(v, "canAsk") != true {
		t.Errorf("a declined title's page for an admin: %v", v)
	}
	if code, out := e.ask(admin1, "series", 33050); code != http.StatusOK || out["state"] == app.StateDeclined {
		t.Errorf("an admin asks for a declined title: %d %v", code, out)
	}

	// Held: the library holds Sintel. Nobody asks for it; its card opens the
	// app's own title page.
	if code, _ := e.ask(userA, "movie", 45745); code != http.StatusConflict {
		t.Errorf("A asks for a title the library holds: %d", code)
	}
	if v, _ := e.read(userA, "/api/apps/titles/movie/45745"); at(v, "state") != app.StateHeld || at(v, "held") != true ||
		at(v, "libraryId") != "lib-sintel" || at(v, "canAsk") != false {
		t.Errorf("Sintel's page: %v", v)
	}
}

// Chapter 19: the search group answers from the second character typed, each
// title with its state, and the catalog's id of one the library holds;
// discover's rows are TMDB's lists — coming soon is what comes out from
// today on —; a title's page and a library title's section say what TMDB
// recommends with it. Values a route takes are checked: a kind it has no
// page of, an id that is no whole number written plainly, a body that is no
// request.
func TestApps19TheReadsAndWhatTheyTake(t *testing.T) {
	e := newAppsRig(t)
	if code, _ := e.ask(userA, "movie", 10378); code != http.StatusCreated {
		t.Fatal(code)
	}
	for _, q := range []string{"", "s", "%20s%20", "%20"} {
		if v, _ := e.read(userA, "/api/apps/find?q="+q); len(at(v, "titles").([]any)) != 0 {
			t.Errorf("a search for %q: %v", q, v)
		}
	}
	v, _ := e.read(userA, "/api/apps/find?q=si")
	if got := titlesOf(at(v, "titles")); !slices.Equal(got, []string{"Sintel", "Big Buck Bunny", "Pioneer One"}) {
		t.Errorf("a search: %v", got)
	}
	if s := byTitle(at(v, "titles"), "Sintel"); s["held"] != true || s["libraryId"] != "lib-sintel" || s["state"] != app.StateHeld ||
		s["line"] != "2010 · movie" || s["poster"] != app.AppsPictures+"sintel.png" {
		t.Errorf("Sintel, found: %v", s)
	}
	if b := byTitle(at(v, "titles"), "Big Buck Bunny"); b["held"] != false || b["libraryId"] != nil || b["state"] != app.StateAwaiting {
		t.Errorf("Big Buck Bunny, found: %v", b)
	}
	if p := byTitle(at(v, "titles"), "Pioneer One"); p["kind"] != "series" || p["line"] != "2010 · series" || p["state"] != nil {
		t.Errorf("Pioneer One, found: %v", p)
	}

	for list, want := range map[string][]string{
		"trending": {"Sintel", "Pioneer One", "Spring"},
		"new":      {"HERO", "Agent 327: Operation Barbershop"},
		"soon":     {"Example Lantern Film"},
	} {
		v, _ := e.read(userA, "/api/apps/discover/"+list)
		if got := titlesOf(at(v, "titles")); !slices.Equal(got, want) {
			t.Errorf("discover %s: %v, want %v", list, got, want)
		}
	}
	if v, _ := e.read(userA, "/api/apps/discover/soon"); !strings.HasPrefix(at(v, "titles.0.line").(string), "out ") {
		t.Errorf("coming soon says when: %v", v)
	}
	if rec := e.do(userA, http.MethodGet, "/api/apps/discover/popular", ""); rec.Code != http.StatusNotFound {
		t.Errorf("a list acquire has none of: %d", rec.Code)
	}

	// Sintel's page in the library: no request; what TMDB recommends with
	// it, each with its state.
	v, _ = e.read(userA, "/api/apps/library/movie/45745")
	if at(v, "requested") != nil || at(v, "askedAt") != nil || at(v, "mine") != false {
		t.Errorf("Sintel's section: %v", v)
	}
	if got := titlesOf(at(v, "similar")); !slices.Equal(got, []string{"Big Buck Bunny", "Elephants Dream", "Tears of Steel", "Pioneer One"}) {
		t.Errorf("titles alike Sintel: %v", got)
	}
	if b := byTitle(at(v, "similar"), "Big Buck Bunny"); b["state"] != app.StateAwaiting || b["held"] != false {
		t.Errorf("Big Buck Bunny, alike: %v", b)
	}
	// One TMDB does not know: no request, nothing alike, and no error — a
	// library title's section never fails the page.
	if v, _ := e.read(userA, "/api/apps/library/movie/999999"); at(v, "requested") != nil || len(at(v, "similar").([]any)) != 0 {
		t.Errorf("a title TMDB does not know: %v", v)
	}
	v, _ = e.read(userA, "/api/apps/titles/movie/10378")
	if at(v, "title") != "Big Buck Bunny" || at(v, "year") != float64(2008) || at(v, "length") != "14 min" || at(v, "about") == nil ||
		!slices.Equal(titlesOf(at(v, "similar")), []string{"Sintel", "Elephants Dream"}) {
		t.Errorf("Big Buck Bunny's page: %v", v)
	}
	if s := byTitle(at(v, "similar"), "Sintel"); s["libraryId"] != "lib-sintel" || s["state"] != app.StateHeld {
		t.Errorf("Sintel, alike Big Buck Bunny: %v", s)
	}

	for target, want := range map[string]int{
		"/api/apps/titles/tv/10378":       http.StatusNotFound,
		"/api/apps/titles/movie/999999":   http.StatusNotFound,
		"/api/apps/titles/movie/+10378":   http.StatusBadRequest,
		"/api/apps/titles/movie/010378":   http.StatusBadRequest,
		"/api/apps/titles/movie/0":        http.StatusBadRequest,
		"/api/apps/titles/movie/-1":       http.StatusBadRequest,
		"/api/apps/titles/movie/ten":      http.StatusBadRequest,
		"/api/apps/library/series/x":      http.StatusBadRequest,
		"/api/apps/library/episode/10378": http.StatusNotFound,
	} {
		if rec := e.do(userA, http.MethodGet, target, ""); rec.Code != want {
			t.Errorf("GET %s: %d, want %d", target, rec.Code, want)
		}
	}
	for _, body := range []string{`not json`, `{"kind":"movie","tmdb":10378} {"kind":"movie","tmdb":9761}`, `{"kind":"movie","tmdb":10378} trailing`,
		`{"kind":"movie","tmdb":"10378"}`, `{"kind":"tv","tmdb":10378}`, `{"kind":"movie"}`, `{"kind":"movie","tmdb":10378,"title":"Another"}`,
		`{"kind":"movie","tmdb":-1}`, `{"kind":"movie","tmdb":10378,"x":"` + strings.Repeat("a", 5000) + `"}`} {
		if rec := e.do(userA, http.MethodPost, "/api/apps/requests", body); rec.Code != http.StatusBadRequest {
			t.Errorf("the body %.60s: %d", body, rec.Code)
		}
	}
	if code, _ := e.ask(userA, "movie", 999999); code != http.StatusNotFound {
		t.Errorf("asking for a title TMDB does not know: %d", code)
	}
}

// inText is a place in a declared text where a value goes.
var inText = regexp.MustCompile(`\{([^{}|]+)(?:\|[^{}]*)?\}`)

// optional are the values a title has only where it is so: its state, the
// catalog's id, the request there is, who asked for it, for an admin, and
// when.
var optional = map[string]bool{"state": true, "libraryId": true, "requested": true, "askedBy": true, "askedAt": true,
	"note": true, "episodes": true, "heldEpisodes": true, "downloaded": true, "amount": true, "speed": true, "timeLeft": true,
	"lastReport": true, "more": true, "approvedBy": true, "reason": true}

// howFarValues are the values of how far a request is, which only a request
// on its way, or of a series, has (TestApps19HowFarARequestIs).
var howFarValues = map[string]bool{"episodes": true, "heldEpisodes": true, "downloaded": true, "amount": true, "speed": true,
	"timeLeft": true, "lastReport": true, "approvedBy": true, "reason": true}

// texts are the declared texts of a card.
func (c *appsCard) texts() []string {
	out := []string{c.Title, c.Line, c.Picture}
	if c.Badge != nil {
		out = append(out, c.Badge.Text)
	}
	for o := c.Open; o != nil; o = o.Else {
		out = append(out, o.Item)
		for _, w := range o.With {
			out = append(out, w)
		}
	}
	return out
}

// 19.6: each read answers what its template needs: rows where items says,
// something in them, and in every row a value for every place a declared
// text names, but for those a title has only where it is so; every picture a
// path under the section's pictures, served as a PNG of 2 MiB at the most,
// read from TMDB once; a name that is no poster's is 404. And with a pass,
// every call the section declares is answered.
func TestApps19EachReadAnswersWhatItsTemplateNeeds(t *testing.T) {
	e := newAppsRig(t)
	e.seed()
	pictures := map[string]bool{}
	rowsHold := func(where string, rows any, texts []string) {
		t.Helper()
		list, ok := rows.([]any)
		if !ok || len(list) == 0 {
			t.Errorf("%s: no rows, or none in them: %v", where, rows)
			return
		}
		for _, row := range list {
			for _, text := range texts {
				for _, m := range inText.FindAllStringSubmatch(text, -1) {
					if v := at(row, m[1]); v == nil && !optional[m[1]] {
						t.Errorf("%s: a row has no %q: %v", where, m[1], row)
					}
				}
			}
			if p, ok := at(row, "poster").(string); ok {
				pictures[p] = true
			}
		}
	}
	for _, c := range appsSectionDoc().Contributions {
		var answer any
		if c.Read != nil {
			answer, _ = e.read(userA, filledPath(c.Read.Path, c.Params, givenFor(c)))
		}
		s := c.Show
		switch s.Template {
		case "cards":
			rowsHold(c.Key, at(answer, s.Items), s.Card.texts())
		case "list":
			if list, _ := at(answer, s.Items).([]any); len(list) != 1 {
				t.Errorf("%s: %v", c.Key, answer)
			}
			row := []string{s.Row.Title, s.Row.Line, s.Row.Picture, s.Row.Note, s.Row.Status.Text, s.Row.Time}
			rowsHold(c.Key, at(answer, s.Items), row)
			admins, _ := e.read(admin1, filledPath(c.Read.Path, nil, nil))
			rowsHold(c.Key+", an admin's", at(admins, s.Items), append(row, "{askedBy}"))
			if at(admins, s.Items+".0.note") != nameA {
				t.Errorf("%s, an admin's: %v", c.Key, admins)
			}
			empty, _ := e.read(userC, filledPath(c.Read.Path, nil, nil))
			if list, ok := at(empty, s.Items).([]any); !ok || len(list) != 0 {
				t.Errorf("%s of a person who asked for nothing: %v", c.Key, empty)
			}
		case "rows":
			for _, r := range s.Rows {
				v, _ := e.read(userA, r.Read.Path)
				rowsHold(c.Key+" · "+r.Title, at(v, r.Items), r.Card.texts())
			}
		case "facts":
			// On Sintel's page, which nobody asked for, only the facts that
			// need no request.
			for _, f := range s.Facts {
				for _, m := range inText.FindAllStringSubmatch(f.Text+f.Time, -1) {
					if at(answer, m[1]) == nil && !optional[m[1]] {
						t.Errorf("%s: the fact %q has no %q: %v", c.Key, f.Label, m[1], answer)
					}
				}
			}
			asked, _ := e.read(admin1, "/api/apps/library/movie/9761")
			for _, f := range s.Facts {
				for _, m := range inText.FindAllStringSubmatch(f.Text+f.Time, -1) {
					if at(asked, m[1]) == nil && !howFarValues[m[1]] {
						t.Errorf("%s, a title asked for, to an admin: the fact %q has no %q: %v", c.Key, f.Label, m[1], asked)
					}
				}
			}
		case "detail":
			for _, text := range []string{s.Title, s.Picture, s.Text, s.Status.Text} {
				for _, m := range inText.FindAllStringSubmatch(text, -1) {
					if at(answer, m[1]) == nil && !optional[m[1]] {
						t.Errorf("%s: no %q: %v", c.Key, m[1], answer)
					}
				}
			}
			for _, f := range s.Facts {
				for _, m := range inText.FindAllStringSubmatch(f.Text+f.Time, -1) {
					if at(answer, m[1]) == nil && !optional[m[1]] {
						t.Errorf("%s: the fact %q has no %q: %v", c.Key, f.Label, m[1], answer)
					}
				}
			}
			for _, a := range s.Actions {
				for _, w := range a.With {
					for _, m := range inText.FindAllStringSubmatch(w, -1) {
						if at(answer, m[1]) == nil {
							t.Errorf("%s: the action %q takes %q, which the page has not: %v", c.Key, a.Key, m[1], answer)
						}
					}
				}
			}
			pictures[at(answer, "poster").(string)] = true
			rowsHold(c.Key+" · "+s.Sections[0].Title, at(answer, s.Sections[0].Items), s.Sections[0].Card.texts())
		}
	}

	if len(pictures) < 8 {
		t.Errorf("the reads name %d pictures", len(pictures))
	}
	for p := range pictures {
		if !strings.HasPrefix(p, app.AppsPictures) {
			t.Errorf("the picture %q is no path under %q", p, app.AppsPictures)
			continue
		}
		for i := 0; i < 2; i++ {
			rec := e.do(userA, http.MethodGet, p, "")
			if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" || rec.Body.Len() > 2<<20 {
				t.Errorf("%s: %d %s, %d bytes", p, rec.Code, rec.Header().Get("Content-Type"), rec.Body.Len())
				continue
			}
			if _, err := png.Decode(bytes.NewReader(rec.Body.Bytes())); err != nil {
				t.Errorf("%s: %v", p, err)
			}
		}
	}
	if n := e.posters(); n != len(pictures) {
		t.Errorf("TMDB was asked for %d posters, for %d pictures each read twice", n, len(pictures))
	}
	for _, name := range []string{"another.png", "sintel.gif", "..%2F..%2Fetc%2Fpasswd", "sintel", "%2E%2E.png"} {
		if rec := e.do(userA, http.MethodGet, app.AppsPictures+name, ""); rec.Code != http.StatusNotFound {
			t.Errorf("the picture %q: %d", name, rec.Code)
		}
	}

	// With a pass, every call the section declares is answered.
	for _, c := range declaredCalls() {
		path := c.path
		if strings.HasPrefix(path, app.AppsPictures) {
			path = app.AppsPictures + "big-buck-bunny.png"
		}
		if rec := e.do(userB, c.method, path, c.body); rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Errorf("%s %s with a pass: %d %s", c.method, path, rec.Code, rec.Body)
		}
	}
}

// logged is what the log says while fn runs.
func logged(t *testing.T, fn func()) string {
	t.Helper()
	var mu sync.Mutex
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(writerFunc(func(p []byte) (int, error) {
		mu.Lock()
		defer mu.Unlock()
		return buf.Write(p)
	}))
	defer log.SetOutput(prev)
	fn()
	mu.Lock()
	defer mu.Unlock()
	return buf.String()
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(p []byte) (int, error) { return f(p) }

// noPlain reports whether an answer, as its JSON body, holds a text that is
// no plain text as the apps take it: one with a control character or a
// bidirectional formatting character.
func noPlain(body string) bool {
	var v any
	if err := json.Unmarshal([]byte(body), &v); err != nil {
		return true
	}
	var walk func(v any) bool
	walk = func(v any) bool {
		switch v := v.(type) {
		case string:
			return strings.IndexFunc(v, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) }) >= 0
		case []any:
			return slices.ContainsFunc(v, walk)
		case map[string]any:
			for _, x := range v {
				if walk(x) {
					return true
				}
			}
		}
		return false
	}
	return walk(v)
}

// Review of the apps' contributions, M1 and its second look: what a
// request's title is called in the apps is TMDB's name of it, read as the
// request is made, never the words it was asked for with in the console —
// those are its first asker's, and everyone who asked after is shown the
// title, and the admins. Where TMDB has no name for it, the words are shown
// to their writer alone; anyone else reads neutral words, with no year and
// no poster. And every text an answer gives is plain, cut to its field's
// limit as portal-api cuts it: TMDB's and a request's words alike.
func TestApps19ATitleIsTMDBsNeverTheWordsItWasAskedWith(t *testing.T) {
	e := newAppsRig(t)
	ctx := context.Background()
	const words = "Example words chosen by person A"
	if _, _, err := e.svc.Request(ctx, store.Wanted{TMDBID: 133701, MediaType: "movie", Title: words, Year: 1999,
		PosterURL: "https://image.tmdb.org/t/p/w342/example-mirror.png"}, app.Requester{Sub: userA, Name: nameA}); err != nil {
		t.Fatal(err)
	}
	// A title TMDB does not know: the words it was asked for with are all
	// there is, plain, and its writer's alone.
	for _, sub := range []string{userA, userB} {
		if _, _, err := e.svc.Request(ctx, store.Wanted{TMDBID: 990999, MediaType: "movie", Title: "Example\u2067 Unknown\tTitle\n",
			Year: 2001}, app.Requester{Sub: sub}); err != nil {
			t.Fatal(err)
		}
	}
	if code, out := e.ask(userB, "movie", 133701); code != http.StatusOK || out["title"] != "Tears of Steel" {
		t.Fatalf("B asks for the title A asked for: %d %v", code, out)
	}
	for _, sub := range []string{userA, userB, admin1} {
		v, body := e.read(sub, "/api/apps/requests")
		if strings.Contains(body, words) {
			t.Errorf("%s is shown the words A asked with: %s", sub, body)
		}
		row := byTitle(at(v, "requests"), "Tears of Steel")
		if row == nil || at(row, "line") != "2012 · movie" || at(row, "poster") != app.AppsPictures+"tears-of-steel.png" {
			t.Errorf("%s's row of Tears of Steel: %v", sub, row)
		}
	}
	if v, _ := e.read(userA, "/api/apps/requests"); byTitle(at(v, "requests"), "Example Unknown Title") == nil {
		t.Errorf("a title TMDB does not know, as it was asked for, plain: %v", titlesOf(at(v, "requests")))
	}
	for sub, title := range map[string]string{userB: "A title you asked for", admin1: "A title someone asked for"} {
		v, body := e.read(sub, "/api/apps/requests")
		row := byTitle(at(v, "requests"), title)
		if strings.Contains(body, "Unknown") || row == nil || at(row, "line") != "movie" || at(row, "poster") != nil {
			t.Errorf("%s's row of a title TMDB does not know: %v", sub, row)
		}
	}

	// Words of TMDB's own that are no plain text, and too long.
	if code, out := e.ask(userC, "movie", 990202); code != http.StatusCreated || out["title"] != "Example Mirror Film with Marks" {
		t.Errorf("the toast's title: %d %q", code, out["title"])
	}
	if code, out := e.ask(userC, "movie", 990203); code != http.StatusCreated || len([]rune(out["title"].(string))) > 110 {
		t.Errorf("the toast's title of a long one: %d %v", code, out)
	}
	if code, out := e.ask(userC, "movie", 990204); code != http.StatusCreated || out["title"] != "Example Ro\u200Dse Film" {
		t.Errorf("a joiner is the text's own: %d %q", code, out["title"])
	}
	v, body := e.read(userC, "/api/apps/requests")
	if noPlain(body) {
		t.Errorf("the requests page holds what is no plain text: %q", body)
	}
	long := byTitle(at(v, "requests"), strings.TrimSpace(string([]rune(strings.Repeat("Example Very Long Film Title ", 6))[:79]))+"…")
	if long == nil || byTitle(at(v, "requests"), "Example Mirror Film with Marks") == nil {
		t.Errorf("the rows, plain and cut to a row's 80 characters: %v", titlesOf(at(v, "requests")))
	}
	d, body := e.read(userC, "/api/apps/titles/movie/990203")
	if noPlain(body) || len([]rune(at(d, "title").(string))) != 120 || !strings.HasSuffix(at(d, "title").(string), "…") ||
		len([]rune(at(d, "about").(string))) > 600 || !strings.HasSuffix(at(d, "about").(string), "…") {
		t.Errorf("a long title's page: %q", body)
	}
	if g, _ := at(d, "genres").([]any); len(g) != 2 {
		t.Errorf("the genres, joined, within a fact's 40 characters: %v", at(d, "genres"))
	}
	if _, body := e.read(userC, "/api/apps/titles/movie/990202"); noPlain(body) {
		t.Errorf("a title's page holds what is no plain text: %q", body)
	}
}

// Review of the apps' contributions, L1: a request from the apps by anyone
// but an admin awaits an admin's approval, requests.autoApprove or not —
// whom portal-api gives a pass is not whom acquire's own user role lets
// ask —; an admin's is approved, as in the console; and the console's
// requests are approved by the setting as before.
func TestApps19ARequestFromTheAppsAwaitsAnAdmin(t *testing.T) {
	e := newAppsRig(t)
	ctx := context.Background()
	if _, err := e.svc.PutRequestSettings(ctx, app.RequestSettings{AutoApprove: true}, 0, "admin"); err != nil {
		t.Fatal(err)
	}
	if code, out := e.ask(userB, "movie", 133701); code != http.StatusCreated || out["state"] != app.StateAwaiting {
		t.Errorf("a user asks in the apps: %d %v", code, out)
	}
	if code, out := e.ask(admin1, "movie", 593048); code != http.StatusCreated || out["state"] != app.StateAsked {
		t.Errorf("an admin asks in the apps: %d %v", code, out)
	}
	if _, _, err := e.svc.Request(ctx, store.Wanted{TMDBID: 10378, MediaType: "movie", Title: "Big Buck Bunny", Year: 2008},
		app.Requester{Sub: userC}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[int64]string{133701: store.ApprovalAwaiting, 593048: store.ApprovalApproved, 10378: store.ApprovalApproved} {
		w, err := e.st.FindRequestFor(ctx, id, []string{"movie"})
		if err != nil || w.Approval != want {
			t.Errorf("the request for %d: %q %v, want %q", id, w.Approval, err, want)
		}
	}
	// Another user asking for the title that awaits approval approves
	// nothing; an admin asking in the apps approves it.
	if code, out := e.ask(userC, "movie", 133701); code != http.StatusOK || out["state"] != app.StateAwaiting {
		t.Errorf("another user asks for it: %d %v", code, out)
	}
	if code, out := e.ask(admin1, "movie", 133701); code != http.StatusOK || out["state"] != app.StateAsked {
		t.Errorf("an admin asks for it: %d %v", code, out)
	}
}

// Review of the apps' contributions, L3: a TMDB call that fails on the way
// answers an error that names the address it called, and a v3 key's address
// carries the key: what acquire logs of it never does, not a piece of it.
// Each read of the apps that logs TMDB failing, and a request made, are made
// against a TMDB that is not there.
func TestApps19TMDBsKeyIsNeverLogged(t *testing.T) {
	const key = "v3Kq7Zt4Wm2Pv8Rs6Nx3"
	tm := tmdb.New(key, "en-US")
	tm.BaseURL, tm.ImageBase = "http://127.0.0.1:1", "http://127.0.0.1:1/t/p/"
	e := newAppsRigOver(t, tm)
	out := logged(t, func() {
		if _, _, err := e.svc.Request(context.Background(), store.Wanted{TMDBID: 9761, MediaType: "movie", Title: "Elephants Dream"},
			app.Requester{Sub: userA}); err != nil {
			t.Fatal(err)
		}
		for target, want := range map[string]int{
			"/api/apps/find?q=sintel":       http.StatusBadGateway,
			"/api/apps/discover/trending":   http.StatusBadGateway,
			"/api/apps/library/movie/45745": http.StatusOK,
			"/api/apps/requests":            http.StatusOK,
			"/api/apps/titles/movie/45745":  http.StatusBadGateway,
			app.AppsPictures + "sintel.png": http.StatusBadGateway,
		} {
			if rec := e.do(userA, http.MethodGet, target, ""); rec.Code != want || pieceOfKey(rec.Body.String(), key) != "" {
				t.Errorf("GET %s: %d %s, want %d", target, rec.Code, rec.Body, want)
			}
		}
		if code, _ := e.ask(userA, "movie", 10378); code != http.StatusBadGateway {
			t.Errorf("asking with TMDB away: %d", code)
		}
	})
	if piece := pieceOfKey(out, key); piece != "" {
		t.Errorf("the log holds TMDB's key, %q of it:\n%s", piece, out)
	}
	for _, line := range []string{"TMDB's search for the apps", "TMDB's list trending for the apps", "the titles alike of movie 45745",
		"TMDB's names of the titles of the requests page", "TMDB's name of movie 9761, for a request of it"} {
		if !strings.Contains(out, line) {
			t.Errorf("no line %q in the log:\n%s", line, out)
		}
	}
	if !strings.Contains(out, "api_key=…") {
		t.Errorf("the log names no address TMDB was called at:\n%s", out)
	}
}

// pieceOfKey is the first piece of key, eight characters long, that text
// holds, else "": a key cut short in a log is still a key told.
func pieceOfKey(text, key string) string {
	r := []rune(key)
	for i := 0; i+8 <= len(r); i++ {
		if piece := string(r[i : i+8]); strings.Contains(text, piece) {
			return piece
		}
	}
	return ""
}

// Review of the apps' contributions, N1: acquire's own database failing as
// a request is made is a 500 that says so, never TMDB's 502.
func TestApps19AStoreThatFailsIsNoTMDBError(t *testing.T) {
	e := newAppsRig(t)
	e.st.Close()
	var code int
	var body string
	out := logged(t, func() {
		rec := e.do(userA, http.MethodPost, "/api/apps/requests", `{"kind":"movie","tmdb":10378}`)
		code, body = rec.Code, rec.Body.String()
	})
	if code != http.StatusInternalServerError || !strings.Contains(body, app.ErrRequestNotKept.Error()) || strings.Contains(body, "TMDB") {
		t.Errorf("a request the database does not keep: %d %s", code, body)
	}
	if !strings.Contains(out, "a request from the apps for movie 10378") || strings.Contains(out, "TMDB's details") {
		t.Errorf("logged as:\n%s", out)
	}
}

// Review of #15, gap 2: a title TMDB names with nothing to show is no title
// to show or ask for: its page and the action answer 404, as for a title
// TMDB does not know — never a 502 that says to try again.
func TestApps19ATitleNamedWithNothingToShowIsNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/movie/990556" {
			_ = json.NewEncoder(w).Encode(map[string]any{"id": 990556, "title": "⁧⁩ ‎", "release_date": "2010-09-27"})
			return
		}
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"status_code":34,"status_message":"The resource you requested could not be found."}`))
	}))
	t.Cleanup(srv.Close)
	tm := tmdb.New("test-key", "en-US")
	tm.HTTP, tm.BaseURL = srv.Client(), srv.URL
	e := newAppsRigOver(t, tm)
	if rec := e.do(userA, http.MethodGet, "/api/apps/titles/movie/990556", ""); rec.Code != http.StatusNotFound {
		t.Errorf("the title's page: %d %s", rec.Code, rec.Body)
	}
	if code, out := e.ask(userA, "movie", 990556); code != http.StatusNotFound {
		t.Errorf("asking for it: %d %v", code, out)
	}
}

// laedeli/acquire#16: the title's page offers withdraw to one who asked,
// asked first; taking it back answers as the action's toast needs. One who
// did not ask is refused 409, a title nobody asks for 404. The console
// takes back the caller's own ask too.
func TestApps19APersonTakesBackTheirOwnAsk(t *testing.T) {
	e := newAppsRig(t)
	e.seed() // A asks for Elephants Dream
	if code, _ := e.ask(userB, "movie", 9761); code != http.StatusOK {
		t.Fatalf("B asks too: %d", code)
	}
	page := func(sub string) map[string]any {
		v, _ := e.read(sub, "/api/apps/titles/movie/9761")
		return v.(map[string]any)
	}
	if page(userA)["canWithdraw"] != true || page(userC)["canWithdraw"] != false {
		t.Errorf("withdraw offered: A %v, C %v", page(userA)["canWithdraw"], page(userC)["canWithdraw"])
	}
	withdraw := func(sub string) (int, map[string]any) {
		rec := e.do(sub, http.MethodPost, appsWithdrawPath, `{"kind":"movie","tmdb":9761}`)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, _ := withdraw(userC); code != http.StatusConflict {
		t.Errorf("one who did not ask: %d", code)
	}
	if code, out := withdraw(userA); code != http.StatusOK || out["title"] != "Elephants Dream" || out["ended"] != false {
		t.Errorf("A takes theirs back: %d %v", code, out)
	}
	if page(userA)["canWithdraw"] != false || page(userA)["canAsk"] != true {
		t.Errorf("A's page after: %v", page(userA))
	}
	if code, out := withdraw(userB); code != http.StatusOK || out["ended"] != true {
		t.Errorf("B, the last: %d %v", code, out)
	}
	if code, _ := withdraw(userB); code != http.StatusNotFound {
		t.Errorf("a title nobody asks for: %d", code)
	}
	for _, body := range []string{`{"kind":"tv","tmdb":9761}`, `{"kind":"movie"}`, `{"kind":"movie","tmdb":9761,"x":1}`} {
		if rec := e.do(userA, http.MethodPost, appsWithdrawPath, body); rec.Code != http.StatusBadRequest {
			t.Errorf("the body %s: %d", body, rec.Code)
		}
	}

	// The console: the caller's own ask, by the request's id.
	w, _, err := e.svc.Request(context.Background(), store.Wanted{TMDBID: 133701, MediaType: "movie", Title: "Tears of Steel"},
		app.Requester{Sub: userA})
	if err != nil {
		t.Fatal(err)
	}
	s := NewServer(config.Config{AdminRole: "zaentrum-admin", UserRole: "zaentrum-user"}, e.svc, e.st, nil)
	if rec := asPerson(s.withdrawWanted, http.MethodPost, "/", "", userB, "", []string{"zaentrum-user"}, "id", w.ID); rec.Code != http.StatusConflict {
		t.Errorf("the console, one who did not ask: %d", rec.Code)
	}
	if rec := asPerson(s.withdrawWanted, http.MethodPost, "/", "", userA, "", []string{"zaentrum-user"}, "id", w.ID); rec.Code != http.StatusOK ||
		!strings.Contains(rec.Body.String(), `"ended":true`) {
		t.Errorf("the console, its asker: %d %s", rec.Code, rec.Body)
	}
	if rec := asPerson(s.withdrawWanted, http.MethodPost, "/", "", userA, "", nil, "id", w.ID); rec.Code != http.StatusNotFound {
		t.Errorf("the console, a request gone: %d", rec.Code)
	}
}
