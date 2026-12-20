package store

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// pairsFitTheirSentences checks every row whose proof is the hash of its
// sentence: what is stored beside it is what the rules give for it (the proof
// is a claim, and this is where it is held to). It returns how many rows hold
// a current proof.
func pairsFitTheirSentences(t *testing.T, s *Store, when string) int {
	t.Helper()
	rows, err := s.pool.Query(context.Background(), `SELECT id, detail, detail_code, detail_data, detail_proof FROM acquisition_targets`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	current := 0
	for rows.Next() {
		var id, detail, code, proof string
		var data []byte
		if err := rows.Scan(&id, &detail, &code, &data, &proof); err != nil {
			t.Fatal(err)
		}
		if proof == "" || proof != targetProof(detail) {
			continue
		}
		current++
		wantCode, wantData := targetCauseColumns(detail)
		var got, want TargetCause
		if err := json.Unmarshal(data, &got); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(wantData), &want); err != nil {
			t.Fatal(err)
		}
		if code != wantCode || !reflect.DeepEqual(got, want) {
			t.Errorf("%s: %s holds a proof of %q and the pair %q %s, the rules give %q %s", when, id, detail, code, data, wantCode, wantData)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return current
}

// reads is a target's cause read from the database, with whether the rules ran.
func reads(t *testing.T, s *Store, id string) (*TargetCause, bool) {
	t.Helper()
	before := targetClassifications.Load()
	c := stateOf(t, s, id).Cause
	return c, targetClassifications.Load() != before
}

// A stored code and its values are used exactly when they were written for the
// sentence now stored, under the rules now in force; in every other case the
// sentence is read. Runs over a database (CI only: locally testPool skips it).
func TestAStoredCauseIsUsedWhenItsProofFits(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	id, eps := series(t, s, 43, 8)
	knownHoldings(t, s, id)

	// a writer's pair, read back without the rules: the target, and the missing view
	const failed = "search failed: no source answered"
	if err := s.SetTargetDetail(ctx, eps[0], failed); err != nil {
		t.Fatal(err)
	}
	if c, ran := reads(t, s, eps[0]); ran || c == nil || c.Code != CauseSearchFailed || c.Text != "no source answered" {
		t.Errorf("a current pair: %s, rules run %v", show(c), ran)
	}
	before := targetClassifications.Load()
	missing, err := s.Missing(ctx, 100)
	if err != nil {
		t.Fatal(err)
	}
	var seen bool
	for _, r := range missing {
		if r.TargetID == eps[0] {
			seen = true
			if !reflect.DeepEqual(r.Cause, ClassifyTarget(failed)) {
				t.Errorf("Missing: %s, the sentence reads %s", show(r.Cause), show(ClassifyTarget(failed)))
			}
		}
	}
	if !seen {
		t.Error("the target is not in the missing view")
	}
	// the one call above is the rules' own run in the comparison
	if ran := targetClassifications.Load() - before; ran != 1 {
		t.Errorf("Missing ran the rules %d times (the one is this test's own)", ran)
	}

	// a text changed alone, as an older version of the service writes it: its sentence is read
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET detail = $2 WHERE id = $1`, eps[0], QueuedForGrabText); err != nil {
		t.Fatal(err)
	}
	if c, ran := reads(t, s, eps[0]); !ran || c == nil || c.Code != CauseQueued {
		t.Errorf("a text changed alone: %s, rules run %v", show(c), ran)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET detail = 'TMDB moved its air date' WHERE id = $1`, eps[0]); err != nil {
		t.Fatal(err)
	}
	if c, _ := reads(t, s, eps[0]); c != nil {
		t.Errorf("a code outlived its text: %s", show(c))
	}

	// a pair stored under other rules (another version in its proof) is not used, even with its own values
	const slots = "queued: 2 download(s) already in flight (cap 3)"
	if err := s.SetTargetDetail(ctx, eps[1], slots); err != nil {
		t.Fatal(err)
	}
	old := sha256.Sum256([]byte("0:" + slots))
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET detail_data = '{"downloads":9,"downloadLimit":9}', detail_proof = $2 WHERE id = $1`,
		eps[1], hex.EncodeToString(old[:])); err != nil {
		t.Fatal(err)
	}
	if c, ran := reads(t, s, eps[1]); !ran || c == nil || *c.Downloads != 2 {
		t.Errorf("a pair of other rules: %s, rules run %v", show(c), ran)
	}
	// and a row written before the proof has none: its sentence is read
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET detail_proof = '' WHERE id = $1`, eps[1]); err != nil {
		t.Fatal(err)
	}
	if c, ran := reads(t, s, eps[1]); !ran || c == nil || *c.Downloads != 2 {
		t.Errorf("a row with no proof: %s, rules run %v", show(c), ran)
	}

	// the statements that store a sentence in SQL: holdings (held, kept), the library's, a recovered target
	if _, err := s.ApplySeriesHoldings(ctx, id, "", "default", []HeldEpisode{{Season: 1, Episode: 3, ItemID: "it-3", Playable: true}}); err != nil {
		t.Fatal(err)
	}
	if c, ran := reads(t, s, eps[2]); ran || c != nil {
		t.Errorf("held by the holdings: %s, rules run %v", show(c), ran)
	}
	if err := s.HoldTarget(ctx, Hold{TargetID: eps[2], ItemID: "it-3", Source: "grab", Detail: "in the library as item it-3; pipeline running"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplySeriesHoldings(ctx, id, "", "default", []HeldEpisode{{Season: 1, Episode: 3, ItemID: "it-3", Playable: true}}); err != nil {
		t.Fatal(err)
	}
	if c, ran := reads(t, s, eps[2]); ran || c == nil || c.Code != CausePackaging {
		t.Errorf("held again by the holdings, the sentence and its pair kept: %s, rules run %v", show(c), ran)
	}
	if n, err := s.ClearHolding(ctx, "it-3"); err != nil || n != 1 {
		t.Fatalf("ClearHolding: %d %v", n, err)
	}
	if c, ran := reads(t, s, eps[2]); ran || c != nil {
		t.Errorf("a holding cleared, hunted again: %s, rules run %v", show(c), ran)
	}
	if got := stateOf(t, s, eps[2]).Detail; got != noLongerHeldHunted {
		t.Errorf("the sentence of a holding cleared: %q", got)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET monitored = false WHERE id = $1`, eps[3]); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ApplySeriesHoldings(ctx, id, "", "default", []HeldEpisode{{Season: 1, Episode: 4, ItemID: "it-4"}}); err != nil {
		t.Fatal(err)
	}
	if n, err := s.ClearHolding(ctx, "it-4"); err != nil || n != 1 {
		t.Fatalf("ClearHolding, not monitored: %d %v", n, err)
	}
	if got := stateOf(t, s, eps[3]).Detail; got != noLongerHeldNotHunted {
		t.Errorf("the sentence of a holding cleared, not monitored: %q", got)
	}
	if c, ran := reads(t, s, eps[3]); ran || c != nil {
		t.Errorf("a holding cleared, not monitored: %s, rules run %v", show(c), ran)
	}

	// a target recovered: its text is built in SQL, it has no proof, its sentence is read
	if _, err := s.ReserveTargetGrab(ctx, TargetGrab{ID: "tg_p1", TitleID: id, ReleaseTitle: "Show.S01E06"}, eps[5], []string{eps[5]}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindTargetGrab(ctx, TargetGrab{ID: "tg_p1", Adapter: "nzbget", ClientJobID: "1"}, "grabbed"); err != nil {
		t.Fatal(err)
	}
	if n, err := s.FailGrabTargets(ctx, "tg_p1", []string{eps[5]}, []string{TargetGrabbed}, "download failed: not enough space", true); err != nil || n != 1 {
		t.Fatalf("FailGrabTargets: %d %v", n, err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET retry_at = now() - interval '1 hour' WHERE id = $1`, eps[5]); err != nil {
		t.Fatal(err)
	}
	if n, err := s.RecoverFailedTargets(ctx); err != nil || n != 1 {
		t.Fatalf("RecoverFailedTargets: %d %v", n, err)
	}
	var proof string
	if err := s.pool.QueryRow(ctx, `SELECT detail_proof FROM acquisition_targets WHERE id = $1`, eps[5]).Scan(&proof); err != nil || proof != "" {
		t.Errorf("a recovered target: proof %q %v", proof, err)
	}
	c, ran := reads(t, s, eps[5])
	want := ClassifyTarget(stateOf(t, s, eps[5]).Detail)
	if !ran || !reflect.DeepEqual(c, want) || c == nil || c.Code != CauseDownloadFailed || c.Failures == nil || *c.Failures != 1 {
		t.Errorf("a recovered target: %s, rules run %v, the sentence reads %s", show(c), ran, show(want))
	}

	if n := pairsFitTheirSentences(t, s, "after the writers"); n < 2 {
		t.Errorf("only %d rows hold a current proof", n)
	}
}

// The statements of the air times that store a sentence (a hold) or clear one:
// the proof they leave is the sentence's, and the pair what the rules give.
func TestTheAirTimesLeaveProofsOfTheirSentences(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	ti := scheduleSeries(t, s, true)
	one, two := ti.ID+":s01e001", ti.ID+":s01e002"
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast, Targets: []ScheduledTarget{
		{TargetID: one, AirDate: day(-2), EpisodeID: 11, Stamp: at(day(-2), 25*time.Hour), Runtime: 60},
		{TargetID: two, AirDate: day(5), EpisodeID: 12, Hold: "held for a reason"},
	}}); err != nil {
		t.Fatal(err)
	}
	if c, ran := reads(t, s, two); ran || c != nil {
		t.Errorf("a hold said: %s, rules run %v", show(c), ran)
	}
	if n := pairsFitTheirSentences(t, s, "a hold said"); n < 1 {
		t.Errorf("a hold said: %d current proofs", n)
	}
	// the hold goes: the sentence with it
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast, Targets: []ScheduledTarget{
		{TargetID: one, AirDate: day(-2), EpisodeID: 11},
		{TargetID: two, AirDate: day(5), EpisodeID: 12},
	}}); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, s, two); got.Detail != "" || got.Cause != nil {
		t.Errorf("the hold gone: %+v", got)
	}
	// a hold the rules read as a cause leaves no proof, and the sentence is read
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast, Targets: []ScheduledTarget{
		{TargetID: one, AirDate: day(-2), EpisodeID: 11},
		{TargetID: two, AirDate: day(5), EpisodeID: 12, Hold: QueuedForGrabText},
	}}); err != nil {
		t.Fatal(err)
	}
	var proof string
	if err := s.pool.QueryRow(ctx, `SELECT detail_proof FROM acquisition_targets WHERE id = $1`, two).Scan(&proof); err != nil || proof != "" {
		t.Errorf("a hold read as a cause: proof %q %v", proof, err)
	}
	if c, ran := reads(t, s, two); !ran || c == nil || c.Code != CauseQueued {
		t.Errorf("a hold read as a cause: %s, rules run %v", show(c), ran)
	}
	// what the read named nothing of: the hold goes with its air time
	if _, err := s.ApplySchedule(ctx, ti.ID, ScheduledShow{ID: 501, Kind: ScheduleBroadcast, Targets: []ScheduledTarget{
		{TargetID: one, AirDate: day(-2), EpisodeID: 11},
	}}); err != nil {
		t.Fatal(err)
	}
	if got := stateOf(t, s, two); got.Detail != "" || got.Cause != nil {
		t.Errorf("named no more: %+v", got)
	}
	pairsFitTheirSentences(t, s, "the air times")
}
