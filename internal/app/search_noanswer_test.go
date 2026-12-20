package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/indexer"
	"github.com/laedeli/acquire/internal/store"
)

// codesOf reads a search's incompleteBy as "name=code" in its order, and checks
// it names the sources of incomplete in the same order.
func codesOf(t *testing.T, res SearchResult) string {
	t.Helper()
	if len(res.Incomplete) != len(res.IncompleteBy) {
		t.Fatalf("incomplete %v and incompleteBy %v differ in length", res.Incomplete, res.IncompleteBy)
	}
	parts := make([]string, len(res.IncompleteBy))
	for i, n := range res.IncompleteBy {
		if n.Name != res.Incomplete[i] {
			t.Fatalf("incompleteBy[%d] names %q, incomplete[%d] names %q", i, n.Name, i, res.Incomplete[i])
		}
		parts[i] = n.Name + "=" + n.Code
	}
	return strings.Join(parts, ",")
}

// Every code of a failed request, from the kind of its error and from what is
// known where it failed. No database needed.
func TestNoAnswerCodeOfAFailure(t *testing.T) {
	for _, c := range []struct {
		name     string
		timedOut bool
		err      error
		want     string
	}{
		{"the source's own timeout", true, &indexer.Error{Kind: indexer.KindUnavailable, Msg: "x"}, NoAnswerTimedOut},
		{"never sent", false, &indexer.Error{Kind: indexer.KindNotSent, Msg: "x"}, NoAnswerTimedOut},
		{"credentials", false, &indexer.Error{Kind: indexer.KindCredentials, Msg: "x"}, NoAnswerSignInRefused},
		{"rate limited", false, &indexer.Error{Kind: indexer.KindRateLimited, Msg: "x"}, NoAnswerRateLimited},
		{"unavailable", false, &indexer.Error{Kind: indexer.KindUnavailable, Msg: "x"}, NoAnswerUnreachable},
		{"other", false, &indexer.Error{Kind: indexer.KindOther, Msg: "x"}, NoAnswerFailed},
		{"not an indexer error", false, errors.New("x"), NoAnswerFailed},
	} {
		if got := answerFailure(c.timedOut, c.err); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
	// What ask returns carries its code, through a wrap; the query limit is
	// known by its error even unwrapped; anything else is a failure.
	wrapped := fmt.Errorf("source: %w", &noAnswerError{code: NoAnswerRateLimited, err: errors.New("x")})
	if got := noAnswerCode(wrapped); got != NoAnswerRateLimited {
		t.Errorf("a coded error: %q", got)
	}
	if got := noAnswerCode(fmt.Errorf("a: %w", errQueryLimit)); got != NoAnswerQueryLimit {
		t.Errorf("the query limit: %q", got)
	}
	if got := noAnswerCode(errors.New("x")); got != NoAnswerFailed {
		t.Errorf("an uncoded error: %q", got)
	}
}

// A source that cannot be asked now says which of two reasons it is.
func TestSourceUnusableCodes(t *testing.T) {
	now := time.Now()
	later, limit, spent := now.Add(time.Hour), 3, 3
	if r, c := sourceUnusableCode(store.Indexer{BackoffUntil: &later}, now); r == "" || c != NoAnswerBackingOff {
		t.Errorf("backing off: %q %q", r, c)
	}
	if r, c := sourceUnusableCode(store.Indexer{QueryLimitDay: &limit, QueriesToday: spent}, now); r == "" || c != NoAnswerQueryLimit {
		t.Errorf("query limit: %q %q", r, c)
	}
	// Backing off is named before the query limit.
	if _, c := sourceUnusableCode(store.Indexer{BackoffUntil: &later, QueryLimitDay: &limit, QueriesToday: spent}, now); c != NoAnswerBackingOff {
		t.Errorf("both: %q", c)
	}
	if r, c := sourceUnusableCode(store.Indexer{}, now); r != "" || c != "" {
		t.Errorf("usable: %q %q", r, c)
	}
}

// The two lists are by name, in the same order, and never nil.
func TestNoAnswersAreSortedAndPaired(t *testing.T) {
	names, by := noAnswers([]NoAnswer{{"b", NoAnswerFailed}, {"a", NoAnswerTimedOut}, {"c", NoAnswerBackingOff}})
	if strings.Join(names, ",") != "a,b,c" || by[0].Code != NoAnswerTimedOut || by[1].Code != NoAnswerFailed || by[2].Code != NoAnswerBackingOff {
		t.Errorf("%v %v", names, by)
	}
	names, by = noAnswers(nil)
	if names == nil || by == nil || len(names) != 0 || len(by) != 0 {
		t.Errorf("nothing: %#v %#v", names, by)
	}
}

// A search says why each source did not answer: the sources' own failures the
// first time, backing off the next, a query limit, and the search's own time.
func TestSearchSaysWhyEachSourceDidNotAnswer(t *testing.T) {
	svc := e2eService(t, &fakeGateway{}, testBox(t))
	svc.timing = searchTiming{manualDeadline: 3 * time.Second, manualPerSource: 400 * time.Millisecond, typedPerSource: time.Second}
	ctx := context.Background()

	good := newFakeSource(t, "usenet", "K0", "Example.Movie.2020.1080p.BluRay.x265-G")
	slow := newFakeSource(t, "torrent", "k.1", "Example.Movie.2020.1080p.BluRay.x265-G")
	rejected := newFakeSource(t, "usenet", "K2", "Example.Movie.2020.1080p.BluRay.x265-G")
	limited := newFakeSource(t, "usenet", "K3", "Example.Movie.2020.1080p.BluRay.x265-G")
	down := newFakeSource(t, "usenet", "K4", "Example.Movie.2020.1080p.BluRay.x265-G")
	odd := newFakeSource(t, "usenet", "K5", "Example.Movie.2020.1080p.BluRay.x265-G")
	addSource(t, svc, "a-good", good, nil)
	addSource(t, svc, "b-slow", slow, nil)
	addSource(t, svc, "c-rejected", rejected, nil)
	addSource(t, svc, "d-limited", limited, nil)
	addSource(t, svc, "e-down", down, nil)
	addSource(t, svc, "f-odd", odd, nil)
	slow.slowBy(2 * time.Second)
	rejected.set("401")
	limited.set("429")
	down.set("503")
	odd.set("404")

	res, err := svc.Search(ctx, "Example Movie", nil)
	if err != nil {
		t.Fatal(err)
	}
	want := "b-slow=timedOut,c-rejected=signInRefused,d-limited=rateLimited,e-down=unreachable,f-odd=failed"
	if got := codesOf(t, res); got != want {
		t.Fatalf("first search: %s, want %s", got, want)
	}

	// The next search does not ask the ones that back off, and says so. The
	// rejected source is turned off and is not in scope any more.
	res, err = svc.Search(ctx, "Example Movie", nil)
	if err != nil {
		t.Fatal(err)
	}
	want = "b-slow=backingOff,d-limited=backingOff,e-down=backingOff,f-odd=failed"
	if got := codesOf(t, res); got != want {
		t.Fatalf("second search: %s, want %s", got, want)
	}
	out, _ := json.Marshal(res)
	if body := string(out); strings.Contains(body, "k.1") || strings.Contains(body, "backing off until") {
		t.Fatalf("a key or a sentence in the answer: %s", out)
	}
}

// The search's own time running out is the sources' time-out, not their fault.
func TestSearchOutOfTimeIsTimedOut(t *testing.T) {
	svc := e2eService(t, &fakeGateway{}, testBox(t))
	svc.timing = searchTiming{manualDeadline: 300 * time.Millisecond, manualPerSource: 5 * time.Second}
	ctx := context.Background()
	slow := newFakeSource(t, "torrent", "K1", "Example.Movie.2020.1080p.BluRay.x265-G")
	addSource(t, svc, "slow", slow, nil)
	slow.slowBy(2 * time.Second)
	res, _ := svc.Search(ctx, "Example Movie", nil)
	if got := codesOf(t, res); got != "slow=timedOut" {
		t.Fatalf("%s", got)
	}
}

// A source over its daily allowance: named at the fleet, and at the reservation.
func TestSearchSaysQueryLimit(t *testing.T) {
	svc := e2eService(t, &fakeGateway{}, testBox(t))
	ctx := context.Background()
	src := newFakeSource(t, "usenet", "K3", "Example.Movie.2020.1080p.BluRay.x265-G")
	added := addSource(t, svc, "limited", src, func(in *SourceInput) { in.QueryLimitDay = OptionalInt{Set: true, Value: intp(2)} })
	// Caps on save spent one query; the search spends the other.
	if res, err := svc.Search(ctx, "Example", nil); err != nil || len(res.IncompleteBy) != 0 {
		t.Fatalf("the last query of the day: %+v %v", res, err)
	}
	res, err := svc.Search(ctx, "Example", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := codesOf(t, res); got != "limited=queryLimit" {
		t.Fatalf("at the fleet: %s", got)
	}
	// At the reservation: asked with no query left.
	ix, err := svc.st.GetIndexer(ctx, added.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.ask(ctx, indexer.Source{ID: ix.ID, Name: ix.Name}, intp(0), time.Second, indexer.Query{Kind: "search", Term: "x"})
	if !errors.Is(err, errQueryLimit) || noAnswerCode(err) != NoAnswerQueryLimit {
		t.Fatalf("at the reservation: %v (%q)", err, noAnswerCode(err))
	}
}

// A key that cannot be opened.
func TestSearchSaysSettingsUnreadable(t *testing.T) {
	svc := e2eService(t, &fakeGateway{}, testBox(t))
	ctx := context.Background()
	src := newFakeSource(t, "usenet", "K")
	addSource(t, svc, "example", src, nil)
	svc.box = testBox(t) // another key: the stored one cannot be opened
	f, _ := svc.loadFleet(ctx, nil)
	if f.codes["example"] != NoAnswerSettingsUnreadable {
		t.Fatalf("code %q, want %q", f.codes["example"], NoAnswerSettingsUnreadable)
	}
	res, err := svc.Search(ctx, "Example", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := codesOf(t, res); got != "example=settingsUnreadable" {
		t.Fatalf("%s", got)
	}
}

// A definition that cannot run here, though it is enabled.
func TestSearchSaysCannotRun(t *testing.T) {
	svc := definitionService(t, &fakeGateway{})
	ctx := context.Background()
	srv := newFakeTracker().serve(t)
	y := strings.Replace(siteYAML(srv.URL), "  method: form\n", "  method: form\n  captcha:\n    type: image\n    selector: img\n    input: code\n", 1)
	cr, err := svc.CreateSource(ctx, SourceInput{Name: "captcha", Definition: y, Settings: siteSettings()}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	ix, err := svc.st.GetIndexer(ctx, cr.ID)
	if err != nil {
		t.Fatal(err)
	}
	ix.Enabled = true
	if _, err := svc.st.UpdateIndexer(ctx, ix, store.SecretWrite{}, 0, false, "test"); err != nil {
		t.Fatal(err)
	}
	f, _ := svc.loadFleet(ctx, nil)
	if f.codes["captcha"] != NoAnswerCannotRun || !strings.HasPrefix(f.reasons["captcha"], "cannot run here: ") {
		t.Fatalf("code %q reason %q", f.codes["captcha"], f.reasons["captcha"])
	}
	res, err := svc.Search(ctx, "Example Film", nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := codesOf(t, res); got != "captcha=cannotRun" {
		t.Fatalf("%s", got)
	}
}
