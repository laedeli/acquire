package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// A request's details read the exact air times, the search start and whether
// it is still ahead from typed fields: booleans and a date, never a text.
func TestRequestPolicyIsTyped(t *testing.T) {
	window := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	from := window.Add(30 * time.Hour)
	on := SearchSettings{AirDelayHours: 30, AirTimes: AirTimesTVmaze}
	off := SearchSettings{AirDelayHours: 30, AirTimes: AirTimesOff}
	series := store.Progress{Kind: "series"}
	movie := func(state string) store.Progress {
		return store.Progress{Kind: "movie", Movie: &store.Target{State: state, WindowAt: &window, AirDate: &window, ReleaseKind: "digital"}}
	}
	undated := store.Progress{Kind: "movie", Movie: &store.Target{State: store.TargetWanted}}
	before := window // the read is before the search start
	after := from.Add(time.Hour)

	if exact, f, ahead := requestPolicy(series, before, on); !exact || f != nil || ahead {
		t.Errorf("a series, air times on: exact %v, from %v, ahead %v", exact, f, ahead)
	}
	if exact, _, _ := requestPolicy(series, before, off); exact {
		t.Error("a series, air times off: exact")
	}
	exact, f, ahead := requestPolicy(movie(store.TargetWanted), before, on)
	if exact || f == nil || !f.Equal(from) || !ahead {
		t.Errorf("a movie with its start ahead: exact %v, from %v, ahead %v", exact, f, ahead)
	}
	if _, f, ahead := requestPolicy(movie(store.TargetWanted), after, on); f == nil || ahead {
		t.Errorf("a movie whose start passed: from %v, ahead %v", f, ahead)
	}
	if _, _, ahead := requestPolicy(movie(store.TargetWanted), from, on); ahead {
		t.Error("a movie read at its start: ahead (After is strict)")
	}
	if _, f, ahead := requestPolicy(undated, before, on); f != nil || ahead {
		t.Errorf("a movie with no window: from %v, ahead %v", f, ahead)
	}
	// movieState takes the case for none of these: the start is no word of theirs
	for _, state := range []string{store.TargetHeld, store.TargetGrabbed, store.TargetDownloaded, store.TargetWaiting, store.TargetFailed} {
		if _, _, ahead := requestPolicy(movie(state), before, on); ahead {
			t.Errorf("a movie %s: ahead", state)
		}
	}
	pending := movie(store.TargetWanted)
	pending.Movie.ReleasePending = true
	if _, _, ahead := requestPolicy(pending, before, on); ahead {
		t.Error("a movie with no release dated: ahead")
	}
	// the answer agrees with movieState's own case
	if _, detail := movieState(movie(store.TargetWanted), before, on); !strings.Contains(detail, "searched from") {
		t.Errorf("movieState is not in its start-ahead case: %q", detail)
	}

	// On the wire: booleans and a date.
	b, err := json.Marshal(RequestView{ExactAirTimes: true, SearchedFrom: &window, SearchAhead: true})
	if err != nil {
		t.Fatal(err)
	}
	got := string(b)
	for _, want := range []string{`"exactAirTimes":true`, `"searchedFrom":"2026-12-20T00:00:00Z"`, `"searchAhead":true`} {
		if !strings.Contains(got, want) {
			t.Errorf("wire form lacks %s: %s", want, got)
		}
	}
}
