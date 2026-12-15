package app

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// What a search recorded says how many releases it found and which was the
// best: read back out of the words recordSearch writes, which these tests
// build with the same functions.
func TestSearchFactsReadWhatRecordSearchWrites(t *testing.T) {
	ptr := func(n int) *int { return &n }
	found := func(n int, best, indexer string, score int) string {
		return fmt.Sprintf(searchFoundFormat, n, best, indexer, score)
	}
	for _, c := range []struct {
		name, outcome, detail string
		releases              *int
		best                  string
	}{
		{"found", store.SearchFound, found(3, "Example.Show.S01E02.1080p.WEB-GRP", "source-a", 410), ptr(3), "Example.Show.S01E02.1080p.WEB-GRP"},
		{"found, a negative score", store.SearchFound, found(1, "Example.Show.S01E02", "source-a", -20), ptr(1), "Example.Show.S01E02"},
		{"found, a name with ' via '", store.SearchFound, found(2, "Example via Harbour.S01E02", "source-a", 5), ptr(2), "Example via Harbour.S01E02"},
		{"found, cut short", store.SearchFound, found(4, "Example.Show.S01E02.1080p", "source-a", 5)[:30], ptr(4), ""},
		{"found, not grabbed yet", store.SearchFound, "found; not grabbed yet: a grab is under way", nil, ""},
		{"nothing found", store.SearchNone, searchNone(0, 0), ptr(0), ""},
		{"found, none taken", store.SearchNone, searchNone(5, 0), ptr(5), ""},
		{"found, some before they aired", store.SearchNone, searchNone(5, 2), ptr(5), ""},
		{"found, all before they aired", store.SearchNone, searchNone(2, 2), ptr(2), ""},
		{"failed", store.SearchError, "HTTP 503", nil, ""},
		{"seen in a list", store.SearchSeen, "seen in a list", nil, ""},
		{"never searched", "", "", nil, ""},
	} {
		n, best := searchFacts(c.outcome, c.detail)
		if (n == nil) != (c.releases == nil) || (n != nil && *n != *c.releases) || best != c.best {
			t.Errorf("%s: %v %q, want %v %q", c.name, n, best, c.releases, c.best)
		}
	}
}

// What a search came to, as the page says it: three words, and none for a
// target never searched or one whose release was only seen in a list.
func TestSearchResultWords(t *testing.T) {
	for in, want := range map[string]string{
		store.SearchFound: ResultFound, store.SearchNone: ResultNone, store.SearchError: ResultError, store.SearchSeen: "", "": "",
	} {
		if got := searchResult(in); got != want {
			t.Errorf("searchResult(%q) = %q, want %q", in, got, want)
		}
	}
}

// A download's progress is whole per cent, 100 once it finished and its file
// waits, and none for a target no download is known for.
func TestDownloadPercent(t *testing.T) {
	ptr := func(n int) *int { return &n }
	for _, c := range []struct {
		name    string
		state   string
		pct     float64
		running bool
		want    *int
	}{
		{"under way", store.TargetGrabbed, 41.6, true, ptr(42)},
		{"just started", store.TargetGrabbed, 0, true, ptr(0)},
		{"rounds down", store.TargetGrabbed, 41.4, true, ptr(41)},
		{"over", store.TargetGrabbed, 130, true, ptr(100)},
		{"finished", store.TargetDownloaded, 0, false, ptr(100)},
		{"waiting for the catalog", store.TargetWaiting, 0, false, ptr(100)},
		{"grabbed, no download known", store.TargetGrabbed, 0, false, nil},
		{"wanted", store.TargetWanted, 0, false, nil},
		{"held", store.TargetHeld, 0, false, nil},
	} {
		got := downloadPercent(c.state, c.pct, c.running)
		if (got == nil) != (c.want == nil) || (got != nil && *got != *c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
}

// A grab is listed under each target it covers, the newest first, at most n
// of each.
func TestGrabsByTarget(t *testing.T) {
	grabs := []store.TargetGrab{
		{ID: "g4", TargetIDs: []string{"a", "b"}}, {ID: "g3", TargetIDs: []string{"a"}},
		{ID: "g2", TargetIDs: []string{"a", "c"}}, {ID: "g1", TargetIDs: []string{"a"}},
	}
	got := grabsByTarget(grabs, 3)
	ids := func(key string) []string {
		var out []string
		for _, g := range got[key] {
			out = append(out, g.ID)
		}
		return out
	}
	if !slices.Equal(ids("a"), []string{"g4", "g3", "g2"}) || !slices.Equal(ids("b"), []string{"g4"}) || !slices.Equal(ids("c"), []string{"g2"}) || len(got["d"]) != 0 {
		t.Errorf("grabs by target: a %v b %v c %v", ids("a"), ids("b"), ids("c"))
	}
}

// A series' seasons: acquire's, with TMDB's name and first air date where it
// lists them, and one it lists that acquire has not read as "notRead" with no
// episodes; the newest first, the specials last.
func TestTrackedSeasonsMergeWhatAcquireReadWithWhatTMDBLists(t *testing.T) {
	first := time.Date(2025, 3, 2, 0, 0, 0, 0, time.UTC)
	read := []store.SeasonRow{
		{Season: 2, Episodes: 4, Held: 4, Status: store.TitleComplete},
		{Season: 0, Episodes: 1, Missing: 1, Status: store.TitleMissing},
		{Season: 1, Episodes: 3, Held: 1, Missing: 2, Failed: 1, AirDate: &first, Status: store.TitleFailed},
		{Season: 7, Episodes: 2, Held: 2, Status: store.TitleComplete},
	}
	listed := []tmdb.SeasonInfo{
		{Number: 0, Name: "Specials", EpisodeCount: 1, AirDate: "2024-12-24"},
		{Number: 1, Name: "Season 1", EpisodeCount: 3, AirDate: "2025-03-01"},
		{Number: 2, Name: "The Long Winter", EpisodeCount: 4},
		{Number: 3, Name: "The Return", EpisodeCount: 6, AirDate: "2026-12-30"},
	}
	got := trackedSeasons(read, listed)
	var order []int
	for _, s := range got {
		order = append(order, s.Season)
	}
	if !slices.Equal(order, []int{7, 3, 2, 1, 0}) {
		t.Fatalf("order %v, want 7 3 2 1 0 (the newest first, the specials last)", order)
	}
	by := map[int]TrackedSeason{}
	for _, s := range got {
		by[s.Season] = s
	}
	if s := by[3]; s.Read || s.Status != store.TitleNotRead || s.Name != "The Return" || s.AirDate != "2026-12-30" || s.Episodes != 0 || s.Held != 0 || s.Missing != 0 {
		t.Errorf("a season TMDB lists and acquire has not read: %+v", s)
	}
	if s := by[1]; !s.Read || s.Name != "Season 1" || s.AirDate != "2025-03-01" || s.Episodes != 3 || s.Failed != 1 || s.Status != store.TitleFailed {
		t.Errorf("season 1: %+v (TMDB's air date, acquire's counts)", s)
	}
	if s := by[2]; s.Name != "The Long Winter" || s.AirDate != "" {
		t.Errorf("season 2: %+v", s)
	}
	if s := by[7]; s.Name != "" || !s.Read {
		t.Errorf("a season only acquire has: %+v", s)
	}
	if s := by[0]; !s.Special || s.Name != "Specials" {
		t.Errorf("the specials: %+v", s)
	}
	// without TMDB: acquire's seasons alone, dated by their first episode
	alone := trackedSeasons(read, nil)
	if len(alone) != 4 || alone[2].Season != 1 || alone[2].AirDate != "2025-03-02" || alone[2].Name != "" {
		t.Errorf("without TMDB: %+v", alone)
	}
	if got := trackedSeasons(nil, nil); got == nil || len(got) != 0 {
		t.Errorf("no seasons: %v, want an empty list", got)
	}
}

// ── a page over a real database ────────────────────────────────────────────

// pageFixture tracks, with invented titles: a series in four seasons — one
// complete, one with a missing and a failed episode, one on its way, one not
// aired — that TMDB lists with two more, a special and a season acquire has not
// read; a movie; a series without a TMDB id. A request follows the series.
func pageFixture(t *testing.T) *followRig {
	t.Helper()
	r := newFollowRig(t)
	ctx := context.Background()
	st := r.svc.st
	r.tmdb.set(func(f *fakeTMDB) {
		f.series[990101] = &tmdbSeries{name: "The Hollow Compass", status: "Returning Series", firstAir: day(-400),
			seasons: map[int][]tmdbEpisode{
				0: {{title: "Special", air: day(-390)}},
				1: {{air: day(-400)}, {air: day(-393)}},
				2: {{air: day(-200)}, {air: day(-193)}, {air: day(-186)}},
				3: {{air: day(-30)}, {air: day(-23)}},
				4: {{air: day(60)}},
				5: {{air: day(90)}, {air: day(97)}},
			}}
		f.movies[990102] = map[string]any{"id": 990102, "title": "Lantern Field", "release_date": "2024-04-02"}
	})
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990101, Kind: "series", Title: "The Hollow Compass", SortTitle: "hollow compass", Year: 2025,
		Monitored: true, Status: "continuing"}); err != nil {
		t.Fatal(err)
	}
	title := "series:990101"
	target := func(season, ep int, air int, state string) string {
		t.Helper()
		id := store.TargetID(title, &season, &ep)
		if err := st.UpsertTarget(ctx, store.Target{ID: id, TitleID: title, Kind: "episode", SeasonNumber: &season, EpisodeNumber: &ep,
			Monitored: true, State: store.TargetWanted}); err != nil {
			t.Fatal(err)
		}
		at := time.Now().AddDate(0, 0, air)
		if err := st.SetAirWindow(ctx, id, &at, 0); err != nil {
			t.Fatal(err)
		}
		sqlExec(t, `UPDATE acquisition_targets SET episode_title = $2 WHERE id = $1`, id, fmt.Sprintf("Episode %d.%d", season, ep))
		switch state {
		case "held":
			if err := st.ApplyHolding(ctx, id, "item-"+id, "rel", "default", "grab", map[string]any{}, 100); err != nil {
				t.Fatal(err)
			}
		case "wanted":
		default:
			sqlExec(t, `UPDATE acquisition_targets SET state = $2 WHERE id = $1`, id, state)
		}
		return id
	}
	target(1, 1, -400, "held")
	target(1, 2, -393, "held")
	target(2, 1, -200, "held")
	target(2, 2, -193, "wanted")
	failed := target(2, 3, -186, "failed")
	grabbed := target(3, 1, -30, "grabbed")
	target(3, 2, -23, "held")
	target(4, 1, 60, "wanted")
	sqlExec(t, `UPDATE titles SET holdings_at = now() WHERE id = $1`, title)
	sqlExec(t, `UPDATE acquisition_targets SET detail = 'the download failed: 412 blocks missing',
	            last_search_at = now() - interval '2 hours', search_outcome = 'found', search_detail = $2 WHERE id = $1`,
		failed, fmt.Sprintf(searchFoundFormat, 3, "The.Hollow.Compass.S02E03.1080p.WEB-GRP", "source-a", 410))
	sqlExec(t, `INSERT INTO target_grabs (id, title_id, target_ids, state, release_title, via, detail, created_at)
	            VALUES ('tg_a', $1, ARRAY[$2], 'grabbed', 'The.Hollow.Compass.S03E01.1080p', 'missing', 'sent to client-1', now() - interval '1 hour'),
	                   ('tg_b', $1, ARRAY[$3], 'failed', 'The.Hollow.Compass.S02E03.720p', 'sweep', 'the download failed', now() - interval '1 day')`,
		title, grabbed, failed)
	sqlExec(t, `INSERT INTO downloads (adapter, client_job_id, wanted_id, state, progress_pct) VALUES ('c1', 'j1', 'tg_a', 'downloading', 62.4)`)

	// a movie, wanted
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990102, Kind: "movie", Title: "Lantern Field", SortTitle: "lantern field", Year: 2024, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	mid := store.TargetID("movie:990102", nil, nil)
	if err := st.UpsertTarget(ctx, store.Target{ID: mid, TitleID: "movie:990102", Kind: "movie", Monitored: true, State: store.TargetWanted}); err != nil {
		t.Fatal(err)
	}
	sqlExec(t, `UPDATE titles SET holdings_at = now() WHERE id = 'movie:990102'`)

	// a series without a TMDB id
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990103, Kind: "series", Title: "Salt Orchard", SortTitle: "salt orchard", Monitored: true}); err != nil {
		t.Fatal(err)
	}
	sqlExec(t, `UPDATE titles SET tmdb_id = 0 WHERE id = 'series:990103'`)
	one, two := 1, 1
	if err := st.UpsertTarget(ctx, store.Target{ID: store.TargetID("series:990103", &one, &two), TitleID: "series:990103", Kind: "episode",
		SeasonNumber: &one, EpisodeNumber: &two, Monitored: true, State: store.TargetWanted}); err != nil {
		t.Fatal(err)
	}
	// a request follows the series
	if _, _, err := r.svc.Request(ctx, store.Wanted{TMDBID: 990101, MediaType: "tv", Title: "The Hollow Compass", Year: 2025},
		Requester{Sub: "u1", Admin: true, Name: "Ada Example"}); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestTrackedTitlePageOfASeries(t *testing.T) {
	r := pageFixture(t)
	ctx := context.Background()
	admin, user := Requester{Sub: "u1", Admin: true, Name: "Ada Example"}, Requester{Sub: "u2", Name: "Bo Example"}

	page, err := r.svc.TrackedTitleByID(ctx, "series:990101", admin, true)
	if err != nil {
		t.Fatal(err)
	}
	if page.Title.TitleID != "series:990101" || page.Title.Status != store.TitleFailed || page.Title.Episodes != 8 || page.Title.Held != 4 ||
		page.Title.Missing != 2 || page.Title.Failed != 1 || page.Title.OnTheWay != 1 || page.Title.Upcoming != 1 || page.PageState != "" || page.Page == nil {
		t.Fatalf("the title: %+v, page %v (%q)", page.Title, page.Page != nil, page.PageState)
	}

	// seasons: TMDB lists 0 to 5; acquire has read 1 to 4
	type row struct {
		season  int
		status  string
		read    bool
		episode int
	}
	var got []row
	for _, s := range page.Seasons {
		got = append(got, row{s.Season, s.Status, s.Read, s.Episodes})
	}
	want := []row{
		{5, store.TitleNotRead, false, 0}, {4, store.TitleUpcoming, true, 1}, {3, store.TitleOnTheWay, true, 2},
		{2, store.TitleFailed, true, 3}, {1, store.TitleComplete, true, 2}, {0, store.TitleNotRead, false, 0},
	}
	if !slices.Equal(got, want) {
		t.Errorf("seasons %v, want %v", got, want)
	}
	if s := page.Seasons[3]; s.Held != 1 || s.Missing != 2 || s.Failed != 1 || s.AirDate == "" {
		t.Errorf("season 2: %+v", s)
	}
	if !page.Seasons[5].Special || page.Seasons[0].Special {
		t.Errorf("only season 0 is the specials: %+v", page.Seasons)
	}

	// targets: the statuses, the search, the progress and the grabs
	by := map[string]TrackedTarget{}
	for _, tt := range page.Targets {
		by[fmt.Sprintf("s%de%d", *tt.Season, *tt.Episode)] = tt
	}
	if len(page.Targets) != 8 {
		t.Fatalf("%d targets, want 8", len(page.Targets))
	}
	for k, w := range map[string]string{"s1e1": "held", "s2e2": "missing", "s2e3": "failed", "s3e1": "onTheWay", "s3e2": "held", "s4e1": "upcoming"} {
		if by[k].Status != w {
			t.Errorf("%s: %q, want %q", k, by[k].Status, w)
		}
	}
	f := by["s2e3"]
	if f.Result != ResultFound || f.Releases == nil || *f.Releases != 3 || f.BestRelease != "The.Hollow.Compass.S02E03.1080p.WEB-GRP" ||
		f.LastSearchAt == nil || f.Detail != "the download failed: 412 blocks missing" || f.Title != "Episode 2.3" || f.AirDate == nil {
		t.Errorf("the failed one: %+v", f)
	}
	if p := by["s3e1"].Progress; p == nil || *p != 62 {
		t.Errorf("progress of the one on its way: %v, want 62", p)
	}
	if by["s2e2"].Progress != nil || by["s2e2"].Result != "" || by["s2e2"].Releases != nil {
		t.Errorf("a target never searched: %+v", by["s2e2"])
	}
	if g := by["s3e1"].Grabs; len(g) != 1 || g[0].ID != "tg_a" || g[0].ReleaseTitle != "The.Hollow.Compass.S03E01.1080p" || g[0].Via != "missing" {
		t.Errorf("the grabs of the one on its way: %+v", g)
	}
	if g := by["s2e3"].Grabs; len(g) != 1 || g[0].State != "failed" {
		t.Errorf("the grabs of the failed one: %+v", g)
	}

	// an admin sees who asked; a user sees neither that nor a grab
	if page.Request == nil || page.Request.RequestedByName != "Ada Example" {
		t.Errorf("the request, to an admin: %+v", page.Request)
	}
	seen, err := r.svc.TrackedTitleByID(ctx, "series:990101", user, true)
	if err != nil {
		t.Fatal(err)
	}
	if seen.Request == nil || seen.Request.RequestedByName != "" || seen.Request.RequestedVia != "" || seen.Page.Request.RequestedByName != "" {
		t.Errorf("the request, to a user: %+v", seen.Request)
	}
	for _, tt := range seen.Targets {
		if len(tt.Grabs) != 0 {
			t.Errorf("a user sees the grabs of %s: %+v", tt.ID, tt.Grabs)
		}
	}
	if p := seen.Targets[5].Progress; seen.Targets[5].ID != "series:990101:s03e001" || p == nil || *p != 62 {
		t.Errorf("a user sees the progress: %+v", seen.Targets[5])
	}
}

func TestTrackedTitlePageOfAMovie(t *testing.T) {
	r := pageFixture(t)
	page, err := r.svc.TrackedTitleByID(context.Background(), "movie:990102", Requester{Admin: true}, true)
	if err != nil {
		t.Fatal(err)
	}
	if page.Title.Kind != "movie" || page.Title.Status != store.TitleMissing || len(page.Seasons) != 0 || page.Seasons == nil ||
		len(page.Targets) != 1 || page.Targets[0].Status != "missing" || page.Targets[0].Season != nil || page.Targets[0].Episode != nil || page.Page == nil {
		t.Errorf("the movie's page: %+v", page)
	}
}

// A movie's target has no air date of its own: the page shows the day its
// window opens, the day it can have a release.
func TestTrackedTitlePageOfAMovieShowsWhenItCanHaveARelease(t *testing.T) {
	r := pageFixture(t)
	sqlExec(t, `UPDATE acquisition_targets SET air_date = NULL, air_window_opens_at = '2024-06-05T00:00:00Z' WHERE id = 'movie:990102:movie'`)
	page, err := r.svc.TrackedTitleByID(context.Background(), "movie:990102", Requester{Admin: true}, true)
	if err != nil || len(page.Targets) != 1 {
		t.Fatalf("%v %+v", err, page)
	}
	if at := page.Targets[0].AirDate; at == nil || at.UTC().Format("2006-01-02") != "2024-06-05" {
		t.Errorf("the movie's date: %v, want 2024-06-05", at)
	}
}

// A title without a TMDB id has its page too, with nothing of TMDB on it; TMDB
// off, not knowing the title and not answering each say so, and the rest of
// the page stays.
func TestTrackedTitlePageWithoutTMDB(t *testing.T) {
	r := pageFixture(t)
	ctx := context.Background()
	admin := Requester{Admin: true}

	page, err := r.svc.TrackedTitleByID(ctx, "series:990103", admin, true)
	if err != nil {
		t.Fatal(err)
	}
	if page.Page != nil || page.PageState != PageNone || page.Request != nil || page.Title.TMDBID != 0 || len(page.Seasons) != 1 ||
		page.Seasons[0].Season != 1 || page.Seasons[0].Name != "" || len(page.Targets) != 1 {
		t.Errorf("a title without a TMDB id: %+v", page)
	}

	for _, c := range []struct {
		name  string
		setup func(r *followRig)
		want  string
	}{
		{"off", func(r *followRig) { r.svc.tm = tmdb.New("", "") }, PageOff},
		{"does not know it", func(r *followRig) { r.tmdb.set(func(f *fakeTMDB) { delete(f.series, 990101) }) }, PageUnknown},
		{"does not answer", func(r *followRig) { r.tmdb.set(func(f *fakeTMDB) { f.down = true }) }, PageUnreachable},
	} {
		r := pageFixture(t)
		// the request read TMDB's details, which are kept for six hours
		r.svc.details.mu.Lock()
		r.svc.details.m = nil
		r.svc.details.mu.Unlock()
		c.setup(r)
		page, err := r.svc.TrackedTitleByID(ctx, "series:990101", admin, true)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		// the seasons are acquire's alone then: 1 to 4
		if page.Page != nil || page.PageState != c.want || len(page.Targets) != 8 || len(page.Seasons) != 4 || page.Title.Episodes != 8 ||
			page.Request == nil {
			t.Errorf("TMDB %s: state %q, page %v, %d targets, %d seasons", c.name, page.PageState, page.Page != nil, len(page.Targets), len(page.Seasons))
		}
	}
}

func TestTrackedTitlePageOfATitleThatDoesNotExist(t *testing.T) {
	r := pageFixture(t)
	if _, err := r.svc.TrackedTitleByID(context.Background(), "series:1", Requester{Admin: true}, true); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("a title not tracked: %v, want ErrNotFound", err)
	}
}
