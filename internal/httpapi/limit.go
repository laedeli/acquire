package httpapi

// What a signed-in person may be told of the catalog, from their token's
// claims libraries and max_rating, read as the player reads them. A token
// without a claim limits nothing. A claim that is not what the realm puts
// there counts as the strictest value, so a claim gone wrong shows less,
// never more: libraries that are not a list of at least one library id let no
// library through, and a max_rating that is no whole number of years caps at
// 0.

import (
	"context"
	"encoding/json"
	"math"
	"math/big"
	"net/http"
	"regexp"

	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/sse"
	"github.com/laedeli/acquire/internal/store"
)

// libraryID is a library's id as the catalog gives it.
var libraryID = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// limitOf is the limit a token's claims give its person; nil for none.
func limitOf(claims map[string]json.RawMessage) *katalog.Limit {
	var l katalog.Limit
	limited := false
	if raw, ok := claims["libraries"]; ok {
		l.Libraries, limited = libraryIDs(raw), true
	}
	if raw, ok := claims["max_rating"]; ok {
		age := wholeYears(raw)
		l.MaxRating, limited = &age, true
	}
	if !limited {
		return nil
	}
	return &l
}

// libraryIDs reads a list of library ids, at least one; anything else is no
// library (empty, never nil).
func libraryIDs(raw json.RawMessage) []string {
	var ids []string
	// A null in the list reads as "", which is no library's id.
	if json.Unmarshal(raw, &ids) != nil || len(ids) == 0 {
		return []string{}
	}
	for _, id := range ids {
		if !libraryID.MatchString(id) {
			return []string{}
		}
	}
	return ids
}

// wholeYears reads an age: a number without a fraction, 0 or more, up to
// math.MaxInt32, read from its text exactly; anything else is 0.
func wholeYears(raw json.RawMessage) int {
	var n json.Number
	if len(raw) == 0 || raw[0] == '"' || json.Unmarshal(raw, &n) != nil {
		return 0
	}
	v, ok := new(big.Rat).SetString(n.String())
	if !ok || !v.IsInt() || v.Sign() < 0 || v.Num().Cmp(big.NewInt(math.MaxInt32)) > 0 {
		return 0
	}
	return int(v.Num().Int64())
}

func limitFrom(ctx context.Context) *katalog.Limit {
	l, _ := ctx.Value(limitKey).(*katalog.Limit)
	return l
}

// keepsLimit keeps, of every call made with a person's own token, their limit
// or that they have none (app.Service.KeepLimit): the "ready" notices are
// sent when they are not calling.
func (s *Server) keepsLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.svc != nil {
			s.svc.KeepLimit(r.Context(), s.requester(r.Context()))
		}
		next.ServeHTTP(w, r)
	})
}

// events streams the live events. A limited person is sent no download of a
// title they may not be told the library holds; the "changed" ping names
// nothing. A stream keeps the limit it started with — a limit or none —, so
// it ends when its token expires and the client connects again with a new
// one; an admin's has no limit to change.
func (s *Server) events(w http.ResponseWriter, r *http.Request) {
	by := s.requester(r.Context())
	if expires := timesFrom(r.Context()).expires; !by.Admin && !expires.IsZero() {
		ctx, cancel := context.WithDeadline(r.Context(), expires)
		defer cancel()
		r = r.WithContext(ctx)
	}
	if by.Limit == nil {
		s.br.Handler(w, r)
		return
	}
	s.br.Serve(w, r, func(ev sse.Event) bool {
		if ev.Data == nil {
			return true
		}
		// An event with data that is not known here is not sent.
		d, ok := ev.Data.(store.Download)
		return ok && s.svc.ShowsDownload(r.Context(), d, by)
	})
}
