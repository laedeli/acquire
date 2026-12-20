package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// progressOf is a title's progress as the answers carry it.
func progressOfTitle(t *testing.T, s *Service, id string) store.Progress {
	t.Helper()
	m, err := s.st.TitleProgress(context.Background(), []string{id})
	if err != nil {
		t.Fatal(err)
	}
	return m[id]
}

// The writer of a failed read of a series' air times stores each cause as its
// own code, with the values that code shows: a swap of two neighbouring codes
// fails one of these. Over a database.
func TestTheAirTimesWriterStoresEachCauseAsItsCode(t *testing.T) {
	ctx := context.Background()
	for _, c := range []struct {
		name string
		// tvdb is the id the series is looked up by (0: none); scheduleID the
		// show it was read as before (0: none)
		tvdb, scheduleID int64
		shape            func(r *followRig, f *fakeSchedule)
		want             store.AirTimesError
		// text is part of what the other system said, where there is one
		text string
	}{
		{name: "no id to look it up by", want: store.AirTimesError{Code: store.AirTimesNoLookupID}},
		{name: "the source does not know it", tvdb: 9908001, want: store.AirTimesError{Code: store.AirTimesUnknownSeries}},
		{name: "the source knew the show before", tvdb: 9908002, scheduleID: 777, want: store.AirTimesError{Code: store.AirTimesSeriesGone}},
		{name: "the source does not answer", tvdb: 9908003, want: store.AirTimesError{Code: store.AirTimesNoAnswer}, text: "503",
			shape: func(r *followRig, f *fakeSchedule) { failing(t, r.svc, "/lookup", http.StatusServiceUnavailable) }},
		{name: "the source answers what cannot be read", tvdb: 9908004, want: store.AirTimesError{Code: store.AirTimesUnreadable}, text: "TVmaze",
			shape: func(r *followRig, f *fakeSchedule) {
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) }))
				t.Cleanup(srv.Close)
				r.svc.sched.BaseURL = srv.URL
			}},
		{name: "the source's show is another series", tvdb: 9908005,
			want: store.AirTimesError{Code: store.AirTimesOtherSeries, MatchedSeries: "Example Morning Show"},
			shape: func(r *followRig, f *fakeSchedule) {
				f.set(func(f *fakeSchedule) {
					f.shows["thetvdb=9908005"] = 601
					f.records[601] = map[string]any{"name": "Example Morning Show"}
					f.eps[601] = []map[string]any{}
				})
			}},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newFollowRig(t)
			f := newFakeSchedule(t, r.svc)
			title, _ := track(t, r.svc, 990900+c.tvdb%100, "Example Nightly Series", 1, true)
			sqlExec(t, `UPDATE titles SET tvdb_id = $2, schedule_id = NULLIF($3::bigint, 0) WHERE id = $1`, title.ID, c.tvdb, c.scheduleID)
			if c.shape != nil {
				c.shape(r, f)
			}
			title, err := r.svc.st.TitleByID(ctx, title.ID)
			if err != nil {
				t.Fatal(err)
			}
			var run InventoryRun
			r.svc.readScheduleOf(ctx, title, &run)
			got := progressOfTitle(t, r.svc, title.ID).AirTimesError
			if got == nil {
				t.Fatal("no cause stored")
			}
			text := got.Text
			if c.text != "" && !strings.Contains(text, c.text) {
				t.Errorf("the other system's text: %q", text)
			}
			want := c.want
			if c.text != "" {
				want.Text = text
			}
			if *got != want {
				t.Errorf("stored %+v, want %+v", *got, want)
			}
		})
	}
}

// The writer of a failed read of a title's data stores that no key is
// configured, and that the source did not answer, each as its own code. Over
// a database.
func TestTheTitleDataWriterStoresNotConfiguredAndNoAnswer(t *testing.T) {
	ctx := context.Background()

	r := newFollowRig(t)
	r.tmdb.set(func(f *fakeTMDB) {
		f.series[990001] = sevenHarbours()
		f.down = true
	})
	if _, _, err := r.svc.Request(ctx, store.Wanted{TMDBID: 990001, MediaType: "series", Title: "Example Saga"}, asAdmin("user")); err != nil {
		t.Fatal(err)
	}
	r.settle(t, false)
	got := progressOfTitle(t, r.svc, "series:990001").ReadError
	if got == nil || got.Code != store.ReadNoAnswer || !strings.Contains(got.Text, "503") {
		t.Errorf("the source not answering: %+v", got)
	}

	off := e2eService(t, &fakeGateway{}, testBox(t))
	off.tm = tmdb.New("", "")
	if _, _, err := off.Request(ctx, store.Wanted{TMDBID: 1, MediaType: "series", Title: "Anything"}, asAdmin("user")); err != nil {
		t.Fatal(err)
	}
	_, _ = off.RefreshInventory(ctx, false)
	got = progressOfTitle(t, off, "series:1").ReadError
	if got == nil || *got != (store.ReadError{Code: store.ReadNotConfigured}) {
		t.Errorf("no key: %+v", got)
	}
}

// A row stored before the codes, whose text no rule knows, reads as "other"
// and, with a retry date set, has a date to read again at. Over a database.
func TestAnOldUnknownReadErrorReadsAsOtherWithItsDate(t *testing.T) {
	ctx := context.Background()
	r := newFollowRig(t)
	title, _ := track(t, r.svc, 990950, "Example Old Series", 1, true)
	sqlExec(t, `UPDATE titles SET inventory_code = '', inventory_data = '{}', inventory_error = 'something an older version said',
	            inventory_retry_at = now() + interval '1 day' WHERE id = $1`, title.ID)
	p := progressOfTitle(t, r.svc, title.ID)
	if p.ReadError == nil || *p.ReadError != (store.ReadError{Code: store.ReadOther, Text: "something an older version said"}) {
		t.Fatalf("read error: %+v", p.ReadError)
	}
	if p.ReadAgain == nil || !p.ReadDated {
		t.Errorf("read again: %v dated %v", p.ReadAgain, p.ReadDated)
	}
	_ = ctx
}
