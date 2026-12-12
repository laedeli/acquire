-- 032_request_rules.sql — requests a rule approved (idempotent, additive).
--
-- The rules themselves are a part of the "requests" settings document
-- (acquire_settings), edited with its revision. What a rule approved is kept
-- here: on the request, which rule approved it — decided_by is 'rule:' and the
-- rule's id —, the rule's name then and the limits it approved it under, so a
-- rule changed or removed later changes nothing of what it said; and why a
-- request waits for an admin when a rule could not approve it (wait_reason,
-- '' for none). rule_approvals is every approval a rule made, by the person it
-- was made for: what a rule's weekly limit counts. It has no foreign key, as
-- history has none: a request taken back, declined or removed still counts.
-- Nothing is backfilled: every request from before reads as it did.
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS rule_name           text   NOT NULL DEFAULT '';
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS rule_max_seasons    int    NOT NULL DEFAULT 0;
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS rule_max_size_mb    bigint NOT NULL DEFAULT 0;
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS rule_max_resolution text   NOT NULL DEFAULT '';
ALTER TABLE wanted_items ADD COLUMN IF NOT EXISTS wait_reason         text   NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS rule_approvals (
  id         bigserial   PRIMARY KEY,
  wanted_id  text        NOT NULL,
  sub        text        NOT NULL,
  rule_id    text        NOT NULL,
  rule_name  text        NOT NULL DEFAULT '',
  at         timestamptz NOT NULL DEFAULT now()
);

CREATE INDEX IF NOT EXISTS rule_approvals_sub_at_idx ON rule_approvals (sub, at DESC);
