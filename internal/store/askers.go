package store

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"sort"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

// Who asked for a request, each of them, and the "ready" notices posted to
// them (migration 031).
//
// One request is made per title, and asking for it again finds the request
// there is: the request keeps the first who asked (RequestedBy), and
// wanted_askers keeps everyone who did. A request from before keeps
// RequestedBy alone, which stands for its first asker where it was not
// handed over on someone's behalf (RequestedVia).

// Asker is a person who asked for a request: the subject of their token, the
// name it carried ("" for none) and when they asked.
type Asker struct {
	Sub     string
	Name    string
	AskedAt time.Time
}

// KeepAskers records that a request just made keeps its askers, with its
// first: nil for one an admin handed over on someone's behalf, which has
// none.
func (s *Store) KeepAskers(ctx context.Context, wantedID string, first *Asker) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `UPDATE wanted_items SET askers_kept = true WHERE id = $1`, wantedID); err != nil {
			return err
		}
		if first == nil || first.Sub == "" {
			return nil
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO wanted_askers (wanted_id, sub, name) VALUES ($1, $2, NULLIF($3, ''))
			ON CONFLICT (wanted_id, sub) DO NOTHING`, wantedID, first.Sub, first.Name)
		return err
	})
}

// AddAsker records one more person who asked for a request. Asking again
// changes nothing: when they first asked, and by which name, stay.
func (s *Store) AddAsker(ctx context.Context, wantedID, sub, name string) error {
	if sub == "" {
		return nil
	}
	_, err := s.pool.Exec(ctx, `
		INSERT INTO wanted_askers (wanted_id, sub, name) VALUES ($1, $2, NULLIF($3, ''))
		ON CONFLICT (wanted_id, sub) DO NOTHING`, wantedID, sub, name)
	return err
}

// AskersOf are the people who asked for each of the requests named, by
// request, the first first: those recorded, and of a request from before its
// RequestedBy, where it was not handed over on someone's behalf.
func (s *Store) AskersOf(ctx context.Context, ids []string) (map[string][]Asker, error) {
	out := map[string][]Asker{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT wanted_id, sub, coalesce(name, ''), asked_at FROM wanted_askers WHERE wanted_id = ANY($1)
		UNION ALL
		SELECT w.id, w.requested_by, coalesce(w.requested_by_name, ''), w.requested_at FROM wanted_items w
		 WHERE w.id = ANY($1) AND NOT w.askers_kept AND w.requested_by <> '' AND coalesce(w.requested_via, '') = ''
		   AND NOT EXISTS (SELECT 1 FROM wanted_askers a WHERE a.wanted_id = w.id AND a.sub = w.requested_by)
		ORDER BY 4, 2`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var a Asker
		if err := rows.Scan(&id, &a.Sub, &a.Name, &a.AskedAt); err != nil {
			return nil, err
		}
		out[id] = append(out[id], a)
	}
	return out, rows.Err()
}

// NamesOf are the names the tokens of the subjects named last carried as
// they asked for a request, by subject; a subject none was seen for is not
// in it. A call from the apps carries a pass, which names nobody: a request
// asked for there is named by what acquire saw before.
func (s *Store) NamesOf(ctx context.Context, subs []string) (map[string]string, error) {
	out := map[string]string{}
	if len(subs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT ON (sub) sub, name FROM (
		  SELECT sub, name, asked_at AS at FROM wanted_askers WHERE sub = ANY($1) AND coalesce(name, '') <> ''
		  UNION ALL
		  SELECT requested_by, requested_by_name, requested_at FROM wanted_items
		   WHERE requested_by = ANY($1) AND NOT askers_kept AND coalesce(requested_by_name, '') <> ''
		     AND coalesce(requested_via, '') = ''
		) seen ORDER BY sub, at DESC`, subs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var sub, name string
		if err := rows.Scan(&sub, &name); err != nil {
			return nil, err
		}
		out[sub] = name
	}
	return out, rows.Err()
}

// ErrNotAsker: a person took back an ask of a request they are not an
// asker of.
var ErrNotAsker = errors.New("you did not ask for this request")

// Withdrawn is what taking back an ask left: how many still ask for the
// request, and whether the request ended with it.
type Withdrawn struct {
	Left  int
	Ended bool
}

// WithdrawAsker takes back sub's ask of request wantedID, at once with
// anyone else's: sub is no longer among its askers (AskersOf), nor told when
// it is ready. A request from before keeps its first asker in wanted_askers
// from then on, as one made since does. Where nobody asks for it any more
// and nothing was grabbed for it — no grab of its own, no target grab of its
// title since it was made, it is not fulfilled, and no admin declined it —
// the request ends, as
// DeleteWanted ends it; otherwise it stays. ErrNotFound for no such
// request, ErrNotAsker where sub does not ask for it.
func (s *Store) WithdrawAsker(ctx context.Context, wantedID, sub string) (Withdrawn, error) {
	var out Withdrawn
	if sub == "" {
		return out, ErrNotAsker
	}
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		var kept bool
		var first, firstName, via, status, titleID, approval string
		var at time.Time
		err := tx.QueryRow(ctx, `SELECT askers_kept, requested_by, coalesce(requested_by_name, ''), coalesce(requested_via, ''),
		                                status, coalesce(title_id, ''), requested_at, coalesce(approval, '')
		                           FROM wanted_items WHERE id = $1 FOR UPDATE`, wantedID).
			Scan(&kept, &first, &firstName, &via, &status, &titleID, &at, &approval)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if !kept {
			// Its first asker, kept from now on as one made since keeps it.
			if first != "" && via == "" {
				if _, err := tx.Exec(ctx, `
					INSERT INTO wanted_askers (wanted_id, sub, name, asked_at) VALUES ($1, $2, NULLIF($3, ''), $4)
					ON CONFLICT (wanted_id, sub) DO NOTHING`, wantedID, first, firstName, at); err != nil {
					return err
				}
			}
			if _, err := tx.Exec(ctx, `UPDATE wanted_items SET askers_kept = true WHERE id = $1`, wantedID); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `DELETE FROM wanted_askers WHERE wanted_id = $1 AND sub = $2`, wantedID, sub)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return ErrNotAsker
		}
		if _, err := tx.Exec(ctx, `DELETE FROM request_notices WHERE wanted_id = $1 AND sub = $2 AND posted_at IS NULL`, wantedID, sub); err != nil {
			return err
		}
		var grabbed bool
		if err := tx.QueryRow(ctx, `
			SELECT (SELECT count(*) FROM wanted_askers WHERE wanted_id = $1),
			       EXISTS (SELECT 1 FROM grabs WHERE wanted_id = $1)
			    OR EXISTS (SELECT 1 FROM downloads WHERE wanted_id = $1)
			    OR EXISTS (SELECT 1 FROM target_grabs WHERE $2 <> '' AND title_id = $2 AND created_at >= $3)`,
			wantedID, titleID, at).Scan(&out.Left, &grabbed); err != nil {
			return err
		}
		// A declined request stays, its decline kept: asking again for it
		// is not a way past an admin's word.
		if out.Left > 0 || grabbed || status == "fulfilled" || approval == ApprovalDeclined || status == "declined" {
			return nil
		}
		for _, q := range []string{
			`DELETE FROM request_notices WHERE wanted_id = $1 AND posted_at IS NULL`,
			`DELETE FROM wanted_items WHERE id = $1`,
		} {
			if _, err := tx.Exec(ctx, q, wantedID); err != nil {
				return err
			}
		}
		out.Ended = true
		return nil
	})
	return out, err
}

// RequestsAskedBy are the requests sub asked for, newest first, limit at the
// most: those they are an asker of, and of those from before acquire kept
// every asker, those made with their token.
func (s *Store) RequestsAskedBy(ctx context.Context, sub string, limit int) ([]Wanted, error) {
	if sub == "" {
		return nil, nil
	}
	return s.wantedRows(ctx, `
		SELECT `+wantedCols+` FROM wanted_items
		 WHERE (requested_by = $1 AND NOT askers_kept) OR id IN (SELECT wanted_id FROM wanted_askers WHERE sub = $1)
		 ORDER BY requested_at DESC LIMIT $2`, sub, limit)
}

// NewestWanted are the requests, newest first, limit at the most.
func (s *Store) NewestWanted(ctx context.Context, limit int) ([]Wanted, error) {
	return s.wantedRows(ctx, `SELECT `+wantedCols+` FROM wanted_items ORDER BY requested_at DESC LIMIT $1`, limit)
}

// WantedForTMDB are the requests for any of the TMDB ids named, newest
// first: a title's kind is told by its media type.
func (s *Store) WantedForTMDB(ctx context.Context, ids []int64) ([]Wanted, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	return s.wantedRows(ctx, `SELECT `+wantedCols+` FROM wanted_items WHERE tmdb_id = ANY($1) ORDER BY requested_at DESC`, ids)
}

// CatalogIDs are the catalog's ids of the titles acquire tracks with any of
// the TMDB ids named whose holdings were read and the library holds, by
// "kind:tmdb".
func (s *Store) CatalogIDs(ctx context.Context, ids []int64) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `
		SELECT kind, tmdb_id, catalog_id FROM titles
		 WHERE tmdb_id = ANY($1) AND catalog_id <> '' AND holdings_at IS NOT NULL`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind, id string
		var tmdb int64
		if err := rows.Scan(&kind, &tmdb, &id); err != nil {
			return nil, err
		}
		out[kind+":"+strconv.FormatInt(tmdb, 10)] = id
	}
	return out, rows.Err()
}

func (s *Store) wantedRows(ctx context.Context, sql string, args ...any) ([]Wanted, error) {
	rows, err := s.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Wanted
	for rows.Next() {
		w, err := scanWanted(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// ReadyNotice is a "ready" notice to one person who asked for a request:
// the title it names — its kind, TMDB id, the request's title and where that
// came from (Wanted.TitleSource), and the catalog's id of it where that was
// known when it was made —, how often it was tried, and the claim it was
// claimed under (ClaimNotices).
type ReadyNotice struct {
	WantedID    string
	Sub         string
	Kind        string
	TMDBID      int64
	Title       string
	TitleSource string
	Item        string
	Tries       int
	CreatedAt   time.Time
	Claim       string
}

// QueueNotices makes a "ready" notice of request w for each person named who
// asked for it, made at made and to be posted from at on: once, so a person
// told of a request is never told of it again. item is the catalog's id of
// its title, where known. made is the clock of the replica that makes it,
// which takes its age by the same clock (ReadyNotice.CreatedAt), never the
// database's. It answers how many it made.
func (s *Store) QueueNotices(ctx context.Context, w Wanted, kind, item string, subs []string, at, made time.Time) (int64, error) {
	if len(subs) == 0 {
		return 0, nil
	}
	tag, err := s.pool.Exec(ctx, `
		INSERT INTO request_notices (wanted_id, sub, kind, tmdb_id, title, title_source, item, next_try_at, created_at)
		SELECT $1, sub, $2, $3, $4, $5, $6, $7, $9 FROM unnest($8::text[]) AS sub WHERE sub <> ''
		ON CONFLICT (wanted_id, sub) DO NOTHING`, w.ID, kind, w.TMDBID, w.Title, w.TitleSource, item, at, subs, made)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ClaimNotices are the notices due at now, limit at the most, the longest
// due first, each held for lease meanwhile under a claim of this call's own:
// another replica takes none of them while this one posts them — one that
// claims at once passes over them, and waits on none. What becomes of each
// is recorded under that claim alone (NoticePosted, NoticeLater,
// NoticeGivenUp), and the claim holds it again as it is posted
// (HoldNotice): a claim whose lease ran out, and another claimed the notice
// since, posts and records nothing.
func (s *Store) ClaimNotices(ctx context.Context, now time.Time, limit int, lease time.Duration) ([]ReadyNotice, error) {
	claim, err := newClaim()
	if err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `
		UPDATE request_notices n SET next_try_at = $1::timestamptz + make_interval(secs => $3), claim = $4
		  FROM (SELECT wanted_id, sub FROM request_notices
		         WHERE posted_at IS NULL AND gave_up_at IS NULL AND next_try_at <= $1
		         ORDER BY next_try_at, created_at, wanted_id, sub LIMIT $2 FOR UPDATE SKIP LOCKED) due
		 WHERE n.wanted_id = due.wanted_id AND n.sub = due.sub
		RETURNING n.wanted_id, n.sub, n.kind, n.tmdb_id, n.title, n.title_source, n.item, n.tries, n.created_at, n.claim`,
		now, limit, lease.Seconds(), claim)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReadyNotice
	for rows.Next() {
		var n ReadyNotice
		if err := rows.Scan(&n.WantedID, &n.Sub, &n.Kind, &n.TMDBID, &n.Title, &n.TitleSource, &n.Item, &n.Tries, &n.CreatedAt, &n.Claim); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	// RETURNING keeps no order: the oldest first, as they were claimed.
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if !a.CreatedAt.Equal(b.CreatedAt) {
			return a.CreatedAt.Before(b.CreatedAt)
		}
		if a.WantedID != b.WantedID {
			return a.WantedID < b.WantedID
		}
		return a.Sub < b.Sub
	})
	return out, rows.Err()
}

// newClaim is a claim of one call of ClaimNotices: 16 random bytes, hex.
func newClaim() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// The notice n names, while the claim it was claimed under holds it and it
// is neither posted nor given up on: what NoticePosted, NoticeLater and
// NoticeGivenUp change, $1 to $3.
const claimedNotice = `wanted_id = $1 AND sub = $2 AND claim = $3 AND posted_at IS NULL AND gave_up_at IS NULL`

// HoldNotice holds a notice n's claim holds for lease from now on, just
// before it is posted: false where the claim holds it no more — its lease
// ran out at now, and another replica may have claimed it since, or it was
// posted or given up on meanwhile —, and it is not to be posted.
func (s *Store) HoldNotice(ctx context.Context, n ReadyNotice, now time.Time, lease time.Duration) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE request_notices SET next_try_at = $4::timestamptz + make_interval(secs => $5)
		 WHERE `+claimedNotice+` AND next_try_at > $4`,
		n.WantedID, n.Sub, n.Claim, now, lease.Seconds())
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// NoticePosted records that a notice was posted, where n's claim holds it:
// false where another replica claimed it since, and it is that one's to
// record.
func (s *Store) NoticePosted(ctx context.Context, n ReadyNotice, at time.Time) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE request_notices SET posted_at = $4, error = '' WHERE `+claimedNotice,
		n.WantedID, n.Sub, n.Claim, at)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// NoticeLater records why a notice was not posted, and when it is tried
// again; failed counts it as a try that failed, not one put off. false
// where n's claim holds it no more.
func (s *Store) NoticeLater(ctx context.Context, n ReadyNotice, next time.Time, why string, failed bool) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE request_notices SET next_try_at = $4, error = $5, tries = tries + CASE WHEN $6 THEN 1 ELSE 0 END
		 WHERE `+claimedNotice,
		n.WantedID, n.Sub, n.Claim, next, clipText(why), failed)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// NoticeGivenUp records that a notice is not posted, and why: a try that
// failed, the last. false where n's claim holds it no more.
func (s *Store) NoticeGivenUp(ctx context.Context, n ReadyNotice, at time.Time, why string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `UPDATE request_notices SET gave_up_at = $4, error = $5, tries = tries + 1 WHERE `+claimedNotice,
		n.WantedID, n.Sub, n.Claim, at, clipText(why))
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// NoticesOf are the notices of a request, by the person they are for: for
// tests and the console's diagnostics.
func (s *Store) NoticesOf(ctx context.Context, wantedID string) (map[string]NoticeState, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sub, item, tries, posted_at, gave_up_at, error FROM request_notices WHERE wanted_id = $1`, wantedID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]NoticeState{}
	for rows.Next() {
		var sub string
		var n NoticeState
		if err := rows.Scan(&sub, &n.Item, &n.Tries, &n.PostedAt, &n.GaveUpAt, &n.Error); err != nil {
			return nil, err
		}
		out[sub] = n
	}
	return out, rows.Err()
}

// NoticeState is how far a notice is.
type NoticeState struct {
	Item     string
	Tries    int
	PostedAt *time.Time
	GaveUpAt *time.Time
	Error    string
}

// WantedByIDs are the requests named, by id; one not there is left out.
func (s *Store) WantedByIDs(ctx context.Context, ids []string) (map[string]Wanted, error) {
	out := map[string]Wanted{}
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := s.wantedRows(ctx, `SELECT `+wantedCols+` FROM wanted_items WHERE id = ANY($1)`, ids)
	if err != nil {
		return nil, err
	}
	for _, w := range rows {
		out[w.ID] = w
	}
	return out, nil
}

// WordTitle is a title acquire tracks that a request made, and is still
// called by the words that request was made with: the person's, or those of
// a request from before acquire kept where its words came from.
type WordTitle struct {
	ID     string
	Kind   string
	TMDBID int64
	Title  string
}

// TitlesCalledByWords are the titles a request made (origin request) that
// carry the name of a request of theirs whose words are not TMDB's, but
// neutral: what NameTitle renames.
func (s *Store) TitlesCalledByWords(ctx context.Context, neutral string) ([]WordTitle, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT DISTINCT t.id, t.kind, t.tmdb_id, t.title FROM titles t JOIN wanted_items w ON w.title_id = t.id
		 WHERE t.origin = $1 AND w.title_source <> 'tmdb' AND t.title = w.title AND t.title <> $2
		 ORDER BY t.id`, OriginRequest, neutral)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []WordTitle
	for rows.Next() {
		var t WordTitle
		if err := rows.Scan(&t.ID, &t.Kind, &t.TMDBID, &t.Title); err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// NameTitle calls a title a request made by name, with its year (0 to keep
// it): only one whose origin is a request, and only while it is still called
// as was (a read of TMDB that renamed it meanwhile wins); year > 0 sets its
// year, < 0 clears it, 0 keeps it. It answers whether it renamed it.
func (s *Store) NameTitle(ctx context.Context, id, was, name string, year int) (bool, error) {
	tag, err := s.pool.Exec(ctx, `
		UPDATE titles SET title = $3, sort_title = $4, year = CASE WHEN $5::int > 0 THEN $5::int WHEN $5::int < 0 THEN NULL ELSE year END, updated_at = now()
		 WHERE id = $1 AND origin = $6 AND title = $2`, id, was, name, SortTitle(name), year, OriginRequest)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}
