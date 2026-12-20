package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"time"

	"github.com/laedeli/acquire/internal/endpoint"
	"github.com/laedeli/acquire/internal/events"
	"github.com/laedeli/acquire/internal/gateway"
	"github.com/laedeli/acquire/internal/release"
	"github.com/laedeli/acquire/internal/store"
)

// Grabs bound to targets.
//
// A target grab is one release handed to a download client for the targets
// it covers: one episode, a file of several episodes, a season pack, or a
// movie. It comes from the sweep (with search.autoGrab), from the console's
// missing view (a search and grab per episode or in bulk, done by a worker one
// at a time), from a pick among a target's typed search results, or from a
// manual search result that names episodes of a tracked series.
//
// Each covered target walks
//
//	wanted → grabbed → downloaded → held
//
// or ends failed, with the reason in its detail; waiting is a downloaded
// target the catalog does not take yet (it has no ingest by identity). Only
// its release fails a target — its download failed, the download held no
// file for it, the catalog refused the file — and such a target is wanted
// again after a wait, six hours doubling to two days, the releases that
// failed it blocked, until it failed five times (grab-recovery). A grab that
// cannot happen, a cancelled download and a grab nothing is heard of give the
// targets back as wanted. The download's files go into the catalog by
// identity (targetimport.go); the library's own word on what it holds comes
// from holdings.go.

const (
	// targetGrabTick is how often the grab worker looks for queued grabs when
	// nothing woke it; targetGrabLease holds a claimed one against a second
	// replica while it is searched and grabbed.
	targetGrabTick  = 30 * time.Second
	targetGrabLease = 10 * time.Minute
	// slotWait is how long a queued grab waits when as many downloads as the
	// policy allows are in flight. It is not searched meanwhile: a search
	// whose result cannot be grabbed spends a source's allowance for nothing.
	slotWait = 2 * time.Minute
	// foundAgain is when a target whose search found something is due again
	// while it stays wanted (the sweep searches without grabbing, or the grab
	// was refused).
	foundAgain = 12 * time.Hour
)

func newTargetGrabID() string {
	return store.TargetGrabPrefix + strings.ReplaceAll(time.Now().UTC().Format("20060102150405.000000000"), ".", "")
}

// coords names a target as scene names do: S04E07, or "movie".
func coords(t store.Target) string {
	if t.SeasonNumber == nil || t.EpisodeNumber == nil {
		return "movie"
	}
	return fmt.Sprintf("S%02dE%02d", *t.SeasonNumber, *t.EpisodeNumber)
}

// aired reports whether an episode target has aired: a season pack holds
// only those.
func aired(t store.Target, now time.Time) bool {
	return t.AirDate != nil && !t.AirDate.After(now)
}

// covering returns the targets of a title a release holds, and what its name
// says it holds: the movie for a movie; for a series every target the name's
// episodes or seasons cover — of a season pack, the aired ones. A release
// whose name says nothing covers only the target it was found for. anchor,
// when set, must be among them.
func (s *Service) covering(ctx context.Context, title store.Title, anchor store.Target, name string) ([]store.Target, release.Coverage, error) {
	if title.Kind == "movie" {
		if anchor.ID == "" {
			t, err := s.st.TargetAt(ctx, title.ID, nil, nil)
			if err != nil {
				return nil, release.Coverage{}, noTargetErr(title.Title)
			}
			anchor = t
		}
		return []store.Target{anchor}, release.Coverage{}, nil
	}
	cov := release.ParseCoverage(name)
	if !cov.Found {
		if anchor.ID == "" {
			return nil, cov, because(fmt.Errorf("%s names no episode or season of %s", name, title.Title),
				store.TargetCause{Code: store.CauseNamesNoEpisode, Release: name})
		}
		return []store.Target{anchor}, cov, nil
	}
	all, err := s.st.TitleTargets(ctx, title.ID)
	if err != nil {
		return nil, cov, err
	}
	now := time.Now()
	var out []store.Target
	for _, t := range all {
		if t.SeasonNumber == nil || t.EpisodeNumber == nil || !cov.Covers(*t.SeasonNumber, *t.EpisodeNumber) {
			continue
		}
		if cov.Pack() && !aired(t, now) {
			continue
		}
		out = append(out, t)
	}
	if anchor.ID != "" {
		found := false
		for _, t := range out {
			found = found || t.ID == anchor.ID
		}
		if !found {
			return nil, cov, wrongEpisodeErr(name, anchor)
		}
	}
	if len(out) == 0 {
		return nil, cov, noTrackedEpisodeErr(name, title.Title)
	}
	return out, cov, nil
}

// noTargetErr is a title with no target to grab for, with its cause.
func noTargetErr(title string) error {
	return because(fmt.Errorf("%s has no target to grab for", title), store.TargetCause{Code: store.CauseNoTarget})
}

// wrongEpisodeErr is a release that does not hold the target's episode, with its cause. The
// code is true for an anchor that is an episode (it has a season and an episode number): for
// any other the reason carries no cause, and the sentence ("… does not hold movie") is read.
func wrongEpisodeErr(name string, anchor store.Target) error {
	err := fmt.Errorf("%s does not hold %s", name, coords(anchor))
	if anchor.SeasonNumber == nil || anchor.EpisodeNumber == nil {
		return err
	}
	return because(err, store.TargetCause{Code: store.CauseWrongEpisode, Release: name})
}

// noTrackedEpisodeErr is a release that holds no episode acquire tracks of the title, with its cause.
func noTrackedEpisodeErr(name, title string) error {
	return because(fmt.Errorf("%s holds no episode acquire tracks of %s", name, title),
		store.TargetCause{Code: store.CauseNoTrackedEpisode, Release: name})
}

// answerLostDetail is what a target reserved by an add whose answer was lost
// says until the download's events, or the stale-grab sweep, settle it.
const answerLostDetail = "handed to the gateway, but its answer was lost: waiting for the download's events"

// grabRelease hands one release to a download client for the targets of a
// title it covers, bound to them: reserved first (so no second grab takes
// them meanwhile), handed over, then bound to the client's job. A hand-over
// that does not happen gives the targets back as they were (handOverFailed).
// Once the add is sent it and its bookkeeping run to their end even if the
// caller goes away. anchor is the target the grab is for, or empty for a
// release found by name.
func (s *Service) grabRelease(ctx context.Context, title store.Title, anchor store.Target, c Candidate, via string) (store.TargetGrab, error) {
	targets, cov, err := s.covering(ctx, title, anchor, c.Title)
	if err != nil {
		return store.TargetGrab{}, notCovered{err}
	}
	ids := make([]string, 0, len(targets))
	for _, t := range targets {
		ids = append(ids, t.ID)
	}
	covers := cov.String()
	if covers == "" && title.Kind != "movie" && len(targets) == 1 {
		covers = coords(targets[0])
	}
	g := newGrab(title, c, via, covers)
	// Without a definition source's secret settings either, nor its
	// download link.
	red := s.redactor(ctx)
	g.Source, g.ReleaseGUID = red.shown(c.IndexerID, c.definition, c.link, c.GUID), red.guid(c.IndexerID, c.definition, c.GUID)
	// Reserved under the cap on downloads at once, counted and taken in one
	// step: the sweep, the feeds and the grab queue cannot both take the
	// last slot.
	g, err = s.st.ReserveTargetGrabWithin(ctx, g, anchor.ID, ids, s.grabPolicy(ctx).MaxConcurrentGrabs)
	var full *store.AtCapacityError
	if errors.As(err, &full) {
		return store.TargetGrab{}, reservationFull(full)
	}
	if err != nil {
		return store.TargetGrab{}, err
	}
	return s.handOverGrab(ctx, title, g, c)
}

// newGrab is the grab of a release for a title, not reserved yet: its id, where
// it comes from, what it covers, and the release with its link redacted.
func newGrab(title store.Title, c Candidate, via, covers string) store.TargetGrab {
	g := store.TargetGrab{
		ID: newTargetGrabID(), TitleID: title.ID, Via: via,
		ReleaseTitle: c.Title, Covers: covers, Indexer: c.Indexer, ReleaseGUID: c.GUID,
		Protocol: c.Protocol, SizeBytes: c.Size, Reason: c.Reason, Source: endpoint.Redact(c.link),
	}
	if c.IndexerID > 0 {
		id := c.IndexerID
		g.IndexerID = &id
	}
	if c.Protocol == "torrent" {
		n := int32(c.Seeders)
		g.Seeders = &n
	}
	return g
}

// handOverGrab hands a reserved grab's release to a download client — routed
// and admitted by the storage guard as every hand-over is (handOff) — and
// binds the grab to the client's job. A hand-over that does not happen gives
// the reservation back (handOverFailed). Once the add is sent it and its
// bookkeeping run to their end even if the caller goes away.
func (s *Service) handOverGrab(ctx context.Context, title store.Title, g store.TargetGrab, c Candidate) (store.TargetGrab, error) {
	covers := g.Covers
	label := strings.TrimSpace(title.Title + " " + covers)
	out, err := s.handOff(ctx, handoff{
		WantedID: g.ID, Title: label, Link: c.link, Protocol: c.Protocol,
		ReleaseTitle: c.Title, Indexer: c.Indexer, IndexerID: c.IndexerID, ReleaseGUID: c.GUID,
		Size: c.Size, Seeders: g.Seeders, Reason: c.Reason, Replaces: g.ReplacesItemID != "", Definition: c.definition,
	})
	// What follows records what became of the hand-over: the gateway may have
	// the release, whether or not the caller still waits.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
	defer cancel()
	if err != nil {
		s.handOverFailed(wctx, g, c, err)
		return store.TargetGrab{}, err
	}

	g.Adapter, g.ClientJobID, g.Protocol = out.Client.ID, out.JobID, out.Protocol
	if s.box.Enabled() && c.link != "" {
		table, id, field := store.TargetGrabAAD(g.ID)
		if ct, kid, err := s.box.Seal(table, id, field, []byte(c.link)); err == nil {
			g.SourceCT, g.SourceKID = ct, kid
		}
	}
	what := covers
	if what == "" {
		what = title.Title
	}
	detail := "grabbed " + protoLabel(out.Protocol) + " " + what + " from " + c.Indexer + " via " + out.Client.ID
	if c.Indexer == "" {
		detail = "grabbed " + what + " via " + out.Client.ID
	}
	bound, err := s.st.BindTargetGrab(wctx, g, clip(detail, 300), nil)
	if err != nil {
		// The download is on its way and its events carry the grab's id: the
		// completed event binds it then (onTargetCompleted).
		log.Printf("acquire: bind target grab %s to %s/%s: %v", g.ID, out.Client.ID, out.JobID, err)
		bound = g
	}
	reason := fmt.Sprintf("%s for %d target(s) of %s", g.Via, len(bound.TargetIDs), title.Title)
	if g.ReplacesItemID != "" {
		reason = fmt.Sprintf("%s of the file of item %s, %s", g.Via, g.ReplacesItemID, title.Title)
		_ = s.st.ReplaceSaid(wctx, bound, replacing(g, "its file is being replaced: "+detail))
	}
	_ = s.st.RecordHistory(wctx, store.HistoryEntry{
		Kind: "grabbed", Subject: g.ID, Title: c.Title, Indexer: c.Indexer, Protocol: out.Protocol,
		SizeMb: c.Size >> 20, Score: c.Score, Reason: clip(reason, 300),
	})
	s.notify()
	return bound, nil
}

// handOverFailed settles a reservation whose release did not reach a client.
// An add whose answer was lost keeps it: the gateway may have the release,
// and its events bind the grab (onTargetCompleted) or the stale-grab sweep
// gives it up. Anything else gives the targets back as they were — a release
// that cannot be had blocked for them first, so the next grab takes another.
func (s *Service) handOverFailed(ctx context.Context, g store.TargetGrab, c Candidate, err error) {
	var lost answerLost
	if errors.As(err, &lost) {
		why := clip(answerLostDetail+" ("+lost.Error()+")", 300)
		_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabPending, why)
		if g.ReplacesItemID != "" {
			// A replacement's target is held, and says so first.
			_ = s.st.ReplaceSaid(ctx, g, replacing(g, "its file is being replaced: "+why))
		} else {
			for _, id := range g.TargetIDs {
				_ = s.st.SetTargetDetail(ctx, id, why)
			}
		}
		log.Printf("acquire: grab %s: %v; its reservation stays for the download's events", g.ID, err)
		return
	}
	var bad badRelease
	if errors.As(err, &bad) {
		for _, id := range g.TargetIDs {
			_ = s.BlockFailedRelease(ctx, id, c.Title, c.Indexer, clip(bad.Error(), 200))
		}
	}
	if rerr := s.st.ReleaseTargetGrab(ctx, g.ID); rerr != nil {
		log.Printf("acquire: release the reservation %s: %v", g.ID, rerr)
	}
}

// GrabTarget searches one target with its typed search and grabs the best
// release an automatic grab may take (autoCandidates), bound to every target
// that release covers. The search's outcome is recorded on the target either
// way. A target that is held or in flight is refused (store.NotGrabbableError).
func (s *Service) GrabTarget(ctx context.Context, targetID, via string) (store.TargetGrab, error) {
	t, title, err := s.st.TargetWithTitle(ctx, targetID)
	if err != nil {
		return store.TargetGrab{}, err
	}
	if !store.Grabbable(t.State) {
		return store.TargetGrab{}, &store.NotGrabbableError{TargetID: t.ID, State: t.State, Detail: t.Detail}
	}
	if title.HeldForApproval() {
		return store.TargetGrab{}, errAwaitsApproval
	}
	cands, err := s.SearchTarget(ctx, targetID)
	if cerr := ctx.Err(); cerr != nil {
		// Cut short — a shutdown, a caller gone: no word on the target.
		return store.TargetGrab{}, unavailable{error: contextDone(cerr)}
	}
	usable := s.recordSearch(ctx, t, cands, err, nil)
	if err != nil {
		return store.TargetGrab{}, searchFailed{err}
	}
	if len(usable) == 0 {
		if n := preAiredCount(cands); n > 0 {
			return store.TargetGrab{}, onlyPreAired{found: len(cands), preAired: n, what: title.Title + " " + coords(t)}
		}
		return store.TargetGrab{}, fmt.Errorf("%w for %s %s", errNoReleases, title.Title, coords(t))
	}
	return s.grabBest(ctx, title, t, usable, via)
}

// errAwaitsApproval: a grab of a title a request awaiting an admin's
// approval asked for. The admin approves the request first.
var errAwaitsApproval = because(errors.New("its request awaits an admin's approval: approve it in the requests view first"),
	store.TargetCause{Code: store.CauseAwaitsApproval})

// searchFailed is a target's search that could not be done: no source to
// ask, every source failing. It says nothing about the target.
type searchFailed struct{ error }

func (e searchFailed) Unwrap() error { return e.error }

// notCovered is a release that holds nothing a grab could be bound to — not
// the target it was picked for, or no episode acquire tracks. Nothing was
// grabbed; it says nothing about the target either.
type notCovered struct{ error }

func (e notCovered) Unwrap() error { return e.error }

// grabBest grabs the first of the ranked releases that can be grabbed: a
// source out of release downloads for today, and a release that cannot be had
// (blocked for its targets now), pass to the next.
func (s *Service) grabBest(ctx context.Context, title store.Title, t store.Target, ranked []Candidate, via string) (store.TargetGrab, error) {
	// A title a rule's approval alone wants is grabbed within the rule's
	// limits, on its own.
	ranked, err := s.withinRule(ctx, title, ranked, via)
	if err != nil {
		return store.TargetGrab{}, err
	}
	var lastErr error
	for _, c := range ranked {
		g, err := s.grabRelease(ctx, title, t, c, via)
		var bad badRelease
		if errors.Is(err, errGrabLimit) || errors.As(err, &bad) {
			lastErr = err
			continue
		}
		return g, err
	}
	return store.TargetGrab{}, lastErr
}

// GrabTargetCandidate grabs a release picked among a target's typed search
// results, bound to every wanted target it covers — a season pack too, which
// an automatic grab never takes.
func (s *Service) GrabTargetCandidate(ctx context.Context, targetID string, c Candidate) (store.TargetGrab, error) {
	if err := s.resolveCandidate(&c); err != nil {
		return store.TargetGrab{}, err
	}
	t, title, err := s.st.TargetWithTitle(ctx, targetID)
	if err != nil {
		return store.TargetGrab{}, err
	}
	if c.Reason == "" {
		c.Reason = "picked manually"
	}
	g, err := s.grabRelease(ctx, title, t, c, "pick")
	if err != nil {
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		s.targetGrabFailed(wctx, t, err)
	}
	return g, err
}

// targetGrabFailed records why a grab of a target did not happen. Nothing
// that keeps a grab from happening fails its target: what fails a target is
// its release's download or hand-over, never the grab's way there. A search
// that could not be done, nothing to grab, a refusal (no client, no room, no
// slot, the gateway's configuration) and the store failing say so on it; a
// source or gateway that cannot be had for now makes it due again on a later
// sweep; a release that cannot be had is blocked for it already
// (handOverFailed); an add whose answer was lost says so already.
func (s *Service) targetGrabFailed(ctx context.Context, t store.Target, err error) {
	var ng *store.NotGrabbableError
	var sf searchFailed
	var un unavailable
	var lost answerLost
	switch {
	case err == nil, errors.As(err, &ng), errors.Is(err, errStaleRelease), errors.As(err, &lost):
		return
	case errors.As(err, &sf):
		_ = s.st.SetTargetDetail(ctx, t.ID, clip("search failed: "+sf.Error(), 300))
	case errors.Is(err, errNoReleases):
		_ = s.st.SetTargetDetail(ctx, t.ID, clip("searched: "+err.Error(), 300))
	case errors.As(err, &un):
		s.foundButWaiting(ctx, t, un.Error())
		s.setNotGrabbed(ctx, t.ID, err)
	default:
		s.setNotGrabbed(ctx, t.ID, err)
	}
	s.notify()
}

// gatewayDown reports whether a grab's error is the gateway not taking adds
// — out of reach, failing, its answer lost, refusing them: no other grab
// would reach a client now.
func gatewayDown(err error) bool {
	var un unavailable
	var lost answerLost
	var gr gatewayRefused
	return (errors.As(err, &un) && un.gateway) || errors.As(err, &lost) || errors.As(err, &gr)
}

// recordSearch records a target search's outcome — found, none or error —
// with when the target is due again, and returns the releases an automatic
// grab may take (autoCandidates; pol for a grab that comes on its own).
// Recording every outcome is what makes the sweep rotate. A release published
// before the target aired is skipped, saying so — never blocked: the date it
// is told by may be a guess, and a person may pick it.
func (s *Service) recordSearch(ctx context.Context, t store.Target, cands []Candidate, err error, pol *SearchSettings) []Candidate {
	if err != nil {
		// A search that errors is a failure to LOOK, not evidence of absence,
		// so it backs off rather than marking anything.
		_ = s.st.RecordSearch(ctx, t.ID, store.SearchRecord{Outcome: store.SearchError,
			Detail: clip(err.Error(), 300), Base: backoffBase, Max: backoffCeiling})
		return nil
	}
	usable := s.autoCandidates(ctx, t, cands, pol)
	if len(usable) == 0 {
		// Nothing usable is also not proof of absence — a typed query to an
		// indexer without id support returns zero with no error — so this
		// backs off too and will be asked again later.
		detail := searchNone(len(cands), preAiredCount(cands))
		_ = s.st.RecordSearch(ctx, t.ID, store.SearchRecord{Outcome: store.SearchNone,
			Detail: detail, Base: backoffBase, Max: backoffCeiling})
		return nil
	}
	best := usable[0]
	_ = s.st.RecordSearch(ctx, t.ID, store.SearchRecord{Outcome: store.SearchFound, Again: foundAgain,
		Detail: clip(fmt.Sprintf(searchFoundFormat, len(usable), best.Title, best.Indexer, best.Score), 300)})
	_ = s.st.RecordHistory(ctx, store.HistoryEntry{
		Kind: "searched", Subject: t.ID, Title: best.Title,
		Indexer: best.Indexer, Protocol: best.Protocol,
		SizeMb: best.Size / (1024 * 1024), Score: best.Score,
		Reason: fmt.Sprintf("%d candidate(s), best via %s", len(usable), best.MatchedVia),
	})
	return usable
}

// ── the grab queue (the console's missing view) ─────────────────────────────

// RequestTargetGrabs queues a search and grab for each target named that can
// be grabbed, done by the worker one at a time, and returns the ones queued.
func (s *Service) RequestTargetGrabs(ctx context.Context, ids []string) ([]string, error) {
	queued, _, err := s.RequestTargetGrabsWhy(ctx, ids)
	return queued, err
}

// RequestTargetGrabsWhy is RequestTargetGrabs that also counts, by reason, the
// distinct targets it did not queue (store.SkippedBy).
func (s *Service) RequestTargetGrabsWhy(ctx context.Context, ids []string) ([]string, store.SkippedBy, error) {
	queued, by, err := s.st.RequestTargetGrabsWhy(ctx, ids)
	if err != nil {
		return nil, store.SkippedBy{}, err
	}
	if len(queued) > 0 {
		s.wakeTargetGrabs()
		s.notify()
	}
	return queued, by, nil
}

func (s *Service) wakeTargetGrabs() {
	select {
	case s.grabWake <- struct{}{}:
	default:
	}
}

// RunTargetGrabs works through queued grabs until ctx ends.
func (s *Service) RunTargetGrabs(ctx context.Context) {
	if s.st == nil {
		return
	}
	t := time.NewTicker(targetGrabTick)
	defer t.Stop()
	for {
		for ctx.Err() == nil && s.targetGrabNext(ctx) {
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.grabWake:
		}
	}
}

// targetGrabNext works on the queued grab due first, if any, and reports
// whether there was one. While no download slot is free it waits, unsearched;
// a grab refused for another reason (no client, no room) is taken off the
// queue saying why, since asking again would only spend allowance.
func (s *Service) targetGrabNext(ctx context.Context) bool {
	id, ok, err := s.st.ClaimTargetGrab(ctx, targetGrabLease)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("acquire: claim a queued grab: %v", err)
		}
		return false
	}
	if !ok {
		return false
	}
	if full, why, cause := s.slotsHeld(ctx); full {
		wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		sentence, given := queuedForSlot(why, cause)
		_ = s.st.DeferTargetGrabRequest(wctx, id, slotWait, clip(sentence, 300), given)
		return true
	}
	_, err = s.GrabTarget(ctx, id, "missing")
	// Recorded whether or not ctx ended meanwhile, and after the grab, which
	// may take longer than any wait set before it.
	wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if sentence, given, refused := queuedByRefusal(err); refused {
		_ = s.st.DeferTargetGrabRequest(wctx, id, slotWait, clip(sentence, 300), given)
		return true
	}
	if err != nil && ctx.Err() != nil {
		// Cut short by a shutdown: it stays queued, for whoever runs next.
		_ = s.st.DeferTargetGrabRequest(wctx, id, 0, store.QueuedForGrabText, nil)
		return true
	}
	_ = s.st.FinishTargetGrabRequest(wctx, id)
	if err != nil {
		s.targetGrabFailed(wctx, store.Target{ID: id}, err)
	}
	s.notify()
	return true
}

// ── the download's events ──────────────────────────────────────────────────

// targetGrabOf finds the target grab a download event is about: by the id the
// gateway echoes, else — a restarted gateway forgot it — by the client job,
// whose grab is the newest handed to it (store.FindTargetGrabByJob) when the
// job is named after that grab's release (jobIsGrabs). One that is not is
// another download under the id: the grab's own download is gone, and the
// grab is given up, its targets wanted again (giveUpToAnother).
func (s *Service) targetGrabOf(ctx context.Context, ev events.DownloadEvent) (store.TargetGrab, bool) {
	if s.st == nil {
		return store.TargetGrab{}, false
	}
	if store.IsTargetGrab(ev.WantedID) {
		g, err := s.st.GetTargetGrab(ctx, ev.WantedID)
		return g, err == nil
	}
	if ev.WantedID == "" {
		g, err := s.st.FindTargetGrabByJob(ctx, ev.Adapter, ev.ClientID)
		if err != nil {
			return store.TargetGrab{}, false
		}
		if name := jobName(ev.Title, ev.Files); !s.jobIsGrabsOf(ctx, g, name, ev.ClientType) {
			s.giveUpToAnother(ctx, g, name)
			return store.TargetGrab{}, false
		}
		return g, true
	}
	return store.TargetGrab{}, false
}

// inFlightGrab binds a grab an event names whose bind never landed — the
// add's answer was lost — to the event's job, and reports whether the event
// moves anything: a grab with a client (bound now, or before) that is not done
// (imported) nor given up (failed). A repeated or late event for a grab that
// is done or given up moves nothing, and neither does one of a grab whose job
// id the client gave to a newer grab since: its download is gone, and the job
// is the newer grab's (store.JobReused).
func (s *Service) inFlightGrab(ctx context.Context, g store.TargetGrab, ev events.DownloadEvent) (store.TargetGrab, bool, error) {
	if reused, err := s.st.JobReused(ctx, ev.Adapter, ev.ClientID, g.ID); err != nil || reused {
		return g, false, err
	}
	if g.State == store.GrabPending {
		g.Adapter, g.ClientJobID = ev.Adapter, ev.ClientID
		bound, err := s.st.BindTargetGrab(ctx, g, "grabbed", nil)
		if err != nil {
			return g, false, err
		}
		g = bound
	}
	return g, g.State == store.GrabGrabbed || g.State == store.GrabDownloaded, nil
}

// errImportWaits: a target grab's download finished while its client job still
// held the import of another download that had the job id before, not
// finished (store.ErrImportBusy). Nothing was queued; the grab is downloaded,
// saying so, and the grab recovery queues its import once the other one is
// done.
var errImportWaits = errors.New("its import waits for another download's on the same job id")

// onTargetCompleted: the download of a target grab finished. Its targets move
// from grabbed to downloaded and the download is queued for the import worker,
// which copies its files into the arrivals when they lie outside them and hands
// each over by identity (targetimport.go). A repeat of the event queues
// nothing twice, and a target that failed meanwhile stays failed, for its
// recovery.
//
// Only an import queued, or this grab's queued before, moves the targets as
// handed on: a job id the client gave again may still hold another download's
// import, which is not replaced while it runs (errImportWaits).
func (s *Service) onTargetCompleted(ctx context.Context, g store.TargetGrab, ev events.DownloadEvent) error {
	_, err := s.completeTargetGrab(ctx, g, ev)
	return err
}

// completion is what a completed event did with its grab.
type completion int

const (
	// completedNothing: the grab is done, given up, or its job id a newer
	// grab's — nothing moved.
	completedNothing completion = iota
	// completedQueued: its import was queued now.
	completedQueued
	// completedBefore: its import was queued before — a repeat of the event.
	completedBefore
)

// completeTargetGrab is onTargetCompleted, saying what it did.
func (s *Service) completeTargetGrab(ctx context.Context, g store.TargetGrab, ev events.DownloadEvent) (completion, error) {
	g, moves, err := s.inFlightGrab(ctx, g, ev)
	if err != nil || !moves {
		return completedNothing, err
	}
	created, err := s.st.EnqueueImport(ctx, store.Import{
		Adapter: ev.Adapter, ClientJobID: ev.ClientID, WantedID: g.ID, Files: ev.Files,
	})
	var busy *store.ImportBusyError
	switch {
	case errors.As(err, &busy):
		why := clip(fmt.Sprintf("downloaded; not copied into the library yet: %s gave its job id %s to an earlier download, "+
			"whose import is not done (%s); queued once it is", ev.Adapter, ev.ClientID, busy.State), 300)
		_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabDownloaded, why)
		_, _ = s.st.MoveGrabTargets(ctx, g.ID, []string{store.TargetGrabbed, store.TargetDownloaded}, store.TargetDownloaded, why)
		_ = s.st.ReplaceSaid(ctx, g, replacing(g, "its new file is "+why))
		log.Printf("acquire: grab %s: its import waits: %s/%s still holds the import of %s (%s)",
			g.ID, ev.Adapter, ev.ClientID, busy.WantedID, busy.State)
		s.notify()
		return completedNothing, fmt.Errorf("%w: %v", errImportWaits, busy)
	case err != nil:
		// The store failing says nothing of the targets: they stay grabbed,
		// for the event's repeat or the stale-grab sweep.
		log.Printf("acquire: queue the import of %s: %v", g.ID, err)
		return completedNothing, err
	}
	done := completedQueued
	if !created {
		done = completedBefore
	}
	if !created && g.State == store.GrabDownloaded {
		return done, nil
	}
	_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabDownloaded, "downloaded")
	detail := "downloaded; handing it over to the library"
	if files := s.mapEventFiles(ctx, ev); len(files) > 0 && s.copiesIntoArrivals(files[0]) {
		detail = "downloaded; copying into the library"
	}
	// Targets downloaded already waited for another download's import to end.
	_, _ = s.st.MoveGrabTargets(ctx, g.ID, []string{store.TargetGrabbed, store.TargetDownloaded}, store.TargetDownloaded, detail)
	_ = s.st.ReplaceSaid(ctx, g, replacing(g, "its new file is downloaded; it goes to the catalog, which replaces the file it has with it"))
	s.wakeImports()
	s.notify()
	return done, nil
}

// onTargetFailed: the download of a target grab failed. Its targets that are
// still its own and grabbed fail by their release, with the client's reason:
// the release is blocked for each of them so that the next grab picks
// another, and they are wanted again after a wait (failure recovery). A grab
// whose download finished already, or that was given up, moves nothing.
func (s *Service) onTargetFailed(ctx context.Context, g store.TargetGrab, ev events.DownloadEvent) error {
	_, err := s.failTargetGrab(ctx, g, ev)
	return err
}

// failTargetGrab is onTargetFailed, saying whether it failed the grab.
func (s *Service) failTargetGrab(ctx context.Context, g store.TargetGrab, ev events.DownloadEvent) (bool, error) {
	g, moves, err := s.inFlightGrab(ctx, g, ev)
	if err != nil || !moves || g.State != store.GrabGrabbed {
		return false, err
	}
	detail := ev.Error
	if detail == "" {
		detail = "download failed"
	}
	_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabFailed, clip(detail, 300))
	_, _ = s.st.FailGrabTargets(ctx, g.ID, g.TargetIDs, []string{store.TargetGrabbed}, clip("download failed: "+detail, 300), true)
	for _, id := range g.TargetIDs {
		_ = s.BlockFailedRelease(ctx, id, g.ReleaseTitle, g.Indexer, clip(detail, 200))
	}
	// A replacement's target is held, and stays so: only its line changes.
	_ = s.st.ReplaceSaid(ctx, g, replacing(g, "its file was not replaced: the download failed ("+detail+
		"), that release blocked for it; the library keeps the file it has"))
	s.notify()
	return true, nil
}

// cancelTargetGrab gives up the target grab of a download someone cancelled
// at once, instead of on a gateway event that may never come: the grab fails
// (cancelled), its targets are wanted again with the release blocked for them
// — whoever cancelled the download did not want it — and a hand-over still
// waiting for the catalog stops, its copies deleted.
func (s *Service) cancelTargetGrab(ctx context.Context, adapter, jobID string) {
	g, err := s.st.FindTargetGrabByJob(ctx, adapter, jobID)
	if err != nil || (g.State != store.GrabPending && g.State != store.GrabGrabbed && g.State != store.GrabDownloaded) {
		return
	}
	why := "cancelled: its download was removed from the client; " + afterward(g, "wanted again") + ", that release blocked for it"
	switch _, err := s.st.FreeTargetGrab(ctx, g.ID, why); {
	case errors.Is(err, store.ErrNotInFlight):
		return // imported or given up meanwhile
	case err != nil:
		log.Printf("acquire: give up the cancelled grab %s: %v", g.ID, err)
		return
	}
	for _, id := range g.TargetIDs {
		_ = s.BlockFailedRelease(ctx, id, g.ReleaseTitle, g.Indexer, "its download was cancelled")
	}
	_ = s.st.ReplaceSaid(ctx, g, replacing(g, "its file was not replaced: "+why))
	// The job's import may be another grab's, on a job id the client gave again.
	if im, err := s.st.GetImport(ctx, adapter, jobID); err == nil && im.WantedID == g.ID && im.State == store.ImportPending {
		im.State, im.Detail, im.NextAt = store.ImportDone, "the grab was cancelled; nothing more handed over", time.Now()
		_ = s.st.SaveImport(ctx, im)
	}
	s.dropCopies(g.ID, s.untakenCopies(ctx, g.ID))
}

// staleGrabAge is how long a grab in flight may go without a word of it — no
// event of its download, nothing done with it — before the stale-grab sweep
// asks the gateway whether it still knows it.
const staleGrabAge = 48 * time.Hour

// SweepStaleGrabs gives up the grabs in flight that nothing was heard of for
// two days and the gateway does not know, by the grab's id or by its client
// job: a hand-over that died before its job was bound, a job its client lost,
// events that never came. Their targets are wanted again. Before one is given
// up, its client is asked what its job is: one that completed is imported and
// one that failed failed, not given up, and one the client works on still is
// kept, its row refreshed (finishedUnseen). A grab whose job id the client gave to a
// newer grab since is given up without asking: its download is gone, and the
// job the id names is the newer grab's. A gateway that cannot be asked gives
// nothing up: no grab is given up on a guess.
//
// The sweep runs where the schedule's event is handled, so what it asks is
// bounded: at most repairBatch clients' answers a run — the grabs past that
// wait for the next run —, and a client that did not answer is not asked
// again in the run.
func (s *Service) SweepStaleGrabs(ctx context.Context) (int, error) {
	stale, err := s.st.StaleTargetGrabs(ctx, staleGrabAge)
	if err != nil || len(stale) == 0 || !s.gw.Enabled() {
		return 0, err
	}
	known, err := s.trackedJobs(ctx)
	if err != nil {
		return 0, fmt.Errorf("stale grabs: the gateway cannot be asked which downloads it has: %w", err)
	}
	freed, asked, later := 0, 0, 0
	unanswered := map[string]bool{} // clients that did not answer in this run
	defer func() {
		if later > 0 {
			log.Printf("acquire: stale grabs: their clients were asked about %d; %d wait for the next run", asked, later)
		}
	}()
	for _, g := range stale {
		reused, err := s.st.JobReused(ctx, g.Adapter, g.ClientJobID, g.ID)
		if err != nil {
			return freed, err
		}
		if known[g.ID] || (g.ClientJobID != "" && !reused && known[g.Adapter+"/"+g.ClientJobID]) {
			continue
		}
		if g.ClientJobID != "" && !reused {
			switch {
			case unanswered[g.Adapter]:
				continue // kept for now: its client did not answer in this run
			case asked >= repairBatch:
				later++
				continue
			}
			asked++
			settled, err := s.finishedUnseen(ctx, g)
			switch {
			case err != nil:
				unanswered[g.Adapter] = true
				log.Printf("acquire: stale grab %s kept for now: what became of its job cannot be asked: %v", g, err)
				continue
			case settled == unseenImported:
				log.Printf("acquire: stale grab %s: its download completed unseen; imported, not given up", g)
				continue
			case settled == unseenFailed:
				log.Printf("acquire: stale grab %s: its download failed unseen; failed as its event would have, its release blocked", g)
				continue
			case settled == unseenForeign:
				continue // given up to the other download, its targets wanted again
			case settled == unseenRunning:
				log.Printf("acquire: stale grab %s: its client works on its download still; kept, its row refreshed", g)
				continue
			}
		}
		why := "nothing was heard of its download for two days and the gateway does not know it: given up, " + afterward(g, "wanted again")
		switch _, err := s.st.FreeTargetGrab(ctx, g.ID, why); {
		case errors.Is(err, store.ErrNotInFlight):
			continue // imported or given up while the sweep ran: left as it is
		case err != nil:
			return freed, err
		}
		_ = s.st.ReplaceSaid(ctx, g, replacing(g, "its file was not replaced: "+why))
		log.Printf("acquire: grab %s given up: %s", g, why)
		freed++
	}
	if freed > 0 {
		s.notify()
	}
	return freed, nil
}

// unseen is what asking a stale grab's client came to.
type unseen int

const (
	// unseenNothing: nothing to keep the grab for — it is given up.
	unseenNothing unseen = iota
	// unseenImported: its download completed; imported, not given up.
	unseenImported
	// unseenFailed: its download failed; failed as its failed event would
	// have, its release blocked.
	unseenFailed
	// unseenForeign: its client holds another download under its job id;
	// nothing of it taken for the grab, which is given up, its targets
	// wanted again (giveUpToAnother).
	unseenForeign
	// unseenRunning: its client works on its job still; kept, its row
	// showing what the client says.
	unseenRunning
)

// finishedUnseen asks a stale grab's client, through the gateway, what its
// job is, and settles one that ended as its event would have (as RepairGrabs
// does): a completed one imported, a failed one failed by its release. One
// its client works on still is not lost, only unseen: the grab is kept, and
// its row shows what the client says now — no longer stale, its end learned
// when it comes, through the repair or the next ask. A job the client does not
// know, one completed without files, and a gateway older than the question are
// no reason to keep the grab; nor is a client the gateway does not know that
// acquire no longer has, or has disabled — the gateway is told no such
// client. A gateway or a client that cannot be asked is: the error says why.
func (s *Service) finishedUnseen(ctx context.Context, g store.TargetGrab) (unseen, error) {
	job, err := s.gw.Describe(ctx, g.Adapter, g.ClientJobID)
	switch {
	case errors.Is(err, gateway.ErrJobNotFound), errors.Is(err, gateway.ErrNoDescribe):
		return unseenNothing, nil
	case errors.Is(err, gateway.ErrUnknownClient):
		// A restarted gateway is told acquire's enabled clients shortly.
		c, cerr := s.st.GetDownloadClient(ctx, g.Adapter)
		if errors.Is(cerr, store.ErrNotFound) || (cerr == nil && !c.Enabled) {
			return unseenNothing, nil
		}
		return unseenNothing, err
	case err != nil:
		return unseenNothing, err
	case (actsOn(job) || runs(job)) && !s.jobIsGrabs(ctx, g, jobName(job.Title, job.Files)):
		s.giveUpToAnother(ctx, g, jobName(job.Title, job.Files))
		return unseenForeign, nil
	case job.State == "failed":
		failed, err := s.failUnseen(ctx, g, job)
		if err != nil || !failed {
			return unseenNothing, err
		}
		return unseenFailed, nil
	case runs(job):
		_ = s.saveDownload(ctx, runningEvent(g, job), job.State)
		return unseenRunning, nil
	case job.State != "completed" || len(job.Files) == 0:
		return unseenNothing, nil
	}
	if _, err := s.importUnseen(ctx, g, job); err != nil && !errors.Is(err, errImportWaits) {
		return unseenNothing, err
	}
	return unseenImported, nil
}

// RecoverGrabs is the grab-recovery schedule: targets their release failed
// are wanted again once their wait ran out (store.RecoverFailedTargets), the
// grabs whose download finished unseen are imported (RepairGrabs), and grabs
// stuck in flight are given up (SweepStaleGrabs) — after the repair, so that
// a download that completed is imported rather than given up.
func (s *Service) RecoverGrabs(ctx context.Context) error {
	n, err := s.st.RecoverFailedTargets(ctx)
	if err != nil {
		return err
	}
	if n > 0 {
		log.Printf("acquire grab-recovery: %d failed target(s) wanted again, their failed releases blocked", n)
		s.notify()
	}
	_, rerr := s.RepairGrabs(ctx)
	_, err = s.SweepStaleGrabs(ctx)
	return errors.Join(rerr, err)
}

// mapEventFiles is the event's files as acquire sees them.
func (s *Service) mapEventFiles(ctx context.Context, ev events.DownloadEvent) []string {
	if c, err := s.st.GetDownloadClient(ctx, ev.Adapter); err == nil {
		return mapClientPaths(ev.Files, c.RemotePath, c.LocalPath)
	}
	return ev.Files
}

// tmdbString is a title's TMDB id as ingest by identity takes it.
func tmdbString(id int64) string {
	if id <= 0 {
		return ""
	}
	return strconv.FormatInt(id, 10)
}
