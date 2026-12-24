package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/events"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// ── copy-on-import, end to end over a real database ────────────────────────

// fakeCatalog is katalog-manager's ingest: it records the paths it is handed
// and fails the first failFirst hand-overs with 503.
type fakeCatalog struct {
	mu        sync.Mutex
	paths     []string
	failFirst int
	// failWith is the status the failing hand-overs answer; 503 when 0.
	failWith int
}

func (f *fakeCatalog) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		var req katalog.IngestRequest
		if r.URL.Path != "/api/ingest" || json.NewDecoder(r.Body).Decode(&req) != nil {
			http.NotFound(w, r)
			return
		}
		if f.failFirst > 0 {
			f.failFirst--
			code := f.failWith
			if code == 0 {
				code = http.StatusServiceUnavailable
			}
			http.Error(w, "busy", code)
			return
		}
		f.paths = append(f.paths, req.Path)
		_ = json.NewEncoder(w).Encode(katalog.IngestResult{ItemID: "item-1", Created: true})
	}))
	t.Cleanup(srv.Close)
	return srv
}

// fakeClients answers NZBGet's JSON-RPC and qBittorrent's WebUI API, and
// records what acquire asked of them. history is NZBGet's: the folder of each
// download it keeps a record of, by its id.
type fakeClients struct {
	mu        sync.Mutex
	editqueue [][]any
	history   map[int]string
	state     string // the torrent's state
	deleted   []string
	// login is how the client for torrents answers a sign-in: 0 as before
	// 5.2.0 (200 "Ok."), else with that status and no body — 204 as 5.2.0
	// and later answer one that worked, 401 one turned down.
	login int
}

// keeps makes NZBGet keep a record of job id: a finished download, in dir as
// NZBGet reports it.
func (f *fakeClients) keeps(id, dir string) {
	n, _ := strconv.Atoi(id)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.history == nil {
		f.history = map[int]string{}
	}
	f.history[n] = dir
}

func (f *fakeClients) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case "/jsonrpc":
			var body struct {
				Method string `json:"method"`
				Params []any  `json:"params"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Method == "history" {
				records := []map[string]any{}
				for id, dir := range f.history {
					records = append(records, map[string]any{"NZBID": id, "Name": filepath.Base(dir), "DestDir": dir, "Status": "SUCCESS/ALL"})
				}
				_ = json.NewEncoder(w).Encode(map[string]any{"result": records})
				return
			}
			f.editqueue = append(f.editqueue, body.Params)
			_ = json.NewEncoder(w).Encode(map[string]any{"result": true})
		case "/api/v2/auth/login":
			if f.login >= 300 {
				w.WriteHeader(f.login)
				return
			}
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "s", Path: "/"})
			if f.login != 0 {
				w.WriteHeader(f.login)
				return
			}
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			_ = json.NewEncoder(w).Encode([]map[string]string{{"hash": "abc", "state": f.state}})
		case "/api/v2/torrents/delete":
			_ = r.ParseForm()
			f.deleted = append(f.deleted, r.Form.Get("hashes")+" deleteFiles="+r.Form.Get("deleteFiles"))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

type importRig struct {
	svc       *Service
	catalog   *fakeCatalog
	clients   *fakeClients
	downloads string // the downloads volume as acquire sees it
	arrivals  string
}

// newImportRig is a service whose imports are copies, with the deployment's
// two clients declared on a downloads volume in a temporary folder.
func newImportRig(t *testing.T) *importRig {
	t.Helper()
	rig := &importRig{catalog: &fakeCatalog{}, clients: &fakeClients{state: "uploading"}}
	rig.svc = e2eService(t, &fakeGateway{}, testBox(t))
	rig.svc.kc = katalog.New(rig.catalog.server(t).URL, "", nil)
	root := t.TempDir()
	rig.downloads, rig.arrivals = filepath.Join(root, "downloads"), filepath.Join(root, "arrivals")
	if err := os.MkdirAll(rig.arrivals, 0o755); err != nil {
		t.Fatal(err)
	}
	rig.svc.cfg.ArrivalsRoot = rig.arrivals
	url := rig.clients.server(t).URL
	declared := make([]map[string]any, 0, 2)
	for _, c := range []map[string]any{chartQB("pw"), chartNZB("pw")} {
		c["baseUrl"] = url
		c["localPath"] = filepath.Join(rig.downloads, c["id"].(string), "complete")
		c["remotePath"] = "/downloads/complete"
		declared = append(declared, c)
	}
	rig.svc.cfg.ManagedClients, rig.svc.cfg.ManagedClientsSet = declaration(t, declared...), true
	if res, err := rig.svc.ApplyManagedClients(context.Background()); err != nil || len(res.Created) != 2 {
		t.Fatalf("clients: %+v %v", res, err)
	}
	return rig
}

// finished puts a finished download on the downloads volume (files relative
// to the client's complete folder) and announces it as the gateway would.
func (rig *importRig) finished(t *testing.T, client, job string, files map[string]string, reported string) store.Wanted {
	t.Helper()
	ctx := context.Background()
	for name, body := range files {
		p := filepath.Join(rig.downloads, client, "complete", name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	w, _, err := rig.svc.Request(ctx, store.Wanted{Title: "Film", Year: 2020, MediaType: "movie"}, asAdmin("user"))
	if err != nil {
		t.Fatal(err)
	}
	if client == "nzbget" {
		rig.clients.keeps(job, "/downloads/complete/"+reported)
	}
	if err := rig.svc.OnCompleted(ctx, events.DownloadEvent{
		Adapter: client, ClientID: job, WantedID: w.ID, Files: []string{"/downloads/complete/" + reported},
	}); err != nil {
		t.Fatal(err)
	}
	return w
}

func (rig *importRig) wanted(t *testing.T, id string) store.Wanted {
	t.Helper()
	w, err := rig.svc.st.GetWanted(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func (rig *importRig) importOf(t *testing.T, client, job string) store.Import {
	t.Helper()
	im, err := rig.svc.st.GetImport(context.Background(), client, job)
	if err != nil {
		t.Fatal(err)
	}
	return im
}

// due makes an import due now, as if its wait had run out.
func (rig *importRig) due(t *testing.T, client, job string) {
	t.Helper()
	im := rig.importOf(t, client, job)
	im.NextAt = time.Now().Add(-time.Second)
	if err := rig.svc.st.SaveImport(context.Background(), im); err != nil {
		t.Fatal(err)
	}
}

func treeOf(t *testing.T, root string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			rel, _ := filepath.Rel(root, p)
			out = append(out, rel)
		}
		return nil
	})
	sort.Strings(out)
	return out
}

// An NZB download: copied with its subtitles (and nothing else), handed to the
// catalog at the copy's path, then released in NZBGet. Its own files stay.
func TestImportCopiesHandsOverAndReleasesAnNZB(t *testing.T) {
	rig := newImportRig(t)
	ctx := context.Background()
	files := map[string]string{
		"acquire/Film.2020/Film.2020.mkv":    "the film",
		"acquire/Film.2020/Film.2020.en.srt": "subtitles",
		"acquire/Film.2020/Film.2020.nfo":    "info",
		"acquire/Film.2020/sample.mkv":       "x",
	}
	w := rig.finished(t, "nzbget", "42", files, "acquire/Film.2020")
	if got := rig.wanted(t, w.ID); got.Status != "downloading" || !strings.Contains(got.Detail, "copying into the library") {
		t.Fatalf("after completion: %s %q", got.Status, got.Detail)
	}
	if len(rig.catalog.paths) != 0 {
		t.Fatal("handed over before it was copied")
	}

	if !rig.svc.importNext(ctx) {
		t.Fatal("no import was due")
	}
	dir := filepath.Join("acquire", w.ID, "nzbget-42")
	if got := treeOf(t, rig.arrivals); !reflect.DeepEqual(got, []string{filepath.Join(dir, "Film.2020.en.srt"), filepath.Join(dir, "Film.2020.mkv")}) {
		t.Fatalf("arrivals: %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(rig.arrivals, dir, "Film.2020.mkv")); string(b) != "the film" {
		t.Errorf("the copy holds %q", b)
	}
	if want := filepath.Join(rig.arrivals, dir, "Film.2020.mkv"); !reflect.DeepEqual(rig.catalog.paths, []string{want}) {
		t.Errorf("handed over %v, want %s", rig.catalog.paths, want)
	}
	if got := rig.wanted(t, w.ID); got.Status != "packaging" || got.ItemID != "item-1" {
		t.Errorf("after the hand-over: %s %q item %q", got.Status, got.Detail, got.ItemID)
	}
	if len(rig.clients.editqueue) != 1 || !reflect.DeepEqual(rig.clients.editqueue[0], []any{"HistorySetParameter", float64(0), "acquire:release=yes", []any{float64(42)}}) {
		t.Errorf("nzbget was asked %v", rig.clients.editqueue)
	}
	if im := rig.importOf(t, "nzbget", "42"); im.State != store.ImportDone {
		t.Errorf("import %s: %s", im.State, im.Detail)
	}
	if got := treeOf(t, filepath.Join(rig.downloads, "nzbget")); len(got) != len(files) {
		t.Errorf("acquire touched the client's files: %v", got)
	}
	if rig.svc.importNext(ctx) {
		t.Error("work was left after the release")
	}
}

// A copy that fails leaves the download where it is and is tried again; a
// hand-over the catalog cannot take yet is retried without copying again.
func TestImportRetriesAFailedCopyAndHandOver(t *testing.T) {
	rig := newImportRig(t)
	ctx := context.Background()
	if err := os.Chmod(rig.arrivals, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(rig.arrivals, 0o755) })
	w := rig.finished(t, "nzbget", "7", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")

	rig.svc.importNext(ctx)
	im := rig.importOf(t, "nzbget", "7")
	if im.State != store.ImportPending || im.Attempts != 1 || !strings.Contains(im.Detail, "copying into the library failed") ||
		time.Until(im.NextAt) < 50*time.Second {
		t.Fatalf("after a failed copy: %+v", im)
	}
	if got := rig.wanted(t, w.ID); got.Status != "downloading" || !strings.Contains(got.Detail, "trying again in 1m0s") {
		t.Errorf("the request says %s %q", got.Status, got.Detail)
	}
	if got := treeOf(t, rig.arrivals); len(got) != 0 {
		t.Errorf("a failed copy left %v", got)
	}
	if b, err := os.ReadFile(filepath.Join(rig.downloads, "nzbget", "complete", "Film.2020.mkv")); err != nil || string(b) != "the film" {
		t.Fatal("the download was touched")
	}
	if rig.svc.importNext(ctx) {
		t.Error("retried before its wait ran out")
	}

	if err := os.Chmod(rig.arrivals, 0o755); err != nil {
		t.Fatal(err)
	}
	rig.catalog.failFirst = 1
	rig.due(t, "nzbget", "7")
	rig.svc.importNext(ctx)
	im = rig.importOf(t, "nzbget", "7")
	// The catalog not answering (503) may get better: it counts no try.
	if im.State != store.ImportPending || im.Attempts != 1 || !strings.Contains(im.Detail, "hand-over") || im.Arrival == "" {
		t.Fatalf("after a failed hand-over: %+v", im)
	}
	copied, _ := os.Stat(im.Arrival)
	rig.due(t, "nzbget", "7")
	rig.svc.importNext(ctx)
	if im := rig.importOf(t, "nzbget", "7"); im.State != store.ImportDone || len(rig.catalog.paths) != 1 {
		t.Fatalf("after the retry: %+v, handed over %v", im, rig.catalog.paths)
	}
	if again, _ := os.Stat(rig.catalog.paths[0]); !os.SameFile(copied, again) {
		t.Error("the good copy was written again")
	}
}

// A torrent seeds on after its import and is removed, with its data, through
// qBittorrent's API once it stopped at its goal.
func TestImportReleasesATorrentAtItsGoal(t *testing.T) {
	rig := newImportRig(t)
	ctx := context.Background()
	w := rig.finished(t, "qbittorrent", "dlg-1", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")

	rig.svc.importNext(ctx) // copied and handed over
	if got := rig.wanted(t, w.ID); got.Status != "packaging" {
		t.Fatalf("after the hand-over: %s %q", got.Status, got.Detail)
	}
	if im := rig.importOf(t, "qbittorrent", "dlg-1"); im.State != store.ImportImported {
		t.Fatalf("import %+v", im)
	}
	rig.svc.importNext(ctx) // still seeding
	im := rig.importOf(t, "qbittorrent", "dlg-1")
	if im.State != store.ImportImported || !strings.Contains(im.Detail, "seeding") || time.Until(im.NextAt) < 9*time.Minute || len(rig.clients.deleted) != 0 {
		t.Fatalf("while seeding: %+v, deleted %v", im, rig.clients.deleted)
	}

	rig.clients.state = "stoppedUP"
	rig.due(t, "qbittorrent", "dlg-1")
	rig.svc.importNext(ctx)
	if !reflect.DeepEqual(rig.clients.deleted, []string{"abc deleteFiles=true"}) {
		t.Errorf("qbittorrent was asked to delete %v", rig.clients.deleted)
	}
	if im := rig.importOf(t, "qbittorrent", "dlg-1"); im.State != store.ImportDone {
		t.Errorf("import %+v", im)
	}
	if _, err := os.Stat(filepath.Join(rig.downloads, "qbittorrent", "complete", "Film.2020.mkv")); err != nil {
		t.Error("acquire deleted the torrent's file itself")
	}
}

// ── the space guard ────────────────────────────────────────────────────────

func TestDownloadsVolumeGuard(t *testing.T) {
	const gb = int64(1) << 30
	s := &Service{freeSpace: func(string) (int64, error) { return 100 * gb, nil }}
	s.cfg.ArrivalsRoot, s.cfg.DownloadsReserveBytes = "/arrivals", 30*gb
	managed := store.DownloadClient{ID: "nzbget", Managed: true, LocalPath: "/downloads/nzbget/complete"}

	cases := []struct {
		protocol string
		size     int64
		admit    bool
		says     string
	}{
		{"usenet", 35 * gb, true, ""}, // 2 × 35 + 30 = 100
		{"usenet", 36 * gb, false, "this NZB needs 102.0 GB on the downloads volume (twice its 36.0 GB"},
		{"torrent", 70 * gb, true, ""}, // 70 + 30 = 100
		{"torrent", 71 * gb, false, "this release needs 101.0 GB on the downloads volume (its 71.0 GB and the 30.0 GB reserve) and 100.0 GB is free"},
		{"torrent", 0, true, ""},
	}
	for _, c := range cases {
		err := s.admitDownloadsVolume(managed, c.size, c.protocol)
		var room noRoom
		if (err == nil) != c.admit || (!c.admit && (!errors.As(err, &room) || !strings.Contains(err.Error(), c.says))) {
			t.Errorf("%s %d GB: %v", c.protocol, c.size/gb, err)
		}
	}
	s.freeSpace = func(string) (int64, error) { return 10 * gb, nil }
	if err := s.admitDownloadsVolume(managed, 0, "torrent"); err == nil || !strings.Contains(err.Error(), "keeps a 30.0 GB reserve and has 10.0 GB free") {
		t.Errorf("below the reserve: %v", err)
	}
	s.freeSpace = func(string) (int64, error) { return 0, errors.New("not mounted") }
	if err := s.admitDownloadsVolume(managed, gb, "torrent"); err == nil || errors.As(err, new(noRoom)) {
		t.Errorf("an unreadable volume must refuse outright, not wait: %v", err)
	}
	if !s.onDownloadsVolume(managed) || s.onDownloadsVolume(store.DownloadClient{ID: "external"}) {
		t.Error("only the deployment's clients work on the downloads volume")
	}
}

// A release the downloads volume cannot take waits: the request keeps its
// state and says why.
func TestARequestSaysWhyItsReleaseWaits(t *testing.T) {
	rig := newImportRig(t)
	ctx := context.Background()
	rig.svc.cfg.DownloadsReserveBytes = 1 << 50 // more than any test disk has free
	if err := os.MkdirAll(filepath.Join(rig.downloads, "qbittorrent", "complete"), 0o755); err != nil {
		t.Fatal(err)
	}
	w, _, err := rig.svc.Request(ctx, store.Wanted{Title: "Film", MediaType: "movie"}, asAdmin("user"))
	if err != nil {
		t.Fatal(err)
	}
	err = rig.svc.Grab(ctx, w.ID, "magnet:?xt=urn:btih:abc", "qbittorrent")
	if err == nil || !strings.Contains(err.Error(), "waiting for room") {
		t.Fatalf("grab: %v", err)
	}
	if got := rig.wanted(t, w.ID); got.Status != "pending" || !strings.Contains(got.Detail, "waiting for room") {
		t.Errorf("the request: %s %q", got.Status, got.Detail)
	}
}

// laedeli/acquire#28: the client for torrents from 5.2.0 on answers a
// sign-in that worked with 204 and no body. The torrent is released at its
// goal as before. A client that keeps refusing the sign-in is asked
// releaseTries times, then the import is given up on, saying so in its
// record and in the history an admin reads.
func TestImportReleasesWithTheNewSignInAndGivesUpOnARefusal(t *testing.T) {
	ctx := context.Background()
	rig := newImportRig(t)
	rig.clients.login, rig.clients.state = http.StatusNoContent, "stoppedUP"
	rig.finished(t, "qbittorrent", "dlg-1", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
	rig.svc.importNext(ctx) // copied and handed over
	rig.due(t, "qbittorrent", "dlg-1")
	rig.svc.importNext(ctx) // released
	if im := rig.importOf(t, "qbittorrent", "dlg-1"); im.State != store.ImportDone || !reflect.DeepEqual(rig.clients.deleted, []string{"abc deleteFiles=true"}) {
		t.Fatalf("with the new sign-in: %+v, deleted %v", im, rig.clients.deleted)
	}

	refused := newImportRig(t)
	refused.clients.login, refused.clients.state = http.StatusUnauthorized, "stoppedUP"
	w := refused.finished(t, "qbittorrent", "dlg-2", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
	refused.svc.importNext(ctx) // copied and handed over
	for i := 1; i < releaseTries; i++ {
		refused.due(t, "qbittorrent", "dlg-2")
		refused.svc.importNext(ctx)
		if im := refused.importOf(t, "qbittorrent", "dlg-2"); im.State != store.ImportImported || im.Attempts != i ||
			!strings.Contains(im.Detail, "login refused (HTTP 401)") {
			t.Fatalf("try %d: %+v", i, im)
		}
	}
	refused.due(t, "qbittorrent", "dlg-2")
	refused.svc.importNext(ctx)
	im := refused.importOf(t, "qbittorrent", "dlg-2")
	if im.State != store.ImportDone || !strings.Contains(im.Detail, "acquire stopped asking") || !strings.Contains(im.Detail, "by hand") {
		t.Fatalf("after %d tries: %+v", releaseTries, im)
	}
	if !im.NextAt.Before(time.Now().Add(time.Second)) || len(refused.clients.deleted) != 0 {
		t.Errorf("given up: %+v, deleted %v", im, refused.clients.deleted)
	}
	hist, err := refused.svc.st.RecentHistory(ctx, 20)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, h := range hist {
		if r, _ := h["reason"].(string); h["kind"] == "not released" && h["subject"] == w.ID && strings.Contains(r, "by hand") {
			found = true
		}
	}
	if !found {
		t.Errorf("the history says nothing of it: %+v", hist)
	}
	if d, err := refused.svc.st.GetDownload(ctx, "qbittorrent", "dlg-2"); err != nil || !strings.Contains(d.Error, "not released") {
		t.Errorf("the console's downloads row: %+v %v", d, err)
	}

	// A client that can't be reached, or answers 5xx, counts no try: it is
	// asked again for as long as it takes, the gaps growing.
	down := newImportRig(t)
	down.clients.login, down.clients.state = http.StatusBadGateway, "stoppedUP"
	down.finished(t, "qbittorrent", "dlg-3", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
	down.svc.importNext(ctx) // copied and handed over
	appSQL(t, `UPDATE imports SET created_at = now() - interval '2 days' WHERE client_job_id = 'dlg-3'`)
	for i := 0; i < 3*releaseTries; i++ {
		down.due(t, "qbittorrent", "dlg-3")
		down.svc.importNext(ctx)
	}
	im = down.importOf(t, "qbittorrent", "dlg-3")
	if im.State != store.ImportImported || im.Attempts != 0 || time.Until(im.NextAt) < 5*time.Hour {
		t.Errorf("a client that can't be reached, asked %d times: %+v", 3*releaseTries, im)
	}
	if got := releasePause(time.Minute); got != time.Minute {
		t.Errorf("the first gap: %s", got)
	}
}

// laedeli/acquire#35: a hand-over that keeps failing in a way trying again
// won't change — the catalog failing in itself — is tried stepTries times,
// then stopped: the import, the request, the download's row and the history
// say why. An admin starts it again, and it goes through once the catalog
// takes it; one not stopped, or no import, is not started.
func TestAnImportThatKeepsFailingStops35(t *testing.T) {
	ctx := context.Background()
	rig := newImportRig(t)
	rig.catalog.failFirst, rig.catalog.failWith = 1000, http.StatusInternalServerError
	w := rig.finished(t, "nzbget", "7", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
	for i := 1; i < stepTries; i++ {
		rig.svc.importNext(ctx)
		if im := rig.importOf(t, "nzbget", "7"); im.State != store.ImportPending || im.Attempts != i || !strings.Contains(im.Detail, "ingest 500") {
			t.Fatalf("try %d: %+v", i, im)
		}
		rig.due(t, "nzbget", "7")
	}
	rig.svc.importNext(ctx)
	im := rig.importOf(t, "nzbget", "7")
	if im.State != store.ImportFailed || !strings.Contains(im.Detail, fmt.Sprintf("the hand-over to the catalog failed %d times, so acquire stopped trying", stepTries)) {
		t.Fatalf("after %d tries: %+v", stepTries, im)
	}
	if rig.svc.importNext(ctx) {
		t.Error("a stopped import was tried again")
	}
	if got := rig.wanted(t, w.ID); got.Status != "failed" || !strings.Contains(got.Detail, "stopped trying") {
		t.Errorf("the request: %s %q", got.Status, got.Detail)
	}
	rows, err := rig.svc.Downloads(ctx, 10)
	if err != nil || len(rows) != 1 || !rows[0].ImportStopped || !strings.Contains(rows[0].Error, "stopped trying") {
		t.Errorf("the console's downloads row: %+v %v", rows, err)
	}
	hist, _ := rig.svc.st.RecentHistory(ctx, 20)
	found := false
	for _, h := range hist {
		found = found || (h["kind"] == "not imported" && h["subject"] == w.ID)
	}
	if !found {
		t.Errorf("the history says nothing of it: %+v", hist)
	}

	// Started again once the catalog is fixed: handed over.
	rig.catalog.mu.Lock()
	rig.catalog.failFirst = 0
	rig.catalog.mu.Unlock()
	if err := rig.svc.RestartImport(ctx, "nzbget", "7", "admin"); err != nil {
		t.Fatal(err)
	}
	if im := rig.importOf(t, "nzbget", "7"); im.State != store.ImportPending || im.Attempts != 0 {
		t.Fatalf("started again: %+v", im)
	}
	if d, _ := rig.svc.st.GetDownload(ctx, "nzbget", "7"); d.Error != "" {
		t.Errorf("the row, started again: %q", d.Error)
	}
	rig.svc.importNext(ctx)
	if got := rig.wanted(t, w.ID); got.Status != "packaging" || len(rig.catalog.paths) != 1 {
		t.Errorf("handed over once started again: %s %q %v", got.Status, got.Detail, rig.catalog.paths)
	}
	if err := rig.svc.RestartImport(ctx, "nzbget", "7", "admin"); !errors.Is(err, ErrNotStopped) {
		t.Errorf("starting one not stopped: %v", err)
	}
	if err := rig.svc.RestartImport(ctx, "nzbget", "none", "admin"); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("starting no import: %v", err)
	}
}

// An import started again moves its request back only from the failure the
// stop left: a request declined since stays declined (#35).
func TestStartedAgainKeepsADecline35(t *testing.T) {
	ctx := context.Background()
	rig := newImportRig(t)
	w := rig.finished(t, "nzbget", "7", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
	im := rig.importOf(t, "nzbget", "7")
	im.State, im.Attempts = store.ImportFailed, stepTries
	if err := rig.svc.st.SaveImport(ctx, im); err != nil {
		t.Fatal(err)
	}
	if err := rig.svc.st.SetStatus(ctx, w.ID, "declined", "an admin declined it"); err != nil {
		t.Fatal(err)
	}
	if err := rig.svc.RestartImport(ctx, "nzbget", "7", "admin"); err != nil {
		t.Fatal(err)
	}
	if got := rig.wanted(t, w.ID); got.Status != "declined" {
		t.Errorf("a declined request, its import started again: %s %q", got.Status, got.Detail)
	}
}

// A copy that keeps failing because its file is gone is stopped too; one
// the storage or the catalog keeps failing to answer is tried on, without a
// try counted, the gaps growing with the import's age (#35).
func TestWhatMayGetBetterIsTriedOn35(t *testing.T) {
	ctx := context.Background()
	rig := newImportRig(t)
	rig.catalog.failFirst = 1000 // 503: not answering
	rig.finished(t, "nzbget", "7", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
	for i := 0; i < stepTries+3; i++ {
		rig.svc.importNext(ctx)
		rig.due(t, "nzbget", "7")
	}
	im := rig.importOf(t, "nzbget", "7")
	if im.State != store.ImportPending || im.Attempts != 0 {
		t.Fatalf("the catalog not answering: %+v", im)
	}
	sqlExec(t, `UPDATE imports SET created_at = now() - interval '8 hours' WHERE client_job_id = '7'`)
	rig.svc.importNext(ctx)
	if im := rig.importOf(t, "nzbget", "7"); time.Until(im.NextAt) < 119*time.Minute || im.Attempts != 0 {
		t.Errorf("eight hours on, the gap: %s, %+v", time.Until(im.NextAt).Round(time.Minute), im)
	}

	// A file gone from a folder that is there, holding the client's other
	// downloads: counted, and stopped.
	gone := newImportRig(t)
	gone.finished(t, "nzbget", "8", map[string]string{"Film.2020.mkv": "the film", "Other.2019.mkv": "another film"}, "Film.2020.mkv")
	if err := os.Remove(filepath.Join(gone.downloads, "nzbget", "complete", "Film.2020.mkv")); err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= stepTries; i++ {
		gone.svc.importNext(ctx)
		gone.due(t, "nzbget", "8")
	}
	if im := gone.importOf(t, "nzbget", "8"); im.State != store.ImportFailed || !strings.Contains(im.Detail, "copying into the library failed") {
		t.Errorf("a file gone: %+v", im)
	}
}

// The place a download lies in not there — the client's folder missing, or
// empty as a mount point is with nothing mounted on it —, the arrivals not
// set, the download client gone: each gets better once an admin mends it,
// and counts no try however often it fails (#35).
func TestWhatAnAdminMendsCountsNoTry35(t *testing.T) {
	ctx := context.Background()
	rounds := func(t *testing.T, rig *importRig, job string) store.Import {
		t.Helper()
		for i := 0; i < stepTries+2; i++ {
			rig.svc.importNext(ctx)
			rig.due(t, "nzbget", job)
		}
		return rig.importOf(t, "nzbget", job)
	}
	t.Run("the folder missing", func(t *testing.T) {
		rig := newImportRig(t)
		rig.finished(t, "nzbget", "7", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
		if err := os.RemoveAll(filepath.Join(rig.downloads, "nzbget")); err != nil {
			t.Fatal(err)
		}
		if im := rounds(t, rig, "7"); im.State != store.ImportPending || im.Attempts != 0 || !strings.Contains(im.Detail, "copying into the library failed") {
			t.Errorf("the client's folder missing: %+v", im)
		}
	})
	t.Run("the folder empty, as a mount point with nothing on it", func(t *testing.T) {
		rig := newImportRig(t)
		rig.finished(t, "nzbget", "7", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
		if err := os.Remove(filepath.Join(rig.downloads, "nzbget", "complete", "Film.2020.mkv")); err != nil {
			t.Fatal(err)
		}
		if im := rounds(t, rig, "7"); im.State != store.ImportPending || im.Attempts != 0 {
			t.Errorf("the client's folder empty: %+v", im)
		}
		// Mounted again: the copy goes through.
		if err := os.WriteFile(filepath.Join(rig.downloads, "nzbget", "complete", "Film.2020.mkv"), []byte("the film"), 0o644); err != nil {
			t.Fatal(err)
		}
		rig.svc.importNext(ctx)
		if im := rig.importOf(t, "nzbget", "7"); im.Arrival == "" || len(rig.catalog.paths) != 1 {
			t.Errorf("mounted again: %+v %v", im, rig.catalog.paths)
		}
	})
	t.Run("a folder reported, its mount gone", func(t *testing.T) {
		rig := newImportRig(t)
		rig.finished(t, "nzbget", "7", map[string]string{"Film/Film.2020.mkv": "the film"}, "Film")
		if err := os.RemoveAll(filepath.Join(rig.downloads, "nzbget")); err != nil {
			t.Fatal(err)
		}
		if im := rounds(t, rig, "7"); im.State != store.ImportPending || im.Attempts != 0 || !strings.Contains(im.Detail, "folder is not there") {
			t.Errorf("a folder reported, its mount gone: %+v", im)
		}
	})
	t.Run("the arrivals not set", func(t *testing.T) {
		rig := newImportRig(t)
		rig.finished(t, "nzbget", "7", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
		rig.svc.cfg.ArrivalsRoot = ""
		if im := rounds(t, rig, "7"); im.State != store.ImportPending || im.Attempts != 0 || !strings.Contains(im.Detail, "ACQUIRE_ARRIVALS_ROOT") {
			t.Errorf("the arrivals not set: %+v", im)
		}
	})
	t.Run("the download client gone", func(t *testing.T) {
		rig := newImportRig(t)
		rig.finished(t, "nzbget", "7", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
		sqlExec(t, `DELETE FROM download_clients WHERE id = 'nzbget'`)
		if im := rounds(t, rig, "7"); im.State != store.ImportPending || im.Attempts != 0 || !strings.Contains(im.Detail, "download client") {
			t.Errorf("the download client gone: %+v", im)
		}
	})
}

// A failure that counts waits a minute after the first, doubling to an
// hour: not the gap of the import's age, which only what counts no try
// waits (#35).
func TestACountedFailureWaitsAMinuteDoubling35(t *testing.T) {
	ctx := context.Background()
	rig := newImportRig(t)
	rig.catalog.failFirst, rig.catalog.failWith = 1000, http.StatusInternalServerError
	rig.finished(t, "nzbget", "7", map[string]string{"Film.2020.mkv": "the film"}, "Film.2020.mkv")
	sqlExec(t, `UPDATE imports SET created_at = now() - interval '8 hours' WHERE client_job_id = '7'`)
	for try, want := range []time.Duration{time.Minute, 2 * time.Minute, 4 * time.Minute} {
		rig.svc.importNext(ctx)
		im := rig.importOf(t, "nzbget", "7")
		if gap := time.Until(im.NextAt); im.Attempts != try+1 || gap > want || gap < want-10*time.Second {
			t.Fatalf("try %d: the gap %s, want %s (%+v)", try+1, gap.Round(time.Second), want, im)
		}
		rig.due(t, "nzbget", "7")
	}
	// The 6th try waits 32 minutes, the 7th and every one after an hour.
	im := rig.importOf(t, "nzbget", "7")
	im.Attempts = 5
	if err := rig.svc.st.SaveImport(ctx, im); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct {
		try  int
		want time.Duration
	}{{6, 32 * time.Minute}, {7, time.Hour}, {8, time.Hour}} {
		rig.due(t, "nzbget", "7")
		rig.svc.importNext(ctx)
		im := rig.importOf(t, "nzbget", "7")
		if gap := time.Until(im.NextAt); im.Attempts != step.try || gap > step.want || gap < step.want-10*time.Second {
			t.Errorf("try %d: the gap %s, want %s (%+v)", step.try, gap.Round(time.Second), step.want, im)
		}
	}
}

// An episode's hand-over to the catalog keeps the rule too: the catalog
// failing in itself (500) counts, and stops at the stepTries-th try, its
// target saying why; the catalog not answering (503) counts none. Started
// again once the catalog takes it, it goes over.
func TestAnEpisodesHandOverKeepsTheRule(t *testing.T) {
	const rel = "Show.Name.S01E02.1080p.WEB-DL.x265-G"
	ctx := context.Background()
	for _, tc := range []struct {
		mode    string
		counted bool
	}{{"fail", true}, {"down", false}} {
		t.Run(tc.mode, func(t *testing.T) {
			r := newManagedRig(t, rel)
			_, eps := track(t, r.svc, 4711, "Show Name", 2, true)
			g, err := r.svc.GrabTarget(ctx, eps[1].ID, "missing")
			if err != nil {
				t.Fatal(err)
			}
			r.done(t, g, map[string]string{rel + "/" + rel + ".mkv": "the episode"}, rel)
			r.cat.set(tc.mode)
			for i := 1; i < stepTries+2; i++ {
				r.svc.importNext(ctx)
				r.due(t, g.Adapter, g.ClientJobID)
			}
			im := r.importOf(t, g.Adapter, g.ClientJobID)
			if !tc.counted {
				if im.State != store.ImportPending || im.Attempts != 0 || !strings.Contains(im.Detail, "hand-over") {
					t.Fatalf("the catalog not answering: %+v", im)
				}
				return
			}
			if im.State != store.ImportFailed || !strings.Contains(im.Detail, fmt.Sprintf("the hand-over to the catalog failed %d times", stepTries)) {
				t.Fatalf("the catalog failing in itself: %+v", im)
			}
			if st := target(t, r.svc, g.TargetIDs[0]); !strings.Contains(st.Detail, "stopped trying") {
				t.Errorf("the target: %s %q", st.State, st.Detail)
			}
			r.cat.set("")
			if err := r.svc.RestartImport(ctx, g.Adapter, g.ClientJobID, "admin"); err != nil {
				t.Fatal(err)
			}
			r.svc.importNext(ctx)
			if im := r.importOf(t, g.Adapter, g.ClientJobID); im.State == store.ImportFailed || im.State == store.ImportPending {
				t.Errorf("started again: %+v", im)
			}
		})
	}
}

// An episode's copy keeps the folder rule: its file gone from a folder that
// is there counts a try; the client's folder missing — a volume not
// mounted —, or a folder it reported gone with it, counts none.
func TestAnEpisodesCopyKeepsTheFolderRule(t *testing.T) {
	const rel = "Show.Name.S01E02.1080p.WEB-DL.x265-G"
	file := rel + "/" + rel + ".mkv"
	ctx := context.Background()
	for _, tc := range []struct {
		name, reported string
		gone           func(r *managedRig) error
		counted        bool
	}{
		{"its file gone, the folder there", file, func(r *managedRig) error {
			if err := os.WriteFile(filepath.Join(r.downloads, "nzbget", "complete", "other.mkv"), []byte("x"), 0o644); err != nil {
				return err
			}
			return os.Remove(filepath.Join(r.downloads, "nzbget", "complete", file))
		}, true},
		{"the client's folder missing", file, func(r *managedRig) error {
			return os.RemoveAll(filepath.Join(r.downloads, "nzbget"))
		}, false},
		{"a folder reported, its mount gone", rel, func(r *managedRig) error {
			return os.RemoveAll(filepath.Join(r.downloads, "nzbget"))
		}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newManagedRig(t, rel)
			_, eps := track(t, r.svc, 4711, "Show Name", 2, true)
			g, err := r.svc.GrabTarget(ctx, eps[1].ID, "missing")
			if err != nil {
				t.Fatal(err)
			}
			r.done(t, g, map[string]string{file: "the episode"}, tc.reported)
			if err := tc.gone(r); err != nil {
				t.Fatal(err)
			}
			r.svc.importNext(ctx)
			im := r.importOf(t, g.Adapter, g.ClientJobID)
			want := 0
			if tc.counted {
				want = 1
			}
			if im.State != store.ImportPending || im.Attempts != want {
				t.Errorf("%s: %+v, want %d tries counted", tc.name, im, want)
			}
		})
	}
}

// An episode's import keeps the same rule (#35): a copy that keeps failing
// in a way that counts stops at the stepTries-th try, its targets and the
// download's row saying why; started again by an admin once it is mended,
// it goes over.
func TestAnEpisodesImportThatKeepsFailingStops35(t *testing.T) {
	const rel = "Show.Name.S01E02.1080p.WEB-DL.x265-G"
	ctx := context.Background()
	r := newManagedRig(t, rel)
	_, eps := track(t, r.svc, 4711, "Show Name", 2, true)
	g, err := r.svc.GrabTarget(ctx, eps[1].ID, "missing")
	if err != nil {
		t.Fatal(err)
	}
	r.done(t, g, map[string]string{rel + "/" + rel + ".mkv": "the episode"}, rel)
	// The arrivals refuse the copy: a lasting failure, counted.
	if err := os.Chmod(r.arrivals, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(r.arrivals, 0o755) })
	for i := 1; i < stepTries; i++ {
		r.svc.importNext(ctx)
		if im := r.importOf(t, g.Adapter, g.ClientJobID); im.State != store.ImportPending || im.Attempts != i {
			t.Fatalf("try %d: %+v", i, im)
		}
		r.due(t, g.Adapter, g.ClientJobID)
	}
	r.svc.importNext(ctx)
	im := r.importOf(t, g.Adapter, g.ClientJobID)
	if im.State != store.ImportFailed || !strings.Contains(im.Detail, "stopped trying") {
		t.Fatalf("after %d tries: %+v", stepTries, im)
	}
	if st := target(t, r.svc, g.TargetIDs[0]); !strings.Contains(st.Detail, "stopped trying") {
		t.Errorf("the target: %s %q", st.State, st.Detail)
	}
	rows, err := r.svc.Downloads(ctx, 10)
	if err != nil || len(rows) != 1 || !rows[0].ImportStopped {
		t.Errorf("the downloads row: %+v %v", rows, err)
	}
	if err := os.Chmod(r.arrivals, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := r.svc.RestartImport(ctx, g.Adapter, g.ClientJobID, "admin"); err != nil {
		t.Fatal(err)
	}
	r.svc.importNext(ctx)
	if left := treeOf(t, r.arrivals); len(left) != 1 {
		t.Errorf("started again, the copy: %v", left)
	}
	if im := r.importOf(t, g.Adapter, g.ClientJobID); im.State == store.ImportFailed || im.State == store.ImportPending {
		t.Errorf("started again: %+v", im)
	}
}

// What each failure is: what won't get better by trying again, and what may.
func TestStepLasting35(t *testing.T) {
	for _, c := range []struct {
		err     error
		lasting bool
	}{
		{&katalog.IngestError{Code: 500}, true},
		{&katalog.IngestError{Code: 503}, false},
		{&katalog.IngestError{Code: 502}, false},
		{&katalog.IngestError{Code: 429}, false},
		{&os.PathError{Op: "open", Path: "/x", Err: syscall.ENOENT}, true},
		{&os.PathError{Op: "mkdir", Path: "/x", Err: syscall.EACCES}, true},
		{&os.PathError{Op: "write", Path: "/x", Err: syscall.EIO}, false},
		{&os.PathError{Op: "write", Path: "/x", Err: syscall.ENOSPC}, false},
		{&os.PathError{Op: "stat", Path: "/x", Err: syscall.ESTALE}, false},
		{fmt.Errorf("post: %w", &net.OpError{Op: "dial", Net: "tcp", Err: syscall.ECONNREFUSED}), false},
		// Out of reach by a network error that is no file's: a name not found.
		{&url.Error{Op: "Post", URL: "http://catalog.example.org/api/ingest", Err: &net.DNSError{Err: "no such host", Name: "catalog.example.org"}}, false},
		// A file's error number is a net.Error too, and stays a file's.
		{&os.PathError{Op: "open", Path: "/x", Err: syscall.EROFS}, true},
		{context.DeadlineExceeded, false},
		{errors.New("the copy of x differs from the download"), true},
		// The place of a copy: why it can't be looked at decides, and one gone
		// meanwhile, as a root that is away reads, is no answer.
		{&placeUnseenError{&os.PathError{Op: "lstat", Path: "/x", Err: syscall.EACCES}}, true},
		{&placeUnseenError{&os.PathError{Op: "lstat", Path: "/x", Err: syscall.ENAMETOOLONG}}, true},
		{&placeUnseenError{&os.PathError{Op: "lstat", Path: "/x", Err: syscall.ENOTDIR}}, true},
		{&placeUnseenError{&os.PathError{Op: "lstat", Path: "/x", Err: syscall.ESTALE}}, false},
		{&placeUnseenError{&os.PathError{Op: "open", Path: "/x", Err: syscall.ENOENT}}, false},
	} {
		if got := stepLasting(c.err); got != c.lasting {
			t.Errorf("%v: lasting %v, want %v", c.err, got, c.lasting)
		}
	}
}
