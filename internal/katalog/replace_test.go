package katalog

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// replaceSource is asked of katalog-manager's GraphQL at /query with the
// service account's bearer: the title by its id, the new file, and what to do
// with the old one, the re-encode and a busy title, as variables. Its answer
// is read whole; a refusal is a ReplaceError with the catalog's code and the
// title in the way.
func TestReplaceSourceAsksTheCatalog(t *testing.T) {
	var got struct {
		Query     string         `json:"query"`
		Variables map[string]any `json:"variables"`
	}
	var auth string
	answer := `{"data":{"replaceSource":{"itemId":"i1","oldPath":"/m/.work/incoming/Old.mkv","path":"/m/.work/incoming/New.mkv",` +
		`"replaced":true,"oldFileDeleted":true,"oldFileTrash":"/m/.work/trash/20261104/s1/original.mkv","oldSidecars":1,` +
		`"reencode":{"titles":1,"reencoded":1,"busy":0,"notSent":0,` +
		`"message":"encoding it again"},"message":"the title's file is /m/.work/incoming/New.mkv now"}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/query" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		auth = r.Header.Get("Authorization")
		_ = json.NewDecoder(r.Body).Decode(&got)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := New(srv.URL, "", staticToken("svc-token"))

	res, err := c.ReplaceSource(context.Background(), ReplaceRequest{ItemID: "i1", Path: "/m/.work/replace/acquire/tg_1/New.mkv",
		DeleteOldFile: true, Reencode: true, IfIdle: true})
	if err != nil {
		t.Fatal(err)
	}
	if auth != "Bearer svc-token" {
		t.Errorf("Authorization %q", auth)
	}
	if !strings.Contains(got.Query, "replaceSource(itemId: $item, path: $path, deleteOldFile: $delete, reencode: $reencode, ifIdle: $idle)") {
		t.Errorf("query: %s", got.Query)
	}
	want := map[string]any{"item": "i1", "path": "/m/.work/replace/acquire/tg_1/New.mkv", "delete": true, "reencode": true, "idle": true}
	for k, v := range want {
		if got.Variables[k] != v {
			t.Errorf("variable %s = %v, want %v", k, got.Variables[k], v)
		}
	}
	if !res.Replaced || !res.OldFileDeleted || res.Path != "/m/.work/incoming/New.mkv" || res.OldSidecars != 1 ||
		res.OldFileTrash != "/m/.work/trash/20261104/s1/original.mkv" ||
		res.Reencode == nil || res.Reencode.Reencoded != 1 || res.Message == "" {
		t.Errorf("result: %+v", res)
	}

	for _, tc := range []struct {
		name, body       string
		status           int
		code             string
		refused, waits   bool
		itemID, contains string
	}{
		{"no such title", `{"errors":[{"message":"unknown item: i9","path":["replaceSource"],"extensions":{"code":"NOT_FOUND"}}],"data":null}`,
			200, ReplaceNotFound, true, false, "", "unknown item: i9"},
		{"another title's file", `{"errors":[{"message":"/m/x.mkv is a file of item i2 already","extensions":{"code":"SOURCE_CONFLICT","itemId":"i2"}}]}`,
			200, ReplaceConflict, true, false, "i2", "is a file of item i2 already"},
		{"no title's file", `{"errors":[{"message":"x is no title's file to a scan: it is an extra","extensions":{"code":"SOURCE_REFUSED"}}]}`,
			200, ReplaceRefused, true, false, "", "an extra"},
		{"busy", `{"errors":[{"message":"transcode is running","extensions":{"code":"SOURCE_BUSY"}}]}`,
			200, ReplaceBusy, false, true, "", "transcode is running"},
		{"forbidden", `{"errors":[{"message":"forbidden: replaceSource requires the zaentrum-admin role or the platform's service account","extensions":{"code":"FORBIDDEN","role":"zaentrum-admin"}}]}`,
			200, ReplaceForbidden, false, true, "", "forbidden"},
		{"a catalog without ifIdle", `{"errors":[{"message":"Unknown argument \"ifIdle\" on field \"replaceSource\" of type \"Mutation\".","locations":[{"line":2,"column":80}]}]}`,
			200, "", false, true, "", "Unknown argument"},
		{"a sign-in refused", `{"error":"invalid token"}`, 401, "", false, true, "", "invalid token"},
		{"an error of the catalog's own", `{"errors":[{"message":"give item i1 the file /m/x.mkv: connection reset"}]}`,
			200, "", false, false, "", "connection reset"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			_, err := New(srv.URL, "", nil).ReplaceSource(context.Background(), ReplaceRequest{ItemID: "i1", Path: "/m/x.mkv"})
			var re *ReplaceError
			if !errors.As(err, &re) {
				t.Fatalf("%v, want a ReplaceError", err)
			}
			if re.Code != tc.code || re.Refused() != tc.refused || re.Waits() != tc.waits || re.ItemID != tc.itemID ||
				!strings.Contains(re.Error(), tc.contains) {
				t.Errorf("%+v: refused %v waits %v, want code %q refused %v waits %v item %q",
					re, re.Refused(), re.Waits(), tc.code, tc.refused, tc.waits, tc.itemID)
			}
		})
	}

	// An answer that says nothing of the replace is no ReplaceError: whether
	// it happened is not known.
	for name, h := range map[string]http.HandlerFunc{
		"a gateway's 502": func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "bad gateway", http.StatusBadGateway) },
		"not json":        func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html>")) },
		"nothing": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(`{"data":{"replaceSource":null}}`))
		},
	} {
		srv := httptest.NewServer(h)
		_, err := New(srv.URL, "", nil).ReplaceSource(context.Background(), ReplaceRequest{ItemID: "i1", Path: "/m/x.mkv"})
		var re *ReplaceError
		if err == nil || errors.As(err, &re) {
			t.Errorf("%s: %v, want an error that is no ReplaceError", name, err)
		}
		srv.Close()
	}
}
