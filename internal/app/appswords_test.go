package app

import (
	"encoding/json"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/laedeli/acquire/internal/store"
)

// isTerm: a term of a fixed list is a word or two, lower case, with no digit,
// no middle dot, no end mark and no placeholder.
func isTerm(w string, words, most int) bool {
	return w != "" && w == strings.ToLower(w) && len(strings.Fields(w)) <= words && utf8.RuneCountInString(w) <= most &&
		!strings.ContainsFunc(w, func(r rune) bool { return unicode.IsDigit(r) }) &&
		!strings.ContainsAny(w, "·.!?:;,{}")
}

// namesASource: a text that names a data source or a tool of acquire.
func namesASource(w string) bool {
	w = strings.ToLower(w)
	for _, n := range []string{"tmdb", "tvmaze", "tvdb", "imdb"} {
		if strings.Contains(w, n) {
			return true
		}
	}
	return false
}

// The words of laedeli/acquire#57 are lists in one place, and no value is a
// sentence, holds a middle dot or a digit.
func TestTheAppsWordsAreFixedLists(t *testing.T) {
	if want := []string{"stalled", "queued", "no report", "some failed", "retrying", "not retried"}; !slices.Equal(ProgressWords, want) {
		t.Fatalf("the progress words: %q, want %q", ProgressWords, want)
	}
	for _, w := range ProgressWords {
		if !isTerm(w, 2, 12) {
			t.Errorf("the progress word %q is no term of a fixed list", w)
		}
	}
	if want := []string{"Requested", "Withdrawn"}; !slices.Equal(ActionWords, want) {
		t.Fatalf("the toasts: %q, want %q", ActionWords, want)
	}
	for _, w := range ActionWords {
		if !isTerm(strings.ToLower(w), 3, 20) {
			t.Errorf("%q is a sentence, or holds a digit or a middle dot", w)
		}
		if strings.ContainsAny(strings.ToLower(w), "{}") || strings.Contains(strings.ToLower(w), "tmdb") {
			t.Errorf("%q names a title or a source", w)
		}
	}
	if want := []string{"data source did not answer", "data source is off", "data source does not know the title",
		"data source gives the title no name", "not a title"}; !slices.Equal(ErrorWords, want) {
		t.Fatalf("the error words: %q, want %q", ErrorWords, want)
	}
	for _, w := range ErrorWords {
		if !isTerm(w, 7, 40) || namesASource(w) {
			t.Errorf("the error word %q is no term of a fixed list, or names a source", w)
		}
	}
	if want := []string{"request"}; !slices.Equal(QuestionWords, want) {
		t.Fatalf("the question's attributes: %q, want %q", QuestionWords, want)
	}
	for _, w := range QuestionWords {
		if !isTerm(w, 2, 20) || namesASource(w) {
			t.Errorf("the question's attribute %q is no term of a fixed list", w)
		}
	}
	// The question is that attribute, then the title as a place of its own.
	if WithdrawQuestion != QuestionRequest+": {title}" || strings.Count(WithdrawQuestion, "{") != 1 ||
		strings.ContainsAny(WithdrawQuestion, "·.!?;,") || namesASource(WithdrawQuestion) {
		t.Errorf("the withdraw question %q is not an attribute and the title", WithdrawQuestion)
	}
	// The troubles of a subtitles item: terms, no sentence, no pronoun, no
	// article at the start, no apostrophe, no data source.
	if len(TroubleWords) != 12 {
		t.Fatalf("the troubles: %d", len(TroubleWords))
	}
	for _, w := range TroubleWords {
		if !isTerm(w, 3, 30) || namesASource(w) || strings.Contains(w, "opensubtitles") || strings.ContainsAny(w, "'’") ||
			strings.HasPrefix(w, "the ") || strings.HasPrefix(w, "it ") || strings.HasPrefix(w, "a ") || strings.HasPrefix(w, "an ") ||
			slices.Contains(strings.Fields(w), "it") || !troubles[w] {
			t.Errorf("the trouble %q is no term of a fixed list", w)
		}
	}
	// A count and a time are fields of their own, not part of a word.
	b, _ := json.Marshal(AppsProgress{Step: ProgressWaiting, Failed: refTo(2), LastReport: "2026-01-01T00:00:00Z", Words: WordSomeFailed})
	if !strings.Contains(string(b), `"failed":2`) || !strings.Contains(string(b), `"lastReport":"2026-01-01T00:00:00Z"`) {
		t.Errorf("the progress: %s", b)
	}
}

// Each state of a request on its way or failed says one term of the list,
// with its count or its time in a field of its own.
func TestEveryStateOfAProgressSaysATermOfTheList(t *testing.T) {
	now := time.Now()
	stale := now.Add(-10 * time.Minute)
	someFailed := func(failed int) RequestView {
		return RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:33050"},
			Progress: &store.Progress{Kind: "series", EpisodesRead: true, Episodes: 8, Held: 3, OnTheWay: 2, Failed: failed}}
	}
	retry := now.Add(time.Hour)
	retried := movieOnItsWay(store.TargetFailed)
	retried.Progress.Movie.RetryAt = &retry
	for _, c := range []struct {
		name       string
		v          RequestView
		running    []store.Download
		step       string
		words      string
		failed     *int
		lastReport string
	}{
		{"coming, with a speed", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1, BytesTotal: 2, SpeedBps: 1_000_000}}, ProgressComing, "", nil, ""},
		{"waiting, in a client's queue", movieOnItsWay(store.TargetGrabbed), []store.Download{{State: "queued"}},
			ProgressWaiting, WordQueued, nil, ""},
		{"waiting, no speed", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1, BytesTotal: 2}}, ProgressWaiting, WordStalled, nil, ""},
		{"waiting, no report", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1, BytesTotal: 2, SpeedBps: 1_000_000, UpdatedAt: stale}},
			ProgressWaiting, WordNoReport, nil, rfc3339(stale)},
		{"failed, tried again", retried, nil, ProgressFailed, retryingWord, nil, ""},
		{"failed, not retried", movieOnItsWay(store.TargetFailed), nil, ProgressFailed, notRetriedWord, nil, ""},
		{"coming, two episodes failed", someFailed(2),
			[]store.Download{{State: "downloading", BytesDone: 1, BytesTotal: 2, SpeedBps: 1_000_000}},
			ProgressComing, WordSomeFailed, refTo(2), ""},
		{"coming, no episode failed: a count of 0", someFailed(0),
			[]store.Download{{State: "downloading", BytesDone: 1, BytesTotal: 2, SpeedBps: 1_000_000}},
			ProgressComing, "", refTo(0), ""},
		{"waiting in the queue, one episode failed", someFailed(1), []store.Download{{State: "queued"}},
			ProgressWaiting, WordQueued, refTo(1), ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			p := howFarOf(c.v, c.running, now).progress
			if p == nil {
				t.Fatal("no progress")
			}
			if p.Step != c.step || p.Words != c.words || p.LastReport != c.lastReport {
				t.Errorf("step %q, words %q, last report %q; want %q, %q, %q", p.Step, p.Words, p.LastReport, c.step, c.words, c.lastReport)
			}
			if (p.Failed == nil) != (c.failed == nil) || p.Failed != nil && *p.Failed != *c.failed {
				t.Errorf("failed %v, want %v", p.Failed, c.failed)
			}
			if p.Words != "" && !slices.Contains(ProgressWords, p.Words) {
				t.Errorf("the words %q are not in the list", p.Words)
			}
			if p.Step != ProgressWaiting && p.LastReport != "" {
				t.Errorf("a last report of a progress that is not waiting: %q", p.LastReport)
			}
		})
	}
}
