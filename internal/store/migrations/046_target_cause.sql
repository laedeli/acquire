-- 046_target_cause.sql — why a target is as it is, as a code (idempotent, additive).
--
-- acquisition_targets.detail is the sentence the server writes at each step of
-- a grab. detail_code is the same step as a code of a fixed list, and
-- detail_data the values the code shows beside itself (the numbers, the names,
-- the other system's own text), written by whoever stores the sentence, in the
-- same statement. A row stored before has code '' and its sentence: it is read
-- by the sentence's fixed parts at read time (store.ClassifyTarget). Nothing is
-- backfilled.
ALTER TABLE acquisition_targets ADD COLUMN IF NOT EXISTS detail_code text  NOT NULL DEFAULT '';
ALTER TABLE acquisition_targets ADD COLUMN IF NOT EXISTS detail_data jsonb NOT NULL DEFAULT '{}';
