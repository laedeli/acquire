package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// A title the catalog matches to another film (by hand, or again) has other
// ids than the ones it was searched by. The catalog says a title's ids with
// its subtitles; MatchSubtitleTitle records them, and what was found or
// attached by others is dropped or given to be taken off.

// SubtitleIDs are what a title is searched by outside any one library: a
// movie's own IMDb and TMDB ids, or an episode's series' with the episode's
// season and number. A zero value is one that is not known.
type SubtitleIDs struct {
	IMDb    string `json:"imdb,omitempty"`
	TMDB    int64  `json:"tmdb,omitempty"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
}

// IDs are the ids the title is searched by.
func (t SubtitleTitle) IDs() SubtitleIDs {
	if t.Kind == "episode" {
		return SubtitleIDs{IMDb: t.ParentIMDbID, TMDB: t.ParentTMDBID, Season: t.Season, Episode: t.Episode}
	}
	return SubtitleIDs{IMDb: t.IMDbID, TMDB: t.TMDBID}
}

// Known reports whether there is an IMDb or a TMDB id.
func (a SubtitleIDs) Known() bool { return a.IMDb != "" || a.TMDB != 0 }

// Changed reports whether b names another film, series or episode than a.
// Where both have a TMDB id it alone says which film it is, whatever their
// IMDb ids say (a corrected IMDb link is no other film); else their IMDb ids
// do, where both have one. Another season or episode number, where both are
// numbered, is another episode. What is not known on either side says nothing.
func (a SubtitleIDs) Changed(b SubtitleIDs) bool {
	if a.numbered() && b.numbered() && (a.Season != b.Season || a.Episode != b.Episode) {
		return true
	}
	if a.TMDB != 0 && b.TMDB != 0 {
		return a.TMDB != b.TMDB
	}
	return a.IMDb != "" && b.IMDb != "" && imdbDigits(a.IMDb) != imdbDigits(b.IMDb)
}

// confirms reports whether b says it names what a names: an id both have, and
// nothing changed.
func (a SubtitleIDs) confirms(b SubtitleIDs) bool {
	return !a.Changed(b) && (a.TMDB != 0 && b.TMDB != 0 || a.IMDb != "" && b.IMDb != "")
}

func imdbDigits(id string) string {
	return strings.TrimLeft(strings.TrimPrefix(strings.ToLower(id), "tt"), "0")
}

// numbered reports whether there is a season or an episode number (season 0
// is the specials').
func (a SubtitleIDs) numbered() bool { return a.Season != 0 || a.Episode != 0 }

// SubtitleOrigin is what a want's match was searched by, and the match it is
// of: the subtitle attached, else the file found (none for a search that found
// nothing). An acquire from before it writes another match and leaves it as
// it was, so it counts only for the match it names.
type SubtitleOrigin struct {
	SubtitleIDs
	Subtitle string `json:"for,omitempty"`
	File     int64  `json:"file,omitempty"`
}

// Origin are the ids the want's present match was searched by; nil where
// acquire kept none of it.
func (w SubtitleWant) Origin() *SubtitleIDs {
	o := w.IDs
	if o == nil || o.Subtitle != w.SubtitleID || w.SubtitleID == "" && o.File != foundFile(w.Found) {
		return nil
	}
	return &o.SubtitleIDs
}

// foundFile is the source's file a stored match is of; 0 for none.
func foundFile(found []byte) int64 {
	var c struct {
		FileID int64 `json:"fileId"`
	}
	if len(found) > 0 {
		_ = json.Unmarshal(found, &c)
	}
	return c.FileID
}

// SubtitleMatched is what the ids the catalog said of a title came to.
type SubtitleMatched struct {
	// Title is the title with the ids it is searched by now.
	Title SubtitleTitle
	// Anew: this reading found the title matched to another film.
	Anew bool
	// TakeOff are the subtitles acquire attached on its own by other ids than
	// these, and not by the file's fingerprint: to be removed from the catalog
	// now. None while a removal that failed waits for its next try.
	TakeOff []SubtitleWant
}

// MatchSubtitleTitle records the ids the catalog says a title has now (now).
// Where they name another film
// (SubtitleIDs.Changed), the title is matched anew: every language it has not
// is wanted again, at once, what was found or not found by the ids before
// forgotten. A match that says itself what it was searched by (Origin) is
// kept or dropped by that, whatever the title's row said by then. An id that
// was there and is gone is kept aside, and nothing is dropped for it. A
// subtitle acquire attached is never dropped here: it is answered to be taken
// off (TakeOff) until it is, and the title stays unread until then, so that a
// reading cut off is made again.
func (s *Store) MatchSubtitleTitle(ctx context.Context, itemID string, now SubtitleIDs) (SubtitleMatched, error) {
	var out SubtitleMatched
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var t SubtitleTitle
	var gone SubtitleIDs
	var waits bool // a removal that failed waits for its next try
	// FOR UPDATE: two instances reading the same title take their turns
	err = tx.QueryRow(ctx, `SELECT `+subtitleTitleCols+`, COALESCE(t.ids_gone, '{}'::jsonb), COALESCE(t.takeoff_at > now(), false)
		FROM subtitle_titles t WHERE t.item_id = $1 FOR UPDATE`, itemID).Scan(append(t.dest(), &gone, &waits)...)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, ErrNotFound
	}
	if err != nil {
		return out, err
	}
	before := t.IDs()
	if before.IMDb == "" {
		before.IMDb = gone.IMDb
	}
	if before.TMDB == 0 {
		before.TMDB = gone.TMDB
	}
	changed := before.Changed(now)
	gone = SubtitleIDs{}
	if !changed {
		if now.IMDb == "" {
			gone.IMDb = before.IMDb
		}
		if now.TMDB == 0 {
			gone.TMDB = before.TMDB
		}
	}
	if !now.numbered() {
		now.Season, now.Episode = before.Season, before.Episode
	}
	// what a match was searched by is compared with what the answer says and
	// what is kept of the ids it says no more: a TMDB id only missing is the
	// same film's, whatever the IMDb id was corrected to since
	known := now
	if known.IMDb == "" {
		known.IMDb = gone.IMDb
	}
	if known.TMDB == 0 {
		known.TMDB = gone.TMDB
	}

	rows, err := tx.Query(ctx, `SELECT `+subtitleWantCols+` FROM subtitle_wants w WHERE w.item_id = $1
		ORDER BY w.language FOR UPDATE`, itemID)
	if err != nil {
		return out, err
	}
	var wants []SubtitleWant
	for rows.Next() {
		var w SubtitleWant
		if err := rows.Scan(w.dest()...); err != nil {
			rows.Close()
			return out, err
		}
		wants = append(wants, w)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}
	reset := false
	var off []SubtitleWant
	for _, w := range wants {
		of := w.Origin()
		other := of != nil && of.Changed(known)
		switch {
		case w.SubtitleID != "":
			if other && w.AttachedHow == "auto" && w.Match != "file" {
				off = append(off, w)
			}
		case other || changed && !(of != nil && of.confirms(known)):
			// a language the title has from elsewhere only forgets the ids
			reset = reset || w.State != SubtitleHas
			if _, err := tx.Exec(ctx, `UPDATE subtitle_wants SET ids = NULL,
				state = CASE WHEN state = 'has' THEN state ELSE 'wanted' END,
				found = NULL, next_at = NULL, searched_at = NULL, searches = 0, versions = 0, failures = 0,
				detail = '', trouble = '', retry = '', updated_at = now()
				WHERE item_id = $1 AND language = $2`, itemID, w.Language); err != nil {
				return out, err
			}
		}
	}
	out.Anew = changed || reset
	// another matching starts the waits over
	if len(off) > 0 && (changed || !waits) {
		out.TakeOff = off
	}

	imdb, tmdb, parentIMDb, parentTMDB := now.IMDb, now.TMDB, "", int64(0)
	if t.Kind == "episode" {
		imdb, tmdb, parentIMDb, parentTMDB = t.IMDbID, t.TMDBID, now.IMDb, now.TMDB
	}
	var keep any
	if gone.Known() {
		keep = gone
	}
	if _, err := tx.Exec(ctx, `UPDATE subtitle_titles SET imdb_id = $2, tmdb_id = NULLIF($3::bigint, 0), parent_imdb_id = $4,
		parent_tmdb_id = NULLIF($5::bigint, 0), season = NULLIF($6, 0), episode = NULLIF($7, 0), ids_gone = $8, ids_at = now(),
		matched_anew_at = CASE WHEN $9 THEN now() WHEN $10 THEN COALESCE(matched_anew_at, now()) ELSE matched_anew_at END,
		takeoff_at = CASE WHEN NOT $10 THEN NULL WHEN $11 THEN now() ELSE takeoff_at END,
		takeoff_tries = CASE WHEN NOT $10 OR $12 THEN 0 ELSE takeoff_tries END,
		read_at = CASE WHEN $11 THEN NULL ELSE read_at END,
		updated_at = now() WHERE item_id = $1`, itemID, imdb, tmdb, parentIMDb, parentTMDB, now.Season, now.Episode, keep,
		out.Anew, len(off) > 0, len(out.TakeOff) > 0, changed); err != nil {
		return out, err
	}
	if err := tx.QueryRow(ctx, `SELECT `+subtitleTitleCols+` FROM subtitle_titles t WHERE t.item_id = $1`, itemID).
		Scan(out.Title.dest()...); err != nil {
		return out, err
	}
	return out, tx.Commit(ctx)
}

// ForgetTakenOffSubtitle records that the subtitle subtitleID, attached for a
// want by the ids the title had before, was removed from the catalog: the
// language is wanted again at once. Its file is not kept from being taken
// again: matched back, the title is to have it again. A want that holds
// another subtitle by now is left as it is.
func (s *Store) ForgetTakenOffSubtitle(ctx context.Context, k SubtitleKey, subtitleID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE subtitle_wants SET state = 'wanted', has_kind = '', subtitle_id = '', taken_off = $3,
		file_id = NULL, release = '', match = '', preview = '', attached_at = NULL, attached_how = '', ids = NULL, found = NULL,
		next_at = NULL, searched_at = NULL, searches = 0, versions = 0, failures = 0, detail = '', trouble = '', retry = '',
		updated_at = now() WHERE item_id = $1 AND language = $2 AND subtitle_id = $3`, k.ItemID, k.Language, subtitleID)
	return err
}

// growingWait is when something that failed tries times before is tried again:
// about a quarter of an hour after the first failure, then one hour, six, and
// then a day.
func growingWait(tries string) string {
	return `now() + CASE ` + tries + ` WHEN 0 THEN interval '15 minutes' WHEN 1 THEN interval '1 hour'
		WHEN 2 THEN interval '6 hours' ELSE interval '1 day' END`
}

// SubtitleTakeOffFailed puts off a title's due removals (growingWait). A title
// with none due is left as it is.
func (s *Store) SubtitleTakeOffFailed(ctx context.Context, itemID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE subtitle_titles SET takeoff_tries = takeoff_tries + 1,
		takeoff_at = `+growingWait("takeoff_tries")+`,
		updated_at = now() WHERE item_id = $1 AND takeoff_at <= now()`, itemID)
	return err
}

// SubtitleReadingFailed puts off the next weekly reading of a title whose
// reading failed, as a removal that failed is put off, and a removal of it that
// is due with it. A reading that succeeds ends the wait (SetSubtitleCatalog).
func (s *Store) SubtitleReadingFailed(ctx context.Context, itemID string) error {
	if _, err := s.pool.Exec(ctx, `UPDATE subtitle_titles SET reread_tries = reread_tries + 1,
		reread_at = `+growingWait("reread_tries")+`, updated_at = now() WHERE item_id = $1`, itemID); err != nil {
		return err
	}
	return s.SubtitleTakeOffFailed(ctx, itemID)
}

// SubtitleTakeOffDone records that nothing of the title waits to be removed.
func (s *Store) SubtitleTakeOffDone(ctx context.Context, itemID string) error {
	_, err := s.pool.Exec(ctx, `UPDATE subtitle_titles SET takeoff_at = NULL, takeoff_tries = 0, updated_at = now()
		WHERE item_id = $1`, itemID)
	return err
}

// MatchedAnew is what a title's page says of an item matched anew.
type MatchedAnew struct {
	Day string // YYYY-MM-DD, UTC
	// SourceUnknown: acquire attached a subtitle on its own, not by the file's
	// fingerprint, and kept no ids with it, so it stays.
	SourceUnknown bool
}

// SubtitlesMatchedAnew are, of the items named, those seen matched anew.
func (s *Store) SubtitlesMatchedAnew(ctx context.Context, itemIDs []string) (map[string]MatchedAnew, error) {
	out := map[string]MatchedAnew{}
	if len(itemIDs) == 0 {
		return out, nil
	}
	rows, err := s.pool.Query(ctx, `SELECT t.item_id, to_char(t.matched_anew_at AT TIME ZONE 'UTC', 'YYYY-MM-DD'),
		EXISTS (SELECT 1 FROM subtitle_wants w WHERE w.item_id = t.item_id AND w.subtitle_id <> ''
			AND (w.ids->>'for') IS DISTINCT FROM w.subtitle_id AND w.attached_how = 'auto' AND w.match <> 'file')
		FROM subtitle_titles t WHERE t.item_id = ANY($1) AND t.matched_anew_at IS NOT NULL`, itemIDs)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var m MatchedAnew
		if err := rows.Scan(&id, &m.Day, &m.SourceUnknown); err != nil {
			return nil, err
		}
		out[id] = m
	}
	return out, rows.Err()
}
