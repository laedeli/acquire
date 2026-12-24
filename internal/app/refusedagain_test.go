package app

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

const packRel = "Show.Name.S01.1080p.BluRay.x265-G"

// grabPack tracks a series of n episodes and grabs a pack for all of them.
func grabPack(t *testing.T, r *managedRig, n int) (store.TargetGrab, []store.Target) {
	t.Helper()
	_, eps := track(t, r.svc, 4711, "Show Name", n, true)
	cands, _ := r.svc.SearchTarget(context.Background(), eps[0].ID)
	if len(cands) == 0 {
		t.Fatal("no release found")
	}
	g, err := r.svc.GrabTargetCandidate(context.Background(), eps[0].ID, cands[0])
	if err != nil || len(g.TargetIDs) != n {
		t.Fatalf("grab: %+v %v", g, err)
	}
	return g, eps
}

func put(t *testing.T, path, body string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func holds(t *testing.T, path, body string) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || string(got) != body {
		t.Errorf("%s holds %q (%v), want %q", path, got, err, body)
	}
}

// What acquire looks at itself, once the catalog named a file: any part of the
// download it can't see, or that leads out of it, is doubt, and so is a file
// that differs from the library's only where nobody looked.
func TestAnyDoubtAboutTheLibrarysFile(t *testing.T) {
	big := func(at int, with byte) string {
		b := bytes.Repeat([]byte("x"), 3<<20)
		b[at] = with
		return string(b)
	}
	type sight struct{ held, handed, download string }
	cases := []struct {
		name    string
		certain bool
		same    bool
		// prepare changes what lies there and returns the download's paths.
		prepare func(t *testing.T, s sight) []string
	}{
		{"nothing in the way", true, false, func(_ *testing.T, s sight) []string { return []string{s.download} }},
		{"a folder of the download that can't be read", false, false, func(t *testing.T, s sight) []string {
			extras := filepath.Dir(put(t, filepath.Join(s.download, "Extras", "Extra.mkv"), "an extra"))
			if err := os.Chmod(extras, 0); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(extras, 0o755) })
			return []string{s.download}
		}},
		{"a linked folder in the download", false, false, func(t *testing.T, s sight) []string {
			if err := os.Symlink(filepath.Dir(s.held), filepath.Join(s.download, "linked")); err != nil {
				t.Fatal(err)
			}
			return []string{s.download}
		}},
		{"the download's own folder a link", false, false, func(t *testing.T, s sight) []string {
			link := filepath.Join(t.TempDir(), "linked")
			if err := os.Symlink(filepath.Dir(s.held), link); err != nil {
				t.Fatal(err)
			}
			return []string{link}
		}},
		{"a link in the download that leads nowhere", false, false, func(t *testing.T, s sight) []string {
			if err := os.Symlink(filepath.Join(t.TempDir(), "gone"), filepath.Join(s.download, "Lost.mkv")); err != nil {
				t.Fatal(err)
			}
			return []string{s.download}
		}},
		{"a link in the download to it", false, true, func(t *testing.T, s sight) []string {
			if err := os.Symlink(s.held, filepath.Join(s.download, "Linked.mkv")); err != nil {
				t.Fatal(err)
			}
			return []string{s.download}
		}},
		{"the download gone", false, false, func(_ *testing.T, s sight) []string { return []string{s.download + "-gone"} }},
		{"the file handed over gone", false, false, func(t *testing.T, s sight) []string {
			if err := os.Remove(s.handed); err != nil {
				t.Fatal(err)
			}
			return []string{s.download}
		}},
		{"of one size, other at the end", true, false, func(t *testing.T, s sight) []string {
			put(t, s.held, big(3<<20-1, 'a'))
			put(t, s.handed, big(3<<20-1, 'b'))
			return []string{s.download}
		}},
		{"of one size, other in the middle alone", false, true, func(t *testing.T, s sight) []string {
			put(t, s.held, big(3<<19, 'a'))
			put(t, s.handed, big(3<<19, 'b'))
			return []string{s.download}
		}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if os.Geteuid() == 0 && strings.Contains(c.name, "can't be read") {
				t.Skip("root reads everything")
			}
			s := sight{held: put(t, filepath.Join(t.TempDir(), "Held.mkv"), "the file the library plays"),
				handed: put(t, filepath.Join(t.TempDir(), "Film.mkv"), "the film"), download: t.TempDir()}
			put(t, filepath.Join(s.download, "Film.mkv"), "the film")
			files := c.prepare(t, s)
			api := newHoldingsAPI()
			api.plays(heldBy, s.held)
			svc := &Service{kc: katalog.New("", api.server(t).URL, nil)}
			err := svc.playsAnotherFile(context.Background(), heldBy, s.handed, files)
			same := librarysFileSaid(err) == store.LibraryFileSaid(true)
			if (err == nil) != c.certain || same != c.same {
				t.Errorf("certain %v, the same file %v: %v", err == nil, same, err)
			}
		})
	}
}

// A request's movie, copied or in place, whose item is played from another
// file of its download: the download stays.
func TestAConflictWithATitleOfAnotherFileOfARequestsDownloadKeepsIt(t *testing.T) {
	for name, inPlace := range map[string]bool{"copied": false, "in place": true} {
		t.Run(name, func(t *testing.T) {
			r := newImportRig(t)
			cat, api := &identityCatalog{}, newHoldingsAPI()
			cat.mode, cat.holder = "conflict", heldBy
			r.svc.kc = katalog.New(cat.server(t).URL, api.server(t).URL, nil)
			if inPlace {
				r.svc.cfg.ArrivalsRoot = r.downloads
			}
			api.plays(heldBy, filepath.Join(r.downloads, "nzbget", "complete", "Film.2020", "Sample", "sample.mkv"))
			w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020/Film.2020.mkv": "the film", "Film.2020/Sample/sample.mkv": "a sample"}, "Film.2020")
			r.svc.importNext(context.Background())
			if got := r.wanted(t, w.ID); got.Status != "failed" || got.ItemID != "" || len(r.clients.editqueue) != 0 {
				t.Errorf("request %s %q, item %q, released %d times", got.Status, got.Detail, got.ItemID, len(r.clients.editqueue))
			}
		})
	}
}

// Files of one name in folders of their own: each one's copy has its place
// whichever try makes it, so the second try, which has only the second file
// left, does not write it over the first one's copy.
func TestFilesOfOneNameKeepTheirPlacesAtEveryTry(t *testing.T) {
	for name, first := range map[string]string{"the first taken in": "", "the first refused, the library plays its copy": "conflict"} {
		t.Run(name, func(t *testing.T) {
			r := newManagedRig(t, packRel)
			g, eps := grabPack(t, r, 2)
			handed, away := map[int32]string{}, true
			r.cat.holder = heldBy
			r.cat.onIngest = func(req katalog.IngestRequest) {
				handed[*req.EpisodeNumber] = req.Path
				switch {
				case *req.EpisodeNumber == 1:
					r.api.plays(heldBy, req.Path)
					r.cat.set(first)
				case away:
					r.cat.set("down")
				default:
					r.cat.set("")
				}
			}
			r.done(t, g, map[string]string{
				packRel + "/Show.Name.S01E01.1080p/video.mkv": "episode one", packRel + "/Show.Name.S01E01.1080p/video.en.srt": "words one",
				packRel + "/Show.Name.S01E02.1080p/Video.mp4": "episode two!", packRel + "/Show.Name.S01E02.1080p/Video.en.srt": "words two!",
			}, packRel)
			r.svc.importNext(context.Background())
			away = false
			r.due(t, "nzbget", g.ClientJobID)
			r.svc.importNext(context.Background())
			holds(t, handed[1], "episode one")
			holds(t, strings.TrimSuffix(handed[1], ".mkv")+".en.srt", "words one")
			holds(t, handed[2], "episode two!")
			holds(t, strings.TrimSuffix(handed[2], ".mp4")+".en.srt", "words two!")
			if st := target(t, r.svc, eps[1].ID); st.State != store.TargetHeld {
				t.Errorf("the second episode %s: %q", st.State, st.Detail)
			}
		})
	}
}

// Where another file lies in a copy's place — the video's, or one of its
// subtitles' — nothing is written over it: a refusal, and everything stays.
func TestNoCopyIsWrittenOverAnotherFile(t *testing.T) {
	for _, c := range []struct{ name, suffix string }{{"the video", ".mkv"}, {"the subtitles", ".en.srt"}} {
		t.Run("a target, "+c.name, func(t *testing.T) {
			r := newManagedRig(t, refusedRel)
			g := grabOne(t, r)
			there := put(t, filepath.Join(r.arrivals, "acquire", g.ID, "nzbget-"+g.ClientJobID, refusedRel+c.suffix), "another file")
			r.done(t, g, map[string]string{refusedFile: "the episode", refusedRel + "/" + refusedRel + ".en.srt": "subs"}, refusedRel)
			r.svc.importNext(context.Background())
			holds(t, there, "another file")
			if left := treeOf(t, r.arrivals); len(left) != 1 || r.released() != 0 || len(r.cat.bodies()) != 0 {
				t.Errorf("arrivals %v, released %d times, handed over %d times", left, r.released(), len(r.cat.bodies()))
			}
			st := target(t, r.svc, g.TargetIDs[0])
			if cause := store.ClassifyTarget(st.Detail); st.State != store.TargetFailed || cause == nil ||
				cause.Code != store.CauseFileNameTaken || cause.File != refusedRel+c.suffix {
				t.Errorf("target %s %q: %+v", st.State, st.Detail, cause)
			}
		})
	}
	t.Run("a request", func(t *testing.T) {
		r := newImportRig(t)
		w := r.finished(t, "nzbget", "42", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
		there := put(t, filepath.Join(r.arrivals, "acquire", w.ID, "nzbget-42", "Film.2020.mkv"), "another film")
		r.svc.importNext(context.Background())
		holds(t, there, "another film")
		im := r.importOf(t, "nzbget", "42")
		if got := r.wanted(t, w.ID); got.Status != "failed" || im.State != store.ImportFailed || len(r.clients.editqueue) != 0 {
			t.Errorf("request %s %q, import %s %q", got.Status, got.Detail, im.State, im.Detail)
		}
	})
}

// A copy that is there already, whole, is handed over as it is.
func TestACopyThatIsThereIsNotRefused(t *testing.T) {
	r := newManagedRig(t, refusedRel)
	g := grabOne(t, r)
	put(t, filepath.Join(r.arrivals, "acquire", g.ID, "nzbget-"+g.ClientJobID, refusedRel+".en.srt"), "subs")
	r.done(t, g, map[string]string{refusedFile: "the episode", refusedRel + "/" + refusedRel + ".en.srt": "subs"}, refusedRel)
	r.svc.importNext(context.Background())
	if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetHeld || len(treeOf(t, r.arrivals)) != 2 || r.released() != 1 {
		t.Errorf("target %s %q, arrivals %v, released %d times", st.State, st.Detail, treeOf(t, r.arrivals), r.released())
	}
}

// A file of two episodes the library holds the first of, with a file of its
// own: its copy goes and the second episode is let go, which the download
// alone has. The client keeps it, however many tries the rest takes, and with
// another process making the later ones.
func TestTheOnlyCopyOfALetGoEpisodeStaysAtEveryTry(t *testing.T) {
	for name, waits := range map[string]bool{"in one try": false, "in two": true} {
		t.Run(name, func(t *testing.T) {
			r := newManagedRig(t, packRel)
			g, eps := grabPack(t, r, 3)
			away := waits
			r.cat.holder = heldBy
			r.api.playsAnotherFile(t, heldBy)
			r.cat.onIngest = func(req katalog.IngestRequest) {
				switch {
				case *req.EpisodeNumber == 1:
					r.cat.set("conflict")
				case away:
					r.cat.set("down")
				default:
					r.cat.set("")
				}
			}
			both := packRel + "/Show.Name.S01E01E02.1080p.mkv"
			r.done(t, g, map[string]string{both: "one and two", packRel + "/Show.Name.S01E03.1080p.mkv": "three"}, packRel)
			r.svc.importNext(context.Background())
			if waits {
				away = false
				r.due(t, "nzbget", g.ClientJobID)
				r.svc.importNext(context.Background())
			}
			got, _ := r.svc.st.GetTargetGrab(context.Background(), g.ID)
			if r.released() != 0 || got.State != store.GrabFailed {
				t.Errorf("released %d times, grab %s %q", r.released(), got.State, got.Detail)
			}
			if st := target(t, r.svc, eps[1].ID); st.State != store.TargetWanted {
				t.Errorf("the let-go episode %s", st.State)
			}
			files, err := r.svc.st.GrabFiles(context.Background(), g.ID)
			if err != nil {
				t.Fatal(err)
			}
			recorded := false
			for _, f := range files {
				recorded = recorded || (f.TargetID == eps[1].ID && f.State == "failed" && strings.HasSuffix(f.Path, both))
			}
			if !recorded {
				t.Errorf("the let-go episode's file is not recorded: %+v", files)
			}
		})
	}
}

// An episode the pack seemed to lack, and a file that names none: the file may
// be it. A second try knows it too.
func TestAFileThatNamesNoEpisodeKeepsThePackAtEveryTry(t *testing.T) {
	r := newManagedRig(t, packRel)
	g, _ := grabPack(t, r, 2)
	r.cat.set("down")
	r.done(t, g, map[string]string{packRel + "/Show.Name.S01E01.1080p.mkv": "one", packRel + "/Something.mkv": "perhaps two"}, packRel)
	r.svc.importNext(context.Background())
	appSQL(t, `UPDATE target_grabs SET target_ids = target_ids[1:1] WHERE id = $1`, g.ID)
	appSQL(t, `INSERT INTO grab_targets (adapter, client_job_id, grab_id, target_id, state, detail)
		VALUES ('nzbget', $1, $2, 'let-go', 'missing', 'the pack held no file for it')`, g.ClientJobID, g.ID)
	r.cat.set("")
	r.due(t, "nzbget", g.ClientJobID)
	r.svc.importNext(context.Background())
	if got, _ := r.svc.st.GetTargetGrab(context.Background(), g.ID); r.released() != 0 || got.State != store.GrabFailed {
		t.Errorf("released %d times, grab %s %q", r.released(), got.State, got.Detail)
	}
}

// refusedGrab is a grab the catalog refused the file of, its import stopped.
func refusedGrab(t *testing.T) (*managedRig, store.TargetGrab) {
	t.Helper()
	r := newManagedRig(t, refusedRel)
	r.cat.mode, r.cat.holder = "conflict", heldBy
	g := grabOne(t, r)
	r.done(t, g, map[string]string{refusedFile: "the episode"}, refusedRel)
	r.svc.importNext(context.Background())
	if got, _ := r.svc.st.GetTargetGrab(context.Background(), g.ID); got.State != store.GrabFailed {
		t.Fatalf("grab %s", got.State)
	}
	return r, g
}

// Started again by an admin, a grab that ended by a refusal goes on: the
// catalog is asked again, and its answer counts.
func TestAGrabThatEndedByARefusalIsStartedAgain(t *testing.T) {
	for name, recovered := range map[string]bool{"at once": false, "its target wanted again meanwhile": true} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			r, g := refusedGrab(t)
			if recovered {
				appSQL(t, `UPDATE acquisition_targets SET retry_at = now() - interval '1 second' WHERE retry_at IS NOT NULL`)
				if n, err := r.svc.st.RecoverFailedTargets(ctx); n != 1 || err != nil {
					t.Fatalf("wanted again: %d %v", n, err)
				}
			}
			r.api.playsAnotherFile(t, heldBy)
			if err := r.svc.RestartImport(ctx, "nzbget", g.ClientJobID, "admin"); err != nil {
				t.Fatal(err)
			}
			got, _ := r.svc.st.GetTargetGrab(ctx, g.ID)
			if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetDownloaded || st.RetryAt != nil || got.State != store.GrabDownloaded {
				t.Errorf("started again: target %s %q, wanted again at %v, grab %s", st.State, st.Detail, st.RetryAt, got.State)
			}
			r.svc.importNext(ctx)
			got, _ = r.svc.st.GetTargetGrab(ctx, g.ID)
			if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetHeld || st.HeldItemID != heldBy || got.State != store.GrabImported ||
				len(r.cat.bodies()) != 2 || r.released() != 1 || len(treeOf(t, r.arrivals)) != 0 {
				t.Errorf("target %s %q, grab %s, handed over %d times, released %d times, arrivals %v",
					st.State, st.Detail, got.State, len(r.cat.bodies()), r.released(), treeOf(t, r.arrivals))
			}
		})
	}
}

// A target another grab took meanwhile, or a choice holds, is left alone; so
// is a grab that replaces a held title's file, whose copy is gone.
func TestWhatIsNotStartedAgain(t *testing.T) {
	for _, c := range []struct{ name, sql, grab string }{
		{"a target of another grab", `UPDATE acquisition_targets SET grab_id = 'tg_other' WHERE grab_id = $1`, store.GrabDownloaded},
		{"a reserved target", `UPDATE acquisition_targets SET reserved_by = 'tg_other' WHERE grab_id = $1`, store.GrabDownloaded},
		{"a replacement", `UPDATE target_grabs SET replaces_item_id = 'it-old' WHERE id = $1`, store.GrabFailed},
	} {
		t.Run(c.name, func(t *testing.T) {
			ctx := context.Background()
			r, g := refusedGrab(t)
			appSQL(t, c.sql, g.ID)
			if err := r.svc.RestartImport(ctx, "nzbget", g.ClientJobID, "admin"); err != nil {
				t.Fatal(err)
			}
			got, _ := r.svc.st.GetTargetGrab(ctx, g.ID)
			if st := target(t, r.svc, g.TargetIDs[0]); st.State != store.TargetFailed || got.State != c.grab {
				t.Errorf("target %s %q, grab %s", st.State, st.Detail, got.State)
			}
		})
	}
}

// A request that follows no title says where it stands in one line: what
// another system said in it is an admin's to read.
func TestARequestsLineWithoutAnotherSystemsText(t *testing.T) {
	for _, c := range []struct{ detail, reads string }{
		{`ingest failed: ingest 409: {"error":"is in the library already: item it-1","itemId":"it-1"}`, "file refused"},
		{"ingest failed: no answer from the catalog", "ingest failed"},
		{"ingested; pipeline running; not taken over: the title keeps its name", "ingested; pipeline running"},
		{"search failed: the source said it-1", "search failed"},
		{"another file lies in the arrivals where Film.mkv goes", "file name taken"},
		{"downloading", "downloading"},
	} {
		v := RequestView{Wanted: store.Wanted{ID: "w1", Detail: c.detail}}
		if got := v.SeenBy(Requester{Sub: "u"}).Detail; got != c.reads {
			t.Errorf("a person reads %q, want %q", got, c.reads)
		}
		if got := v.SeenBy(Requester{Sub: "a", Admin: true}).Detail; got != c.detail {
			t.Errorf("an admin reads %q", got)
		}
	}
}
