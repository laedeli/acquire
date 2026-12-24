package httpapi

// What people who are no admin are sent of what the catalog, or a client, said
// of a file: route by route, the reason in plain words and nothing else.

import (
	"bufio"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

const (
	keptTail    = "; the download stays in its client, the release blocked for it"
	refusedText = "the catalog refused Example.mkv, the library's file not checked: held as item it-secret, read at /seen/arrivals/x.mkv" + keptTail
	takenText   = "another file lies in the arrivals where Example.mkv goes" + keptTail
	stoppedText = "downloaded, not in the library: the hand-over to the catalog failed 24 times, so acquire stopped trying; " +
		"start it again once that is fixed (HTTP 502 it-secret at /seen/arrivals/x.mkv)"
)

// tellsNoOne are the words only an admin reads.
var tellsNoOne = []string{"it-secret", "/seen/", "arrivals"}

// lineRig is acquire with a followed movie whose file was not taken in, a
// request that follows no title with the same, their download and history.
func lineRig(t *testing.T, line string) (*limitRig, store.Download) {
	t.Helper()
	ctx := context.Background()
	r := newLimitRig(t)
	r.movie(990201, "Example Held Film", "")
	r.ask(limitFree, 990201, "movie", "Example Held Film")
	r.ask(limitFree, 990200, "movie", "Example Loose Film")
	pool := limitPool(t)
	do := func(sql string, args ...any) {
		t.Helper()
		if tag, err := pool.Exec(ctx, sql, args...); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("%s: %v %v", sql, tag, err)
		}
	}
	do(`UPDATE wanted_items SET approval = 'approved' WHERE tmdb_id = 990201`)
	do(`UPDATE wanted_items SET approval = 'approved', title_id = '', status = 'failed', detail = $1 WHERE tmdb_id = 990200`, line)
	do(`UPDATE acquisition_targets SET state = 'failed', monitored = true, detail = $1 WHERE title_id = 'movie:990201'`, line)
	r.check(r.st.RecordHistory(ctx, store.HistoryEntry{Kind: "not imported", Subject: "w1", Title: "client/1", Reason: line}))
	d, err := r.st.UpsertDownload(ctx, store.Download{Adapter: "example", ClientJobID: "job-1", WantedID: "w1",
		Title: "Example.Held.Film", State: "completed", Error: line})
	r.check(err)
	return r, d
}

// The routes that carry a line of a target, a request, a download or an entry
// of the history. An admin reads it whole on each; anyone else its reason.
func TestWhoIsNoAdminReadsAReasonInPlainWords(t *testing.T) {
	for name, c := range map[string]struct{ line, says string }{
		"refused":          {refusedText, "file refused"},
		"name taken":       {takenText, "file name taken"},
		"stopped":          {stoppedText, "the hand-over to the catalog failed 24 times"},
		"an older request": {"ingest failed: ingest 409: held as item it-secret, read at /seen/arrivals/x.mkv", "file refused"},
	} {
		t.Run(name, func(t *testing.T) {
			r, d := lineRig(t, c.line)
			reads := map[string]func(who string) string{"live events": func(who string) string { return r.liveDownload(who, d) }}
			for _, target := range []string{"/api/wanted", "/api/status?tmdbId=990201", "/api/status?tmdbId=990200", "/api/missing",
				"/api/titles/movie:990201", "/api/discover/movie/990201", "/api/discover/movie/990200", "/api/downloads", "/api/history"} {
				reads[target] = func(who string) string { return r.get(who, target) }
			}
			reads["asked for again"] = func(who string) string {
				body, _ := json.Marshal(r.ask(who, 990201, "movie", "Example Held Film"))
				return string(body)
			}
			for route, read := range reads {
				if got := read(limitAdmin); !strings.Contains(got, "it-secret") && !strings.Contains(got, "lies in the arrivals") {
					t.Errorf("%s carries no such line: an admin reads %s", route, got)
				}
				got := read(limitFree)
				for _, w := range tellsNoOne {
					if strings.Contains(got, w) {
						t.Errorf("%s tells of %q: %s", route, w, got)
					}
				}
				if !strings.Contains(got, c.says) {
					t.Errorf("%s does not say %q: %s", route, c.says, got)
				}
			}
			// the other reads carry none, for whoever asks
			for _, target := range append([]string{"/api/apps/requests", "/api/apps/titles/movie/990201", "/api/apps/titles/movie/990200"}, limitReads...) {
				got := r.get(limitFree, target)
				for _, w := range tellsNoOne {
					if strings.Contains(got, w) {
						t.Errorf("%s tells of %q: %s", target, w, got)
					}
				}
			}
		})
	}
}

// What a movie's last search said, on each route that sends it: an admin reads
// it whole; anyone else reads neither the error of a search that failed nor the
// address of a gateway that could not be reached, and the page still names the
// best release a search found.
func TestTheSearchNoteIsReadInPlainWords(t *testing.T) {
	const secret = "gateway.example:8080"
	r, _ := lineRig(t, refusedText)
	routes := []string{"/api/wanted", "/api/missing", "/api/titles/movie:990201", "/api/discover/movie/990201"}
	note := func(outcome, text string) {
		t.Helper()
		if _, err := limitPool(t).Exec(context.Background(),
			`UPDATE acquisition_targets SET search_outcome = $1, search_detail = $2 WHERE title_id = 'movie:990201'`, outcome, text); err != nil {
			t.Fatal(err)
		}
	}
	for _, c := range []struct{ outcome, note, says string }{
		{store.SearchError, `indexer K: Get "http://` + secret + `/api": no such host`, `"searchDetail":"search failed"`},
		{store.SearchFound, store.FoundNotGrabbedLead + `the download gateway cannot be reached: Post "http://` + secret + `/add": refused`,
			`"searchDetail":"found; not grabbed yet: the download gateway cannot be reached"`},
	} {
		note(c.outcome, c.note)
		for _, route := range routes {
			if got := r.get(limitAdmin, route); !strings.Contains(got, secret) {
				t.Errorf("%s carries no such note: an admin reads %s", route, got)
			}
			if got := r.get(limitFree, route); strings.Contains(got, secret) || !strings.Contains(got, c.says) {
				t.Errorf("%s: a person reads %s", route, got)
			}
		}
	}
	note(store.SearchFound, "3 release(s); best Example.Held.Film.2021-G via K (score 5)")
	if got := r.get(limitFree, "/api/titles/movie:990201"); !strings.Contains(got, `"bestRelease":"Example.Held.Film.2021-G"`) {
		t.Errorf("the page names no best release: %s", got)
	}
}

// liveDownload is what someone's stream of live events says of a download that
// changes.
func (r *limitRig) liveDownload(who string, d store.Download) string {
	r.t.Helper()
	srv := httptest.NewServer(r.h)
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/events", nil)
	r.check(err)
	req.Header.Set("Authorization", who)
	resp, err := http.DefaultClient.Do(req)
	r.check(err)
	defer resp.Body.Close()
	var got strings.Builder
	lines := bufio.NewScanner(resp.Body)
	for sent := false; lines.Scan(); {
		if !sent {
			sent = true
			r.br.Publish("download", d)
			r.br.Notify()
		}
		got.WriteString(lines.Text() + "\n")
		if lines.Text() == "event: changed" {
			return got.String()
		}
	}
	r.t.Fatalf("the stream ended: %q %v", got.String(), lines.Err())
	return ""
}
