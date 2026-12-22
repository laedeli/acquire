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

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// NotHeld are the titles, by id, a reader may not be told the library holds.
type NotHeld struct {
	// Gone are read as titles acquire does not track: nobody asked for them.
	Gone []string
	// Fresh are read as titles only a request made: asked for, and not
	// approved. Nothing of them is held, and they are monitored while they
	// are followed, as a request's follow leaves them.
	Fresh []string
	// Held are read with nothing held: titles a request was approved for.
	Held []string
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

// Hides reports whether a read with ctx is told nothing of what the library
// holds of the title.
func Hides(ctx context.Context, titleID string) bool {
	n := notHeldOf(ctx)
	for _, ids := range [][]string{n.Gone, n.Fresh, n.Held} {
		for _, id := range ids {
			if id == titleID {
				return true
			}
		}
	}
	return false
}

// The fields of a target as they are of one the library does not hold, and
// those of a title only a request made.
const (
	notHeldTarget = `{"state":"wanted","detail":"","detail_code":"","detail_data":{},"detail_proof":"",` +
		`"grab_id":"","reserved_by":"","grab_failures":0,"retry_at":null,"handed_over_at":null,"grab_requested_at":null,` +
		`"search_outcome":"","search_detail":"","last_search_at":null,"search_backoff_until":null,"search_failures":0,` +
		`"held_item_id":"","held_via":"","held_playable":false,"held_release":"","held_as":"","held_score":0,"held_source":"",` +
		`"ever_held":false}`
	freshTitle = `{"origin":"request","pre_monitored":false,"pre_monitor_new":false,"catalog_id":"","holdings_error":""}`
	// A title only a request made is monitored while it is followed, and no
	// longer: the title y, and the target x by its title.
	freshTitleMonitored  = `jsonb_build_object('monitored', ` + followedY + `, 'monitor_new', ` + followedY + `)`
	followedY            = `(y.followed_at IS NOT NULL AND y.unfollowed_at IS NULL)`
	freshTargetMonitored = `jsonb_build_object('follow_monitored', true, 'monitored', EXISTS (SELECT 1 FROM titles f
		WHERE f.id = x.title_id AND f.followed_at IS NOT NULL AND f.unfollowed_at IS NULL))`
)

// titlesOf is what a read takes its titles from — the table, or the titles as
// a reader of ctx may be told of them — binding values to args.
func titlesOf(ctx context.Context, args []any) (string, []any) {
	n := notHeldOf(ctx)
	if len(n.Gone) == 0 && len(n.Fresh) == 0 {
		return "titles", args
	}
	args = append(args, nonNil(n.Fresh), nonNil(n.Gone))
	return fmt.Sprintf(`(SELECT r.* FROM titles y CROSS JOIN LATERAL jsonb_populate_record(y,
		CASE WHEN y.id = ANY($%d::text[]) THEN '%s'::jsonb || %s ELSE '{}'::jsonb END) r WHERE NOT (y.id = ANY($%d::text[])))`,
		len(args)-1, freshTitle, freshTitleMonitored, len(args)), args
}

// targetsOf is what a read takes its targets from, as titlesOf does for
// titles.
func targetsOf(ctx context.Context, args []any) (string, []any) {
	n := notHeldOf(ctx)
	if len(n.Gone) == 0 && len(n.Fresh) == 0 && len(n.Held) == 0 {
		return "acquisition_targets", args
	}
	args = append(args, nonNil(n.Fresh), nonNil(n.Held), nonNil(n.Gone))
	f, h, g := len(args)-2, len(args)-1, len(args)
	return fmt.Sprintf(`(SELECT r.* FROM acquisition_targets x CROSS JOIN LATERAL jsonb_populate_record(x,
		CASE WHEN x.title_id = ANY($%d::text[]) THEN '%s'::jsonb || %s
		     WHEN x.state = 'held' AND x.title_id = ANY($%d::text[]) THEN '%s'::jsonb
		     ELSE '{}'::jsonb END) r
		WHERE NOT (x.title_id = ANY($%d::text[])))`,
		f, notHeldTarget, freshTargetMonitored, h, notHeldTarget, g), args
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
		                  ORDER BY w.approval = 'approved' DESC LIMIT 1), '')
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
		if err := rows.Scan(&t.TitleID, &t.Kind, &t.TMDBID, &t.Own, &held, &asked, &t.Approval); err != nil {
			return nil, err
		}
		t.Items = append(held, asked...)
		out = append(out, t)
	}
	return out, rows.Err()
}

// TitlesOfSubjects are the titles the subjects of history entries and the ids
// of downloads stand for, by subject: a request's, a target's, a target
// grab's title, or the title itself. A subject that stands for none is left
// out.
func (s *Store) TitlesOfSubjects(ctx context.Context, subjects []string) (map[string]string, error) {
	out := map[string]string{}
	if len(subjects) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT u.id, COALESCE(NULLIF(w.title_id, ''), a.title_id, g.title_id, t.id, '')
		  FROM unnest($1::text[]) AS u(id)
		  LEFT JOIN wanted_items w ON w.id = u.id
		  LEFT JOIN acquisition_targets a ON a.id = u.id
		  LEFT JOIN target_grabs g ON g.id = u.id
		  LEFT JOIN titles t ON t.id = u.id`, subjects)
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

// A limited person's limit is kept as their last call said it, under their
// subject, for what is told to them when they are not calling: the "ready"
// notices.
const limitKeyPrefix = "limit:"

// KeepLimit keeps sub's limit, value as JSON.
func (s *Store) KeepLimit(ctx context.Context, sub string, value any) error {
	body, err := json.Marshal(value)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO acquire_settings (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()
		 WHERE acquire_settings.value <> EXCLUDED.value`, limitKeyPrefix+sub, string(body))
	return err
}

// ForgetLimit drops what was kept of sub's limit: they have none.
func (s *Store) ForgetLimit(ctx context.Context, sub string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM acquire_settings WHERE key = $1`, limitKeyPrefix+sub)
	return err
}

// KeptLimit reads the limit kept of sub into value; false where none is.
func (s *Store) KeptLimit(ctx context.Context, sub string, value any) (bool, error) {
	var body []byte
	err := s.pool.QueryRow(ctx, `SELECT value FROM acquire_settings WHERE key = $1`, limitKeyPrefix+sub).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(body, value)
}
