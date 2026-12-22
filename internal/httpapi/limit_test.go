package httpapi

// What a person limited to some libraries is answered, route by route, over
// the router and its sign-in: a title the library holds only outside their
// libraries reads as one it does not hold.

import (
	"bufio"
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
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
	old   bool
	asked []string // the paths asked
	auth  []string // the Authorization of each /query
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
				if strings.EqualFold(it.title, q.Get("q")) && shows(id) {
					items = append(items, map[string]string{"title": it.title})
				}
			}
			held()
			_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
		case "/api/v1/holdings":
			switch {
			case q.Get("type") == "movie" && q.Get("tmdb") == "990201":
				_ = json.NewEncoder(w).Encode(map[string]any{"itemId": "item-films", "hasFile": true})
			case q.Get("type") == "series" && q.Get("tmdb") == "990300":
				_ = json.NewEncoder(w).Encode(map[string]any{"seriesId": "item-show"})
			default:
				http.NotFound(w, r)
			}
		case "/query":
			c.auth = append(c.auth, r.Header.Get("Authorization"))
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
}

func newLimitRig(t *testing.T) *limitRig {
	t.Helper()
	_, st := testServer(t)
	fake := newFakeTMDB(t)
	tm := tmdb.New(fakeV4, "en-US")
	tm.HTTP, tm.BaseURL = fake.Client(), fake.URL
	cat := newLimitCatalog(t)
	br := sse.New()
	cfg := detailsCfg
	cfg.OIDCIssuer = limitIssuer
	svc := app.New(cfg, st, nil, katalog.New(cat.URL, cat.URL, nil), tm, br, nil)
	s := NewServer(cfg, svc, st, br)
	s.ver.ver, s.ver.ready = oidc.NewVerifier(limitIssuer, trustingKeys{}, &oidc.Config{SkipClientIDCheck: true}), true
	return &limitRig{t: t, st: st, svc: svc, br: br, cat: cat, h: s.Handler()}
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

// same is what two requests, or two answers, share once what names the title,
// and when a thing was read, is left out.
func same(m map[string]any) string {
	var strip func(v any) any
	strip = func(v any) any {
		o, ok := v.(map[string]any)
		if !ok {
			return v
		}
		out := map[string]any{}
		for k, v := range o {
			switch k {
			case "id", "title", "tmdbId", "year", "titleId", "requestedAt", "updatedAt", "addedAt", "inventoryAt", "posterUrl":
			default:
				out[k] = strip(v)
			}
		}
		return out
	}
	b, _ := json.Marshal(strip(m))
	return string(b)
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

// A limited person's request for a title another library holds reads as any
// waiting request does, waits for an admin whatever would approve it, and
// tells the admin that the library holds it, and where.
func TestALimitedPersonsRequestForATitleInAnotherLibrary(t *testing.T) {
	for _, c := range []struct {
		name, kind   string
		hidden, free int64
		approving    app.RequestSettings
		who          string
	}{
		{"autoApprove", "movie", 990201, 990200, app.RequestSettings{AutoApprove: true}, limitedKids},
		{"a rule", "movie", 990201, 990200, app.RequestSettings{Rules: []app.RequestRule{{Name: "all", Enabled: true,
			Who: app.RuleEverybody, Kinds: []string{"movie", "series"}, PerWeek: 9}}}, limitedKids},
		{"a series", "series", 990300, 990301, app.RequestSettings{AutoApprove: true}, limitedKids},
		{"a rating cap", "movie", 990201, 990200, app.RequestSettings{AutoApprove: true}, cappedChild},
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
			// the one not held, while nothing approves on its own
			freeAnswer := r.ask(limitedKids, c.free, c.kind, "Example Free Title")
			_, err := r.svc.PutRequestSettings(ctx, c.approving, 0, "admin")
			r.check(err)
			hiddenAnswer := r.ask(limitedKids, c.hidden, c.kind, "Example Held Title")
			if c.kind == "movie" {
				r.movie(c.free, "Example Free Title", "")
			} else {
				r.series(c.free, "Example Free Title", "", "")
			}
			// asking again does not approve it either, nor does another's ask
			r.ask(limitedKids, c.hidden, c.kind, "Example Held Title")
			r.ask(limitFree, c.hidden, c.kind, "Example Held Title")

			if hiddenAnswer["approval"] != "awaiting" || hiddenAnswer["wait"] != nil || hiddenAnswer["waitReason"] != nil {
				t.Errorf("the answer: %v", hiddenAnswer)
			}
			if a, b := freeAnswer["status"], hiddenAnswer["status"]; a != b {
				t.Errorf("the answers' status: not held %v, held %v", a, b)
			}
			list := r.get(limitedKids, "/api/wanted")
			free, hidden := byTMDB(t, list, c.free), byTMDB(t, list, c.hidden)
			if a, b := same(free), same(hidden); a != b {
				t.Errorf("the requests differ:\n not held %s\n held     %s", a, b)
			}
			for _, route := range []string{"/api/status?tmdbId=", "/api/discover/movie/", "/api/discover/tv/"} {
				if (route == "/api/discover/movie/" && c.kind != "movie") || (route == "/api/discover/tv/" && c.kind != "series") {
					continue
				}
				keys := []string{"inLibrary", "libraryState", "canRequest", "request", "acquire"}
				if strings.Contains(route, "status") {
					keys = []string{"state", "status", "detail", "approval", "wait"}
				}
				a, b := said(r.get(limitedKids, route+itoa(c.free)), keys), said(r.get(limitedKids, route+itoa(c.hidden)), keys)
				if a != b {
					t.Errorf("%s differs:\n not held %s\n held     %s", route, a, b)
				}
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

			// Approved by the admin, it still reads as an approved one that is
			// not held does.
			list = r.get(limitedKids, "/api/wanted")
			for _, id := range []int64{c.free, c.hidden} {
				w, _ := call(t, r.h, http.MethodPost, "/api/wanted/"+byTMDB(t, list, id)["id"].(string)+"/approve", "",
					"Authorization", limitAdmin)
				if w.Code != http.StatusOK {
					t.Fatalf("approving %d -> %d %s", id, w.Code, w.Body.String())
				}
			}
			list = r.get(limitedKids, "/api/wanted")
			free, hidden = byTMDB(t, list, c.free), byTMDB(t, list, c.hidden)
			// who approved, and when, is the request's own
			delete(free, "decidedAt")
			delete(hidden, "decidedAt")
			if a, b := same(free), same(hidden); a != b {
				t.Errorf("approved, the requests differ:\n not held %s\n held     %s", a, b)
			}
		})
	}
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// said is what an answer about one title says in keys: acquire's side of it.
func said(body string, keys []string) string {
	var m map[string]any
	_ = json.Unmarshal([]byte(body), &m)
	out := map[string]any{}
	for _, k := range keys {
		out[k] = m[k]
	}
	return same(out)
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
