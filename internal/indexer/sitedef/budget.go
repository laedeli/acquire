package sitedef

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// A site's answer is data a stranger wrote; reading it must take bounded
// time and memory whatever it holds. Besides the caps on an answer's size and
// rows, a search's expressions together get regexBudget, each match at most
// regexTimeout: an expression a definition writes innocently can backtrack
// for long over an answer made for it. A search also stops between rows and
// between fields once its context is done.
const (
	maxRows     = 1000
	regexBudget = 3 * time.Second
)

// runState is what one search (or one release file's fetch) may still spend.
type runState struct {
	ctx  context.Context
	mu   sync.Mutex
	left time.Duration
}

func newRun(ctx context.Context) *runState {
	return &runState{ctx: ctx, left: regexBudget}
}

// errBudget is a search whose expressions spent their time.
var errBudget = fmt.Errorf("the definition's expressions spent their %v on this answer", regexBudget)

// stopped says why reading should stop: the context done, or the budget
// spent; nil to go on.
func (r *runState) stopped() error {
	if r == nil {
		return nil
	}
	if err := r.ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.left <= 0 {
		return errBudget
	}
	return nil
}

// regex runs one match against the budget.
func (r *runState) regex(f func() error) error {
	if r == nil {
		return f()
	}
	if err := r.stopped(); err != nil {
		return err
	}
	start := time.Now()
	err := f()
	r.mu.Lock()
	r.left -= time.Since(start)
	r.mu.Unlock()
	return err
}

// stopError tells a stop from a field's own failure.
func stopError(err error) bool {
	return errors.Is(err, errBudget) || errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded)
}
