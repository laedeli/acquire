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

-- subtitle_wants.ids are the identities the want's match was searched by, the
-- one found or the one attached; NULL where acquire kept none (a row from
-- before this, or a want with no match). taken_off is the catalog's id of the
-- last subtitle taken off because the title was matched anew: an answer read
-- before it was taken off still lists it.
ALTER TABLE subtitle_wants ADD COLUMN IF NOT EXISTS ids jsonb;
ALTER TABLE subtitle_wants ADD COLUMN IF NOT EXISTS taken_off text NOT NULL DEFAULT '';
