package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"regexp"
	"sort"
	"strconv"
	"time"

	"github.com/laedeli/acquire/internal/store"
	"github.com/laedeli/acquire/internal/tmdb"
)

// A tracked title's page.
//
// One page per title acquire tracks, for a title with a TMDB id and one
// without: what acquire tracks of it — its facts, a series' seasons, and its
// targets, an episode or a movie each, with their statuses, searches and
// grabs — and, for a title with a TMDB id, the page discover has of it
// (TitleDetails). The page's statuses are told here, once, so every client
// shows the same.

// recentGrabs is how many of a target's newest grabs the page lists (an
// admin's).
const recentGrabs = 3

// The values of TrackedTitle.PageState: why the discover page is not there.
const (
	// PageNone: the title has no TMDB id.
	PageNone = "none"
	// PageOff: acquire has no TMDB key.
	PageOff = "off"
	// PageUnknown: TMDB does not know the title.
	PageUnknown = "unknown"
	// PageUnreachable: TMDB did not answer.
	PageUnreachable = "unreachable"
)

// TrackedTitle is a tracked title's page (GET /api/titles/{id}).
type TrackedTitle struct {
	// Title is the title as the library lists it.
	Title store.TitleRow `json:"title"`
	// Seasons are a series' seasons, the newest first, its specials last:
	// those acquire has read, and those TMDB lists that it has not. Empty for
	// a movie.
	Seasons []TrackedSeason `json:"seasons"`
	// Targets are a movie's one target, or a series' episodes by season and
	// episode.
	Targets []TrackedTarget `json:"targets"`
	// Request is the request there is for the title; its requester is named
	// to an admin alone.
	Request *PageRequest `json:"request"`
	// Page is the page discover has of the title, TMDB's details kept six
	// hours; nil where PageState says why not ("" when it is there).
	Page      *TitlePage `json:"page"`
	PageState string     `json:"pageState"`
}

// TrackedSeason is one season of a series' page: acquire's counts of it, its
// status, and TMDB's name and first air date of it. Read is false for a season
// TMDB lists and acquire has not read: its counts are 0 and its status
// "notRead".
type TrackedSeason struct {
	Season   int    `json:"season"`
	Name     string `json:"name"`
	Special  bool   `json:"special,omitempty"`
	Read     bool   `json:"read"`
	AirDate  string `json:"airDate"`
	Episodes int    `json:"episodes"`
	Held     int    `json:"held"`
	Missing  int    `json:"missing"`
	OnTheWay int    `json:"onTheWay"`
	Upcoming int    `json:"upcoming"`
	Failed   int    `json:"failed"`
	Status   string `json:"status"`
}

// TrackedTarget is a target of the page: one fact per field. Status is one of
// held, missing, onTheWay, failed, upcoming, notMonitored, unknown
// (store.TargetStatus). Progress is the per cent of a download under way (a
// download that finished is 100), nil for none. Result is what the last search
// came to — found, none, error — and "" for a target never searched or whose
// release was only seen in a list; Releases is how many releases it found,
// nil where it did not say. Detail is the server's reason for its state,
// BestRelease the best release the search found, and Grabs — an admin's — its
// newest grabs.
type TrackedTarget struct {
	ID      string     `json:"id"`
	Season  *int       `json:"season"`
	Episode *int       `json:"episode"`
	Title   string     `json:"title"`
	AirDate *time.Time `json:"airDate"`
	// SearchedFrom is when an automatic grab may take an episode that counts as
	// aired and is not searched yet; absent where none would, and once it has
	// opened.
	SearchedFrom *time.Time `json:"searchedFrom,omitempty"`
	Status       string     `json:"status"`
	Monitored    bool       `json:"monitored"`
	Progress     *int       `json:"progress"`
	LastSearchAt *time.Time `json:"lastSearchAt"`
	Result       string     `json:"result"`
	Releases     *int       `json:"releases"`
	BestRelease  string     `json:"bestRelease"`
	Detail       string     `json:"detail"`
	// Cause is the detail as a code with the values it shows, where the
	// sentence is one the server knows; the other system's own text in it is an
	// admin's to see alone.
	Cause        *store.TargetCause `json:"cause,omitempty"`
	HeldPlayable bool               `json:"heldPlayable"`
	Grabs        []TrackedGrab      `json:"grabs,omitempty"`
	// MatchedAnew and SubtitleSourceUnknown are of the item whose file the
	// target holds, as the subtitles list says them (SubtitleItem).
	MatchedAnew           string `json:"matchedAnew,omitempty"`
	SubtitleSourceUnknown bool   `json:"subtitleSourceUnknown,omitempty"`
}

// matchedAnewOf says on the page's targets (out, in rows' order) which hold an
// item that was matched anew. The page is drawn without it where it can't be
// read, never failed for it.
func (s *Service) matchedAnewOf(ctx context.Context, rows []store.TargetRow, out []TrackedTarget) {
	var items []string
	for _, r := range rows {
		if r.HeldItemID != "" && r.HeldVia == "" {
			items = append(items, r.HeldItemID)
		}
	}
	anew, err := s.st.SubtitlesMatchedAnew(ctx, items)
	if err != nil {
		log.Printf("acquire: a title's page: which of it was matched anew: %v", err)
		return
	}
	for i, r := range rows {
		if m, ok := anew[r.HeldItemID]; ok && r.HeldVia == "" {
			out[i].MatchedAnew, out[i].SubtitleSourceUnknown = m.Day, m.SourceUnknown
		}
	}
}

// TrackedGrab is one of a target's newest grabs.
type TrackedGrab struct {
	ID           string    `json:"id"`
	State        string    `json:"state"`
	Detail       string    `json:"detail"`
	ReleaseTitle string    `json:"releaseTitle"`
	Via          string    `json:"via"`
	Replaces     bool      `json:"replaces"`
	CreatedAt    time.Time `json:"createdAt"`
}

// TrackedTitleByID is the page of the title with this id, or store.ErrNotFound.
// by is who asks; mayRequest whether their role may request, as the discovery
// card has it.
func (s *Service) TrackedTitleByID(ctx context.Context, id string, by Requester, mayRequest bool) (TrackedTitle, error) {
	// what acquire tracks, as by may be told it: one nobody asked for, held
	// where they may not be told of it, is not found
	ctx, err := s.Told(ctx, by)
	if err != nil {
		return TrackedTitle{}, err
	}
	row, err := s.st.TitleRowByID(ctx, id)
	if err != nil {
		return TrackedTitle{}, err
	}
	out := TrackedTitle{Title: row, Seasons: []TrackedSeason{}, Targets: []TrackedTarget{}}

	var seasons []store.SeasonRow
	if row.Kind == "series" {
		if seasons, err = s.st.TitleSeasons(ctx, id); err != nil {
			return TrackedTitle{}, err
		}
	}
	targets, err := s.st.TitleTargetRows(ctx, id)
	if err != nil {
		return TrackedTitle{}, err
	}
	progress, err := s.st.TitleDownloadProgress(ctx, id)
	if err != nil {
		return TrackedTitle{}, err
	}
	if store.Hides(ctx, id) {
		// a download for what is held, one that replaces it, is not told of
		progress = nil
	}
	var grabs map[string][]store.TargetGrab
	if by.Admin {
		all, err := s.st.TitleGrabs(ctx, id)
		if err != nil {
			return TrackedTitle{}, err
		}
		grabs = grabsByTarget(all, recentGrabs)
	}
	if !by.Admin {
		// another system's own text is an admin's to see alone
		for i := range targets {
			targets[i].Target = targets[i].Target.WithoutText()
		}
	}
	out.Targets = trackedTargets(targets, progress, grabs, s.searchStarts(ctx, id))
	s.matchedAnewOf(ctx, targets, out.Targets)

	var listed []tmdb.SeasonInfo
	switch {
	case row.TMDBID <= 0:
		out.PageState = PageNone
	default:
		out.Request = s.pageRequest(ctx, row.Kind, row.TMDBID, by)
		page, err := s.TitleDetails(ctx, row.Kind, row.TMDBID, by, mayRequest)
		switch {
		case err == nil:
			out.Page = &page
			for _, ps := range page.Seasons {
				listed = append(listed, ps.SeasonInfo)
			}
		case errors.Is(err, ErrTMDBOff):
			out.PageState = PageOff
		case errors.Is(err, ErrUnknownTitle):
			out.PageState = PageUnknown
		default:
			// TMDB's own error can carry its address, and with it a key
			log.Printf("acquire: TMDB's details of %s %d for its tracked page: %v", row.Kind, row.TMDBID, redactErr(err))
			out.PageState = PageUnreachable
		}
	}
	if row.Kind == "series" {
		out.Seasons = trackedSeasons(seasons, listed)
	}
	return out, nil
}

// redactErr is an error's text without the address a failed request carries.
func redactErr(err error) string {
	var he *tmdb.HTTPError
	if errors.As(err, &he) {
		return "http " + strconv.Itoa(he.Status)
	}
	return "failed"
}

// trackedSeasons merges the seasons acquire has read with those the metadata
// source lists (specials only once some aired, as the discover page lists
// them): a season in both has acquire's counts and the source's name and first
// air date, one only the source lists is "notRead" with no episodes, one only
// acquire has read has no name. The newest first, the specials last.
func trackedSeasons(read []store.SeasonRow, listed []tmdb.SeasonInfo) []TrackedSeason {
	byNumber := map[int]*TrackedSeason{}
	out := []TrackedSeason{}
	for _, r := range read {
		air := ""
		if r.AirDate != nil {
			air = r.AirDate.UTC().Format("2006-01-02")
		}
		out = append(out, TrackedSeason{Season: r.Season, Special: r.Season == 0, Read: true, AirDate: air,
			Episodes: r.Episodes, Held: r.Held, Missing: r.Missing, OnTheWay: r.OnTheWay, Upcoming: r.Upcoming,
			Failed: r.Failed, Status: r.Status})
	}
	for i := range out {
		byNumber[out[i].Season] = &out[i]
	}
	for _, si := range listed {
		if t, ok := byNumber[si.Number]; ok {
			t.Name = si.Name
			if si.AirDate != "" {
				t.AirDate = si.AirDate
			}
			continue
		}
		out = append(out, TrackedSeason{Season: si.Number, Name: si.Name, Special: si.Number == 0, AirDate: si.AirDate,
			Status: store.TitleNotRead})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Season > out[j].Season })
	return out
}

// grabsByTarget puts the grabs given, newest first, under each target they
// cover, at most n of each.
func grabsByTarget(grabs []store.TargetGrab, n int) map[string][]store.TargetGrab {
	out := map[string][]store.TargetGrab{}
	for _, g := range grabs {
		for _, id := range g.TargetIDs {
			if len(out[id]) < n {
				out[id] = append(out[id], g)
			}
		}
	}
	return out
}

// searchStarts is, of a title, what tells when a target of it is searched from
// (grabOpensAt), by one read of the title. Where the title cannot be read it
// tells none: the page is drawn without the fact, never failed for it.
func (s *Service) searchStarts(ctx context.Context, titleID string) func(store.Target) *time.Time {
	title, err := s.st.TitleByID(ctx, titleID)
	if err != nil {
		log.Printf("acquire: the title of its page, for when its episodes are searched from: %v", err)
		return nil
	}
	pol, now := s.grabPolicy(ctx), s.now()
	auto := autoGrabsFor(title, pol)
	return func(t store.Target) *time.Time { return grabOpensAt(title, t, auto, pol, now) }
}

// trackedTargets are the rows of the page. searchStart, where there is one,
// says when an episode that is missing is searched from.
func trackedTargets(rows []store.TargetRow, progress map[string]float64, grabs map[string][]store.TargetGrab, searchStart func(store.Target) *time.Time) []TrackedTarget {
	out := make([]TrackedTarget, 0, len(rows))
	for _, r := range rows {
		t := r.Target
		air := t.AirDate
		if air == nil && t.Kind == "movie" {
			air = t.WindowAt
		}
		tt := TrackedTarget{ID: t.ID, Season: t.SeasonNumber, Episode: t.EpisodeNumber, Title: t.EpisodeTitle, AirDate: air,
			Status: r.Status, Monitored: t.Monitored, Progress: downloadPercent(t.State, progress[t.ID], hasKey(progress, t.ID)),
			LastSearchAt: t.LastSearchAt, Result: searchResult(t.SearchOutcome), Detail: t.Detail, Cause: t.Cause, HeldPlayable: t.HeldPlayable}
		tt.Releases, tt.BestRelease = searchFacts(t.SearchOutcome, t.SearchDetail)
		if searchStart != nil && t.Kind == "episode" && r.Status == store.TargetStatusMissing && t.State == store.TargetWanted {
			tt.SearchedFrom = searchStart(t)
		}
		for _, g := range grabs[t.ID] {
			tt.Grabs = append(tt.Grabs, TrackedGrab{ID: g.ID, State: g.State, Detail: g.Detail, ReleaseTitle: g.ReleaseTitle,
				Via: g.Via, Replaces: g.ReplacesItemID != "", CreatedAt: g.CreatedAt})
		}
		out = append(out, tt)
	}
	return out
}

func hasKey(m map[string]float64, k string) bool { _, ok := m[k]; return ok }

// downloadPercent is how far a target's download has come, in whole per cent: that
// of the download under way for it (running says there is one); 100 once
// the download finished and its file waits to be handed over; nil for none.
func downloadPercent(state string, pct float64, running bool) *int {
	var n int
	switch {
	case running:
		n = int(pct + 0.5)
	case state == store.TargetDownloaded || state == store.TargetWaiting:
		n = 100
	default:
		return nil
	}
	n = max(0, min(100, n))
	return &n
}

// The values of TrackedTarget.Result.
const (
	ResultFound = "found"
	ResultNone  = "none"
	ResultError = "error"
)

// searchResult is what a target's last search came to as the page says it: ""
// for one never searched, and for a release only seen in a list (no search).
func searchResult(outcome string) string {
	switch outcome {
	case store.SearchFound:
		return ResultFound
	case store.SearchNone:
		return ResultNone
	case store.SearchError:
		return ResultError
	}
	return ""
}

// The words a search's outcome is recorded in (recordSearch): a found one
// counts its releases and names the best.
const (
	searchFoundFormat = "%d release(s); best %s via %s (score %d)"
	searchNothing     = "nothing found"
)

// searchNone says what a search found that no automatic grab takes: n releases
// of which pre were published before it aired.
func searchNone(n, pre int) string {
	switch {
	case n == 0:
		return searchNothing
	case pre == n:
		return fmt.Sprintf("%d release(s), every one published before it aired — most likely fakes, skipped", n)
	case pre > 0:
		return fmt.Sprintf("%d release(s): %d published before it aired — most likely fakes, skipped —, none other an automatic grab takes", n, pre)
	}
	return fmt.Sprintf("%d release(s), none an automatic grab takes", n)
}

var (
	searchCountRE = regexp.MustCompile(`^(\d+) release\(s\)`)
	searchBestRE  = regexp.MustCompile(`^\d+ release\(s\); best (.+) via .+ \(score -?\d+\)$`)
)

// searchFacts reads how many releases a search found, and the best one's name,
// out of the detail it recorded: nothing found is 0; nil where the detail does
// not say (a search that failed, one recorded without a count).
func searchFacts(outcome, detail string) (*int, string) {
	if outcome != store.SearchFound && outcome != store.SearchNone {
		return nil, ""
	}
	if outcome == store.SearchNone && detail == searchNothing {
		zero := 0
		return &zero, ""
	}
	m := searchCountRE.FindStringSubmatch(detail)
	if m == nil {
		return nil, ""
	}
	n, err := strconv.Atoi(m[1])
	if err != nil {
		return nil, ""
	}
	best := ""
	if outcome == store.SearchFound {
		if b := searchBestRE.FindStringSubmatch(detail); b != nil {
			best = b[1]
		}
	}
	return &n, best
}
