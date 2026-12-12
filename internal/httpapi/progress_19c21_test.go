package httpapi

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/laedeli/acquire/internal/app"
)

// The progress acquire declares (19.C21, 19.3.5, 19.6): on the list's row of
// the requests and on a title's page, nowhere else; each value a path into
// the answer that names one of the progress's numbers; a share and the other
// numbers named, so it is more than a text; its states only active, waiting
// and failed, one for each step acquire gives; its text a placeholder of the
// answer's words.
func TestApps19C21TheProgressIsDeclaredAsTheRulesWant(t *testing.T) {
	full := &app.AppsProgress{Step: app.ProgressComing}
	one, n := 1.0, int64(1)
	full.Share, full.Done, full.Total, full.Speed, full.Left = &one, &n, &n, &n, &n
	e := 1
	full.Episodes, full.Of, full.Words = &e, &e, "words"
	answers := map[string]any{
		"requests": app.AppsRequest{Progress: full},
		"title":    app.AppsDetail{Progress: full},
	}
	seen := map[string]bool{}
	for _, c := range appsSectionDoc().Contributions {
		var p *appsProgress
		switch {
		case c.Show.Row != nil && c.Show.Row.Progress != nil:
			p = c.Show.Row.Progress
			if c.Show.Template != "list" {
				t.Errorf("%q carries a progress on a %s's row", c.Key, c.Show.Template)
			}
		case c.Show.Progress != nil:
			p = c.Show.Progress
			if c.Show.Template != "detail" {
				t.Errorf("%q carries a progress on a %s", c.Key, c.Show.Template)
			}
		default:
			continue
		}
		seen[c.Key] = true
		raw, _ := json.Marshal(answers[c.Key])
		var doc map[string]any
		_ = json.Unmarshal(raw, &doc)
		resolves := func(what, path string) {
			t.Helper()
			var v any = doc
			for _, name := range strings.Split(path, ".") {
				m, ok := v.(map[string]any)
				if !ok {
					v = nil
					break
				}
				v = m[name]
			}
			if v == nil {
				t.Errorf("%q: the progress's %s %q names nothing in the answer %s", c.Key, what, path, raw)
			}
		}
		if p.Share == "" || p.Done == "" || p.Total == "" || p.Speed == "" || p.Left == "" || p.Episodes == nil {
			t.Errorf("%q: a progress that leaves out a number acquire gives: %+v", c.Key, p)
		}
		for what, path := range map[string]string{"share": p.Share, "done": p.Done, "total": p.Total, "speed": p.Speed, "left": p.Left,
			"episodes done": p.Episodes.Done, "episodes of": p.Episodes.Of, "when": p.When.Path} {
			if strings.ContainsAny(path, "{}") {
				t.Errorf("%q: the %s %q is a placeholder, not a path", c.Key, what, path)
			}
			resolves(what, path)
		}
		for what, text := range map[string]string{"text": p.Text, "state": p.State.Text} {
			if !strings.HasPrefix(text, "{") || !strings.HasSuffix(text, "}") {
				t.Errorf("%q: the %s %q is no placeholder of the answer", c.Key, what, text)
				continue
			}
			resolves(what, strings.Trim(text, "{}"))
		}
		if utf8.RuneCountInString(p.Text) > 40 {
			t.Errorf("%q: the progress's text has more than 40 characters", c.Key)
		}
		for _, step := range []string{app.ProgressComing, app.ProgressWaiting, app.ProgressFailed} {
			if p.State.States[step] == "" {
				t.Errorf("%q: the step %q has no state", c.Key, step)
			}
		}
		for step, state := range p.State.States {
			if state != "active" && state != "waiting" && state != "failed" {
				t.Errorf("%q: the step %q maps to %q", c.Key, step, state)
			}
		}
	}
	if !seen["requests"] || !seen["title"] || len(seen) != 2 {
		t.Errorf("the progress is on %v, want the requests' row and the title's page", seen)
	}
	if raw, _ := json.Marshal(appsSectionDoc()); len(raw) > 64<<10 {
		t.Errorf("the section has %d bytes, and 64 KiB at the most", len(raw))
	}
}
