package katalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// takePlace is asked of katalog-manager's GraphQL at /query with the service
// account's bearer, its arguments written into the query; its answer is a
// folder, or what the file waits for.
func TestTakePlaceAsksTheCatalog(t *testing.T) {
	var query, auth, answer string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/query" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		auth = r.Header.Get("Authorization")
		var body struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		query = body.Query
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := New(srv.URL, "", staticToken("svc-token"))
	ctx := context.Background()

	answer = `{"data":{"takePlace":{"id":"p1","storage":"fast","folder":"/v/fast/.work/incoming","waits":null}}}`
	got, err := c.TakePlace(ctx, PlaceRequest{Kind: PlaceMovie, Use: PlaceNew, Bytes: 123})
	if err != nil || got != (Place{ID: "p1", Storage: "fast", Folder: "/v/fast/.work/incoming"}) {
		t.Fatalf("a place: %+v %v", got, err)
	}
	if want := "mutation { takePlace(kind: MOVIE, use: NEW, bytes: 123.0) { id storage folder waits } }"; query != want {
		t.Errorf("query %q, want %q", query, want)
	}
	if auth != "Bearer svc-token" {
		t.Errorf("Authorization %q", auth)
	}

	answer = `{"data":{"takePlace":{"id":null,"storage":"fast","folder":null,"waits":"NO_ROOM"}}}`
	got, err = c.TakePlace(ctx, PlaceRequest{ItemID: `it"em`, Use: PlaceReplace, Bytes: 5, Renew: "p1"})
	if err != nil || got != (Place{Storage: "fast", Waits: WaitNoRoom}) {
		t.Fatalf("a wait: %+v %v", got, err)
	}
	if want := `mutation { takePlace(itemId: "it\"em", use: REPLACE, bytes: 5.0, renew: "p1") { id storage folder waits } }`; query != want {
		t.Errorf("query %q, want %q", query, want)
	}
	answer = `{"data":{"takePlace":{"waits":"storage-away"}}}`
	if got, err = c.TakePlace(ctx, PlaceRequest{Kind: PlaceEpisode, Use: PlaceNew}); err != nil || got.Waits != WaitAway {
		t.Fatalf("away: %+v %v", got, err)
	}
}

// A catalog without takePlace — no GraphQL at all, or a schema that has no
// such field — is told apart from one that could not be asked.
func TestACatalogWithoutTakePlace(t *testing.T) {
	code, answer := 0, ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(code)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := New(srv.URL, "", nil)
	ask := PlaceRequest{Kind: PlaceMovie, Use: PlaceNew}
	ctx := context.Background()

	for _, none := range []struct {
		code int
		body string
	}{
		{404, "404 page not found"},
		{405, ""},
		{422, `{"errors":[{"message":"Cannot query field \"takePlace\" on type \"Mutation\".","extensions":{"code":"GRAPHQL_VALIDATION_FAILED"}}],"data":null}`},
		{200, `{"errors":[{"message":"Cannot query field \"takePlace\" on type \"Mutation\"."}]}`},
	} {
		code, answer = none.code, none.body
		if _, err := c.TakePlace(ctx, ask); !errors.Is(err, ErrNoTakePlace) {
			t.Errorf("%d %s: %v, want ErrNoTakePlace", none.code, none.body, err)
		}
	}
	if _, err := New("", "", nil).TakePlace(ctx, ask); !errors.Is(err, ErrNoTakePlace) {
		t.Errorf("no catalog: %v", err)
	}

	for _, failed := range []struct {
		code      int
		body      string
		errorCode string
	}{
		{502, "bad gateway", ""},
		{200, `{"data":{"takePlace":null}}`, ""},
		{200, `{"data":{"takePlace":{"id":"p1"}}}`, ""},
		{200, `{"data":null,"errors":[{"message":"unknown item: x","extensions":{"code":"NOT_FOUND"}}]}`, PlaceNotFound},
	} {
		code, answer = failed.code, failed.body
		_, err := c.TakePlace(ctx, ask)
		var pe *PlaceError
		if !errors.As(err, &pe) || pe.Code != failed.errorCode || errors.Is(err, ErrNoTakePlace) {
			t.Errorf("%d %s: %v", failed.code, failed.body, err)
		}
	}
}

// The catalog's words for a storage, as it says them.
func TestTheCatalogsWordsForAStorage(t *testing.T) {
	name, folder, ok := StorageOther("This title is kept on the storage “fast”. Put the file into its folder “/v/fast/.work/incoming”.")
	if !ok || name != "fast" || folder != "/v/fast/.work/incoming" {
		t.Errorf("other: %q %q %v", name, folder, ok)
	}
	for sentence, want := range map[string]string{
		"The storage “fast” is away. Nothing was changed.": WaitAway,
		"The storage “fast” has no room for this title.":   WaitNoRoom,
	} {
		if reason, name, ok := StorageWaits(sentence); !ok || reason != want || name != "fast" {
			t.Errorf("%s: %q %q %v", sentence, reason, name, ok)
		}
		if _, _, ok := StorageOther(sentence); ok {
			t.Errorf("%s reads as another storage", sentence)
		}
	}
	if _, _, ok := StorageWaits("path must be under the arrivals' root"); ok {
		t.Error("another sentence reads as a storage's")
	}
}
