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
// admin reads that the library holds it, and in which library.
//
// The apps' routes name no limit (portal-api's pass carries none): they are
// not held to one here (docs/acquire.md).

import (
	"context"
	"errors"
	"log"
	"slices"
	"strconv"

	"github.com/laedeli/acquire/internal/katalog"
	"github.com/laedeli/acquire/internal/store"
)

// visible are the items among ids a person with the limit l may be told of:
// none where the catalog cannot say.
func (s *Service) visible(ctx context.Context, l *katalog.Limit, ids []string) map[string]bool {
	if len(ids) == 0 || s.kc == nil {
		return map[string]bool{}
	}
	slices.Sort(ids)
	out, err := s.kc.Visible(ctx, slices.Compact(ids), l)
	if err != nil {
		log.Printf("acquire: what a limited person may be told of the library is not known, so they are told nothing of it: %v", err)
		return map[string]bool{}
	}
	return out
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
	s.keepLimit(ctx, by)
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
		if len(decides[i]) == 0 || slices.ContainsFunc(decides[i], func(id string) bool { return shown[id] }) {
			continue
		}
		switch t.Approval {
		case "":
			n.Gone = append(n.Gone, t.TitleID)
		case store.ApprovalApproved:
			n.Held = append(n.Held, t.TitleID)
		default:
			n.Fresh = append(n.Fresh, t.TitleID)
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
			v.ItemID, v.Status, v.Detail = "", "pending", ""
		}
	}
	return views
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
	if item == "" || s.visible(ctx, by.Limit, []string{item})[item] {
		return hiddenAsk{}
	}
	return hiddenAsk{hidden: true, item: item}
}

// nameLibraries gives an admin, on each request someone asked for that the
// library holds where they may not be told of it, the name of the library it
// is in: asked of the catalog with the admin's own token, as only an admin
// may ask it. Where it cannot be had the request says the rest without it.
func (s *Service) nameLibraries(ctx context.Context, views []RequestView, by Requester) []RequestView {
	if !by.Admin || by.Token == "" || s.kc == nil || s.kc.ManagerURL == "" {
		return views
	}
	var items []string
	for _, v := range views {
		if v.Wait != nil && v.Wait.Code == store.WaitHeldHidden && v.Wait.ItemID != "" {
			items = append(items, v.Wait.ItemID)
		}
	}
	if len(items) == 0 {
		return views
	}
	names, err := s.kc.LibraryNames(ctx, by.Token, items)
	if err != nil {
		log.Printf("acquire: the libraries of the titles held for limited people: %v", err)
		return views
	}
	for i := range views {
		if w := views[i].Wait; w != nil && w.Code == store.WaitHeldHidden && names[w.ItemID] != "" {
			c := *w
			c.Library = names[w.ItemID]
			views[i].Wait = &c
		}
	}
	return views
}

// downloadsOf leaves out of downloads the ones of titles by may not be told
// the library holds.
func (s *Service) downloadsOf(ctx context.Context, downloads []store.Download, by Requester) ([]store.Download, error) {
	if by.Limit == nil || s.st == nil {
		return downloads, nil
	}
	var subjects []string
	for _, d := range downloads {
		if d.TitleID == "" && d.WantedID != "" {
			subjects = append(subjects, d.WantedID)
		}
	}
	titleOf, err := s.st.TitlesOfSubjects(ctx, subjects)
	if err != nil {
		return nil, err
	}
	title := func(d store.Download) string {
		if d.TitleID != "" {
			return d.TitleID
		}
		return titleOf[d.WantedID]
	}
	var ids []string
	for _, d := range downloads {
		if id := title(d); id != "" {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return downloads, nil
	}
	told, err := s.Told(ctx, by, ids...)
	if err != nil {
		return nil, err
	}
	out := []store.Download{}
	for _, d := range downloads {
		if id := title(d); id == "" || !store.Hides(told, id) {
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

// History is the newest entries of the history as by may read them: a limited
// person reads those of titles they may be told of; one that stands for no
// title acquire tracks is left out for them, since nothing says what it may
// tell.
func (s *Service) History(ctx context.Context, by Requester, limit int) ([]map[string]any, error) {
	entries, err := s.st.RecentHistory(ctx, limit)
	if err != nil || by.Limit == nil {
		return entries, err
	}
	var subjects []string
	for _, e := range entries {
		subject, _ := e["subject"].(string)
		subjects = append(subjects, subject)
	}
	titleOf, err := s.st.TitlesOfSubjects(ctx, subjects)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, id := range titleOf {
		ids = append(ids, id)
	}
	told := ctx
	if len(ids) > 0 {
		if told, err = s.Told(ctx, by, ids...); err != nil {
			return nil, err
		}
	}
	out := []map[string]any{}
	for _, e := range entries {
		subject, _ := e["subject"].(string)
		if id := titleOf[subject]; id != "" && !store.Hides(told, id) {
			out = append(out, e)
		}
	}
	return out, nil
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

// keepLimit keeps a limited person's limit for what is told to them when they
// are not calling (the "ready" notices).
func (s *Service) keepLimit(ctx context.Context, by Requester) {
	if s.st == nil || by.Sub == "" || by.Limit == nil {
		return
	}
	if err := s.st.KeepLimit(ctx, by.Sub, by.Limit); err != nil {
		log.Printf("acquire: a person's limit was not kept: %v", err)
	}
}
