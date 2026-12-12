package app

import (
	"context"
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
	h := howFarOf(v, running, time.Now())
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
	if rows[0].State != StateComing || rows[0].Note != "62 %, 1.4 of 2.2 GB · 12 MB/s · about 4 minutes left · asked by Ada Admin" {
		t.Errorf("the row: state %q, note %q", rows[0].State, rows[0].Note)
	}
	mine, _ := r.svc.AppsRequests(ctx, Requester{Sub: "sub-admin"})
	if len(mine) != 1 || strings.Contains(mine[0].Note, "Ada") {
		t.Errorf("a person's own row names who asked: %+v", mine)
	}
	lib, err := r.svc.AppsLibrary(ctx, "movie", 45745, admin)
	if err != nil || lib.HowFar != "62 %, 1.4 of 2.2 GB · 12 MB/s · about 4 minutes left" {
		t.Errorf("this title's section: %+v %v", lib, err)
	}
	// The client's reports stopped coming ten minutes ago.
	appSQL(t, `UPDATE downloads SET updated_at = now() - interval '10 minutes 5 seconds' WHERE client_job_id = 'job-1'`)
	if rows, _ := r.svc.AppsRequests(ctx, Requester{Sub: "sub-admin"}); len(rows) != 1 || rows[0].Note != "62 %, 1.4 of 2.2 GB · no report for 10 minutes" {
		t.Errorf("a row whose reports stopped: %+v", rows)
	}
	// The grab ended without an event ending its download: nothing runs.
	if err := r.st.SetTargetGrabState(ctx, "tg_sintel", store.GrabFailed, "the download failed"); err != nil {
		t.Fatal(err)
	}
	if rows, _ := r.svc.AppsRequests(ctx, admin); len(rows) != 1 || strings.Contains(rows[0].Note, "MB/s") {
		t.Errorf("the row of an ended grab: %+v", rows)
	}
}
