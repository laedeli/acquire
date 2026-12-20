package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// How a typed search keeps its sources without an answer: no database needed.
func TestTheLastAskOfASourceDecidesIfItIsNamed(t *testing.T) {
	var l lastAsks
	// Failed early, answered later: not named.
	l.note("early", NoAnswerUnreachable)
	l.note("early", "")
	// Answered early, failed later: named, with the later code.
	l.note("late", "")
	l.note("late", NoAnswerRateLimited)
	// Out of time.
	l.note("slow", NoAnswerTimedOut)
	names, by := noAnswers(l.list())
	if got := strings.Join(names, ","); got != "late,slow" {
		t.Fatalf("named %q, want late,slow", got)
	}
	if by[0].Code != NoAnswerRateLimited || by[1].Code != NoAnswerTimedOut {
		t.Errorf("codes %+v", by)
	}
	// Nothing asked, nothing failed: an empty list, not nil.
	var none lastAsks
	if got := none.list(); got == nil || len(got) != 0 {
		t.Errorf("an empty search: %#v", got)
	}
}

// The sources that cannot be asked carry the fleet's code, in the fleet's order.
func TestTheFleetNamesWhatCannotBeAsked(t *testing.T) {
	f := fleet{unusable: []string{"b", "a"}, codes: map[string]string{"a": NoAnswerQueryLimit, "b": NoAnswerBackingOff}}
	got := f.cannotBeAsked()
	if len(got) != 2 || got[0] != (NoAnswer{"b", NoAnswerBackingOff}) || got[1] != (NoAnswer{"a", NoAnswerQueryLimit}) {
		t.Errorf("%+v", got)
	}
	if got := (fleet{}).cannotBeAsked(); got == nil || len(got) != 0 {
		t.Errorf("none: %#v", got)
	}
}

// movieTarget makes a monitored movie the typed search can find by its IMDb id,
// and answers its target's id.
func movieTarget(t *testing.T, svc *Service) string {
	t.Helper()
	ctx := context.Background()
	if err := svc.st.UpsertTitle(ctx, store.Title{TMDBID: 990321, IMDBID: "tt9903210", Kind: "movie", Title: "Example Movie", Year: 2020, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	id := store.TitleID("movie", 990321)
	tid := store.TargetID(id, nil, nil)
	if err := svc.st.UpsertTarget(ctx, store.Target{ID: tid, TitleID: id, Kind: "movie", Monitored: true, State: store.TargetWanted}); err != nil {
		t.Fatal(err)
	}
	return tid
}

// A target's typed search names the sources that timed out, back off and are
// out of their daily queries, with the codes of the manual search.
func TestATargetSearchNamesTheSourcesWithoutAnAnswer(t *testing.T) {
	svc := e2eService(t, &fakeGateway{}, testBox(t))
	svc.timing = searchTiming{manualDeadline: 3 * time.Second, manualPerSource: 400 * time.Millisecond, typedPerSource: 300 * time.Millisecond}
	ctx := context.Background()
	tid := movieTarget(t, svc)

	good := newFakeSource(t, "usenet", "ok.9", "Example.Movie.2020.1080p.BluRay.x265-G")
	slow := newFakeSource(t, "torrent", "sk.9", "Example.Movie.2020.1080p.BluRay.x265-G")
	backing := newFakeSource(t, "usenet", "bk.9", "Example.Movie.2020.1080p.BluRay.x265-G")
	limited := newFakeSource(t, "usenet", "lk.9", "Example.Movie.2020.1080p.BluRay.x265-G")
	addSource(t, svc, "a-good", good, nil)
	addSource(t, svc, "b-slow", slow, nil)
	b := addSource(t, svc, "c-backing", backing, nil)
	// Caps on save spent the one query of the day.
	addSource(t, svc, "d-limited", limited, func(in *SourceInput) { in.QueryLimitDay = OptionalInt{Set: true, Value: intp(1)} })
	slow.slowBy(2 * time.Second)
	if err := svc.st.IndexerFailed(ctx, b.ID, "HTTP 503", true, time.Hour, 2*time.Hour); err != nil {
		t.Fatal(err)
	}

	res, err := svc.TargetSearch(ctx, tid)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := codesOf(t, res), "b-slow=timedOut,c-backing=backingOff,d-limited=queryLimit"; got != want {
		t.Fatalf("named %s, want %s", got, want)
	}
	if len(res.Candidates) == 0 || res.Candidates[0].Indexer != "a-good" {
		t.Errorf("candidates %+v", res.Candidates)
	}
	// No key and no sentence in the answer.
	out, _ := json.Marshal(res)
	for _, no := range []string{"ok.9", "sk.9", "bk.9", "lk.9", "backing off until", "daily query limit"} {
		if strings.Contains(string(out), no) {
			t.Errorf("%q is in the answer: %s", no, out)
		}
	}
	// The sweep's and a grab's search is the same one: its candidates alone.
	cands, err := svc.SearchTarget(ctx, tid)
	if err != nil || len(cands) != len(res.Candidates) {
		t.Errorf("SearchTarget: %d candidates (%v), want %d", len(cands), err, len(res.Candidates))
	}
}

// A source that failed in an early stage and answered in a later one is not
// named; one that answered early and failed in a later stage is.
func TestATargetSearchNamesASourceByItsLastAsk(t *testing.T) {
	svc := e2eService(t, &fakeGateway{}, testBox(t))
	ctx := context.Background()
	tid := movieTarget(t, svc)
	title := "Example.Movie.2020.1080p.BluRay.x265-G"

	early := newFakeSource(t, "usenet", "ek.9", title)
	late := newFakeSource(t, "usenet", "lk.9", title)
	steady := newFakeSource(t, "usenet", "sk.9", title)
	addSource(t, svc, "a-early-fail", early, nil)
	addSource(t, svc, "b-late-fail", late, nil)
	addSource(t, svc, "c-steady", steady, nil)
	// The id stage (t=movie) finds nothing verified, so the text stage runs.
	early.setFor("movie", "503")
	late.setFor("movie", "empty")
	late.setFor("search", "503")
	steady.setFor("movie", "empty")

	res, err := svc.TargetSearch(ctx, tid)
	if err != nil {
		t.Fatal(err)
	}
	if got, want := codesOf(t, res), "b-late-fail=unreachable"; got != want {
		t.Fatalf("named %s, want %s", got, want)
	}
	if len(res.Candidates) == 0 {
		t.Errorf("no candidates from the text stage")
	}
}

// With sources configured and in scope but none to ask, the console's call
// answers an empty list naming them; a target's grab keeps its error.
func TestATargetSearchWithNoSourceToAskIsAnAnswer(t *testing.T) {
	svc := e2eService(t, &fakeGateway{}, testBox(t))
	ctx := context.Background()
	tid := movieTarget(t, svc)

	// Nothing configured: an error for every caller.
	if _, err := svc.TargetSearch(ctx, tid); !errors.Is(err, errNoSources) {
		t.Fatalf("none configured: %v", err)
	}

	src := newFakeSource(t, "usenet", "bk.9", "Example.Movie.2020.1080p.BluRay.x265-G")
	added := addSource(t, svc, "only", src, nil)
	if err := svc.st.IndexerFailed(ctx, added.ID, "HTTP 503", true, time.Hour, 2*time.Hour); err != nil {
		t.Fatal(err)
	}
	res, err := svc.TargetSearch(ctx, tid)
	if err != nil {
		t.Fatal(err)
	}
	if got := codesOf(t, res); got != "only=backingOff" {
		t.Errorf("named %s", got)
	}
	if res.Candidates == nil || len(res.Candidates) != 0 {
		t.Errorf("candidates %#v, want an empty list", res.Candidates)
	}
	out, _ := json.Marshal(res)
	if strings.Contains(string(out), "backing off until") || strings.Contains(string(out), "bk.9") {
		t.Errorf("a sentence or a key in the answer: %s", out)
	}

	// The sweep's and a grab's search stays an error.
	if _, err := svc.SearchTarget(ctx, tid); err == nil || !strings.Contains(err.Error(), "no search source can be asked right now") {
		t.Errorf("SearchTarget: %v", err)
	}
	if _, err := svc.GrabTarget(ctx, tid, "missing"); err == nil || !strings.Contains(err.Error(), "no search source can be asked right now") {
		t.Errorf("GrabTarget: %v", err)
	}
}

// A request that follows its movie's target answers the typed search with its
// sources without an answer.
func TestTheReleasesOfAFollowingRequestNameTheSourcesWithoutAnAnswer(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	r.tmdb.set(func(f *fakeTMDB) {
		f.movies[990100] = map[string]any{"id": 990100, "title": "Example Clay Film", "status": "Released", "release_date": dateOf(day(-60)),
			"release_dates": map[string]any{"results": []map[string]any{{"iso_3166_1": "US",
				"release_dates": []map[string]any{{"type": 4, "release_date": day(-5).Format(time.RFC3339)}}}}}}
	})
	movie, _, _ := r.svc.Request(ctx, store.Wanted{TMDBID: 990100, MediaType: "movie", Title: "Example Clay Film", Year: 2026}, Requester{Sub: "user"})
	r.settle(t, false)
	src := newFakeSource(t, "usenet", "K", "Example.Clay.Film.2026.1080p.WEB-DL.x264-GRP")
	added := addSource(t, r.svc, "example", src, nil)
	if err := r.svc.ApproveForGrab(ctx, movie.ID, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.st.IndexerFailed(ctx, added.ID, "HTTP 503", true, time.Hour, 2*time.Hour); err != nil {
		t.Fatal(err)
	}
	res, err := r.svc.Releases(ctx, movie.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := codesOf(t, res); got != "example=backingOff" || len(res.Candidates) != 0 {
		t.Errorf("named %s with %d candidates", got, len(res.Candidates))
	}
}
