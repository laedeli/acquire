package store

import (
	"context"
	"testing"
)

// TitleProgress gives a series' next episode what the rule that opens it to
// an automatic grab reads: its own target and its title, for every title read
// at once (#110).
func TestTitleProgressGivesTheNextEpisodeItsTargetAndTitle(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	a := approvedFollow(t, s, Title{TMDBID: 990301, Kind: "series", Title: "First"})
	b := approvedFollow(t, s, Title{TMDBID: 990302, Kind: "series", Title: "Second"})
	for i, ti := range []Title{a, b} {
		if _, err := s.ApplySeriesInventory(ctx, ti.ID, SeriesRead{Status: "Returning Series", Running: true,
			Seasons: map[int]int{1: 2}, Read: []int{1}, Episodes: episodesOf(1, day(-3), day(4+i)), MonitorAll: true}); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.TitleProgress(ctx, []string{a.ID, b.ID})
	if err != nil {
		t.Fatal(err)
	}
	for i, ti := range []Title{a, b} {
		n := got[ti.ID].Next
		if n == nil || n.Target == nil || n.Series == nil {
			t.Fatalf("%s: the next episode has no target or title: %+v", ti.ID, n)
		}
		if n.Target.ID != ti.ID+":s01e002" || n.Target.TitleID != ti.ID || n.Series.ID != ti.ID {
			t.Errorf("%s: target %q of %q, title %q", ti.ID, n.Target.ID, n.Target.TitleID, n.Series.ID)
		}
		if n.Target.WindowAt == nil || !n.Target.WindowAt.Equal(*day(4 + i)) || n.Target.Kind != "episode" {
			t.Errorf("%s: window %v of %s", ti.ID, n.Target.WindowAt, n.Target.Kind)
		}
		if !n.Series.Approved || n.Series.Kind != "series" {
			t.Errorf("%s: its title is %+v", ti.ID, n.Series)
		}
	}
}
