package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// The routes behind what acquire adds to the apps (contributions.go). Only
// portal-api calls them, for one person, with a pass (pass.go) — never the
// person's token —, and maps each answer as the contribution's show says.
// So each answers acquire's own JSON, in its own words; who the person is,
// and whether they are an admin, is what the pass names. Who asked for a
// request, by name, is an admin's to see alone, as in the console.
//
//	GET  /api/apps/find?q=                   the group in search
//	GET  /api/apps/library/{kind}/{tmdb}     the two sections on a library title's page
//	GET  /api/apps/discover/{list}           a row of the discover page: trending, new, soon
//	GET  /api/apps/requests                  the requests page
//	POST /api/apps/requests                  the action request: {"kind": …, "tmdb": …}
//	GET  /api/apps/titles/{kind}/{tmdb}      one title's page
//	GET  /api/apps/pictures/{name}           a poster

// appsAskBody is the most a request's body holds.
const appsAskBody = 4 << 10

// appsRequester is who a call is for, as its pass names them: their subject,
// and whether they are an admin. A pass names no name.
func appsRequester(ctx context.Context) app.Requester {
	p := passFrom(ctx)
	return app.Requester{Sub: p.Subject, Admin: p.Role == "admin"}
}

// titleOf is the kind and TMDB id a route names: 404 for a kind acquire has
// no page of, 400 for an id that is no positive whole number.
func titleOf(w http.ResponseWriter, r *http.Request) (string, int64, bool) {
	kind := chi.URLParam(r, "kind")
	if kind != "movie" && kind != "series" {
		http.Error(w, "a title is a movie or a series", http.StatusNotFound)
		return "", 0, false
	}
	id, err := strconv.ParseInt(chi.URLParam(r, "tmdb"), 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != chi.URLParam(r, "tmdb") {
		http.Error(w, app.ErrNotATitle, http.StatusBadRequest)
		return "", 0, false
	}
	return kind, id, true
}

// appsTitleError is the status and the words of a title's page for the apps
// that could not be made: the status is the console's (titlePageError, which
// also logs the source's own error), the words one of app.ErrorWords, none
// naming the source.
func appsTitleError(err error, kind string, id int64) (int, string) {
	code, _ := titlePageError(err, kind, id)
	switch {
	case errors.Is(err, app.ErrUnknownTitle):
		return code, app.ErrTitleUnknown
	case errors.Is(err, app.ErrTMDBNoName):
		return code, app.ErrTitleNoName
	case errors.Is(err, app.ErrTMDBOff):
		return code, app.ErrSourceOff
	}
	return code, app.ErrSourceDown
}

// appsError answers a read or an action that could not be made, as a title's
// page in the console does (titlePageError) but in the words of
// app.ErrorWords: the source's own error is logged, never answered; one of
// acquire's own database is a 500 that says so.
func appsError(w http.ResponseWriter, err error, kind string, id int64) {
	switch {
	case errors.Is(err, app.ErrAppsKind):
		http.Error(w, err.Error(), http.StatusBadRequest)
	case errors.Is(err, app.ErrAppsHeld), errors.Is(err, app.ErrAppsDeclined):
		http.Error(w, err.Error(), http.StatusConflict)
	case errors.Is(err, app.ErrNoStore):
		http.Error(w, err.Error(), http.StatusServiceUnavailable)
	case errors.Is(err, app.ErrRequestNotKept):
		// acquire's own database, not TMDB: said so, and logged so.
		log.Printf("acquire: a request from the apps for %s %d: %v", kind, id, tmdb.Quiet(err))
		http.Error(w, app.ErrRequestNotKept.Error(), http.StatusInternalServerError)
	default:
		code, msg := appsTitleError(err, kind, id)
		http.Error(w, msg, code)
	}
}

// appsFind is the group in search: the titles TMDB finds for the words
// typed, from the second character on, each with its state.
//
//	GET /api/apps/find?q=…   {"titles": [{kind, tmdb, title, year, line, poster, state, held, libraryId}]}
func (s *Server) appsFind(w http.ResponseWriter, r *http.Request) {
	titles, err := s.svc.AppsFind(r.Context(), r.URL.Query().Get("q"))
	if err != nil {
		log.Printf("acquire: TMDB's search for the apps: %v", tmdb.Quiet(err))
		http.Error(w, app.ErrSourceDown, http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"titles": titles})
}

// appsLibrary is what acquire says on a library title's page: the request
// there is for it — its state, whether this person asked for it, who did for
// an admin, and when — and the titles alike, each with its state.
//
//	GET /api/apps/library/{kind}/{tmdb}   {kind, tmdb, requested, mine, askedBy, askedAt, similar: [...]}
func (s *Server) appsLibrary(w http.ResponseWriter, r *http.Request) {
	kind, id, ok := titleOf(w, r)
	if !ok {
		return
	}
	out, err := s.svc.AppsLibrary(r.Context(), kind, id, appsRequester(r.Context()))
	if err != nil {
		appsError(w, err, kind, id)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// appsDiscover is one row of the discover page: TMDB's trending titles of
// the week, the movies new in cinemas, or those coming soon.
//
//	GET /api/apps/discover/{trending|new|soon}   {"titles": [...]}
func (s *Server) appsDiscover(w http.ResponseWriter, r *http.Request) {
	list := chi.URLParam(r, "list")
	titles, err := s.svc.AppsDiscover(r.Context(), list)
	switch {
	case errors.Is(err, app.ErrUnknownList):
		http.Error(w, "no such list: trending, new or soon", http.StatusNotFound)
		return
	case err != nil:
		log.Printf("acquire: TMDB's list %s for the apps: %v", list, tmdb.Quiet(err))
		http.Error(w, app.ErrSourceDown, http.StatusBadGateway)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"titles": titles})
}

// appsRequests is the requests page: the requests this person asked for,
// newest first, each with its state and when they asked; an admin's are
// everyone's, with who asked for each.
//
//	GET /api/apps/requests   {"requests": [{…title, askedBy, askedAt}]}
func (s *Server) appsRequests(w http.ResponseWriter, r *http.Request) {
	out, err := s.svc.AppsRequests(r.Context(), appsRequester(r.Context()))
	if err != nil {
		log.Printf("acquire: the requests for the apps: %v", err)
		http.Error(w, "the requests could not be read", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"requests": out})
}

// appsAsk is the action request: it asks for a title for this person, as
// the console's request does — what it is called is TMDB's —, and answers
// it with its state. 201 for a new request, 200 for one asked for before;
// 409 for a title the library holds, or one an admin declined.
//
//	POST /api/apps/requests   {"kind": "movie"|"series", "tmdb": 45745}
func (s *Server) appsAsk(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
		TMDB int64  `json:"tmdb"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, appsAskBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || in.TMDB <= 0 || (in.Kind != "movie" && in.Kind != "series") {
		http.Error(w, app.ErrNotATitle, http.StatusBadRequest)
		return
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		http.Error(w, "a request is one object", http.StatusBadRequest)
		return
	}
	out, err := s.svc.AppsAsk(r.Context(), in.Kind, in.TMDB, appsRequester(r.Context()))
	if err != nil {
		appsError(w, err, in.Kind, in.TMDB)
		return
	}
	code := http.StatusOK
	if out.Created {
		code = http.StatusCreated
	}
	writeJSON(w, code, out)
}

// appsWithdraw takes back this person's ask of a title (app.AppsWithdraw):
// 404 where there is no request for it, 409 where they did not ask for it.
//
//	POST /api/apps/requests/withdraw   {"kind": "movie" or "series", "tmdb": …}
func (s *Server) appsWithdraw(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Kind string `json:"kind"`
		TMDB int64  `json:"tmdb"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, appsAskBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil || in.TMDB <= 0 || (in.Kind != "movie" && in.Kind != "series") {
		http.Error(w, app.ErrNotATitle, http.StatusBadRequest)
		return
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		http.Error(w, "a request is one object", http.StatusBadRequest)
		return
	}
	out, err := s.svc.AppsWithdraw(r.Context(), in.Kind, in.TMDB, appsRequester(r.Context()))
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "nobody asked for this title", http.StatusNotFound)
	case errors.Is(err, app.ErrNotAsker):
		http.Error(w, "you did not ask for this title", http.StatusConflict)
	case err != nil:
		log.Printf("acquire: an ask taken back in the apps, of %s %d: %v", in.Kind, in.TMDB, err)
		http.Error(w, "the request could not be changed; try again in a while", http.StatusInternalServerError)
	default:
		writeJSON(w, http.StatusOK, out)
	}
}

// appsTitle is one title's page: what TMDB says of it, its state, whether
// this person may ask for it, the request there is — who asked for an admin,
// and when — and the titles alike.
//
//	GET /api/apps/titles/{kind}/{tmdb}
func (s *Server) appsTitle(w http.ResponseWriter, r *http.Request) {
	kind, id, ok := titleOf(w, r)
	if !ok {
		return
	}
	out, err := s.svc.AppsTitleDetail(r.Context(), kind, id, appsRequester(r.Context()))
	if err != nil {
		appsError(w, err, kind, id)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// appsPicture is a poster the answers name (app.AppsPictures): TMDB's, a
// JPEG, PNG or WebP of 2 MiB at the most, as portal-api passes one on. 404
// for a name that is none, or a poster TMDB has not.
//
//	GET /api/apps/pictures/{name}
func (s *Server) appsPicture(w http.ResponseWriter, r *http.Request) {
	name := chi.URLParam(r, "name")
	body, kind, err := s.svc.AppsPicture(r.Context(), name)
	switch {
	case errors.Is(err, tmdb.ErrNoPicture):
		http.NotFound(w, r)
		return
	case err != nil:
		log.Printf("acquire: a poster for the apps: %v", err)
		http.Error(w, app.ErrSourceDown, http.StatusBadGateway)
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(body)
}
