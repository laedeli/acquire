package katalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	graphql "github.com/graph-gophers/graphql-go"
)

// takePlace as katalog-manager declares it, answered by the GraphQL library it
// uses.
const takePlaceSchema = `
schema { query: Query mutation: Mutation }
type Query { x: Int }
enum PlaceKind { MOVIE SERIES EPISODE TRACK }
enum PlaceUse { NEW REPLACE EXTRA }
enum PlaceWaits { NO_ROOM STORAGE_AWAY }
type StoragePlace { id: ID storage: String folder: String waits: PlaceWaits }
type Mutation {
  takePlace(kind: PlaceKind, itemId: ID, use: PlaceUse!, bytes: Float!, promise: Boolean, renew: ID): StoragePlace!
}
`

type libraryRoot struct{ bytes *float64 }

type libraryPlace struct{}

func (libraryPlace) ID() *graphql.ID  { return nil }
func (libraryPlace) Storage() *string { return nil }
func (libraryPlace) Folder() *string  { f := "/v/media/.work/incoming"; return &f }
func (libraryPlace) Waits() *string   { return nil }

func (libraryRoot) X() *int32 { return nil }

func (r libraryRoot) TakePlace(_ context.Context, args struct {
	Kind    *string
	ItemID  *graphql.ID
	Use     string
	Bytes   float64
	Promise *bool
	Renew   *graphql.ID
}) (*libraryPlace, error) {
	*r.bytes = args.Bytes
	return &libraryPlace{}, nil
}

// A file of more than 2 GiB is asked about like any other: the catalog's
// library reads its size.
func TestTakePlaceOfALargeFile_L_C21(t *testing.T) {
	var asked float64
	schema := graphql.MustParseSchema(takePlaceSchema, &libraryRoot{bytes: &asked})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Query string `json:"query"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(schema.Exec(r.Context(), body.Query, "", nil))
	}))
	defer srv.Close()
	for _, size := range []int64{123, 1<<31 - 1, 1 << 31, 90 << 30} {
		asked = 0
		got, err := New(srv.URL, "", nil).TakePlace(context.Background(),
			PlaceRequest{ItemID: "item-1", Use: PlaceReplace, Bytes: size, Renew: "p1"})
		if err != nil || got.Folder != "/v/media/.work/incoming" || asked != float64(size) {
			t.Errorf("%d bytes: %+v %v, the catalog read %.0f", size, got, err, asked)
		}
	}
}
