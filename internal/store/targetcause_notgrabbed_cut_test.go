package store

import (
	"reflect"
	"strings"
	"testing"
)

// A sentence cut inside its tail reads as the sentence with its tail, at every
// cut position of the tail, the one right after its ";" included: the same code
// and values, the outcome only where the beginning of the sentence tells it, and
// a text that holds nothing of the tail.
func TestASentenceCutInsideItsTail(t *testing.T) {
	for _, c := range []struct {
		inner string
		want  TargetCause
	}{
		{"Example.Show.S02E05-GRP does not hold S01E02", TargetCause{Code: CauseWrongEpisode, Release: "Example.Show.S02E05-GRP"}},
		{"the source answered HTTP 503 for the release file", TargetCause{Code: CauseSourceRefusedFile, HTTPStatus: n(503)}},
		{"release link refused: the address is in a private range", TargetCause{Code: CauseLinkRefused, Text: "the address is in a private range"}},
		{"no download client handles torrent — add one under download clients", TargetCause{Code: CauseNoClient, Protocol: "torrent"}},
		{"its search source was removed or changed — the release cannot be fetched; search again", TargetCause{Code: CauseSourceRemoved}},
		{"context canceled", TargetCause{Code: CauseGrabFailed, Text: "context canceled"}},
	} {
		for _, s := range []struct {
			prefix, tail, outcome string
		}{
			{notGrabbedNow, searchedLaterSuffix, OutcomeSearchedLater},
			{notGrabbed, releaseBlockedSuffix, ""},
		} {
			for k := 0; k < len(s.tail); k++ {
				text := s.prefix + c.inner + s.tail[:k] + cutMark
				want := c.want
				want.Outcome = s.outcome
				got := ClassifyTarget(text)
				if !reflect.DeepEqual(got, &want) {
					t.Errorf("cut after %d of the tail: %q reads as %s, want %s", k, text, show(got), show(&want))
				}
				if got != nil && strings.HasSuffix(got.Text, ";") {
					t.Errorf("%q: the text %q ends in a ; of the tail", text, got.Text)
				}
			}
		}
	}
}

// A protocol is a value of the list of protocols a download client handles: any
// other text is no protocol, so the sentence reads as the grab failing.
func TestAProtocolOfAnyOtherTextIsNoProtocol(t *testing.T) {
	for _, p := range ClientProtocols {
		inner := "no download client handles " + p + " — add one under download clients"
		want := TargetCause{Code: CauseNoClient, Protocol: p}
		if got := ClassifyTarget("not grabbed: " + inner); !reflect.DeepEqual(got, &want) {
			t.Errorf("%q reads as %s, want %s", inner, show(got), show(&want))
		}
	}
	inner := "no download client handles carrier pigeon — add one under download clients"
	want := TargetCause{Code: CauseGrabFailed, Text: inner}
	if got := ClassifyTarget("not grabbed: " + inner); !reflect.DeepEqual(got, &want) {
		t.Errorf("%q reads as %s, want %s", inner, show(got), show(&want))
	}
}

// What a target's sentence is wrapped in when its release failed it: the cause
// is the inner's, with the number of failures beside it.
func TestAGrabNotMadeInTheWrapperOfFailures(t *testing.T) {
	const wrapper = "failed 3 times, not tried again on its own: "
	for _, c := range []struct {
		name, text string
		want       TargetCause
	}{
		{"an inner that has a code",
			wrapper + "not grabbed: the source answered HTTP 404 for the release file; that release is blocked for it",
			TargetCause{Code: CauseSourceRefusedFile, HTTPStatus: n(404), Outcome: OutcomeReleaseBlocked, Failures: n(3)}},
		{"an inner no rule knows",
			wrapper + "not grabbed: context canceled",
			TargetCause{Code: CauseGrabFailed, Text: "context canceled", Failures: n(3)}},
	} {
		if got := ClassifyTarget(c.text); !reflect.DeepEqual(got, &c.want) {
			t.Errorf("%s: %q reads as %s, want %s", c.name, c.text, show(got), show(&c.want))
		}
	}
}
