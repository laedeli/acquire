package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/katalog"
)

// What the catalog says a limit shows is asked once in some seconds, however
// many lists name the items: by limit, and only of items not asked yet. A
// question that failed is asked again.
func TestWhatALimitShowsIsKeptSomeSeconds(t *testing.T) {
	var mu sync.Mutex
	var asked []string
	down := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, r.URL.Query().Get("ids"))
		if down {
			http.Error(w, "no", http.StatusBadGateway)
			return
		}
		ids := slices.DeleteFunc(strings.Split(r.URL.Query().Get("ids"), ","), func(id string) bool { return id == "shut" })
		w.Header().Set("X-Katalog-Held-To", "libraries")
		_ = json.NewEncoder(w).Encode(map[string]any{"ids": ids})
	}))
	t.Cleanup(srv.Close)
	now := time.Now()
	s := &Service{kc: katalog.New("", srv.URL, nil), now: func() time.Time { return now }}
	kids := &katalog.Limit{Libraries: []string{"kids", "shows"}}
	read := func(what string, l *katalog.Limit, ids []string, shown int, questions ...string) {
		t.Helper()
		mu.Lock()
		asked = nil
		mu.Unlock()
		got := s.visible(context.Background(), l, ids)
		mu.Lock()
		defer mu.Unlock()
		if len(got) != shown || !slices.Equal(asked, questions) {
			t.Errorf("%s: %v shown, asked %q, want %d shown and %q", what, got, asked, shown, questions)
		}
	}
	read("the first", kids, []string{"a", "shut"}, 1, "a,shut")
	read("again", kids, []string{"shut", "a"}, 1)
	read("the same libraries in another order", &katalog.Limit{Libraries: []string{"shows", "kids"}}, []string{"a"}, 1)
	read("one more", kids, []string{"a", "b", "shut"}, 2, "b")
	read("another limit", &katalog.Limit{Libraries: []string{"films"}}, []string{"a"}, 1, "a")

	now = now.Add(visibleKept)
	down = true
	read("later, the catalog failing", kids, []string{"a"}, 0, "a")
	down = false
	read("after the failure", kids, []string{"a"}, 1, "a")
}
