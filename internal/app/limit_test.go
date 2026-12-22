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
	"github.com/laedeli/acquire/internal/store"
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

	// The limit is lifted, and the next call with their own token says so: a
	// request made before is told of like anyone's, with nothing asked anew.
	old.Store(false)
	r.ask(t, "movie", 990202, "Example Mirror Film", Requester{Sub: "sub-lifted", Limit: kids, Issued: r.now.Add(-time.Minute)})
	r.svc.KeepLimit(ctx, Requester{Sub: "sub-lifted", Issued: r.now})
	// Of a person no call named the limit of nothing is known: told that a
	// title is ready, and not which.
	if _, _, err := r.svc.Request(ctx, store.Wanted{TMDBID: 990555, MediaType: "movie", Title: "Example Unnamed Film"},
		Requester{Sub: "sub-apps", Apps: true}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range [][2]string{{"item-mirror", "990202"}, {"item-unnamed", "990555"}} {
		if err := r.svc.OnPackaged(ctx, movieEvent(ev[0], ev[1])); err != nil {
			t.Fatal(err)
		}
	}
	r.later(2 * time.Minute)
	if got := r.poster.to("sub-lifted"); len(got) != 1 || got[0].ItemID != "item-mirror" {
		t.Errorf("one whose limit was lifted was told %+v", got)
	}
	if got := r.poster.to("sub-apps"); len(got) != 1 || got[0].Title != "A title you asked for is ready" ||
		got[0].ItemID != "" || got[0].Open != nil {
		t.Errorf("one of whom no limit was ever kept was told %+v", got)
	}
}

// Somebody who only uses the apps: a pass said that they have no limit, so
// their notice names its title. A day later that is not known any more, and
// the notice names none. One a pass said a limit of is told nothing of a
// title in another library.
func TestAReadyNoticeOfSomebodyWhoOnlyUsesTheApps(t *testing.T) {
	r := newNoticeRig(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Katalog-Held-To", "libraries")
		_ = json.NewEncoder(w).Encode(map[string]any{"ids": []string{}})
	}))
	t.Cleanup(srv.Close)
	r.svc.kc = katalog.New("", srv.URL, nil)
	ctx := context.Background()
	ask := func(sub string, tmdbID int64, title string) {
		t.Helper()
		if _, _, err := r.svc.Request(ctx, store.Wanted{TMDBID: tmdbID, MediaType: "movie", Title: title},
			Requester{Sub: sub, Apps: true}); err != nil {
			t.Fatal(err)
		}
	}
	ready := func(item, tmdbID string) {
		t.Helper()
		if err := r.svc.OnPackaged(ctx, movieEvent(item, tmdbID)); err != nil {
			t.Fatal(err)
		}
		r.later(2 * time.Minute)
	}
	r.svc.KeepPassLimit(ctx, "sub-free", nil, r.now)
	r.svc.KeepPassLimit(ctx, "sub-kids", &katalog.Limit{Libraries: []string{"kids"}}, r.now)
	ask("sub-free", 990202, "Example Mirror Film")
	ask("sub-kids", 990202, "Example Mirror Film")
	ready("item-mirror", "990202")
	if got := r.poster.to("sub-free"); len(got) != 1 || got[0].ItemID != "item-mirror" {
		t.Errorf("one a pass said has no limit was told %+v", got)
	}
	if got := r.poster.to("sub-kids"); len(got) != 0 {
		t.Errorf("one a pass said a limit of was told %+v", got)
	}

	ask("sub-free", 990555, "Example Unnamed Film")
	r.now = r.now.Add(PassLimitKept)
	ready("item-unnamed", "990555")
	if got := r.poster.to("sub-free"); len(got) != 2 || got[1].Title != "A title you asked for is ready" ||
		got[1].ItemID != "" || got[1].Open != nil {
		t.Errorf("a day after the pass: told %+v", got)
	}

	// What counts is what is known as the notice is sent, not as it is made.
	r.svc.KeepPassLimit(ctx, "sub-late", nil, r.now)
	ask("sub-late", 990556, "Example Late Film")
	r.now = r.now.Add(PassLimitKept - 30*time.Second)
	ready("item-late", "990556")
	if got := r.poster.to("sub-late"); len(got) != 1 || got[0].Title != "A title you asked for is ready" ||
		got[0].ItemID != "" || got[0].Open != nil {
		t.Errorf("a notice made within the day and sent after it: told %+v", got)
	}
}
