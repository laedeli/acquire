// Package httpapi is acquire's REST surface + OIDC auth, and the bundle of the
// console the portal hosts. Commands are REST at the edges
// (request/grab/discover); live status is the SSE stream. Auth is issuer-only +
// realm-role checks: the user role may request, the admin role may
// grab/delete. Init is lazy + self-healing (recovers when the IdP comes up).
package httpapi

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"path"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/importer"
	"github.com/laedeli/acquire/internal/release"
	"github.com/laedeli/acquire/internal/sse"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

type ctxKey int

const (
	subKey   ctxKey = iota
	roleKey         // []string realm roles
	nameKey         // the person's name, as the token's claims give it (nameOf)
	limitKey        // *katalog.Limit, what the person may be told of the catalog (limitOf)
	tokenKey        // the bearer token itself
	timesKey        // tokenTimes: when the token was issued and expires
)

// tokenTimes are when a person's token was issued and when it expires, zero
// where it does not say.
type tokenTimes struct{ issued, expires time.Time }

func timesFrom(ctx context.Context) tokenTimes {
	t, _ := ctx.Value(timesKey).(tokenTimes)
	return t
}

// Verifier does lazy, self-healing OIDC verification + realm-role extraction.
type Verifier struct {
	issuer string
	mu     sync.Mutex
	ver    *oidc.IDTokenVerifier
	ready  bool

	// A token that does not verify is written to the log at most once per
	// refusedEvery, with how many were left out since the last line: acquire
	// writes no line per request, and anyone can send a token that fails.
	logMu      sync.Mutex
	logLast    time.Time
	logLeftOut int
	now        func() time.Time // the clock; nil is time.Now
}

// refusedEvery is the least time between two log lines for refused tokens.
const refusedEvery = time.Minute

func NewVerifier(issuer string) *Verifier { return &Verifier{issuer: strings.TrimSpace(issuer)} }

// logRefused writes the verifier's words for a token that did not verify,
// unless one was written less than refusedEvery ago.
func (v *Verifier) logRefused(err error) {
	now := time.Now
	if v.now != nil {
		now = v.now
	}
	v.logMu.Lock()
	t := now()
	if !v.logLast.IsZero() && t.Sub(v.logLast) < refusedEvery {
		v.logLeftOut++
		v.logMu.Unlock()
		return
	}
	left := v.logLeftOut
	v.logLast, v.logLeftOut = t, 0
	v.logMu.Unlock()
	if left > 0 {
		log.Printf("acquire: a bearer token did not verify: %v (%d more since the last line)", tmdb.Quiet(err), left)
		return
	}
	log.Printf("acquire: a bearer token did not verify: %v", tmdb.Quiet(err))
}

func (v *Verifier) enabled() bool { return v.issuer != "" }

func (v *Verifier) ensure(ctx context.Context) error {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.ready {
		return nil
	}
	p, err := oidc.NewProvider(ctx, v.issuer)
	if err != nil {
		return err
	}
	v.ver = p.Verifier(&oidc.Config{SkipClientIDCheck: true})
	v.ready = true
	return nil
}

func (v *Verifier) middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !v.enabled() {
			// Auth disabled (dev) — treat as an admin so the flow works locally.
			ctx := context.WithValue(r.Context(), devBypassCtxKey{}, true)
			ctx = context.WithValue(ctx, roleKey, []string{})
			next.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		authz := r.Header.Get("Authorization")
		if !strings.HasPrefix(authz, "Bearer ") {
			http.Error(w, "missing bearer token", http.StatusUnauthorized)
			return
		}
		if err := v.ensure(r.Context()); err != nil {
			http.Error(w, "oidc provider unavailable", http.StatusServiceUnavailable)
			return
		}
		tok, err := v.ver.Verify(r.Context(), strings.TrimPrefix(authz, "Bearer "))
		if err != nil {
			v.logRefused(err)
			http.Error(w, textToken, http.StatusUnauthorized)
			return
		}
		var claims struct {
			RealmAccess struct {
				Roles []string `json:"roles"`
			} `json:"realm_access"`
		}
		_ = tok.Claims(&claims)
		// The name a request keeps of who asked for it. Read on their own, so
		// a claim of an unexpected shape costs the name, never the roles.
		var person struct {
			Name              string `json:"name"`
			PreferredUsername string `json:"preferred_username"`
			Email             string `json:"email"`
		}
		_ = tok.Claims(&person)
		var all map[string]json.RawMessage
		if err := tok.Claims(&all); err != nil {
			// Claims that cannot be read are claims gone wrong.
			all = map[string]json.RawMessage{"libraries": nil, "max_rating": nil}
		}
		ctx := context.WithValue(r.Context(), subKey, tok.Subject)
		ctx = context.WithValue(ctx, limitKey, limitOf(all))
		ctx = context.WithValue(ctx, timesKey, tokenTimes{issued: tok.IssuedAt, expires: tok.Expiry})
		ctx = context.WithValue(ctx, tokenKey, strings.TrimPrefix(authz, "Bearer "))
		ctx = context.WithValue(ctx, roleKey, claims.RealmAccess.Roles)
		ctx = context.WithValue(ctx, nameKey, nameOf(person.Name, person.PreferredUsername, person.Email))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// nameOf is the name a token's claims give a person, as a request keeps it
// (app.CleanName): their name, else their preferred username, else their
// email; "" for none.
func nameOf(name, preferredUsername, email string) string {
	for _, s := range []string{name, preferredUsername, email} {
		if n := app.CleanName(s); n != "" {
			return n
		}
	}
	return ""
}

// nameFrom is the signed-in person's name (nameOf); "" without a token.
func nameFrom(ctx context.Context) string {
	s, _ := ctx.Value(nameKey).(string)
	return s
}

func rolesFrom(ctx context.Context) []string {
	if r, ok := ctx.Value(roleKey).([]string); ok {
		return r
	}
	return nil
}
func subFrom(ctx context.Context) string {
	if s, ok := ctx.Value(subKey).(string); ok {
		return s
	}
	return ""
}

// devBypassKey marks a request that skipped verification because no issuer is
// configured (local development). It is the ONLY thing that grants a role for
// free — a real token with an empty realm_access.roles must not be treated as
// an admin, which is what keying off len(roles)==0 used to do.
type devBypassCtxKey struct{}

func hasRole(ctx context.Context, role string) bool {
	if v, _ := ctx.Value(devBypassCtxKey{}).(bool); v {
		return true // auth disabled (no OIDC_ISSUER): local dev only
	}
	for _, r := range rolesFrom(ctx) {
		if r == role {
			return true
		}
	}
	return false
}

// webFS holds the console's bundle under web/embed: the federated module the
// portal loads, and no page. all: keeps the chunks whose names start with an
// underscore.
//
//go:embed all:web
var webFS embed.FS

const (
	// portalAppPath is acquire's app in the portal: the shell's route for the
	// app whose key is the manifest's service name, where the console opens in
	// place.
	portalAppPath = "/portal/app/acquire"
	// portalRoot is the portal's root, its launchpad.
	portalRoot = "/portal/"
)

// Server wires the routes.
type Server struct {
	cfg config.Config
	svc *app.Service
	st  *store.Store
	br  *sse.Broker
	ver *Verifier
	// pass checks the pass portal-api signs for a call of the apps (pass.go).
	pass *passChecker
}

func NewServer(cfg config.Config, svc *app.Service, st *store.Store, br *sse.Broker) *Server {
	return &Server{cfg: cfg, svc: svc, st: st, br: br, ver: NewVerifier(cfg.OIDCIssuer), pass: newPassChecker(cfg)}
}

func (s *Server) Handler() http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.RealIP, chimw.Recoverer)

	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	// Unauthenticated on purpose: Prometheus scrapes without a bearer, and a
	// health surface that needs working auth is useless exactly when auth is
	// what broke. Neither exposes secrets — only counts.
	r.Get("/metrics", s.metrics)
	r.Get("/api/health/system", s.systemHealth)
	// Capability descriptor for the zae CLI — metadata, aggregated by the
	// platform's portal. See capability.go.
	r.Get("/.well-known/zaentrum-capability.json", s.capabilityHandler)
	// Beside it, the descriptor of version 2: the same, and what acquire adds
	// to the apps people watch in (contributions.go).
	r.Get("/.well-known/zaentrum-capability-v2.json", s.capabilityV2Handler)
	// What the console reads before it renders, unauthenticated like the
	// health routes since neither value is a secret: the realm role that makes
	// a user an admin, and whether it shows "Find & grab" — true when a source
	// AND a client for its protocol exist, so a grab has somewhere to come
	// from and go to. Signing in is the portal's, so nothing here is for that.
	r.Get("/api/config", func(w http.ResponseWriter, rq *http.Request) {
		writeJSON(w, 200, map[string]any{
			"adminRole": s.cfg.AdminRole,
			"autoGrab":  s.svc.AutoGrabEnabled(rq.Context()),
			// Where the docs are and which commit runs: the console links a
			// section to its part of the docs of that commit.
			"docsUrl": s.cfg.Docs(),
			"commit":  s.cfg.Commit,
		})
	})
	r.Get("/readyz", func(w http.ResponseWriter, rq *http.Request) {
		if err := s.st.Ping(rq.Context()); err != nil {
			http.Error(w, "db down", http.StatusServiceUnavailable)
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ready"})
	})

	// Authenticated API. The event stream is in here too: it now carries download
	// telemetry, so it is read with fetch-streaming (which can send a bearer)
	// rather than EventSource.
	r.Group(func(r chi.Router) {
		r.Use(s.ver.middleware, s.keepsLimit)
		r.Get("/api/events", s.events)
		// The big list reads the console polls are compressed and answer
		// "not changed" (listread.go): requests, series, titles, missing,
		// calendar, history. Nothing else is: not the event stream, not the
		// settings and configuration (they can hold keys), not the small reads.
		r.With(listRead).Get("/api/wanted", s.listWanted)
		r.Post("/api/wanted", s.createWanted)                    // user role
		r.Delete("/api/wanted/{id}", s.deleteWanted)             // admin
		r.Post("/api/wanted/{id}/grab", s.grabWanted)            // admin (manual magnet)
		r.Post("/api/wanted/{id}/autograb", s.autograbWanted)    // admin (search + best)
		r.Post("/api/wanted/{id}/approve", s.decideWanted(true)) // admin
		r.Post("/api/wanted/{id}/decline", s.decideWanted(false))
		r.Put("/api/wanted/{id}/requester", s.setRequester)   // admin
		r.Post("/api/wanted/{id}/withdraw", s.withdrawWanted) // the caller's own ask
		r.Get("/api/discover", s.discover)
		r.Get("/api/discover/movie/{tmdbId}", s.discoverMovie) // a title's page
		r.Get("/api/discover/tv/{tmdbId}", s.discoverSeries)
		r.Get("/api/status", s.status)
		r.Get("/api/downloads", s.listDownloads)
		r.Get("/api/clients", s.listClients)
		r.Post("/api/downloads/{adapter}/{id}/{action}", s.controlDownload) // admin
		r.Get("/api/wanted/{id}/releases", s.listReleases)                  // admin
		r.Post("/api/wanted/{id}/pick", s.pickRelease)                      // admin
		r.Get("/api/search", s.search)                                      // admin — manual, across sources
		r.Post("/api/search/grab", s.grabFound)                             // admin
		r.Get("/api/profiles", s.listProfiles)
		r.Put("/api/profiles/{id}", s.saveProfile)      // admin
		r.Delete("/api/profiles/{id}", s.deleteProfile) // admin
		r.Post("/api/score/simulate", s.simulateScore)  // admin — pure, no indexer I/O
		r.Post("/api/import/intent", s.importIntent)    // admin — read incumbent, write titles
		r.Post("/api/import/inventory", s.deriveInv)    // admin — derive episodes from TMDB
		// The WANT model's read side. These were written but never registered —
		// unused methods compile, so nothing caught it until the console got a
		// 301 to the SPA instead of JSON. A test now asserts every exported
		// handler is reachable.
		r.With(listRead).Get("/api/series", s.listSeries)
		r.With(listRead).Get("/api/titles", s.listTitles)
		r.Get("/api/titles/{id}", s.getTitle)
		r.With(listRead).Get("/api/calendar", s.calendar)
		r.With(listRead).Get("/api/missing", s.missing)
		r.Get("/api/counts", s.counts)
		r.With(listRead).Get("/api/history", s.history)
		r.Get("/api/targets/{id}/search", s.searchTarget) // admin — TYPED search
		// Grabs bound to targets (targetsapi.go): a search and grab queued per
		// target or for a selection, a pick among a target's results — or one
		// that replaces a held target's file —, a target with its grabs, and
		// the holdings reconcile, asked now.
		r.Post("/api/targets/grab", s.grabTargets)             // admin
		r.Get("/api/targets/{id}", s.getTarget)                // admin
		r.Post("/api/targets/{id}/pick", s.pickTarget)         // admin
		r.Post("/api/holdings/reconcile", s.reconcileHoldings) // admin
		// Subtitles in the instance's languages (subtitlesapi.go): the view's
		// header and list, a person's search, pick and removal, a selection
		// put first in line.
		r.Get("/api/subtitles/overview", s.subtitleOverview)
		r.Get("/api/subtitles", s.subtitleList)
		r.Post("/api/subtitles/find", s.findSubtitles)                       // admin
		r.Get("/api/subtitles/{itemId}/{language}/search", s.searchSubtitle) // admin
		r.Post("/api/subtitles/{itemId}/{language}/pick", s.pickSubtitle)    // admin
		r.Get("/api/subtitles/{itemId}/{language}/preview", s.previewSubtitle)
		r.Delete("/api/subtitles/{itemId}/{language}", s.removeSubtitle) // admin

		// Configuration, admin-only (configapi.go). The platform links its setup
		// checklist into the console views that edit these.
		r.Get("/api/setup", s.setup)
		r.Get("/api/indexers", s.listIndexers)
		r.Post("/api/indexers", s.createIndexer)
		r.Post("/api/indexers/test", s.testIndexer)
		r.Post("/api/indexers/definitions", s.createDefinitionIndexer)
		r.Get("/api/indexers/{id}", s.getIndexer)
		r.Put("/api/indexers/{id}", s.updateIndexer)
		r.Delete("/api/indexers/{id}", s.deleteIndexer)
		r.Post("/api/indexers/{id}/test", s.testStoredIndexer)
		r.Get("/api/download-clients", s.listDownloadClients)
		r.Post("/api/download-clients", s.createDownloadClient)
		r.Get("/api/download-clients/types", s.downloadClientTypes)
		r.Post("/api/download-clients/test", s.testDownloadClient)
		r.Put("/api/download-clients/{id}", s.updateDownloadClient)
		r.Delete("/api/download-clients/{id}", s.deleteDownloadClient)
		r.Get("/api/settings/search", s.getSearchSettings)
		r.Put("/api/settings/search", s.putSearchSettings)
		r.Get("/api/settings/subtitles", s.getSubtitleSettings)
		r.Put("/api/settings/subtitles", s.putSubtitleSettings)
		r.Get("/api/settings/requests", s.getRequestSettings)
		r.Put("/api/settings/requests", s.putRequestSettings)
		r.Get("/api/settings/requests/people", s.requestPeople)
	})

	// What acquire adds to the apps (apps.go): called by portal-api alone,
	// for one person, with a pass it signs for the call (pass.go) — never a
	// person's token, which these routes do not take.
	r.Group(func(r chi.Router) {
		r.Use(s.requirePass, s.keepsPassLimit)
		r.Get("/api/apps/find", s.appsFind)
		r.Get("/api/apps/library/{kind}/{tmdb}", s.appsLibrary)
		r.Get("/api/apps/discover/{list}", s.appsDiscover)
		r.Get("/api/apps/requests", s.appsRequests)
		r.Post("/api/apps/requests", s.appsAsk)
		r.Post("/api/apps/requests/withdraw", s.appsWithdraw)
		r.Get("/api/apps/titles/{kind}/{tmdb}", s.appsTitle)
		r.Get("/api/apps/pictures/{name}", s.appsPicture)
	})

	// The console, as the portal loads it through its app proxy: the federated
	// module's remote entry (/embed/assets/remoteEntry.js), its chunks and its
	// stylesheet.
	bundle, _ := fs.Sub(webFS, "web/embed")
	r.Get("/embed/*", serveBundle(bundle))
	r.Head("/embed/*", serveBundle(bundle))

	// Every other path. acquire has no page of its own: the portal is the
	// shell and the console opens in place there, on the portal's sign-in. A
	// browser that asks acquire for a page — its root, or any other path the
	// standalone console used to answer — is sent to acquire's app in the
	// portal (notFound).
	//
	// An unknown /api path must 404, never redirect. The standalone console's
	// file server answered a missing directory-ish path with 301 Moved
	// Permanently, and a browser caches a PERMANENT redirect. So an API route
	// that was temporarily absent — a handler written but not yet registered,
	// exactly what happened here once — poisoned every client that touched it:
	// the console kept looping on the cached 301 long after the server was
	// fixed, and no amount of redeploying helped. A 404 is honest and
	// uncacheable, and the redirect to the portal is a temporary one (302).
	r.NotFound(s.notFound)
	return r
}

// notFound answers the paths no route takes (see Handler): a page is sent to
// acquire's app in the portal, anything else is a 404.
func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case strings.HasPrefix(p, "/api/"):
		http.Error(w, "no such endpoint: "+p, http.StatusNotFound)
	case r.Method != http.MethodGet && r.Method != http.MethodHead,
		// A script or stylesheet that is not there — of the bundle, or of the
		// standalone page's former assets — is a 404, not a page.
		p == "/embed" || strings.HasPrefix(p, "/embed/"), strings.HasPrefix(p, "/assets/"),
		// The portal's own paths are never answered here. Without a platform
		// address, sending them to the portal's root would send the browser
		// back here.
		p == "/portal" || strings.HasPrefix(p, "/portal/"):
		http.NotFound(w, r)
	default:
		// No body: there is no page here, not even one saying so.
		w.Header().Set("Location", s.portalApp(r.URL.Query().Get("q")))
		w.WriteHeader(http.StatusFound)
	}
}

// portalApp is where a browser finds acquire's console: acquire's app in the
// portal on the platform's address, carrying a search the console reads (?q=,
// as the "Request this" row passes it). The browser keeps the place in the
// console (#/downloads): a redirect without a fragment keeps the one asked
// for. Nothing else of the query is carried, so a stale sign-in callback of
// the former standalone console (?code=…&state=…) never reaches the portal's
// own. Without a platform address it is the portal's root on the host the
// browser asked.
func (s *Server) portalApp(q string) string {
	if s.cfg.PlatformURL == "" {
		return portalRoot
	}
	target := s.cfg.PlatformURL + portalAppPath
	if q = strings.TrimSpace(q); q != "" {
		target += "?q=" + url.QueryEscape(q)
	}
	return target
}

// serveBundle serves the files of the console's bundle, mounted at /embed/. A
// directory or a missing file is a 404: never a listing, never a page.
func serveBundle(bundle fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		name, ok := strings.CutPrefix(path.Clean(r.URL.Path), "/embed/")
		if !ok {
			http.NotFound(w, r)
			return
		}
		if fi, err := fs.Stat(bundle, name); err != nil || fi.IsDir() {
			http.NotFound(w, r)
			return
		}
		http.ServeFileFS(w, r, bundle, name)
	}
}

// listReleases runs an interactive search for a request and returns the ranked
// candidates, so an admin can see what is on offer instead of trusting the
// automatic pick. Like the manual search it answers {candidates, incomplete}.
func (s *Server) listReleases(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	out, err := s.svc.Releases(r.Context(), chi.URLParam(r, "id"))
	if err != nil {
		failed(w, http.StatusBadGateway, textSearch, "the releases of a request", err)
		return
	}
	writeJSON(w, 200, out)
}

// pickRelease grabs one specific candidate from the picker. Picking a
// release for a movie request awaiting approval approves it, as find & grab
// does.
func (s *Server) pickRelease(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	var c app.Candidate
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil || (c.Source == "" && c.Release == "") {
		http.Error(w, "release or source is required", http.StatusBadRequest)
		return
	}
	if err := s.svc.ApproveForGrab(r.Context(), chi.URLParam(r, "id"), actorFrom(r.Context())); err != nil {
		approveFailed(w, err)
		return
	}
	if err := s.svc.GrabCandidate(r.Context(), chi.URLParam(r, "id"), c); err != nil {
		failed(w, http.StatusBadGateway, textGrab, "a release picked for a request", err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "grabbed"})
}

// search runs a free-text query across the search sources, optionally scoped
// to some of them (?indexers=3,7), ranked by the active quality profile. It
// answers within the search deadline with {candidates, incomplete}, naming the
// sources that did not answer.
func (s *Server) search(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if q == "" {
		writeJSON(w, 200, app.SearchResult{Candidates: []app.Candidate{}, Incomplete: []string{}, IncompleteBy: []app.NoAnswer{}})
		return
	}
	var only []int64
	for _, part := range strings.Split(r.URL.Query().Get("indexers"), ",") {
		if n, err := strconv.ParseInt(strings.TrimSpace(part), 10, 64); err == nil && n > 0 {
			only = append(only, n)
		}
	}
	out, err := s.svc.Search(r.Context(), q, only)
	if err != nil {
		failed(w, http.StatusBadGateway, textSearch, "the manual search", err)
		return
	}
	writeJSON(w, 200, out)
}

// grabFound grabs a release found in the manual search. When it names an
// existing request it attaches to it; otherwise a request is created so the
// download still reaches the catalog.
func (s *Server) grabFound(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	var body struct {
		app.Candidate
		WantedID string `json:"wantedId"`
		Title    string `json:"title2"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || (body.Source == "" && body.Release == "") {
		http.Error(w, "release or source is required", http.StatusBadRequest)
		return
	}
	var err error
	if body.WantedID != "" {
		err = s.svc.GrabCandidate(r.Context(), body.WantedID, body.Candidate)
	} else {
		err = s.svc.GrabAdHoc(r.Context(), body.Candidate, body.Title, s.requester(r.Context()))
	}
	if err != nil {
		failed(w, http.StatusBadGateway, textGrab, "a release found in the search", err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "grabbed"})
}

// listProfiles / saveProfile / deleteProfile back the settings view.
func (s *Server) listProfiles(w http.ResponseWriter, r *http.Request) {
	out, err := s.svc.Profiles(r.Context())
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "the quality profiles", err)
		return
	}
	writeJSON(w, 200, out)
}

func (s *Server) saveProfile(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	var p store.QualityProfile
	if err := json.NewDecoder(r.Body).Decode(&p); err != nil {
		http.Error(w, "invalid profile", http.StatusBadRequest)
		return
	}
	p.ID = chi.URLParam(r, "id")
	if strings.TrimSpace(p.Name) == "" {
		p.Name = p.ID
	}
	if err := s.svc.SaveProfile(r.Context(), p); err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "saving a quality profile", err)
		return
	}
	writeJSON(w, 200, p)
}

func (s *Server) deleteProfile(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	if err := s.svc.DeleteProfile(r.Context(), chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, store.ErrDefaultProfile) {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		failed(w, http.StatusBadRequest, textDatabase, "deleting a quality profile", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// listDownloads returns live + recently finished downloads.
func (s *Server) listDownloads(w http.ResponseWriter, r *http.Request) {
	items, err := s.svc.DownloadsSeenBy(r.Context(), 100, s.requester(r.Context()))
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "the downloads", err)
		return
	}
	writeJSON(w, 200, items)
}

// listClients reports per-download-client health and aggregate speed. Best
// effort: an unreachable gateway yields an empty list, not an error page.
func (s *Server) listClients(w http.ResponseWriter, r *http.Request) {
	items, err := s.svc.ClientsStatus(r.Context())
	if err != nil {
		writeJSON(w, 200, []any{})
		return
	}
	writeJSON(w, 200, items)
}

// controlDownload pauses, resumes or cancels a client job (admin only), or
// starts its stopped import again (import): 404 for a job without an
// import, 409 for one not stopped.
func (s *Server) controlDownload(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	action := chi.URLParam(r, "action")
	switch action {
	case "pause", "resume", "cancel":
	case "import":
		// A stopped import, started again: acquire's own, not the client's.
		err := s.svc.RestartImport(r.Context(), chi.URLParam(r, "adapter"), chi.URLParam(r, "id"), actorFrom(r.Context()))
		switch {
		case errors.Is(err, store.ErrNotFound):
			http.Error(w, "this download has no import", http.StatusNotFound)
		case errors.Is(err, app.ErrNotStopped):
			http.Error(w, err.Error(), http.StatusConflict)
		case err != nil:
			failed(w, http.StatusInternalServerError, textRequest, "starting a stopped import again", err)
		default:
			writeJSON(w, 200, map[string]string{"status": action})
		}
		return
	default:
		http.Error(w, "unknown action", http.StatusBadRequest)
		return
	}
	err := s.svc.ControlDownload(r.Context(), chi.URLParam(r, "adapter"), chi.URLParam(r, "id"), action)
	if err != nil {
		failed(w, http.StatusBadGateway, textRequest, "a download client's job", err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": action})
}

// maxWantedBody bounds a request's body: a title and a few words of it, at
// most a poster's address and whom an admin asks for.
const maxWantedBody = 64 << 10

// requester is who makes a call: their subject, whether they are an admin,
// their name as their token gives it, and — of anyone but an admin — what
// their token says they may be told of the catalog; of an admin, their token,
// which the catalog is asked a title's library with.
func (s *Server) requester(ctx context.Context) app.Requester {
	by := app.Requester{Sub: subFrom(ctx), Admin: hasRole(ctx, s.cfg.AdminRole), Name: nameFrom(ctx)}
	if by.Admin {
		by.Token, _ = ctx.Value(tokenKey).(string)
	} else {
		by.Limit = limitFrom(ctx)
	}
	by.Issued = timesFrom(ctx).issued
	return by
}

// listWanted lists the requests, newest first. One that follows a series or a
// movie reads as what acquire does with the title now, with its progress. Who
// asked for a request, by name, is an admin's to see, and anyone's own
// (app.RequestView.SeenBy); the words a request TMDB never named was made
// with are its writer's and an admin's, anyone else reading the apps'
// neutral words (app.Service.ConsoleViews).
func (s *Server) listWanted(w http.ResponseWriter, r *http.Request) {
	by := s.requester(r.Context())
	ctx, ok := s.told(w, r, by)
	if !ok {
		return
	}
	items, err := s.svc.Requests(ctx)
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "the requests", err)
		return
	}
	if items == nil {
		items = []app.RequestView{}
	}
	writeJSON(w, 200, s.svc.ConsoleViews(ctx, items, by))
}

// told is the request's context for what its caller reads of acquire's
// records (app.Service.Told): for a person limited to some libraries, or
// capped, a title they may not be told the library holds reads as one it
// does not hold. false once it has answered that this cannot be read.
func (s *Server) told(w http.ResponseWriter, r *http.Request, by app.Requester) (context.Context, bool) {
	ctx, err := s.svc.Told(r.Context(), by)
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "what a limited person may be told", err)
		return nil, false
	}
	return ctx, true
}

// createWanted records a request. One for a series or a movie with a TMDB id
// follows the title; asking for one again answers the request there is, as
// the caller may see it (app.Service.ConsoleViews): not the words another
// made it with where TMDB never named it. A new request keeps who asked for it by the name
// their token gives; an admin handing a request over on someone's behalf
// names that person, and where it came from, in requestedFor — 400 when it
// names nobody —, which is ignored for anyone else.
//
//	POST /api/wanted   {"tmdbId": …, "mediaType": …, "title": …, "requestedFor": {"name": "…", "via": "…"}}
func (s *Server) createWanted(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.UserRole) && !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.UserRole, http.StatusForbidden)
		return
	}
	var in struct {
		store.Wanted
		RequestedFor *app.OnBehalf `json:"requestedFor"`
	}
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxWantedBody)).Decode(&in)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		http.Error(w, "a request is larger than 64 KiB", http.StatusRequestEntityTooLarge)
		return
	case err != nil || strings.TrimSpace(in.Title) == "":
		http.Error(w, "title is required", http.StatusBadRequest)
		return
	}
	by := s.requester(r.Context())
	if by.Admin && in.RequestedFor != nil {
		if app.CleanName(in.RequestedFor.Name) == "" {
			http.Error(w, "requestedFor needs a name", http.StatusBadRequest)
			return
		}
		by.For = in.RequestedFor
	}
	out, created, err := s.svc.Request(r.Context(), in.Wanted, by)
	if err != nil {
		failed(w, http.StatusInternalServerError, textRequest, "keeping a request", err)
		return
	}
	ctx, ok := s.told(w, r, by)
	if !ok {
		return
	}
	view, err := s.svc.RequestView(ctx, out)
	if err != nil {
		view = app.RequestView{Wanted: out}
	}
	code := http.StatusCreated
	if !created {
		code = http.StatusOK
	}
	writeJSON(w, code, s.svc.ConsoleViews(ctx, []app.RequestView{view}, by)[0])
}

// withdrawWanted takes back the caller's own ask of a request: it stays
// while anyone else still asks for it, and ends once nobody does and nothing
// was grabbed for it (app.Service.Withdraw). 404 for no such request, 409
// for one the caller did not ask for.
//
//	POST /api/wanted/{id}/withdraw   → {"ended": true|false}
func (s *Server) withdrawWanted(w http.ResponseWriter, r *http.Request) {
	out, err := s.svc.Withdraw(r.Context(), chi.URLParam(r, "id"), s.requester(r.Context()))
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
	case errors.Is(err, app.ErrNotAsker):
		http.Error(w, err.Error(), http.StatusConflict)
	case err != nil:
		failed(w, http.StatusInternalServerError, textDatabase, "taking back an ask", err)
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

// setRequester sets or corrects who asked for a request, by name, and where
// it came from (admin): for a request an admin script handed over on
// someone's behalf. The subject that made the request stays. 400 for a body
// that names nobody, 404 for no such request; who changed it is logged,
// never the name.
//
//	PUT /api/wanted/{id}/requester   {"name": "…", "via": "…"}
func (s *Server) setRequester(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body app.OnBehalf
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		http.Error(w, "invalid body: "+err.Error(), http.StatusBadRequest)
		return
	}
	out, err := s.svc.SetRequester(r.Context(), chi.URLParam(r, "id"), body, actorFrom(r.Context()))
	switch {
	case app.IsNoName(err):
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, err.Error(), http.StatusNotFound)
		return
	case err != nil:
		failed(w, http.StatusInternalServerError, textDatabase, "setting who asked for a request", err)
		return
	}
	view, err := s.svc.RequestView(r.Context(), out)
	if err != nil {
		view = app.RequestView{Wanted: out}
	}
	writeJSON(w, http.StatusOK, view)
}

// decideWanted approves or declines a request that follows a title (admin),
// as it was when the admin decided — from, in the body: awaiting (also when
// the body names none), declined or approved. An approved request's title is
// grabbed on its own as the search and grab policy allows; a declined one
// stays, saying so, and its follow ends. A request decided otherwise
// meanwhile answers 409, saying what it is now.
//
//	POST /api/wanted/{id}/approve   {"from": "awaiting"}
//	POST /api/wanted/{id}/decline   {"from": "awaiting"}
func (s *Server) decideWanted(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.requireAdmin(w, r) {
			return
		}
		var body struct {
			From string `json:"from"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil && !errors.Is(err, io.EOF) {
			http.Error(w, "invalid body: "+err.Error(), http.StatusBadRequest)
			return
		}
		switch body.From {
		case "", store.ApprovalAwaiting, store.ApprovalApproved, store.ApprovalDeclined:
		default:
			http.Error(w, `from must be "awaiting", "approved" or "declined"`, http.StatusBadRequest)
			return
		}
		out, err := s.svc.DecideRequest(r.Context(), chi.URLParam(r, "id"), approve, body.From, actorFrom(r.Context()))
		switch {
		case errors.Is(err, store.ErrNotFound):
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		case app.IsNoFollow(err):
			http.Error(w, err.Error(), http.StatusConflict)
			return
		case app.IsDecided(err):
			http.Error(w, err.Error()+" — reload to see it", http.StatusConflict)
			return
		case err != nil:
			failed(w, http.StatusInternalServerError, textRequest, "deciding a request", err)
			return
		}
		view, err := s.svc.RequestView(r.Context(), out)
		if err != nil {
			view = app.RequestView{Wanted: out}
		}
		writeJSON(w, http.StatusOK, view)
	}
}

// deleteWanted removes a request; the last one that follows a title ends its
// follow.
func (s *Server) deleteWanted(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	if err := s.svc.RemoveRequest(r.Context(), chi.URLParam(r, "id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			http.Error(w, err.Error(), http.StatusNotFound)
			return
		}
		failed(w, http.StatusInternalServerError, textDatabase, "removing a request", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) grabWanted(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	var body struct {
		Source string `json:"source"`
		// Client names a download client id; adapter is its older spelling.
		// Neither: route by what the source turns out to be.
		Client  string `json:"client"`
		Adapter string `json:"adapter"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil || strings.TrimSpace(body.Source) == "" {
		http.Error(w, "source is required", http.StatusBadRequest)
		return
	}
	client := body.Client
	if client == "" {
		client = body.Adapter
	}
	if err := s.svc.ApproveForGrab(r.Context(), chi.URLParam(r, "id"), actorFrom(r.Context())); err != nil {
		approveFailed(w, err)
		return
	}
	if err := s.svc.Grab(r.Context(), chi.URLParam(r, "id"), body.Source, client); err != nil {
		failed(w, http.StatusBadGateway, textGrab, "a source handed over for a request", err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "grabbed"})
}

// autograbWanted searches the search sources and grabs the best release.
func (s *Server) autograbWanted(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	if err := s.svc.ApproveForGrab(r.Context(), chi.URLParam(r, "id"), actorFrom(r.Context())); err != nil {
		approveFailed(w, err)
		return
	}
	if err := s.svc.AutoGrab(r.Context(), chi.URLParam(r, "id")); err != nil {
		failed(w, http.StatusBadGateway, textGrab, "the automatic grab of a request", err)
		return
	}
	writeJSON(w, 200, map[string]string{"status": "grabbing"})
}

func (s *Server) discover(w http.ResponseWriter, r *http.Request) {
	hits := s.svc.Discover(r.Context(), r.URL.Query().Get("q"), s.requester(r.Context()))
	if hits == nil {
		hits = []app.DiscoverHit{}
	}
	writeJSON(w, 200, hits)
}

// discoverMovie and discoverSeries are a title's page in the console's
// discover view (app.TitleDetails): TMDB's details of the title — kept for a
// while, so a page opened again asks TMDB nothing — and what acquire holds or
// wants of it, with whether this person may request it. Anyone signed in, as
// discover. A title TMDB does not know answers 404, TMDB not answering 502
// and no TMDB key 503, each saying so.
//
//	GET /api/discover/movie/{tmdbId}
//	GET /api/discover/tv/{tmdbId}
func (s *Server) discoverMovie(w http.ResponseWriter, r *http.Request) {
	s.titlePage(w, r, "movie")
}

func (s *Server) discoverSeries(w http.ResponseWriter, r *http.Request) {
	s.titlePage(w, r, "series")
}

func (s *Server) titlePage(w http.ResponseWriter, r *http.Request, kind string) {
	id, err := strconv.ParseInt(chi.URLParam(r, "tmdbId"), 10, 64)
	if err != nil || id <= 0 {
		http.Error(w, "a title's TMDB id is a positive number", http.StatusBadRequest)
		return
	}
	ctx := r.Context()
	by := s.requester(ctx)
	// who may request: the rule POST /api/wanted enforces (createWanted)
	mayRequest := by.Admin || hasRole(ctx, s.cfg.UserRole)
	page, err := s.svc.TitleDetails(ctx, kind, id, by, mayRequest)
	if err != nil {
		code, msg := titlePageError(err, kind, id)
		http.Error(w, msg, code)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// titlePageError is the status and the words of a title's page that could not
// be made. TMDB's own error is logged, never answered: a failed request's
// error can carry its address, and with it a v3 key.
func titlePageError(err error, kind string, id int64) (int, string) {
	what := kind + " " + strconv.FormatInt(id, 10)
	var he *tmdb.HTTPError
	switch {
	case errors.Is(err, app.ErrUnknownTitle):
		return http.StatusNotFound, "TMDB does not know " + what
	case errors.Is(err, app.ErrTMDBNoName):
		// TMDB answered, with a name that shows nothing: as good as no
		// title, and no try later changes it.
		return http.StatusNotFound, "TMDB names " + what + " with nothing to show"
	case errors.Is(err, app.ErrTMDBOff):
		return http.StatusServiceUnavailable, err.Error()
	case errors.As(err, &he):
		log.Printf("acquire: TMDB's details of %s: http %d", what, he.Status)
		return http.StatusBadGateway, "TMDB answered HTTP " + strconv.Itoa(he.Status) + " for " + what + "; try again in a while"
	}
	var ue *url.Error
	if errors.As(err, &ue) {
		err = ue.Err
	}
	log.Printf("acquire: TMDB's details of %s: %v", what, err)
	return http.StatusBadGateway, "TMDB did not answer for " + what + "; try again in a while"
}

// status returns the newest request for a tmdb id: status in the five words a
// request read in before it could follow a title (app.LegacyStatus), for a
// client that knows those alone, and state, detail and approval as it reads
// now.
func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	var tmdbID int64
	if v := r.URL.Query().Get("tmdbId"); v != "" {
		for _, c := range v {
			if c < '0' || c > '9' {
				tmdbID = 0
				break
			}
			tmdbID = tmdbID*10 + int64(c-'0')
		}
	}
	if tmdbID == 0 {
		writeJSON(w, 200, map[string]any{"status": ""})
		return
	}
	by := s.requester(r.Context())
	ctx, ok := s.told(w, r, by)
	if !ok {
		return
	}
	wnt, err := s.svc.RequestStatus(ctx, tmdbID)
	if err != nil {
		writeJSON(w, 200, map[string]any{"status": "", "state": ""})
		return
	}
	// as the list shows it
	wnt = s.svc.ToldView(ctx, wnt, by).SeenBy(by)
	// status stays in the words it had before a request could follow a
	// title, for a client that knows those alone; state is what the request
	// reads as now.
	out := map[string]any{"status": app.LegacyStatus(wnt), "state": wnt.Status, "detail": wnt.Detail,
		"approval": wnt.Approval, "id": wnt.ID}
	// the detail's code and values, where it is a movie's own text; another
	// system's text in it is an admin's alone
	if c := wnt.DetailCause(); c != nil {
		out["cause"] = c
	}
	writeJSON(w, 200, out)
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// simulateScore ranks hypothetical releases against a profile without touching
// an indexer or a download client. Scoring is pure, so this is the only way to
// prove on a LIVE pod what the ranker will actually do — the alternative is
// grabbing something to find out. Admin-only: it reveals the profile config.
//
// POST /api/score/simulate
//
//	{"profileId":"default",              // omitted -> the default profile
//	 "candidates":[{"title":"…","protocol":"usenet","sizeMb":7000,"seeders":0}]}
func (s *Server) simulateScore(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	var body struct {
		ProfileID  string              `json:"profileId"`
		Profile    *release.Profile    `json:"profile"`
		Candidates []release.Candidate `json:"candidates"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if len(body.Candidates) == 0 {
		http.Error(w, "candidates is required", http.StatusBadRequest)
		return
	}
	if len(body.Candidates) > 200 {
		http.Error(w, "at most 200 candidates", http.StatusBadRequest)
		return
	}

	// An inline profile lets an operator try a change before saving it;
	// otherwise use the stored one so this reports what would REALLY happen.
	var prof release.Profile
	var usedID string
	if body.Profile != nil {
		prof, usedID = *body.Profile, "(inline)"
	} else {
		prof, usedID = s.svc.ScoringProfile(r.Context(), body.ProfileID)
	}

	type scored struct {
		Title    string       `json:"title"`
		Score    int          `json:"score"`
		Rejected bool         `json:"rejected"`
		Reason   string       `json:"reason"`
		Reasons  []string     `json:"reasons"`
		Info     release.Info `json:"info"`
	}
	out := make([]scored, 0, len(body.Candidates))
	for _, c := range body.Candidates {
		v, in := release.Score(c, prof)
		out = append(out, scored{
			Title: c.Title, Score: v.Score, Rejected: v.Rejected,
			Reason: v.Summary(), Reasons: v.Reasons, Info: in,
		})
	}
	// Best first, rejections last — the same order the picker sees.
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Rejected != out[j].Rejected {
			return !out[i].Rejected
		}
		return out[i].Score > out[j].Score
	})
	writeJSON(w, 200, map[string]any{"profileId": usedID, "results": out})
}

// importIntent pulls tracked titles out of an incumbent automation service.
//
// An explicit operator action, NOT a boot backfill. A one-way data change on a
// startup path turns a data problem into an outage class: there is no version
// row to skip past, and the pod CrashLoopBackOffs with the fix unreachable.
// dryRun is the default so the first thing anyone does is look.
//
//	POST /api/import/intent
//	{"baseUrl":"http://series:8989","apiKey":"…","kind":"series","apply":false}
func (s *Server) importIntent(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	var body struct {
		BaseURL string `json:"baseUrl"`
		APIKey  string `json:"apiKey"`
		Kind    string `json:"kind"`
		Apply   bool   `json:"apply"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	if body.BaseURL == "" || (body.Kind != "series" && body.Kind != "movie") {
		http.Error(w, `baseUrl is required and kind must be "series" or "movie"`, http.StatusBadRequest)
		return
	}
	res, err := s.svc.ImportIntent(r.Context(), importer.Source{
		BaseURL: body.BaseURL, APIKey: body.APIKey, Kind: body.Kind,
	}, !body.Apply)
	if err != nil {
		failed(w, http.StatusBadGateway, textImport, "reading the titles of an incumbent service", err)
		return
	}
	writeJSON(w, 200, res)
}

// deriveInv turns tracked series into acquisition targets from TMDB.
//
//	POST /api/import/inventory  {"limit":10,"apply":false}
func (s *Server) deriveInv(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	var body struct {
		Limit int  `json:"limit"`
		Apply bool `json:"apply"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	res, err := s.svc.DeriveInventory(r.Context(), s.svc.TMDB(), body.Limit, !body.Apply)
	if err != nil {
		failed(w, http.StatusBadGateway, textImport, "deriving the inventory", err)
		return
	}
	writeJSON(w, 200, res)
}

// listSeries is the Series view: every tracked series with its acquisition
// progress. Counts are aggregated in one query rather than per series — 402
// rows makes an N+1 immediately visible.
func (s *Server) listSeries(w http.ResponseWriter, r *http.Request) {
	by := s.requester(r.Context())
	ctx, ok := s.told(w, r, by)
	if !ok {
		return
	}
	out, err := s.st.SeriesOverview(ctx)
	if err != nil {
		// the database's own words can name its user and address: they go
		// to the log, the client gets a fixed text
		failed(w, http.StatusInternalServerError, textDatabase, "the library's series", err)
		return
	}
	// the catalog's own words stay here too
	for i := range out {
		out[i].HoldingsError = app.HoldingsReasonSeenBy(out[i].HoldingsError, by.Admin)
	}
	writeJSON(w, 200, map[string]any{"series": out})
}

// listTitles is the library view's list: every tracked title, movies and
// series, with its counts and its one status, for anyone signed in.
//
//	GET /api/titles -> {"titles": [...]}
func (s *Server) listTitles(w http.ResponseWriter, r *http.Request) {
	ctx, ok := s.told(w, r, s.requester(r.Context()))
	if !ok {
		return
	}
	out, err := s.st.TitlesOverview(ctx)
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "the library's titles", err)
		return
	}
	writeJSON(w, 200, map[string]any{"titles": out})
}

// maxIDLength bounds an id a path names: a title's or a target's is a few dozen
// bytes (series:1396, series:1396:s02e005).
const maxIDLength = 256

// pathID is the {id} of a route, unescaped exactly once, the same way for the
// titles and the targets: the router matches on the escaped path when there
// is one (RawPath, set where the escaping is not the default one, as an
// escaped colon is), so its parameter is escaped then and plain otherwise —
// unescaping what is plain would unescape an id twice (series%253A1 would find
// series:1). false for what cannot be an id: an invalid escape, an empty id, a
// NUL or other control character, bytes that are not UTF-8, or one too long.
// The id reaches the database only as a bound parameter.
func pathID(r *http.Request) (string, bool) {
	id := chi.URLParam(r, "id")
	if r.URL.RawPath != "" {
		var err error
		if id, err = url.PathUnescape(id); err != nil {
			return "", false
		}
	}
	if id == "" || len(id) > maxIDLength || !utf8.ValidString(id) {
		return "", false
	}
	for _, c := range id {
		if unicode.IsControl(c) {
			return "", false
		}
	}
	return id, true
}

// getTitle is a tracked title's page, for anyone signed in: the title as the
// library lists it, a series' seasons, its targets — an episode or a movie
// each — with their statuses, last searches and downloads under way, the
// request there is, and the page discover has of it (TMDB's details of it,
// kept six hours; none for a title without a TMDB id, or while TMDB cannot be
// read: pageState says which). Who asked for the request, and each target's
// newest grabs, are an admin's to see. 404 for a title acquire does not track.
//
//	GET /api/titles/{id} -> {title, seasons, targets, request, page, pageState}
func (s *Server) getTitle(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	by := s.requester(ctx)
	mayRequest := by.Admin || hasRole(ctx, s.cfg.UserRole)
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "no such title", http.StatusNotFound)
		return
	}
	page, err := s.svc.TrackedTitleByID(ctx, id, by, mayRequest)
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "no such title", http.StatusNotFound)
	case err != nil:
		// only the database fails here: TMDB's own failure is the page's
		// pageState, not an error
		failed(w, http.StatusInternalServerError, textDatabase, "a tracked title's page", err)
	default:
		writeJSON(w, http.StatusOK, page)
	}
}

// calendar answers "what airs when" — a capability nothing in the stack has
// today, because until now no air date was persisted anywhere.
//
//	GET /api/calendar?days=14&back=7
func (s *Server) calendar(w http.ResponseWriter, r *http.Request) {
	days := intParam(r, "days", 14, 1, 90)
	back := intParam(r, "back", 7, 0, 90)
	now := time.Now()
	ctx, ok := s.told(w, r, s.requester(r.Context()))
	if !ok {
		return
	}
	out, err := s.st.Calendar(ctx, now.AddDate(0, 0, -back), now.AddDate(0, 0, days))
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "the calendar", err)
		return
	}
	writeJSON(w, 200, map[string]any{"episodes": out})
}

// missing is the backlog: monitored, aired, not held, of titles whose holdings
// acquire knows — with what is under way for each. Rows in search backoff are
// INCLUDED and flagged rather than hidden — a backlog view that omits
// everything currently failing is the least useful version of itself. It says
// how many titles' holdings are unknown, and why, since those titles are left
// out, and what grabs on its own: everything missing (search.autoGrab), or
// the new things (search.autoGrabNew, aired in the last newWithinDays days) —
// airDelayAfterAirstampMinutes after an episode airs when its air time is
// known (airTimes) or, streamed and dated to the day alone, after most of its
// country's streaming services put it out, where that hour is known;
// airDelayHours after its air date when not.
func (s *Server) missing(w http.ResponseWriter, r *http.Request) {
	by := s.requester(r.Context())
	ctx, ok := s.told(w, r, by)
	if !ok {
		return
	}
	out, err := s.svc.Missing(ctx, intParam(r, "limit", 500, 1, 5000))
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "the missing targets", err)
		return
	}
	out = app.MissingSeenBy(out, by)
	holdings, err := s.st.HoldingsSummary(ctx)
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "the holdings summary", err)
		return
	}
	// the catalog's own words stay on the server
	holdings.Reason = app.HoldingsReasonSeenBy(holdings.Reason, by.Admin)
	pol := s.svc.GrabPolicy(r.Context())
	writeJSON(w, 200, map[string]any{"missing": out, "holdings": holdings,
		"autoGrab": pol.AutoGrab, "autoGrabNew": pol.AutoGrabNew, "newWithinDays": pol.NewWithinDays, "airDelayHours": pol.AirDelayHours,
		"airTimes": pol.AirTimes, "airDelayAfterAirstampMinutes": pol.AirDelayAfterAirstampMinutes})
}

func (s *Server) counts(w http.ResponseWriter, r *http.Request) {
	ctx, ok := s.told(w, r, s.requester(r.Context()))
	if !ok {
		return
	}
	c, err := s.st.Counts(ctx)
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "the counts", err)
		return
	}
	writeJSON(w, 200, c)
}

// intParam reads a bounded integer query parameter, so a hand-typed URL cannot
// ask for a million rows.
func intParam(r *http.Request, name string, def, lo, hi int) int {
	v, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil {
		return def
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

// searchTarget runs a typed search for one tracked target.
//
// Distinct from /api/search, which is free text on purpose: a human typing a
// query wants what they typed. A TARGET has ids and coordinates, so it can be
// searched precisely — and must be, because the ranker has no title term and
// will score a different show quite happily.
func (s *Server) searchTarget(w http.ResponseWriter, r *http.Request) {
	if !hasRole(r.Context(), s.cfg.AdminRole) {
		http.Error(w, "forbidden: requires "+s.cfg.AdminRole, http.StatusForbidden)
		return
	}
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "no such target", http.StatusNotFound)
		return
	}
	out, err := s.svc.TargetSearch(r.Context(), id)
	if err != nil {
		failed(w, http.StatusBadGateway, textSearch, "a target's search", err)
		return
	}
	writeJSON(w, 200, out)
}

// history is the activity view. It reads the append-only table, which has no
// foreign key precisely so a record outlives the request it describes.
func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	out, err := s.svc.History(r.Context(), s.requester(r.Context()), intParam(r, "limit", 100, 1, 500))
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "the history", err)
		return
	}
	writeJSON(w, 200, map[string]any{"history": out})
}
