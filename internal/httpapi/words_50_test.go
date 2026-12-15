package httpapi

import (
	"fmt"
	"reflect"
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
	if len(badges) == 0 || len(statuses) == 0 || len(facts) != 1 {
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

// What a place declares of a title (laedeli/acquire#50): the section of a
// library title is the request there is for it, six facts at the most (19.3.5),
// each in the states it belongs to; the page of a title not held is four
// values that explain themselves without a name, as the apps draw its facts
// in one line (19.5.4), with no status and no count.
func TestTheFactsOfATitle(t *testing.T) {
	type fact struct{ label, text, when string }
	whenOf := func(f appsFact) string {
		if f.When == nil {
			return ""
		}
		return fmt.Sprint(f.When.Path, f.When.Is)
	}
	counting := "requested[asked coming preparing]"
	want := map[string][]fact{
		"this-title": {{"status", "{requested}", ""}, {"episodes", "{episodes}", counting}, {"held", "{heldEpisodes}", counting},
			{"time left", "{timeLeft}", "requested[coming]"}, {"reason", "{reason}", "requested[failed]"}, {"asked by", "{askedBy}", ""}},
		"title": {{"kind", "{kind}", ""}, {"year", "{year}", ""}, {"length", "{length}", ""}, {"genres", "{genres}", ""}},
	}
	seen := 0
	for _, c := range appsSectionDoc().Contributions {
		if c.Show.Template != "facts" && c.Show.Template != "detail" {
			continue
		}
		seen++
		fs := c.Show.Facts
		if len(fs) > 6 {
			t.Errorf("%s: %d facts, a place takes six", c.Key, len(fs))
		}
		var got []fact
		for _, f := range fs {
			got = append(got, fact{f.Label, f.Text, whenOf(f)})
			if utf8.RuneCountInString(f.Label) > 24 {
				t.Errorf("%s: the label %q is over 24 characters", c.Key, f.Label)
			}
		}
		if !reflect.DeepEqual(got, want[c.Key]) {
			t.Errorf("%s: the facts are %v, want %v", c.Key, got, want[c.Key])
		}
	}
	if seen != 2 {
		t.Errorf("%d contributions with facts, want the section and the page", seen)
	}
}

// The section of a library title: none while nobody asked for the title
// (nothing of the title itself is answered, and no fact has a value), and
// the request's facts, in their states, while there is a request; anyone
// but an admin is not told who asked.
func TestTheSectionIsTheRequestAlone(t *testing.T) {
	e := newAppsRig(t)
	e.seed()
	// Sintel: in the library, nobody asked.
	v, body := e.read(userA, "/api/apps/library/movie/45745")
	for _, key := range []string{"requested", "year", "length", "genres", "episodes", "heldEpisodes", "timeLeft", "reason", "askedBy"} {
		if at(v, key) != nil {
			t.Errorf("a title nobody asked for answers %q: %s", key, body)
		}
	}
	// Elephants Dream: asked for by A, awaiting approval.
	for sub, byAdmin := range map[string]bool{userA: false, admin1: true} {
		v, body = e.read(sub, "/api/apps/library/movie/9761")
		if at(v, "requested") != app.StateAwaiting || (at(v, "askedBy") != nil) != byAdmin {
			t.Errorf("the section of a title asked for, for %s: %s", sub, body)
		}
		for _, key := range []string{"year", "length", "genres"} {
			if at(v, key) != nil {
				t.Errorf("the section answers the title's %q: %s", key, body)
			}
		}
	}
}
