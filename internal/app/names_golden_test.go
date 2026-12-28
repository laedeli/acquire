package app

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// What acquire asks of a catalog from before files were named (no header in
// its answers, no folderName in its schema), what it then logs and says: byte
// for byte as it did before names, held by testdata/names-older.txt, which was
// written by the code before them (UPDATE_GOLDEN=1). The one request it gets
// beside those is the question whether it takes names, held there too: its
// lines came with that question. Left out is the header a question carries
// that gives no path (katalog-api's playback, replaceSourceDone), which
// names_test.go holds.

// recorder keeps what the catalog's client asks.
type recorder struct {
	mu    sync.Mutex
	lines []string
}

func (rec *recorder) RoundTrip(req *http.Request) (*http.Response, error) {
	var body []byte
	if req.Body != nil {
		body, _ = io.ReadAll(req.Body)
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	header := ""
	asksOnly := strings.HasSuffix(req.URL.Path, "/playback") || bytes.Contains(body, []byte("replaceSourceDone"))
	if v := req.Header.Get("Zaentrum-File-Names"); v != "" && !asksOnly {
		header = " [Zaentrum-File-Names: " + v + "]"
	}
	line := req.Method + " " + req.URL.RequestURI() + header
	if len(body) > 0 {
		line += " " + string(body)
	}
	rec.mu.Lock()
	rec.lines = append(rec.lines, "ask: "+line)
	rec.mu.Unlock()
	return http.DefaultTransport.RoundTrip(req)
}

func (rec *recorder) say(format string, args ...any) {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	rec.lines = append(rec.lines, fmt.Sprintf(format, args...))
}

// Write takes the log's lines.
func (rec *recorder) Write(b []byte) (int, error) {
	rec.say("log: %s", strings.TrimRight(string(b), "\n"))
	return len(b), nil
}

func (rec *recorder) listen(t *testing.T, kc *katalog.Client) {
	t.Helper()
	kc.HTTP = &http.Client{Transport: rec}
	out, flags := log.Writer(), log.Flags()
	log.SetOutput(rec)
	log.SetFlags(0)
	t.Cleanup(func() { log.SetOutput(out); log.SetFlags(flags) })
}

// typenames answers the question a catalog is asked for the header as one from
// before names does: without it.
func typenames(front *catalogFront, t *testing.T, behind string) string {
	inner := front.server(t, behind)
	srv := newLocalServer(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if string(body) == `{"query":"{ __typename }"}` {
			_, _ = w.Write([]byte(`{"data":{"__typename":"Query"}}`))
			return
		}
		req, err := http.NewRequest(r.Method, inner.URL+r.URL.RequestURI(), bytes.NewReader(body))
		if err != nil {
			t.Error(err)
			return
		}
		req.Header = r.Header.Clone()
		resp, err := http.DefaultTransport.RoundTrip(req)
		if err != nil {
			t.Error(err)
			return
		}
		defer resp.Body.Close()
		w.WriteHeader(resp.StatusCode)
		_, _ = io.Copy(w, resp.Body)
	})
	return srv
}

var (
	goldenIDs = regexp.MustCompile(`\b(w|tg|gr|grab)_[0-9a-zA-Z]+|\b[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}\b|\b[0-9a-f]{16,}\b`)
	goldenTmp = regexp.MustCompile(`\.[^ /"]*\.copying`)
)

// newLocalServer is a server that answers by handle, closed with the test.
func newLocalServer(t *testing.T, handle http.HandlerFunc) string {
	t.Helper()
	srv := httptest.NewServer(handle)
	t.Cleanup(srv.Close)
	return srv.URL
}

// plain writes a scenario's lines without what differs from run to run.
func plain(lines []string, names map[string]string) string {
	text := strings.Join(lines, "\n") + "\n"
	for from, to := range names {
		text = strings.ReplaceAll(text, from, to)
	}
	seen := map[string]string{}
	text = goldenIDs.ReplaceAllStringFunc(text, func(id string) string {
		if seen[id] == "" {
			seen[id] = fmt.Sprintf("ID%d", len(seen)+1)
		}
		return seen[id]
	})
	return goldenTmp.ReplaceAllString(text, ".TMP")
}

// layout moves an import rig's arrivals to where the library's lie on its
// first storage, as the chart mounts it, and answers that storage's top.
func layout(t *testing.T, rig *importRig) string {
	t.Helper()
	media := filepath.Join(filepath.Dir(rig.arrivals), "media")
	rig.arrivals = filepath.Join(media, storageArrivals)
	if err := os.MkdirAll(rig.arrivals, 0o755); err != nil {
		t.Fatal(err)
	}
	rig.svc.cfg.ArrivalsRoot = rig.arrivals
	return media
}

func said(t *testing.T, rec *recorder, r *importRig, w store.Wanted, job string) {
	t.Helper()
	got, im := r.wanted(t, w.ID), r.importOf(t, "nzbget", job)
	rec.say("request: %s | %s", got.Status, got.Detail)
	rec.say("import: %s | %d | %s | arrival %s", im.State, im.Attempts, im.Detail, im.Arrival)
	for key, p := range im.Places {
		rec.say("place: %s -> %+v", key, p)
	}
}

func TestAnOlderCatalogIsAskedAsBefore(t *testing.T) {
	if os.Getenv("TEST_DSN") == "" {
		t.Skip("TEST_DSN not set; skipping database tests")
	}
	scenarios := []struct {
		name string
		run  func(t *testing.T) string
	}{
		{"a movie on the first storage", func(t *testing.T) string {
			rec, front := &recorder{}, &catalogFront{}
			rig := newImportRig(t)
			media := layout(t, rig)
			rig.svc.kc = katalog.New(typenames(front, t, rig.catalog.server(t).URL), "", nil)
			front.place = placed("media", "/elsewhere/.work/incoming")
			rec.listen(t, rig.svc.kc)
			w := rig.finished(t, "nzbget", "42", map[string]string{
				"acquire/Film.2020/Film.2020.mkv": "the film", "acquire/Film.2020/Film.2020.en.srt": "subtitles"}, "acquire/Film.2020")
			rig.svc.importNext(context.Background())
			said(t, rec, rig, w, "42")
			return plain(rec.lines, map[string]string{w.ID: "WANTED", filepath.Dir(media): "ROOT"})
		}},
		{"a movie on a further storage, and one kept on another", func(t *testing.T) string {
			rec, front := &recorder{}, &catalogFront{}
			rig := newImportRig(t)
			media := layout(t, rig)
			fast := furtherStorage(t)
			rig.svc.cfg.StorageRoots = []string{fast}
			rig.svc.kc = katalog.New(typenames(front, t, rig.catalog.server(t).URL), "", nil)
			front.place = placed("fast", filepath.Join(fast, storageArrivals))
			rec.listen(t, rig.svc.kc)
			w := rig.finished(t, "nzbget", "42", map[string]string{"acquire/Film.2020/Film.2020.mkv": "the film"}, "acquire/Film.2020")
			rig.svc.importNext(context.Background())
			rig.svc.storages.wg.Wait()
			said(t, rec, rig, w, "42")

			// The title of the second is kept on the first storage.
			other := rig.finished(t, "nzbget", "43", map[string]string{"acquire/Other.2021/Other.2021.mkv": "other"}, "acquire/Other.2021")
			front.ingest = func(path string) (int, string) {
				if strings.HasPrefix(path, fast) {
					return 409, `{"error":"This title is kept on the storage “media”. Put the file into its folder “` + rig.arrivals + `”.","code":"STORAGE_OTHER"}`
				}
				return 0, ""
			}
			rig.svc.importNext(context.Background())
			rig.svc.storages.wg.Wait()
			said(t, rec, rig, other, "43")
			rig.due(t, "nzbget", "43")
			rig.svc.importNext(context.Background())
			rig.svc.storages.wg.Wait()
			said(t, rec, rig, other, "43")
			return plain(rec.lines, map[string]string{w.ID: "WANTED", other.ID: "OTHER", filepath.Dir(media): "ROOT", filepath.Dir(fast): "FAST"})
		}},
		{"a movie the library holds already", func(t *testing.T) string {
			rec, front, api := &recorder{}, &catalogFront{}, newHoldingsAPI()
			rig := newImportRig(t)
			media := layout(t, rig)
			rig.svc.kc = katalog.New(typenames(front, t, rig.catalog.server(t).URL), api.server(t).URL, nil)
			held := api.playsAnotherFile(t, "item-held")
			front.ingest = func(string) (int, string) {
				return 409, `{"error":"the library holds it as another item","itemId":"item-held"}`
			}
			rec.listen(t, rig.svc.kc)
			w := rig.finished(t, "nzbget", "42", map[string]string{"acquire/Film.2020/Film.2020.mkv": "the film"}, "acquire/Film.2020")
			rig.svc.importNext(context.Background())
			said(t, rec, rig, w, "42")
			return plain(rec.lines, map[string]string{w.ID: "WANTED", filepath.Dir(media): "ROOT", filepath.Dir(held): "HELD"})
		}},
		{"a replacement, its answer lost", func(t *testing.T) string {
			rec := &recorder{}
			r := newReplaceRig(t)
			was := r.arrivals
			media := layout(t, r.importRig)
			replace := filepath.Join(media, storageReplace)
			if err := os.MkdirAll(replace, 0o755); err != nil {
				t.Fatal(err)
			}
			old := filepath.Join(r.arrivals, filepath.Base(r.old))
			if err := os.Rename(r.old, old); err != nil {
				t.Fatal(err)
			}
			r.kat.mu.Lock()
			r.kat.arrivals, r.kat.replaceTo = r.arrivals, replace
			r.kat.files["item-film"] = old
			r.kat.mu.Unlock()
			front := &catalogFront{}
			url := typenames(front, t, r.svc.kc.ManagerURL)
			r.svc.kc.ManagerURL, r.svc.cfg.ManagerURL = url, url
			r.replace, r.old, r.svc.cfg.ReplaceRoot = replace, old, replace
			rec.listen(t, r.svc.kc)
			r.kat.set("lost")
			g, err := r.pick(t)
			if err != nil {
				t.Fatal(err)
			}
			r.finished(t, g)
			after := func() {
				now := r.grab(t, g.ID)
				im := r.importOf(t, "nzbget", g.ClientJobID)
				rec.say("grab: %s | %s", now.State, now.Detail)
				rec.say("import: %s | %d | %s | arrival %s", im.State, im.Attempts, im.Detail, im.Arrival)
			}
			after()
			r.kat.set("")
			r.due(t, g)
			r.svc.importNext(context.Background())
			after()
			return plain(rec.lines, map[string]string{g.ID: "GRAB", r.target: "TARGET", filepath.Dir(media): "ROOT",
				filepath.Dir(was): "ROOT"})
		}},
	}
	var got strings.Builder
	for _, s := range scenarios {
		got.WriteString("=== " + s.name + "\n")
		t.Run(s.name, func(t *testing.T) { got.WriteString(s.run(t)) })
	}
	golden := filepath.Join("testdata", "names-older.txt")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(golden, []byte(got.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatalf("no golden file: %v", err)
	}
	if got.String() != string(want) {
		a, b := strings.Split(got.String(), "\n"), strings.Split(string(want), "\n")
		for i := range max(len(a), len(b)) {
			x, y := "", ""
			if i < len(a) {
				x = a[i]
			}
			if i < len(b) {
				y = b[i]
			}
			if x != y {
				t.Fatalf("line %d differs:\n got %s\nwant %s", i+1, x, y)
			}
		}
	}
}
