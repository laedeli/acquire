package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

// writtenDetail is what a target's reason was stored with: the sentence, and
// the cause where the caller gave one.
type writtenDetail struct {
	id, text string
	cause    *store.TargetCause
}

// detailRecorder is a targetDetailWriter that stores nothing and says what it was asked to.
type detailRecorder struct{ got []writtenDetail }

func (r *detailRecorder) SetTargetDetail(_ context.Context, id, detail string) error {
	r.got = append(r.got, writtenDetail{id: id, text: detail})
	return nil
}

func (r *detailRecorder) SetTargetCause(_ context.Context, id, detail string, why store.TargetCause) error {
	r.got = append(r.got, writtenDetail{id: id, text: detail, cause: &why})
	return nil
}

// An error that cannot be compared: its type holds a slice.
type uncomparableErr struct{ parts []string }

func (uncomparableErr) Error() string { return "an error that cannot be compared" }

// The carrier is a pointer: a package-level error made with it is matched by
// errors.Is as that very pointer through no, one and two wrappers, and never as
// another carrier; two carriers are not compared by what they hold, so a carrier
// around an error of a type that cannot be compared does not panic.
func TestACarrierIsMatchedAsTheSamePointer(t *testing.T) {
	one := func(e error) error { return fmt.Errorf("one: %w", e) }
	two := func(e error) error { return refused{one(e)} }
	other := because(errors.New("its approval is awaited"), store.TargetCause{Code: store.CauseAwaitsApproval})
	for i, w := range []error{errAwaitsApproval, one(errAwaitsApproval), two(errAwaitsApproval), unavailable{error: errAwaitsApproval}} {
		if !errors.Is(w, errAwaitsApproval) {
			t.Errorf("wrapper %d: errors.Is of the package-level error is false", i)
		}
		if errors.Is(w, errNotWantedNow) || errors.Is(w, other) {
			t.Errorf("wrapper %d: matches another carrier", i)
		}
	}
	a := because(uncomparableErr{}, store.TargetCause{Code: store.CauseGrabFailed})
	b := because(uncomparableErr{}, store.TargetCause{Code: store.CauseGrabFailed})
	if !errors.Is(a, a) || errors.Is(a, b) || errors.Is(a, errAwaitsApproval) {
		t.Error("carriers of an error that cannot be compared are matched by what they hold")
	}
}

// A grab not made is stored with the cause its reason gave, found from the
// reason's own error downward, and the sentence is what it was: a reason with no
// cause, a reason that other code added words around, or a sentence the clip
// cut, is stored as its sentence alone.
// Runs without a database.
func TestAGrabNotMadeIsStoredWithTheCauseOfItsReason(t *testing.T) {
	ctx := context.Background()
	cause := store.TargetCause{Code: store.CauseLinkRefused, Text: "no way"}
	reason := because(errors.New("release link refused: no way"), cause)
	long := because(errors.New(strings.Repeat("x", 400)), store.TargetCause{Code: store.CauseFetchFailed, Text: strings.Repeat("x", 400)})
	for _, c := range []struct {
		name  string
		err   error
		text  string
		cause *store.TargetCause
	}{
		{"a reason that is the release's", badRelease{reason},
			"not grabbed: release link refused: no way; that release is blocked for it",
			&store.TargetCause{Code: store.CauseLinkRefused, Text: "no way", Outcome: store.OutcomeReleaseBlocked}},
		{"a reason with no wrapper", reason,
			"not grabbed: release link refused: no way",
			&store.TargetCause{Code: store.CauseLinkRefused, Text: "no way"}},
		// words added around a reason: its cause is not the cause of the text, so none is stored
		{"a reason that other code wraps", refused{fmt.Errorf("around: %w", reason)},
			"not grabbed: around: release link refused: no way", nil},
		{"a reason that carries no cause", io.ErrUnexpectedEOF, "not grabbed: unexpected EOF", nil},
		{"a sentence the clip cut", badRelease{long}, clip("not grabbed: "+strings.Repeat("x", 400)+"; that release is blocked for it", 300), nil},
	} {
		rec := &detailRecorder{}
		s := &Service{detailTo: rec}
		s.targetGrabFailed(ctx, store.Target{ID: "t1"}, c.err)
		if len(rec.got) != 1 {
			t.Errorf("%s: %d writes", c.name, len(rec.got))
			continue
		}
		if w := rec.got[0]; w.id != "t1" || w.text != c.text || !reflect.DeepEqual(w.cause, c.cause) {
			t.Errorf("%s: stored %+v (cause %+v), want %q with %+v", c.name, w, w.cause, c.text, c.cause)
		}
	}
	// the cause given does not change by being stored: the error's own is untouched
	if got, _ := causeOfErr(reason); got.Outcome != "" {
		t.Errorf("the error's cause was changed: %+v", got)
	}
}

// The cause is the cause of the text the sentence holds: looked for from the reason's own
// error downward, and used only where its text is the reason's text.
func TestAReasonsCauseIsTheCauseOfItsText(t *testing.T) {
	reason := because(errors.New("release link refused: no way"), store.TargetCause{Code: store.CauseLinkRefused, Text: "no way"})
	later := &store.TargetCause{Code: store.CauseLinkRefused, Text: "no way", Outcome: store.OutcomeSearchedLater}
	for _, c := range []struct {
		name  string
		err   error
		text  string
		cause *store.TargetCause
	}{
		{"words added, no cause", unavailable{error: fmt.Errorf("around: %w", reason)},
			"not grabbed for now: around: release link refused: no way; searched again later", nil},
		{"words added outside the wrapper, which the sentence does not hold", fmt.Errorf("around: %w", unavailable{error: reason}),
			"not grabbed for now: release link refused: no way; searched again later", later},
		{"none added, the cause", unavailable{error: reason},
			"not grabbed for now: release link refused: no way; searched again later", later},
		{"a carrier outside the wrapper is not used", because(unavailable{error: errors.New("plain")}, store.TargetCause{Code: store.CauseGatewayBusy}),
			"not grabbed for now: plain; searched again later", nil},
		{"two carriers of one text, the inner one of the reason", because(unavailable{error: reason}, store.TargetCause{Code: store.CauseGatewayBusy}),
			"not grabbed for now: release link refused: no way; searched again later", later},
		{"a wrapper in a wrapper", badRelease{unavailable{error: reason}},
			"not grabbed for now: release link refused: no way; searched again later", later},
		{"a wrapper whose reason is the other", unavailable{error: badRelease{reason}},
			"not grabbed for now: release link refused: no way; searched again later", later},
	} {
		text, cause := notGrabbed(c.err)
		if text != c.text || !reflect.DeepEqual(cause, c.cause) {
			t.Errorf("%s: %q with %+v, want %q with %+v", c.name, text, cause, c.text, c.cause)
		}
	}
}

// A carrier says what its reason says: the text is the reason's.
func TestACauseCarrierKeepsTheTextOfItsReason(t *testing.T) {
	inner := errors.New("the reason")
	err := because(inner, store.TargetCause{Code: store.CauseGrabFailed})
	if err.Error() != "the reason" || !errors.Is(err, inner) {
		t.Errorf("%q, wraps its reason: %v", err, errors.Is(err, inner))
	}
	if _, ok := causeOfErr(inner); ok {
		t.Error("an error with no carrier has a cause")
	}
}
