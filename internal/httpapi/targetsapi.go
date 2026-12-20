package httpapi

import (
	"errors"
	"net/http"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/store"
)

// Grabs bound to targets, from the console's missing view, and the holdings
// reconcile. Every route is admin-only.

// maxTargetGrabs bounds one bulk request: the queue does them one at a time,
// each a typed search, and a source's daily allowance is the scarce resource.
const maxTargetGrabs = 200

// grabTargets queues a search and grab of the best release an automatic grab
// may take for each target named — one, or a whole selection — done one at a
// time by acquire's grab worker. A target that is held or has a grab under
// way is skipped. The targets' rows say what became of each.
//
//	POST /api/targets/grab   {"targetIds":["series:1396:s02e005", …]}
func (s *Server) grabTargets(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		TargetIDs []string `json:"targetIds"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	switch {
	case len(body.TargetIDs) == 0:
		http.Error(w, "targetIds is required", http.StatusBadRequest)
		return
	case len(body.TargetIDs) > maxTargetGrabs:
		http.Error(w, "at most 200 targets at once", http.StatusBadRequest)
		return
	}
	queued, by, err := s.svc.RequestTargetGrabsWhy(r.Context(), body.TargetIDs)
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "queuing the grabs of targets", err)
		return
	}
	// skipped counts distinct ids left out; skippedBy says why, and sums to it.
	writeJSON(w, http.StatusAccepted, map[string]any{"queued": queued, "skipped": by.Total(), "skippedBy": by})
}

// pickTarget grabs one release picked among a target's typed search results
// (GET /api/targets/{id}/search), sending back its release reference. The
// grab is bound to every wanted target the release covers: a file of several
// episodes, or a season pack, covers more than the one it was found for.
//
// With "replace": true the release replaces the file the library holds of a
// held target instead (app.ReplaceTargetCandidate): grabbed as any grab, its
// target held all the while, its download handed to the catalog's
// replaceSource for the item held — which keeps the title's id, and with it
// everyone's progress and ratings. A target that is not held, a replacement
// that is not set up, and one while another is under way are refused (409),
// saying why. GET /api/targets/{id} follows it.
//
//	POST /api/targets/{id}/pick   {candidate}
//	POST /api/targets/{id}/pick   {"replace": true, …candidate}
func (s *Server) pickTarget(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		app.Candidate
		Replace bool `json:"replace"`
	}
	if !decodeBody(w, r, &body) {
		return
	}
	c := body.Candidate
	if c.Source == "" && c.Release == "" {
		http.Error(w, "release or source is required", http.StatusBadRequest)
		return
	}
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "no such target", http.StatusNotFound)
		return
	}
	pick := s.svc.GrabTargetCandidate
	if body.Replace {
		pick = s.svc.ReplaceTargetCandidate
	}
	g, err := pick(r.Context(), id, c)
	var ng *store.NotGrabbableError
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, map[string]any{"status": "grabbed", "grab": g})
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "no such target", http.StatusNotFound)
	case errors.As(err, &ng):
		http.Error(w, err.Error(), http.StatusConflict)
	default:
		failed(w, http.StatusBadGateway, textGrab, "a release picked for a target", err)
	}
}

// maxTargetGrabsShown is how many of a target's grabs its read shows.
const maxTargetGrabsShown = 10

// getTarget reads one target with its newest grabs — those that brought its
// file and those that replace it, the newest first —, each with its state and
// detail and what became of its file: how an admin follows a replacement
// (pick with replace) to its end.
//
//	GET /api/targets/{id}   {target, grabs: [{…grab, files: [{state, path, itemId, detail}]}]}
func (s *Server) getTarget(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	id, ok := pathID(r)
	if !ok {
		http.Error(w, "no such target", http.StatusNotFound)
		return
	}
	t, err := s.st.GetTarget(r.Context(), id)
	switch {
	case errors.Is(err, store.ErrNotFound):
		http.Error(w, "no such target", http.StatusNotFound)
		return
	case err != nil:
		failed(w, http.StatusInternalServerError, textDatabase, "a target", err)
		return
	}
	grabs, err := s.st.GrabsOf(r.Context(), id, maxTargetGrabsShown)
	if err != nil {
		failed(w, http.StatusInternalServerError, textDatabase, "a target's grabs", err)
		return
	}
	type file struct {
		State  string `json:"state"`
		Path   string `json:"path"`
		ItemID string `json:"itemId,omitempty"`
		Detail string `json:"detail"`
	}
	type grab struct {
		store.TargetGrab
		Files []file `json:"files"`
	}
	out := make([]grab, 0, len(grabs))
	for _, g := range grabs {
		files, err := s.st.GrabFiles(r.Context(), g.ID)
		if err != nil {
			failed(w, http.StatusInternalServerError, textDatabase, "the files of a grab", err)
			return
		}
		row := grab{TargetGrab: g, Files: []file{}}
		for _, f := range files {
			if f.TargetID == id {
				row.Files = append(row.Files, file{State: f.State, Path: f.Path, ItemID: f.ItemID, Detail: f.Detail})
			}
		}
		out = append(out, row)
	}
	writeJSON(w, http.StatusOK, map[string]any{"target": t, "grabs": out})
}

// reconcileHoldings asks katalog-api now what the library holds of every
// tracked title, as the holdings-reconcile schedule does. It runs in the
// background; the missing view follows.
//
//	POST /api/holdings/reconcile
func (s *Server) reconcileHoldings(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	s.svc.RequestReconcile()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "reconciling"})
}
