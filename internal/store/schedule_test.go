package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/laedeli/acquire/internal/zones"
)

// scheduleSeries is a followed series with two episodes, E01 two days ago,
// E02 in five, read at TMDB.
func scheduleSeries(t *testing.T, s *Store, airTimes bool) Title {
	t.Helper()
	ctx := context.Background()
	ti := approvedFollow(t, s, Title{TMDBID: 990881, Kind: "series", Title: "Example Night Show"})
	if _, err := s.ApplySeriesInventory(ctx, ti.ID, SeriesRead{Status: "Returning Series", Running: true, Seasons: map[int]int{1: 2},
		Read: []int{1}, AirTimes: airTimes, Episodes: []EpisodeRead{{TMDBID: 901, Season: 1, Episode: 1, AirDate: day(-2)},
			{TMDBID: 902, Season: 1, Episode: 2, AirDate: day(5)}}}); err != nil {
		t.Fatal(err)
	}
	return ti
}

func at(d *time.Time, h time.Duration) *time.Time {
	v := d.Add(h)
	return &v
}

// A read of the schedule source writes what it made of each episode: the
// moment it airs, estimated or not, the source's later day, the episode it
// took, a hold said on the target while it lasts; an episode it names
// nothing of keeps nothing of the source's, and one whose day TMDB changed
// since the read saw it is not written. The series counts as read by these
// rules.
func TestApplyingWhatAReadMadeOfEachEpisode(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	ti := scheduleSeries(t, s, true)
	one, two := ti.ID+":s01e001", ti.ID+":s01e002"
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast, Country: "US", Targets: []ScheduledTarget{
		{TargetID: one, AirDate: day(-2), EpisodeID: 11, Stamp: at(day(-2), 25*time.Hour), Runtime: 60},
		{TargetID: two, AirDate: day(5), EpisodeID: 12, Hold: "held for a reason"},
	}}); err != nil {
		t.Fatal(err)
	}
	a, _ := s.GetTarget(ctx, one)
	b, _ := s.GetTarget(ctx, two)
	got, _ := s.TitleByID(ctx, ti.ID)
	if a.AirStamp == nil || a.ScheduleEpisodeID != 11 || a.AirRuntime != 60 || a.ScheduleHold != "" || got.ScheduleVersion != ScheduleVersion {
		t.Errorf("E01: %+v; the title's version %d", a, got.ScheduleVersion)
	}
	if b.ScheduleHold != "held for a reason" || b.Detail != "held for a reason" || b.AirStamp != nil || b.ScheduleEpisodeID != 12 {
		t.Errorf("E02 held: %+v", b)
	}
	// The next read: E01 estimated on TVmaze's later day, E02 not held any
	// more; nothing said of a third.
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast, Targets: []ScheduledTarget{
		{TargetID: one, AirDate: day(-2), EpisodeID: 11, Stamp: at(day(5), 25*time.Hour), Estimated: true, Day: day(5)},
		{TargetID: two, AirDate: day(5), EpisodeID: 12},
	}}); err != nil {
		t.Fatal(err)
	}
	a, _ = s.GetTarget(ctx, one)
	b, _ = s.GetTarget(ctx, two)
	if !a.AirStampEstimated || a.ScheduleDay == nil || !a.ScheduleDay.Equal(*day(5)) || a.AirRuntime != 0 {
		t.Errorf("E01 estimated on the later day: %+v", a)
	}
	if b.ScheduleHold != "" || b.Detail != "" {
		t.Errorf("E02 no longer held: %+v", b)
	}
	// A read that saw E01 on a day TMDB has moved since writes nothing of it;
	// one that names E02 no more takes everything of the source's off it.
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast, Targets: []ScheduledTarget{
		{TargetID: one, AirDate: day(-3), EpisodeID: 99, Hold: "stale"},
	}}); err != nil {
		t.Fatal(err)
	}
	a, _ = s.GetTarget(ctx, one)
	b, _ = s.GetTarget(ctx, two)
	if a.ScheduleEpisodeID != 11 || a.ScheduleHold != "" {
		t.Errorf("E01 written from a read of another day: %+v", a)
	}
	if b.ScheduleEpisodeID != 0 || b.AirStamp != nil {
		t.Errorf("E02 named no more: %+v", b)
	}
}

// TMDB moving an episode's day: an air time of the source's not more than a
// day before TMDB's new day stays, one more than a day before — or estimated
// for the old day — goes, the source's later day goes; with air times used,
// the episode is held, saying so, until the source is read again. Another
// episode at its numbers — TMDB's id of it changed — forgets the source's
// episode taken for it.
func TestTMDBMovingAnEpisodeHoldsItForTVmaze(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	ti := scheduleSeries(t, s, true)
	one, two := ti.ID+":s01e001", ti.ID+":s01e002"
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast, Targets: []ScheduledTarget{
		{TargetID: one, AirDate: day(-2), EpisodeID: 11, Stamp: at(day(4), 25*time.Hour), Day: day(4)},
		{TargetID: two, AirDate: day(5), EpisodeID: 12, Stamp: at(day(5), 25*time.Hour), Estimated: true},
	}}); err != nil {
		t.Fatal(err)
	}
	// TMDB catches up with E01 (now on day 4, the day of its air time) and
	// moves E02 by a day; E02 is another episode now (TMDB id 903).
	if _, err := s.ApplySeriesInventory(ctx, ti.ID, SeriesRead{Status: "Returning Series", Running: true, Seasons: map[int]int{1: 2},
		Read: []int{1}, AirTimes: true, Episodes: []EpisodeRead{{TMDBID: 901, Season: 1, Episode: 1, AirDate: day(4)},
			{TMDBID: 903, Season: 1, Episode: 2, AirDate: day(6)}}}); err != nil {
		t.Fatal(err)
	}
	a, _ := s.GetTarget(ctx, one)
	b, _ := s.GetTarget(ctx, two)
	if a.AirStamp == nil || a.ScheduleDay != nil || a.ScheduleHold != ScheduleMovedHold || a.Detail != ScheduleMovedHold {
		t.Errorf("E01, TMDB caught up: %+v", a)
	}
	if b.AirStamp != nil || b.AirStampEstimated || b.ScheduleHold != ScheduleMovedHold || b.ScheduleEpisodeID != 0 {
		t.Errorf("E02 moved, another episode: %+v", b)
	}
	// TMDB moves E01 to day 9, five days after its air time: the air time
	// goes.
	if _, err := s.ApplySeriesInventory(ctx, ti.ID, SeriesRead{Status: "Returning Series", Running: true, Seasons: map[int]int{1: 2},
		Read: []int{1}, AirTimes: true, Episodes: []EpisodeRead{{TMDBID: 901, Season: 1, Episode: 1, AirDate: day(9)},
			{TMDBID: 903, Season: 1, Episode: 2, AirDate: day(6)}}}); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.GetTarget(ctx, one); a.AirStamp != nil || a.AirRuntime != 0 {
		t.Errorf("E01 moved after its air time: %+v", a)
	}

	// Air times not used: nothing is held.
	s2 := migrated(t)
	ti2 := scheduleSeries(t, s2, false)
	if _, err := s2.ApplySchedule(ctx, ti2.ID, ScheduledShow{ID: 501, Targets: []ScheduledTarget{{TargetID: ti2.ID + ":s01e001", AirDate: day(-2)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s2.ApplySeriesInventory(ctx, ti2.ID, SeriesRead{Status: "Returning Series", Running: true, Seasons: map[int]int{1: 2},
		Read: []int{1}, Episodes: []EpisodeRead{{TMDBID: 901, Season: 1, Episode: 1, AirDate: day(-1)},
			{TMDBID: 902, Season: 1, Episode: 2, AirDate: day(5)}}}); err != nil {
		t.Fatal(err)
	}
	if a, _ := s2.GetTarget(ctx, ti2.ID+":s01e001"); a.ScheduleHold != "" {
		t.Errorf("held with air times off: %+v", a)
	}
}

// A series the source does not know any more is told by its days: nothing
// of it is held for the source, no hour estimated stays; the air times the
// source gave stay. Of another show behind its id, nothing stays.
func TestASeriesTheSourceDoesNotKnow(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	ti := scheduleSeries(t, s, true)
	one, two := ti.ID+":s01e001", ti.ID+":s01e002"
	apply := func() {
		t.Helper()
		if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast, Targets: []ScheduledTarget{
			{TargetID: one, AirDate: day(-2), EpisodeID: 11, Stamp: at(day(-2), 25*time.Hour)},
			{TargetID: two, AirDate: day(5), EpisodeID: 12, Stamp: at(day(5), 25*time.Hour), Estimated: true, Hold: ""},
		}}); err != nil {
			t.Fatal(err)
		}
	}
	apply()
	if err := s.ScheduleFailed(ctx, ti.ID, AirTimesError{Code: AirTimesUnknownSeries}, "TVmaze does not know it", ScheduleUnknown); err != nil {
		t.Fatal(err)
	}
	a, _ := s.GetTarget(ctx, one)
	b, _ := s.GetTarget(ctx, two)
	got, _ := s.TitleByID(ctx, ti.ID)
	if a.AirStamp == nil || b.AirStamp != nil || got.ScheduleID != 0 || got.ScheduleVersion != ScheduleVersion || got.ScheduleAt == nil {
		t.Errorf("unknown: E01 %+v, E02 %+v, %+v", a, b, got)
	}
	apply()
	if err := s.ScheduleFailed(ctx, ti.ID, AirTimesError{Code: AirTimesOtherSeries, MatchedSeries: "Another Show"}, "another show", ScheduleOtherShow); err != nil {
		t.Fatal(err)
	}
	if a, _ := s.GetTarget(ctx, one); a.AirStamp != nil || a.ScheduleEpisodeID != 0 {
		t.Errorf("another show: %+v", a)
	}
	// TVmaze down: nothing changes, and a series never read stays so.
	if err := s.ScheduleFailed(ctx, ti.ID, AirTimesError{Code: AirTimesNoAnswer, Text: "HTTP 503"}, "TVmaze did not answer", ScheduleDown); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.TitleByID(ctx, ti.ID); got.ScheduleError != "TVmaze did not answer" || got.ScheduleAt == nil {
		t.Errorf("down: %+v", got)
	}
}

// streamedSeries is a followed series read at TMDB, from countries, with an
// episode dated yesterday and one tomorrow, whose air times the source read
// as kind, from country — none of them to the minute — and whose holdings
// are known.
func streamedSeries(t *testing.T, s *Store, tmdb int64, kind, country string, countries ...string) Title {
	t.Helper()
	ctx := context.Background()
	ti := approvedFollow(t, s, Title{TMDBID: tmdb, Kind: "series", Title: fmt.Sprintf("Example Stream %d", tmdb)})
	if _, err := s.ApplySeriesInventory(ctx, ti.ID, SeriesRead{Status: "Returning Series", Running: true, Seasons: map[int]int{1: 2},
		Read: []int{1}, AirTimes: true, Countries: countries, Episodes: []EpisodeRead{{TMDBID: tmdb*10 + 1, Season: 1, Episode: 1, AirDate: day(-1)},
			{TMDBID: tmdb*10 + 2, Season: 1, Episode: 2, AirDate: day(1)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: tmdb, Kind: kind, Country: country, Targets: []ScheduledTarget{
		{TargetID: ti.ID + ":s01e001", AirDate: day(-1)}, {TargetID: ti.ID + ":s01e002", AirDate: day(1)}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplySeriesHoldings(ctx, ti.ID, "", "default", nil); err != nil {
		t.Fatal(err)
	}
	return ti
}

// An episode of a series streamed that the source dates to the day alone
// opens to an automatic grab the delay after its air time — StampDelay —
// after most streaming services of its country put it out: 03:00 in New York
// on its day, in the United States — the country of its service, else the
// first TMDB names —, whatever the air delay; on the source's day when that
// is later than TMDB's, and not before a window that opens later. One
// streamed from a country without such an hour, a broadcast, and any with air
// times off wait the air delay after the day. The hour the SQL writes is
// zones.UsualDrop's on every day of two years, the turns of the clocks among
// them.
func TestAStreamedEpisodeOpensAtItsDrop(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	streamedSeries(t, s, 990891, ScheduleStreaming, "US")
	streamedSeries(t, s, 990892, ScheduleStreaming, "", "US", "GB") // a service everywhere, a series from the US
	streamedSeries(t, s, 990893, ScheduleStreaming, "DE", "DE")
	streamedSeries(t, s, 990894, ScheduleBroadcast, "US", "US")
	streamedSeries(t, s, 990895, ScheduleStreaming, "") // no country at all
	// Dated yesterday by TMDB: the source's day tomorrow; a window that opens
	// in an hour.
	streamedSeries(t, s, 990896, ScheduleStreaming, "US")
	streamedSeries(t, s, 990897, ScheduleStreaming, "US")
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET schedule_day = air_date + 2 WHERE id = 'series:990896:s01e001'`); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET air_window_opens_at = now() + interval '1 hour' WHERE id = 'series:990897:s01e001'`); err != nil {
		t.Fatal(err)
	}
	due := func(o DueOrder) string {
		t.Helper()
		ts, err := s.DueTargetsBy(ctx, 20, o)
		if err != nil {
			t.Fatal(err)
		}
		var ids []string
		for _, x := range ts {
			ids = append(ids, x.ID)
		}
		sort.Strings(ids)
		return strings.Join(ids, " ")
	}
	// A week's air delay: by its day, nothing dated yesterday is open.
	week := DueOrder{AirDelay: 7 * 24 * time.Hour, StampDelay: time.Hour, Stamps: true}
	if got := due(week); got != "series:990891:s01e001 series:990892:s01e001" {
		t.Errorf("streamed from the US, opened an hour after 03:00 in New York on its day: %s", got)
	}
	if eps, _, err := s.WantedForFeeds(ctx, FeedsWant{All: true, DueOrder: week}); err != nil || eps != 2 {
		t.Errorf("the feeds: %d %v", eps, err)
	}
	off := week
	off.Stamps = false
	if got := due(off); got != "" {
		t.Errorf("air times off: %s", got)
	}
	if got := due(DueOrder{StampDelay: time.Hour, Stamps: true}); got != "series:990891:s01e001 series:990892:s01e001 series:990893:s01e001 "+
		"series:990894:s01e001 series:990895:s01e001" {
		t.Errorf("without an air delay: %s", got)
	}

	for _, tc := range []struct {
		country string
		origin  []string
		want    string
	}{
		{"US", nil, "US"}, {" us ", nil, "US"}, {"", []string{"US", "GB"}, "US"}, {"", []string{"GB", "US"}, ""}, {"DE", []string{"US"}, ""}, {"", nil, ""},
	} {
		rows, err := s.pool.Query(ctx, `SELECT d::date, `+usualDropSQL(`d::date`)+`
		      FROM generate_series('2026-01-01'::date, '2027-12-31'::date, interval '1 day') AS d,
		           (SELECT $1::text AS schedule_country, $2::text[] AS origin_country) t`, tc.country, nonNil(tc.origin))
		if err != nil {
			t.Fatal(err)
		}
		n := 0
		for rows.Next() {
			var on time.Time
			var got *time.Time
			if err := rows.Scan(&on, &got); err != nil {
				t.Fatal(err)
			}
			n++
			want, _, ok := zones.UsualDrop(on, tc.want)
			if ok != (got != nil) || (ok && !got.Equal(want)) {
				t.Errorf("%q %v on %s: %v, want %v (%v)", tc.country, tc.origin, on.Format("2006-01-02"), got, want, ok)
			}
		}
		rows.Close()
		if n != 730 {
			t.Errorf("%q %v: %d days", tc.country, tc.origin, n)
		}
	}
}

// A release the newest releases saw before its target's window opened makes
// the target due once it opens — one searched before and due later, at its
// opening, its misses kept — and it is taken once then: claimed for one
// search, due again ten minutes on, by two claims at once neither twice nor by
// both; the sweep's due targets and the retries' are never such a target,
// claimed or not. A target in flight, or reserved by a grab, is not marked; a
// search records its outcome over the mark.
func TestATargetSeenBeforeItsWindowIsTakenOnce(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	ti := streamedSeries(t, s, 990896, ScheduleStreaming, "US")
	one, two := ti.ID+":s01e001", ti.ID+":s01e002"
	o := DueOrder{AirDelay: 7 * 24 * time.Hour, StampDelay: time.Hour, Stamps: true}
	opens := time.Now().Add(time.Hour).Truncate(time.Second)
	if ok, err := s.SeenBeforeWindow(ctx, two, opens, "a release before its window opened"); !ok || err != nil {
		t.Fatalf("marked: %v %v", ok, err)
	}
	tg, _ := s.GetTarget(ctx, two)
	if tg.SearchOutcome != SearchSeen || tg.SearchDetail != "a release before its window opened" || tg.NextSearchAt != nil ||
		tg.LastSearchAt != nil || tg.SearchFailures != 0 {
		t.Errorf("E02 seen, never searched — due once its window opens: %+v", tg)
	}
	// Searched before its window — from the missing view — and due in twelve
	// hours: due when it opens, its miss kept.
	if err := s.RecordSearch(ctx, two, SearchRecord{Outcome: SearchNone, Base: 12 * time.Hour, Max: 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.SeenBeforeWindow(ctx, two, opens, "seen again"); !ok {
		t.Fatal("E02 not marked again")
	}
	if tg, _ := s.GetTarget(ctx, two); tg.SearchOutcome != SearchSeen || tg.NextSearchAt == nil || !tg.NextSearchAt.Equal(opens) ||
		tg.LastSearchAt == nil || tg.SearchFailures != 1 {
		t.Errorf("E02 searched before, seen: %+v", tg)
	}
	// Its window is not open, nor is it due: nothing to take.
	if got, err := s.TakeSeen(ctx, 10, o); err != nil || len(got) != 0 {
		t.Errorf("before its window: %v %v", got, err)
	}
	// E01, open since this morning, was searched before and is due in twelve
	// hours; a release seen of it brings that forward. Neither the sweep's
	// due targets nor the retries' are it — only a claim.
	if err := s.RecordSearch(ctx, one, SearchRecord{Outcome: SearchNone, Base: 12 * time.Hour, Max: 24 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.SeenBeforeWindow(ctx, one, time.Now().Add(-time.Minute), "seen"); !ok {
		t.Fatal("E01 not marked")
	}
	if d, _ := s.DueTargetsBy(ctx, 10, o); len(d) != 0 {
		t.Errorf("due to the sweep: %v", d)
	}
	if d, _ := s.RetryableTargetsBy(ctx, 10, o); len(d) != 0 {
		t.Errorf("due to the retries: %v", d)
	}
	got, err := s.TakeSeen(ctx, 10, o)
	if err != nil || len(got) != 1 || got[0].ID != one || got[0].NextSearchAt == nil {
		t.Fatalf("taken: %+v %v", got, err)
	}
	if lease := time.Until(*got[0].NextSearchAt); lease < 9*time.Minute || lease > 11*time.Minute {
		t.Errorf("claimed for %s, want ten minutes", lease)
	}
	if again, _ := s.TakeSeen(ctx, 10, o); len(again) != 0 {
		t.Errorf("taken twice: %v", again)
	}
	if err := s.RecordSearch(ctx, one, SearchRecord{Outcome: SearchFound, Again: 12 * time.Hour}); err != nil {
		t.Fatal(err)
	}
	if tg, _ := s.GetTarget(ctx, one); tg.SearchOutcome != SearchFound {
		t.Errorf("searched: %+v", tg)
	}
	// Reserved by a grab, or in flight: not marked.
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET reserved_by = 'grab-1' WHERE id = $1`, two); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.SeenBeforeWindow(ctx, two, opens, "seen while reserved"); ok {
		t.Error("a target reserved by a grab marked")
	}
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET reserved_by = '', state = 'grabbed' WHERE id = $1`, two); err != nil {
		t.Fatal(err)
	}
	if ok, _ := s.SeenBeforeWindow(ctx, two, opens, "seen in flight"); ok {
		t.Error("a target in flight marked")
	}
	if tg, _ := s.GetTarget(ctx, two); tg.SearchDetail != "seen again" {
		t.Errorf("E02 marked meanwhile: %q", tg.SearchDetail)
	}

	// Ten due at once, two claims at once: each taken by one.
	var ids []string
	for i := 0; i < 10; i++ {
		x := streamedSeries(t, s, int64(990900+i), ScheduleStreaming, "US")
		ids = append(ids, x.ID+":s01e001")
	}
	for _, id := range ids {
		if ok, _ := s.SeenBeforeWindow(ctx, id, time.Now().Add(-time.Minute), "seen"); !ok {
			t.Fatalf("%s not marked", id)
		}
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	taken := map[string]int{}
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			got, err := s.TakeSeen(ctx, 10, o)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			defer mu.Unlock()
			for _, x := range got {
				taken[x.ID]++
			}
		}()
	}
	wg.Wait()
	if len(taken) != 10 {
		t.Errorf("taken: %v", taken)
	}
	for id, n := range taken {
		if n != 1 {
			t.Errorf("%s taken %d times", id, n)
		}
	}
}

// A claim another run holds, not committed yet, is skipped — neither waited
// for nor taken twice: the claim takes the rest, and once the other commits,
// nothing is left to take.
func TestAClaimInFlightIsSkipped(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	a := streamedSeries(t, s, 991001, ScheduleStreaming, "US")
	b := streamedSeries(t, s, 991002, ScheduleStreaming, "US")
	o := DueOrder{AirDelay: 7 * 24 * time.Hour, StampDelay: time.Hour, Stamps: true}
	for _, id := range []string{a.ID + ":s01e001", b.ID + ":s01e001"} {
		if ok, err := s.SeenBeforeWindow(ctx, id, time.Now().Add(-time.Minute), "seen"); !ok || err != nil {
			t.Fatalf("%s: %v %v", id, ok, err)
		}
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `UPDATE acquisition_targets SET search_backoff_until = now() + interval '10 minutes' WHERE id = $1`, a.ID+":s01e001"); err != nil {
		t.Fatal(err)
	}
	cctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	got, err := s.TakeSeen(cctx, 10, o)
	if err != nil {
		t.Fatalf("waited for the other claim: %v", err)
	}
	if len(got) != 1 || got[0].ID != b.ID+":s01e001" {
		t.Fatalf("taken %+v, want the other alone", got)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if again, _ := s.TakeSeen(ctx, 10, o); len(again) != 0 {
		t.Fatalf("taken twice: %+v", again)
	}
}

// migrateAllBut applies every embedded migration but the one named: an
// install of the release before it.
func migrateAllBut(t *testing.T, pool *pgxpool.Pool, name string) {
	t.Helper()
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".sql" || e.Name() == name {
			continue
		}
		body, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(context.Background(), string(body)); err != nil {
			t.Fatalf("apply %s: %v", e.Name(), err)
		}
	}
}

// 043 over a 0.6.0 install: a series whose air times 0.6.0 read counts as
// read by earlier rules — due first, and nothing of it grabbed on its own
// until it is read again —; what its episodes carry stays; a second boot
// changes nothing.
func TestMigrate043OverA060Install(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	migrateAllBut(t, pool, "043_airtimes.sql")
	if _, err := pool.Exec(ctx, `
		INSERT INTO titles (id, tmdb_id, kind, title, status, monitored, schedule_id, schedule_at)
		VALUES ('series:990882', 990882, 'series', 'Example Show', 'continuing', true, 502, now() - interval '1 hour');
		INSERT INTO acquisition_targets (id, title_id, kind, season_number, episode_number, state, air_date, air_window_opens_at, monitored, air_stamp)
		VALUES ('series:990882:s01e001', 'series:990882', 'episode', 1, 1, 'wanted', current_date, now(), true, now());`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := migrate(ctx, pool); err != nil {
			t.Fatalf("boot %d: %v", i+1, err)
		}
	}
	s := &Store{pool: pool}
	ti, err := s.TitleByID(ctx, "series:990882")
	if err != nil || ti.ScheduleVersion != 0 || ti.ScheduleID != 502 {
		t.Fatalf("the title: %+v %v", ti, err)
	}
	due, _ := s.SchedulesDue(ctx, ScheduleEvery{Running: 5 * time.Hour, Unknown: 7 * 24 * time.Hour, Other: 30 * 24 * time.Hour}, 10, false)
	if len(due) != 1 || due[0].ID != ti.ID {
		t.Errorf("due: %v", due)
	}
	if a, _ := s.AirTimesOfRunning(ctx); a.Pending != 1 || a.Read != 0 {
		t.Errorf("of the series that run: %+v", a)
	}
	if tg, _ := s.GetTarget(ctx, "series:990882:s01e001"); tg.AirStamp == nil || tg.ScheduleHold != "" || tg.AirStampEstimated {
		t.Errorf("the episode: %+v", tg)
	}
}

// 042 over a database where requests follow one title more than once —
// asked at once before the index —: one keeps following it, the approved one
// else the newest, the others follow none, and the index is made; a second
// boot changes nothing. Requests that follow nothing are left as they are.
func TestMigrate042OverRequestsMadeTwice(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	if err := migrate(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DROP INDEX IF EXISTS wanted_follow_uq;
		INSERT INTO wanted_items (id, tmdb_id, media_type, title, status, title_id, approval, requested_at) VALUES
		  ('w_a', 990001, 'series', 'A', 'following', 'series:990001', 'awaiting', now() - interval '3 days'),
		  ('w_b', 990001, 'tv',     'A', 'following', 'series:990001', 'approved', now() - interval '2 days'),
		  ('w_c', 990001, 'series', 'A', 'following', 'series:990001', 'declined', now() - interval '1 day'),
		  ('w_d', 990002, 'movie',  'B', 'pending',   'movie:990002',  'awaiting', now() - interval '2 days'),
		  ('w_e', 990002, 'movie',  'B', 'pending',   'movie:990002',  'awaiting', now() - interval '2 days'),
		  ('w_f', 990003, 'movie',  'C', 'failed',    '',              '',         now()),
		  ('w_g', 990003, 'movie',  'C', 'failed',    '',              '',         now()),
		  ('w_h', NULL,   'movie',  'D', 'pending',   '',              '',         now());`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := migrate(ctx, pool); err != nil {
			t.Fatalf("boot %d over requests made twice: %v", i+1, err)
		}
	}
	rows, err := pool.Query(ctx, `SELECT id, approval FROM wanted_items WHERE title_id <> '' ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	linked := map[string]string{}
	for rows.Next() {
		var id, approval string
		_ = rows.Scan(&id, &approval)
		linked[id] = approval
	}
	rows.Close()
	var idx, all int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM pg_indexes WHERE indexname = 'wanted_follow_uq' AND schemaname = current_schema()`).Scan(&idx)
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM wanted_items`).Scan(&all)
	if len(linked) != 2 || linked["w_b"] != ApprovalApproved || linked["w_e"] != ApprovalAwaiting || idx != 1 || all != 8 {
		t.Errorf("following after: %v (index %d, %d requests)", linked, idx, all)
	}
}

// Of an approval and a decline at once, one is taken and the other refused,
// round after round.
func TestOneDecisionAtOnce(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	for round := 0; round < 20; round++ {
		id := "w_race"
		if _, err := s.pool.Exec(ctx, `DELETE FROM wanted_items WHERE id = $1;`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := s.pool.Exec(ctx, `INSERT INTO wanted_items (id, tmdb_id, media_type, title, status, title_id, approval)
			VALUES ($1, 990009, 'series', 'X', 'following', 'series:990009', 'awaiting')`, id); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, to := range []string{ApprovalApproved, ApprovalDeclined} {
			wg.Add(1)
			go func(i int, to string) {
				defer wg.Done()
				errs[i] = s.DecideWanted(ctx, id, ApprovalAwaiting, to, "admin")
			}(i, to)
		}
		wg.Wait()
		taken := 0
		for _, err := range errs {
			if err == nil {
				taken++
			} else if !errors.Is(err, ErrDecided) {
				t.Fatalf("round %d: %v", round, err)
			}
		}
		if taken != 1 {
			t.Fatalf("round %d: %d decisions taken (%v)", round, taken, errs)
		}
	}
}
