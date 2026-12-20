package httpapi

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/secretbox"
	"github.com/laedeli/acquire/internal/store"
)

// A target's search answers the manual search's members: the candidates, the
// sources without an answer and why, as lists, also when they are empty.
func TestATargetSearchAnswersItsSourcesWithoutAnAnswer(t *testing.T) {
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
	if _, err := pool.Exec(ctx, `DROP SCHEMA IF EXISTS acquire_httpapi_target_search_test CASCADE; CREATE SCHEMA acquire_httpapi_target_search_test;`); err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	st, err := store.New(ctx, dsn+sep+"search_path=acquire_httpapi_target_search_test")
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
	svc.AllowSiteAddresses(func(string) bool { return true })
	if err := svc.SeedSettings(ctx); err != nil {
		t.Fatal(err)
	}

	// A source that reads its caps and then fails, until it is told to answer
	// with an empty feed.
	var answers atomic.Bool
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Query().Get("t") == "caps":
			_, _ = w.Write([]byte(`<caps><server title="Example"/><limits max="100" default="50"/>
			  <searching><search available="yes" supportedParams="q"/></searching>
			  <categories><category id="5000" name="TV"><subcat id="5040" name="TV/HD"/></category></categories></caps>`))
		case answers.Load():
			_, _ = w.Write([]byte(`<rss><channel></channel></rss>`))
		default:
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer site.Close()
	if _, err := svc.CreateSource(ctx, app.SourceInput{Name: "example", Protocol: "usenet", BaseURL: site.URL}, "admin"); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990322, Kind: "movie", Title: "Example Movie", Year: 2020, Monitored: true}); err != nil {
		t.Fatal(err)
	}
	id := store.TitleID("movie", 990322)
	tid := store.TargetID(id, nil, nil)
	if err := st.UpsertTarget(ctx, store.Target{ID: tid, TitleID: id, Kind: "movie", Monitored: true, State: store.TargetWanted}); err != nil {
		t.Fatal(err)
	}
	srv := NewServer(cfg, svc, st, nil)
	read := func() (int, map[string]json.RawMessage) {
		t.Helper()
		w := getByPath(t, srv, "/api/targets/"+strings.ReplaceAll(tid, ":", "%3A")+"/search")
		var body map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		return w.Code, body
	}

	code, body := read()
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if string(body["candidates"]) != "[]" || string(body["incomplete"]) != `["example"]` ||
		string(body["incompleteBy"]) != `[{"name":"example","code":"unreachable"}]` {
		t.Errorf("a source that failed: %s", body)
	}

	// Nothing failed: the members are still there, as empty lists.
	answers.Store(true)
	if _, err := pool.Exec(ctx, `UPDATE acquire_httpapi_target_search_test.indexers SET backoff_until = NULL`); err != nil {
		t.Fatal(err)
	}
	code, body = read()
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	if string(body["candidates"]) != "[]" || string(body["incomplete"]) != "[]" || string(body["incompleteBy"]) != "[]" {
		t.Errorf("nothing failed: %s", body)
	}
}
