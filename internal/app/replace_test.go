package app

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/events"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// replaceCatalog is katalog-manager's GraphQL replaceSource as it answers
// with the library's v2 layout: a file handed over in the replace folder is
// taken into the arrivals under its name (refused when the arrivals hold one
// of its name), the title's file becomes it, the old file asked to go is
// superseded — kept where it lies, for the catalog's retire job —, a file
// that is the title's already changes nothing, and a key a replace of the
// title was asked with already answers what that one did (repeated), as
// replaceSourceDone does, changing nothing. Its ingest counts the hand-overs
// it is given, which a replacement never is.
type replaceCatalog struct {
	mu                  sync.Mutex
	arrivals, replaceTo string
	files               map[string]string // item → the title's file
	keys                map[string]katalog.ReplaceResult
	asked               []map[string]any // replaceSource's
	askedDone           []map[string]any // replaceSourceDone's
	ingests             int
	// mode: "" replaces; "keep" replaces and keeps the old file, which lies
	// outside the arrivals, as the legacy layout does; "legacy" deletes it;
	// "notfound", "conflict", "covered", "refused", "busy", "forbidden"
	// refuse with their code; "old" is a catalog without ifIdle; "down"
	// answers 502 and does nothing; "lost" replaces, then answers 502;
	// "other" replaces, and answers for another item; "nofile" answers a
	// file it did not take.
	mode string
}

func (f *replaceCatalog) set(mode string) {
	f.mu.Lock()
	f.mode = mode
	f.mu.Unlock()
}

func (f *replaceCatalog) calls() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.asked...)
}

// doneCalls are the replaceSourceDone asks.
func (f *replaceCatalog) doneCalls() []map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]any(nil), f.askedDone...)
}

// retire retires the file a replace of item gave it, as the catalog's retire
// job does once the title's version is complete: gone from the disk, and the
// replace's answer saying so.
func (f *replaceCatalog) retire(t *testing.T, item string) {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	for k, res := range f.keys {
		if strings.HasPrefix(k, item+"/") {
			if err := os.Remove(res.Path); err != nil {
				t.Fatal(err)
			}
			res.Path, res.FileState = "", "deleted"
			f.keys[k] = res
		}
	}
}

func (f *replaceCatalog) fileOf(item string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.files[item]
}

func (f *replaceCatalog) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.URL.Path == "/api/ingest" {
			f.ingests++
			http.Error(w, `{"error":"the library holds it as another item","itemId":"x"}`, http.StatusConflict)
			return
		}
		var body struct {
			Query     string         `json:"query"`
			Variables map[string]any `json:"variables"`
		}
		if r.URL.Path != "/query" || json.NewDecoder(r.Body).Decode(&body) != nil {
			http.NotFound(w, r)
			return
		}
		refuse := func(code, msg string, ext ...string) {
			e := map[string]any{"code": code}
			if len(ext) == 2 {
				e[ext[0]] = ext[1]
			}
			out := map[string]any{"data": nil, "errors": []any{map[string]any{"message": msg, "path": []string{"replaceSource"}, "extensions": e}}}
			if code == "" {
				out["errors"] = []any{map[string]any{"message": msg}}
			}
			_ = json.NewEncoder(w).Encode(out)
		}
		if strings.Contains(body.Query, "takePlace") {
			// A catalog from before takePlace.
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"errors":[{"message":"Cannot query field \"takePlace\" on type \"Mutation\"."}],"data":null}`))
			return
		}
		item, _ := body.Variables["item"].(string)
		path, _ := body.Variables["path"].(string)
		key, _ := body.Variables["key"].(string)
		if strings.Contains(body.Query, "replaceSourceDone") {
			f.askedDone = append(f.askedDone, body.Variables)
			switch f.mode {
			case "down":
				http.Error(w, "bad gateway", http.StatusBadGateway)
				return
			case "refused":
				refuse("SOURCE_REFUSED", "a replace's key is kept with the library's v2 layout alone")
				return
			case "unkeyed":
				_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"replaceSourceDone": katalog.ReplaceResult{
					ItemID: item, Replaced: true, Message: "no answer of a replace"}}})
				return
			}
			var answer any
			if done, ok := f.keys[item+"/"+key]; ok {
				done.Repeated, done.Reencode = true, nil
				if done.FileState == "" {
					done.FileState = "present"
				}
				done.Message = "a replace asked with the key " + key + " gave the title its file already: nothing changed"
				answer = done
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"replaceSourceDone": answer}})
			return
		}
		f.asked = append(f.asked, body.Variables)
		switch f.mode {
		case "notfound":
			refuse("NOT_FOUND", "unknown item: "+item)
			return
		case "conflict":
			refuse("SOURCE_CONFLICT", path+" is a file of item other already", "itemId", "other")
			return
		case "covered":
			refuse("SOURCE_COVERED", "item "+item+" has no file of its own: the file of episode holder covers it, and is the one to replace",
				"itemId", "holder")
			return
		case "refused":
			refuse("SOURCE_REFUSED", path+" is no title's file to a scan: it is an extra by the extras convention (trailer)")
			return
		case "busy":
			refuse("SOURCE_BUSY", "transcode is running: its worker last reported at 2026-11-04T10:00:00Z, and encoding it again "+
				"would run it twice; wait for it, or for its timeout of 6h")
			return
		case "forbidden":
			refuse("FORBIDDEN", "forbidden: replaceSource requires the zaentrum-admin role or the platform's service account")
			return
		case "old":
			refuse("", `Unknown argument "ifIdle" on field "replaceSource" of type "Mutation".`)
			return
		case "down":
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
		old, ok := f.files[item]
		if !ok {
			refuse("NOT_FOUND", "unknown item: "+item)
			return
		}
		if done, ok := f.keys[item+"/"+key]; ok && key != "" {
			done.Repeated, done.Reencode = true, nil
			if done.FileState == "" {
				done.FileState = "present"
			}
			done.Message = "a replace asked with the key " + key + " gave the title its file already: nothing changed"
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"replaceSource": done}})
			return
		}
		arrival := path
		if strings.HasPrefix(path, f.replaceTo+"/") {
			arrival = filepath.Join(f.arrivals, filepath.Base(path))
		}
		res := katalog.ReplaceResult{ItemID: item, OldPath: old, Path: arrival}
		if old == arrival {
			res.Message = arrival + " is the title's file already: nothing changed"
			_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"replaceSource": res}})
			return
		}
		if arrival != path {
			if _, err := os.Lstat(arrival); err == nil {
				refuse("SOURCE_CONFLICT", path+" cannot be taken into the arrivals: "+arrival+" is there already")
				return
			}
			if err := os.Rename(path, arrival); err != nil {
				refuse("SOURCE_REFUSED", "there is no file at "+path)
				return
			}
		}
		f.files[item] = arrival
		res.Replaced = true
		said := "the old file stays where it lies, a source of the title as it was"
		switch {
		case f.mode == "keep":
			said = "the old file is kept: it is not under the media root"
		case f.mode == "legacy" && body.Variables["delete"] == true && os.Remove(old) == nil:
			res.OldFileDeleted, said = true, "the old file is deleted"
		case body.Variables["delete"] == true:
			res.OldFileSuperseded = true
			said = "the old file stays where it lies, superseded: the retire job moves it into the library's trash once a version " +
				"of the title made of the new file is complete and verified"
		}
		if body.Variables["reencode"] == true {
			res.Reencode = &katalog.Reencode{Titles: 1, Reencoded: 1, Message: "encoding it again"}
		}
		res.Message = "the title's file is " + arrival + " now, in place of " + old + "; " + said + "; encoding it again"
		if key != "" {
			if f.keys == nil {
				f.keys = map[string]katalog.ReplaceResult{}
			}
			f.keys[item+"/"+key] = res
		}
		switch f.mode {
		case "other":
			res.ItemID = "item-other"
		case "nofile":
			res.Path = filepath.Join(f.arrivals, "gone", filepath.Base(arrival))
		}
		if f.mode == "lost" {
			http.Error(w, "bad gateway", http.StatusBadGateway)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": map[string]any{"replaceSource": res}})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// replaceRig is the deployment's NZBGet on a downloads volume of its own, its
// downloads copied for the catalog, a catalog that replaces a title's file as
// katalog-manager does, and a movie the library holds as item-film, its file
// in the arrivals.
type replaceRig struct {
	*managedRig
	kat     *replaceCatalog
	replace string // the replace folder
	old     string // the title's file
	target  string
}

const replaceRelease = "A.Film.1999.1080p.BluRay.x265-G"

func newReplaceRig(t *testing.T) *replaceRig {
	t.Helper()
	r := &replaceRig{managedRig: newManagedRig(t, replaceRelease)}
	r.replace = filepath.Join(filepath.Dir(r.arrivals), "replace")
	if err := os.MkdirAll(r.replace, 0o755); err != nil {
		t.Fatal(err)
	}
	r.old = filepath.Join(r.arrivals, "A Film (1999).mkv")
	if err := os.WriteFile(r.old, []byte("the old file"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.kat = &replaceCatalog{arrivals: r.arrivals, replaceTo: r.replace, files: map[string]string{"item-film": r.old}}
	url := r.kat.server(t).URL
	r.svc.kc = katalog.New(url, r.api.server(t).URL, nil)
	r.svc.cfg.ManagerURL, r.svc.cfg.ReplaceRoot = url, r.replace

	ctx := context.Background()
	if err := r.svc.st.UpsertTitle(ctx, store.Title{TMDBID: 7001, Kind: "movie", Title: "A Film", Year: 1999, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	title := store.TitleID("movie", 7001)
	r.target = store.TargetID(title, nil, nil)
	if err := r.svc.st.UpsertTarget(ctx, store.Target{ID: r.target, TitleID: title, Kind: "movie", Monitored: true,
		State: store.TargetWanted}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.svc.st.ApplyMovieHolding(ctx, title, "item-film", "default", &store.HeldEpisode{ItemID: "item-film", Playable: true}); err != nil {
		t.Fatal(err)
	}
	if st := target(t, r.svc, r.target); st.State != store.TargetHeld || st.HeldItemID != "item-film" {
		t.Fatalf("the movie is not held: %+v", st)
	}
	return r
}

// pick searches the movie and picks the release with replace, as the console
// would send it back.
func (r *replaceRig) pick(t *testing.T) (store.TargetGrab, error) {
	t.Helper()
	cands, err := r.svc.SearchTarget(context.Background(), r.target)
	if err != nil || len(cands) != 1 {
		t.Fatalf("the search: %+v %v", cands, err)
	}
	return r.svc.ReplaceTargetCandidate(context.Background(), r.target, cands[0])
}

// finished downloads the release and runs its import.
func (r *replaceRig) finished(t *testing.T, g store.TargetGrab) {
	t.Helper()
	r.done(t, g, map[string]string{replaceRelease + "/" + replaceRelease + ".mkv": "the new file",
		replaceRelease + "/" + replaceRelease + ".sample.mkv": "x"}, replaceRelease)
	if !r.svc.importNext(context.Background()) {
		t.Fatal("the finished download was not queued for import")
	}
}

// due makes the grab's import due now, as if its wait were over.
func (r *replaceRig) due(t *testing.T, g store.TargetGrab) {
	t.Helper()
	im := r.importOf(t, "nzbget", g.ClientJobID)
	im.NextAt = time.Now().Add(-time.Second)
	if err := r.svc.st.SaveImport(context.Background(), im); err != nil {
		t.Fatal(err)
	}
}

func (r *replaceRig) grab(t *testing.T, id string) store.TargetGrab {
	t.Helper()
	g, err := r.svc.st.GetTargetGrab(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return g
}

// The whole replacement: the release picked with replace is grabbed as any
// grab is — to the client by protocol, its id given to the gateway — while
// its movie stays held as the item, playable, saying its file is being
// replaced; a second replacement and a plain pick are refused meanwhile. Its
// download is copied into the replace folder, never into the arrivals and
// never to the ingest, and handed to replaceSource for the item with the
// grab's id as its key: the old file to go, the title encoded again, asked
// only while it is idle. The catalog takes it into the arrivals and keeps the
// old file superseded; the movie is held by the same item with the new file's
// release, the copy's folder is gone, and the download is released in its
// client.
func TestAHeldMovieIsGivenTheReleasePicked(t *testing.T) {
	r := newReplaceRig(t)
	ctx := context.Background()

	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	if g.Via != store.ReplaceVia || g.ReplacesItemID != "item-film" || g.State != store.GrabGrabbed || g.Adapter != "nzbget" ||
		!reflect.DeepEqual(g.TargetIDs, []string{r.target}) || g.ReleaseTitle != replaceRelease {
		t.Fatalf("the grab: %+v", g)
	}
	adds := r.gw.added()
	if len(adds) != 1 || adds[0]["wanted_item_id"] != g.ID || adds[0]["title"] != "A Film" {
		t.Fatalf("gateway adds: %v", adds)
	}
	st := target(t, r.svc, r.target)
	if st.State != store.TargetHeld || st.HeldItemID != "item-film" || !st.HeldPlayable || st.ReservedBy != "" ||
		st.Detail != "held as item item-film; its file is being replaced: grabbed NZB A Film from example via nzbget" {
		t.Fatalf("the movie while its file is replaced: %+v", st)
	}
	var ng *store.NotGrabbableError
	if _, err := r.pick(t); !errors.As(err, &ng) || !strings.Contains(err.Error(), "another replacement of its file is under way ("+g.ID+")") {
		t.Errorf("a second replacement: %v", err)
	}
	cands, _ := r.svc.SearchTarget(ctx, r.target)
	if _, err := r.svc.GrabTargetCandidate(ctx, r.target, cands[0]); !errors.As(err, &ng) || err.Error() != "the library holds it already" {
		t.Errorf("a pick without replace: %v", err)
	}
	if len(r.gw.added()) != 1 {
		t.Fatalf("refused picks reached the gateway: %d adds", len(r.gw.added()))
	}

	r.finished(t, g)
	if r.kat.ingests != 0 {
		t.Errorf("the replacement went to the ingest %d time(s)", r.kat.ingests)
	}
	calls := r.kat.calls()
	copyPath := filepath.Join(r.replace, "acquire", g.ID, replaceRelease+".mkv")
	if len(calls) != 1 || calls[0]["item"] != "item-film" || calls[0]["path"] != copyPath || calls[0]["delete"] != true ||
		calls[0]["reencode"] != true || calls[0]["idle"] != true || calls[0]["key"] != g.ID {
		t.Fatalf("replaceSource was asked %v, want item-film with %s", calls, copyPath)
	}
	arrival := filepath.Join(r.arrivals, replaceRelease+".mkv")
	if got := r.kat.fileOf("item-film"); got != arrival {
		t.Errorf("the title's file is %s, want %s", got, arrival)
	}
	if left := treeOf(t, r.arrivals); !reflect.DeepEqual(left, []string{"A Film (1999).mkv", replaceRelease + ".mkv"}) {
		t.Errorf("the arrivals hold %v: the new file and the old one, superseded (nothing of acquire's own)", left)
	}
	if left := treeOf(t, r.replace); len(left) != 0 || exists(filepath.Join(r.replace, "acquire", g.ID)) {
		t.Errorf("the replace folder still holds %v", left)
	}
	if b, _ := os.ReadFile(arrival); string(b) != "the new file" {
		t.Errorf("the title's file holds %q", b)
	}

	st = target(t, r.svc, r.target)
	if st.State != store.TargetHeld || st.HeldItemID != "item-film" || !st.HeldPlayable || st.HeldSource != "grab" ||
		st.HeldRelease != replaceRelease ||
		st.Detail != "in the library as item item-film; "+supersededSummary {
		t.Fatalf("the movie after its replace: %+v", st)
	}
	got := r.grab(t, g.ID)
	if got.State != store.GrabImported || got.Detail != supersededSummary {
		t.Errorf("the grab after its replace: %+v", got)
	}
	if im := r.importOf(t, "nzbget", g.ClientJobID); im.State != store.ImportDone || !strings.Contains(im.Detail, "released in nzbget") {
		t.Errorf("the import: %+v", im)
	}
	if r.released() != 1 {
		t.Errorf("released %d times, want once", r.released())
	}
	files, _ := r.svc.st.GrabFiles(ctx, g.ID)
	said := "the title's file is " + replaceRelease + ".mkv now, in place of A Film (1999).mkv; the old file stays where it lies, " +
		"superseded: the retire job moves it into the library's trash once a version of the title made of the new file is complete and " +
		"verified; encoding it again"
	if len(files) != 1 || files[0].State != "imported" || files[0].Path != arrival || files[0].ItemID != "item-film" ||
		files[0].Detail != said {
		t.Errorf("the grab's file: %+v", files)
	}
	hist, _ := r.svc.st.RecentHistory(ctx, 10)
	if len(hist) == 0 || hist[0]["kind"] != "replaced" || hist[0]["reason"] != "item item-film: "+said {
		t.Errorf("history: %v", hist)
	}

	// Done: the next replacement may be picked.
	if _, err := r.pick(t); err != nil {
		t.Errorf("a replacement after the first is done: %v", err)
	}
}

// A replacement the catalog refuses changes nothing of the title: the old
// file stays its file, the movie stays held as the item and says why its
// file was not replaced, the grab fails saying so, the copy is deleted from
// the replace folder, nothing of it is in the arrivals for a scan, and the
// client keeps the download. A title the catalog does not have asks the
// holdings again.
func TestARefusedReplacementLeavesTheOldFile(t *testing.T) {
	for _, tc := range []struct{ mode, code, says string }{
		{"notfound", "NOT_FOUND", "unknown item: item-film"},
		{"conflict", "SOURCE_CONFLICT", "is a file of item other already"},
		{"covered", "SOURCE_COVERED", "has no file of its own: the file of episode holder covers it"},
		{"refused", "SOURCE_REFUSED", "is no title's file to a scan"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			r := newReplaceRig(t)
			g, err := r.pick(t)
			if err != nil {
				t.Fatal(err)
			}
			r.kat.set(tc.mode)
			r.finished(t, g)

			if r.kat.ingests != 0 || len(r.kat.calls()) != 1 {
				t.Fatalf("ingests %d, replaces %d", r.kat.ingests, len(r.kat.calls()))
			}
			if r.kat.fileOf("item-film") != r.old || !exists(r.old) {
				t.Error("the title lost its old file")
			}
			if left := treeOf(t, r.arrivals); !reflect.DeepEqual(left, []string{"A Film (1999).mkv"}) {
				t.Errorf("the arrivals hold %v, want the old file alone", left)
			}
			if left := treeOf(t, r.replace); len(left) != 0 {
				t.Errorf("the copy is still in the replace folder: %v", left)
			}
			st := target(t, r.svc, r.target)
			if st.State != store.TargetHeld || st.HeldItemID != "item-film" || !st.HeldPlayable ||
				!strings.HasPrefix(st.Detail, "held as item item-film; its file was not replaced: the catalog refused it ("+tc.code+": ") ||
				!strings.Contains(st.Detail, tc.says) {
				t.Errorf("the movie: %+v", st)
			}
			got := r.grab(t, g.ID)
			if got.State != store.GrabFailed || !strings.HasPrefix(got.Detail, "not replaced: the catalog refused it ("+tc.code) {
				t.Errorf("the grab: %+v", got)
			}
			if im := r.importOf(t, "nzbget", g.ClientJobID); im.State != store.ImportFailed ||
				!strings.HasPrefix(im.Detail, "kept in the client: not replaced: ") {
				t.Errorf("the import: %+v", im)
			}
			if r.released() != 0 {
				t.Errorf("released %d times, want none", r.released())
			}
			if tc.mode == "notfound" {
				r.svc.holdingsMu.Lock()
				asked := r.svc.holdingsAll || r.svc.holdingsIDs[store.TitleID("movie", 7001)]
				r.svc.holdingsMu.Unlock()
				if !asked {
					t.Error("a title the catalog does not have did not ask the holdings again")
				}
			}
			// Another release may be picked to replace it.
			if _, err := r.pick(t); err != nil {
				t.Errorf("a replacement after a refused one: %v", err)
			}
		})
	}
}

// A replacement the catalog cannot take now — the title's encode runs, the
// account may not replace files yet, a catalog without the argument — waits:
// the copy stays in the replace folder, where no scan sees it, the movie
// stays held saying why, the client keeps the download, and the replace is
// asked again with the same copy once its wait is over. Cancelling the
// download meanwhile gives it up, the copy deleted.
func TestAReplacementWaitsForTheCatalog(t *testing.T) {
	for _, tc := range []struct{ mode, says string }{
		{"busy", "waiting for the catalog, busy now: transcode is running"},
		{"forbidden", "waiting for the catalog: FORBIDDEN: forbidden: replaceSource requires"},
		{"old", `waiting for the catalog: Unknown argument "ifIdle"`},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			r := newReplaceRig(t)
			ctx := context.Background()
			g, err := r.pick(t)
			if err != nil {
				t.Fatal(err)
			}
			r.kat.set(tc.mode)
			r.finished(t, g)

			copyPath := filepath.Join(r.replace, "acquire", g.ID, replaceRelease+".mkv")
			if !exists(copyPath) {
				t.Fatalf("the copy is not kept: %v", treeOf(t, r.replace))
			}
			if left := treeOf(t, r.arrivals); !reflect.DeepEqual(left, []string{"A Film (1999).mkv"}) {
				t.Errorf("the arrivals hold %v, want the old file alone", left)
			}
			im := r.importOf(t, "nzbget", g.ClientJobID)
			if im.State != store.ImportPending || !strings.HasPrefix(im.Detail, tc.says) || time.Until(im.NextAt) < 25*time.Minute {
				t.Errorf("the import: %+v", im)
			}
			st := target(t, r.svc, r.target)
			if st.State != store.TargetHeld || st.HeldItemID != "item-film" ||
				!strings.HasPrefix(st.Detail, "held as item item-film; its new file is downloaded; "+tc.says) {
				t.Errorf("the movie: %+v", st)
			}
			if got := r.grab(t, g.ID); got.State != store.GrabDownloaded || !strings.Contains(got.Detail, "the copy kept where no scan sees it") {
				t.Errorf("the grab: %+v", got)
			}
			if r.released() != 0 {
				t.Errorf("released %d times", r.released())
			}
			if r.svc.importNext(ctx) {
				t.Error("the waiting replacement was asked again before its wait was over")
			}

			if tc.mode == "forbidden" {
				// Given up meanwhile: the copy goes, the title keeps its file.
				if err := r.svc.ControlDownload(ctx, g.Adapter, g.ClientJobID, "cancel"); err != nil {
					t.Fatal(err)
				}
				if exists(copyPath) || exists(filepath.Join(r.replace, "acquire", g.ID)) {
					t.Errorf("the cancelled replacement's copy stays: %v", treeOf(t, r.replace))
				}
				st := target(t, r.svc, r.target)
				if st.State != store.TargetHeld || !strings.Contains(st.Detail, "its file was not replaced: cancelled: its download was removed "+
					"from the client; the library keeps the file it holds, that release blocked for it") {
					t.Errorf("the movie after the cancel: %+v", st)
				}
				if im := r.importOf(t, "nzbget", g.ClientJobID); im.State != store.ImportDone {
					t.Errorf("the import after the cancel: %+v", im)
				}
				if r.kat.fileOf("item-film") != r.old || !exists(r.old) {
					t.Error("the title lost its old file")
				}
				return
			}

			r.kat.set("")
			r.due(t, g)
			if !r.svc.importNext(ctx) {
				t.Fatal("the replacement was not asked again once due")
			}
			calls := r.kat.calls()
			if len(calls) != 2 || calls[1]["path"] != copyPath {
				t.Fatalf("asked again %v, want the same copy", calls)
			}
			if got := r.grab(t, g.ID); got.State != store.GrabImported {
				t.Errorf("the grab once the catalog took it: %+v", got)
			}
			if r.kat.fileOf("item-film") != filepath.Join(r.arrivals, replaceRelease+".mkv") || !exists(r.old) {
				t.Error("the title does not have its new file, the old one superseded")
			}
			if r.released() != 1 {
				t.Errorf("released %d times, want once", r.released())
			}
		})
	}
}

// An answer lost after the catalog replaced the file, and a catalog out of
// reach, are asked again later, with the same key: the copy the catalog took
// into the arrivals is asked about where it lies now, and the catalog
// answers what it did (repeated) — nothing is copied or replaced twice.
func TestALostAnswerIsAskedAgainWhereTheFileLies(t *testing.T) {
	r := newReplaceRig(t)
	ctx := context.Background()
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.kat.set("down")
	r.finished(t, g)
	im := r.importOf(t, "nzbget", g.ClientJobID)
	if im.State != store.ImportPending || !strings.HasPrefix(im.Detail, "the catalog could not be asked to replace it: replaceSource 502") {
		t.Fatalf("the import after a catalog out of reach: %+v", im)
	}
	if st := target(t, r.svc, r.target); st.State != store.TargetHeld ||
		!strings.Contains(st.Detail, "its new file is downloaded; the catalog could not be asked to replace it, trying again in 1m0s") {
		t.Errorf("the movie: %+v", st)
	}

	r.kat.set("lost")
	r.due(t, g)
	r.svc.importNext(ctx)
	arrival := filepath.Join(r.arrivals, replaceRelease+".mkv")
	if r.kat.fileOf("item-film") != arrival || !exists(r.old) {
		t.Fatal("the catalog did not replace the file on the second ask")
	}
	if got := r.grab(t, g.ID); got.State != store.GrabDownloaded {
		t.Errorf("the grab with the answer lost: %+v", got)
	}

	r.kat.set("")
	r.due(t, g)
	r.svc.importNext(ctx)
	calls := r.kat.calls()
	if len(calls) != 3 || calls[2]["path"] != arrival || calls[2]["key"] != g.ID {
		t.Fatalf("the third ask: %v, want the file where the catalog took it, with the grab's key", calls)
	}
	st := target(t, r.svc, r.target)
	if st.State != store.TargetHeld || st.HeldItemID != "item-film" || st.HeldSource != "grab" ||
		!strings.Contains(st.Detail, "its file is "+replaceRelease+".mkv, as the catalog took it before its answer was lost") {
		t.Errorf("the movie: %+v", st)
	}
	if got := r.grab(t, g.ID); got.State != store.GrabImported {
		t.Errorf("the grab: %+v", got)
	}
	if left := treeOf(t, r.arrivals); !reflect.DeepEqual(left, []string{"A Film (1999).mkv", replaceRelease + ".mkv"}) {
		t.Errorf("the arrivals hold %v", left)
	}
	if r.released() != 1 {
		t.Errorf("released %d times, want once", r.released())
	}
}

// A replacement whose answer was lost once the catalog took its file, which
// the catalog has moved on since (retired, the title's new version
// complete), is asked about with its key before anything is copied again or
// said not replaced: the catalog's word that it replaced it ends the grab
// replaced, its file said retired, nothing copied, the download released —
// the client holding the download still, or no longer.
func TestALostAnswerIsAskedAboutBeforeAnythingIsDoneAgain(t *testing.T) {
	for _, gone := range []bool{false, true} {
		r := newReplaceRig(t)
		ctx := context.Background()
		g, err := r.pick(t)
		if err != nil {
			t.Fatal(err)
		}
		r.kat.set("lost")
		r.finished(t, g)
		if got := r.grab(t, g.ID); got.State != store.GrabDownloaded || len(r.kat.calls()) != 1 {
			t.Fatalf("gone %v: the grab with the answer lost: %+v, %d asks", gone, got, len(r.kat.calls()))
		}
		r.kat.retire(t, "item-film")
		if gone {
			if err := os.RemoveAll(filepath.Join(r.downloads, "nzbget", "complete", replaceRelease)); err != nil {
				t.Fatal(err)
			}
		}
		r.kat.set("")
		r.due(t, g)
		r.svc.importNext(ctx)
		if calls, done := r.kat.calls(), r.kat.doneCalls(); len(calls) != 1 || len(done) != 1 || done[0]["key"] != g.ID ||
			done[0]["item"] != "item-film" {
			t.Fatalf("gone %v: asked %v, and whether it was done %v; want it asked about with its key alone", gone, calls, done)
		}
		if got := r.grab(t, g.ID); got.State != store.GrabImported {
			t.Errorf("gone %v: the grab: %+v", gone, got)
		}
		st := target(t, r.svc, r.target)
		if st.State != store.TargetHeld || st.HeldItemID != "item-film" ||
			!strings.Contains(st.Detail, "its file was replaced before the catalog's answer was lost, and is deleted since") {
			t.Errorf("gone %v: the movie: %+v", gone, st)
		}
		if left := treeOf(t, r.replace); len(left) != 0 {
			t.Errorf("gone %v: copied again: %v", gone, left)
		}
		if r.released() != 1 {
			t.Errorf("gone %v: released %d times, want once", gone, r.released())
		}
	}
}

// A catalog that refuses to say what a replace asked with the key did keeps
// no key: the replacement goes on as it is, the file copied and handed over
// again, and refused as such it ends, not replaced.
func TestACatalogThatKeepsNoKeyHasTheReplacementGoOn(t *testing.T) {
	r := newReplaceRig(t)
	ctx := context.Background()
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.kat.set("lost")
	r.finished(t, g)
	r.kat.retire(t, "item-film")
	r.kat.set("refused")
	r.due(t, g)
	r.svc.importNext(ctx)
	if done := r.kat.doneCalls(); len(done) != 1 {
		t.Fatalf("asked whether it was done %d times, want once", len(done))
	}
	if got := r.grab(t, g.ID); got.State != store.GrabFailed || !strings.Contains(got.Detail, "not replaced: the catalog refused it (SOURCE_REFUSED") {
		t.Errorf("the grab: %+v; want it refused as the catalog refused the replace", got)
	}
}

// An answer of the catalog to what a replace asked with the key did that is
// no repeated one is no word that it did it: the replacement goes on as it
// is, the file copied and handed over again.
func TestAnAnswerThatIsNoRepeatedOneIsNoWordOfAReplace(t *testing.T) {
	r := newReplaceRig(t)
	ctx := context.Background()
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.kat.set("lost")
	r.finished(t, g)
	r.kat.retire(t, "item-film")
	r.kat.set("unkeyed")
	r.due(t, g)
	r.svc.importNext(ctx)
	if calls, done := r.kat.calls(), r.kat.doneCalls(); len(done) != 1 || len(calls) != 2 {
		t.Fatalf("asked %d times, and whether it was done %d; want the file handed over again after the question", len(calls),
			len(done))
	}
	if got := r.grab(t, g.ID); got.State != store.GrabImported {
		t.Errorf("the grab: %+v", got)
	}
}

// A repeated answer to a copy handed over again drops that copy: what the
// catalog did was done with an earlier attempt's, which it took.
func TestARepeatedAnswerDropsTheGrabsOwnCopy(t *testing.T) {
	r := newReplaceRig(t)
	ctx := context.Background()
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.kat.set("lost")
	r.finished(t, g)
	// a copy at the name handed over again, as an attempt stopped while it
	// copied left one
	dst := filepath.Join(r.replace, "acquire", safeName(g.ID), replaceRelease+".mkv")
	if err := os.WriteFile(dst, []byte("half a copy"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.kat.set("")
	r.due(t, g)
	r.svc.importNext(ctx)
	if calls := r.kat.calls(); len(calls) != 2 || calls[1]["path"] != dst {
		t.Fatalf("the asks: %v", calls)
	}
	if got := r.grab(t, g.ID); got.State != store.GrabImported {
		t.Errorf("the grab: %+v", got)
	}
	if left := treeOf(t, r.replace); len(left) != 0 {
		t.Errorf("the copy the catalog did not take is left: %v", left)
	}
	if !exists(filepath.Join(r.arrivals, replaceRelease+".mkv")) {
		t.Error("the file the catalog took is gone")
	}
}

// A replacement is refused before anything is spent when it is not set up,
// for a target that is not held, and for a release of a season to replace
// one episode; its download failing keeps the movie held, the release
// blocked for it; and a download the client keeps in the arrivals, where a
// scan may take it for a title of its own, replaces nothing.
func TestWhatIsNotReplacedAndWhatFailsAReplacement(t *testing.T) {
	ctx := context.Background()
	t.Run("not set up", func(t *testing.T) {
		r := newReplaceRig(t)
		r.svc.cfg.ReplaceRoot = ""
		var ng *store.NotGrabbableError
		if _, err := r.pick(t); !errors.As(err, &ng) || !strings.Contains(err.Error(), "ACQUIRE_REPLACE_ROOT") {
			t.Errorf("without the replace folder: %v", err)
		}
		if len(r.gw.added()) != 0 {
			t.Error("a refused replacement reached the gateway")
		}
	})
	t.Run("not held", func(t *testing.T) {
		r := newReplaceRig(t)
		if _, err := r.svc.st.ClearHolding(ctx, "item-film"); err != nil {
			t.Fatal(err)
		}
		var ng *store.NotGrabbableError
		if _, err := r.pick(t); !errors.As(err, &ng) || !strings.Contains(err.Error(), "it is wanted, not held") {
			t.Errorf("a wanted movie: %v", err)
		}
	})
	t.Run("a season for an episode", func(t *testing.T) {
		r := newReplaceRig(t)
		r.src.offer("Show.Name.S01.1080p.BluRay.x265-G")
		_, eps := track(t, r.svc, 4711, "Show Name", 2, true)
		if err := r.svc.st.HoldTarget(ctx, store.Hold{TargetID: eps[0].ID, ItemID: "ep-1", Source: "derived"}); err != nil {
			t.Fatal(err)
		}
		cands, err := r.svc.SearchTarget(ctx, eps[0].ID)
		if err != nil || len(cands) == 0 {
			t.Fatalf("search: %v %v", cands, err)
		}
		var ng *store.NotGrabbableError
		if _, err := r.svc.ReplaceTargetCandidate(ctx, eps[0].ID, cands[0]); !errors.As(err, &ng) ||
			!strings.Contains(err.Error(), "is replaced by a release of that one episode") {
			t.Errorf("a season pack: %v", err)
		}
	})
	t.Run("the download failed", func(t *testing.T) {
		r := newReplaceRig(t)
		g, err := r.pick(t)
		if err != nil {
			t.Fatal(err)
		}
		if err := r.svc.OnFailed(ctx, events.DownloadEvent{Adapter: g.Adapter, ClientID: g.ClientJobID, WantedID: g.ID,
			Error: "par repair failed"}); err != nil {
			t.Fatal(err)
		}
		st := target(t, r.svc, r.target)
		if st.State != store.TargetHeld || st.HeldItemID != "item-film" || st.GrabFailures != 0 ||
			st.Detail != "held as item item-film; its file was not replaced: the download failed (par repair failed), that release "+
				"blocked for it; the library keeps the file it has" {
			t.Errorf("the movie: %+v", st)
		}
		if got := r.grab(t, g.ID); got.State != store.GrabFailed {
			t.Errorf("the grab: %+v", got)
		}
		cands, _ := r.svc.SearchTarget(ctx, r.target)
		if len(cands) != 1 || !cands[0].Rejected || !strings.Contains(cands[0].Reason, "blocked for this target") {
			t.Errorf("the failed release is not blocked for it: %+v", cands)
		}
	})
	t.Run("the add's answer lost", func(t *testing.T) {
		r := newReplaceRig(t)
		r.gw.mu.Lock()
		r.gw.addDrop = true
		r.gw.mu.Unlock()
		if _, err := r.pick(t); err == nil {
			t.Fatal("a pick whose add's answer was lost answered a grab")
		}
		grabs, err := r.svc.st.GrabsOf(ctx, r.target, 10)
		if err != nil || len(grabs) != 1 || grabs[0].State != store.GrabPending || grabs[0].ReplacesItemID != "item-film" {
			t.Fatalf("the replacement's grab: %+v %v", grabs, err)
		}
		st := target(t, r.svc, r.target)
		if st.State != store.TargetHeld || st.HeldItemID != "item-film" ||
			!strings.HasPrefix(st.Detail, "held as item item-film; its file is being replaced: handed to the gateway, but its answer was lost") {
			t.Errorf("the movie: %+v", st)
		}
		r.gw.mu.Lock()
		r.gw.addDrop = false
		r.gw.mu.Unlock()
		var ng *store.NotGrabbableError
		if _, err := r.pick(t); !errors.As(err, &ng) || !strings.Contains(err.Error(), "another replacement of its file is under way") {
			t.Errorf("a second replacement while the first's answer is lost: %v", err)
		}
	})
	t.Run("a download in the arrivals", func(t *testing.T) {
		r := newReplaceRig(t)
		g, err := r.pick(t)
		if err != nil {
			t.Fatal(err)
		}
		r.svc.cfg.ArrivalsRoot = r.downloads // the client downloads into the arrivals
		r.finished(t, g)
		if len(r.kat.calls()) != 0 || r.kat.ingests != 0 {
			t.Errorf("the catalog was asked: %v, ingests %d", r.kat.calls(), r.kat.ingests)
		}
		if got := r.grab(t, g.ID); got.State != store.GrabFailed || !strings.Contains(got.Detail, "lies in the arrivals, where a scan takes it") {
			t.Errorf("the grab: %+v", got)
		}
		if st := target(t, r.svc, r.target); st.State != store.TargetHeld || st.HeldItemID != "item-film" {
			t.Errorf("the movie: %+v", st)
		}
	})
	t.Run("the library lost it meanwhile", func(t *testing.T) {
		r := newReplaceRig(t)
		g, err := r.pick(t)
		if err != nil {
			t.Fatal(err)
		}
		_ = r.svc.OnRemoved(ctx, events.ItemEvent{ItemID: "item-film"})
		r.finished(t, g)
		if len(r.kat.calls()) != 0 || r.kat.ingests != 0 {
			t.Errorf("the catalog was asked: %v, ingests %d", r.kat.calls(), r.kat.ingests)
		}
		if got := r.grab(t, g.ID); got.State != store.GrabFailed ||
			!strings.Contains(got.Detail, "the library no longer holds it as item item-film (it is wanted now)") {
			t.Errorf("the grab: %+v", got)
		}
		if left := treeOf(t, r.replace); len(left) != 0 {
			t.Errorf("a copy was made: %v", left)
		}
	})
}

// An old file the catalog keeps — one outside the arrivals, which it deletes
// files under alone — is said so: the movie and the grab say the old file was
// kept, and the grab's file holds the catalog's reason.
func TestAnOldFileTheCatalogKeepsIsSaid(t *testing.T) {
	r := newReplaceRig(t)
	g, err := r.pick(t)
	if err != nil {
		t.Fatal(err)
	}
	r.kat.set("keep")
	r.finished(t, g)
	st := target(t, r.svc, r.target)
	if st.State != store.TargetHeld || !strings.Contains(st.Detail, "the old file kept, as the catalog says on the grab's file") {
		t.Errorf("the movie: %+v", st)
	}
	files, _ := r.svc.st.GrabFiles(context.Background(), g.ID)
	if len(files) != 1 || !strings.Contains(files[0].Detail, "the old file is kept: it is not under the media root") {
		t.Errorf("the grab's file: %+v", files)
	}
	if !exists(r.old) {
		t.Error("the kept old file went")
	}
}

// supersededSummary is the grab's and the movie's line of a replace whose
// old file the catalog keeps superseded.
const supersededSummary = "its file replaced with " + replaceRelease + ".mkv; the old file kept until the new version is verified, " +
	"then retired through the library's trash; encoding it again"

// The catalog's answer for another item than the one asked, or of a file
// that is not on disk, is kept for someone to look at: the grab fails saying
// so, the movie says it, and nothing is released in the client.
func TestAnAnswerThatDoesNotHoldReleasesNothing(t *testing.T) {
	for _, tc := range []struct{ mode, says string }{
		{"other", "the catalog answered for item item-other, and item item-film was asked"},
		{"nofile", "which is not there"},
	} {
		t.Run(tc.mode, func(t *testing.T) {
			r := newReplaceRig(t)
			g, err := r.pick(t)
			if err != nil {
				t.Fatal(err)
			}
			r.kat.set(tc.mode)
			r.finished(t, g)
			if got := r.grab(t, g.ID); got.State != store.GrabFailed || !strings.Contains(got.Detail, tc.says) {
				t.Errorf("the grab: %+v", got)
			}
			if im := r.importOf(t, "nzbget", g.ClientJobID); im.State != store.ImportFailed || !strings.HasPrefix(im.Detail, "kept in the client: ") {
				t.Errorf("the import: %+v", im)
			}
			if st := target(t, r.svc, r.target); st.State != store.TargetHeld || !strings.Contains(st.Detail, tc.says) {
				t.Errorf("the movie: %+v", st)
			}
			if r.released() != 0 {
				t.Errorf("released %d times, want none", r.released())
			}
		})
	}
}

// A replacement whose grab was picked while replacing was set up here, and
// that is no longer — ACQUIRE_REPLACE_ROOT unset by a restart, or no absolute
// path —, ends at its next turn: the grab fails saying why, the copy an
// earlier attempt handed over goes with its folder, the client keeps the
// download. A pick is refused while the root is no absolute path.
func TestAReplacementNoLongerSetUpEnds(t *testing.T) {
	for _, root := range []string{"", "relative/replace"} {
		r := newReplaceRig(t)
		ctx := context.Background()
		g, err := r.pick(t)
		if err != nil {
			t.Fatal(err)
		}
		r.kat.set("busy")
		r.finished(t, g)
		copyPath := filepath.Join(r.replace, "acquire", g.ID, replaceRelease+".mkv")
		if !exists(copyPath) {
			t.Fatalf("the copy is not kept while it waits: %v", treeOf(t, r.replace))
		}
		r.svc.cfg.ReplaceRoot = root
		r.due(t, g)
		if !r.svc.importNext(ctx) {
			t.Fatal("the replacement was not taken up once due")
		}
		if n := len(r.kat.calls()); n != 1 {
			t.Errorf("root %q: the catalog was asked %d times, want once", root, n)
		}
		if got := r.grab(t, g.ID); got.State != store.GrabFailed || !strings.Contains(got.Detail, "ACQUIRE_REPLACE_ROOT") {
			t.Errorf("root %q: the grab: %+v", root, got)
		}
		if exists(copyPath) || exists(filepath.Dir(copyPath)) {
			t.Errorf("root %q: the copy stays: %v", root, treeOf(t, r.replace))
		}
		if r.released() != 0 || r.kat.fileOf("item-film") != r.old {
			t.Errorf("root %q: released %d, the title's file %s", root, r.released(), r.kat.fileOf("item-film"))
		}
		if root != "" {
			var ng *store.NotGrabbableError
			if _, err := r.pick(t); !errors.As(err, &ng) || !strings.Contains(err.Error(), "no absolute path") {
				t.Errorf("a pick with a relative root: %v", err)
			}
		}
	}
}

// A replacement the catalog keeps waiting — busy, or out of reach — is given
// up three days after its download finished: the grab fails saying how long
// and why, its copy goes, and the client keeps the download for its own
// cleanup.
func TestAReplacementWaitingThreeDaysEnds(t *testing.T) {
	for _, mode := range []string{"busy", "down"} {
		t.Run(mode, func(t *testing.T) {
			r := newReplaceRig(t)
			ctx := context.Background()
			g, err := r.pick(t)
			if err != nil {
				t.Fatal(err)
			}
			r.kat.set(mode)
			r.finished(t, g)
			copyPath := filepath.Join(r.replace, "acquire", g.ID, replaceRelease+".mkv")
			if got := r.grab(t, g.ID); got.State != store.GrabDownloaded || !exists(copyPath) {
				t.Fatalf("the grab while it waits: %+v", got)
			}
			appSQL(t, `UPDATE imports SET created_at = now() - interval '73 hours' WHERE adapter = 'nzbget' AND client_job_id = $1`,
				g.ClientJobID)
			r.due(t, g)
			r.svc.importNext(ctx)
			got := r.grab(t, g.ID)
			if got.State != store.GrabFailed || !strings.Contains(got.Detail, "the catalog kept it waiting 72h0m0s after its download finished") {
				t.Errorf("the grab after three days: %+v", got)
			}
			if im := r.importOf(t, "nzbget", g.ClientJobID); im.State != store.ImportFailed || !strings.HasPrefix(im.Detail, "kept in the client: ") {
				t.Errorf("the import: %+v", im)
			}
			if exists(copyPath) {
				t.Errorf("the copy stays: %v", treeOf(t, r.replace))
			}
			if r.released() != 0 || r.kat.fileOf("item-film") != r.old {
				t.Errorf("released %d, the title's file %s", r.released(), r.kat.fileOf("item-film"))
			}
			if st := target(t, r.svc, r.target); st.State != store.TargetHeld || st.HeldItemID != "item-film" {
				t.Errorf("the movie: %+v", st)
			}
		})
	}
}

// A release that replaces a held title's file needs twice its size on the
// media storage, its copy and its new package while the old original is
// kept: one the media storage holds once, not twice, is refused, saying so,
// while a plain grab of it would be admitted.
func TestAReplacementCountsTwiceOnTheMediaStorage(t *testing.T) {
	r := newReplaceRig(t)
	ctx := context.Background()
	if _, err := r.svc.SaveSearchSettings(ctx, SearchSettings{PreferProtocol: "usenet", StorageFloorGB: 0, MaxConcurrentGrabs: 3}, 0,
		"test"); err != nil {
		t.Fatal(err)
	}
	r.svc.freeSpace = func(path string) (int64, error) {
		if path == r.svc.cfg.ArrivalsRoot {
			return 60 << 30, nil // the release (8 GB) and the headroom (50 GB), not twice the release
		}
		return 1 << 40, nil
	}
	if _, err := r.pick(t); err == nil || !strings.Contains(err.Error(), "a replacement counts twice its 8.0 GB") {
		t.Fatalf("a replacement the media storage holds once: %v", err)
	}
	if len(r.gw.added()) != 0 {
		t.Error("a refused replacement reached the gateway")
	}
	c, err := r.svc.resolveClient(ctx, "", "usenet")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.svc.AdmitGrab(ctx, c, 8<<30, "usenet"); err != nil {
		t.Errorf("a plain grab of it: %v", err)
	}
	r.svc.freeSpace = func(string) (int64, error) { return 1 << 40, nil }
	if _, err := r.pick(t); err != nil {
		t.Errorf("a replacement with room for it: %v", err)
	}
}

// dropCopies deletes the copies under the grab's own replace folder alone:
// another grab's copy, whatever lies in the arrivals — the grab's own folder
// there too, as the library may play it — and a file the client keeps stay,
// whatever the grab's files list.
func TestDropCopiesTouchesTheGrabsOwnReplaceFolderAlone(t *testing.T) {
	r := newReplaceRig(t)
	own := filepath.Join(r.replace, "acquire", "tg_own", "Own.mkv")
	other := filepath.Join(r.replace, "acquire", "tg_other", "Other.mkv")
	ownArrival := filepath.Join(r.arrivals, "acquire", "tg_own", "Arrival.mkv")
	client := filepath.Join(r.downloads, "nzbget", "complete", "Kept.mkv")
	for _, p := range []string{own, other, ownArrival, client} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	r.svc.dropCopies(context.Background(), "tg_own", []string{own, other, ownArrival, client, r.old, filepath.Join(r.replace, "acquire", "tg_own")})
	for _, gone := range []string{own, filepath.Dir(own)} {
		if exists(gone) {
			t.Errorf("%s stays", gone)
		}
	}
	for _, kept := range []string{other, ownArrival, client, r.old} {
		if !exists(kept) {
			t.Errorf("%s went", kept)
		}
	}
	// A replace folder set to the arrivals themselves is the arrivals.
	r.svc.cfg.ReplaceRoot = r.arrivals
	r.svc.dropCopies(context.Background(), "tg_own", []string{ownArrival})
	if !exists(ownArrival) {
		t.Errorf("%s went", ownArrival)
	}
}

// dropOwnCopy deletes a replacement's copy where it lies only while that is
// the grab's own — in a folder acquire/<grab>/, an absolute path outside the
// arrivals —, and its folder once empty: another grab's copy, a copy in the
// arrivals' folder of the grab, a relative path and the library's file stay.
func TestDropOwnCopyTouchesTheGrabsOwnCopyAlone(t *testing.T) {
	r := newReplaceRig(t)
	g := store.TargetGrab{ID: "tg_own"}
	own := filepath.Join(r.replace, "acquire", "tg_own", "Own.mkv")
	other := filepath.Join(r.replace, "acquire", "tg_other", "Other.mkv")
	inArrivals := filepath.Join(r.arrivals, "acquire", "tg_own", "Arrival.mkv")
	for _, p := range []string{own, other, inArrivals} {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, p := range []string{other, inArrivals, r.old, "acquire/tg_own/Own.mkv", ""} {
		r.svc.dropOwnCopy(context.Background(), g, p)
	}
	for _, kept := range []string{other, inArrivals, r.old, own} {
		if !exists(kept) {
			t.Errorf("%s went", kept)
		}
	}
	r.svc.dropOwnCopy(context.Background(), g, own)
	if exists(own) || exists(filepath.Dir(own)) {
		t.Errorf("the grab's own copy stays: %v", treeOf(t, r.replace))
	}
}

// A replace root that is no absolute path names no folder of acquire's: the
// grab's folder under it, as the working directory would read it, is neither
// pruned nor emptied.
func TestARelativeReplaceRootTouchesNothing(t *testing.T) {
	r := newReplaceRig(t)
	t.Chdir(t.TempDir())
	copyPath := filepath.Join("relative", "replace", "acquire", "tg_x", "Copy.mkv")
	if err := os.MkdirAll(filepath.Dir(copyPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copyPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.svc.cfg.ReplaceRoot = filepath.Join("relative", "replace")
	r.svc.dropCopies(context.Background(), "tg_x", []string{copyPath})
	r.svc.pruneReplaceFolder(context.Background(), "tg_x", "")
	if !exists(copyPath) {
		t.Error("a copy under a relative replace root went")
	}
	if err := os.Remove(copyPath); err != nil {
		t.Fatal(err)
	}
	r.svc.pruneReplaceFolder(context.Background(), "tg_x", "")
	if !exists(filepath.Dir(copyPath)) {
		t.Error("a folder under a relative replace root was pruned")
	}
}
