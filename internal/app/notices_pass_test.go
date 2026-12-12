package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// hangingTMDB is a TMDB that answers nothing until the call is given up
// on, and counts the calls.
func hangingTMDB(t *testing.T) (*tmdb.Client, *atomic.Int64) {
	t.Helper()
	var calls atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		<-r.Context().Done()
	}))
	t.Cleanup(srv.Close)
	c := tmdb.New("test-key", "en-US")
	c.HTTP, c.BaseURL = srv.Client(), srv.URL
	return c, &calls
}

// A slow TMDB and the notice pass: the notices of one request with many
// askers, kept with its writer's words while TMDB hangs, cost one read of
// TMDB in a pass, not one each — and each waits for TMDB's name.
func TestApps19C6APassReadsTMDBOncePerTitle(t *testing.T) {
	defer shortened(&requestTMDBWait, 100*time.Millisecond)()
	defer shortened(&appsTMDBWait, 300*time.Millisecond)()
	r := newNoticeRig(t)
	tm, calls := hangingTMDB(t)
	r.svc.tm = tm
	ctx := context.Background()
	const askers = 30
	w := r.ask(t, "movie", 45745, writersWords, Requester{Sub: "sub-0"})
	for i := 1; i < askers; i++ {
		r.ask(t, "movie", 45745, writersWords, Requester{Sub: fmt.Sprintf("sub-%d", i)})
	}
	if w.TitleSource != store.TitleSourceWriter {
		t.Fatalf("the request's words are %q's", w.TitleSource)
	}
	if err := r.svc.OnPackaged(ctx, movieEvent("item-x", "45745")); err != nil {
		t.Fatal(err)
	}
	calls.Store(0)
	start := time.Now()
	if n := r.later(2 * time.Minute); n != 0 {
		t.Fatalf("%d posted while TMDB hangs", n)
	}
	took := time.Since(start)
	if got := calls.Load(); got != 1 {
		t.Errorf("the pass read TMDB %d times for %d notices of one title, want once", got, askers)
	}
	if took > appsTMDBWait+2*time.Second {
		t.Errorf("the pass took %s", took)
	}
	st, err := r.st.NoticesOf(ctx, w.ID)
	if err != nil || len(st) != askers {
		t.Fatalf("%d notices: %v", len(st), err)
	}
	for sub, n := range st {
		if n.PostedAt != nil || n.Tries != 0 || n.GaveUpAt != nil {
			t.Errorf("%s's notice, waiting for TMDB: %+v", sub, n)
		}
	}
	// The next pass reads TMDB again, once.
	calls.Store(0)
	r.later(time.Hour)
	if got := calls.Load(); got != 1 {
		t.Errorf("the next pass read TMDB %d times, want once", got)
	}
}

// A slow TMDB and a second request: asking again for a request that is
// there and follows its title answers at once, without reading TMDB.
func TestASecondAskOfARequestDoesNotWaitForTMDB(t *testing.T) {
	defer shortened(&requestTMDBWait, 2*time.Second)()
	r := newNoticeRig(t)
	tm, calls := hangingTMDB(t)
	r.svc.tm = tm
	first := r.ask(t, "movie", 45745, writersWords, Requester{Sub: "sub-a"})
	if first.TitleID == "" {
		t.Fatalf("the first request follows no title: %+v", first)
	}
	calls.Store(0)
	start := time.Now()
	again, created, err := r.svc.Request(context.Background(), store.Wanted{TMDBID: 45745, MediaType: "movie", Title: "Other words"},
		Requester{Sub: "sub-b"})
	took := time.Since(start)
	if err != nil || created || again.ID != first.ID || again.Title != writersWords {
		t.Fatalf("asking again -> %+v created %v: %v", again, created, err)
	}
	if took > 500*time.Millisecond || calls.Load() != 0 {
		t.Errorf("asking again took %s and read TMDB %d times", took, calls.Load())
	}
	askers, err := r.st.AskersOf(context.Background(), []string{first.ID})
	if err != nil || !asked(askers[first.ID], "sub-b") {
		t.Errorf("the second asker is not kept: %+v %v", askers, err)
	}
}
