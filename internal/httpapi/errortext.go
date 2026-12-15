package httpapi

import (
	"log"
	"net/http"

	"github.com/laedeli/acquire/internal/app"
	"github.com/laedeli/acquire/internal/tmdb"
)

// The words a client gets when a failure's own text stays on the server. The
// text of an error from the database, the file system or another service can
// name a user, an address or a key, so it goes to the log (failed) and the
// client reads one of these, the same for everyone.
const (
	// textDatabase: a read or a write of acquire's own database failed.
	textDatabase = "database error"
	// textRequest: an action failed where the cause is the database, a
	// service acquire calls, or both.
	textRequest = "request failed"
	// textSearch: a search could not be made.
	textSearch = "search failed"
	// textGrab: a release could not be grabbed.
	textGrab = "grab failed"
	// textImport: what an import reads could not be read or kept.
	textImport = "import failed"
	// textToken: a bearer token that does not verify.
	textToken = "invalid token"
	// textCatalog is the reason every title of unknown holdings gives, in
	// place of the catalog's own text.
	textCatalog = "catalog unreachable"
)

// failed answers a failure with a fixed text and writes the error to the log,
// saying what was being done. The error is logged as tmdb.Quiet writes it,
// without the metadata key a call's address can carry; a key of another kind
// in an address (a search source's) is not scrubbed.
func failed(w http.ResponseWriter, code int, text, doing string, err error) {
	log.Printf("acquire: %s: %v", doing, tmdb.Quiet(err))
	http.Error(w, text, code)
}

// approveFailed answers an approval that failed before a grab: 409 with its
// own words when the request was decided meanwhile, else the database's.
func approveFailed(w http.ResponseWriter, err error) {
	if app.IsDecided(err) {
		http.Error(w, err.Error(), http.StatusConflict)
		return
	}
	failed(w, http.StatusInternalServerError, textDatabase, "approving a request for a grab", err)
}

// catalogReason is a title's reason for unknown holdings as a client reads it:
// none stays none, any other is textCatalog. The catalog's own text is
// logged where it is met (app.ReconcileHoldings) and never leaves the server.
func catalogReason(reason string) string {
	if reason == "" {
		return ""
	}
	return textCatalog
}
