package app

import (
	"context"
	"errors"
	"log"
	"sort"
	"sync"
	"time"

	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// A title's page.
//
// A discovery hit opens a page of its own in the console: what TMDB says of
// the title, and what acquire holds or wants of it — the request there is,
// what the library holds of it as acquire's targets say, and whether this
// person may request it, by the rule the discovery card's request button
// follows. TMDB is asked once per title in detailsTTL; acquire's own state is
// read anew on every visit.

// detailsTTL is how long TMDB's details of a title are kept: a page opened
// again, by anyone, spends nothing of TMDB's budget meanwhile. detailsKept is
// how many titles are kept at the most.
const (
	detailsTTL  = 6 * time.Hour
	detailsKept = 500
)

var (
	// ErrTMDBOff: acquire has no TMDB key, so it has no details of any title.
	ErrTMDBOff = errors.New("TMDB is not configured: set TMDB_API_KEY for discovery and a title's details")
	// ErrUnknownTitle: TMDB does not know the title.
	ErrUnknownTitle = errors.New("TMDB does not know this title")
)

// TitlePage is a title as its page shows it: TMDB's details (seasons in
// place of TMDB's, with acquire's state of each), whether the library holds
// it as the discovery card asks the catalog, whether this person may
// request it, the request there is, and what acquire tracks of it.
type TitlePage struct {
	tmdb.Details
	Seasons []PageSeason `json:"seasons,omitempty"`
	// InLibrary and LibraryState are the catalog's answer, as a discovery
	// hit carries it: in-library, not-in-library or unknown.
	InLibrary    bool   `json:"inLibrary"`
	LibraryState string `json:"libraryState"`
	// CanRequest is the discovery card's rule: someone who may request
	// (the user role, or an admin) and a title the library does not hold.
	CanRequest bool         `json:"canRequest"`
	Request    *PageRequest `json:"request"`
	Acquire    TitleState   `json:"acquire"`
}

// PageSeason is one season of a series' page: TMDB's, and what acquire
// tracks of it (nil: nothing — specials, a season TMDB added since the last
// read, or a series acquire does not track).
type PageSeason struct {
	tmdb.SeasonInfo
	Special bool             `json:"special,omitempty"`
	Acquire *store.TitlePart `json:"acquire"`
	// Status is the season's one status, the library's rule told of the
	// season (store.LibraryStatus). None for the specials and for a series
	// acquire does not track.
	Status string `json:"status,omitempty"`
}

// PageRequest is the request there is for a title, as the requests view
// reads it now: its status (awaiting, following, waiting, pending,
// downloading, packaging, fulfilled, failed, declined), its detail, the
// admin's word on it, whether this person asked for it, and — for an admin
// alone (RequestView.SeenBy) — who asked for it by name and where it came
// from.
type PageRequest struct {
	ID          string    `json:"id"`
	Status      string    `json:"status"`
	Detail      string    `json:"detail"`
	Approval    string    `json:"approval,omitempty"`
	RequestedAt time.Time `json:"requestedAt"`
	Mine        bool      `json:"mine"`
	// "" for none, and for anyone who is not an admin.
	RequestedByName string `json:"requestedByName,omitempty"`
	RequestedVia    string `json:"requestedVia,omitempty"`
	// The typed fields the requests list's details read (RequestView), the
	// same values: who approved it and why it waits, how far acquire is
	// with the title, and what the policy says of the grab and the search.
	DecidedBy     string             `json:"decidedBy,omitempty"`
	RuleName      string             `json:"ruleName,omitempty"`
	Wait          *store.Wait        `json:"wait,omitempty"`
	Cause         *store.TargetCause `json:"cause,omitempty"`
	Progress      *store.Progress    `json:"progress,omitempty"`
	AutoGrab      *bool              `json:"autoGrab,omitempty"`
	ExactAirTimes bool               `json:"exactAirTimes,omitempty"`
	SearchedFrom  *time.Time         `json:"searchedFrom,omitempty"`
	SearchAhead   bool               `json:"searchAhead,omitempty"`
}

// TitleState is what acquire tracks of a title. Tracked is false for one it
// has no record of: nothing else is said then. Of one it tracks: whether it
// is monitored and followed (a request follows it), whether acquire knows
// what the library holds of it, whether nothing of it is grabbed until an
// admin approves a request; the totals of its targets over its seasons
// (store.TitlePart), the next episode to air, and a movie's target.
type TitleState struct {
	Tracked bool   `json:"tracked"`
	TitleID string `json:"titleId,omitempty"`
	// Status is the title's one status, the library's (store.LibraryStatus,
	// the same as its row of the library's list); none for a title acquire
	// does not track and where its records could not be read.
	Status          string             `json:"status,omitempty"`
	Monitored       bool               `json:"monitored"`
	Followed        bool               `json:"followed"`
	HoldingsKnown   bool               `json:"holdingsKnown"`
	HeldForApproval bool               `json:"heldForApproval,omitempty"`
	Episodes        int                `json:"episodes"`
	Held            int                `json:"held"`
	Playable        int                `json:"playable"`
	OnTheWay        int                `json:"onTheWay"`
	Missing         int                `json:"missing"`
	Failed          int                `json:"failed"`
	Unaired         int                `json:"unaired"`
	Next            *store.NextEpisode `json:"next,omitempty"`
	Movie           *MovieState        `json:"movie,omitempty"`
	// Error says acquire's own records could not be read; the rest is
	// unknown then.
	Error string `json:"error,omitempty"`
}

// MovieState is a tracked movie's one target: its state (wanted, grabbed,
// downloaded, waiting, held, failed), whether the library plays it, and when
// and how it comes out as TMDB dates it.
type MovieState struct {
	State          string     `json:"state"`
	Playable       bool       `json:"playable"`
	ReleasePending bool       `json:"releasePending,omitempty"`
	ReleaseKind    string     `json:"releaseKind,omitempty"`
	AirDate        *time.Time `json:"airDate,omitempty"`
}

// TitleDetails is a title's page: kind is movie or series, by is who asks,
// mayRequest whether their role may request.
func (s *Service) TitleDetails(ctx context.Context, kind string, tmdbID int64, by Requester, mayRequest bool) (TitlePage, error) {
	d, err := s.tmdbDetails(ctx, kind, tmdbID)
	if err != nil {
		return TitlePage{}, err
	}
	page := TitlePage{Details: d}
	page.Details.Seasons = nil

	avail := katalog.AvailabilityUnknown
	if s.kc != nil {
		a, err := s.kc.InLibraryFor(ctx, d.Title, by.Limit)
		if err != nil {
			log.Printf("acquire: library check unavailable for a title's page: %v", err)
		}
		avail = a
	}
	page.InLibrary, page.LibraryState = avail == katalog.InLibraryYes, avail.String()
	page.CanRequest = mayRequest && !page.InLibrary

	var parts map[int]*store.TitlePart
	var statuses seasonStatuses
	if s.st != nil {
		// what acquire tracks, as by may be told it
		told, err := s.Told(ctx, by)
		if err != nil {
			return TitlePage{}, err
		}
		page.Request = s.pageRequest(told, kind, tmdbID, by)
		page.Acquire, parts, statuses = s.titleState(told, kind, tmdbID)
	}
	page.Seasons = pageSeasons(d.Seasons, parts, statuses, s.now())
	return page, nil
}

// tmdbDetails is TMDB's details of a title, from the cache while they are
// younger than detailsTTL. An error is not kept: the next visit asks again.
func (s *Service) tmdbDetails(ctx context.Context, kind string, tmdbID int64) (tmdb.Details, error) {
	if !s.tm.Enabled() {
		return tmdb.Details{}, ErrTMDBOff
	}
	key := kind + ":" + itoa(int(tmdbID))
	if d, ok := s.details.get(key, s.now()); ok {
		return d, nil
	}
	var d tmdb.Details
	var err error
	if kind == "series" {
		d, err = s.tm.SeriesDetails(ctx, tmdbID)
	} else {
		d, err = s.tm.MovieDetails(ctx, tmdbID)
	}
	var he *tmdb.HTTPError
	switch {
	case errors.As(err, &he) && he.NotFound():
		return tmdb.Details{}, ErrUnknownTitle
	case err != nil:
		return tmdb.Details{}, err
	}
	s.details.put(key, d, s.now())
	return d, nil
}

// pageRequest is the request there is for the title, as it reads now; nil
// when there is none, or it cannot be read.
func (s *Service) pageRequest(ctx context.Context, kind string, tmdbID int64, by Requester) *PageRequest {
	w, err := s.st.FindRequestFor(ctx, tmdbID, mediaTypesOf(kind))
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			log.Printf("acquire: the request for %s %d: %v", kind, tmdbID, err)
		}
		return nil
	}
	v, err := s.RequestView(ctx, w)
	if err != nil {
		log.Printf("acquire: the request %s as it reads now: %v", w.ID, err)
	}
	v = s.nameLibraries(ctx, s.toldViews(ctx, []RequestView{v}, by), by)[0]
	return pageRequestOf(v.SeenBy(by), by)
}

// pageRequestOf is a request as seen by by (RequestView.SeenBy already
// applied), as a title's page carries it.
func pageRequestOf(v RequestView, by Requester) *PageRequest {
	// who decided is an admin's account id, an admin's to see; a rule's
	// approval (RuleDecider and its id) is everyone's
	decidedBy := v.IdsSeenBy(by).DecidedBy
	return &PageRequest{ID: v.ID, Status: v.Status, Detail: v.Detail, Approval: v.Approval, RequestedAt: v.RequestedAt,
		Mine: by.Sub != "" && v.RequestedBy == by.Sub, RequestedByName: v.RequestedByName, RequestedVia: v.RequestedVia,
		DecidedBy: decidedBy, RuleName: v.RuleName, Wait: v.Wait, Cause: v.Cause, Progress: v.Progress, AutoGrab: v.AutoGrab,
		ExactAirTimes: v.ExactAirTimes, SearchedFrom: v.SearchedFrom, SearchAhead: v.SearchAhead}
}

// seasonStatuses are the statuses of a tracked series' seasons, each told by
// store.LibraryStatus: those acquire has read, and the one of a season it has
// not. The zero value is a series acquire does not track: no status.
type seasonStatuses struct {
	read   map[int]string
	unread string
}

// of is the status of season n.
func (s seasonStatuses) of(n int) string {
	if st, ok := s.read[n]; ok {
		return st
	}
	return s.unread
}

// titleState is what acquire tracks of the title, with its targets season by
// season (a movie's under season -1), and the statuses of the title and of its
// seasons: the library's rule over the same rows the library's list and a
// tracked title's page read.
func (s *Service) titleState(ctx context.Context, kind string, tmdbID int64) (TitleState, map[int]*store.TitlePart, seasonStatuses) {
	title, err := s.st.TitleByIdentity(ctx, kind, tmdbID, 0, "")
	if errors.Is(err, store.ErrNotFound) {
		return TitleState{}, nil, seasonStatuses{}
	}
	fail := func(err error) (TitleState, map[int]*store.TitlePart, seasonStatuses) {
		log.Printf("acquire: what acquire tracks of %s %d: %v", kind, tmdbID, err)
		// The cause is in the log; the page only says that it happened.
		return TitleState{Error: "acquire's own records of it could not be read"}, nil, seasonStatuses{}
	}
	if err != nil {
		return fail(err)
	}
	st := TitleState{Tracked: true, TitleID: title.ID, Monitored: title.Monitored, Followed: title.Followed(),
		HoldingsKnown: title.HoldingsKnown(), HeldForApproval: title.HeldForApproval()}
	list, err := s.st.TitleParts(ctx, title.ID)
	if err != nil {
		return fail(err)
	}
	parts := map[int]*store.TitlePart{}
	for i := range list {
		p := &list[i]
		n := -1
		if p.Season != nil {
			n = *p.Season
		}
		parts[n] = p
		st.Episodes += p.Targets
		st.Held += p.Held
		st.Playable += p.Playable
		st.OnTheWay += p.OnTheWay
		st.Missing += p.Missing
		st.Failed += p.Failed
		st.Unaired += p.Unaired
	}
	progress, err := s.st.TitleProgress(ctx, []string{title.ID})
	if err != nil {
		return fail(err)
	}
	if p, ok := progress[title.ID]; ok {
		pol := s.grabPolicy(ctx)
		st.Next = withSearchedFrom(p.Next, autoGrabsFor(title, pol), pol, s.now())
		if t := p.Movie; t != nil {
			st.Movie = &MovieState{State: t.State, Playable: t.HeldPlayable, ReleasePending: t.ReleasePending,
				ReleaseKind: t.ReleaseKind, AirDate: t.AirDate}
		}
	}
	row, err := s.st.TitleRowByID(ctx, title.ID)
	if err != nil {
		return fail(err)
	}
	st.Status = row.Status
	var statuses seasonStatuses
	if kind == "series" {
		seasons, err := s.st.TitleSeasons(ctx, title.ID)
		if err != nil {
			return fail(err)
		}
		// a season acquire has read none of is a title's with no targets
		statuses = seasonStatuses{read: map[int]string{}, unread: store.LibraryStatus(store.TitleRow{Monitored: title.Monitored})}
		for _, r := range seasons {
			statuses.read[r.Season] = r.Status
		}
	}
	return st, parts, statuses
}

// pageSeasons are a series' seasons as its page lists them, each with what
// acquire tracks of it. Specials (season 0) are listed only once some of
// them aired: acquire never tracks them (tmdb.SeriesInventory), so they are
// TMDB's alone, and have no status.
func pageSeasons(seasons []tmdb.SeasonInfo, parts map[int]*store.TitlePart, statuses seasonStatuses, now time.Time) []PageSeason {
	today := now.UTC().Format("2006-01-02")
	out := []PageSeason{}
	for _, si := range seasons {
		if si.Number == 0 && (si.EpisodeCount == 0 || si.AirDate == "" || si.AirDate > today) {
			continue
		}
		ps := PageSeason{SeasonInfo: si, Special: si.Number == 0, Acquire: parts[si.Number]}
		if !ps.Special {
			ps.Status = statuses.of(si.Number)
		}
		out = append(out, ps)
	}
	sort.SliceStable(out, func(i, j int) bool {
		// specials last, as a season of their own
		if out[i].Special != out[j].Special {
			return !out[i].Special
		}
		return out[i].Number < out[j].Number
	})
	return out
}

// detailsCache keeps TMDB's details of titles for detailsTTL, detailsKept
// of them at the most. Its zero value is ready.
type detailsCache struct {
	mu sync.Mutex
	m  map[string]detailsEntry
}

type detailsEntry struct {
	at time.Time
	d  tmdb.Details
}

func (c *detailsCache) get(key string, now time.Time) (tmdb.Details, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	e, ok := c.m[key]
	if !ok || now.Sub(e.at) >= detailsTTL || now.Before(e.at) {
		return tmdb.Details{}, false
	}
	return e.d, true
}

func (c *detailsCache) put(key string, d tmdb.Details, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil {
		c.m = map[string]detailsEntry{}
	}
	if _, ok := c.m[key]; !ok && len(c.m) >= detailsKept {
		// Full: the expired go; when none has, the oldest.
		oldest, at := "", time.Time{}
		for k, e := range c.m {
			if now.Sub(e.at) >= detailsTTL {
				delete(c.m, k)
				continue
			}
			if oldest == "" || e.at.Before(at) {
				oldest, at = k, e.at
			}
		}
		if len(c.m) >= detailsKept {
			delete(c.m, oldest)
		}
	}
	c.m[key] = detailsEntry{at: now, d: d}
}
