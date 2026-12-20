package app

import (
	"errors"
	"fmt"
	"testing"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// The writer of a failed read tells the cause by the error's type, never by
// its text; and the text it stores beside the code is one the classifier of
// rows stored before reads as the same code (so a row stored by this version
// and one stored before read alike).
func TestAFailedReadIsStoredByItsCause(t *testing.T) {
	notFound := tmdbError(&tmdb.HTTPError{Path: "/tv/123", Status: 404})
	decode := errors.New("invalid character 'x' looking for beginning of value")
	for _, c := range []struct {
		name string
		err  error
		want store.ReadError
		// whether the text stored beside it reads as the same code
		sameText bool
	}{
		{"TMDB does not know it", notFound, store.ReadError{Code: store.ReadUnknownTitle}, true},
		{"TMDB does not know a season", tmdbError(fmt.Errorf("season 2: %w", &tmdb.HTTPError{Path: "/tv/123/season/2", Status: 404})),
			store.ReadError{Code: store.ReadUnknownTitle}, true},
		{"an answer that cannot be read", tmdbError(decode), store.ReadError{Code: store.ReadUnreadable, Text: decode.Error()}, false},
		{"a season's answer that cannot be read", tmdbError(fmt.Errorf("season 1: %w", decode)),
			store.ReadError{Code: store.ReadUnreadable, Text: "season 1: " + decode.Error()}, false},
		{"acquire cannot store what it read", saved(errors.New("deadlock detected")),
			store.ReadError{Code: store.ReadSaveFailed, Text: "deadlock detected"}, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := readErrorOf(c.err); got != c.want {
				t.Errorf("readErrorOf(%v) = %+v, want %+v", c.err, got, c.want)
			}
			if got := store.ClassifyReadError(c.err.Error()); c.sameText && got.Code != c.want.Code {
				t.Errorf("the stored text %q reads as %+v", c.err.Error(), got)
			}
		})
	}
	if saved(nil) != nil {
		t.Error("nothing to store is no failure")
	}
	// TMDB not answering is no read of the title: tmdbDown, not one of these
	var down tmdbDown
	if err := tmdbError(&tmdb.HTTPError{Path: "/tv/1", Status: 503}); !errors.As(err, &down) {
		t.Errorf("a 503: %v", err)
	}
	// the one text of not being configured is the store's
	if noTMDB != store.ReadNotConfiguredText || store.ClassifyReadError(noTMDB).Code != store.ReadNotConfigured {
		t.Error("the text stored for a missing key is not the one the classifier reads")
	}
}

// What the rules store for a wait is read back as the same code by the
// classifier of rows stored before: the sentence and the values stay in step.
func TestTheSentencesOfWaitsReadAsTheirCodes(t *testing.T) {
	l := store.RuleLimits{MaxSizeMb: 4500, MaxResolution: "1080p"}
	for _, c := range []struct {
		text string
		want store.Wait
	}{
		{"it has " + count(3, "season", "seasons") + ", more than a rule approves (2)", store.Wait{Code: store.WaitSeasonsOverRule, Seasons: 3, SeasonsAllowed: 2}},
		{"it has " + count(1, "season", "seasons") + " now, more than its rule approves (0)", store.Wait{Code: store.WaitSeasonsOverRule, Seasons: 1}},
		{"the releases found are over what its rule approves (" + limitWords(l) + ")", store.Wait{Code: store.WaitReleasesOverRule, SizeAllowedMb: 4500, QualityAllowed: "1080p"}},
		{"the releases found are over what its rule approves (" + limitWords(store.RuleLimits{MaxResolution: "720p"}) + ")",
			store.Wait{Code: store.WaitReleasesOverRule, QualityAllowed: "720p"}},
		{"the releases found are over what its rule approves (" + limitWords(store.RuleLimits{MaxSizeMb: 2000}) + ")",
			store.Wait{Code: store.WaitReleasesOverRule, SizeAllowedMb: 2000}},
	} {
		if got := store.ClassifyWait(c.text); got == nil || *got != c.want {
			t.Errorf("%q reads as %+v, want %+v", c.text, got, c.want)
		}
	}
}

// Another system's own error text is an admin's to see: anyone else gets the
// code alone. A request that follows no title has none to hide.
func TestTheOtherSystemsErrorTextIsAnAdminsAlone(t *testing.T) {
	v := RequestView{Wanted: store.Wanted{ID: "w"}, Progress: &store.Progress{
		ReadError:     &store.ReadError{Code: store.ReadUnreadable, Text: "invalid character"},
		AirTimesError: &store.AirTimesError{Code: store.AirTimesOtherSeries, MatchedSeries: "Example Morning Show", Text: "t"},
	}}
	user := v.SeenBy(Requester{Sub: "u"})
	if user.Progress.ReadError.Code != store.ReadUnreadable || user.Progress.ReadError.Text != "" ||
		user.Progress.AirTimesError.Text != "" || user.Progress.AirTimesError.MatchedSeries != "Example Morning Show" {
		t.Errorf("a user: %+v %+v", user.Progress.ReadError, user.Progress.AirTimesError)
	}
	admin := v.SeenBy(Requester{Sub: "a", Admin: true})
	if admin.Progress.ReadError.Text != "invalid character" || admin.Progress.AirTimesError.Text != "t" {
		t.Errorf("an admin: %+v %+v", admin.Progress.ReadError, admin.Progress.AirTimesError)
	}
	if v.Progress.ReadError.Text == "" {
		t.Error("the request itself was changed")
	}
	if got := (RequestView{}).SeenBy(Requester{Sub: "u"}); got.Progress != nil {
		t.Errorf("a request with no title: %+v", got.Progress)
	}
}
