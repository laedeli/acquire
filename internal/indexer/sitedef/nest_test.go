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
// The race detector slows a parse down several times: the bound is ten times
// as long under it, still far below what the old parser took.
func TestDeeplyNestedPageParsesInTime(t *testing.T) {
	bound := 3 * time.Second
	if raceDetector {
		bound *= 10
	}
	for _, unit := range []string{"<div>", "<a>", "<b><i>", "<table><tr><td>", "<p><font>"} {
		body := []byte("<html><body>" + strings.Repeat(unit, (2<<20)/len(unit)))
		start := time.Now()
		_, _ = parseHTML(body)
		if d := time.Since(start); d > bound {
			t.Errorf("%s nested %d deep: parsed in %v", unit, (2<<20)/len(unit), d)
		}
	}
}
