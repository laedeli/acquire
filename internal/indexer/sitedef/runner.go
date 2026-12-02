package sitedef

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/laedeli/acquire/internal/indexer"
	"github.com/laedeli/acquire/internal/release"
)

// Runner is a site as a search source: it answers acquire's queries with
// acquire's releases, tagged with the source.
type Runner struct {
	Site *Site
	ID   int64
	Name string
}

// Search runs a query and returns its releases.
//
// It answers by ctx's deadline whatever the site does: a search that runs
// past it is given up on — reported as a site that did not answer in time,
// its rows dropped — so no site holds what a search waits on (a request slot,
// the search's own deadline) longer than its share. What the given-up search
// still does stops at its next look at ctx.
func (r Runner) Search(ctx context.Context, q indexer.Query) ([]release.Release, error) {
	type result struct {
		rows []Row
		err  error
	}
	done := make(chan result, 1)
	go func() {
		rows, err := r.Site.Search(ctx, q)
		done <- result{rows, err}
	}()
	var res result
	select {
	case res = <-done:
	case <-ctx.Done():
		// A search that was only waiting its turn comes back at once,
		// saying so; one still reading the answer is given up on.
		select {
		case res = <-done:
		case <-time.After(50 * time.Millisecond):
			return nil, &indexer.Error{Kind: indexer.KindUnavailable, Msg: "the site did not answer within the search's time"}
		}
	}
	rows, err := res.rows, res.err
	if err != nil {
		return nil, err
	}
	out := make([]release.Release, 0, len(rows))
	for _, row := range rows {
		out = append(out, row.Release(r.ID, r.Name))
	}
	if q.Limit > 0 && len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}

// TestResult is what a test of a site found, in plain words.
type TestResult struct {
	// Login is how the login went: "not needed", "logged in" or "failed".
	Login string `json:"login"`
	// Rows counts the results a search without keywords found.
	Rows int `json:"rows"`
	// Titles are the first few of them.
	Titles []string `json:"titles"`
	// Message says what happened in a sentence.
	Message string `json:"message"`
	// Error is why the test failed, "" when it did not.
	Error string `json:"error,omitempty"`
	// Kind is the failure's kind, for the source's health.
	Kind indexer.Kind `json:"-"`
	Err  error        `json:"-"`
}

// Test logs in afresh when the definition has a login, then runs one search
// without keywords — what the site lists newest — and says what happened.
func (s *Site) Test(ctx context.Context) (res TestResult) {
	res = TestResult{Login: "not needed", Titles: []string{}}
	defer func() {
		if p := recover(); p != nil {
			err := s.fault(p)
			res.Error, res.Message, res.Kind, res.Err = err.Error(), err.Error(), indexer.KindOther, err
		}
	}()
	if why := s.def.CannotRun(); why != "" {
		res.Error = "cannot run here: " + why
		res.Message = res.Error
		res.Kind = indexer.KindOther
		return res
	}
	if s.def.HasLogin() {
		err := s.lockLogin(ctx)
		if err == nil {
			s.mu.Lock()
			s.loggedIn = false
			s.mu.Unlock()
			err = s.login(ctx)
			s.unlockLogin()
		}
		if err != nil {
			res.Login, res.Error, res.Kind, res.Err = "failed", err.Error(), indexer.KindOf(err), err
			res.Message = err.Error()
			return res
		}
		res.Login = "logged in"
	}
	rows, err := s.Search(ctx, indexer.Query{Kind: "search", Limit: 100})
	if err != nil {
		res.Error, res.Kind, res.Err = err.Error(), indexer.KindOf(err), err
		if strings.HasPrefix(err.Error(), LoginFailed) {
			res.Login = "failed"
		}
		res.Message = err.Error()
		if res.Login == "logged in" {
			res.Message = "logged in, but the search failed: " + err.Error()
		}
		return res
	}
	res.Rows = len(rows)
	for i := 0; i < len(rows) && i < 5; i++ {
		res.Titles = append(res.Titles, rows[i].Title)
	}
	prefix := ""
	if res.Login == "logged in" {
		prefix = "logged in; "
	}
	switch res.Rows {
	case 0:
		res.Message = prefix + "the site answered, but a search without keywords listed nothing"
	case 1:
		res.Message = prefix + "a search without keywords found 1 release"
	default:
		res.Message = prefix + "a search without keywords found " + itoa(res.Rows) + " releases"
	}
	return res
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// fault is a panic while running a definition, as that call's error: one
// definition's fault is its source's, never the process's.
func (s *Site) fault(p any) error {
	return &indexer.Error{Kind: indexer.KindOther, Msg: s.Redact("the engine failed on this site's definition or answer: " + clip(fmt.Sprint(p), 200))}
}

// guard turns a panic into err.
func (s *Site) guard(err *error) {
	if p := recover(); p != nil {
		*err = s.fault(p)
	}
}
