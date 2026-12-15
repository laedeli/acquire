package httpapi

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/store"
)

// The three values acquire answers and now declares (19.C21, 19.3.5): a
// progress's failed count and last report, on every progress the section
// draws, and a requests row's more, on that row alone.

// factsAnswers are answers acquire's own code makes for the requests page:
// a series with failed episodes asked for by five people, a movie whose
// client stopped reporting, and a movie that reports. The same rows are told
// to an admin and to a person who is not one, and the page of the movie
// whose reports stopped carries the progress of its row.
type factsAnswers struct {
	admin, user, page []byte
}

func factsRows(t *testing.T, by app.Requester) []byte {
	t.Helper()
	now := time.Now()
	approved := store.Wanted{Approval: store.ApprovalApproved}
	series := app.RequestView{Wanted: store.Wanted{Approval: store.ApprovalApproved, TitleID: "series:1"},
		Progress: &store.Progress{Kind: "series", EpisodesRead: true, Episodes: 8, Held: 3, OnTheWay: 2, Failed: 1}}
	movie := func(id string) app.RequestView {
		w := approved
		w.TitleID = id
		return app.RequestView{Wanted: w, Progress: &store.Progress{Kind: "movie", Movie: &store.Target{State: store.TargetGrabbed}}}
	}
	download := func(updated time.Time) []store.Download {
		eta := int32(240)
		return []store.Download{{State: "downloading", BytesDone: 1_364_000_000, BytesTotal: 2_200_000_000,
			SpeedBps: 12_000_000, EtaSec: &eta, UpdatedAt: updated}}
	}
	askers := []store.Asker{{Sub: "a", Name: "Ada Example"}, {Sub: "b", Name: "Vic Example"}, {Sub: "c"}, {Sub: "d"}, {Sub: "e"}}
	row := func(title, kind string, tmdb int64) app.AppsRequest {
		return app.AppsRequest{AppsTitle: app.AppsTitle{Kind: kind, TMDB: tmdb, Title: title, State: app.StateComing}}
	}
	svc := &app.Service{}
	ctx := context.Background()
	rows := []app.AppsRequest{
		svc.AppsRowSays(ctx, row("Example Series", "series", 1), by, series, askers, nil, now),
		svc.AppsRowSays(ctx, row("Example Film", "movie", 2), by, movie("movie:2"), askers[:1], download(now.Add(-10*time.Minute)), now),
		svc.AppsRowSays(ctx, row("Another Film", "movie", 3), by, movie("movie:3"), askers[:1], download(now), now),
	}
	b, err := json.Marshal(map[string]any{"requests": rows})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func makeFactsAnswers(t *testing.T) factsAnswers {
	t.Helper()
	admin := factsRows(t, app.Requester{Sub: "root", Admin: true})
	user := factsRows(t, app.Requester{Sub: "a"})
	var doc map[string]any
	if err := json.Unmarshal(admin, &doc); err != nil {
		t.Fatal(err)
	}
	progress := at(doc, "requests.1.progress")
	page, err := json.Marshal(map[string]any{"kind": "movie", "tmdb": 2, "title": "Example Film", "state": app.StateComing, "progress": progress})
	if err != nil {
		t.Fatal(err)
	}
	return factsAnswers{admin: admin, user: user, page: page}
}

func decoded(t *testing.T, b []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

// The section declares the three paths and nowhere else: failed and
// lastReport on the progress of the requests' row and of a title's page,
// more on the requests' row.
func TestFactsDeclaredWhereExpectedAndNowhereElse(t *testing.T) {
	raw, err := json.Marshal(appsSectionDoc())
	if err != nil {
		t.Fatal(err)
	}
	var doc any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	// What acquire's words are written as (values, tones, states, with, body,
	// is) is data, not a declaration.
	data := map[string]bool{"values": true, "tones": true, "states": true, "with": true, "body": true, "is": true}
	found := map[string]string{}
	var walk func(v any, where string)
	walk = func(v any, where string) {
		switch x := v.(type) {
		case map[string]any:
			for k, e := range x {
				if data[k] {
					continue
				}
				if s, ok := e.(string); ok && (k == "failed" || k == "lastReport" || k == "more") {
					found[where+"."+k] = s
				}
				walk(e, where+"."+k)
			}
		case []any:
			for i, e := range x {
				name := ""
				if m, ok := e.(map[string]any); ok {
					name, _ = m["key"].(string)
				}
				if name == "" {
					name = string(rune('0' + i))
				}
				walk(e, where+"["+name+"]")
			}
		}
	}
	walk(doc, "")
	want := map[string]string{
		".contributions[requests].show.row.progress.failed":     "progress.failed",
		".contributions[requests].show.row.progress.lastReport": "progress.lastReport",
		".contributions[requests].show.row.more":                "more",
		".contributions[title].show.progress.failed":            "progress.failed",
		".contributions[title].show.progress.lastReport":        "progress.lastReport",
	}
	if len(found) != len(want) {
		t.Errorf("declared: %v, want %v", found, want)
	}
	for where, path := range want {
		if found[where] != path {
			t.Errorf("%s is %q, want %q", where, found[where], path)
		}
	}
}

// Each declared path points at the field the answer carries, resolved against
// answers acquire's code makes.
func TestFactsDeclaredPathsResolveInTheAnswers(t *testing.T) {
	a := makeFactsAnswers(t)
	admin, user, page := decoded(t, a.admin), decoded(t, a.user), decoded(t, a.page)
	var row *appsItem
	var detail *appsProgress
	for _, c := range appsSectionDoc().Contributions {
		switch c.Key {
		case "requests":
			row = c.Show.Row
		case "title":
			detail = c.Show.Progress
		}
	}
	if row == nil || row.Progress == nil || detail == nil {
		t.Fatal("the requests' row or the title's page declares no progress")
	}
	// A series with failed episodes: a count of 1.
	if got := at(admin, "requests.0."+row.Progress.Failed); got != 1.0 {
		t.Errorf("the series' failed: %v", got)
	}
	// A client that stopped reporting: a time, in RFC 3339; the request that
	// reports has none, and the series has none.
	last, _ := at(admin, "requests.1."+row.Progress.LastReport).(string)
	if when, err := time.Parse(time.RFC3339, last); err != nil || time.Since(when) < 10*time.Minute || time.Since(when) > 11*time.Minute {
		t.Errorf("the last report: %q (%v)", last, err)
	}
	for _, i := range []string{"0", "2"} {
		if got := at(admin, "requests."+i+"."+row.Progress.LastReport); got != nil {
			t.Errorf("row %s has a last report: %v", i, got)
		}
	}
	// A request that reports: no failed count (a movie has none).
	if got := at(admin, "requests.2."+row.Progress.Failed); got != nil {
		t.Errorf("a movie's failed: %v", got)
	}
	// More askers than the note names: the admin's row says how many.
	if got := at(admin, "requests.0."+row.More); got != 3.0 {
		t.Errorf("the series' more: %v", got)
	}
	if got := at(admin, "requests.1."+row.More); got != 0.0 {
		t.Errorf("a row nobody else asked for: more %v, want 0", got)
	}
	// A person who is not an admin: no more in any row, so nothing to pass on.
	for _, i := range []string{"0", "1", "2"} {
		if got := at(user, "requests."+i+"."+row.More); got != nil {
			t.Errorf("a user's row %s has more: %v", i, got)
		}
	}
	if strings.Contains(string(a.user), `"more"`) || strings.Contains(string(a.user), `"askedBy"`) {
		t.Errorf("a user's answer: %s", a.user)
	}
	// The title's page carries the same progress.
	last, _ = at(page, detail.LastReport).(string)
	if _, err := time.Parse(time.RFC3339, last); err != nil {
		t.Errorf("the page's last report: %q (%v)", last, err)
	}
	// The paths are paths, not placeholders.
	for _, p := range []string{row.Progress.Failed, row.Progress.LastReport, row.More, detail.Failed, detail.LastReport} {
		if p == "" || strings.ContainsAny(p, "{}") {
			t.Errorf("%q is no path", p)
		}
	}
}
