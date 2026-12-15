package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/gateway"
	"github.com/laedeli/acquire/internal/store"
)

// marker is a made-up word the failures below carry in their own text, where a
// real one carries a database user or an address. It must reach the log and
// never a client.
const marker = "MARKER-7f3a"

// unreachableServer is the API over a database no one answers at (its user is
// the marker, as a failed connection's text names it) and a download gateway
// at an address that is the marker: every call that reaches either fails with
// the marker in its text. Auth is off, so every caller is an admin.
func unreachableServer(t *testing.T) *Server {
	t.Helper()
	st, err := store.NewUnconnected("postgres://" + marker + ":pw@127.0.0.1:1/db?sslmode=disable&connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	cfg := config.Config{AdminRole: "zaentrum-admin", UserRole: "zaentrum-user"}
	// nothing listens at 127.0.0.1:1 and no name is looked up; the marker is
	// the address's user part, which a failed call's text keeps
	gw := gateway.New("http://"+marker+"@127.0.0.1:1", nil)
	return NewServer(cfg, app.New(cfg, st, gw, nil, nil, nil, nil), st, nil)
}

// What each endpoint answers when what it reads or calls fails: the status it
// answered before, and a fixed text. The marker is in the log, never in the
// body.
func TestFailuresAnswerAFixedText(t *testing.T) {
	const (
		db   = textDatabase
		req  = textRequest
		srch = textSearch
		grab = textGrab
		imp  = textImport
	)
	s := unreachableServer(t)
	for _, c := range []struct {
		name, method, target, body string
		code                       int
		text                       string
	}{
		{"series", "GET", "/api/series", "", 500, db},
		{"calendar", "GET", "/api/calendar", "", 500, db},
		{"missing", "GET", "/api/missing", "", 500, db},
		{"counts", "GET", "/api/counts", "", 500, db},
		{"history", "GET", "/api/history", "", 500, db},
		{"profiles", "GET", "/api/profiles", "", 500, db},
		{"save a profile", "PUT", "/api/profiles/p1", `{"name":"p"}`, 500, db},
		{"delete a profile", "DELETE", "/api/profiles/p1", "", 400, db},
		{"downloads", "GET", "/api/downloads", "", 500, db},
		{"requests", "GET", "/api/wanted", "", 500, db},
		{"delete a request", "DELETE", "/api/wanted/w1", "", 500, db},
		{"take back an ask", "POST", "/api/wanted/w1/withdraw", "", 500, db},
		{"set who asked", "PUT", "/api/wanted/w1/requester", `{"name":"x"}`, 500, db},
		{"decide a request", "POST", "/api/wanted/w1/approve", `{}`, 500, req},
		{"grab a source", "POST", "/api/wanted/w1/grab", `{"source":"magnet:?xt=a"}`, 502, grab},
		{"grab on its own", "POST", "/api/wanted/w1/autograb", "", 502, grab},
		{"pick a release", "POST", "/api/wanted/w1/pick", `{"source":"magnet:?xt=a"}`, 502, grab},
		{"releases of a request", "GET", "/api/wanted/w1/releases", "", 502, srch},
		{"manual search", "GET", "/api/search?q=a", "", 502, srch},
		{"grab a found release", "POST", "/api/search/grab", `{"wantedId":"w1","source":"magnet:?xt=a"}`, 502, grab},
		{"search a target", "GET", "/api/targets/t1/search", "", 502, srch},
		{"pick for a target", "POST", "/api/targets/t1/pick", `{"source":"magnet:?xt=a"}`, 502, grab},
		{"grab targets", "POST", "/api/targets/grab", `{"targetIds":["t1"]}`, 500, db},
		{"a target", "GET", "/api/targets/t1", "", 500, db},
		{"pause a job", "POST", "/api/downloads/qb/j1/pause", "", 502, req},
		{"start an import again", "POST", "/api/downloads/qb/j1/import", "", 500, req},
		{"import from an incumbent", "POST", "/api/import/intent", `{"baseUrl":"http://` + marker + `@127.0.0.1:1","kind":"series"}`, 502, imp},
		{"subtitles", "GET", "/api/subtitles", "", 500, db},
		{"download clients", "GET", "/api/download-clients", "", 500, req},
		{"search sources", "GET", "/api/indexers", "", 500, req},
		{"search settings", "GET", "/api/settings/search", "", 500, req},
		{"request people", "GET", "/api/settings/requests/people", "", 500, req},
	} {
		t.Run(c.name, func(t *testing.T) {
			var w *httptest.ResponseRecorder
			out := logged(t, func() { w, _ = call(t, s.Handler(), c.method, c.target, c.body) })
			if w.Code != c.code {
				t.Fatalf("%s %s -> %d %q, want %d", c.method, c.target, w.Code, w.Body.String(), c.code)
			}
			if got := strings.TrimSpace(w.Body.String()); got != c.text {
				t.Errorf("body %q, want %q", got, c.text)
			}
			if strings.Contains(strings.ToLower(w.Body.String()), strings.ToLower(marker)) {
				t.Errorf("the body names the marker: %q", w.Body.String())
			}
			if !strings.Contains(strings.ToLower(out), strings.ToLower(marker)) {
				t.Errorf("the log does not hold the error: %q", out)
			}
		})
	}
}

// The health report is read without a sign-in: a database that fails says so
// in one fixed text, whose own words go to the log.
func TestHealthDoesNotAnswerTheDatabasesWords(t *testing.T) {
	s := unreachableServer(t)
	var w *httptest.ResponseRecorder
	out := logged(t, func() { w, _ = call(t, s.Handler(), "GET", "/api/health/system", "") })
	if w.Code != http.StatusOK {
		t.Fatalf("%d %s", w.Code, w.Body.String())
	}
	if strings.Contains(strings.ToLower(w.Body.String()), strings.ToLower(marker)) {
		t.Errorf("the report names the marker: %s", w.Body.String())
	}
	var got struct {
		Checks []struct {
			Name, Detail string
			OK           bool
		}
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	seen := map[string]string{}
	for _, c := range got.Checks {
		if !c.OK {
			seen[c.Name] = c.Detail
		}
	}
	for _, name := range []string{"database", "outbox", "clock"} {
		if seen[name] != textDatabase {
			t.Errorf("check %s says %q, want %q (failing: %v)", name, seen[name], textDatabase, seen)
		}
	}
	if !strings.Contains(strings.ToLower(out), strings.ToLower(marker)) {
		t.Errorf("the log does not hold the error: %q", out)
	}
}

// failingKeys is a key set that cannot be read, as one fetched from an
// address that does not answer.
type failingKeys struct{}

func (failingKeys) VerifySignature(context.Context, string) ([]byte, error) {
	return nil, errors.New("fetching keys from https://" + marker + "@127.0.0.1:1/certs: dial tcp: connection refused")
}

// A token that does not verify is 401 with a fixed text, whatever the
// verifier's words (which can name the issuer's address).
func TestInvalidTokenAnswersAFixedText(t *testing.T) {
	const issuer = "https://sso.example.org/realms/example"
	seg := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	token := seg(map[string]string{"alg": "RS256"}) + "." +
		seg(map[string]any{"iss": issuer, "sub": "u1", "exp": time.Now().Add(time.Hour).Unix()}) + "." + seg("sig")
	v := NewVerifier(issuer)
	v.ver, v.ready = oidc.NewVerifier(issuer, failingKeys{}, &oidc.Config{SkipClientIDCheck: true}), true
	s := &Server{cfg: config.Config{AdminRole: "zaentrum-admin"}, ver: v}
	var w *httptest.ResponseRecorder
	out := logged(t, func() {
		w, _ = call(t, s.Handler(), "GET", "/api/counts", "", "Authorization", "Bearer "+token)
	})
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("%d %q, want 401", w.Code, w.Body.String())
	}
	if got := strings.TrimSpace(w.Body.String()); got != textToken {
		t.Errorf("body %q, want %q", got, textToken)
	}
	if !strings.Contains(strings.ToLower(out), strings.ToLower(marker)) {
		t.Errorf("the log does not hold the error: %q", out)
	}
}

// Refused tokens are written to the log at most once a minute, the line after
// a quiet minute saying how many were left out. A clock the test sets.
func TestRefusedTokensAreLoggedOncePerMinute(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	v := NewVerifier("https://sso.example.org/realms/example")
	v.now = func() time.Time { return at }
	err := errors.New("token refused " + marker)
	out := logged(t, func() {
		v.logRefused(err) // written
		for range 4 {
			at = at.Add(10 * time.Second)
			v.logRefused(err) // left out
		}
		at = at.Add(30 * time.Second) // 70 s after the first line
		v.logRefused(err)             // written, with the 4 left out
		at = at.Add(time.Second)
		v.logRefused(err) // left out again
	})
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 {
		t.Fatalf("%d lines, want 2: %q", len(lines), out)
	}
	if strings.Contains(lines[0], "more since") || !strings.Contains(lines[1], "(4 more since the last line)") {
		t.Errorf("the lines: %q", lines)
	}
	for _, l := range lines {
		if !strings.Contains(l, marker) {
			t.Errorf("the line does not hold the verifier's words: %q", l)
		}
	}
}

// The series list and the missing view carry the catalog's reason as one fixed
// text, never the catalog's own words.
func TestHoldingsReasonIsNotTheCatalogsWords(t *testing.T) {
	s, st := testServer(t)
	ctx := context.Background()
	if err := st.UpsertTitle(ctx, store.Title{TMDBID: 990961, Kind: "series", Title: "Quiet Harbour", SortTitle: "quiet harbour", Year: 2021, Monitored: true, Status: "continuing"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.HoldingsUnknown(ctx, nil, "could not ask the catalog: dial tcp "+marker+"@127.0.0.1:1"); err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"/api/series", "/api/missing"} {
		w, _ := call(t, s.Handler(), "GET", target, "")
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s -> %d %s", target, w.Code, w.Body.String())
		}
		body := w.Body.String()
		if strings.Contains(body, marker) {
			t.Errorf("GET %s names the marker: %s", target, body)
		}
		if !strings.Contains(body, app.HoldingsUnreachable) {
			t.Errorf("GET %s does not say %q: %s", target, app.HoldingsUnreachable, body)
		}
	}
}
