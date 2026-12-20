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

// A grab not made is stored with the cause its reason gave, found along the
// error's chain whatever wraps it, and the sentence is what it was: a reason
// with no cause, or a sentence the clip cut, is stored as its sentence alone.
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
		{"a reason that other code wraps", refused{fmt.Errorf("around: %w", reason)},
			"not grabbed: around: release link refused: no way",
			&store.TargetCause{Code: store.CauseLinkRefused, Text: "no way"}},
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
