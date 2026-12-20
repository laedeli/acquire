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
	stale := now.Add(-5*time.Minute - 10*time.Second)
	for _, c := range []struct {
		name    string
		v       RequestView
		running []store.Download
		state   string
		want    RequestFacts // the facts where no progress is drawn
	}{
		{"a client that reports all three", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, SpeedBps: 12_000_000, EtaSec: eta(240)}},
			StateComing, RequestFacts{Downloaded: "62 %", Amount: "1.4 of 2.2 GB", Speed: "12 MB/s", TimeLeft: "4 min"}},
		{"a client that reports no time left", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 850_000_000, BytesTotal: 2_200_000_000, SpeedBps: 850_000}},
			StateComing, RequestFacts{Downloaded: "38 %", Amount: "0.9 of 2.2 GB", Speed: "850 kB/s"}},
		{"a client that reports no size", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_400_000_000, SpeedBps: 3_000_000, EtaSec: eta(5400)}},
			StateComing, RequestFacts{Speed: "3 MB/s", TimeLeft: "2 h"}},
		{"a client that reports nothing", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "queued"}}, StateComing, RequestFacts{}},
		{"a client whose reports stopped coming", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, SpeedBps: 12_000_000, EtaSec: eta(240),
				UpdatedAt: stale}},
			StateComing, RequestFacts{Downloaded: "62 %", Amount: "1.4 of 2.2 GB", LastReport: rfc3339(stale)}},
		{"a report just within the bound", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, SpeedBps: 12_000_000, EtaSec: eta(240),
				UpdatedAt: now.Add(-reportMax + time.Second)}},
			StateComing, RequestFacts{Downloaded: "62 %", Amount: "1.4 of 2.2 GB", Speed: "12 MB/s", TimeLeft: "4 min"}},
		{"a download that stalls", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_100_000_000, BytesTotal: 2_200_000_000, EtaSec: eta(8000)}},
			StateComing, RequestFacts{Downloaded: "50 %", Amount: "1.1 of 2.2 GB"}},
		{"a download that is done, being prepared", movieOnItsWay(store.TargetDownloaded), nil, StatePreparing, RequestFacts{}},
		{"a download that failed, tried again", func() RequestView {
			v := movieOnItsWay(store.TargetFailed)
			v.Progress.Movie.RetryAt = &retry
			return v
		}(), nil, StateFailed, RequestFacts{Reason: "retrying"}},
		{"a download that failed, for an admin", movieOnItsWay(store.TargetFailed), nil,
			StateFailed, RequestFacts{Reason: "not retried"}},
		{"a show partly there, two episodes on their way", partly,
			[]store.Download{
				{State: "downloading", BytesDone: 300_000_000, BytesTotal: 600_000_000, SpeedBps: 2_000_000, EtaSec: eta(150)},
				{State: "downloading", BytesDone: 100_000_000, BytesTotal: 400_000_000, SpeedBps: 1_000_000, EtaSec: eta(300)}},
			StateComing, RequestFacts{Episodes: refTo(10), HeldEpisodes: refTo(3), Downloaded: "40 %", Amount: "0.4 of 1 GB",
				Speed: "3 MB/s", TimeLeft: "5 min"}},
		{"a show partly there, nothing on its way", RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved},
			Progress: &store.Progress{Kind: "series", Episodes: 8, Held: 5, Failed: 1}}, nil,
			StateAsked, RequestFacts{Episodes: refTo(8), HeldEpisodes: refTo(5)}},
		{"awaiting an admin", RequestView{Wanted: store.Wanted{Approval: store.ApprovalAwaiting}}, nil, StateAwaiting, RequestFacts{}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := stateOf(c.v); got != c.state {
				t.Errorf("state %q, want %q", got, c.state)
			}
			if got := requestFacts(c.v, c.running, now, nil, nil, false, factTextMax); !reflect.DeepEqual(got, c.want) {
				t.Errorf("facts %s, want %s", factsJSON(got), factsJSON(c.want))
			}
			// Where the progress is drawn, nothing repeats its numbers.
			drawn := requestFacts(c.v, c.running, now, nil, nil, true, detailFactMax)
			if drawn.Episodes != nil || drawn.HeldEpisodes != nil || drawn.Downloaded != "" || drawn.Amount != "" ||
				drawn.Speed != "" || drawn.TimeLeft != "" || drawn.LastReport != "" {
				t.Errorf("facts beside a progress repeat its numbers: %s", factsJSON(drawn))
			}
		})
	}
}

func factsJSON(f RequestFacts) string {
	b, _ := json.Marshal(f)
	return string(b)
}

// A count of 0 is a value: a series none of whose episodes the library holds
// yet says 0 held, and one with no episode aired yet 0 episodes; a series
// whose episodes were never read has no count at all. An admin told nobody
// more asked reads "more" 0; anyone else has no "more".
func TestACountOfZeroIsShown(t *testing.T) {
	now := time.Now()
	series := func(p store.Progress) RequestView {
		p.Kind = "series"
		return RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:1"}, Progress: &p}
	}
	f := requestFacts(series(store.Progress{Episodes: 6, EpisodesRead: true}), nil, now, nil, nil, false, factTextMax)
	if f.HeldEpisodes == nil || *f.HeldEpisodes != 0 || f.Episodes == nil || *f.Episodes != 6 {
		t.Errorf("0 held of 6: %s", factsJSON(f))
	}
	if b, _ := json.Marshal(f); !strings.Contains(string(b), `"heldEpisodes":0`) {
		t.Errorf("0 held is left out of the answer: %s", b)
	}
	f = requestFacts(series(store.Progress{EpisodesRead: true}), nil, now, nil, nil, false, factTextMax)
	if f.Episodes == nil || *f.Episodes != 0 || f.HeldEpisodes == nil || *f.HeldEpisodes != 0 {
		t.Errorf("0 episodes read: %s", factsJSON(f))
	}
	f = requestFacts(series(store.Progress{Episodes: 6, Held: 9, EpisodesRead: true}), nil, now, nil, nil, false, factTextMax)
	if f.HeldEpisodes == nil || *f.HeldEpisodes != 6 {
		t.Errorf("more held than asked for: %s", factsJSON(f))
	}
	if f = requestFacts(series(store.Progress{}), nil, now, nil, nil, false, factTextMax); f.Episodes != nil || f.HeldEpisodes != nil {
		t.Errorf("episodes never read have a count: %s", factsJSON(f))
	}
	names, more := askedByOf([]store.Asker{{Sub: "a", Name: "Ada Example"}}, nil, "", factTextMax)
	f = requestFacts(series(store.Progress{}), nil, now, names, more, false, factTextMax)
	if b, _ := json.Marshal(f); f.More == nil || *f.More != 0 || !strings.Contains(string(b), `"more":0`) {
		t.Errorf("an admin's more of 0: %s", b)
	}
}

// Who asked, as an admin is told: the names that fit, one by one, and how
// many more; a row's note the names alone, else how many people.
func TestWhoAskedAndTheNote(t *testing.T) {
	long := strings.Repeat("Ada Example ", 10)
	for _, c := range []struct {
		name   string
		askers []store.Asker
		names  map[string]string
		kept   string
		most   int
		shown  []string
		more   int
		note   string
	}{
		{"two named", []store.Asker{{Sub: "a", Name: "Ada Example"}, {Sub: "b", Name: "Vic Example"}}, nil, "", cardNoteMax,
			[]string{"Ada Example", "Vic Example"}, 0, "Ada Example, Vic Example"},
		{"one named from before, one not at all", []store.Asker{{Sub: "a"}, {Sub: "b"}}, map[string]string{"a": "Ada Example"}, "", cardNoteMax,
			[]string{"Ada Example"}, 1, "Ada Example"},
		{"nobody named", []store.Asker{{Sub: "a"}, {Sub: "b"}}, nil, "", cardNoteMax, nil, 2, ""},
		{"one, not named", []store.Asker{{Sub: "a"}}, nil, "", cardNoteMax, nil, 1, ""},
		{"the name a request keeps", nil, nil, "Uma Example", cardNoteMax, []string{"Uma Example"}, 0, "Uma Example"},
		{"names past the limit counted", []store.Asker{{Sub: "a", Name: "Ada Example"}, {Sub: "b", Name: "Vic Example"},
			{Sub: "c", Name: "Uma Example"}}, nil, "", 24, []string{"Ada Example", "Vic Example"}, 1, "Ada Example, Vic Example"},
		{"a name longer than the limit, cut", []store.Asker{{Sub: "a", Name: long}}, nil, "", 40,
			[]string{plainText(long, 40)}, 0, plainText(long, 40)},
		{"the same name twice", []store.Asker{{Sub: "a", Name: "Ada Example"}, {Sub: "b", Name: "Ada Example"}}, nil, "", cardNoteMax,
			[]string{"Ada Example"}, 0, "Ada Example"},
	} {
		shown, more := askedByOf(c.askers, c.names, c.kept, c.most)
		if !reflect.DeepEqual(shown, c.shown) || more == nil || *more != c.more {
			t.Errorf("%s: %q and %v more, want %q and %d", c.name, shown, more, c.shown, c.more)
		}
		got := noteOf(shown)
		if got != c.note {
			t.Errorf("%s: note %q, want %q", c.name, got, c.note)
		}
		if n := utf8.RuneCountInString(got); n > c.most {
			t.Errorf("%s: note of %d characters", c.name, n)
		}
		if strings.ContainsAny(strings.ReplaceAll(got, "Example", ""), "0123456789") || strings.Contains(got, " more") || strings.Contains(got, "people") {
			t.Errorf("%s: the note holds a count: %q", c.name, got)
		}
	}
	if got := noteOf(nil); got != "" {
		t.Errorf("anyone but an admin is told who asked: %q", got)
	}
}

// The lengths: whatever the numbers, a fact is in its limit, plain and
// never cut, and no value holds a middle dot.
func TestHowFarKeepsToTheLengths(t *testing.T) {
	v := RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:1"},
		Progress: &store.Progress{Kind: "series", Episodes: 99999, Held: 99998, OnTheWay: 1, Failed: 99999}}
	running := []store.Download{{State: "downloading", BytesDone: 999_900_000_000_000, BytesTotal: 999_999_000_000_000,
		SpeedBps: 999_000_000_000, EtaSec: eta(2_000_000_000)}}
	f := requestFacts(v, running, time.Now(), nil, nil, false, factTextMax)
	for what, text := range map[string]string{"downloaded": f.Downloaded, "amount": f.Amount, "speed": f.Speed, "time left": f.TimeLeft} {
		if n := utf8.RuneCountInString(text); n > detailFactMax || n == 0 {
			t.Errorf("%s: %d characters: %q", what, n, text)
		}
		if plainText(text, detailFactMax) != text || strings.ContainsAny(text, "…·") {
			t.Errorf("%s is not plain, or cut: %q", what, text)
		}
	}
	for _, sec := range []int32{1, 29, 90, 3599, 3600, 5400, 47 * 3600, 48 * 3600, 2_000_000_000} {
		if w := leftWords(sec); utf8.RuneCountInString(w) > 12 {
			t.Errorf("time left of %d s: %q", sec, w)
		}
	}
	for sec, want := range map[int32]string{1: "1 min", 240: "4 min", 5400: "2 h", 3 * 86400: "3 days"} {
		if got := leftWords(sec); got != want {
			t.Errorf("time left of %d s: %q, want %q", sec, got, want)
		}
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
	if _, err := r.st.BindTargetGrab(ctx, store.TargetGrab{ID: "tg_sintel", Adapter: "qbittorrent", ClientJobID: "job-1"}, "grabbed", nil); err != nil {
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
	if rows[0].State != StateComing || rows[0].Note != "Ada Admin" || rows[0].Progress == nil || !reflect.DeepEqual(*rows[0].Progress, want) {
		t.Errorf("the row: state %q, note %q, progress %s", rows[0].State, rows[0].Note, progressJSON(rows[0].Progress))
	}
	mine, _ := r.svc.AppsRequests(ctx, Requester{Sub: "sub-admin"})
	if len(mine) != 1 || strings.Contains(mine[0].Note, "Ada") {
		t.Errorf("a person's own row names who asked: %+v", mine)
	}
	// The title's page: the progress under its status, and no fact repeating
	// its numbers.
	tm := newFakeTMDB()
	tm.movies[45745] = map[string]any{"id": 45745, "title": "Sintel", "status": "Released", "release_date": "2010-09-30",
		"genres": []any{map[string]any{"id": 1, "name": "Drama · Comedy"}}}
	r.svc.tm = tm.client(t)
	page, err := r.svc.AppsTitleDetail(ctx, "movie", 45745, admin)
	if err != nil || page.Progress == nil || !reflect.DeepEqual(*page.Progress, want) || page.Downloaded != "" || page.Speed != "" {
		t.Errorf("the title's page: %v, progress %s, facts %s", err, progressJSON(page.Progress), factsJSON(page.RequestFacts))
	}
	if len(page.Genres) != 1 || page.Genres[0] != "Drama - Comedy" {
		t.Errorf("the page's genres hold a middle dot: %q", page.Genres)
	}
	lib, err := r.svc.AppsLibrary(ctx, "movie", 45745, admin)
	if err != nil || lib.Downloaded != "62 %" || lib.Amount != "1.4 of 2.2 GB" || lib.Speed != "12 MB/s" || lib.TimeLeft != "4 min" {
		t.Errorf("this title's section: %s %v", factsJSON(lib.RequestFacts), err)
	}
	// The client's reports stopped coming ten minutes ago.
	appSQL(t, `UPDATE downloads SET updated_at = now() - interval '10 minutes 5 seconds' WHERE client_job_id = 'job-1'`)
	stale := AppsProgress{Step: ProgressWaiting, Share: refTo(62.0), Done: refTo(int64(1_364_000_000)), Total: refTo(int64(2_200_000_000)),
		Words: WordNoReport}
	rows, _ = r.svc.AppsRequests(ctx, Requester{Sub: "sub-admin"})
	if len(rows) != 1 || rows[0].Note != "" || rows[0].Progress == nil {
		t.Fatalf("a row whose reports stopped: %+v", rows)
	}
	// The time of the last report is its own field, about ten minutes back.
	last, err := time.Parse(time.RFC3339, rows[0].Progress.LastReport)
	if err != nil || time.Since(last) < 10*time.Minute || time.Since(last) > 11*time.Minute {
		t.Errorf("the last report: %q (%v)", rows[0].Progress.LastReport, err)
	}
	got := *rows[0].Progress
	got.LastReport = ""
	if !reflect.DeepEqual(got, stale) {
		t.Errorf("a row whose reports stopped: %s", progressJSON(rows[0].Progress))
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
			&AppsProgress{Step: ProgressWaiting, Words: WordQueued}},
		{"stalled", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_100_000_000, BytesTotal: 2_200_000_000, EtaSec: eta(8000)}},
			&AppsProgress{Step: ProgressWaiting, Share: refTo(50.0), Done: n(1_100_000_000), Total: n(2_200_000_000), Words: WordStalled}},
		{"its reports stopped", movieOnItsWay(store.TargetGrabbed),
			[]store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, SpeedBps: 12_000_000, EtaSec: eta(240),
				UpdatedAt: now.Add(-5*time.Minute - 10*time.Second)}},
			&AppsProgress{Step: ProgressWaiting, Share: refTo(62.0), Done: n(1_364_000_000), Total: n(2_200_000_000), Words: WordNoReport,
				LastReport: rfc3339(now.Add(-5*time.Minute - 10*time.Second))}},
		{"failed", failed, nil, &AppsProgress{Step: ProgressFailed, Words: "not retried"}},
		{"a show partly there", partly,
			[]store.Download{{State: "downloading", BytesDone: 300_000_000, BytesTotal: 900_000_000, SpeedBps: 9_000_000, EtaSec: eta(120)}},
			&AppsProgress{Step: ProgressComing, Share: refTo(66.0), Episodes: refTo(2), Of: refTo(3), Failed: refTo(0), Speed: n(9_000_000), Left: n(120)}},
		{"a show whose episodes were never read: failed is absent, not 0", RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:33050"},
			Progress: &store.Progress{Kind: "series", OnTheWay: 1}},
			[]store.Download{{State: "downloading", BytesDone: 300_000_000, BytesTotal: 900_000_000, SpeedBps: 9_000_000, EtaSec: eta(120)}},
			&AppsProgress{Step: ProgressComing, Speed: n(9_000_000), Left: n(120)}},
		{"a show whose episodes were read, none asked for: failed is 0", RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:33050"},
			Progress: &store.Progress{Kind: "series", EpisodesRead: true, OnTheWay: 1}},
			[]store.Download{{State: "downloading", BytesDone: 300_000_000, BytesTotal: 900_000_000, SpeedBps: 9_000_000, EtaSec: eta(120)}},
			&AppsProgress{Step: ProgressComing, Failed: refTo(0), Speed: n(9_000_000), Left: n(120)}},
		{"a show some of whose grabs failed", someFailed, nil,
			&AppsProgress{Step: ProgressComing, Share: refTo(37.0), Episodes: refTo(3), Of: refTo(8), Failed: refTo(1), Words: WordSomeFailed}},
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
			&AppsProgress{Step: ProgressComing, Share: refTo(100.0), Episodes: refTo(10), Of: refTo(10), Failed: refTo(0)}},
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
