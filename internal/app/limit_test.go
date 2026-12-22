package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/katalog"
)

// A "ready" notice tells a limited person only of a title of their own: of
// one that came into another library they are told nothing, and behind a
// catalog that cannot say, nothing either.
func TestAReadyNoticeOfATitleInAnotherLibraryIsNotPosted(t *testing.T) {
	r := newNoticeRig(t)
	var old atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, rq *http.Request) {
		if rq.URL.Path != "/api/v1/visible" {
			http.NotFound(w, rq)
			return
		}
		ids := strings.Split(rq.URL.Query().Get("ids"), ",")
		if !old.Load() {
			w.Header().Set("X-Katalog-Held-To", "libraries")
			ids = slices.DeleteFunc(ids, func(id string) bool { return id != "item-kids" })
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ids": ids})
	}))
	t.Cleanup(srv.Close)
	r.svc.kc = katalog.New("", srv.URL, nil)
	ctx := context.Background()
	kids := &katalog.Limit{Libraries: []string{"kids"}}

	r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-kids", Limit: kids})
	r.ask(t, "movie", 45745, "Sintel", Requester{Sub: "sub-free"})
	r.ask(t, "movie", 10378, "Big Buck Bunny", Requester{Sub: "sub-kids", Limit: kids})
	for _, ev := range [][2]string{{"item-films", "45745"}, {"item-kids", "10378"}} {
		if err := r.svc.OnPackaged(ctx, movieEvent(ev[0], ev[1])); err != nil {
			t.Fatal(err)
		}
	}
	r.later(2 * time.Minute)
	if got := r.poster.to("sub-kids"); len(got) != 1 || got[0].ItemID != "item-kids" {
		t.Errorf("the limited person was told %+v", got)
	}
	if got := r.poster.to("sub-free"); len(got) != 1 || got[0].ItemID != "item-films" {
		t.Errorf("a person without a limit was told %+v", got)
	}

	old.Store(true)
	r.ask(t, "movie", 133701, "Tears of Steel", Requester{Sub: "sub-kids", Limit: kids})
	if err := r.svc.OnPackaged(ctx, movieEvent("item-tos", "133701")); err != nil {
		t.Fatal(err)
	}
	r.later(2 * time.Minute)
	r.later(2 * noticeMaxAge)
	if got := r.poster.to("sub-kids"); len(got) != 1 {
		t.Errorf("behind an older catalog the limited person was told %+v", got)
	}
}
