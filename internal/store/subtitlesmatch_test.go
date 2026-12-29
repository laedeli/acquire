package store

import "testing"

// Another film: an id of one kind both have differs, or the season and number
// both have differ. What one side does not know says nothing.
func TestSubtitleIDsChanged(t *testing.T) {
	for _, c := range []struct {
		name    string
		a, b    SubtitleIDs
		changed bool
	}{
		{"the same", SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, false},
		{"the IMDb id written shorter", SubtitleIDs{IMDb: "tt0000101"}, SubtitleIDs{IMDb: "TT101"}, false},
		{"another IMDb id", SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, SubtitleIDs{IMDb: "tt0000202", TMDB: 101}, true},
		{"another TMDB id", SubtitleIDs{TMDB: 101}, SubtitleIDs{TMDB: 202}, true},
		{"filled", SubtitleIDs{TMDB: 101}, SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, false},
		{"gone", SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, SubtitleIDs{TMDB: 101}, false},
		{"nothing in common", SubtitleIDs{IMDb: "tt0000101"}, SubtitleIDs{TMDB: 101}, false},
		{"another number", SubtitleIDs{Season: 1, Episode: 8}, SubtitleIDs{Season: 1, Episode: 9}, true},
		{"another season", SubtitleIDs{Season: 1, Episode: 8}, SubtitleIDs{Season: 2, Episode: 8}, true},
		{"a special made a season's", SubtitleIDs{Episode: 3}, SubtitleIDs{Season: 1, Episode: 3}, true},
		{"numbers filled", SubtitleIDs{}, SubtitleIDs{Season: 1, Episode: 8}, false},
		{"numbers gone", SubtitleIDs{Season: 1, Episode: 8}, SubtitleIDs{}, false},
	} {
		if got := c.a.Changed(c.b); got != c.changed {
			t.Errorf("%s: %+v to %+v: %v", c.name, c.a, c.b, got)
		}
	}
}
