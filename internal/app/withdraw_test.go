package app

import (
	"context"
	"errors"
	"testing"

	"github.com/laedeli/acquire/internal/store"
)

// laedeli/acquire#16: a person takes back their own ask. The request stays
// while anyone else asks for it — who still asks is what an admin sees —,
// and ends once nobody does and nothing was grabbed for it.
func TestAPersonTakesBackTheirOwnAsk(t *testing.T) {
	r := newNoticeRig(t)
	ctx := context.Background()
	a, b := Requester{Sub: "sub-a", Name: "Ada Example"}, Requester{Sub: "sub-b", Name: "Ben Example"}
	w := r.ask(t, "movie", 45745, "Sintel", a)
	r.ask(t, "movie", 45745, "Sintel", b)

	if _, err := r.svc.Withdraw(ctx, w.ID, Requester{Sub: "sub-c"}); !errors.Is(err, ErrNotAsker) {
		t.Errorf("one who did not ask takes it back: %v", err)
	}
	done, err := r.svc.Withdraw(ctx, w.ID, a)
	if err != nil || done.Ended {
		t.Fatalf("the writer takes theirs back while another asks: %+v %v", done, err)
	}
	if _, err := r.svc.Withdraw(ctx, w.ID, a); !errors.Is(err, ErrNotAsker) {
		t.Errorf("taking it back twice: %v", err)
	}
	askers, _ := r.st.AskersOf(ctx, []string{w.ID})
	if len(askers[w.ID]) != 1 || askers[w.ID][0].Sub != "sub-b" {
		t.Errorf("who still asks: %+v", askers[w.ID])
	}
	if rows, _ := r.svc.AppsRequests(ctx, a); len(rows) != 0 {
		t.Errorf("the writer's own requests still list it: %+v", rows)
	}
	if rows, _ := r.svc.AppsRequests(ctx, b); len(rows) != 1 {
		t.Errorf("the other asker's: %+v", rows)
	}
	if rows, _ := r.svc.AppsRequests(ctx, Requester{Sub: "sub-admin", Admin: true}); len(rows) != 1 || rows[0].AskedBy != "Ben Example" {
		t.Errorf("an admin sees who still asks: %+v", rows)
	}

	done, err = r.svc.Withdraw(ctx, w.ID, b)
	if err != nil || !done.Ended {
		t.Fatalf("the last asker takes theirs back: %+v %v", done, err)
	}
	if _, err := r.st.GetWanted(ctx, w.ID); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("the request after its last asker went: %v", err)
	}

	// Something was grabbed for it: the request stays without an asker.
	g := r.ask(t, "movie", 990700, "Big Buck Bunny", a)
	appSQL(t, `INSERT INTO acquisition_targets (id, title_id, kind, monitored, state) VALUES ('t-bbb', $1, 'movie', true, 'wanted')`, g.TitleID)
	if _, err := r.st.ReserveTargetGrab(ctx, store.TargetGrab{ID: "tg_bbb", TitleID: g.TitleID, ReleaseTitle: "Big.Buck.Bunny.2008"},
		"t-bbb", []string{"t-bbb"}); err != nil {
		t.Fatal(err)
	}
	if done, err := r.svc.Withdraw(ctx, g.ID, a); err != nil || done.Ended {
		t.Errorf("a request something was grabbed for: %+v %v", done, err)
	}
	if _, err := r.st.GetWanted(ctx, g.ID); err != nil {
		t.Errorf("it stays: %v", err)
	}

	// A declined request keeps its decline: its last asker leaves it, and it
	// stays declined, refused to them when they ask again.
	d := r.ask(t, "movie", 990702, "Cosmos Laundromat", a)
	if _, err := r.svc.DeclineRequest(ctx, d.ID, "sub-admin"); err != nil {
		t.Fatal(err)
	}
	if done, err := r.svc.Withdraw(ctx, d.ID, a); err != nil || done.Ended {
		t.Errorf("the last asker of a declined request: %+v %v", done, err)
	}
	if kept, err := r.st.GetWanted(ctx, d.ID); err != nil || kept.Approval != store.ApprovalDeclined {
		t.Errorf("the declined request after: %+v %v", kept, err)
	}
	f := newFakeTMDB()
	f.movies[990702] = map[string]any{"id": 990702, "title": "Cosmos Laundromat", "release_date": "2015-08-10"}
	r.svc.tm = f.client(t)
	if _, err := r.svc.AppsAsk(ctx, "movie", 990702, a); !errors.Is(err, ErrAppsDeclined) {
		t.Errorf("asking again for it: %v", err)
	}

	// A request from before acquire kept every asker: its writer is its asker.
	old := r.ask(t, "movie", 990701, "Elephants Dream", a)
	appSQL(t, `UPDATE wanted_items SET askers_kept = false WHERE id = $1`, old.ID)
	appSQL(t, `DELETE FROM wanted_askers WHERE wanted_id = $1`, old.ID)
	if done, err := r.svc.Withdraw(ctx, old.ID, a); err != nil || !done.Ended {
		t.Errorf("the writer of a request from before: %+v %v", done, err)
	}
}
