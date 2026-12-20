package app

import (
	"context"
	"errors"

	"github.com/laedeli/acquire/internal/store"
)

// The cause of a grab not made travels with the error of its reason: the code
// that makes the reason gives the cause with it (because), and targetGrabFailed
// takes it off the error chain (notGrabbed) and stores it beside the sentence.
// A reason with no cause attached is stored as its sentence alone, and the
// reader's rules read the sentence.
//
// caused is the one carrier. Its text is the reason's text, so no sentence
// changes by it. A package that does not know the store (the gateway, the
// storage guard) keeps its own typed error; the code of this package makes the
// cause from its fields where it wraps or passes the error.
//
// The carrier is a pointer: errors.Is of a package-level error made with it is
// true for that very pointer and no other, so two carriers are never compared by
// what they hold (an error of a type that cannot be compared included).
type caused struct {
	error
	cause store.TargetCause
}

func (e *caused) Unwrap() error { return e.error }

// because is err with the cause of its reason.
func because(err error, cause store.TargetCause) error {
	return &caused{error: err, cause: cause}
}

// otherReason is err as a reason that has no code of its own: the cause is
// CauseGrabFailed, with the reason's text.
func otherReason(err error) error {
	return because(err, store.TargetCause{Code: store.CauseGrabFailed, Text: err.Error()})
}

// contextDone is a context that is done, cancelled or out of time, as the
// reason of a grab not made.
func contextDone(err error) error {
	return because(err, store.TargetCause{Code: store.CauseTimedOut})
}

// causeOfErr is the cause of an error as a reason: the first carrier along its
// chain, from the error downward, when the carrier's text is the error's own.
// Where other code added words around the carrier, the text is no longer the
// carrier's reason and the error has no cause.
func causeOfErr(err error) (store.TargetCause, bool) {
	var c *caused
	if errors.As(err, &c) && c.Error() == err.Error() {
		return c.cause, true
	}
	return store.TargetCause{}, false
}

// notGrabbed is the sentence of a grab that was not made, and the cause the
// reason gives with it (nil where the reason carries none, or where the 300
// bytes of the sentence cut it: the reader's rules read what is left). Around
// the reason the sentence says the source or gateway that cannot be had for
// now, the release that cannot be had, or neither, and the cause says the same
// as its outcome, from the same type of the error.
//
// The cause is the cause of the text the sentence holds: it is looked for from
// the reason's own error downward (the error inside the wrapper whose text the
// sentence uses, or the whole error where there is none), and counts only where
// its text is the reason's text.
func notGrabbed(err error) (string, *store.TargetCause) {
	var un unavailable
	var bad badRelease
	var whole, outcome string
	reason := err
	switch {
	case errors.As(err, &un):
		reason = un.error
		whole, outcome = "not grabbed for now: "+reason.Error()+"; searched again later", store.OutcomeSearchedLater
	case errors.As(err, &bad):
		reason = bad.error
		whole, outcome = "not grabbed: "+reason.Error()+"; that release is blocked for it", store.OutcomeReleaseBlocked
	default:
		whole = "not grabbed: " + err.Error()
	}
	text := clip(whole, 300)
	cause, ok := causeOfErr(reason)
	if !ok || text != whole {
		return text, nil
	}
	cause.Outcome = outcome
	return text, &cause
}

// notGrabbedDetail is the sentence of a grab that was not made.
func notGrabbedDetail(err error) string {
	text, _ := notGrabbed(err)
	return text
}

// targetDetailWriter is what a target's reason is stored with: the sentence
// alone, or the sentence with the cause its writer gives.
type targetDetailWriter interface {
	SetTargetDetail(ctx context.Context, id, detail string) error
	SetTargetCause(ctx context.Context, id, detail string, why store.TargetCause) error
}

// targetDetails is where a target's reason is stored.
func (s *Service) targetDetails() targetDetailWriter {
	if s.detailTo != nil {
		return s.detailTo
	}
	return s.st
}

// setNotGrabbed stores a grab not made: its sentence, with the cause the
// reason gave where it gave one.
func (s *Service) setNotGrabbed(ctx context.Context, id string, err error) {
	text, why := notGrabbed(err)
	s.setTargetText(ctx, id, text, why)
}

// setTargetText stores a sentence a step leaves on a target, with the cause its
// writer gives, or as its sentence alone where it gives none (nil).
func (s *Service) setTargetText(ctx context.Context, id, text string, why *store.TargetCause) {
	if why == nil {
		_ = s.targetDetails().SetTargetDetail(ctx, id, text)
		return
	}
	_ = s.targetDetails().SetTargetCause(ctx, id, text, *why)
}
