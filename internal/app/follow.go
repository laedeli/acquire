package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"

	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// Following what was requested.
//
// A request for a series or a movie with a TMDB id makes acquire follow the
// title: it is tracked as an imported title is (store.FollowTitle), and its
// targets come from TMDB (inventory.go) — one per episode of a series, the one
// of a movie, wanted and monitored. A series request is not failed and is not
// grabbed as a whole: it stays open while the series runs, showing how far
// acquire is with it, and its episodes are grabbed as targets — on their own
// with search.autoGrabNew, or from the missing view. A movie request is its
// movie's target: searched from its release on, as TMDB dates it.
//
// A title acquire tracks already is not made twice: the request follows it,
// and it is monitored again. Asking for a title again finds the request there
// is, and makes it follow the title when it did not (a request from before
// follows existed).

var (
	// errFollowsSeries: a request that follows a series is grabbed episode
	// by episode, never as a whole.
	errFollowsSeries = errors.New("this request follows the series: its episodes are grabbed one by one, on their own or from the missing view")
	// errNotRead: the movie a request follows has no target yet — TMDB was
	// not read for it yet.
	errNotRead = errors.New("this request's movie has not been read from TMDB yet — try again in a minute")
)

// followKind is the kind of title a request of a media type follows: series
// (the console says series, TMDB says tv), or movie; "" for one that follows
// nothing.
func followKind(mediaType string) string {
	switch strings.ToLower(strings.TrimSpace(mediaType)) {
	case "series", "tv":
		return "series"
	case "movie":
		return "movie"
	}
	return ""
}

// mediaTypesOf are the media types a request of a kind of title is recorded
// under: a series' under series (and tv, by a client that sent TMDB's word).
func mediaTypesOf(kind string) []string {
	if kind == "series" {
		return []string{"series", "tv"}
	}
	return []string{kind}
}

// Requester is who asks for a title: their subject, whether they are an
// admin, and their name as their token carries it ("" without one). For is
// whom an admin asks for on someone's behalf — a request handed over from
// another request app by an admin script —; it counts for an admin alone.
// Apps is a request from the apps, made with portal-api's pass (AppsAsk):
// one by anyone but an admin awaits an admin's approval, whatever
// requests.autoApprove says.
type Requester struct {
	Sub   string
	Admin bool
	Name  string
	For   *OnBehalf
	Apps  bool
	// Limit is what the person may be told of the catalog (limit.go): nil
	// for all of it — an admin, a person without a limit, and a call of the
	// apps, which is not held to one.
	Limit *katalog.Limit
	// Issued is when the person's own token was issued, zero where it does
	// not say.
	Issued time.Time
	// Token is an admin's own bearer token, which the catalog is asked a
	// title's library with.
	Token string
}

// OnBehalf is whom a request was asked for, by name, and where it came from
// ("" for here).
type OnBehalf struct {
	Name string `json:"name"`
	Via  string `json:"via"`
}

// The most a requester's name and where a request came from keep, in
// characters.
const (
	requesterNameMax = 128
	requesterViaMax  = 64
)

// CleanName is a requester's name as a request keeps it, and CleanVia where
// a request came from: whitespace run together into single spaces, other
// control characters and the invisible format characters left out — the
// marks that turn text right to left, zero-width spaces and joiners, a byte
// order mark —, trimmed, and cut to requesterNameMax and requesterViaMax
// characters. Both come from outside — a token's claims, an admin script —
// and are shown in the console as they are: a name of nothing visible is
// none, and none can turn the text around it.
func CleanName(s string) string { return cleanText(s, requesterNameMax) }

func CleanVia(s string) string { return cleanText(s, requesterViaMax) }

func cleanText(s string, most int) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case unicode.IsSpace(r):
			space = true
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
		default:
			if space && b.Len() > 0 {
				b.WriteByte(' ')
			}
			space = false
			b.WriteRune(r)
		}
	}
	out := []rune(b.String())
	if len(out) > most {
		out = out[:most]
	}
	return strings.TrimSpace(string(out))
}

// onBehalf is whom an admin asks for, cleaned; nil for anyone who is not an
// admin, and for an admin who names nobody.
func (by Requester) onBehalf() *OnBehalf {
	if !by.Admin || by.For == nil {
		return nil
	}
	f := OnBehalf{Name: CleanName(by.For.Name), Via: CleanVia(by.For.Via)}
	if f.Name == "" {
		return nil
	}
	return &f
}

// Request records a new WantedItem. A request for a series or a movie with a
// TMDB id follows the title (follow); one without stays a request of its own,
// as before: pending until an admin grabs it. created reports whether the
// request is new: asking for a title again answers the request there is, and
// leaves who asked for it as it was.
//
// A new request keeps who asked for it by name: the token's, or the person's
// an admin asks for on their behalf (Requester.For), with where it came from.
//
// A request that follows a title is approved at once when an admin makes it,
// or requests.autoApprove is on and it is not one from the apps
// (Requester.Apps); otherwise it awaits an admin's approval, and
// changes nothing meanwhile: a title acquire tracks stays as it is; one it
// does not is created, followed and monitored by nobody — TMDB is read for
// what it says of it, its episodes made once it is approved — and nothing of
// it is searched or grabbed (store.Title.HeldForApproval). An admin asking
// again for a title that awaits approval approves its request.
//
// Everyone who asks for a request is kept with it (store.AddAsker): the apps
// list a person's own requests by it, and each of them is told when its
// title comes into the library (notices.go). One an admin asks for on
// someone's behalf keeps no asker: whom it was asked for is a name, not a
// person of the platform.
//
// What a new request is called, its year and poster are TMDB's for the TMDB
// id it names, read as it is made (tmdbWords), never the caller's: the apps
// and the "ready" notice show them to everyone who asks for the title after.
func (s *Service) Request(ctx context.Context, w store.Wanted, by Requester) (out store.Wanted, created bool, err error) {
	if s.followedRequest(ctx, w) {
		// Asked again: the request there is answers, as it is kept, and
		// TMDB is not waited for. Should it go meanwhile, the words a new
		// one is made with are the caller's.
		w.TitleSource = store.TitleSourceWriter
	} else {
		w = s.tmdbWords(ctx, w)
	}
	// Whether by asks for a title the library holds and may not be told of:
	// then no setting and no rule approves it (limit.go).
	kind := followKind(w.MediaType)
	if w.MediaType == "" {
		kind = "movie"
	}
	ask := s.askedUnseen(ctx, by, kind, w.TMDBID)
	out, created, err = s.request(ctx, w, by, ask.waits())
	if err != nil || s.st == nil || out.ID == "" {
		return out, created, err
	}
	switch {
	case ask.hidden:
		why := store.Wait{Code: store.WaitHeldHidden, ItemID: ask.item}
		if err := s.st.MarkHeldHidden(ctx, out.ID, why, store.WaitHeldHiddenText); err != nil {
			return out, created, err
		}
		if marked, err := s.st.GetWanted(ctx, out.ID); err == nil {
			out = marked
		}
		s.notify()
	case !ask.unsure:
		// What awaits an admin is the rules' to approve, if one speaks for by.
		out = s.approveByRule(ctx, out, by)
	}
	var asker *store.Asker
	if by.onBehalf() == nil && by.Sub != "" {
		asker = &store.Asker{Sub: by.Sub, Name: CleanName(by.Name)}
	}
	switch {
	case created:
		err = s.st.KeepAskers(ctx, out.ID, asker)
	case asker != nil:
		err = s.st.AddAsker(ctx, out.ID, asker.Sub, asker.Name)
	}
	if err != nil {
		// The request stands; who asked for it is only not kept.
		log.Printf("acquire: who asked for request %s was not kept: %v", out.ID, err)
	}
	return out, created, nil
}

func (s *Service) request(ctx context.Context, w store.Wanted, by Requester, waits bool) (out store.Wanted, created bool, err error) {
	// What a request says of itself is what was asked for; what it is now,
	// acquire says.
	w.Status, w.Detail, w.ItemID, w.TitleID = "", "", "", ""
	w.Approval, w.DecidedBy, w.DecidedAt = "", "", nil
	w.ID = newID()
	w.RequestedBy = by.Sub
	w.RequestedByName, w.RequestedVia = CleanName(by.Name), ""
	if f := by.onBehalf(); f != nil {
		w.RequestedByName, w.RequestedVia = f.Name, f.Via
	}
	if w.MediaType == "" {
		w.MediaType = "movie"
	}
	kind := followKind(w.MediaType)
	if kind == "series" {
		w.MediaType = "series"
	}
	if kind == "" || w.TMDBID <= 0 || s.st == nil {
		out, err := s.createRequest(ctx, w)
		return out, err == nil, err
	}
	approval, decidedBy := store.ApprovalAwaiting, ""
	switch {
	case by.Admin:
		approval, decidedBy = store.ApprovalApproved, by.Sub
		if decidedBy == "" {
			decidedBy = "acquire"
		}
	case !by.Apps && !waits && s.RequestSettings(ctx).AutoApprove:
		// Approved by the setting, not by whoever asked. A request from the
		// apps is not: whom portal-api gives a pass is not whom acquire's
		// user role lets ask (ACQUIRE_USER_ROLE), so an admin decides.
		approval, decidedBy = store.ApprovalApproved, decidedByAutoApprove
	}
	// One request per title: asking again finds the request there is — an
	// admin asking approves it.
	again := func(prev store.Wanted) (store.Wanted, bool, error) {
		if !by.Admin || prev.Approval == store.ApprovalApproved {
			return prev, false, nil
		}
		out, err := s.DecideRequest(ctx, prev.ID, true, prev.Approval, decidedBy)
		if IsDecided(err) {
			// Another decided it first: the request as it is now.
			out, err = s.st.GetWanted(ctx, prev.ID)
		}
		return out, false, err
	}
	if prev, err := s.st.FindRequestFor(ctx, w.TMDBID, mediaTypesOf(kind)); err == nil {
		if prev.TitleID != "" {
			return again(prev)
		}
		title, err := s.requested(ctx, kind, w, approval)
		if err != nil {
			return store.Wanted{}, false, err
		}
		status, detail := followStarted(kind)
		if err := s.st.LinkWanted(ctx, prev.ID, title.ID, status, detail, approval, decidedBy); err != nil {
			return store.Wanted{}, false, err
		}
		s.notify()
		out, err := s.st.GetWanted(ctx, prev.ID)
		return out, false, err
	} else if !errors.Is(err, store.ErrNotFound) {
		return store.Wanted{}, false, err
	}
	title, err := s.requested(ctx, kind, w, approval)
	if err != nil {
		return store.Wanted{}, false, err
	}
	w.TitleID = title.ID
	w.Status, w.Detail = followStarted(kind)
	w.Approval, w.DecidedBy = approval, decidedBy
	if approval == store.ApprovalApproved {
		now := time.Now()
		w.DecidedAt = &now
	}
	out, err = s.createRequest(ctx, w)
	if errors.Is(err, store.ErrExists) {
		// Asked at once from elsewhere: the request made there.
		prev, err := s.st.FindRequestFor(ctx, w.TMDBID, mediaTypesOf(kind))
		if err != nil {
			return store.Wanted{}, false, err
		}
		return again(prev)
	}
	return out, err == nil, err
}

// followedRequest reports whether a request for w's title is there already
// and follows the title: asking for it again answers that request, whose
// title is kept as it was made, so nothing TMDB says changes the answer. An
// older request that follows no title yet is linked to one, from TMDB's
// words (request), and is not such a request.
func (s *Service) followedRequest(ctx context.Context, w store.Wanted) bool {
	kind := followKind(w.MediaType)
	if w.MediaType == "" {
		kind = "movie"
	}
	if s.st == nil || kind == "" || w.TMDBID <= 0 {
		return false
	}
	prev, err := s.st.FindRequestFor(ctx, w.TMDBID, mediaTypesOf(kind))
	return err == nil && prev.TitleID != ""
}

// decidedByAutoApprove is who approved a request requests.autoApprove
// approved.
const decidedByAutoApprove = "autoApprove"

// requestTMDBWait is how long making a request waits for TMDB's name of the
// title it asks for. A test shortens it.
var requestTMDBWait = 5 * time.Second

// tmdbWords is request w as it is kept: TMDB's name, year and poster of the
// title its TMDB id names, in place of what the caller said (TitleSourceTMDB).
// Where TMDB can't say — off, failing, slower than requestTMDBWait, not
// knowing the id, or naming it with nothing to show — the caller's words are
// kept as their own (TitleSourceWriter), which the apps show nobody else.
func (s *Service) tmdbWords(ctx context.Context, w store.Wanted) store.Wanted {
	w.TitleSource = store.TitleSourceWriter
	kind := followKind(w.MediaType)
	if w.MediaType == "" {
		kind = "movie"
	}
	if kind == "" || w.TMDBID <= 0 {
		return w
	}
	ctx, cancel := context.WithTimeout(ctx, requestTMDBWait)
	defer cancel()
	d, err := s.tmdbNamed(ctx, kind, w.TMDBID)
	switch {
	case err == nil:
		w.Title, w.Year, w.PosterURL = plainText(d.Title, 0), d.Year, d.PosterURL
		w.TitleSource = store.TitleSourceTMDB
	case !errors.Is(err, ErrTMDBOff) && !errors.Is(err, ErrUnknownTitle) && !errors.Is(err, ErrTMDBNoName):
		log.Printf("acquire: TMDB's name of %s %d, for a request of it: %v", kind, w.TMDBID, tmdb.Quiet(err))
	}
	return w
}

// titleWords is what a title a request makes is called until TMDB is read
// for it, and its year: the request's — TMDB's, or a title's own —, but
// never the words a person made it with (TitleSourceWriter), which the
// console's series, missing and calendar views would show everyone signed
// in: those read neutral words, with no year, until TMDB names it.
func titleWords(w store.Wanted) (string, int) {
	if w.TitleSource == store.TitleSourceWriter {
		return neutralTitleTheirs, 0
	}
	return strings.TrimSpace(w.Title), w.Year
}

// requested is the title a request asks for: followed when the request is
// approved (follow), else only asked for (store.RequestTitle) — read from
// TMDB for what it says of it, nothing of anyone's monitoring changed.
func (s *Service) requested(ctx context.Context, kind string, w store.Wanted, approval string) (store.Title, error) {
	if approval == store.ApprovalApproved {
		return s.follow(ctx, kind, w)
	}
	name, year := titleWords(w)
	title, _, err := s.st.RequestTitle(ctx, store.Title{TMDBID: w.TMDBID, Kind: kind, Title: name, Year: year})
	if err != nil {
		return store.Title{}, fmt.Errorf("request %s: %w", w.Title, err)
	}
	s.RequestInventory(title.ID)
	return title, nil
}

// errNoFollow: approving or declining a request that follows no title.
var errNoFollow = errors.New("this request follows no title: there is nothing to approve or decline")

// ApproveRequest approves a request awaiting approval (DecideRequest).
func (s *Service) ApproveRequest(ctx context.Context, id, by string) (store.Wanted, error) {
	return s.DecideRequest(ctx, id, true, store.ApprovalAwaiting, by)
}

// DeclineRequest declines a request awaiting approval (DecideRequest).
func (s *Service) DeclineRequest(ctx context.Context, id, by string) (store.Wanted, error) {
	return s.DecideRequest(ctx, id, false, store.ApprovalAwaiting, by)
}

// DecideRequest records an admin's word on a request that follows a title,
// decided on it as it was — from: awaiting approval, declined or approved;
// awaiting when "" —, at once: of two decisions on one request, one is taken,
// and the other is refused, saying what the request is now (IsDecided).
// Approved — awaiting, or declined before —, its title is followed, its
// episodes made from TMDB, and what it follows is grabbed on its own as the
// search and grab policy allows; a title whose follow ended when the request
// was declined is followed again. Declined — awaiting, or approved before —,
// it stays, saying so, and its title's follow, if it was approved, ends
// (store.UnfollowTitle).
func (s *Service) DecideRequest(ctx context.Context, id string, approve bool, from, by string) (store.Wanted, error) {
	w, err := s.st.GetWanted(ctx, id)
	if err != nil {
		return store.Wanted{}, err
	}
	if w.TitleID == "" {
		return store.Wanted{}, errNoFollow
	}
	if from == "" {
		from = store.ApprovalAwaiting
	}
	to := store.ApprovalDeclined
	if approve {
		to = store.ApprovalApproved
	}
	if err := s.st.DecideWanted(ctx, id, from, to, by); err != nil {
		return store.Wanted{}, err
	}
	if approve {
		if err := s.followApproved(ctx, w.TitleID); err != nil {
			return store.Wanted{}, err
		}
	} else if err := s.st.UnfollowTitle(ctx, w.TitleID); err != nil {
		return store.Wanted{}, err
	}
	s.notify()
	return s.st.GetWanted(ctx, id)
}

// followApproved follows the title an approved request asks for, where no
// request follows it now.
func (s *Service) followApproved(ctx context.Context, titleID string) error {
	title, err := s.st.TitleByID(ctx, titleID)
	if err != nil || title.Followed() {
		return nil
	}
	_, err = s.follow(ctx, title.Kind, store.Wanted{TMDBID: title.TMDBID, Title: title.Title, Year: title.Year})
	return err
}

// IsDecided reports whether a decision on a request was refused because
// another decided it first: its message says what it is now.
func IsDecided(err error) bool { return errors.Is(err, store.ErrDecided) }

// IsNoFollow reports whether an approval was refused because the request
// follows no title.
func IsNoFollow(err error) bool { return errors.Is(err, errNoFollow) }

func (s *Service) createRequest(ctx context.Context, w store.Wanted) (store.Wanted, error) {
	if err := s.st.CreateWanted(ctx, w); err != nil {
		return store.Wanted{}, err
	}
	out, err := s.st.GetWanted(ctx, w.ID)
	if err == nil {
		s.notify()
	}
	return out, err
}

// followStarted is what a request reads as once it follows its title, until
// TMDB was read for it.
func followStarted(kind string) (status, detail string) {
	if kind == "series" {
		return "following", "reading its episodes from TMDB"
	}
	return "pending", "reading its release dates from TMDB"
}

// follow makes acquire follow the title a request names, and asks for it to
// be read from TMDB first.
func (s *Service) follow(ctx context.Context, kind string, w store.Wanted) (store.Title, error) {
	name, year := titleWords(w)
	title, _, err := s.st.FollowTitle(ctx, store.Title{TMDBID: w.TMDBID, Kind: kind, Title: name, Year: year})
	if err != nil {
		return store.Title{}, fmt.Errorf("follow %s: %w", w.Title, err)
	}
	// Its targets are TMDB's (inventory.go); what the library holds of them is
	// the catalog's to say, asked once they are there.
	s.RequestInventory(title.ID)
	return title, nil
}

// RemoveRequest removes a request. The last request that follows a title
// ends its follow (store.UnfollowTitle): a title the request made is not
// hunted any more; one acquire tracked before keeps what it had.
func (s *Service) RemoveRequest(ctx context.Context, id string) error {
	w, err := s.st.GetWanted(ctx, id)
	if err != nil {
		return err
	}
	if err := s.st.DeleteWanted(ctx, id); err != nil {
		return err
	}
	if w.TitleID != "" {
		if err := s.st.UnfollowTitle(ctx, w.TitleID); err != nil {
			return err
		}
	}
	s.notify()
	return nil
}

// errNoName: who asked for a request set without a name.
var errNoName = errors.New("a requester needs a name")

// IsNoName reports whether who asked for a request was refused for naming
// nobody.
func IsNoName(err error) bool { return errors.Is(err, errNoName) }

// SetRequester sets or corrects who asked for a request, by name, and where
// it came from — an admin's word, for a request an admin script handed over
// on someone's behalf. The subject that made the request stays. actor is
// who changed it, for the log, which never says the name.
func (s *Service) SetRequester(ctx context.Context, id string, f OnBehalf, actor string) (store.Wanted, error) {
	name, via := CleanName(f.Name), CleanVia(f.Via)
	if name == "" {
		return store.Wanted{}, errNoName
	}
	if err := s.st.SetRequester(ctx, id, name, via); err != nil {
		return store.Wanted{}, err
	}
	log.Printf("acquire: %s set who asked for request %s", actor, id)
	s.notify()
	return s.st.GetWanted(ctx, id)
}

// ── what a request shows ───────────────────────────────────────────────────

// RequestView is a request as the console shows it. Of one that follows a
// title, the status and the detail are what acquire does with the title now,
// Progress says how far it is, and AutoGrab whether what it waits for is
// grabbed on its own (the search and grab policy). Of a series, AutoGrabAired
// says whether the episodes that aired before it was asked for — its back
// catalogue — are grabbed on their own too, not only the new ones: with
// search.autoGrab, everything missing is; with search.autoGrabNew, every
// episode of a series the request made is one it asked for, while of a
// series acquire tracked before only what aired in the last days and what
// TMDB added since is new.
type RequestView struct {
	store.Wanted
	Progress      *store.Progress `json:"progress,omitempty"`
	AutoGrab      *bool           `json:"autoGrab,omitempty"`
	AutoGrabAired *bool           `json:"autoGrabAired,omitempty"`
	// ExactAirTimes is set of a series request when the policy reads and
	// uses exact air times (exactAirTimes); SearchedFrom is when a requested
	// movie is searched from (searchedFrom). The console reads what its
	// details say of them from these, never from the detail text.
	ExactAirTimes bool       `json:"exactAirTimes,omitempty"`
	SearchedFrom  *time.Time `json:"searchedFrom,omitempty"`
	// SearchAhead is set of a movie request when movieState takes its case
	// of a search start still ahead (from.After(now)), by the clock of the read.
	SearchAhead bool `json:"searchAhead,omitempty"`
}

// requestPolicy is what a request's details need of the policy that the
// request's progress does not say: whether a series' exact air times are on,
// when a requested movie is searched from, and whether that is still ahead at
// now (the case movieState reaches only for a movie neither held, on its way,
// failed nor without a release date).
func requestPolicy(p store.Progress, now time.Time, pol SearchSettings) (exactAirTimes bool, from *time.Time, ahead bool) {
	if p.Kind == "series" {
		return pol.exactAirTimes(), nil, false
	}
	t := p.Movie
	if t == nil {
		return false, nil, false
	}
	from = searchedFrom(t, pol)
	searching := t.State != store.TargetHeld && !store.InFlight(t.State) && t.State != store.TargetFailed && !t.ReleasePending
	return false, from, searching && from != nil && from.After(now)
}

// SeenBy is a request as someone may see it: who asked for it, by name, and
// where it came from are an admin's to see alone. Not even the subject that
// made a request sees them: an admin may name another person on it — the one
// it was handed over for (SetRequester) —, whose name is not theirs to see.
//
// Another system's own error text — of a read of the title's data or of its
// air times, or of a movie's target (its cause) — is an admin's to see alone:
// anyone else gets the code. A request that follows no title has no code: its
// line loses that text (withoutOthersText).
func (v RequestView) SeenBy(by Requester) RequestView {
	// That someone who may not be told of it asked for a title the library
	// holds is an admin's to see alone; to the admin such a request awaits,
	// whatever the library holds of it.
	if v.Wait != nil && v.Wait.Code == store.WaitHeldHidden {
		switch {
		case !by.Admin:
			v.Wait, v.WaitReason = nil, ""
		case v.Approval == store.ApprovalAwaiting && v.Status != "awaiting":
			v.Status, v.Detail = "awaiting", "waiting for an admin's approval: until then nothing of it is searched or grabbed"
		}
	}
	if !by.Admin {
		v.RequestedByName, v.RequestedVia = "", ""
		if v.Progress == nil {
			v.Detail = withoutOthersText(v.Detail)
		}
		if p := v.Progress; p != nil && (p.ReadError != nil || p.AirTimesError != nil || (p.Movie != nil && p.Movie.Cause != nil && p.Movie.Cause.Text != "")) {
			c := *p
			if c.Movie != nil && c.Movie.Cause != nil {
				m := *c.Movie
				m.Cause = m.Cause.WithoutText()
				c.Movie = &m
			}
			if c.ReadError != nil {
				e := *c.ReadError
				e.Text = ""
				c.ReadError = &e
			}
			if c.AirTimesError != nil {
				e := *c.AirTimesError
				e.Text = ""
				c.AirTimesError = &e
			}
			v.Progress = &c
		}
	}
	return v
}

// withoutOthersText is a request's line without what another system said in
// it: the catalog's answer to a hand-over, which names its items, and the text
// of any other sentence a code is known for.
func withoutOthersText(detail string) string {
	if strings.HasPrefix(detail, ingestFailed) {
		return strings.TrimSuffix(ingestFailed, ": ")
	}
	if at := strings.Index(detail, notTakenOver); at >= 0 {
		return detail[:at]
	}
	if c := store.ClassifyTarget(detail); c != nil && c.Text != "" {
		if at := strings.Index(detail, c.Text); at >= 0 {
			return strings.TrimRight(detail[:at], ": (")
		}
	}
	return detail
}

// DetailCause is the cause of the sentence a request's detail is, where the
// detail is its movie's own text (a movie on the way, or failed: movieState)
// and that is one the server knows; nil otherwise.
func (v RequestView) DetailCause() *store.TargetCause {
	if p := v.Progress; p != nil && p.Movie != nil && v.Detail != "" && v.Detail == p.Movie.Detail {
		return p.Movie.Cause
	}
	return nil
}

// ConsoleViews are requests as by may see them in the console: each as
// SeenBy leaves it, and called as the apps call it. TMDB's name, year and
// poster, kept with the request as it was made, are everyone's; without
// them, the words the request was made with, with its year and poster, are
// its writer's and an admin's to see alone. Anyone else reads TMDB's name
// of the title now, read within the requests page's wait (tmdbNames), else
// the apps' neutral words — "A title you asked for" to one who asked for it
// too, "A title someone asked for" to anyone else —, with no year and no
// poster. TMDB is read only for a request the caller would read neutral
// words of.
//
// The account ids on a request (IdsSeenBy) are left out last, once the words
// are read from the real ones.
func (s *Service) ConsoleViews(ctx context.Context, views []RequestView, by Requester) []RequestView {
	views = s.consoleViews(ctx, s.nameLibraries(ctx, s.toldViews(ctx, views, by), by), by)
	for i := range views {
		views[i] = views[i].IdsSeenBy(by)
	}
	return views
}

// IdsSeenBy is a request with the account ids by may see on it: an admin sees
// both; anyone else sees RequestedBy on their own request alone (their own
// subject), and DecidedBy only where a rule decided — an admin's account id
// is an admin's to see. The server reads the real ids; this is the last step
// before an answer is written.
func (v RequestView) IdsSeenBy(by Requester) RequestView {
	if by.Admin {
		return v
	}
	if by.Sub == "" || v.RequestedBy != by.Sub {
		v.RequestedBy = ""
	}
	if !strings.HasPrefix(v.DecidedBy, store.RuleDecider) {
		v.DecidedBy = ""
	}
	return v
}

func (s *Service) consoleViews(ctx context.Context, views []RequestView, by Requester) []RequestView {
	var hidden []RequestView
	var ids []string
	for i := range views {
		views[i] = views[i].SeenBy(by)
		if !wordsSeenBy(by, views[i]) {
			hidden = append(hidden, views[i])
			ids = append(ids, views[i].ID)
		}
	}
	if len(hidden) == 0 {
		return views
	}
	askers := map[string][]store.Asker{}
	if s.st != nil {
		var err error
		if askers, err = s.st.AskersOf(ctx, ids); err != nil {
			// Without them, nobody reads "you asked for": no words shown.
			log.Printf("acquire: who asked for the requests the console lists: %v", err)
		}
	}
	named := s.tmdbNames(ctx, hidden)
	for i, v := range views {
		if wordsSeenBy(by, v) {
			continue
		}
		if d, ok := named[libraryKey(followKind(v.MediaType), v.TMDBID)]; ok {
			v.Title, v.Year, v.PosterURL = plainText(d.Title, 0), d.Year, d.PosterURL
		} else {
			v.Title, v.Year, v.PosterURL = neutralTitleTheirs, 0, ""
			if asked(askers[v.ID], by.Sub) {
				v.Title = neutralTitleYours
			}
		}
		views[i] = v
	}
	return views
}

// wordsSeenBy reports whether by sees the words request v was kept with:
// TMDB's are anyone's, a writer's their own and an admin's.
func wordsSeenBy(by Requester, v RequestView) bool {
	return v.TitleSource == store.TitleSourceTMDB || by.Admin || (by.Sub != "" && by.Sub == v.RequestedBy)
}

// Requests lists the requests, newest first, each as it reads now.
func (s *Service) Requests(ctx context.Context) ([]RequestView, error) {
	rows, err := s.st.ListWanted(ctx)
	if err != nil {
		return nil, err
	}
	return s.views(ctx, rows)
}

// RequestView is one request as it reads now.
func (s *Service) RequestView(ctx context.Context, w store.Wanted) (RequestView, error) {
	out, err := s.views(ctx, []store.Wanted{w})
	if err != nil || len(out) == 0 {
		return RequestView{Wanted: w}, err
	}
	return out[0], nil
}

func (s *Service) views(ctx context.Context, rows []store.Wanted) ([]RequestView, error) {
	var ids []string
	for _, w := range rows {
		if w.TitleID != "" {
			ids = append(ids, w.TitleID)
		}
	}
	progress, err := s.st.TitleProgress(ctx, ids)
	if err != nil {
		return nil, err
	}
	pol := s.grabPolicy(ctx)
	grabs := pol.GrabsAnything()
	now := s.now()
	out := make([]RequestView, 0, len(rows))
	for _, w := range rows {
		v := RequestView{Wanted: w}
		if p, ok := progress[w.TitleID]; ok && w.TitleID != "" {
			p := p
			v.Progress = &p
			v.ExactAirTimes, v.SearchedFrom, v.SearchAhead = requestPolicy(p, now, pol)
			status, detail := requestState(p, now, pol)
			v.Status, v.Detail = approvalState(w, p, status, detail)
			auto := requestAuto(grabs, w, p)
			v.AutoGrab = &auto
			v.Progress.Next = withSearchedFrom(p.Next, auto, pol, now)
			if p.Kind == "series" {
				aired := auto && (pol.AutoGrab || p.FromRequest)
				v.AutoGrabAired = &aired
			}
		}
		out = append(out, v)
	}
	return out, nil
}

// requestAuto reports whether automatic grabs are on for a request: the
// policy grabs anything (grabs), an admin approved it, and nothing of its
// title is left to the missing view or, of a movie, a guessed window.
func requestAuto(grabs bool, w store.Wanted, p store.Progress) bool {
	return grabs && w.Approval == store.ApprovalApproved && !p.HandsOff && (p.Movie == nil || !guessedWindow(*p.Movie))
}

// withSearchedFrom is a series' next episode with the moment an automatic
// grab may take it (openAt), where one would: automatic grabs are on for it
// (auto) and the episode is neither held for the schedule source nor waiting
// for its series' air times to be read. Else it is the episode as it is, with
// no such moment. It is the one place both a request and a title's page tell
// it by.
func withSearchedFrom(n *store.NextEpisode, auto bool, pol SearchSettings, now time.Time) *store.NextEpisode {
	if n == nil {
		return nil
	}
	out := *n
	out.SearchedFrom = nil
	if n.Target == nil || n.Series == nil {
		return &out
	}
	out.SearchedFrom = grabOpensAt(*n.Series, *n.Target, auto, pol, now)
	return &out
}

// autoGrabsFor reports whether automatic grabs are on for a title no request
// speaks for: the policy grabs anything, the title does not await approval and
// a grab takes something of it. One condition for a title's page, a series'
// page and the missing view.
func autoGrabsFor(title store.Title, pol SearchSettings) bool {
	return pol.GrabsAnything() && !title.HeldForApproval() && !title.HandsOff()
}

// grabOpensAt is the one function that tells when an automatic grab may take a
// target: the moment openAt gives, where one would — automatic grabs are on for
// it (auto), it has a window, and it is neither held for the schedule source
// nor waiting for its series' air times to be read. Of a target that counts as
// aired already (its window is not after now) nothing once that moment has
// passed: it is searched, not waiting for a start. Else nil.
func grabOpensAt(title store.Title, t store.Target, auto bool, pol SearchSettings, now time.Time) *time.Time {
	if !auto || t.WindowAt == nil || scheduleHeld(t, pol) || schedulePending(title, t, pol) {
		return nil
	}
	at := openAt(title, t, pol)
	if !t.WindowAt.After(now) && !at.After(now) {
		return nil
	}
	return &at
}

// approvalState is a request's status and detail as an admin's word on it
// leaves them. One awaiting approval says so first, and why where a rule
// could not approve it: of a title a request created, that nothing of it is
// searched or grabbed until then — acquire knows only what TMDB says of it
// —; of a title acquire tracked before, that it goes on with it as before the
// request. A declined one says so alone; one a rule approved, that a rule
// did and which.
func approvalState(w store.Wanted, p store.Progress, status, detail string) (string, string) {
	waiting := "waiting for an admin's approval"
	// Why it waits where that is that someone may not be told of the title is
	// no part of the sentence, which others read too (SeenBy).
	if w.WaitReason != "" && (w.Wait == nil || w.Wait.Code != store.WaitHeldHidden) {
		waiting += " (" + w.WaitReason + ")"
	}
	switch {
	case w.Approval == store.ApprovalDeclined:
		return "declined", "an admin declined it: acquire does not follow it for this request"
	case w.ByRule() && status != "fulfilled":
		if detail == "" {
			return status, ruleWords(w.RuleName, 80)
		}
		return status, clip(ruleWords(w.RuleName, 80)+" · "+detail, 300)
	case w.Approval != store.ApprovalAwaiting || status == "fulfilled":
		return status, detail
	case !p.FromRequest:
		return "awaiting", clip(waiting+"; until then acquire goes on with it as before the request · "+detail, 300)
	}
	known := ""
	switch {
	case p.InventoryErr != "" && (p.InventoryAt == nil || p.InventoryRetryAt != nil):
		known = " · " + notRead("what TMDB says of it", p)
	case p.InventoryAt == nil:
		known = " · reading what TMDB says of it"
	case p.Kind == "series":
		known = " · TMDB lists " + count(p.Seasons, "season", "seasons") + " of it; its episodes are tracked once it is approved"
	case p.Movie != nil && p.Movie.AirDate != nil:
		known = " · " + releaseWords(p.Movie, time.Now())
	}
	return "awaiting", clip(waiting+": until then nothing of it is searched or grabbed"+known, 300)
}

// ApproveForGrab approves a request for a movie awaiting approval that an
// admin grabs — a find & grab, a release picked for it, a link handed over
// —: the grab is their word on it. A series request is grabbed episode by
// episode, never as a whole: none of those approves it.
func (s *Service) ApproveForGrab(ctx context.Context, id, by string) error {
	w, err := s.st.GetWanted(ctx, id)
	if err != nil || w.TitleID == "" || w.Approval != store.ApprovalAwaiting {
		return nil
	}
	if title, err := s.st.TitleByID(ctx, w.TitleID); err != nil || title.Kind != "movie" {
		return nil
	}
	_, err = s.ApproveRequest(ctx, id, by)
	var d *store.DecidedError
	if errors.As(err, &d) && d.Approval == store.ApprovalApproved {
		// Approved meanwhile: what the grab is for.
		return nil
	}
	return err
}

// LegacyStatus is a request's status in the five words a request read in
// before it could follow a title — pending, downloading, packaging,
// fulfilled, failed —, for a client that knows those alone: a request
// waiting for its release, for an admin's approval or following a series
// with nothing on the way is pending; one following a series with episodes
// on the way, downloading; a declined one, failed.
func LegacyStatus(v RequestView) string {
	switch v.Status {
	case "waiting", "awaiting":
		return "pending"
	case "following":
		if v.Progress != nil && v.Progress.OnTheWay > 0 {
			return "downloading"
		}
		return "pending"
	case "declined":
		return "failed"
	}
	return v.Status
}

// RequestStatus is the newest request for a TMDB id, as it reads now, or
// ErrNotFound.
func (s *Service) RequestStatus(ctx context.Context, tmdbID int64) (RequestView, error) {
	w, err := s.st.FindWantedByTMDB(ctx, tmdbID)
	if err != nil {
		return RequestView{}, err
	}
	return s.RequestView(ctx, w)
}

// requestState is the status and the detail of a request that follows a
// title, from how far acquire is with it: a series stays following while it
// runs or misses episodes, and is fulfilled once it ended and the library
// holds every episode; a movie reads as its target is (movieState), searched
// from when the policy opens it to an automatic grab (openAt).
func requestState(p store.Progress, now time.Time, pol SearchSettings) (status, detail string) {
	if p.Kind == "movie" {
		return movieState(p, now, pol)
	}
	switch {
	case p.InventoryErr != "" && (p.Episodes == 0 || p.InventoryRetryAt != nil):
		return "following", clip(notRead("its episodes", p), 300)
	case p.InventoryAt == nil, p.Episodes == 0 && p.Seasons > 0 && !p.EpisodesRead:
		return "following", "reading its episodes from TMDB"
	case p.Episodes == 0 && p.Running:
		return "following", "TMDB lists no episodes of it yet; it is read again on every refresh while it runs"
	case p.Episodes == 0:
		return "following", "TMDB lists no episodes of it, and says it does not run: it is read again weekly"
	case !p.Running && p.Held == p.Episodes:
		return "fulfilled", fmt.Sprintf("complete: all %s are in the library", count(p.Episodes, "episode", "episodes"))
	}
	parts := []string{fmt.Sprintf("%d in the library", p.Held)}
	if p.OnTheWay > 0 {
		parts = append(parts, fmt.Sprintf("%d on the way", p.OnTheWay))
	}
	if p.Missing > 0 {
		m := fmt.Sprintf("%d missing", p.Missing)
		if p.Failed > 0 {
			m += fmt.Sprintf(" (the last grab of %d failed)", p.Failed)
		}
		parts = append(parts, m)
	}
	if p.Unaired > 0 {
		parts = append(parts, fmt.Sprintf("%d not aired yet", p.Unaired))
	}
	detail = count(p.Episodes, "episode", "episodes") + ": " + strings.Join(parts, ", ")
	if !p.HoldingsKnown {
		detail += "; the catalog has not said yet what the library holds of it"
	}
	if p.Next != nil {
		detail += fmt.Sprintf("; next S%02dE%02d on %s", p.Next.Season, p.Next.Episode, p.Next.AirDate.UTC().Format("2006-01-02"))
		// the day it airs
	}
	if !p.Running {
		detail += "; TMDB says it has ended"
	}
	switch {
	case p.HandsOff:
		detail += "; its releases name no season and episode (an anime, a daily show): grabbed from the missing view only"
	case pol.exactAirTimes() && !p.AirTimesRead && p.Missing+p.Unaired > 0:
		detail += "; nothing of it is grabbed on its own until TVmaze's air times of it are read"
		if p.ScheduleErr != "" {
			detail += " (" + p.ScheduleErr + ")"
		}
	case pol.exactAirTimes() && p.AirTimeHolds > 0:
		detail += fmt.Sprintf("; %s held, not grabbed on its own until TVmaze and TMDB agree on it or it has an air time",
			count(p.AirTimeHolds, "episode", "episodes"))
	}
	return "following", clip(detail, 300)
}

// movieState is a requested movie's status, as its target is, saying what
// happens next: while TMDB dates no release of it, it is read again daily;
// it is searched from the day it comes out to watch at home, the air delay
// after the day TMDB dates — or, when TMDB dates it in cinemas only, 90 days
// after it came to cinemas, read again daily meanwhile in case TMDB dates a
// release to watch at home sooner.
func movieState(p store.Progress, now time.Time, pol SearchSettings) (status, detail string) {
	t := p.Movie
	switch {
	case t == nil && p.InventoryErr != "":
		return "pending", clip(notRead("its release dates", p), 300)
	case t == nil:
		return "pending", "reading its release dates from TMDB"
	case t.State == store.TargetHeld && t.HeldPlayable:
		return "fulfilled", "in the library"
	case t.State == store.TargetHeld:
		return "packaging", "in the library; being packaged"
	case store.InFlight(t.State):
		return "downloading", t.Detail
	case t.State == store.TargetFailed:
		return "failed", t.Detail
	case t.ReleasePending:
		return "waiting", "TMDB dates no release of it yet: it is read again daily, and searched once it comes out to watch at home — " +
			fmt.Sprintf("or %d days after it comes to cinemas, if TMDB dates nothing else", int(theatricalWait.Hours()/24))
	}
	from := searchedFrom(t, pol)
	if from != nil && from.After(now) {
		return "waiting", clip(releaseWords(t, now)+"; searched from "+from.UTC().Format("2006-01-02 15:04 UTC")+" on"+guessWords(t), 300)
	}
	detail = releaseWords(t, now)
	if from != nil && t.ReleaseKind == "theatrical" {
		detail += "; searched since " + from.UTC().Format("2006-01-02") + guessWords(t)
	}
	switch t.SearchOutcome {
	case store.SearchFound:
		detail += "; a release was found"
	case store.SearchNone:
		detail += "; searched, nothing found yet"
	case store.SearchError:
		detail += "; the last search failed"
	case store.SearchSeen:
		detail += "; a release turned up in a source's newest releases: searched first"
	default:
		detail += "; not searched yet"
	}
	if !p.HoldingsKnown {
		detail += "; the catalog has not said yet whether the library holds it"
	}
	return "pending", clip(detail, 300)
}

// searchedFrom is when a requested movie is searched from: its window, and
// the air delay after the day it comes out (openAt, as store's autoOpenSQL);
// nil for a movie the import tracks.
func searchedFrom(t *store.Target, pol SearchSettings) *time.Time {
	if t.WindowAt == nil {
		return nil
	}
	at := openAt(store.Title{Kind: "movie"}, *t, pol)
	return &at
}

// releaseWords says when and how a requested movie comes out, or came out:
// "comes out digitally on 2026-11-25", "out on disc since 2026-10-02". One
// TMDB dates in cinemas only says so.
func releaseWords(t *store.Target, now time.Time) string {
	if t.AirDate == nil {
		return "out"
	}
	day := t.AirDate.UTC().Format("2006-01-02")
	past := !t.AirDate.After(now)
	how := map[string]string{"digital": "digitally", "physical": "on disc", "tv": "on TV"}[t.ReleaseKind]
	switch {
	case t.ReleaseKind == "theatrical" && past:
		return "in cinemas since " + day + ", and TMDB dates no release to watch at home"
	case t.ReleaseKind == "theatrical":
		return "comes to cinemas on " + day + ", and TMDB dates no release to watch at home"
	case past && how != "":
		return "out " + how + " since " + day
	case past:
		return "out since " + day
	case how != "":
		return "comes out " + how + " on " + day
	}
	return "comes out on " + day
}

// guessWords says, of a movie whose window is set from its theatrical
// release, how that window came about, that nothing grabs it on its own
// meanwhile, and that it may change.
func guessWords(t *store.Target) string {
	if t.ReleaseKind != "theatrical" {
		return ""
	}
	return fmt.Sprintf(", %d days after it came to cinemas: until TMDB dates one, only an admin grabs it — a release before one is "+
		"most often a recording made in a cinema; TMDB is read again daily", int(theatricalWait.Hours()/24))
}

// notRead says why what TMDB says of a followed title could not be read, and
// when it is read again: every 15 minutes while TMDB does not answer, once a
// TMDB key is configured without one, a week on for a title TMDB does not
// know.
func notRead(what string, p store.Progress) string {
	switch {
	case p.InventoryErr == noTMDB:
		return what + " cannot be read: " + noTMDB
	case p.InventoryAt == nil:
		return fmt.Sprintf("%s could not be read from TMDB yet: %s; tried again every %d minutes until they are",
			what, p.InventoryErr, int(followRetry.Minutes()))
	case p.InventoryRetryAt != nil:
		return what + " could not be read from TMDB: " + p.InventoryErr + "; read again on " + p.InventoryRetryAt.UTC().Format("2006-01-02")
	}
	return what + " could not be read from TMDB: " + p.InventoryErr + "; read again on a later refresh"
}

// count is "1 episode", "13 episodes".
func count(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

// ── a request's grab ───────────────────────────────────────────────────────

// requestTarget is the target a request's grab is for: the movie it
// follows. Nothing for a request that follows nothing (ok false); a series
// request has none — its episodes are grabbed one by one.
func (s *Service) requestTarget(ctx context.Context, w store.Wanted) (store.Target, store.Title, bool, error) {
	if w.TitleID == "" {
		return store.Target{}, store.Title{}, false, nil
	}
	title, err := s.st.TitleByID(ctx, w.TitleID)
	if err != nil {
		return store.Target{}, store.Title{}, true, err
	}
	if title.Kind != "movie" {
		return store.Target{}, title, true, errFollowsSeries
	}
	t, err := s.st.TargetAt(ctx, title.ID, nil, nil)
	if errors.Is(err, store.ErrNotFound) {
		return store.Target{}, title, true, errNotRead
	}
	return t, title, true, err
}
