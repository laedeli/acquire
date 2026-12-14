package store

import (
	"context"
	"slices"
	"testing"
	"time"
)

// A title's one status is the first of the list that holds: each value on
// its own, and every pair where two hold, the earlier wins.
func TestLibraryStatusTakesTheFirstThatHolds(t *testing.T) {
	// what makes each status hold, of a title for which nothing else does
	// (monitored, with targets, of known holdings, nothing counted)
	makes := map[string]func(*TitleRow){
		TitleNotMonitored: func(r *TitleRow) { r.Monitored = false },
		TitleNotRead:      func(r *TitleRow) { r.targets = 0 },
		TitleUnknown:      func(r *TitleRow) { r.HoldingsKnown = false },
		TitleFailed:       func(r *TitleRow) { r.Failed, r.Missing = 1, 1 },
		TitleMissing:      func(r *TitleRow) { r.Missing = 1 },
		TitleOnTheWay:     func(r *TitleRow) { r.OnTheWay = 1 },
		TitleUpcoming:     func(r *TitleRow) { r.Upcoming = 1 },
	}
	order := []string{TitleNotMonitored, TitleNotRead, TitleUnknown, TitleFailed, TitleMissing, TitleOnTheWay, TitleUpcoming}
	base := func() TitleRow {
		return TitleRow{Monitored: true, HoldingsKnown: true, Held: 3, Episodes: 3, targets: 3}
	}

	if got := LibraryStatus(base()); got != TitleComplete {
		t.Errorf("nothing holds: %q, want complete", got)
	}
	for _, want := range order {
		r := base()
		makes[want](&r)
		if got := LibraryStatus(r); got != want {
			t.Errorf("only %s holds: %q", want, got)
		}
	}
	for i, first := range order {
		for _, later := range order[i+1:] {
			r := base()
			makes[later](&r)
			makes[first](&r)
			if got := LibraryStatus(r); got != first {
				t.Errorf("%s and %s hold: %q, want %s", first, later, got, first)
			}
		}
	}
	// everything at once is still the first
	r := base()
	for _, s := range order {
		makes[s](&r)
	}
	if got := LibraryStatus(r); got != TitleNotMonitored {
		t.Errorf("all hold: %q", got)
	}
}

// Whether a series runs comes from its status columns alone: TMDB's, else
// the import's; a movie, and a status that says neither, is "".
func TestSeriesRunsFromItsStatus(t *testing.T) {
	for _, c := range []struct{ kind, tmdb, status, want string }{
		{"series", "Returning Series", "ended", RunsRunning},
		{"series", "In Production", "", RunsRunning},
		{"series", "Planned", "", RunsRunning},
		{"series", "Ended", "continuing", RunsEnded},
		{"series", "Canceled", "", RunsEnded},
		{"series", "Pilot", "", RunsEnded},
		{"series", "Rumoured", "continuing", ""},
		{"series", "", "continuing", RunsRunning},
		{"series", "", "upcoming", RunsRunning},
		{"series", "", "ended", RunsEnded},
		{"series", "", "", ""},
		{"movie", "Released", "", ""},
		{"movie", "", "continuing", ""},
	} {
		if got := seriesRuns(c.kind, c.tmdb, c.status); got != c.want {
			t.Errorf("seriesRuns(%q, %q, %q) = %q, want %q", c.kind, c.tmdb, c.status, got, c.want)
		}
	}
}

// libraryFixture tracks titles of every kind of row the library view shows,
// all invented: a series with held, missing, failed, on the way and upcoming
// episodes in two seasons; a movie held; a movie missing; a series not
// monitored; a series without targets; a series of unknown holdings; a
// series with only an episode on its way; a series with only upcoming ones.
// It answers the next air moment it gave the series.
func libraryFixture(t *testing.T, s *Store) time.Time {
	t.Helper()
	ctx := context.Background()
	now := time.Now()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	title := func(kind string, tmdb int64, name, sort string, monitored bool) string {
		t.Helper()
		if err := s.UpsertTitle(ctx, Title{TMDBID: tmdb, Kind: kind, Title: name, SortTitle: sort, Year: 2020,
			TVDBID: tmdb + 1000, Monitored: monitored}); err != nil {
			t.Fatal(err)
		}
		return TitleID(kind, tmdb)
	}
	target := func(titleID string, season, ep int, air time.Duration, state string) string {
		t.Helper()
		var sp, ep2 *int
		kind := "movie"
		if season >= 0 {
			sp, ep2, kind = &season, &ep, "episode"
		}
		tid := TargetID(titleID, sp, ep2)
		if err := s.UpsertTarget(ctx, Target{ID: tid, TitleID: titleID, Kind: kind,
			SeasonNumber: sp, EpisodeNumber: ep2, Monitored: true, State: "wanted"}); err != nil {
			t.Fatal(err)
		}
		if kind == "episode" {
			at := now.Add(air)
			if err := s.SetAirWindow(ctx, tid, &at, 0); err != nil {
				t.Fatal(err)
			}
		}
		switch state {
		case "held":
			if err := s.ApplyHolding(ctx, tid, "item-"+tid, "rel", "default", "grab", map[string]any{}, 100); err != nil {
				t.Fatal(err)
			}
		case "wanted":
		default:
			exec(`UPDATE acquisition_targets SET state = $2 WHERE id = $1`, tid, state)
		}
		return tid
	}
	day := 24 * time.Hour

	harbour := title("series", 990901, "The Quiet Harbour", "quiet harbour", true)
	exec(`UPDATE titles SET tmdb_status = 'Returning Series' WHERE id = $1`, harbour)
	target(harbour, 1, 1, -60*day, "held")
	target(harbour, 1, 2, -59*day, "wanted")
	target(harbour, 1, 3, -58*day, "failed")
	target(harbour, 2, 1, -3*day, "grabbed")
	target(harbour, 2, 2, -2*day, "wanted")
	soon := target(harbour, 2, 3, 3*day, "wanted")
	target(harbour, 2, 4, 10*day, "wanted")
	// the schedule source's air time of the next one: the moment, not the day
	next := now.Add(3*day + 5*time.Hour).UTC().Truncate(time.Second)
	exec(`UPDATE acquisition_targets SET air_stamp = $2 WHERE id = $1`, soon, next)
	knownHoldings(t, s, harbour)

	east := title("movie", 990902, "Down East", "down east", true)
	target(east, -1, 0, 0, "held")
	knownHoldings(t, s, east)

	field := title("movie", 990903, "Lantern Field", "lantern field", true)
	target(field, -1, 0, 0, "wanted")
	knownHoldings(t, s, field)

	paper := title("series", 990904, "Paper Meridian", "paper meridian", false)
	target(paper, 1, 1, -5*day, "wanted")
	knownHoldings(t, s, paper)

	title("series", 990905, "North Quay", "north quay", true)

	salt := title("series", 990906, "Salt Orchard", "salt orchard", true)
	exec(`UPDATE titles SET status = 'ended' WHERE id = $1`, salt)
	// its last grab failed, yet nothing of a title of unknown holdings is missing
	target(salt, 1, 1, -9*day, "failed")
	target(salt, 1, 2, 9*day, "wanted")

	copper := title("series", 990907, "Copper Station", "copper station", true)
	target(copper, 1, 1, -4*day, "held")
	target(copper, 1, 2, -2*day, "downloaded")
	knownHoldings(t, s, copper)

	glass := title("series", 990908, "Glass Valley", "glass valley", true)
	target(glass, 3, 1, -20*day, "held")
	target(glass, 3, 2, 20*day, "wanted")
	// held before it airs: held, not upcoming
	target(glass, 3, 3, 27*day, "held")
	knownHoldings(t, s, glass)
	return next
}

// The library's rows: every tracked title, movies and series, in one list
// ordered by sort title, each with its counts, its seasons with something
// missing, its next air moment and its one status.
func TestTitlesOverviewRows(t *testing.T) {
	s := migrated(t)
	next := libraryFixture(t, s)
	rows, err := s.TitlesOverview(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	by := map[string]TitleRow{}
	for _, r := range rows {
		names = append(names, r.Title)
		by[r.Title] = r
	}
	if want := []string{"Copper Station", "Down East", "Glass Valley", "Lantern Field", "North Quay", "Paper Meridian", "The Quiet Harbour", "Salt Orchard"}; !slices.Equal(names, want) {
		t.Fatalf("rows %v, want %v (by sort title)", names, want)
	}
	type want struct {
		kind, runs, status                                  string
		episodes, held, missing, onTheWay, upcoming, failed int
		known                                               bool
		seasons                                             []int
	}
	for name, w := range map[string]want{
		"The Quiet Harbour": {"series", RunsRunning, TitleFailed, 7, 1, 3, 1, 2, 1, true, []int{1, 2}},
		"Down East":         {"movie", "", TitleComplete, 1, 1, 0, 0, 0, 0, true, []int{}},
		"Lantern Field":     {"movie", "", TitleMissing, 1, 0, 1, 0, 0, 0, true, []int{}},
		"Paper Meridian":    {"series", "", TitleNotMonitored, 1, 0, 0, 0, 0, 0, true, []int{}},
		"North Quay":        {"series", "", TitleNotRead, 0, 0, 0, 0, 0, 0, false, []int{}},
		"Salt Orchard":      {"series", RunsEnded, TitleUnknown, 2, 0, 0, 0, 1, 0, false, []int{}},
		"Copper Station":    {"series", "", TitleOnTheWay, 2, 1, 0, 1, 0, 0, true, []int{}},
		"Glass Valley":      {"series", "", TitleUpcoming, 3, 2, 0, 0, 1, 0, true, []int{}},
	} {
		r := by[name]
		got := want{r.Kind, r.Runs, r.Status, r.Episodes, r.Held, r.Missing, r.OnTheWay, r.Upcoming, r.Failed, r.HoldingsKnown, r.SeasonsMissing}
		if got.kind != w.kind || got.runs != w.runs || got.status != w.status || got.episodes != w.episodes || got.held != w.held ||
			got.missing != w.missing || got.onTheWay != w.onTheWay || got.upcoming != w.upcoming || got.failed != w.failed ||
			got.known != w.known || !slices.Equal(got.seasons, w.seasons) || got.seasons == nil {
			t.Errorf("%s: %+v, want %+v", name, got, w)
		}
	}
	h := by["The Quiet Harbour"]
	if h.NextAirAt == nil || !h.NextAirAt.Equal(next) {
		t.Errorf("next air moment %v, want the air time %v", h.NextAirAt, next)
	}
	if h.TMDBID != 990901 || h.TVDBID != 991901 || h.Year != 2020 || h.TitleID != "series:990901" || h.HoldingsAt == nil {
		t.Errorf("identity: %+v", h)
	}
	if by["Down East"].NextAirAt != nil || by["North Quay"].NextAirAt != nil {
		t.Error("a title with nothing to air has a next air moment")
	}
	// without an air time, the air date's day
	g := by["Glass Valley"].NextAirAt
	if g == nil || g.UTC().Hour() != 0 || g.UTC().Minute() != 0 || g.Before(time.Now()) {
		t.Errorf("Glass Valley's next air moment %v, want the day of its next episode", g)
	}
}

// The library's counts agree with the missing view and the headline counts:
// a title's missing and on its way are the missing view's rows of it, its
// seasons with something missing are theirs, and the sums over the titles
// are the counts' numbers.
func TestTitlesOverviewAgreesWithTheOtherViews(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	libraryFixture(t, s)
	rows, err := s.TitlesOverview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	miss, err := s.Missing(ctx, 1000)
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.Counts(ctx)
	if err != nil {
		t.Fatal(err)
	}
	perTitle := map[string]int{}
	seasons := map[string][]int{}
	for _, m := range miss {
		perTitle[m.TitleID]++
		if m.Season != nil && (m.State == "wanted" || m.State == "failed") && !slices.Contains(seasons[m.TitleID], *m.Season) {
			seasons[m.TitleID] = append(seasons[m.TitleID], *m.Season)
		}
	}
	var sum struct{ missing, onTheWay, failed, held, upcoming, series, movies, unknown int }
	for _, r := range rows {
		if got := r.Missing + r.OnTheWay; got != perTitle[r.TitleID] {
			t.Errorf("%s: missing %d + on the way %d, but the missing view has %d rows of it", r.Title, r.Missing, r.OnTheWay, perTitle[r.TitleID])
		}
		ss := seasons[r.TitleID]
		slices.Sort(ss)
		if !slices.Equal(r.SeasonsMissing, append([]int{}, ss...)) {
			t.Errorf("%s: seasons missing %v, the missing view's %v", r.Title, r.SeasonsMissing, ss)
		}
		sum.missing += r.Missing
		sum.onTheWay += r.OnTheWay
		sum.failed += r.Failed
		sum.held += r.Held
		sum.upcoming += r.Upcoming
		if r.Kind == "series" {
			sum.series++
		} else {
			sum.movies++
		}
		if r.Monitored && !r.HoldingsKnown {
			sum.unknown++
		}
	}
	if sum.missing+sum.onTheWay != len(miss) || sum.missing+sum.onTheWay != c.Missing {
		t.Errorf("missing %d + on the way %d; the missing view has %d rows, the counts say %d", sum.missing, sum.onTheWay, len(miss), c.Missing)
	}
	// the counts' unaired are every target not aired; upcoming leaves out the held ones
	var heldUnaired int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM acquisition_targets a WHERE a.state = 'held' AND NOT `+airedSQL).Scan(&heldUnaired); err != nil {
		t.Fatal(err)
	}
	if sum.onTheWay != c.InFlight || sum.failed != c.Failed || sum.held != c.Held || sum.upcoming != c.Unaired-heldUnaired || heldUnaired != 1 {
		t.Errorf("sums %+v; counts %+v; held and not aired %d", sum, c, heldUnaired)
	}
	if len(rows) != c.Titles || sum.series != c.Series || sum.movies != c.Movies || sum.unknown != c.HoldingsUnknown {
		t.Errorf("titles %d (%d series, %d movies, %d unknown); counts %+v", len(rows), sum.series, sum.movies, sum.unknown, c)
	}
	if len(miss) == 0 || sum.failed == 0 || sum.onTheWay == 0 || sum.upcoming == 0 {
		t.Errorf("the fixture leaves a count at zero: %+v", sum)
	}
}
