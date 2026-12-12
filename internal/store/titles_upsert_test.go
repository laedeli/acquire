package store

import (
	"context"
	"sync"
	"testing"
)

// Two imports of a title not there yet, at the same moment: both succeed,
// and end on one title. The insert that loses the race on the title's id is
// made again and updates the one the other made.
func TestTwoImportsOfANewTitleAtOnce(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	for round := int64(0); round < 20; round++ {
		id := 994400 + round
		_, _ = s.pool.Exec(ctx, `DELETE FROM titles WHERE tmdb_id = $1 AND kind = 'series'`, id)
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make([]error, 4)
		for i := range errs {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				<-start
				errs[i] = s.UpsertTitle(ctx, Title{TMDBID: id, Kind: "series", Title: "Example Saga", Year: 2026, Monitored: true})
			}(i)
		}
		close(start)
		wg.Wait()
		for i, err := range errs {
			if err != nil {
				t.Fatalf("round %d, import %d: %v", round, i, err)
			}
		}
		var n int
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM titles WHERE tmdb_id = $1 AND kind = 'series'`, id).Scan(&n); err != nil || n != 1 {
			t.Fatalf("round %d: %d titles, %v", round, n, err)
		}
	}
}
