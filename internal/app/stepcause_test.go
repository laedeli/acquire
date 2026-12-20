package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

// A step's sentence is made by one function that gives the cause with it, and the
// cause the writer gives is what the reader (store.ClassifyTarget) reads of the
// stored sentence, member by member. The exceptions are the cases where the
// reader's reading is the wrong one: a name or another system's text holds the
// sentence's own words or marks (the cut mark, the words of a rule, a line break).
// Each has both values and why, as causeExceptions has them for a grab not made.
// Runs without a database.

// stepCase is one sentence a step leaves, as the function the place calls gives it.
type stepCase struct {
	name     string
	sentence string
	given    *store.TargetCause
	// reader is what the reader's rules read of the sentence as it is stored (nil: none)
	reader *store.TargetCause
	// except are the members where the writer's cause is not the reader's, with both values
	except []causeException
	// notRead is the cause the writer gives where the reader reads none at all, and
	// notReadWhy says why the reader's reading is the wrong one
	notRead    *store.TargetCause
	notReadWhy string
	// cut is a sentence the clip cuts: no cause is given
	cut bool
}

// checkStep compares one case: the reader's reading of the stored sentence is the
// one the case names, and the cause the writer gives is the reader's with only the
// listed exceptions.
func checkStep(t *testing.T, c stepCase) {
	t.Helper()
	stored := clip(c.sentence, 300)
	read := store.ClassifyTarget(stored)
	if !reflect.DeepEqual(read, c.reader) {
		t.Errorf("%s: %q reads as %s, want %s", c.name, stored, showCause(read), showCause(c.reader))
	}
	if c.cut {
		if stored == c.sentence {
			t.Errorf("%s: the sentence is not cut by the clip", c.name)
		}
		if c.given != nil {
			t.Errorf("%s: the sentence is cut and the writer gives a cause (%s)", c.name, showCause(c.given))
		}
		return
	}
	if stored != c.sentence {
		t.Errorf("%s: the clip cuts the sentence (%d bytes)", c.name, len(c.sentence))
		return
	}
	if c.given == nil {
		t.Errorf("%s: the writer gives no cause", c.name)
		return
	}
	if c.notRead != nil {
		if read != nil || c.notReadWhy == "" {
			t.Errorf("%s: the case says the reader reads none (%q) and it reads %s", c.name, c.notReadWhy, showCause(read))
		}
		if !reflect.DeepEqual(c.given, c.notRead) {
			t.Errorf("%s: the writer gives %s, the exception says %s", c.name, showCause(c.given), showCause(c.notRead))
		}
		return
	}
	if read == nil {
		t.Errorf("%s: the reader reads no cause of %q", c.name, stored)
		return
	}
	want := *read
	for _, e := range c.except {
		e.apply(t, c.name, &want)
	}
	if !reflect.DeepEqual(c.given, &want) {
		t.Errorf("%s: the writer gives %s, the reader reads %s (but for %v)", c.name, showCause(c.given), showCause(read), c.except)
	}
}

// showCause is a cause with its counts followed, for a message.
func showCause(c *store.TargetCause) string {
	if c == nil {
		return "no cause"
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err.Error()
	}
	return fmt.Sprintf("%s %s", c.Code, b)
}

func inFlightCause(downloads, limit int) *store.TargetCause {
	return &store.TargetCause{Code: store.CauseWaitingForSlot, Downloads: &downloads, DownloadLimit: &limit}
}

func uncountedCause(text string) *store.TargetCause {
	return &store.TargetCause{Code: store.CauseSlotsUnknown, Text: text}
}

// A grab waiting in the queue gives the cause its sentence says: the words and the
// cause of the slots (slotsHeld), or the cause of the refusal's own text.
func TestAQueuedGrabGivesTheCauseOfItsSentence(t *testing.T) {
	queued := func(name, why string, cause store.TargetCause, reader *store.TargetCause, except ...causeException) stepCase {
		sentence, given := queuedForSlot(why, cause)
		return stepCase{name: name, sentence: sentence, given: given, reader: reader, except: except}
	}
	refused := func(name string, err error, reader *store.TargetCause, except ...causeException) stepCase {
		sentence, given, ok := queuedByRefusal(err)
		if !ok {
			t.Fatalf("%s: no refusal along the error", name)
		}
		return stepCase{name: name, sentence: sentence, given: given, reader: reader, except: except}
	}

	cases := []stepCase{
		queued("the slots: downloads in flight", "2 download(s) already in flight (cap 3)",
			store.TargetCause{Code: store.CauseWaitingForSlot, Downloads: causeInt(2), DownloadLimit: causeInt(3)}, inFlightCause(2, 3)),
		refused("the refusal: downloads in flight", slotsRefusal(slotsInFlight(2, 3)), inFlightCause(2, 3)),
		refused("the reservation's refusal", reservationFull(&store.AtCapacityError{InFlight: 3, Max: 3}), inFlightCause(3, 3)),
		refused("a refusal inside a wrapper", unavailable{error: slotsRefusal(slotsInFlight(4, 4))}, inFlightCause(4, 4)),
		refused("a refusal with words around it", fmt.Errorf("around: %w", slotsRefusal(slotsInFlight(4, 4))), inFlightCause(4, 4)),
	}

	// the count that cannot be read, in the forms of the text it holds
	for _, c := range []struct {
		name, text string
		// the exceptions of the form with no words after the text
		refusal []causeException
	}{
		{"a text", "connection refused", nil},
		{"a text with a line break", "a\nb", nil},
		{"a text with a closing bracket", "x) y", nil},
		{"a text that holds the cut mark inside", "x… y", nil},
		{"a text that holds the words of the sentence's end inside", "x; tried again when a slot is free; y", nil},
		{"a text that ends in the cut mark", "x…", []causeException{{member: "Text", reader: "x", writer: "x…",
			why: "the sentence of a refusal ends in the text: the reader takes a final cut mark off, as it does of a sentence the clip cut; the writer's text is whole"}}},
		{"a text that ends in the words of the sentence's end", "x; tried again when a slot is free", []causeException{{member: "Text", reader: "x", writer: "x; tried again when a slot is free",
			why: "the sentence of a refusal ends in the text: the reader takes the words that end the other form for its own; the writer's text is whole"}}},
	} {
		why, cause := slotsUncounted(errors.New(c.text))
		readByRefusal := c.text
		if len(c.refusal) > 0 {
			readByRefusal = c.refusal[0].reader
		}
		cases = append(cases,
			queued("the slots: "+c.name, why, cause, uncountedCause(c.text)),
			refused("the refusal: "+c.name, slotsRefusal(why, cause), uncountedCause(readByRefusal), c.refusal...))
	}

	// a refusal no code made carries no cause: its sentence is stored as it is, and read
	plain := atCapacity{msg: "refusing grab: 2 download(s) already in flight (cap 3)"}
	if sentence, given, ok := queuedByRefusal(plain); !ok || given != nil || sentence != "queued: "+plain.Error() {
		t.Errorf("a refusal with no carrier: %q %s %v", sentence, showCause(given), ok)
	}
	// no refusal: no sentence
	if _, _, ok := queuedByRefusal(errors.New("something else")); ok {
		t.Error("an error that is no refusal gave a queued sentence")
	}

	// a sentence the clip cuts gives no cause
	long := strings.Repeat("x", 400)
	why, cause := slotsUncounted(errors.New(long))
	for _, c := range []stepCase{
		queued("the slots: a sentence the clip cuts", why, cause, nil),
		refused("the refusal: a sentence the clip cuts", slotsRefusal(why, cause), nil),
	} {
		c.cut = true
		// what is left of the text, as the reader takes it
		left := strings.TrimSuffix(clip(c.sentence, 300), "…")
		left = strings.TrimPrefix(left, "queued: ")
		left = strings.TrimPrefix(left, "refusing grab: ")
		left = strings.TrimPrefix(left, "cannot count active downloads: ")
		c.reader = uncountedCause(left)
		cases = append(cases, c)
	}

	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c.name] {
			t.Errorf("%s: a case twice", c.name)
		}
		seen[c.name] = true
		checkStep(t, c)
	}
}
