package app

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// A request's details read the exact air times and the search start from typed
// fields: a boolean and a date, never a text.
func TestRequestPolicyIsTyped(t *testing.T) {
	window := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	on := SearchSettings{AirDelayHours: 30, AirTimes: AirTimesTVmaze}
	off := SearchSettings{AirDelayHours: 30, AirTimes: AirTimesOff}
	series := store.Progress{Kind: "series"}
	movie := store.Progress{Kind: "movie", Movie: &store.Target{State: store.TargetWanted, WindowAt: &window, AirDate: &window, ReleaseKind: "digital"}}
	undated := store.Progress{Kind: "movie", Movie: &store.Target{State: store.TargetWanted}}

	if exact, from := requestPolicy(series, on); !exact || from != nil {
		t.Errorf("a series, air times on: exact %v, from %v", exact, from)
	}
	if exact, _ := requestPolicy(series, off); exact {
		t.Error("a series, air times off: exact")
	}
	exact, from := requestPolicy(movie, on)
	if exact || from == nil || !from.Equal(window.Add(30*time.Hour)) {
		t.Errorf("a movie with a window: exact %v, from %v, want %v", exact, from, window.Add(30*time.Hour))
	}
	if _, from := requestPolicy(undated, on); from != nil {
		t.Errorf("a movie with no window: from %v", from)
	}

	// On the wire: a boolean and a date.
	b, err := json.Marshal(RequestView{ExactAirTimes: true, SearchedFrom: &window})
	if err != nil {
		t.Fatal(err)
	}
	if got := string(b); !strings.Contains(got, `"exactAirTimes":true`) || !strings.Contains(got, `"searchedFrom":"2026-12-20T00:00:00Z"`) {
		t.Errorf("wire form: %s", got)
	}
}
