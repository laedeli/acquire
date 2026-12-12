package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/laedeli/acquire/internal/store"
)

// Who asked for a request: the name a token gives, a request an admin hands
// over on someone's behalf, an admin's correction, and who may see the name.

// The name a request keeps is the token's name, else its preferred username,
// else its email — each trimmed, its whitespace run together, its other
// control characters and the invisible format characters left out, and cut
// to 128 characters; none without any. A name of nothing visible is none, and
// a mark that turns text right to left is left out.
func TestTheNameATokenGives(t *testing.T) {
	long := strings.Repeat("é", 130)
	for _, c := range []struct {
		name, username, email, want string
	}{
		{"Ada Example", "ada", "ada@example.org", "Ada Example"},
		{"", "ada", "ada@example.org", "ada"},
		{"  \t", " ", "ada@example.org", "ada@example.org"},
		{"", "", "", ""},
		{"  Ada \n\t Example\u0000\u0007 ", "ada", "", "Ada Example"},
		{"\u0001\u001b[31m", "ben", "", "[31m"},
		{"\u0000\u0007", "", "ben@example.org", "ben@example.org"},
		{long, "", "", strings.Repeat("é", 128)},
		{strings.Repeat("a", 127) + " b", "", "", strings.Repeat("a", 127)},
		{"\u202e\u200b\ufeff\u2066", "\u200d", "", ""},
		{"\u200b\u200f", "cleo", "", "cleo"},
		{"\u202eevil\u202c", "", "", "evil"},
		{"\u2066Ada\u2069 \u200dExample\u00ad", "", "", "Ada Example"},
	} {
		if got := nameOf(c.name, c.username, c.email); got != c.want {
			t.Errorf("nameOf(%q, %q, %q) = %q, want %q", c.name, c.username, c.email, got, c.want)
		}
	}
	if got := nameFrom(context.WithValue(context.Background(), nameKey, "Ada Example")); got != "Ada Example" {
		t.Errorf("nameFrom = %q", got)
	}
	// Without a token — auth off for development — nobody is named.
	if got := nameFrom(context.WithValue(context.Background(), devBypassCtxKey{}, true)); got != "" {
		t.Errorf("nameFrom without a token = %q", got)
	}
}

// asPerson calls a handler as a signed-in person: their subject, the name
// their token gives, their roles, and the route's parameters (name, value …).
func asPerson(h http.HandlerFunc, method, target, body, sub, name string, roles []string, params ...string) *httptest.ResponseRecorder {
	rctx := chi.NewRouteContext()
	for i := 0; i+1 < len(params); i += 2 {
		rctx.URLParams.Add(params[i], params[i+1])
	}
	ctx := context.WithValue(context.Background(), roleKey, roles)
	ctx = context.WithValue(ctx, subKey, sub)
	ctx = context.WithValue(ctx, nameKey, name)
	ctx = context.WithValue(ctx, chi.RouteCtxKey, rctx)
	w := httptest.NewRecorder()
	h(w, httptest.NewRequest(method, target, strings.NewReader(body)).WithContext(ctx))
	return w
}

func object(t *testing.T, w *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &out); err != nil {
		t.Fatalf("-> %d %q: %v", w.Code, w.Body.String(), err)
	}
	return out
}

// names is who asked for each request of GET /api/wanted as a person sees
// them, by title: "name|via".
func names(t *testing.T, w *httptest.ResponseRecorder) map[string]string {
	t.Helper()
	var list []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("GET /api/wanted -> %d %q", w.Code, w.Body.String())
	}
	out := map[string]string{}
	for _, x := range list {
		name, _ := x["requestedByName"].(string)
		via, _ := x["requestedVia"].(string)
		out[x["title"].(string)] = name + "|" + via
	}
	return out
}

// A request keeps who asked for it: the name the token gives, or — an
// admin's alone — the person's it was handed over for, with where it came
// from. Asking again keeps the first. Only an admin sees a name — not even
// the person whose request it is, on which an admin may have named another
// —: on the list, on what a request answers and on a title's page.
func TestWhoAskedForARequestAndWhoSeesIt(t *testing.T) {
	_, st := testServer(t)
	s := detailsServer(newFakeTMDB(t), fakeV4, "", st)
	admin, user := []string{detailsCfg.AdminRole}, []string{detailsCfg.UserRole}
	ctx := context.Background()

	// An admin hands a request over for someone who asked elsewhere.
	w := asPerson(s.createWanted, http.MethodPost, "/api/wanted",
		`{"tmdbId":990300,"mediaType":"series","title":"Example Harbour Show","requestedFor":{"name":"  Cleo\tExample ","via":"another request app\n"}}`,
		"sub-admin", "Ada Admin", admin)
	handed := object(t, w)
	if w.Code != http.StatusCreated || handed["requestedByName"] != "Cleo Example" || handed["requestedVia"] != "another request app" ||
		handed["requestedBy"] != "sub-admin" {
		t.Fatalf("handed over -> %d %s", w.Code, w.Body.String())
	}
	// requestedFor names nobody, or nothing visible: refused, for an admin.
	for _, name := range []string{" \u0007", "\u202e\u200b\ufeff"} {
		if w := asPerson(s.createWanted, http.MethodPost, "/api/wanted",
			`{"tmdbId":990201,"mediaType":"movie","title":"Example Held Film","requestedFor":{"name":"`+name+`","via":"x"}}`,
			"sub-admin", "Ada Admin", admin); w.Code != http.StatusBadRequest {
			t.Errorf("requestedFor named %q -> %d %s", name, w.Code, w.Body.String())
		}
	}
	// A body larger than a request can be is refused as such.
	big := `{"title":"Example Held Film","overview":"` + strings.Repeat("x", 70<<10) + `"}`
	if w := asPerson(s.createWanted, http.MethodPost, "/api/wanted", big, "sub-admin", "Ada Admin", admin); w.Code != http.StatusRequestEntityTooLarge {
		t.Errorf("a body of 70 KiB -> %d %s", w.Code, w.Body.String())
	}

	// A user's request keeps the token's name — which the user's answer does
	// not say; requestedFor is not theirs to send, and is ignored — not
	// refused.
	w = asPerson(s.createWanted, http.MethodPost, "/api/wanted",
		`{"tmdbId":990200,"mediaType":"movie","title":"Example Lantern Film","requestedByName":"Someone Else","requestedVia":"forged","requestedFor":{"name":"Someone Else","via":"forged"}}`,
		"sub-uma", "Uma User", user)
	own := object(t, w)
	if w.Code != http.StatusCreated || own["requestedByName"] != nil || own["requestedVia"] != nil || own["requestedBy"] != "sub-uma" {
		t.Fatalf("a user's request -> %d %s", w.Code, w.Body.String())
	}
	if got, _ := st.GetWanted(ctx, own["id"].(string)); got.RequestedByName != "Uma User" || got.RequestedVia != "" {
		t.Errorf("a user's request, stored: %+v", got)
	}
	// No token, no name: auth off for development.
	if w, plain := call(t, s.Handler(), http.MethodPost, "/api/wanted", `{"mediaType":"movie","title":"Example Plain Film"}`); w.Code != http.StatusCreated ||
		plain["requestedByName"] != nil {
		t.Errorf("without a token -> %d %s", w.Code, w.Body.String())
	}

	// Another user asking again gets the request there is, without its name;
	// an admin asking again on someone else's behalf changes nothing of who
	// asked.
	w = asPerson(s.createWanted, http.MethodPost, "/api/wanted", `{"tmdbId":990200,"mediaType":"movie","title":"Example Lantern Film"}`,
		"sub-vic", "Vic User", user)
	if again := object(t, w); w.Code != http.StatusOK || again["id"] != own["id"] || again["requestedByName"] != nil || again["requestedVia"] != nil {
		t.Errorf("another user asking again -> %d %s", w.Code, w.Body.String())
	}
	w = asPerson(s.createWanted, http.MethodPost, "/api/wanted",
		`{"tmdbId":990200,"mediaType":"movie","title":"Example Lantern Film","requestedFor":{"name":"Dan Example","via":"an admin script"}}`,
		"sub-admin", "Ada Admin", admin)
	if again := object(t, w); w.Code != http.StatusOK || again["id"] != own["id"] || again["requestedByName"] != "Uma User" || again["approval"] != "approved" {
		t.Errorf("an admin asking again -> %d %s", w.Code, w.Body.String())
	}
	if got, _ := st.GetWanted(ctx, own["id"].(string)); got.RequestedByName != "Uma User" || got.RequestedVia != "" || got.RequestedBy != "sub-uma" {
		t.Errorf("the first request after it was asked for again: %+v", got)
	}

	// Who sees which name.
	list := func(sub, name string, roles []string) map[string]string {
		return names(t, asPerson(s.listWanted, http.MethodGet, "/api/wanted", "", sub, name, roles))
	}
	all := map[string]string{"Example Harbour Show": "Cleo Example|another request app", "Example Lantern Film": "Uma User|", "Example Plain Film": "|"}
	for who, got := range map[string]map[string]string{
		"an admin":       list("sub-admin", "Ada Admin", admin),
		"the user":       list("sub-uma", "Uma User", user),
		"another user":   list("sub-vic", "Vic User", user),
		"no role at all": list("sub-wes", "", nil),
	} {
		// Example Plain Film names no TMDB id: its words are its writer's,
		// who is nobody here, and anyone but an admin reads neutral ones.
		want := map[string]string{"Example Harbour Show": "|", "Example Lantern Film": "|", "A title someone asked for": "|"}
		if who == "an admin" {
			want = all
		}
		for title, w := range want {
			if got[title] != w {
				t.Errorf("%s sees %q on %s, want %q", who, got[title], title, w)
			}
		}
	}
	// On a title's page as on the list.
	page := func(h http.HandlerFunc, id, sub, name string, roles []string) map[string]any {
		r, _ := object(t, asPerson(h, http.MethodGet, "/", "", sub, name, roles, "tmdbId", id))["request"].(map[string]any)
		if r == nil {
			t.Fatalf("no request on the page of %s", id)
		}
		return r
	}
	if r := page(s.discoverSeries, "990300", "sub-other-admin", "Bo Admin", admin); r["requestedByName"] != "Cleo Example" || r["requestedVia"] != "another request app" {
		t.Errorf("an admin's title page: %v", r)
	}
	if r := page(s.discoverSeries, "990300", "sub-uma", "Uma User", user); r["requestedByName"] != nil || r["requestedVia"] != nil || r["mine"] != false {
		t.Errorf("a user's title page of another's request: %v", r)
	}
	if r := page(s.discoverMovie, "990200", "sub-uma", "Uma User", user); r["requestedByName"] != nil || r["mine"] != true {
		t.Errorf("a user's title page of their own request: %v", r)
	}
	if r := page(s.discoverMovie, "990200", "sub-vic", "Vic User", user); r["requestedByName"] != nil {
		t.Errorf("another user's title page: %v", r)
	}

	// An admin names another person on the user's own request: the user does
	// not see that name, on the list or on the title's page; an admin does.
	if w := asPerson(s.setRequester, http.MethodPut, "/", `{"name":"Pat Other","via":"an admin script"}`, "sub-admin", "Ada Admin", admin,
		"id", own["id"].(string)); w.Code != http.StatusOK {
		t.Fatalf("PUT requester -> %d %s", w.Code, w.Body.String())
	}
	if got := list("sub-uma", "Uma User", user)["Example Lantern Film"]; got != "|" {
		t.Errorf("the user sees %q on their own request", got)
	}
	if r := page(s.discoverMovie, "990200", "sub-uma", "Uma User", user); r["requestedByName"] != nil || r["requestedVia"] != nil {
		t.Errorf("the user's title page after another was named on it: %v", r)
	}
	if got := list("sub-admin", "Ada Admin", admin)["Example Lantern Film"]; got != "Pat Other|an admin script" {
		t.Errorf("an admin sees %q", got)
	}
}

// PUT /api/wanted/{id}/requester sets or corrects who asked: an admin's
// alone, 400 for a body that names nobody, 404 for no such request. The
// subject stays; the log says who changed it, never the name.
func TestSettingWhoAskedForARequest(t *testing.T) {
	s, st := testServer(t)
	ctx := context.Background()
	if err := st.CreateWanted(ctx, store.Wanted{ID: "w_handed", TMDBID: 990321, MediaType: "movie", Title: "Example Film", RequestedBy: "sub-script",
		RequestedByName: "Script Admin"}); err != nil {
		t.Fatal(err)
	}
	put := func(id, body, sub string, roles ...string) *httptest.ResponseRecorder {
		return asPerson(s.setRequester, http.MethodPut, "/api/wanted/"+id+"/requester", body, sub, "", roles, "id", id)
	}
	if w := put("w_handed", `{"name":"Eve Example"}`, "sub-uma", "zaentrum-user"); w.Code != http.StatusForbidden {
		t.Errorf("a user -> %d", w.Code)
	}
	for _, body := range []string{`{"name":""}`, `{"name":"  \u0000 "}`, `{"name":"\u202e\u200b\ufeff"}`, `{"via":"another request app"}`, ``, `{"name":7}`} {
		if w := put("w_handed", body, "sub-admin", "zaentrum-admin"); w.Code != http.StatusBadRequest {
			t.Errorf("%s -> %d %s, want 400", body, w.Code, w.Body.String())
		}
	}
	if w := put("w_none", `{"name":"Eve Example"}`, "sub-admin", "zaentrum-admin"); w.Code != http.StatusNotFound {
		t.Errorf("no such request -> %d", w.Code)
	}

	var buf bytes.Buffer
	prev := log.Writer()
	log.SetOutput(&buf)
	t.Cleanup(func() { log.SetOutput(prev) })
	long := strings.Repeat("v", 70)
	w := put("w_handed", `{"name":"Eve\u0007 Example","via":"`+long+`"}`, "sub-admin", "zaentrum-admin")
	got := object(t, w)
	log.SetOutput(prev)
	if w.Code != http.StatusOK || got["requestedByName"] != "Eve Example" || got["requestedVia"] != strings.Repeat("v", 64) || got["requestedBy"] != "sub-script" {
		t.Errorf("set -> %d %s", w.Code, w.Body.String())
	}
	if line := buf.String(); !strings.Contains(line, "sub-admin") || !strings.Contains(line, "w_handed") || strings.Contains(line, "Eve") {
		t.Errorf("the log: %q, want who changed which request and not the name", line)
	}
	// Set again without a via: none.
	if w := put("w_handed", `{"name":"Eve Example"}`, "sub-admin", "zaentrum-admin"); w.Code != http.StatusOK || object(t, w)["requestedVia"] != nil {
		t.Errorf("without a via -> %d %s", w.Code, w.Body.String())
	}
	if w, _ := st.GetWanted(ctx, "w_handed"); w.RequestedByName != "Eve Example" || w.RequestedVia != "" || w.RequestedBy != "sub-script" {
		t.Errorf("stored: %+v", w)
	}
}
