package app

import (
	"context"
	"reflect"
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

// Who asked and how many more is for an admin alone (laedeli/acquire#57): a
// person who is not an admin gets no names and no count, an admin both. No
// database: every asker here carries a name.
func TestOnlyAnAdminIsToldWhoAskedAndHowManyMore(t *testing.T) {
	s := &Service{}
	askers := []store.Asker{{Sub: "a", Name: "Ada Example"}, {Sub: "b"}, {Sub: "c", Name: "Vic Example"}}
	for _, c := range []struct {
		name string
		by   Requester
	}{
		{"a person who asked", Requester{Sub: "a"}},
		{"a person who did not", Requester{Sub: "z"}},
		{"a person with the apps flag", Requester{Sub: "a", Apps: true}},
	} {
		if names, more := s.askedBy(context.Background(), c.by, RequestView{}, askers, cardNoteMax); names != nil || more != nil {
			t.Errorf("%s is told %q and %v more", c.name, names, more)
		}
	}
	names, more := s.askedBy(context.Background(), Requester{Sub: "x", Admin: true}, RequestView{}, askers, cardNoteMax)
	if !reflect.DeepEqual(names, []string{"Ada Example", "Vic Example"}) || more == nil || *more != 1 {
		t.Errorf("an admin is told %q and %v more, want the two names and 1 more", names, more)
	}
}
