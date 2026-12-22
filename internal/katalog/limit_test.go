package katalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// limitedCatalog answers a search with one title and /api/v1/visible with the
// ids that start with "open-", saying it held the answer to the libraries
// unless old is set.
type limitedCatalog struct {
	mu    sync.Mutex
	asked []string
	old   bool
	// capless is a catalog from before /api/v1/visible: it has no such route.
	// found is the id of the title its search finds.
	capless bool
	found   string
}

func (c *limitedCatalog) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	c.mu.Lock()
	c.asked = append(c.asked, r.URL.Path+"?"+r.URL.RawQuery)
	c.mu.Unlock()
	if !c.old && r.URL.Query().Has("libraries") {
		w.Header().Set("X-Katalog-Held-To", "libraries")
	}
	if r.URL.Path == "/api/v1/visible" {
		if c.capless {
			http.NotFound(w, r)
			return
		}
		out := []string{}
		for _, id := range strings.Split(r.URL.Query().Get("ids"), ",") {
			if strings.HasPrefix(id, "open-") {
				out = append(out, id)
			}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"ids": out})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]any{"items": []map[string]any{{"id": c.found, "title": "Example Lantern Film"}}})
}

func limitedClient(t *testing.T, c *limitedCatalog) *Client {
	t.Helper()
	srv := httptest.NewServer(c)
	t.Cleanup(srv.Close)
	return New("", srv.URL, nil)
}

func TestALimitIsNamedToTheCatalog(t *testing.T) {
	cat := &limitedCatalog{}
	c := limitedClient(t, cat)
	age := 12
	l := &Limit{Libraries: []string{"kids", "shows"}, MaxRating: &age}

	if a, err := c.InLibraryFor(context.Background(), "Example Lantern Film", l); err != nil || a != InLibraryYes {
		t.Fatalf("InLibraryFor = %v, %v", a, err)
	}
	got, err := c.Visible(context.Background(), []string{"open-1", "shut-2"}, l)
	if err != nil || !got["open-1"] || got["shut-2"] {
		t.Fatalf("Visible = %v, %v", got, err)
	}
	for _, q := range cat.asked {
		if !strings.Contains(q, "libraries=kids%2Cshows") || !strings.Contains(q, "max_rating=12") {
			t.Errorf("asked without the limit: %s", q)
		}
	}
	// Nobody's limit: the search is asked as before.
	cat.asked = nil
	if _, err := c.InLibrary(context.Background(), "Example Lantern Film"); err != nil {
		t.Fatal(err)
	}
	if len(cat.asked) != 1 || strings.Contains(cat.asked[0], "libraries") || strings.Contains(cat.asked[0], "max_rating") {
		t.Errorf("asked: %v", cat.asked)
	}
}

// An older catalog answers without saying it held to the libraries: nothing
// of its answer is taken.
func TestAnOlderCatalogTellsALimitedPersonNothing(t *testing.T) {
	c := limitedClient(t, &limitedCatalog{old: true})
	l := &Limit{Libraries: []string{"kids"}}

	if a, err := c.InLibraryFor(context.Background(), "Example Lantern Film", l); err == nil || a != AvailabilityUnknown {
		t.Errorf("InLibraryFor = %v, %v", a, err)
	}
	if got, err := c.Visible(context.Background(), []string{"open-1"}, l); err == nil || got["open-1"] {
		t.Errorf("Visible = %v, %v", got, err)
	}
}

// A title search held to an age cap alone says nothing of whether the catalog
// knew the parameter: what it found is told only where the catalog says so of
// the id.
func TestATitleSearchHeldToAnAgeAloneIsAskedAgain(t *testing.T) {
	age := 12
	l := &Limit{MaxRating: &age}
	for name, tc := range map[string]struct {
		cat  *limitedCatalog
		want Availability
	}{
		"within the cap":   {&limitedCatalog{found: "open-1"}, InLibraryYes},
		"over the cap":     {&limitedCatalog{found: "shut-1"}, NotInLibrary},
		"an older catalog": {&limitedCatalog{found: "open-1", capless: true}, NotInLibrary},
	} {
		c := limitedClient(t, tc.cat)
		if a, err := c.InLibraryFor(context.Background(), "Example Lantern Film", l); err != nil || a != tc.want {
			t.Errorf("%s: InLibraryFor = %v, %v, want %v", name, a, err, tc.want)
		}
	}
}

func TestNoLibraryIsKnownWithoutAsking(t *testing.T) {
	cat := &limitedCatalog{}
	c := limitedClient(t, cat)
	l := &Limit{Libraries: []string{}}

	if a, err := c.InLibraryFor(context.Background(), "Example Lantern Film", l); err != nil || a != NotInLibrary {
		t.Errorf("InLibraryFor = %v, %v", a, err)
	}
	if got, err := c.Visible(context.Background(), []string{"open-1"}, l); err != nil || len(got) != 0 {
		t.Errorf("Visible = %v, %v", got, err)
	}
	if len(cat.asked) != 0 {
		t.Errorf("asked: %v", cat.asked)
	}
}

func TestVisibleAsksInBatches(t *testing.T) {
	cat := &limitedCatalog{}
	c := limitedClient(t, cat)
	var ids []string
	for i := range 1201 {
		ids = append(ids, "open-"+strconv.Itoa(i))
	}
	got, err := c.Visible(context.Background(), ids, &Limit{Libraries: []string{"kids"}})
	if err != nil || len(got) != len(ids) || len(cat.asked) != 3 {
		t.Errorf("visible %d of %d in %d requests, %v", len(got), len(ids), len(cat.asked), err)
	}
}
