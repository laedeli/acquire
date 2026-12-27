-- Where each file of an import goes, on a catalog that keeps titles on
-- several storages: the place its takePlace gave (id, storage, folder), by
-- the file's path. A try after one that was cut short goes on there.
--
-- Additive and idempotent (migrate() runs every file on every boot).
ALTER TABLE imports ADD COLUMN IF NOT EXISTS places jsonb NOT NULL DEFAULT '{}';
