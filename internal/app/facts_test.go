package app

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// A request in each of its states, a movie's and a series', approved by a
// rule whose name holds a middle dot, asked for by people whose names do.
func requestsInEveryState(now time.Time) map[string][]RequestView {
	asked := now.Add(-time.Hour)
	byRule := func(w store.Wanted) store.Wanted {
		w.Approval, w.DecidedBy, w.RuleName, w.RequestedAt = store.ApprovalApproved, store.RuleDecider+"r1", "new · this year", asked
		return w
	}
	movie := func(w store.Wanted, state string) RequestView {
		return RequestView{Wanted: w, Progress: &store.Progress{Kind: "movie", Movie: &store.Target{State: state}}}
	}
	series := func(w store.Wanted, p store.Progress) RequestView {
		p.Kind, p.EpisodesRead = "series", true
		return RequestView{Wanted: w, Progress: &p}
	}
	retry := now.Add(time.Hour)
	failedRetried := movie(byRule(store.Wanted{}), store.TargetFailed)
	failedRetried.Progress.Movie.RetryAt = &retry
	return map[string][]RequestView{
		StateAwaiting: {{Wanted: store.Wanted{Approval: store.ApprovalAwaiting, RequestedAt: asked}}},
		StateAsked:    {movie(byRule(store.Wanted{}), store.TargetWanted), series(byRule(store.Wanted{}), store.Progress{Episodes: 8, Held: 0})},
		StateComing: {movie(byRule(store.Wanted{}), store.TargetGrabbed),
			series(byRule(store.Wanted{}), store.Progress{Episodes: 8, Held: 3, OnTheWay: 2, Failed: 1})},
		StatePreparing: {movie(byRule(store.Wanted{}), store.TargetDownloaded)},
		StateHeld:      {{Wanted: byRule(store.Wanted{Status: "fulfilled"})}},
		StateFailed:    {movie(byRule(store.Wanted{}), store.TargetFailed), failedRetried},
		StateDeclined:  {{Wanted: store.Wanted{Approval: store.ApprovalDeclined, RequestedAt: asked}}},
	}
}

// No fact's value and no note holds a middle dot — the apps join a page's
// facts with one —, over every state, with and without a download under
// way, its reports coming or stopped, to an admin and to anyone else.
func TestNoFactAndNoNoteHoldsAMiddleDot(t *testing.T) {
	now := time.Now()
	downloads := map[string][]store.Download{
		"no download": nil,
		"a download under way": {{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000,
			SpeedBps: 12_000_000, EtaSec: eta(240), UpdatedAt: now}},
		"its reports stopped": {{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000,
			SpeedBps: 12_000_000, EtaSec: eta(240), UpdatedAt: now.Add(-10 * time.Minute)}},
		"queued": {{State: "queued", UpdatedAt: now}},
	}
	askers := []store.Asker{{Sub: "a", Name: "Ada · Example"}, {Sub: "b", Name: "Vic Example"}, {Sub: "c"}}
	states := requestsInEveryState(now)
	if len(states) != 7 {
		t.Fatalf("%d states", len(states))
	}
	for state, views := range states {
		for i, v := range views {
			if got := stateOf(v); got != state {
				t.Fatalf("%s %d reads %s", state, i, got)
			}
			for what, running := range downloads {
				for _, admin := range []bool{true, false} {
					var names []string
					var more *int
					if admin {
						names, more = askedByOf(askers, nil, "", factTextMax)
					}
					note := noteOf(names)
					if strings.Contains(note, "·") || strings.ContainsAny(note, "0123456789") || utf8.RuneCountInString(note) > cardNoteMax {
						t.Errorf("%s %d, %s: note %q", state, i, what, note)
					}
					for _, withProgress := range []bool{false, true} {
						f := requestFacts(v, running, now, names, more, withProgress, detailFactMax)
						b, _ := json.Marshal(f)
						if strings.Contains(string(b), "·") {
							t.Errorf("%s %d, %s, admin %v, progress %v: %s", state, i, what, admin, withProgress, b)
						}
						for _, text := range append([]string{f.Downloaded, f.Amount, f.Speed, f.TimeLeft, f.ApprovedBy, f.Reason}, f.AskedBy...) {
							if utf8.RuneCountInString(text) > detailFactMax {
								t.Errorf("%s %d, %s: %q over %d", state, i, what, text, detailFactMax)
							}
						}
						if !admin && (f.AskedBy != nil || f.More != nil) {
							t.Errorf("%s %d: anyone but an admin is told who asked: %s", state, i, b)
						}
					}
				}
			}
		}
	}
}

// Each fact's builder: the one value it gives, and where it gives none.
func TestEachFactsValue(t *testing.T) {
	now := time.Now()
	states := requestsInEveryState(now)
	running := []store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000,
		SpeedBps: 12_000_000, EtaSec: eta(240), UpdatedAt: now}}
	coming := requestFacts(states[StateComing][0], running, now, nil, nil, false, factTextMax)
	if coming.Downloaded != "62 %" || coming.Amount != "1.4 of 2.2 GB" || coming.Speed != "12 MB/s" || coming.TimeLeft != "4 min" ||
		coming.LastReport != "" || coming.ApprovedBy != "new - this year" {
		t.Errorf("on the way: %s", factsJSON(coming))
	}
	// A request waiting or declined downloads nothing: no numbers.
	for _, s := range []string{StateAwaiting, StateAsked, StateHeld, StateDeclined, StateFailed} {
		f := requestFacts(states[s][0], running, now, nil, nil, false, factTextMax)
		if f.Downloaded != "" || f.Amount != "" || f.Speed != "" || f.TimeLeft != "" || f.LastReport != "" {
			t.Errorf("%s has numbers of a download: %s", s, factsJSON(f))
		}
	}
	if f := requestFacts(states[StateHeld][0], nil, now, nil, nil, false, factTextMax); f.ApprovedBy != "" {
		t.Errorf("a title held says the rule that approved it: %s", factsJSON(f))
	}
	if f := requestFacts(states[StateAwaiting][0], nil, now, nil, nil, false, factTextMax); f.ApprovedBy != "" || f.AskedAt == "" {
		t.Errorf("awaiting: %s", factsJSON(f))
	}
	unnamed := states[StateAsked][0]
	unnamed.RuleName = ""
	if f := requestFacts(unnamed, nil, now, nil, nil, false, factTextMax); f.ApprovedBy != "a rule" {
		t.Errorf("a rule with no name: %q", f.ApprovedBy)
	}
	if f := requestFacts(states[StateFailed][1], nil, now, nil, nil, false, factTextMax); f.Reason != "retrying" {
		t.Errorf("failed, tried again: %q", f.Reason)
	}
	if f := requestFacts(states[StateFailed][0], nil, now, nil, nil, false, factTextMax); f.Reason != "not retried" {
		t.Errorf("failed: %q", f.Reason)
	}
	// Where acquire does not know whether it is retried, no value: the
	// fact is left out.
	if f := requestFacts(RequestView{Wanted: store.Wanted{Status: "failed", Approval: store.ApprovalApproved}}, nil, now, nil, nil, false,
		factTextMax); f.Reason != "" {
		t.Errorf("a request failed, retry not known: %q", f.Reason)
	}
	failedSeries := RequestView{Wanted: store.Wanted{Status: "failed", Approval: store.ApprovalApproved},
		Progress: &store.Progress{Kind: "series", Episodes: 4, Failed: 4}}
	if f := requestFacts(failedSeries, nil, now, nil, nil, false, factTextMax); f.Reason != "" {
		t.Errorf("a series failed: %q", f.Reason)
	}
	stale := now.Add(-10 * time.Minute)
	if f := requestFacts(states[StateComing][0], []store.Download{{State: "downloading", BytesDone: 1, BytesTotal: 2, SpeedBps: 5,
		UpdatedAt: stale}}, now, nil, nil, false, factTextMax); f.LastReport != rfc3339(stale) || f.Speed != "" {
		t.Errorf("reports stopped: %s", factsJSON(f))
	}
	for kind, d := range map[string]struct {
		runtime, seasons int
		want             string
	}{"movie": {104, 0, "104 min"}, "series": {0, 3, "3 seasons"}} {
		dd := tmdbDetailsOf(d.runtime, d.seasons)
		if got := lengthOf(kind, dd); got != d.want {
			t.Errorf("the length of a %s: %q, want %q", kind, got, d.want)
		}
	}
	if got := lengthOf("series", tmdbDetailsOf(0, 1)); got != "1 season" {
		t.Errorf("one season: %q", got)
	}
	if got := lengthOf("movie", tmdbDetailsOf(0, 0)); got != "" {
		t.Errorf("no runtime: %q", got)
	}
	if kindWord("movie") != "movie" || kindWord("series") != "series" {
		t.Errorf("the kinds: %q %q", kindWord("movie"), kindWord("series"))
	}
}

func tmdbDetailsOf(runtime, seasons int) tmdb.Details {
	return tmdb.Details{Runtime: runtime, SeasonCount: seasons}
}

// The "ready" notice's sentence: one short sentence, a series' its own.
func TestTheReadyNoticeSays(t *testing.T) {
	for kind, want := range map[string]string{"movie": "It is in the library now.", "series": "Its episodes are coming into the library now."} {
		if n := readyNotice(store.ReadyNotice{Sub: "a", Kind: kind}, "Lantern Field", "item-1"); n.Body != want {
			t.Errorf("a %s's notice: %q, want %q", kind, n.Body, want)
		}
	}
}

// The retry words are one fixed list: a failed request's reason and its
// progress's words say the same two things, and no value of the list is a
// sentence, holds a dot or a digit.
func TestTheRetryWordsAreOneFixedList(t *testing.T) {
	if !reflect.DeepEqual(retryWords, []string{"retrying", "not retried"}) {
		t.Fatalf("the list: %q", retryWords)
	}
	for _, w := range retryWords {
		if strings.ContainsAny(w, ".·0123456789") || strings.HasSuffix(w, "!") || strings.Count(w, " ") > 1 || w != strings.ToLower(w) {
			t.Errorf("%q is no term of a fixed list", w)
		}
	}
	now := time.Now()
	for i, v := range requestsInEveryState(now)[StateFailed] {
		reason := requestFacts(v, nil, now, nil, nil, false, factTextMax).Reason
		words := howFarOf(v, nil, now).why
		if reason != words || !slices.Contains(retryWords, reason) {
			t.Errorf("failed %d: reason %q, progress words %q", i, reason, words)
		}
		if p := howFarOf(v, nil, now).progress; p != nil && p.Words != reason {
			t.Errorf("failed %d: the progress says %q, the reason %q", i, p.Words, reason)
		}
	}
	// No retry known: no value in either place.
	unknown := RequestView{Wanted: store.Wanted{Status: "failed", Approval: store.ApprovalApproved}}
	if h := howFarOf(unknown, nil, now); h.why != "" || (h.progress != nil && h.progress.Words != "") {
		t.Errorf("no retry known: %q %+v", h.why, h.progress)
	}
}

// The edges of the numbers and lengths the facts give.
func TestTheEdgesOfTimeLeftLengthAndWhoAsked(t *testing.T) {
	for sec, want := range map[int32]string{
		1: "1 min", 29: "1 min", 89: "1 min", 90: "2 min", 149: "2 min", 150: "3 min", 3540: "59 min",
		3600: "1 h", 5399: "1 h", 5400: "2 h", 47 * 3600: "47 h", 48*3600 - 1: "48 h", 48 * 3600: "2 days",
		3*86400 + 43199: "3 days", 3*86400 + 43200: "4 days",
	} {
		if got := leftWords(sec); got != want {
			t.Errorf("time left of %d s: %q, want %q", sec, got, want)
		}
	}
	// Seasons TMDB does not know: no length, not "1 season".
	for kind, c := range map[string]struct {
		seasons, runtime int
		want             string
	}{"series": {0, 0, ""}, "movie": {0, 0, ""}} {
		if got := lengthOf(kind, tmdbDetailsOf(c.runtime, c.seasons)); got != c.want {
			t.Errorf("a %s with nothing known: %q", kind, got)
		}
	}
	if got := lengthOf("series", tmdbDetailsOf(0, 2)); got != "2 seasons" {
		t.Errorf("two seasons: %q", got)
	}
	// The name a request keeps is for a request nobody asked for: with
	// askers, whoever they are, it is not shown.
	shown, more := askedByOf([]store.Asker{{Sub: "a", Name: "Ada Example"}}, nil, "Uma Example", factTextMax)
	if !reflect.DeepEqual(shown, []string{"Ada Example"}) || more == nil || *more != 0 {
		t.Errorf("an asker and a kept name: %q, %v", shown, more)
	}
	shown, more = askedByOf([]store.Asker{{Sub: "a"}}, nil, "Uma Example", factTextMax)
	if shown != nil || more == nil || *more != 1 {
		t.Errorf("an asker with no name, and a kept name: %q, %v", shown, more)
	}
	// A download still queued has a time of its own to come: no time left
	// for the whole, though the other one is timed.
	now := time.Now()
	coming := requestsInEveryState(now)[StateComing][0]
	both := []store.Download{
		{State: "downloading", BytesDone: 1, BytesTotal: 2, SpeedBps: 5, EtaSec: eta(240), UpdatedAt: now},
		{State: "queued", BytesTotal: 2, UpdatedAt: now}}
	if f := requestFacts(coming, both, now, nil, nil, false, factTextMax); f.TimeLeft != "" || f.Speed == "" {
		t.Errorf("one downloading, one queued: %s", factsJSON(f))
	}
	if h := howFarOf(coming, both, now); h.progress == nil || h.progress.Left != nil {
		t.Errorf("one downloading, one queued, the progress: %s", progressJSON(h.progress))
	}
	if f := requestFacts(coming, both[:1], now, nil, nil, false, factTextMax); f.TimeLeft != "4 min" {
		t.Errorf("one downloading: %s", factsJSON(f))
	}
}
