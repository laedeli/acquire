package store

import (
	"context"
	"time"
)

// What a tracked title's page reads of acquire's records: its seasons, its
// targets with the one status each, the newest grabs bound to them and the
// downloads under way for them. Each is one query of the title's own rows.

// SeasonRow is what acquire tracks of one season of a series, for its page.
// The counts mean what TitleRow's do (disjoint: Missing is aired and wanted
// or failed, OnTheWay a grab under way, Upcoming not aired; Failed is the part
// of Missing whose last grab failed), and Status is one of the TitleStatus
// values, told as a title's is — a season none of whose targets is monitored
// is "not monitored".
type SeasonRow struct {
	Season   int `json:"season"`
	Episodes int `json:"episodes"`
	Held     int `json:"held"`
	Missing  int `json:"missing"`
	OnTheWay int `json:"onTheWay"`
	Upcoming int `json:"upcoming"`
	Failed   int `json:"failed"`
	// AirDate is the air date of its first episode; nil where none has one.
	AirDate *time.Time `json:"airDate"`
	Status  string     `json:"status"`
}

// TitleSeasons reads a title's seasons, the newest first (a series' specials,
// season 0, last), in one query. None for a title without episodes.
func (s *Store) TitleSeasons(ctx context.Context, titleID string) ([]SeasonRow, error) {
	titles, args := titlesOf(ctx, []any{titleID})
	targetRows, args := targetsOf(ctx, args)
	rows, err := s.pool.Query(ctx, `
		SELECT a.season_number, t.monitored, t.holdings_at, `+heldForApprovalSQL+`,
		       count(a.id),
		       count(a.id) FILTER (WHERE a.tmdb_gone_at IS NULL OR a.state = 'held'),
		       count(*) FILTER (WHERE a.state = 'held'),
		       count(*) FILTER (WHERE `+missingSQL+` AND a.state IN ('wanted','failed')),
		       count(*) FILTER (WHERE `+missingSQL+` AND a.state IN ('grabbed','downloaded','waiting')),
		       count(*) FILTER (WHERE `+upcomingSQL+`),
		       count(*) FILTER (WHERE `+missingSQL+` AND a.state = 'failed'),
		       count(*) FILTER (WHERE `+unreadSQL+`),
		       min(a.air_date),
		       count(*) FILTER (WHERE a.monitored AND (a.tmdb_gone_at IS NULL OR a.state = 'held'))
		  FROM `+targetRows+` a
		  JOIN `+titles+` t ON t.id = a.title_id
		 WHERE a.title_id = $1 AND a.season_number IS NOT NULL
		 GROUP BY a.season_number, t.id, t.monitored, t.holdings_at, t.origin
		 ORDER BY a.season_number DESC`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SeasonRow{}
	for rows.Next() {
		var r SeasonRow
		var row TitleRow
		var monitoredTargets int
		if err := rows.Scan(&r.Season, &row.Monitored, &row.HoldingsAt, &row.heldForApproval,
			&row.targets, &r.Episodes, &r.Held, &r.Missing, &r.OnTheWay, &r.Upcoming, &r.Failed,
			&row.unread, &r.AirDate, &monitoredTargets); err != nil {
			return nil, err
		}
		// a season none of whose targets is monitored is not monitored, as a
		// title that is not monitored is: it speaks of nothing it holds
		if r.Episodes > 0 && monitoredTargets == 0 {
			row.Monitored = false
		}
		row.HoldingsKnown = row.HoldingsAt != nil
		row.Missing, row.OnTheWay, row.Upcoming, row.Failed = r.Missing, r.OnTheWay, r.Upcoming, r.Failed
		r.Status = LibraryStatus(row)
		out = append(out, r)
	}
	return out, rows.Err()
}

// The values of a target's status on a title's page.
const (
	TargetStatusHeld         = "held"
	TargetStatusMissing      = "missing"
	TargetStatusOnTheWay     = "onTheWay"
	TargetStatusFailed       = "failed"
	TargetStatusUpcoming     = "upcoming"
	TargetStatusNotMonitored = "notMonitored"
	// TargetStatusUnknown is an aired, monitored target that is not held and
	// not missing: acquire does not know what the library holds of its title
	// (or of it), or the title waits for an admin's approval.
	TargetStatusUnknown = "unknown"
)

// TargetStatus is a target's one status: held, else not monitored (the target
// or its title), else, of a target that is missing as the Missing view says it,
// failed, missing (wanted) or on the way (a grab under way), else upcoming
// (not aired), else unknown. Its counts are the title's: held, missing
// (with failed), on the way and upcoming each count the targets of that
// status; not monitored and unknown are in no count.
func TargetStatus(state string, monitored, missing, upcoming bool) string {
	switch {
	case state == TargetHeld:
		return TargetStatusHeld
	case !monitored:
		return TargetStatusNotMonitored
	case missing && state == TargetFailed:
		return TargetStatusFailed
	case missing && state == TargetWanted:
		return TargetStatusMissing
	case missing && InFlight(state):
		return TargetStatusOnTheWay
	case upcoming:
		return TargetStatusUpcoming
	}
	return TargetStatusUnknown
}

// TargetRow is a target of a title with its one status.
type TargetRow struct {
	Target
	Status string
}

// TitleTargetRows reads the targets of a title that its page lists — those
// TMDB lists and the held ones it no longer does, as TitleRow.Episodes counts
// them — with their statuses, a movie's one or a series' by season and
// episode, in one query.
func (s *Store) TitleTargetRows(ctx context.Context, titleID string) ([]TargetRow, error) {
	titles, args := titlesOf(ctx, []any{titleID})
	targetRows, args := targetsOf(ctx, args)
	rows, err := s.pool.Query(ctx, `
		SELECT `+targetCols+`, a.monitored AND t.monitored, `+missingSQL+`, `+upcomingSQL+`
		  FROM `+targetRows+` a
		  JOIN `+titles+` t ON t.id = a.title_id
		 WHERE a.title_id = $1 AND (a.tmdb_gone_at IS NULL OR a.state = 'held')
		 ORDER BY a.season_number NULLS FIRST, a.episode_number NULLS FIRST, a.id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TargetRow{}
	for rows.Next() {
		var monitored, missing, upcoming bool
		t, err := scanTarget(rowsWith{rows, []any{&monitored, &missing, &upcoming}})
		if err != nil {
			return nil, err
		}
		out = append(out, TargetRow{Target: t, Status: TargetStatus(t.State, monitored, missing, upcoming)})
	}
	return out, rows.Err()
}

// rowsWith scans the columns of a row, and then those of extra.
type rowsWith struct {
	rows interface{ Scan(...any) error }
	more []any
}

func (r rowsWith) Scan(dest ...any) error { return r.rows.Scan(append(dest, r.more...)...) }

// maxTitleGrabs bounds the grabs one read of a title's page looks at, the
// newest first: a title's older grabs belong to targets that have newer ones.
const maxTitleGrabs = 2000

// TitleGrabs are the newest grabs of a title, the newest first, at most
// maxTitleGrabs.
func (s *Store) TitleGrabs(ctx context.Context, titleID string) ([]TargetGrab, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+targetGrabCols+` FROM target_grabs
		 WHERE title_id = $1
		 ORDER BY created_at DESC, id DESC LIMIT $2`, titleID, maxTitleGrabs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TargetGrab{}
	for rows.Next() {
		g, err := scanTargetGrab(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

// TitleDownloadProgress is how far the downloads under way for a title's
// targets have come, in per cent, by target id: queued, downloading or paused in a
// client, of a target grab still grabbed. A pack's download counts for each
// target it covers; of two for one target, the newer.
func (s *Store) TitleDownloadProgress(ctx context.Context, titleID string) (map[string]float64, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT g.target_ids, d.progress_pct
		  FROM downloads d JOIN target_grabs g ON g.id = d.wanted_id
		 WHERE g.title_id = $1 AND g.state = 'grabbed' AND d.state IN ('queued','downloading','paused')
		 ORDER BY d.started_at`, titleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]float64{}
	for rows.Next() {
		var ids []string
		var pct float64
		if err := rows.Scan(&ids, &pct); err != nil {
			return nil, err
		}
		for _, id := range ids {
			out[id] = pct
		}
	}
	return out, rows.Err()
}
