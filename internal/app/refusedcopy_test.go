package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

const (
	refusedRel  = "Show.Name.S01E02.1080p.WEB-DL.x265-G"
	refusedFile = refusedRel + "/" + refusedRel + ".mkv"
	heldBy      = "it-held"
)

// conflictCase is what the library plays the item a 409 names from: certain
// when acquire can see that it is another file, which is there.
type conflictCase struct {
	name    string
	certain bool
	// plays tells the catalog's read side, once the file is handed over at
	// handed; download is the client's own file.
	plays func(t *testing.T, api *holdingsAPI, handed, download string)
}

func conflictCases() []conflictCase {
	write := func(t *testing.T, name, body string) string {
		t.Helper()
		p := filepath.Join(t.TempDir(), name)
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Error(err)
		}
		return p
	}
	answers := func(code int, body string) func(*testing.T, *holdingsAPI, string, string) {
		return func(_ *testing.T, api *holdingsAPI, _, _ string) { api.answers(heldBy, code, body) }
	}
	linked := func(link func(from, to string) error) func(*testing.T, *holdingsAPI, string, string) {
		return func(t *testing.T, api *holdingsAPI, handed, _ string) {
			p := filepath.Join(t.TempDir(), "Linked.mkv")
			if err := link(handed, p); err != nil {
				t.Error(err)
			}
			api.plays(heldBy, p)
		}
	}
	return []conflictCase{
		{"another file, which is there", true, func(t *testing.T, api *holdingsAPI, _, _ string) {
			api.plays(heldBy, write(t, "Held.mkv", "another file"))
		}},
		{"a package without its original", true, func(t *testing.T, api *holdingsAPI, _, _ string) {
			dir := filepath.Dir(write(t, "package.json", "{}"))
			body, _ := json.Marshal(map[string]any{"itemId": heldBy, "original": nil,
				"package": map[string]any{"dir": dir, "record": "package.json"}})
			api.answers(heldBy, 0, string(body))
		}},
		{"the same path", false, func(_ *testing.T, api *holdingsAPI, handed, _ string) { api.plays(heldBy, handed) }},
		{"the same path in other letters", false, func(_ *testing.T, api *holdingsAPI, handed, _ string) {
			api.plays(heldBy, filepath.Join(filepath.Dir(handed), strings.ToUpper(filepath.Base(handed))))
		}},
		{"a symbolic link to it", false, linked(os.Symlink)},
		{"a hard link of it", false, linked(os.Link)},
		{"the download itself", false, func(_ *testing.T, api *holdingsAPI, _, download string) { api.plays(heldBy, download) }},
		{"another file, which is gone", false, func(t *testing.T, api *holdingsAPI, _, _ string) {
			api.plays(heldBy, filepath.Join(t.TempDir(), "Gone.mkv"))
		}},
		{"a path under another mount", false, func(_ *testing.T, api *holdingsAPI, handed, _ string) {
			api.plays(heldBy, "/seen/elsewhere"+handed)
		}},
		{"another file, which is empty", false, func(t *testing.T, api *holdingsAPI, _, _ string) {
			api.plays(heldBy, write(t, "Empty.mkv", ""))
		}},
		{"a folder", false, func(t *testing.T, api *holdingsAPI, _, _ string) { api.plays(heldBy, t.TempDir()) }},
		{"no file", false, answers(0, `{"itemId":"`+heldBy+`","original":null,"package":null}`)},
		{"an answer about another item", false, func(t *testing.T, api *holdingsAPI, _, _ string) {
			body, _ := json.Marshal(map[string]any{"itemId": "it-other", "original": map[string]any{"path": write(t, "Other.mkv", "other")}})
			api.answers(heldBy, 0, string(body))
		}},
		{"the read side away", false, answers(503, "down")},
		{"an item the read side does not know", false, func(*testing.T, *holdingsAPI, string, string) {}},
	}
}

// grabOne tracks a series and grabs its second episode.
func grabOne(t *testing.T, r *managedRig) store.TargetGrab {
	t.Helper()
	_, eps := track(t, r.svc, 4711, "Show Name", 2, true)
	g, err := r.svc.GrabTarget(context.Background(), eps[1].ID, "missing")
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// conflicts makes the catalog answer every hand-over with a 409 naming heldBy,
// played as the case says, and returns where the last file was handed over.
func (c conflictCase) conflicts(t *testing.T, cat *identityCatalog, api *holdingsAPI, download string) *string {
	handed := new(string)
	cat.mode, cat.holder = "conflict", heldBy
	cat.onIngest = func(req katalog.IngestRequest) {
		*handed = req.Path
		c.plays(t, api, req.Path, download)
	}
	return handed
}

// A 409 deletes the copy, and releases the download, only when the item it
// names is seen to be played from another file. Not certain, it is a refusal:
// the copy stays with its subtitles, the target fails with the catalog's
// reason, and the client keeps the download.
func TestAConflictDeletesTheCopyOnlyWhenTheLibraryPlaysAnotherFile(t *testing.T) {
	for _, c := range conflictCases() {
		t.Run(c.name, func(t *testing.T) {
			r := newManagedRig(t, refusedRel)
			download := filepath.Join(r.downloads, "nzbget", "complete", refusedFile)
			handed := c.conflicts(t, r.cat, r.api, download)
			g := grabOne(t, r)
			r.done(t, g, map[string]string{refusedFile: "the episode", refusedRel + "/" + refusedRel + ".en.srt": "subs"}, refusedRel)
			r.svc.importNext(context.Background())
			st := target(t, r.svc, g.TargetIDs[0])
			got, _ := r.svc.st.GetTargetGrab(context.Background(), g.ID)
			if *handed == "" || *handed == download {
				t.Fatalf("handed over at %q", *handed)
			}
			if !exists(download) {
				t.Error("acquire touched the client's file")
			}
			if c.certain {
				if left := treeOf(t, r.arrivals); len(left) != 0 {
					t.Errorf("the copy stays: %v", left)
				}
				if st.State != store.TargetHeld || st.HeldItemID != heldBy || got.State != store.GrabImported || r.released() != 1 {
					t.Errorf("target %s %q, grab %s, released %d times", st.State, st.HeldItemID, got.State, r.released())
				}
				return
			}
			if left := treeOf(t, r.arrivals); len(left) != 2 || !exists(*handed) {
				t.Errorf("the copy and its subtitles: %v", left)
			}
			if st.State != store.TargetFailed || !strings.HasPrefix(st.Detail,
				"the catalog refused "+refusedRel+".mkv: the library holds it as another item") {
				t.Errorf("target %s: %q", st.State, st.Detail)
			}
			if got.State != store.GrabFailed || r.released() != 0 {
				t.Errorf("grab %s, released %d times", got.State, r.released())
			}
			r.svc.holdingsMu.Lock()
			defer r.svc.holdingsMu.Unlock()
			if !r.svc.holdingsIDs[g.TitleID] {
				t.Error("what the library holds of the title was not asked for")
			}
		})
	}
}

// Handed over in place, the copy is the download itself: a 409 leaves it
// alone whatever the library plays, and the target is held only when it plays
// another file.
func TestAConflictInPlaceKeepsTheDownload(t *testing.T) {
	for _, c := range conflictCases() {
		t.Run(c.name, func(t *testing.T) {
			r := newManagedRig(t, refusedRel)
			r.svc.cfg.ArrivalsRoot = r.downloads // the client downloads into the arrivals
			download := filepath.Join(r.downloads, "nzbget", "complete", refusedFile)
			handed := c.conflicts(t, r.cat, r.api, download)
			g := grabOne(t, r)
			r.done(t, g, map[string]string{refusedFile: "the episode"}, refusedRel)
			r.svc.importNext(context.Background())
			if *handed != download {
				t.Fatalf("handed over at %q", *handed)
			}
			if !exists(download) || r.released() != 0 {
				t.Errorf("the download is there: %v, released %d times", exists(download), r.released())
			}
			want := store.TargetFailed
			if c.certain {
				want = store.TargetHeld
			}
			if st := target(t, r.svc, g.TargetIDs[0]); st.State != want {
				t.Errorf("target %s: %q", st.State, st.Detail)
			}
		})
	}
}

// A request's movie: served, and its download released, by a 409 only when
// the library plays another file; else it failed with the catalog's reason.
// Copied or in place.
func TestAConflictServesARequestOnlyWhenTheLibraryPlaysAnotherFile(t *testing.T) {
	for _, inPlace := range []bool{false, true} {
		for _, c := range conflictCases() {
			name := "copied/"
			if inPlace {
				name = "in place/"
			}
			t.Run(name+c.name, func(t *testing.T) {
				r := newImportRig(t)
				cat, api := &identityCatalog{}, newHoldingsAPI()
				r.svc.kc = katalog.New(cat.server(t).URL, api.server(t).URL, nil)
				if inPlace {
					r.svc.cfg.ArrivalsRoot = r.downloads
				}
				download := filepath.Join(r.downloads, "nzbget", "complete", "Film.2020.mkv")
				handed := c.conflicts(t, cat, api, download)
				w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
				r.svc.importNext(context.Background())
				if *handed == "" || inPlace != (*handed == download) {
					t.Fatalf("handed over at %q", *handed)
				}
				if !exists(*handed) || !exists(download) {
					t.Errorf("the file handed over is there: %v, the download: %v", exists(*handed), exists(download))
				}
				released := 0
				got := r.wanted(t, w.ID)
				if c.certain {
					if !inPlace {
						released = 1
					}
					if got.Status != "fulfilled" || got.ItemID != heldBy {
						t.Errorf("request %s %q, item %q", got.Status, got.Detail, got.ItemID)
					}
				} else if got.Status != "failed" || !strings.Contains(got.Detail, "the library holds it as another item") || got.ItemID != "" {
					t.Errorf("request %s %q, item %q", got.Status, got.Detail, got.ItemID)
				}
				if n := len(r.clients.editqueue); n != released {
					t.Errorf("released %d times, want %d", n, released)
				}
			})
		}
	}
}

// Every file of the download counts as its own, a sample too: the item is
// played from the download then, which stays.
func TestAConflictWithATitleOfTheDownloadsSampleKeepsIt(t *testing.T) {
	r := newManagedRig(t, refusedRel)
	sample := refusedRel + "/Sample/sample.mkv"
	r.cat.mode, r.cat.holder = "conflict", heldBy
	r.api.plays(heldBy, filepath.Join(r.downloads, "nzbget", "complete", sample))
	g := grabOne(t, r)
	r.done(t, g, map[string]string{refusedFile: "the episode", sample: "a sample"}, refusedRel)
	r.svc.importNext(context.Background())
	if left := treeOf(t, r.arrivals); len(left) != 1 || r.released() != 0 {
		t.Errorf("arrivals %v, released %d times", left, r.released())
	}
}

// A 409 that names no item says nothing of what the library plays: a refusal,
// the copy stays.
func TestAConflictWithoutAnItemKeepsTheCopy(t *testing.T) {
	r := newManagedRig(t, refusedRel)
	r.cat.code, r.cat.answer = 409, `{"error":"the title is being changed: hand it over again"}`
	g := grabOne(t, r)
	r.done(t, g, map[string]string{refusedFile: "the episode"}, refusedRel)
	r.svc.importNext(context.Background())
	if left := treeOf(t, r.arrivals); len(left) != 1 || r.released() != 0 {
		t.Errorf("arrivals %v, released %d times", left, r.released())
	}
	if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetFailed || !strings.Contains(st.Detail, "is being changed") {
		t.Errorf("target %s: %q", st.State, st.Detail)
	}
}

// A 503 is asked again: nothing fails, nothing goes.
func TestABusyCatalogKeepsTheCopyAndIsAskedAgain(t *testing.T) {
	r := newManagedRig(t, refusedRel)
	r.cat.mode = "down"
	g := grabOne(t, r)
	r.done(t, g, map[string]string{refusedFile: "the episode"}, refusedRel)
	r.svc.importNext(context.Background())
	if left := treeOf(t, r.arrivals); len(left) != 1 || r.released() != 0 {
		t.Errorf("arrivals %v, released %d times", left, r.released())
	}
	im := r.importOf(t, "nzbget", g.ClientJobID)
	if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetDownloaded || im.State != store.ImportPending || im.Attempts != 0 {
		t.Errorf("target %s, import %s after %d tries", st.State, im.State, im.Attempts)
	}
	r.cat.set("")
	r.due(t, "nzbget", g.ClientJobID)
	r.svc.importNext(context.Background())
	if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetHeld || r.released() != 1 {
		t.Errorf("asked again: target %s, released %d times", st.State, r.released())
	}
}

// A title a scan made that did not take over all of the hand-over has the
// file all the same: taken in, the reason beside it.
func TestWhatTheCatalogDidNotTakeOverIsSaid(t *testing.T) {
	const answer = `{"itemId":"it-1","created":false,"notTakenOver":"the title keeps the name a person gave it"}`
	const said = "; pipeline running; not taken over: the title keeps the name a person gave it"
	t.Run("a target", func(t *testing.T) {
		r := newManagedRig(t, refusedRel)
		r.cat.code, r.cat.answer = 200, answer
		g := grabOne(t, r)
		r.done(t, g, map[string]string{refusedFile: "the episode"}, refusedRel)
		r.svc.importNext(context.Background())
		st := target(t, r.svc, g.TargetIDs[0])
		if st.State != store.TargetHeld || st.HeldItemID != "it-1" || st.Detail != "in the library as item it-1"+said {
			t.Errorf("target %s %q: %q", st.State, st.HeldItemID, st.Detail)
		}
		if left := treeOf(t, r.arrivals); len(left) != 1 || r.released() != 1 {
			t.Errorf("arrivals %v, released %d times", left, r.released())
		}
	})
	for _, inPlace := range []bool{false, true} {
		name := "a request, copied"
		if inPlace {
			name = "a request, in place"
		}
		t.Run(name, func(t *testing.T) {
			r := newImportRig(t)
			cat := &identityCatalog{code: 200, answer: answer}
			r.svc.kc = katalog.New(cat.server(t).URL, "", nil)
			if inPlace {
				r.svc.cfg.ArrivalsRoot = r.downloads
			}
			w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
			r.svc.importNext(context.Background())
			if got := r.wanted(t, w.ID); got.Status != "packaging" || got.ItemID != "it-1" || !strings.HasSuffix(got.Detail, "ingested"+said) {
				t.Errorf("request %s %q: %q", got.Status, got.ItemID, got.Detail)
			}
		})
	}
}

// A copy waiting for the catalog when its grab is given up stays: a scan may
// have made a title of it, which plays it.
func TestAWaitingCopyStaysWhenItsGrabIsGivenUp(t *testing.T) {
	for name, giveUp := range map[string]func(t *testing.T, r *managedRig, g store.TargetGrab){
		"cancelled": func(_ *testing.T, r *managedRig, g store.TargetGrab) {
			r.svc.cancelTargetGrab(context.Background(), g.Adapter, g.ClientJobID)
		},
		"given up before the next try": func(t *testing.T, r *managedRig, g store.TargetGrab) {
			if _, err := r.svc.st.FreeTargetGrab(context.Background(), g.ID, "given up"); err != nil {
				t.Fatal(err)
			}
			r.due(t, "nzbget", g.ClientJobID)
			r.svc.importNext(context.Background())
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newManagedRig(t, refusedRel)
			r.svc.cfg.ReplaceRoot = t.TempDir() // the folder a refused copy is deleted from
			r.cat.mode = "old"
			g := grabOne(t, r)
			r.done(t, g, map[string]string{refusedFile: "the episode"}, refusedRel)
			r.svc.importNext(context.Background())
			if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetWaiting {
				t.Fatalf("target %s: %q", st.State, st.Detail)
			}
			giveUp(t, r, g)
			if got, _ := r.svc.st.GetTargetGrab(context.Background(), g.ID); got.State != store.GrabFailed {
				t.Errorf("grab %s", got.State)
			}
			if im := r.importOf(t, "nzbget", g.ClientJobID); im.State != store.ImportDone {
				t.Errorf("import %s", im.State)
			}
			if left := treeOf(t, r.arrivals); len(left) != 1 || r.released() != 0 {
				t.Errorf("arrivals %v, released %d times", left, r.released())
			}
		})
	}
}

// Two files may be one: on one device its number tells; on two — storage
// mounted twice — only another size tells them apart.
func TestWhetherTwoFilesMayBeOne(t *testing.T) {
	f := fileID{dev: 1, ino: 10, size: 100}
	for _, c := range []struct {
		name string
		o    fileID
		want bool
	}{
		{"the same", fileID{1, 10, 100}, true},
		{"the same, grown meanwhile", fileID{1, 10, 200}, true},
		{"another of its size on its device", fileID{1, 11, 100}, false},
		{"one of its size on another device", fileID{2, 11, 100}, true},
		{"one of another size on another device", fileID{2, 10, 200}, false},
	} {
		if got := f.maybe(c.o); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"/a/Film.mkv", "/a/b/../film.MKV", true},
		{"/a/Caf\u00e9.mkv", "/a/Cafe\u0301.mkv", true},
		{"/a/Film.mkv", "/b/Film.mkv", false},
	} {
		if got := samePath(c.a, c.b); got != c.want {
			t.Errorf("%s and %s: %v", c.a, c.b, got)
		}
	}
	// One path is one file, before anything is looked at.
	if err := anotherFile("/not/there/Film.mkv", "/not/there/film.mkv"); err == nil || !strings.Contains(err.Error(), "is its own file") {
		t.Errorf("one path: %v", err)
	}
}
