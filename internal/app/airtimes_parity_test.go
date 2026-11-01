package app

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/zones"
)

// The feeds tell in Go (autoOpen, openAt) when an automatic grab may take an
// episode, the sweep in SQL (store.AutoOpenAt): the two agree to the second —
// closed a second before Go's moment, as Go is then, open at it — of a series
// broadcast or streamed, by a service of the United States, of a country
// without a drop hour or of none; on the days around each turn of the clocks
// in every drop rule's zone, and at a year's end; with the source's day later
// or earlier than TMDB's, a window that opens later, an air time, a hold, air
// times not read yet; with air times on and off, and the delays at 0 or not.
func TestTheFeedsAndTheSweepOpenAnEpisodeAtTheSameMoment(t *testing.T) {
	r := newFollowRig(t)
	ctx := context.Background()
	st := r.svc.st

	var days []time.Time
	for _, rule := range zones.DropRules() {
		loc, err := time.LoadLocation(rule.Zone)
		if err != nil {
			t.Fatal(err)
		}
		turns := clockTurns(loc, 2026, 2027)
		if len(turns) == 0 {
			t.Fatalf("%s turns no clocks", rule.Zone)
		}
		for _, turn := range turns {
			days = append(days, turn.AddDate(0, 0, -1), turn, turn.AddDate(0, 0, 1))
		}
	}
	days = append(days, time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC), time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC))

	type shape struct {
		kind, country string
		origin        []string
		read          bool
	}
	shapes := []shape{{kind: store.ScheduleStreaming, country: "US", read: true}}
	for _, kind := range []string{store.ScheduleStreaming, store.ScheduleBroadcast} {
		for _, w := range []struct {
			country string
			origin  []string
		}{{" us ", nil}, {"", []string{"US", "GB"}}, {"", []string{"GB", "US"}}, {"DE", []string{"US"}}, {"", nil}} {
			shapes = append(shapes, shape{kind: kind, country: w.country, origin: w.origin, read: true})
		}
	}
	shapes = append(shapes, shape{kind: store.ScheduleBroadcast, country: "US", read: true}, shape{kind: store.ScheduleStreaming, country: "US"})

	var ids []string
	var titles []store.Title
	var targets []store.Target
	for i, sh := range shapes {
		id := fmt.Sprintf("series:%d", 870001+i)
		if err := st.UpsertTitle(ctx, store.Title{ID: id, TMDBID: int64(870001 + i), Kind: "series", Title: fmt.Sprintf("Example Parity %d", i),
			Monitored: true, SeriesType: "standard"}); err != nil {
			t.Fatal(err)
		}
		origin := append([]string{}, sh.origin...)
		sqlExec(t, `UPDATE titles SET schedule_kind = $2, schedule_country = $3, origin_country = $4,
		              schedule_at = CASE WHEN $5 THEN now() END, schedule_version = $6, holdings_at = now() WHERE id = $1`,
			id, sh.kind, sh.country, origin, sh.read, store.ScheduleVersion)
		var tids, sdays, holds []string
		var numbers, graces []int
		var airs []string
		var stamps []*time.Time
		n := 0
		for di, d := range days {
			for _, sd := range []int{0, 1, 2, -1} {
				for _, grace := range []int{0, 30} {
					for _, stamped := range []bool{false, true} {
						for _, held := range []bool{false, true} {
							if held && (sd != 0 || grace != 0 || stamped || di > 1) {
								continue
							}
							n++
							tids, numbers, graces = append(tids, fmt.Sprintf("%s:s01e%03d", id, n)), append(numbers, n), append(graces, grace)
							airs = append(airs, d.Format("2006-01-02"))
							sday := ""
							if sd != 0 {
								sday = d.AddDate(0, 0, sd).Format("2006-01-02")
							}
							sdays = append(sdays, sday)
							var stamp *time.Time
							if stamped {
								s := d.Add(12 * time.Hour)
								stamp = &s
							}
							stamps = append(stamps, stamp)
							hold := ""
							if held {
								hold = "held for the source"
							}
							holds = append(holds, hold)
						}
					}
				}
			}
		}
		sqlExec(t, `INSERT INTO acquisition_targets (id, title_id, kind, season_number, episode_number, air_date, monitored, state,
		              air_window_opens_at, schedule_day, air_stamp, air_runtime, schedule_hold)
		            SELECT x.id, $1, 'episode', 1, x.n, x.d::date, true, 'wanted', x.d::date::timestamp AT TIME ZONE 'UTC' + make_interval(hours => x.g),
		                   NULLIF(x.sd, '')::date, x.st, 45, x.h
		              FROM unnest($2::text[], $3::int[], $4::text[], $5::int[], $6::text[], $7::timestamptz[], $8::text[]) AS x(id, n, d, g, sd, st, h)`,
			id, tids, numbers, airs, graces, sdays, stamps, holds)
		ti, err := st.TitleByID(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		ts, err := st.TitleTargets(ctx, id)
		if err != nil || len(ts) != n {
			t.Fatalf("%s: %d of %d targets read: %v", id, len(ts), n, err)
		}
		for _, x := range ts {
			ids, titles, targets = append(ids, x.ID), append(titles, ti), append(targets, x)
		}
	}

	compared, byDrop, mismatched := 0, 0, 0
	for _, on := range []bool{true, false} {
		for _, stampDelay := range []int{0, 60, 1440} {
			for _, airDelay := range []int{0, 30} {
				pol := SearchSettings{AirTimes: AirTimesTVmaze, AirDelayAfterAirstampMinutes: stampDelay, AirDelayHours: airDelay}
				if !on {
					pol.AirTimes = AirTimesOff
				}
				for _, before := range []time.Duration{time.Second, 0} {
					ats := make([]time.Time, len(targets))
					for i := range targets {
						ats[i] = openAt(titles[i], targets[i], pol).Add(-before)
					}
					sql, err := st.AutoOpenAt(ctx, ids, ats, pol.dueOrder())
					if err != nil {
						t.Fatal(err)
					}
					for i := range targets {
						compared++
						if day, country, ok := streamedDay(titles[i], targets[i], pol.exactAirTimes()); ok {
							if _, _, ok := zones.UsualDrop(day, country); ok {
								byDrop++
							}
						}
						if goOpen := autoOpen(titles[i], targets[i], ats[i], pol); goOpen != sql[i] {
							mismatched++
							if mismatched <= 15 {
								x := targets[i]
								t.Errorf("%s (%q from %q, origin %v; day %s, the source's %v, window %s, stamp %v, hold %q) %+v at %s: Go %v, SQL %v",
									x.ID, titles[i].ScheduleKind, titles[i].ScheduleCountry, titles[i].Countries, x.AirDate.Format("2006-01-02"), x.ScheduleDay,
									x.WindowAt.UTC().Format(time.RFC3339), x.AirStamp, x.ScheduleHold, pol, ats[i].UTC().Format(time.RFC3339), goOpen, sql[i])
							}
						}
					}
				}
			}
		}
	}
	t.Logf("%d moments compared, %d by a drop rule: %d apart", compared, byDrop, mismatched)
	if byDrop == 0 || mismatched > 0 {
		t.Errorf("%d moments compared, %d by a drop rule: %d apart", compared, byDrop, mismatched)
	}
}

// clockTurns are the days of the years from to to on which loc turns its
// clocks: its offset at noon is not the day before's.
func clockTurns(loc *time.Location, from, to int) []time.Time {
	var out []time.Time
	for d := time.Date(from, 1, 1, 0, 0, 0, 0, time.UTC); d.Year() <= to; d = d.AddDate(0, 0, 1) {
		_, before := time.Date(d.Year(), d.Month(), d.Day()-1, 12, 0, 0, 0, loc).Zone()
		_, now := time.Date(d.Year(), d.Month(), d.Day(), 12, 0, 0, 0, loc).Zone()
		if before != now {
			out = append(out, d)
		}
	}
	return out
}
