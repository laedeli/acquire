package store

import (
	"context"
	"errors"
	"testing"
)

// laedeli/acquire#99: a paused download is not finished, not failed and not
// moving. The places of the store that read a download's state treat it as
// one under way: it is listed first, counted against the limit and the
// client, and its bytes count in the progress of its title.

// A paused row is kept as it comes, with the client's own word beside it, and
// a later event moves it on: it is not an ended row.
func TestAPausedDownloadIsKeptAndMovesOn(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	d, err := s.UpsertDownload(ctx, Download{Adapter: "nzbget", ClientJobID: "1", State: "paused", NativeState: "PAUSED",
		ProgressPct: 38, BytesDone: 380, BytesTotal: 1000, SpeedBps: 0})
	if err != nil || d.State != "paused" || d.NativeState != "PAUSED" || d.FinishedAt != nil || d.ProgressPct != 38 {
		t.Fatalf("paused: %+v %v", d, err)
	}
	d, err = s.UpsertDownload(ctx, Download{Adapter: "nzbget", ClientJobID: "1", State: "downloading", NativeState: "DOWNLOADING",
		ProgressPct: 40, BytesDone: 400, SpeedBps: 5})
	if err != nil || d.State != "downloading" || d.ProgressPct != 40 || d.BytesDone != 400 {
		t.Fatalf("resumed: %+v %v", d, err)
	}
}

// The list puts the downloads under way first, a paused one among them, and
// a request's download is the one under way before a finished one.
func TestAPausedDownloadIsListedWithThoseUnderWay(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	for _, q := range []string{
		`INSERT INTO downloads (adapter, client_job_id, wanted_id, state, updated_at) VALUES
		   ('c1', 'done', 'w_a', 'completed', now()),
		   ('c1', 'held', 'w_a', 'paused', now() - interval '1 hour'),
		   ('c1', 'old', 'w_b', 'failed', now() - interval '2 hours')`,
	} {
		if _, err := s.pool.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	list, err := s.ListDownloads(ctx, 100)
	if err != nil || len(list) != 3 || list[0].ClientJobID != "held" || list[1].ClientJobID != "done" {
		t.Fatalf("list: %+v %v; want the paused one first", list, err)
	}
	d, err := s.ActiveDownloadFor(ctx, "w_a")
	if err != nil || d.ClientJobID != "held" || d.State != "paused" {
		t.Fatalf("the download for the request: %+v %v; want the paused one over the finished one", d, err)
	}
}

// A paused download holds its slot: it counts against the limit of downloads
// in flight and keeps its client from being deleted, as one running does;
// a finished one does not.
func TestAPausedDownloadHoldsItsSlot(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	c, err := s.CreateDownloadClient(ctx, sampleClient("worker"), SecretWrite{}, "admin")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpsertDownload(ctx, Download{Adapter: "worker", ClientJobID: "7", State: "paused"}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ActiveDownloads(ctx); err != nil || n != 1 {
		t.Errorf("downloads in flight: %d %v, want the paused one", n, err)
	}
	if n, err := s.ActiveDownloadsOn(ctx, "worker"); err != nil || n != 1 {
		t.Errorf("downloads on the client: %d %v, want the paused one", n, err)
	}
	if err := s.DeleteDownloadClient(ctx, "worker", 0, "admin"); !errors.Is(err, ErrInFlight) {
		t.Fatalf("delete with a paused download: %v, want ErrInFlight", err)
	}
	if _, err := s.UpsertDownload(ctx, Download{Adapter: "worker", ClientJobID: "7", State: "completed"}); err != nil {
		t.Fatal(err)
	}
	if err := s.DeleteDownloadClient(ctx, "worker", c.Generation, "admin"); err != nil {
		t.Fatalf("delete after the download finished: %v", err)
	}
}

// The downloads under way for a title, and how far they have come, hold a
// paused download of a grab still grabbed: its bytes are not done, and it is
// not lost. A finished download is left out.
func TestAPausedDownloadCountsInATitlesProgress(t *testing.T) {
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
	      VALUES ('tg_p', 'series:990901', ARRAY[$1], 'grabbed', 'Paused.Release', 'missing', now() - interval '1 hour'),
	             ('tg_c', 'series:990901', ARRAY[$2], 'grabbed', 'Done.Release', 'missing', now() - interval '1 hour')`, e1, e2)
	exec(`INSERT INTO downloads (adapter, client_job_id, wanted_id, state, progress_pct, bytes_done, bytes_total, started_at)
	      VALUES ('c1', 'jp', 'tg_p', 'paused', 38, 380, 1000, now()),
	             ('c1', 'jc', 'tg_c', 'completed', 100, 1000, 1000, now())`)

	progress, err := s.TitleDownloadProgress(ctx, "series:990901")
	if err != nil || len(progress) != 1 || progress[e1] != 38 {
		t.Errorf("progress %v %v, want 38 for %s alone", progress, err, e1)
	}
	running, err := s.RunningDownloadsOf(ctx, []string{"series:990901"})
	if err != nil {
		t.Fatal(err)
	}
	got := running["series:990901"]
	if len(got) != 1 || got[0].ClientJobID != "jp" || got[0].State != "paused" || got[0].BytesDone != 380 || got[0].BytesTotal != 1000 {
		t.Errorf("running %+v, want the paused download with its bytes", got)
	}
}
