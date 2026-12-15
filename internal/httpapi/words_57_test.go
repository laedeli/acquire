package httpapi

import (
	"slices"
	"testing"

	"github.com/laedeli/acquire/internal/app"
)

// What the descriptor says once an action is taken, and while discover has
// nothing (laedeli/acquire#57): the words of one list in the app package,
// naming no title and no source.
func TestTheToastsAndTheEmptyLineAreOneList(t *testing.T) {
	toasts := map[string]string{}
	empty := ""
	for _, c := range appsSectionDoc().Contributions {
		for _, a := range c.Show.Actions {
			if a.Done != nil {
				toasts[a.Key] = a.Done.Toast
			}
		}
		if c.Key == "discover" {
			empty = c.Show.Empty
		}
	}
	if len(toasts) != 2 || toasts["request"] != app.ToastRequested || toasts["withdraw"] != app.ToastWithdrawn {
		t.Errorf("the toasts: %v", toasts)
	}
	if empty != "" {
		t.Errorf("discover declares an empty line, the apps write their own: %q", empty)
	}
	for _, w := range []string{toasts["request"], toasts["withdraw"]} {
		if !slices.Contains(app.ActionWords, w) {
			t.Errorf("%q is not in the list", w)
		}
	}
}
