package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"
)

// A target's status is the first of the list that holds, and every status has
// a case that makes it.
func TestTargetStatusTakesTheFirstThatHolds(t *testing.T) {
	for _, c := range []struct {
		name                         string
		state                        string
		monitored, missing, upcoming bool
		want                         string
	}{
		{"held", TargetHeld, true, false, false, TargetStatusHeld},
		{"held and not monitored", TargetHeld, false, false, false, TargetStatusHeld},
		{"held before it airs", TargetHeld, true, false, true, TargetStatusHeld},
		{"not monitored", TargetWanted, false, true, false, TargetStatusNotMonitored},
		{"not monitored and failed", TargetFailed, false, true, false, TargetStatusNotMonitored},
		{"failed", TargetFailed, true, true, false, TargetStatusFailed},
		{"missing", TargetWanted, true, true, false, TargetStatusMissing},
		{"grabbed", TargetGrabbed, true, true, false, TargetStatusOnTheWay},
		{"downloaded", TargetDownloaded, true, true, false, TargetStatusOnTheWay},
		{"waiting", TargetWaiting, true, true, false, TargetStatusOnTheWay},
		{"upcoming", TargetWanted, true, false, true, TargetStatusUpcoming},
		{"grabbed before it airs", TargetGrabbed, true, false, true, TargetStatusUpcoming},
		{"failed with holdings unknown", TargetFailed, true, false, false, TargetStatusUnknown},
		{"wanted with holdings unknown", TargetWanted, true, false, false, TargetStatusUnknown},
	} {
		if got := TargetStatus(c.state, c.monitored, c.missing, c.upcoming); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
	}
}

// A series' seasons: the newest first with the specials last, each with the
// counts a title's row has and its one status, told as a title's is.
func TestTitleSeasons(t *testing.T) {
	s := migrated(t)
	libraryFixture(t, s)
	ctx := context.Background()

	got, err := s.TitleSeasons(ctx, "series:990901")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Season != 2 || got[1].Season != 1 {
		t.Fatalf("seasons %+v, want 2 then 1", got)
	}
	// season 2: one on its way, two missing, two upcoming; season 1: one
	// held, a missing one and a failed one
	if want := (SeasonRow{Season: 2, Episodes: 4, Held: 0, Missing: 1, OnTheWay: 1, Upcoming: 2, Failed: 0, Status: TitleMissing}); !sameSeason(got[0], want) {
		t.Errorf("season 2: %+v, want %+v", got[0], want)
	}
	if want := (SeasonRow{Season: 1, Episodes: 3, Held: 1, Missing: 2, Failed: 1, Status: TitleFailed}); !sameSeason(got[1], want) {
		t.Errorf("season 1: %+v, want %+v", got[1], want)
	}
	if got[1].AirDate == nil || got[0].AirDate == nil || !got[1].AirDate.Before(*got[0].AirDate) {
		t.Errorf("first air dates %v %v", got[1].AirDate, got[0].AirDate)
	}

	// the specials come last; the statuses of the other seasons
	amber, err := s.TitleSeasons(ctx, "series:990909")
	if err != nil {
		t.Fatal(err)
	}
	if len(amber) != 2 || amber[0].Season != 1 || amber[1].Season != 0 || amber[1].Status != TitleMissing {
		t.Errorf("amber: %+v", amber)
	}
	for id, want := range map[string]string{
		"series:990904": TitleNotMonitored, // paper
		"series:990906": TitleUnknown,      // salt: holdings not known
		"series:990907": TitleOnTheWay,     // copper
		"series:990908": TitleUpcoming,     // glass
		"series:990911": TitleUnknown,      // cinder: an episode added after the holdings were read
		"series:990912": TitleComplete,     // fern
	} {
		rows, err := s.TitleSeasons(ctx, id)
		if err != nil || len(rows) != 1 || rows[0].Status != want {
			t.Errorf("%s: %+v, %v; want one season %s", id, rows, err, want)
		}
	}
	// a movie, and a series without targets, have no seasons
	for _, id := range []string{"movie:990902", "series:990905", "series:none"} {
		if rows, err := s.TitleSeasons(ctx, id); err != nil || rows == nil || len(rows) != 0 {
			t.Errorf("%s: %+v, %v; want an empty list", id, rows, err)
		}
	}
}

func sameSeason(a, b SeasonRow) bool {
	a.AirDate, b.AirDate = nil, nil
	return a == b
}

// A title's targets with their statuses: gone targets that are not held are
// left out, as the episodes count leaves them, and each target with one of the
// statuses that have a count is counted in it.
func TestTitleTargetRows(t *testing.T) {
	s := migrated(t)
	libraryFixture(t, s)
	ctx := context.Background()
	statuses := func(id string) map[string]string {
		t.Helper()
		rows, err := s.TitleTargetRows(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, r := range rows {
			key := "movie"
			if r.SeasonNumber != nil {
				key = TargetID("", r.SeasonNumber, r.EpisodeNumber)
			}
			out[key] = r.Status
		}
		return out
	}
	eq := func(name string, got, want map[string]string) {
		t.Helper()
		if len(got) != len(want) {
			t.Errorf("%s: %v, want %v", name, got, want)
			return
		}
		for k, v := range want {
			if got[k] != v {
				t.Errorf("%s: %v, want %v", name, got, want)
				return
			}
		}
	}
	eq("harbour", statuses("series:990901"), map[string]string{
		":s01e001": TargetStatusHeld, ":s01e002": TargetStatusMissing, ":s01e003": TargetStatusFailed,
		":s02e001": TargetStatusOnTheWay, ":s02e002": TargetStatusMissing, ":s02e003": TargetStatusUpcoming, ":s02e004": TargetStatusUpcoming,
	})
	// holdings not known: nothing aired is missing
	eq("salt", statuses("series:990906"), map[string]string{":s01e001": TargetStatusUnknown, ":s01e002": TargetStatusUpcoming})
	eq("paper", statuses("series:990904"), map[string]string{":s01e001": TargetStatusNotMonitored, ":s01e002": TargetStatusNotMonitored})
	// S1E1 (gone, held) stays, S1E2 and S1E3 (gone) are left out, S1E7 is not monitored
	eq("amber", statuses("series:990909"), map[string]string{
		":s00e001": TargetStatusMissing, ":s01e001": TargetStatusHeld, ":s01e004": TargetStatusOnTheWay,
		":s01e005": TargetStatusHeld, ":s01e006": TargetStatusUpcoming, ":s01e007": TargetStatusNotMonitored,
	})
	eq("movie held", statuses("movie:990902"), map[string]string{"movie": TargetStatusHeld})
	eq("movie missing", statuses("movie:990903"), map[string]string{"movie": TargetStatusMissing})
	// waiting for an admin's approval
	eq("pine", statuses("movie:990913"), map[string]string{"movie": TargetStatusUnknown})
	eq("no targets", statuses("series:990905"), map[string]string{})

	// the counts of a title are the statuses of its targets, each in one
	for _, id := range []string{"series:990901", "series:990909", "series:990907", "series:990908", "series:990906"} {
		row, err := s.TitleRowByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		count := map[string]int{}
		for _, st := range statuses(id) {
			count[st]++
		}
		if count[TargetStatusHeld] != row.Held || count[TargetStatusMissing]+count[TargetStatusFailed] != row.Missing ||
			count[TargetStatusOnTheWay] != row.OnTheWay || count[TargetStatusUpcoming] != row.Upcoming ||
			count[TargetStatusFailed] != row.Failed {
			t.Errorf("%s: statuses count %v, row %+v", id, count, row)
		}
	}
}

// One title as the library lists it: the row of the list, and ErrNotFound for
// a title acquire does not track.
func TestTitleRowByID(t *testing.T) {
	s := migrated(t)
	next := libraryFixture(t, s)
	ctx := context.Background()
	all, err := s.TitlesOverview(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range all {
		got, err := s.TitleRowByID(ctx, want.TitleID)
		if err != nil {
			t.Fatalf("%s: %v", want.TitleID, err)
		}
		if got.Title != want.Title || got.Status != want.Status || got.Episodes != want.Episodes || got.Held != want.Held ||
			got.Missing != want.Missing || got.Failed != want.Failed || got.OnTheWay != want.OnTheWay || got.Upcoming != want.Upcoming ||
			!slices.Equal(got.SeasonsMissing, want.SeasonsMissing) || got.Runs != want.Runs || got.Followed != want.Followed {
			t.Errorf("%s: %+v, the list has %+v", want.TitleID, got, want)
		}
	}
	h, _ := s.TitleRowByID(ctx, "series:990901")
	if h.NextAirAt == nil || !h.NextAirAt.Equal(next) {
		t.Errorf("next air %v, want %v", h.NextAirAt, next)
	}
	if _, err := s.TitleRowByID(ctx, "series:1"); !errors.Is(err, ErrNotFound) {
		t.Errorf("a title not tracked: %v, want ErrNotFound", err)
	}
}

// The newest grabs of a title, the newest first, and how far the downloads
// under way for its targets have come: of a grab still grabbed only.
func TestTitleGrabsAndProgress(t *testing.T) {
	s := migrated(t)
	libraryFixture(t, s)
	ctx := context.Background()
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := s.pool.Exec(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	e1, e2 := "series:990901:s02e001", "series:990901:s02e002"
	exec(`INSERT INTO target_grabs (id, title_id, target_ids, state, release_title, via, created_at)
	      VALUES ('tg_old', 'series:990901', ARRAY[$1], 'failed', 'Old.Release', 'sweep', now() - interval '2 days'),
	             ('tg_new', 'series:990901', ARRAY[$1,$2], 'grabbed', 'New.Pack', 'missing', now() - interval '1 hour'),
	             ('tg_other', 'series:990908', ARRAY['series:990908:s03e002'], 'grabbed', 'Other', 'missing', now())`, e1, e2)
	exec(`INSERT INTO downloads (adapter, client_job_id, wanted_id, state, progress_pct, started_at)
	      VALUES ('c1', 'j1', 'tg_new', 'downloading', 41.6, now()),
	             ('c1', 'j2', 'tg_old', 'downloading', 99, now()),
	             ('c1', 'j3', 'tg_other', 'downloading', 7, now())`)

	grabs, err := s.TitleGrabs(ctx, "series:990901")
	if err != nil || len(grabs) != 2 || grabs[0].ID != "tg_new" || grabs[1].ID != "tg_old" {
		t.Fatalf("grabs %+v, %v; want tg_new then tg_old, none of another title", grabs, err)
	}
	progress, err := s.TitleDownloadProgress(ctx, "series:990901")
	if err != nil {
		t.Fatal(err)
	}
	// the pack's download counts for both targets; tg_old's grab failed
	if len(progress) != 2 || progress[e1] != 41.6 || progress[e2] != 41.6 {
		t.Errorf("progress %v, want 41.6 for %s and %s", progress, e1, e2)
	}
}

// A download of a target grab names the title it is bound to, so its row can
// open the title's page; a request's download names none.
func TestDownloadsNameTheirTitle(t *testing.T) {
	s := migrated(t)
	libraryFixture(t, s)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO target_grabs (id, title_id, target_ids, state) VALUES ('tg_x', 'series:990901', ARRAY['series:990901:s02e001'], 'grabbed')`,
		`INSERT INTO downloads (adapter, client_job_id, wanted_id, state) VALUES ('c1', 'j1', 'tg_x', 'downloading'), ('c1', 'j2', 'w_request', 'downloading'),
		        ('c1', 'j3', 'tg_gone', 'completed'), ('c1', 'j4', NULL, 'queued')`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := s.ListDownloads(ctx, 10)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, d := range rows {
		got[d.ClientJobID] = d.TitleID
	}
	if len(got) != 4 || got["j1"] != "series:990901" || got["j2"] != "" || got["j3"] != "" || got["j4"] != "" {
		t.Errorf("titles of downloads: %v", got)
	}
}

// A season none of whose targets is monitored reads "not monitored", not
// "complete" with nothing held; one with some monitored and some not reads by
// the monitored ones, as a title does.
func TestTitleSeasonsOfTargetsNotMonitored(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	const id = "series:990931"
	if err := s.UpsertTitle(ctx, Title{TMDBID: 990931, Kind: "series", Title: "Tin Orchard", SortTitle: "tin orchard", Year: 2020, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	target := func(season, ep int, monitored bool, state string) {
		t.Helper()
		sp, e := season, ep
		tid := TargetID(id, &sp, &e)
		if err := s.UpsertTarget(ctx, Target{ID: tid, TitleID: id, Kind: "episode", SeasonNumber: &sp, EpisodeNumber: &e, Monitored: monitored, State: "wanted"}); err != nil {
			t.Fatal(err)
		}
		at := time.Now().AddDate(0, 0, -10-ep)
		if err := s.SetAirWindow(ctx, tid, &at, 0); err != nil {
			t.Fatal(err)
		}
		if state == "held" {
			if err := s.ApplyHolding(ctx, tid, "item-"+tid, "rel", "default", "grab", map[string]any{}, 100); err != nil {
				t.Fatal(err)
			}
		}
	}
	target(1, 1, false, "wanted") // season 1: none monitored, aired
	target(1, 2, false, "wanted")
	target(2, 1, true, "held") // season 2: one held, one not monitored
	target(2, 2, false, "wanted")
	target(3, 1, true, "wanted") // season 3: one missing, one not monitored
	target(3, 2, false, "wanted")
	knownHoldings(t, s, id)

	got, err := s.TitleSeasons(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	status := map[int]string{}
	for _, r := range got {
		status[r.Season] = r.Status
	}
	want := map[int]string{1: TitleNotMonitored, 2: TitleComplete, 3: TitleMissing}
	if len(status) != 3 || status[1] != want[1] || status[2] != want[2] || status[3] != want[3] {
		t.Errorf("seasons %v, want %v", status, want)
	}
	// its counts are what they were: none held, none missing
	for _, r := range got {
		if r.Season == 1 && (r.Episodes != 2 || r.Held != 0 || r.Missing != 0) {
			t.Errorf("season 1: %+v", r)
		}
	}
}
