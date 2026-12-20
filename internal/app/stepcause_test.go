package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strconv"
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

// A search that failed, or found nothing to take, gives the cause its sentence says:
// the other system's text, or the counts its error carries.
func TestASearchGivesTheCauseOfItsSentence(t *testing.T) {
	failed := func(name, text string) stepCase {
		sentence, given := searchFailedSentence(errors.New(text))
		return stepCase{name: name, sentence: sentence, given: given,
			reader: &store.TargetCause{Code: store.CauseSearchFailed, Text: text}}
	}
	searched := func(name string, err error, reader *store.TargetCause, except ...causeException) stepCase {
		sentence, given := searchedSentence(err)
		return stepCase{name: name, sentence: sentence, given: given, reader: reader, except: except}
	}
	// the sentence of a search that took nothing says the same whether it found nothing or found releases
	// and took none: only its writer has how many it found
	found := func(n int) causeException {
		return causeException{member: "ReleasesFound", reader: "nil", writer: strconv.Itoa(n),
			why: "the sentence of a search that took nothing does not say how many releases it found; the writer gives the count"}
	}
	nothing := &store.TargetCause{Code: store.CauseNothingUsable}
	tooEarly := func(found, early int) *store.TargetCause {
		return &store.TargetCause{Code: store.CauseReleasesTooEarly, ReleasesFound: &found, TooEarly: &early}
	}
	const ownWords = ", 9 of them published before it aired — most likely fakes, not taken on their own; pick one under pick a release if you are sure"

	cases := []stepCase{
		failed("search failed: a text", "no source answered"),
		failed("search failed: a text with a line break", "a\nb"),
		failed("search failed: a text with a closing bracket", "x) y"),
		failed("search failed: a text that ends in the cut mark", "x…"),
		failed("search failed: a text with the words of another sentence", "searched: no releases found for A"),
		failed("search failed: an empty text", ""),
		searched("nothing found", noReleasesErr("Example Show", "S01E02", 0), nothing, found(0)),
		searched("nothing found: releases found and none taken", noReleasesErr("Example Show", "S01E02", 4), nothing, found(4)),
		searched("nothing found: a movie", noReleasesErr("Example Film", "movie", 0), nothing, found(0)),
		searched("nothing found: a title with a line break", noReleasesErr("A\nB", "S01E02", 1), nothing, found(1)),
		searched("nothing found: a title with a closing bracket", noReleasesErr("A (B) C)", "S01E02", 1), nothing, found(1)),
		searched("nothing found: a title that ends in the cut mark", noReleasesErr("A…", "S01E02", 1), nothing, found(1)),
		searched("nothing found: a title with the words of the other sentence", noReleasesErr(ownWords, "S01E02", 1), nothing, found(1)),
		searched("found, all published before it aired", onlyPreAiredErr(5, 2, "Example Show S01E02"), tooEarly(5, 2)),
		searched("found, all published before it aired: every one", onlyPreAiredErr(3, 3, "Example Film movie"), tooEarly(3, 3)),
		searched("found, all published before it aired: a title with a line break", onlyPreAiredErr(5, 2, "A\nB S01E02"), tooEarly(5, 2)),
		searched("found, all published before it aired: a title with the sentence's own words", onlyPreAiredErr(5, 2, ownWords), tooEarly(5, 2)),
		searched("found, all published before it aired: a title that ends in the cut mark", onlyPreAiredErr(5, 2, "A… S01E02"), tooEarly(5, 2)),
	}

	// the error of no release that no code made carries no cause: stored as its sentence, and read
	// (the sentence has no " for ", so the reader reads none either)
	if sentence, given := searchedSentence(errNoReleases); given != nil || sentence != "searched: no releases found" || store.ClassifyTarget(sentence) != nil {
		t.Errorf("errNoReleases as it is: %q %s", sentence, showCause(given))
	}
	// words added around the error: its cause is not the cause of the text
	if sentence, given := searchedSentence(fmt.Errorf("around: %w", noReleasesErr("A", "S01E02", 0))); given != nil {
		t.Errorf("a no-release error with words around it: %q %s", sentence, showCause(given))
	}

	// a sentence the clip cuts gives no cause
	long := strings.Repeat("x", 400)
	for _, c := range []stepCase{
		func() stepCase {
			s, g := searchFailedSentence(errors.New(long))
			return stepCase{name: "search failed: a sentence the clip cuts", sentence: s, given: g}
		}(),
		func() stepCase {
			s, g := searchedSentence(noReleasesErr(long, "S01E02", 0))
			return stepCase{name: "nothing found: a sentence the clip cuts", sentence: s, given: g}
		}(),
		func() stepCase {
			s, g := searchedSentence(onlyPreAiredErr(5, 2, long))
			return stepCase{name: "found, all published before it aired: a sentence the clip cuts", sentence: s, given: g}
		}(),
	} {
		c.cut = true
		switch {
		case strings.HasPrefix(c.sentence, "search failed: "):
			c.reader = &store.TargetCause{Code: store.CauseSearchFailed, Text: strings.TrimPrefix(clip(c.sentence, 300), "search failed: ")}
		case strings.HasPrefix(c.sentence, "searched: no releases"):
			c.reader = nothing
		}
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

// The search's sentence is stored with its cause by targetGrabFailed: the cause its error
// carries, none for an error that carries none or that has words around it.
func TestASearchThatFoundNothingIsStoredWithItsCause(t *testing.T) {
	ctx := context.Background()
	found, early := 5, 2
	for _, c := range []struct {
		name  string
		err   error
		text  string
		cause *store.TargetCause
	}{
		{"a search that failed", searchFailed{errors.New("no source answered")}, "search failed: no source answered",
			&store.TargetCause{Code: store.CauseSearchFailed, Text: "no source answered"}},
		{"nothing found", noReleasesErr("Example Show", "S01E02", 0), "searched: no releases found for Example Show S01E02",
			&store.TargetCause{Code: store.CauseNothingUsable, ReleasesFound: causeInt(0)}},
		{"releases found and none taken", noReleasesErr("Example Show", "S01E02", 4), "searched: no releases found for Example Show S01E02",
			&store.TargetCause{Code: store.CauseNothingUsable, ReleasesFound: causeInt(4)}},
		{"found, all published before it aired", onlyPreAiredErr(found, early, "Example Show S01E02"),
			"searched: 5 release(s) found for Example Show S01E02, 2 of them published before it aired — most likely fakes, not taken on their own; pick one under pick a release if you are sure",
			&store.TargetCause{Code: store.CauseReleasesTooEarly, ReleasesFound: &found, TooEarly: &early}},
		{"an error of no release that carries no cause", errNoReleases, "searched: no releases found", nil},
		{"an error of no release with words around it", fmt.Errorf("around: %w", noReleasesErr("A", "S01E02", 0)),
			"searched: around: no releases found for A S01E02", nil},
		{"a sentence the clip cuts", noReleasesErr(strings.Repeat("x", 400), "S01E02", 0),
			clip("searched: no releases found for "+strings.Repeat("x", 400)+" S01E02", 300), nil},
	} {
		rec := &detailRecorder{}
		s := &Service{detailTo: rec}
		s.targetGrabFailed(ctx, store.Target{ID: "t1"}, c.err)
		if len(rec.got) != 1 {
			t.Errorf("%s: %d writes", c.name, len(rec.got))
			continue
		}
		if w := rec.got[0]; w.id != "t1" || w.text != c.text || !reflect.DeepEqual(w.cause, c.cause) {
			t.Errorf("%s: stored %q with %s, want %q with %s", c.name, w.text, showCause(w.cause), c.text, showCause(c.cause))
		}
	}
	// an error of no release stays one, whatever carries it
	for _, err := range []error{noReleasesErr("A", "movie", 0), onlyPreAiredErr(1, 1, "A movie")} {
		if !errors.Is(err, errNoReleases) {
			t.Errorf("%q is no error of no release", err)
		}
	}
}

// A release handed to a client gives the cause its sentence says: the client and the
// source, whole where a name holds the words the reader splits the sentence at.
func TestAReleaseHandedOverGivesTheCauseOfItsSentence(t *testing.T) {
	grabbed := func(name, protocol, what, source, client string, reader *store.TargetCause, except ...causeException) stepCase {
		sentence, given := grabbedSentence(protocol, what, source, client)
		return stepCase{name: name, sentence: sentence, given: given, reader: reader, except: except}
	}
	readAs := func(client, source string) *store.TargetCause {
		return &store.TargetCause{Code: store.CauseGrabbed, Client: client, Source: source}
	}
	// notRead is a case whose sentence the reader reads as no cause: the writer's cause is the one named
	notRead := func(c stepCase, writer store.TargetCause, why string) stepCase {
		c.notRead, c.notReadWhy = &writer, why
		return c
	}
	const lineBreak = "the reader's rule reads one line: a name with a line break does not match it, so it reads no cause"

	cases := []stepCase{
		grabbed("an NZB from a source", "usenet", "S01E02", "Example Source", "nzbget", readAs("nzbget", "Example Source")),
		grabbed("a torrent from a source", "torrent", "Example Film", "Example Source", "qbit", readAs("qbit", "Example Source")),
		grabbed("a link from a source", "", "Example Film", "Example Source", "nzbget", readAs("nzbget", "Example Source")),
		grabbed("a release with no source named", "usenet", "S01E02", "", "nzbget", readAs("nzbget", "")),
		grabbed("a title that holds ' from ', with a source", "usenet", "Made from Scratch", "Example Source", "nzbget", readAs("nzbget", "Example Source")),
		grabbed("a title that holds ' from ', with no source", "usenet", "Made from Scratch", "", "nzbget", readAs("nzbget", "")),
		grabbed("a title that holds ' via ', with a source", "usenet", "Hand via Foot", "Example Source", "nzbget", readAs("nzbget", "Example Source")),
		grabbed("a title that holds ' via ', with no source", "usenet", "Hand via Foot", "", "nzbget", readAs("nzbget", "")),
		grabbed("a source's name that holds ' via '", "usenet", "S01E02", "A via B", "nzbget", readAs("nzbget", "A via B")),
		grabbed("a title that starts like a protocol, with no source", "usenet", "NZB Show", "", "nzbget", readAs("nzbget", "")),
		grabbed("a source's name that holds a closing bracket", "usenet", "S01E02", "A (B) C)", "nzbget", readAs("nzbget", "A (B) C)")),
		grabbed("a source's name that ends in the cut mark", "usenet", "S01E02", "A…", "nzbget", readAs("nzbget", "A…")),

		// the exceptions: a name holds the words the reader splits the sentence at
		grabbed("a source's name that holds ' from '", "usenet", "S01E02", "A from B", "nzbget", readAs("nzbget", "B"),
			causeException{member: "Source", reader: "B", writer: "A from B",
				why: "the reader takes the source's name after the last ' from ' of the sentence; the writer gives the name whole"}),
		grabbed("a title that starts like a protocol and holds ' from ', with no source", "usenet", "link a from b", "", "nzbget", readAs("nzbget", "b"),
			causeException{member: "Source", reader: "b", writer: "",
				why: "the sentence of a release with no source named has no protocol word, so the reader takes the title's own 'link' for it and its ' from ' for a source; the writer names none"}),
		grabbed("a client's name that ends in the cut mark", "usenet", "S01E02", "Example Source", "nzb…", readAs("nzb", "Example Source"),
			causeException{member: "Client", reader: "nzb", writer: "nzb…",
				why: "the reader takes a final cut mark off the sentence; the writer's client is whole"}),
		// the reader reads no cause: a name holds a line break
		notRead(grabbed("a source's name with a line break", "usenet", "S01E02", "S\nrc", "nzbget", nil),
			*readAs("nzbget", "S\nrc"), lineBreak),
		notRead(grabbed("a title with a line break, with a source", "usenet", "A\nB", "Example Source", "nzbget", nil),
			*readAs("nzbget", "Example Source"), lineBreak),
		notRead(grabbed("a title with a line break, with no source", "usenet", "A\nB", "", "nzbget", nil),
			*readAs("nzbget", ""), lineBreak),
	}

	// a client's name the reader takes as one word: with a space or a line break in it no cause is given
	for _, client := range []string{"my client", "my\nclient", "client "} {
		if _, given := grabbedSentence("usenet", "S01E02", "Example Source", client); given != nil {
			t.Errorf("a client named %q: %s", client, showCause(given))
		}
	}

	// a sentence the clip cuts gives no cause: what is left has no client
	sentence, given := grabbedSentence("usenet", strings.Repeat("x", 400), "Example Source", "nzbget")
	cases = append(cases, stepCase{name: "a sentence the clip cuts", sentence: sentence, given: given, cut: true})

	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c.name] {
			t.Errorf("%s: a case twice", c.name)
		}
		seen[c.name] = true
		checkStep(t, c)
	}
}

// An add whose answer was lost gives the cause its sentence says: the error's text.
func TestAnAnswerLostGivesTheCauseOfItsSentence(t *testing.T) {
	lost := func(name, text string) stepCase {
		sentence, given := answerLostSentence(answerLost{errors.New(text)})
		return stepCase{name: name, sentence: sentence, given: given,
			reader: &store.TargetCause{Code: store.CauseAnswerLost, Text: text}}
	}
	cases := []stepCase{
		lost("a text", "the gateway did not answer in time"),
		lost("an empty text", ""),
		lost("a text with a line break", "a\nb"),
		lost("a text with a closing bracket in it", "x) y"),
		lost("a text that ends in a closing bracket", "x (y)"),
		lost("a text that is a closing bracket", ")"),
		lost("a text that ends in the cut mark", "x…"),
		lost("a text that holds the cut mark and a closing bracket", "x…)"),
		lost("a text with an opening bracket", "x (y"),
	}
	long := strings.Repeat("x", 400)
	sentence, given := answerLostSentence(answerLost{errors.New(long)})
	left := strings.TrimSuffix(clip(sentence, 300), "…")
	left = strings.TrimPrefix(left, answerLostDetail+" (")
	cases = append(cases, stepCase{name: "a sentence the clip cuts", sentence: sentence, given: given, cut: true,
		reader: &store.TargetCause{Code: store.CauseAnswerLost, Text: left}})

	seen := map[string]bool{}
	for _, c := range cases {
		if seen[c.name] {
			t.Errorf("%s: a case twice", c.name)
		}
		seen[c.name] = true
		checkStep(t, c)
	}
}
