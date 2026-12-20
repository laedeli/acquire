package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
)

// grabSeries makes a monitored series with n aired, wanted episodes and returns
// the target ids in episode order.
func grabSeries(t *testing.T, st *store.Store, tmdb int64, n int) []string {
	t.Helper()
	ctx := context.Background()
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: tmdb, TVDBID: tmdb + 100000, Kind: "series", Title: fmt.Sprintf("Show %d", tmdb),
		Monitored: true, MonitorNew: true, SeriesType: "standard"}); err != nil {
		t.Fatal(err)
	}
	id := store.TitleID("series", tmdb)
	aired := time.Now().Add(-48 * time.Hour)
	var ids []string
	for e := 1; e <= n; e++ {
		season, ep := 1, e
		tid := store.TargetID(id, &season, &ep)
		if err := st.UpsertTarget(ctx, store.Target{ID: tid, TitleID: id, Kind: "episode",
			SeasonNumber: &season, EpisodeNumber: &ep, Monitored: true, State: store.TargetWanted}); err != nil {
			t.Fatal(err)
		}
		if err := st.SetAirWindow(ctx, tid, &aired, 0); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, tid)
	}
	return ids
}

func grabBody(ids ...string) string {
	b, _ := json.Marshal(map[string]any{"targetIds": ids})
	return string(b)
}

// POST /api/targets/grab answers the targets queued, how many distinct ones it
// left out, and why: always the four keys, a zero too, summing to the count.
func TestGrabTargetsAnswerSaysWhy(t *testing.T) {
	s, st := testServer(t)
	h := s.Handler()
	ctx := context.Background()
	eps := grabSeries(t, st, 41, 3)
	if err := st.HoldTarget(ctx, store.Hold{TargetID: eps[2], ItemID: "x"}); err != nil {
		t.Fatal(err)
	}

	w, out := call(t, h, http.MethodPost, "/api/targets/grab", grabBody(eps[0], eps[1], eps[0], eps[2], "no-such-target", "no-such-target"))
	if w.Code != http.StatusAccepted {
		t.Fatalf("grab -> %d %s", w.Code, w.Body.String())
	}
	var queued []string
	for _, v := range out["queued"].([]any) {
		queued = append(queued, v.(string))
	}
	if want := []string{eps[0], eps[1]}; !slices.Equal(queued, want) {
		t.Errorf("queued %v, want %v", queued, want)
	}
	if out["skipped"] != float64(2) {
		t.Errorf("skipped %v, want 2 distinct targets left out", out["skipped"])
	}
	by, _ := out["skippedBy"].(map[string]any)
	want := map[string]any{"inLibrary": float64(1), "onTheWay": float64(0), "awaiting": float64(0), "notFound": float64(1)}
	if len(by) != 4 {
		t.Errorf("skippedBy %v has %d keys, want 4", by, len(by))
	}
	sum := 0.0
	for k, v := range want {
		if by[k] != v {
			t.Errorf("skippedBy.%s = %v, want %v", k, by[k], v)
		}
		sum += by[k].(float64)
	}
	if sum != out["skipped"] {
		t.Errorf("the four counts sum to %v, skipped is %v", sum, out["skipped"])
	}

	// nothing left out: the four keys are there, all 0
	_, out = call(t, h, http.MethodPost, "/api/targets/grab", grabBody(eps[0]))
	by, _ = out["skippedBy"].(map[string]any)
	if len(by) != 4 || out["skipped"] != float64(0) {
		t.Errorf("a grab that skips nothing: %v", out)
	}
}

// The limit of 200 is checked on the body as sent: 200 ids are taken even when
// they name one target, 201 are refused, and an empty or a broken body too.
func TestGrabTargetsLimitIsOnTheBodyAsSent(t *testing.T) {
	s, st := testServer(t)
	h := s.Handler()
	eps := grabSeries(t, st, 42, 1)

	same := make([]string, maxTargetGrabs)
	for i := range same {
		same[i] = eps[0]
	}
	if w, out := call(t, h, http.MethodPost, "/api/targets/grab", grabBody(same...)); w.Code != http.StatusAccepted || out["skipped"] != float64(0) {
		t.Errorf("200 ids of one target -> %d %s, want 202 and nothing left out", w.Code, w.Body.String())
	}
	if w, _ := call(t, h, http.MethodPost, "/api/targets/grab", grabBody(append(same, eps[0])...)); w.Code != http.StatusBadRequest {
		t.Errorf("201 ids -> %d, want 400", w.Code)
	}
	for body, name := range map[string]string{`{}`: "no ids", `{"targetIds":[]}`: "an empty list", `not json`: "a body that is no JSON"} {
		if w, _ := call(t, h, http.MethodPost, "/api/targets/grab", body); w.Code != http.StatusBadRequest {
			t.Errorf("%s -> %d, want 400", name, w.Code)
		}
	}
}
