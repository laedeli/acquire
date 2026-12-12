package app

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/laedeli/acquire/internal/store"
)

// How far a request is, in the apps (#23): its step and what its download
// client reports, in plain words within chapter 19's lengths.

func eta(sec int32) *int32 { return &sec }

func movieOnItsWay(state string) RequestView {
	return RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "movie:45745"},
		Progress: &store.Progress{Kind: "movie", Movie: &store.Target{State: state}}}
}

func TestHowFarARequestIs(t *testing.T) {
	now := time.Now()
	retry := now.Add(time.Hour)
	partly := RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:33050"},
		Progress: &store.Progress{Kind: "series", Episodes: 10, Held: 3, OnTheWay: 2}}
	for _, c := range []struct {
		name    string
		v       RequestView
		running []store.Download
		state   string
		note    string
		done    string // the page's fact of how much is there
		speed   string // the page's fact of the speed and the time left
	}{
		{"a client that reports all three", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, SpeedBps: 12_000_000, EtaSec: eta(240)}},
			StateComing, "62 %, 1.4 of 2.2 GB · 12 MB/s · about 4 minutes left", "62 %, 1.4 of 2.2 GB", "12 MB/s · about 4 minutes left"},
		{"a client that reports no time left", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 850_000_000, BytesTotal: 2_200_000_000, SpeedBps: 850_000}},
			StateComing, "38 %, 0.9 of 2.2 GB · 850 kB/s", "38 %, 0.9 of 2.2 GB", "850 kB/s"},
		{"a client that reports no size", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_400_000_000, SpeedBps: 3_000_000, EtaSec: eta(5400)}},
			StateComing, "1.4 GB done · 3 MB/s · about 2 hours left", "1.4 GB done", "3 MB/s · about 2 hours left"},
		{"a client that reports nothing", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "queued"}},
			StateComing, "waiting in the download queue", "waiting in the download queue", ""},
		{"a client whose reports stopped coming", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, SpeedBps: 12_000_000, EtaSec: eta(240),
				UpdatedAt: now.Add(-5*time.Minute - 10*time.Second)}},
			StateComing, "62 %, 1.4 of 2.2 GB · no report for 5 minutes", "62 %, 1.4 of 2.2 GB", "no report for 5 minutes"},
		{"a report just within the bound", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, SpeedBps: 12_000_000, EtaSec: eta(240),
				UpdatedAt: now.Add(-reportMax + time.Second)}},
			StateComing, "62 %, 1.4 of 2.2 GB · 12 MB/s · about 4 minutes left", "62 %, 1.4 of 2.2 GB", "12 MB/s · about 4 minutes left"},
		{"a download that stalls", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_100_000_000, BytesTotal: 2_200_000_000, EtaSec: eta(8000)}},
			StateComing, "50 %, 1.1 of 2.2 GB · stalled", "50 %, 1.1 of 2.2 GB", "stalled"},
		{"a download that is done, being prepared", movieOnItsWay(store.TargetDownloaded), nil,
			StatePreparing, "", "", ""},
		{"a download that failed, tried again", func() RequestView {
			v := movieOnItsWay(store.TargetFailed)
			v.Progress.Movie.RetryAt = &retry
			return v
		}(), nil, StateFailed, "the download failed; tried again later", "the download failed; tried again later", ""},
		{"a download that failed, for an admin", movieOnItsWay(store.TargetFailed), nil,
			StateFailed, "the download failed; an admin decides", "the download failed; an admin decides", ""},
		{"a show partly there, two episodes on their way", partly,
			[]store.Download{
				{State: "downloading", BytesDone: 300_000_000, BytesTotal: 600_000_000, SpeedBps: 2_000_000, EtaSec: eta(150)},
				{State: "downloading", BytesDone: 100_000_000, BytesTotal: 400_000_000, SpeedBps: 1_000_000, EtaSec: eta(300)}},
			StateComing, "3 of 10 episodes there · 40 %, 0.4 of 1 GB · 3 MB/s · about 5 minutes left",
			"3 of 10 episodes there", "3 MB/s · about 5 minutes left"},
		{"a show partly there, nothing on its way", RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved},
			Progress: &store.Progress{Kind: "series", Episodes: 8, Held: 5, Failed: 1}}, nil,
			StateAsked, "5 of 8 episodes there · the last grab of 1 episode failed", "5 of 8 episodes there", ""},
		{"awaiting an admin", RequestView{Wanted: store.Wanted{Approval: store.ApprovalAwaiting}}, nil, StateAwaiting, "", "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := howFarOf(c.v, c.running, now)
			if got := stateOf(c.v); got != c.state {
				t.Errorf("state %q, want %q", got, c.state)
			}
			if got := h.note(cardNoteMax); got != c.note {
				t.Errorf("note %q, want %q", got, c.note)
			}
			if got := h.pageDone(detailFactMax); got != c.done {
				t.Errorf("page's how far %q, want %q", got, c.done)
			}
			if got := h.pageSpeed(detailFactMax); got != c.speed {
				t.Errorf("page's speed %q, want %q", got, c.speed)
			}
		})
	}
}

// The lengths: whatever the numbers, a row's note is 80 characters at the
// most and a page's fact 40, plain, and a part that doesn't fit is left out
// whole, never cut; who asked comes after how far, as far as it fits.
func TestHowFarKeepsToTheLengths(t *testing.T) {
	v := RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:1"},
		Progress: &store.Progress{Kind: "series", Episodes: 99999, Held: 99998, OnTheWay: 1, Failed: 99999}}
	running := []store.Download{{State: "downloading", BytesDone: 999_900_000_000_000, BytesTotal: 999_999_000_000_000,
		SpeedBps: 999_000_000_000, EtaSec: eta(2_000_000_000)}}
	// The words alone: a row's note with a progress leaves the numbers to it.
	h := howFarWords(v, running, time.Now())
	name := strings.Repeat("Ada Example ", 10)
	for _, c := range []struct {
		what, text string
		most       int
	}{
		{"a row's note", rowNote(h, plainText(name, noteAskedByMax), ""), cardNoteMax},
		{"a row's note, nobody named", rowNote(h, "", ""), cardNoteMax},
		{"a section's fact", h.note(factTextMax), factTextMax},
		{"a page's how far", h.pageDone(detailFactMax), detailFactMax},
		{"a page's speed", h.pageSpeed(detailFactMax), detailFactMax},
	} {
		if n := utf8.RuneCountInString(c.text); n > c.most || n == 0 {
			t.Errorf("%s: %d characters, %d at the most: %q", c.what, n, c.most, c.text)
		}
		if plainText(c.text, c.most) != c.text || strings.Contains(c.text, "…") {
			t.Errorf("%s is not plain, or cut: %q", c.what, c.text)
		}
	}
	if got := rowNote(howFar{done: "62 %, 1.4 of 2.2 GB"}, "Ada Example", ""); got != "62 %, 1.4 of 2.2 GB · asked by Ada Example" {
		t.Errorf("a row's note for an admin: %q", got)
	}
	if got := rowNote(howFar{}, "Ada Example", ""); got != "asked by Ada Example" {
		t.Errorf("a row's note with nothing of how far: %q", got)
	}
}

// Wired end to end: a request whose movie is on its way, its download as
// the client last reported it, reads so on the requests page and on the
// title's page; a download of a grab that ended says nothing.
func TestHowFarOnTheRequestsPageAndTheTitlesPage(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	admin := Requester{Sub: "sub-admin", Admin: true, Name: "Ada Admin"}
	w := r.ask(t, "movie", 45745, "Sintel", admin)
	if w.TitleID == "" {
		t.Fatalf("the request follows no title: %+v", w)
	}
	appSQL(t, `INSERT INTO acquisition_targets (id, title_id, kind, monitored, state) VALUES ('t-sintel', $1, 'movie', true, 'wanted')`, w.TitleID)
	if _, err := r.st.ReserveTargetGrab(ctx, store.TargetGrab{ID: "tg_sintel", TitleID: w.TitleID, ReleaseTitle: "Sintel.2010.1080p"},
		"t-sintel", []string{"t-sintel"}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.BindTargetGrab(ctx, store.TargetGrab{ID: "tg_sintel", Adapter: "qbittorrent", ClientJobID: "job-1"}, "grabbed"); err != nil {
		t.Fatal(err)
	}
	if _, err := r.st.UpsertDownload(ctx, store.Download{Adapter: "qbittorrent", ClientJobID: "job-1", WantedID: "tg_sintel",
		Title: "Sintel.2010.1080p", State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000,
		SpeedBps: 12_000_000, EtaSec: eta(240)}); err != nil {
		t.Fatal(err)
	}
	rows, err := r.svc.AppsRequests(ctx, admin)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%v: %v", rows, err)
	}
	// The numbers go in the row's progress (19.C21); its note says who asked.
	want := AppsProgress{Step: ProgressComing, Share: refTo(62.0), Done: refTo(int64(1_364_000_000)), Total: refTo(int64(2_200_000_000)),
		Speed: refTo(int64(12_000_000)), Left: refTo(int64(240))}
	if rows[0].State != StateComing || rows[0].Note != "asked by Ada Admin" || rows[0].Progress == nil || !reflect.DeepEqual(*rows[0].Progress, want) {
		t.Errorf("the row: state %q, note %q, progress %s", rows[0].State, rows[0].Note, progressJSON(rows[0].Progress))
	}
	mine, _ := r.svc.AppsRequests(ctx, Requester{Sub: "sub-admin"})
	if len(mine) != 1 || strings.Contains(mine[0].Note, "Ada") {
		t.Errorf("a person's own row names who asked: %+v", mine)
	}
	// The title's page: the progress under its status, and no fact repeating
	// its numbers.
	tm := newFakeTMDB()
	tm.movies[45745] = map[string]any{"id": 45745, "title": "Sintel", "status": "Released", "release_date": "2010-09-30"}
	r.svc.tm = tm.client(t)
	page, err := r.svc.AppsTitleDetail(ctx, "movie", 45745, admin)
	if err != nil || page.Progress == nil || !reflect.DeepEqual(*page.Progress, want) || page.HowFar != "" || page.Speed != "" {
		t.Errorf("the title's page: %v, progress %s, how far %q, speed %q", err, progressJSON(page.Progress), page.HowFar, page.Speed)
	}
	lib, err := r.svc.AppsLibrary(ctx, "movie", 45745, admin)
	if err != nil || lib.HowFar != "62 %, 1.4 of 2.2 GB · 12 MB/s · about 4 minutes left" {
		t.Errorf("this title's section: %+v %v", lib, err)
	}
	// The client's reports stopped coming ten minutes ago.
	appSQL(t, `UPDATE downloads SET updated_at = now() - interval '10 minutes 5 seconds' WHERE client_job_id = 'job-1'`)
	stale := AppsProgress{Step: ProgressWaiting, Share: refTo(62.0), Done: refTo(int64(1_364_000_000)), Total: refTo(int64(2_200_000_000)),
		Words: "no report for 10 minutes"}
	if rows, _ := r.svc.AppsRequests(ctx, Requester{Sub: "sub-admin"}); len(rows) != 1 || rows[0].Note != "" || rows[0].Progress == nil ||
		!reflect.DeepEqual(*rows[0].Progress, stale) {
		t.Errorf("a row whose reports stopped: %+v %s", rows, progressJSON(rows[0].Progress))
	}
	// The grab ended without an event ending its download: nothing runs.
	if err := r.st.SetTargetGrabState(ctx, "tg_sintel", store.GrabFailed, "the download failed"); err != nil {
		t.Fatal(err)
	}
	if rows, _ := r.svc.AppsRequests(ctx, admin); len(rows) != 1 || strings.Contains(rows[0].Note, "MB/s") ||
		(rows[0].Progress != nil && rows[0].Progress.Speed != nil) {
		t.Errorf("the row of an ended grab: %+v %s", rows, progressJSON(rows[0].Progress))
	}
}

func progressJSON(p *AppsProgress) string {
	b, _ := json.Marshal(p)
	return string(b)
}

// A request's progress in numbers (19.C21): only what acquire knows, each
// other number left out, never guessed — a share only where the size, or
// of a series the episodes, are known; a speed and a time left only while
// it comes; waiting where the download stalls, sits in a queue or its
// reports stopped; failed with acquire's own words; none for a request not
// on its way, nor for one of which nothing is known.
func TestTheProgressOfARequest(t *testing.T) {
	now := time.Now()
	partly := RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:33050"},
		Progress: &store.Progress{Kind: "series", Episodes: 3, Held: 2, OnTheWay: 1}}
	someFailed := RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:33050"},
		Progress: &store.Progress{Kind: "series", Episodes: 8, Held: 3, OnTheWay: 2, Failed: 1}}
	failed := movieOnItsWay(store.TargetFailed)
	n := func(v int64) *int64 { return &v }
	for _, c := range []struct {
		name    string
		v       RequestView
		running []store.Download
		want    *AppsProgress
	}{
		{"a client that reports all of it", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, SpeedBps: 12_000_000, EtaSec: eta(240)}},
			&AppsProgress{Step: ProgressComing, Share: refTo(62.0), Done: n(1_364_000_000), Total: n(2_200_000_000), Speed: n(12_000_000), Left: n(240)}},
		{"no time left reported", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 850_000_000, BytesTotal: 2_200_000_000, SpeedBps: 850_000}},
			&AppsProgress{Step: ProgressComing, Share: refTo(38.0), Done: n(850_000_000), Total: n(2_200_000_000), Speed: n(850_000)}},
		{"no size reported: no share", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_400_000_000, SpeedBps: 3_000_000, EtaSec: eta(5400)}},
			&AppsProgress{Step: ProgressComing, Done: n(1_400_000_000), Speed: n(3_000_000), Left: n(5400)}},
		{"in a client's queue", movieOnItsWay(store.TargetGrabbed), []store.Download{{State: "queued"}},
			&AppsProgress{Step: ProgressWaiting, Words: "waiting in the download queue"}},
		{"stalled", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_100_000_000, BytesTotal: 2_200_000_000, EtaSec: eta(8000)}},
			&AppsProgress{Step: ProgressWaiting, Share: refTo(50.0), Done: n(1_100_000_000), Total: n(2_200_000_000), Words: "stalled"}},
		{"its reports stopped", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, SpeedBps: 12_000_000, EtaSec: eta(240),
				UpdatedAt: now.Add(-5*time.Minute - 10*time.Second)}},
			&AppsProgress{Step: ProgressWaiting, Share: refTo(62.0), Done: n(1_364_000_000), Total: n(2_200_000_000), Words: "no report for 5 minutes"}},
		{"failed", failed, nil, &AppsProgress{Step: ProgressFailed, Words: "the download failed; an admin decides"}},
		{"a show partly there", partly,
			[]store.Download{{State: "downloading", BytesDone: 300_000_000, BytesTotal: 900_000_000, SpeedBps: 9_000_000, EtaSec: eta(120)}},
			&AppsProgress{Step: ProgressComing, Share: refTo(66.0), Episodes: refTo(2), Of: refTo(3), Speed: n(9_000_000), Left: n(120)}},
		{"a show some of whose grabs failed", someFailed, nil,
			&AppsProgress{Step: ProgressComing, Share: refTo(37.0), Episodes: refTo(3), Of: refTo(8), Words: "the last grab of 1 episode failed"}},
		{"one download running, one still queued: no time left", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 500_000_000, BytesTotal: 1_000_000_000, SpeedBps: 5_000_000, EtaSec: eta(100)},
				{State: "queued", BytesTotal: 1_000_000_000}},
			&AppsProgress{Step: ProgressComing, Share: refTo(25.0), Done: n(500_000_000), Total: n(2_000_000_000), Speed: n(5_000_000)}},
		{"more done than in all: the share at 100", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 2_300_000_000, BytesTotal: 2_200_000_000, SpeedBps: 1_000_000}},
			&AppsProgress{Step: ProgressComing, Share: refTo(100.0), Done: n(2_300_000_000), Total: n(2_200_000_000), Speed: n(1_000_000)}},
		{"one download of two reports no size: no total, no share", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 400_000_000, BytesTotal: 1_000_000_000, SpeedBps: 2_000_000},
				{State: "downloading", BytesDone: 100_000_000, SpeedBps: 1_000_000}},
			&AppsProgress{Step: ProgressComing, Done: n(500_000_000), Speed: n(3_000_000)}},
		{"more episodes held than asked for: the count capped", RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:33050"},
			Progress: &store.Progress{Kind: "series", Episodes: 10, Held: 12, OnTheWay: 1}}, nil,
			&AppsProgress{Step: ProgressComing, Share: refTo(100.0), Episodes: refTo(10), Of: refTo(10)}},
		{"on its way, nothing reported yet", movieOnItsWay(store.TargetGrabbed), nil, nil},
		{"being prepared", movieOnItsWay(store.TargetDownloaded), nil, nil},
		{"waiting for approval", RequestView{Wanted: store.Wanted{Approval: store.ApprovalAwaiting, TitleID: "movie:1"}}, nil, nil},
	} {
		got := howFarOf(c.v, c.running, now).progress
		if (got == nil) != (c.want == nil) || got != nil && !reflect.DeepEqual(*got, *c.want) {
			t.Errorf("%s: %s, want %s", c.name, progressJSON(got), progressJSON(c.want))
		}
		if got != nil && utf8.RuneCountInString(got.Words) > progressWordsMax {
			t.Errorf("%s: words of %d characters", c.name, utf8.RuneCountInString(got.Words))
		}
	}
}
