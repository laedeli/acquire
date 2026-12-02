package sitedef

import (
	"strings"
	"testing"
	"time"
)

// A page nested deep — two MiB, a <div> or a <a> open in every few bytes —
// is read, or refused as no page, in a moment, not minutes: the parser of an
// older golang.org/x/net took quadratic time or worse over it (more than two
// minutes for this one); the one in use refuses a page nested deeper than 512.
func TestDeeplyNestedPageParsesInTime(t *testing.T) {
	for _, unit := range []string{"<div>", "<a>", "<b><i>", "<table><tr><td>", "<p><font>"} {
		body := []byte("<html><body>" + strings.Repeat(unit, (2<<20)/len(unit)))
		start := time.Now()
		_, _ = parseHTML(body)
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("%s nested %d deep: parsed in %v", unit, (2<<20)/len(unit), d)
		}
	}
}
