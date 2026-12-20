package store

import (
	"context"
	"encoding/json"
	"slices"
	"testing"
)

// The answer always carries the four keys, each a count, a zero too.
func TestSkippedByAlwaysHasFourKeys(t *testing.T) {
	out, err := json.Marshal(SkippedBy{})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"inLibrary":0,"onTheWay":0,"awaiting":0,"notFound":0}`; string(out) != want {
		t.Errorf("%s, want %s", out, want)
	}
}

// setState puts a target in a state the test needs, whatever it was.
func setState(t *testing.T, s *Store, id, state string) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), `UPDATE acquisition_targets SET state = $2 WHERE id = $1`, id, state); err != nil {
		t.Fatal(err)
	}
}

// A grab request says why each target it did not queue was left out: every
// reason alone, the order where two apply, an id sent twice, and the sum.
func TestRequestTargetGrabsSaysWhy(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	_, eps := series(t, s, 31, 9)
	// eps[0] wanted, [1] failed, [2] held, [3] grabbed, [4] downloaded, [5] waiting
	_ = s.HoldTarget(ctx, Hold{TargetID: eps[2], ItemID: "x"})
	setState(t, s, eps[1], TargetFailed)
	setState(t, s, eps[3], TargetGrabbed)
	setState(t, s, eps[4], TargetDownloaded)
	setState(t, s, eps[5], TargetWaiting)

	queued, by, err := s.RequestTargetGrabsWhy(ctx, []string{eps[0], eps[1], eps[2], eps[3], eps[4], eps[5], "no-such-target"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{eps[0], eps[1]}; !slices.Equal(queued, want) {
		t.Errorf("queued %v, want %v", queued, want)
	}
	if want := (SkippedBy{InLibrary: 1, OnTheWay: 3, NotFound: 1}); by != want {
		t.Errorf("skipped by %+v, want %+v", by, want)
	}
	if by.Total() != 5 {
		t.Errorf("the four counts sum to %d, want the 5 left out", by.Total())
	}
}

func TestRequestTargetGrabsSaysAwaiting(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	id, eps := series(t, s, 32, 3)
	if _, err := s.pool.Exec(ctx, `UPDATE titles SET origin = $2 WHERE id = $1`, id, OriginRequest); err != nil {
		t.Fatal(err)
	}
	queued, by, err := s.RequestTargetGrabsWhy(ctx, eps)
	if err != nil {
		t.Fatal(err)
	}
	if len(queued) != 0 || by != (SkippedBy{Awaiting: 3}) {
		t.Errorf("queued %v, skipped by %+v, want none queued and 3 awaiting", queued, by)
	}
}

// Where two reasons apply the first of this order counts: no target, then the
// state (held, or on the way), then awaiting approval.
func TestRequestTargetGrabsReasonOrder(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	id, eps := series(t, s, 33, 3)
	if _, err := s.pool.Exec(ctx, `UPDATE titles SET origin = $2 WHERE id = $1`, id, OriginRequest); err != nil {
		t.Fatal(err)
	}
	_ = s.HoldTarget(ctx, Hold{TargetID: eps[0], ItemID: "x"})
	setState(t, s, eps[1], TargetGrabbed)
	// eps[2] is wanted and only awaiting; eps[0] is held and awaiting; eps[1] on the way and awaiting.
	queued, by, err := s.RequestTargetGrabsWhy(ctx, append(eps, "no-such-target"))
	if err != nil {
		t.Fatal(err)
	}
	if want := (SkippedBy{InLibrary: 1, OnTheWay: 1, Awaiting: 1, NotFound: 1}); len(queued) != 0 || by != want {
		t.Errorf("queued %v, skipped by %+v, want %+v", queued, by, want)
	}
}

// A target whose title is gone cannot be queued: it counts as not found, and a
// wanted target of a title that is there is queued beside it.
func TestRequestTargetGrabsTitleGoneIsNotFound(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	gone, goneEps := series(t, s, 35, 2)
	_, kept := series(t, s, 36, 1)
	if _, err := s.pool.Exec(ctx, `DELETE FROM titles WHERE id = $1`, gone); err != nil {
		t.Fatal(err)
	}
	queued, by, err := s.RequestTargetGrabsWhy(ctx, append(append([]string{}, goneEps...), kept...))
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(queued, kept) || by != (SkippedBy{NotFound: 2}) {
		t.Errorf("queued %v, skipped by %+v, want only %v queued and 2 not found", queued, by, kept)
	}
	if by.Total() != 2 {
		t.Errorf("the four counts sum to %d, want 2", by.Total())
	}
}

// An id sent twice is one target: queued once, or skipped once, and the old
// call keeps what it returns.
func TestRequestTargetGrabsDistinct(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	_, eps := series(t, s, 34, 3)
	_ = s.HoldTarget(ctx, Hold{TargetID: eps[2], ItemID: "x"})
	queued, by, err := s.RequestTargetGrabsWhy(ctx, []string{eps[1], eps[0], eps[1], eps[2], eps[2], "no-such-target", "no-such-target"})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{eps[1], eps[0]}; !slices.Equal(queued, want) {
		t.Errorf("queued %v, want %v (distinct, in the order sent)", queued, want)
	}
	if want := (SkippedBy{InLibrary: 1, NotFound: 1}); by != want {
		t.Errorf("skipped by %+v, want %+v", by, want)
	}
	if q, err := s.RequestTargetGrabs(ctx, []string{eps[0]}); err != nil || len(q) != 1 {
		t.Errorf("RequestTargetGrabs keeps its result: %v %v", q, err)
	}
}
