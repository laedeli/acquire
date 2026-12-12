package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The rules over the API (#32): an admin's to set, refused field by field
// where they break a bound, kept by a console from before that names none;
// a request's body never approves it, nor names a rule; the rule approves
// the people it names, and its name shows on the request.
func TestRule32OverTheAPI(t *testing.T) {
	s, _ := testServer(t)
	h := s.Handler()
	as := func(sub string, handler http.HandlerFunc, method, target, body string) (*httptest.ResponseRecorder, map[string]any) {
		ctx := context.WithValue(context.WithValue(context.Background(), roleKey, []string{"zaentrum-user"}), subKey, sub)
		rec := httptest.NewRecorder()
		handler(rec, httptest.NewRequest(method, target, strings.NewReader(body)).WithContext(ctx))
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}

	if w, _ := call(t, h, http.MethodPut, "/api/settings/requests", `{"rules":[{"name":"films","enabled":true,"who":"people","kinds":["movie"],"perWeek":1}]}`); w.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(w.Body.String(), "people") {
		t.Errorf("a rule naming nobody -> %d %s", w.Code, w.Body.String())
	}
	rule := `{"rules":[{"name":"films","enabled":true,"who":"people","people":["user-1"],"kinds":["movie"],"perWeek":1}]}`
	if w, _ := as("user-1", s.putRequestSettings, http.MethodPut, "/api/settings/requests", rule); w.Code != http.StatusForbidden {
		t.Errorf("a user's rules -> %d", w.Code)
	}
	w, doc := call(t, h, http.MethodPut, "/api/settings/requests", rule)
	if rules, _ := doc["rules"].([]any); w.Code != 200 || len(rules) != 1 {
		t.Fatalf("PUT the rules -> %d %s", w.Code, w.Body.String())
	}
	// A console from before the rules sends autoApprove alone: the rules stay.
	if w, doc := call(t, h, http.MethodPut, "/api/settings/requests", `{"autoApprove":false}`); w.Code != 200 || len(doc["rules"].([]any)) != 1 {
		t.Errorf("PUT without rules -> %d %s", w.Code, w.Body.String())
	}
	// A rule sent without some fields has their zero, not the stored rule's
	// at its place: switched off, without limits, a rule of its own.
	limited := `{"rules":[{"name":"shows","enabled":true,"who":"everybody","kinds":["series"],"perWeek":1,` +
		`"maxSeasons":1,"maxSizeGb":2,"maxResolution":"720p"}]}`
	w, before := call(t, h, http.MethodPut, "/api/settings/requests", limited)
	if w.Code != 200 {
		t.Fatalf("PUT a limited rule -> %d %s", w.Code, w.Body.String())
	}
	old := before["rules"].([]any)[0].(map[string]any)
	w, after := call(t, h, http.MethodPut, "/api/settings/requests",
		`{"rules":[{"name":"b","who":"people","people":["user-9"],"kinds":["movie"],"perWeek":3}]}`)
	if w.Code != 200 {
		t.Fatalf("PUT a rule without its limits -> %d %s", w.Code, w.Body.String())
	}
	got := after["rules"].([]any)[0].(map[string]any)
	if got["enabled"] != false || got["maxSeasons"] != 0.0 || got["maxSizeGb"] != 0.0 || got["maxResolution"] != "" || got["id"] == old["id"] {
		t.Errorf("a rule sent without its limits took the stored rule's: %v (stored %v)", got, old)
	}
	if w, _ := call(t, h, http.MethodPut, "/api/settings/requests", rule); w.Code != 200 {
		t.Fatalf("PUT the rules again -> %d %s", w.Code, w.Body.String())
	}

	// Someone the rule does not name sends an approval, a rule's decider and
	// its name in the body: none of it is taken.
	w, other := as("user-2", s.createWanted, http.MethodPost, "/api/wanted",
		`{"tmdbId":993301,"mediaType":"movie","title":"Example Film","approval":"approved","decidedBy":"rule:r_000000000000","ruleName":"films","waitReason":""}`)
	if w.Code != http.StatusCreated || other["approval"] != "awaiting" || other["ruleName"] != nil || other["decidedBy"] != nil {
		t.Errorf("a body that says it is approved -> %d %s", w.Code, w.Body.String())
	}
	w, mine := as("user-1", s.createWanted, http.MethodPost, "/api/wanted", `{"tmdbId":993302,"mediaType":"movie","title":"Example Film"}`)
	if w.Code != http.StatusCreated || mine["approval"] != "approved" || mine["ruleName"] != "films" ||
		!strings.HasPrefix(mine["detail"].(string), "approved by a rule: films") {
		t.Errorf("the person the rule names -> %d %s", w.Code, w.Body.String())
	}

	rec, _ := call(t, h, http.MethodGet, "/api/settings/requests/people", "")
	var people []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &people)
	if rec.Code != 200 || len(people) != 2 || people[0]["sub"] == people[1]["sub"] {
		t.Errorf("the people who asked -> %d %s", rec.Code, rec.Body.String())
	}
	if w, _ := as("user-1", s.requestPeople, http.MethodGet, "/api/settings/requests/people", ""); w.Code != http.StatusForbidden {
		t.Errorf("a user's people -> %d", w.Code)
	}
}
