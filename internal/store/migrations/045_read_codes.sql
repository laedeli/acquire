-- 045_read_codes.sql — why a read failed, as a code (idempotent, additive).
--
-- inventory_error and schedule_error (042) are the sentences stored when the
-- last read of a title's data, or of a series' air times, failed. The code
-- columns are the same cause as a code of a fixed list, and the data columns
-- the values the code shows beside itself (the other system's own error text,
-- the name of another series), written by whoever stores the error. A row
-- stored before has code '' and its text: it is read by the text's fixed
-- parts at read time (store.ClassifyReadError, store.ClassifyAirTimesError).
-- Nothing is backfilled.
ALTER TABLE titles ADD COLUMN IF NOT EXISTS inventory_code text  NOT NULL DEFAULT '';
ALTER TABLE titles ADD COLUMN IF NOT EXISTS inventory_data jsonb NOT NULL DEFAULT '{}';
ALTER TABLE titles ADD COLUMN IF NOT EXISTS schedule_code  text  NOT NULL DEFAULT '';
ALTER TABLE titles ADD COLUMN IF NOT EXISTS schedule_data  jsonb NOT NULL DEFAULT '{}';
