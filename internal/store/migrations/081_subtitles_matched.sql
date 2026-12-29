-- 081_subtitles_matched.sql — a title matched to another film in the catalog
-- (idempotent; columns only, each nullable or with a default, so an acquire
-- from before them goes on working beside them).
--
-- subtitle_titles.ids_at is when the catalog last said the title's ids with
-- its subtitles: from then on they are the catalog's alone, and neither a
-- packaged event nor a target of acquire's replaces them. ids_gone keeps an id
-- the catalog said before and says no more ({"imdb": …, "tmdb": …}), to know
-- another one by. matched_anew_at is when the title was last seen matched to
-- another film.
ALTER TABLE subtitle_titles ADD COLUMN IF NOT EXISTS ids_at timestamptz;
ALTER TABLE subtitle_titles ADD COLUMN IF NOT EXISTS ids_gone jsonb;
ALTER TABLE subtitle_titles ADD COLUMN IF NOT EXISTS matched_anew_at timestamptz;

-- takeoff_at is when a subtitle of the title that is to be removed from the
-- catalog is next tried (NULL: none waits), takeoff_tries how many tries in a
-- row failed.
ALTER TABLE subtitle_titles ADD COLUMN IF NOT EXISTS takeoff_at timestamptz;
ALTER TABLE subtitle_titles ADD COLUMN IF NOT EXISTS takeoff_tries integer NOT NULL DEFAULT 0;

-- reread_at is when the weekly reading of a title whose last reading failed is
-- next tried (NULL: none failed), reread_tries how many failed in a row.
ALTER TABLE subtitle_titles ADD COLUMN IF NOT EXISTS reread_at timestamptz;
ALTER TABLE subtitle_titles ADD COLUMN IF NOT EXISTS reread_tries integer NOT NULL DEFAULT 0;

-- subtitle_wants.ids are the identities the want's match was searched by, and
-- which match that is: "for", the subtitle attached, or "file", the source's
-- file found. An acquire from before them writes another match and leaves
-- them, so they count only for the one they name. NULL where acquire kept
-- none. taken_off is the catalog's id of the last subtitle taken off because
-- the title was matched anew: an answer read before it was taken off still
-- lists it.
ALTER TABLE subtitle_wants ADD COLUMN IF NOT EXISTS ids jsonb;
ALTER TABLE subtitle_wants ADD COLUMN IF NOT EXISTS taken_off text NOT NULL DEFAULT '';
