package app

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/arrivals"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// ── fakes ──────────────────────────────────────────────────────────────────

// catalogFront stands before a catalog fake: it answers takePlace, may refuse
// a hand-over or a replace, and passes everything else on.
type catalogFront struct {
	mu    sync.Mutex
	asked []string // the takePlace queries
	sent  []string // the hand-overs' bodies
	// place answers takePlace; unset is a catalog without takePlace (404).
	place func(query string) (int, string)
	// ingest and replace refuse a hand-over, and a replaceSource; a status of
	// 0 passes it on.
	ingest  func(path string) (int, string)
	replace func(path string) (int, string)
}

func (f *catalogFront) set(change func(f *catalogFront)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	change(f)
}

func (f *catalogFront) queries() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.asked...)
}

func (f *catalogFront) server(t *testing.T, behind string) *httptest.Server {
	t.Helper()
	u, err := url.Parse(behind)
	if err != nil {
		t.Fatal(err)
	}
	proxy := httputil.NewSingleHostReverseProxy(u)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		r.Body = io.NopCloser(bytes.NewReader(raw))
		var body struct {
			Path      string         `json:"path"`
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		_ = json.Unmarshal(raw, &body)
		f.mu.Lock()
		var answer func(string) (int, string)
		about := ""
		switch {
		case r.URL.Path == "/query" && strings.Contains(body.Query, "takePlace("):
			f.asked = append(f.asked, body.Query)
			if f.place == nil {
				f.mu.Unlock()
				http.NotFound(w, r)
				return
			}
			answer, about = f.place, body.Query
		case r.URL.Path == "/query" && strings.Contains(body.Query, "replaceSource("):
			answer = f.replace
			about, _ = body.Variables["path"].(string)
		case r.URL.Path == "/api/ingest":
			f.sent = append(f.sent, strings.TrimSpace(string(raw)))
			answer, about = f.ingest, body.Path
		}
		f.mu.Unlock()
		if answer != nil {
			if code, out := answer(about); code != 0 {
				w.WriteHeader(code)
				_, _ = w.Write([]byte(out))
				return
			}
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

// placed answers takePlace with a place in folder on a storage.
func placed(storage, folder string) func(string) (int, string) {
	return func(string) (int, string) {
		b, _ := json.Marshal(map[string]any{"data": map[string]any{"takePlace": map[string]any{
			"id": "p1", "storage": storage, "folder": folder, "waits": nil}}})
		return 200, string(b)
	}
}

// waits answers takePlace with what the file waits for.
func waits(reason string) func(string) (int, string) {
	return func(string) (int, string) {
		return 200, `{"data":{"takePlace":{"id":null,"storage":"fast","folder":null,"waits":"` + reason + `"}}}`
	}
}

// furtherStorage makes a second storage as the catalog leaves one: its mark,
// its arrivals and its replace folder.
func furtherStorage(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "fast")
	for _, d := range []string{storageArrivals, storageReplace} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	mark(t, root)
	return root
}

func mark(t *testing.T, root string) {
	t.Helper()
	// As the catalog writes it: the platform's id, the storage's, its name.
	if err := os.WriteFile(filepath.Join(root, storageMark), []byte(`{"platform":"p","storage":"s","name":"fast"}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

// silence puts a pipe nobody writes to in the mark's place: opening it waits,
// as every look at a storage does whose server is off. The waits end with the
// test.
func silence(t *testing.T, root string) (restore func()) {
	t.Helper()
	p := filepath.Join(root, storageMark)
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(p, 0o644); err != nil {
		t.Fatal(err)
	}
	var once sync.Once
	restore = func() {
		once.Do(func() {
			// Who waits to read is let go by someone who opens to write.
			w, err := os.OpenFile(p, os.O_WRONLY|syscall.O_NONBLOCK, 0)
			if err == nil {
				defer w.Close()
			}
			if err := os.Remove(p); err != nil {
				t.Error(err)
			}
			mark(t, root)
		})
	}
	t.Cleanup(restore)
	return restore
}

func within(t *testing.T, limit time.Duration, what string, fn func()) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		defer close(done)
		fn()
	}()
	select {
	case <-done:
	case <-time.After(limit):
		t.Fatalf("%s did not come back within %s", what, limit)
	}
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); !ok(); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatalf("never: %s", what)
		}
	}
}

// storageRig is importRig with its arrivals on a first storage laid out as the
// chart mounts it, a catalog that can be asked takePlace, and a second storage
// the setting names.
type storageRig struct {
	*importRig
	front *catalogFront
	first string // the first storage's top
	fast  string // the second storage's top
}

func newStorageRig(t *testing.T) *storageRig {
	t.Helper()
	r := &storageRig{importRig: newImportRig(t), front: &catalogFront{}}
	r.first = filepath.Join(filepath.Dir(r.arrivals), "media")
	r.arrivals = filepath.Join(r.first, storageArrivals)
	if err := os.MkdirAll(r.arrivals, 0o755); err != nil {
		t.Fatal(err)
	}
	r.svc.cfg.ArrivalsRoot = r.arrivals
	front := r.front.server(t, r.catalog.server(t).URL)
	r.svc.kc = katalog.New(front.URL, "", nil)
	r.fast = furtherStorage(t)
	r.svc.cfg.StorageRoots = []string{r.fast}
	r.svc.storages.times = storageTimes{answer: 5 * time.Second, away: 100 * time.Millisecond, watch: 20 * time.Millisecond,
		compare: 5 * time.Second}
	return r
}

// run takes the next import and waits for it to be done with.
func (r *storageRig) run(t *testing.T) {
	t.Helper()
	if !r.svc.importNext(context.Background()) {
		t.Fatal("no import was due")
	}
	r.svc.storages.wg.Wait()
}

func (r *storageRig) film(t *testing.T, job, name, body string) store.Wanted {
	t.Helper()
	return r.finished(t, "nzbget", job, map[string]string{"acquire/" + name + "/" + name + ".mkv": body}, "acquire/"+name)
}

func (r *storageRig) onFast(w store.Wanted, job, name string) string {
	return filepath.Join(r.fast, storageArrivals, "acquire", w.ID, "nzbget-"+job, name+".mkv")
}

func (r *storageRig) onFirst(w store.Wanted, job, name string) string {
	return filepath.Join(r.arrivals, "acquire", w.ID, "nzbget-"+job, name+".mkv")
}

func (r *storageRig) handed() []string {
	r.catalog.mu.Lock()
	defer r.catalog.mu.Unlock()
	return append([]string(nil), r.catalog.paths...)
}

// waiting checks an import that waits: no try counted, asked again later, its
// request saying why, nothing handed over.
func (r *storageRig) waiting(t *testing.T, w store.Wanted, job, reason string) {
	t.Helper()
	im := r.importOf(t, "nzbget", job)
	if im.State != store.ImportPending || im.Attempts != 0 || !im.NextAt.After(time.Now()) {
		t.Errorf("import %s, %d tries, next in %s (%s)", im.State, im.Attempts, time.Until(im.NextAt), im.Detail)
	}
	got := r.wanted(t, w.ID)
	if got.Status != "downloading" || got.Detail != "downloaded; waiting: "+reason {
		t.Errorf("the request says %s %q, want waiting: %s", got.Status, got.Detail, reason)
	}
}

// ── one storage ────────────────────────────────────────────────────────────

// With one storage — whatever its catalog: from before takePlace, or one that
// answers it for the one storage there is, or not at all — the same files lie
// in the same places, the same hand-over and release are asked for and the
// same is said as before takePlace. What acquire did before is written out
// here, as main gave it at 2836d20.
func TestOneStorageIsAsBefore_L_C21(t *testing.T) {
	type outcome struct {
		Files, Sent                 []string
		Released                    string
		Status, Detail, State, Said string
		Arrival                     string
		Attempts                    int
	}
	before := outcome{
		Files: []string{"acquire/ID/nzbget-42/Film.2020.en.srt", "acquire/ID/nzbget-42/Film.2020.mkv"},
		Sent: []string{
			`{"path":"ROOT/arrivals/acquire/ID/nzbget-42/Film.2020.mkv","type":"movie","title":"Film","year":2020}`},
		Released: `[["HistorySetParameter",0,"acquire:release=yes",[42]]]`,
		Status:   "packaging",
		Detail:   "copied into the library and ingested; pipeline running",
		State:    "done",
		Said:     "copied, handed over and released in nzbget, which removes it with its files",
		Arrival:  "ROOT/arrivals/acquire/ID/nzbget-42/Film.2020.mkv",
	}
	run := func(t *testing.T, place func(string) (int, string)) outcome {
		rig := newImportRig(t)
		front := &catalogFront{place: place}
		rig.svc.kc = katalog.New(front.server(t, rig.catalog.server(t).URL).URL, "", nil)
		w := rig.finished(t, "nzbget", "42", map[string]string{
			"acquire/Film.2020/Film.2020.mkv": "the film", "acquire/Film.2020/Film.2020.en.srt": "subtitles"}, "acquire/Film.2020")
		if !rig.svc.importNext(context.Background()) {
			t.Fatal("no import was due")
		}
		root := filepath.Dir(rig.arrivals)
		plain := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, w.ID, "ID"), root, "ROOT") }
		im, got := rig.importOf(t, "nzbget", "42"), rig.wanted(t, w.ID)
		released, _ := json.Marshal(rig.clients.editqueue)
		out := outcome{Released: string(released), Status: got.Status, Detail: plain(got.Detail), State: im.State,
			Said: plain(im.Detail), Arrival: plain(im.Arrival), Attempts: im.Attempts}
		for _, f := range treeOf(t, rig.arrivals) {
			out.Files = append(out.Files, plain(f))
		}
		for _, b := range front.sent {
			out.Sent = append(out.Sent, plain(b))
		}
		return out
	}
	for name, place := range map[string]func(string) (int, string){
		"no takePlace": nil,
		"no takePlace in its schema": func(string) (int, string) {
			return 422, `{"errors":[{"message":"Cannot query field \"takePlace\" on type \"Mutation\"."}],"data":null}`
		},
		"the one storage, by its name":  placed("media", "/elsewhere/.work/incoming"),
		"the one storage, with no name": placed("", "/elsewhere/.work/incoming"),
		"takePlace cannot be asked":     func(string) (int, string) { return 502, "bad gateway" },
		"the item is not in the library": func(string) (int, string) {
			return 200, `{"errors":[{"message":"unknown item","extensions":{"code":"NOT_FOUND"}}]}`
		},
	} {
		t.Run(name, func(t *testing.T) {
			got := run(t, place)
			sort.Strings(got.Files)
			if !reflect.DeepEqual(got, before) {
				t.Errorf("got  %+v\nwant %+v", got, before)
			}
		})
	}
}

// ── a second storage ───────────────────────────────────────────────────────

// A new movie's download is copied to the storage the catalog names, after
// asking with what it is and how large, and handed over from there; nothing of
// it is written on the first.
func TestANewTitleIsCopiedToItsStorage_L_C21(t *testing.T) {
	r := newStorageRig(t)
	r.front.place = placed("fast", filepath.Join(r.fast, storageArrivals))
	w := r.film(t, "42", "Film.2020", "the film")
	r.run(t)

	want := r.onFast(w, "42", "Film.2020")
	if b, _ := os.ReadFile(want); string(b) != "the film" {
		t.Fatalf("the copy on the second storage holds %q (%s)", b, r.importOf(t, "nzbget", "42").Detail)
	}
	if got := r.handed(); !reflect.DeepEqual(got, []string{want}) {
		t.Errorf("handed over %v", got)
	}
	if got := treeOf(t, r.arrivals); len(got) != 0 {
		t.Errorf("written on the first storage: %v", got)
	}
	if q := r.front.queries(); len(q) != 1 || !strings.Contains(q[0], "takePlace(kind: MOVIE, use: NEW, bytes: 8.0)") {
		t.Errorf("asked %v", q)
	}
	im := r.importOf(t, "nzbget", "42")
	source := filepath.Join(r.downloads, "nzbget", "complete", "acquire", "Film.2020", "Film.2020.mkv")
	place := store.ImportPlace{ID: "p1", Storage: "fast", Folder: filepath.Join(r.fast, storageArrivals)}
	if im.Places[source] != place || im.Arrival != want || im.State == store.ImportPending {
		t.Errorf("import %s, places %v, arrival %s", im.State, im.Places, im.Arrival)
	}
}

// An episode's download goes to the storage for new titles the same way.
func TestAnEpisodeIsCopiedToItsStorage_L_C21(t *testing.T) {
	r := newTargetRig(t, "Show.Name.S01E02.1080p.WEB-DL.x265-G")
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
	r.finish(t, g, map[string]string{name + "/" + name + ".mkv": "the episode"}, name)
	if !r.svc.importNext(ctx) {
		t.Fatal("no import was due")
	}
	r.svc.storages.wg.Wait()

	want := filepath.Join(fast, storageArrivals, "acquire", g.ID, "nzbget-101", name+".mkv")
	if bodies := r.cat.bodies(); len(bodies) != 1 || bodies[0]["path"] != want {
		t.Fatalf("hand-overs: %v", bodies)
	}
	if q := front.queries(); len(q) != 1 || !strings.Contains(q[0], "takePlace(kind: EPISODE, use: NEW, bytes: 11.0)") {
		t.Errorf("asked %v", q)
	}
	if got := treeOf(t, first); len(got) != 0 {
		t.Errorf("written on the first storage: %v", got)
	}
	if st := target(t, r.svc, eps[1].ID); st.State != store.TargetHeld {
		t.Errorf("the episode: %+v", st)
	}
}

// A file that cannot go where it belongs waits: no try counted, its request
// saying why in the spec's words, nothing written; asked again later, it goes.
func TestAFileWaitsForItsStorage_L_C21(t *testing.T) {
	cases := []struct {
		name, reason string
		// holds makes it wait; lifted lets it go.
		holds, lifted func(t *testing.T, r *storageRig)
	}{
		{"no room", "no-room", func(_ *testing.T, r *storageRig) { r.front.set(func(f *catalogFront) { f.place = waits("NO_ROOM") }) }, nil},
		{"the catalog says it is away", "storage-away",
			func(_ *testing.T, r *storageRig) {
				r.front.set(func(f *catalogFront) { f.place = waits("storage-away") })
			}, nil},
		{"its mount is empty", "storage-away", func(t *testing.T, r *storageRig) {
			if err := os.Remove(filepath.Join(r.fast, storageMark)); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, r *storageRig) { mark(t, r.fast) }},
		{"another storage's mark is at its path", "storage-away", func(t *testing.T, r *storageRig) {
			if err := os.WriteFile(filepath.Join(r.fast, storageMark), []byte(`{"platform":"p","storage":"o","name":"slow"}`), 0o644); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, r *storageRig) { mark(t, r.fast) }},
		{"its arrivals folder is not there", "storage-away", func(t *testing.T, r *storageRig) {
			if err := os.Remove(filepath.Join(r.fast, storageArrivals)); err != nil {
				t.Fatal(err)
			}
		}, func(t *testing.T, r *storageRig) {
			if err := os.Mkdir(filepath.Join(r.fast, storageArrivals), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{"a storage the setting does not name", "storage-away", func(t *testing.T, r *storageRig) {
			r.front.set(func(f *catalogFront) { f.place = placed("slow", filepath.Join(t.TempDir(), storageArrivals)) })
		}, nil},
		{"the catalog cannot be asked", "catalog", func(_ *testing.T, r *storageRig) {
			r.front.set(func(f *catalogFront) { f.place = func(string) (int, string) { return 502, "bad gateway" } })
		}, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := newStorageRig(t)
			there := placed("fast", filepath.Join(r.fast, storageArrivals))
			r.front.place = there
			c.holds(t, r)
			before := treeOf(t, r.fast)
			w := r.film(t, "42", "Film.2020", "the film")
			r.run(t)

			r.waiting(t, w, "42", c.reason)
			if got := r.handed(); len(got) != 0 {
				t.Errorf("handed over %v", got)
			}
			if got := treeOf(t, r.fast); !reflect.DeepEqual(got, before) {
				t.Errorf("written on the second storage: %v", got)
			}
			if got := treeOf(t, r.arrivals); len(got) != 0 {
				t.Errorf("written on the first storage: %v", got)
			}
			if c.name == "its arrivals folder is not there" {
				if _, err := os.Lstat(filepath.Join(r.fast, storageArrivals)); err == nil {
					t.Error("acquire made a storage's folder")
				}
			}

			if c.lifted != nil {
				c.lifted(t, r)
			}
			r.front.set(func(f *catalogFront) { f.place = there })
			r.due(t, "nzbget", "42")
			r.run(t)
			if got := r.handed(); !reflect.DeepEqual(got, []string{r.onFast(w, "42", "Film.2020")}) {
				t.Errorf("after the wait: %v (%s)", got, r.importOf(t, "nzbget", "42").Detail)
			}
		})
	}
}

// Room that runs out while the copy is written is a wait too: no try counted,
// nothing of it left. Each try writes the whole file, so the next one is hours
// away.
func TestAStorageThatFillsUpWhileCopied_L_C21(t *testing.T) {
	for name, errno := range map[string]syscall.Errno{"no space": syscall.ENOSPC, "over quota": syscall.EDQUOT} {
		t.Run(name, func(t *testing.T) {
			r := newStorageRig(t)
			r.front.place = placed("fast", filepath.Join(r.fast, storageArrivals))
			r.svc.copyWith = func(_ context.Context, _, dst string, _ arrivals.Progress) (arrivals.Stats, error) {
				return arrivals.Stats{}, &os.PathError{Op: "write", Path: dst, Err: errno}
			}
			w := r.film(t, "42", "Film.2020", "the film")
			r.run(t)
			r.waiting(t, w, "42", "no-room")
			if next := time.Until(r.importOf(t, "nzbget", "42").NextAt); next < 3*time.Hour {
				t.Errorf("copied again in %s", next)
			}
		})
	}
}

// A storage that has less room than the file is large is not written to: the
// file waits, and goes once there is room.
func TestAStorageWithoutRoomIsNotCopiedTo_L_C21(t *testing.T) {
	r := newStorageRig(t)
	r.front.place = placed("fast", filepath.Join(r.fast, storageArrivals))
	free, copies := int64(7), 0
	r.svc.freeSpace = func(path string) (int64, error) {
		if path == r.fast {
			return free, nil
		}
		return 1 << 40, nil
	}
	r.svc.copyWith = func(ctx context.Context, src, dst string, p arrivals.Progress) (arrivals.Stats, error) {
		copies++
		return arrivals.CopyWith(ctx, src, dst, p)
	}
	w := r.film(t, "42", "Film.2020", "the film") // 8 bytes
	r.run(t)
	r.waiting(t, w, "42", "no-room")
	if next := time.Until(r.importOf(t, "nzbget", "42").NextAt); copies != 0 || next > storageWaitMax {
		t.Errorf("%d copies, asked again in %s", copies, next)
	}
	free = 8
	r.due(t, "nzbget", "42")
	r.run(t)
	if got := r.handed(); copies != 1 || !reflect.DeepEqual(got, []string{r.onFast(w, "42", "Film.2020")}) {
		t.Errorf("%d copies, handed over %v", copies, got)
	}
}

// An import cut short halfway on the second storage goes on there: the place it
// has is renewed, not a second one taken elsewhere, the copy written anew and
// handed over; what the cut left is removed once it is old, and only while the
// storage is there.
func TestAnImportCutShortOnTheSecondStorage_L_C21(t *testing.T) {
	r := newStorageRig(t)
	r.front.place = placed("fast", filepath.Join(r.fast, storageArrivals))
	w := r.film(t, "42", "Film.2020", "the film")
	want := r.onFast(w, "42", "Film.2020")
	left := filepath.Join(filepath.Dir(want), ".Film.2020.mkv.0123456789ab.copying")

	// The pod ends while the copy is half written: its temporary file stays.
	ctx, stop := context.WithCancel(context.Background())
	r.svc.copyWith = func(ctx context.Context, _, dst string, _ arrivals.Progress) (arrivals.Stats, error) {
		if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
			t.Error(err)
		}
		if err := os.WriteFile(left, []byte("the "), 0o644); err != nil {
			t.Error(err)
		}
		stop()
		return arrivals.Stats{}, ctx.Err()
	}
	if !r.svc.importNext(ctx) {
		t.Fatal("no import was due")
	}
	r.svc.storages.wg.Wait()
	if _, err := os.Lstat(want); err == nil || len(r.handed()) != 0 {
		t.Fatalf("half a copy is in place, or was handed over: %v", r.handed())
	}

	r.svc.copyWith = arrivals.CopyWith
	r.due(t, "nzbget", "42")
	r.run(t)
	if got := r.handed(); !reflect.DeepEqual(got, []string{want}) {
		t.Fatalf("handed over %v (%s)", got, r.importOf(t, "nzbget", "42").Detail)
	}
	if b, _ := os.ReadFile(want); string(b) != "the film" {
		t.Errorf("the copy holds %q", b)
	}
	if q := r.front.queries(); len(q) != 2 || !strings.Contains(q[1], `renew: "p1"`) {
		t.Errorf("asked %v", q)
	}
	if got := treeOf(t, r.arrivals); len(got) != 0 {
		t.Errorf("a second copy on the first storage: %v", got)
	}

	old := time.Now().Add(-2 * leftoverAge)
	if err := os.Chtimes(left, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(r.fast, storageMark)); err != nil {
		t.Fatal(err)
	}
	r.svc.removeLeftovers(time.Now())
	r.svc.storages.wg.Wait()
	if _, err := os.Lstat(left); err != nil {
		t.Fatalf("removed on a storage that is away: %v", err)
	}
	mark(t, r.fast)
	r.svc.removeLeftovers(time.Now())
	r.svc.storages.wg.Wait()
	if _, err := os.Lstat(left); err == nil {
		t.Error("the abandoned temporary file stays")
	}
}

// A place the catalog has no longer is asked anew.
func TestAPlaceThatIsGoneIsTakenAnew_L_C21(t *testing.T) {
	r := newStorageRig(t)
	there := placed("fast", filepath.Join(r.fast, storageArrivals))
	r.front.place = there
	w := r.film(t, "42", "Film.2020", "the film")
	r.front.ingest = func(string) (int, string) { return 503, "busy" }
	r.run(t)
	if err := os.Remove(r.onFast(w, "42", "Film.2020")); err != nil {
		t.Fatal(err)
	}
	r.front.set(func(f *catalogFront) {
		f.ingest = nil
		f.place = func(q string) (int, string) {
			if strings.Contains(q, "renew:") {
				return 200, `{"errors":[{"message":"no such place","extensions":{"code":"NOT_FOUND"}}]}`
			}
			return there(q)
		}
	})
	r.due(t, "nzbget", "42")
	r.run(t)
	q := r.front.queries()
	if len(q) != 3 || !strings.Contains(q[1], "renew:") || strings.Contains(q[2], "renew:") {
		t.Errorf("asked %v", q)
	}
	if got := r.handed(); !reflect.DeepEqual(got, []string{r.onFast(w, "42", "Film.2020")}) {
		t.Errorf("handed over %v", got)
	}
}

// ── a storage that answers nothing ─────────────────────────────────────────

// A copy that waits for a storage whose server is off holds up nothing else:
// the worker goes on with the first storage, the file says it waits, the next
// one for that storage waits without a try; once the storage is back, the copy
// ends and is handed over.
func TestACopyThatHangsHoldsUpNothingElse_L_C20(t *testing.T) {
	r := newStorageRig(t)
	r.svc.storages.times.answer = 200 * time.Millisecond
	toFast := placed("fast", filepath.Join(r.fast, storageArrivals))
	r.front.place = toFast
	release := make(chan struct{})
	var once sync.Once
	let := func() { once.Do(func() { close(release) }) }
	t.Cleanup(func() { let(); r.svc.storages.wg.Wait() })
	r.svc.copyWith = func(ctx context.Context, src, dst string, p arrivals.Progress) (arrivals.Stats, error) {
		if under(dst, r.fast) {
			<-release // as a write to the share does
		}
		return arrivals.CopyWith(ctx, src, dst, p)
	}

	one := r.film(t, "1", "One.2020", "one")
	var restore func()
	within(t, 5*time.Second, "the worker's loop, its copy hanging", func() {
		if !r.svc.importNext(context.Background()) {
			t.Error("no import was due")
		}
	})
	restore = silence(t, r.fast)
	eventually(t, "the request says its storage is away", func() bool {
		return r.wanted(t, one.ID).Detail == "downloaded; waiting: storage-away"
	})

	r.front.set(func(f *catalogFront) { f.place = placed("media", r.arrivals) })
	two := r.film(t, "2", "Two.2020", "second")
	within(t, 5*time.Second, "an import to the first storage", func() {
		if !r.svc.importNext(context.Background()) {
			t.Error("no import was due")
		}
		eventually(t, "it is handed over", func() bool { return len(r.handed()) == 1 })
	})
	if got := r.handed(); !reflect.DeepEqual(got, []string{r.onFirst(two, "2", "Two.2020")}) {
		t.Fatalf("handed over %v", got)
	}

	r.front.set(func(f *catalogFront) { f.place = toFast })
	three := r.film(t, "3", "Three.2020", "the third")
	within(t, 5*time.Second, "another import to the hanging storage", func() {
		if !r.svc.importNext(context.Background()) {
			t.Error("no import was due")
		}
		eventually(t, "it waits", func() bool {
			return r.wanted(t, three.ID).Detail == "downloaded; waiting: storage-away"
		})
	})
	r.waiting(t, three, "3", "storage-away")

	// Claimed again while it still hangs, it is left alone: not run a second
	// time, its claim holds it.
	was := r.importOf(t, "nzbget", "1").Detail
	r.due(t, "nzbget", "1")
	within(t, 5*time.Second, "claiming the hanging import again", func() { r.svc.importNext(context.Background()) })
	if im := r.importOf(t, "nzbget", "1"); im.Detail != was || time.Until(im.NextAt) < 30*time.Minute {
		t.Errorf("run again: next in %s, %q", time.Until(im.NextAt), im.Detail)
	}

	restore()
	let()
	r.svc.storages.wg.Wait()
	if got := r.handed(); len(got) != 2 || got[1] != r.onFast(one, "1", "One.2020") {
		t.Errorf("handed over %v (%s)", got, r.importOf(t, "nzbget", "1").Detail)
	}
}

// A storage that answers nothing from the start: every look at it ends in time,
// nothing is written or removed there, one look of a kind waits at a time, and
// the first storage is served.
func TestAStorageThatDoesNotAnswer_L_C20(t *testing.T) {
	r := newStorageRig(t)
	r.svc.storages.times.answer = 300 * time.Millisecond
	r.front.place = placed("fast", filepath.Join(r.fast, storageArrivals))
	waiting := filepath.Join(r.fast, storageReplace, "acquire", "tg_1", "Copy.mkv")
	if err := os.MkdirAll(filepath.Dir(waiting), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(waiting, []byte("copy"), 0o644); err != nil {
		t.Fatal(err)
	}
	silence(t, r.fast)

	w := r.film(t, "1", "One.2020", "one")
	within(t, 5*time.Second, "the import to the silent storage", func() {
		if !r.svc.importNext(context.Background()) {
			t.Error("no import was due")
		}
		r.svc.storages.wg.Wait()
	})
	r.waiting(t, w, "1", "storage-away")

	within(t, 5*time.Second, "the removals and the sweep", func() {
		r.svc.dropCopies(context.Background(), "tg_1", []string{waiting})
		r.svc.pruneReplaceFolder(context.Background(), "tg_1", waiting)
		r.svc.dropOwnCopy(context.Background(), store.TargetGrab{ID: "tg_1"}, waiting)
		r.svc.removeLeftovers(time.Now())
	})
	if _, err := os.Lstat(waiting); err != nil {
		t.Fatalf("removed on a storage that does not answer: %v", err)
	}

	r.front.set(func(f *catalogFront) { f.place = placed("media", r.arrivals) })
	two := r.film(t, "2", "Two.2020", "second")
	within(t, 5*time.Second, "an import to the first storage", func() {
		if !r.svc.importNext(context.Background()) {
			t.Error("no import was due")
		}
	})
	if got := r.handed(); !reflect.DeepEqual(got, []string{r.onFirst(two, "2", "Two.2020")}) {
		t.Errorf("handed over %v", got)
	}
}

// What is removed on a second storage is removed only while its mark is read:
// on one that is away, or an empty mount, everything stays.
func TestNothingIsRemovedFromAStorageThatIsAway_L_C20(t *testing.T) {
	r := newStorageRig(t)
	ctx := context.Background()
	copies := func(grab string) string {
		p := filepath.Join(r.fast, storageReplace, "acquire", grab, "Copy.mkv")
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("copy"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	a, b := copies("tg_a"), copies("tg_b")
	drop := func() {
		r.svc.dropCopies(ctx, "tg_a", []string{a})
		r.svc.dropOwnCopy(ctx, store.TargetGrab{ID: "tg_b"}, b)
	}
	there := func(when string) {
		t.Helper()
		for _, p := range []string{a, b} {
			if _, err := os.Lstat(p); err != nil {
				t.Errorf("removed %s: %v", when, err)
			}
		}
	}
	if err := os.Remove(filepath.Join(r.fast, storageMark)); err != nil {
		t.Fatal(err)
	}
	drop()
	there("while the storage is away")
	if err := os.WriteFile(filepath.Join(r.fast, storageMark), []byte(`{"name":"slow"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	drop()
	r.svc.removeLeftovers(time.Now())
	r.svc.storages.wg.Wait()
	there("with another storage's mark there")

	// What was to be removed is owed, and done once the storage is back.
	mark(t, r.fast)
	r.svc.removeLeftovers(time.Now())
	r.svc.storages.wg.Wait()
	for _, p := range []string{a, b} {
		if _, err := os.Lstat(filepath.Dir(p)); err == nil {
			t.Errorf("%s stays", p)
		}
	}
	if owed, err := r.svc.st.OwedRemovals(ctx); err != nil || len(owed) != 0 {
		t.Errorf("still owed: %v %v", owed, err)
	}
}

// A file the library plays from a second storage that is away is no proof of
// anything: the download's copy stays.
func TestALibraryFileOnAStorageThatIsAway_L_C20(t *testing.T) {
	r := newStorageRig(t)
	ctx := context.Background()
	api := newHoldingsAPI()
	r.svc.kc = katalog.New("", api.server(t).URL, nil)
	theirs := filepath.Join(r.fast, storageArrivals, "Held.mkv")
	ours := filepath.Join(r.arrivals, "Ours.mkv")
	for p, body := range map[string]string{theirs: "the library's file", ours: "another file"} {
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	api.plays("item-held", theirs)
	if err := r.svc.playsAnotherFile(ctx, "item-held", ours, nil); err != nil {
		t.Fatalf("with the storage there: %v", err)
	}
	if err := os.Remove(filepath.Join(r.fast, storageMark)); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.playsAnotherFile(ctx, "item-held", ours, nil); err == nil || !strings.Contains(err.Error(), "away") {
		t.Errorf("with the storage away: %v", err)
	}
}

// ── the catalog's refusals ─────────────────────────────────────────────────

// A hand-over refused because the title is kept on another storage has the
// file copied into the folder the catalog names, once; refused again it is a
// refusal. The first copy goes once the new one is taken in, and only then.
func TestAHandOverForATitleOnAnotherStorage_L_C21(t *testing.T) {
	for name, c := range map[string]struct{ again, noID bool }{
		"taken there":           {},
		"refused there too":     {again: true},
		"the first place no id": {noID: true},
	} {
		again := c.again
		t.Run(name, func(t *testing.T) {
			r := newStorageRig(t)
			r.front.place = placed("media", r.arrivals)
			if c.noID {
				r.front.place = func(string) (int, string) {
					return 200, `{"data":{"takePlace":{"id":null,"storage":null,"folder":"` + r.arrivals + `","waits":null}}}`
				}
			}
			folder := filepath.Join(r.fast, storageArrivals)
			said := "This title is kept on the storage “fast”. Put the file into its folder “" + folder + "”."
			r.front.ingest = func(path string) (int, string) {
				if again || !under(path, r.fast) {
					b, _ := json.Marshal(map[string]string{"error": said})
					return 409, string(b)
				}
				return 0, ""
			}
			w := r.film(t, "42", "Film.2020", "the film")
			r.run(t)
			if im := r.importOf(t, "nzbget", "42"); im.State != store.ImportPending || im.Attempts != 0 || im.NextAt.After(time.Now()) {
				t.Fatalf("after the refusal: %s, %d tries (%s)", im.State, im.Attempts, im.Detail)
			}
			r.run(t)

			im := r.importOf(t, "nzbget", "42")
			if b, _ := os.ReadFile(r.onFast(w, "42", "Film.2020")); string(b) != "the film" {
				t.Errorf("the copy on the title's storage holds %q (%s)", b, im.Detail)
			}
			if again {
				if im.State != store.ImportFailed {
					t.Errorf("refused again: %s (%s)", im.State, im.Detail)
				}
				if _, err := os.Lstat(r.onFirst(w, "42", "Film.2020")); err != nil {
					t.Errorf("a refused copy is gone: %v", err)
				}
				return
			}
			if got := r.handed(); !reflect.DeepEqual(got, []string{r.onFast(w, "42", "Film.2020")}) {
				t.Errorf("handed over %v", got)
			}
			if got := treeOf(t, r.arrivals); len(got) != 0 {
				t.Errorf("the first copy stays: %v", got)
			}
		})
	}
}

// A hand-over the catalog does not take because a storage is away or full
// waits, whatever status it says it with.
func TestAHandOverThatWaitsForAStorage_L_C21(t *testing.T) {
	for reason, said := range map[string]string{
		"storage-away": "The storage “fast” is away. Nothing was changed.",
		"no-room":      "The storage “fast” has no room for this title.",
	} {
		t.Run(reason, func(t *testing.T) {
			r := newStorageRig(t)
			r.front.place = placed("fast", filepath.Join(r.fast, storageArrivals))
			r.front.ingest = func(string) (int, string) { return 503, `{"error":"` + said + `"}` }
			w := r.film(t, "42", "Film.2020", "the film")
			r.run(t)
			r.waiting(t, w, "42", reason)
		})
	}
}

// ── replacements ───────────────────────────────────────────────────────────

// fastReplaceRig is replaceRig whose movie's file lies on a second storage.
func fastReplaceRig(t *testing.T) (*replaceRig, *catalogFront, string) {
	t.Helper()
	r := newReplaceRig(t)
	front := &catalogFront{}
	url := front.server(t, r.svc.kc.ManagerURL).URL
	r.svc.kc.ManagerURL, r.svc.cfg.ManagerURL = url, url
	fast := furtherStorage(t)
	r.svc.cfg.StorageRoots = []string{fast}
	r.svc.storages.times.answer = 5 * time.Second
	old := filepath.Join(fast, storageArrivals, filepath.Base(r.old))
	if err := os.Rename(r.old, old); err != nil {
		t.Fatal(err)
	}
	r.kat.mu.Lock()
	r.kat.arrivals, r.kat.replaceTo = filepath.Join(fast, storageArrivals), filepath.Join(fast, storageReplace)
	r.kat.files["item-film"], r.old = old, old
	r.kat.mu.Unlock()
	return r, front, fast
}

// A replacement's copy goes to the replace folder of the title's storage —
// never into its arrivals, whatever folder of that storage the catalog names —
// and is handed to replaceSource from there.
func TestAReplacementOnTheTitlesStorage_L_C21(t *testing.T) {
	r, front, fast := fastReplaceRig(t)
	front.place = placed("fast", filepath.Join(fast, storageArrivals))
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.finished(t, g)
	r.svc.storages.wg.Wait()

	calls := r.kat.calls()
	want := filepath.Join(fast, storageReplace, "acquire", g.ID, replaceRelease+".mkv")
	if len(calls) != 1 || calls[0]["path"] != want {
		t.Fatalf("replaceSource: %v (%s)", calls, r.importOf(t, "nzbget", g.ClientJobID).Detail)
	}
	if q := front.queries(); len(q) != 1 || !strings.Contains(q[0], `takePlace(itemId: "item-film", use: REPLACE, bytes: 12.0)`) {
		t.Errorf("asked %v", q)
	}
	if got := r.grab(t, g.ID); got.State != store.GrabImported {
		t.Errorf("the grab: %+v", got)
	}
	if _, err := os.Lstat(filepath.Dir(want)); err == nil {
		t.Error("the grab's replace folder stays")
	}
	if got := treeOf(t, r.replace); len(got) != 0 {
		t.Errorf("written on the first storage: %v", got)
	}
}

// While the title's storage is away, a replacement waits: no try counted,
// nothing written, its grab saying why.
func TestAReplacementWaitsForItsStorage_L_C21(t *testing.T) {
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
	im := r.importOf(t, "nzbget", g.ClientJobID)
	if im.State != store.ImportPending || im.Attempts != 0 || len(r.kat.calls()) != 0 {
		t.Fatalf("import %s, %d tries (%s), calls %v", im.State, im.Attempts, im.Detail, r.kat.calls())
	}
	if got := r.grab(t, g.ID); got.State != store.GrabDownloaded || got.Detail != "downloaded; waiting: storage-away" {
		t.Errorf("the grab: %s %q", got.State, got.Detail)
	}
	if got := treeOf(t, filepath.Join(fast, storageReplace)); len(got) != 0 {
		t.Errorf("written there: %v", got)
	}
	mark(t, fast)
	r.due(t, g)
	if !r.svc.importNext(context.Background()) {
		t.Fatal("no import was due")
	}
	r.svc.storages.wg.Wait()
	if got := r.grab(t, g.ID); got.State != store.GrabImported {
		t.Errorf("after the wait: %+v (%s)", got, r.importOf(t, "nzbget", g.ClientJobID).Detail)
	}
}

// A replaceSource refused because the title is kept on another storage has the
// copy made anew there; the first one is deleted once the new one is there.
func TestAReplacementRefusedForItsStorage_L_C21(t *testing.T) {
	r, front, fast := fastReplaceRig(t)
	front.place = placed("media", r.arrivals) // the catalog's first word
	said := "This title is kept on the storage “fast”. Put the file into its folder “" + filepath.Join(fast, storageReplace) + "”."
	front.replace = func(path string) (int, string) {
		if under(path, fast) {
			return 0, ""
		}
		b, _ := json.Marshal(map[string]any{"data": nil, "errors": []any{map[string]any{"message": said,
			"extensions": map[string]any{"code": "STORAGE_OTHER"}}}})
		return 200, string(b)
	}
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.finished(t, g)
	r.svc.storages.wg.Wait()
	first := filepath.Join(r.replace, "acquire", g.ID, replaceRelease+".mkv")
	if _, err := os.Lstat(first); err != nil {
		t.Errorf("the copy on the first storage is gone before there is another: %v", err)
	}
	if !r.svc.importNext(context.Background()) {
		t.Fatalf("not taken again: %s", r.importOf(t, "nzbget", g.ClientJobID).Detail)
	}
	r.svc.storages.wg.Wait()
	if _, err := os.Lstat(filepath.Dir(first)); err == nil {
		t.Errorf("the copy on the first storage stays: %v", treeOf(t, r.replace))
	}
	want := filepath.Join(fast, storageReplace, "acquire", g.ID, replaceRelease+".mkv")
	if calls := r.kat.calls(); len(calls) != 1 || calls[0]["path"] != want {
		t.Fatalf("replaceSource: %v (%s)", calls, r.importOf(t, "nzbget", g.ClientJobID).Detail)
	}
	if got := r.grab(t, g.ID); got.State != store.GrabImported {
		t.Errorf("the grab: %+v", got)
	}
}
