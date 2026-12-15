package app

import (
	"context"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// A title's page says the status the library's list says of the same title,
// for each term of the rule, and a season's the one of the tracked title's
// page: the same rule over the same rows, not a count of the page's own. These
// need a database (TEST_DSN); they skip without one.
func TestTitlePageStatusIsTheLibrarys(t *testing.T) {
	r := pageFixture(t)
	ctx := context.Background()
	by := Requester{Admin: true}
	const series = "series:990101"

	// what the library's list says of a title now
	listed := func(id string) store.TitleRow {
		t.Helper()
		rows, err := r.svc.st.TitlesOverview(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, row := range rows {
			if row.TitleID == id {
				return row
			}
		}
		t.Fatalf("%s is not in the list", id)
		return store.TitleRow{}
	}
	check := func(name, kind string, tmdbID int64, id, want string, seasons map[int]string) {
		t.Helper()
		page, err := r.svc.TitleDetails(ctx, kind, tmdbID, by, true)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := listed(id).Status; got != want {
			t.Fatalf("%s: the library's list says %q, the case wants %q", name, got, want)
		}
		if page.Acquire.Status != want {
			t.Errorf("%s: the page says %q, the library's list says %q", name, page.Acquire.Status, want)
		}
		read, err := r.svc.st.TitleSeasons(ctx, id)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		readStatus := map[int]string{}
		for _, s := range read {
			readStatus[s.Season] = s.Status
		}
		for _, s := range page.Seasons {
			if s.Special {
				if s.Status != "" {
					t.Errorf("%s: the specials say %q, they have no status", name, s.Status)
				}
				continue
			}
			wantSeason, ok := readStatus[s.Number]
			if !ok {
				// a season acquire has read none of: a title's with no targets
				wantSeason = store.TitleNotRead
				if !listed(id).Monitored {
					wantSeason = store.TitleNotMonitored
				}
			}
			if s.Status != wantSeason {
				t.Errorf("%s: season %d says %q, the tracked title's page says %q", name, s.Number, s.Status, wantSeason)
			}
			if w, ok := seasons[s.Number]; ok && s.Status != w {
				t.Errorf("%s: season %d says %q, want %q", name, s.Number, s.Status, w)
			}
		}
	}
	setTargets := func(state string, ids ...string) {
		t.Helper()
		for _, id := range ids {
			sqlExec(t, `UPDATE acquisition_targets SET state = $2 WHERE id = $1`, series+":"+id, state)
		}
	}

	// the fixture: a failed one, a missing one, one on its way, one not aired
	check("failed", "series", 990101, series, store.TitleFailed, map[int]string{2: store.TitleFailed, 3: store.TitleOnTheWay, 4: store.TitleUpcoming, 1: store.TitleComplete, 5: store.TitleNotRead})
	setTargets("wanted", "s02e003")
	check("missing", "series", 990101, series, store.TitleMissing, map[int]string{2: store.TitleMissing})
	setTargets("held", "s02e002", "s02e003")
	check("on the way", "series", 990101, series, store.TitleOnTheWay, nil)
	setTargets("held", "s03e001")
	check("upcoming", "series", 990101, series, store.TitleUpcoming, nil)
	setTargets("held", "s04e001")
	check("complete", "series", 990101, series, store.TitleComplete, nil)

	// a season none of whose targets is monitored: its own status, and the title's the same
	sqlExec(t, `UPDATE acquisition_targets SET monitored = false WHERE title_id = $1 AND season_number = 2`, series)
	setTargets("wanted", "s02e002")
	check("a season not monitored", "series", 990101, series, store.TitleComplete, map[int]string{2: store.TitleNotMonitored, 1: store.TitleComplete})
	sqlExec(t, `UPDATE acquisition_targets SET monitored = true WHERE title_id = $1 AND season_number = 2`, series)
	setTargets("held", "s02e002")

	// an aired, monitored episode added since the holdings were read
	setTargets("wanted", "s03e002")
	sqlExec(t, `UPDATE acquisition_targets a SET added_at = t.holdings_at + interval '1 minute' FROM titles t WHERE t.id = a.title_id AND a.id = $1`, series+":s03e002")
	check("unknown, an episode added later", "series", 990101, series, store.TitleUnknown, map[int]string{3: store.TitleUnknown})
	setTargets("held", "s03e002")
	sqlExec(t, `UPDATE acquisition_targets SET added_at = now() - interval '1 year' WHERE id = $1`, series+":s03e002")

	// holdings not known
	sqlExec(t, `UPDATE titles SET holdings_at = NULL WHERE id = $1`, series)
	check("unknown, holdings not known", "series", 990101, series, store.TitleUnknown, nil)

	// not monitored comes before everything
	sqlExec(t, `UPDATE titles SET monitored = false WHERE id = $1`, series)
	check("not monitored", "series", 990101, series, store.TitleNotMonitored, map[int]string{5: store.TitleNotMonitored})
	sqlExec(t, `UPDATE titles SET monitored = true, holdings_at = now() WHERE id = $1`, series)

	// no targets: not read
	sqlExec(t, `DELETE FROM acquisition_targets WHERE title_id = $1`, series)
	check("not read", "series", 990101, series, store.TitleNotRead, map[int]string{1: store.TitleNotRead})

	// a movie: missing, then held and not played yet (packaging), then played
	const movie = "movie:990102"
	check("a movie missing", "movie", 990102, movie, store.TitleMissing, nil)
	sqlExec(t, `UPDATE acquisition_targets SET state = 'held', held_playable = false WHERE id = 'movie:990102:movie'`)
	check("a movie packaging", "movie", 990102, movie, store.TitlePackaging, nil)
	sqlExec(t, `UPDATE acquisition_targets SET held_playable = true WHERE id = 'movie:990102:movie'`)
	check("a movie complete", "movie", 990102, movie, store.TitleComplete, nil)
}

// A season has the status the server read of it, else a title's with no
// targets; the specials, and a series acquire does not track, have none.
func TestPageSeasonsCarryTheirStatus(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	listed := []tmdb.SeasonInfo{{Number: 0, EpisodeCount: 2, AirDate: "2025-01-01"}, {Number: 1, EpisodeCount: 3}, {Number: 2, EpisodeCount: 3}}
	statuses := seasonStatuses{read: map[int]string{0: store.TitleMissing, 1: store.TitleMissing}, unread: store.LibraryStatus(store.TitleRow{Monitored: true})}
	got := pageSeasons(listed, nil, statuses, now)
	if len(got) != 3 || got[0].Number != 1 || got[0].Status != store.TitleMissing || got[1].Number != 2 || got[1].Status != store.TitleNotRead ||
		!got[2].Special || got[2].Status != "" {
		t.Errorf("seasons %+v", got)
	}
	if off := store.LibraryStatus(store.TitleRow{}); off != store.TitleNotMonitored {
		t.Errorf("a season of a title not monitored: %q", off)
	}
	for _, s := range pageSeasons(listed, nil, seasonStatuses{}, now) {
		if s.Status != "" {
			t.Errorf("a series acquire does not track: season %d says %q", s.Number, s.Status)
		}
	}
}
