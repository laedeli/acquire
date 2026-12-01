package httpapi

import (
	"context"
	"encoding/json"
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
	"github.com/laedeli/acquire/internal/store"
)

// testServer is the API over a store in a schema of its own, with auth off
// (every caller an admin), as a developer runs it.
func testServer(t *testing.T) (*Server, *store.Store) {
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
	if _, err := pool.Exec(ctx, `DROP SCHEMA IF EXISTS acquire_httpapi_test CASCADE; CREATE SCHEMA acquire_httpapi_test;`); err != nil {
		t.Fatal(err)
	}
	sep := "?"
	if strings.Contains(dsn, "?") {
		sep = "&"
	}
	st, err := store.New(ctx, dsn+sep+"search_path=acquire_httpapi_test")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	cfg := config.Config{AdminRole: "zaentrum-admin", UserRole: "zaentrum-user"}
	svc := app.New(cfg, st, nil, nil, nil, nil, nil)
	if err := svc.SeedSettings(ctx); err != nil {
		t.Fatal(err)
	}
	return NewServer(cfg, svc, st, nil), st
}

func call(t *testing.T, h http.Handler, method, target, body string, header ...string) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	r := httptest.NewRequest(method, target, strings.NewReader(body))
	for i := 0; i+1 < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w, out
}

// A series request follows its series and reads as following, with its
// progress; asking again answers the same request; the missing view and the
// settings say what grabs on its own.
func TestRequestsFollowAndSayWhatGrabsOnItsOwn(t *testing.T) {
	s, _ := testServer(t)
	h := s.Handler()
	w, created := call(t, h, http.MethodPost, "/api/wanted",
		`{"tmdbId":990001,"mediaType":"series","title":"Example Saga","year":2026,"status":"fulfilled"}`)
	if w.Code != http.StatusCreated || created["titleId"] != "series:990001" || created["status"] != "following" {
		t.Fatalf("POST /api/wanted -> %d %s", w.Code, w.Body.String())
	}
	if p, _ := created["progress"].(map[string]any); p == nil || p["kind"] != "series" || created["autoGrab"] != false {
		t.Errorf("the created request's progress: %s", w.Body.String())
	}
	if w, again := call(t, h, http.MethodPost, "/api/wanted", `{"tmdbId":990001,"mediaType":"tv","title":"Example Saga"}`); w.Code != http.StatusOK || again["id"] != created["id"] {
		t.Errorf("asked again: %d %s, want 200 and the request there is", w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/wanted", nil))
	var list []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || len(list) != 1 || list[0]["detail"] != "reading its episodes from TMDB" {
		t.Errorf("GET /api/wanted -> %s", w.Body.String())
	}
	if w, st := call(t, h, http.MethodGet, "/api/status?tmdbId=990001", ""); w.Code != 200 || st["status"] != "pending" || st["state"] != "following" ||
		st["detail"] == "" {
		t.Errorf("GET /api/status -> %s, want the old word and the new", w.Body.String())
	}

	_, missing := call(t, h, http.MethodGet, "/api/missing", "")
	if missing["autoGrab"] != false || missing["autoGrabNew"] != false || missing["newWithinDays"] != float64(14) || missing["airDelayHours"] != float64(30) ||
		missing["airTimes"] != "tvmaze" || missing["airDelayAfterAirstampMinutes"] != float64(60) {
		t.Errorf("GET /api/missing -> %v", missing)
	}
	_, doc := call(t, h, http.MethodGet, "/api/settings/search", "")
	if doc["autoGrabNew"] != false || doc["newWithinDays"] != float64(14) || doc["airDelayHours"] != float64(30) {
		t.Fatalf("GET /api/settings/search -> %v", doc)
	}
	rev := doc["revision"].(float64)
	body := `{"preferProtocol":"usenet","storageFloorGb":500,"maxConcurrentGrabs":3,"autoGrab":false,"autoGrabNew":true,"newWithinDays":7}`
	if w, saved := call(t, h, http.MethodPut, "/api/settings/search", body, "If-Match", strconv.Itoa(int(rev))); w.Code != 200 ||
		saved["autoGrabNew"] != true || saved["newWithinDays"] != float64(7) {
		t.Fatalf("PUT /api/settings/search -> %d %s", w.Code, w.Body.String())
	}
	_, missing = call(t, h, http.MethodGet, "/api/missing", "")
	if missing["autoGrabNew"] != true || missing["newWithinDays"] != float64(7) {
		t.Errorf("GET /api/missing after the save -> %v", missing)
	}
	if w, _ := call(t, h, http.MethodPut, "/api/settings/search",
		`{"preferProtocol":"usenet","storageFloorGb":500,"maxConcurrentGrabs":3,"newWithinDays":400}`); w.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(w.Body.String(), "newWithinDays") {
		t.Errorf("400 days -> %d %s", w.Code, w.Body.String())
	}
	if w, _ := call(t, h, http.MethodPut, "/api/settings/search",
		`{"preferProtocol":"usenet","storageFloorGb":500,"maxConcurrentGrabs":3,"airDelayHours":200}`); w.Code != http.StatusUnprocessableEntity ||
		!strings.Contains(w.Body.String(), "airDelayHours") {
		t.Errorf("a delay of 200 hours -> %d %s", w.Code, w.Body.String())
	}
	if w, saved := call(t, h, http.MethodPut, "/api/settings/search", `{"airDelayHours":0}`); w.Code != 200 || saved["airDelayHours"] != float64(0) {
		t.Errorf("no delay -> %d %s", w.Code, w.Body.String())
	}
	// A console from before names neither newWithinDays nor airDelayHours:
	// they keep their values.
	if w, saved := call(t, h, http.MethodPut, "/api/settings/search",
		`{"preferProtocol":"usenet","storageFloorGb":500,"maxConcurrentGrabs":3,"autoGrabNew":true}`); w.Code != 200 ||
		saved["newWithinDays"] != float64(7) || saved["airDelayHours"] != float64(0) {
		t.Errorf("without newWithinDays and airDelayHours -> %d %s", w.Code, w.Body.String())
	}

	// Removing the request ends the follow.
	if w, _ := call(t, h, http.MethodDelete, "/api/wanted/"+created["id"].(string), ""); w.Code != http.StatusNoContent {
		t.Errorf("DELETE -> %d %s", w.Code, w.Body.String())
	}
	if w, _ := call(t, h, http.MethodDelete, "/api/wanted/"+created["id"].(string), ""); w.Code != http.StatusNotFound {
		t.Errorf("DELETE again -> %d", w.Code)
	}
	if ti, err := s.st.TitleByID(context.Background(), "series:990001"); err != nil || ti.Monitored || ti.Followed() {
		t.Errorf("the title after its request: %+v %v", ti, err)
	}
}

// A request from someone who is not an admin awaits an admin's approval, and
// says so; an admin approves or declines it. Whether such a request is
// approved at once is requests.autoApprove, an admin's setting.
func TestRequestsAwaitAnAdminsApproval(t *testing.T) {
	s, _ := testServer(t)
	h := s.Handler()
	asUser := func(method, target, body string) (*httptest.ResponseRecorder, map[string]any) {
		ctx := context.WithValue(context.WithValue(context.Background(), roleKey, []string{"zaentrum-user"}), subKey, "user-1")
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(method, target, strings.NewReader(body)).WithContext(ctx)
		switch target {
		case "/api/wanted":
			s.createWanted(rec, r)
		case "/api/settings/requests":
			s.putRequestSettings(rec, r)
		}
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec, out
	}
	w, created := asUser(http.MethodPost, "/api/wanted", `{"tmdbId":990001,"mediaType":"series","title":"Example Saga"}`)
	if w.Code != http.StatusCreated || created["approval"] != "awaiting" || created["status"] != "awaiting" || created["requestedBy"] != "user-1" {
		t.Fatalf("a user's request -> %d %s", w.Code, w.Body.String())
	}
	id := created["id"].(string)
	if w, out := call(t, h, http.MethodPost, "/api/wanted/"+id+"/approve", ""); w.Code != 200 || out["approval"] != "approved" || out["status"] != "following" {
		t.Errorf("approve -> %d %s", w.Code, w.Body.String())
	}
	// A decision is made on the request as the admin saw it: one awaiting,
	// unless the body says otherwise; a request decided otherwise meanwhile
	// answers 409, saying what it is now.
	if w, _ := call(t, h, http.MethodPost, "/api/wanted/"+id+"/decline", ""); w.Code != http.StatusConflict ||
		!strings.Contains(w.Body.String(), "the request is approved now, by local") {
		t.Errorf("decline an approved request as one awaiting -> %d %s", w.Code, w.Body.String())
	}
	if w, out := call(t, h, http.MethodPost, "/api/wanted/"+id+"/decline", `{"from":"approved"}`); w.Code != 200 || out["approval"] != "declined" ||
		out["status"] != "declined" {
		t.Errorf("decline -> %d %s", w.Code, w.Body.String())
	}
	if w, _ := call(t, h, http.MethodPost, "/api/wanted/"+id+"/approve", `{"from":"everything"}`); w.Code != http.StatusBadRequest {
		t.Errorf("approve from a word it does not know -> %d", w.Code)
	}
	if w, out := call(t, h, http.MethodPost, "/api/wanted/"+id+"/approve", `{"from":"declined"}`); w.Code != 200 || out["approval"] != "approved" {
		t.Errorf("approve a declined request -> %d %s", w.Code, w.Body.String())
	}
	if w, _ := call(t, h, http.MethodPost, "/api/wanted/w_none/approve", ""); w.Code != http.StatusNotFound {
		t.Errorf("approve no request -> %d", w.Code)
	}
	_, plain := asUser(http.MethodPost, "/api/wanted", `{"mediaType":"movie","title":"Some Film"}`)
	if w, _ := call(t, h, http.MethodPost, "/api/wanted/"+plain["id"].(string)+"/approve", ""); w.Code != http.StatusConflict {
		t.Errorf("approve a request that follows nothing -> %d %s", w.Code, w.Body.String())
	}
	// A release picked for a movie request awaiting approval approves it,
	// whether or not its grab then goes; one picked for a series request
	// approves nothing.
	_, movie := asUser(http.MethodPost, "/api/wanted", `{"tmdbId":990003,"mediaType":"movie","title":"Example Picked Film"}`)
	_, series := asUser(http.MethodPost, "/api/wanted", `{"tmdbId":990004,"mediaType":"series","title":"Example Picked Show"}`)
	for _, req := range []map[string]any{movie, series} {
		call(t, h, http.MethodPost, "/api/wanted/"+req["id"].(string)+"/pick", `{"title":"x","source":"magnet:?xt=urn:btih:0"}`)
	}
	rec, _ := call(t, h, http.MethodGet, "/api/wanted", "")
	var list []map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &list)
	approval := map[any]any{}
	for _, x := range list {
		approval[x["id"]] = x["approval"]
	}
	if approval[movie["id"]] != "approved" || approval[series["id"]] != "awaiting" {
		t.Errorf("after a pick: the movie request %v, the series request %v", approval[movie["id"]], approval[series["id"]])
	}

	if w, doc := call(t, h, http.MethodGet, "/api/settings/requests", ""); w.Code != 200 || doc["autoApprove"] != false {
		t.Errorf("GET /api/settings/requests -> %d %s", w.Code, w.Body.String())
	}
	if w, _ := asUser(http.MethodPut, "/api/settings/requests", `{"autoApprove":true}`); w.Code != http.StatusForbidden {
		t.Errorf("a user's PUT /api/settings/requests -> %d", w.Code)
	}
	if w, doc := call(t, h, http.MethodPut, "/api/settings/requests", `{"autoApprove":true}`); w.Code != 200 || doc["autoApprove"] != true {
		t.Errorf("PUT /api/settings/requests -> %d %s", w.Code, w.Body.String())
	}
	if _, auto := asUser(http.MethodPost, "/api/wanted", `{"tmdbId":990002,"mediaType":"movie","title":"Example Film"}`); auto["approval"] != "approved" {
		t.Errorf("a user's request with autoApprove -> %v", auto)
	}
}

// Switching grabbing on its own on while series that run have no air times
// from TVmaze yet answers 409, saying how many, with confirm "airTimes"; sent
// again with ?confirm=airTimes, it is saved. The settings say how far the air
// times are.
func TestSwitchingGrabbingOnWaitsForAirTimes(t *testing.T) {
	s, st := testServer(t)
	h := s.Handler()
	if err := st.UpsertTitle(context.Background(), store.Title{TMDBID: 990011, Kind: "series", Title: "Example Show", Monitored: true,
		Status: "continuing", TVDBID: 9900011}); err != nil {
		t.Fatal(err)
	}
	_, doc := call(t, h, http.MethodGet, "/api/settings/search", "")
	if at, _ := doc["airTimesStatus"].(map[string]any); at == nil || at["on"] != true || at["running"] != float64(1) || at["pending"] != float64(1) {
		t.Fatalf("GET /api/settings/search -> %v", doc)
	}
	w, out := call(t, h, http.MethodPut, "/api/settings/search", `{"autoGrabNew":true}`)
	if at, _ := out["airTimesStatus"].(map[string]any); w.Code != http.StatusConflict || out["confirm"] != "airTimes" || at == nil || at["pending"] != float64(1) ||
		!strings.HasPrefix(out["message"].(string), "1 of the 1 series that run has no air times from TVmaze yet") {
		t.Fatalf("switched on -> %d %s", w.Code, w.Body.String())
	}
	if _, doc := call(t, h, http.MethodGet, "/api/settings/search", ""); doc["autoGrabNew"] != false {
		t.Errorf("refused, yet saved: %v", doc)
	}
	if w, saved := call(t, h, http.MethodPut, "/api/settings/search?confirm=airTimes", `{"autoGrabNew":true}`); w.Code != 200 || saved["autoGrabNew"] != true ||
		saved["airTimesStatus"] == nil {
		t.Errorf("confirmed -> %d %s", w.Code, w.Body.String())
	}
}
