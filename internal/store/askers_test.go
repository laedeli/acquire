package store

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"
)

// 031 over an install from before it: every migration but 031 applied, and
// requests there — one asked for in the console, one an admin handed over on
// someone's behalf, one that names nobody. Nothing is backfilled: a request
// from before keeps its first asker in requested_by alone, which stands for
// them where it was not handed over, by the name it kept; booting again,
// three times, changes nothing.
func TestMigrate031OverAnExistingInstall(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() == "031_askers.sql" || e.IsDir() || !isSQL(e.Name()) {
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
		INSERT INTO wanted_items (id, tmdb_id, media_type, title, requested_by, requested_by_name, requested_via, status, title_id, approval, requested_at)
		VALUES ('w_1', 990901, 'movie', 'Example Film', 'sub-1', 'Person One', NULL, 'pending', '', '', now() - interval '2 days'),
		       ('w_2', 990902, 'movie', 'Example Other', 'sub-admin', 'Person Two', 'another request app', 'pending', '', '', now() - interval '1 day'),
		       ('w_3', 990903, 'movie', 'Example Third', '', NULL, NULL, 'pending', '', '', now());`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ {
		if err := migrate(ctx, pool); err != nil {
			t.Fatalf("boot %d: %v", i+1, err)
		}
	}
	s := &Store{pool: pool}
	var kept int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM wanted_items WHERE askers_kept`).Scan(&kept); err != nil || kept != 0 {
		t.Errorf("requests from before keep their askers: %d %v", kept, err)
	}
	var askers, notices int
	if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM wanted_askers), (SELECT count(*) FROM request_notices)`).Scan(&askers, &notices); err != nil ||
		askers != 0 || notices != 0 {
		t.Errorf("backfilled: %d askers, %d notices (%v)", askers, notices, err)
	}
	all, err := s.AskersOf(ctx, []string{"w_1", "w_2", "w_3"})
	if err != nil {
		t.Fatal(err)
	}
	if a := all["w_1"]; len(a) != 1 || a[0].Sub != "sub-1" || a[0].Name != "Person One" || a[0].AskedAt.IsZero() {
		t.Errorf("who asked for a request from before: %+v", a)
	}
	if len(all["w_2"]) != 0 || len(all["w_3"]) != 0 {
		t.Errorf("a request handed over, or one that names nobody, has askers: %+v", all)
	}
	if names, err := s.NamesOf(ctx, []string{"sub-1", "sub-admin", "sub-x"}); err != nil || len(names) != 1 || names["sub-1"] != "Person One" {
		t.Errorf("the names seen: %v %v", names, err)
	}
	if mine, err := s.RequestsAskedBy(ctx, "sub-1", 50); err != nil || len(mine) != 1 || mine[0].ID != "w_1" {
		t.Errorf("sub-1's requests: %+v %v", mine, err)
	}

	// A second person asks for the request from before: both are its askers,
	// the first first, and it is in both their lists.
	if err := s.AddAsker(ctx, "w_1", "sub-2", ""); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAsker(ctx, "w_1", "sub-2", "Another Name"); err != nil {
		t.Fatal(err)
	}
	all, _ = s.AskersOf(ctx, []string{"w_1"})
	if subs := subsOf(all["w_1"]); !slices.Equal(subs, []string{"sub-1", "sub-2"}) || all["w_1"][1].Name != "" {
		t.Errorf("after a second asker: %+v", all["w_1"])
	}
	if mine, _ := s.RequestsAskedBy(ctx, "sub-2", 50); len(mine) != 1 || mine[0].ID != "w_1" {
		t.Errorf("sub-2's requests: %+v", mine)
	}
	// Its words are its writer's: where they came from is not known.
	if w, err := s.GetWanted(ctx, "w_1"); err != nil || w.TitleSource != "" || w.Title != "Example Film" {
		t.Errorf("a request from before: %+v %v", w, err)
	}
}

// first031 is 031 as it was first made: request_notices without the claim
// and without the title's source, wanted_items without the title's source.
const first031 = `
CREATE TABLE IF NOT EXISTS wanted_askers (
  wanted_id text NOT NULL, sub text NOT NULL, name text, asked_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (wanted_id, sub));
CREATE INDEX IF NOT EXISTS wanted_askers_sub_idx ON wanted_askers (sub, asked_at DESC);
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS askers_kept boolean NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS wanted_requested_by_idx ON wanted_items (requested_by, requested_at DESC);
CREATE TABLE IF NOT EXISTS request_notices (
  wanted_id text NOT NULL, sub text NOT NULL, kind text NOT NULL, tmdb_id bigint NOT NULL, title text NOT NULL,
  item text NOT NULL DEFAULT '', created_at timestamptz NOT NULL DEFAULT now(), next_try_at timestamptz NOT NULL DEFAULT now(),
  tries int NOT NULL DEFAULT 0, posted_at timestamptz, gave_up_at timestamptz, error text NOT NULL DEFAULT '',
  PRIMARY KEY (wanted_id, sub));
CREATE INDEX IF NOT EXISTS request_notices_due_idx ON request_notices (next_try_at)
  WHERE posted_at IS NULL AND gave_up_at IS NULL;`

// A database that booted 031 as it was first made: booting it now adds the
// columns it lacks, and the notice it holds is claimed, held and recorded
// as any other — its title's source not known.
func TestMigrate031OverItsFirstShape(t *testing.T) {
	pool := testPool(t)
	ctx := context.Background()
	migrateUpTo(t, pool, "031_askers.sql")
	if _, err := pool.Exec(ctx, first031); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO request_notices (wanted_id, sub, kind, tmdb_id, title, next_try_at)
		VALUES ('w_1', 'sub-1', 'movie', 990901, 'Example Film', now() - interval '1 minute')`); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := migrate(ctx, pool); err != nil {
			t.Fatalf("boot %d: %v", i+1, err)
		}
	}
	s := &Store{pool: pool}
	due, err := s.ClaimNotices(ctx, time.Now(), 20, time.Minute)
	if err != nil || len(due) != 1 || due[0].Claim == "" || due[0].TitleSource != "" || due[0].Title != "Example Film" {
		t.Fatalf("the notice from before: %+v %v", due, err)
	}
	if held, err := s.HoldNotice(ctx, due[0], time.Now(), time.Minute); err != nil || !held {
		t.Fatalf("held: %v %v", held, err)
	}
	if ok, err := s.NoticePosted(ctx, due[0], time.Now()); err != nil || !ok {
		t.Fatalf("recorded: %v %v", ok, err)
	}
	if err := s.CreateWanted(ctx, Wanted{ID: "w_2", TMDBID: 990902, MediaType: "movie", Title: "Example", TitleSource: TitleSourceTMDB}); err != nil {
		t.Fatal(err)
	}
	if w, err := s.GetWanted(ctx, "w_2"); err != nil || w.TitleSource != TitleSourceTMDB {
		t.Errorf("a request made since: %+v %v", w, err)
	}
}

// Where a request's title came from goes with it, and with its notices.
func TestARequestKeepsWhereItsTitleCameFrom(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	for _, w := range []Wanted{
		{ID: "w1", TMDBID: 990921, MediaType: "movie", Title: "Example Film", Year: 2020, TitleSource: TitleSourceTMDB},
		{ID: "w2", TMDBID: 990922, MediaType: "movie", Title: "Words of its writer", TitleSource: TitleSourceWriter},
	} {
		if err := s.CreateWanted(ctx, w); err != nil {
			t.Fatal(err)
		}
		got, err := s.GetWanted(ctx, w.ID)
		if err != nil || got.TitleSource != w.TitleSource || got.Title != w.Title {
			t.Errorf("%s as kept: %+v %v", w.ID, got, err)
		}
		if _, err := s.QueueNotices(ctx, got, "movie", "", []string{"sub-1"}, time.Now(), time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	due, err := s.ClaimNotices(ctx, time.Now(), 20, time.Minute)
	if err != nil || len(due) != 2 {
		t.Fatalf("claimed: %+v %v", due, err)
	}
	for _, n := range due {
		want := map[string]string{"w1": TitleSourceTMDB, "w2": TitleSourceWriter}[n.WantedID]
		if n.TitleSource != want || n.TMDBID == 0 {
			t.Errorf("the notice of %s: %+v", n.WantedID, n)
		}
	}
}

func isSQL(name string) bool { return len(name) > 4 && name[len(name)-4:] == ".sql" }

func subsOf(as []Asker) []string {
	var out []string
	for _, a := range as {
		out = append(out, a.Sub)
	}
	return out
}

// A request made since 031 keeps its askers: its first, recorded as it is
// made — and so not again from requested_by —, and each who asks after,
// once; one handed over on someone's behalf keeps none. Deleting a request
// takes its askers and its notices not yet posted with it.
func TestARequestKeepsEveryoneWhoAsked(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	for _, w := range []Wanted{
		{ID: "w1", TMDBID: 990911, MediaType: "movie", Title: "Example", RequestedBy: "sub-1", RequestedByName: "Person One"},
		{ID: "w2", TMDBID: 990912, MediaType: "movie", Title: "Example Two", RequestedBy: "sub-admin", RequestedByName: "Person Two", RequestedVia: "another request app"},
	} {
		if err := s.CreateWanted(ctx, w); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.KeepAskers(ctx, "w1", &Asker{Sub: "sub-1", Name: "Person One"}); err != nil {
		t.Fatal(err)
	}
	if err := s.KeepAskers(ctx, "w2", nil); err != nil {
		t.Fatal(err)
	}
	if err := s.AddAsker(ctx, "w1", "sub-2", ""); err != nil {
		t.Fatal(err)
	}
	all, err := s.AskersOf(ctx, []string{"w1", "w2"})
	if err != nil {
		t.Fatal(err)
	}
	if subs := subsOf(all["w1"]); !slices.Equal(subs, []string{"sub-1", "sub-2"}) {
		t.Errorf("w1's askers: %+v", all["w1"])
	}
	if len(all["w2"]) != 0 {
		t.Errorf("a request handed over has askers: %+v", all["w2"])
	}
	// The name a pass does not carry is the one seen last.
	if names, _ := s.NamesOf(ctx, []string{"sub-1", "sub-2", "sub-admin"}); len(names) != 1 || names["sub-1"] != "Person One" {
		t.Errorf("names: %v", names)
	}

	if n, err := s.QueueNotices(ctx, Wanted{ID: "w1", TMDBID: 990911, Title: "Example", TitleSource: TitleSourceTMDB}, "movie", "lib-1", []string{"sub-1", "sub-2"}, time.Now(), time.Now()); err != nil || n != 2 {
		t.Fatalf("queue: %d %v", n, err)
	}
	due, err := s.ClaimNotices(ctx, time.Now(), 1, time.Minute)
	if err != nil || len(due) != 1 || due[0].Sub != "sub-1" {
		t.Fatalf("claim: %+v %v", due, err)
	}
	if ok, err := s.NoticePosted(ctx, due[0], time.Now()); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if err := s.DeleteWanted(ctx, "w1"); err != nil {
		t.Fatal(err)
	}
	var askers, open, posted int
	if err := s.pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM wanted_askers WHERE wanted_id = 'w1'),
		(SELECT count(*) FROM request_notices WHERE wanted_id = 'w1' AND posted_at IS NULL),
		(SELECT count(*) FROM request_notices WHERE wanted_id = 'w1' AND posted_at IS NOT NULL)`).Scan(&askers, &open, &posted); err != nil {
		t.Fatal(err)
	}
	if askers != 0 || open != 0 || posted != 1 {
		t.Errorf("after the delete: %d askers, %d notices not posted, %d posted", askers, open, posted)
	}
}

// The "ready" notices: queued once per request and person — queuing again
// adds none —, claimed by one replica at a time and held for the lease,
// tried again later, given up on; a notice claimed is not counted a try.
func TestReadyNoticesAreQueuedOnceAndClaimedOnce(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	if n, err := s.QueueNotices(ctx, Wanted{ID: "w1", TMDBID: 990911, Title: "Example", TitleSource: TitleSourceTMDB}, "movie", "", []string{"sub-1", "sub-2"}, now, now); err != nil || n != 2 {
		t.Fatalf("queue: %d %v", n, err)
	}
	if n, _ := s.QueueNotices(ctx, Wanted{ID: "w1", TMDBID: 990911, Title: "Example", TitleSource: TitleSourceTMDB}, "movie", "", []string{"sub-1", "sub-2", "sub-3"}, now, now); n != 1 {
		t.Errorf("queued again: %d new, want sub-3 alone", n)
	}
	if due, _ := s.ClaimNotices(ctx, now.Add(-time.Second), 10, time.Minute); len(due) != 0 {
		t.Errorf("claimed before they are due: %+v", due)
	}
	due, err := s.ClaimNotices(ctx, now, 2, time.Minute)
	if err != nil || len(due) != 2 || due[0].Tries != 0 || due[0].Claim == "" || due[1].Claim != due[0].Claim {
		t.Fatalf("claim: %+v %v", due, err)
	}
	if again, _ := s.ClaimNotices(ctx, now.Add(30*time.Second), 10, time.Minute); len(again) != 1 || again[0].Claim == due[0].Claim {
		t.Errorf("within the lease, the third alone, under a claim of its own: %+v", again)
	}
	if ok, err := s.NoticeLater(ctx, due[0], now.Add(2*time.Minute), "503", true); err != nil || !ok {
		t.Fatal(ok, err)
	}
	if ok, err := s.NoticeGivenUp(ctx, due[1], now, "400"); err != nil || !ok {
		t.Fatal(ok, err)
	}
	states, err := s.NoticesOf(ctx, "w1")
	if err != nil {
		t.Fatal(err)
	}
	if st := states[due[0].Sub]; st.Tries != 1 || st.PostedAt != nil || st.GaveUpAt != nil || st.Error != "503" {
		t.Errorf("tried again later: %+v", st)
	}
	if st := states[due[1].Sub]; st.GaveUpAt == nil || st.Error != "400" {
		t.Errorf("given up on: %+v", st)
	}
	later, _ := s.ClaimNotices(ctx, now.Add(3*time.Minute), 10, time.Minute)
	if len(later) != 2 {
		t.Errorf("three minutes on: %+v", later)
	}
}

// Two replicas claim at once: what one holds as it claims, the other passes
// over, and waits on none of it — it takes the rest, and nothing twice. The
// other replica's claim in flight is a transaction on a connection of its
// own that holds one notice.
func TestClaimsPassOverWhatAnotherReplicaHolds(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	if n, err := s.QueueNotices(ctx, Wanted{ID: "w1", TMDBID: 990911, Title: "Example", TitleSource: TitleSourceTMDB}, "movie", "", []string{"sub-1", "sub-2", "sub-3"}, now, now); err != nil || n != 3 {
		t.Fatalf("queue: %d %v", n, err)
	}
	other, err := s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback(ctx) }()
	if _, err := other.Exec(ctx, `SELECT 1 FROM request_notices WHERE wanted_id = 'w1' AND sub = 'sub-1' FOR UPDATE`); err != nil {
		t.Fatal(err)
	}
	soon, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	due, err := s.ClaimNotices(soon, now, 10, time.Minute)
	if err != nil {
		t.Fatalf("a claim waits on what another replica holds: %v", err)
	}
	var claimed []string
	for _, n := range due {
		claimed = append(claimed, n.Sub)
	}
	if !slices.Equal(claimed, []string{"sub-2", "sub-3"}) {
		t.Errorf("claimed %v, want sub-2 and sub-3", claimed)
	}
	if err := other.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if rest, err := s.ClaimNotices(ctx, now, 10, time.Minute); err != nil || len(rest) != 1 || rest[0].Sub != "sub-1" {
		t.Errorf("once the other let go: %+v %v", rest, err)
	}

	// Many claims at once, of many notices: each taken once.
	var subs []string
	for i := 0; i < 40; i++ {
		subs = append(subs, "sub-many-"+strconv.Itoa(i))
	}
	if _, err := s.QueueNotices(ctx, Wanted{ID: "w2", TMDBID: 990912, Title: "Example", TitleSource: TitleSourceTMDB}, "movie", "", subs, now, now); err != nil {
		t.Fatal(err)
	}
	var mu sync.Mutex
	var wg sync.WaitGroup
	taken := map[string]int{}
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				due, err := s.ClaimNotices(ctx, now, 3, time.Minute)
				if err != nil || len(due) == 0 {
					return
				}
				mu.Lock()
				for _, n := range due {
					taken[n.Sub]++
				}
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if len(taken) != 40 {
		t.Errorf("%d of 40 notices claimed", len(taken))
	}
	for sub, n := range taken {
		if n != 1 {
			t.Errorf("%s claimed %d times", sub, n)
		}
	}
}

// A replica's lease runs out as it still posts: another claims the notice,
// and the first one's claim holds it no more — it is not held again to be
// posted, and records nothing, posted, put off or given up on —; the second
// records it posted, once.
func TestALeaseThatRanOutIsAnotherReplicasNow(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	lease := 5 * time.Minute
	if _, err := s.QueueNotices(ctx, Wanted{ID: "w1", TMDBID: 990911, Title: "Example", TitleSource: TitleSourceTMDB}, "movie", "", []string{"sub-1"}, now, now); err != nil {
		t.Fatal(err)
	}
	a, err := s.ClaimNotices(ctx, now, 20, lease)
	if err != nil || len(a) != 1 {
		t.Fatalf("replica A claims: %+v %v", a, err)
	}
	if held, err := s.HoldNotice(ctx, a[0], now.Add(time.Second), lease); err != nil || !held {
		t.Fatalf("A holds it to post it: %v %v", held, err)
	}
	if b, _ := s.ClaimNotices(ctx, now.Add(lease), 20, lease); len(b) != 0 {
		t.Fatalf("B claims what A holds again: %+v", b)
	}
	later := now.Add(time.Second + lease + time.Second)
	// Its lease ran out: A holds it no more, though nobody claimed it yet.
	if held, err := s.HoldNotice(ctx, a[0], later, lease); err != nil || held {
		t.Errorf("A holds it past its lease: %v %v", held, err)
	}
	b, err := s.ClaimNotices(ctx, later, 20, lease)
	if err != nil || len(b) != 1 || b[0].Claim == a[0].Claim {
		t.Fatalf("replica B claims it once A's lease ran out: %+v %v", b, err)
	}
	if held, err := s.HoldNotice(ctx, a[0], later, lease); err != nil || held {
		t.Errorf("A holds it again: %v %v", held, err)
	}
	if ok, err := s.NoticePosted(ctx, a[0], later); err != nil || ok {
		t.Errorf("A records it posted: %v %v", ok, err)
	}
	if ok, err := s.NoticeLater(ctx, a[0], later.Add(time.Hour), "503", true); err != nil || ok {
		t.Errorf("A puts it off: %v %v", ok, err)
	}
	if ok, err := s.NoticeGivenUp(ctx, a[0], later, "400"); err != nil || ok {
		t.Errorf("A gives it up: %v %v", ok, err)
	}
	if st, _ := s.NoticesOf(ctx, "w1"); st["sub-1"].PostedAt != nil || st["sub-1"].GaveUpAt != nil || st["sub-1"].Tries != 0 {
		t.Errorf("after A: %+v", st["sub-1"])
	}
	if held, err := s.HoldNotice(ctx, b[0], later, lease); err != nil || !held {
		t.Fatalf("B holds it: %v %v", held, err)
	}
	if ok, err := s.NoticePosted(ctx, b[0], later); err != nil || !ok {
		t.Errorf("B records it posted: %v %v", ok, err)
	}
	if ok, _ := s.NoticePosted(ctx, b[0], later); ok {
		t.Error("recorded posted twice")
	}
	if due, _ := s.ClaimNotices(ctx, later.Add(time.Hour), 20, lease); len(due) != 0 {
		t.Errorf("claimed once posted: %+v", due)
	}
}
