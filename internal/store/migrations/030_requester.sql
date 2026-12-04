-- 030_requester.sql — who asked for a request, by name (idempotent, additive).
--
-- requested_by keeps the subject of the token that made the request.
-- requested_by_name is the name that token carried when the request was made
-- (its name, else its preferred username, else its email), or the name of the
-- person an admin handed the request over for; NULL for a request made
-- without a token, and for every request from before. requested_via is where
-- a request an admin handed over came from (another request app, an admin
-- script); NULL for one asked for here. Nothing is backfilled: a name cannot
-- be told from a subject on the boot path (MIGRATIONS.md).
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS requested_by_name text;
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS requested_via     text;
