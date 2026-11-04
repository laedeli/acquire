-- A grab that replaces the file the library holds of a title: an admin's pick
-- with replace (POST /api/targets/{id}/pick {"replace": true, …}). Its target
-- stays held while the grab runs — the library plays the file it has until the
-- catalog has the new one —, and its finished download is handed to the
-- catalog's replaceSource for the item named here instead of to the ingest.
-- '' for every other grab, which brings a file the library does not hold.
ALTER TABLE target_grabs ADD COLUMN IF NOT EXISTS replaces_item_id text NOT NULL DEFAULT '';
CREATE INDEX IF NOT EXISTS target_grabs_replaces_idx ON target_grabs (replaces_item_id) WHERE replaces_item_id <> '';
