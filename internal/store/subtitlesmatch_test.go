package store

import (
	"context"
	"testing"
	"time"
)

// Another film: where both have a TMDB id it alone says, else their IMDb ids;
// or the season and number both have differ. What one side does not know says
// nothing.
func TestSubtitleIDsChanged(t *testing.T) {
	for _, c := range []struct {
		name    string
		a, b    SubtitleIDs
		changed bool
	}{
		{"the same", SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, false},
		{"the IMDb id written shorter", SubtitleIDs{IMDb: "tt0000101"}, SubtitleIDs{IMDb: "TT101"}, false},
		{"another IMDb id, the same TMDB id", SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, SubtitleIDs{IMDb: "tt0000202", TMDB: 101}, false},
		{"another TMDB id", SubtitleIDs{TMDB: 101}, SubtitleIDs{TMDB: 202}, true},
		{"another TMDB id, the same IMDb id", SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, SubtitleIDs{IMDb: "tt0000101", TMDB: 202}, true},
		{"another IMDb id, one TMDB id lacking", SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, SubtitleIDs{IMDb: "tt0000202"}, true},
		{"the same IMDb id, one TMDB id lacking", SubtitleIDs{IMDb: "tt0000101"}, SubtitleIDs{IMDb: "tt0000101", TMDB: 101}, false},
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

// Two instances reading the same title take their turns: the second sees what
// the first recorded, so an id that one reading no longer names is kept aside.
func TestTwoInstancesMatchASubtitleTitleInTurn(t *testing.T) {
	s := migrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if err := s.PutSubtitleTitle(ctx, SubtitleTitle{ItemID: "i1", Kind: "movie", Title: "A Film", IMDbID: "tt0000101", TMDBID: 101},
		[]string{"de"}); err != nil {
		t.Fatal(err)
	}
	// holds a reading where it reads the wants
	hold, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback(ctx) }()
	if _, err := hold.Exec(ctx, `SELECT 1 FROM subtitle_wants WHERE item_id = 'i1' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 2)
	match := func(ids SubtitleIDs, waiting int) {
		t.Helper()
		go func() {
			_, err := s.MatchSubtitleTitle(ctx, "i1", ids)
			done <- err
		}()
		for n := 0; n < waiting; time.Sleep(10 * time.Millisecond) {
			if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE datname = current_database()
				AND wait_event_type = 'Lock' AND query LIKE '%FROM subtitle\_%FOR UPDATE%'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
		}
	}
	match(SubtitleIDs{IMDb: "tt0000202", TMDB: 202}, 1)
	match(SubtitleIDs{IMDb: "tt0000202"}, 2)
	if err := hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	var gone int64
	if err := s.pool.QueryRow(ctx, `SELECT COALESCE((ids_gone->>'tmdb')::bigint, 0) FROM subtitle_titles WHERE item_id = 'i1'`).
		Scan(&gone); err != nil {
		t.Fatal(err)
	}
	if gone != 202 {
		t.Errorf("kept aside: %d", gone)
	}
}
