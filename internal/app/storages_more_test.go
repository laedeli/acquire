package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/arrivals"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// ── a replacement's copy that waits ────────────────────────────────────────

// refusedReplace answers replaceSource with a refusal.
func refusedReplace(code, message string) func(string) (int, string) {
	return func(string) (int, string) {
		b, _ := json.Marshal(map[string]any{"data": nil, "errors": []any{map[string]any{"message": message,
			"extensions": map[string]any{"code": code}}}})
		return 200, string(b)
	}
}

func keptOn(folder string) func(string) (int, string) {
	return refusedReplace("STORAGE_OTHER", "This title is kept on the storage “fast”. Put the file into its folder “"+folder+"”.")
}

// waitingReplacement is a replacement whose copy waits on the first storage
// for a catalog that is busy, its download gone from the client: the copy is
// the only one there is.
func waitingReplacement(t *testing.T) (r *replaceRig, front *catalogFront, fast, copied string, g store.TargetGrab) {
	t.Helper()
	r, front, fast = fastReplaceRig(t)
	front.place = placed("media", r.arrivals)
	front.replace = refusedReplace("REPLACE_BUSY", "the title is busy")
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.finished(t, g)
	r.svc.storages.wg.Wait()
	copied = filepath.Join(r.replace, "acquire", g.ID, replaceRelease+".mkv")
	if _, err := os.Lstat(copied); err != nil {
		t.Fatalf("no copy waits: %v", err)
	}
	if err := os.RemoveAll(r.downloads); err != nil {
		t.Fatal(err)
	}
	return r, front, fast, copied, g
}

// turns runs the replacement's import n times, each as if its wait were over.
func turns(t *testing.T, r *replaceRig, g store.TargetGrab, n int) {
	t.Helper()
	for range n {
		r.due(t, g)
		if !r.svc.importNext(context.Background()) {
			t.Fatal("no import was due")
		}
		r.svc.storages.wg.Wait()
	}
}

// The only copy of a replacement is never deleted for STORAGE_OTHER: it is
// copied to the title's storage, verified there, and only then removed; while
// that storage is away, or the folder is on no storage of the setting, it
// waits.
func TestAReplacementsOnlyCopyIsKept_L_C21(t *testing.T) {
	t.Run("moved", func(t *testing.T) {
		r, front, fast, copied, g := waitingReplacement(t)
		to := filepath.Join(fast, storageReplace, "acquire", g.ID, replaceRelease+".mkv")
		if err := os.Remove(filepath.Join(fast, storageMark)); err != nil {
			t.Fatal(err)
		}
		front.set(func(f *catalogFront) { f.replace = keptOn(filepath.Join(fast, storageReplace)) })
		turns(t, r, g, 3) // refused, then twice with the storage away
		if b, _ := os.ReadFile(copied); string(b) != "the new file" {
			t.Fatalf("the only copy is gone (%s)", r.importOf(t, "nzbget", g.ClientJobID).Detail)
		}
		if got := r.grab(t, g.ID); got.State != store.GrabDownloaded || got.Detail != "downloaded; waiting: storage-away" {
			t.Errorf("the grab: %s %q", got.State, got.Detail)
		}

		mark(t, fast)
		front.set(func(f *catalogFront) { f.replace = nil })
		turns(t, r, g, 1)
		if calls := r.kat.calls(); len(calls) == 0 || calls[len(calls)-1]["path"] != to {
			t.Fatalf("replaceSource: %v (%s)", calls, r.importOf(t, "nzbget", g.ClientJobID).Detail)
		}
		if got := r.grab(t, g.ID); got.State != store.GrabImported {
			t.Errorf("the grab: %+v", got)
		}
		if got := treeOf(t, r.replace); len(got) != 0 {
			t.Errorf("the first copy stays: %v", got)
		}
	})
	t.Run("the catalog says it again once moved", func(t *testing.T) {
		r, front, fast, _, g := waitingReplacement(t)
		to := filepath.Join(fast, storageReplace, "acquire", g.ID, replaceRelease+".mkv")
		front.set(func(f *catalogFront) { f.replace = keptOn(filepath.Join(fast, storageReplace)) })
		turns(t, r, g, 3)
		if b, _ := os.ReadFile(to); string(b) != "the new file" {
			t.Fatalf("the only copy is gone (%s)", r.importOf(t, "nzbget", g.ClientJobID).Detail)
		}
		if im := r.importOf(t, "nzbget", g.ClientJobID); im.State != store.ImportPending || im.Attempts > 1 {
			t.Errorf("import %s, %d tries (%s)", im.State, im.Attempts, im.Detail)
		}
	})
	t.Run("a folder on no storage of the setting", func(t *testing.T) {
		r, front, _, copied, g := waitingReplacement(t)
		front.set(func(f *catalogFront) { f.replace = keptOn(filepath.Join(t.TempDir(), storageReplace)) })
		// Three days after its download finished, still it waits for the storage.
		appSQL(t, `UPDATE imports SET created_at = now() - interval '73 hours' WHERE adapter = 'nzbget' AND client_job_id = $1`,
			g.ClientJobID)
		turns(t, r, g, 2)
		if _, err := os.Lstat(copied); err != nil {
			t.Fatalf("the only copy is gone: %v (%s)", err, r.grab(t, g.ID).Detail)
		}
		if got := r.grab(t, g.ID); got.State != store.GrabDownloaded || got.Detail != "downloaded; waiting: storage-away" {
			t.Errorf("the grab: %s %q", got.State, got.Detail)
		}
	})
}

// What a replacement waited for a storage is no part of the three days the
// catalog may keep it waiting.
func TestTimeWaitedForAStorageDoesNotCount_L_C21(t *testing.T) {
	for name, c := range map[string]struct {
		waited string
		state  string
	}{
		"waited for its storage": {"90 hours", store.GrabDownloaded},
		"waited for the catalog": {"1 hour", store.GrabFailed},
	} {
		t.Run(name, func(t *testing.T) {
			r, front, fast := fastReplaceRig(t)
			front.place = placed("fast", filepath.Join(fast, storageArrivals))
			if err := os.Remove(filepath.Join(fast, storageMark)); err != nil {
				t.Fatal(err)
			}
			g, err := r.pick(t)
			if err != nil {
				t.Fatal(err)
			}
			r.finished(t, g)
			r.svc.storages.wg.Wait()
			if im := r.importOf(t, "nzbget", g.ClientJobID); im.StorageSince == nil {
				t.Fatalf("the wait for its storage is not timed (%s)", im.Detail)
			}
			appSQL(t, `UPDATE imports SET created_at = now() - interval '100 hours', storage_since = now() - $2::interval
				WHERE client_job_id = $1`, g.ClientJobID, c.waited)
			mark(t, fast)
			front.set(func(f *catalogFront) { f.replace = refusedReplace("REPLACE_BUSY", "the title is busy") })
			turns(t, r, g, 1)
			if got := r.grab(t, g.ID); got.State != c.state {
				t.Errorf("the grab: %s %q", got.State, got.Detail)
			}
		})
	}
}

// So is what a copy hung while its storage did not answer.
func TestACopyThatHungIsNotCountedAgainstAReplacement_L_C20(t *testing.T) {
	r, front, fast := fastReplaceRig(t)
	front.place = placed("fast", filepath.Join(fast, storageArrivals))
	front.replace = refusedReplace("REPLACE_BUSY", "the title is busy")
	r.svc.storages.times = storageTimes{answer: 200 * time.Millisecond, away: 100 * time.Millisecond,
		watch: 20 * time.Millisecond, compare: 5 * time.Second}
	release := make(chan struct{})
	var once sync.Once
	let := func() { once.Do(func() { close(release) }) }
	t.Cleanup(func() { let(); r.svc.storages.wg.Wait() })
	r.svc.copyWith = func(ctx context.Context, src, dst string, p arrivals.Progress) (arrivals.Stats, error) {
		<-release
		return arrivals.CopyWith(ctx, src, dst, p)
	}
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.finished(t, g)
	restore := silence(t, fast)
	eventually(t, "the grab says its storage is away", func() bool {
		return r.grab(t, g.ID).Detail == "downloaded; waiting: storage-away"
	})
	restore()
	let()
	r.svc.storages.wg.Wait()
	if im := r.importOf(t, "nzbget", g.ClientJobID); im.StorageWaited < 100*time.Millisecond {
		t.Errorf("counted against it: %s waited (%s)", im.StorageWaited, im.Detail)
	}
}

// A copy that waits on a further storage is moved only once that storage is
// there to read it from.
func TestACopyLeftOnAStorageThatIsAwayIsMovedLater_L_C20(t *testing.T) {
	r, front, fast := fastReplaceRig(t)
	front.place = placed("fast", filepath.Join(fast, storageArrivals))
	front.replace = refusedReplace("REPLACE_BUSY", "the title is busy")
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.finished(t, g)
	r.svc.storages.wg.Wait()
	copied := filepath.Join(fast, storageReplace, "acquire", g.ID, replaceRelease+".mkv")
	if err := os.RemoveAll(r.downloads); err != nil {
		t.Fatal(err)
	}
	front.set(func(f *catalogFront) { f.replace = keptOn(r.replace) })
	turns(t, r, g, 1) // the catalog: the title is kept on the first storage
	if err := os.Remove(filepath.Join(fast, storageMark)); err != nil {
		t.Fatal(err)
	}
	front.set(func(f *catalogFront) { f.replace = nil })
	turns(t, r, g, 1)
	if got := treeOf(t, r.replace); len(got) != 0 || r.grab(t, g.ID).Detail != "downloaded; waiting: storage-away" {
		t.Fatalf("read from a storage that is away: %v %q", got, r.grab(t, g.ID).Detail)
	}
	mark(t, fast)
	turns(t, r, g, 1)
	want := filepath.Join(r.replace, "acquire", g.ID, replaceRelease+".mkv")
	if calls := r.kat.calls(); len(calls) != 1 || calls[0]["path"] != want {
		t.Fatalf("replaceSource: %v (%s)", calls, r.importOf(t, "nzbget", g.ClientJobID).Detail)
	}
	if _, err := os.Lstat(copied); err == nil {
		t.Error("the copy left on the second storage stays")
	}
}

// A storage without room is not written to by a replacement either.
func TestAReplacementIsNotCopiedToAStorageWithoutRoom_L_C21(t *testing.T) {
	r, front, fast := fastReplaceRig(t)
	front.place = placed("fast", filepath.Join(fast, storageArrivals))
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.svc.freeSpace = func(path string) (int64, error) {
		if path == fast {
			return 1, nil
		}
		return 1 << 40, nil
	}
	copies := 0
	r.svc.copyWith = func(ctx context.Context, src, dst string, p arrivals.Progress) (arrivals.Stats, error) {
		copies++
		return arrivals.CopyWith(ctx, src, dst, p)
	}
	r.finished(t, g)
	r.svc.storages.wg.Wait()
	if got := r.grab(t, g.ID); copies != 0 || got.Detail != "downloaded; waiting: no-room" {
		t.Errorf("%d copies; the grab: %q", copies, got.Detail)
	}
}

// A hand-over refused for another storage and then answered as held by an item:
// the first copy goes when the item plays another file, and stays when it is
// the very copy the item plays.
func TestTheFirstCopyOfAHeldFileGoes_L_C21(t *testing.T) {
	t.Run("another file is played", func(t *testing.T) { heldFirstCopy(t, false) })
	t.Run("the first copy is played", func(t *testing.T) { heldFirstCopy(t, true) })
}

func heldFirstCopy(t *testing.T, playsFirst bool) {
	t.Helper()
	r := newStorageRig(t)
	api := newHoldingsAPI()
	r.svc.kc.KatalogURL = api.server(t).URL
	r.front.place = placed("media", r.arrivals)
	said := "This title is kept on the storage “fast”. Put the file into its folder “" + filepath.Join(r.fast, storageArrivals) + "”."
	r.front.ingest = func(path string) (int, string) {
		if !under(path, r.fast) {
			b, _ := json.Marshal(map[string]string{"error": said})
			return 409, string(b)
		}
		return 409, `{"error":"the library holds it as another item","itemId":"item-9"}`
	}
	w := r.film(t, "42", "Film.2020", "the film")
	first := filepath.Join(r.arrivals, "acquire", w.ID, "nzbget-42", "Film.2020.mkv")
	if playsFirst {
		api.plays("item-9", first)
	} else {
		api.playsAnotherFile(t, "item-9")
	}
	r.run(t)
	r.run(t)
	got, left := r.wanted(t, w.ID), treeOf(t, r.arrivals)
	if playsFirst {
		if _, err := os.Lstat(first); err != nil || got.Status == "fulfilled" {
			t.Errorf("the copy that is played: %v, %v; the request: %s", err, left, got.Status)
		}
		return
	}
	if got.Status != "fulfilled" || len(left) != 0 {
		t.Errorf("the first copy stays: %v; the request: %s %q", left, got.Status, got.Detail)
	}
}

// A replacement whose copy lies on a storage that is away looks at nothing
// there and asks the catalog nothing.
func TestAWaitingReplacementLooksAtItsStorageFirst_L_C20(t *testing.T) {
	r, front, fast := fastReplaceRig(t)
	front.place = placed("fast", filepath.Join(fast, storageArrivals))
	front.replace = refusedReplace("REPLACE_BUSY", "the title is busy")
	asked := 0 // each ask is one request, answered before the next
	busy := front.replace
	front.replace = func(p string) (int, string) { asked++; return busy(p) }
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.finished(t, g)
	r.svc.storages.wg.Wait()
	if err := os.Remove(filepath.Join(fast, storageMark)); err != nil {
		t.Fatal(err)
	}
	turns(t, r, g, 1)
	if got := r.grab(t, g.ID); asked != 1 || got.Detail != "downloaded; waiting: storage-away" {
		t.Errorf("asked %d times; the grab: %q", asked, got.Detail)
	}
}

// ── places and removals ────────────────────────────────────────────────────

// A place in a folder acquire does not know is renewed at each try, not taken
// anew, and used once the setting names its storage.
func TestAPlaceInAFolderAcquireDoesNotKnowIsRenewed_L_C21(t *testing.T) {
	r := newStorageRig(t)
	r.front.place = placed("fast", filepath.Join(r.fast, storageArrivals))
	r.svc.cfg.StorageRoots = []string{filepath.Join(t.TempDir(), "slow")}
	w := r.film(t, "42", "Film.2020", "the film")
	r.run(t)
	for range 3 {
		r.due(t, "nzbget", "42")
		r.run(t)
	}
	r.waiting(t, w, "42", "storage-away")
	q := r.front.queries()
	if len(q) != 4 || strings.Contains(q[0], "renew:") {
		t.Fatalf("asked %v", q)
	}
	for _, again := range q[1:] {
		if !strings.Contains(again, `renew: "p1"`) {
			t.Errorf("room promised anew: %s", again)
		}
	}
	r.svc.cfg.StorageRoots = []string{r.fast}
	r.due(t, "nzbget", "42")
	r.run(t)
	if got := r.handed(); !reflect.DeepEqual(got, []string{r.onFast(w, "42", "Film.2020")}) {
		t.Errorf("handed over %v (%s)", got, r.importOf(t, "nzbget", "42").Detail)
	}
}

// The place is kept before anything is copied, so that a try after one that
// was killed goes to the same storage.
func TestThePlaceIsKeptBeforeTheCopy_L_C21(t *testing.T) {
	r := newStorageRig(t)
	r.front.place = placed("fast", filepath.Join(r.fast, storageArrivals))
	var kept map[string]store.ImportPlace
	r.svc.copyWith = func(ctx context.Context, src, dst string, p arrivals.Progress) (arrivals.Stats, error) {
		if kept == nil {
			kept = r.importOf(t, "nzbget", "42").Places
		}
		return arrivals.CopyWith(ctx, src, dst, p)
	}
	r.film(t, "42", "Film.2020", "the film")
	r.run(t)
	source := filepath.Join(r.downloads, "nzbget", "complete", "acquire", "Film.2020", "Film.2020.mkv")
	if want := (store.ImportPlace{ID: "p1", Storage: "fast", Folder: filepath.Join(r.fast, storageArrivals)}); kept[source] != want {
		t.Errorf("kept while it was copied: %+v", kept)
	}
}

// Another download on a job id the client gave again has no place, and no
// wait, of the one before.
func TestAJobIDGivenAgainTakesNoPlace_L_C21(t *testing.T) {
	r := newStorageRig(t)
	ctx := context.Background()
	first := store.Import{Adapter: "nzbget", ClientJobID: "7", WantedID: "a", Files: []string{"/x"}}
	if _, err := r.svc.st.EnqueueImport(ctx, first); err != nil {
		t.Fatal(err)
	}
	im := r.importOf(t, "nzbget", "7")
	since := time.Now()
	im.State, im.Places = store.ImportDone, map[string]store.ImportPlace{"/x": {ID: "p1", Folder: "/v/fast"}}
	im.StorageSince, im.StorageWaited = &since, time.Hour
	if err := r.svc.st.SaveImport(ctx, im); err != nil {
		t.Fatal(err)
	}
	if got := r.importOf(t, "nzbget", "7"); len(got.Places) != 1 || got.StorageSince == nil || got.StorageWaited != time.Hour {
		t.Fatalf("saved: %+v", got)
	}
	first.WantedID = "b"
	if created, err := r.svc.st.EnqueueImport(ctx, first); err != nil || !created {
		t.Fatal(created, err)
	}
	if got := r.importOf(t, "nzbget", "7"); len(got.Places) != 0 || got.StorageSince != nil || got.StorageWaited != 0 {
		t.Errorf("the next download has %+v %v %s", got.Places, got.StorageSince, got.StorageWaited)
	}
}

// A removal owed of a path a file is put at again is forgotten.
func TestAnOwedRemovalDoesNotTakeANewFile_L_C20(t *testing.T) {
	r := newStorageRig(t)
	ctx := context.Background()
	r.front.place = placed("fast", filepath.Join(r.fast, storageArrivals))
	w := r.film(t, "42", "Film.2020", "the film")
	dst := r.onFast(w, "42", "Film.2020")
	if err := r.svc.st.OweRemoval(ctx, store.Removal{Path: dst, Below: filepath.Dir(dst)}); err != nil {
		t.Fatal(err)
	}
	r.run(t)
	r.svc.removeLeftovers(time.Now())
	r.svc.storages.wg.Wait()
	if _, err := os.Lstat(dst); err != nil {
		t.Errorf("the file the library was given is gone: %v", err)
	}
}

// So is one owed of a replacement's copy, made again.
func TestAnOwedRemovalDoesNotTakeANewReplacement_L_C20(t *testing.T) {
	r, front, fast := fastReplaceRig(t)
	front.place = placed("fast", filepath.Join(fast, storageArrivals))
	front.replace = refusedReplace("REPLACE_BUSY", "the title is busy")
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	dst := filepath.Join(fast, storageReplace, "acquire", g.ID, replaceRelease+".mkv")
	if err := r.svc.st.OweRemoval(context.Background(), store.Removal{Path: dst, Below: filepath.Dir(dst)}); err != nil {
		t.Fatal(err)
	}
	r.finished(t, g)
	r.svc.storages.wg.Wait()
	r.svc.removeLeftovers(time.Now())
	r.svc.storages.wg.Wait()
	if _, err := os.Lstat(dst); err != nil {
		t.Errorf("the copy that waits is gone: %v (%s)", err, r.importOf(t, "nzbget", g.ClientJobID).Detail)
	}
}

// ── the sweep ──────────────────────────────────────────────────────────────

// abandoned writes a temporary file of a copy left long ago on the storage.
func abandoned(t *testing.T, root string) string {
	t.Helper()
	p := filepath.Join(root, storageArrivals, "acquire", "x", "y", ".Film.mkv.0123456789ab.copying")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte("half"), 0o644); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * leftoverAge)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	return p
}

// The sweep asks for the mark again right before each removal, and leaves a
// storage alone while an import works on it.
func TestTheSweepOnASecondStorage_L_C20(t *testing.T) {
	r := newStorageRig(t)
	left := abandoned(t, r.fast)
	sweep := func() {
		r.svc.removeLeftovers(time.Now())
		r.svc.storages.wg.Wait()
	}

	looks := 0
	r.svc.storages.readMark = func(root string) error {
		if looks++; looks > 1 {
			return os.ErrNotExist // gone after the sweep's first look
		}
		return readMark(root)
	}
	sweep()
	if _, err := os.Lstat(left); err != nil {
		t.Fatalf("removed without the mark asked again: %v", err)
	}
	r.svc.storages.readMark = readMark

	r.svc.storages.set(r.svc.storages.lanes, r.fast, true)
	sweep()
	if _, err := os.Lstat(left); err != nil {
		t.Fatalf("swept while an import works on the storage: %v", err)
	}
	r.svc.storages.set(r.svc.storages.lanes, r.fast, false)

	sweep()
	if _, err := os.Lstat(left); err == nil {
		t.Error("the abandoned file stays")
	}
}

// A download that lies in a storage's arrivals already is handed over where it
// is, not copied.
func TestADownloadInAStoragesArrivalsIsNotCopied_L_C21(t *testing.T) {
	r := newStorageRig(t)
	if r.svc.copiesIntoArrivals(filepath.Join(r.fast, storageArrivals, "Film.mkv")) {
		t.Error("copied from a further storage's arrivals")
	}
	if !r.svc.copiesIntoArrivals(filepath.Join(r.fast, "movies", "Film.mkv")) {
		t.Error("a file outside its arrivals is not copied")
	}
}

// ── an episode ─────────────────────────────────────────────────────────────

// An episode's hand-over goes the same ways: the room is looked at, the copy
// refused for another storage goes once the new one is taken in, and a removal
// owed of the path it is put at is forgotten.
func TestAnEpisodesCopies_L_C21(t *testing.T) {
	t.Run("taken in", func(t *testing.T) { episodesCopies(t, "") })
	t.Run("held already", func(t *testing.T) { episodesCopies(t, "item-9") })
}

// episodesCopies runs an episode over two storages; holder, when set, is the
// item the second hand-over is refused as held by, which plays another file.
func episodesCopies(t *testing.T, holder string) {
	t.Helper()
	r := newTargetRig(t, "Show.Name.S01E02.1080p.WEB-DL.x265-G")
	if holder != "" {
		r.api.playsAnotherFile(t, holder)
	}
	ctx := context.Background()
	front := &catalogFront{}
	r.svc.kc = katalog.New(front.server(t, r.cat.server(t).URL).URL, r.api.server(t).URL, nil)
	first := filepath.Join(t.TempDir(), "media", storageArrivals)
	fast := furtherStorage(t)
	if err := os.MkdirAll(first, 0o755); err != nil {
		t.Fatal(err)
	}
	r.svc.cfg.ArrivalsRoot, r.svc.cfg.StorageRoots = first, []string{fast}
	front.place = placed("fast", filepath.Join(fast, storageArrivals))
	_, eps := track(t, r.svc, 4711, "Show Name", 3, true)
	g, err := r.svc.GrabTarget(ctx, eps[1].ID, "missing")
	if err != nil {
		t.Fatal(err)
	}
	name := "Show.Name.S01E02.1080p.WEB-DL.x265-G"
	onFirst := filepath.Join(first, "acquire", g.ID, "nzbget-101", name+".mkv")
	onFast := filepath.Join(fast, storageArrivals, "acquire", g.ID, "nzbget-101", name+".mkv")
	free := int64(1)
	r.svc.freeSpace = func(path string) (int64, error) {
		if path == fast {
			return free, nil
		}
		return 1 << 40, nil
	}
	turn := func() {
		t.Helper()
		appSQL(t, `UPDATE imports SET next_at = now() - interval '1 second' WHERE wanted_id = $1`, g.ID)
		if !r.svc.importNext(ctx) {
			t.Fatal("no import was due")
		}
		r.svc.storages.wg.Wait()
	}
	r.finish(t, g, map[string]string{name + "/" + name + ".mkv": "the episode"}, name)

	turn()
	if _, err := os.Lstat(onFast); err == nil || len(r.cat.bodies()) != 0 {
		t.Fatalf("copied to a storage without room")
	}

	// The catalog places it on the first storage, and then says its series is
	// kept on the other.
	free = 1 << 40
	front.set(func(f *catalogFront) {
		f.place = placed("media", first)
		f.ingest = func(path string) (int, string) {
			if !under(path, fast) {
				b, _ := json.Marshal(map[string]string{"error": "This title is kept on the storage “fast”. Put the file into its folder “" +
					filepath.Join(fast, storageArrivals) + "”."})
				return 409, string(b)
			}
			if holder != "" {
				return 409, `{"error":"the library holds it as another item","itemId":"` + holder + `"}`
			}
			return 0, ""
		}
	})
	appSQL(t, `UPDATE imports SET places = '{}' WHERE wanted_id = $1`, g.ID)
	if err := r.svc.st.OweRemoval(ctx, store.Removal{Path: onFast, Below: filepath.Dir(onFast)}); err != nil {
		t.Fatal(err)
	}
	turn()
	if _, err := os.Lstat(onFirst); err != nil {
		t.Fatalf("no copy on the first storage: %v", err)
	}
	turn()
	if got := treeOf(t, first); len(got) != 0 {
		t.Errorf("the first copy stays: %v", got)
	}
	if holder != "" {
		// The library plays another file of it: neither copy is any title's.
		if _, err := os.Lstat(onFast); err == nil || target(t, r.svc, eps[1].ID).State != store.TargetHeld {
			t.Errorf("held already: %v, %+v", treeOf(t, fast), target(t, r.svc, eps[1].ID))
		}
		return
	}
	if bodies := r.cat.bodies(); len(bodies) != 1 || bodies[0]["path"] != onFast {
		t.Fatalf("hand-overs: %v", bodies)
	}
	r.svc.removeLeftovers(time.Now())
	r.svc.storages.wg.Wait()
	if _, err := os.Lstat(onFast); err != nil {
		t.Errorf("the file the library was given is gone: %v", err)
	}
}
