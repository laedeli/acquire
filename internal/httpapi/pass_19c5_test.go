package httpapi

import (
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
)

// portal is a stand-in for the platform's portal-api: it publishes the keys
// it signs passes with, and counts how often they are read; down, it answers
// 503.
type portal struct {
	mu    sync.Mutex
	keys  []*ecdsa.PrivateKey
	reads int
	down  bool
	srv   *httptest.Server
}

func newPortal(t *testing.T) *portal {
	t.Helper()
	p := &portal{}
	p.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != passKeysPath || r.Header.Get("Authorization") != "" {
			http.NotFound(w, r)
			return
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		p.reads++
		if p.down {
			http.Error(w, "down", http.StatusServiceUnavailable)
			return
		}
		var set jose.JSONWebKeySet
		for _, k := range p.keys {
			set.Keys = append(set.Keys, jose.JSONWebKey{Key: &k.PublicKey, KeyID: kid(k), Algorithm: "ES256", Use: "sig"})
		}
		_ = json.NewEncoder(w).Encode(set)
	}))
	t.Cleanup(p.srv.Close)
	p.replace(t)
	return p
}

// replace makes a new key, and keeps the one before in the set.
func (p *portal) replace(t *testing.T) *ecdsa.PrivateKey {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.keys = append([]*ecdsa.PrivateKey{k}, p.keys...)
	p.mu.Unlock()
	return k
}

// publish makes the set exactly keys.
func (p *portal) publish(keys ...*ecdsa.PrivateKey) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.keys = keys
}

func (p *portal) setDown(down bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.down = down
}

func (p *portal) readCount() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.reads
}

// kid is a key's id as portal-api names it: its RFC 7638 thumbprint.
func kid(k *ecdsa.PrivateKey) string {
	b, _ := (&jose.JSONWebKey{Key: &k.PublicKey}).Thumbprint(crypto.SHA256)
	return base64.RawURLEncoding.EncodeToString(b)
}

// passOf signs a pass as portal-api does: ES256, the key's id in its header,
// and iss, aud, sub, role, iat and exp.
func passOf(t *testing.T, k any, keyID string, alg jose.SignatureAlgorithm, claims map[string]any) string {
	t.Helper()
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: alg, Key: jose.JSONWebKey{Key: k, KeyID: keyID}},
		(&jose.SignerOptions{}).WithType("JWT"))
	if err != nil {
		t.Fatal(err)
	}
	raw, err := jwt.Signed(signer).Claims(claims).Serialize()
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// testPlatform is the platform's address in the tests: a placeholder.
const testPlatform = "https://media.example.org"

// claimsAt are a pass's claims for acquire at now, for user-a, a user; over
// replaces some (nil drops one).
func claimsAt(now time.Time, over map[string]any) map[string]any {
	c := map[string]any{"iss": testPlatform + "/api/portal", "aud": "acquire", "sub": "user-a",
		"role": "user", "iat": now.Unix(), "exp": now.Add(60 * time.Second).Unix()}
	for k, v := range over {
		if v == nil {
			delete(c, k)
			continue
		}
		c[k] = v
	}
	return c
}

// passServer is acquire with no database and no TMDB, its pass checked
// against p, at now, told its platform's address where platform is set.
func passServer(p *portal, platform string, now *time.Time) http.Handler {
	cfg := config.Config{PortalAPIURL: p.srv.URL, PlatformURL: platform}
	s := NewServer(cfg, app.New(cfg, nil, nil, nil, nil, nil, nil), nil, nil)
	s.pass.now = func() time.Time { return *now }
	return s.Handler()
}

// passCall asks the apps' search group with bearer ("" for none): a read
// that answers 200 with nothing found, once the pass is taken.
func passCall(t *testing.T, h http.Handler, bearer string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/apps/find?q=si", nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// 19.C5: acquire checks the pass a call of the apps carries: its signature,
// ES256, against the keys its platform's portal-api publishes; that aud is
// acquire — a pass for another addon is refused —; that exp has not passed;
// that it names a person and a role, user or admin; and, told its platform's
// address, that iss is it. It takes nothing else: no pass, a person's own
// token of the identity server, a token of another kind, a pass of a key
// portal-api does not publish. A refusal says one fixed sentence.
func TestRC19C5AcquireChecksThePass(t *testing.T) {
	p := newPortal(t)
	now := time.Unix(1_800_000_000, 0)
	h := passServer(p, testPlatform+"/", &now)
	key := p.keys[0]

	for _, role := range []string{"user", "admin"} {
		rec := passCall(t, h, passOf(t, key, kid(key), jose.ES256, claimsAt(now, map[string]any{"role": role})))
		if rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"titles":[]}` {
			t.Fatalf("a pass for acquire, %s: %d %s", role, rec.Code, rec.Body)
		}
	}

	rsaKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	stranger, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	for name, bearer := range map[string]string{
		"no pass":                        "",
		"a pass for another addon":       passOf(t, key, kid(key), jose.ES256, claimsAt(now, map[string]any{"aud": "sample"})),
		"a pass that ended":              passOf(t, key, kid(key), jose.ES256, claimsAt(now.Add(-2*time.Minute), nil)),
		"a pass with no end":             passOf(t, key, kid(key), jose.ES256, claimsAt(now, map[string]any{"exp": nil})),
		"a pass of another platform":     passOf(t, key, kid(key), jose.ES256, claimsAt(now, map[string]any{"iss": "https://elsewhere.example.org/api/portal"})),
		"a pass that names no person":    passOf(t, key, kid(key), jose.ES256, claimsAt(now, map[string]any{"sub": ""})),
		"a pass of another role":         passOf(t, key, kid(key), jose.ES256, claimsAt(now, map[string]any{"role": "owner"})),
		"a pass with no role":            passOf(t, key, kid(key), jose.ES256, claimsAt(now, map[string]any{"role": nil})),
		"a key portal-api doesn't hold":  passOf(t, stranger, kid(stranger), jose.ES256, claimsAt(now, nil)),
		"a key's id with another's sig":  passOf(t, stranger, kid(key), jose.ES256, claimsAt(now, nil)),
		"a token of the identity server": passOf(t, rsaKey, kid(key), jose.RS256, claimsAt(now, nil)),
		"not a token":                    "not-a-token",
	} {
		rec := passCall(t, h, bearer)
		if rec.Code != http.StatusUnauthorized || strings.TrimSpace(rec.Body.String()) != passRefused {
			t.Errorf("%s: %d %s", name, rec.Code, rec.Body)
		}
	}
	if rec := passCall(t, h, passOf(t, key, kid(key), jose.ES256, claimsAt(now.Add(-55*time.Second), nil))); rec.Code != http.StatusOK {
		t.Errorf("a pass 55 seconds old: %d %s", rec.Code, rec.Body)
	}

	// Not told its platform's address, it checks no issuer.
	loose := passServer(p, "", &now)
	if rec := passCall(t, loose, passOf(t, key, kid(key), jose.ES256, claimsAt(now, map[string]any{"iss": "https://another.example.org/api/portal"}))); rec.Code != http.StatusOK {
		t.Errorf("without its platform's address: %d %s", rec.Code, rec.Body)
	}
}

// 19.C5: the apps' routes take a pass, and a pass alone — with the console's
// sign-in off, as a developer runs acquire, where every console route lets
// anyone in as an admin, they still refuse a call without one; and a pass
// opens no route of the console.
func TestRC19C5ThePassIsTheAppsAlone(t *testing.T) {
	p := newPortal(t)
	now := time.Unix(1_800_000_000, 0)
	h := passServer(p, "", &now)
	key := p.keys[0]
	if rec := passCall(t, h, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("the console's sign-in off, an apps' route without a pass: %d", rec.Code)
	}

	// The console's sign-in on, against a stand-in identity server, which
	// signs its tokens with a key of its own.
	idKey, _ := rsa.GenerateKey(rand.Reader, 2048)
	var idp *httptest.Server
	idp = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/.well-known/openid-configuration":
			_ = json.NewEncoder(w).Encode(map[string]any{"issuer": idp.URL, "jwks_uri": idp.URL + "/keys",
				"authorization_endpoint": idp.URL + "/auth", "token_endpoint": idp.URL + "/token",
				"id_token_signing_alg_values_supported": []string{"RS256"}})
		case "/keys":
			_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
				{Key: &idKey.PublicKey, KeyID: "id-key", Algorithm: "RS256", Use: "sig"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(idp.Close)
	cfg := config.Config{OIDCIssuer: idp.URL, PortalAPIURL: p.srv.URL}
	s := NewServer(cfg, app.New(cfg, nil, nil, nil, nil, nil, nil), nil, nil)
	s.pass.now = func() time.Time { return now }
	pass := passOf(t, key, kid(key), jose.ES256, claimsAt(now, map[string]any{"role": "admin"}))
	for _, target := range []string{"/api/wanted", "/api/missing", "/api/settings/search"} {
		req := httptest.NewRequest(http.MethodGet, target, nil)
		req.Header.Set("Authorization", "Bearer "+pass)
		rec := httptest.NewRecorder()
		s.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("GET %s with an admin's pass: %d", target, rec.Code)
		}
	}
}

// 19.C5: portal-api's key is replaced. A pass of the new key names a key
// acquire has not read: it reads the set again, and takes the pass; a pass
// of the key before is still taken while the set holds it. A stream of
// passes of keys nobody holds reads the set at most once in ten seconds.
func TestRC19C5AcquireReadsTheKeysAgainForANewKey(t *testing.T) {
	p := newPortal(t)
	now := time.Unix(1_800_000_000, 0)
	h := passServer(p, "", &now)
	before := p.keys[0]
	if rec := passCall(t, h, passOf(t, before, kid(before), jose.ES256, claimsAt(now, nil))); rec.Code != http.StatusOK {
		t.Fatalf("%d %s", rec.Code, rec.Body)
	}
	if p.readCount() != 1 {
		t.Fatalf("the set was read %d times", p.readCount())
	}

	now = now.Add(time.Minute)
	after := p.replace(t)
	if rec := passCall(t, h, passOf(t, after, kid(after), jose.ES256, claimsAt(now, nil))); rec.Code != http.StatusOK {
		t.Errorf("a pass of the new key: %d %s", rec.Code, rec.Body)
	}
	if rec := passCall(t, h, passOf(t, before, kid(before), jose.ES256, claimsAt(now, nil))); rec.Code != http.StatusOK {
		t.Errorf("a pass of the key before: %d %s", rec.Code, rec.Body)
	}
	if p.readCount() != 2 {
		t.Errorf("the set was read %d times: once more, for the new key", p.readCount())
	}

	stranger, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	for i := 0; i < 20; i++ {
		_ = passCall(t, h, passOf(t, stranger, kid(stranger), jose.ES256, claimsAt(now, nil)))
	}
	if p.readCount() != 2 {
		t.Errorf("passes of an unknown key read the set %d times within ten seconds of the last", p.readCount()-2)
	}
	now = now.Add(11 * time.Second)
	_ = passCall(t, h, passOf(t, stranger, kid(stranger), jose.ES256, claimsAt(now, nil)))
	if p.readCount() != 3 {
		t.Errorf("after ten seconds the set is read again: %d", p.readCount())
	}
}

// 19.C5: a key portal-api no longer publishes is not trusted for longer than
// five minutes — the set is read again then, and exactly what that read
// answers is kept — and at once where a pass names a key the set doesn't
// hold: K1 is dropped, K2 is published alone, and an admin's pass is forged
// with K1.
func TestRC19C5AcquireTrustsNoKeyPortalAPIDropped(t *testing.T) {
	p := newPortal(t)
	now := time.Unix(1_800_000_000, 0)
	h := passServer(p, "", &now)
	k1 := p.keys[0]
	forged := func() string {
		return passOf(t, k1, kid(k1), jose.ES256, claimsAt(now, map[string]any{"role": "admin", "sub": "someone-else"}))
	}
	if rec := passCall(t, h, passOf(t, k1, kid(k1), jose.ES256, claimsAt(now, nil))); rec.Code != http.StatusOK {
		t.Fatalf("K1 published: %d", rec.Code)
	}
	k2, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	p.publish(k2)

	now = now.Add(4*time.Minute + 59*time.Second)
	if rec := passCall(t, h, forged()); rec.Code != http.StatusOK {
		t.Errorf("within five minutes of the read: %d", rec.Code)
	}
	now = now.Add(2 * time.Second)
	if rec := passCall(t, h, forged()); rec.Code != http.StatusUnauthorized {
		t.Errorf("K1 dropped, five minutes on: %d", rec.Code)
	}

	p2 := newPortal(t)
	now2 := time.Unix(1_800_000_000, 0)
	h2 := passServer(p2, "", &now2)
	k1 = p2.keys[0]
	_ = passCall(t, h2, passOf(t, k1, kid(k1), jose.ES256, claimsAt(now2, nil)))
	p2.publish(k2)
	now2 = now2.Add(time.Minute)
	if rec := passCall(t, h2, passOf(t, k2, kid(k2), jose.ES256, claimsAt(now2, nil))); rec.Code != http.StatusOK {
		t.Fatalf("K2: %d", rec.Code)
	}
	if rec := passCall(t, h2, passOf(t, k1, kid(k1), jose.ES256, claimsAt(now2, map[string]any{"role": "admin"}))); rec.Code != http.StatusUnauthorized {
		t.Errorf("K1 after a read that answered K2 alone: %d", rec.Code)
	}
}

// 19.C5: a read of the keys that fails is no read. A set too old to trust is
// not trusted for it, and the keys are asked for again ten seconds on; the
// read is made apart from the call that asked — a call that went away
// doesn't stop it.
func TestRC19C5AcquireTrustsNoSetItCouldNotRead(t *testing.T) {
	p := newPortal(t)
	now := time.Unix(1_800_000_000, 0)
	h := passServer(p, "", &now)
	k := p.keys[0]
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	req := httptest.NewRequest(http.MethodGet, "/api/apps/find?q=si", nil).WithContext(gone)
	req.Header.Set("Authorization", "Bearer "+passOf(t, k, kid(k), jose.ES256, claimsAt(now, nil)))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("a call that went away still has the keys read: %d %s", rec.Code, rec.Body)
	}

	p.setDown(true)
	now = now.Add(6 * time.Minute)
	for i := 0; i < 3; i++ {
		rec := passCall(t, h, passOf(t, k, kid(k), jose.ES256, claimsAt(now, nil)))
		if rec.Code != http.StatusUnauthorized || strings.TrimSpace(rec.Body.String()) != passRefused {
			t.Errorf("portal-api down, the set six minutes old: %d %q", rec.Code, rec.Body)
		}
	}
	if p.readCount() != 2 {
		t.Errorf("the keys were asked for %d times: once more, then not within ten seconds", p.readCount())
	}
	p.setDown(false)
	now = now.Add(11 * time.Second)
	if rec := passCall(t, h, passOf(t, k, kid(k), jose.ES256, claimsAt(now, nil))); rec.Code != http.StatusOK {
		t.Errorf("portal-api back, ten seconds on: %d", rec.Code)
	}
}
