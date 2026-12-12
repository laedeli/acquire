package app

import (
	"context"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/events"
	"github.com/laedeli/acquire/internal/store"
)

// laedeli/acquire#18, the second look: the words a request was made with
// reach neither a client job's name, nor the downloads everyone signed in
// reads, nor — once the pass at start ran — a title a request made before.

func TestAJobIsNeverNamedByAPersonsWords(t *testing.T) {
	words := store.Wanted{ID: "w_1", Title: "Uma Own Words", TitleSource: store.TitleSourceWriter}
	old := store.Wanted{ID: "w_2", Title: "Old Words"}
	named := store.Wanted{ID: "w_3", Title: "Sintel", TitleSource: store.TitleSourceTMDB}
	for _, c := range []struct {
		w             store.Wanted
		release, want string
	}{
		{words, "", "request w_1"},
		{old, "", "request w_2"},
		{named, "", "Sintel"},
		{words, "Sintel.2010.1080p", "Sintel.2010.1080p"},
	} {
		if got := requestJobName(c.w, c.release); got != c.want {
			t.Errorf("the job of %+v, release %q: %q, want %q", c.w, c.release, got, c.want)
		}
	}
}

func TestADownloadNamedByAPersonsWordsReadsNeutral(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	uma := Requester{Sub: "sub-uma"}
	w := r.ask(t, "", 0, "Uma Own Words", uma) // no TMDB id: the words are all there is
	if w.TitleSource != store.TitleSourceWriter {
		t.Fatalf("the request's words are %q's", w.TitleSource)
	}
	// A job grabbed before is named by the words, and the gateway says so.
	if err := r.svc.OnProgress(ctx, events.DownloadEvent{Adapter: "qbittorrent", ClientID: "dlg-1", WantedID: w.ID,
		Title: "Uma Own Words", State: "downloading"}); err != nil {
		t.Fatal(err)
	}
	if d, _ := r.st.GetDownload(ctx, "qbittorrent", "dlg-1"); d.Title != "A title someone asked for" {
		t.Errorf("the download as kept and streamed: %q", d.Title)
	}
	// A row from before keeps the words: read neutral by anyone but its
	// writer and an admin.
	appSQL(t, `UPDATE downloads SET title = 'Uma Own Words' WHERE client_job_id = 'dlg-1'`)
	for _, c := range []struct {
		by   Requester
		want string
	}{
		{uma, "Uma Own Words"},
		{Requester{Sub: "sub-admin", Admin: true}, "Uma Own Words"},
		{Requester{Sub: "sub-vic"}, "A title someone asked for"},
		{Requester{}, "A title someone asked for"},
	} {
		list, err := r.svc.DownloadsSeenBy(ctx, 100, c.by)
		if err != nil || len(list) != 1 || list[0].Title != c.want {
			t.Errorf("%+v reads %+v (%v), want %q", c.by, list, err, c.want)
		}
	}
}

func TestThePassAtStartRenamesTitlesCalledByWords(t *testing.T) {
	defer shortened(&requestTMDBWait, 300*time.Millisecond)()
	r := newNoticeRig(t)
	ctx := context.Background()
	f := newFakeTMDB()
	f.movies[45745] = map[string]any{"id": 45745, "title": "Sintel", "release_date": "2010-09-27"}
	r.svc.tm = f.client(t)
	// Two requests made while TMDB could not say, whose titles were made
	// under their words before acquire stopped doing so.
	f.set(func(f *fakeTMDB) { f.down = true })
	known := r.ask(t, "movie", 45745, "Uma Own Words", Requester{Sub: "sub-uma"})
	unknown := r.ask(t, "movie", 990555, "Vic Own Words", Requester{Sub: "sub-vic"})
	appSQL(t, `UPDATE titles t SET title = w.title, year = 2001 FROM wanted_items w WHERE w.title_id = t.id`)
	f.set(func(f *fakeTMDB) { f.down = false })
	r.svc.details = detailsCache{}

	if left := r.svc.wordsPass(ctx); left != 0 {
		t.Fatalf("%d left", left)
	}
	for _, c := range []struct {
		w    store.Wanted
		name string
		year int
	}{{known, "Sintel", 2010}, {unknown, "A title someone asked for", 0}} {
		title, err := r.st.TitleByID(ctx, c.w.TitleID)
		if err != nil || title.Title != c.name || title.Year != c.year {
			t.Errorf("%s is called %q (%d), want %q (%d): %v", c.w.TitleID, title.Title, title.Year, c.name, c.year, err)
		}
	}
	// Twice is as once.
	if left := r.svc.wordsPass(ctx); left != 0 {
		t.Fatalf("%d left the second time", left)
	}
	if titles, _ := r.st.TitlesCalledByWords(ctx, neutralTitleTheirs); len(titles) != 0 {
		t.Errorf("still called by words: %+v", titles)
	}
	// TMDB failing leaves the title for the next pass.
	other := r.ask(t, "movie", 990556, "Wes Own Words", Requester{Sub: "sub-wes"})
	appSQL(t, `UPDATE titles t SET title = w.title FROM wanted_items w WHERE w.title_id = t.id AND w.id = $1`, other.ID)
	f.set(func(f *fakeTMDB) { f.down = true })
	r.svc.details = detailsCache{}
	if left := r.svc.wordsPass(ctx); left != 1 {
		t.Errorf("%d left while TMDB fails, want 1", left)
	}
}
