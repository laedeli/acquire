package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"

	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/katalog"
)

// The pass: what acquire checks on a call portal-api makes for what acquire
// adds to the apps — a read, an action, a picture (apps.go). Such a call
// carries no token of the person's. It carries a pass portal-api signs for
// that one call (chapter 19 of the platform's specification, 19.4.2): a JSON
// Web Token, ES256, that names
//
//	iss   the platform's public origin, then /api/portal
//	aud   this addon's key, acquire
//	sub   the person's subject, the one a notice is posted to
//	role  user or admin
//	iat   when it was made
//	exp   60 seconds later
//
// and what the person is limited to: limited, true or false, and beside true
// libraries and max_rating (passLimit). Without limited that is not known.
// It names nothing else. acquire checks four things, as the platform's sample
// addon does, from which this file is taken:
//
//  1. the signature, ES256 alone, against the JWK Set portal-api publishes at
//     /api/portal/pass/keys, read from the portal-api of its own platform
//     (PORTAL_API_URL) — read again when a pass names a key the set doesn't
//     hold, as after portal-api's key is replaced, and at the latest five
//     minutes after it was last read, keeping exactly what that read
//     answered: a key portal-api no longer publishes is not trusted any
//     longer;
//  2. that aud is acquire: a pass for another addon is not one for it;
//  3. that exp has not passed;
//  4. where it is told its platform's address (ACQUIRE_PLATFORM_URL), that
//     iss is that address followed by /api/portal.
//
// The pass is good for the routes under /api/apps/ and nothing else: the
// console's routes take the person's own token, as before.

// appsAddonKey is the key acquire is installed under, the descriptor's
// service: a pass names it as its audience.
const appsAddonKey = "acquire"

// passKeysPath is where portal-api answers the keys it signs passes with.
const passKeysPath = "/api/portal/pass/keys"

// passLeeway is how far the platform's clock and acquire's may differ.
const passLeeway = 5 * time.Second

// passRefetch is how soon after asking for the keys they are asked for again,
// for a key the set doesn't hold or after a read that failed: a stream of
// passes with keys nobody holds costs portal-api one read in this long.
const passRefetch = 10 * time.Second

// passKeysAge is how long a read of the keys is trusted: then they are read
// again, and a key portal-api dropped is dropped here too.
const passKeysAge = 5 * time.Minute

// passFetchTimeout bounds one read of the keys, whatever the call that asked.
const passFetchTimeout = 5 * time.Second

// passRefused is all a refused call is told: why is acquire's own.
const passRefused = "a pass of this platform's portal-api is required"

// Pass is what a pass names that acquire acts on.
type Pass struct {
	Subject string `json:"sub"`
	Role    string `json:"role"`
	// Made is when it was made (iat): zero where it does not say.
	Made time.Time `json:"-"`
	// Limit is the person's limit, nil for none, where LimitKnown (passLimit).
	Limit      *katalog.Limit `json:"-"`
	LimitKnown bool           `json:"-"`
}

// passChecker checks passes for acquire.
type passChecker struct {
	keysURL string // portal-api's keys
	aud     string // acquire's key
	iss     string // "" where acquire is not told its platform's address
	client  *http.Client
	now     func() time.Time

	mu   sync.Mutex
	keys jose.JSONWebKeySet
	// fetched is when keys were read, and so answered; tried is when they
	// were last asked for, read or not.
	fetched, tried time.Time
}

func newPassChecker(cfg config.Config) *passChecker {
	iss := ""
	if cfg.PlatformURL != "" {
		iss = strings.TrimRight(cfg.PlatformURL, "/") + "/api/portal"
	}
	portal := cfg.PortalAPIURL
	if portal == "" {
		portal = "http://portal-api"
	}
	return &passChecker{
		keysURL: strings.TrimRight(portal, "/") + passKeysPath,
		aud:     appsAddonKey,
		iss:     iss,
		client:  &http.Client{Timeout: passFetchTimeout},
		now:     time.Now,
	}
}

var (
	errUnknownKey = errors.New("the pass names a key portal-api doesn't publish")
	errKeysUnread = errors.New("portal-api's keys can't be read, and those read before are too old to trust")
)

// check checks a pass, and answers what it names.
func (c *passChecker) check(raw string) (Pass, error) {
	tok, err := jwt.ParseSigned(raw, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil {
		return Pass{}, fmt.Errorf("no pass: %w", err)
	}
	if len(tok.Headers) != 1 || tok.Headers[0].KeyID == "" {
		return Pass{}, errors.New("a pass names the key it is signed with")
	}
	key, err := c.key(tok.Headers[0].KeyID)
	if err != nil {
		return Pass{}, err
	}
	var (
		std jwt.Claims
		p   Pass
		all map[string]json.RawMessage
	)
	if err := tok.Claims(key.Key, &std, &p, &all); err != nil {
		return Pass{}, err
	}
	want := jwt.Expected{AnyAudience: jwt.Audience{c.aud}, Issuer: c.iss, Time: c.now()}
	if err := std.ValidateWithLeeway(want, passLeeway); err != nil {
		return Pass{}, err
	}
	if std.Expiry == nil {
		return Pass{}, errors.New("a pass names when it ends")
	}
	if p.Subject == "" || (p.Role != "user" && p.Role != "admin") {
		return Pass{}, errors.New("a pass names a person and their role, user or admin")
	}
	if std.IssuedAt != nil {
		p.Made = std.IssuedAt.Time()
	}
	p.Limit, p.LimitKnown = passLimit(all)
	return p, nil
}

// key is the public key kid names, from the set as last read where that read
// is younger than passKeysAge; else the set is read again — once in
// passRefetch at the most — and exactly what that read answers is kept. A
// read that fails is no read: a set too old to trust is not trusted for it.
func (c *passChecker) key(kid string) (jose.JSONWebKey, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	now := c.now()
	fresh := !c.fetched.IsZero() && now.Sub(c.fetched) < passKeysAge
	if fresh {
		if k := c.keys.Key(kid); len(k) > 0 {
			return k[0], nil
		}
	}
	refused := errKeysUnread
	if fresh {
		refused = errUnknownKey
	}
	if !c.tried.IsZero() && now.Sub(c.tried) < passRefetch {
		return jose.JSONWebKey{}, refused
	}
	c.tried = now
	keys, err := c.fetch()
	if err != nil {
		return jose.JSONWebKey{}, refused
	}
	c.keys, c.fetched = keys, now
	if k := c.keys.Key(kid); len(k) > 0 {
		return k[0], nil
	}
	return jose.JSONWebKey{}, errUnknownKey
}

// fetch reads the keys from portal-api, within passFetchTimeout and apart
// from the call that asked, and keeps the public ES256 ones.
func (c *passChecker) fetch() (jose.JSONWebKeySet, error) {
	ctx, cancel := context.WithTimeout(context.Background(), passFetchTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.keysURL, nil)
	if err != nil {
		return jose.JSONWebKeySet{}, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return jose.JSONWebKeySet{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return jose.JSONWebKeySet{}, fmt.Errorf("%s answered %d", c.keysURL, resp.StatusCode)
	}
	var all jose.JSONWebKeySet
	if err := json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(&all); err != nil {
		return jose.JSONWebKeySet{}, err
	}
	var out jose.JSONWebKeySet
	for _, k := range all.Keys {
		if k.IsPublic() && k.Algorithm == string(jose.ES256) && k.KeyID != "" {
			out.Keys = append(out.Keys, k)
		}
	}
	return out, nil
}

type passKey struct{}

// requirePass lets a call through that carries a pass for acquire, and puts
// what it names on the request's context (passFrom). Anything else is a 401
// with one fixed sentence.
func (s *Server) requirePass(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		var p Pass
		var err error
		if ok && raw != "" && s.pass != nil {
			p, err = s.pass.check(raw)
		}
		if !ok || raw == "" || s.pass == nil || err != nil {
			w.Header().Set("WWW-Authenticate", "Bearer")
			http.Error(w, passRefused, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), passKey{}, p)))
	})
}

// passFrom is what the call's pass names.
func passFrom(ctx context.Context) Pass {
	p, _ := ctx.Value(passKey{}).(Pass)
	return p
}
