package storage

import (
	"errors"
	"testing"
)

// A refusal that could not read the free space and holds no error says its words
// without the error's text, and does not panic.
func TestAnUnreadableRefusalWithNoErrorSaysItsWords(t *testing.T) {
	r := &Refusal{Kind: Unreadable}
	if got, want := r.Error(), "refusing grab: "; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if errors.Unwrap(r) != nil {
		t.Error("a refusal with no error wraps one")
	}
}

// A download the guard refused says what it measured as typed fields, and its
// text is what an operator read before.
func TestARefusalHasItsMeasuresAndItsText(t *testing.T) {
	const gb = int64(1) << 30
	at := func(n int64, err error) func(string) (int64, error) {
		return func(string) (int64, error) { return n, err }
	}
	for _, c := range []struct {
		name string
		g    Guard
		size int64
		kind RefusalKind
		text string
	}{
		{"no path", Guard{FreeAt: at(gb, nil)}, 1, Unreadable, "refusing grab: storage guard: no path configured"},
		{"unreadable", Guard{Path: "/m", FreeAt: at(0, errors.New("boom"))}, 1, Unreadable, "refusing grab: boom"},
		{"below the floor", Guard{Path: "/m", FloorBytes: 500 * gb, FreeAt: at(100*gb, nil)}, 1, BelowFloor,
			"refusing grab: 100.0 GB free is below the 500.0 GB floor"},
		{"no room", Guard{Path: "/m", HeadroomBytes: 50 * gb, FreeAt: at(60*gb, nil)}, 20 * gb, NoRoom,
			"refusing grab: needs 70.0 GB (20.0 GB + 50.0 GB headroom) but only 60.0 GB free"},
	} {
		err := c.g.Admit(c.size)
		var r *Refusal
		if !errors.As(err, &r) || r.Kind != c.kind || err.Error() != c.text {
			t.Errorf("%s: %v (%+v), want %q", c.name, err, r, c.text)
		}
	}
	if err := (Guard{Path: "/m", FreeAt: at(gb, nil)}).Admit(1); err != nil {
		t.Errorf("a download the disk takes: %v", err)
	}
	if r := (Guard{Path: "/m", FreeAt: at(0, errors.New("boom"))}).Admit(1); r == nil || errors.Unwrap(r) == nil {
		t.Errorf("an unreadable disk wraps what it could not read: %v", r)
	}
}
