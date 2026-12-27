package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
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
//     top, was read and names that storage, nor where the folder to write into
//     is not there: an empty mount point is never written into;
//   - nothing is removed there unless the mark was read right before; a
//     removal that cannot be done stays owed (store.Removal) until it is.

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
	// storageFullPause is the wait after a copy to a further storage ended for
	// want of room: each try writes the whole file.
	storageFullPause = 4 * time.Hour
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
	// readMark is readMark; the tests put a storage that changes in its place.
	readMark func(root string) error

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
	return &storageWork{times: defaultStorageTimes, readMark: readMark, calls: map[string]chan struct{}{}, lanes: map[string]bool{},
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

// readMark reads a storage's mark and says that it is this storage's: a file
// that names it as its folder does (the volume's name). Another storage's mark
// is no mark: the wrong volume is mounted there.
func readMark(root string) error {
	p := filepath.Join(root, storageMark)
	f, err := os.Open(p)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%s is no file", p)
	}
	raw, err := io.ReadAll(io.LimitReader(f, 1<<16))
	if err != nil {
		return err
	}
	var mark struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(raw, &mark); err != nil {
		return fmt.Errorf("%s is no mark: %w", p, err)
	}
	if want := filepath.Base(filepath.Clean(root)); mark.Name != want {
		return fmt.Errorf("%s is the mark of the storage %q, not of %q", p, mark.Name, want)
	}
	return nil
}

// markSeen reads a further storage's mark in time.
func (s *Service) markSeen(root string) error {
	w := s.storages
	return w.call("mark "+root, w.times.answer, func() error { return w.readMark(root) })
}

// roomFor looks at the room of a further storage before a file is copied
// there, so that one that cannot hold it is not filled for nothing. nil on the
// first storage, and where the storage cannot be asked: the copy finds out.
func (s *Service) roomFor(root, name, file string) *storageWait {
	if root == "" || s.freeSpace == nil {
		return nil
	}
	info, err := os.Stat(file)
	if err != nil {
		return nil // the copy says what is wrong with it
	}
	var free int64
	ask := s.freeSpace
	if err := s.storages.call("room "+root, s.storages.times.answer, func() error {
		n, err := ask(root)
		free = n
		return err
	}); err != nil || free >= info.Size() {
		return nil
	}
	return &storageWait{reason: katalog.WaitNoRoom, storage: name,
		why: fmt.Sprintf("%d bytes to copy, %d free", info.Size(), free)}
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
	// pause, when set, is the wait before the next try.
	pause time.Duration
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
		if w.pause > 0 {
			wait = w.pause
		}
		im.Detail = "waiting: " + w.reason
	}
	// A storage's wait is timed (Import.StorageSince): a replacement's waits
	// for the catalog do not count it.
	if (w.turn || w.reason == katalog.WaitAway || w.reason == katalog.WaitNoRoom) && im.StorageSince == nil {
		now := time.Now()
		im.StorageSince = &now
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
		return &storageWait{reason: katalog.WaitNoRoom, storage: name, why: err.Error(), pause: storageFullPause}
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
	// A place whose folder acquire does not write into — its storage is named
	// no more — keeps its id alone.
	usable := known && p.Folder != "" && (p.Folder == f.def || s.furtherRoot(p.Folder) != "")
	folder = f.def
	if usable {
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
	if usable && p.ID == "" {
		return folder, false, nil // the catalog's refusal named it (ingestStorageWait)
	}
	info, err := os.Stat(f.src)
	if err != nil {
		return folder, false, nil // the copy says what is wrong with it
	}
	ask := f.ask
	ask.Bytes = info.Size()
	ask.Renew = p.ID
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
		if usable || len(s.cfg.StorageRoots) == 0 {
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
		// Kept without a folder, so that the next try renews this place
		// rather than have the room promised anew.
		s.keepPlace(im, f.key, store.ImportPlace{ID: got.ID, Storage: got.Storage, Named: p.Named, Left: p.Left}, save)
		return "", false, &storageWait{reason: katalog.WaitAway, storage: got.Storage,
			why: "its folder " + got.Folder + " is on no storage of ACQUIRE_STORAGE_ROOTS"}
	}
	if root := s.furtherRoot(to); root != "" && f.sub != "" {
		to = filepath.Join(root, f.sub)
	}
	s.keepPlace(im, f.key, store.ImportPlace{ID: got.ID, Storage: got.Storage, Folder: to, Named: p.Named, Left: p.Left}, save)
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
// names the first storage); dst is where it was handed over from, and stays
// until the file is taken in from there (dropLeft). nil for any other
// refusal.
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
	if under(dst, to) || im.Places[key].Named {
		return nil // handed over from there already, or told before: a refusal
	}
	s.keepPlace(im, key, store.ImportPlace{Storage: name, Folder: to, Named: true, Left: dst}, save)
	return &storageWait{moves: true, storage: name}
}

// dropLeft removes the copy a file left where it was before (STORAGE_OTHER),
// once the library has it from where it belongs. id is the request's or the
// grab's, whose folder the copy lies in.
func (s *Service) dropLeft(ctx context.Context, im *store.Import, key, id string, save func()) {
	p := im.Places[key]
	if p.Left == "" {
		return
	}
	s.dropCopy(ctx, p.Left, filepath.Join(s.arrivalsOf(p.Left), "acquire", safeName(id)))
	p.Left = ""
	s.keepPlace(im, key, p, save)
}

// ── removals ───────────────────────────────────────────────────────────────

// removeNow removes a copy on a further storage, its mark read right before:
// path with the subtitles beside it, staying under below; or, below "", the
// folder path once it is empty.
func (s *Service) removeNow(root, path, below string) error {
	w := s.storages
	return w.call("remove "+root, w.times.answer, func() error {
		if err := w.readMark(root); err != nil {
			return err
		}
		switch {
		case below == "":
			_ = os.Remove(path) // it stays while it holds something
		case under(path, below):
			removeCopy(path, below)
			if _, err := os.Lstat(path); !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("%s stays", path)
			}
		}
		return nil
	})
}

// removeOn is removeNow from an import's work. Where it cannot be done now —
// the storage is away — the removal stays owed, and nothing is removed.
func (s *Service) removeOn(ctx context.Context, root, path, below string) {
	leaveLoop(ctx)
	err := s.removeNow(root, path, below)
	if err == nil {
		return
	}
	log.Printf("acquire: %s stays for now, its removal is owed: %v", path, err)
	sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	if err := s.st.OweRemoval(sctx, store.Removal{Path: path, Below: below}); err != nil {
		log.Printf("acquire: the removal of %s could not be recorded: %v", path, err)
	}
}

// removeOwed does the removals owed on a further storage, while no import
// works on it.
func (s *Service) removeOwed(root string) {
	w := s.storages
	w.mu.Lock()
	taken := w.lanes[root]
	if !taken {
		w.lanes[root] = true
	}
	w.mu.Unlock()
	if taken {
		return
	}
	defer func() {
		w.set(w.lanes, root, false)
		s.wakeImports()
	}()
	ctx := context.Background()
	owed, err := s.st.OwedRemovals(ctx)
	if err != nil {
		log.Printf("acquire: the removals owed could not be read: %v", err)
		return
	}
	for _, r := range owed {
		if s.furtherRoot(r.Path) != root {
			continue
		}
		if err := s.removeNow(root, r.Path, r.Below); err != nil {
			log.Printf("acquire: the removal of %s stays owed: %v", r.Path, err)
			if errors.Is(err, errNoAnswer) {
				return
			}
			continue
		}
		if err := s.st.ForgetRemoval(ctx, r.Path); err != nil {
			log.Printf("acquire: the removal of %s, done, could not be forgotten: %v", r.Path, err)
		}
	}
}

// writtenAgain forgets a removal owed of path: a file is put there again.
func (s *Service) writtenAgain(ctx context.Context, path string) {
	if s.furtherRoot(path) == "" {
		return
	}
	if err := s.st.ForgetRemoval(ctx, path); err != nil {
		log.Printf("acquire: the removal owed of %s could not be forgotten: %v", path, err)
	}
}

// dropCopy is removeCopy on whichever storage the copy lies.
func (s *Service) dropCopy(ctx context.Context, p, below string) {
	if root := s.furtherRoot(p); root != "" {
		s.removeOn(ctx, root, p, below)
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

// sweepStorage does the removals owed on a further storage and removes the
// abandoned temporary files of copies there, beside the loop, while no import
// works on it.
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
		s.removeOwed(root)
		for _, dir := range []string{storageArrivals, storageReplace} {
			under := filepath.Join(root, dir, "acquire")
			removed, n, err := arrivals.RemoveLeftoversIf(under, leftoverAge, now, func() error { return w.readMark(root) })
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
