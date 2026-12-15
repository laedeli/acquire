package httpapi

import (
	"testing"

	"github.com/laedeli/acquire/internal/app"
)

// The withdraw question is the list's attribute and the title; the requests
// page declares no empty line (laedeli/acquire#62): every app writes its own
// heading, and the portal takes a list with none.
func TestTheWithdrawQuestionIsATermAndTheRequestsPageHasNoEmptyLine(t *testing.T) {
	var asked, found bool
	for _, c := range appsSectionDoc().Contributions {
		for _, a := range c.Show.Actions {
			if a.Key != "withdraw" {
				continue
			}
			asked = true
			if a.Confirm == nil || a.Confirm.Text != app.WithdrawQuestion || app.WithdrawQuestion != "request: {title}" {
				t.Errorf("the withdraw question: %+v", a.Confirm)
			}
		}
		if c.Key == "requests" {
			found = true
			if c.Show.Empty != "" {
				t.Errorf("the requests page declares an empty line, the apps write their own: %q", c.Show.Empty)
			}
		}
	}
	if !asked || !found {
		t.Fatalf("the withdraw action (%v) or the requests page (%v) is missing", asked, found)
	}
}
