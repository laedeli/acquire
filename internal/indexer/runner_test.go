package indexer

import (
	"context"
	"testing"

	"github.com/laedeli/acquire/internal/release"
)

type fakeRunner struct{ got []Query }

func (f *fakeRunner) Search(_ context.Context, q Query) ([]release.Release, error) {
	f.got = append(f.got, q)
	return []release.Release{{Title: "From the runner", Protocol: "torrent"}}, nil
}

// A source with a Runner is asked through it, scoped to its categories for
// the query's media unless the query names its own, and says its caps
// without a request.
func TestClientHandsARunnersSourceToIt(t *testing.T) {
	r := &fakeRunner{}
	caps := &Caps{Search: SearchMode{Available: true, Params: []string{"q"}}}
	src := Source{ID: 4, Name: "site", Protocol: "torrent", BaseURL: "http://127.0.0.1:1",
		Categories: Categories{Movie: []int{2040}, TV: []int{5040}}, Caps: caps, Runner: r}
	c := &Client{}
	items, err := c.Search(context.Background(), src, Query{Kind: "search", Term: "x", Media: "tv"})
	if err != nil || len(items) != 1 || items[0].Title != "From the runner" {
		t.Fatalf("search: %v %v", items, err)
	}
	if _, err := c.Search(context.Background(), src, Query{Kind: "search", Cats: []int{2000}}); err != nil {
		t.Fatal(err)
	}
	if len(r.got) != 2 || len(r.got[0].Cats) != 1 || r.got[0].Cats[0] != 5040 || r.got[1].Cats[0] != 2000 {
		t.Fatalf("queries: %+v", r.got)
	}
	got, err := c.FetchCaps(context.Background(), src)
	if err != nil || got != caps {
		t.Fatalf("caps: %v %v", got, err)
	}
	src.Caps = nil
	if _, err := c.FetchCaps(context.Background(), src); err == nil {
		t.Fatal("a runner without caps answered caps")
	}
}
