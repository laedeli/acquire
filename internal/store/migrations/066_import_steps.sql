-- 066_import_steps.sql — what each step of an import took, and how far its
-- copy is (idempotent, additive).
--
-- bytes_total is the size of what an import copies, bytes_copied how much of
-- it is copied so far, written as the copy goes (every 64 MiB copied), so the apps
-- and the console can say how far a copy is. copy_ms is the time the copy
-- wrote, sync_ms the part of it the copy waited for the storage to take what
-- it wrote, check_ms the check of the copy against the download, handover_ms
-- the hand-over to the catalog, release_ms the release in the client — each
-- of the last attempt that ran the step, NULL for a step not run yet.
-- Nothing is backfilled: an import from before reads NULL, and 0 bytes.
ALTER TABLE imports ADD COLUMN IF NOT EXISTS bytes_total  bigint NOT NULL DEFAULT 0;
ALTER TABLE imports ADD COLUMN IF NOT EXISTS bytes_copied bigint NOT NULL DEFAULT 0;
ALTER TABLE imports ADD COLUMN IF NOT EXISTS copy_ms      bigint;
ALTER TABLE imports ADD COLUMN IF NOT EXISTS sync_ms      bigint;
ALTER TABLE imports ADD COLUMN IF NOT EXISTS check_ms     bigint;
ALTER TABLE imports ADD COLUMN IF NOT EXISTS handover_ms  bigint;
ALTER TABLE imports ADD COLUMN IF NOT EXISTS release_ms   bigint;
