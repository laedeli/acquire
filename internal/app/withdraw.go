package app

import (
	"context"
	"errors"
	"log"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// Taking back an ask (laedeli/acquire#16): a person who asked for a title
// takes back their own ask, from the apps or the console. The request stays
// while anyone else still asks for it; once nobody does and nothing was
// grabbed for it, it ends as an admin's removal ends it, and its follow
// with it. An admin sees who still asks; who took theirs back is logged by
// the request alone, never by name.

// WithdrawToast is what the apps say once an ask is taken back, and
// withdrawToastTitleMax the most of the title it names: a toast takes 120
// characters (19.3.5).
const WithdrawToast = "Took back your request for {title}"

const withdrawToastTitleMax = 120 - len("Took back your request for ")

// ErrNotAsker: a person took back an ask they did not make.
var ErrNotAsker = store.ErrNotAsker

// Withdrawal is what taking back an ask did: whether the request ended.
type Withdrawal struct {
	Ended bool `json:"ended"`
	Left  int  `json:"-"`
}

// Withdraw takes back by's ask of request id. ErrNotFound for no such
// request, ErrNotAsker where by does not ask for it.
func (s *Service) Withdraw(ctx context.Context, id string, by Requester) (Withdrawal, error) {
	if s.st == nil {
		return Withdrawal{}, ErrNoStore
	}
	w, err := s.st.GetWanted(ctx, id)
	if err != nil {
		return Withdrawal{}, err
	}
	out, err := s.st.WithdrawAsker(ctx, id, by.Sub)
	if err != nil {
		return Withdrawal{}, err
	}
	if out.Ended && w.TitleID != "" {
		if err := s.st.UnfollowTitle(ctx, w.TitleID); err != nil {
			log.Printf("acquire: request %s ended as its last asker took it back; its follow did not: %v", id, err)
		}
	}
	if out.Ended {
		log.Printf("acquire: request %s ended: its last asker took it back, and nothing was grabbed for it", id)
	} else {
		log.Printf("acquire: an asker took back request %s; %d still ask for it", id, out.Left)
	}
	s.notify()
	return Withdrawal{Ended: out.Ended, Left: out.Left}, nil
}

// AppsWithdrawn is what taking back an ask in the apps answers: the title,
// as TMDB names it, its state now, and whether the request ended.
type AppsWithdrawn struct {
	Kind  string `json:"kind"`
	TMDB  int64  `json:"tmdb"`
	Title string `json:"title"`
	State string `json:"state,omitempty"`
	Ended bool   `json:"ended"`
}

// AppsWithdraw takes back by's ask of the request for a title (Withdraw):
// ErrNotFound where there is none, ErrNotAsker where by did not ask for it.
func (s *Service) AppsWithdraw(ctx context.Context, kind string, tmdbID int64, by Requester) (AppsWithdrawn, error) {
	if kind = appsKind(kind); kind == "" {
		return AppsWithdrawn{}, ErrAppsKind
	}
	if s.st == nil {
		return AppsWithdrawn{}, ErrNoStore
	}
	w, err := s.st.FindRequestFor(ctx, tmdbID, mediaTypesOf(kind))
	if err != nil {
		return AppsWithdrawn{}, err
	}
	done, err := s.Withdraw(ctx, w.ID, by)
	if err != nil {
		return AppsWithdrawn{}, err
	}
	out := AppsWithdrawn{Kind: kind, TMDB: tmdbID, Ended: done.Ended, Title: neutralTitleYours}
	// What it is called is TMDB's, never the words the request was made with.
	switch d, err := s.tmdbNamed(ctx, kind, tmdbID); {
	case err == nil:
		out.Title = plainText(d.Title, withdrawToastTitleMax)
	case !errors.Is(err, ErrTMDBOff) && !errors.Is(err, ErrUnknownTitle) && !errors.Is(err, ErrTMDBNoName):
		log.Printf("acquire: TMDB's name of %s %d, for an ask taken back: %v", kind, tmdbID, tmdb.Quiet(err))
	}
	if !done.Ended {
		if v, _, ok := s.requestFor(ctx, kind, tmdbID); ok {
			out.State = stateOf(v)
		}
	}
	return out, nil
}
