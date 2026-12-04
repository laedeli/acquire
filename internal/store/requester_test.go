package store

import (
	"context"
	"errors"
	"testing"
)

// 030 over an install from before it: every migration but 030 applied, and
// requests there. Its columns are added empty — a request from before names
// nobody —, and booting again changes nothing.
func TestMigrate030OverAnExistingInstall(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == "030_requester.sql" {
			continue
		}
		body, err := migrationFS.ReadFile("migrations/" + e.Name())
		if err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, string(body)); err != nil {
			t.Fatalf("apply %s: %v", e.Name(), err)
		}
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO wanted_items (id, tmdb_id, media_type, title, requested_by, status, title_id, approval)
		VALUES ('w_1', 990901, 'series', 'Example Show', 'sub-1', 'following', 'series:990901', 'approved'),
		       ('w_2', 990902, 'movie', 'Example Film', '', 'pending', '', '');`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := migrate(ctx, pool); err != nil {
			t.Fatalf("boot %d: %v", i+1, err)
		}
	}
	s := &Store{pool: pool}
	all, err := s.ListWanted(ctx)
	if err != nil || len(all) != 2 {
		t.Fatalf("the requests from before: %+v %v", all, err)
	}
	for _, w := range all {
		if w.RequestedByName != "" || w.RequestedVia != "" {
			t.Errorf("%s names someone: %q via %q", w.ID, w.RequestedByName, w.RequestedVia)
		}
	}
	if w, _ := s.GetWanted(ctx, "w_1"); w.RequestedBy != "sub-1" || w.Status != "following" || w.Approval != ApprovalApproved {
		t.Errorf("a request from before: %+v", w)
	}
}

// Who asked is stored with a request — none is stored as none —, a request
// made again finds the first one's, and an admin's correction changes the
// name and where it came from, nothing else.
func TestWhoAskedForARequest(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	first := Wanted{ID: "w1", TMDBID: 990911, MediaType: "series", Title: "Example", TitleID: "series:990911", Approval: ApprovalApproved,
		RequestedBy: "sub-admin", RequestedByName: "Ada Example", RequestedVia: "another request app"}
	if err := s.CreateWanted(ctx, first); err != nil {
		t.Fatal(err)
	}
	again := first
	again.ID, again.RequestedBy, again.RequestedByName, again.RequestedVia = "w2", "sub-2", "Ben Example", ""
	if err := s.CreateWanted(ctx, again); !errors.Is(err, ErrExists) {
		t.Fatalf("the same series again: %v", err)
	}
	if w, err := s.GetWanted(ctx, "w1"); err != nil || w.RequestedBy != "sub-admin" || w.RequestedByName != "Ada Example" || w.RequestedVia != "another request app" {
		t.Errorf("the first request: %+v %v", w, err)
	}
	if err := s.CreateWanted(ctx, Wanted{ID: "w3", TMDBID: 990912, MediaType: "movie", Title: "Plain"}); err != nil {
		t.Fatal(err)
	}
	var name, via *string
	if err := s.pool.QueryRow(ctx, `SELECT requested_by_name, requested_via FROM wanted_items WHERE id = 'w3'`).Scan(&name, &via); err != nil ||
		name != nil || via != nil {
		t.Errorf("a request without a name stores %v %v (%v), want NULL", name, via, err)
	}

	before, _ := s.GetWanted(ctx, "w1")
	if err := s.SetRequester(ctx, "w1", "Cleo Example", ""); err != nil {
		t.Fatal(err)
	}
	after, _ := s.GetWanted(ctx, "w1")
	if after.RequestedByName != "Cleo Example" || after.RequestedVia != "" || after.RequestedBy != "sub-admin" || !after.UpdatedAt.Equal(before.UpdatedAt) ||
		after.Status != before.Status || after.Approval != before.Approval {
		t.Errorf("corrected: %+v, was %+v", after, before)
	}
	if err := s.SetRequester(ctx, "w_none", "Someone", ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("no such request: %v", err)
	}
}
