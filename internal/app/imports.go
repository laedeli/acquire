package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/laedeli/acquire/internal/arrivals"
	"github.com/laedeli/acquire/internal/clientapi"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// Copy-on-import.
//
// The download clients the chart runs work on a volume of their own, so a
// download they finish is not yet where the catalog takes files from. With
// ACQUIRE_ARRIVALS_ROOT set, a finished download outside the arrivals is
// queued (store.Import) and a worker, one import at a time:
//
//  1. copies the video and the subtitle files the catalog pairs with it into
//     <arrivals>/acquire/<request>/<client>-<job>/ (package arrivals: one
//     sequential pass per file, a temporary name, synced, checked, renamed);
//  2. hands the copy to the catalog exactly as before, POST /api/ingest with
//     its path under the arrivals — the catalog's contract is unchanged, only
//     the file it is given is now acquire's copy;
//  3. releases the download in its client, for the clients the deployment
//     runs: an NZB right after its verified copy (clientapi.NZBGet.Release), a
//     torrent once it stopped seeding at its goal, deleted with its data
//     through qBittorrent's API. acquire itself never moves or deletes a file of
//     a client's.
//
// A copy or hand-over that fails leaves the download where it is and is tried
// again later, by the rule every step of an import keeps (stepLasting): what
// won't get better by trying again counts a try, a minute after the first
// and doubling to an hour apart, and the stepTries-th stops the import,
// saying why on the download's row, until an admin starts it again
// (RestartImport); what may get better — the storage or the catalog not
// answering — counts none, and is tried again with growing gaps
// (releasePause). A download already inside the arrivals is handed over in
// place, as before.

const (
	// importTick is how often the worker looks for due work when nothing woke it.
	importTick = 30 * time.Second
	// importLease holds a claimed import against a second replica while it is
	// copied; a holder that dies leaves it to be claimed again after this.
	importLease = time.Hour
	// seedingCheck is how often a torrent still seeding is looked at again.
	seedingCheck = 10 * time.Minute
	// leftoverAge is how long a copy's temporary file must have gone unwritten
	// before it counts as abandoned: twice the lease, after which no holder
	// still copies it (a copy writes its file all the time).
	leftoverAge = 2 * importLease
	// leftoverSweep is how often the worker looks for abandoned temporary files.
	leftoverSweep = time.Hour
)

// releaseTries is how often a client may refuse to release an imported
// download before acquire gives up and leaves the download to an admin:
// about a day, the first tries a minute apart and doubling to an hour. A
// client that can't be reached counts no try (releasePause).
const releaseTries = 24

// stepTries is how often an import's copy or hand-over may fail in a way
// trying again won't change (stepLasting) before acquire stops it: as many
// as a release is asked, about a day.
const stepTries = releaseTries

// stepLasting reports whether a copy's or a hand-over's failure won't get
// better by trying again: a file gone or not to be read, a copy that differs
// from the download, the catalog failing in itself (a 5xx but 502, 503 and
// 504). What may get better is not: the storage not answering or full — an
// I/O error, a stale or a lost mount, no room, a time-out —, the catalog not
// answering — out of reach, 502, 503, 504, a time-out, 429 —, the work cut
// short, and whether the catalog takes names unanswered, however it went
// unanswered: nothing was given to it. A copy's place in the arrivals that can't be looked at
// (placeUnseenError) is lasting only where the place itself is why: no rights,
// a name too long for it, a file where a folder should be. After anything else
// nothing is known of it: the arrivals may be away.
func stepLasting(err error) bool {
	if err == nil {
		return false
	}
	var unseen *placeUnseenError
	if errors.As(err, &unseen) {
		return errors.Is(err, fs.ErrPermission) || errors.Is(err, syscall.ENAMETOOLONG) || errors.Is(err, syscall.ENOTDIR)
	}
	var ie *katalog.IngestError
	if errors.As(err, &ie) {
		switch ie.Code {
		case http.StatusRequestTimeout, http.StatusTooManyRequests, http.StatusBadGateway, http.StatusServiceUnavailable,
			http.StatusGatewayTimeout:
			return false
		}
		return true
	}
	var unasked *katalog.UnaskedError
	if errors.As(err, &unasked) {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	for _, e := range []error{syscall.EIO, syscall.ESTALE, syscall.ETIMEDOUT, syscall.ENOSPC, syscall.EDQUOT, syscall.EAGAIN,
		syscall.EBUSY, syscall.EINTR, syscall.ENOTCONN, syscall.ECONNREFUSED, syscall.ECONNRESET, syscall.EHOSTUNREACH,
		syscall.ENETUNREACH, syscall.EHOSTDOWN} {
		if errors.Is(err, e) {
			return false
		}
	}
	// Out of reach over the network: an address, a connection — not a file's
	// error, whose number is a net.Error too.
	var ne net.Error
	if errors.As(err, &ne) {
		if _, file := ne.(syscall.Errno); !file {
			return false
		}
	}
	return true
}

// copyLasting is stepLasting of a copy's failure, the place its download
// lives in looked at: a file not there counts a try only where the folder
// the client's downloads lie in, as acquire sees them (place), is there and
// holds something. One that is missing or empty — what a mount point reads
// as with nothing mounted on it — may get better once an admin mends it,
// and counts none.
func copyLasting(err error, place string) bool {
	if !stepLasting(err) {
		return false
	}
	return !errors.Is(err, fs.ErrNotExist) || !placeGone(place)
}

// placeGone reports whether the folder place is not there, can't be read,
// or is empty.
func placeGone(place string) bool {
	if place == "" {
		return false
	}
	f, err := os.Open(place)
	if err != nil {
		return true
	}
	defer f.Close()
	_, err = f.Readdirnames(1)
	return err != nil
}

// downloadsPlace is the folder a client's downloads lie in as acquire sees
// them: the client's local path, or — where it names none — the top folder of
// the file's path.
func downloadsPlace(local, file string) string {
	if local != "" {
		return local
	}
	clean := filepath.Clean(file)
	if !filepath.IsAbs(clean) {
		return ""
	}
	rest := strings.TrimPrefix(clean, string(filepath.Separator))
	top, _, _ := strings.Cut(rest, string(filepath.Separator))
	if top == "" {
		return ""
	}
	return string(filepath.Separator) + top
}

// stopImport records that an import's step failed stepTries times in a way
// trying again won't change: in the log, the history and the download's row
// in the console, where an admin starts it again. It answers why, for the
// import and what it was for.
func (s *Service) stopImport(ctx context.Context, im store.Import, what string, err error) string {
	why := clip(fmt.Sprintf("downloaded, not in the library: %s %d times, so acquire stopped trying; start it again once "+
		"that is fixed (%v)", what, im.Attempts, err), 300)
	log.Printf("acquire: import %s/%s stopped: %s", im.Adapter, im.ClientJobID, why)
	_ = s.st.RecordHistory(ctx, store.HistoryEntry{Kind: "not imported", Subject: im.WantedID,
		Title: im.Adapter + "/" + im.ClientJobID, Reason: why})
	if err := s.st.SetDownloadError(ctx, im.Adapter, im.ClientJobID, im.WantedID, why); err != nil {
		log.Printf("acquire: the download %s/%s, to say its import stopped: %v", im.Adapter, im.ClientJobID, err)
	}
	return why
}

// ErrNotStopped: an import an admin starts again is not stopped.
var ErrNotStopped = errors.New("its import is not stopped: nothing to start again")

// RestartImport starts again an import of a client job that stopped — it
// failed stepTries times, or the catalog refused it —: due now, its tries
// counted from none, the download's row and what it was for saying so. The
// catalog is asked again for each target it still answers for.
// store.ErrNotFound for a job without an import, ErrNotStopped for one not
// stopped.
func (s *Service) RestartImport(ctx context.Context, adapter, jobID, actor string) error {
	im, err := s.st.RestartImport(ctx, adapter, jobID)
	if errors.Is(err, store.ErrImportNotStopped) {
		return ErrNotStopped
	}
	if err != nil {
		return err
	}
	if err := s.st.SetDownloadError(ctx, im.Adapter, im.ClientJobID, im.WantedID, ""); err != nil {
		log.Printf("acquire: the download %s/%s, started again: %v", im.Adapter, im.ClientJobID, err)
	}
	const again = "downloaded; started again by an admin"
	if store.IsTargetGrab(im.WantedID) {
		_, _ = s.st.MoveGrabTargets(ctx, im.WantedID, []string{store.TargetDownloaded, store.TargetGrabbed}, store.TargetDownloaded, again)
	} else if w, err := s.st.GetWanted(ctx, im.WantedID); err == nil && w.Status == "failed" {
		// Only the failure the stop left: a request declined or taken back
		// since keeps what it says.
		s.setStatus(ctx, im.WantedID, "downloading", again+"; copying into the library")
	}
	_ = s.st.RecordHistory(ctx, store.HistoryEntry{Kind: "import started again", Subject: im.WantedID,
		Title: im.Adapter + "/" + im.ClientJobID, Reason: "by " + actor})
	log.Printf("acquire: %s started the import %s/%s again", actor, im.Adapter, im.ClientJobID)
	s.notify()
	s.wakeImports()
	return nil
}

// releasePauseMax is the longest gap between two asks of a client that
// can't be reached.
const releasePauseMax = 6 * time.Hour

// releasePause is the gap before a client that can't be reached is asked
// again to release an import of age: as long as a quarter of its age, a
// minute at the least and releasePauseMax at the most.
func releasePause(age time.Duration) time.Duration {
	return min(max(age/4, time.Minute), releasePauseMax)
}

// releaseRefused reports whether err is a client refusing what acquire
// asks — its sign-in (clientapi.LoginRefused), or another answer of 4xx but
// for a time-out or a rate limit —, which asking again won't change.
func releaseRefused(err error) bool {
	var refused *clientapi.LoginRefused
	if errors.As(err, &refused) {
		return true
	}
	var status *clientapi.StatusError
	return errors.As(err, &status) && status.Code >= 400 && status.Code < 500 &&
		status.Code != http.StatusRequestTimeout && status.Code != http.StatusTooManyRequests
}

// importBackoff is the wait before another attempt after n failed ones.
func importBackoff(n int) time.Duration {
	if n < 1 {
		n = 1
	}
	if n > 7 {
		return time.Hour
	}
	return min(time.Minute<<(n-1), time.Hour)
}

// copiesIntoArrivals reports whether a finished file is copied into the
// arrivals before it is handed over: imports are copies, and the file lies
// outside the arrivals of every storage.
func (s *Service) copiesIntoArrivals(path string) bool {
	root := s.cfg.ArrivalsRoot
	if root == "" || path == "" || s.inArrivals(path) {
		return false
	}
	rel, err := filepath.Rel(root, filepath.Clean(path))
	return err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// queueImport records a finished download for the worker and wakes it. A job
// id the client gave again may still hold the import of the download that had
// it before (store.ErrImportBusy): a request's download is not looked at
// again then, so it fails saying why, to be grabbed again.
func (s *Service) queueImport(ctx context.Context, ev eventRef, wantedID string) {
	_, err := s.st.EnqueueImport(ctx, store.Import{
		Adapter: ev.adapter, ClientJobID: ev.jobID, WantedID: wantedID, Files: ev.files,
	})
	var busy *store.ImportBusyError
	switch {
	case errors.As(err, &busy):
		log.Printf("acquire: queue import %s/%s for %s: %v", ev.adapter, ev.jobID, wantedID, err)
		s.setStatus(ctx, wantedID, "failed", clip(fmt.Sprintf("downloaded, but not copied into the library: %s gave its job id %s "+
			"to an earlier download, whose import is not done; grab it again", ev.adapter, ev.jobID), 300))
		return
	case err != nil:
		log.Printf("acquire: queue import %s/%s: %v", ev.adapter, ev.jobID, err)
		s.setStatus(ctx, wantedID, "failed", "the finished download could not be queued for import: "+err.Error())
		return
	}
	s.setStatus(ctx, wantedID, "downloading", "downloaded; copying into the library")
	s.wakeImports()
}

// eventRef is the part of a completed event an import needs.
type eventRef struct {
	adapter, jobID string
	files          []string
}

func (s *Service) wakeImports() {
	select {
	case s.importWake <- struct{}{}:
	default:
	}
}

// RunImports works through due imports, one at a time, until ctx ends. A
// target grab's download is always one (handed over in place when it lies in
// the arrivals already, or when there are none); a request's only when it is
// copied.
func (s *Service) RunImports(ctx context.Context) {
	if s.st == nil {
		return
	}
	t := time.NewTicker(importTick)
	defer t.Stop()
	var swept time.Time
	for {
		if now := time.Now(); now.Sub(swept) >= leftoverSweep {
			s.removeLeftovers(now)
			swept = now
		}
		for ctx.Err() == nil && s.importNext(ctx) {
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-s.importWake:
		}
	}
}

// removeLeftovers takes away the temporary files of copies into the arrivals,
// or into the replace folder, that were killed mid-way (a pod killed for
// memory, a node lost), under the folders acquire copies into alone; each is
// said in the log.
func (s *Service) removeLeftovers(now time.Time) {
	for _, root := range []string{s.cfg.ArrivalsRoot, s.cfg.ReplaceRoot} {
		if root == "" {
			continue
		}
		removed, n, err := arrivals.RemoveLeftovers(filepath.Join(root, "acquire"), leftoverAge, now)
		for _, p := range removed {
			log.Printf("acquire: removed %s, the temporary file of a copy that was killed mid-way", p)
		}
		if len(removed) > 0 {
			log.Printf("acquire: removed %d abandoned temporary file(s) under %s, %d bytes", len(removed), root, n)
		}
		if err != nil {
			log.Printf("acquire: look for abandoned temporary files under %s: %v", root, err)
		}
	}
	if s.cfg.ArrivalsRoot == "" {
		return
	}
	for _, root := range s.cfg.StorageRoots {
		if further := s.furtherRoot(root); further != "" {
			s.sweepStorage(further, now)
		}
	}
}

// importNext works on the import due first, if any, and reports whether there
// was one.
func (s *Service) importNext(ctx context.Context) bool {
	im, ok, err := s.st.ClaimImport(ctx, importLease)
	if err != nil {
		if ctx.Err() == nil {
			log.Printf("acquire: claim an import: %v", err)
		}
		return false
	}
	if !ok {
		return false
	}
	s.workImport(ctx, im, func(ctx context.Context) {
		switch {
		case im.State == store.ImportPending && store.IsTargetGrab(im.WantedID):
			s.runTargetImport(ctx, im)
		case im.State == store.ImportPending:
			s.runImport(ctx, im)
		case im.State == store.ImportImported:
			s.releaseImport(ctx, im)
		}
	})
	return true
}

// runImport copies a finished download into the arrivals and hands it over.
func (s *Service) runImport(ctx context.Context, im store.Import) {
	save := func() {
		// Saved even when ctx ends: an interrupted copy must not wait out the lease.
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := s.st.SaveImport(sctx, im); err != nil {
			log.Printf("acquire: save import %s/%s: %v", im.Adapter, im.ClientJobID, err)
		}
	}
	finish := func(state, detail string) {
		im.State, im.Detail, im.NextAt = state, detail, time.Now()
		save()
	}
	// retry puts the import off: what won't get better (lasting) counts a
	// try, and the stepTries-th stops it; anything else counts none, tried
	// again with gaps growing with the import's age.
	retry := func(what string, err error, lasting bool) {
		wait := releasePause(time.Since(im.CreatedAt))
		if lasting {
			if im.Attempts++; im.Attempts >= stepTries {
				why := s.stopImport(ctx, im, what, err)
				finish(store.ImportFailed, why)
				s.setStatus(ctx, im.WantedID, "failed", why)
				return
			}
			wait = importBackoff(im.Attempts)
		}
		im.Detail, im.NextAt = fmt.Sprintf("%s: %v", what, err), time.Now().Add(wait)
		save()
		s.setStatus(ctx, im.WantedID, "downloading",
			clip(fmt.Sprintf("downloaded; %s, trying again in %s: %v", what, wait.Round(time.Second), err), 300))
	}

	w, err := s.st.GetWanted(ctx, im.WantedID)
	if errors.Is(err, store.ErrNotFound) {
		finish(store.ImportDone, "the request is gone; nothing copied")
		return
	}
	if err != nil {
		retry("the request could not be read", err, false)
		return
	}
	if s.cfg.ArrivalsRoot == "" {
		// Queued for a copy while the arrivals were set; there is nowhere to
		// copy it to until they are again.
		// A setting an admin mends: no try counted.
		retry("the copy waits", errors.New("ACQUIRE_ARRIVALS_ROOT is not set"), false)
		return
	}
	c, err := s.st.GetDownloadClient(ctx, im.Adapter)
	if err != nil {
		// A client gone may be declared again: no try counted.
		retry("the download client could not be read", err, false)
		return
	}
	files := mapClientPaths(im.Files, c.RemotePath, c.LocalPath)
	video, err := katalog.ResolveVideo(files)
	if err != nil {
		// Part of the download is not known: the movie may lie there.
		retry("copying into the library failed", err, copyLasting(err, downloadsPlace(c.LocalPath, files[0])))
		return
	}
	if video == "" && len(files) > 0 && placeGone(downloadsPlace(c.LocalPath, files[0])) {
		// Nothing found where the place it lies in is not there — a volume
		// not mounted —: tried again, no try counted.
		retry("the download's folder is not there", fs.ErrNotExist, false)
		return
	}
	if video == "" {
		finish(store.ImportFailed, "no video file in the completed download")
		s.setStatus(ctx, w.ID, "failed", "no video file in the completed download")
		return
	}

	// The request's id first: two downloads a client gave one job id never
	// share a folder.
	rel := filepath.Join("acquire", safeName(im.WantedID), safeName(im.Adapter+"-"+im.ClientJobID), filepath.Base(video))
	say := func(line string) {
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		s.setStatus(sctx, w.ID, "downloading", line)
	}
	folder, whole, wait := s.placeFor(ctx, &im, placeFile{key: video, src: video, rel: rel, def: s.cfg.ArrivalsRoot,
		ask: katalog.PlaceRequest{Kind: katalog.PlaceMovie, Use: katalog.PlaceNew}}, say, save)
	if wait != nil {
		s.waitForStorage(&im, wait, say, save)
		return
	}
	dst := filepath.Join(folder, rel)
	s.writtenAgain(ctx, dst)
	// A copy made by an attempt whose hand-over failed is still good: check it
	// rather than write it again.
	if !whole {
		further := s.furtherRoot(folder)
		if wait := s.roomFor(further, im.Places[video].Storage, video); wait != nil {
			s.waitForStorage(&im, wait, say, save)
			return
		}
		s.onStorage(further, func() { say(waitingLine(katalog.WaitAway)) },
			func() { err = s.copyBeside(ctx, &im, video, dst) })
		var taken *placeTakenError
		if errors.As(err, &taken) {
			finish(store.ImportFailed, "kept in the client: "+taken.Error())
			s.setStatus(ctx, w.ID, "failed", taken.Error())
			return
		}
		if err != nil {
			if failed := s.storageFailed(further, im.Places[video].Storage, err); failed != nil {
				s.waitForStorage(&im, failed, say, save)
				return
			}
			retry("copying into the library failed", err, copyLasting(err, downloadsPlace(c.LocalPath, video)))
			return
		}
	}
	im.Arrival = dst

	handing := time.Now()
	res, err := s.ingestMovie(ctx, movieIngest(dst, w))
	im.Steps.HandOver = store.Took(time.Since(handing))
	if wait := s.ingestStorageWait(&im, video, dst, s.cfg.ArrivalsRoot, err, save); wait != nil {
		s.waitForStorage(&im, wait, say, save)
		return
	}
	var refusal *katalog.IngestError
	another, seen := false, ""
	if holder := ingestHolder(err); holder != "" {
		doubt := s.playsAnotherFile(ctx, holder, dst, files)
		if another = doubt == nil; !another {
			log.Printf("acquire: request %s: %s stays, the catalog refused it (409): %v", w.ID, dst, doubt)
			seen = librarysFileSaid(doubt)
		}
	}
	switch {
	case errors.As(err, &refusal) && another:
		// The library holds the movie already, and plays another file of it
		// (anotherfile.go): the request is served.
		res.ItemID = refusal.Holder()
		_ = s.st.SetItemID(ctx, w.ID, res.ItemID)
		s.setStatus(ctx, w.ID, "fulfilled", "the library holds it already, as item "+res.ItemID)
		// What it plays holds other than dst, and so other than a copy left
		// elsewhere: that one is no title's.
		s.dropLeft(ctx, &im, video, im.WantedID, save)
		im.Attempts = 0
		if !releases(c) {
			finish(store.ImportDone, "held already; the client keeps the download")
			return
		}
		finish(store.ImportImported, "held already; the client still holds the download")
		if c.Type == "nzbget" {
			s.releaseImport(ctx, im)
		}
		return
	case errors.As(err, &refusal) && refusal.Refused():
		why := refusedLine(dst, seen, refusal)
		finish(store.ImportFailed, clip("kept in the client: "+why, 300))
		s.setStatus(ctx, w.ID, "failed", why)
		return
	case err != nil:
		retry("the hand-over to the catalog failed", err, stepLasting(err))
		return
	}
	_ = s.st.SetItemID(ctx, w.ID, res.ItemID)
	s.setStatus(ctx, w.ID, "packaging", clip(takenIn("copied into the library and ingested; pipeline running", res), 300))
	s.dropLeft(ctx, &im, video, im.WantedID, save)

	im.Attempts = 0
	if !releases(c) {
		finish(store.ImportDone, "copied and handed over; the client keeps the download")
		return
	}
	finish(store.ImportImported, "copied and handed over; the client still holds the download")
	if c.Type == "nzbget" {
		// Verified when it was copied: released right away.
		s.releaseImport(ctx, im)
	}
}

// copyFiles copies each of files to where dst says, one after the other,
// into im's record: what the copy, its syncs and its check took, the bytes
// in all and, as the copy goes, how many of them are copied.
func (s *Service) copyFiles(ctx context.Context, im *store.Import, files []string, dst func(string) string) error {
	var total int64
	for _, f := range files {
		if info, err := os.Stat(f); err == nil {
			total += info.Size()
		}
	}
	im.BytesTotal, im.BytesCopied = total, 0
	var all arrivals.Stats
	defer func() {
		im.Steps.Copy, im.Steps.Sync, im.Steps.Check = store.Took(all.Copy), store.Took(all.Sync), store.Took(all.Check)
		im.BytesCopied = all.Bytes
	}()
	for _, f := range files {
		before := all.Bytes
		st, err := s.copyWith(ctx, f, dst(f), func(copied, _ int64) {
			if err := s.st.ImportProgress(ctx, *im, before+copied, total); err != nil {
				log.Printf("acquire: import %s/%s, how far its copy is: %v", im.Adapter, im.ClientJobID, err)
			}
		})
		all = all.Add(st)
		if err != nil {
			return err
		}
	}
	return nil
}

// releases reports whether acquire releases a client's downloads once they are
// imported: the clients the deployment runs, whose types it knows.
func releases(c store.DownloadClient) bool {
	return c.Managed && (c.Type == "qbittorrent" || c.Type == "nzbget")
}

// releaseImport gives an imported download up in its client: an NZB at once,
// a torrent once it stopped seeding at its goal. A client that cannot be asked
// is asked again later.
func (s *Service) releaseImport(ctx context.Context, im store.Import) {
	var took func()
	save := func(state, detail string, next time.Duration) {
		if took != nil {
			took()
		}
		im.State, im.Detail, im.NextAt = state, detail, time.Now().Add(next)
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		if err := s.st.SaveImport(sctx, im); err != nil {
			log.Printf("acquire: save import %s/%s: %v", im.Adapter, im.ClientJobID, err)
		}
	}
	// later puts the release off. What won't get better by asking again —
	// the client refusing acquire (releaseRefused), a secret that can't be
	// opened — counts a try (Attempts), and the releaseTries-th ends it.
	// Anything else — a client that can't be reached, a store that fails —
	// counts none, and is asked again for as long as it takes, the gaps
	// growing with the import's age (releasePause).
	later := func(what string, err error, refused bool) {
		if !refused {
			pause := releasePause(time.Since(im.CreatedAt))
			save(store.ImportImported, fmt.Sprintf("%s: %v; asked again in %s", what, err, pause.Round(time.Second)), pause)
			return
		}
		im.Attempts++
		if im.Attempts >= releaseTries {
			// Refused often enough: what an admin fixes, and the download is
			// theirs to remove in its client by hand.
			why := clip(fmt.Sprintf("copied and handed over, not released: %s %d times, so acquire stopped asking; remove "+
				"the download in its client by hand (%v)", what, im.Attempts, err), 300)
			log.Printf("acquire: import %s/%s given up: %s", im.Adapter, im.ClientJobID, why)
			_ = s.st.RecordHistory(ctx, store.HistoryEntry{Kind: "not released", Subject: im.WantedID,
				Title: im.Adapter + "/" + im.ClientJobID, Reason: why})
			// Where an admin looks for a download: its row in the console's
			// downloads says so.
			if err := s.st.SetDownloadError(ctx, im.Adapter, im.ClientJobID, im.WantedID, why); err != nil {
				log.Printf("acquire: the download %s/%s, to say it was not released: %v", im.Adapter, im.ClientJobID, err)
			}
			save(store.ImportDone, why, 0)
			return
		}
		save(store.ImportImported, fmt.Sprintf("%s: %v", what, err), importBackoff(im.Attempts))
	}
	c, err := s.st.GetDownloadClient(ctx, im.Adapter)
	if errors.Is(err, store.ErrNotFound) || (err == nil && !releases(c)) {
		save(store.ImportDone, "copied and handed over; the client is no longer one acquire releases in", 0)
		return
	}
	if err != nil {
		later("the download client could not be read", err, false)
		return
	}
	secret, err := s.openClientSecret(c)
	if err != nil {
		later("the client's secret cannot be opened", err, true)
		return
	}
	hc := s.policy.HTTPClient(30 * time.Second)
	releasing := time.Now()
	took = func() { im.Steps.Release = store.Took(time.Since(releasing)) }
	switch c.Type {
	case "nzbget":
		id, err := strconv.Atoi(im.ClientJobID)
		if err != nil {
			save(store.ImportDone, "copied and handed over; the job id is no NZBGet record", 0)
			return
		}
		// Releasing a record deletes its files, and NZBGet gives an id again
		// once it forgot the download that had it — one removed from its
		// history meanwhile, by hand or for its age. The record is released
		// only while it is this download's: the folder NZBGet reported when it
		// completed.
		nzb := clientapi.NewNZBGet(c.BaseURL, c.Username, secret, hc)
		rec, found, err := nzb.Record(ctx, id)
		switch {
		case err != nil:
			later("asking nzbget failed", err, releaseRefused(err))
			return
		case !found:
			save(store.ImportDone, "copied and handed over; nzbget keeps no record of it any more, so nothing was released", 0)
			return
		case !reportedAs(rec.DestDir, im.Files):
			save(store.ImportDone, clip("copied and handed over; nzbget's job "+im.ClientJobID+" is another download now ("+
				rec.Name+"), so nothing was released", 300), 0)
			return
		}
		if err := nzb.Release(ctx, id); err != nil {
			later("releasing it in nzbget failed", err, releaseRefused(err))
			return
		}
		save(store.ImportDone, "copied, handed over and released in nzbget, which removes it with its files", 0)
	case "qbittorrent":
		// The job id is the gateway's tag, made anew for every add: it names
		// this download's torrent and no other.
		qb := clientapi.NewQBittorrent(c.BaseURL, c.Username, secret, hc)
		t, found, err := qb.Torrent(ctx, im.ClientJobID)
		switch {
		case err != nil:
			later("asking qbittorrent failed", err, releaseRefused(err))
		case !found:
			save(store.ImportDone, "copied and handed over; qbittorrent no longer holds the torrent", 0)
		case !t.SeedingDone():
			im.Attempts = 0
			save(store.ImportImported, "copied and handed over; seeding until its goal ("+t.State+")", seedingCheck)
		default:
			if err := qb.DeleteWithData(ctx, t.Hash); err != nil {
				later("removing it from qbittorrent failed", err, releaseRefused(err))
				return
			}
			save(store.ImportDone, "copied, handed over, seeded to its goal and removed with its data", 0)
		}
	}
}

// reportedAs reports whether dir, a client's folder of a download, is one of
// the paths it reported for it on completion.
func reportedAs(dir string, files []string) bool {
	if dir == "" {
		return false
	}
	for _, f := range files {
		if path.Clean(f) == path.Clean(dir) {
			return true
		}
	}
	return false
}

// openClientSecret opens a client's stored secret ("" for none).
func (s *Service) openClientSecret(c store.DownloadClient) (string, error) {
	if c.Auth == "none" || len(c.SecretCT) == 0 {
		return "", nil
	}
	table, id, field := store.ClientSecretAAD(c.ID)
	pt, err := s.box.Open(table, id, field, c.SecretCT, c.SecretKID)
	if err != nil {
		return "", err
	}
	return string(pt), nil
}

// safeName keeps a path element to letters, digits and . _ -, so an id names
// one folder and nothing more.
func safeName(s string) string {
	out := strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '.', r == '_', r == '-':
			return r
		}
		return '_'
	}, s)
	if strings.Trim(out, ".") == "" {
		return "_"
	}
	return out
}
