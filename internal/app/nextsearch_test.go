package app

import (
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// A series' next episode says when it is searched from (#110): the moment the
// automatic grab takes an episode by (openAt), only where one would.

func nextOf(day time.Time, stamp *time.Time, hold string) (*store.NextEpisode, store.Title) {
	title := store.Title{Kind: "series", Monitored: true, Origin: store.OriginRequest, Approved: true,
		ScheduleAt: ptrTime(day), ScheduleVersion: store.ScheduleVersion}
	t := store.Target{ID: "x", Kind: "episode", Monitored: true, State: store.TargetWanted, AirDate: &day, WindowAt: &day,
		AirStamp: stamp, ScheduleHold: hold}
	return &store.NextEpisode{Season: 1, Episode: 2, AirDate: day, Target: &t, Series: &title}, title
}

func ptrTime(t time.Time) *time.Time { return &t }

func TestTheNextEpisodeSaysWhenItIsSearchedFrom(t *testing.T) {
	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	stamp := time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	pol := SearchSettings{AutoGrab: true, AirTimes: AirTimesTVmaze, AirDelayHours: 30, AirDelayAfterAirstampMinutes: 60}

	// the value is what the automatic grab opens by
	for name, c := range map[string]struct {
		stamp *time.Time
		want  time.Time
	}{
		"a day alone":   {nil, day.Add(30 * time.Hour)},
		"an exact time": {&stamp, stamp.Add(store.RuntimeUnknown*time.Minute + 60*time.Minute)},
	} {
		n, title := nextOf(day, c.stamp, "")
		got := withSearchedFrom(n, true, pol, day.Add(-time.Hour))
		if got.SearchedFrom == nil || !got.SearchedFrom.Equal(c.want) {
			t.Errorf("%s: searched from %v, want %v", name, got.SearchedFrom, c.want)
		}
		if at := openAt(title, *n.Target, pol); got.SearchedFrom != nil && !got.SearchedFrom.Equal(at) {
			t.Errorf("%s: %v is not openAt's %v", name, got.SearchedFrom, at)
		}
		if n.SearchedFrom != nil {
			t.Errorf("%s: the episode read was changed", name)
		}
	}

	// where nothing would grab it, there is none
	n, _ := nextOf(day, nil, "")
	if got := withSearchedFrom(n, false, pol, day.Add(-time.Hour)); got.SearchedFrom != nil {
		t.Errorf("automatic grabs off: %v", got.SearchedFrom)
	}
	if got := withSearchedFrom(nil, true, pol, day); got != nil {
		t.Errorf("no next episode: %v", got)
	}
	held, _ := nextOf(day, nil, "held for the source")
	if got := withSearchedFrom(held, true, pol, day.Add(-time.Hour)); got.SearchedFrom != nil {
		t.Errorf("held for the schedule: %v", got.SearchedFrom)
	}
	waiting, _ := nextOf(day, nil, "")
	waiting.Series.ScheduleAt = nil
	if got := withSearchedFrom(waiting, true, pol, day.Add(-time.Hour)); got.SearchedFrom != nil {
		t.Errorf("waiting for the air times: %v", got.SearchedFrom)
	}
}

// a request awaiting approval, or one the policy grabs nothing of, is not auto
func TestARequestIsAutoOnlyWhereAGrabWouldTakeIt(t *testing.T) {
	p := store.Progress{Kind: "series"}
	approved := store.Wanted{Approval: store.ApprovalApproved}
	awaiting := store.Wanted{Approval: store.ApprovalAwaiting}
	if !requestAuto(true, approved, p) {
		t.Error("an approved request with grabs on is not auto")
	}
	if requestAuto(false, approved, p) {
		t.Error("automatic grabs off, and auto")
	}
	if requestAuto(true, awaiting, p) {
		t.Error("awaiting approval, and auto")
	}
	if requestAuto(true, approved, store.Progress{Kind: "series", HandsOff: true}) {
		t.Error("hands off, and auto")
	}

	day := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	n, _ := nextOf(day, nil, "")
	pol := SearchSettings{AutoGrab: true, AirDelayHours: 30}
	if got := withSearchedFrom(n, requestAuto(true, awaiting, p), pol, day.Add(-time.Hour)); got.SearchedFrom != nil {
		t.Errorf("awaiting approval: %v", got.SearchedFrom)
	}
}
