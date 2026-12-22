package store

// What is kept of a person's limit, or that they have none, for what is told
// to them when they are not calling: the "ready" notices.
//
// It is one document of acquire_settings for each person:
//
//	limit   the limit, null for none
//	issued  the latest it was true, in seconds: where a token of their own said
//	        it, that token's issue time
//	from    the earliest it was true; left out, the same as issued
//	until   when it is not known any more; null or left out, never
//	looser  a limit said since that may be newer and shows more, with its
//	        issued and until; null or left out for none
//
// A document without issued says nothing: how old it is cannot be told.

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

const limitKeyPrefix = "limit:"

// SaidLimit is what a call said of its person's limit. It was true at some
// time from From to To: one moment for a person's own token, which names it,
// and a span for a pass, which is made later than the token it was made from.
type SaidLimit struct {
	Limit    any // as JSON null for no limit, else {"libraries": …, "maxRating": …}, the libraries in order
	From, To time.Time
	// Until is when it counts as not known; zero for never.
	Until time.Time
}

// KeepLimit keeps what a call said of sub's limit beside what is kept of it:
//
//   - said later than all that is kept, it takes its place;
//   - said earlier, it changes nothing;
//   - where neither is sure, the stricter of both is kept: the libraries both
//     name and the lower age. It stays until something surely newer is said.
//     A limit that adds nothing to it is kept beside it (looser): what is
//     newer than the stricter one may still be older than that one, and is
//     held to it.
//
// The same limit said again moves its times on. It is one statement, decided
// on the row as it is when written, so replicas that write at once lose
// nothing, whichever comes first.
func (s *Store) KeepLimit(ctx context.Context, sub string, said SaidLimit) error {
	doc := map[string]any{"limit": said.Limit, "from": said.From.Unix(), "issued": said.To.Unix(), "until": nil}
	if !said.Until.IsZero() {
		doc["until"] = said.Until.Unix()
	}
	body, err := json.Marshal(doc)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		INSERT INTO acquire_settings AS kept (key, value) VALUES ($1, $2::jsonb)
		ON CONFLICT (key) DO UPDATE SET updated_at = now(), value = (
			SELECT CASE WHEN n.lo > k.hi THEN EXCLUDED.value ELSE jsonb_build_object(
				'limit', m.lim,
				'from', GREATEST(k.lo, n.lo),
				-- a looser one that adds nothing does not make what is kept newer
				'issued', CASE WHEN m.lim = k.lim AND n.lim <> k.lim THEN k.hi ELSE GREATEST(k.hi, n.hi) END,
				'until', CASE
					WHEN n.lim = k.lim AND n.hi < k.hi THEN k.until
					WHEN m.lim = n.lim THEN n.until
					WHEN m.lim = k.lim THEN k.until
					ELSE LEAST(k.until, n.until) END,
				-- of two different looser ones, the limit itself is within both
				'looser', CASE WHEN m.lim = k.lim AND n.lim <> k.lim AND n.lim <> 'null'
					THEN jsonb_build_object(
						'limit', CASE WHEN COALESCE(k.looser->'limit', n.lim) = n.lim THEN n.lim ELSE k.lim END,
						'issued', GREATEST((k.looser->>'issued')::bigint, n.hi),
						'until', n.until)
					ELSE k.looser END) END
			FROM (SELECT COALESCE(kept.value->'limit', 'null') AS lim,
			             COALESCE((kept.value->>'from')::bigint, (kept.value->>'issued')::bigint, 0) AS lo,
			             COALESCE((kept.value->>'issued')::bigint, 0) AS hi,
			             (kept.value->>'until')::bigint AS until,
			             NULLIF(kept.value->'looser', 'null') AS looser) r,
			     (SELECT EXCLUDED.value->'limit' AS lim,
			             (EXCLUDED.value->>'from')::bigint AS lo,
			             (EXCLUDED.value->>'issued')::bigint AS hi,
			             (EXCLUDED.value->>'until')::bigint AS until) n,
			     -- what is newer than the limit is weighed against the looser one
			     LATERAL (SELECT r.lim, r.lo, r.hi, r.until, r.looser
			               WHERE r.looser IS NULL OR n.lo <= r.hi
			              UNION ALL
			              SELECT r.looser->'limit', r.lo, (r.looser->>'issued')::bigint,
			                     (r.looser->>'until')::bigint, NULL
			               WHERE r.looser IS NOT NULL AND n.lo > r.hi) k (lim, lo, hi, until, looser),
			     LATERAL (SELECT CASE
			         WHEN k.lim = 'null' THEN n.lim
			         WHEN n.lim = 'null' THEN k.lim
			         ELSE jsonb_build_object('libraries', CASE
			                  WHEN COALESCE(k.lim->'libraries', 'null') = 'null' THEN COALESCE(n.lim->'libraries', 'null')
			                  WHEN COALESCE(n.lim->'libraries', 'null') = 'null' THEN k.lim->'libraries'
			                  ELSE (SELECT COALESCE(jsonb_agg(id ORDER BY id COLLATE "C"), '[]')
			                          FROM jsonb_array_elements_text(k.lim->'libraries') id
			                         WHERE n.lim->'libraries' ? id) END)
			              || CASE WHEN k.lim ? 'maxRating' OR n.lim ? 'maxRating'
			                  THEN jsonb_build_object('maxRating',
			                      LEAST((k.lim->>'maxRating')::bigint, (n.lim->>'maxRating')::bigint))
			                  ELSE '{}' END
			         END AS lim) m)
		WHERE (EXCLUDED.value->>'issued')::bigint >=
		      COALESCE((kept.value->>'from')::bigint, (kept.value->>'issued')::bigint, 0)`,
		limitKeyPrefix+sub, string(body))
	return err
}

// KeptLimit reads what is kept of sub's limit into value, as it is known at
// now; false where nothing is.
func (s *Store) KeptLimit(ctx context.Context, sub string, now time.Time, value any) (bool, error) {
	var body []byte
	err := s.pool.QueryRow(ctx, `
		SELECT value->'limit' FROM acquire_settings
		 WHERE key = $1 AND value ? 'limit' AND value->>'issued' IS NOT NULL
		   AND COALESCE((value->>'until')::bigint > $2, true)`, limitKeyPrefix+sub, now.Unix()).Scan(&body)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, json.Unmarshal(body, value)
}
