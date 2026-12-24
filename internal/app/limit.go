package app

// What a person limited to some of the catalog's libraries, or capped at an
// age, is told of the library.
//
// acquire reads the library as its service account, which sees all of it, so
// whatever acquire answers such a person is held to their limit here. Which
// titles they may be told of is the catalog's to say (katalog.Visible), by
// the ids it gave acquire for what it holds. A title it holds and does not
// show them reads, to them, exactly like one it does not hold
// (store.AsNotHeld), and where the catalog cannot say — it is down, or from
// before the libraries — they are told nothing of what it holds. A person
// without a limit, and an admin, are asked nothing about.
//
// Their request for such a title is kept like any other and awaits an admin:
// neither requests.autoApprove nor a rule approves it, then or later, and the
// admin reads that the library holds it, and in which library. A title the
// library does not hold is approved for them as for anyone.
//
// The apps' routes are not held to a limit here (docs/acquire.md): what a
// pass says of one is kept for the notices alone (KeepPassLimit).

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// visibleKept is how long the catalog's word on what a limit shows is kept: a
// list a limited person reads names every tracked title.
const visibleKept = 10 * time.Second

// visibleCache keeps, by limit, what the catalog said of items.
type visibleCache struct {
	mu   sync.Mutex
	kept map[string]*visibleAnswers
}

type visibleAnswers struct {
	until time.Time
	shown map[string]bool
}

// visible are the items among ids a person with the limit l may be told of:
// none where the catalog cannot say. What it said of an item to a limit holds
// for visibleKept.
func (s *Service) visible(ctx context.Context, l *katalog.Limit, ids []string) map[string]bool {
	if len(ids) == 0 || s.kc == nil || l == nil {
		return map[string]bool{}
	}
	key := limitKeyOf(l)
	c, now := &s.shownItems, s.now()
	out := map[string]bool{}
	var ask []string
	slices.Sort(ids)
	c.mu.Lock()
	answers := c.kept[key]
	if answers == nil || !now.Before(answers.until) {
		answers = &visibleAnswers{until: now.Add(visibleKept), shown: map[string]bool{}}
		if c.kept == nil {
			c.kept = map[string]*visibleAnswers{}
		}
		c.kept[key] = answers
	}
	for _, id := range slices.Compact(ids) {
		if shown, known := answers.shown[id]; !known {
			ask = append(ask, id)
		} else if shown {
			out[id] = true
		}
	}
	c.mu.Unlock()
	if len(ask) == 0 {
		return out
	}
	got, err := s.kc.Visible(ctx, ask, l)
	if err != nil {
		log.Printf("acquire: what a limited person may be told of the library is not known, so they are told nothing of it: %v", err)
		return map[string]bool{}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, id := range ask {
		answers.shown[id] = got[id]
		if got[id] {
			out[id] = true
		}
	}
	return out
}

// limitKeyOf names a limit: the same for the same libraries and age.
func limitKeyOf(l *katalog.Limit) string {
	k := *l
	if k.Libraries != nil {
		k.Libraries = append([]string{}, k.Libraries...)
		slices.Sort(k.Libraries)
	}
	b, _ := json.Marshal(k)
	return string(b)
}

// Told is ctx for the reads of acquire's records made for by: for a limited
// person, a title the library holds and they may not be told of reads as one
// it does not hold. titleIDs narrows it to the titles a read is for; none
// named, every tracked title. For anyone else it is ctx, and nothing is
// asked. It is for reads alone.
func (s *Service) Told(ctx context.Context, by Requester, titleIDs ...string) (context.Context, error) {
	if by.Limit == nil || s.st == nil {
		return ctx, nil
	}
	titles, err := s.st.LibraryTitles(ctx, titleIDs...)
	if err != nil {
		return ctx, err
	}
	// The catalog's id of the movie or the series decides, where one is
	// known; else those of what is held of it.
	decides := make([][]string, len(titles))
	var all []string
	for i, t := range titles {
		for _, id := range []string{s.library.get(t.Kind, t.TMDBID), t.Own} {
			if id != "" {
				decides[i] = append(decides[i], id)
			}
		}
		if len(decides[i]) == 0 {
			decides[i] = t.Items
		}
		all = append(all, decides[i]...)
	}
	shown := s.visible(ctx, by.Limit, all)
	var n store.NotHeld
	for i, t := range titles {
		// One the catalog holds as an item without an identity says so of
		// itself, which tells that the library has it.
		unnamed := strings.HasPrefix(t.HoldingsError, withoutIdentityWords)
		if slices.ContainsFunc(decides[i], func(id string) bool { return shown[id] }) || len(decides[i]) == 0 && !unnamed {
			continue
		}
		// A series whose approval was taken back keeps the episodes it was
		// given, as one that is not held does.
		ended := t.Approval != store.ApprovalApproved && t.Approval != "" && t.Kind == "series" && t.Ended
		switch {
		case ended:
			n.Held, n.Ended = append(n.Held, t.TitleID), append(n.Ended, t.TitleID)
		case t.Approval == store.ApprovalApproved, t.Approval == "" && len(decides[i]) == 0:
			n.Held = append(n.Held, t.TitleID)
		case t.Approval == "":
			n.Gone = append(n.Gone, t.TitleID)
		default:
			n.Fresh = append(n.Fresh, t.TitleID)
		}
		if unnamed {
			n.Unnamed = append(n.Unnamed, t.TitleID)
		}
	}
	return store.AsNotHeld(ctx, n), nil
}

// toldViews leaves out of requests, read with Told's ctx, what by may not be
// told of the library that is kept on a request itself.
func (s *Service) toldViews(ctx context.Context, views []RequestView, by Requester) []RequestView {
	if by.Limit == nil {
		return views
	}
	// A request that follows no title names the item its download became.
	var items []string
	for _, v := range views {
		if v.TitleID == "" && v.ItemID != "" {
			items = append(items, v.ItemID)
		}
	}
	shown := s.visible(ctx, by.Limit, items)
	for i := range views {
		v := &views[i]
		switch {
		case v.TitleID != "" && store.Hides(ctx, v.TitleID):
			v.ItemID, v.Wait, v.WaitReason = "", nil, ""
		case v.TitleID == "" && v.ItemID != "" && !shown[v.ItemID]:
			v.ItemID, v.Status, v.Detail, v.Cause = "", "pending", "", nil
		}
	}
	return views
}

// ToldView is one request as toldViews leaves it: what an answer about one
// request says.
func (s *Service) ToldView(ctx context.Context, v RequestView, by Requester) RequestView {
	return s.toldViews(ctx, []RequestView{v}, by)[0]
}

// hiddenAsk is what a limited person's request is for, as the library holds
// it.
type hiddenAsk struct {
	// hidden: the library holds it, as item, and they may not be told of it.
	hidden bool
	item   string
	// unsure: the catalog could not say whether it holds it.
	unsure bool
}

// waits reports whether the request awaits an admin whatever else would
// approve it.
func (a hiddenAsk) waits() bool { return a.hidden || a.unsure }

// askedUnseen says, as a request is made, whether by asks for a title the
// library holds and they may not be told of: by what acquire knows of it,
// else by asking the catalog for its identity. Nobody without a limit is
// asked about.
func (s *Service) askedUnseen(ctx context.Context, by Requester, kind string, tmdbID int64) hiddenAsk {
	if by.Limit == nil || s.kc == nil || s.kc.KatalogURL == "" || kind == "" || tmdbID <= 0 {
		return hiddenAsk{}
	}
	item := s.libraryID(ctx, kind, tmdbID)
	if item == "" {
		var err error
		if kind == "series" {
			var h katalog.SeriesHoldings
			h, err = s.kc.SeriesHoldings(ctx, "tmdb", strconv.FormatInt(tmdbID, 10))
			item = h.SeriesID
		} else {
			var h katalog.MovieHolding
			h, err = s.kc.MovieHoldings(ctx, "tmdb", strconv.FormatInt(tmdbID, 10))
			item = h.ItemID
		}
		switch {
		case errors.Is(err, katalog.ErrNotHeld):
			return hiddenAsk{}
		case err != nil:
			log.Printf("acquire: whether the library holds %s %d, for a limited person's request, is not known: %v", kind, tmdbID, err)
			return hiddenAsk{unsure: true}
		}
	}
	if item == "" {
		return hiddenAsk{}
	}
	// What may approve a request is decided on the catalog's word of now.
	shown, err := s.kc.Visible(ctx, []string{item}, by.Limit)
	if err != nil {
		log.Printf("acquire: whether a limited person may be told of what they ask for is not known: %v", err)
	} else if shown[item] {
		return hiddenAsk{}
	}
	return hiddenAsk{hidden: true, item: item}
}

// How long a library's name the catalog gave for an item is kept, and how
// long that it did not give one: an admin's console reads the requests every
// few seconds.
const (
	libraryNameKept   = 5 * time.Minute
	libraryNameFailed = 30 * time.Second
)

// libraryNameCache keeps, by item, the name of its library ("" for none
// given) until it is asked again.
type libraryNameCache struct {
	mu   sync.Mutex
	kept map[string]keptName
}

type keptName struct {
	name  string
	until time.Time
}

// namesOf are the names of the libraries of items, asked of the catalog with
// token for those not kept, LibrariesBatch at a time.
func (s *Service) namesOf(ctx context.Context, token string, items []string) map[string]string {
	c, now := &s.libraryNames, s.now()
	out := map[string]string{}
	var ask []string
	c.mu.Lock()
	for _, id := range items {
		if k, ok := c.kept[id]; ok && now.Before(k.until) {
			out[id] = k.name
		} else if !slices.Contains(ask, id) {
			ask = append(ask, id)
		}
	}
	c.mu.Unlock()
	failed := false
	for len(ask) > 0 {
		batch := ask[:min(len(ask), katalog.LibrariesBatch)]
		ask = ask[len(batch):]
		var names map[string]string
		kept := libraryNameFailed
		if !failed {
			var err error
			if names, err = s.kc.LibraryNames(ctx, token, batch); err != nil {
				// the batches still to ask are not asked: it would not answer
				log.Printf("acquire: the libraries of the titles held for limited people: %v", err)
				failed = true
			} else {
				kept = libraryNameKept
			}
		}
		c.mu.Lock()
		if c.kept == nil {
			c.kept = map[string]keptName{}
		}
		for _, id := range batch {
			c.kept[id] = keptName{name: names[id], until: now.Add(kept)}
			out[id] = names[id]
		}
		c.mu.Unlock()
	}
	return out
}

// nameLibraries gives an admin, on each waiting request someone asked for
// that the library holds where they may not be told of it, the name of the
// library it is in: asked of the catalog with the admin's own token, as only
// an admin may ask it, and kept a while. Where it cannot be had the request
// says the rest without it.
func (s *Service) nameLibraries(ctx context.Context, views []RequestView, by Requester) []RequestView {
	if !by.Admin || by.Token == "" || s.kc == nil || s.kc.ManagerURL == "" {
		return views
	}
	waits := func(v RequestView) bool {
		return v.Approval == store.ApprovalAwaiting && v.Wait != nil && v.Wait.Code == store.WaitHeldHidden && v.Wait.ItemID != ""
	}
	var items []string
	for _, v := range views {
		if waits(v) {
			items = append(items, v.Wait.ItemID)
		}
	}
	if len(items) == 0 {
		return views
	}
	names := s.namesOf(ctx, by.Token, items)
	for i := range views {
		if waits(views[i]) && names[views[i].Wait.ItemID] != "" {
			c := *views[i].Wait
			c.Library = names[c.ItemID]
			views[i].Wait = &c
		}
	}
	return views
}

// downloadsOf leaves out of downloads the ones of titles by may not be told
// the library holds. Of a download that stands for no tracked title nothing
// says what it may tell: a limited person reads those of their own requests
// alone, and not of one whose title is in a library they may not be told of,
// which reads to them as waiting.
func (s *Service) downloadsOf(ctx context.Context, downloads []store.Download, by Requester) ([]store.Download, error) {
	if by.Limit == nil || s.st == nil {
		return downloads, nil
	}
	var subjects []string
	for _, d := range downloads {
		subjects = append(subjects, d.TitleID, d.WantedID)
	}
	titleOf, err := s.st.TitlesOfSubjects(ctx, subjects)
	if err != nil {
		return nil, err
	}
	title := func(d store.Download) string {
		if id := titleOf[d.TitleID]; id != "" {
			return id
		}
		return titleOf[d.WantedID]
	}
	var ids, titleless []string
	for _, d := range downloads {
		if id := title(d); id != "" {
			ids = append(ids, id)
		} else if d.WantedID != "" {
			titleless = append(titleless, d.WantedID)
		}
	}
	own, err := s.st.AskedAmong(ctx, by.Sub, titleless)
	if err != nil {
		return nil, err
	}
	var items []string
	for _, item := range own {
		if item != "" {
			items = append(items, item)
		}
	}
	shown := s.visible(ctx, by.Limit, items)
	told := ctx
	if len(ids) > 0 {
		if told, err = s.Told(ctx, by, ids...); err != nil {
			return nil, err
		}
	}
	out := []store.Download{}
	for _, d := range downloads {
		if id := title(d); id != "" {
			if !store.Hides(told, id) {
				out = append(out, d)
			}
		} else if item, mine := own[d.WantedID]; mine && (item == "" || shown[item]) {
			out = append(out, d)
		}
	}
	return out, nil
}

// ShowsDownload reports whether a download's live event is by's to read.
func (s *Service) ShowsDownload(ctx context.Context, d store.Download, by Requester) bool {
	out, err := s.downloadsOf(ctx, []store.Download{d}, by)
	if err != nil {
		log.Printf("acquire: whether a download's event may be sent: %v", err)
		return false
	}
	return len(out) == 1
}

// History is the newest entries of the history as by may read them, limit at
// the most: a limited person reads those of titles they may be told of; one
// that stands for no title acquire tracks is left out for them, since nothing
// says what it may tell. An entry's reason is in plain words to anyone but an
// admin (store.PlainLine).
func (s *Service) History(ctx context.Context, by Requester, limit int) ([]map[string]any, error) {
	out, err := s.history(ctx, by, limit)
	if err != nil || by.Admin {
		return out, err
	}
	for _, h := range out {
		if reason, ok := h["reason"].(string); ok {
			h["reason"] = store.PlainLine(reason)
		}
	}
	return out, nil
}

func (s *Service) history(ctx context.Context, by Requester, limit int) ([]map[string]any, error) {
	if by.Limit == nil {
		return s.st.RecentHistory(ctx, limit)
	}
	told, err := s.Told(ctx, by)
	if err != nil {
		return nil, err
	}
	return s.st.HistoryOfTitles(told, limit)
}

// ToldSubtitles is ctx for the reads of the subtitle work made for by: a
// limited person reads the items they may be told of alone.
func (s *Service) ToldSubtitles(ctx context.Context, by Requester) (context.Context, error) {
	if by.Limit == nil || s.st == nil {
		return ctx, nil
	}
	items, err := s.st.SubtitleItems(ctx)
	if err != nil {
		return ctx, err
	}
	shown := s.visible(ctx, by.Limit, items)
	var only []string
	for id := range shown {
		only = append(only, id)
	}
	return store.OnlyItems(ctx, only), nil
}

// ShowsItem reports whether by may be told of the catalog's item.
func (s *Service) ShowsItem(ctx context.Context, itemID string, by Requester) bool {
	return by.Limit == nil || s.visible(ctx, by.Limit, []string{itemID})[itemID]
}

// What is kept of a person's limit is ordered by when a token of theirs said
// it: the token's issue time (iat). The time of the sign-in (auth_time) does
// not order it: it stays the same as a token is renewed, and a changed limit
// arrives with a renewal; a pass does not name it either.
//
// A pass's own iat is when portal-api made it, for the call, from a token
// that may have been issued well before. So what a pass says was true at some
// time in the passTokenAge before it, and where that leaves open whether it
// is newer than what is kept, the stricter of both holds (store.KeepLimit).
const (
	// limitKeepWithin is how long keeping a limit may hold up a call.
	limitKeepWithin = 1500 * time.Millisecond
	// limitRemembered is how long a replica remembers what it kept: a call
	// that says the same of the same time is not written again within it.
	limitRemembered = time.Minute
	// passTokenAge is the oldest a token is taken to be when a pass is made
	// from it: 5 minutes with the bundled realm, more elsewhere.
	passTokenAge = 2 * time.Hour
	// limitClocks is how far the clocks that date a pass and a token may
	// differ.
	limitClocks = 5 * time.Second
	// PassLimitKept is how long what a pass said is kept: somebody limited
	// later is answered nothing of acquire in the apps, so no call says so.
	PassLimitKept = 24 * time.Hour
)

// limitMemory is, by person, what was last kept as this replica was told it.
type limitMemory struct {
	mu   sync.Mutex
	kept map[string]rememberedLimit
}

type rememberedLimit struct {
	said  string // the limit, and the times it was said for
	until time.Time
}

// KeepLimit keeps by's limit, or that they have none, for what is told to
// them when they are not calling (the "ready" notices). It is for a call made
// with their own token; one of the apps carries a pass (KeepPassLimit). A
// token that does not say when it was issued, or that is dated ahead by more
// than limitClocks, may be as old as a pass's, and is no newer than now.
func (s *Service) KeepLimit(ctx context.Context, by Requester) {
	if by.Apps {
		return
	}
	said, latest := store.SaidLimit{From: by.Issued, To: by.Issued}, s.now().Add(limitClocks)
	if by.Issued.IsZero() || by.Issued.After(latest) {
		said.From, said.To = s.now().Add(-passTokenAge), latest
	}
	s.keepLimit(ctx, by.Sub, by.Limit, said)
}

// KeepPassLimit keeps what a pass made at made said of sub's limit, nil for
// none, for PassLimitKept. It is for a pass that says it: one that does not
// is no word of any limit.
func (s *Service) KeepPassLimit(ctx context.Context, sub string, l *katalog.Limit, made time.Time) {
	s.keepLimit(ctx, sub, l, store.SaidLimit{From: made.Add(-passTokenAge), To: made.Add(limitClocks),
		Until: made.Add(PassLimitKept)})
}

// keepLimit keeps the limit l of sub as said has its times. It holds the call
// up no longer than limitKeepWithin, and never fails it.
func (s *Service) keepLimit(ctx context.Context, sub string, l *katalog.Limit, said store.SaidLimit) {
	if s.st == nil || sub == "" {
		return
	}
	if l != nil {
		// In one order, so that the same libraries read as the same limit.
		in := *l
		in.Libraries = slices.Clone(l.Libraries)
		slices.Sort(in.Libraries)
		in.Libraries = slices.Compact(in.Libraries)
		l = &in
	}
	said.Limit = l
	body, err := json.Marshal(said)
	if err != nil {
		return
	}
	m, now := &s.limits, s.now()
	m.mu.Lock()
	known, ok := m.kept[sub]
	m.mu.Unlock()
	if ok && known.said == string(body) && now.Before(known.until) {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, limitKeepWithin)
	defer cancel()
	if err := s.st.KeepLimit(ctx, sub, said); err != nil {
		log.Printf("acquire: a person's limit was not kept: %v", err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.kept == nil {
		m.kept = map[string]rememberedLimit{}
	}
	m.kept[sub] = rememberedLimit{said: string(body), until: now.Add(limitRemembered)}
}
