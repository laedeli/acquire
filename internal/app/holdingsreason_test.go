package app

import (
	"bytes"
	"context"
	"log"
	"net/http"
	"strings"
	"testing"

	"github.com/laedeli/acquire/internal/katalog"
)

// What a client reads of each kind of stored reason.
func TestHoldingsReasonFor(t *testing.T) {
	const marker = "MARKER-7f3a"
	noIdentity := heldWithoutIdentity{katalog.ListedTitle{ItemID: "i1", Title: "A Title"}}.Error()
	for _, c := range []struct {
		name, in, want string
	}{
		{"empty", "", ""},
		{"unsupported", holdingsUnsupported, holdingsUnsupported},
		{"without an identity", noIdentity, noIdentity},
		{"refused 401", (&katalog.HoldingsError{Code: http.StatusUnauthorized}).Error(), HoldingsRefused},
		{"refused 403", (&katalog.HoldingsError{Code: http.StatusForbidden}).Error(), HoldingsRefused},
		{"refused while asking", "could not ask the catalog: " + (&katalog.HoldingsError{Code: http.StatusUnauthorized}).Error(), HoldingsRefused},
		{"down", (&katalog.HoldingsError{Code: http.StatusServiceUnavailable, Body: marker}).Error(), HoldingsUnreachable},
		{"network", "could not ask the catalog: dial tcp " + marker + "@127.0.0.1:1: connection refused", HoldingsUnreachable},
		{"a listing that could not be read", "the catalog's titles without an identity could not be read: " + marker, HoldingsUnreachable},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := HoldingsReasonFor(c.in); got != c.want {
				t.Errorf("HoldingsReasonFor(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}

// The console picks the line for a reason by looking for a word in it
// (holdingsReason in web/src/views/Missing.tsx): each of the four non-empty
// answers holds the word it looks for.
func TestHoldingsReasonForHoldsTheWordsTheConsoleReads(t *testing.T) {
	for _, c := range []struct{ name, in, word string }{
		{"without an identity", heldWithoutIdentity{katalog.ListedTitle{ItemID: "i1", Title: "A Title"}}.Error(), "without an identity"},
		{"does not answer holdings", holdingsUnsupported, "does not answer holdings"},
		{"refused", (&katalog.HoldingsError{Code: http.StatusForbidden}).Error(), "refused"},
		{"unreachable", "dial tcp: connection refused", "unreachable"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := strings.ToLower(HoldingsReasonFor(c.in)); !strings.Contains(got, c.word) {
				t.Errorf("the answer %q does not hold %q", got, c.word)
			}
		})
	}
}

// A catalog that goes away in the middle of a run fails every title left: the
// first holdingsLogged failures are written in full, the closing line says
// how many were not.
func TestReconcileHoldingsLogsTheFirstFailuresOnly(t *testing.T) {
	r := newTargetRig(t)
	ctx := context.Background()
	const titles = holdingsLogged + 3
	var ids []string
	for i := range titles {
		ti, _ := track(t, r.svc, int64(7000+i), "Show "+string(rune('A'+i)), 1, false)
		ids = append(ids, ti.ID)
	}
	// the probe answers, every lookup finds nothing and the listing that
	// settles it is down: each title fails
	r.api.set(func(h *holdingsAPI) { h.listingDown = true })
	out := loggedApp(t, func() {
		run, err := r.svc.ReconcileHoldings(ctx, ids...)
		if err != nil || run.Failed != titles {
			t.Fatalf("run: %+v %v", run, err)
		}
	})
	if n := strings.Count(out, "acquire holdings: title "); n != holdingsLogged {
		t.Errorf("%d failures written, want %d:\n%s", n, holdingsLogged, out)
	}
	if !strings.Contains(out, "3 failure(s) not written") {
		t.Errorf("the closing line does not count the 3 left out:\n%s", out)
	}
	// a run whose failures all fit says nothing of it
	out = loggedApp(t, func() { _, _ = r.svc.ReconcileHoldings(ctx, ids[0]) })
	if strings.Contains(out, "not written") {
		t.Errorf("a run of one failure counts some left out:\n%s", out)
	}
}

// loggedApp is what fn writes to the standard log.
func loggedApp(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(prev)
	fn()
	return buf.String()
}
