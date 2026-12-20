package store

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"
)

// storedCause is what a target's row holds: its sentence, its code and the
// data beside it, as the columns say them.
func storedCause(t *testing.T, s *Store, id string) (detail, code string, cause TargetCause) {
	t.Helper()
	var data []byte
	if err := s.pool.QueryRow(context.Background(),
		`SELECT detail, detail_code, detail_data FROM acquisition_targets WHERE id = $1`, id).Scan(&detail, &code, &data); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &cause); err != nil {
		t.Fatal(err)
	}
	return detail, code, cause
}

// leaves checks one writer's work: the row holds the code its sentence reads
// as, with the data of it, and the target reads as that.
func leaves(t *testing.T, s *Store, who, id, text string, code TargetCode) {
	t.Helper()
	detail, stored, data := storedCause(t, s, id)
	if detail != text {
		t.Errorf("%s: the sentence is %q, want %q", who, detail, text)
	}
	read := ClassifyTarget(detail)
	switch {
	case code == "" && (stored != "" || read != nil):
		t.Errorf("%s: %q is a sentence with no code: stored %q, read %+v", who, detail, stored, read)
	case code != "" && (stored != string(code) || read == nil || read.Code != code):
		t.Errorf("%s: %q: stored %q, read %+v, want %q", who, detail, stored, read, code)
	}
	if read != nil {
		want := *read
		want.Code, want.Text = "", clipText(want.Text)
		if !reflect.DeepEqual(data, want) {
			t.Errorf("%s: the data stored is %+v, the sentence reads %+v", who, data, want)
		}
	} else if !reflect.DeepEqual(data, TargetCause{}) {
		t.Errorf("%s: data stored beside no code: %+v", who, data)
	}
	var proof string
	if err := s.pool.QueryRow(context.Background(), `SELECT detail_proof FROM acquisition_targets WHERE id = $1`, id).Scan(&proof); err != nil {
		t.Fatal(err)
	}
	before := targetClassifications.Load()
	got := stateOf(t, s, id).Cause
	ran := targetClassifications.Load() != before
	if (got == nil) != (code == "") || (got != nil && got.Code != code) {
		t.Errorf("%s: the target reads %+v, want code %q", who, got, code)
	}
	if !reflect.DeepEqual(got, read) {
		t.Errorf("%s: the target reads %s, the sentence reads %s", who, show(got), show(read))
	}
	// the statement that stored the sentence stored its proof, and the read
	// used the pair without running the rules; the one that builds its text in
	// SQL (a recovered target) stores none, and the sentence is read
	if who == "RecoverFailedTargets" {
		if proof != "" || !ran {
			t.Errorf("%s: proof %q, rules run %v: want no proof and the sentence read", who, proof, ran)
		}
		return
	}
	if proof != targetProof(stored, detail) || ran {
		t.Errorf("%s: proof %q (want %q), rules run %v: want the pair used as it is", who, proof, targetProof(stored, detail), ran)
	}
}

// Each writer of a target's detail leaves, in the same statement, the code its
// sentence reads as, with its data: the ones that take a sentence, the ones
// that write a fixed one, and the failure's, whose wrappers keep the cause's
// code with how many times it failed. A mutant that stops one writer writing the
// code fails here (and without a database in
// TestEveryWriterOfATargetsDetailWritesItsCode). Runs over a database.
func TestEveryWriterOfATargetsDetailLeavesItsCode(t *testing.T) {
	s := migrated(t)
	ctx := context.Background()
	id, eps := series(t, s, 41, 8)
	knownHoldings(t, s, id)

	// a sentence given: SetTargetDetail, SetTargetState
	const failed = "search failed: no source answered"
	if err := s.SetTargetDetail(ctx, eps[0], failed); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "SetTargetDetail", eps[0], failed, CauseSearchFailed)
	if err := s.SetTargetDetail(ctx, eps[0], "TMDB numbers this episode S01E02 now"); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "SetTargetDetail, a sentence with no code", eps[0], "TMDB numbers this episode S01E02 now", "")
	// a grab not made: the code of its reason, with the outcome of its sentence
	const notMade = "not grabbed for now: the source answered HTTP 503 for the release file; searched again later"
	if err := s.SetTargetDetail(ctx, eps[0], notMade); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "SetTargetDetail, a grab not made", eps[0], notMade, CauseSourceRefusedFile)
	if _, _, data := storedCause(t, s, eps[0]); data.Outcome != OutcomeSearchedLater || data.HTTPStatus == nil || *data.HTTPStatus != 503 {
		t.Errorf("the data of a grab not made: %+v", data)
	}
	// a grab not made, with the cause its writer gives: the pair is the writer's, with its proof
	const given = "not grabbed for now: fetching the release: the source is backing off until 14:30 UTC; searched again later"
	if err := s.SetTargetCause(ctx, eps[0], given, TargetCause{Code: CauseSourceBackingOff, Until: "14:30 UTC", Outcome: OutcomeSearchedLater}); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "SetTargetCause", eps[0], given, CauseSourceBackingOff)
	// what a writer says that its sentence cannot is stored and read back: the moment of a back-off,
	// and how many releases a search that took nothing found (none, and some)
	at := time.Date(2026, 12, 20, 14, 30, 0, 0, time.UTC)
	if err := s.SetTargetCause(ctx, eps[0], given, TargetCause{Code: CauseSourceBackingOff, Until: "14:30 UTC", UntilAt: &at, Outcome: OutcomeSearchedLater}); err != nil {
		t.Fatal(err)
	}
	if _, code, data := storedCause(t, s, eps[0]); code != string(CauseSourceBackingOff) || data.UntilAt == nil || !data.UntilAt.Equal(at) || data.Until != "14:30 UTC" {
		t.Errorf("SetTargetCause, a moment: %q %+v", code, data)
	}
	if c := stateOf(t, s, eps[0]).Cause; c == nil || c.Code != CauseSourceBackingOff || c.UntilAt == nil || !c.UntilAt.Equal(at) || c.Until != "14:30 UTC" {
		t.Errorf("SetTargetCause, a moment: the target reads %s", show(c))
	}
	const nothing = "searched: no releases found for Example Show S01E02"
	for _, found := range []int{0, 4} {
		if err := s.SetTargetCause(ctx, eps[0], nothing, TargetCause{Code: CauseNothingUsable, ReleasesFound: n(found)}); err != nil {
			t.Fatal(err)
		}
		if _, code, data := storedCause(t, s, eps[0]); code != string(CauseNothingUsable) || data.ReleasesFound == nil || *data.ReleasesFound != found {
			t.Errorf("SetTargetCause, %d releases found: %q %+v", found, code, data)
		}
		if c := stateOf(t, s, eps[0]).Cause; c == nil || c.Code != CauseNothingUsable || c.ReleasesFound == nil || *c.ReleasesFound != found {
			t.Errorf("SetTargetCause, %d releases found: the target reads %s", found, show(c))
		}
	}
	// a name the sentence splits at its own separator is whole in the cause given, and what the target reads
	const twice = "not grabbed: A names no episode or season of B names no episode or season of C"
	if err := s.SetTargetCause(ctx, eps[0], twice, TargetCause{Code: CauseNamesNoEpisode, Release: "A names no episode or season of B"}); err != nil {
		t.Fatal(err)
	}
	if detail, code, data := storedCause(t, s, eps[0]); detail != twice || code != string(CauseNamesNoEpisode) || data.Release != "A names no episode or season of B" {
		t.Errorf("SetTargetCause, a whole name: %q %q %+v", detail, code, data)
	}
	if c := stateOf(t, s, eps[0]).Cause; c == nil || c.Code != CauseNamesNoEpisode || c.Release != "A names no episode or season of B" {
		t.Errorf("SetTargetCause, a whole name: the target reads %s", show(c))
	}
	// a code that is not of the list is not stored: the sentence is stored as SetTargetDetail stores it
	if err := s.SetTargetCause(ctx, eps[0], notMade, TargetCause{Code: "noSuchCode"}); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "SetTargetCause, a code not of the list", eps[0], notMade, CauseSourceRefusedFile)
	if ok, err := s.SetTargetState(ctx, eps[0], nil, TargetWanted, "queued: 2 download(s) already in flight (cap 2); tried again when a slot is free"); err != nil || !ok {
		t.Fatalf("SetTargetState: %v %v", ok, err)
	}
	leaves(t, s, "SetTargetState", eps[0], "queued: 2 download(s) already in flight (cap 2); tried again when a slot is free", CauseWaitingForSlot)

	// the queue: RequestTargetGrabs writes its own, DeferTargetGrabRequest a given one
	if q, err := s.RequestTargetGrabs(ctx, eps[1:2]); err != nil || len(q) != 1 {
		t.Fatalf("RequestTargetGrabs: %v %v", q, err)
	}
	leaves(t, s, "RequestTargetGrabs", eps[1], QueuedForGrabText, CauseQueued)
	const slots = "queued: refusing grab: 3 download(s) already in flight (cap 3)"
	if err := s.DeferTargetGrabRequest(ctx, eps[1], 0, slots, nil); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "DeferTargetGrabRequest", eps[1], slots, CauseWaitingForSlot)
	// the same writer with the cause its writer gives: the cause is what is stored
	three := 3
	if err := s.DeferTargetGrabRequest(ctx, eps[1], 0, slots, &TargetCause{Code: CauseWaitingForSlot, Downloads: &three, DownloadLimit: &three}); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "DeferTargetGrabRequest, a cause given", eps[1], slots, CauseWaitingForSlot)
	// a text that ends in the words the reader takes off: whole in the cause given, and what the target reads
	const uncounted = "queued: refusing grab: cannot count active downloads: x; tried again when a slot is free"
	const uncountedText = "x; tried again when a slot is free"
	if err := s.DeferTargetGrabRequest(ctx, eps[1], 0, uncounted, &TargetCause{Code: CauseSlotsUnknown, Text: uncountedText}); err != nil {
		t.Fatal(err)
	}
	if detail, code, data := storedCause(t, s, eps[1]); detail != uncounted || code != string(CauseSlotsUnknown) || data.Text != uncountedText {
		t.Errorf("DeferTargetGrabRequest, a whole text: %q %q %+v", detail, code, data)
	}
	if c := stateOf(t, s, eps[1]).Cause; c == nil || c.Code != CauseSlotsUnknown || c.Text != uncountedText {
		t.Errorf("DeferTargetGrabRequest, a whole text: the target reads %s", show(c))
	}
	// a code that is not of the list is not stored: the sentence is stored as it is without a cause
	if err := s.DeferTargetGrabRequest(ctx, eps[1], 0, slots, &TargetCause{Code: "noSuchCode"}); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "DeferTargetGrabRequest, a code not of the list", eps[1], slots, CauseWaitingForSlot)

	// a grab: bound, moved, failed, recovered
	if _, err := s.ReserveTargetGrab(ctx, TargetGrab{ID: "tg_w1", TitleID: id, ReleaseTitle: "Show.S01E03"}, eps[2], []string{eps[2], eps[3]}); err != nil {
		t.Fatal(err)
	}
	const grabbed = "grabbed NZB S01E03 from Example Source via nzbget"
	if _, err := s.BindTargetGrab(ctx, TargetGrab{ID: "tg_w1", Adapter: "nzbget", ClientJobID: "1"}, grabbed, nil); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "BindTargetGrab", eps[2], grabbed, CauseGrabbed)
	// the same writer with the cause its writer gives: a source whose name holds the
	// reader's separator is whole in the cause given, and what the target reads
	if _, err := s.ReserveTargetGrab(ctx, TargetGrab{ID: "tg_w5", TitleID: id, ReleaseTitle: "Show.S01E07"}, eps[6], []string{eps[6]}); err != nil {
		t.Fatal(err)
	}
	const fromTwice = "grabbed NZB S01E07 from A from B via nzbget"
	if _, err := s.BindTargetGrab(ctx, TargetGrab{ID: "tg_w5", Adapter: "nzbget", ClientJobID: "5"}, fromTwice,
		&TargetCause{Code: CauseGrabbed, Client: "nzbget", Source: "A from B"}); err != nil {
		t.Fatal(err)
	}
	if detail, code, data := storedCause(t, s, eps[6]); detail != fromTwice || code != string(CauseGrabbed) || data.Source != "A from B" || data.Client != "nzbget" {
		t.Errorf("BindTargetGrab, a whole source: %q %q %+v", detail, code, data)
	}
	if c := stateOf(t, s, eps[6]).Cause; c == nil || c.Code != CauseGrabbed || c.Source != "A from B" || c.Client != "nzbget" {
		t.Errorf("BindTargetGrab, a whole source: the target reads %s", show(c))
	}
	// a code that is not of the list is not stored: the sentence is stored as it is without a cause
	if _, err := s.ReserveTargetGrab(ctx, TargetGrab{ID: "tg_w6", TitleID: id, ReleaseTitle: "Show.S01E08"}, eps[7], []string{eps[7]}); err != nil {
		t.Fatal(err)
	}
	const another = "grabbed NZB S01E08 from Example Source via nzbget"
	if _, err := s.BindTargetGrab(ctx, TargetGrab{ID: "tg_w6", Adapter: "nzbget", ClientJobID: "6"}, another, &TargetCause{Code: "noSuchCode"}); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "BindTargetGrab, a code not of the list", eps[7], another, CauseGrabbed)
	const copying = "downloaded; copying into the library"
	if ok, err := s.MoveGrabTarget(ctx, "tg_w1", eps[2], []string{TargetGrabbed}, TargetDownloaded, copying); err != nil || !ok {
		t.Fatalf("MoveGrabTarget: %v %v", ok, err)
	}
	leaves(t, s, "MoveGrabTarget", eps[2], copying, CauseCopying)
	const handing = "downloaded; handing it over to the library"
	if n, err := s.MoveGrabTargets(ctx, "tg_w1", []string{TargetGrabbed, TargetDownloaded}, TargetDownloaded, handing); err != nil || n != 2 {
		t.Fatalf("MoveGrabTargets: %d %v", n, err)
	}
	leaves(t, s, "MoveGrabTargets", eps[3], handing, CauseHandingOver)
	const packaging = "in the library as item it-1; pipeline running"
	if err := s.HoldTarget(ctx, Hold{TargetID: eps[2], ItemID: "it-1", Source: "grab", Detail: packaging}); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "HoldTarget", eps[2], packaging, CausePackaging)
	if err := s.HoldTarget(ctx, Hold{TargetID: eps[3], ItemID: "it-2", Source: "derived", Detail: "in the library"}); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "HoldTarget, a sentence with no code", eps[3], "in the library", "")
	if n, err := s.ClearHolding(ctx, "it-1"); err != nil || n != 1 {
		t.Fatalf("ClearHolding: %d %v", n, err)
	}
	leaves(t, s, "ClearHolding", eps[2], "no longer in the library; wanted again", "")

	// a cancelled grab frees its targets with the reason
	if _, err := s.ReserveTargetGrab(ctx, TargetGrab{ID: "tg_w2", TitleID: id, ReleaseTitle: "Show.S01E05"}, eps[4], []string{eps[4]}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindTargetGrab(ctx, TargetGrab{ID: "tg_w2", Adapter: "nzbget", ClientJobID: "2"}, "grabbed", nil); err != nil {
		t.Fatal(err)
	}
	const cancelled = "cancelled: its download was removed from the client; wanted again, that release blocked for it"
	if _, err := s.FreeTargetGrab(ctx, "tg_w2", cancelled); err != nil {
		t.Fatal(err)
	}
	leaves(t, s, "FreeTargetGrab", eps[4], cancelled, CauseDownloadCancelled)

	// a download that failed: the cause's code, then wrapped as the target is
	// wanted again after it, then — the fifth time — left for someone to look at
	if _, err := s.ReserveTargetGrab(ctx, TargetGrab{ID: "tg_w3", TitleID: id, ReleaseTitle: "Show.S01E06"}, eps[5], []string{eps[5]}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindTargetGrab(ctx, TargetGrab{ID: "tg_w3", Adapter: "nzbget", ClientJobID: "3"}, "grabbed", nil); err != nil {
		t.Fatal(err)
	}
	const lost = "download failed: not enough space"
	if n, err := s.FailGrabTargets(ctx, "tg_w3", []string{eps[5]}, []string{TargetGrabbed}, lost, true); err != nil || n != 1 {
		t.Fatalf("FailGrabTargets: %d %v", n, err)
	}
	leaves(t, s, "FailGrabTargets", eps[5], lost, CauseDownloadFailed)
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET retry_at = now() - interval '1 hour' WHERE id = $1`, eps[5]); err != nil {
		t.Fatal(err)
	}
	if n, err := s.RecoverFailedTargets(ctx); err != nil || n != 1 {
		t.Fatalf("RecoverFailedTargets: %d %v", n, err)
	}
	again := "failed 1 time; wanted again, its failed releases blocked — " + lost
	leaves(t, s, "RecoverFailedTargets", eps[5], again, CauseDownloadFailed)
	if c := stateOf(t, s, eps[5]).Cause; c == nil || c.Failures == nil || *c.Failures != 1 || c.Text != "not enough space" {
		t.Errorf("the wanted again sentence reads %+v: the cause stays, with one failure", c)
	}
	// the fifth failure
	if _, err := s.ReserveTargetGrab(ctx, TargetGrab{ID: "tg_w4", TitleID: id, ReleaseTitle: "Show.S01E06b"}, eps[5], []string{eps[5]}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.BindTargetGrab(ctx, TargetGrab{ID: "tg_w4", Adapter: "nzbget", ClientJobID: "4"}, "grabbed", nil); err != nil {
		t.Fatal(err)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET grab_failures = $2 WHERE id = $1`, eps[5], MaxGrabFailures-1); err != nil {
		t.Fatal(err)
	}
	if n, err := s.FailGrabTargets(ctx, "tg_w4", []string{eps[5]}, []string{TargetGrabbed}, lost, true); err != nil || n != 1 {
		t.Fatalf("FailGrabTargets, the last: %d %v", n, err)
	}
	leaves(t, s, "FailGrabTargets, the last", eps[5], LeftForAHuman+lost, CauseDownloadFailed)
	if c := stateOf(t, s, eps[5]).Cause; c == nil || c.Failures == nil || *c.Failures != MaxGrabFailures {
		t.Errorf("left for someone to look at reads %+v", c)
	}
	// a stale code: the text rewritten without it (an older version beside this one) loses
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET detail = 'search failed: x' WHERE id = $1`, eps[1]); err != nil {
		t.Fatal(err)
	}
	if c := stateOf(t, s, eps[1]).Cause; c == nil || c.Code != CauseSearchFailed || c.Text != "x" {
		t.Errorf("a stale code won over its text: %+v", c)
	}
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets SET detail = 'TMDB moved its air date' WHERE id = $1`, eps[1]); err != nil {
		t.Fatal(err)
	}
	if c := stateOf(t, s, eps[1]).Cause; c != nil {
		t.Errorf("a code outlived its text: %+v", c)
	}
	// the same code with other values stored beside it: the sentence's values are what is read
	if _, err := s.pool.Exec(ctx, `UPDATE acquisition_targets
		SET detail = 'queued: 2 download(s) already in flight (cap 3)', detail_code = 'waitingForSlot',
		    detail_data = '{"downloads":3,"downloadLimit":3}' WHERE id = $1`, eps[1]); err != nil {
		t.Fatal(err)
	}
	if c := stateOf(t, s, eps[1]).Cause; c == nil || c.Code != CauseWaitingForSlot || c.Downloads == nil || *c.Downloads != 2 {
		t.Errorf("a stored value won over the sentence's: %+v", c)
	}
}
