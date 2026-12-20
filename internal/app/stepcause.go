package app

import (
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/laedeli/acquire/internal/store"
)

// The sentences a grab's steps leave on a target (waiting in the queue, a search
// that failed or found nothing to take, a release handed over) come with the
// cause the code that makes them knows: each function below gives the sentence
// as it is written and the cause with it, as notGrabbed does for a grab that was
// not made. The place that stores the sentence stores that cause beside it.
//
// The sentence is given as written; a place clips it to 300 bytes. Where the
// clip cuts it, no cause is given: its end is gone, and the reader's rules read
// what is left.

// storedSentenceBytes is how long a sentence a step leaves on a target may be.
const storedSentenceBytes = 300

// withCause is the cause of a sentence as it is stored: nil where the clip cuts it.
func withCause(sentence string, cause store.TargetCause) *store.TargetCause {
	if clip(sentence, storedSentenceBytes) != sentence {
		return nil
	}
	return &cause
}

// causeOfText is the cause an error along err's chain carries for text: the
// first carrier, from err downward, whose text is text.
func causeOfText(err error, text string) (store.TargetCause, bool) {
	for e := err; e != nil; e = errors.Unwrap(e) {
		if c, ok := e.(*caused); ok && c.Error() == text {
			return c.cause, true
		}
	}
	return store.TargetCause{}, false
}

// queuedForSlot is the sentence of a queued grab that waits because no download
// slot is free, and its cause: the words and the cause of slotsInFlight or
// slotsUncounted, as slotsHeld gives them.
func queuedForSlot(why string, cause store.TargetCause) (string, *store.TargetCause) {
	sentence := "queued: " + why + "; tried again when a slot is free"
	return sentence, withCause(sentence, cause)
}

// queuedByRefusal is the sentence of a queued grab whose attempt was refused for
// the slots (an atCapacity along err), and the cause the refusal carries for its
// text. ok is false where no such refusal is along err.
func queuedByRefusal(err error) (sentence string, cause *store.TargetCause, ok bool) {
	var refusal atCapacity
	if !errors.As(err, &refusal) {
		return "", nil, false
	}
	sentence = "queued: " + refusal.Error()
	if c, found := causeOfText(err, refusal.Error()); found {
		cause = withCause(sentence, c)
	}
	return sentence, cause, true
}

// searchFailedSentence is the sentence of a search that could not be done, and its
// cause: the text of the error that stopped it, which is another system's own.
func searchFailedSentence(err error) (string, *store.TargetCause) {
	sentence := "search failed: " + err.Error()
	return sentence, withCause(sentence, store.TargetCause{Code: store.CauseSearchFailed, Text: err.Error()})
}

// noReleasesErr is a search that found no release an automatic grab may take for a
// target: the error of errNoReleases with the cause of its sentence, and how many
// releases the search found (0 where it found none), which the sentence does not say.
func noReleasesErr(title, target string, found int) error {
	return because(fmt.Errorf("%w for %s %s", errNoReleases, title, target),
		store.TargetCause{Code: store.CauseNothingUsable, ReleasesFound: &found})
}

// onlyPreAiredErr is a search that found releases, found of them, and every one an
// automatic grab takes published before the target aired (preAired of them), with
// the cause of its sentence: the counts.
func onlyPreAiredErr(found, preAired int, what string) error {
	return because(onlyPreAired{found: found, preAired: preAired, what: what},
		store.TargetCause{Code: store.CauseReleasesTooEarly, ReleasesFound: &found, TooEarly: &preAired})
}

// grabbedSentence is the sentence of a release handed to a download client, and its
// cause: the client, and the search source where the release has one named. The
// reader splits the sentence at its own words, so a name that holds them is read
// wrongly; the cause is the names whole. The reader takes the client as one word:
// for a client's name with a space or a line break in it no cause is given.
func grabbedSentence(protocol, what, source, client string) (string, *store.TargetCause) {
	sentence := "grabbed " + protoLabel(protocol) + " " + what + " from " + source + " via " + client
	if source == "" {
		sentence = "grabbed " + what + " via " + client
	}
	if strings.ContainsFunc(client, unicode.IsSpace) {
		return sentence, nil
	}
	return sentence, withCause(sentence, store.TargetCause{Code: store.CauseGrabbed, Client: client, Source: source})
}

// answerLostSentence is the sentence of an add whose answer was lost, and its
// cause: the text of the error, which is the gateway's own.
func answerLostSentence(lost error) (string, *store.TargetCause) {
	sentence := answerLostDetail + " (" + lost.Error() + ")"
	return sentence, withCause(sentence, store.TargetCause{Code: store.CauseAnswerLost, Text: lost.Error()})
}

// searchedSentence is the sentence of a search that found nothing to take (an
// error that is errNoReleases), and the cause its error carries for its text: none
// where the error carries none, as the plain errNoReleases does, or where other
// code added words around it.
func searchedSentence(err error) (string, *store.TargetCause) {
	sentence := "searched: " + err.Error()
	cause, ok := causeOfErr(err)
	if !ok {
		return sentence, nil
	}
	return sentence, withCause(sentence, cause)
}
