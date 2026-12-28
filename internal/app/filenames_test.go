package app

// Files named by storage and path: a catalog that sees the storages at other
// places than acquire does (L.C41), one from before names, and one that is
// updated or rolled back while an import is under way.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

const namesHead = "Zaentrum-File-Names"

// mounted is a catalog that sees the storages' disks at places of its own, and
// takes and names files by their names as katalog-manager and katalog-api do.
// Without names it is one from before them: no header, no folderName, and a
// file only by its full path.
type mounted struct {
	mu sync.Mutex
	// disks are the storages' folders, as the test and acquire have them; at is
	// where the catalog sees each.
	disks, at map[string]string
	names     bool
	// rolledBack takes the names away once it was asked whether it takes them.
	rolledBack bool
	// probe, when set, is the status the question of names is answered with,
	// down that of a hand-over.
	probe, down int
	// storage is the one takePlace names.
	storage string
	// refuse, when set, turns a hand-over or a replace down, once: by the
	// file's volume, with the sentence.
	refuse map[string]string
	// given are the files it was handed, as they were said.
	given []string
	// plays is what an item is played from: a path on a disk of the test's, or
	// a name as it is.
	plays map[string]string
	// files is each title's file, on a disk; done what a replace asked with a
	// key answers; answers the path a replace's answer says, when set.
	files   map[string]string
	done    map[string]katalog.ReplaceResult
	answers string
	lost    bool
}

func newMounted(disks map[string]string) *mounted {
	at := map[string]string{}
	for volume := range disks {
		at[volume] = "/var/lib/katalog-volumes/" + volume
	}
	at["media"] = "/var/lib/katalog"
	return &mounted{disks: disks, at: at, names: true, storage: "media", refuse: map[string]string{}, plays: map[string]string{},
		files: map[string]string{}, done: map[string]katalog.ReplaceResult{}}
}

func (m *mounted) set(change func(m *mounted)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	change(m)
}

func (m *mounted) handed() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.given...)
}

// onDisk is where a file the catalog is given lies, and on which volume; ok is
// false for one it does not take.
func (m *mounted) onDisk(file string) (path, volume string, ok bool) {
	if strings.HasPrefix(file, "/") {
		for v, at := range m.at {
			if rest, found := strings.CutPrefix(file, at+"/"); found {
				return filepath.Join(m.disks[v], rest), v, true
			}
		}
		return "", "", false
	}
	v, rest, found := strings.Cut(file, ":/")
	if !found || !m.names || m.disks[v] == "" {
		return "", "", false
	}
	return filepath.Join(m.disks[v], rest), v, true
}

// say is a file of a disk of the test's as the catalog names it to who asked.
func (m *mounted) say(path string, named bool) string {
	for v, disk := range m.disks {
		if rest, found := strings.CutPrefix(path, disk+"/"); found {
			if named {
				return v + ":/" + rest
			}
			return m.at[v] + "/" + rest
		}
	}
	return path
}

func (m *mounted) server(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(m.serve))
	t.Cleanup(srv.Close)
	return srv.URL
}

func (m *mounted) serve(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	raw, _ := io.ReadAll(r.Body)
	var body struct {
		Path      string         `json:"path"`
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	_ = json.Unmarshal(raw, &body)
	named := m.names && r.Header.Get(namesHead) == "1"
	if named {
		w.Header().Set(namesHead, "1")
	}
	refused := func(message string) {
		_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"message": message,
			"extensions": map[string]any{"code": "SOURCE_REFUSED"}}}})
	}
	data := func(field string, v any) {
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{field: v}})
	}
	item, playback := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/api/v1/items/"), "/playback")
	switch {
	case body.Query == "{ __typename }":
		if m.probe != 0 {
			http.Error(w, "no", m.probe)
			return
		}
		data("__typename", "Query")
		if m.rolledBack {
			m.names, m.rolledBack = false, false
		}
	case strings.Contains(body.Query, "takePlace("):
		if strings.Contains(body.Query, "folderName") && !m.names {
			refused(`Cannot query field "folderName" on type "StoragePlace".`)
			return
		}
		sub := storageArrivals
		if strings.Contains(body.Query, "use: REPLACE") {
			sub = storageReplace
		}
		at := m.at[m.storage]
		if at == "" {
			at = "/var/lib/katalog-volumes/" + m.storage
		}
		place := map[string]any{"id": "p1", "storage": m.storage, "folder": at + "/" + sub, "waits": nil}
		if strings.Contains(body.Query, "folderName") {
			place["folderName"] = m.storage + ":/" + sub
		}
		data("takePlace", place)
	case r.URL.Path == "/api/ingest":
		if m.down != 0 {
			http.Error(w, "down", m.down)
			return
		}
		m.given = append(m.given, body.Path)
		path, volume, ok := m.onDisk(body.Path)
		if _, err := os.Stat(path); !ok || err != nil {
			http.Error(w, `{"error":"path must be under the arrivals' root"}`, http.StatusBadRequest)
			return
		}
		if sentence := m.refuse[volume]; sentence != "" {
			delete(m.refuse, volume)
			w.WriteHeader(http.StatusConflict)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": sentence, "code": "STORAGE_OTHER"})
			return
		}
		_ = json.NewEncoder(w).Encode(katalog.IngestResult{ItemID: "item-1", Created: true})
	case strings.Contains(body.Query, "replaceSource"):
		key, _ := body.Variables["key"].(string)
		if strings.Contains(body.Query, "replaceSourceDone") {
			if done, ok := m.done[key]; ok {
				data("replaceSourceDone", m.answer(done, named))
				return
			}
			data("replaceSourceDone", nil)
			return
		}
		file, _ := body.Variables["path"].(string)
		m.given = append(m.given, file)
		path, volume, ok := m.onDisk(file)
		if !ok {
			refused(file + " is no absolute path")
			return
		}
		if sentence := m.refuse[volume]; sentence != "" {
			delete(m.refuse, volume)
			_ = json.NewEncoder(w).Encode(map[string]any{"errors": []any{map[string]any{"message": sentence,
				"extensions": map[string]any{"code": "STORAGE_OTHER"}}}})
			return
		}
		if done, ok := m.done[key]; ok {
			data("replaceSource", m.answer(done, named))
			return
		}
		item, _ := body.Variables["item"].(string)
		arrival := filepath.Join(m.disks[volume], storageArrivals, filepath.Base(path))
		if err := os.Rename(path, arrival); err != nil {
			refused("there is no file at " + file)
			return
		}
		res := katalog.ReplaceResult{ItemID: item, OldPath: m.files[item], Path: arrival, Replaced: true, OldFileSuperseded: true}
		m.files[item], m.done[key] = arrival, res
		if m.lost {
			m.lost = false
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
		data("replaceSource", m.answer(res, named))
	case playback && m.plays[item] != "":
		file := m.plays[item]
		volume, rest, isName := strings.Cut(file, ":/")
		switch {
		case strings.HasPrefix(file, "/"):
			file = m.say(file, named)
		case !named && isName && m.at[volume] != "":
			file = m.at[volume] + "/" + rest // without the header, the catalog's own path
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"itemId": item, "original": map[string]any{"path": file}, "package": nil})
	default:
		http.NotFound(w, r)
	}
}

// answer is a replace's answer, its files and its words as the catalog says
// them to who asked. A replace asked again is answered as repeated.
func (m *mounted) answer(res katalog.ReplaceResult, named bool) katalog.ReplaceResult {
	old, path := m.say(res.OldPath, named), m.say(res.Path, named)
	if m.answers != "" {
		path = m.answers
	}
	res.OldPath, res.Path, res.FileState = old, path, "present"
	res.Repeated = !m.lost && res.Message != ""
	res.Message = "the title's file is " + path + " now, in place of " + old
	return res
}

// videos are the video files under root.
func videos(t *testing.T, root string) []string {
	t.Helper()
	return slices.DeleteFunc(treeOf(t, root), func(p string) bool { return filepath.Ext(p) != ".mkv" })
}

// namedRig is an import rig whose first storage holds the arrivals, with a
// further storage, and a catalog that sees both elsewhere.
func namedRig(t *testing.T) (rig *importRig, cat *mounted, first, fast string) {
	t.Helper()
	rig = newImportRig(t)
	first = layout(t, rig)
	fast = furtherStorage(t)
	rig.svc.cfg.StorageRoots = []string{fast}
	cat = newMounted(map[string]string{"media": first, "fast": fast})
	url := cat.server(t)
	rig.svc.kc = katalog.New(url, url, nil)
	return rig, cat, first, fast
}

func turn(t *testing.T, rig *importRig) {
	t.Helper()
	if !rig.svc.importNext(context.Background()) {
		t.Fatal("no import was due")
	}
	rig.svc.storages.wg.Wait()
}

func filmDone(t *testing.T, rig *importRig, job string) store.Wanted {
	t.Helper()
	name := "acquire/Film." + job
	return rig.finished(t, "nzbget", job, map[string]string{name + "/Film.2020.mkv": "the film " + job}, name)
}

// L.C41: the storage is mounted at another place than the catalog's. acquire
// asks for the folder by its name, copies to its own place and hands the file
// over by its name; a title kept on another storage, named in the refusal,
// goes there the same way. What is kept with the import are acquire's paths.
func TestAFileGoesByItsName_L_C41(t *testing.T) {
	for _, set := range []bool{false, true} {
		t.Run(map[bool]string{false: "the table of the settings", true: "MEDIA_VOLUMES"}[set], func(t *testing.T) {
			rig, cat, first, fast := namedRig(t)
			if set {
				rig.svc.cfg.MediaVolumes, rig.svc.cfg.MediaVolumesSet = "media="+first+",fast="+fast, true
			}
			cat.set(func(m *mounted) { m.storage = "fast" })
			w := filmDone(t, rig, "42")
			turn(t, rig)

			rel := ".work/incoming/acquire/" + w.ID + "/nzbget-42/Film.2020.mkv"
			if got := cat.handed(); !slices.Equal(got, []string{"fast:/" + rel}) {
				t.Fatalf("handed over: %v", got)
			}
			im := rig.importOf(t, "nzbget", "42")
			if got := rig.wanted(t, w.ID); got.Status != "packaging" || im.State != store.ImportDone {
				t.Fatalf("%s %q; import %s %q", got.Status, got.Detail, im.State, im.Detail)
			}
			if im.Arrival != filepath.Join(fast, rel) {
				t.Errorf("arrival %s", im.Arrival)
			}
			for _, p := range im.Places {
				if p.Folder != filepath.Join(fast, storageArrivals) {
					t.Errorf("the place kept: %+v", p)
				}
			}

			// Its title is kept on the first storage: the refusal names the
			// folder, and the file goes there.
			other := filmDone(t, rig, "43")
			cat.set(func(m *mounted) {
				m.refuse["fast"] = "This title is kept on the storage “media”. Put the file into its folder “media:/.work/incoming”."
			})
			turn(t, rig)
			rig.due(t, "nzbget", "43")
			turn(t, rig)
			rel = ".work/incoming/acquire/" + other.ID + "/nzbget-43/Film.2020.mkv"
			if got := cat.handed(); !slices.Equal(got[1:], []string{"fast:/" + rel, "media:/" + rel}) {
				t.Fatalf("handed over: %v", got)
			}
			if im := rig.importOf(t, "nzbget", "43"); im.State != store.ImportDone || im.Arrival != filepath.Join(first, rel) {
				t.Errorf("import %s %q, arrival %s", im.State, im.Detail, im.Arrival)
			}
			if got := videos(t, fast); len(got) != 1 {
				t.Errorf("on the further storage: %v", got)
			}
		})
	}
}

// An episode goes by its name as a movie does.
func TestAnEpisodeGoesByItsName_L_C41(t *testing.T) {
	name := "Show.Name.S01E02.1080p.WEB-DL.x265-G"
	r := newTargetRig(t, name)
	ctx := context.Background()
	first := filepath.Join(t.TempDir(), "media")
	fast := furtherStorage(t)
	if err := os.MkdirAll(filepath.Join(first, storageArrivals), 0o755); err != nil {
		t.Fatal(err)
	}
	r.svc.cfg.ArrivalsRoot, r.svc.cfg.StorageRoots = filepath.Join(first, storageArrivals), []string{fast}
	cat := newMounted(map[string]string{"media": first, "fast": fast})
	cat.storage = "fast"
	r.svc.kc = katalog.New(cat.server(t), r.api.server(t).URL, nil)

	_, eps := track(t, r.svc, 4711, "Show Name", 3, true)
	g, err := r.svc.GrabTarget(ctx, eps[1].ID, "missing")
	if err != nil {
		t.Fatal(err)
	}
	r.finish(t, g, map[string]string{name + "/" + name + ".mkv": "the episode"}, name)
	if !r.svc.importNext(ctx) {
		t.Fatal("no import was due")
	}
	r.svc.storages.wg.Wait()

	want := "fast:/.work/incoming/acquire/" + g.ID + "/nzbget-101/" + name + ".mkv"
	if got := cat.handed(); !slices.Equal(got, []string{want}) {
		t.Fatalf("handed over: %v", got)
	}
	if st := target(t, r.svc, eps[1].ID); st.State != store.TargetHeld {
		t.Errorf("the episode: %+v", st)
	}
}

// A storage acquire has no volume for: the file waits, nothing copied or handed
// over.
func TestAVolumeAcquireHasNot_L_C41(t *testing.T) {
	rig, cat, first, _ := namedRig(t)
	cat.set(func(m *mounted) { m.storage = "slow" })
	w := filmDone(t, rig, "42")
	turn(t, rig)

	got, im := rig.wanted(t, w.ID), rig.importOf(t, "nzbget", "42")
	if got.Detail != "downloaded; waiting: storage-away" || im.State != store.ImportPending || im.Attempts != 0 {
		t.Fatalf("%q; import %s %d %q", got.Detail, im.State, im.Attempts, im.Detail)
	}
	if !strings.Contains(im.Detail, "its folder slow:/.work/incoming is on no storage of ACQUIRE_STORAGE_ROOTS") {
		t.Errorf("why: %q", im.Detail)
	}
	if files := videos(t, first); len(cat.handed()) != 0 || len(files) != 0 {
		t.Errorf("handed over %v, on the first storage %v", cat.handed(), files)
	}
}

// What the library plays an item from is opened at acquire's own place. Only a
// file that is seen to be another one says so: whatever a name can't be turned
// into keeps the copy.
func TestAHeldTitlesFileIsOpenedHere_L_C41(t *testing.T) {
	root := t.TempDir()
	first, fast := filepath.Join(root, "media"), furtherStorage(t)
	handed := filepath.Join(fast, storageArrivals, "Film.mkv")
	write := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	download := filepath.Join(root, "downloads")
	write(handed, "the film")
	write(filepath.Join(download, "Film.mkv"), "the film")
	// The same path on both storages: one holds what was downloaded, one
	// another file.
	held := heldVersion + "/original.mkv"
	write(filepath.Join(first, held), "the film")
	write(filepath.Join(fast, held), "another film altogether")
	outside := filepath.Join(root, "outside.mkv")
	write(outside, "a file the volumes do not hold")
	// Links beside it: one that leads out of the volumes, and one of the first
	// storage that leads into the further one. The place of the named volume
	// alone is read, so both lead outside.
	link := heldVersion + "/link.mkv"
	for from, to := range map[string]string{
		filepath.Join(fast, link):  outside,
		filepath.Join(first, link): filepath.Join(fast, held),
	} {
		if err := os.Symlink(to, from); err != nil {
			t.Fatal(err)
		}
	}

	cat := newMounted(map[string]string{"media": first, "fast": fast})
	url := cat.server(t)
	s := &Service{cfg: config.Config{ArrivalsRoot: filepath.Join(first, storageArrivals), StorageRoots: []string{fast}},
		kc: katalog.New(url, url, nil), storages: newStorageWork()}
	cases := []struct {
		name, plays string
		same        error // what the doubt is; nil with another file
		doubt       string
	}{
		{"another file of the further storage", "fast:/" + held, nil, ""},
		{"the same path of the first storage holds the download", "media:/" + held, errSameContents, "they hold the same"},
		{"the file handed over", "fast:/.work/incoming/Film.mkv", errSameFile, "this very file"},
		{"a volume acquire has not", "slow:/" + held, nil, "can't be looked at here"},
		{"no name", held, nil, "no absolute one"},
		{"a link that leads out of the volumes", "fast:/" + link, nil, "outside"},
		{"a link that leads into another volume", "media:/" + link, nil, "outside"},
		{"not there", "fast:/" + heldVersion + "/original.mp4", nil, "not-there"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			cat.set(func(m *mounted) { m.plays["item-1"] = c.plays })
			err := s.playsAnotherFile(context.Background(), "item-1", handed, []string{download})
			switch {
			case c.doubt == "" && err != nil:
				t.Errorf("another file: %v", err)
			case c.doubt != "" && (err == nil || !strings.Contains(err.Error(), c.doubt)):
				t.Errorf("want a doubt of %q: %v", c.doubt, err)
			case c.same != nil && !errors.Is(err, c.same):
				t.Errorf("want %v: %v", c.same, err)
			}
		})
	}
	t.Run("the storage is away", func(t *testing.T) {
		if err := os.Remove(filepath.Join(fast, storageMark)); err != nil {
			t.Fatal(err)
		}
		cat.set(func(m *mounted) { m.plays["item-1"] = "fast:/" + held })
		if err := s.playsAnotherFile(context.Background(), "item-1", handed, []string{download}); err == nil ||
			!strings.Contains(err.Error(), "away") {
			t.Errorf("want the storage away: %v", err)
		}
	})
}

// namedReplace is a replace rig whose title lies on a further storage, with a
// catalog that sees both storages elsewhere.
func namedReplace(t *testing.T) (r *replaceRig, cat *mounted, first, fast string) {
	t.Helper()
	r = newReplaceRig(t)
	first = layout(t, r.importRig)
	fast = furtherStorage(t)
	replace := filepath.Join(first, storageReplace)
	if err := os.MkdirAll(replace, 0o755); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(fast, storageArrivals, filepath.Base(r.old))
	if err := os.Rename(r.old, old); err != nil {
		t.Fatal(err)
	}
	cat = newMounted(map[string]string{"media": first, "fast": fast})
	cat.storage, cat.files["item-film"] = "fast", old
	url := cat.server(t)
	r.svc.kc = katalog.New(url, r.api.server(t).URL, nil)
	r.svc.cfg.ManagerURL, r.svc.cfg.ReplaceRoot, r.svc.cfg.StorageRoots = url, replace, []string{fast}
	r.replace, r.old = replace, old
	return r, cat, first, fast
}

// A replacement goes by names both ways, its answer lost or not, and the
// refusal that names the folder of the title's storage moves it there.
func TestAReplacementByName_L_C41(t *testing.T) {
	file := replaceRelease + ".mkv"
	for _, way := range []string{"as asked", "its answer lost", "kept on another storage than said"} {
		t.Run(way, func(t *testing.T) {
			r, cat, _, fast := namedReplace(t)
			switch way {
			case "its answer lost":
				cat.lost = true
			case "kept on another storage than said":
				cat.storage = "media"
				cat.refuse["media"] = "This title is kept on the storage “fast”. Put the file into its folder “fast:/.work/replace”."
			}
			g, err := r.pick(t)
			if err != nil {
				t.Fatal(err)
			}
			r.finished(t, g)
			r.svc.storages.wg.Wait()
			if way != "as asked" {
				r.due(t, g)
				turn(t, r.importRig)
			}

			waits := "/.work/replace/acquire/" + g.ID + "/" + file
			want := []string{"fast:" + waits}
			switch way {
			case "its answer lost":
				want = append(want, "fast:/.work/incoming/"+file)
			case "kept on another storage than said":
				want = []string{"media:" + waits, "fast:" + waits}
			}
			if got := cat.handed(); !slices.Equal(got, want) {
				t.Fatalf("handed over: %v, want %v", got, want)
			}
			now := r.grab(t, g.ID)
			if now.State != store.GrabImported || !strings.Contains(now.Detail, file) || strings.Contains(now.Detail, ":/") ||
				strings.Contains(now.Detail, fast) {
				t.Errorf("the grab: %s %q", now.State, now.Detail)
			}
			files, err := r.svc.st.GrabFiles(context.Background(), g.ID)
			if err != nil || len(files) != 1 || files[0].Path != filepath.Join(fast, storageArrivals, file) ||
				strings.Contains(files[0].Detail, ":/") {
				t.Errorf("the grab's file: %+v %v", files, err)
			}
			if r.released() != 1 {
				t.Errorf("released %d times", r.released())
			}
		})
	}
}

// The catalog names the title's file on a volume acquire has not: the replace
// is done, nothing says the file is gone, and nothing is released or removed.
func TestAReplacementNamedOnAVolumeAcquireHasNot_L_C41(t *testing.T) {
	t.Run("asked for the first time", func(t *testing.T) {
		r, cat, _, _ := namedReplace(t)
		cat.answers = "slow:/.work/incoming/" + replaceRelease + ".mkv"
		g, err := r.pick(t)
		if err != nil {
			t.Fatal(err)
		}
		r.finished(t, g)
		r.svc.storages.wg.Wait()
		now, im := r.grab(t, g.ID), r.importOf(t, "nzbget", g.ClientJobID)
		if now.State != store.GrabImported || im.State != store.ImportDone || r.released() != 0 {
			t.Errorf("the grab: %s %q; import %s %q; released %d", now.State, now.Detail, im.State, im.Detail, r.released())
		}
	})
	t.Run("done before with another copy", func(t *testing.T) {
		r, cat, _, fast := namedReplace(t)
		cat.answers = "slow:/.work/incoming/" + replaceRelease + ".mkv"
		g, err := r.pick(t)
		if err != nil {
			t.Fatal(err)
		}
		cat.done[g.ID] = katalog.ReplaceResult{ItemID: "item-film", OldPath: r.old, Path: r.old, Message: "done"}
		r.finished(t, g)
		r.svc.storages.wg.Wait()
		copied := filepath.Join(fast, storageReplace, "acquire", g.ID, replaceRelease+".mkv")
		if _, err := os.Stat(copied); err != nil {
			t.Errorf("the copy: %v", err)
		}
		if r.released() != 0 {
			t.Errorf("released %d times", r.released())
		}
	})
}

// An import begun with a catalog from before names goes on once the catalog is
// updated, and one begun with names goes on when it is rolled back: with the
// copy it has. A catalog from before names sees the storages where acquire
// does.
func TestACatalogUpdatedOrRolledBackMidImport_L_C41(t *testing.T) {
	cases := []struct {
		name         string
		before       bool // takes names as the import begins
		change       func(m *mounted)
		handed       func(rel, first string) []string
		sameFromHere bool
	}{
		{name: "updated", before: false,
			change: func(m *mounted) { m.names, m.down = true, 0 },
			handed: func(rel, _ string) []string { return []string{"fast:/" + rel} }},
		{name: "rolled back", before: true,
			change: func(m *mounted) { m.names, m.down, m.at = false, 0, m.disks },
			handed: func(rel, fast string) []string { return []string{filepath.Join(fast, rel)} }},
		{name: "rolled back between the question and the hand-over", before: true,
			change: func(m *mounted) { m.rolledBack, m.down, m.at = true, 0, m.disks },
			handed: func(rel, fast string) []string { return []string{"fast:/" + rel, filepath.Join(fast, rel)} }},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rig, cat, first, fast := namedRig(t)
			cat.storage, cat.down, cat.names = "fast", http.StatusBadGateway, c.before
			if !c.before {
				cat.at = cat.disks
			}
			w := filmDone(t, rig, "42")
			turn(t, rig)
			if im := rig.importOf(t, "nzbget", "42"); im.State != store.ImportPending || len(cat.handed()) != 0 {
				t.Fatalf("import %s %q, handed %v", im.State, im.Detail, cat.handed())
			}
			cat.set(c.change)
			rig.due(t, "nzbget", "42")
			turn(t, rig)

			rel := ".work/incoming/acquire/" + w.ID + "/nzbget-42/Film.2020.mkv"
			if got, want := cat.handed(), c.handed(rel, fast); !slices.Equal(got, want) {
				t.Fatalf("handed over: %v, want %v", got, want)
			}
			if im := rig.importOf(t, "nzbget", "42"); im.State != store.ImportDone {
				t.Errorf("import %s %q", im.State, im.Detail)
			}
			if got := append(videos(t, first), videos(t, fast)...); len(got) != 1 {
				t.Errorf("copies: %v", got)
			}
		})
	}
}

// Whether the catalog takes names could not be asked: no file is given by any
// path, and it is asked again.
func TestNothingIsGivenWhileTheQuestionHasNoAnswer_L_C41(t *testing.T) {
	rig, cat, _, _ := namedRig(t)
	cat.probe = http.StatusBadGateway
	w := filmDone(t, rig, "42")
	turn(t, rig)
	got, im := rig.wanted(t, w.ID), rig.importOf(t, "nzbget", "42")
	if len(cat.handed()) != 0 || im.State != store.ImportPending {
		t.Fatalf("handed %v; %q; import %s %q", cat.handed(), got.Detail, im.State, im.Detail)
	}
}

// The table acquire has, and the settings it does not start with.
func TestTheTableOfVolumes(t *testing.T) {
	arrivals, fast := "/srv/a/.work/incoming", "/srv/b/fast"
	cases := []struct {
		name string
		cfg  config.Config
		want map[string]string // nil: none
		says string            // of the error, or the note
	}{
		{name: "of the settings", cfg: config.Config{ArrivalsRoot: arrivals, StorageRoots: []string{fast + "/", "rel", "/", "/srv/a"}},
			want: map[string]string{"media": "/srv/a", "fast": fast}},
		{name: "no arrivals", cfg: config.Config{StorageRoots: []string{fast}}},
		{name: "arrivals outside the library's layout", cfg: config.Config{ArrivalsRoot: "/srv/a/inbox"}},
		{name: "two storages of one name", cfg: config.Config{ArrivalsRoot: arrivals, StorageRoots: []string{fast, "/srv/c/fast"}},
			says: "two storages are named"},
		{name: "a storage named as no volume is", cfg: config.Config{ArrivalsRoot: arrivals, StorageRoots: []string{"/srv/Fast"}},
			says: "no volume's name"},
		{name: "set", cfg: config.Config{MediaVolumesSet: true, MediaVolumes: "media=/srv/a,fast=" + fast + ",more=/srv/m",
			ArrivalsRoot: arrivals, ReplaceRoot: "/srv/a/.work/replace", StorageRoots: []string{fast}},
			want: map[string]string{"media": "/srv/a", "fast": fast, "more": "/srv/m"}},
		{name: "set, arrivals outside its layout", cfg: config.Config{MediaVolumesSet: true, MediaVolumes: "media=/srv/a",
			ArrivalsRoot: "/srv/a/inbox"}, want: map[string]string{"media": "/srv/a"}},
		{name: "set but empty", cfg: config.Config{MediaVolumesSet: true}, says: "MEDIA_VOLUMES"},
		{name: "a volume twice", cfg: config.Config{MediaVolumesSet: true, MediaVolumes: "media=/srv/a,media=/srv/b"}, says: "twice"},
		{name: "arrivals on no volume", cfg: config.Config{MediaVolumesSet: true, MediaVolumes: "media=/srv/m",
			ArrivalsRoot: arrivals}, says: "ACQUIRE_ARRIVALS_ROOT"},
		{name: "the replace folder on another volume", cfg: config.Config{MediaVolumesSet: true,
			MediaVolumes: "media=/srv/a,fast=" + fast, ArrivalsRoot: arrivals, ReplaceRoot: fast + "/.work/replace"},
			says: "ACQUIRE_REPLACE_ROOT"},
		{name: "a storage left out", cfg: config.Config{MediaVolumesSet: true, MediaVolumes: "media=/srv/a", ArrivalsRoot: arrivals,
			StorageRoots: []string{fast}}, says: "is not the volume"},
		{name: "a storage mounted elsewhere", cfg: config.Config{MediaVolumesSet: true, MediaVolumes: "media=/srv/a,fast=/srv/fast",
			ArrivalsRoot: arrivals, StorageRoots: []string{fast}}, says: "is not the volume"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			table, has, err := volumesOf(c.cfg)
			if has != (c.want != nil) {
				t.Fatalf("a table: %v, %v", has, err)
			}
			if has {
				got := table.Places()
				if len(got) != len(c.want) {
					t.Errorf("the table: %v", got)
				}
				for volume, place := range c.want {
					if got[volume] != place {
						t.Errorf("volume %s at %q, want %q", volume, got[volume], place)
					}
				}
			}
			note, fatal := CheckVolumes(c.cfg)
			said := note
			if fatal != nil {
				said = fatal.Error()
			}
			if c.says == "" && said != "" || c.says != "" && !strings.Contains(said, c.says) {
				t.Errorf("said %q, want %q", said, c.says)
			}
			if c.says != "" && (fatal != nil) != c.cfg.MediaVolumesSet {
				t.Errorf("acquire starts: %v", fatal == nil)
			}
		})
	}
	t.Run("MEDIA_VOLUMES set but empty is read as set", func(t *testing.T) {
		t.Setenv("MEDIA_VOLUMES", "")
		if cfg := config.Load(); !cfg.MediaVolumesSet {
			t.Error("read as unset")
		}
		os.Unsetenv("MEDIA_VOLUMES")
		if cfg := config.Load(); cfg.MediaVolumesSet {
			t.Error("unset read as set")
		}
	})
}
