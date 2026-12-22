package store

// What a person who may not be told of the whole library reads of acquire's
// records.
//
// acquire keeps what the library holds as facts of its titles and targets,
// and a person may be limited to some of the catalog's libraries. Which
// titles a person may be told of is the catalog's to say (the app asks it);
// what they read of the others is decided here, in one place: a read made
// with AsNotHeld takes its titles and targets from titlesOf and targetsOf,
// which give them as they would be if the library held none of them. So the
// counts, the statuses and the lists a read makes of them are those of a
// title that is not held, by the same conditions.
//
// A title that awaits approval reads as one asked for just now: what acquire
// kept of it before it was first asked for — an import, an earlier follow —
// would tell that it has a past, which one that is not held has not. So it is
// what RequestTitle makes and what TMDB was read to say of it since:
// monitored and followed by nobody, a series without seasons and episodes.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
)

// NotHeld are the titles, by id, a reader may not be told the library holds.
type NotHeld struct {
	// Gone are read as titles acquire does not track: nobody asked for them.
	Gone []string
	// Fresh are read as titles a request has just made: asked for, and not
	// approved.
	Fresh []string
	// Held are read with nothing held: titles a request was approved for, as
	// that request would have made them.
	Held []string
	// Ended are those of Held whose approval was taken back: they read as
	// followed no longer, monitored by nobody.
	Ended []string
	// Unnamed are those of Fresh and Held whose holdings are not known
	// because the catalog holds a title of their name without an identity:
	// they read as titles whose holdings are known.
	Unnamed []string
}

type notHeldKey struct{}

// AsNotHeld is ctx for a reader who may not be told the library holds the
// titles of n: every read of titles and targets made with it reads them so.
// It is for reads alone.
func AsNotHeld(ctx context.Context, n NotHeld) context.Context {
	return context.WithValue(ctx, notHeldKey{}, n)
}

func notHeldOf(ctx context.Context) NotHeld {
	n, _ := ctx.Value(notHeldKey{}).(NotHeld)
	return n
}

// all are the titles of n, however they are read.
func (n NotHeld) all() []string { return slices.Concat(n.Gone, n.Fresh, n.Held) }

// Hides reports whether a read with ctx is told nothing of what the library
// holds of the title.
func Hides(ctx context.Context, titleID string) bool {
	return slices.Contains(notHeldOf(ctx).all(), titleID)
}

// readsAsNew reports whether a read with ctx takes the title for one a
// request has just made.
func readsAsNew(ctx context.Context, titleID string) bool {
	return slices.Contains(notHeldOf(ctx).Fresh, titleID)
}

// The fields of a target as they are of one the library does not hold.
const notHeldTarget = `{"state":"wanted","detail":"","detail_code":"","detail_data":{},"detail_proof":"",` +
	`"grab_id":"","reserved_by":"","grab_failures":0,"retry_at":null,"handed_over_at":null,"grab_requested_at":null,` +
	`"search_outcome":"","search_detail":"","last_search_at":null,"search_backoff_until":null,"search_failures":0,` +
	`"held_item_id":"","held_via":"","held_playable":false,"held_release":"","held_as":"","held_score":0,"held_source":"",` +
	`"ever_held":false}`

// The fields of a title that reads as just asked for: what RequestTitle
// leaves, what TMDB's read of a series nobody monitors leaves of its air
// times, and nothing of the catalog's. unreadTitle are those of one TMDB was
// not read for since it was asked for, failedBefore those of a read that
// failed before.
const (
	newTitle = `{"origin":"request","pre_monitored":null,"pre_monitor_new":null,"monitored":false,"monitor_new":false,` +
		`"followed_at":null,"unfollowed_at":null,"series_type":"standard","catalog_id":"","holdings_error":"",` +
		`"schedule_at":null,"schedule_error":"","schedule_code":"","schedule_data":{},"schedule_version":0}`
	unreadTitle = `{"inventory_at":null,"tmdb_status":"","status":"","tmdb_seasons":0,"genres":[],"tmdb_type":"",` +
		`"origin_country":[],"tvdb_id":null,"imdb_id":""}`
	failedBefore = `{"inventory_error":"","inventory_code":"","inventory_data":{},"inventory_retry_at":null}`
)

// askedSQL is when the title of the id column was first asked for.
func askedSQL(id string) string {
	return `(SELECT min(q.requested_at) FROM wanted_items q WHERE q.title_id = ` + id + `)`
}

// requestWordsSQL are the words the oldest request for the title y gives it,
// where the import tracks it under words of its own; tmdbStatusSQL is the
// status TMDB's read gives a title a request made (applyTitleRead).
const (
	requestWordsSQL = `COALESCE((SELECT jsonb_build_object('title', q.title, 'year', NULLIF(q.year, 0),
		'sort_title', regexp_replace(lower(btrim(q.title)), '^(the|a|an) (.+)$', '\2'))
		FROM wanted_items q WHERE q.title_id = y.id AND y.origin <> 'request'
		ORDER BY q.requested_at, q.id LIMIT 1), '{}')`
	tmdbStatusSQL = `CASE
		WHEN y.kind = 'movie' THEN CASE WHEN lower(y.tmdb_status) = 'released' THEN 'released' ELSE '' END
		WHEN lower(btrim(y.tmdb_status)) IN ('returning series', 'in production', 'planned') THEN 'continuing'
		ELSE 'ended' END`
)

// unreadSinceAskedSQL is the condition "the title of the alias was asked for,
// and TMDB was not read for it since".
func unreadSinceAskedSQL(title string) string {
	return `(` + askedSQL(title+".id") + ` IS NOT NULL AND COALESCE(` + title + `.inventory_at < ` +
		askedSQL(title+".id") + `, true))`
}

// approvedTitleSQL is the fields of the title y as they read once it is taken
// for one a request was made for and approved: the request's title where an
// import tracked it before, and nothing dated before it was asked for.
func approvedTitleSQL() string {
	return `'{"catalog_id":"","holdings_error":""}'::jsonb
	|| CASE WHEN y.origin <> 'request' AND EXISTS (SELECT 1 FROM wanted_items q WHERE q.title_id = y.id)
		THEN '{"origin":"request","series_type":"standard","pre_monitored":null,"pre_monitor_new":null}'::jsonb
			|| ` + requestWordsSQL + ` || jsonb_build_object('status', ` + tmdbStatusSQL + `)
		ELSE '{}' END
	-- what was read before it was asked for counts as not read yet
	|| CASE WHEN y.holdings_at < ` + askedSQL("y.id") + ` THEN '{"holdings_at":null}'::jsonb ELSE '{}' END
	|| CASE WHEN ` + unreadSinceAskedSQL("y") + ` THEN '` + unreadTitle + `'::jsonb ELSE '{}' END
	|| CASE WHEN y.inventory_at < ` + askedSQL("y.id") + ` THEN '` + failedBefore + `'::jsonb ELSE '{}' END
	-- air times are read with TMDB's read of a followed series: what their
	-- source could not say of this one is the same whenever it is asked, so
	-- only the day of that read moves; where TMDB was not read since the
	-- approval, nor were they
	|| CASE WHEN y.schedule_at < ` + askedSQL("y.id") + ` THEN CASE
		WHEN ` + unreadSinceApprovalSQL("y") + `
		THEN '{"schedule_at":null,"schedule_error":"","schedule_code":"","schedule_data":{}}'::jsonb
		ELSE jsonb_build_object('schedule_at', ` + askedSQL("y.id") + `) END
	   ELSE '{}' END`
}

// newTitleSQL is the fields of the title y as they read once it is taken for
// one just asked for. A title the import tracks under words of its own takes
// the request's.
var newTitleSQL = `'` + newTitle + `'::jsonb
	|| ` + requestWordsSQL + `
	|| CASE WHEN y.holdings_at < ` + askedSQL("y.id") + ` THEN '{"holdings_at":null}'::jsonb ELSE '{}' END
	|| CASE
		WHEN y.inventory_retry_at IS NULL AND y.inventory_at >= ` + askedSQL("y.id") + `
			THEN jsonb_build_object('status', ` + tmdbStatusSQL + `)
		-- a read since that found the title at fault counts as one, and brought
		-- nothing of it
		WHEN y.inventory_at >= ` + askedSQL("y.id") + ` THEN '` + unreadTitle + `'::jsonb - 'inventory_at'
		ELSE '` + unreadTitle + `'::jsonb END
	|| CASE WHEN y.inventory_at < ` + askedSQL("y.id") + ` THEN '` + failedBefore + `'::jsonb ELSE '{}' END`

// unreadSinceApprovalSQL is the condition "TMDB's answer was not read for the
// title of the alias since its request was approved": a series not told of has
// no episodes until then, as one the library does not hold has none. A read
// that found the title at fault (inventory_retry_at) read nothing of it.
func unreadSinceApprovalSQL(title string) string {
	return `COALESCE(` + title + `.inventory_retry_at IS NOT NULL OR ` + title + `.inventory_at <
		(SELECT min(q.decided_at) FROM wanted_items q WHERE q.title_id = ` + title + `.id AND q.approval = 'approved'),
		` + title + `.inventory_at IS NULL)`
}

// titlesOf is what a read takes its titles from — the table, or the titles as
// a reader of ctx may be told of them — binding values to args.
func titlesOf(ctx context.Context, args []any) (string, []any) {
	n := notHeldOf(ctx)
	if len(n.all()) == 0 {
		return "titles", args
	}
	args = append(args, nonNil(n.Fresh), nonNil(n.Held), nonNil(n.Unnamed), nonNil(n.Gone), nonNil(n.Ended))
	f, h, u, g, e := len(args)-4, len(args)-3, len(args)-2, len(args)-1, len(args)
	return fmt.Sprintf(`(SELECT r.* FROM titles y CROSS JOIN LATERAL jsonb_populate_record(y,
		CASE WHEN y.id = ANY($%d::text[]) THEN %s
		     WHEN y.id = ANY($%d::text[]) THEN %s
		     ELSE '{}'::jsonb END
		|| CASE WHEN y.id = ANY($%d::text[]) THEN '{"monitored":false,"monitor_new":false}'::jsonb ELSE '{}' END
		|| CASE WHEN y.id = ANY($%d::text[]) THEN jsonb_build_object('holdings_at',
		     CASE WHEN y.updated_at >= COALESCE(%s, y.updated_at) THEN y.updated_at END)
		   ELSE '{}'::jsonb END) r
		WHERE NOT (y.id = ANY($%d::text[])))`, f, newTitleSQL, h, approvedTitleSQL(), e, u, askedSQL("y.id"), g), args
}

// targetsOf is what a read takes its targets from, as titlesOf does for
// titles. A title that reads as just asked for has no episodes, and its
// movie's target only once TMDB was read for it since; an approved series has
// episodes once TMDB was read for it since its approval; and a target of a
// title not told of is no older than its title's request.
func targetsOf(ctx context.Context, args []any) (string, []any) {
	n := notHeldOf(ctx)
	if len(n.all()) == 0 {
		return "acquisition_targets", args
	}
	args = append(args, nonNil(n.Fresh), nonNil(n.Held), nonNil(n.Gone), nonNil(n.Ended))
	f, h, g, e := len(args)-3, len(args)-2, len(args)-1, len(args)
	added := `jsonb_build_object('added_at', GREATEST(x.added_at, ` + askedSQL("x.title_id") + `))`
	// A movie's target the import made has no release of its own: it reads with
	// the one TMDB's last read dated (ApplyMovieInventory).
	released := `CASE WHEN x.added_at IS NULL AND x.season_number IS NULL THEN COALESCE((SELECT
		i.inventory_data->'release' FROM titles i WHERE i.id = x.title_id), '{}') ELSE '{}' END`
	return fmt.Sprintf(`(SELECT r.* FROM acquisition_targets x CROSS JOIN LATERAL jsonb_populate_record(x,
		CASE WHEN x.title_id = ANY($%d::text[]) THEN '%s'::jsonb || '{"monitored":false,"follow_monitored":false}' || %s || %s
		     WHEN x.title_id = ANY($%d::text[]) THEN %s || %s || CASE WHEN x.state = 'held' THEN '%s'::jsonb ELSE '{}' END
		     ELSE '{}'::jsonb END
		|| CASE WHEN x.title_id = ANY($%d::text[]) THEN '{"monitored":false}'::jsonb ELSE '{}' END) r
		WHERE NOT (x.title_id = ANY($%d::text[]))
		  AND NOT (x.title_id = ANY($%d::text[]) AND (x.season_number IS NOT NULL OR NOT EXISTS
		      (SELECT 1 FROM titles i WHERE i.id = x.title_id AND i.inventory_retry_at IS NULL AND i.inventory_at >= %s)))
		  AND NOT (x.title_id = ANY($%d::text[]) AND x.season_number IS NOT NULL AND EXISTS
		      (SELECT 1 FROM titles i WHERE i.id = x.title_id AND %s))
		  -- a movie has no target before TMDB was read for the request
		  AND NOT (x.title_id = ANY($%d::text[]) AND x.season_number IS NULL AND EXISTS
		      (SELECT 1 FROM titles i WHERE i.id = x.title_id AND %s)))`,
		f, notHeldTarget, added, released, h, added, released, notHeldTarget, e, g, f, askedSQL("x.title_id"), h,
		unreadSinceApprovalSQL("i"), h, unreadSinceAskedSQL("i")), args
}

// hasEpisodesSQL is the condition "a read may look at the seasons and
// episodes of the title t beside titlesOf and targetsOf", binding values to
// args: it may of no title that reads as having none.
func hasEpisodesSQL(ctx context.Context, args []any) (string, []any) {
	n := notHeldOf(ctx)
	if len(n.Fresh) == 0 && len(n.Held) == 0 {
		return "true", args
	}
	args = append(args, nonNil(n.Fresh), nonNil(n.Held))
	return fmt.Sprintf("NOT (t.id = ANY($%d::text[]) OR t.id = ANY($%d::text[]) AND %s)",
		len(args)-1, len(args), unreadSinceApprovalSQL("t")), args
}

// asRead is a title read with ctx as its reader may be told of it.
func asRead(ctx context.Context, t Title) Title {
	if readsAsNew(ctx, t.ID) {
		t.LongSeason = false
	}
	return t
}

// LibraryTitle is a tracked title with the ids the catalog gave acquire for
// what it holds of it.
type LibraryTitle struct {
	TitleID string
	Kind    string
	TMDBID  int64
	// Own is the catalog's id of the movie or the series, "" for none kept;
	// Items those of held episodes of it (a few), and of what a request's
	// download became.
	Own   string
	Items []string
	// Approval is its request's — approved where any request of it is — and
	// "" for a title nobody asked for.
	Approval string
	// HoldingsError is why its holdings are not known, "" where they are.
	HoldingsError string
	// Ended: a follow of it ended after it was first asked for — a request
	// approved and taken back.
	Ended bool
}

// LibraryTitles reads the tracked titles named — every one for none named —
// with what the catalog gave for them.
func (s *Store) LibraryTitles(ctx context.Context, titleIDs ...string) ([]LibraryTitle, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT t.id, t.kind, t.tmdb_id, t.catalog_id,
		       COALESCE((SELECT array_agg(i) FROM (SELECT DISTINCT a.held_item_id AS i FROM acquisition_targets a
		                  WHERE a.title_id = t.id AND a.held_item_id <> '' ORDER BY 1 LIMIT 5) held), '{}'),
		       COALESCE((SELECT array_agg(DISTINCT w.item_id) FROM wanted_items w WHERE w.title_id = t.id AND w.item_id <> ''), '{}'),
		       COALESCE((SELECT w.approval FROM wanted_items w WHERE w.title_id = t.id
		                  ORDER BY w.approval = 'approved' DESC LIMIT 1), ''),
		       t.holdings_error,
		       COALESCE(t.unfollowed_at >= `+askedSQL("t.id")+`, false)
		  FROM titles t
		 WHERE cardinality($1::text[]) = 0 OR t.id = ANY($1)`, nonNil(titleIDs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []LibraryTitle
	for rows.Next() {
		var t LibraryTitle
		var held, asked []string
		if err := rows.Scan(&t.TitleID, &t.Kind, &t.TMDBID, &t.Own, &held, &asked, &t.Approval, &t.HoldingsError, &t.Ended); err != nil {
			return nil, err
		}
		t.Items = append(held, asked...)
		out = append(out, t)
	}
	return out, rows.Err()
}

// The title a subject stands for — the id of a request, a target, a target
// grab or a title itself —, joined to the column subject; subjectTitle is
// that title's id, NULL or "" for none.
const (
	subjectTitle = `COALESCE(NULLIF(sw.title_id, ''), sa.title_id, sg.title_id, st.id)`
	subjectJoins = `
		  LEFT JOIN wanted_items sw ON sw.id = %[1]s
		  LEFT JOIN acquisition_targets sa ON sa.id = %[1]s
		  LEFT JOIN target_grabs sg ON sg.id = %[1]s
		  LEFT JOIN titles st ON st.id = %[1]s`
)

// TitlesOfSubjects are the titles the subjects of history entries and the ids
// of downloads stand for, by subject. A subject that stands for none is left
// out.
func (s *Store) TitlesOfSubjects(ctx context.Context, subjects []string) (map[string]string, error) {
	out := map[string]string{}
	if len(subjects) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, COALESCE(`+subjectTitle+`, '')
		  FROM unnest($1::text[]) AS u(id)`+fmt.Sprintf(subjectJoins, "u.id"), subjects)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var subject, title string
		if err := rows.Scan(&subject, &title); err != nil {
			return nil, err
		}
		if title != "" {
			out[subject] = title
		}
	}
	return out, rows.Err()
}

// HistoryOfTitles is the newest entries of the history, limit at the most, of
// the titles a read with ctx is told of: an entry that stands for no title is
// left out.
func (s *Store) HistoryOfTitles(ctx context.Context, limit int) ([]map[string]any, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT `+historyCols+` FROM history h`+fmt.Sprintf(subjectJoins, "h.subject")+`
		 WHERE COALESCE(`+subjectTitle+`, '') <> '' AND NOT (`+subjectTitle+` = ANY($2::text[]))
		 ORDER BY h.at DESC LIMIT $1`, historyLimit(limit), nonNil(notHeldOf(ctx).all()))
	if err != nil {
		return nil, err
	}
	return scanHistory(rows)
}

// AskedAmong are the requests among ids that sub asked for, each with the
// item its download became ("" for none).
func (s *Store) AskedAmong(ctx context.Context, sub string, ids []string) (map[string]string, error) {
	out := map[string]string{}
	if sub == "" || len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, item_id FROM wanted_items
		 WHERE id = ANY($2)
		   AND ((requested_by = $1 AND NOT askers_kept) OR id IN (SELECT wanted_id FROM wanted_askers WHERE sub = $1))`,
		sub, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, item string
		if err := rows.Scan(&id, &item); err != nil {
			return nil, err
		}
		out[id] = item
	}
	return out, rows.Err()
}

// MarkHeldHidden records on a request, whatever its approval, that a person
// who may not be told of it asked for a title the library holds: why is what
// an admin reads, text the sentence of it. No rule approves a request so
// marked.
func (s *Store) MarkHeldHidden(ctx context.Context, id string, why Wait, text string) error {
	_, err := s.pool.Exec(ctx, `UPDATE wanted_items SET wait_reason = $2, wait_code = $3, wait_data = $4::jsonb WHERE id = $1`,
		id, clipText(text), string(why.Code), why.data())
	return err
}

type onlyItemsKey struct{}

// OnlyItems is ctx for reads of the subtitle work of the items named alone:
// those a limited person may be told of. None named is none.
func OnlyItems(ctx context.Context, items []string) context.Context {
	return context.WithValue(ctx, onlyItemsKey{}, nonNil(items))
}

// onlyItems is what a read is narrowed to: nil (NULL) for every item.
func onlyItems(ctx context.Context) []string {
	items, _ := ctx.Value(onlyItemsKey{}).([]string)
	return items
}

// SubtitleItems are the items the subtitle work holds anything of.
func (s *Store) SubtitleItems(ctx context.Context) ([]string, error) {
	rows, err := s.pool.Query(ctx, `SELECT DISTINCT item_id FROM subtitle_wants`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

// A person's limit — or that they have none — is kept as the newest of their
// own tokens said it, under their subject, for what is told to them when they
// are not calling: the "ready" notices. The value is {"limit": …, "issued": the
// token's issue time in seconds}.
const limitKeyPrefix = "limit:"

// KeepLimit keeps sub's limit, value as JSON, as a token issued at issued said
// it, and reports whether that is what is kept now. Where it is kept already,
// or a newer token said otherwise, nothing is written and no row locked.
func (s *Store) KeepLimit(ctx context.Context, sub string, value any, issued time.Time) (bool, error) {
	body, err := json.Marshal(value)
	if err != nil {
		return false, err
	}
	key := limitKeyPrefix + sub
	var same, older bool
	err = s.pool.QueryRow(ctx, `
		SELECT value->'limit' = $2::jsonb, COALESCE((value->>'issued')::bigint > $3, false)
		  FROM acquire_settings WHERE key = $1`, key, string(body), issued.Unix()).Scan(&same, &older)
	switch {
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return false, err
	case err == nil && (same || older):
		return same, nil
	}
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO acquire_settings (key, value)
		VALUES ($1, jsonb_build_object('limit', $2::jsonb, 'issued', $3::bigint))
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()
		 WHERE COALESCE((acquire_settings.value->>'issued')::bigint, 0) <= $3`, key, string(body), issued.Unix())
	return err == nil && tag.RowsAffected() > 0, err
}

// KeptLimit reads what was kept of sub's limit into value; false where
// nothing ever was.
func (s *Store) KeptLimit(ctx context.Context, sub string, value any) (bool, error) {
	var body []byte
	err := s.pool.QueryRow(ctx, `SELECT value->'limit' FROM acquire_settings WHERE key = $1`, limitKeyPrefix+sub).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(body, value)
}
