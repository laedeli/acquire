package app

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// Sweep limits. These are QUOTA bounds, not throughput knobs.
//
// Three unbounded capability sweeps during planning rate-limited the single
// most important indexer into hard failure, twice, within minutes. A backlog of
// 21,537 episodes searched without a ceiling would ban us permanently — so a
// sweep takes a small slice each time it runs and lets the schedule interval do
// the pacing.
const (
	sweepBatch     = 10
	retryBatch     = 10
	backoffBase    = 30 * time.Minute
	backoffCeiling = 24 * time.Hour
	// A failed release is blocked for long enough that a retry picks something
	// else, but not forever: an indexer outage should not permanently poison a
	// release that is actually fine.
	blockTTL = 14 * 24 * time.Hour
)

// OnScheduleDue is the reactive half of the clock. The clock emits; this acts.
//
// Keeping the decision here rather than in the timer is what makes the work
// replayable: the event is durable in the outbox, so a sweep that dies mid-way
// is redone rather than silently skipped.
func (s *Service) OnScheduleDue(ctx context.Context, name string) error {
	switch name {
	case "backlog-sweep":
		return s.SweepBacklog(ctx, sweepBatch)
	case "retry-failed":
		return s.SweepRetries(ctx, retryBatch)
	case "grab-recovery":
		return s.RecoverGrabs(ctx)
	case "inventory-refresh":
		// TMDB is read in a worker of its own (inventory.go): the download
		// events behind this one wait for nothing.
		s.RequestInventory()
		return nil
	case "rss-sync":
		// The sources' newest releases, read and matched in a worker of
		// their own (rss.go).
		s.wakeRSS()
		return nil
	case "subtitles-sweep":
		// The subtitle worker searches and downloads; the event waits for nothing.
		s.wakeSubtitles()
		return nil
	case "holdings-reconcile":
		// The reconcile asks the catalog about every tracked title; its worker
		// does that, so the download events behind this one wait for nothing.
		s.RequestReconcile()
		return nil
	case "outbox-audit":
		n, err := s.st.OutboxDepth(ctx)
		if err == nil && n > 0 {
			log.Printf("acquire: outbox depth %d", n)
		}
		return err
	}
	return nil
}

// SweepBacklog searches a bounded slice of the backlog: wanted, aired,
// monitored targets of titles whose holdings are known, never searched first,
// then the ones searched longest ago.
//
// Every search records its outcome on its target — found, none or error —
// with when it is due again, so the next sweep takes the next slice instead of
// the same one (store.DueTargets).
//
// It grabs only when the search and grab policy allows it. Searching is cheap
// and reversible; grabbing spends disk and bandwidth and is not. With
// search.autoGrab and search.autoGrabNew off — the default — the sweep only
// searches and records what it would take. With autoGrab on, it grabs the
// best release an automatic grab may take — the episode alone, or one run of
// at most ten episodes in a row that are all missing and the policy lets it
// take (autoCandidates) — bound
// to every target that release covers, and only while a download slot is
// free; a target whose title's holdings are unknown is never grabbed. With
// autoGrabNew on it grabs so the new things only (SearchSettings.Grabs), and
// takes them first, before the old backlog.
//
// Nothing is searched before search.airDelayHours have passed since its air
// date (store.DueOrder): what turns up named for an episode before it was
// broadcast is most often a fake, and a release published before its air date
// is rejected and blocked for it (preAired).
//
// First of all it takes the targets a release in the sources' newest releases
// was matched to before their window opened, open now (store.TakeSeen): the
// release is looked at once by the feeds, and would otherwise wait for its
// target's turn here. They are claimed, so neither the retries' run nor the
// newest releases' run, which take them first too, searches them again.
func (s *Service) SweepBacklog(ctx context.Context, limit int) error {
	o := s.grabPolicy(ctx).dueOrder()
	seen, err := s.st.TakeSeen(ctx, limit, o)
	if err != nil {
		return err
	}
	due, err := s.st.DueTargetsBy(ctx, limit-len(seen), o)
	s.sweep(ctx, "sweep", "sweep", append(seen, due...))
	return err
}

// SweepRetries re-examines targets whose searches found nothing or failed and
// whose backoff has expired. Before them it takes, as SweepBacklog does, the
// targets a release in the sources' newest releases was matched to before
// their window opened, open now (store.TakeSeen): it runs more often than the
// backlog sweep, and of the runs that take them first — its own, the backlog
// sweep's, the newest releases' — the first after a window opens searches the
// target and grabs.
func (s *Service) SweepRetries(ctx context.Context, limit int) error {
	o := s.grabPolicy(ctx).dueOrder()
	seen, err := s.st.TakeSeen(ctx, limit, o)
	if err != nil {
		return err
	}
	due, err := s.st.RetryableTargetsBy(ctx, limit-len(seen), o)
	s.sweep(ctx, "retry", "sweep", append(seen, due...))
	return err
}

// sweepRun is what a pass of the sweep did: the targets it searched, of them
// those with releases an automatic grab may take, those without and those
// whose search failed, what it grabbed, and why grabbing stopped for the rest
// of the pass (stopped) or the pass did (halted).
type sweepRun struct {
	searched, found, empty, failed, grabbed int
	stopped, halted                         string
}

// sweep searches each target and, as the policy allows, grabs; what names
// the pass in its log line, via its grabs.
func (s *Service) sweep(ctx context.Context, what, via string, due []store.Target) sweepRun {
	var run sweepRun
	if len(due) == 0 {
		return run
	}
	pol := s.grabPolicy(ctx)
	grabbing := pol.GrabsAnything()
	// capped: grabbing stopped at downloads at once, which frees itself as
	// downloads end. A refusal that lasts until someone acts — no client, the
	// storage floor, no room — leaves only the target that met it due on the
	// next sweep: searching the rest again every sweep would spend the
	// sources' allowance on grabs that cannot happen.
	capped := false
	for _, t := range due {
		if ctx.Err() != nil {
			break
		}
		cands, err := s.SearchTarget(ctx, t.ID)
		if ctx.Err() != nil {
			break // a search cut short says nothing of its target
		}
		run.searched++
		usable := s.recordSearch(ctx, t, cands, err, &pol)
		switch {
		case err != nil:
			run.failed++
			continue
		case len(usable) == 0:
			run.empty++
			continue
		}
		run.found++
		if !pol.GrabsAnything() {
			continue
		}
		title, ok := s.autoGrabAllowed(ctx, t)
		if !ok || !pol.Grabs(title, t, time.Now()) {
			// The old backlog, with only the new things grabbed on their own:
			// found, and left for the missing tab.
			continue
		}
		if !grabbing {
			// Grabbing stopped earlier in this run. At the cap, what the
			// policy takes is found again on the next sweep, as the target
			// that met the cap is, not in twelve hours.
			if capped {
				s.foundButWaiting(ctx, t, run.stopped)
			}
			continue
		}
		if full, why := s.slotsFull(ctx); full {
			// Nothing more starts this run. What was found is found again on
			// the next sweep rather than in twelve hours.
			grabbing, run.stopped, capped = false, why, true
			s.foundButWaiting(ctx, t, why)
			continue
		}
		_, err = s.grabBest(ctx, title, t, usable, via)
		var capErr atCapacity
		var r refused
		switch {
		case err == nil:
			run.grabbed++
		case errors.As(err, &capErr), errors.As(err, &r):
			// No slot, no room, no client: none of the rest would fare
			// better this run.
			grabbing, run.stopped, capped = false, err.Error(), errors.As(err, &capErr)
			s.foundButWaiting(ctx, t, err.Error())
		default:
			s.targetGrabFailed(ctx, t, err)
		}
		if err != nil && gatewayDown(err) {
			// The gateway is not taking adds: the rest of the slice would be
			// searched — spending the sources' allowance — for grabs that
			// cannot be handed over. It waits for the next run.
			run.halted = err.Error()
			break
		}
	}
	line := "acquire %s: %d target(s) — %d with candidates, %d empty, %d errored, %d grabbed"
	args := []any{what, len(due), run.found, run.empty, run.failed, run.grabbed}
	if run.stopped != "" {
		line += "; stopped grabbing: %s"
		args = append(args, run.stopped)
	}
	if run.halted != "" {
		line += "; stopped: the gateway does not take grabs now: %s"
		args = append(args, run.halted)
	}
	log.Printf(line, args...)
	if run.grabbed > 0 {
		s.notify()
	}
	return run
}

// autoGrabAllowed reports whether the sweep may grab a target it found
// releases for, and its title: only a wanted target, monitored with its
// title, of a title whose holdings are known. The setting itself the caller
// checked.
func (s *Service) autoGrabAllowed(ctx context.Context, t store.Target) (store.Title, bool) {
	title, err := s.st.TitleByID(ctx, t.TitleID)
	switch {
	case err != nil:
		return store.Title{}, false
	case !title.HoldingsKnown():
		// Nothing says it is not on disk: never grabbed automatically.
		return title, false
	case !title.Monitored || !t.Monitored || t.State != store.TargetWanted:
		return title, false
	}
	return title, true
}

// foundButWaiting records that a target's releases were found but not grabbed
// for now, and makes it due again on the next sweep.
func (s *Service) foundButWaiting(ctx context.Context, t store.Target, why string) {
	_ = s.st.RecordSearch(ctx, t.ID, store.SearchRecord{Outcome: store.SearchFound, Again: backoffBase,
		Detail: clip("found; not grabbed yet: "+why, 300)})
}

// BlockFailedRelease is called when a download fails. It is the difference
// between a retry and an identical retry.
func (s *Service) BlockFailedRelease(ctx context.Context, targetID, releaseTitle, indexer, reason string) error {
	if releaseTitle == "" {
		return nil
	}
	if err := s.st.Block(ctx, releaseTitle, targetID, indexer, reason, blockTTL); err != nil {
		return err
	}
	_ = s.st.RecordHistory(ctx, store.HistoryEntry{
		Kind: "blocked", Subject: targetID, Title: releaseTitle,
		Indexer: indexer, Reason: reason,
	})
	return nil
}
