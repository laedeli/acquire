package httpapi

// What a person limited to some libraries is answered, route by route, over
// the router and its sign-in: a title the library holds only outside their
// libraries reads as one it does not hold.

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	oidc "github.com/coreos/go-oidc/v3/oidc"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/sse"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// The fake catalog: two libraries, and what each item of the tests is in and
// rated. "item-kids" is in the library the limited person sees and within the
// capped one's age; every other item is in another library and above it.
type limitCatalog struct {
	*httptest.Server
	mu sync.Mutex
	// old: a catalog from before the libraries — it takes no notice of the
	// parameter, and says nothing of holding an answer to it.
	old bool
	// none: nobody holds any of the tests' titles. down: the holdings are
	// not answered. mute: katalog-manager fails.
	none, down, mute bool
	// unnamed are the titles held as items without an identity, as the
	// listing gives them.
	unnamed []katalog.ListedTitle
	asked   []string // the paths asked
	auth    []string // the Authorization of each /query
}

var limitItems = map[string]struct {
	library, title string
	age            int
}{
	"item-kids":  {"kids", "Example Plain Film", 6},
	"item-films": {"films", "Example Held Film", 16},
	"item-show":  {"films", "Example Harbour Show", 16},
	"item-ep":    {"films", "Example Harbour Show", 16},
}

func newLimitCatalog(t *testing.T) *limitCatalog {
	t.Helper()
	c := &limitCatalog{}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.asked = append(c.asked, r.URL.Path)
		q := r.URL.Query()
		shows := func(id string) bool {
			if age, err := strconv.Atoi(q.Get("max_rating")); err == nil && limitItems[id].age > age {
				return false
			}
			if c.old || !q.Has("libraries") {
				return true
			}
			return slices.Contains(strings.Split(q.Get("libraries"), ","), limitItems[id].library)
		}
		held := func() {
			if !c.old && q.Has("libraries") {
				w.Header().Set("X-Katalog-Held-To", "libraries")
			}
		}
		switch r.URL.Path {
		case "/api/v1/visible":
			ids := []string{}
			for _, id := range strings.Split(q.Get("ids"), ",") {
				if shows(id) {
					ids = append(ids, id)
				}
			}
			held()
			_ = json.NewEncoder(w).Encode(map[string]any{"ids": ids})
		case "/api/v1/items":
			items := []map[string]string{}
			for id, it := range limitItems {
				if strings.EqualFold(it.title, q.Get("q")) && shows(id) && !c.none {
					items = append(items, map[string]string{"title": it.title})
				}
			}
			held()
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		case "/api/v1/holdings":
			switch {
			case c.down:
				w.WriteHeader(http.StatusServiceUnavailable)
			case q.Get("type") != "" && q.Get("tmdb") == "":
				// the listing: every title of a kind, with its identities
				_ = json.NewEncoder(w).Encode(map[string]any{"items": append([]katalog.ListedTitle{}, c.unnamed...), "total": len(c.unnamed)})
			case c.none:
				http.NotFound(w, r)
			case q.Get("type") == "movie" && q.Get("tmdb") == "990201":
				_ = json.NewEncoder(w).Encode(map[string]any{"itemId": "item-films", "hasFile": true})
			case q.Get("type") == "series" && q.Get("tmdb") == "990300":
				_ = json.NewEncoder(w).Encode(map[string]any{"seriesId": "item-show", "seasons": []map[string]any{
					{"season": 1, "episodes": []map[string]any{{"episode": 1, "itemId": "item-ep", "hasFile": true, "playable": true}}}}})
			default:
				http.NotFound(w, r)
			}
		case "/query":
			c.auth = append(c.auth, r.Header.Get("Authorization"))
			if c.mute {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			var in struct {
				Variables map[string]string `json:"variables"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			data := map[string]any{}
			for name, id := range in.Variables {
				names := map[string]string{"kids": "Kids", "films": "Films"}
				data[name] = map[string]any{"inLibrary": map[string]string{"name": names[limitItems[id].library]}}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *limitCatalog) count(path string) int {
	c.mu.Lock()
	defer c.mu.Unlock()
	n := 0
	for _, p := range c.asked {
		if p == path {
			n++
		}
	}
	return n
}

// trustingKeys takes any signature: the claims under test are the payload's.
type trustingKeys struct{}

func (trustingKeys) VerifySignature(_ context.Context, jwt string) ([]byte, error) {
	return base64.RawURLEncoding.DecodeString(strings.Split(jwt, ".")[1])
}

const limitIssuer = "https://sso.example.org/realms/example"

func bearer(sub, role string, claims map[string]any) string {
	seg := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	all := map[string]any{"iss": limitIssuer, "sub": sub, "exp": time.Now().Add(time.Hour).Unix(),
		"name": sub, "realm_access": map[string]any{"roles": []string{role}}}
	for k, v := range claims {
		all[k] = v
	}
	return "Bearer " + seg(map[string]string{"alg": "RS256"}) + "." + seg(all) + "." + seg("sig")
}

// The people of the tests.
var (
	limitAdmin  = bearer("sub-admin", "acquire-admin", nil)
	limitFree   = bearer("sub-free", "acquire-user", nil)
	limitedKids = bearer("sub-kids", "acquire-user", map[string]any{"libraries": []string{"kids"}})
	cappedChild = bearer("sub-child", "acquire-user", map[string]any{"max_rating": 12})
)

type limitRig struct {
	t   *testing.T
	st  *store.Store
	svc *app.Service
	br  *sse.Broker
	cat *limitCatalog
	h   http.Handler
	// seasonsGone makes TMDB answer for none of the series' seasons.
	seasonsGone *atomic.Bool
}

// withSeasons is the fake TMDB with the seasons of the series 990300: the
// first as r.series seeds it.
func withSeasons(t *testing.T, fake *fakeTMDB, gone *atomic.Bool) *httptest.Server {
	t.Helper()
	day := func(n int) string { return time.Now().UTC().AddDate(0, 0, n).Format("2006-01-02") }
	episode := func(season, number int, name, date string) map[string]any {
		return map[string]any{"season_number": season, "episode_number": number, "name": name, "air_date": date}
	}
	seasons := map[string][]map[string]any{
		"/tv/990300/season/1": {episode(1, 1, "One", day(-9)), episode(1, 2, "Two", day(-2)), episode(1, 3, "Three", day(5))},
		"/tv/990300/season/2": {episode(2, 1, "Four", "2024-09-06")},
		"/tv/990300/season/3": {episode(3, 1, "Five", "2099-10-02")},
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/multi" {
			_ = json.NewEncoder(w).Encode(map[string]any{"results": []map[string]any{
				{"id": 990201, "media_type": "movie", "title": "Example Held Film"},
				{"id": 990300, "media_type": "tv", "name": "Example Harbour Show"}}})
			return
		}
		if eps, ok := seasons[r.URL.Path]; ok && !gone.Load() {
			_ = json.NewEncoder(w).Encode(map[string]any{"episodes": eps})
			return
		}
		fake.Config.Handler.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newLimitRig(t *testing.T) *limitRig {
	t.Helper()
	_, st := testServer(t)
	gone := new(atomic.Bool)
	fake := withSeasons(t, newFakeTMDB(t), gone)
	tm := tmdb.New(fakeV4, "en-US")
	tm.HTTP, tm.BaseURL = fake.Client(), fake.URL
	cat := newLimitCatalog(t)
	br := sse.New()
	cfg := detailsCfg
	cfg.OIDCIssuer = limitIssuer
	svc := app.New(cfg, st, nil, katalog.New(cat.URL, cat.URL, nil), tm, br, nil)
	s := NewServer(cfg, svc, st, br)
	s.ver.ver, s.ver.ready = oidc.NewVerifier(limitIssuer, trustingKeys{}, &oidc.Config{SkipClientIDCheck: true}), true
	return &limitRig{t: t, st: st, svc: svc, br: br, cat: cat, h: s.Handler(), seasonsGone: gone}
}

// get is the body a person is answered.
func (r *limitRig) get(who, target string) string {
	r.t.Helper()
	w, _ := call(r.t, r.h, http.MethodGet, target, "", "Authorization", who)
	return strings.TrimSpace(w.Body.String())
}

func (r *limitRig) ask(who string, id int64, kind, title string) map[string]any {
	r.t.Helper()
	body, _ := json.Marshal(map[string]any{"tmdbId": id, "mediaType": kind, "title": title})
	w, got := call(r.t, r.h, http.MethodPost, "/api/wanted", string(body), "Authorization", who)
	if w.Code != http.StatusCreated && w.Code != http.StatusOK {
		r.t.Fatalf("asking for %d -> %d %s", id, w.Code, w.Body.String())
	}
	return got
}

func (r *limitRig) check(err error) {
	r.t.Helper()
	if err != nil {
		r.t.Fatal(err)
	}
}

// movie makes acquire track a movie, held as item ("" for not held).
func (r *limitRig) movie(tmdbID int64, title, item string) store.Title {
	r.t.Helper()
	ctx := context.Background()
	t, _, err := r.st.FollowTitle(ctx, store.Title{TMDBID: tmdbID, Kind: "movie", Title: title, Year: 2021})
	r.check(err)
	day := time.Now().AddDate(0, 0, -3).UTC().Truncate(24 * time.Hour)
	_, err = r.st.ApplyMovieInventory(ctx, t.ID, store.MovieRead{Name: title, Year: 2021, Status: "Released",
		Window: &day, Released: &day, Kind: "digital"})
	r.check(err)
	var held *store.HeldEpisode
	if item != "" {
		held = &store.HeldEpisode{ItemID: item, Playable: true}
	}
	_, err = r.st.ApplyMovieHolding(ctx, t.ID, item, "default", held)
	r.check(err)
	return t
}

// series makes acquire track a series of one season — two episodes aired,
// one to come — the first of them held as item ("" for none held) in the
// series show.
func (r *limitRig) series(tmdbID int64, title, show, item string) store.Title {
	r.t.Helper()
	ctx := context.Background()
	t, _, err := r.st.FollowTitle(ctx, store.Title{TMDBID: tmdbID, Kind: "series", Title: title, Year: 2023})
	r.check(err)
	today := time.Now().UTC().Truncate(24 * time.Hour)
	day := func(n int) *time.Time { d := today.AddDate(0, 0, n); return &d }
	_, err = r.st.ApplySeriesInventory(ctx, t.ID, store.SeriesRead{Name: title, Year: 2023, Status: "Returning Series", Running: true,
		Seasons: map[int]int{1: 3}, Read: []int{1}, Episodes: []store.EpisodeRead{
			{Season: 1, Episode: 1, Title: "One", AirDate: day(-9)},
			{Season: 1, Episode: 2, Title: "Two", AirDate: day(-2)},
			{Season: 1, Episode: 3, Title: "Three", AirDate: day(5)},
		}})
	r.check(err)
	var held []store.HeldEpisode
	if item != "" {
		held = []store.HeldEpisode{{Season: 1, Episode: 1, ItemID: item, Playable: true}}
	}
	_, err = r.st.ApplySeriesHoldings(ctx, t.ID, show, "default", held)
	r.check(err)
	return t
}

// visibleWork is what every person of the tests may be told of: a held movie
// of the library the limited person sees, with its subtitle work.
func (r *limitRig) visibleWork() {
	r.t.Helper()
	r.movie(990202, "Example Plain Film", "item-kids")
	r.check(r.st.PutSubtitleTitle(context.Background(),
		store.SubtitleTitle{ItemID: "item-kids", Kind: "movie", Title: "Example Plain Film"}, []string{"en"}))
}

// hiddenWork is a movie of another library, with everything acquire keeps of
// one: its title, its history, a download and its subtitle work. It answers
// the download.
func (r *limitRig) hiddenWork() store.Download {
	r.t.Helper()
	ctx := context.Background()
	title := r.movie(990201, "Example Held Film", "item-films")
	r.series(990300, "Example Harbour Show", "item-show", "item-ep")
	targets, err := r.st.TitleTargetRows(ctx, title.ID)
	r.check(err)
	r.check(r.st.RecordHistory(ctx, store.HistoryEntry{Kind: "imported", Subject: title.ID, Title: "Example Held Film"}))
	d, err := r.st.UpsertDownload(ctx, store.Download{Adapter: "example", ClientJobID: "job-hidden",
		WantedID: targets[0].ID, Title: "Example Held Film", State: "completed"})
	r.check(err)
	r.check(r.st.PutSubtitleTitle(ctx,
		store.SubtitleTitle{ItemID: "item-films", Kind: "movie", Title: "Example Held Film"}, []string{"en", "de"}))
	return d
}

// The reads of the library a person who is no admin can make.
var limitReads = []string{
	"/api/wanted", "/api/titles", "/api/series", "/api/missing", "/api/calendar", "/api/counts", "/api/history",
	"/api/downloads", "/api/status?tmdbId=990201", "/api/discover/movie/990201", "/api/subtitles/overview",
	"/api/subtitles?tab=waiting", "/api/subtitles?tab=attention", "/api/subtitles?tab=has",
	"/api/subtitles/item-films/en/preview", "/api/titles/movie:990201", "/api/titles/series:990300",
}

// Whatever a person limited to some libraries, or capped at an age, reads is,
// byte for byte, what they would read were the title they may not be told of
// not there at all.
func TestALimitedPersonReadsNothingOfATitleInAnotherLibrary(t *testing.T) {
	r := newLimitRig(t)
	r.visibleWork()
	people := map[string]string{"limited": limitedKids, "capped": cappedChild}
	before := map[string]string{}
	for name, who := range people {
		for _, target := range limitReads {
			before[name+" "+target] = r.get(who, target)
		}
		if got := r.get(who, "/api/titles"); !strings.Contains(got, "Example Plain Film") {
			t.Fatalf("%s: their own title: %s", name, got)
		}
	}
	r.hiddenWork()
	for name, who := range people {
		for _, target := range limitReads {
			if got := r.get(who, target); got != before[name+" "+target] {
				t.Errorf("%s: %s tells of a title they may not be told of:\n before %s\n after  %s",
					name, target, before[name+" "+target], got)
			}
		}
	}
	if got := r.get(limitedKids, "/api/discover/movie/990201"); strings.Contains(got, `"inLibrary":true`) || strings.Contains(got, `"tracked":true`) {
		t.Errorf("the title's page: %s", got)
	}
	// The claims are what limits: the same reads say more to the others, and
	// for them the catalog is asked nothing about.
	asked := r.cat.count("/api/v1/visible")
	for _, who := range []string{limitAdmin, limitFree} {
		if got := r.get(who, "/api/titles"); !strings.Contains(got, "Example Held Film") {
			t.Errorf("a person without a limit: /api/titles %s", got)
		}
		if got := r.get(who, "/api/history"); !strings.Contains(got, "Example Held Film") {
			t.Errorf("a person without a limit: /api/history %s", got)
		}
		if got := r.get(who, "/api/downloads"); !strings.Contains(got, "job-hidden") {
			t.Errorf("a person without a limit: /api/downloads %s", got)
		}
		if got := r.get(who, "/api/subtitles?tab=waiting"); !strings.Contains(got, "Example Held Film") {
			t.Errorf("a person without a limit: /api/subtitles %s", got)
		}
		if got := r.get(who, "/api/discover/movie/990201"); !strings.Contains(got, `"inLibrary":true`) {
			t.Errorf("a person without a limit: the title's page %s", got)
		}
	}
	for _, target := range limitReads {
		r.get(limitAdmin, target)
		r.get(limitFree, target)
	}
	if n := r.cat.count("/api/v1/visible"); n != asked {
		t.Errorf("the catalog was asked %d times what a person without a limit may be told", n-asked)
	}
}

var (
	stamps     = regexp.MustCompile(`"\d{4}-\d\d-\d\dT[^"]*"`)
	requestIDs = regexp.MustCompile(`"w_[0-9a-f]+"`)
)

// timeless is an answer without when a thing happened and without the ids
// acquire made for requests: what two worlds can share.
func timeless(body string) string { return timelessSince(body, time.Time{}) }

// timelessSince is timeless, keeping apart what is dated before since: a time
// older than the asking is of something acquire knew before.
func timelessSince(body string, since time.Time) string {
	body = stamps.ReplaceAllStringFunc(body, func(stamp string) string {
		if at, err := time.Parse(time.RFC3339Nano, strings.Trim(stamp, `"`)); err == nil && at.Before(since) {
			return `"before"`
		}
		return `"T"`
	})
	return requestIDs.ReplaceAllString(body, `"w"`)
}

// differences names where two answers differ, the one of the world where
// nobody holds the title first.
func differences(free, hidden string) string {
	var a, b any
	if json.Unmarshal([]byte(free), &a) != nil || json.Unmarshal([]byte(hidden), &b) != nil {
		return "\n   not held " + free + "\n   hidden   " + hidden
	}
	var out []string
	var walk func(path string, a, b any)
	walk = func(path string, a, b any) {
		if len(out) > 40 {
			return
		}
		switch x := a.(type) {
		case map[string]any:
			if y, ok := b.(map[string]any); ok {
				keys := map[string]bool{}
				for k := range x {
					keys[k] = true
				}
				for k := range y {
					keys[k] = true
				}
				for _, k := range slices.Sorted(maps.Keys(keys)) {
					walk(path+"."+k, x[k], y[k])
				}
				return
			}
		case []any:
			if y, ok := b.([]any); ok && len(x) == len(y) {
				for i := range x {
					walk(path+"["+strconv.Itoa(i)+"]", x[i], y[i])
				}
				return
			}
		}
		if !reflect.DeepEqual(a, b) {
			av, _ := json.Marshal(a)
			bv, _ := json.Marshal(b)
			out = append(out, path+": "+string(av)+" | "+string(bv))
		}
	}
	walk("", a, b)
	return "\n   " + strings.Join(out, "\n   ")
}

// read reads TMDB and the holdings for what acquire tracks, by the service's
// own code.
func (r *limitRig) read() {
	r.t.Helper()
	_, err := r.svc.RefreshInventory(context.Background(), false)
	r.check(err)
	_, err = r.svc.ReconcileHoldings(context.Background())
	r.check(err)
}

// Two worlds: a limited person asks for the same title; in one the library
// holds it where they may not be told of it, in the other nobody holds it.
// TMDB and the holdings are read as the service reads them. Every answer they
// get is the same in both: the request's, every list, the title's pages and
// the withdrawal, while it waits and once an admin has decided.
func TestALimitedPersonReadsAHiddenTitleAsOneThatIsNotHeld(t *testing.T) {
	ctx := context.Background()
	for _, kind := range []string{"movie", "series"} {
		// what acquire knew of the hidden title before it was asked for
		for _, before := range []string{"nothing", "a follow that ended", "an import"} {
			for _, then := range []string{"", "approved", "approved before TMDB is read", "declined", "approved then declined", "approved, its seasons gone from TMDB"} {
				gone := strings.HasSuffix(then, "gone from TMDB")
				// of a title nothing was known of, nothing is before a read
				if gone && kind != "series" || then == "approved before TMDB is read" && before == "nothing" {
					continue
				}
				name := kind + ", before: " + before
				if then != "" {
					name += ", " + then
				}
				t.Run(name, func(t *testing.T) {
					id := int64(990201)
					if kind == "series" {
						id = 990300
					}
					targets := append([]string{"/api/status?tmdbId=990300", "/api/discover/tv/990300", "/api/discover?q=Example"}, limitReads...)
					world := func(held bool) map[string]string {
						r := newLimitRig(t)
						r.cat.mu.Lock()
						r.cat.none = !held
						r.cat.mu.Unlock()
						switch {
						case !held || before == "nothing":
						case before == "an import":
							// tracked and monitored by an import, followed by nobody
							title := map[string]string{"movie": "Example Held Film", "series": "Example Harbour Show"}[kind]
							r.check(r.st.UpsertTitle(ctx, store.Title{ID: store.TitleID(kind, id), TMDBID: id, Kind: kind, Title: title,
								SortTitle: strings.ToLower(title), Year: 2021, Monitored: true, MonitorNew: true, Status: "continuing",
								SeriesType: "standard"}))
							_, err := r.svc.RefreshInventory(ctx, true)
							r.check(err)
							_, err = r.svc.ReconcileHoldings(ctx)
							r.check(err)
						default:
							var seeded store.Title
							if kind == "movie" {
								seeded = r.movie(id, "Example Held Film", "item-films")
							} else {
								seeded = r.series(id, "Example Harbour Show", "item-show", "item-ep")
							}
							r.check(r.st.UnfollowTitle(ctx, seeded.ID))
						}
						out := map[string]string{}
						since := time.Now().Truncate(time.Microsecond)
						answer := r.ask(limitedKids, id, kind, "whatever")
						b, _ := json.Marshal(answer)
						out["POST"] = timelessSince(string(b), since)
						read := func() {
							if then != "approved before TMDB is read" {
								r.read()
							}
						}
						read()
						request := "/api/wanted/" + answer["id"].(string)
						decide := func(verb, from string) {
							w, _ := call(t, r.h, http.MethodPost, request+"/"+verb, `{"from":"`+from+`"}`, "Authorization", limitAdmin)
							if w.Code != http.StatusOK {
								t.Fatalf("%s -> %d %s", verb, w.Code, w.Body.String())
							}
							read()
						}
						switch {
						case then == "declined":
							decide("decline", "awaiting")
						case then == "approved then declined":
							decide("approve", "awaiting")
							decide("decline", "approved")
						case then != "":
							r.seasonsGone.Store(gone)
							decide("approve", "awaiting")
						}
						for _, target := range targets {
							out[target] = timelessSince(r.get(limitedKids, target), since)
						}
						if got := out["/api/discover?q=Example"]; !strings.Contains(got, "Example Held Film") {
							t.Fatalf("the search found nothing: %s", got)
						}
						known, err := r.st.LibraryTitles(ctx)
						r.check(err)
						if len(known) != 1 || (known[0].Own != "") != held {
							t.Errorf("held %v, and acquire knows: %+v", held, known)
						}
						w, _ := call(t, r.h, http.MethodPost, request+"/withdraw", "", "Authorization", limitedKids)
						out["withdraw"] = timelessSince(w.Body.String(), since)
						return out
					}
					free, hidden := world(false), world(true)
					for target, want := range free {
						if got := hidden[target]; got != want {
							t.Errorf("%s differs:%s", target, differences(want, got))
						}
					}
				})
			}
		}
	}
}

func byTMDB(t *testing.T, list string, id int64) map[string]any {
	t.Helper()
	var rows []map[string]any
	if err := json.Unmarshal([]byte(list), &rows); err != nil {
		t.Fatalf("%s: %v", list, err)
	}
	for _, row := range rows {
		if row["tmdbId"] == float64(id) {
			return row
		}
	}
	t.Fatalf("no request of %d in %s", id, list)
	return nil
}

// everyRule approves every request a rule is asked of.
var everyRule = app.RequestSettings{Rules: []app.RequestRule{{Name: "all", Enabled: true,
	Who: app.RuleEverybody, Kinds: []string{"movie", "series"}, PerWeek: 9}}}

// A limited person's request for a title another library holds waits for an
// admin whatever would approve it, and tells the admin that the library holds
// it, and where.
func TestALimitedPersonsRequestForATitleInAnotherLibrary(t *testing.T) {
	for _, c := range []struct {
		name, kind string
		hidden     int64
		approving  app.RequestSettings
		who        string
	}{
		{"autoApprove", "movie", 990201, app.RequestSettings{AutoApprove: true}, limitedKids},
		{"a rule", "movie", 990201, everyRule, limitedKids},
		{"a series", "series", 990300, app.RequestSettings{AutoApprove: true}, limitedKids},
		{"a rating cap", "movie", 990201, app.RequestSettings{AutoApprove: true}, cappedChild},
	} {
		t.Run(c.name, func(t *testing.T) {
			limitedKids := c.who
			r := newLimitRig(t)
			ctx := context.Background()
			if c.kind == "movie" {
				r.movie(c.hidden, "Example Held Film", "item-films")
			} else {
				r.series(c.hidden, "Example Harbour Show", "item-show", "item-ep")
			}
			_, err := r.svc.PutRequestSettings(ctx, c.approving, 0, "admin")
			r.check(err)
			hiddenAnswer := r.ask(limitedKids, c.hidden, c.kind, "Example Held Title")
			// asking again does not approve it either, nor does another's ask
			r.ask(limitedKids, c.hidden, c.kind, "Example Held Title")
			r.ask(limitFree, c.hidden, c.kind, "Example Held Title")

			if hiddenAnswer["approval"] != "awaiting" || hiddenAnswer["wait"] != nil || hiddenAnswer["waitReason"] != nil {
				t.Errorf("the answer: %v", hiddenAnswer)
			}
			for _, target := range limitReads {
				if got := r.get(limitedKids, target); strings.Contains(got, "item-films") || strings.Contains(got, "item-show") ||
					strings.Contains(got, "heldHidden") || strings.Contains(got, "Films") {
					t.Errorf("%s tells of it: %s", target, got)
				}
			}

			// The admin reads that it is held, and in which library.
			asked := byTMDB(t, r.get(limitAdmin, "/api/wanted"), c.hidden)
			wait, _ := asked["wait"].(map[string]any)
			if asked["status"] != "awaiting" || asked["approval"] != "awaiting" || wait == nil ||
				wait["code"] != "heldHidden" || wait["library"] != "Films" {
				t.Errorf("the admin reads: %v", asked)
			}
			r.cat.mu.Lock()
			if len(r.cat.auth) == 0 || r.cat.auth[len(r.cat.auth)-1] != limitAdmin {
				t.Errorf("the library was not asked for with the admin's own token")
			}
			r.cat.mu.Unlock()
		})
	}
}

// Where the catalog cannot say whether it holds a title, a limited person's
// request for it waits for an admin, whatever would approve it; where it says
// it does not, it is approved as anyone's is.
func TestARequestWaitsWhereTheCatalogCannotSay(t *testing.T) {
	ctx := context.Background()
	for name, approving := range map[string]app.RequestSettings{
		"autoApprove": {AutoApprove: true}, "a rule": everyRule,
	} {
		for _, down := range []bool{true, false} {
			r := newLimitRig(t)
			_, err := r.svc.PutRequestSettings(ctx, approving, 0, "admin")
			r.check(err)
			r.cat.mu.Lock()
			r.cat.down = down
			r.cat.mu.Unlock()
			want := "approved"
			if down {
				want = "awaiting"
			}
			if got := r.ask(limitedKids, 990200, "movie", "Example Lantern Film"); got["approval"] != want {
				t.Errorf("%s, the catalog down %v: %v", name, down, got["approval"])
			}
		}
	}
}

// Of a download and a request that stand for no tracked title nothing says
// what they may tell: a limited person reads the downloads of their own
// requests alone, none of one whose title is in another library, and such a
// request reads as waiting.
func TestDownloadsAndAStatusWithoutATrackedTitle(t *testing.T) {
	ctx := context.Background()
	r := newLimitRig(t)
	for _, w := range []store.Wanted{
		{ID: "older", TMDBID: 990201, RequestedBy: "sub-free", Title: "Example Held Film"},
		{ID: "own-hidden", TMDBID: 990200, RequestedBy: "sub-kids", Title: "Example Held Film"},
		{ID: "own-open", TMDBID: 990202, RequestedBy: "sub-kids", Title: "Example Plain Film"},
	} {
		w.MediaType, w.Status, w.TitleSource = "movie", "fulfilled", store.TitleSourceTMDB
		w.Detail = "the library holds it already, as item item-films"
		if w.ID == "own-open" {
			w.Status, w.Detail = "downloading", ""
		}
		r.check(r.st.CreateWanted(ctx, w))
		if w.ID != "own-open" {
			r.check(r.st.SetItemID(ctx, w.ID, "item-films"))
		}
	}
	var downloads []store.Download
	for job, wanted := range map[string]string{"job-older": "older", "job-own-hidden": "own-hidden", "job-own": "own-open", "job-none": ""} {
		d, err := r.st.UpsertDownload(ctx, store.Download{Adapter: "example", ClientJobID: job, WantedID: wanted,
			Title: "Example." + job, State: "completed"})
		r.check(err)
		downloads = append(downloads, d)
	}
	limited := app.Requester{Sub: "sub-kids", Limit: &katalog.Limit{Libraries: []string{"kids"}}}
	for who, shown := range map[string][]string{limitedKids: {"job-own"}, limitFree: {"job-older", "job-own-hidden", "job-own", "job-none"}} {
		got := r.get(who, "/api/downloads")
		for _, d := range downloads {
			if want := slices.Contains(shown, d.ClientJobID); strings.Contains(got, d.ClientJobID) != want {
				t.Errorf("%s listed %v, want %v: %s", d.ClientJobID, !want, want, got)
			}
			if who == limitedKids && r.svc.ShowsDownload(ctx, d, limited) != slices.Contains(shown, d.ClientJobID) {
				t.Errorf("%s: its live event", d.ClientJobID)
			}
		}
	}
	for who, want := range map[string]string{limitedKids: "pending", limitFree: "fulfilled"} {
		got := r.get(who, "/api/status?tmdbId=990201")
		if !strings.Contains(got, `"state":"`+want+`"`) {
			t.Errorf("the status of the older request: %s, want %s", got, want)
		}
		if told := strings.Contains(got, string(store.CauseInLibrary)); told != (who == limitFree) {
			t.Errorf("that the library holds it is told %v: %s", told, got)
		}
	}
}

// Which item the catalog holds without an identity, and by what name, is an
// admin's to read; to a limited person such a title reads as one not held.
func TestAnItemWithoutAnIdentityIsAnAdminsToRead(t *testing.T) {
	reads := []string{"/api/series", "/api/missing", "/api/titles", "/api/counts", "/api/calendar",
		"/api/titles/series:990300", "/api/discover/tv/990300"}
	world := func(unnamed bool) *limitRig {
		r := newLimitRig(t)
		r.series(990300, "Example Harbour Show", "", "")
		r.cat.mu.Lock()
		r.cat.none = true
		if unnamed {
			r.cat.unnamed = []katalog.ListedTitle{{ItemID: "item-show", Title: "Example Harbour Show"}}
		}
		r.cat.mu.Unlock()
		_, err := r.svc.ReconcileHoldings(context.Background())
		r.check(err)
		return r
	}
	free, hidden := world(false), world(true)
	if got := hidden.get(limitAdmin, "/api/series"); !strings.Contains(got, "item-show") {
		t.Fatalf("the admin reads: %s", got)
	}
	for _, target := range reads {
		got := hidden.get(limitFree, target)
		if strings.Contains(got, "item-show") {
			t.Errorf("a person without a limit, %s: %s", target, got)
		}
		for _, who := range []string{limitedKids, cappedChild} {
			want, got := timeless(free.get(who, target)), timeless(hidden.get(who, target))
			if want != got {
				t.Errorf("a limited person, %s differs:%s", target, differences(want, got))
			}
		}
	}
	for _, target := range []string{"/api/series", "/api/missing"} {
		if got := hidden.get(limitFree, target); !strings.Contains(got, "without an identity") {
			t.Errorf("a person without a limit, %s: %s", target, got)
		}
	}
}

// What is kept for the notices follows every call made with a person's own
// token: a limit lifted is no limit kept, with no new request.
func TestALimitIsKeptFromEveryCallWithOnesOwnToken(t *testing.T) {
	r := newLimitRig(t)
	kept := func() (bool, katalog.Limit) {
		var l katalog.Limit
		ok, err := r.st.KeptLimit(context.Background(), "sub-kids", time.Now(), &l)
		r.check(err)
		return ok, l
	}
	if ok, _ := kept(); ok {
		t.Fatal("kept before any call")
	}
	issued := func(ago time.Duration, claims map[string]any) string {
		claims["iat"] = time.Now().Add(-ago).Unix()
		return bearer("sub-kids", "acquire-user", claims)
	}
	r.get(issued(time.Minute, map[string]any{"libraries": []string{"kids"}}), "/api/counts")
	if ok, l := kept(); !ok || !slices.Equal(l.Libraries, []string{"kids"}) {
		t.Errorf("after a limited call: %v %+v", ok, l)
	}
	r.get(issued(30*time.Second, map[string]any{}), "/api/clients")
	if ok, l := kept(); !ok || l.Libraries != nil || l.MaxRating != nil {
		t.Errorf("after a call without a limit: %v %+v", ok, l)
	}
	r.get(issued(0, map[string]any{"libraries": []string{}}), "/api/counts")
	if ok, l := kept(); !ok || l.Libraries == nil || len(l.Libraries) != 0 {
		t.Errorf("after a call with no library: %v %+v", ok, l)
	}
}

// The name of a library is asked for waiting requests alone, and kept a
// while, the catalog's failing to give it too: an admin's console reads the
// requests every few seconds.
func TestAnAdminsListAsksForALibrarySeldom(t *testing.T) {
	for _, mute := range []bool{false, true} {
		r := newLimitRig(t)
		r.movie(990201, "Example Held Film", "item-films")
		r.cat.mu.Lock()
		r.cat.mute = mute
		r.cat.mu.Unlock()
		asked := r.ask(limitedKids, 990201, "movie", "Example Held Film")
		for range 5 {
			r.get(limitAdmin, "/api/wanted")
		}
		if n := r.cat.count("/query"); n != 1 {
			t.Errorf("failing %v: five reads asked %d times", mute, n)
		}
		w, _ := call(t, r.h, http.MethodPost, "/api/wanted/"+asked["id"].(string)+"/approve", "", "Authorization", limitAdmin)
		if w.Code != http.StatusOK {
			t.Fatalf("approving -> %d %s", w.Code, w.Body.String())
		}
	}
	r := newLimitRig(t)
	r.movie(990201, "Example Held Film", "item-films")
	asked := r.ask(limitedKids, 990201, "movie", "Example Held Film")
	w, _ := call(t, r.h, http.MethodPost, "/api/wanted/"+asked["id"].(string)+"/approve", "", "Authorization", limitAdmin)
	if w.Code != http.StatusOK {
		t.Fatalf("approving -> %d %s", w.Code, w.Body.String())
	}
	n := r.cat.count("/query")
	r.get(limitAdmin, "/api/wanted")
	if got := r.cat.count("/query") - n; got != 0 {
		t.Errorf("of an approved request the library was asked %d times", got)
	}
}

// The history's limit counts what a limited person is told, not what there is.
func TestTheHistorysLimitCountsWhatIsTold(t *testing.T) {
	ctx := context.Background()
	r := newLimitRig(t)
	open := r.movie(990202, "Example Plain Film", "item-kids")
	r.check(r.st.RecordHistory(ctx, store.HistoryEntry{Kind: "imported", Subject: open.ID, Title: "Example Plain Film"}))
	hidden := r.movie(990201, "Example Held Film", "item-films")
	for range 3 {
		r.check(r.st.RecordHistory(ctx, store.HistoryEntry{Kind: "imported", Subject: hidden.ID, Title: "Example Held Film"}))
	}
	r.check(r.st.RecordHistory(ctx, store.HistoryEntry{Kind: "imported", Subject: "nothing", Title: "Example Other"}))
	got := r.get(limitedKids, "/api/history?limit=1")
	if !strings.Contains(got, "Example Plain Film") || strings.Contains(got, "Example Held Film") || strings.Contains(got, "Example Other") {
		t.Errorf("a limited person's newest entry: %s", got)
	}
}

// Behind a catalog from before the libraries, a limited person is told
// nothing of the library — not even of a title of their own.
func TestBehindAnOlderCatalogALimitedPersonIsToldNothing(t *testing.T) {
	r := newLimitRig(t)
	r.visibleWork()
	if got := r.get(limitedKids, "/api/discover/movie/990201"); strings.Contains(got, `"inLibrary":true`) {
		t.Fatalf("%s", got)
	}
	if got := r.get(limitedKids, "/api/titles"); !strings.Contains(got, "Example Plain Film") {
		t.Fatalf("their own title: %s", got)
	}
	r.cat.mu.Lock()
	r.cat.old = true
	r.cat.mu.Unlock()
	r.hiddenWork()
	for _, target := range limitReads {
		got := r.get(limitedKids, target)
		if target == "/api/discover/movie/990201" {
			if strings.Contains(got, `"inLibrary":true`) || strings.Contains(got, `"tracked":true`) {
				t.Errorf("%s: %s", target, got)
			}
			continue
		}
		if strings.Contains(got, "Example Held Film") || strings.Contains(got, "Example Plain Film") || strings.Contains(got, "job-hidden") {
			t.Errorf("%s: %s", target, got)
		}
	}
}

// A claim that is not what the realm puts there is no library.
func TestABrokenClaimIsNoLibrary(t *testing.T) {
	r := newLimitRig(t)
	r.visibleWork()
	for name, claims := range map[string]map[string]any{
		"a string":  {"libraries": "kids"},
		"empty":     {"libraries": []string{}},
		"null":      {"libraries": nil},
		"a number":  {"libraries": []any{"kids", 7}},
		"not an id": {"libraries": []string{"kids", "Films"}},
		// a cap that is no whole number of years caps at 0
		"a cap in words":   {"max_rating": "12"},
		"a cap in halves":  {"max_rating": 12.5},
		"a cap below none": {"max_rating": -1},
	} {
		who := bearer("sub-broken", "acquire-user", claims)
		if got := r.get(who, "/api/titles"); strings.Contains(got, "Example Plain Film") {
			t.Errorf("%s: %s", name, got)
		}
		if got := r.get(who, "/api/subtitles?tab=waiting"); strings.Contains(got, "Example Plain Film") {
			t.Errorf("%s: %s", name, got)
		}
	}
	// A whole number of years however it is written is that age.
	for _, age := range []string{"12", "12.0", "1.2e1"} {
		who := bearer("sub-capped", "acquire-user", map[string]any{"max_rating": json.Number(age)})
		if got := r.get(who, "/api/titles"); !strings.Contains(got, "Example Plain Film") {
			t.Errorf("a cap of %s: %s", age, got)
		}
	}
}

// The live events: a limited person is sent no download of a title they may
// not be told the library holds.
func TestALimitedPersonsLiveEvents(t *testing.T) {
	r := newLimitRig(t)
	r.visibleWork()
	d := r.hiddenWork()
	srv := httptest.NewServer(r.h)
	t.Cleanup(srv.Close)
	read := func(who string) string {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
		r.check(err)
		req.Header.Set("Authorization", who)
		resp, err := http.DefaultClient.Do(req)
		r.check(err)
		defer resp.Body.Close()
		lines := bufio.NewScanner(resp.Body)
		var got strings.Builder
		sent := false
		for lines.Scan() {
			if !sent {
				sent = true
				r.br.Publish("download", d)
				r.br.Notify()
			}
			got.WriteString(lines.Text() + "\n")
			if lines.Text() == "event: changed" {
				return got.String()
			}
		}
		t.Fatalf("the stream ended: %q %v", got.String(), lines.Err())
		return ""
	}
	if got := read(limitFree); !strings.Contains(got, "job-hidden") {
		t.Errorf("a person without a limit: %s", got)
	}
	if got := read(limitedKids); strings.Contains(got, "job-hidden") || strings.Contains(got, "Example Held Film") {
		t.Errorf("a limited person: %s", got)
	}
}
