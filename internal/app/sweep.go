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
// was matched to before their window opened, open now, one at a time, each
// claimed right before its search (sweepPass.seen): the release is looked at
// once by the feeds, and would otherwise wait for its target's turn here. The
// due targets of the slice are none of them (store.DueTargetsBy).
func (s *Service) SweepBacklog(ctx context.Context, limit int) error {
	p := s.newPass(ctx, "sweep", "sweep")
	defer p.end()
	o := p.pol.dueOrder()
	n, over, err := p.seen(ctx, limit, o)
	if err != nil || over || n >= limit {
		return err
	}
	due, err := s.st.DueTargetsBy(ctx, limit-n, o)
	if err != nil {
		return err
	}
	p.each(ctx, due)
	return nil
}

// SweepRetries re-examines targets whose searches found nothing or failed and
// whose backoff has expired. Before them it takes, as SweepBacklog does, the
// targets a release in the sources' newest releases was matched to before
// their window opened, open now (sweepPass.seen): it runs more often than the
// backlog sweep, and of the runs that take them first — its own, the backlog
// sweep's, the newest releases' — the first after a window opens searches the
// target and grabs.
func (s *Service) SweepRetries(ctx context.Context, limit int) error {
	p := s.newPass(ctx, "retry", "sweep")
	defer p.end()
	o := p.pol.dueOrder()
	n, over, err := p.seen(ctx, limit, o)
	if err != nil || over || n >= limit {
		return err
	}
	due, err := s.st.RetryableTargetsBy(ctx, limit-n, o)
	if err != nil {
		return err
	}
	p.each(ctx, due)
	return nil
}

// sweepRun is what a pass of the sweep did: the targets it took, of them
// those it searched, with releases an automatic grab may take, without, and
// whose search failed, what it grabbed, and why grabbing stopped for the rest
// of the pass (stopped) or the pass did (halted).
type sweepRun struct {
	taken, searched, found, empty, failed, grabbed int
	stopped, halted                                string
}

// sweepPass is one pass of the sweep — the backlog's, the retries', or the
// newest releases' over the targets they named before their window opened —
// under the policy in force when it began: what names it in its log line
// (what), what its grabs come via, and what it did. grabbing is cleared once
// grabbing stops for the rest of the pass; capped is set when it stopped at
// downloads at once, which frees itself as downloads end. A refusal that
// lasts until someone acts — no client, the storage floor, no room — leaves
// only the target that met it due on the next sweep: searching the rest
// again every sweep would spend the sources' allowance on grabs that cannot
// happen.
type sweepPass struct {
	s                *Service
	what, via        string
	pol              SearchSettings
	grabbing, capped bool
	run              sweepRun
}

func (s *Service) newPass(ctx context.Context, what, via string) *sweepPass {
	pol := s.grabPolicy(ctx)
	return &sweepPass{s: s, what: what, via: via, pol: pol, grabbing: pol.GrabsAnything()}
}

// seen searches, before anything else, the targets a release in the sources'
// newest releases named before their window opened, open now — at most limit
// —, one at a time: each claimed right before its search (store.TakeSeen), so
// no other run takes it meanwhile, and a pass that ends early leaves the rest
// unclaimed, due to the next run. Once grabbing stopped in the pass — no
// slot, no room — or every download slot is taken, it claims no more of them:
// they keep their mark, and the next run takes them first. It returns how
// many it took, and whether the pass is over (step).
func (p *sweepPass) seen(ctx context.Context, limit int, o store.DueOrder) (n int, over bool, err error) {
	for n < limit {
		if ctx.Err() != nil {
			return n, true, nil
		}
		if p.run.stopped != "" {
			return n, false, nil
		}
		if p.grabbing {
			if full, why := p.s.slotsFull(ctx); full {
				p.grabbing, p.run.stopped, p.capped = false, why, true
				return n, false, nil
			}
		}
		ts, err := p.s.st.TakeSeen(ctx, 1, o)
		if err != nil || len(ts) == 0 {
			return n, false, err
		}
		n++
		if p.step(ctx, ts[0]) {
			return n, true, nil
		}
	}
	return n, false, nil
}

// each searches the targets due, in order, until the pass is over (step).
func (p *sweepPass) each(ctx context.Context, due []store.Target) {
	for _, t := range due {
		if p.step(ctx, t) {
			return
		}
	}
}

// step searches one target and, as the policy allows, grabs. It reports
// whether the pass is over: its context ended — a search cut short says
// nothing of its target —, or the gateway does not take grabs.
func (p *sweepPass) step(ctx context.Context, t store.Target) (over bool) {
	s := p.s
	p.run.taken++
	if ctx.Err() != nil {
		return true
	}
	cands, err := s.SearchTarget(ctx, t.ID)
	if ctx.Err() != nil {
		return true
	}
	p.run.searched++
	usable := s.recordSearch(ctx, t, cands, err, &p.pol)
	switch {
	case err != nil:
		p.run.failed++
		return false
	case len(usable) == 0:
		p.run.empty++
		return false
	}
	p.run.found++
	if !p.pol.GrabsAnything() {
		return false
	}
	title, ok := s.autoGrabAllowed(ctx, t)
	if !ok || !p.pol.Grabs(title, t, time.Now()) {
		// The old backlog, with only the new things grabbed on their own:
		// found, and left for the missing view.
		return false
	}
	if !p.grabbing {
		// Grabbing stopped earlier in this pass. At the cap, what the
		// policy takes is found again on the next sweep, as the target
		// that met the cap is, not in twelve hours.
		if p.capped {
			s.foundButWaiting(ctx, t, p.run.stopped)
		}
		return false
	}
	if full, why := s.slotsFull(ctx); full {
		// Nothing more starts this pass. What was found is found again on
		// the next sweep rather than in twelve hours.
		p.grabbing, p.run.stopped, p.capped = false, why, true
		s.foundButWaiting(ctx, t, why)
		return false
	}
	_, err = s.grabBest(ctx, title, t, usable, p.via)
	var capErr atCapacity
	var r refused
	switch {
	case err == nil:
		p.run.grabbed++
	case errors.As(err, &capErr), errors.As(err, &r):
		// No slot, no room, no client: none of the rest would fare
		// better this pass.
		p.grabbing, p.run.stopped, p.capped = false, err.Error(), errors.As(err, &capErr)
		s.foundButWaiting(ctx, t, err.Error())
	default:
		s.targetGrabFailed(ctx, t, err)
	}
	if err != nil && gatewayDown(err) {
		// The gateway is not taking adds: the rest of the slice would be
		// searched — spending the sources' allowance — for grabs that
		// cannot be handed over. It waits for the next run.
		p.run.halted = err.Error()
		return true
	}
	return false
}

// end logs what the pass did, when it took anything, and returns it.
func (p *sweepPass) end() sweepRun {
	run := p.run
	if run.taken == 0 {
		return run
	}
	line := "acquire %s: %d target(s) — %d with candidates, %d empty, %d errored, %d grabbed"
	args := []any{p.what, run.taken, run.found, run.empty, run.failed, run.grabbed}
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
		p.s.notify()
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
