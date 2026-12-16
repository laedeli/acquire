package app

import (
	"context"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/events"
	"github.com/laedeli/acquire/internal/gateway"
	"github.com/laedeli/acquire/internal/store"
)

// laedeli/acquire#99: acquire is ready for a fifth download state, paused:
// not finished, not failed, not moving. One test for each place that reads a
// download's state.

// The repair's test for a job its client still holds: a paused job is not lost.
func TestARepairTakesAPausedJobForOneItsClientHolds(t *testing.T) {
	for state, want := range map[string]bool{"queued": true, "downloading": true, "paused": true, "completed": false, "failed": false, "": false} {
		if got := runs(gateway.JobView{Job: gateway.Job{State: state}}); got != want {
			t.Errorf("runs(%q) = %v, want %v", state, got, want)
		}
	}
	// A paused job is not acted on: nothing is imported, nothing failed.
	if actsOn(gateway.JobView{Job: gateway.Job{State: "paused"}, Files: []string{"/downloads/x"}}) {
		t.Error("a paused job is acted on")
	}
}

// The rule for a stuck download: a torrent that fetches no metadata for an
// hour is stuck, unless its owner paused it.
func TestAPausedDownloadIsNotStuck(t *testing.T) {
	now := time.Now()
	long := now.Add(-5 * time.Hour)
	if why := stuckWithoutMetadata(store.Download{State: "downloading", NativeState: "metaDL", StartedAt: long}, now); why == "" {
		t.Fatal("a download fetching no metadata for hours is not said to be stuck")
	}
	for _, native := range []string{"metaDL", "forcedMetaDL", "pausedDL", ""} {
		if why := stuckWithoutMetadata(store.Download{State: "paused", NativeState: native, StartedAt: long}, now); why != "" {
			t.Errorf("a paused download (%q) is said to be stuck: %q", native, why)
		}
	}
}

// The sums behind a request's progress: a paused download's bytes count as a
// download that is not done; it does not move, so it adds no speed and no time
// left, and it is no reason to say stalled.
func TestAPausedDownloadCountsInARequestsProgress(t *testing.T) {
	now := time.Now()
	v := movieOnItsWay(store.TargetGrabbed)
	paused := store.Download{State: "paused", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000, UpdatedAt: now}

	alone := []store.Download{paused}
	f := requestFacts(v, alone, now, nil, nil, false, factTextMax)
	if f.Downloaded != "62 %" || f.Amount != "1.4 of 2.2 GB" || f.Speed != "" || f.TimeLeft != "" || f.LastReport != "" {
		t.Errorf("facts of a paused download: %s", factsJSON(f))
	}
	p := progressOf(v, alone, now, howFarWords(v, alone, now))
	if p == nil || p.Done == nil || *p.Done != 1_364_000_000 || p.Total == nil || *p.Total != 2_200_000_000 || p.Share == nil || *p.Share != 62 {
		t.Fatalf("progress of a paused download: %+v", p)
	}
	if p.Speed != nil || p.Left != nil || p.Words == WordStalled {
		t.Errorf("a paused download moves: %+v", p)
	}

	// Beside one that downloads: the bytes of both, the speed of the one moving,
	// no time left (one of them has none to give).
	moving := store.Download{State: "downloading", BytesDone: 500_000_000, BytesTotal: 1_000_000_000, SpeedBps: 5_000_000, EtaSec: eta(100), UpdatedAt: now}
	both := []store.Download{paused, moving}
	p = progressOf(v, both, now, howFarWords(v, both, now))
	if p == nil || p.Done == nil || *p.Done != 1_864_000_000 || p.Total == nil || *p.Total != 3_200_000_000 {
		t.Fatalf("progress of both: %+v", p)
	}
	if p.Speed == nil || *p.Speed != 5_000_000 || p.Left != nil {
		t.Errorf("speed and time left of both: %+v", p)
	}
}

// A grab whose client holds its job paused is kept by the stale-grab sweep,
// not given up, and its row says paused.
func TestTheStaleSweepKeepsAPausedGrab(t *testing.T) {
	const one = "Show.Name.S01E01.1080p.WEB.h264-GRP"
	r := newTargetRig(t, one)
	ctx := context.Background()
	_, eps := track(t, r.svc, 4711, "Show Name", 1, true)
	held := r.grabOnJob(t, eps[0], "81")
	appSQL(t, `UPDATE target_grabs SET updated_at = now() - interval '3 days'`)
	v := completedView("81", one)
	v.State, v.NativeState, v.ProgressPct, v.Downloaded, v.Files = "paused", "PAUSED", 40, 400, nil
	r.describes("81", v)

	if freed, err := r.svc.SweepStaleGrabs(ctx); err != nil || freed != 0 {
		t.Fatalf("the sweep freed %d: %v", freed, err)
	}
	if got, _ := r.svc.st.GetTargetGrab(ctx, held.ID); got.State != store.GrabGrabbed {
		t.Errorf("the paused grab: %+v", got)
	}
	if d, _ := r.svc.st.GetDownload(ctx, "nzbget", "81"); d.WantedID != held.ID || d.State != "paused" || d.ProgressPct != 40 {
		t.Errorf("its row: %+v", d)
	}
}

// The service stores the state as it comes, paused too, with the client's word.
func TestOnProgressStoresAPausedState(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	ev := events.DownloadEvent{Adapter: "nzbget", ClientID: "5", State: "paused", NativeState: "PAUSED", ProgressPct: 38}
	if err := r.svc.OnProgress(ctx, ev); err != nil {
		t.Fatal(err)
	}
	if d, err := r.svc.st.GetDownload(ctx, "nzbget", "5"); err != nil || d.State != "paused" || d.NativeState != "PAUSED" || d.FinishedAt != nil {
		t.Errorf("stored: %+v %v", d, err)
	}
}
