package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/secretbox"
	"github.com/laedeli/acquire/internal/store"
)

// definitionServer is testServer with a configuration key, so secret
// settings can be stored.
func definitionServer(t *testing.T) http.Handler {
	t.Helper()
	dsn := os.Getenv("TEST_DSN")
	if dsn == "" {
		t.Skip("TEST_DSN not set; skipping database tests")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err := pool.Exec(ctx, `DROP SCHEMA IF EXISTS acquire_httpapi_defs_test CASCADE; CREATE SCHEMA acquire_httpapi_defs_test;`); err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	st, err := store.New(ctx, dsn+sep+"search_path=acquire_httpapi_defs_test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	raw := make([]byte, 32)
	_, _ = rand.Read(raw)
	box, err := secretbox.New(base64.StdEncoding.EncodeToString(raw), "")
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{AdminRole: "zaentrum-admin", UserRole: "zaentrum-user"}
	svc := app.New(cfg, st, nil, nil, nil, nil, box)
	// The synthetic site runs on the loopback.
	svc.AllowSiteAddresses(func(string) bool { return true })
	if err := svc.SeedSettings(ctx); err != nil {
		t.Fatal(err)
	}
	return NewServer(cfg, svc, st, nil).Handler()
}

const apiKeyValue = "key-0f0f0f0f0f0f"

// A synthetic JSON API that wants its key in a header.
func definitionYAML(link string) string {
	return `---
id: synthetic-api
name: Synthetic API
description: a made-up API for tests
language: en-US
type: private
encoding: UTF-8
links:
  - ` + link + `/
caps:
  categories:
    "1": Movies
    "2": TV
  modes:
    search: [q]
    movie-search: [q, imdbid]
settings:
  - {name: apikey, type: text, label: API key}
  - name: sort
    type: select
    default: new
    options:
      new: newest
      big: largest
search:
  paths:
    - path: api
      response:
        type: json
  headers:
    X-Api-Key: ["{{ .Config.apikey }}"]
  inputs:
    q: "{{ .Keywords }}"
  rows:
    selector: items
  fields:
    title:
      selector: name
    download:
      selector: link
    size:
      selector: bytes
    seeders:
      selector: peers
    category:
      selector: cat
`
}

func TestDefinitionSourcesThroughTheAPI(t *testing.T) {
	h := definitionServer(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != apiKeyValue {
			http.Error(w, "no", http.StatusUnauthorized)
			return
		}
		fmt.Fprintf(w, `{"items":[{"name":"Example Item 2024 1080p","link":"%s/get/1?k=%s","bytes":1073741824,"peers":3,"cat":1}]}`, "http://"+r.Host, apiKeyValue)
	}))
	defer site.Close()
	noKey := func(what string, body string) {
		t.Helper()
		if strings.Contains(body, apiKeyValue) {
			t.Fatalf("%s shows the key: %s", what, body)
		}
	}

	// The YAML itself as the body: named and linked as it says, off until
	// it is given its key.
	w, out := call(t, h, http.MethodPost, "/api/indexers/definitions", definitionYAML(site.URL), "Content-Type", "application/yaml")
	if w.Code != http.StatusCreated || out["kind"] != "definition" || out["name"] != "Synthetic API" || out["protocol"] != "torrent" {
		t.Fatalf("raw YAML: %d %s", w.Code, w.Body.String())
	}
	firstID := int64(out["id"].(float64))

	// What cannot be read is a 400 with every reason.
	w, out = call(t, h, http.MethodPost, "/api/indexers/definitions", "id: broken\n", "Content-Type", "text/yaml")
	if w.Code != http.StatusBadRequest || out["error"] != "the site definition is not valid" {
		t.Fatalf("invalid: %d %s", w.Code, w.Body.String())
	}
	if problems, _ := out["problems"].([]any); len(problems) < 3 {
		t.Fatalf("problems: %v", out["problems"])
	}
	w, _ = call(t, h, http.MethodPost, "/api/indexers/definitions", "", "Content-Type", "text/yaml")
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty: %d", w.Code)
	}

	// As JSON, with its name and settings; the key is write-only.
	body := fmt.Sprintf(`{"definition":%s,"name":"api two","settings":{"apikey":%q,"sort":"big"},"priority":3}`, strconv.Quote(definitionYAML(site.URL)), apiKeyValue)
	w, out = call(t, h, http.MethodPost, "/api/indexers/definitions", body, "Content-Type", "application/json")
	if w.Code != http.StatusCreated || out["name"] != "api two" || out["enabled"] != true {
		t.Fatalf("JSON: %d %s", w.Code, w.Body.String())
	}
	noKey("the created source", w.Body.String())
	id := int64(out["id"].(float64))
	rev := int64(out["revision"].(float64))
	def := out["definition"].(map[string]any)
	if def["id"] != "synthetic-api" || def["link"] != site.URL+"/" || def["login"] != "none" {
		t.Fatalf("definition: %v", def)
	}
	settings := map[string]map[string]any{}
	for _, s := range def["settings"].([]any) {
		m := s.(map[string]any)
		settings[m["name"].(string)] = m
	}
	if settings["apikey"]["secret"] != true || settings["apikey"]["set"] != true || settings["apikey"]["value"] != nil ||
		settings["sort"]["value"] != "big" || len(settings["sort"]["options"].([]any)) != 2 {
		t.Fatalf("settings form: %v", settings)
	}

	// Read back, alone and in the list.
	w, out = call(t, h, http.MethodGet, "/api/indexers/"+strconv.FormatInt(id, 10), "")
	if w.Code != http.StatusOK || out["name"] != "api two" {
		t.Fatalf("get: %d %s", w.Code, w.Body.String())
	}
	noKey("the read", w.Body.String())
	w, _ = call(t, h, http.MethodGet, "/api/indexers", "")
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"kind":"definition"`) {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}
	noKey("the list", w.Body.String())
	w, _ = call(t, h, http.MethodGet, "/api/indexers/999999", "")
	if w.Code != http.StatusNotFound {
		t.Fatalf("missing: %d", w.Code)
	}

	// Its test asks the site with the stored key and says what it found.
	w, out = call(t, h, http.MethodPost, "/api/indexers/"+strconv.FormatInt(id, 10)+"/test", "")
	if w.Code != http.StatusOK || out["ok"] != true || out["login"] != "not needed" || out["items"] != float64(1) ||
		out["message"] != "a search without keywords found 1 release" {
		t.Fatalf("test: %d %s", w.Code, w.Body.String())
	}
	noKey("the test", w.Body.String())

	// Settings: a value outside the options is a field error; a good one is
	// written, the key kept.
	w, out = call(t, h, http.MethodPut, "/api/indexers/"+strconv.FormatInt(id, 10), `{"settings":{"sort":"huge"}}`, "If-Match", strconv.FormatInt(rev, 10))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "settings.sort") {
		t.Fatalf("bad option: %d %s", w.Code, w.Body.String())
	}
	w, out = call(t, h, http.MethodPut, "/api/indexers/"+strconv.FormatInt(id, 10), `{"settings":{"sort":"new"}}`, "If-Match", strconv.FormatInt(rev, 10))
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"name":"apikey"`) {
		t.Fatalf("update: %d %s", w.Code, w.Body.String())
	}
	if s := out["definition"].(map[string]any)["settings"].([]any)[0].(map[string]any); s["set"] != true {
		t.Fatalf("the key was lost: %v", s)
	}
	// An unsaved definition is tested with the settings sent.
	w, out = call(t, h, http.MethodPost, "/api/indexers/test", fmt.Sprintf(`{"definition":%s,"settings":{"apikey":"wrong-key"}}`, strconv.Quote(definitionYAML(site.URL))))
	if w.Code != http.StatusOK || out["ok"] != false || !strings.Contains(fmt.Sprint(out["error"]), "HTTP 401") {
		t.Fatalf("unsaved test: %d %s", w.Code, w.Body.String())
	}
	// The older create takes a definition too.
	w, out = call(t, h, http.MethodPost, "/api/indexers", fmt.Sprintf(`{"name":"api three","definition":%s}`, strconv.Quote(definitionYAML(site.URL))))
	if w.Code != http.StatusCreated || out["kind"] != "definition" {
		t.Fatalf("POST /api/indexers: %d %s", w.Code, w.Body.String())
	}
	// And a newznab source is what it was.
	w, out = call(t, h, http.MethodPost, "/api/indexers", `{"name":"newznab","protocol":"usenet","baseUrl":"http://127.0.0.1:1"}`)
	if w.Code != http.StatusCreated || out["kind"] != "newznab" || out["definition"] != nil {
		t.Fatalf("newznab: %d %s", w.Code, w.Body.String())
	}
	w, _ = call(t, h, http.MethodDelete, "/api/indexers/"+strconv.FormatInt(firstID, 10), "")
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d", w.Code)
	}
}
