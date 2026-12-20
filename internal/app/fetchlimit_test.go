package app

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// A fetch that ended because the time limit it set itself ran out is told from one whose
// caller went away or ran out of time: only the first is the fetch's own.
func TestAFetchRanOutOfTimeOnItsOwnLimitAlone(t *testing.T) {
	expired := func(parent context.Context) context.Context {
		own, cancel := context.WithTimeout(parent, time.Nanosecond)
		t.Cleanup(cancel)
		<-own.Done()
		return own
	}
	background := context.Background()
	gone, goneCancel := context.WithCancel(background)
	goneCancel()
	late, lateCancel := context.WithTimeout(background, time.Nanosecond)
	t.Cleanup(lateCancel)
	<-late.Done()
	live, liveCancel := context.WithTimeout(background, time.Hour)
	t.Cleanup(liveCancel)

	for _, c := range []struct {
		name        string
		caller, own context.Context
		want        bool
	}{
		{"its own limit ran out, the caller is there", background, expired(background), true},
		{"nothing ran out", live, live, false},
		{"the caller went away", gone, gone, false},
		{"the caller's own time ran out", late, expired(late), false},
		{"the caller went away while the limit ran out", gone, expired(gone), false},
	} {
		if got := ranOutOfTime(c.caller, c.own); got != c.want {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// What a fetch that ran out of its own time says: the cause timedOut, with no text, around
// the words the fetch always says; any other failure, and a failure that carries a cause of
// its own, stays as it was.
func TestAFetchThatRanOutOfTimeGivesTimedOut(t *testing.T) {
	timedOut := store.TargetCause{Code: store.CauseTimedOut}
	backOff := time.Date(2026, 12, 20, 14, 30, 0, 0, time.UTC)
	for _, c := range []struct {
		name string
		err  error
		text string
		want store.TargetCause
	}{
		{"a fetch that ran out of time", fetchingErrWhen(true, errors.New("deadline")), "fetching the release: deadline", timedOut},
		{"a fetch that failed", fetchingErrWhen(false, errors.New("refused")), "fetching the release: refused",
			store.TargetCause{Code: store.CauseFetchFailed, Text: "refused"}},
		{"a fetch of a source that backs off", fetchingErrWhen(true, backingOffErr(backOff)), "fetching the release: the source is backing off until 14:30 UTC",
			store.TargetCause{Code: store.CauseSourceBackingOff, Until: "14:30 UTC", UntilAt: &backOff}},
		{"a read that ran out of time", readingErrWhen(true, errors.New("deadline")), "reading the release: deadline", timedOut},
		{"a read that failed", readingErrWhen(false, errors.New("unexpected EOF")), "reading the release: unexpected EOF",
			store.TargetCause{Code: store.CauseReleaseUnreadable, Text: "unexpected EOF"}},
	} {
		cause, ok := causeOfErr(c.err)
		if !ok || c.err.Error() != c.text || !reflect.DeepEqual(cause, c.want) {
			t.Errorf("%s: %q gives %s, want %q with %s", c.name, c.err, showCause(&cause), c.text, showCause(&c.want))
		}
	}
}
