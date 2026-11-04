package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/laedeli/acquire/internal/arrivals"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/release"
	"github.com/laedeli/acquire/internal/store"
)

// Replacing a held title's file.
//
// An admin picks, among a held target's typed search results, a release to
// replace the file the library holds of it: POST /api/targets/{id}/pick with
// "replace": true — a title whose file can never be retired, a copy of the
// same work in a better state. The grab is reserved, handed to a download
// client and bound to its job as any target grab: the same routing, the same
// storage guard, the same cap on downloads at once. Its target is not moved:
// it stays held, and the library plays the file it has until the catalog has
// the new one. The grab's row says how the replacement goes, and so does the
// target's line while the library holds it as the item replaced.
//
// The finished download does not go to the ingest, which would answer that
// the library holds the title already. The import worker copies the
// download's file into the catalog's replace folder (ACQUIRE_REPLACE_ROOT, the
// library's .work/replace) at <replace>/acquire/<grab>/<file name> — outside
// the arrivals, which the scan walks, so no scan takes it for a title of its
// own, and under a dot name until it is whole — and hands it to
// katalog-manager's replaceSource for the item held: the old file deleted, the
// title encoded again, asked only while the title is idle. The catalog takes
// the file into the arrivals, <arrivals>/<file name>, in the transaction that
// gives the title the file, and puts it back when that transaction fails: a
// scan finds it the title's from then on. The title keeps its id and what is
// kept by it — its metadata, artwork, subtitles, everyone's progress and
// ratings.
//
//   - Replaced: the target is held by the item as before, with the new file's
//     release and score; the download is released in its client as an
//     imported one is.
//   - Refused (no such title, a file in the way, a file the catalog does not
//     take): nothing changed in the catalog, so the old file stays the title's;
//     the copy is deleted and the client keeps the download.
//   - Waiting (the title's transcode or package runs, acquire's account may not
//     replace files yet, a catalog that does not know replaceSource as acquire
//     asks it): the copy stays where no scan sees it, and the replace is asked
//     again half an hour later, up to six hours apart.
//   - The catalog out of reach, or its answer lost: asked again a minute later,
//     up to an hour apart. A copy the catalog took into the arrivals before its
//     answer was lost is asked about where it lies now: the catalog answers
//     that it is the title's file already.

// replacing is the line of a target a grab replaces the file of: that the
// library holds it as the item, and how the replacement goes.
func replacing(g store.TargetGrab, how string) string {
	return clip("held as item "+g.ReplacesItemID+"; "+how, 300)
}

// afterward is what becomes of a grab's targets once it is given up: wanted
// again — or, of a grab that replaces a held title's file, nothing: the
// library keeps the file it holds.
func afterward(g store.TargetGrab, wanted string) string {
	if g.ReplacesItemID != "" {
		return "the library keeps the file it holds"
	}
	return wanted
}

// replaceUnready says why no held title's file is replaced here, "" when one
// may be: the copy needs the catalog's replace folder, and a download that is
// copied at all — one the clients keep outside the arrivals.
func (s *Service) replaceUnready() string {
	switch {
	case s.cfg.ReplaceRoot == "":
		return "replacing a held title's file is not set up here: ACQUIRE_REPLACE_ROOT, the catalog's folder of the files " +
			"handed to its replaceSource, is not set (the addon chart's replace.enabled)"
	case s.cfg.ArrivalsRoot == "":
		return "replacing a held title's file needs the downloads copied into the library (ACQUIRE_ARRIVALS_ROOT), which is not set"
	case s.kc == nil || s.cfg.ManagerURL == "":
		return "replacing a held title's file needs the catalog's katalog-manager (KATALOG_MANAGER_URL), which is not configured"
	}
	return ""
}

// ReplaceTargetCandidate grabs a release picked among a held target's typed
// search results to replace the file the library holds of it, as the item it
// holds it as. A movie's, or an episode's whose file is its own and holds it
// alone: a release named after a season, or after several episodes, does not
// replace one episode's file. It is refused, saying why
// (store.NotGrabbableError), when the target is not held, when the
// replacement is not set up here, and while another replacement of its file
// is under way; as many downloads at once as the policy allows refuse it as
// any grab.
func (s *Service) ReplaceTargetCandidate(ctx context.Context, targetID string, c Candidate) (store.TargetGrab, error) {
	if why := s.replaceUnready(); why != "" {
		return store.TargetGrab{}, &store.NotGrabbableError{TargetID: targetID, Detail: why}
	}
	if err := s.resolveCandidate(&c); err != nil {
		return store.TargetGrab{}, err
	}
	t, title, err := s.st.TargetWithTitle(ctx, targetID)
	if err != nil {
		return store.TargetGrab{}, err
	}
	if t.State != store.TargetHeld || t.HeldItemID == "" {
		return store.TargetGrab{}, &store.NotGrabbableError{TargetID: t.ID,
			Detail: "it is " + t.State + ", not held: there is no file of it to replace — pick a release without replace"}
	}
	covers := ""
	if title.Kind != "movie" {
		if t.SeasonNumber == nil || t.EpisodeNumber == nil {
			return store.TargetGrab{}, &store.NotGrabbableError{TargetID: t.ID, Detail: "it names no episode"}
		}
		covers = coords(t)
		cov := release.ParseCoverage(c.Title)
		if cov.Found && (cov.Pack() || cov.Multi() || !cov.Covers(*t.SeasonNumber, *t.EpisodeNumber)) {
			return store.TargetGrab{}, &store.NotGrabbableError{TargetID: t.ID, Detail: fmt.Sprintf(
				"%s holds %s: the file of %s is replaced by a release of that one episode", c.Title, cov.String(), covers)}
		}
	}
	if c.Reason == "" {
		c.Reason = "picked manually to replace the file the library holds"
	}
	g := newGrab(title, c, store.ReplaceVia, covers)
	g, err = s.st.ReserveReplaceGrab(ctx, g, t.ID, t.HeldItemID, s.grabPolicy(ctx).MaxConcurrentGrabs)
	var full *store.AtCapacityError
	if errors.As(err, &full) {
		return store.TargetGrab{}, atCapacity{msg: "refusing grab: " + full.Error()}
	}
	if err != nil {
		return store.TargetGrab{}, err
	}
	return s.handOverGrab(ctx, title, g, c)
}

// runReplaceImport hands the finished download of a grab that replaces a held
// title's file to the catalog's replaceSource (see the top of this file). files
// are the download's as acquire sees them; c its client, of the zero value when
// acquire no longer has it.
func (s *Service) runReplaceImport(ctx context.Context, im store.Import, g store.TargetGrab, title store.Title,
	targets []store.Target, c store.DownloadClient, files []string) {
	save := func() {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := s.st.SaveImport(sctx, im); err != nil {
			log.Printf("acquire: save import %s/%s: %v", im.Adapter, im.ClientJobID, err)
		}
	}
	finish := func(state, detail string) {
		im.State, im.Detail, im.NextAt = state, clip(detail, 300), time.Now()
		save()
	}
	// downloaded says, on the grab and its target, why its file waits.
	downloaded := func(why string) {
		_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabDownloaded, clip("downloaded; "+why, 300))
		_ = s.st.ReplaceSaid(ctx, g, replacing(g, "its new file is downloaded; "+why))
		s.notify()
	}
	retry := func(what string, err error) {
		im.Attempts++
		wait := importBackoff(im.Attempts)
		im.Detail, im.NextAt = clip(fmt.Sprintf("%s: %v", what, err), 300), time.Now().Add(wait)
		save()
		downloaded(fmt.Sprintf("%s, trying again in %s: %v", what, wait.Round(time.Second), err))
	}
	// fail ends the replacement without it: nothing changed in the catalog, so
	// the library keeps the file it holds; the copy goes (dropCopies, only
	// under the grab's own folder), and the client keeps the download.
	fail := func(why string) {
		why = clip(why, 280)
		_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabFailed, clip("not replaced: "+why, 300))
		finish(store.ImportFailed, "kept in the client: not replaced: "+why)
		_ = s.st.ReplaceSaid(ctx, g, replacing(g, "its file was not replaced: "+why+"; the library keeps the file it has"))
		_ = s.st.RecordHistory(ctx, store.HistoryEntry{Kind: "not replaced", Subject: g.ID, Title: g.ReleaseTitle,
			Indexer: g.Indexer, Protocol: g.Protocol, Reason: clip("item "+g.ReplacesItemID+": "+why, 300)})
		s.dropCopies(g.ID, s.untakenCopies(ctx, g.ID))
		s.pruneReplaceFolder(g.ID)
		log.Printf("acquire: grab %s: the file of item %s not replaced: %s", g.ID, g.ReplacesItemID, why)
		s.notify()
	}

	var t store.Target
	for _, x := range targets {
		if len(g.TargetIDs) == 1 && x.ID == g.TargetIDs[0] {
			t = x
		}
	}
	switch {
	case t.ID == "":
		fail("its target is gone")
		return
	case t.State != store.TargetHeld || t.HeldItemID != g.ReplacesItemID:
		now := "it is " + t.State + " now"
		if t.State == store.TargetHeld {
			now = "it is held as item " + t.HeldItemID + " now"
		}
		fail(fmt.Sprintf("the library no longer holds it as item %s (%s)", g.ReplacesItemID, now))
		return
	}

	// Where the copy waits for the catalog (dst), and where the catalog takes
	// it (arrival): both named after the download's file.
	folder := filepath.Join(s.cfg.ReplaceRoot, "acquire", safeName(g.ID))
	place := func(name string) (dst, arrival string) {
		return filepath.Join(folder, name), filepath.Join(s.cfg.ArrivalsRoot, name)
	}
	videos := listVideos(files)
	var plan episodePlan
	if title.Kind == "movie" {
		plan = planMovie(videos, []store.Target{t})
	} else {
		plan = planEpisodes(videos, []store.Target{t}, g.ReleaseTitle)
	}
	var f fileFor
	src := "" // the download's file, "" when only the copy of an earlier attempt is left
	switch {
	case len(plan.Files) > 0 && len(plan.Files[0].Targets) > 0:
		f, src = plan.Files[0], plan.Files[0].File.Path
	case im.Arrival != "" && filepath.Dir(im.Arrival) == folder:
		// The client no longer has the download. What an earlier attempt
		// handed over is asked about as it is: its copy, or — taken by the
		// catalog, its answer lost — the file in the arrivals of its name.
		p := im.Arrival
		if !exists(p) {
			_, p = place(filepath.Base(im.Arrival))
		}
		info, err := os.Stat(p)
		if err != nil {
			fail("the download is gone from its client, and its copy is neither where it was handed over nor in the arrivals")
			return
		}
		f = fileFor{File: videoFile{Path: p, Size: info.Size()}, Targets: []store.Target{t}}
	default:
		why := "the download holds no file for " + coords(t)
		if len(videos) == 0 {
			why = "no video file in the completed download"
		}
		_ = s.BlockFailedRelease(ctx, t.ID, g.ReleaseTitle, g.Indexer, clip(why, 200))
		fail(why + "; that release is blocked for it")
		return
	}
	switch {
	case f.Coverage.Multi():
		fail(fmt.Sprintf("%s holds %s: a file of several episodes does not replace the file of one", filepath.Base(f.File.Path),
			f.Coverage.String()))
		return
	case src != "" && !s.copiesIntoArrivals(src):
		// The catalog's scan may take such a download for a title of its own
		// whatever acquire does: it is no file to replace another with.
		fail(filepath.Base(src) + " lies in the arrivals, where a scan takes it for a title of its own: " +
			"a replacement comes from a download outside them")
		return
	}

	dst, arrival := place(filepath.Base(f.File.Path))
	path := dst
	switch {
	case src == "":
		// What an earlier attempt handed over, nothing to check it against.
		path = f.File.Path
	case exists(dst):
		if arrivals.Verify(src, dst) != nil {
			if err := arrivals.Copy(ctx, src, dst); err != nil {
				retry("copying it for the replacement failed", err)
				return
			}
		}
	case im.Arrival == dst && exists(arrival) && arrivals.Verify(src, arrival) == nil:
		// Handed over before and taken into the arrivals, the catalog's
		// answer lost: asked about where it lies now, which the catalog
		// answers is the title's file already when it took it.
		path = arrival
	default:
		if err := arrivals.Copy(ctx, src, dst); err != nil {
			retry("copying it for the replacement failed", err)
			return
		}
	}
	if im.Arrival != dst {
		im.Arrival = dst
		save()
	}
	handed := "handed to the catalog to replace the file of item " + g.ReplacesItemID
	_ = s.st.RecordGrabFile(ctx, store.GrabFile{Adapter: im.Adapter, ClientJobID: im.ClientJobID, GrabID: g.ID, TargetID: t.ID,
		State: "waiting", Path: dst, ItemID: g.ReplacesItemID, Detail: handed})

	// Given up while it was copied — its download cancelled —: nothing is
	// handed over.
	if now, err := s.st.GetTargetGrab(ctx, g.ID); err == nil && now.State == store.GrabFailed {
		finish(store.ImportDone, clip("the grab was given up ("+now.Detail+"); nothing handed over", 300))
		s.dropCopies(g.ID, s.untakenCopies(ctx, g.ID))
		s.pruneReplaceFolder(g.ID)
		return
	}

	res, err := s.kc.ReplaceSource(ctx, katalog.ReplaceRequest{ItemID: g.ReplacesItemID, Path: path,
		DeleteOldFile: true, Reencode: true, IfIdle: true})
	// The catalog's words name the files by their whole paths: a line names
	// them by their names.
	named := func(msg string) string {
		for _, p := range []string{dst, arrival} {
			msg = strings.ReplaceAll(msg, p, filepath.Base(p))
		}
		return msg
	}
	var re *katalog.ReplaceError
	switch {
	case err == nil:
		s.replaced(ctx, im, g, title, t, f, c, res, path == arrival, finish)
	case errors.As(err, &re) && re.Refused():
		if re.Code == katalog.ReplaceNotFound {
			// The library holds it as an item the catalog does not have: what
			// it holds of the title is the holdings' to say.
			s.RequestReconcile(title.ID)
		}
		why := fmt.Sprintf("the catalog refused it (%s: %s)", re.Code, named(re.Message))
		if re.Code == katalog.ReplaceConflict && re.ItemID != "" && re.ItemID != g.ReplacesItemID && path == arrival {
			why = fmt.Sprintf("its new file %s is item %s's in the catalog (%s): that title is the download's, not item %s",
				arrival, re.ItemID, named(re.Message), g.ReplacesItemID)
		}
		_ = s.st.RecordGrabFile(ctx, store.GrabFile{Adapter: im.Adapter, ClientJobID: im.ClientJobID, GrabID: g.ID, TargetID: t.ID,
			State: "failed", Path: dst, ItemID: g.ReplacesItemID, Detail: clip(why, 300)})
		fail(why)
	case errors.As(err, &re) && re.Waits():
		im.Attempts++
		wait := catalogWait(im.Attempts)
		why := "waiting for the catalog: " + named(re.Error())
		if re.Code == katalog.ReplaceBusy {
			why = "waiting for the catalog, busy now: " + named(re.Message)
		}
		im.Detail, im.NextAt = clip(why+"; tried again in "+wait.String(), 300), time.Now().Add(wait)
		save()
		_ = s.st.RecordGrabFile(ctx, store.GrabFile{Adapter: im.Adapter, ClientJobID: im.ClientJobID, GrabID: g.ID, TargetID: t.ID,
			State: "waiting", Path: dst, ItemID: g.ReplacesItemID, Detail: clip(why, 300)})
		downloaded(why + "; tried again in " + wait.String() + ", the copy kept where no scan sees it")
	default:
		retry("the catalog could not be asked to replace it", err)
	}
}

// replaced records a replace the catalog did: the target held by the item as
// before, with the new file's release and score; the grab imported; the copy's
// folder gone; the download released in its client as an imported one is.
// again is set when the file was asked about where the catalog had taken it,
// its first answer lost: the catalog answers that nothing changed then.
func (s *Service) replaced(ctx context.Context, im store.Import, g store.TargetGrab, title store.Title, t store.Target,
	f fileFor, c store.DownloadClient, res katalog.ReplaceResult, again bool, finish func(state, detail string)) {
	if _, err := os.Stat(res.Path); err != nil {
		// The catalog's word and the disk disagree: kept for someone to look
		// at, the copy left where it is.
		why := fmt.Sprintf("the catalog says the title's file is %s now, which is not there (%v)", res.Path, err)
		_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabFailed, clip(why, 300))
		finish(store.ImportFailed, "kept in the client: "+why)
		_ = s.st.ReplaceSaid(ctx, g, replacing(g, why))
		log.Printf("acquire: grab %s: %s", g.ID, why)
		s.notify()
		return
	}
	item := res.ItemID
	if item == "" {
		item = g.ReplacesItemID
	}
	summary := replaceSummary(res, again)
	s.holdFile(ctx, g, im, title, f, []store.Target{t}, res.Path, item, "in the library as item "+item+"; "+summary)
	// The catalog's own words on what it did — why it kept the old file,
	// what the re-encode did —, the files named by their names, on the
	// grab's file.
	said := res.Message
	for _, p := range []string{res.Path, res.OldPath} {
		if p != "" {
			said = strings.ReplaceAll(said, p, filepath.Base(p))
		}
	}
	if res.OldFileTrash != "" {
		// Where to put it back from comes first: the line is cut at its length.
		said = "the old file lies in the library's trash, " + res.OldFileTrash + ", until its grace is over · " + said
	}
	_ = s.st.RecordGrabFile(ctx, store.GrabFile{Adapter: im.Adapter, ClientJobID: im.ClientJobID, GrabID: g.ID, TargetID: t.ID,
		State: "imported", Path: res.Path, ItemID: item, Detail: clip(said, 300)})
	_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabImported, clip(summary, 300))
	_ = s.st.RecordHistory(ctx, store.HistoryEntry{Kind: "replaced", Subject: g.ID, Title: g.ReleaseTitle,
		Indexer: g.Indexer, Protocol: g.Protocol, SizeMb: g.SizeBytes >> 20, Reason: clip("item "+item+": "+said, 300)})
	log.Printf("acquire: grab %s: the file of item %s (%s) replaced: %s", g.ID, item, title.Title, res.Message)
	s.pruneReplaceFolder(g.ID)
	im.Attempts = 0
	switch {
	case !releases(c):
		finish(store.ImportDone, "replaced; the client keeps the download · "+summary)
	default:
		finish(store.ImportImported, "replaced; the client still holds the download · "+summary)
		if c.Type == "nzbget" {
			s.releaseImport(ctx, im)
		}
	}
	s.notify()
}

// replaceSummary says what a replace did, for the grab's and the target's
// lines: the new file, the old one's deletion, the re-encode.
func replaceSummary(res katalog.ReplaceResult, again bool) string {
	parts := []string{"its file replaced with " + filepath.Base(res.Path)}
	if again {
		parts[0] = "its file is " + filepath.Base(res.Path) + ", as the catalog took it before its answer was lost"
	}
	switch {
	case again:
	case res.OldFileTrash != "":
		parts = append(parts, "the old file in the library's trash until its grace is over, as the grab's file says")
	case res.OldFileDeleted:
		parts = append(parts, "the old file deleted")
	default:
		parts = append(parts, "the old file kept, as the catalog says on the grab's file")
	}
	switch r := res.Reencode; {
	case again:
	case r == nil:
		parts = append(parts, "not encoded again")
	case r.Reencoded > 0:
		parts = append(parts, "encoding it again")
	case r.Busy > 0:
		parts = append(parts, "its encode was under way already: "+r.Message)
	case r.Message != "":
		parts = append(parts, "not encoded again: "+r.Message)
	}
	return strings.Join(parts, "; ")
}

// pruneReplaceFolder removes the grab's folder of the replace folder once
// nothing is left in it: the catalog took the copy, or it was deleted.
func (s *Service) pruneReplaceFolder(grabID string) {
	if s.cfg.ReplaceRoot == "" {
		return
	}
	_ = os.Remove(filepath.Join(s.cfg.ReplaceRoot, "acquire", safeName(grabID)))
}

// exists reports whether something is at path.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
