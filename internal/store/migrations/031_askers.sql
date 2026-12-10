-- 031_askers.sql — everyone who asked for a request, and the "ready" notices
-- posted to them (idempotent, additive).
--
-- One request is made per title, and asking for it again finds it: so far
-- the request kept only the first who asked (requested_by). wanted_askers
-- keeps each person who asked for it, by the subject of their token, the
-- name it carried then (NULL without one) and when they asked: the apps list
-- a person's own requests by it, and a title that comes into the library is
-- told to each of them. A request an admin hands over on someone's behalf
-- has no asker: whom it was asked for is a name, not a person of the
-- platform.
--
-- askers_kept is true for a request made since: its first asker is in
-- wanted_askers too. A request from before keeps requested_by alone, which
-- stands for its first asker where requested_via says it was not handed
-- over. Nothing is backfilled (MIGRATIONS.md).
CREATE TABLE IF NOT EXISTS wanted_askers (
  wanted_id text        NOT NULL,
  sub       text        NOT NULL,
  name      text,
  asked_at  timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (wanted_id, sub)
);
CREATE INDEX IF NOT EXISTS wanted_askers_sub_idx ON wanted_askers (sub, asked_at DESC);

ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS askers_kept boolean NOT NULL DEFAULT false;
CREATE INDEX IF NOT EXISTS wanted_requested_by_idx ON wanted_items (requested_by, requested_at DESC);

-- title_source is where a request's title, year and poster came from:
-- 'tmdb', TMDB's, read as the request was made for the TMDB id it names;
-- 'writer', the words of whoever made it, where TMDB could not say then;
-- '' for a request from before, whose words are its writer's too. Words of
-- a writer's own are shown to nobody else in the apps (docs/acquire.md).
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS title_source text NOT NULL DEFAULT '';

-- request_notices are the "ready" notices: one per request and person who
-- asked for it, made when the library first holds what it asked for, posted
-- to portal-api with acquire's service account. item is the catalog's id of
-- the title the notice names, where it was known when it was made. A notice
-- is posted once (posted_at), or given up on (gave_up_at, error); until
-- then it is tried again from next_try_at, which also holds it while one
-- replica posts it — the lease —, under that replica's claim: what becomes
-- of a notice is recorded under the claim that holds it alone, so a replica
-- whose lease ran out, and another claimed the notice since, records
-- nothing. title_source is the request's when the notice was made: a title
-- that is not TMDB's is read from TMDB as the notice is posted.
CREATE TABLE IF NOT EXISTS request_notices (
  wanted_id   text        NOT NULL,
  sub         text        NOT NULL,
  kind        text        NOT NULL,
  tmdb_id     bigint      NOT NULL,
  title       text        NOT NULL,
  item        text        NOT NULL DEFAULT '',
  created_at  timestamptz NOT NULL DEFAULT now(),
  next_try_at timestamptz NOT NULL DEFAULT now(),
  tries       int         NOT NULL DEFAULT 0,
  posted_at   timestamptz,
  gave_up_at  timestamptz,
  error       text        NOT NULL DEFAULT '',
  PRIMARY KEY (wanted_id, sub)
);
-- Added to the table as this file first made it, so a database that booted
-- that has them too.
ALTER TABLE request_notices ADD COLUMN IF NOT EXISTS claim text NOT NULL DEFAULT '';
ALTER TABLE request_notices ADD COLUMN IF NOT EXISTS title_source text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS request_notices_due_idx ON request_notices (next_try_at)
  WHERE posted_at IS NULL AND gave_up_at IS NULL;
