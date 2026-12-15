package app

import (
	"fmt"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// TMDB's details of a title are kept for detailsTTL and no longer, and the
// cache never holds more than detailsKept titles: the expired go first, then
// the oldest.
func TestDetailsCacheKeepsForAWhile(t *testing.T) {
	var c detailsCache
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	c.put("movie:1", tmdb.Details{Title: "Example One"}, at)
	if d, ok := c.get("movie:1", at.Add(detailsTTL-time.Minute)); !ok || d.Title != "Example One" {
		t.Errorf("within the time: %v %v", d, ok)
	}
	if _, ok := c.get("movie:1", at.Add(detailsTTL)); ok {
		t.Error("kept past detailsTTL")
	}
	if _, ok := c.get("series:1", at); ok {
		t.Error("a title never asked for")
	}

	for i := 0; i < detailsKept; i++ {
		c.put(fmt.Sprintf("movie:%d", i+2), tmdb.Details{}, at.Add(time.Duration(i+1)*time.Second))
	}
	if len(c.m) != detailsKept {
		t.Fatalf("%d kept, want %d", len(c.m), detailsKept)
	}
	if _, ok := c.m["movie:1"]; ok {
		t.Error("the oldest is still there")
	}
	// expired ones go before a fresh one does
	later := at.Add(detailsTTL + time.Second)
	c.put("fresh", tmdb.Details{}, later)
	c.put("fresher", tmdb.Details{}, later)
	if len(c.m) > detailsKept || c.m["fresh"].at != later {
		t.Errorf("%d kept after the expired went; fresh %v", len(c.m), c.m["fresh"])
	}
}

// A series' page lists its seasons in order, specials last and only once some
// of them aired, each with what acquire tracks of it.
func TestPageSeasons(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	one := &store.TitlePart{Targets: 10, Held: 4}
	got := pageSeasons([]tmdb.SeasonInfo{
		{Number: 0, EpisodeCount: 3, AirDate: "2025-12-24"},
		{Number: 2, EpisodeCount: 8, AirDate: "2026-02-01"},
		{Number: 1, EpisodeCount: 10, AirDate: "2025-01-01"},
	}, map[int]*store.TitlePart{1: one}, seasonStatuses{}, now)
	if len(got) != 3 || got[0].Number != 1 || got[0].Acquire != one || got[1].Number != 2 || got[1].Acquire != nil ||
		got[2].Number != 0 || !got[2].Special {
		t.Errorf("seasons = %+v", got)
	}
	for _, specials := range []tmdb.SeasonInfo{
		{Number: 0, EpisodeCount: 0, AirDate: "2025-12-24"}, // none listed
		{Number: 0, EpisodeCount: 2, AirDate: "2026-12-02"}, // not aired yet
		{Number: 0, EpisodeCount: 2},                        // not dated
	} {
		if got := pageSeasons([]tmdb.SeasonInfo{specials}, nil, seasonStatuses{}, now); len(got) != 0 {
			t.Errorf("specials %+v listed", specials)
		}
	}
}
