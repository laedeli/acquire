package app

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/laedeli/acquire/internal/arrivals"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// An error is no answer: what can't be read, a copy's place or a part of the
// download, is not taken for another file or for no file.

// closed makes a folder or a file unreadable, until open or the test's end.
func closed(t *testing.T, path string) (open func()) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads everything")
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	open = func() { _ = os.Chmod(path, info.Mode().Perm()) }
	if err := os.Chmod(path, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(open)
	return open
}

// awayKinds are the errors of a storage that is away for a moment, lastingKinds
// those of a place that stays as it is.
var (
	awayKinds = map[string]error{"an I/O error": syscall.EIO, "a stale mount": syscall.ESTALE, "no answer in time": syscall.ETIMEDOUT,
		"a lost connection": syscall.ENOTCONN}
	lastingKinds = map[string]error{"no rights": syscall.EACCES, "not permitted": syscall.EPERM, "a name too long": syscall.ENAMETOOLONG,
		"not a folder": syscall.ENOTDIR}
)

// unseenPlaces makes every look at a copy's place fail, seeing it or comparing
// it, until goOn or the test's end.
func unseenPlaces(t *testing.T) (stop func(look string, err error), goOn func()) {
	stop = func(look string, err error) {
		if look == "seeing it" {
			lookAt = func(p string) (os.FileInfo, error) { return nil, &fs.PathError{Op: "lstat", Path: p, Err: err} }
			return
		}
		sameFile = func(_, p string) (bool, error) { return false, &fs.PathError{Op: "read", Path: p, Err: err} }
	}
	goOn = func() { lookAt, sameFile = os.Lstat, arrivals.Same }
	t.Cleanup(goOn)
	return stop, goOn
}

// The place of a copy that will never be looked at as it is: each try counts,
// the stepTries-th stops the import and says why, the client keeps the
// download, and started again once that is mended it goes on.
func TestAPlaceThatNeverCanBeLookedAtStopsTheImport(t *testing.T) {
	ctx := context.Background()
	stop, goOn := unseenPlaces(t)
	// kept looks at what is there once the import stopped
	tries := func(t *testing.T, r *importRig, job string, kept func()) {
		t.Helper()
		for try := 1; try <= stepTries; try++ {
			r.due(t, "nzbget", job)
			r.svc.importNext(ctx)
			im, want := r.importOf(t, "nzbget", job), store.ImportPending
			if try == stepTries {
				want = store.ImportFailed
			}
			if im.State != want || im.Attempts != try {
				t.Fatalf("try %d: import %s after %d tries: %s", try, im.State, im.Attempts, im.Detail)
			}
		}
		if im := r.importOf(t, "nzbget", job); !strings.Contains(im.Detail, "stopped trying") || !strings.Contains(im.Detail, "the place of the copy") {
			t.Errorf("the import says %q", im.Detail)
		}
		kept()
		goOn()
		if err := r.svc.RestartImport(ctx, "nzbget", job, "admin"); err != nil {
			t.Fatal(err)
		}
		r.svc.importNext(ctx)
	}
	for kind, lasting := range lastingKinds {
		for _, look := range []string{"seeing it", "comparing it"} {
			t.Run("a target, "+look+", "+kind, func(t *testing.T) {
				r := newManagedRig(t, refusedRel)
				g := grabOne(t, r)
				put(t, filepath.Join(r.arrivals, "acquire", g.ID, "nzbget-"+g.ClientJobID, refusedRel+".en.srt"), "subs")
				r.done(t, g, map[string]string{refusedFile: "the episode", refusedRel + "/" + refusedRel + ".en.srt": "subs"}, refusedRel)
				stop(look, lasting)
				tries(t, r.importRig, g.ClientJobID, func() {
					if n := r.released(); n != 0 || len(r.cat.bodies()) != 0 {
						t.Errorf("stopped: released %d times, handed over %d times", n, len(r.cat.bodies()))
					}
				})
				if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetHeld || r.released() != 1 {
					t.Errorf("started again: target %s %q, released %d times", st.State, st.Detail, r.released())
				}
			})
			t.Run("a request, "+look+", "+kind, func(t *testing.T) {
				r := newImportRig(t)
				w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020/Film.2020.mkv": "the film", "Film.2020/Film.2020.en.srt": "subs"}, "Film.2020")
				put(t, filepath.Join(r.arrivals, "acquire", w.ID, "nzbget-42", "Film.2020.en.srt"), "subs")
				stop(look, lasting)
				tries(t, r, "42", func() {
					if got := r.wanted(t, w.ID); got.Status != "failed" || len(r.clients.editqueue) != 0 {
						t.Errorf("stopped: request %s %q, released %d times", got.Status, got.Detail, len(r.clients.editqueue))
					}
				})
				if got := r.wanted(t, w.ID); got.Status != "packaging" || len(r.clients.editqueue) != 1 {
					t.Errorf("started again: request %s %q, released %d times", got.Status, got.Detail, len(r.clients.editqueue))
				}
			})
		}
	}
}

// The place of a copy that can't be looked at because the storage is away, at
// the first try and at every later one: nothing is said of what lies there, no
// try is counted, nothing is blocked or released; once it is back, the import
// goes on.
func TestAPlaceThatCantBeLookedAtIsTriedAgain(t *testing.T) {
	stop, goOn := unseenPlaces(t)
	for kind, away := range awayKinds {
		for _, look := range []string{"seeing it", "comparing it"} {
			t.Run("a target, "+look+", "+kind, func(t *testing.T) {
				r := newManagedRig(t, refusedRel)
				g := grabOne(t, r)
				// the subtitles are there already: something to compare
				put(t, filepath.Join(r.arrivals, "acquire", g.ID, "nzbget-"+g.ClientJobID, refusedRel+".en.srt"), "subs")
				r.done(t, g, map[string]string{refusedFile: "the episode", refusedRel + "/" + refusedRel + ".en.srt": "subs"}, refusedRel)
				stop(look, away)
				for try := 1; try <= stepTries+1; try++ {
					r.due(t, "nzbget", g.ClientJobID)
					r.svc.importNext(context.Background())
					im, st := r.importOf(t, "nzbget", g.ClientJobID), target(t, r.svc, g.TargetIDs[0])
					if im.State != store.ImportPending || im.Attempts != 0 || st.State != store.TargetDownloaded || st.Cause == nil ||
						st.Cause.Code != store.CauseCopyFailed || r.released() != 0 || len(r.cat.bodies()) != 0 {
						t.Fatalf("try %d: import %s after %d tries, target %s %q, released %d times", try, im.State, im.Attempts, st.State, st.Detail, r.released())
					}
				}
				goOn()
				r.due(t, "nzbget", g.ClientJobID)
				r.svc.importNext(context.Background())
				if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetHeld || r.released() != 1 || len(treeOf(t, r.arrivals)) != 2 {
					t.Errorf("there again: target %s %q, released %d times, arrivals %v", st.State, st.Detail, r.released(), treeOf(t, r.arrivals))
				}
			})
			t.Run("a request, "+look+", "+kind, func(t *testing.T) {
				r := newImportRig(t)
				w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020/Film.2020.mkv": "the film", "Film.2020/Film.2020.en.srt": "subs"}, "Film.2020")
				put(t, filepath.Join(r.arrivals, "acquire", w.ID, "nzbget-42", "Film.2020.en.srt"), "subs")
				stop(look, away)
				for try := 1; try <= stepTries+1; try++ {
					r.due(t, "nzbget", "42")
					r.svc.importNext(context.Background())
					im, got := r.importOf(t, "nzbget", "42"), r.wanted(t, w.ID)
					if im.State != store.ImportPending || im.Attempts != 0 || got.Status != "downloading" || len(r.clients.editqueue) != 0 {
						t.Fatalf("try %d: import %s after %d tries, request %s %q", try, im.State, im.Attempts, got.Status, got.Detail)
					}
				}
				goOn()
				r.due(t, "nzbget", "42")
				r.svc.importNext(context.Background())
				if got := r.wanted(t, w.ID); got.Status != "packaging" || len(r.clients.editqueue) != 1 {
					t.Errorf("there again: request %s %q, released %d times", got.Status, got.Detail, len(r.clients.editqueue))
				}
			})
		}
	}
}

// The arrivals closed for a moment once the copy is there whole: one try is
// counted, and the next one finds the copy as it was.
func TestArrivalsClosedAfterTheCopyAreTriedAgain(t *testing.T) {
	r := newManagedRig(t, refusedRel)
	r.cat.set("down")
	g := grabOne(t, r)
	r.done(t, g, map[string]string{refusedFile: "the episode"}, refusedRel)
	r.svc.importNext(context.Background())
	open := closed(t, r.arrivals)
	r.cat.set("")
	r.due(t, "nzbget", g.ClientJobID)
	r.svc.importNext(context.Background())
	if im, st := r.importOf(t, "nzbget", g.ClientJobID), target(t, r.svc, g.TargetIDs[0]); im.State != store.ImportPending ||
		im.Attempts != 1 || st.State != store.TargetDownloaded || r.released() != 0 {
		t.Errorf("closed: import %s after %d tries, target %s %q", im.State, im.Attempts, st.State, st.Detail)
	}
	open()
	r.due(t, "nzbget", g.ClientJobID)
	r.svc.importNext(context.Background())
	if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetHeld || r.released() != 1 || len(treeOf(t, r.arrivals)) != 1 {
		t.Errorf("open again: target %s %q, released %d times, arrivals %v", st.State, st.Detail, r.released(), treeOf(t, r.arrivals))
	}
}

// Where the download's own file is what can't be read, that is said, and a try
// is counted: it is not the place of the copy.
func TestTheDownloadsOwnUnreadableFileCountsATry(t *testing.T) {
	r := newManagedRig(t, refusedRel)
	g := grabOne(t, r)
	put(t, filepath.Join(r.arrivals, "acquire", g.ID, "nzbget-"+g.ClientJobID, refusedRel+".en.srt"), "subs")
	r.done(t, g, map[string]string{refusedFile: "the episode", refusedRel + "/" + refusedRel + ".en.srt": "subs"}, refusedRel)
	closed(t, filepath.Join(r.downloads, "nzbget", "complete", refusedRel, refusedRel+".en.srt"))
	r.svc.importNext(context.Background())
	im := r.importOf(t, "nzbget", g.ClientJobID)
	if im.State != store.ImportPending || im.Attempts != 1 || strings.Contains(im.Detail, "the place of the copy") {
		t.Errorf("import %s after %d tries: %q", im.State, im.Attempts, im.Detail)
	}
}

// packWithAFolder is a finished pack of two episodes, the second in a folder of
// its own, which is returned.
func packWithAFolder(t *testing.T, r *managedRig) (store.TargetGrab, []store.Target, string) {
	t.Helper()
	g, eps := grabPack(t, r, 2)
	r.done(t, g, map[string]string{packRel + "/Show.Name.S01E01.1080p.mkv": "one", packRel + "/Second/Show.Name.S01E02.1080p.mkv": "two"}, packRel)
	return g, eps, filepath.Join(r.downloads, "nzbget", "complete", packRel, "Second")
}

// A folder of the download that can't be read may hold an episode: none is said
// to be missing and the download stays, until all of it is known.
func TestAFolderOfTheDownloadThatCantBeReadKeepsIt(t *testing.T) {
	t.Run("at the first try", func(t *testing.T) {
		r := newManagedRig(t, packRel)
		g, eps, folder := packWithAFolder(t, r)
		open := closed(t, folder)
		r.svc.importNext(context.Background())
		im := r.importOf(t, "nzbget", g.ClientJobID)
		got, _ := r.svc.st.GetTargetGrab(context.Background(), g.ID)
		if im.State != store.ImportPending || r.released() != 0 || len(r.cat.bodies()) != 0 || len(got.TargetIDs) != 2 {
			t.Errorf("closed: import %s %q, released %d times, handed over %d times, the grab holds %v", im.State, im.Detail, r.released(), len(r.cat.bodies()), got.TargetIDs)
		}
		for _, e := range eps {
			if st := target(t, r.svc, e.ID); st.State != store.TargetDownloaded || st.Cause == nil || st.Cause.Code != store.CauseCopyFailed {
				t.Errorf("closed: target %s %q", st.State, st.Detail)
			}
		}
		open()
		r.due(t, "nzbget", g.ClientJobID)
		r.svc.importNext(context.Background())
		for _, e := range eps {
			if st := target(t, r.svc, e.ID); st.State != store.TargetHeld {
				t.Errorf("open again: target %s %q", st.State, st.Detail)
			}
		}
		if r.released() != 1 {
			t.Errorf("open again: released %d times", r.released())
		}
	})
	t.Run("started again after its episode was refused", func(t *testing.T) {
		ctx := context.Background()
		r := newManagedRig(t, packRel)
		r.cat.holder = heldBy
		r.cat.onIngest = func(req katalog.IngestRequest) {
			r.cat.set(map[bool]string{true: "conflict"}[*req.EpisodeNumber == 2])
		}
		g, eps, folder := packWithAFolder(t, r)
		r.svc.importNext(ctx)
		if st := target(t, r.svc, eps[1].ID); st.State != store.TargetFailed {
			t.Fatalf("the refused episode %s %q", st.State, st.Detail)
		}
		open := closed(t, folder)
		if err := r.svc.RestartImport(ctx, "nzbget", g.ClientJobID, "admin"); err != nil {
			t.Fatal(err)
		}
		r.svc.importNext(ctx)
		files, err := r.svc.st.GrabFiles(ctx, g.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			if f.TargetID == eps[1].ID && f.State != "failed" {
				t.Errorf("closed: the refused file is recorded as %s", f.State)
			}
		}
		if got, _ := r.svc.st.GetTargetGrab(ctx, g.ID); r.released() != 0 || len(got.TargetIDs) != 2 {
			t.Errorf("closed: released %d times, the grab holds %v", r.released(), got.TargetIDs)
		}
		open()
		r.cat.onIngest = func(katalog.IngestRequest) { r.cat.set("") }
		r.due(t, "nzbget", g.ClientJobID)
		r.svc.importNext(ctx)
		if st := target(t, r.svc, eps[1].ID); st.State != store.TargetHeld || r.released() != 1 {
			t.Errorf("open again: target %s %q, released %d times", st.State, st.Detail, r.released())
		}
	})
	t.Run("a request's movie", func(t *testing.T) {
		r := newImportRig(t)
		film := put(t, filepath.Join(r.downloads, "nzbget", "complete", "Film.2020", "Film", "Film.2020.mkv"), "the whole film")
		open := closed(t, filepath.Dir(film))
		w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020/Clip.mkv": "a clip"}, "Film.2020")
		r.svc.importNext(context.Background())
		if im, got := r.importOf(t, "nzbget", "42"), r.wanted(t, w.ID); im.State != store.ImportPending || got.Status != "downloading" ||
			len(r.catalog.paths) != 0 || len(r.clients.editqueue) != 0 {
			t.Errorf("closed: import %s, request %s %q, handed over %v", im.State, got.Status, got.Detail, r.catalog.paths)
		}
		open()
		r.due(t, "nzbget", "42")
		r.svc.importNext(context.Background())
		if got := r.wanted(t, w.ID); got.Status != "packaging" || len(r.catalog.paths) != 1 || filepath.Base(r.catalog.paths[0]) != "Film.2020.mkv" {
			t.Errorf("open again: request %s %q, handed over %v", got.Status, got.Detail, r.catalog.paths)
		}
	})
	t.Run("a request's movie in place", func(t *testing.T) {
		r := newImportRig(t)
		r.svc.cfg.ArrivalsRoot = r.downloads
		film := put(t, filepath.Join(r.downloads, "nzbget", "complete", "Film.2020", "Film", "Film.2020.mkv"), "the whole film")
		closed(t, filepath.Dir(film))
		w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020/Clip.mkv": "a clip"}, "Film.2020")
		if got := r.wanted(t, w.ID); got.Status != "failed" || !strings.HasPrefix(got.Detail, store.DownloadUnreadLead) || len(r.catalog.paths) != 0 {
			t.Errorf("request %s %q, handed over %v", got.Status, got.Detail, r.catalog.paths)
		}
	})
	t.Run("a replacement", func(t *testing.T) {
		r := newReplaceRig(t)
		g, err := r.pick(t)
		if err != nil {
			t.Fatal(err)
		}
		folder := filepath.Dir(put(t, filepath.Join(r.downloads, "nzbget", "complete", replaceRelease, "More", "More.mkv"), "more"))
		open := closed(t, folder)
		r.finished(t, g)
		if im := r.importOf(t, "nzbget", g.ClientJobID); im.State != store.ImportPending || r.released() != 0 || len(r.kat.doneCalls()) != 0 {
			t.Errorf("closed: import %s %q, released %d times", im.State, im.Detail, r.released())
		}
		open()
		if err := os.RemoveAll(folder); err != nil {
			t.Fatal(err)
		}
		r.managedRig.due(t, "nzbget", g.ClientJobID)
		r.svc.importNext(context.Background())
		if st := r.grab(t, g.ID); st.State != store.GrabImported {
			t.Errorf("open again: grab %s %q", st.State, st.Detail)
		}
	})
}

// A folder that can't be read holds a download up only where its files would
// count once read: samples and extras would not. A system's own folder is no
// such kind: an episode or a movie in one is taken like any other.
func TestOnlyAFolderWhoseFilesCountHoldsADownloadUp(t *testing.T) {
	ctx := context.Background()
	for _, name := range []string{"Sample", "extras", "Behind the Scenes"} {
		t.Run("a pack, "+name, func(t *testing.T) {
			r := newManagedRig(t, packRel)
			g, eps := grabPack(t, r, 2)
			closed(t, filepath.Dir(put(t, filepath.Join(r.downloads, "nzbget", "complete", packRel, name, "clip.mkv"), "a clip")))
			r.done(t, g, map[string]string{packRel + "/Show.Name.S01E01.1080p.mkv": "one", packRel + "/Show.Name.S01E02.1080p.mkv": "two"}, packRel)
			r.svc.importNext(ctx)
			for _, e := range eps {
				if st := target(t, r.svc, e.ID); st.State != store.TargetHeld {
					t.Errorf("target %s %q", st.State, st.Detail)
				}
			}
			if r.released() != 1 {
				t.Errorf("released %d times", r.released())
			}
		})
		t.Run("a request's movie, "+name, func(t *testing.T) {
			r := newImportRig(t)
			closed(t, filepath.Dir(put(t, filepath.Join(r.downloads, "nzbget", "complete", "Film.2020", name, "clip.mkv"), "a clip")))
			w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020/Film.2020.mkv": "the film"}, "Film.2020")
			r.svc.importNext(ctx)
			if got := r.wanted(t, w.ID); got.Status != "packaging" || len(r.clients.editqueue) != 1 {
				t.Errorf("request %s %q, released %d times", got.Status, got.Detail, len(r.clients.editqueue))
			}
		})
	}
	for _, name := range []string{"@eaDir", "#recycle", ".hidden", "Second"} {
		t.Run("a pack, "+name, func(t *testing.T) {
			r := newManagedRig(t, packRel)
			g, eps := grabPack(t, r, 2)
			open := closed(t, filepath.Dir(put(t, filepath.Join(r.downloads, "nzbget", "complete", packRel, name, "Show.Name.S01E02.1080p.mkv"), "two")))
			r.done(t, g, map[string]string{packRel + "/Show.Name.S01E01.1080p.mkv": "one"}, packRel)
			r.svc.importNext(ctx)
			if im := r.importOf(t, "nzbget", g.ClientJobID); im.State != store.ImportPending || r.released() != 0 || len(r.cat.bodies()) != 0 {
				t.Errorf("closed: import %s %q, released %d times", im.State, im.Detail, r.released())
			}
			open()
			r.due(t, "nzbget", g.ClientJobID)
			r.svc.importNext(ctx)
			if st := target(t, r.svc, eps[1].ID); st.State != store.TargetHeld || r.released() != 1 {
				t.Errorf("read: target %s %q, released %d times", st.State, st.Detail, r.released())
			}
		})
		t.Run("a request's movie, "+name, func(t *testing.T) {
			r := newImportRig(t)
			open := closed(t, filepath.Dir(put(t, filepath.Join(r.downloads, "nzbget", "complete", "Film.2020", name, "Film.2020.mkv"), "the whole film")))
			w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020/Clip.mkv": "a clip"}, "Film.2020")
			r.svc.importNext(ctx)
			if got := r.wanted(t, w.ID); got.Status != "downloading" || len(r.catalog.paths) != 0 {
				t.Errorf("closed: request %s %q, handed over %v", got.Status, got.Detail, r.catalog.paths)
			}
			open()
			r.due(t, "nzbget", "42")
			r.svc.importNext(ctx)
			if len(r.catalog.paths) != 1 || filepath.Base(r.catalog.paths[0]) != "Film.2020.mkv" {
				t.Errorf("read: handed over %v", r.catalog.paths)
			}
		})
	}
}

// A file whose name is seen and whose size can't be read — its folder may be
// listed and not entered — is not left out as if it were not there: the pack
// waits for it, and does not call its episode missing.
func TestAFileWhoseSizeCantBeReadIsNotMissing(t *testing.T) {
	ctx := context.Background()
	r := newManagedRig(t, packRel)
	g, eps, folder := packWithAFolder(t, r)
	open := closed(t, folder)
	if err := os.Chmod(folder, 0o444); err != nil {
		t.Fatal(err)
	}
	r.svc.importNext(ctx)
	im, st := r.importOf(t, "nzbget", g.ClientJobID), target(t, r.svc, eps[1].ID)
	if im.State != store.ImportPending || r.released() != 0 || st.State != store.TargetDownloaded {
		t.Errorf("import %s %q, released %d times, target %s %q", im.State, im.Detail, r.released(), st.State, st.Detail)
	}
	open()
	r.due(t, "nzbget", g.ClientJobID)
	r.svc.importNext(ctx)
	if st := target(t, r.svc, eps[1].ID); st.State != store.TargetHeld || r.released() != 1 {
		t.Errorf("read: target %s %q, released %d times", st.State, st.Detail, r.released())
	}
}

// What a download reported that can't be seen: a folder, for all that is known,
// is an error; a video is kept by its name; what is not there holds nothing.
func TestTheVideosOfWhatCantBeSeen(t *testing.T) {
	root := t.TempDir()
	shut := filepath.Join(root, "shut")
	film := put(t, filepath.Join(shut, "Film", "Film.mkv"), "the film")
	closed(t, shut)
	for _, c := range []struct {
		path   string
		videos int
		unread bool
	}{
		{filepath.Dir(film), 0, true},
		{film, 1, false},
		{filepath.Join(root, "gone"), 0, false},
	} {
		if got, err := listVideos([]string{c.path}); len(got) != c.videos || (err != nil) != c.unread {
			t.Errorf("%s: %+v %v", c.path, got, err)
		}
	}
}

// What became of a grab's files can't be read: not all of it is known to be in
// the library, so the client keeps the download.
func TestADownloadWhoseRecordsCantBeReadIsKept(t *testing.T) {
	ctx := context.Background()
	r := newManagedRig(t, refusedRel)
	g := grabOne(t, r)
	r.done(t, g, map[string]string{refusedFile: "the episode"}, refusedRel)
	r.svc.importNext(ctx)
	if why := r.svc.notAllHeld(ctx, g.ID, importPass{}, nil); why != "" {
		t.Fatalf("all of it is held: %s", why)
	}
	appSQL(t, `ALTER TABLE grab_targets RENAME TO grab_targets_away`)
	t.Cleanup(func() { appSQL(t, `ALTER TABLE IF EXISTS grab_targets_away RENAME TO grab_targets`) })
	if why := r.svc.notAllHeld(ctx, g.ID, importPass{}, nil); !strings.Contains(why, "could not be read") {
		t.Errorf("its records can't be read: %q", why)
	}
}

// An episode let go whose record can't be written stays the grab's, and the
// download with it.
func TestAnEpisodeWhoseRecordCantBeWrittenStaysTheGrabs(t *testing.T) {
	ctx := context.Background()
	r := newManagedRig(t, packRel)
	g, eps := grabPack(t, r, 2)
	appSQL(t, `ALTER TABLE grab_targets ADD CONSTRAINT none_missing CHECK (state <> 'missing')`)
	t.Cleanup(func() { appSQL(t, `ALTER TABLE grab_targets DROP CONSTRAINT IF EXISTS none_missing`) })
	r.done(t, g, map[string]string{packRel + "/Show.Name.S01E01.1080p.mkv": "one"}, packRel)
	r.svc.importNext(ctx)
	got, err := r.svc.st.GetTargetGrab(ctx, g.ID)
	if err != nil || len(got.TargetIDs) != 2 || got.State != store.GrabFailed || r.released() != 0 {
		t.Errorf("the grab %s holds %v (%v), released %d times", got.State, got.TargetIDs, err, r.released())
	}
	if st := target(t, r.svc, eps[1].ID); st.State != store.TargetWanted {
		t.Errorf("the let-go episode %s", st.State)
	}
}

// A request's file that was not taken in has its reason as a target's has: as
// a code with its file, and the catalog's own words for an admin alone.
func TestARequestSaysWhyItsFileWasNotTakenIn(t *testing.T) {
	seen := func(t *testing.T, r *importRig, id string, by Requester) RequestView {
		t.Helper()
		w := r.wanted(t, id)
		views, err := r.svc.views(context.Background(), []store.Wanted{w})
		if err != nil || len(views) != 1 {
			t.Fatalf("%+v %v", views, err)
		}
		return views[0].SeenBy(by)
	}
	admin, person := Requester{Sub: "a", Admin: true}, Requester{Sub: "u"}
	for name, inPlace := range map[string]bool{"refused, copied": false, "refused, in place": true} {
		t.Run(name, func(t *testing.T) {
			r := newImportRig(t)
			cat, api := &identityCatalog{mode: "conflict", holder: heldBy}, newHoldingsAPI()
			cat.onIngest = func(req katalog.IngestRequest) { api.plays(heldBy, req.Path) }
			r.svc.kc = katalog.New(cat.server(t).URL, api.server(t).URL, nil)
			if inPlace {
				r.svc.cfg.ArrivalsRoot = r.downloads
			}
			w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
			r.svc.importNext(context.Background())
			v := seen(t, r, w.ID, admin)
			if c := v.Cause; c == nil || c.Code != store.CauseFileRefused || c.File != "Film.2020.mkv" || c.LibraryFile != store.LibraryFileSame || c.Text == "" {
				t.Errorf("an admin reads %q %+v", v.Detail, c)
			}
			v = seen(t, r, w.ID, person)
			if c := v.Cause; v.Detail != "file refused" || c == nil || c.Code != store.CauseFileRefused || c.File != "Film.2020.mkv" || c.Text != "" {
				t.Errorf("a person reads %q %+v", v.Detail, c)
			}
		})
	}
	t.Run("name taken", func(t *testing.T) {
		r := newImportRig(t)
		w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
		put(t, filepath.Join(r.arrivals, "acquire", w.ID, "nzbget-42", "Film.2020.mkv"), "another film")
		r.svc.importNext(context.Background())
		v := seen(t, r, w.ID, person)
		if c := v.Cause; v.Detail != "file name taken" || c == nil || c.Code != store.CauseFileNameTaken || c.File != "Film.2020.mkv" {
			t.Errorf("a person reads %q %+v", v.Detail, c)
		}
	})
}

// A damaged copy in the arrivals is another file than the download's: it stays
// as it is, however often the import is started again; taken away, the next
// start copies the file again.
func TestADamagedCopyStaysUntilItIsTakenAway(t *testing.T) {
	ctx := context.Background()
	r := newManagedRig(t, refusedRel)
	g := grabOne(t, r)
	there := put(t, filepath.Join(r.arrivals, "acquire", g.ID, "nzbget-"+g.ClientJobID, refusedRel+".mkv"), "the epi")
	r.done(t, g, map[string]string{refusedFile: "the episode"}, refusedRel)
	r.svc.importNext(ctx)
	again := func() store.Target {
		t.Helper()
		if err := r.svc.RestartImport(ctx, "nzbget", g.ClientJobID, "admin"); err != nil {
			t.Fatal(err)
		}
		r.svc.importNext(ctx)
		return target(t, r.svc, g.TargetIDs[0])
	}
	if st := again(); st.State != store.TargetFailed || st.Cause == nil || st.Cause.Code != store.CauseFileNameTaken || r.released() != 0 {
		t.Errorf("target %s %q, released %d times", st.State, st.Detail, r.released())
	}
	holds(t, there, "the epi")
	if err := os.Remove(there); err != nil {
		t.Fatal(err)
	}
	if st := again(); st.State != store.TargetHeld || r.released() != 1 {
		t.Errorf("taken away: target %s %q, released %d times", st.State, st.Detail, r.released())
	}
	holds(t, there, "the episode")
}

// Only a comparison that succeeded says that the place is taken.
func TestAPlaceIsTakenOnlyWhenTheFilesWereCompared(t *testing.T) {
	dir := t.TempDir()
	own, there := put(t, filepath.Join(dir, "own", "A.mkv"), "the film"), put(t, filepath.Join(dir, "there", "A.mkv"), "another!")
	place := func(string) string { return there }
	var taken *placeTakenError
	if _, err := notThere([]string{own}, place); !errors.As(err, &taken) {
		t.Errorf("another file: %v", err)
	}
	closed(t, there)
	var unseen *placeUnseenError
	if _, err := notThere([]string{own}, place); errors.As(err, &taken) || !errors.As(err, &unseen) || !stepLasting(err) {
		t.Errorf("a file that can't be read: %v", err)
	}
}
