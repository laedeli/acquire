package store

import (
	"context"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// SeriesRow is one series with its acquisition progress, for the Series view.
type SeriesRow struct {
	TitleID   string `json:"titleId"`
	TMDBID    int64  `json:"tmdbId"`
	TVDBID    int64  `json:"tvdbId"`
	Title     string `json:"title"`
	Year      int    `json:"year"`
	Status    string `json:"status"`
	Type      string `json:"type"`
	Monitored bool   `json:"monitored"`
	Episodes  int    `json:"episodes"`
	Held      int    `json:"held"`
	Missing   int    `json:"missing"`  // aired, monitored, not held — holdings known
	InFlight  int    `json:"inFlight"` // of the missing: grabbed, downloaded or waiting
	Unaired   int    `json:"unaired"`
	// HoldingsKnown is false until acquire has learned what the library holds
	// of the series; Missing is 0 until then, whatever is on disk.
	HoldingsKnown bool       `json:"holdingsKnown"`
	HoldingsAt    *time.Time `json:"holdingsAt"`
	HoldingsError string     `json:"holdingsError,omitempty"`
	// Followed is set when a request follows the series.
	Followed bool `json:"followed"`
}

// SeriesOverview aggregates the WANT model per series in ONE query.
//
// Doing this per series in Go would be an N+1 across 402 rows; the counts are
// what the view is for, so they are computed where the data is.
func (s *Store) SeriesOverview(ctx context.Context) ([]SeriesRow, error) {
	titles, args := titlesOf(ctx, nil)
	targetRows, args := targetsOf(ctx, args)
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.tmdb_id, COALESCE(t.tvdb_id,0), t.title, COALESCE(t.year,0),
		       t.status, t.series_type, t.monitored,
		       count(a.id) FILTER (WHERE a.tmdb_gone_at IS NULL OR a.state = 'held'),
		       count(*) FILTER (WHERE a.state = 'held'),
		       count(*) FILTER (WHERE `+missingSQL+`),
		       count(*) FILTER (WHERE `+missingSQL+` AND a.state IN ('grabbed','downloaded','waiting')),
		       count(*) FILTER (WHERE a.id IS NOT NULL AND a.tmdb_gone_at IS NULL AND NOT `+airedSQL+`),
		       t.holdings_at, t.holdings_error, `+followedSQL+`
		  FROM `+titles+` t
		  LEFT JOIN `+targetRows+` a ON a.title_id = t.id
		 WHERE t.kind = 'series'
		 GROUP BY t.id, t.tmdb_id, t.tvdb_id, t.title, t.sort_title, t.year, t.status, t.series_type, t.monitored,
		          t.holdings_at, t.holdings_error, t.followed_at, t.unfollowed_at
		 ORDER BY t.sort_title, t.title`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SeriesRow{}
	for rows.Next() {
		var r SeriesRow
		if err := rows.Scan(&r.TitleID, &r.TMDBID, &r.TVDBID, &r.Title, &r.Year,
			&r.Status, &r.Type, &r.Monitored,
			&r.Episodes, &r.Held, &r.Missing, &r.InFlight, &r.Unaired,
			&r.HoldingsAt, &r.HoldingsError, &r.Followed); err != nil {
			return nil, err
		}
		r.HoldingsKnown = r.HoldingsAt != nil
		out = append(out, r)
	}
	return out, rows.Err()
}

// TitleRow is one tracked title, a movie or a series, for the library view:
// one fact per field. The counts mean what TitlePart's mean, so they are
// disjoint: Missing (aired, wanted or failed), OnTheWay (a grab under way) and
// Upcoming (not aired) never count the same target; Failed is the part of
// Missing whose last grab failed.
type TitleRow struct {
	TitleID string `json:"titleId"`
	Kind    string `json:"kind"` // series | movie
	TMDBID  int64  `json:"tmdbId"`
	TVDBID  int64  `json:"tvdbId"`
	Title   string `json:"title"`
	Year    int    `json:"year"`
	// Runs is RunsRunning or RunsEnded for a series whose status says so; ""
	// for a movie, and for a series whose status says neither.
	Runs      string `json:"runs"`
	Monitored bool   `json:"monitored"`
	Followed  bool   `json:"followed"`
	// Episodes are its targets as SeriesOverview counts them: those TMDB
	// lists, and the held ones it no longer does. 1 for a movie.
	Episodes      int        `json:"episodes"`
	Held          int        `json:"held"`
	Missing       int        `json:"missing"`
	OnTheWay      int        `json:"onTheWay"`
	Upcoming      int        `json:"upcoming"`
	Failed        int        `json:"failed"`
	HoldingsKnown bool       `json:"holdingsKnown"`
	HoldingsAt    *time.Time `json:"holdingsAt"`
	// NextAirAt is the earliest air moment of an upcoming target (upcomingSQL):
	// its air time where the schedule source gave one, else its air date.
	NextAirAt *time.Time `json:"nextAirAt"`
	// SeasonsMissing are the numbers of the seasons with something missing,
	// ascending; none for a movie.
	SeasonsMissing []int `json:"seasonsMissing"`
	// Status is one of the TitleStatus values (LibraryStatus).
	Status string `json:"status"`

	// targets counts every target of the title, gone from TMDB or not.
	targets int
	// unread counts its aired, monitored targets TMDB lists and the library
	// does not hold that were added after the holdings were read: acquire
	// cannot tell whether the library holds them (knownSQL).
	unread int
	// packaging counts the held targets of a movie the library does not play
	// yet (a series has none).
	packaging int
	// heldForApproval: the title waits for an admin's approval (Title.HeldForApproval).
	heldForApproval bool
}

// The values of TitleRow.Runs.
const (
	RunsRunning = "running"
	RunsEnded   = "ended"
)

// The values of TitleRow.Status, in the order LibraryStatus tries them.
const (
	TitleNotMonitored = "notMonitored"
	TitleNotRead      = "notRead"
	TitleUnknown      = "unknown"
	TitlePackaging    = "packaging"
	TitleFailed       = "failed"
	TitleMissing      = "missing"
	TitleOnTheWay     = "onTheWay"
	TitleUpcoming     = "upcoming"
	TitleComplete     = "complete"
)

// LibraryStatus is a title's one status, told by the library's list, by a
// tracked title's page, and by a title's page reached from discover alike: the
// first that holds of not monitored, not read (no targets yet), unknown
// (holdings not known, an aired monitored episode added since they were read,
// or the title waits for an admin's approval), packaging (a movie held that
// the library does not play yet), failed, missing, on the way, upcoming;
// complete when none does. It speaks of monitored targets only: an aired
// episode that is not monitored makes no title anything but complete.
func LibraryStatus(r TitleRow) string {
	switch {
	case !r.Monitored:
		return TitleNotMonitored
	case r.targets == 0:
		return TitleNotRead
	case !r.HoldingsKnown, r.unread > 0, r.heldForApproval:
		return TitleUnknown
	case r.packaging > 0:
		return TitlePackaging
	case r.Failed > 0:
		return TitleFailed
	case r.Missing > 0:
		return TitleMissing
	case r.OnTheWay > 0:
		return TitleOnTheWay
	case r.Upcoming > 0:
		return TitleUpcoming
	}
	return TitleComplete
}

// seriesRuns says whether a series runs from its status columns: TMDB's
// (tmdb.Running; Ended, Canceled and a lone Pilot end it) and, before TMDB
// was read for it, the import's. "" for a movie, and where neither says.
func seriesRuns(kind, tmdbStatus, status string) string {
	if kind != "series" {
		return ""
	}
	if s := strings.ToLower(strings.TrimSpace(tmdbStatus)); s != "" {
		switch s {
		case "returning series", "in production", "planned":
			return RunsRunning
		case "ended", "canceled", "cancelled", "pilot":
			return RunsEnded
		}
		return ""
	}
	switch strings.ToLower(strings.TrimSpace(status)) {
	case "continuing", "upcoming":
		return RunsRunning
	case "ended":
		return RunsEnded
	}
	return ""
}

// upcomingSQL is the condition "this target is upcoming": not held,
// monitored (the target and its title), listed by TMDB, not aired.
const upcomingSQL = `a.state <> 'held' AND a.monitored AND t.monitored AND a.tmdb_gone_at IS NULL AND NOT ` + airedSQL

// unreadSQL is the condition behind TitleRow.unread.
const unreadSQL = `a.state <> 'held' AND a.monitored AND t.monitored AND a.tmdb_gone_at IS NULL AND NOT (` + knownSQL + `) AND ` + airedSQL

// titleRowsSQL is the one query of TitlesOverview and TitleRowByID: every
// title the where clause keeps, with what acquire tracks of it, as a reader
// of ctx may be told it (notheld.go).
func titleRowsSQL(ctx context.Context, where string, args []any) (string, []any) {
	titles, args := titlesOf(ctx, args)
	targetRows, args := targetsOf(ctx, args)
	return `
		SELECT t.id, t.kind, t.tmdb_id, COALESCE(t.tvdb_id,0), t.title, COALESCE(t.year,0),
		       t.tmdb_status, t.status, t.monitored, ` + followedSQL + `,
		       count(a.id),
		       count(a.id) FILTER (WHERE a.tmdb_gone_at IS NULL OR a.state = 'held'),
		       count(*) FILTER (WHERE a.state = 'held'),
		       count(*) FILTER (WHERE ` + missingSQL + ` AND a.state IN ('wanted','failed')),
		       count(*) FILTER (WHERE ` + missingSQL + ` AND a.state IN ('grabbed','downloaded','waiting')),
		       count(*) FILTER (WHERE ` + upcomingSQL + `),
		       count(*) FILTER (WHERE ` + missingSQL + ` AND a.state = 'failed'),
		       count(*) FILTER (WHERE ` + unreadSQL + `),
		       count(*) FILTER (WHERE t.kind = 'movie' AND a.state = 'held' AND NOT a.held_playable),
		       ` + heldForApprovalSQL + `,
		       t.holdings_at,
		       min(COALESCE(a.air_stamp, a.air_date::timestamp AT TIME ZONE 'UTC')) FILTER (WHERE ` + upcomingSQL + `),
		       COALESCE(array_agg(DISTINCT a.season_number ORDER BY a.season_number)
		                FILTER (WHERE a.season_number IS NOT NULL AND ` + missingSQL + ` AND a.state IN ('wanted','failed')), '{}')
		  FROM ` + titles + ` t
		  LEFT JOIN ` + targetRows + ` a ON a.title_id = t.id
		 ` + where + `
		 GROUP BY t.id, t.kind, t.tmdb_id, t.tvdb_id, t.title, t.sort_title, t.year, t.tmdb_status, t.status, t.monitored,
		          t.followed_at, t.unfollowed_at, t.origin, t.holdings_at
		 ORDER BY t.sort_title, t.title`, args
}

// scanTitleRow reads a row of titleRowsSQL and tells its status.
func scanTitleRow(rows pgx.Rows) (TitleRow, error) {
	var r TitleRow
	var tmdbStatus, status string
	var seasons []int32
	if err := rows.Scan(&r.TitleID, &r.Kind, &r.TMDBID, &r.TVDBID, &r.Title, &r.Year,
		&tmdbStatus, &status, &r.Monitored, &r.Followed,
		&r.targets, &r.Episodes, &r.Held, &r.Missing, &r.OnTheWay, &r.Upcoming, &r.Failed,
		&r.unread, &r.packaging, &r.heldForApproval, &r.HoldingsAt, &r.NextAirAt, &seasons); err != nil {
		return r, err
	}
	r.HoldingsKnown = r.HoldingsAt != nil
	r.Runs = seriesRuns(r.Kind, tmdbStatus, status)
	r.SeasonsMissing = make([]int, len(seasons))
	for i, n := range seasons {
		r.SeasonsMissing[i] = int(n)
	}
	r.Status = LibraryStatus(r)
	return r, nil
}

// TitlesOverview lists every tracked title, movies and series, with what
// acquire tracks of each, in ONE query, ordered by sort title: what the
// library view shows. A query per title would be 2,500 of them.
func (s *Store) TitlesOverview(ctx context.Context) ([]TitleRow, error) {
	query, args := titleRowsSQL(ctx, "", nil)
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TitleRow{}
	for rows.Next() {
		r, err := scanTitleRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// TitleRowByID is one tracked title as the library lists it: ErrNotFound for
// one acquire does not track.
func (s *Store) TitleRowByID(ctx context.Context, id string) (TitleRow, error) {
	query, args := titleRowsSQL(ctx, "WHERE t.id = $1", []any{id})
	rows, err := s.pool.Query(ctx, query, args...)
	if err != nil {
		return TitleRow{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return TitleRow{}, err
		}
		return TitleRow{}, ErrNotFound
	}
	return scanTitleRow(rows)
}

// TitlePart is what acquire tracks of one season of a series, or of a movie
// (Season nil): its targets TMDB lists — and the held ones it no longer does
// —, the ones the library holds (and plays), on their way, missing (as the
// Missing view says it: aired, monitored, of holdings acquire knows, not held
// for an admin's approval), whose last grab failed, and not aired yet. What is
// left of Targets is aired and not held, yet not missing: not monitored, or of
// holdings acquire does not know.
type TitlePart struct {
	Season   *int `json:"-"`
	Targets  int  `json:"episodes"`
	Held     int  `json:"held"`
	Playable int  `json:"playable"`
	OnTheWay int  `json:"onTheWay"`
	Missing  int  `json:"missing"`
	Failed   int  `json:"failed"`
	Unaired  int  `json:"unaired"`
}

// TitleParts reads what acquire tracks of one title, season by season (a
// movie: its one target), in one query: what the title's page shows of it.
// None for a title without targets.
func (s *Store) TitleParts(ctx context.Context, titleID string) ([]TitlePart, error) {
	titles, args := titlesOf(ctx, []any{titleID})
	targetRows, args := targetsOf(ctx, args)
	rows, err := s.pool.Query(ctx, `
		SELECT a.season_number,
		       count(a.id) FILTER (WHERE a.tmdb_gone_at IS NULL OR a.state = 'held'),
		       count(*) FILTER (WHERE a.state = 'held'),
		       count(*) FILTER (WHERE a.state = 'held' AND a.held_playable),
		       count(*) FILTER (WHERE `+missingSQL+` AND a.state IN ('grabbed','downloaded','waiting')),
		       count(*) FILTER (WHERE `+missingSQL+` AND a.state IN ('wanted','failed')),
		       count(*) FILTER (WHERE `+missingSQL+` AND a.state = 'failed'),
		       count(*) FILTER (WHERE a.state <> 'held' AND a.tmdb_gone_at IS NULL AND NOT `+airedSQL+`)
		  FROM `+targetRows+` a
		  JOIN `+titles+` t ON t.id = a.title_id
		 WHERE a.title_id = $1
		 GROUP BY a.season_number
		 ORDER BY a.season_number NULLS FIRST`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TitlePart{}
	for rows.Next() {
		var p TitlePart
		if err := rows.Scan(&p.Season, &p.Targets, &p.Held, &p.Playable, &p.OnTheWay, &p.Missing, &p.Failed, &p.Unaired); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// CalendarRow is one upcoming or recently-aired episode.
type CalendarRow struct {
	TargetID string     `json:"targetId"`
	Title    string     `json:"title"`
	Season   *int       `json:"season"`
	Episode  *int       `json:"episode"`
	AirDate  *time.Time `json:"airDate"`
	State    string     `json:"state"`
	Held     bool       `json:"held"`
}

// Calendar returns episodes airing in a window around now. Air-date awareness
// is a capability the current system has none of — nothing anywhere persists an
// air date today.
func (s *Store) Calendar(ctx context.Context, from, to time.Time) ([]CalendarRow, error) {
	titles, args := titlesOf(ctx, []any{from, to})
	targetRows, args := targetsOf(ctx, args)
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, t.title, a.season_number, a.episode_number, a.air_date,
		       a.state, a.held_item_id <> ''
		  FROM `+targetRows+` a
		  JOIN `+titles+` t ON t.id = a.title_id
		 WHERE a.air_date BETWEEN $1::date AND $2::date
		 ORDER BY a.air_date, t.sort_title, a.season_number, a.episode_number`,
		args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CalendarRow{}
	for rows.Next() {
		var r CalendarRow
		if err := rows.Scan(&r.TargetID, &r.Title, &r.Season, &r.Episode,
			&r.AirDate, &r.State, &r.Held); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// MissingRow is one thing we want and do not have.
type MissingRow struct {
	TargetID string     `json:"targetId"`
	TitleID  string     `json:"titleId"`
	Title    string     `json:"title"`
	Kind     string     `json:"kind"`
	Season   *int       `json:"season"`
	Episode  *int       `json:"episode"`
	AirDate  *time.Time `json:"airDate"`
	// WindowAt is when the target counts as aired (air_window_opens_at); it
	// is read for the app layer and not sent. SearchedFrom is when an
	// automatic grab may take an aired episode that is not searched yet; the
	// app layer sets it, and it is absent where none would.
	WindowAt     *time.Time `json:"-"`
	SearchedFrom *time.Time `json:"searchedFrom,omitempty"`
	// State is wanted or failed, or grabbed, downloaded or waiting while a
	// grab for it is under way; Detail says why.
	State  string `json:"state"`
	Detail string `json:"detail"`
	// Cause is the same as a code with the values it shows (targetcause.go),
	// where the sentence is one the server knows; Detail stays as it is.
	Cause *TargetCause `json:"cause,omitempty"`
	// The last search: found | none | error, what it said, when, and when
	// the sweep looks again (backoffUntil, after misses).
	SearchOutcome string     `json:"searchOutcome"`
	SearchDetail  string     `json:"searchDetail"`
	LastSearchAt  *time.Time `json:"lastSearchAt"`
	Failures      int        `json:"searchFailures"`
	BackoffTil    *time.Time `json:"backoffUntil"`
	// GrabQueued is set while a grab an admin asked for waits for the worker.
	GrabQueued bool `json:"grabQueued"`
	// Searchable is false when the title has no id an indexer will accept, so
	// the row can say WHY it is stuck rather than just sitting there.
	Searchable bool `json:"searchable"`
}

// Missing lists the backlog: aired, monitored targets the library does not
// hold, of titles whose holdings acquire knows — with what is being done about
// each (a grab under way, the last failure). Rows in search backoff are
// included, flagged, rather than hidden: a backlog view that silently omits
// everything failing is the least useful version of itself. A title whose
// holdings are unknown has no rows here: nothing says its episodes are not on
// disk (Counts says how many are left out).
func (s *Store) Missing(ctx context.Context, limit int) ([]MissingRow, error) {
	if limit <= 0 {
		limit = 500
	}
	titles, args := titlesOf(ctx, []any{limit})
	targetRows, args := targetsOf(ctx, args)
	rows, err := s.pool.Query(ctx, `
		SELECT a.id, a.title_id, t.title, a.kind, a.season_number, a.episode_number, a.air_date,
		       a.state, a.detail, a.search_outcome, a.search_detail, a.last_search_at,
		       a.search_failures,
		       CASE WHEN a.search_failures > 0 THEN a.search_backoff_until END,
		       a.grab_requested_at IS NOT NULL,
		       CASE WHEN t.kind = 'series' THEN t.tvdb_id IS NOT NULL
		            ELSE t.imdb_id <> '' OR t.tmdb_id > 0 END,
		       a.air_window_opens_at, a.detail_code, a.detail_data, a.detail_proof
		  FROM `+targetRows+` a
		  JOIN `+titles+` t ON t.id = a.title_id
		 WHERE `+missingSQL+`
		 ORDER BY a.air_date DESC NULLS LAST, t.sort_title, a.season_number, a.episode_number
		 LIMIT $1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []MissingRow{}
	for rows.Next() {
		r, err := scanMissingRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// scanMissingRow reads one row of Missing's query, in the order of its columns.
func scanMissingRow(row interface{ Scan(...any) error }) (MissingRow, error) {
	var r MissingRow
	var code, proof string
	var data []byte
	if err := row.Scan(&r.TargetID, &r.TitleID, &r.Title, &r.Kind, &r.Season, &r.Episode, &r.AirDate,
		&r.State, &r.Detail, &r.SearchOutcome, &r.SearchDetail, &r.LastSearchAt,
		&r.Failures, &r.BackoffTil, &r.GrabQueued, &r.Searchable, &r.WindowAt, &code, &data, &proof); err != nil {
		return r, err
	}
	r.Cause = targetCauseRead(r.Detail, code, data, proof)
	return r, nil
}

// Counts is the headline summary the console and /metrics both want.
type Counts struct {
	Titles  int `json:"titles"`
	Series  int `json:"series"`
	Movies  int `json:"movies"`
	Targets int `json:"targets"`
	Held    int `json:"held"`
	// Missing is the Missing view's row count; InFlight and Failed are the
	// part of it a grab is under way for, and the part whose last grab failed.
	Missing  int `json:"missing"`
	InFlight int `json:"inFlight"`
	Failed   int `json:"failed"`
	Unaired  int `json:"unaired"`
	// InBackoff are wanted targets whose searches keep finding nothing.
	InBackoff int `json:"inBackoff"`
	// HoldingsUnknown counts the monitored titles whose holdings acquire does
	// not know, and UnknownTargets their aired targets that are not held: what
	// Missing leaves out because nothing says it is not on disk.
	HoldingsUnknown int `json:"holdingsUnknown"`
	UnknownTargets  int `json:"unknownTargets"`
}

func (s *Store) Counts(ctx context.Context) (Counts, error) {
	var c Counts
	titles, args := titlesOf(ctx, nil)
	targetRows, args := targetsOf(ctx, args)
	err := s.pool.QueryRow(ctx, `
		SELECT (SELECT count(*) FROM `+titles+` n),
		       (SELECT count(*) FROM `+titles+` n WHERE kind='series'),
		       (SELECT count(*) FROM `+titles+` n WHERE kind='movie'),
		       (SELECT count(*) FROM `+targetRows+` n),
		       (SELECT count(*) FROM `+targetRows+` n WHERE state='held'),
		       count(*) FILTER (WHERE `+missingSQL+`),
		       count(*) FILTER (WHERE `+missingSQL+` AND a.state IN ('grabbed','downloaded','waiting')),
		       count(*) FILTER (WHERE `+missingSQL+` AND a.state = 'failed'),
		       count(*) FILTER (WHERE NOT `+airedSQL+`),
		       count(*) FILTER (WHERE a.state = 'wanted' AND a.search_failures > 0
		                          AND a.search_backoff_until > now()),
		       (SELECT count(*) FROM `+titles+` n WHERE monitored AND holdings_at IS NULL),
		       count(*) FILTER (WHERE a.state <> 'held' AND a.monitored AND t.monitored
		                          AND NOT (`+knownSQL+`) AND `+airedSQL+`)
		  FROM `+targetRows+` a
		  JOIN `+titles+` t ON t.id = a.title_id`, args...).
		Scan(&c.Titles, &c.Series, &c.Movies, &c.Targets, &c.Held, &c.Missing, &c.InFlight, &c.Failed,
			&c.Unaired, &c.InBackoff, &c.HoldingsUnknown, &c.UnknownTargets)
	return c, err
}

// HoldingsSummary is what acquire knows of the library's holdings, for the
// Missing view: how many monitored titles' holdings are known and unknown,
// why the unknown ones are (the reason most of them give), and when a title's
// holdings were last learned.
type HoldingsSummary struct {
	Known   int        `json:"known"`
	Unknown int        `json:"unknown"`
	Reason  string     `json:"reason,omitempty"`
	LastAt  *time.Time `json:"lastAt"`
}

func (s *Store) HoldingsSummary(ctx context.Context) (HoldingsSummary, error) {
	var h HoldingsSummary
	titles, args := titlesOf(ctx, nil)
	err := s.pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE holdings_at IS NOT NULL),
		       count(*) FILTER (WHERE holdings_at IS NULL),
		       COALESCE((SELECT holdings_error FROM `+titles+` e
		                  WHERE monitored AND holdings_at IS NULL AND holdings_error <> ''
		                  GROUP BY holdings_error ORDER BY count(*) DESC, holdings_error LIMIT 1), ''),
		       max(holdings_at)
		  FROM `+titles+` t WHERE monitored`, args...).Scan(&h.Known, &h.Unknown, &h.Reason, &h.LastAt)
	return h, err
}

// HistoryEntry is one thing that happened. History has no foreign key on
// purpose — it must outlive its subject.
type HistoryEntry struct {
	Kind     string
	Subject  string
	Title    string
	Indexer  string
	Protocol string
	SizeMb   int64
	Score    int
	Reason   string
}

func (s *Store) RecordHistory(ctx context.Context, h HistoryEntry) error {
	_, err := s.pool.Exec(ctx, `
		INSERT INTO history (kind, subject, title, indexer, protocol, size_mb, score, reason)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8)`,
		h.Kind, h.Subject, h.Title, h.Indexer, h.Protocol, h.SizeMb, h.Score, h.Reason)
	return err
}

// historyCols are the columns scanHistory reads, under the alias h.
const historyCols = `h.at, h.kind, h.subject, h.title, h.indexer, h.protocol, h.size_mb, h.score, h.reason`

// historyLimit is how many entries a read of the history gives at the most.
func historyLimit(limit int) int {
	if limit <= 0 || limit > 500 {
		return 100
	}
	return limit
}

// RecentHistory powers the console's activity view.
func (s *Store) RecentHistory(ctx context.Context, limit int) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+historyCols+` FROM history h ORDER BY h.at DESC LIMIT $1`, historyLimit(limit))
	if err != nil {
		return nil, err
	}
	return scanHistory(rows)
}

// scanHistory reads rows of historyCols and closes them.
func scanHistory(rows pgx.Rows) ([]map[string]any, error) {
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var at time.Time
		var kind, subject, title, indexer, protocol, reason string
		var sizeMb int64
		var score int
		if err := rows.Scan(&at, &kind, &subject, &title, &indexer, &protocol, &sizeMb, &score, &reason); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{
			"at": at, "kind": kind, "subject": subject, "title": title,
			"indexer": indexer, "protocol": protocol, "sizeMb": sizeMb,
			"score": score, "reason": reason,
		})
	}
	return out, rows.Err()
}

// RetryableTargets are wanted targets whose searches found nothing or failed
// and whose backoff has expired — the ones the sweep may look at, as
// DueTargets says.
func (s *Store) RetryableTargets(ctx context.Context, limit int) ([]Target, error) {
	return s.RetryableTargetsBy(ctx, limit, DueOrder{})
}

// RetryableTargetsBy is RetryableTargets in the order the policy asks for, as
// DueTargetsBy orders them; as there, none a source's newest releases named
// before its window opened (TakeSeen).
func (s *Store) RetryableTargetsBy(ctx context.Context, limit int, o DueOrder) ([]Target, error) {
	order := `a.search_backoff_until`
	args := o.args(limit)
	if o.NewWithinDays > 0 {
		order = newFirstSQL("$5") + order
		args = append(args, o.NewWithinDays)
	}
	rows, err := s.pool.Query(ctx, `
		SELECT `+targetCols+`
		  FROM acquisition_targets a
		  JOIN titles t ON t.id = a.title_id
		 WHERE `+sweepableSQL(dueParams)+`
		   AND a.search_failures > 0
		   AND a.search_backoff_until IS NOT NULL AND a.search_backoff_until <= now()
		   AND a.search_outcome <> '`+SearchSeen+`'
		 ORDER BY `+order+`
		 LIMIT $1`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanTargets(rows)
}

// ActiveDownloads counts in-flight work, so a sweep cannot start unbounded
// grabs. Terminal states are excluded; anything else is still consuming disk —
// but for a row whose target grab ended, which no event ended
// (downloadsInFlightSQL). A target grab handed over whose download the
// gateway has not reported yet counts too (GrabsInFlight): without it a run of
// grabs sees the same count for each and overshoots the limit.
func (s *Store) ActiveDownloads(ctx context.Context) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, downloadsInFlightSQL).Scan(&n)
	if err != nil {
		return 0, err
	}
	pending, err := s.GrabsInFlight(ctx)
	return n + pending, err
}
