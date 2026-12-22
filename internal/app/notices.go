package app

import (
	"context"
	"errors"
	"log"
	"net/http"
	"regexp"
	"strconv"
	"time"

	"github.com/laedeli/acquire/internal/config"
	"github.com/laedeli/acquire/internal/events"
	"github.com/laedeli/acquire/internal/gateway"
	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/portal"
	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// The "ready" notice: when the library first holds what a request asked for
// — a movie packaged, a series' first episode packaged since —, each person
// who asked for it is told, once, by a notice acquire posts to portal-api
// with its service account. A notice names the library's title by the
// catalog's id of it, which opens the app's own title page; where that is not
// known, it opens acquire's own page of the title in the apps (the detail
// contribution "title").
//
// A notice is made by the catalog's packaged event, kept in the store
// (request_notices) and posted by RunReadyNotices: a restart loses none,
// portal-api's limits are waited out, and a person is told of a request
// once, whatever events follow. A request an admin declined tells nobody.
// Posting is at least once: a post whose answer is lost on the way — acquire
// stopped, the call timed out — is posted again. A replica holds what it
// posts under its own claim for a lease, and one whose lease ran out holds
// nothing (store.HoldNotice): one replica at a time posts a notice, while
// the replicas' clocks agree within the lease.
//
// What a notice calls its title is TMDB's name of it, kept with the request
// as it was made, else read from TMDB as the notice is posted; never the
// words the request was made with, which are their writer's, to anyone else.
// While TMDB fails, the notice waits for it; past noticeMaxAge, or where TMDB
// has no name of the title, it calls it with neutral words.
//
// What no try fixes puts a notice off without counting a try: TMDB failing,
// and acquire's token refused (401, 403), which the deployment fixes
// (docs/deploying.md). Each waits as long as the notice is old, a minute at
// the least and noticePauseMax at the most, until it is noticeMaxAge old.

// NoticePoster posts a notice to one person (portal.Client).
type NoticePoster interface {
	Enabled() bool
	PostNotice(ctx context.Context, n portal.Notice) error
}

const (
	// noticeSettle is how long after its event a notice is first posted:
	// the holdings of a series are read meanwhile, and with them the
	// catalog's id of it.
	noticeSettle = time.Minute
	// noticeAwaitItem is how long a series' notice waits for the catalog's
	// id of it before it opens acquire's page of the title instead.
	noticeAwaitItem = 15 * time.Minute
	// noticeEvery is how often the notices due are looked for, besides a
	// wake-up when one is made.
	noticeEvery = 30 * time.Second
	// noticeBatch is how many are claimed at once, and noticeLease how long
	// a replica holds them while it posts them.
	noticeBatch = 20
	noticeLease = 5 * time.Minute
	// noticeTries is how many failed tries a notice is given; noticeBackoff
	// the wait after the first, doubled after each, noticeBackoffMax at the
	// most.
	noticeTries      = 8
	noticeBackoff    = time.Minute
	noticeBackoffMax = 2 * time.Hour
	// noticeWaitMax is the longest portal-api asking to wait (a 429's
	// Retry-After) puts a notice off by; noticePostMax the longest a post
	// takes, well within the lease.
	noticeWaitMax = time.Hour
	noticePostMax = time.Minute
	// noticeMaxAge is how long after it was made a notice waits at the most
	// for what no try fixes: TMDB's name of its title, a token portal-api
	// takes. noticePauseMax is the longest such a wait puts it off by at once.
	noticeMaxAge   = 7 * 24 * time.Hour
	noticePauseMax = time.Hour
	// The most a notice's title and body say, as portal-api takes them.
	noticeTitleMax = 80
	noticeBodyMax  = 280
)

// noticeItem is what portal-api takes as a catalog item's id.
var noticeItem = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,127}$`)

// UseNotices makes acquire post its "ready" notices with p. Without it, or
// with one not enabled, none is made.
func (s *Service) UseNotices(p NoticePoster) { s.notices = p }

// NoticeTokens is what acquire posts its "ready" notices with: a client of
// their own where cfg names one (ACQUIRE_NOTICE_CLIENT_ID), else service,
// the service account's tokens. Either needs the zaentrum-addon role and to
// name acquire (docs/deploying.md).
func NoticeTokens(cfg config.Config, service *gateway.TokenSource) *gateway.TokenSource {
	if id, secret := cfg.NoticeClient(); id != cfg.SvcClientID {
		return gateway.NewTokenSource(cfg.SvcTokenURL, id, secret)
	}
	return service
}

func (s *Service) noticesOn() bool {
	return s.st != nil && s.notices != nil && s.notices.Enabled()
}

func (s *Service) wakeNotices() {
	select {
	case s.noticeWake <- struct{}{}:
	default:
	}
}

// readyFromEvent makes the "ready" notices of the request a packaged item
// serves: the request for the movie or the series its identities name, and
// a request whose download became the item.
func (s *Service) readyFromEvent(ctx context.Context, ev events.ItemEvent) {
	if !s.noticesOn() || ev.ItemID == "" {
		return
	}
	var serves []store.Wanted
	item := ""
	if h, ok := holdingOf(ev, true); ok && h.TMDBID > 0 {
		kind := "movie"
		if h.Kind == "episode" {
			kind = "series"
		} else {
			item = ev.ItemID
		}
		if w, err := s.st.FindRequestFor(ctx, h.TMDBID, mediaTypesOf(kind)); err == nil {
			serves = append(serves, w)
		}
	}
	if w, err := s.st.FindWantedByItemID(ctx, ev.ItemID); err == nil && (len(serves) == 0 || serves[0].ID != w.ID) {
		serves = append(serves, w)
		if followKind(w.MediaType) != "series" {
			item = ev.ItemID
		}
	}
	for _, w := range serves {
		s.queueReady(ctx, w, item)
	}
}

// queueReady makes a request's "ready" notice for each who asked for it and
// was not told yet; item is the catalog's id of its title, where the event
// names it.
func (s *Service) queueReady(ctx context.Context, w store.Wanted, item string) {
	kind := followKind(w.MediaType)
	if kind == "" || w.TMDBID <= 0 || w.Approval == store.ApprovalDeclined {
		return
	}
	askers, err := s.st.AskersOf(ctx, []string{w.ID})
	if err != nil {
		log.Printf("acquire: who asked for request %s, to tell them it is ready: %v", w.ID, err)
		return
	}
	subs := make([]string, 0, len(askers[w.ID]))
	for _, a := range askers[w.ID] {
		subs = append(subs, a.Sub)
	}
	now := s.now()
	n, err := s.st.QueueNotices(ctx, w, kind, item, subs, now.Add(noticeSettle), now)
	switch {
	case err != nil:
		log.Printf("acquire: the ready notices of request %s were not made: %v", w.ID, err)
	case n > 0:
		log.Printf("acquire: request %s is ready: %d notice(s) to post", w.ID, n)
		s.wakeNotices()
	}
}

// RunReadyNotices posts the notices due, on a wake-up and every noticeEvery,
// until ctx ends. Without a poster it does nothing.
func (s *Service) RunReadyNotices(ctx context.Context) {
	if !s.noticesOn() {
		return
	}
	for {
		s.PostDueNotices(ctx)
		select {
		case <-ctx.Done():
			return
		case <-s.noticeWake:
		case <-time.After(noticeEvery):
		}
	}
}

// PostDueNotices posts the notices due now, batch by batch, and answers how
// many it posted. portal-api asking it to wait puts the rest of the batch
// off by as long.
func (s *Service) PostDueNotices(ctx context.Context) int {
	posted := 0
	pass := noticePass{tmdbFailed: map[string]error{}}
	for ctx.Err() == nil {
		due, err := s.st.ClaimNotices(ctx, s.now(), noticeBatch, noticeLease)
		if err != nil {
			log.Printf("acquire: the ready notices due: %v", err)
			return posted
		}
		if len(due) == 0 {
			return posted
		}
		for i, n := range due {
			ok, wait := s.postReady(ctx, n, pass)
			if ok {
				posted++
			}
			if wait > 0 {
				for _, rest := range due[i+1:] {
					s.noticeLater(ctx, rest, s.now().Add(wait), "portal-api asked to wait", false)
				}
				return posted
			}
		}
	}
	return posted
}

// noticePass is what one pass of the notices due remembers: TMDB's read of
// a title that failed, by "kind:tmdb", so each notice of the title after it
// waits for TMDB without reading it again — one read for all of a request's
// askers, not appsTMDBWait for each, while TMDB hangs.
type noticePass struct {
	tmdbFailed map[string]error
}

// postReady posts one notice: ok when portal-api took it; wait, how long
// portal-api asked to wait before the next.
func (s *Service) postReady(ctx context.Context, n store.ReadyNotice, pass noticePass) (ok bool, wait time.Duration) {
	now := s.now()
	age := now.Sub(n.CreatedAt)
	item := n.Item
	if item == "" {
		item = s.libraryID(ctx, n.Kind, n.TMDBID)
	}
	if !noticeItem.MatchString(item) {
		item = ""
	}
	send, names := s.mayTell(ctx, n, item, age)
	if !send {
		return false, 0
	}
	var notice portal.Notice
	switch {
	case !names:
		// Nothing says what the person may be told: the notice names no
		// title, and opens none.
		notice = readyNotice(n, neutralTitleYours, "")
		notice.Open = nil
	default:
		if item == "" && n.Kind == "series" && age < noticeAwaitItem {
			// The series' holdings are read soon after its episode came in,
			// and with them the catalog's id of it.
			s.noticeLater(ctx, n, now.Add(noticeSettle), "waiting for the catalog's id of the series", false)
			return false, 0
		}
		title, named := s.noticeTitle(ctx, n, age, pass)
		if !named {
			s.noticeLater(ctx, n, now.Add(noticePause(age)), "waiting for TMDB's name of the title", false)
			return false, 0
		}
		notice = readyNotice(n, title, item)
	}
	// Held again as it is posted: a batch that outlived its lease, which
	// another replica claimed since, posts nothing.
	held, err := s.st.HoldNotice(ctx, n, s.now(), noticeLease)
	switch {
	case err != nil:
		log.Printf("acquire: the ready notice of request %s, to hold it as it is posted: %v", n.WantedID, err)
		return false, 0
	case !held:
		log.Printf("acquire: the ready notice of request %s is another replica's to post now", n.WantedID)
		return false, 0
	}
	err = s.postNotice(ctx, notice)
	var refused *portal.Refused
	if errors.As(err, &refused) && refused.Status == http.StatusBadRequest && notice.Open != nil {
		// A portal-api from before 19.C6 takes no notice that opens a page
		// of acquire's own: posted once more, it names nothing to open.
		s.openRefused.Do(func() {
			log.Printf("acquire: portal-api refused a ready notice that opens acquire's page of a title (%s): such notices "+
				"are posted naming nothing to open until portal-api takes them (19.C6)", refused.Said)
		})
		notice.Open = nil
		err = s.postNotice(ctx, notice)
	}
	switch {
	case err == nil:
		if ok, err := s.st.NoticePosted(ctx, n, now); err != nil || !ok {
			log.Printf("acquire: the ready notice of request %s was posted, and not recorded (another replica's now: %v): %v",
				n.WantedID, !ok, err)
		}
		return true, 0
	case errors.As(err, &refused) && refused.Final():
		log.Printf("acquire: the ready notice of request %s is refused for good, not tried again: portal-api answered %d: %s",
			n.WantedID, refused.Status, refused.Said)
		s.noticeGivenUp(ctx, n, now, err)
		return false, 0
	case (errors.As(err, &refused) && refused.Status == http.StatusTooManyRequests || tokenRefused(err)) && age >= noticeMaxAge:
		log.Printf("acquire: the ready notice of request %s is given up on, %s after it was made: %v", n.WantedID, noticeMaxAge, err)
		s.noticeGivenUp(ctx, n, now, err)
		return false, 0
	case errors.As(err, &refused) && refused.Status == http.StatusTooManyRequests:
		// Bounded: a wait portal-api names past an hour, or none at all,
		// puts the notice off by an hour at the most, or a second.
		wait = min(max(refused.RetryAfter, time.Second), noticeWaitMax)
		s.noticeLater(ctx, n, now.Add(wait), err.Error(), false)
		return false, wait
	case tokenRefused(err):
		// The service account is not set up to post (docs/deploying.md),
		// which an admin fixes meanwhile: no try of the notice is used up.
		pause := noticePause(age)
		log.Printf("acquire: the ready notice of request %s, put off by %s, no try counted: %v", n.WantedID, pause, err)
		s.noticeLater(ctx, n, now.Add(pause), err.Error(), false)
		return false, 0
	case n.Tries+1 >= noticeTries:
		log.Printf("acquire: the ready notice of request %s is given up on after %d tries: %v", n.WantedID, noticeTries, err)
		s.noticeGivenUp(ctx, n, now, err)
		return false, 0
	}
	log.Printf("acquire: the ready notice of request %s, try %d of %d: %v", n.WantedID, n.Tries+1, noticeTries, err)
	backoff := noticeBackoff << min(n.Tries, 10)
	s.noticeLater(ctx, n, now.Add(min(backoff, noticeBackoffMax)), err.Error(), true)
	return false, 0
}

// mayTell reports whether notice n is sent, and whether it may name its
// title, by what is kept of the person's limit (limit.go). Without a limit
// both, asked nothing. A limited person is told once the catalog shows them
// the title; a notice of one it does not show them is given up, and one the
// catalog cannot say of waits, as long as a notice does. Of a person whose
// limit is not known — no call said it, or a pass did longer than
// PassLimitKept ago — it is sent and names no title.
func (s *Service) mayTell(ctx context.Context, n store.ReadyNotice, item string, age time.Duration) (send, names bool) {
	var l katalog.Limit
	kept, err := s.st.KeptLimit(ctx, n.Sub, s.now(), &l)
	switch {
	case err != nil:
		s.noticeLater(ctx, n, s.now().Add(noticePause(age)), "the person's limit could not be read", false)
		return false, false
	case !kept:
		return true, false
	case l.Libraries == nil && l.MaxRating == nil:
		return true, true
	}
	why := errors.New("the catalog's id of the title is not known")
	if item != "" && s.kc != nil {
		var shown map[string]bool
		if shown, why = s.kc.Visible(ctx, []string{item}, &l); why == nil {
			if shown[item] {
				return true, true
			}
			s.noticeGivenUp(ctx, n, s.now(), errors.New("not a title of the person's"))
			return false, false
		}
	}
	if age >= noticeMaxAge {
		s.noticeGivenUp(ctx, n, s.now(), why)
		return false, false
	}
	s.noticeLater(ctx, n, s.now().Add(noticePause(age)), "waiting to learn whether the person may be told", false)
	return false, false
}

// postNotice posts one notice, within noticePostMax.
func (s *Service) postNotice(ctx context.Context, notice portal.Notice) error {
	ctx, cancel := context.WithTimeout(ctx, noticePostMax)
	defer cancel()
	return s.notices.PostNotice(ctx, notice)
}

// tokenRefused reports whether err is acquire's token refused: by portal-api
// (401, 403: the client lacks the zaentrum-addon role, or names another
// addon), or by the token endpoint (the client is not set up in the realm).
func tokenRefused(err error) bool {
	var refused *portal.Refused
	if errors.As(err, &refused) {
		return refused.Status == http.StatusUnauthorized || refused.Status == http.StatusForbidden
	}
	var te *gateway.TokenError
	return errors.As(err, &te) && (te.Status == http.StatusBadRequest || te.Status == http.StatusUnauthorized ||
		te.Status == http.StatusForbidden)
}

// noticePause is how long what no try fixes puts a notice of age off by: as
// long as it is old, so the waits double, noticeBackoff at the least and
// noticePauseMax at the most.
func noticePause(age time.Duration) time.Duration {
	return min(max(age, noticeBackoff), noticePauseMax)
}

func (s *Service) noticeLater(ctx context.Context, n store.ReadyNotice, next time.Time, why string, failed bool) {
	if ok, err := s.st.NoticeLater(ctx, n, next, why, failed); err != nil || !ok {
		log.Printf("acquire: the ready notice of request %s, to put it off (another replica's now: %v): %v", n.WantedID, !ok, err)
	}
}

func (s *Service) noticeGivenUp(ctx context.Context, n store.ReadyNotice, at time.Time, why error) {
	if ok, err := s.st.NoticeGivenUp(ctx, n, at, why.Error()); err != nil || !ok {
		log.Printf("acquire: the ready notice of request %s, to give it up (another replica's now: %v): %v", n.WantedID, !ok, err)
	}
}

// noticeTitle is what notice n of age calls its title, and whether it is
// to be posted now: TMDB's name of it, kept with the request as it was made,
// else read from TMDB now (appsTMDBWait at the most). Where TMDB has none —
// off, not knowing the id, naming it with nothing to show —, the words the
// request was made with go to their writer alone, and anyone else is told
// of it with neutral words (""). Where TMDB fails or is slow, the notice
// waits for it (false), until it is noticeMaxAge old. A read that failed
// earlier in the pass is not tried again in it (noticePass).
func (s *Service) noticeTitle(ctx context.Context, n store.ReadyNotice, age time.Duration, pass noticePass) (string, bool) {
	if n.TitleSource == store.TitleSourceTMDB {
		return n.Title, true
	}
	key := libraryKey(n.Kind, n.TMDBID)
	err, failed := pass.tmdbFailed[key]
	var d tmdb.Details
	if !failed {
		named, cancel := context.WithTimeout(ctx, appsTMDBWait)
		d, err = s.tmdbNamed(named, n.Kind, n.TMDBID)
		cancel()
		if err != nil && pass.tmdbFailed != nil {
			pass.tmdbFailed[key] = err
		}
	}
	switch {
	case err == nil:
		return d.Title, true
	case errors.Is(err, ErrTMDBOff), errors.Is(err, ErrUnknownTitle), errors.Is(err, ErrTMDBNoName):
	case age < noticeMaxAge:
		if !failed {
			log.Printf("acquire: TMDB's name of %s %d, for the ready notice of request %s, waited for: %v", n.Kind, n.TMDBID,
				n.WantedID, tmdb.Quiet(err))
		}
		return "", false
	case !failed:
		log.Printf("acquire: TMDB's name of %s %d, for the ready notice of request %s, not waited for past %s: %v", n.Kind,
			n.TMDBID, n.WantedID, noticeMaxAge, tmdb.Quiet(err))
	}
	if w, err := s.st.GetWanted(ctx, n.WantedID); err == nil && w.RequestedBy != "" && w.RequestedBy == n.Sub {
		return n.Title, true
	}
	return "", true
}

// readyNotice is what a notice says: that the title is in the library, and
// where it opens — the library's title (item), else acquire's page of it.
// Its title is plain text on one line, 80 characters at the most with " is
// ready", as portal-api takes one.
func readyNotice(n store.ReadyNotice, title, item string) portal.Notice {
	title = plainText(title, noticeTitleMax-len(" is ready"))
	if title == "" {
		title = neutralTitleYours
	}
	body := "It is in the library now."
	if n.Kind == "series" {
		body = "Its episodes are coming into the library now."
	}
	out := portal.Notice{Sub: n.Sub, Title: title + " is ready", Body: cutText(body, noticeBodyMax)}
	if item != "" {
		out.ItemID = item
		return out
	}
	out.Open = &portal.Open{Key: "title", With: map[string]string{"kind": n.Kind, "tmdb": strconv.FormatInt(n.TMDBID, 10)}}
	return out
}
