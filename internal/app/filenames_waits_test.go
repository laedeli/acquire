package app

// Files named by storage and path, where something does not answer or says
// nothing: the question whether the catalog takes names, a storage an item's
// file is on, an item played from its package alone (L.C41).

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// A version's folder as the library lays it out, with invented ids.
const heldVersion = "movies/3f/3f0c9a52-7d41-4c8e-9b1a-2e6f0d5c8a17/versions/91ab47d2-0c3e-4f65-8a9b-d1e2f3a4b5c6"

// A catalog that restarts leaves the question of names unanswered. Nothing was
// given to it, so no try is counted, however it went unanswered, by a catalog
// that takes names or one from before them; the file is handed over once it is
// back.
func TestAQuestionNotAnsweredCountsNoTry_L_C41(t *testing.T) {
	const cut = -1 // the connection closed without an answer
	for _, status := range []int{408, 429, 500, 502, 503, 504, cut} {
		for _, takes := range []bool{true, false} {
			t.Run(fmt.Sprintf("%d, takes names %v", status, takes), func(t *testing.T) {
				rig := newImportRig(t)
				first := layout(t, rig)
				cat := newMounted(map[string]string{"media": first})
				cat.names = takes
				if !takes {
					cat.at = cat.disks
				}
				var away atomic.Bool
				var asked atomic.Int32
				away.Store(true)
				srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					body, _ := io.ReadAll(r.Body)
					if away.Load() && string(body) == `{"query":"{ __typename }"}` {
						asked.Add(1)
						if status == cut {
							panic(http.ErrAbortHandler)
						}
						http.Error(w, "restarting", status)
						return
					}
					r.Body = io.NopCloser(bytes.NewReader(body))
					cat.serve(w, r)
				}))
				t.Cleanup(srv.Close)
				rig.svc.kc = katalog.New(srv.URL, srv.URL, nil)

				filmDone(t, rig, "42")
				for range 2 {
					turn(t, rig)
					if im := rig.importOf(t, "nzbget", "42"); im.State != store.ImportPending || im.Attempts != 0 {
						t.Fatalf("import %s, %d tries: %q", im.State, im.Attempts, im.Detail)
					}
					rig.due(t, "nzbget", "42")
				}
				if len(cat.handed()) != 0 || asked.Load() < 2 {
					t.Fatalf("handed %v, asked %d times", cat.handed(), asked.Load())
				}
				away.Store(false)
				turn(t, rig)
				if im := rig.importOf(t, "nzbget", "42"); im.State != store.ImportDone || len(cat.handed()) != 1 {
					t.Errorf("import %s %q, handed %v", im.State, im.Detail, cat.handed())
				}
			})
		}
	}
}

// heldStorages are a first and a further storage, a download, and a service
// whose catalog says item-1 is played from played, a playback's answer.
func heldStorages(t *testing.T, played map[string]any) (s *Service, fast, handed string, download []string) {
	t.Helper()
	root := t.TempDir()
	first := filepath.Join(root, "media")
	fast = furtherStorage(t)
	handed = filepath.Join(fast, storageArrivals, "Film.mkv")
	downloads := filepath.Join(root, "downloads")
	heldFile(t, handed, "the film")
	heldFile(t, filepath.Join(downloads, "Film.mkv"), "the film")
	if err := os.MkdirAll(filepath.Join(first, storageArrivals), 0o755); err != nil {
		t.Fatal(err)
	}
	played["itemId"] = "item-1"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(played)
	}))
	t.Cleanup(srv.Close)
	s = &Service{cfg: config.Config{ArrivalsRoot: filepath.Join(first, storageArrivals), StorageRoots: []string{fast}},
		kc: katalog.New(srv.URL, srv.URL, nil), storages: newStorageWork()}
	return s, fast, handed, []string{downloads}
}

func heldFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// An item whose original is retired is played from its package: the folder the
// catalog names is opened at acquire's own place, and so is the record in it,
// which the rule checks as it checks an original.
func TestAnItemWithoutAnOriginalIsOpenedHere_L_C41(t *testing.T) {
	for _, way := range []string{"its package is there", "its record leads out of the volumes"} {
		t.Run(way, func(t *testing.T) {
			s, fast, handed, download := heldStorages(t, map[string]any{
				"package": map[string]string{"dir": "fast:/" + heldVersion, "record": "package.json"}})
			version := filepath.Join(fast, heldVersion)
			heldFile(t, filepath.Join(version, "hls", "v0", "seg_0.m4s"), "a segment")
			record := filepath.Join(version, "package.json")
			if way == "its package is there" {
				heldFile(t, record, "{}")
			} else {
				outside := filepath.Join(t.TempDir(), "package.json")
				heldFile(t, outside, "{}")
				if err := os.Symlink(outside, record); err != nil {
					t.Fatal(err)
				}
			}
			err := s.playsAnotherFile(context.Background(), "item-1", handed, download)
			switch {
			case way == "its package is there" && err != nil:
				t.Errorf("another file: %v", err)
			case way != "its package is there" && (err == nil || !strings.Contains(err.Error(), "outside")):
				t.Errorf("want its record outside: %v", err)
			}
		})
	}
}

// A file named on a further storage is read with a time limit, the storage's
// mark first: one that stops answering holds nothing up.
func TestANamedFileOnAFurtherStorageHasATimeLimit_L_C41(t *testing.T) {
	s, fast, handed, download := heldStorages(t, map[string]any{
		"original": map[string]string{"path": "fast:/" + heldVersion + "/original.mkv"}})
	heldFile(t, filepath.Join(fast, heldVersion, "original.mkv"), "another film altogether")
	s.storages.times.compare = 200 * time.Millisecond
	var reads atomic.Int32
	hung := make(chan struct{})
	t.Cleanup(func() { close(hung) })
	s.storages.readMark = func(string) error {
		if reads.Add(1) > 1 { // it answered once, then no more
			<-hung
		}
		return nil
	}
	done := make(chan error, 1)
	go func() { done <- s.playsAnotherFile(context.Background(), "item-1", handed, download) }()
	select {
	case err := <-done:
		if !errors.Is(err, errNoAnswer) {
			t.Errorf("want the storage not answering: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the look never came back")
	}
}

// The catalog took the replacement's file and moved it on, its answer lost:
// what it did is asked with names, so that the file it names is found here.
func TestWhatTheCatalogTookBeforeIsAskedByName_L_C41(t *testing.T) {
	r, cat, _, fast := namedReplace(t)
	cat.lost = true
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.finished(t, g)
	r.svc.storages.wg.Wait()
	at := filepath.Join(fast, heldVersion, "original.mkv")
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	cat.set(func(m *mounted) {
		for key, done := range m.done {
			if err := os.Rename(done.Path, at); err != nil {
				t.Fatal(err)
			}
			done.Path, done.Message = at, "done"
			m.done[key] = done
		}
	})
	r.due(t, g)
	turn(t, r.importRig)

	now := r.grab(t, g.ID)
	files, err := r.svc.st.GrabFiles(context.Background(), g.ID)
	if now.State != store.GrabImported || err != nil || len(files) != 1 || files[0].Path != at || r.released() != 1 {
		t.Errorf("the grab: %s %q; its file %+v %v; released %d", now.State, now.Detail, files, err, r.released())
	}
}
