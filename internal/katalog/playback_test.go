package katalog

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type oneToken struct{}

func (oneToken) Token(context.Context) (string, error) { return "a-token", nil }
func (oneToken) Enabled() bool                         { return true }

// What an item is played from is its original's path, else its package's
// record; any answer that does not say it of that item is an error, or no file.
func TestPlayback(t *testing.T) {
	for _, c := range []struct {
		name, body string
		code       int
		file, err  string
	}{
		{name: "an original", body: `{"itemId":"a/1","original":{"path":"/m/a.mkv"},"package":{"dir":"/p/a","record":"r.json"}}`, file: "/m/a.mkv"},
		{name: "a package alone", body: `{"itemId":"a/1","original":null,"package":{"dir":"/p/a","record":"r.json"}}`, file: "/p/a/r.json"},
		{name: "a package without a folder", body: `{"itemId":"a/1","package":{"record":"r.json"}}`},
		{name: "a package without a record", body: `{"itemId":"a/1","package":{"dir":"/p/a"}}`},
		{name: "neither", body: `{"itemId":"a/1"}`},
		{name: "another item", body: `{"itemId":"b","original":{"path":"/m/b.mkv"}}`, err: "about item"},
		{name: "not found", code: 404, body: `{}`, err: "HTTP 404"},
		{name: "down", code: 503, body: `{"itemId":"a/1","original":{"path":"/m/a.mkv"}}`, err: "HTTP 503"},
		{name: "no JSON", body: `<html>`, err: "decode"},
	} {
		t.Run(c.name, func(t *testing.T) {
			asked, bearer := "", ""
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				asked, bearer = r.URL.EscapedPath(), r.Header.Get("Authorization")
				if c.code != 0 {
					w.WriteHeader(c.code)
				}
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			p, err := New("", srv.URL, oneToken{}).Playback(context.Background(), "a/1")
			if asked != "/api/v1/items/a%2F1/playback" || bearer != "Bearer a-token" {
				t.Errorf("asked %s as %q", asked, bearer)
			}
			if (err == nil) != (c.err == "") || (err != nil && !strings.Contains(err.Error(), c.err)) {
				t.Fatalf("error %v, want %q", err, c.err)
			}
			if p.File() != c.file {
				t.Errorf("file %q, want %q", p.File(), c.file)
			}
		})
	}
	if _, err := New("", "", nil).Playback(context.Background(), "a"); err == nil {
		t.Error("no error without a catalog to ask")
	}
}

// The catalog's words on what it did not take over never cost the answer they
// come with, in whatever form they are.
func TestWhatWasNotTakenOverIsRead(t *testing.T) {
	for body, want := range map[string]Words{
		`{"itemId":"a"}`:                                "",
		`{"itemId":"a","notTakenOver":null}`:            "",
		`{"itemId":"a","notTakenOver":"its name"}`:      "its name",
		`{"itemId":"a","notTakenOver":["name","year"]}`: `["name","year"]`,
	} {
		var res IngestResult
		if err := json.Unmarshal([]byte(body), &res); err != nil || res.ItemID != "a" || res.NotTakenOver != want {
			t.Errorf("%s: %+v, %v", body, res, err)
		}
	}
}
