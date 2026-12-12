package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// What acquire adds to the apps people watch in (chapter 19 of the
// platform's specification): the reads and the action behind the
// contributions of its descriptor of version 2 (httpapi/contributions.go).
// portal-api makes each for one person, with a pass that names their
// subject and their role and never carries their token, and shows the
// answer as the contribution's template says. So each read answers acquire's
// own words, and the descriptor says where they go.
//
// A title reads in one of seven states, on a card's badge, a page's status
// and a row's: the library holds it; a request for it waits for an admin's
// approval; it was asked for, and is looked for; it is on its way; it is
// being prepared — downloaded, and handed to the library —; it failed; an
// admin declined it. How far a request on its way is, the row's note and
// the page's facts say (howfar.go). A
// title the library holds opens the app's own title page by the catalog's
// id of it (libraryID).

// AppsPictures is the path acquire's pictures lie under, by name: the
// posters of TMDB's it passes on (tmdb.PosterName).
const AppsPictures = "/api/apps/pictures/"

// The states a title reads in, in the apps.
const (
	StateHeld      = "held"
	StateAwaiting  = "awaiting"
	StateAsked     = "asked"
	StateComing    = "coming"
	StatePreparing = "preparing"
	StateFailed    = "failed"
	StateDeclined  = "declined"
)

// AppsTitle is a title as the apps' cards and rows show it: its kind (movie
// or series) and TMDB id, which open its page; its name, year and line; its
// poster, a path under AppsPictures; its state ("" for none); whether the
// library holds it, and the catalog's id of it where it does.
type AppsTitle struct {
	Kind      string `json:"kind"`
	TMDB      int64  `json:"tmdb"`
	Title     string `json:"title"`
	Year      int    `json:"year,omitempty"`
	Line      string `json:"line,omitempty"`
	Poster    string `json:"poster,omitempty"`
	State     string `json:"state,omitempty"`
	Held      bool   `json:"held"`
	LibraryID string `json:"libraryId,omitempty"`
}

// AppsDetail is one title's page in the apps: its card, what TMDB says of
// it, whether this person may ask for it, the request there is for it —
// who asked for it, for an admin alone, and when —, and the titles alike.
type AppsDetail struct {
	AppsTitle
	// Summary is its kind, year and length on one line: "film · 2010 · 14
	// min"; HowFar and Speed how far a request of it is (howfar.go).
	Summary string   `json:"summary,omitempty"`
	HowFar  string   `json:"howFar,omitempty"`
	Speed   string   `json:"speed,omitempty"`
	About   string   `json:"about,omitempty"`
	Genres  []string `json:"genres,omitempty"`
	Length  string   `json:"length,omitempty"`
	CanAsk  bool     `json:"canAsk"`
	// CanWithdraw: this person asked for it, and may take their ask back
	// (withdraw.go).
	CanWithdraw bool        `json:"canWithdraw"`
	Mine        bool        `json:"mine"`
	AskedBy     string      `json:"askedBy,omitempty"`
	AskedAt     string      `json:"askedAt,omitempty"`
	Similar     []AppsTitle `json:"similar"`
	// Progress is how far a request of it on its way is, in numbers
	// (howfar.go); while there is one, HowFar and Speed leave the numbers
	// to it.
	Progress *AppsProgress `json:"progress,omitempty"`
}

// AppsLibraryTitle is what acquire says on a library title's page: the
// state of the request there is for it ("" for none), whether this person
// asked for it, who did — for an admin alone — and when, and the titles
// alike.
type AppsLibraryTitle struct {
	Kind      string      `json:"kind"`
	TMDB      int64       `json:"tmdb"`
	Requested string      `json:"requested,omitempty"`
	HowFar    string      `json:"howFar,omitempty"`
	Mine      bool        `json:"mine"`
	AskedBy   string      `json:"askedBy,omitempty"`
	AskedAt   string      `json:"askedAt,omitempty"`
	Similar   []AppsTitle `json:"similar"`
}

// AppsRequest is a request as the apps' list of requests shows it: its
// title's card, who asked for it — for an admin alone — and when.
type AppsRequest struct {
	AppsTitle
	// Note is the row's note: how far it is (howfar.go), and who asked for
	// it, for an admin alone, as far as both fit. Progress is how far it is
	// in numbers, while it is on its way; the note then leaves them to it.
	Note     string        `json:"note,omitempty"`
	AskedBy  string        `json:"askedBy,omitempty"`
	AskedAt  string        `json:"askedAt,omitempty"`
	Progress *AppsProgress `json:"progress,omitempty"`
}

// The most of each read: the cards of a group or a row an app shows (20),
// and the titles alike answered — twice as many, as a section shows those
// the library does not hold —, and the rows of a list (50).
const (
	appsCards    = 20
	appsSimilar  = 40
	appsRequests = 50
	// appsWordsMin is how many characters a search needs before acquire
	// looks: one says too little to find a title by; appsWordsMax the most
	// it looks for, as portal-api hands a search's words over.
	appsWordsMin = 2
	appsWordsMax = 200
)

// The most each text of an answer says, in characters, where the
// contribution shows it (httpapi/contributions.go), as schema 1 holds the
// apps to it (19.3.5): portal-api cuts a longer one with "…", and acquire
// cuts it so first, the same way.
const (
	cardTitleMax   = 80 // a card's title, a list row's
	cardLineMax    = 40 // a card's line, a list row's
	cardNoteMax    = 80 // a list row's note
	factTextMax    = 80 // a fact of a section
	detailTitleMax = 120
	detailFactMax  = 40 // a fact of a page for one thing
	detailTextMax  = 600
	// noteAskedByMax: a list row's note is "asked by {askedBy}", 80 at the
	// most; toastTitleMax: the action's toast is "Asked for {title}", 120.
	noteAskedByMax = 80 - len("asked by ")
	toastTitleMax  = 120 - len("Asked for ")
)

// plainText is a text as the apps and a notice take one (19.3.3, 19.C6):
// whitespace — a line break, a tab, a line or paragraph separator — run
// together into single spaces; the other control characters and the
// bidirectional formatting characters, which can turn the text around them,
// left out; a character that shows nothing by itself — a joiner, a soft
// hyphen — kept, as the text's own; trimmed; and cut to most characters with
// "…", as portal-api cuts one (0: not cut). TMDB's words and a request's go
// through it before anyone is shown them.
func plainText(s string, most int) string {
	var b strings.Builder
	space := false
	for _, r := range strings.ToValidUTF8(s, "\uFFFD") {
		switch {
		case unicode.IsSpace(r):
			space = true
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r):
		default:
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		}
	}
	return cutText(b.String(), most)
}

// cutText is s cut to most characters, with "…" where it was cut (0: not
// cut).
func cutText(s string, most int) string {
	if most <= 0 || utf8.RuneCountInString(s) <= most {
		return s
	}
	r := []rune(s)
	return strings.TrimSpace(string(r[:most-1])) + "…"
}

// plainList is a list a template joins with ", " into one text of most
// characters at the most: each item plain, and those that would not fit
// left out.
func plainList(items []string, most int) []string {
	var out []string
	n := 0
	for _, it := range items {
		it = plainText(it, most)
		if it == "" {
			continue
		}
		add := utf8.RuneCountInString(it)
		if len(out) > 0 {
			add += len(", ")
		}
		if n+add > most {
			break
		}
		out = append(out, it)
		n += add
	}
	return out
}

var (
	// ErrAppsHeld: asking for a title the library holds.
	ErrAppsHeld = errors.New("the library holds this title already")
	// ErrAppsDeclined: asking for a title an admin declined.
	ErrAppsDeclined = errors.New("an admin declined this title")
	// ErrAppsKind: a kind of title acquire does not ask for.
	ErrAppsKind = errors.New("a title is a movie or a series")
	// ErrTMDBNoName: TMDB names a title with nothing to show — nothing
	// plainText keeps. As far as what a title is called goes, TMDB did not
	// answer.
	ErrTMDBNoName = errors.New("TMDB names the title with nothing to show")
)

// tmdbNamed is TMDB's details of a title whose name has something to show
// (tmdbDetails); ErrTMDBNoName for one whose name has nothing.
func (s *Service) tmdbNamed(ctx context.Context, kind string, tmdbID int64) (tmdb.Details, error) {
	d, err := s.tmdbDetails(ctx, kind, tmdbID)
	if err == nil && plainText(d.Title, 0) == "" {
		return tmdb.Details{}, ErrTMDBNoName
	}
	return d, err
}

// What a title is called where TMDB has no name of it, and the words a
// request was made with are not the reader's own: to one who asked for it,
// and to anyone else.
const (
	neutralTitleYours  = "A title you asked for"
	neutralTitleTheirs = "A title someone asked for"
)

// appsKind is a kind of title as the apps name it: movie or series (tv is
// TMDB's word for one); "" for anything else.
func appsKind(kind string) string {
	switch strings.ToLower(strings.TrimSpace(kind)) {
	case "movie":
		return "movie"
	case "series", "tv":
		return "series"
	}
	return ""
}

// kindWord is a kind as a card's line says it.
func kindWord(kind string) string {
	if kind == "series" {
		return "series"
	}
	return "film"
}

// stateOf is the state a request reads in, as it reads now.
func stateOf(v RequestView) string {
	switch {
	case v.Approval == store.ApprovalDeclined || v.Status == "declined":
		return StateDeclined
	case v.Status == "fulfilled":
		return StateHeld
	case v.Approval == store.ApprovalAwaiting || v.Status == "awaiting":
		return StateAwaiting
	}
	if p := v.Progress; p != nil && p.Movie != nil {
		switch t := p.Movie; {
		case t.State == store.TargetGrabbed:
			return StateComing
		case t.State == store.TargetDownloaded, t.State == store.TargetWaiting, t.State == store.TargetHeld && !t.HeldPlayable:
			return StatePreparing
		case t.State == store.TargetFailed:
			return StateFailed
		}
	}
	switch {
	case v.Status == "downloading", v.Progress != nil && v.Progress.OnTheWay > 0:
		return StateComing
	case v.Status == "packaging":
		return StatePreparing
	case v.Status == "failed":
		return StateFailed
	}
	return StateAsked
}

// picturePath is a poster's path under AppsPictures, "" for none.
func picturePath(posterURL string) string {
	if name := tmdb.PosterName(posterURL); name != "" {
		return AppsPictures + name
	}
	return ""
}

// rfc3339 is a time as the apps take one.
func rfc3339(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// titleRef is one title a read shows: its kind, TMDB id and what a card
// shows of it.
type titleRef struct {
	kind   string
	id     int64
	title  string
	year   int
	line   string
	poster string
}

// appsTitles are titles as cards show them, each with its state: the
// library's, else the request's there is for it. A title listed twice is
// shown once.
func (s *Service) appsTitles(ctx context.Context, refs []titleRef) []AppsTitle {
	ids := make([]int64, 0, len(refs))
	for _, r := range refs {
		ids = append(ids, r.id)
	}
	states := s.requestStates(ctx, ids)
	held := s.heldIDs(ctx, ids)
	out := make([]AppsTitle, 0, len(refs))
	seen := map[string]bool{}
	for _, r := range refs {
		key := libraryKey(r.kind, r.id)
		title := plainText(r.title, cardTitleMax)
		if r.id <= 0 || r.kind == "" || title == "" || seen[key] {
			continue
		}
		seen[key] = true
		t := AppsTitle{Kind: r.kind, TMDB: r.id, Title: title, Year: r.year, Line: plainText(r.line, cardLineMax),
			Poster: picturePath(r.poster), State: states[key]}
		if t.Line == "" {
			t.Line = lineOf(r.kind, r.year)
		}
		if id := held[key]; id != "" {
			t.Held, t.LibraryID, t.State = true, id, StateHeld
		}
		out = append(out, t)
	}
	return out
}

// rowNote is a requests row's note, cardNoteMax characters at the most: how
// far it is, then who asked for it, where both fit; asked by "" for anyone
// but an admin.
func rowNote(h howFar, askedBy, rule string) string {
	by := ""
	if askedBy != "" {
		by = "asked by " + askedBy
	}
	far := h.note(cardNoteMax)
	if h.progress != nil {
		// The progress says how far it is, under the row's lines (19.6).
		far = ""
	}
	if out := fitParts(cardNoteMax, far, rule, by); out != "" {
		return out
	}
	return plainText(by, cardNoteMax)
}

// ruleNote is what a row or a fact says of a request a rule approved, most
// characters at the most: that a rule did, with its name where it fits; ""
// for any other request.
func ruleNote(v RequestView, most int) string {
	if !v.ByRule() || stateOf(v) == StateHeld {
		return ""
	}
	return ruleWords(v.RuleName, most)
}

// yearWord is a year as a fact says it; "" for none.
func yearWord(year int) string {
	if year <= 0 {
		return ""
	}
	return strconv.Itoa(year)
}

// lineOf is a card's line: the year and the kind.
func lineOf(kind string, year int) string {
	if year > 0 {
		return strconv.Itoa(year) + " · " + kindWord(kind)
	}
	return kindWord(kind)
}

// heldIDs are the catalog's ids of the titles the library holds among those
// with the TMDB ids named, by "kind:tmdb": from the catalog's list, else from
// what acquire tracks.
func (s *Service) heldIDs(ctx context.Context, ids []int64) map[string]string {
	out := map[string]string{}
	if s.st != nil {
		tracked, err := s.st.CatalogIDs(ctx, ids)
		if err != nil {
			log.Printf("acquire: the catalog's ids of tracked titles: %v", err)
		}
		for k, v := range tracked {
			out[k] = v
		}
	}
	s.library.mu.RLock()
	defer s.library.mu.RUnlock()
	for _, id := range ids {
		for _, kind := range []string{"movie", "series"} {
			key := libraryKey(kind, id)
			if v := s.library.ids[key]; v != "" {
				out[key] = v
			}
		}
	}
	return out
}

// requestStates are the states of the newest request for each of the TMDB
// ids named, by "kind:tmdb".
func (s *Service) requestStates(ctx context.Context, ids []int64) map[string]string {
	out := map[string]string{}
	if s.st == nil || len(ids) == 0 {
		return out
	}
	rows, err := s.st.WantedForTMDB(ctx, ids)
	if err != nil {
		log.Printf("acquire: the requests of the titles a read shows: %v", err)
		return out
	}
	newest := map[string]store.Wanted{}
	var picked []store.Wanted
	for _, w := range rows {
		key := libraryKey(followKind(w.MediaType), w.TMDBID)
		if _, ok := newest[key]; ok || followKind(w.MediaType) == "" {
			continue
		}
		newest[key] = w
		picked = append(picked, w)
	}
	views, err := s.views(ctx, picked)
	if err != nil {
		log.Printf("acquire: the requests of the titles a read shows, as they read now: %v", err)
		return out
	}
	for _, v := range views {
		out[libraryKey(followKind(v.MediaType), v.TMDBID)] = stateOf(v)
	}
	return out
}

// AppsFind is the titles TMDB finds for the words typed in the apps' search,
// as cards; none for fewer than two characters.
func (s *Service) AppsFind(ctx context.Context, words string) ([]AppsTitle, error) {
	words = strings.TrimSpace(words)
	if r := []rune(words); len(r) > appsWordsMax {
		words = strings.TrimSpace(string(r[:appsWordsMax]))
	}
	if utf8.RuneCountInString(words) < appsWordsMin || !s.tm.Enabled() {
		return []AppsTitle{}, nil
	}
	results, err := s.tm.Search(ctx, words)
	if err != nil {
		return nil, err
	}
	refs := make([]titleRef, 0, len(results))
	for _, r := range results {
		refs = append(refs, titleRef{kind: appsKind(r.MediaType), id: r.TMDBID, title: r.Title, year: r.Year, poster: r.PosterURL})
	}
	return s.appsTitles(ctx, refs), nil
}

// The lists of the apps' discover page.
const (
	ListTrending = "trending"
	ListNew      = "new"
	ListSoon     = "soon"
)

// listsTTL is how long one of TMDB's lists is kept: everyone's page reads
// it, and it changes daily at most.
const listsTTL = 30 * time.Minute

// listsCache keeps TMDB's lists for listsTTL. Its zero value is ready.
type listsCache struct {
	mu sync.Mutex
	m  map[string]listsEntry
}

type listsEntry struct {
	at    time.Time
	items []tmdb.ListTitle
}

// AppsDiscover is one of the discover page's rows: TMDB's trending titles
// of the week (ListTrending), the movies new in cinemas (ListNew), or those
// coming out from today on (ListSoon), each as a card; ErrUnknownList for
// another.
func (s *Service) AppsDiscover(ctx context.Context, list string) ([]AppsTitle, error) {
	if !s.tm.Enabled() {
		return []AppsTitle{}, nil
	}
	items, err := s.tmdbList(ctx, list)
	if err != nil {
		return nil, err
	}
	today := s.now().UTC().Format("2006-01-02")
	refs := make([]titleRef, 0, len(items))
	for _, t := range items {
		r := titleRef{kind: appsKind(t.MediaType), id: t.TMDBID, title: t.Title, year: t.Year, poster: t.PosterURL}
		if list == ListSoon {
			// Coming soon is what comes out from today on, by its day.
			if t.Date == "" || t.Date < today {
				continue
			}
			if d, err := time.Parse("2006-01-02", t.Date); err == nil {
				r.line = "out " + d.Format("2 Jan 2006")
			}
		}
		refs = append(refs, r)
	}
	out := s.appsTitles(ctx, refs)
	if len(out) > appsCards {
		out = out[:appsCards]
	}
	return out, nil
}

// ErrNoStore: acquire keeps no request without its database.
var ErrNoStore = errors.New("acquire keeps no requests without its database")

// ErrUnknownList: a discover row acquire has no list for.
var ErrUnknownList = errors.New("no such list")

func (s *Service) tmdbList(ctx context.Context, list string) ([]tmdb.ListTitle, error) {
	read := map[string]func(context.Context) ([]tmdb.ListTitle, error){
		ListTrending: s.tm.Trending, ListNew: s.tm.NowPlaying, ListSoon: s.tm.Upcoming,
	}[list]
	if read == nil {
		return nil, ErrUnknownList
	}
	now := s.now()
	s.lists.mu.Lock()
	e, ok := s.lists.m[list]
	s.lists.mu.Unlock()
	if ok && now.Sub(e.at) < listsTTL && !now.Before(e.at) {
		return e.items, nil
	}
	items, err := read(ctx)
	if err != nil {
		return nil, err
	}
	s.lists.mu.Lock()
	if s.lists.m == nil {
		s.lists.m = map[string]listsEntry{}
	}
	s.lists.m[list] = listsEntry{at: now, items: items}
	s.lists.mu.Unlock()
	return items, nil
}

// related are the titles TMDB recommends with a title and finds alike, in
// that order, each once.
func related(d tmdb.Details) []titleRef {
	var refs []titleRef
	for _, list := range [][]tmdb.RelatedTitle{d.Recommendations, d.Similar} {
		for _, r := range list {
			refs = append(refs, titleRef{kind: appsKind(r.MediaType), id: r.TMDBID, title: r.Title, year: r.Year, poster: r.PosterURL})
		}
	}
	return refs
}

// similarOf are a title's titles alike as cards, appsSimilar at the most;
// none where TMDB's details of it cannot be read.
func (s *Service) similarOf(ctx context.Context, d tmdb.Details) []AppsTitle {
	out := s.appsTitles(ctx, related(d))
	if len(out) > appsSimilar {
		out = out[:appsSimilar]
	}
	return out
}

// requestFor is the request there is for a title, as it reads now, and
// those who asked for it; ok false for none.
func (s *Service) requestFor(ctx context.Context, kind string, tmdbID int64) (RequestView, []store.Asker, bool) {
	if s.st == nil {
		return RequestView{}, nil, false
	}
	w, err := s.st.FindRequestFor(ctx, tmdbID, mediaTypesOf(kind))
	if err != nil {
		if !errors.Is(err, store.ErrNotFound) {
			log.Printf("acquire: the request for %s %d: %v", kind, tmdbID, err)
		}
		return RequestView{}, nil, false
	}
	v, err := s.RequestView(ctx, w)
	if err != nil {
		log.Printf("acquire: the request %s as it reads now: %v", w.ID, err)
	}
	askers, err := s.st.AskersOf(ctx, []string{w.ID})
	if err != nil {
		log.Printf("acquire: who asked for request %s: %v", w.ID, err)
	}
	return v, askers[w.ID], true
}

// asked reports whether sub is among those who asked.
func asked(askers []store.Asker, sub string) bool {
	for _, a := range askers {
		if sub != "" && a.Sub == sub {
			return true
		}
	}
	return false
}

// askedByWords is who asked for a request, as an admin is told: the names
// their tokens carried, else those acquire saw them carry before (names),
// and how many more nobody is named for; of a request with no asker, the
// name it keeps — whom an admin asked for it for.
func askedByWords(askers []store.Asker, names map[string]string, kept string) string {
	var named []string
	unnamed := 0
	seen := map[string]bool{}
	for _, a := range askers {
		n := a.Name
		if n == "" {
			n = names[a.Sub]
		}
		switch {
		case n == "":
			unnamed++
		case !seen[n]:
			seen[n] = true
			named = append(named, n)
		}
	}
	switch {
	case len(named) == 0 && unnamed == 0:
		return kept
	case len(named) == 0 && unnamed == 1:
		return "1 person"
	case len(named) == 0:
		return fmt.Sprintf("%d people", unnamed)
	case unnamed > 0:
		return strings.Join(named, ", ") + fmt.Sprintf(" and %d more", unnamed)
	}
	return strings.Join(named, ", ")
}

// askedBy is who asked for a request, for an admin alone; "" for anyone
// else.
func (s *Service) askedBy(ctx context.Context, by Requester, v RequestView, askers []store.Asker) string {
	if !by.Admin {
		return ""
	}
	var subs []string
	for _, a := range askers {
		if a.Name == "" {
			subs = append(subs, a.Sub)
		}
	}
	names := map[string]string{}
	if len(subs) > 0 && s.st != nil {
		var err error
		if names, err = s.st.NamesOf(ctx, subs); err != nil {
			log.Printf("acquire: the names of who asked for request %s: %v", v.ID, err)
		}
	}
	kept := ""
	if len(askers) == 0 {
		kept = v.RequestedByName
	}
	return askedByWords(askers, names, kept)
}

// mayAsk reports whether by may ask for a title the request v there is for
// it (ok false for none), those who asked for it and whether the library
// holds it: one it does not hold, asked for by nobody; or one not declined
// they did not ask for yet, whose request their asking keeps them told of.
// An admin asking for a title declined or awaiting approval approves it, as
// a request does (Service.Request).
func mayAsk(by Requester, v RequestView, ok bool, askers []store.Asker, held bool) bool {
	switch {
	case held:
		return false
	case !ok:
		return true
	case by.Admin && (v.Approval == store.ApprovalDeclined || v.Approval == store.ApprovalAwaiting):
		return true
	case v.Approval == store.ApprovalDeclined || v.Status == "declined":
		return false
	}
	return by.Sub != "" && !asked(askers, by.Sub)
}

// AppsTitleDetail is one title's page in the apps, for by: kind is movie or
// series. ErrUnknownTitle for a title TMDB does not know, ErrTMDBOff
// without TMDB, ErrTMDBNoName for one it names with nothing to show.
func (s *Service) AppsTitleDetail(ctx context.Context, kind string, tmdbID int64, by Requester) (AppsDetail, error) {
	if kind = appsKind(kind); kind == "" {
		return AppsDetail{}, ErrAppsKind
	}
	d, err := s.tmdbNamed(ctx, kind, tmdbID)
	if err != nil {
		return AppsDetail{}, err
	}
	cards := s.appsTitles(ctx, []titleRef{{kind: kind, id: tmdbID, title: d.Title, year: d.Year, poster: d.PosterURL}})
	if len(cards) == 0 {
		return AppsDetail{}, ErrUnknownTitle
	}
	out := AppsDetail{AppsTitle: cards[0], About: plainText(d.Overview, detailTextMax), Genres: plainList(d.Genres, detailFactMax),
		Similar: s.similarOf(ctx, d)}
	// A page's title takes more than a card's.
	out.Title = plainText(d.Title, detailTitleMax)
	if out.Similar == nil {
		out.Similar = []AppsTitle{}
	}
	switch {
	case kind == "movie" && d.Runtime > 0:
		out.Length = strconv.Itoa(d.Runtime) + " min"
	case kind == "series" && d.SeasonCount == 1:
		out.Length = "1 season"
	case kind == "series" && d.SeasonCount > 1:
		out.Length = strconv.Itoa(d.SeasonCount) + " seasons"
	}
	out.Summary = fitParts(detailFactMax, kindWord(kind), yearWord(d.Year), out.Length)
	v, askers, ok := s.requestFor(ctx, kind, tmdbID)
	if ok {
		if !out.Held {
			out.State = stateOf(v)
		}
		h := howFarOf(v, s.runningOf(ctx, v)[v.TitleID], s.now())
		out.Progress = h.progress
		if h.progress == nil {
			// The progress says how far it is, under the status (19.6).
			out.HowFar, out.Speed = h.pageDone(detailFactMax), h.pageSpeed(detailFactMax)
		}
		if out.HowFar == "" {
			out.HowFar = ruleNote(v, detailFactMax)
		}
		out.Mine = asked(askers, by.Sub)
		out.AskedBy = plainText(s.askedBy(ctx, by, v, askers), detailFactMax)
		out.AskedAt = rfc3339(v.RequestedAt)
	}
	out.CanAsk = mayAsk(by, v, ok, askers, out.Held)
	out.CanWithdraw = ok && out.Mine && !out.Held
	return out, nil
}

// AppsLibrary is what acquire says on the page of a title the library holds:
// the request there is for it, and the titles alike. TMDB not answering
// leaves the titles alike out, never the request.
func (s *Service) AppsLibrary(ctx context.Context, kind string, tmdbID int64, by Requester) (AppsLibraryTitle, error) {
	if kind = appsKind(kind); kind == "" {
		return AppsLibraryTitle{}, ErrAppsKind
	}
	out := AppsLibraryTitle{Kind: kind, TMDB: tmdbID, Similar: []AppsTitle{}}
	if v, askers, ok := s.requestFor(ctx, kind, tmdbID); ok {
		out.Requested = stateOf(v)
		out.HowFar = fitParts(factTextMax, howFarOf(v, s.runningOf(ctx, v)[v.TitleID], s.now()).note(factTextMax), ruleNote(v, 40))
		out.Mine = asked(askers, by.Sub)
		out.AskedBy = plainText(s.askedBy(ctx, by, v, askers), factTextMax)
		out.AskedAt = rfc3339(v.RequestedAt)
	}
	if s.tm.Enabled() {
		d, err := s.tmdbDetails(ctx, kind, tmdbID)
		switch {
		case err == nil:
			out.Similar = s.similarOf(ctx, d)
		case !errors.Is(err, ErrUnknownTitle):
			log.Printf("acquire: the titles alike of %s %d: %v", kind, tmdbID, tmdb.Quiet(err))
		}
	}
	return out, nil
}

// appsTMDBWait is how long the requests page waits for TMDB's details of
// the titles it does not have them of yet — portal-api waits five seconds
// for a read —, and appsTMDBAtOnce how many it asks for at once. A test
// shortens the wait.
var appsTMDBWait = 3 * time.Second

const appsTMDBAtOnce = 8

// tmdbNames are TMDB's details of the titles of the requests named, by
// "kind:tmdb", from the cache, else asked for, appsTMDBAtOnce at once,
// within appsTMDBWait: a title TMDB does not name in time — off, unknown,
// failing, slow, or naming it with nothing to show — is not in it.
func (s *Service) tmdbNames(ctx context.Context, views []RequestView) map[string]tmdb.Details {
	out := map[string]tmdb.Details{}
	if !s.tm.Enabled() {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, appsTMDBWait)
	defer cancel()
	var (
		mu     sync.Mutex
		wg     sync.WaitGroup
		failed error
		seen   = map[string]bool{}
		slots  = make(chan struct{}, appsTMDBAtOnce)
	)
	for _, v := range views {
		kind, key := followKind(v.MediaType), libraryKey(followKind(v.MediaType), v.TMDBID)
		if kind == "" || v.TMDBID <= 0 || seen[key] {
			continue
		}
		seen[key] = true
		wg.Add(1)
		go func(kind string, id int64, key string) {
			defer wg.Done()
			select {
			case slots <- struct{}{}:
				defer func() { <-slots }()
			case <-ctx.Done():
				return
			}
			d, err := s.tmdbNamed(ctx, kind, id)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				out[key] = d
			case failed == nil && !errors.Is(err, ErrUnknownTitle) && !errors.Is(err, ErrTMDBNoName):
				failed = err
			}
		}(kind, v.TMDBID, key)
	}
	wg.Wait()
	if failed != nil {
		log.Printf("acquire: TMDB's names of the titles of the requests page, %d of %d answered: %v", len(out), len(seen), tmdb.Quiet(failed))
	}
	return out
}

// AppsRequests are the requests by asked for, newest first, appsRequests at
// the most: an admin's are everyone's, with who asked for each.
func (s *Service) AppsRequests(ctx context.Context, by Requester) ([]AppsRequest, error) {
	out := []AppsRequest{}
	if s.st == nil {
		return out, nil
	}
	var rows []store.Wanted
	var err error
	if by.Admin {
		rows, err = s.st.NewestWanted(ctx, appsRequests)
	} else {
		rows, err = s.st.RequestsAskedBy(ctx, by.Sub, appsRequests)
	}
	if err != nil {
		return nil, err
	}
	views, err := s.views(ctx, rows)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(views))
	tmdbIDs := make([]int64, 0, len(views))
	for _, v := range views {
		ids = append(ids, v.ID)
		tmdbIDs = append(tmdbIDs, v.TMDBID)
	}
	askers, err := s.st.AskersOf(ctx, ids)
	if err != nil {
		return nil, err
	}
	held := s.heldIDs(ctx, tmdbIDs)
	running := s.runningOf(ctx, views...)
	var unnamed []RequestView
	for _, v := range views {
		if v.TitleSource != store.TitleSourceTMDB {
			unnamed = append(unnamed, v)
		}
	}
	named := s.tmdbNames(ctx, unnamed)
	for _, v := range views {
		kind := followKind(v.MediaType)
		if kind == "" {
			kind = "movie"
		}
		title, year, poster := s.rowTitle(by, v, askers[v.ID], named[libraryKey(kind, v.TMDBID)])
		r := AppsRequest{AppsTitle: AppsTitle{Kind: kind, TMDB: v.TMDBID, Title: plainText(title, cardTitleMax), Year: year,
			Line: lineOf(kind, year), Poster: picturePath(poster), State: stateOf(v)}, AskedAt: rfc3339(v.RequestedAt)}
		if id := held[libraryKey(kind, v.TMDBID)]; id != "" {
			r.Held, r.LibraryID = true, id
		}
		for _, a := range askers[v.ID] {
			if !by.Admin && a.Sub == by.Sub {
				r.AskedAt = rfc3339(a.AskedAt)
			}
		}
		r.AskedBy = plainText(s.askedBy(ctx, by, v, askers[v.ID]), noteAskedByMax)
		h := howFarOf(v, running[v.TitleID], s.now())
		r.Note, r.Progress = rowNote(h, r.AskedBy, ruleNote(v, 60)), h.progress
		out = append(out, r)
	}
	return out, nil
}

// rowTitle is what a row of the requests page calls request v's title, with
// its year and poster, for by: TMDB's, kept with the request as it was made,
// else d, read from TMDB now. Without either, the words the request was made
// with are its writer's: shown to the writer, and — of a request from before
// acquire kept where its words came from — to an admin, as the console shows
// them; anyone else reads neutral words, with no year and no poster.
func (s *Service) rowTitle(by Requester, v RequestView, askers []store.Asker, d tmdb.Details) (string, int, string) {
	switch {
	case v.TitleSource == store.TitleSourceTMDB:
		return v.Title, v.Year, v.PosterURL
	case plainText(d.Title, 0) != "":
		return d.Title, d.Year, d.PosterURL
	case by.Sub != "" && by.Sub == v.RequestedBy, by.Admin && v.TitleSource == "":
		return v.Title, v.Year, v.PosterURL
	case asked(askers, by.Sub):
		return neutralTitleYours, 0, ""
	}
	return neutralTitleTheirs, 0, ""
}

// AppsAsked is what asking for a title in the apps answers: the title and
// its state now, and whether the request is new.
type AppsAsked struct {
	Kind    string `json:"kind"`
	TMDB    int64  `json:"tmdb"`
	Title   string `json:"title"`
	State   string `json:"state"`
	Created bool   `json:"created"`
}

// ErrRequestNotKept: acquire could not keep a request asked for in the
// apps — its database failing —, which is no fault of TMDB's.
var ErrRequestNotKept = errors.New("the request could not be kept; try again in a while")

// AppsAsk asks for a title for by, as the console's request does (Request):
// what it is called, its year and poster are TMDB's, never the caller's. A
// title the library holds is ErrAppsHeld — a series with any episode of it
// in the library among them —; one an admin declined, ErrAppsDeclined to
// anyone but an admin. Anyone but an admin asks for an admin's approval,
// whatever requests.autoApprove says (Requester.Apps): the pass says what
// the platform makes of a person, not what acquire's own roles would.
func (s *Service) AppsAsk(ctx context.Context, kind string, tmdbID int64, by Requester) (AppsAsked, error) {
	by.Apps = true
	if kind = appsKind(kind); kind == "" {
		return AppsAsked{}, ErrAppsKind
	}
	if s.st == nil {
		return AppsAsked{}, ErrNoStore
	}
	d, err := s.tmdbNamed(ctx, kind, tmdbID)
	if err != nil {
		return AppsAsked{}, err
	}
	if s.libraryID(ctx, kind, tmdbID) != "" {
		return AppsAsked{}, ErrAppsHeld
	}
	if v, _, ok := s.requestFor(ctx, kind, tmdbID); ok && !by.Admin && stateOf(v) == StateDeclined {
		return AppsAsked{}, ErrAppsDeclined
	}
	if by.Name == "" && by.Sub != "" && s.st != nil {
		// The pass names nobody: the name acquire saw this person's token
		// carry before, if any.
		if names, err := s.st.NamesOf(ctx, []string{by.Sub}); err == nil {
			by.Name = names[by.Sub]
		}
	}
	w, created, err := s.Request(ctx, store.Wanted{TMDBID: tmdbID, MediaType: kind, Title: plainText(d.Title, 0), Year: d.Year,
		PosterURL: d.PosterURL}, by)
	if err != nil {
		return AppsAsked{}, fmt.Errorf("%w: %w", ErrRequestNotKept, err)
	}
	v, err := s.RequestView(ctx, w)
	if err != nil {
		v = RequestView{Wanted: w}
	}
	return AppsAsked{Kind: kind, TMDB: tmdbID, Title: plainText(d.Title, toastTitleMax), State: stateOf(v), Created: created}, nil
}
