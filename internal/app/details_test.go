package app

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// TMDB's details of a title are kept for detailsTTL and no longer, and the
// cache never holds more than detailsKept titles: the expired go first, then
// the oldest.
func TestDetailsCacheKeepsForAWhile(t *testing.T) {
	var c detailsCache
	at := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	c.put("movie:1", tmdb.Details{Title: "Example One"}, at)
	if d, ok := c.get("movie:1", at.Add(detailsTTL-time.Minute)); !ok || d.Title != "Example One" {
		t.Errorf("within the time: %v %v", d, ok)
	}
	if _, ok := c.get("movie:1", at.Add(detailsTTL)); ok {
		t.Error("kept past detailsTTL")
	}
	if _, ok := c.get("series:1", at); ok {
		t.Error("a title never asked for")
	}

	for i := 0; i < detailsKept; i++ {
		c.put(fmt.Sprintf("movie:%d", i+2), tmdb.Details{}, at.Add(time.Duration(i+1)*time.Second))
	}
	if len(c.m) != detailsKept {
		t.Fatalf("%d kept, want %d", len(c.m), detailsKept)
	}
	if _, ok := c.m["movie:1"]; ok {
		t.Error("the oldest is still there")
	}
	// expired ones go before a fresh one does
	later := at.Add(detailsTTL + time.Second)
	c.put("fresh", tmdb.Details{}, later)
	c.put("fresher", tmdb.Details{}, later)
	if len(c.m) > detailsKept || c.m["fresh"].at != later {
		t.Errorf("%d kept after the expired went; fresh %v", len(c.m), c.m["fresh"])
	}
}

// A series' page lists its seasons in order, specials last and only once some
// of them aired, each with what acquire tracks of it.
func TestPageSeasons(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	one := &store.TitlePart{Targets: 10, Held: 4}
	got := pageSeasons([]tmdb.SeasonInfo{
		{Number: 0, EpisodeCount: 3, AirDate: "2025-12-24"},
		{Number: 2, EpisodeCount: 8, AirDate: "2026-02-01"},
		{Number: 1, EpisodeCount: 10, AirDate: "2025-01-01"},
	}, map[int]*store.TitlePart{1: one}, seasonStatuses{}, now)
	if len(got) != 3 || got[0].Number != 1 || got[0].Acquire != one || got[1].Number != 2 || got[1].Acquire != nil ||
		got[2].Number != 0 || !got[2].Special {
		t.Errorf("seasons = %+v", got)
	}
	for _, specials := range []tmdb.SeasonInfo{
		{Number: 0, EpisodeCount: 0, AirDate: "2025-12-24"}, // none listed
		{Number: 0, EpisodeCount: 2, AirDate: "2026-12-02"}, // not aired yet
		{Number: 0, EpisodeCount: 2},                        // not dated
	} {
		if got := pageSeasons([]tmdb.SeasonInfo{specials}, nil, seasonStatuses{}, now); len(got) != 0 {
			t.Errorf("specials %+v listed", specials)
		}
	}
}

// A title's page carries the typed fields the requests list's details read,
// the values of the same RequestView; who asked, by name, and where it came
// from stay an admin's to see (SeenBy).
func TestPageRequestCarriesTheListsTypedFields(t *testing.T) {
	from := time.Date(2027, 2, 18, 0, 0, 0, 0, time.UTC)
	auto := true
	v := RequestView{
		Wanted: store.Wanted{
			ID: "w1", Status: "awaiting", Detail: "the server's sentence", Approval: "awaiting", RequestedBy: "sub-1",
			RequestedAt: from.Add(-time.Hour), RequestedByName: "Ada Examplar", RequestedVia: "another request app",
			DecidedBy: "rule:r-1", RuleName: "Trusted friends", WaitReason: "over a rule's limit of 2 a week for one person",
			Wait: &store.Wait{Code: store.WaitWeeklyLimit, WeeklyLimit: 2},
		},
		Progress: &store.Progress{Kind: "series", Running: true, Seasons: 3, FromRequest: true,
			InventoryErr: "TMDB did not answer: HTTP 503", ReadError: &store.ReadError{Code: store.ReadNoAnswer, Text: "HTTP 503"},
			ScheduleErr: "TVmaze did not answer: HTTP 503", AirTimesError: &store.AirTimesError{Code: store.AirTimesNoAnswer, Text: "HTTP 503"}},
		AutoGrab:      &auto,
		ExactAirTimes: true,
		SearchedFrom:  &from,
		SearchAhead:   true,
	}
	asJSON := func(by Requester) map[string]any {
		t.Helper()
		b, err := json.Marshal(pageRequestOf(v.SeenBy(by), by))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m
	}

	admin := asJSON(Requester{Sub: "sub-2", Admin: true})
	for k, want := range map[string]any{
		"id": "w1", "status": "awaiting", "detail": "the server's sentence", "approval": "awaiting", "mine": false,
		"decidedBy": "rule:r-1", "ruleName": "Trusted friends",
		"autoGrab": true, "exactAirTimes": true, "searchAhead": true, "searchedFrom": "2027-02-18T00:00:00Z",
		"requestedByName": "Ada Examplar", "requestedVia": "another request app",
	} {
		if admin[k] != want {
			t.Errorf("admin: %s = %v, want %v", k, admin[k], want)
		}
	}
	p, _ := admin["progress"].(map[string]any)
	if p["kind"] != "series" || p["seasons"] != float64(3) || p["fromRequest"] != true {
		t.Errorf("admin: progress = %v", admin["progress"])
	}
	// the causes are codes, typed; the other system's own text is sent to an admin
	if w, _ := admin["wait"].(map[string]any); w["code"] != "weeklyLimit" || w["weeklyLimit"] != float64(2) {
		t.Errorf("admin: wait = %v", admin["wait"])
	}
	if e, _ := p["readError"].(map[string]any); e["code"] != "noAnswer" || e["text"] != "HTTP 503" {
		t.Errorf("admin: readError = %v", p["readError"])
	}
	if e, _ := p["airTimesError"].(map[string]any); e["code"] != "noAnswer" || e["text"] != "HTTP 503" {
		t.Errorf("admin: airTimesError = %v", p["airTimesError"])
	}

	// someone who is not an admin reads the same typed fields, and not who asked nor where it came from
	user := asJSON(Requester{Sub: "sub-1"})
	if user["mine"] != true || user["ruleName"] != "Trusted friends" || user["progress"] == nil {
		t.Errorf("user: %v", user)
	}
	if w, _ := user["wait"].(map[string]any); w["code"] != "weeklyLimit" || w["weeklyLimit"] != float64(2) {
		t.Errorf("user: wait = %v", user["wait"])
	}
	// the code alone: not the other system's own text, and no stored sentence anywhere
	up, _ := user["progress"].(map[string]any)
	if e, _ := up["readError"].(map[string]any); e["code"] != "noAnswer" || e["text"] != nil {
		t.Errorf("user: readError = %v", up["readError"])
	}
	if e, _ := up["airTimesError"].(map[string]any); e["code"] != "noAnswer" || e["text"] != nil {
		t.Errorf("user: airTimesError = %v", up["airTimesError"])
	}
	for _, m := range []map[string]any{admin, user} {
		if _, ok := m["waitReason"]; ok {
			t.Error("the stored text of a wait reason is sent")
		}
		pm, _ := m["progress"].(map[string]any)
		for _, k := range []string{"inventoryError", "scheduleError"} {
			if _, ok := pm[k]; ok {
				t.Errorf("the stored text %s is sent", k)
			}
		}
	}
	// the view's own error is not changed by what one person sees of it
	if v.Progress.ReadError.Text != "HTTP 503" || v.Progress.AirTimesError.Text != "HTTP 503" {
		t.Error("SeenBy changed the request it was called on")
	}
	for _, k := range []string{"requestedByName", "requestedVia"} {
		if _, ok := user[k]; ok {
			t.Errorf("user sees %s", k)
		}
	}

	// who decided: a rule's approval is everyone's, an admin's decision (an account id) an admin's alone
	decided := func(by Requester, who string) any {
		v := v
		v.DecidedBy = who
		b, err := json.Marshal(pageRequestOf(v.SeenBy(by), by))
		if err != nil {
			t.Fatal(err)
		}
		var m map[string]any
		if err := json.Unmarshal(b, &m); err != nil {
			t.Fatal(err)
		}
		return m["decidedBy"]
	}
	for _, c := range []struct {
		name  string
		by    Requester
		who   string
		wants any
	}{
		{"user, a rule", Requester{Sub: "sub-1"}, "rule:r-1", "rule:r-1"},
		{"user, an admin's decision", Requester{Sub: "sub-1"}, "account-77", nil},
		{"admin, a rule", Requester{Sub: "sub-2", Admin: true}, "rule:r-1", "rule:r-1"},
		{"admin, an admin's decision", Requester{Sub: "sub-2", Admin: true}, "account-77", "account-77"},
	} {
		if got := decided(c.by, c.who); got != c.wants {
			t.Errorf("%s: decidedBy = %v, want %v", c.name, got, c.wants)
		}
	}

	// a request that follows no title carries none of them
	bare := RequestView{Wanted: store.Wanted{ID: "w2", Status: "pending"}}
	b, _ := json.Marshal(pageRequestOf(bare, Requester{Admin: true}))
	var m map[string]any
	_ = json.Unmarshal(b, &m)
	for _, k := range []string{"progress", "autoGrab", "decidedBy", "ruleName", "wait", "exactAirTimes", "searchedFrom", "searchAhead"} {
		if _, ok := m[k]; ok {
			t.Errorf("a bare request carries %s", k)
		}
	}
}
