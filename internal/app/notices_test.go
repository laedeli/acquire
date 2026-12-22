package app

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/events"
	"github.com/laedeli/acquire/internal/gateway"
	"github.com/laedeli/acquire/internal/identity"
	"github.com/laedeli/acquire/internal/portal"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// The "ready" notice (chapter 19, 19.C6): when a title someone asked for
// comes into the library, each person who asked is told, once, by a notice
// acquire's service account posts to portal-api. The titles are the
// reference demo's open ones; the people are neutral placeholders.

// fakePoster stands in for portal-api's notices: it keeps what it was
// posted, and answers what it is told to, the first time for each person,
// or every time; it counts the tries for each. A title or a body that is no
// plain text it refuses as portal-api does (notices.go there: plainText).
type fakePoster struct {
	mu     sync.Mutex
	posted []portal.Notice
	answer map[string]error // by subject: the answer to the next post, once
	always map[string]error // by subject: the answer to every post
	tries  map[string]int   // by subject: the posts tried
	// noOpen refuses a notice that opens a page (400), as a portal-api
	// from before 19.C6 does.
	noOpen bool
}

func (f *fakePoster) Enabled() bool { return true }

func (f *fakePoster) PostNotice(_ context.Context, n portal.Notice) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.tries == nil {
		f.tries = map[string]int{}
	}
	f.tries[n.Sub]++
	if err, ok := f.answer[n.Sub]; ok {
		delete(f.answer, n.Sub)
		return err
	}
	if err, ok := f.always[n.Sub]; ok {
		return err
	}
	if f.noOpen && n.Open != nil {
		return &portal.Refused{Status: http.StatusBadRequest, Said: "json: unknown field \"open\""}
	}
	for _, text := range []string{n.Title, n.Body} {
		if strings.IndexFunc(text, func(c rune) bool {
			return unicode.IsControl(c) || (c >= 0x202a && c <= 0x202e) || (c >= 0x2066 && c <= 0x2069)
		}) >= 0 || utf8.RuneCountInString(n.Title) > 80 || strings.TrimSpace(n.Title) == "" {
			return &portal.Refused{Status: http.StatusBadRequest, Said: "notice title is plain text: no control characters or line breaks"}
		}
	}
	f.posted = append(f.posted, n)
	return nil
}

func (f *fakePoster) triesOf(sub string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.tries[sub]
}

func (f *fakePoster) to(sub string) []portal.Notice {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []portal.Notice
	for _, n := range f.posted {
		if n.Sub == sub {
			out = append(out, n)
		}
	}
	return out
}

type noticeRig struct {
	svc    *Service
	st     *store.Store
	poster *fakePoster
	now    time.Time
}

func newNoticeRig(t *testing.T) *noticeRig {
	t.Helper()
	st := testStore(t)
	cfg := config.Config{AdminRole: "zaentrum-admin", UserRole: "zaentrum-user"}
	// The rig's clock in whole microseconds, as the database keeps a time:
	// a next try it stores is then never a fraction later than the clock it
	// was taken from.
	r := &noticeRig{st: st, poster: &fakePoster{answer: map[string]error{}}, now: time.Now().Truncate(time.Microsecond)}
	r.svc = New(cfg, st, nil, nil, nil, nil, nil)
	r.svc.now = func() time.Time { return r.now }
	r.svc.UseNotices(r.poster)
	return r
}

func (r *noticeRig) ask(t *testing.T, kind string, tmdbID int64, title string, by Requester) store.Wanted {
	t.Helper()
	// as the console's sign-in keeps it of every call with their own token
	r.svc.KeepLimit(context.Background(), by)
	w, _, err := r.svc.Request(context.Background(), store.Wanted{TMDBID: tmdbID, MediaType: kind, Title: title, Year: 2010}, by)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// later moves the clock on and posts what is due.
func (r *noticeRig) later(d time.Duration) int {
	r.now = r.now.Add(d)
	return r.svc.PostDueNotices(context.Background())
}

func movieEvent(item string, tmdbID string) events.ItemEvent {
	return events.ItemEvent{ItemID: item, Type: "movie", ExternalIDs: identity.IDs{"tmdb": tmdbID}}
}

// A movie two people asked for is packaged: each is told once, by a notice
// that names the library's title by the catalog's id of it. Another packaged
// event of it tells nobody again. One an admin asked for on someone's behalf
// has no asker, and tells nobody.
func TestApps19C6EachWhoAskedIsToldOnce(t *testing.T) {
	r := newNoticeRig(t)
	r.withTMDB(t)
	ctx := context.Background()
	w := r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a", Name: "Person A"})
	if again := r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-b"}); again.ID != w.ID {
		t.Fatalf("asking again made another request: %s, %s", again.ID, w.ID)
	}
	r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"}) // asking twice is asking once
	behalf := r.ask(t, "movie", 10378, "Big Buck Bunny", Requester{Sub: "admin-1", Admin: true,
		For: &OnBehalf{Name: "Person C", Via: "an import"}})

	askers, err := r.st.AskersOf(ctx, []string{w.ID, behalf.ID})
	if err != nil {
		t.Fatal(err)
	}
	if got := askers[w.ID]; len(got) != 2 || got[0].Sub != "sub-a" || got[0].Name != "Person A" || got[1].Sub != "sub-b" {
		t.Fatalf("who asked for it: %+v", got)
	}
	if got := askers[behalf.ID]; len(got) != 0 {
		t.Fatalf("one asked for on someone's behalf has askers: %+v", got)
	}

	if err := r.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.OnPackaged(ctx, movieEvent("item-bbb", "10378")); err != nil {
		t.Fatal(err)
	}
	if n := r.later(0); n != 0 {
		t.Errorf("%d posted at once: a notice waits a minute for the catalog to settle", n)
	}
	if n := r.later(2 * time.Minute); n != 2 {
		t.Fatalf("%d posted, want one to each who asked", n)
	}
	for _, sub := range []string{"sub-a", "sub-b"} {
		got := r.poster.to(sub)
		if len(got) != 1 || got[0].Title != "Sintel is ready" || got[0].ItemID != "item-sintel" || got[0].Open != nil || got[0].Body == "" {
			t.Errorf("%s was told %+v", sub, got)
		}
	}
	if got := r.poster.to("admin-1"); len(got) != 0 {
		t.Errorf("the admin who asked on someone's behalf was told %+v", got)
	}

	// Packaged again — a new file, a second event —: nobody is told twice.
	if err := r.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
		t.Fatal(err)
	}
	if n := r.later(2 * time.Minute); n != 0 || len(r.poster.posted) != 2 {
		t.Errorf("told again: %d, %+v", n, r.poster.posted)
	}
	states, err := r.st.NoticesOf(ctx, w.ID)
	if err != nil || len(states) != 2 || states["sub-a"].PostedAt == nil || states["sub-b"].PostedAt == nil {
		t.Errorf("the notices as kept: %+v %v", states, err)
	}
}

// A request an admin declined tells nobody, though its title comes in.
func TestApps19C6ADeclinedRequestTellsNobody(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	w := r.ask(t, "movie", 133701, "Tears of Steel", Requester{Sub: "sub-a"})
	if _, err := r.svc.DeclineRequest(ctx, w.ID, "admin-1"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.OnPackaged(ctx, movieEvent("item-tos", "133701")); err != nil {
		t.Fatal(err)
	}
	if n := r.later(2 * time.Minute); n != 0 {
		t.Errorf("%d told of a declined request", n)
	}
}

// A series is ready with its first episode: its notice waits for the
// catalog's id of the series, which its holdings give, and names it; where
// none comes within a quarter of an hour, the notice opens acquire's page of
// the title instead.
func TestApps19C6ASeriesIsReadyWithItsFirstEpisode(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	r.ask(t, "series", 33050, "Pioneer One", Requester{Sub: "sub-a"})
	r.ask(t, "series", 990777, "Example Harbour Show", Requester{Sub: "sub-b"})
	episode := func(item, tmdbID string) events.ItemEvent {
		one := 1
		return events.ItemEvent{ItemID: item, Type: "episode", SeriesExternalIDs: identity.IDs{"tmdb": tmdbID},
			SeasonNumber: &one, EpisodeNumber: &one}
	}
	for _, ev := range []events.ItemEvent{episode("ep-p1", "33050"), episode("ep-h1", "990777")} {
		if err := r.svc.OnPackaged(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.later(2 * time.Minute); n != 0 {
		t.Fatalf("%d posted before the catalog's id of either series is known", n)
	}
	// The holdings of one are read: the catalog's id of the series.
	r.svc.library.set("series", 33050, "series-p1")
	if n := r.later(2 * time.Minute); n != 1 {
		t.Fatalf("%d posted once one series is known", n)
	}
	if got := r.poster.to("sub-a"); len(got) != 1 || got[0].ItemID != "series-p1" || got[0].Title != "Pioneer One is ready" {
		t.Errorf("told of the series: %+v", got)
	}
	if n := r.later(15 * time.Minute); n != 1 {
		t.Fatalf("%d posted a quarter of an hour on", n)
	}
	got := r.poster.to("sub-b")
	if len(got) != 1 || got[0].ItemID != "" || got[0].Open == nil || got[0].Open.Key != "title" ||
		got[0].Open.With["kind"] != "series" || got[0].Open.With["tmdb"] != "990777" {
		t.Errorf("told of a series the catalog's id of which is not known: %+v", got)
	}
}

// portal-api asking to wait (429) puts the notice off by as long, and the
// rest of the batch with it, without counting it as a try; one it refuses
// for good (400) is given up on; anything else is tried again later.
func TestApps19C6PortalAPIsAnswers(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	w := r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"})
	r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-b"})
	r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-c"})
	r.poster.answer["sub-a"] = &portal.Refused{Status: http.StatusTooManyRequests, RetryAfter: 30 * time.Second}
	if err := r.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
		t.Fatal(err)
	}
	if n := r.later(2 * time.Minute); n != 0 {
		t.Fatalf("%d posted after portal-api asked to wait", n)
	}
	r.poster.answer["sub-b"] = &portal.Refused{Status: http.StatusBadRequest, Said: "notice title: too long"}
	r.poster.answer["sub-c"] = &portal.Refused{Status: http.StatusServiceUnavailable}
	if n := r.later(31 * time.Second); n != 1 {
		t.Fatalf("%d posted once the wait was over", n)
	}
	states, _ := r.st.NoticesOf(ctx, w.ID)
	if a := states["sub-a"]; a.PostedAt == nil || a.Tries != 0 {
		t.Errorf("the one put off: %+v", a)
	}
	if b := states["sub-b"]; b.GaveUpAt == nil || b.PostedAt != nil || b.Error == "" {
		t.Errorf("the one refused for good: %+v", b)
	}
	if c := states["sub-c"]; c.GaveUpAt != nil || c.PostedAt != nil || c.Tries != 1 {
		t.Errorf("the one to try again: %+v", c)
	}
	if n := r.later(2 * time.Minute); n != 1 || len(r.poster.to("sub-c")) != 1 {
		t.Errorf("tried again: %d", n)
	}
}

// Without a poster — no portal-api address, no service account — no notice
// is made.
func TestApps19C6NoNoticesWithoutAPoster(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	r.svc.UseNotices(nil)
	w := r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"})
	if err := r.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
		t.Fatal(err)
	}
	if states, err := r.st.NoticesOf(ctx, w.ID); err != nil || len(states) != 0 {
		t.Errorf("notices made without a poster: %+v %v", states, err)
	}
}

// A notice's title is held to portal-api's 80 characters, its name cut, on
// one line of plain text.
func TestApps19C6ANoticesWords(t *testing.T) {
	long := ""
	for len(long) < 120 {
		long += "Example Long Title "
	}
	ready := store.ReadyNotice{Sub: "sub-a", Kind: "movie", TMDBID: 45745}
	n := readyNotice(ready, long, "")
	if c := len([]rune(n.Title)); c > noticeTitleMax || n.Open == nil || n.Open.With["tmdb"] != "45745" || n.Open.With["kind"] != "movie" {
		t.Errorf("%d characters, %+v", c, n)
	}
	if n := readyNotice(ready, "Sintel", "item-1"); n.Open != nil || n.ItemID != "item-1" {
		t.Errorf("a notice names the item or opens a page, never both: %+v", n)
	}
	if n := readyNotice(ready, "A\u202eB\nC", ""); n.Title != "AB C is ready" {
		t.Errorf("a title that is no plain text: %q", n.Title)
	}
	if n := readyNotice(ready, "\u2066\n", ""); n.Title != "A title you asked for is ready" {
		t.Errorf("a title of nothing: %q", n.Title)
	}
}

// withTMDB gives the rig a TMDB of its own: Sintel and Big Buck Bunny as
// TMDB names them, and an invented title whose name is no plain text.
func (r *noticeRig) withTMDB(t *testing.T) *fakeTMDB {
	t.Helper()
	f := newFakeTMDB()
	f.movies[45745] = map[string]any{"id": 45745, "title": "Sintel", "release_date": "2010-09-27"}
	f.movies[10378] = map[string]any{"id": 10378, "title": "Big Buck Bunny", "release_date": "2008-04-10"}
	f.movies[990202] = map[string]any{"id": 990202, "title": "Example\u202e Mirror\nFilm\twith\u2067 Marks", "release_date": "2021-01-01"}
	r.svc.tm = f.client(t)
	return f
}

// Review of the apps' contributions, M1 and its second look: what a notice
// calls its title is TMDB's name of it, never the words the request was made
// with in the console — those are its writer's, and the notice goes to
// everyone who asked. Where TMDB has no name for it, they go to their writer
// alone, plain; anyone else who asked is told with neutral words.
func TestApps19C6ANoticeNamesTMDBsTitle(t *testing.T) {
	r := newNoticeRig(t)
	r.withTMDB(t)
	ctx := context.Background()
	const words = "Example words chosen by person A"
	r.ask(t, "movie", 45745, words, Requester{Sub: "sub-a"})
	// sub-b asks from an app, and has been to the console before: an app's
	// call names no limit, so it keeps none
	r.svc.KeepLimit(ctx, Requester{Sub: "sub-b"})
	if _, err := r.svc.AppsAsk(ctx, "movie", 45745, Requester{Sub: "sub-b"}); err != nil {
		t.Fatal(err)
	}
	// TMDB knows no title 990555: the words it was asked for with are its
	// writer's alone.
	r.ask(t, "movie", 990555, "Example\u2067 Unknown\tTitle\n", Requester{Sub: "sub-c"})
	r.ask(t, "movie", 990555, "Example words of person D", Requester{Sub: "sub-d"})
	for _, ev := range []events.ItemEvent{movieEvent("item-sintel", "45745"), movieEvent("item-x", "990555")} {
		if err := r.svc.OnPackaged(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	if n := r.later(2 * time.Minute); n != 4 {
		t.Fatalf("%d posted", n)
	}
	for _, sub := range []string{"sub-a", "sub-b"} {
		if got := r.poster.to(sub); len(got) != 1 || got[0].Title != "Sintel is ready" || strings.Contains(got[0].Title+got[0].Body, words) {
			t.Errorf("%s was told %+v", sub, got)
		}
	}
	if got := r.poster.to("sub-c"); len(got) != 1 || got[0].Title != "Example Unknown Title is ready" {
		t.Errorf("the writer of a title TMDB does not know: %+v", got)
	}
	if got := r.poster.to("sub-d"); len(got) != 1 || got[0].Title != "A title you asked for is ready" {
		t.Errorf("one who asked after for a title TMDB does not know: %+v", got)
	}
	rows, err := r.svc.AppsRequests(ctx, Requester{Sub: "sub-b"})
	if err != nil || len(rows) != 1 || rows[0].Title != "Sintel" {
		t.Errorf("sub-b's requests page: %+v %v", rows, err)
	}
}

// Review of the apps' contributions, M1: a title whose name is no plain
// text — a mark that turns the text around, a line break — still posts, as
// plain text; so does one TMDB cannot be asked for meanwhile, by TMDB's name
// kept with the request as it was made.
func TestApps19C6ATitleThatIsNoPlainTextStillPosts(t *testing.T) {
	r := newNoticeRig(t)
	tm := r.withTMDB(t)
	ctx := context.Background()
	r.ask(t, "movie", 990202, "Example Mirror Film", Requester{Sub: "sub-a"})
	r.ask(t, "movie", 10378, "Example\u202e Bunny\nWords", Requester{Sub: "sub-b"})
	if err := r.svc.OnPackaged(ctx, movieEvent("item-mirror", "990202")); err != nil {
		t.Fatal(err)
	}
	if n := r.later(2 * time.Minute); n != 1 {
		t.Fatalf("%d posted", n)
	}
	if got := r.poster.to("sub-a"); len(got) != 1 || got[0].Title != "Example Mirror Film with Marks is ready" {
		t.Errorf("told %+v", got)
	}
	tm.set(func(f *fakeTMDB) { f.down = true })
	if err := r.svc.OnPackaged(ctx, movieEvent("item-bbb", "10378")); err != nil {
		t.Fatal(err)
	}
	if n := r.later(2 * time.Minute); n != 1 {
		t.Fatalf("%d posted with TMDB down", n)
	}
	if got := r.poster.to("sub-b"); len(got) != 1 || got[0].Title != "Big Buck Bunny is ready" {
		t.Errorf("told with TMDB down %+v", got)
	}
}

// Review of the apps' contributions, M1: a notice portal-api refuses (400)
// is logged with the reason it gave, and not tried again.
func TestApps19C6ARefusalIsLoggedWithItsReasonAndNotTriedAgain(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	w := r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"})
	r.poster.always = map[string]error{"sub-a": &portal.Refused{Status: http.StatusBadRequest, Said: "notice title is at most 80 characters"}}
	if err := r.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
		t.Fatal(err)
	}
	out := logOf(t, func() {
		for i := 0; i < 4; i++ {
			r.later(3 * time.Hour)
		}
	})
	if r.poster.triesOf("sub-a") != 1 {
		t.Errorf("tried %d times", r.poster.triesOf("sub-a"))
	}
	if !strings.Contains(out, "request "+w.ID+" is refused for good") || !strings.Contains(out, "400: notice title is at most 80 characters") {
		t.Errorf("logged:\n%s", out)
	}
	if st, _ := r.st.NoticesOf(ctx, w.ID); st["sub-a"].GaveUpAt == nil || st["sub-a"].Tries != 1 {
		t.Errorf("as kept: %+v", st["sub-a"])
	}
}

// Review of the apps' contributions, N7 and L5: a notice portal-api keeps
// failing is tried eight times, with a growing pause, and given up on then;
// a 429 is no try, and its wait an hour at the most, whatever it names.
func TestApps19C6EightTriesAndNoMore(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	w := r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"})
	r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-b"})
	r.poster.always = map[string]error{"sub-a": &portal.Refused{Status: http.StatusServiceUnavailable}}
	r.poster.answer["sub-b"] = &portal.Refused{Status: http.StatusTooManyRequests, RetryAfter: 1000 * time.Hour}
	if err := r.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
		t.Fatal(err)
	}
	r.later(2 * time.Minute)
	if st, _ := r.st.NoticesOf(ctx, w.ID); st["sub-b"].PostedAt != nil || st["sub-b"].Tries != 0 {
		t.Fatalf("the one asked to wait: %+v", st["sub-b"])
	}
	r.later(time.Hour + time.Second)
	if len(r.poster.to("sub-b")) != 1 {
		t.Errorf("a wait of a thousand hours is an hour: %+v", r.poster.posted)
	}
	for i := 0; i < 12; i++ {
		r.later(3 * time.Hour)
	}
	if n := r.poster.triesOf("sub-a"); n != noticeTries {
		t.Errorf("tried %d times, want %d", n, noticeTries)
	}
	if st, _ := r.st.NoticesOf(ctx, w.ID); st["sub-a"].GaveUpAt == nil || st["sub-a"].Tries != noticeTries || st["sub-a"].PostedAt != nil {
		t.Errorf("as kept: %+v", st["sub-a"])
	}
}

// Review of the apps' contributions, L3 and its second look: TMDB failing as
// a request is made and as its notice is posted is logged without its v3
// key, not a piece of it; the notice waits for TMDB, no try counted, and is
// posted noticeMaxAge after it was made, its writer told with their words
// and anyone else with neutral ones.
func TestApps19C6TMDBsKeyIsNeverLogged(t *testing.T) {
	r := newNoticeRig(t)
	const key = "v3Kq7Zt4Wm2Pv8Rs6Nx3"
	tm := tmdb.New(key, "en-US")
	tm.BaseURL, tm.ImageBase = "http://127.0.0.1:1", "http://127.0.0.1:1/t/p/"
	r.svc.tm = tm
	ctx := context.Background()
	logged := logOf(t, func() {
		r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"})
		r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-b"})
		if err := r.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
			t.Fatal(err)
		}
		if n := r.later(2 * time.Minute); n != 0 {
			t.Errorf("posted %d while TMDB fails", n)
		}
		for i := 0; i < 7*24; i++ {
			r.later(time.Hour)
		}
	})
	if got := r.poster.to("sub-a"); len(got) != 1 || got[0].Title != "Sintel is ready" {
		t.Errorf("the writer was told %+v", got)
	}
	if got := r.poster.to("sub-b"); len(got) != 1 || got[0].Title != "A title you asked for is ready" {
		t.Errorf("one who asked after was told %+v", got)
	}
	for _, line := range []string{"TMDB's name of movie 45745, for a request of it", "TMDB's name of movie 45745, for the ready notice of request",
		"waited for", "not waited for past 168h0m0s", "api_key=…"} {
		if !strings.Contains(logged, line) {
			t.Errorf("no %q in the log", line)
		}
	}
	if piece := pieceOfKey(logged, key); piece != "" {
		t.Errorf("the log holds TMDB's key, %q of it", piece)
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

// Review of the apps' contributions, L4: two replicas post from one store.
// One claims a batch and is slow — its lease runs out —; the other claims
// it then and posts it; the first, going on, posts and records nothing.
// Each person is told once.
func TestApps19C6TwoReplicasPostANoticeOnce(t *testing.T) {
	a := newNoticeRig(t)
	b := &noticeRig{st: a.st, poster: &fakePoster{answer: map[string]error{}}, now: a.now}
	b.svc = New(a.svc.cfg, a.st, nil, nil, nil, nil, nil)
	b.svc.now = func() time.Time { return b.now }
	b.svc.UseNotices(b.poster)
	ctx := context.Background()
	w := a.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"})
	a.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-b"})
	if err := a.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
		t.Fatal(err)
	}
	a.now = a.now.Add(2 * time.Minute)
	stale, err := a.st.ClaimNotices(ctx, a.now, noticeBatch, noticeLease)
	if err != nil || len(stale) != 2 {
		t.Fatalf("replica A claims: %+v %v", stale, err)
	}
	// A is slow: its lease runs out, and B claims and posts the batch.
	b.now = a.now.Add(noticeLease + time.Second)
	if n := b.svc.PostDueNotices(ctx); n != 2 {
		t.Fatalf("replica B posted %d", n)
	}
	a.now = b.now
	for _, n := range stale {
		if ok, _ := a.svc.postReady(ctx, n, noticePass{}); ok {
			t.Errorf("replica A posted %s's notice too", n.Sub)
		}
	}
	if len(a.poster.posted) != 0 || len(b.poster.posted) != 2 {
		t.Errorf("A posted %d, B %d", len(a.poster.posted), len(b.poster.posted))
	}
	if st, _ := a.st.NoticesOf(ctx, w.ID); st["sub-a"].PostedAt == nil || st["sub-b"].PostedAt == nil {
		t.Errorf("as kept: %+v", st)
	}
}

// logOf is what the log says while fn runs.
func logOf(t *testing.T, fn func()) string {
	t.Helper()
	var mu sync.Mutex
	var buf strings.Builder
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

// Review of the apps' contributions, second look, M1: a notice of a request
// TMDB could not name as it was made reads TMDB as it is posted. Where TMDB
// has no name — off, not knowing the id, naming it with nothing to show —
// it is posted at once, its writer told with their words, anyone else with
// neutral ones. Where TMDB fails or is slow, it waits, no try counted, and
// is posted with TMDB's name once TMDB answers, or as above once it is
// noticeMaxAge old. A request TMDB named as it was made keeps that name,
// TMDB down or not.
func TestApps19C6ANoticeWaitsForTMDBsName(t *testing.T) {
	defer shortened(&requestTMDBWait, 300*time.Millisecond)()
	defer shortened(&appsTMDBWait, 300*time.Millisecond)()
	up, _ := wordsTMDB(t)
	for _, tc := range []struct {
		name string
		tm   func(f *fakeTMDB) *tmdb.Client
		id   int64
		wait bool // TMDB fails or is slow: the notice waits for it
	}{
		{"TMDB is off", func(*fakeTMDB) *tmdb.Client { return nil }, 45745, false},
		{"TMDB does not know it", func(*fakeTMDB) *tmdb.Client { return up }, 990555, false},
		{"TMDB names it with nothing to show", func(*fakeTMDB) *tmdb.Client { return up }, 990556, false},
		{"TMDB fails", func(f *fakeTMDB) *tmdb.Client { f.down = true; return f.client(t) }, 45745, true},
		{"TMDB is slow", func(*fakeTMDB) *tmdb.Client { return slowTMDB(t, 2*time.Second) }, 45745, true},
	} {
		for _, comesBack := range []bool{false, true} {
			if comesBack && !tc.wait {
				continue
			}
			name := tc.name
			if comesBack {
				name += ", then answers"
			}
			t.Run(name, func(t *testing.T) {
				r := newNoticeRig(t)
				f := newFakeTMDB()
				f.movies[45745] = map[string]any{"id": 45745, "title": "Sintel", "release_date": "2010-09-27", "poster_path": "/sintel.jpg"}
				r.svc.tm = tc.tm(f)
				ctx := context.Background()
				w := r.ask(t, "movie", tc.id, writersWords, Requester{Sub: "sub-a"})
				r.ask(t, "movie", tc.id, "Example words of person B", Requester{Sub: "sub-b"})
				if w.TitleSource != store.TitleSourceWriter {
					t.Fatalf("the request's words are %q's", w.TitleSource)
				}
				if err := r.svc.OnPackaged(ctx, movieEvent("item-x", strconv.FormatInt(tc.id, 10))); err != nil {
					t.Fatal(err)
				}
				posted := r.later(2 * time.Minute)
				wantA, wantB := writersWords+" is ready", "A title you asked for is ready"
				if tc.wait {
					if posted != 0 {
						t.Fatalf("%d posted while TMDB fails", posted)
					}
					for day := 0; day < 6; day++ {
						if n := r.later(24 * time.Hour); n != 0 {
							t.Fatalf("%d posted on day %d", n, day+1)
						}
					}
					if st, _ := r.st.NoticesOf(ctx, w.ID); st["sub-a"].Tries != 0 || st["sub-a"].GaveUpAt != nil {
						t.Errorf("waiting for TMDB: %+v", st["sub-a"])
					}
					if comesBack {
						r.svc.tm = up
						wantA, wantB = "Sintel is ready", "Sintel is ready"
					}
					posted = r.later(24 * time.Hour)
				}
				if posted != 2 {
					t.Fatalf("%d posted", posted)
				}
				if got := r.poster.to("sub-a"); len(got) != 1 || got[0].Title != wantA {
					t.Errorf("the writer was told %+v", got)
				}
				if got := r.poster.to("sub-b"); len(got) != 1 || got[0].Title != wantB || strings.Contains(got[0].Title+got[0].Body, "person A") {
					t.Errorf("one who asked after was told %+v", got)
				}
			})
		}
	}
	t.Run("TMDB named it as it was asked for, and is down", func(t *testing.T) {
		r := newNoticeRig(t)
		f := r.withTMDB(t)
		ctx := context.Background()
		r.ask(t, "movie", 45745, writersWords, Requester{Sub: "sub-a"})
		r.ask(t, "movie", 45745, "Example words of person B", Requester{Sub: "sub-b"})
		f.set(func(f *fakeTMDB) { f.down = true })
		r.svc.details = detailsCache{}
		if err := r.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
			t.Fatal(err)
		}
		if n := r.later(2 * time.Minute); n != 2 {
			t.Fatalf("%d posted", n)
		}
		for _, sub := range []string{"sub-a", "sub-b"} {
			if got := r.poster.to(sub); len(got) != 1 || got[0].Title != "Sintel is ready" {
				t.Errorf("%s was told %+v", sub, got)
			}
		}
	})
}

// Review of the apps' contributions, second look, 4: acquire's token
// refused — portal-api's 401 or 403, the token endpoint refusing its client
// — uses up no try of a notice: it waits as long as it is old, an hour at
// the most, while the deployment is fixed, and is posted then; past
// noticeMaxAge it is given up on. So is one portal-api keeps asking to wait.
func TestApps19C6ATokenRefusedUsesUpNoTry(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	w := r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"})
	for _, sub := range []string{"sub-b", "sub-c", "sub-d", "sub-e", "sub-f"} {
		r.ask(t, "movie", 45745, "Sintel", Requester{Sub: sub})
	}
	r.poster.always = map[string]error{
		"sub-a": &portal.Refused{Status: http.StatusUnauthorized},
		"sub-b": &portal.Refused{Status: http.StatusForbidden, Said: "the token names no addon"},
		"sub-c": fmt.Errorf("acquire's service account: %w", &gateway.TokenError{Status: http.StatusUnauthorized, Said: "invalid_client"}),
		"sub-d": &portal.Refused{Status: http.StatusForbidden},
		// The token endpoint refusing the client: 400 while the realm step
		// isn't done (unauthorized_client), and 403.
		"sub-e": fmt.Errorf("acquire's service account: %w", &gateway.TokenError{Status: http.StatusBadRequest, Said: "unauthorized_client"}),
		"sub-f": fmt.Errorf("acquire's service account: %w", &gateway.TokenError{Status: http.StatusForbidden, Said: "access_denied"}),
	}
	if err := r.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
		t.Fatal(err)
	}
	start := r.now
	// The pauses grow with the notice's age: posts at minutes 1, 2, 4, 8,
	// 16, 32 and 64.
	for r.now.Sub(start) < 64*time.Minute {
		r.later(time.Minute)
	}
	if got := r.poster.triesOf("sub-a"); got != 7 {
		t.Errorf("%d posts tried in the first hour, want 7", got)
	}
	r.later(3 * time.Hour)
	before := r.poster.triesOf("sub-a")
	for i := 0; i < 3; i++ {
		r.later(time.Hour + time.Second)
	}
	if got := r.poster.triesOf("sub-a") - before; got != 3 {
		t.Errorf("%d posts tried in three hours, want an hour's pause at the most", got)
	}
	// The realm is fixed for sub-d's notice on the third day.
	r.later(2 * 24 * time.Hour)
	delete(r.poster.always, "sub-d")
	r.later(time.Hour + time.Second)
	st, _ := r.st.NoticesOf(ctx, w.ID)
	if d := st["sub-d"]; d.PostedAt == nil || d.Tries != 0 {
		t.Errorf("posted once the realm was fixed: %+v", d)
	}
	for _, sub := range []string{"sub-a", "sub-b", "sub-c", "sub-e", "sub-f"} {
		if n := st[sub]; n.Tries != 0 || n.GaveUpAt != nil || n.PostedAt != nil || r.poster.triesOf(sub) <= noticeTries {
			t.Errorf("%s's notice, %d posts tried: %+v", sub, r.poster.triesOf(sub), n)
		}
	}
	for r.now.Sub(start) < noticeMaxAge-2*time.Hour {
		r.later(time.Hour)
	}
	st, _ = r.st.NoticesOf(ctx, w.ID)
	for _, sub := range []string{"sub-a", "sub-b", "sub-c", "sub-e", "sub-f"} {
		if n := st[sub]; n.GaveUpAt != nil {
			t.Errorf("%s's notice, given up on before %s: %+v", sub, noticeMaxAge, n)
		}
	}
	for i := 0; i < 4; i++ {
		r.later(time.Hour)
	}
	st, _ = r.st.NoticesOf(ctx, w.ID)
	for _, sub := range []string{"sub-a", "sub-b", "sub-c", "sub-e", "sub-f"} {
		if n := st[sub]; n.GaveUpAt == nil || n.PostedAt != nil || n.Error == "" {
			t.Errorf("%s's notice, given up on after %s: %+v", sub, noticeMaxAge, n)
		}
	}

	busy := newNoticeRig(t)
	w = busy.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"})
	busy.poster.always = map[string]error{"sub-a": &portal.Refused{Status: http.StatusTooManyRequests, RetryAfter: time.Hour}}
	if err := busy.svc.OnPackaged(ctx, movieEvent("item-sintel", "45745")); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 7*24+2; i++ {
		busy.later(time.Hour + time.Second)
	}
	if n, _ := busy.st.NoticesOf(ctx, w.ID); n["sub-a"].GaveUpAt == nil || busy.poster.triesOf("sub-a") > 7*24+2 {
		t.Errorf("a notice portal-api keeps asking to wait: %+v", n["sub-a"])
	}
}

// Review of the apps' contributions, second look, 3: a portal-api from
// before 19.C6 refuses a notice that opens a page of acquire's own (400): it
// is posted once more naming nothing to open, and that is logged once.
func TestApps19C6ANoticeAnOlderPortalAPIRefuses(t *testing.T) {
	r := newNoticeRig(t)
	r.withTMDB(t)
	r.poster.noOpen = true
	ctx := context.Background()
	r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-a"})
	r.ask(t, "movie", 10378, "Big Buck Bunny", Requester{Sub: "sub-b"})
	// A movie the catalog names no item of: its notice opens acquire's page.
	ev := movieEvent("", "45745")
	ev.ItemID = "not an item id"
	for _, ev := range []events.ItemEvent{ev, movieEvent("item-bbb", "10378")} {
		if err := r.svc.OnPackaged(ctx, ev); err != nil {
			t.Fatal(err)
		}
	}
	var posted int
	out := logOf(t, func() { posted = r.later(2 * time.Minute) })
	if posted != 2 {
		t.Fatalf("%d posted", posted)
	}
	if got := r.poster.to("sub-a"); len(got) != 1 || got[0].Open != nil || got[0].ItemID != "" || got[0].Title != "Sintel is ready" ||
		r.poster.triesOf("sub-a") != 2 {
		t.Errorf("told %+v, in %d posts", got, r.poster.triesOf("sub-a"))
	}
	if got := r.poster.to("sub-b"); len(got) != 1 || got[0].ItemID != "item-bbb" || r.poster.triesOf("sub-b") != 1 {
		t.Errorf("a notice that names the library's title: %+v", got)
	}
	if strings.Count(out, "refused a ready notice that opens acquire's page") != 1 {
		t.Errorf("the log:\n%s", out)
	}
	// Once more: not logged again.
	r.ask(t, "movie", 990202, "Example Mirror Film", Requester{Sub: "sub-c"})
	ev = movieEvent("", "990202")
	ev.ItemID = "not an item id"
	if err := r.svc.OnPackaged(ctx, ev); err != nil {
		t.Fatal(err)
	}
	out = logOf(t, func() { posted = r.later(2 * time.Minute) })
	if posted != 1 || strings.Contains(out, "refused a ready notice that opens") {
		t.Errorf("%d posted, logged:\n%s", posted, out)
	}
}

// Review of the apps' contributions, second look, 6: the notices are posted
// with a client of their own where one is set, else with the service
// account's tokens.
func TestApps19C6NoticeTokens(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		mu.Lock()
		asked = append(asked, r.PostForm.Get("client_id")+":"+r.PostForm.Get("client_secret"))
		mu.Unlock()
		_ = json.NewEncoder(w).Encode(map[string]any{"access_token": "token", "expires_in": 300})
	}))
	defer srv.Close()
	service := gateway.NewTokenSource(srv.URL, "acquire-svc", "svc-secret")
	for _, tc := range []struct {
		name     string
		id, pass string
		want     string
	}{
		{"none of their own", "", "", "acquire-svc:svc-secret"},
		{"the service client named", "acquire-svc", "", "acquire-svc:svc-secret"},
		{"one of their own", "acquire-notices", "notice-secret", "acquire-notices:notice-secret"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg := config.Config{SvcTokenURL: srv.URL, SvcClientID: "acquire-svc", SvcSecret: "svc-secret",
				NoticeClientID: tc.id, NoticeSecret: tc.pass}
			tokens := NoticeTokens(cfg, service)
			if (tc.id == "" || tc.id == "acquire-svc") != (tokens == service) {
				t.Errorf("the service account's tokens: %v", tokens == service)
			}
			mu.Lock()
			asked = nil
			mu.Unlock()
			if _, err := portal.New("http://portal-api.invalid", tokens).Tokens.Token(context.Background()); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			defer mu.Unlock()
			if tokens != service && (len(asked) != 1 || asked[0] != tc.want) {
				t.Errorf("asked for a token as %v, want %s", asked, tc.want)
			}
		})
	}
}

// Review of #15, gap 3: a notice's age is taken by the clock it was made
// with. A replica whose clock is a month ahead of the database's still lets
// a series' notice wait its quarter of an hour for the catalog's id.
func TestApps19C6ANoticesAgeIsTheReplicasClock(t *testing.T) {
	r := newNoticeRig(t)
	r.now = time.Now().Add(30 * 24 * time.Hour).Truncate(time.Microsecond)
	ctx := context.Background()
	w := r.ask(t, "series", 33050, "Pioneer One", Requester{Sub: "sub-a"})
	one := 1
	if err := r.svc.OnPackaged(ctx, events.ItemEvent{ItemID: "ep-p1", Type: "episode", SeriesExternalIDs: identity.IDs{"tmdb": "33050"},
		SeasonNumber: &one, EpisodeNumber: &one}); err != nil {
		t.Fatal(err)
	}
	if n := r.later(2 * time.Minute); n != 0 {
		st, _ := r.st.NoticesOf(ctx, w.ID)
		t.Fatalf("%d posted before the series' quarter of an hour: %+v", n, st["sub-a"])
	}
	r.svc.library.set("series", 33050, "series-p1")
	if n := r.later(2 * time.Minute); n != 1 {
		t.Fatalf("%d posted once the series is known", n)
	}
	if got := r.poster.to("sub-a"); len(got) != 1 || got[0].ItemID != "series-p1" {
		t.Errorf("told of the series: %+v", got)
	}
}
