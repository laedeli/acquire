package app

import (
	"context"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// An aired episode that is not searched yet says when it will be (#113): the
// moment openAt gives, by the one function the next episode uses too.

func airedEpisode(day time.Time, hold string) (store.Title, store.Target) {
	title := store.Title{Kind: "series", Monitored: true, Origin: store.OriginRequest, Approved: true,
		ScheduleAt: ptrTime(day), ScheduleVersion: store.ScheduleVersion}
	t := store.Target{ID: "x", Kind: "episode", Monitored: true, State: store.TargetWanted, AirDate: &day, WindowAt: &day, ScheduleHold: hold}
	return title, t
}

func TestAnAiredEpisodeInsideTheDelayIsSearchedFromWhenItOpens(t *testing.T) {
	day := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	pol := SearchSettings{AutoGrab: true, AirTimes: AirTimesTVmaze, AirDelayHours: 30, AirDelayAfterAirstampMinutes: 60}
	title, target := airedEpisode(day, "")

	// the day after its air day at 02:00: aired, and 30 hours from its day are not over
	now := day.Add(26 * time.Hour)
	got := grabOpensAt(title, target, true, pol, now)
	if got == nil || !got.Equal(openAt(title, target, pol)) || !got.Equal(day.Add(30*time.Hour)) {
		t.Fatalf("inside the delay: %v, want openAt %v", got, day.Add(30*time.Hour))
	}

	// the moment has passed: it is searched, not waiting
	if got := grabOpensAt(title, target, true, pol, day.Add(30*time.Hour)); got != nil {
		t.Errorf("at the moment: %v", got)
	}
	if got := grabOpensAt(title, target, true, pol, day.Add(48*time.Hour)); got != nil {
		t.Errorf("past the delay: %v", got)
	}

	// no automatic grab takes it
	if got := grabOpensAt(title, target, false, pol, now); got != nil {
		t.Errorf("automatic grabs off: %v", got)
	}
	_, held := airedEpisode(day, "held for the source")
	if got := grabOpensAt(title, held, true, pol, now); got != nil {
		t.Errorf("held for the schedule: %v", got)
	}
	waiting := title
	waiting.ScheduleAt = nil
	if got := grabOpensAt(waiting, target, true, pol, now); got != nil {
		t.Errorf("waiting for the air times: %v", got)
	}
	noWindow := target
	noWindow.WindowAt = nil
	if got := grabOpensAt(title, noWindow, true, pol, now); got != nil {
		t.Errorf("no window: %v", got)
	}
}

// the condition for a title no request speaks for: one expression for every place
func TestAutomaticGrabsForATitleAreOnWhereAGrabWouldTakeIt(t *testing.T) {
	title, _ := airedEpisode(time.Now(), "")
	on, off := SearchSettings{AutoGrab: true}, SearchSettings{}
	if !autoGrabsFor(title, on) || autoGrabsFor(title, off) {
		t.Error("the policy does not decide")
	}
	awaiting := title
	awaiting.Approved = false
	if autoGrabsFor(awaiting, on) {
		t.Error("a title awaiting approval is grabbed")
	}
}

// only rows that can still be inside the delay are read, in one batch
func TestOnlyWantedEpisodesInsideTheReachAreReadForTheirSearchStart(t *testing.T) {
	now := time.Date(2026, 12, 20, 2, 0, 0, 0, time.UTC)
	pol := SearchSettings{AutoGrab: true, AirDelayHours: 30}
	row := func(id, kind, state string, ago time.Duration) store.MissingRow {
		w := now.Add(-ago)
		return store.MissingRow{TargetID: id, TitleID: "t-" + id, Kind: kind, State: state, WindowAt: &w}
	}
	rows := []store.MissingRow{
		row("yesterday", "episode", store.TargetWanted, 26*time.Hour),
		row("old", "episode", store.TargetWanted, 400*time.Hour),
		row("grabbed", "episode", store.TargetGrabbed, 26*time.Hour),
		row("movie", "movie", store.TargetWanted, 26*time.Hour),
		{TargetID: "nowindow", TitleID: "t-nowindow", Kind: "episode", State: store.TargetWanted},
	}
	targets, titles := searchWaiters(rows, now, pol)
	if len(targets) != 1 || targets[0] != "yesterday" || len(titles) != 1 || titles[0] != "t-yesterday" {
		t.Errorf("read: %v %v", targets, titles)
	}
	if reach := searchWaitReach(pol); reach < MaxAirDelayHours*time.Hour {
		t.Errorf("reach %v is shorter than the longest delay", reach)
	}
}

// the series page's rows: an episode that is missing carries the moment, others do not
func TestTheSeriesPageSaysWhenAMissingEpisodeIsSearchedFrom(t *testing.T) {
	day := time.Date(2026, 12, 19, 0, 0, 0, 0, time.UTC)
	pol := SearchSettings{AutoGrab: true, AirDelayHours: 30}
	title, target := airedEpisode(day, "")
	now := day.Add(26 * time.Hour)
	start := func(t store.Target) *time.Time { return grabOpensAt(title, t, true, pol, now) }

	held := target
	held.ID, held.State = "held", store.TargetHeld
	rows := []store.TargetRow{
		{Target: target, Status: store.TargetStatusMissing},
		{Target: held, Status: store.TargetStatusHeld},
	}
	got := trackedTargets(rows, nil, nil, start)
	if got[0].SearchedFrom == nil || !got[0].SearchedFrom.Equal(day.Add(30*time.Hour)) {
		t.Errorf("missing episode: %v", got[0].SearchedFrom)
	}
	if got[1].SearchedFrom != nil {
		t.Errorf("held episode: %v", got[1].SearchedFrom)
	}
	if got := trackedTargets(rows, nil, nil, nil); got[0].SearchedFrom != nil {
		t.Errorf("title not read: %v", got[0].SearchedFrom)
	}
}

// With a database: the list gives a row inside the delay its moment, and reads
// the targets and titles of the rows that can be inside it in one batch.
func TestTheMissingListSaysWhenAnAiredEpisodeIsSearchedFrom(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	r.tmdb.set(func(f *fakeTMDB) { f.series[990001] = sevenHarbours() })
	if _, _, err := r.svc.Request(ctx, store.Wanted{TMDBID: 990001, MediaType: "tv", Title: "Example Saga: Seven Harbours", Year: 2026,
		Status: "fulfilled", TitleID: "series:1"}, asAdmin("user-1")); err != nil {
		t.Fatal(err)
	}
	r.settle(t, false)
	if _, err := r.svc.SaveSearchSettings(ctx, SearchSettings{PreferProtocol: "usenet", MaxConcurrentGrabs: 1, AutoGrab: true, AirDelayHours: 30}, 0, "test"); err != nil {
		t.Fatal(err)
	}
	today := *day(0)
	now := today.Add(2 * time.Hour)
	r.svc.now = func() time.Time { return now }
	// episode 7 aired yesterday (its search opens today 06:00); episode 8 two days ago (opened yesterday 06:00)
	for ep, d := range map[int]time.Time{7: today.AddDate(0, 0, -1), 8: today.AddDate(0, 0, -2)} {
		sqlExec(t, `UPDATE acquisition_targets SET air_date = $2::timestamptz::date, air_window_opens_at = $2::timestamptz WHERE title_id = 'series:990001' AND season_number = 1 AND episode_number = $1`, ep, d)
	}

	rows, err := r.svc.Missing(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[int]*time.Time{}
	for _, m := range rows {
		if m.Season != nil && *m.Season == 1 && m.Episode != nil {
			seen[*m.Episode] = m.SearchedFrom
		}
	}
	if at := seen[7]; at == nil || !at.Equal(today.Add(6*time.Hour)) {
		t.Errorf("inside the delay: %v", at)
	}
	for _, ep := range []int{1, 4, 8, 9} {
		if seen[ep] != nil {
			t.Errorf("episode %d, past the delay: %v", ep, seen[ep])
		}
	}
	targets, _ := searchWaiters(rows, now, r.svc.grabPolicy(ctx))
	// episodes 4 to 9 aired within the reach (240 hours); episodes 1 to 3 and the special did not
	if len(targets) != 6 || len(targets) >= len(rows) {
		t.Errorf("rows read for their start: %d, want 6 of the list's %d", len(targets), len(rows))
	}
	byID, titles, err := r.svc.st.TargetsAndTitles(ctx, targets, []string{"series:990001"})
	if err != nil || len(byID) != 6 || len(titles) != 1 {
		t.Errorf("the batch: %d targets, %d titles, %v", len(byID), len(titles), err)
	}
}
