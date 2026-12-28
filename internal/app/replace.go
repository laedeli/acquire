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
// katalog-manager's replaceSource for the item held: the old file to go, the
// title encoded again, asked only while the title is idle, with the grab's id
// as its key. The catalog takes the file into the arrivals, <arrivals>/<file
// name>, under the lock its scan takes on that name, and keeps the old
// original where it lies, superseded, until the title's new version is
// complete and verified, when its retire job moves it into the library's
// trash: a wrong release can be taken back until then. The title keeps its id
// and what is kept by it — its metadata, artwork, subtitles, everyone's
// progress and ratings.
//
//   - Replaced: the target is held by the item as before, with the new file's
//     release and score; the download is released in its client as an
//     imported one is. An answer for another item than the one asked, or of
//     a file that is not on disk, is kept for someone to look at: the grab
//     fails saying so, and nothing is released.
//   - Refused (no such title, an episode with no file of its own, a file in
//     the way, a file the catalog does not take): nothing changed in the
//     catalog, so the old file stays the title's; the copy is deleted and the
//     client keeps the download.
//   - Waiting (a step of the title that reads its original runs, acquire's
//     account may not replace files yet, a catalog that does not know
//     replaceSource as acquire asks it, a catalog out of reach): the copy
//     stays where no scan sees it, and the replace is asked again — half an
//     hour later, up to six hours apart, while the catalog says it waits; a
//     minute later, up to an hour apart, while it cannot be asked. Three days
//     after its download finished a replacement still waiting ends: the grab
//     fails saying why, its copy goes, and the client keeps the download for
//     its own cleanup.
//   - Its answer lost: asked again with the same key, the catalog answers
//     what it did (repeated) and changes nothing, wherever the copy went.
//   - Replacing no longer set up here (ACQUIRE_REPLACE_ROOT unset, or no
//     absolute path; no arrivals, no catalog): the grab ends, its copy goes.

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
	case !filepath.IsAbs(s.cfg.ReplaceRoot):
		return "replacing a held title's file is not set up here: ACQUIRE_REPLACE_ROOT is " + s.cfg.ReplaceRoot +
			", no absolute path"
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
	// Without a definition source's secret settings either, nor its
	// download link.
	red := s.redactor(ctx)
	g.Source, g.ReleaseGUID = red.shown(c.IndexerID, c.definition, c.link, c.GUID), red.guid(c.IndexerID, c.definition, c.GUID)
	g, err = s.st.ReserveReplaceGrab(ctx, g, t.ID, t.HeldItemID, s.grabPolicy(ctx).MaxConcurrentGrabs)
	var full *store.AtCapacityError
	if errors.As(err, &full) {
		return store.TargetGrab{}, reservationFull(full)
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
		s.dropCopies(ctx, g.ID, s.untakenCopies(ctx, g.ID))
		s.pruneReplaceFolder(ctx, g.ID, im.Arrival)
		log.Printf("acquire: grab %s: the file of item %s not replaced: %s", g.ID, g.ReplacesItemID, why)
		s.notify()
	}

	// What it waited for a storage until now is not counted against it.
	if im.StorageSince != nil {
		im.StorageWaited += time.Since(*im.StorageSince)
		im.StorageSince = nil
	}

	// Replacing still set up here? A grab picked before it was switched off
	// ends, its copy gone.
	if why := s.replaceUnready(); why != "" {
		s.dropOwnCopy(ctx, g, im.Arrival)
		fail(why)
		return
	}
	// waited is the end of a replacement the catalog keeps waiting longer
	// than replaceWaitCap after its download finished, what it waited for a
	// storage aside: it is given up.
	waited := func(why string) bool {
		if time.Since(im.CreatedAt)-im.StorageWaited < replaceWaitCap {
			return false
		}
		fail(fmt.Sprintf("the catalog kept it waiting %s after its download finished (%s)", replaceWaitCap, why))
		return true
	}
	// What a storage's wait says on the grab and its target; no try counted,
	// and no end to the wait.
	stored := func(line string) {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		why := strings.TrimPrefix(line, "downloaded; ")
		_ = s.st.SetTargetGrabState(sctx, g.ID, store.GrabDownloaded, line)
		_ = s.st.ReplaceSaid(sctx, g, replacing(g, "its new file is downloaded; "+why))
		s.notify()
	}
	// storageSays has the replacement wait where the catalog's refusal is a
	// storage's.
	storageSays := func(err error) bool {
		var re *katalog.ReplaceError
		if !errors.As(err, &re) {
			return false
		}
		reason, name, ok := katalog.StorageWaits(re.Message)
		if ok {
			s.waitForStorage(&im, &storageWait{reason: reason, storage: name, why: re.Message}, stored, save)
		}
		return ok
	}
	// waitFor has the replacement wait for the catalog, which could not be
	// asked or keeps it waiting (err), and asks again later.
	waitFor := func(what string, err error) {
		if storageSays(err) {
			return
		}
		var re *katalog.ReplaceError
		if !errors.As(err, &re) || !re.Waits() {
			if !waited(what + ": " + err.Error()) {
				retry(what, err)
			}
			return
		}
		why := "waiting for the catalog: " + err.Error()
		if re.Code == katalog.ReplaceBusy {
			why = "waiting for the catalog, busy now: " + re.Message
		}
		if waited(why) {
			return
		}
		im.Attempts++
		wait := catalogWait(im.Attempts)
		im.Detail, im.NextAt = clip(why+"; tried again in "+wait.String(), 300), time.Now().Add(wait)
		save()
		downloaded(why + "; tried again in " + wait.String() + ", the copy kept where no scan sees it")
	}
	// takenBefore asks the catalog, changing nothing, whether a replace asked
	// with the grab's key gave the title its file already, an earlier
	// attempt's answer lost: its answer (repeated), nil when none did. ok is
	// false when the catalog could not tell, and the replacement waits.
	takenBefore := func() (done *katalog.ReplaceResult, ok bool) {
		done, err := s.kc.ReplaceSourceDone(ctx, g.ReplacesItemID, g.ID, s.byNames()...)
		var re *katalog.ReplaceError
		switch {
		case err == nil:
			if done != nil && !done.Repeated {
				done = nil
			}
			return done, true
		case errors.As(err, &re) && re.Refused():
			// No replace of it the catalog keeps a key of: asked as it is,
			// the replace is refused so again, or done.
			return nil, true
		}
		waitFor("the catalog could not be asked whether it took the file before", err)
		return nil, false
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
	// it (arrival): both named after the download's file, on the storage the
	// title is kept on.
	const placeKey = "replace"
	base := s.cfg.ReplaceRoot
	// left is the copy that waits where the title was thought to be kept, on
	// its way to the storage it is kept on (moveReplacement).
	left := im.Places[placeKey].Left
	if p, ok := im.Places[placeKey]; ok && (s.furtherRoot(p.Folder) != "" || left != "" && p.Folder != "") {
		base = p.Folder
	} else if root := s.furtherRoot(im.Arrival); root != "" {
		base = filepath.Join(root, storageReplace)
	}
	folder := filepath.Join(base, "acquire", safeName(g.ID))
	place := func(name string) (dst, arrival string) {
		return filepath.Join(folder, name), filepath.Join(s.arrivalsOf(folder), name)
	}
	if root := s.furtherRoot(folder); root != "" && im.Arrival != "" {
		// Copied there before: nothing of it is looked at while the storage is
		// away.
		if wait := s.enterStorage(ctx, root, base, im.Places[placeKey].Storage); wait != nil {
			s.waitForStorage(&im, wait, stored, save)
			return
		}
	}
	videos, err := listVideos(files)
	if err != nil {
		retry("copying it for the replacement failed", err)
		return
	}
	var plan episodePlan
	if title.Kind == "movie" {
		plan = planMovie(videos, []store.Target{t})
	} else {
		plan = planEpisodes(videos, []store.Target{t}, g.ReleaseTitle)
	}
	var f fileFor
	src := ""    // what is copied: the download's file, else the copy left to move
	gone := true // the client no longer has the download
	held := len(plan.Files) > 0 && len(plan.Files[0].Targets) > 0
	if root := s.furtherRoot(left); root != "" && !held {
		// Only that copy is left, and it is read once its storage is there.
		if wait := s.enterStorage(ctx, root, filepath.Join(root, storageReplace), filepath.Base(root)); wait != nil {
			s.waitForStorage(&im, wait, stored, save)
			return
		}
	}
	switch {
	case held:
		f, src, gone = plan.Files[0], plan.Files[0].File.Path, false
	case left != "" && exists(left):
		info, err := os.Stat(left)
		if err != nil {
			retry("copying it for the replacement failed", err)
			return
		}
		f, src = fileFor{File: videoFile{Path: left, Size: info.Size()}, Targets: []store.Target{t}}, left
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
			// The catalog may have taken it, its answer lost, and moved it
			// on since: asked before it is said not replaced.
			done, ok := takenBefore()
			if !ok {
				return
			}
			if done != nil {
				f = fileFor{File: videoFile{Path: im.Arrival, Size: g.SizeBytes}, Targets: []store.Target{t}}
				s.replaced(ctx, im, g, title, t, f, c, *done, true, finish)
				return
			}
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

	if src != "" && im.Arrival == "" {
		// The first copy: the catalog says where it goes.
		to, _, wait := s.placeFor(ctx, &im, placeFile{key: placeKey, src: src, def: s.cfg.ReplaceRoot,
			rel: filepath.Join("acquire", safeName(g.ID), filepath.Base(src)), sub: storageReplace,
			ask: katalog.PlaceRequest{ItemID: g.ReplacesItemID, Use: katalog.PlaceReplace}}, stored, save)
		if wait != nil {
			s.waitForStorage(&im, wait, stored, save)
			return
		}
		base, folder = to, filepath.Join(to, "acquire", safeName(g.ID))
	}
	further := s.furtherRoot(folder)
	// copyOver copies the download's file to where it waits for the catalog.
	copyOver := func(dst string) bool {
		if wait := s.roomFor(further, im.Places[placeKey].Storage, src); wait != nil {
			s.waitForStorage(&im, wait, stored, save)
			return false
		}
		var err error
		hung, began := false, time.Now()
		s.onStorage(further, func() { hung = true; stored(waitingLine(katalog.WaitAway)) },
			func() { _, err = s.copyWith(ctx, src, dst, nil) })
		if hung {
			im.StorageWaited += time.Since(began)
		}
		if err == nil {
			return true
		}
		if failed := s.storageFailed(further, im.Places[placeKey].Storage, err); failed != nil {
			s.waitForStorage(&im, failed, stored, save)
			return false
		}
		retry("copying it for the replacement failed", err)
		return false
	}
	dst, arrival := place(filepath.Base(f.File.Path))
	s.writtenAgain(ctx, dst)
	path := dst
	switch {
	case src == "":
		// What an earlier attempt handed over, nothing to check it against.
		path = f.File.Path
	case exists(dst):
		if arrivals.Verify(src, dst) != nil && !copyOver(dst) {
			return
		}
	case im.Arrival == dst && exists(arrival) && arrivals.Verify(src, arrival) == nil:
		// Handed over before and taken into the arrivals, the catalog's
		// answer lost: asked about where it lies now, which the catalog
		// answers is the title's file already when it took it.
		path = arrival
	default:
		if im.Arrival == dst {
			// Handed over before, and neither where it was nor in the
			// arrivals as it was: the catalog may have taken it, its answer
			// lost, and moved it on since — asked before it is copied again.
			done, ok := takenBefore()
			if !ok {
				return
			}
			if done != nil {
				s.replaced(ctx, im, g, title, t, f, c, *done, true, finish)
				return
			}
		}
		if !copyOver(dst) {
			return
		}
	}
	if im.Arrival != dst {
		im.Arrival = dst
		save()
	}
	// The copy left elsewhere goes now that this one is verified.
	if p := im.Places[placeKey]; p.Left != "" && p.Left != dst && p.Left != path {
		s.dropOwnCopy(ctx, g, p.Left)
		p.Left = ""
		s.keepPlace(&im, placeKey, p, save)
	}
	handed := "handed to the catalog to replace the file of item " + g.ReplacesItemID
	_ = s.st.RecordGrabFile(ctx, store.GrabFile{Adapter: im.Adapter, ClientJobID: im.ClientJobID, GrabID: g.ID, TargetID: t.ID,
		State: "waiting", Path: dst, ItemID: g.ReplacesItemID, Detail: handed})

	// Given up while it was copied — its download cancelled —: nothing is
	// handed over.
	if now, err := s.st.GetTargetGrab(ctx, g.ID); err == nil && now.State == store.GrabFailed {
		finish(store.ImportDone, clip("the grab was given up ("+now.Detail+"); nothing handed over", 300))
		s.dropCopies(ctx, g.ID, s.untakenCopies(ctx, g.ID))
		s.pruneReplaceFolder(ctx, g.ID, im.Arrival)
		return
	}

	res, err := s.kc.ReplaceSource(ctx, katalog.ReplaceRequest{ItemID: g.ReplacesItemID, Path: path, Name: s.nameOf(path),
		DeleteOldFile: true, Reencode: true, IfIdle: true, Key: g.ID})
	// The catalog's words name the files by their whole paths, or by storage and
	// path: a line names them by their names.
	named := func(msg string) string { return s.byItsName(msg, dst, arrival) }
	var re *katalog.ReplaceError
	switch {
	case err == nil && res.ItemID != "" && res.ItemID != g.ReplacesItemID:
		// The catalog's word is of another title than the one asked: kept
		// for someone to look at, nothing released.
		why := fmt.Sprintf("the catalog answered for item %s, and item %s was asked: %s", res.ItemID, g.ReplacesItemID, named(res.Message))
		_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabFailed, clip(why, 300))
		finish(store.ImportFailed, "kept in the client: "+why)
		_ = s.st.ReplaceSaid(ctx, g, replacing(g, why))
		log.Printf("acquire: grab %s: %s", g.ID, why)
		s.notify()
	case err == nil:
		// Where the title's file is can't be told here, this copy stays.
		if taken, unread := s.ownPath(res.Path); res.Repeated && unread == nil && filepath.Clean(taken) != filepath.Clean(dst) {
			// What it did was done with an earlier attempt's copy: this
			// one's goes.
			s.dropOwnCopy(ctx, g, dst)
		}
		s.replaced(ctx, im, g, title, t, f, c, res, path == arrival || res.Repeated, finish)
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
	case storageSays(err):
	case errors.As(err, &re) && re.Code == katalog.ReplaceStorageOther && s.moveReplacement(&im, path, gone, re.Message, stored, save):
		log.Printf("acquire: grab %s: %s", g.ID, named(re.Message))
	case errors.As(err, &re) && re.Waits():
		why := "waiting for the catalog: " + named(re.Error())
		if re.Code == katalog.ReplaceBusy {
			why = "waiting for the catalog, busy now: " + named(re.Message)
		}
		if waited(why) {
			return
		}
		im.Attempts++
		wait := catalogWait(im.Attempts)
		im.Detail, im.NextAt = clip(why+"; tried again in "+wait.String(), 300), time.Now().Add(wait)
		save()
		_ = s.st.RecordGrabFile(ctx, store.GrabFile{Adapter: im.Adapter, ClientJobID: im.ClientJobID, GrabID: g.ID, TargetID: t.ID,
			State: "waiting", Path: dst, ItemID: g.ReplacesItemID, Detail: clip(why, 300)})
		downloaded(why + "; tried again in " + wait.String() + ", the copy kept where no scan sees it")
	default:
		if waited("the catalog could not be asked to replace it: " + named(err.Error())) {
			return
		}
		retry("the catalog could not be asked to replace it", err)
	}
}

// moveReplacement has a replacement's copy made anew on the storage the
// catalog says its title is kept on (STORAGE_OTHER), once. The copy that
// waits, at path, stays until the new one is verified there: it may be the
// only one left. Where the sentence names a folder on no storage of the
// setting, the replacement waits as for a storage that is away; so it does
// where the sentence comes again and the download is gone. false for a
// sentence it cannot read, and where it comes again with the download there.
func (s *Service) moveReplacement(im *store.Import, path string, gone bool, message string, say func(string), save func()) bool {
	name, named, ok := katalog.StorageOther(message)
	if !ok {
		return false
	}
	// The sentence names a folder of the storage: what waits lies in its
	// replace folder.
	to := s.cfg.ReplaceRoot
	at := s.ownFolder(named) // the folder as acquire sees it
	if root := s.furtherRoot(at); root != "" {
		to = filepath.Join(root, storageReplace)
	} else if !s.onFirst(filepath.Clean(at)) {
		s.waitForStorage(im, &storageWait{reason: katalog.WaitAway, storage: name,
			why: "its folder " + named + " is on no storage of ACQUIRE_STORAGE_ROOTS"}, say, save)
		return true
	}
	if im.Places["replace"].Named || under(path, to) {
		if !gone {
			return false
		}
		s.waitForStorage(im, &storageWait{reason: katalog.WaitAway, storage: name, why: message}, say, save)
		return true
	}
	s.keepPlace(im, "replace", store.ImportPlace{Storage: name, Folder: to, Named: true, Left: path}, save)
	s.waitForStorage(im, &storageWait{moves: true, storage: name}, nil, save)
	return true
}

// replaceWaitCap is how long after its download finished a replacement the
// catalog keeps waiting is given up.
const replaceWaitCap = 72 * time.Hour

// dropOwnCopy deletes the copy of a replacement where it lies, path, while
// it is the grab's own — in a folder acquire/<grab>/ outside the arrivals —,
// and that folder once it is empty: what an earlier attempt handed over, once
// replacing is no longer set up here to say where its folder is.
func (s *Service) dropOwnCopy(ctx context.Context, g store.TargetGrab, path string) {
	dir := filepath.Dir(filepath.Clean(path))
	switch {
	case path == "" || !filepath.IsAbs(path) || filepath.Base(dir) != safeName(g.ID) || filepath.Base(filepath.Dir(dir)) != "acquire":
		return
	case s.cfg.ArrivalsRoot != "" && (dir == filepath.Clean(s.cfg.ArrivalsRoot) || strings.HasPrefix(dir, filepath.Clean(s.cfg.ArrivalsRoot)+"/")):
		return
	case s.inArrivals(dir):
		return
	}
	if root := s.furtherRoot(path); root != "" {
		s.removeOn(ctx, root, path, dir)
		return
	}
	removeOwnCopy(g, path)
}

// removeOwnCopy deletes path, the subtitles beside it and their folder once it
// is empty (dropOwnCopy).
func removeOwnCopy(g store.TargetGrab, path string) {
	dir := filepath.Dir(filepath.Clean(path))
	sides, err := arrivals.Sidecars(path)
	if err != nil {
		log.Printf("acquire: grab %s: the subtitles beside the copy %s: %v", g.ID, path, err)
	}
	for _, side := range sides {
		_ = os.Remove(side)
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		log.Printf("acquire: grab %s: remove the copy %s: %v", g.ID, path, err)
		return
	}
	_ = os.Remove(dir)
}

// replaced records a replace the catalog did: the target held by the item as
// before, with the new file's release and score; the grab imported; the copy's
// folder gone; the download released in its client as an imported one is.
// again is set when the file was asked about where the catalog had taken it,
// its first answer lost: the catalog answers that nothing changed then.
func (s *Service) replaced(ctx context.Context, im store.Import, g store.TargetGrab, title store.Title, t store.Target,
	f fileFor, c store.DownloadClient, res katalog.ReplaceResult, again bool, finish func(state, detail string)) {
	// The files as acquire sees them; one acquire has no path for stays as the
	// catalog names it.
	said := res.Message
	files := []string{res.Path, res.OldPath}
	old, _ := s.ownPath(res.OldPath)
	path, unread := s.ownPath(res.Path)
	res.Path, res.OldPath = path, old
	if movedOn(res) {
		// The catalog says its file went on since (superseded, retired):
		// there is nothing on disk to hold its word against.
	} else if unread != nil {
		// The catalog took the file, and where it keeps it can't be looked at
		// here: nothing says that it is gone, and nothing that it is there. The
		// client keeps the download.
		log.Printf("acquire: grab %s: the title's file, %s, can't be looked at here (%v): the download stays in its client",
			g.ID, res.Path, unread)
		c = store.DownloadClient{}
	} else if _, err := os.Stat(res.Path); err != nil {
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
	said = s.byItsName(said, files...)
	_ = s.st.RecordGrabFile(ctx, store.GrabFile{Adapter: im.Adapter, ClientJobID: im.ClientJobID, GrabID: g.ID, TargetID: t.ID,
		State: "imported", Path: res.Path, ItemID: item, Detail: clip(said, 300)})
	_ = s.st.SetTargetGrabState(ctx, g.ID, store.GrabImported, clip(summary, 300))
	_ = s.st.RecordHistory(ctx, store.HistoryEntry{Kind: "replaced", Subject: g.ID, Title: g.ReleaseTitle,
		Indexer: g.Indexer, Protocol: g.Protocol, SizeMb: g.SizeBytes >> 20, Reason: clip("item "+item+": "+said, 300)})
	log.Printf("acquire: grab %s: the file of item %s (%s) replaced: %s", g.ID, item, title.Title, res.Message)
	s.pruneReplaceFolder(ctx, g.ID, im.Arrival)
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

// movedOn reports whether a repeated answer says the file the replace gave
// the title went on since: superseded by another, or retired, so that it may
// be at its path no more.
func movedOn(res katalog.ReplaceResult) bool {
	return res.Repeated && res.FileState != "" && res.FileState != "present"
}

// replaceSummary says what a replace did, for the grab's and the target's
// lines: the new file, what became of the old one, the re-encode.
func replaceSummary(res katalog.ReplaceResult, again bool) string {
	parts := []string{"its file replaced with " + filepath.Base(res.Path)}
	switch {
	case movedOn(res) && res.Path == "":
		parts[0] = "its file was replaced before the catalog's answer was lost, and is " + res.FileState + " since"
	case movedOn(res):
		parts[0] = "its file was replaced with " + filepath.Base(res.Path) + " before the catalog's answer was lost, and is " +
			res.FileState + " since"
	case again:
		parts[0] = "its file is " + filepath.Base(res.Path) + ", as the catalog took it before its answer was lost"
	}
	switch {
	case res.OldFileSuperseded:
		parts = append(parts, "the old file kept until the new version is verified, then retired through the library's trash")
	case again:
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
// nothing is left in it: the catalog took the copy, or it was deleted. at is
// where the grab's copy waited, which says the storage.
func (s *Service) pruneReplaceFolder(ctx context.Context, grabID, at string) {
	if root := s.furtherRoot(at); root != "" {
		s.removeOn(ctx, root, filepath.Join(root, storageReplace, "acquire", safeName(grabID)), "")
		return
	}
	if !filepath.IsAbs(s.cfg.ReplaceRoot) {
		return
	}
	_ = os.Remove(filepath.Join(s.cfg.ReplaceRoot, "acquire", safeName(grabID)))
}

// exists reports whether something is at path.
func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}
