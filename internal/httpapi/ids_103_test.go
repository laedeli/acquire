package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

// Account ids on a request (laedeli/acquire#103): requestedBy is the asker's
// account id, decidedBy the deciding admin's or a rule's. Anyone but an admin
// gets requestedBy on their own requests alone and decidedBy only where a rule
// decided; an admin gets both. The routes that answer a request to a caller
// who is not an admin are the list and the one that makes a request; the
// others (approve, decline, the requester's correction) are an admin's.
func TestAccountIdsOnTheRequestsAnswers(t *testing.T) {
	s, st := testServer(t)
	admin, user := []string{"zaentrum-admin"}, []string{"zaentrum-user"}
	ctx := context.Background()

	asked := func(tmdb, title, sub string) map[string]any {
		w := asPerson(s.createWanted, http.MethodPost, "/api/wanted",
			`{"tmdbId":`+tmdb+`,"mediaType":"series","title":"`+title+`"}`, sub, "", user)
		if w.Code != http.StatusCreated {
			t.Fatalf("%s asks for %s -> %d %s", sub, title, w.Code, w.Body.String())
		}
		return object(t, w)
	}
	byAdmin := asked("990401", "Example Admin Saga", "sub-uma")
	byRule := asked("990402", "Example Rule Saga", "sub-vic")
	waiting := asked("990403", "Example Waiting Saga", "sub-vic")

	// An admin approves the first; a rule approved the second.
	w := asPerson(s.decideWanted(true), http.MethodPost, "/api/wanted/x/approve", "", "sub-admin", "", admin, "id", byAdmin["id"].(string))
	if got := object(t, w); w.Code != http.StatusOK || got["decidedBy"] != "sub-admin" || got["requestedBy"] != "sub-uma" {
		t.Fatalf("an admin approves -> %d %s", w.Code, w.Body.String())
	}
	if err := st.DecideWanted(ctx, byRule["id"].(string), store.ApprovalAwaiting, store.ApprovalApproved, store.RuleDecider+"rule-5"); err != nil {
		t.Fatal(err)
	}

	// A user cannot call the admin's routes.
	for name, h := range map[string]http.HandlerFunc{"approve": s.decideWanted(true), "decline": s.decideWanted(false), "requester": s.setRequester} {
		if w := asPerson(h, http.MethodPost, "/", `{"name":"Someone"}`, "sub-uma", "", user, "id", byAdmin["id"].(string)); w.Code != http.StatusForbidden {
			t.Errorf("a user calls %s -> %d", name, w.Code)
		}
	}

	type ids struct{ requestedBy, decidedBy string }
	idsOf := func(m map[string]any) ids {
		a, _ := m["requestedBy"].(string)
		d, _ := m["decidedBy"].(string)
		return ids{a, d}
	}
	list := func(sub string, roles []string) map[string]ids {
		w := asPerson(s.listWanted, http.MethodGet, "/api/wanted", "", sub, "", roles)
		var items []map[string]any
		if err := json.Unmarshal(w.Body.Bytes(), &items); err != nil {
			t.Fatalf("GET /api/wanted -> %d %q", w.Code, w.Body.String())
		}
		out := map[string]ids{}
		for _, x := range items {
			out[x["id"].(string)] = idsOf(x)
			// The field is left out, not sent empty.
			if _, has := x["requestedBy"]; has && x["requestedBy"] == "" {
				t.Errorf("an empty requestedBy sent on %v", x["id"])
			}
		}
		return out
	}
	a, r, q := byAdmin["id"].(string), byRule["id"].(string), waiting["id"].(string)
	for _, c := range []struct {
		who  string
		sub  string
		role []string
		want map[string]ids
	}{
		{"the user who asked first", "sub-uma", user, map[string]ids{a: {"sub-uma", ""}, r: {"", store.RuleDecider + "rule-5"}, q: {"", ""}}},
		{"the user who asked the others", "sub-vic", user, map[string]ids{a: {"", ""}, r: {"sub-vic", store.RuleDecider + "rule-5"}, q: {"sub-vic", ""}}},
		{"a caller with no role", "sub-wes", nil, map[string]ids{a: {"", ""}, r: {"", store.RuleDecider + "rule-5"}, q: {"", ""}}},
		{"an admin", "sub-admin", admin, map[string]ids{a: {"sub-uma", "sub-admin"}, r: {"sub-vic", store.RuleDecider + "rule-5"}, q: {"sub-vic", ""}}},
	} {
		got := list(c.sub, c.role)
		for id, want := range c.want {
			if got[id] != want {
				t.Errorf("%s gets %+v on %s, want %+v", c.who, got[id], id, want)
			}
		}
	}

	// Asking again answers the request there is, as the caller may see it.
	again := func(sub string, roles []string) map[string]any {
		w := asPerson(s.createWanted, http.MethodPost, "/api/wanted", `{"tmdbId":990403,"mediaType":"series","title":"Example Waiting Saga"}`, sub, "", roles)
		if w.Code != http.StatusOK {
			t.Fatalf("%s asks again -> %d %s", sub, w.Code, w.Body.String())
		}
		return object(t, w)
	}
	if got := idsOf(again("sub-uma", user)); got != (ids{}) {
		t.Errorf("another user asking again gets %+v", got)
	}
	if got := idsOf(again("sub-vic", user)); got != (ids{"sub-vic", ""}) {
		t.Errorf("the user asking again gets %+v", got)
	}
	// An admin's asking approves a request that awaits approval: they decided it.
	if got := idsOf(again("sub-admin", admin)); got != (ids{"sub-vic", "sub-admin"}) {
		t.Errorf("an admin asking again gets %+v", got)
	}
}
