package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// heldMovie makes a monitored movie the library holds as item and returns its
// title id and its target's.
func heldMovie(t *testing.T, s *Store, tmdb int64, item string) (string, string) {
	t.Helper()
	ctx := context.Background()
	if err := s.UpsertTitle(ctx, Title{TMDBID: tmdb, Kind: "movie", Title: "A Film", Year: 1999, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	id := TitleID("movie", tmdb)
	tid := TargetID(id, nil, nil)
	if err := s.UpsertTarget(ctx, Target{ID: tid, TitleID: id, Kind: "movie", Monitored: true, State: TargetWanted}); err != nil {
		t.Fatal(err)
	}
	if err := s.HoldTarget(ctx, Hold{TargetID: tid, ItemID: item, Source: "derived", Playable: true,
		Detail: "in the library as item " + item}); err != nil {
		t.Fatal(err)
	}
	return id, tid
}

// refusedFor fails unless err is a replace refused saying want.
func refusedFor(t *testing.T, what string, err error, want string) {
	t.Helper()
	var ng *NotGrabbableError
	if !errors.As(err, &ng) || !strings.Contains(ng.Error(), want) {
		t.Errorf("%s: %v, want it refused saying %q", what, err, want)
	}
}

// A grab that replaces a held title's file is reserved without moving its
// target: it stays held as the item, playable, with what it held; the grab
// names the item and is the replace's. One replacement of a file runs at a
// time; once its reservation is undone, another may be reserved.
func TestAReplaceGrabLeavesItsTargetHeld(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	title, tid := heldMovie(t, s, 7001, "item-1")
	before := stateOf(t, s, tid)

	g, err := s.ReserveReplaceGrab(ctx, TargetGrab{ID: TargetGrabPrefix + "1", TitleID: title, ReleaseTitle: "A.Film.1999.1080p.BluRay-G",
		Protocol: "usenet", Indexer: "example"}, tid, "item-1", 3)
	if err != nil {
		t.Fatal(err)
	}
	if g.State != GrabPending || g.Via != ReplaceVia || g.ReplacesItemID != "item-1" || len(g.TargetIDs) != 1 || g.TargetIDs[0] != tid {
		t.Fatalf("the reservation: %+v", g)
	}
	stored, err := s.GetTargetGrab(ctx, g.ID)
	if err != nil || stored.ReplacesItemID != "item-1" || stored.Via != ReplaceVia || stored.State != GrabPending {
		t.Fatalf("the grab as stored: %+v %v", stored, err)
	}
	after := stateOf(t, s, tid)
	if after.State != TargetHeld || after.HeldItemID != "item-1" || !after.HeldPlayable || after.ReservedBy != "" ||
		after.GrabID != before.GrabID || after.Detail != before.Detail {
		t.Fatalf("the target moved: %+v", after)
	}

	_, err = s.ReserveReplaceGrab(ctx, TargetGrab{ID: TargetGrabPrefix + "2", TitleID: title}, tid, "item-1", 3)
	refusedFor(t, "a second replacement", err, "another replacement of its file is under way ("+g.ID+")")

	// Bound to its job, it is under way still; given up, it is not.
	if _, err := s.BindTargetGrab(ctx, TargetGrab{ID: g.ID, Adapter: "nzbget", ClientJobID: "7"}, "grabbed", nil); err != nil {
		t.Fatal(err)
	}
	if st := stateOf(t, s, tid); st.State != TargetHeld || st.GrabID != before.GrabID {
		t.Fatalf("binding the replace moved its target: %+v", st)
	}
	_, err = s.ReserveReplaceGrab(ctx, TargetGrab{ID: TargetGrabPrefix + "2", TitleID: title}, tid, "item-1", 3)
	refusedFor(t, "a replacement while one is grabbed", err, "another replacement of its file is under way")
	if _, err := s.FreeTargetGrab(ctx, g.ID, "cancelled"); err != nil {
		t.Fatal(err)
	}
	if st := stateOf(t, s, tid); st.State != TargetHeld || st.HeldItemID != "item-1" {
		t.Fatalf("giving the replace up moved its target: %+v", st)
	}
	if _, err := s.ReserveReplaceGrab(ctx, TargetGrab{ID: TargetGrabPrefix + "3", TitleID: title}, tid, "item-1", 3); err != nil {
		t.Fatalf("a replacement once the first was given up: %v", err)
	}
	grabs, err := s.GrabsOf(ctx, tid, 10)
	if err != nil || len(grabs) != 2 || grabs[0].ID != TargetGrabPrefix+"3" || grabs[1].State != GrabFailed {
		t.Errorf("the target's grabs, newest first: %+v %v", grabs, err)
	}
	if err := s.ReleaseTargetGrab(ctx, TargetGrabPrefix+"3"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GetTargetGrab(ctx, TargetGrabPrefix+"3"); !errors.Is(err, ErrNotFound) {
		t.Errorf("an undone reservation stays: %v", err)
	}
}

// Only a file the library holds of one target, as the item the caller read,
// is replaced: a wanted target, one held as another item since, one held
// through another episode's file and one whose item's file covers other
// episodes are refused, saying why, and nothing is written; a target there is
// not is not found; and the cap on downloads at once holds as for any grab.
func TestWhatIsNotReplaced(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	title, tid := heldMovie(t, s, 7002, "item-1")
	reserve := func(titleID, target, item string, max int) error {
		_, err := s.ReserveReplaceGrab(ctx, TargetGrab{ID: newTestGrabID(), TitleID: titleID}, target, item, max)
		return err
	}

	refusedFor(t, "held as another item", reserve(title, tid, "item-0", 3), "the library holds it as item item-1 now, not as item item-0")
	if _, err := s.ReserveReplaceGrab(ctx, TargetGrab{ID: "tg_x"}, title+":nothing", "item-1", 3); !errors.Is(err, ErrNotFound) {
		t.Errorf("a target there is not: %v", err)
	}

	show, eps := series(t, s, 4711, 3)
	refusedFor(t, "a wanted episode", reserve(show, eps[0], "", 3), "it is wanted, not held: there is no file of it to replace")
	if err := s.HoldTarget(ctx, Hold{TargetID: eps[0], ItemID: "ep-1", Source: "grab"}); err != nil {
		t.Fatal(err)
	}
	if err := s.HoldTarget(ctx, Hold{TargetID: eps[1], ItemID: "ep-1", Via: "ep-1", Source: "grab"}); err != nil {
		t.Fatal(err)
	}
	refusedFor(t, "an episode held through another's file", reserve(show, eps[1], "ep-1", 3),
		"it is held through the file of item ep-1, which covers other episodes too")
	refusedFor(t, "an episode whose file covers another", reserve(show, eps[0], "ep-1", 3),
		"the file of item ep-1 covers other episodes too (S01E02)")
	if err := s.HoldTarget(ctx, Hold{TargetID: eps[2], ItemID: "ep-3", Source: "grab"}); err != nil {
		t.Fatal(err)
	}
	if err := reserve(show, eps[2], "ep-3", 3); err != nil {
		t.Errorf("an episode held by a file of its own: %v", err)
	}
	if n := countGrabs(t, s, show); n != 1 {
		t.Errorf("%d grab(s) of the series, want the one reserved alone", n)
	}

	// The cap: one grab pending already, at most one at once.
	var full *AtCapacityError
	if err := reserve(title, tid, "item-1", 1); !errors.As(err, &full) || full.InFlight != 1 || full.Max != 1 {
		t.Errorf("at the cap: %v", err)
	}
	if n := countGrabs(t, s, title); n != 0 {
		t.Errorf("a refused reservation wrote %d grab(s)", n)
	}
}

// What a replacement says goes on its target while the library holds it as
// the item replaced, and on no target it lost or holds as another item.
func TestReplaceSaidOnlyOnTheItemsTarget(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	title, tid := heldMovie(t, s, 7003, "item-1")
	g := TargetGrab{ID: TargetGrabPrefix + "9", TitleID: title, TargetIDs: []string{tid}, ReplacesItemID: "item-1"}
	if err := s.ReplaceSaid(ctx, g, "its file is being replaced"); err != nil {
		t.Fatal(err)
	}
	if st := stateOf(t, s, tid); st.Detail != "its file is being replaced" || st.State != TargetHeld {
		t.Errorf("held as the item: %+v", st)
	}
	if err := s.HoldTarget(ctx, Hold{TargetID: tid, ItemID: "item-2", Source: "derived", Detail: "in the library as item item-2"}); err != nil {
		t.Fatal(err)
	}
	if err := s.ReplaceSaid(ctx, g, "replaced"); err != nil {
		t.Fatal(err)
	}
	if st := stateOf(t, s, tid); st.Detail != "in the library as item item-2" {
		t.Errorf("held as another item: %+v", st)
	}
	if err := s.ReplaceSaid(ctx, TargetGrab{ID: "tg_y", TargetIDs: []string{tid}}, "x"); err != nil {
		t.Errorf("a grab that replaces nothing: %v", err)
	}
	if st := stateOf(t, s, tid); st.Detail != "in the library as item item-2" {
		t.Errorf("a grab that replaces nothing said something: %+v", st)
	}
}

var testGrabSeq int

func newTestGrabID() string {
	testGrabSeq++
	return fmt.Sprintf("%stest%d", TargetGrabPrefix, testGrabSeq)
}

func countGrabs(t *testing.T, s *Store, titleID string) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM target_grabs WHERE title_id = $1`, titleID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}
