package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/laedeli/acquire/internal/arrivals"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// Further storages of the library (ACQUIRE_STORAGE_ROOTS; the platform's
// ADR-0028).
//
// Before a finished download is copied, the catalog is asked where it goes
// (takePlace). On the first storage — the volume media, and with a catalog
// without takePlace — that is the arrivals, ACQUIRE_ARRIVALS_ROOT (a
// replacement: ACQUIRE_REPLACE_ROOT), as ever. A folder of another storage is
// taken only where it lies on one of the storages the setting names. The place
// is kept with the import (store.Import.Places), so that a try after one that
// was cut short goes on there, and no second copy is made on another storage.
// A catalog that answers that the file waits — no-room, storage-away — has the
// import wait, no try counted.
//
// A further storage may be a network share, whose server, once off, answers
// nothing for as long as it is off: every look, read and write waits and none
// fails. So, on a further storage:
//
//   - an import that goes there leaves the worker's loop: one at a time for
//     each storage, while the loop goes on with the others;
//   - each look at it has a time limit, and one is under way at a time
//     (storageWork.call); a copy that no longer moves because the storage does
//     not answer says so on its request;
//   - nothing is written there before the storage's mark, .storage.json at its
//     top, was read, nor where the folder to write into is not there: an empty
//     mount point is never written into;
//   - nothing is removed there unless the mark was read right before.

const (
	// storageMark is the file at a storage's top that says it is there.
	storageMark = ".storage.json"
	// storageArrivals and storageReplace are where a storage keeps its
	// arrivals and the files of its replacements that wait, under its top.
	storageArrivals = ".work/incoming"
	storageReplace  = ".work/replace"
	// firstStorage is the name of the first storage, the media volume.
	firstStorage = "media"
	// storageWaitMax is the longest gap between two asks for a file that
	// waits for a storage.
	storageWaitMax = 15 * time.Minute
)

// storageTimes are the time limits on a further storage; the tests shorten
// them.
type storageTimes struct {
	// answer is how long a look at a storage may take.
	answer time.Duration
	// away is how long a storage must not have answered before an import that
	// works on it says so; watch is how often it is looked at meanwhile.
	away, watch time.Duration
	// compare is how long reading a file of the library may take
	// (playsAnotherFile).
	compare time.Duration
}

var defaultStorageTimes = storageTimes{answer: 10 * time.Second, away: 2 * time.Minute, watch: 30 * time.Second, compare: 30 * time.Second}

// storageWork is what acquire has under way on the further storages.
type storageWork struct {
	times storageTimes

	mu sync.Mutex
	// calls holds one place for each kind of look at each storage: what does
	// not come back holds its own, and no more pile up behind it.
	calls map[string]chan struct{}
	// lanes are the storages an import works on, one each; stuck those whose
	// import waits for a storage that does not answer; sweeping those whose
	// abandoned temporary files are looked for.
	lanes, stuck, sweeping map[string]bool
	// held are the imports under way, by client and job.
	held map[string]bool
	// wg counts what runs beside the worker's loop.
	wg sync.WaitGroup
}

func newStorageWork() *storageWork {
	return &storageWork{times: defaultStorageTimes, calls: map[string]chan struct{}{}, lanes: map[string]bool{},
		stuck: map[string]bool{}, sweeping: map[string]bool{}, held: map[string]bool{}}
}

// errNoAnswer: a look at a storage did not come back in time.
var errNoAnswer = errors.New("the storage does not answer")

// call runs fn with a time limit, one at a time under key. One that does not
// come back is left to itself, and holds key until it does.
func (w *storageWork) call(key string, limit time.Duration, fn func() error) error {
	w.mu.Lock()
	slot := w.calls[key]
	if slot == nil {
		slot = make(chan struct{}, 1)
		w.calls[key] = slot
	}
	w.mu.Unlock()
	late := time.NewTimer(limit)
	defer late.Stop()
	select {
	case slot <- struct{}{}:
	case <-late.C:
		return errNoAnswer
	}
	done := make(chan error, 1)
	go func() {
		defer func() { <-slot }()
		done <- fn()
	}()
	select {
	case err := <-done:
		return err
	case <-late.C:
		return errNoAnswer
	}
}

func (w *storageWork) set(m map[string]bool, key string, on bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if on {
		m[key] = true
	} else {
		delete(m, key)
	}
}

// furtherRoot is the further storage a path lies on: its top, as the setting
// names it, or "" for a path on none.
func (s *Service) furtherRoot(p string) string {
	if p == "" {
		return ""
	}
	p = filepath.Clean(p)
	for _, r := range s.cfg.StorageRoots {
		r = filepath.Clean(r)
		if !filepath.IsAbs(r) || r == string(filepath.Separator) {
			continue
		}
		// What holds the arrivals is the first storage, whatever the setting says.
		if a := s.cfg.ArrivalsRoot; a != "" && (filepath.Clean(a) == r || under(a, r)) {
			continue
		}
		if p == r || under(p, r) {
			return r
		}
	}
	return ""
}

// arrivalsOf is the arrivals of the storage a folder lies on.
func (s *Service) arrivalsOf(folder string) string {
	if root := s.furtherRoot(folder); root != "" {
		return filepath.Join(root, storageArrivals)
	}
	return s.cfg.ArrivalsRoot
}

// readMark reads a storage's mark: there, a file, and readable.
func readMark(root string) error {
	f, err := os.Open(filepath.Join(root, storageMark))
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is no file", filepath.Join(root, storageMark))
	}
	var b [1]byte
	_, err = f.Read(b[:])
	return err
}

// markSeen reads a further storage's mark in time.
func (s *Service) markSeen(root string) error {
	return s.storages.call("mark "+root, s.storages.times.answer, func() error { return readMark(root) })
}

// folderSeen says that the folder a file is to be written into is there:
// acquire never makes a storage's own folders.
func (s *Service) folderSeen(root, folder string) error {
	return s.storages.call("folder "+root, s.storages.times.answer, func() error {
		info, err := os.Stat(folder)
		if err != nil {
			return err
		}
		if !info.IsDir() {
			return fmt.Errorf("%s is no folder", folder)
		}
		return nil
	})
}

// ── the worker's loop, and what leaves it ──────────────────────────────────

// importRun is one import's turn at the worker.
type importRun struct {
	// leave lets the worker's loop go on without waiting for this run.
	leave func()
	// lanes are the storages the run holds.
	lanes map[string]bool
}

type importRunKey struct{}

func runOf(ctx context.Context) *importRun {
	r, _ := ctx.Value(importRunKey{}).(*importRun)
	return r
}

// leaveLoop has the worker's loop go on: what follows reads a further storage.
func leaveLoop(ctx context.Context) {
	if r := runOf(ctx); r != nil {
		r.leave()
	}
}

// workImport runs work on an import and returns once it is done, or once it
// went to a further storage, where it goes on beside the loop. Without further
// storages it runs in the loop, as ever.
func (s *Service) workImport(ctx context.Context, im store.Import, work func(context.Context)) {
	if len(s.cfg.StorageRoots) == 0 {
		work(ctx)
		return
	}
	w := s.storages
	key := im.Adapter + "/" + im.ClientJobID
	w.mu.Lock()
	// One that runs on beyond its lease is claimed again, and left alone.
	busy := w.held[key]
	w.held[key] = true
	w.mu.Unlock()
	if busy {
		return
	}
	left, done := make(chan struct{}), make(chan struct{})
	var once sync.Once
	run := &importRun{leave: func() { once.Do(func() { close(left) }) }, lanes: map[string]bool{}}
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer close(done)
		defer func() {
			w.mu.Lock()
			delete(w.held, key)
			for root := range run.lanes {
				delete(w.lanes, root)
			}
			w.mu.Unlock()
			if len(run.lanes) > 0 {
				s.wakeImports()
			}
		}()
		work(context.WithValue(ctx, importRunKey{}, run))
	}()
	select {
	case <-done:
	case <-left:
	}
}

// storageWait is why a file is not copied now: a storage that has no room or
// is away, a catalog that could not be asked where it goes, or another import
// at work on its storage.
type storageWait struct {
	// reason is katalog.WaitNoRoom or katalog.WaitAway, waitsCatalog, or ""
	// for turn and moves.
	reason  string
	storage string
	why     string
	// turn: another import copies to the storage. moves: the catalog said the
	// file belongs on another storage, where it is copied next.
	turn, moves bool
}

const waitsCatalog = "catalog"

// waitForStorage puts an import off for w: no try counted. say sets the line
// of what it is for; a turn's wait, and a move, leave it.
func (s *Service) waitForStorage(im *store.Import, w *storageWait, say func(string), save func()) {
	var wait time.Duration
	switch {
	case w.turn:
		wait = importTick
		im.Detail = "waiting: another import copies to its storage"
	case w.moves:
		im.Detail = "its title is kept on another storage: copied there next"
	default:
		wait = min(releasePause(time.Since(im.CreatedAt)), storageWaitMax)
		im.Detail = "waiting: " + w.reason
	}
	if w.storage != "" {
		im.Detail += ", storage " + w.storage
	}
	if w.why != "" {
		im.Detail += " (" + w.why + ")"
	}
	im.Detail, im.NextAt = clip(im.Detail, 300), time.Now().Add(wait)
	save()
	if !w.turn && !w.moves {
		log.Printf("acquire: import %s/%s: %s", im.Adapter, im.ClientJobID, im.Detail)
		say(waitingLine(w.reason))
	}
}

// waitingLine is what a request or a target says while its file waits.
func waitingLine(reason string) string { return "downloaded; waiting: " + reason }

// enterStorage takes an import to a further storage: out of the worker's
// loop, into the storage's turn, its mark read and the folder seen.
func (s *Service) enterStorage(ctx context.Context, root, folder, name string) *storageWait {
	leaveLoop(ctx)
	if run := runOf(ctx); run != nil && !run.lanes[root] {
		w := s.storages
		w.mu.Lock()
		taken, stuck := w.lanes[root], w.stuck[root]
		if !taken {
			w.lanes[root] = true
			run.lanes[root] = true
		}
		w.mu.Unlock()
		switch {
		case taken && stuck:
			return &storageWait{reason: katalog.WaitAway, storage: name}
		case taken:
			return &storageWait{turn: true, storage: name}
		}
	}
	err := s.markSeen(root)
	if err == nil {
		err = s.folderSeen(root, folder)
	}
	if err != nil {
		return &storageWait{reason: katalog.WaitAway, storage: name, why: err.Error()}
	}
	return nil
}

// onStorage runs a step that reads or writes a further storage (root; "" runs
// it as it is). Where the storage stops answering meanwhile, away says so: the
// step itself waits until the storage is back.
func (s *Service) onStorage(root string, away func(), step func()) {
	if root == "" {
		step()
		return
	}
	var mu sync.Mutex
	done := false
	stop := make(chan struct{})
	go func() {
		t := time.NewTicker(s.storages.times.watch)
		defer t.Stop()
		var since time.Time
		for {
			select {
			case <-stop:
				return
			case <-t.C:
			}
			if s.markSeen(root) == nil {
				since = time.Time{}
				continue
			}
			if since.IsZero() {
				since = time.Now()
			}
			if time.Since(since) < s.storages.times.away {
				continue
			}
			mu.Lock()
			defer mu.Unlock()
			if !done {
				s.storages.set(s.storages.stuck, root, true)
				log.Printf("acquire: the storage at %s does not answer; its import waits for it", root)
				away()
			}
			return
		}
	}()
	step()
	mu.Lock()
	done = true
	mu.Unlock()
	close(stop)
	s.storages.set(s.storages.stuck, root, false)
}

// storageFailed reads a failed copy to a further storage (root) that is the
// storage's doing: no room on it, or gone. nil for any other, and on the first
// storage.
func (s *Service) storageFailed(root, name string, err error) *storageWait {
	if root == "" || err == nil {
		return nil
	}
	if errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT) {
		// What was written of it is gone already (arrivals.CopyWith).
		return &storageWait{reason: katalog.WaitNoRoom, storage: name, why: err.Error()}
	}
	if seen := s.markSeen(root); seen != nil {
		return &storageWait{reason: katalog.WaitAway, storage: name, why: seen.Error()}
	}
	return nil
}

// ── where a file goes ──────────────────────────────────────────────────────

// folderOf is the folder a place names, as acquire takes it: def, the one of
// the first storage, or the folder of a storage the setting names. ok is false
// for a folder acquire may not write into.
func (s *Service) folderOf(p katalog.Place, def string) (string, bool) {
	folder := ""
	if p.Folder != "" {
		folder = filepath.Clean(p.Folder)
	}
	if root := s.furtherRoot(folder); root != "" {
		return folder, folder != root
	}
	if p.Storage == "" || p.Storage == firstStorage || folder == filepath.Clean(def) {
		return def, true
	}
	return "", false
}

// placeFile is a file of an import and where it may go.
type placeFile struct {
	// key names the file in the import's places; src is it, as acquire sees it.
	key, src string
	// rel is where its copy lies under the folder of its kind.
	rel string
	// def is the folder of its kind on the first storage.
	def string
	// sub, when set, is the folder of its kind under a further storage's top:
	// taken there whatever folder of that storage the catalog names.
	sub string
	ask katalog.PlaceRequest
}

// placeFor is the folder of its kind a file of an import is copied into —
// f.def on the first storage, another storage's where the catalog names one —,
// and whether a whole copy of it lies there already; or why it waits. A
// further storage is entered (enterStorage). The place the catalog gives is
// kept with the import before anything is copied.
func (s *Service) placeFor(ctx context.Context, im *store.Import, f placeFile, say func(string), save func()) (folder string, whole bool, wait *storageWait) {
	// lies looks for a whole copy from an earlier try.
	lies := func(folder string) bool {
		var err error
		s.onStorage(s.furtherRoot(folder), func() { say(waitingLine(katalog.WaitAway)) },
			func() { err = arrivals.Verify(f.src, filepath.Join(folder, f.rel)) })
		return err == nil
	}
	p, known := im.Places[f.key]
	if known && p.Folder != f.def && s.furtherRoot(p.Folder) == "" {
		known = false // its storage is named no more
	}
	folder = f.def
	if known {
		folder = p.Folder
	}
	if root := s.furtherRoot(folder); root != "" {
		if wait = s.enterStorage(ctx, root, folder, p.Storage); wait != nil {
			return "", false, wait
		}
	}
	if lies(folder) {
		return folder, true, nil
	}
	if known && p.ID == "" {
		return folder, false, nil // the catalog's refusal named it (ingestStorageWait)
	}
	info, err := os.Stat(f.src)
	if err != nil {
		return folder, false, nil // the copy says what is wrong with it
	}
	ask := f.ask
	ask.Bytes = info.Size()
	if known {
		ask.Renew = p.ID
	}
	got, err := s.takePlace(ctx, ask)
	var refused *katalog.PlaceError
	if ask.Renew != "" && errors.As(err, &refused) && refused.Code == katalog.PlaceNotFound {
		ask.Renew = "" // the place is gone: another is asked for
		got, err = s.takePlace(ctx, ask)
	}
	switch {
	case errors.Is(err, katalog.ErrNoTakePlace):
		return folder, false, nil
	case errors.As(err, &refused) && refused.Code == katalog.PlaceNotFound:
		return folder, false, nil // the title is not there: the hand-over says so
	case err != nil:
		// Without a further storage there is one place it can go; and one
		// with a place goes there.
		if known || len(s.cfg.StorageRoots) == 0 {
			log.Printf("acquire: import %s/%s: where %s goes could not be asked: %v", im.Adapter, im.ClientJobID,
				filepath.Base(f.src), err)
			return folder, false, nil
		}
		return "", false, &storageWait{reason: waitsCatalog, why: err.Error()}
	case got.Waits != "":
		return "", false, &storageWait{reason: got.Waits, storage: got.Storage}
	}
	to, ok := s.folderOf(got, f.def)
	if !ok {
		return "", false, &storageWait{reason: katalog.WaitAway, storage: got.Storage,
			why: "its folder " + got.Folder + " is on no storage of ACQUIRE_STORAGE_ROOTS"}
	}
	if root := s.furtherRoot(to); root != "" && f.sub != "" {
		to = filepath.Join(root, f.sub)
	}
	s.keepPlace(im, f.key, store.ImportPlace{ID: got.ID, Storage: got.Storage, Folder: to}, save)
	if to != folder {
		if root := s.furtherRoot(to); root != "" {
			if wait = s.enterStorage(ctx, root, to, got.Storage); wait != nil {
				return "", false, wait
			}
		}
		return to, lies(to), nil
	}
	return to, false, nil
}

func (s *Service) takePlace(ctx context.Context, ask katalog.PlaceRequest) (katalog.Place, error) {
	if s.kc == nil {
		return katalog.Place{}, katalog.ErrNoTakePlace
	}
	return s.kc.TakePlace(ctx, ask)
}

// keepPlace records where a file of an import goes, and saves it.
func (s *Service) keepPlace(im *store.Import, key string, p store.ImportPlace, save func()) {
	places := map[string]store.ImportPlace{}
	for k, v := range im.Places {
		places[k] = v
	}
	places[key] = p
	im.Places = places
	save()
}

// onFirst reports whether a folder the catalog names lies on the first
// storage: under the volume the arrivals are on.
func (s *Service) onFirst(folder string) bool {
	if s.cfg.ArrivalsRoot == "" {
		return false
	}
	a := filepath.Clean(s.cfg.ArrivalsRoot)
	top, layout := strings.CutSuffix(a, string(filepath.Separator)+storageArrivals)
	if !layout {
		top = filepath.Dir(a)
	}
	return folder == top || under(folder, top)
}

// ingestStorageWait reads a hand-over the catalog did not take for a storage's
// sake: away or full, or — STORAGE_OTHER — another storage than its title's.
// Then the file is copied into the folder the catalog names, once (def when it
// names the first storage); dst is where it was handed over from. nil for any
// other refusal.
func (s *Service) ingestStorageWait(im *store.Import, key, dst, def string, err error, save func()) *storageWait {
	var ie *katalog.IngestError
	if !errors.As(err, &ie) {
		return nil
	}
	msg := ie.Message()
	if reason, name, ok := katalog.StorageWaits(msg); ok {
		return &storageWait{reason: reason, storage: name, why: msg}
	}
	name, folder, ok := katalog.StorageOther(msg)
	if !ok {
		return nil
	}
	to := filepath.Clean(folder)
	switch root := s.furtherRoot(to); {
	case root != "" && to == root:
		to = filepath.Join(root, storageArrivals)
	case root != "":
	case s.onFirst(to):
		to = filepath.Clean(def)
	default:
		return &storageWait{reason: katalog.WaitAway, storage: name,
			why: "its folder " + folder + " is on no storage of ACQUIRE_STORAGE_ROOTS"}
	}
	if p, told := im.Places[key]; under(dst, to) || (told && p.ID == "") {
		return nil // handed over from there already, or told before: a refusal
	}
	s.keepPlace(im, key, store.ImportPlace{Storage: name, Folder: to}, save)
	return &storageWait{moves: true, storage: name}
}

// ── removals ───────────────────────────────────────────────────────────────

// removeOn runs a removal on a further storage, its mark read right before.
// On one that is away nothing is removed, and the log says so.
func (s *Service) removeOn(ctx context.Context, root string, remove func()) {
	leaveLoop(ctx)
	if err := s.storages.call("remove "+root, s.storages.times.answer, func() error {
		if err := readMark(root); err != nil {
			return err
		}
		remove()
		return nil
	}); err != nil {
		log.Printf("acquire: a copy on the storage at %s stays, the storage is away: %v", root, err)
	}
}

// dropCopy is removeCopy on whichever storage the copy lies.
func (s *Service) dropCopy(ctx context.Context, p, below string) {
	if root := s.furtherRoot(p); root != "" {
		s.removeOn(ctx, root, func() { removeCopy(p, below) })
		return
	}
	removeCopy(p, below)
}

// inArrivals reports whether a path lies in the arrivals of a storage.
func (s *Service) inArrivals(p string) bool {
	if s.cfg.ArrivalsRoot != "" && under(p, s.cfg.ArrivalsRoot) {
		return true
	}
	root := s.furtherRoot(p)
	return root != "" && under(p, filepath.Join(root, storageArrivals))
}

// sweepStorage removes the abandoned temporary files of copies on a further
// storage, beside the loop, while no import works on it.
func (s *Service) sweepStorage(root string, now time.Time) {
	w := s.storages
	w.mu.Lock()
	skip := w.sweeping[root] || w.lanes[root]
	if !skip {
		w.sweeping[root] = true
	}
	w.mu.Unlock()
	if skip {
		return
	}
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		defer w.set(w.sweeping, root, false)
		if err := s.markSeen(root); err != nil {
			log.Printf("acquire: the storage at %s is away, nothing on it is cleaned up: %v", root, err)
			return
		}
		for _, dir := range []string{storageArrivals, storageReplace} {
			under := filepath.Join(root, dir, "acquire")
			removed, n, err := arrivals.RemoveLeftoversIf(under, leftoverAge, now, func() error { return readMark(root) })
			if len(removed) > 0 {
				log.Printf("acquire: removed %d abandoned temporary file(s) under %s, %d bytes: %s", len(removed), under, n,
					strings.Join(removed, ", "))
			}
			if err != nil {
				log.Printf("acquire: look for abandoned temporary files under %s: %v", under, err)
			}
		}
	}()
}
