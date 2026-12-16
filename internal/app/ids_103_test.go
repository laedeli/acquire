package app

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

// Account ids on a request (laedeli/acquire#103): requestedBy is the asker's
// account id and decidedBy the deciding admin's, or a rule's. Anyone but an
// admin gets requestedBy on their own requests alone, and decidedBy only where
// a rule decided; an admin gets both.

func idViews() []RequestView {
	return []RequestView{
		{Wanted: store.Wanted{ID: "w-own", Title: "Own Words", RequestedBy: "account-77", Approval: store.ApprovalApproved, DecidedBy: "account-99"}},
		{Wanted: store.Wanted{ID: "w-other", Title: "Other Words", RequestedBy: "account-78", Approval: store.ApprovalApproved, DecidedBy: store.RuleDecider + "rule-5", RuleName: "Friends"}},
		{Wanted: store.Wanted{ID: "w-declined", Title: "Declined Words", RequestedBy: "account-79", Approval: store.ApprovalDeclined, DecidedBy: "account-99"}},
	}
}

func TestConsoleViewsSendNoOtherAccountIds(t *testing.T) {
	svc := &Service{}
	for _, c := range []struct {
		name string
		by   Requester
		// requestedBy and decidedBy as sent, by request id
		requestedBy, decidedBy map[string]string
	}{
		{"a user",
			Requester{Sub: "account-77"},
			map[string]string{"w-own": "account-77", "w-other": "", "w-declined": ""},
			map[string]string{"w-own": "", "w-other": store.RuleDecider + "rule-5", "w-declined": ""}},
		{"a caller with no subject",
			Requester{},
			map[string]string{"w-own": "", "w-other": "", "w-declined": ""},
			map[string]string{"w-own": "", "w-other": store.RuleDecider + "rule-5", "w-declined": ""}},
		{"an admin",
			Requester{Sub: "account-1", Admin: true},
			map[string]string{"w-own": "account-77", "w-other": "account-78", "w-declined": "account-79"},
			map[string]string{"w-own": "account-99", "w-other": store.RuleDecider + "rule-5", "w-declined": "account-99"}},
	} {
		got := svc.ConsoleViews(context.Background(), idViews(), c.by)
		for _, v := range got {
			if v.RequestedBy != c.requestedBy[v.ID] {
				t.Errorf("%s sees requestedBy %q on %s, want %q", c.name, v.RequestedBy, v.ID, c.requestedBy[v.ID])
			}
			if v.DecidedBy != c.decidedBy[v.ID] {
				t.Errorf("%s sees decidedBy %q on %s, want %q", c.name, v.DecidedBy, v.ID, c.decidedBy[v.ID])
			}
			// What an answer carries as JSON: no field, not an empty one.
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			var m map[string]any
			if err := json.Unmarshal(b, &m); err != nil {
				t.Fatal(err)
			}
			if _, has := m["requestedBy"]; has != (c.requestedBy[v.ID] != "") {
				t.Errorf("%s: requestedBy present in the JSON of %s: %v", c.name, v.ID, has)
			}
		}
	}
}

// The words a request was made with are read from the real account id, before
// it is left out of the answer: its writer's own read as theirs, another's as
// the neutral words.
func TestAccountIdsLeftOutAfterTheWordsAreRead(t *testing.T) {
	svc := &Service{}
	got := svc.ConsoleViews(context.Background(), idViews(), Requester{Sub: "account-77"})
	for _, v := range got {
		want := map[string]string{"w-own": "Own Words", "w-other": neutralTitleTheirs, "w-declined": neutralTitleTheirs}[v.ID]
		if v.Title != want {
			t.Errorf("%s reads %q, want %q", v.ID, v.Title, want)
		}
	}
}

// A title's page keeps its own rule: mine from the real id, decidedBy an
// admin's alone but for a rule's.
func TestTheTitlePageKeepsItsAccountIdRule(t *testing.T) {
	for _, c := range []struct {
		by        Requester
		v         RequestView
		mine      bool
		decidedBy string
	}{
		{Requester{Sub: "account-77"}, idViews()[0], true, ""},
		{Requester{Sub: "account-77"}, idViews()[1], false, store.RuleDecider + "rule-5"},
		{Requester{Sub: "account-1", Admin: true}, idViews()[0], false, "account-99"},
	} {
		p := pageRequestOf(c.v.SeenBy(c.by), c.by)
		if p.Mine != c.mine || p.DecidedBy != c.decidedBy {
			t.Errorf("%+v on %s: mine %v decidedBy %q, want %v %q", c.by, c.v.ID, p.Mine, p.DecidedBy, c.mine, c.decidedBy)
		}
	}
}
