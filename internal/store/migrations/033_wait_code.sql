-- 033_wait_code.sql — why a request waits, as a code (idempotent, additive).
--
-- wait_reason (032) is the sentence stored for a request that waits for an
-- admin. wait_code is the same cause as a code of a fixed list, and wait_data
-- the values the code shows beside itself (the seasons, the limits, the text
-- of a cause no code names), written by whoever stores the reason. A row
-- stored before has code '' and its text: it is read by the text's fixed
-- parts at read time (store.ClassifyWait). Nothing is backfilled.
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS wait_code text  NOT NULL DEFAULT '';
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS wait_data jsonb NOT NULL DEFAULT '{}';
