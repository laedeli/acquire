-- Where each file of an import goes, on a catalog that keeps titles on
-- several storages: the place its takePlace gave (id, storage, folder), by
-- the file's path. A try after one that was cut short goes on there.
--
-- Additive and idempotent (migrate() runs every file on every boot).
ALTER TABLE imports ADD COLUMN IF NOT EXISTS places jsonb NOT NULL DEFAULT '{}';

-- Since when an import waits for a storage, and how long it waited for
-- storages before: a replacement's waits do not count that time.
ALTER TABLE imports ADD COLUMN IF NOT EXISTS storage_since timestamptz;
ALTER TABLE imports ADD COLUMN IF NOT EXISTS storage_ms bigint NOT NULL DEFAULT 0;

-- Copies on a further storage that are to be removed: owed while the storage
-- is away, done once it is there. below is the folder the removal stays
-- under, '' for a folder that is removed once it is empty.
CREATE TABLE IF NOT EXISTS storage_removals (
  path       text PRIMARY KEY,
  below      text NOT NULL,
  created_at timestamptz NOT NULL DEFAULT now()
);
