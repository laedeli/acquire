package httpapi

import (
	"testing"
	"unicode/utf8"

	"github.com/laedeli/acquire/internal/app"
)

// The words acquire gives the apps (laedeli/acquire#50): one list of a
// request's states, the same on a card's badge, in a status and in the
// status fact, a word of 12 characters at the most each.
func TestTheStateWordsAreOneList(t *testing.T) {
	want := map[string]string{
		app.StateAwaiting:  "requested",
		app.StateAsked:     "searching",
		app.StateComing:    "on the way",
		app.StatePreparing: "preparing",
		app.StateHeld:      "in library",
		app.StateFailed:    "failed",
		app.StateDeclined:  "declined",
	}
	doc := appsSectionDoc()
	var badges, statuses, facts []map[string]string
	for _, c := range doc.Contributions {
		s := c.Show
		if s.Card != nil && s.Card.Badge != nil {
			badges = append(badges, s.Card.Badge.Values)
		}
		for _, r := range s.Rows {
			if r.Card != nil && r.Card.Badge != nil {
				badges = append(badges, r.Card.Badge.Values)
			}
		}
		for _, g := range s.Sections {
			if g.Card != nil && g.Card.Badge != nil {
				badges = append(badges, g.Card.Badge.Values)
			}
		}
		if s.Status != nil {
			statuses = append(statuses, s.Status.Values)
		}
		if s.Row != nil && s.Row.Status != nil {
			statuses = append(statuses, s.Row.Status.Values)
		}
		for _, f := range s.Facts {
			if f.Label == "status" {
				facts = append(facts, f.Values)
			}
		}
	}
	if len(badges) == 0 || len(statuses) == 0 || len(facts) != 2 {
		t.Fatalf("badges %d, statuses %d, status facts %d", len(badges), len(statuses), len(facts))
	}
	for state, word := range want {
		t.Run(state, func(t *testing.T) {
			if n := utf8.RuneCountInString(word); n > 12 {
				t.Errorf("%q: %d characters, a badge takes 12", word, n)
			}
			for what, lists := range map[string][]map[string]string{"badge": badges, "status": statuses, "fact": facts} {
				for i, l := range lists {
					if l[state] != word {
						t.Errorf("%s %d says %q, want %q", what, i, l[state], word)
					}
				}
			}
		})
	}
	for what, lists := range map[string][]map[string]string{"badge": badges, "status": statuses, "fact": facts} {
		for i, l := range lists {
			if len(l) != len(want) {
				t.Errorf("%s %d has %d words, want %d: %v", what, i, len(l), len(want), l)
			}
		}
	}
}

// A title's facts on its section and on its page: the first six of #50's
// order, as many as 19.3.5 takes, each one value.
func TestTheFactsOfATitle(t *testing.T) {
	order := []string{"status", "kind", "year", "length", "genres", "episodes"}
	n := 0
	for _, c := range appsSectionDoc().Contributions {
		if c.Show.Template != "facts" && c.Show.Template != "detail" {
			continue
		}
		n++
		fs := c.Show.Facts
		if len(fs) != len(order) || len(fs) > 6 {
			t.Fatalf("%s: %d facts, want %d", c.Key, len(fs), len(order))
		}
		for i, f := range fs {
			if f.Label != order[i] || utf8.RuneCountInString(f.Label) > 24 {
				t.Errorf("%s: fact %d is %q, want %q", c.Key, i, f.Label, order[i])
			}
		}
		if fs[1].Text != "{kind}" || fs[2].Text != "{year}" || fs[3].Text != "{length}" || fs[4].Text != "{genres}" ||
			fs[5].Text != "{episodes}" {
			t.Errorf("%s: the facts' places: %+v", c.Key, fs)
		}
	}
	if n != 2 {
		t.Errorf("%d contributions with facts, want the section and the page", n)
	}
}
