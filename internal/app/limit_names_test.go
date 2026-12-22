package app

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/laedeli/acquire/internal/katalog"
)

// The libraries an admin's list names are asked of the catalog in batches, and
// kept a while: a name some minutes, a failure briefly.
func TestLibraryNamesAreAskedInBatchesAndKept(t *testing.T) {
	var asked atomic.Int32
	var down atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		if down.Load() {
			http.Error(w, "no", http.StatusBadGateway)
			return
		}
		var body struct {
			Variables map[string]string `json:"variables"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		data := map[string]any{}
		for alias, id := range body.Variables {
			data[alias] = map[string]any{"inLibrary": map[string]any{"name": "Library of " + id}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": data})
	}))
	t.Cleanup(srv.Close)
	now := time.Now()
	s := &Service{kc: katalog.New(srv.URL, "", nil), now: func() time.Time { return now }}
	var items []string
	for i := range 120 {
		items = append(items, "item-"+strconv.Itoa(i))
	}
	read := func(what string, calls int32, named int) {
		t.Helper()
		before := asked.Load()
		got, have := s.namesOf(context.Background(), "token", items), 0
		for _, id := range items {
			if got[id] == "Library of "+id {
				have++
			}
		}
		if n := asked.Load() - before; n != calls || have != named {
			t.Errorf("%s: %d calls and %d of %d named, want %d and %d", what, n, have, len(items), calls, named)
		}
	}
	read("the first read", 3, 120)
	read("a read within the minutes a name is kept", 0, 120)

	now = now.Add(libraryNameKept + time.Second)
	down.Store(true)
	// one call, and the batches after it are not asked
	read("the catalog failing", 1, 0)
	read("a read just after", 0, 0)
	down.Store(false)
	now = now.Add(libraryNameFailed + time.Second)
	read("once the failure is forgotten", 3, 120)
}
