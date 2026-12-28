package katalog

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// asked records what a catalog is asked: the question of names as "?", any
// other request by its path and whether it asked for names.
type asked []string

// naming answers the question of names with probe (200 with the header, else
// that status; 0 is a 200 without it) and every other request by answer.
func naming(t *testing.T, got *asked, probe int, answer func(w http.ResponseWriter, body string, named bool)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		named := r.Header.Get("Zaentrum-File-Names") == "1"
		if string(raw) == `{"query":"{ __typename }"}` {
			*got = append(*got, "?")
			if !named || r.URL.Path != "/query" {
				t.Errorf("the question: %s, asks for names: %v", r.URL.Path, named)
			}
			if probe == 200 {
				w.Header().Set("Zaentrum-File-Names", "1")
			}
			if probe != 0 && probe != 200 {
				w.WriteHeader(probe)
			}
			return
		}
		line := r.URL.Path
		if named {
			line += " named"
		}
		*got = append(*got, line)
		answer(w, string(raw), named)
	}))
	t.Cleanup(srv.Close)
	return New(srv.URL, srv.URL, nil)
}

func given(body string) string {
	var in struct {
		Path      string         `json:"path"`
		Variables map[string]any `json:"variables"`
	}
	_ = json.Unmarshal([]byte(body), &in)
	if p, ok := in.Variables["path"].(string); ok {
		return p
	}
	return in.Path
}

func TestAHandOverByNameOrByPath(t *testing.T) {
	cases := []struct {
		name  string
		probe int
		// refuses is the status a hand-over by name is turned down with, without
		// the header: a catalog rolled back after the question.
		refuses int
		sent    []string
		fails   bool
		code    int // of an IngestError
	}{
		{name: "takes names", probe: 200, sent: []string{"media:/f.mkv"}},
		{name: "from before names", probe: 0, sent: []string{"/own/f.mkv"}},
		{name: "no such route", probe: 404, sent: []string{"/own/f.mkv"}},
		{name: "GraphQL not answered", probe: 405, sent: []string{"/own/f.mkv"}},
		{name: "a gateway's error", probe: 502, fails: true},
		{name: "a bad request", probe: 400, fails: true},
		{name: "not signed in", probe: 401, fails: true, code: 401},
		{name: "not allowed", probe: 403, fails: true, code: 403},
		{name: "rolled back, refused", probe: 200, refuses: 400, sent: []string{"media:/f.mkv", "/own/f.mkv"}},
		{name: "rolled back, a conflict", probe: 200, refuses: 409, sent: []string{"media:/f.mkv", "/own/f.mkv"}},
		{name: "too many requests", probe: 200, refuses: 429, sent: []string{"media:/f.mkv"}, fails: true, code: 429},
		{name: "out of time", probe: 200, refuses: 408, sent: []string{"media:/f.mkv"}, fails: true, code: 408},
		{name: "a sign-in lost", probe: 200, refuses: 401, sent: []string{"media:/f.mkv"}, fails: true, code: 401},
		{name: "out of order", probe: 200, refuses: 502, sent: []string{"media:/f.mkv"}, fails: true, code: 502},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got asked
			var sent []string
			kc := naming(t, &got, c.probe, func(w http.ResponseWriter, body string, named bool) {
				sent = append(sent, given(body))
				if named && c.refuses != 0 {
					w.WriteHeader(c.refuses)
					return
				}
				_, _ = w.Write([]byte(`{"itemId":"i1","created":true}`))
			})
			res, err := kc.Ingest(context.Background(), IngestRequest{Path: "/own/f.mkv", Name: "media:/f.mkv", Type: "movie", Title: "F"})
			if !slices.Equal(sent, c.sent) {
				t.Errorf("sent %v, want %v", sent, c.sent)
			}
			if (err != nil) != c.fails || err == nil && res.ItemID != "i1" {
				t.Fatalf("%+v %v", res, err)
			}
			var ie *IngestError
			if code := 0; errors.As(err, &ie) && ie.Code != c.code || !errors.As(err, &ie) && c.code != code {
				t.Errorf("want an IngestError of %d: %v", c.code, err)
			}
		})
	}
	t.Run("a refusal of a catalog that takes names is its answer", func(t *testing.T) {
		var got asked
		kc := naming(t, &got, 200, func(w http.ResponseWriter, _ string, named bool) {
			if named {
				w.Header().Set("Zaentrum-File-Names", "1")
			}
			w.WriteHeader(400)
		})
		_, err := kc.Ingest(context.Background(), IngestRequest{Path: "/own/f.mkv", Name: "media:/f.mkv"})
		if !slices.Equal(got, asked{"?", "/api/ingest named"}) || err == nil {
			t.Errorf("asked %v: %v", got, err)
		}
	})
	t.Run("a file without a name is asked about nothing", func(t *testing.T) {
		var got asked
		kc := naming(t, &got, 200, func(w http.ResponseWriter, _ string, _ bool) { _, _ = w.Write([]byte(`{"itemId":"i1"}`)) })
		if _, err := kc.Ingest(context.Background(), IngestRequest{Path: "/own/f.mkv"}); err != nil ||
			!slices.Equal(got, asked{"/api/ingest"}) {
			t.Errorf("asked %v: %v", got, err)
		}
	})
}

func TestAPlaceAskedForByName(t *testing.T) {
	ask := PlaceRequest{Kind: PlaceMovie, Use: PlaceNew, Bytes: 1, Names: true}
	for _, c := range []struct {
		name       string
		probe      int
		names      bool // its schema has folderName
		folderName string
		asks       int // takePlaces
	}{
		{"takes names", 200, true, "fast:/.work/incoming ", 1},
		{"from before names", 0, false, "", 1},
		{"rolled back after the question", 200, false, "", 2},
	} {
		t.Run(c.name, func(t *testing.T) {
			var got asked
			var queries []string
			kc := naming(t, &got, c.probe, func(w http.ResponseWriter, body string, named bool) {
				queries = append(queries, body)
				if named {
					t.Error("takePlace asked for names by the header: its folder stays a path")
				}
				if strings.Contains(body, "folderName") && !c.names {
					w.WriteHeader(422)
					_, _ = w.Write([]byte(`{"errors":[{"message":"Cannot query field \"folderName\" on type \"StoragePlace\"."}]}`))
					return
				}
				name := "null"
				if strings.Contains(body, "folderName") {
					name = strconv.Quote("fast:/.work/incoming ")
				}
				_, _ = w.Write([]byte(`{"data":{"takePlace":{"id":"p","storage":"fast","folder":" /c/fast ","folderName":` + name +
					`,"waits":null}}}`))
			})
			p, err := kc.TakePlace(context.Background(), ask)
			if err != nil || p.Folder != "/c/fast" || p.FolderName != c.folderName || len(queries) != c.asks {
				t.Errorf("%q %v after %v", p.FolderName, err, queries)
			}
			if last := queries[len(queries)-1]; !c.names && strings.Contains(last, "folderName") {
				t.Errorf("the last ask: %s", last)
			}
		})
	}
	t.Run("the question without an answer asks for no place", func(t *testing.T) {
		var got asked
		kc := naming(t, &got, 502, func(http.ResponseWriter, string, bool) { t.Error("asked for a place") })
		if _, err := kc.TakePlace(context.Background(), ask); err == nil {
			t.Error("no error")
		}
	})
}

func TestAReplaceByNameOrByPath(t *testing.T) {
	ok := `{"data":{"replaceSource":{"itemId":"i1","path":"x"}}}`
	no := `{"errors":[{"message":"x is no absolute path","extensions":{"code":"SOURCE_REFUSED"}}]}`
	cases := []struct {
		name         string
		probe        int
		status       int    // of an answer by name, without the header
		answer       string // to a name
		sent         []string
		status2, ret int // ReplaceError.Status
		code         string
		fails        bool
	}{
		{name: "takes names", probe: 200, answer: ok, sent: []string{"media:/f.mkv"}},
		{name: "from before names", probe: 0, sent: []string{"/own/f.mkv"}},
		{name: "rolled back", probe: 200, answer: no, sent: []string{"media:/f.mkv", "/own/f.mkv"}},
		{name: "a sign-in lost", probe: 200, status: 401, sent: []string{"media:/f.mkv"}, fails: true, ret: 401},
		{name: "out of order", probe: 200, status: 502, sent: []string{"media:/f.mkv"}, fails: true},
		{name: "not signed in", probe: 401, fails: true, ret: 401},
		{name: "a gateway's error", probe: 502, fails: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			var got asked
			var sent []string
			kc := naming(t, &got, c.probe, func(w http.ResponseWriter, body string, named bool) {
				sent = append(sent, given(body))
				switch {
				case named && c.status != 0:
					w.WriteHeader(c.status)
				case named:
					_, _ = w.Write([]byte(c.answer))
				default:
					_, _ = w.Write([]byte(ok))
				}
			})
			res, err := kc.ReplaceSource(context.Background(), ReplaceRequest{ItemID: "i1", Path: "/own/f.mkv", Name: "media:/f.mkv"})
			if !slices.Equal(sent, c.sent) {
				t.Errorf("sent %v, want %v", sent, c.sent)
			}
			if (err != nil) != c.fails || err == nil && res.ItemID != "i1" {
				t.Fatalf("%+v %v", res, err)
			}
			var re *ReplaceError
			status := 0
			if errors.As(err, &re) {
				status = re.Status
			}
			if status != c.ret {
				t.Errorf("want a ReplaceError of %d: %v", c.ret, err)
			}
		})
	}
}
