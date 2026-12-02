-- Search sources from site definitions.
--
-- A source is either a newznab or torznab API (kind 'newznab', every source
-- before this file) or a site acquire searches by a site definition (kind
-- 'definition'): the YAML an operator supplies, which says how the site is
-- logged in to, searched and read. For such a source:
--   definition — the YAML, as supplied;
--   base_url   — the one of the definition's links the source uses;
--   api_path   — '' (a definition names its own paths);
--   settings   — the values of the definition's settings that are not secret,
--                {"<name>": "<value>"}; a checkbox is "true" or "false";
--   secrets    — the secret ones (passwords, cookies, keys), each sealed on
--                its own with internal/secretbox and bound to
--                "indexers|<id>|setting:<name>":
--                {"<name>": {"ct": "<base64>", "kid": "<key id>", "at": "<when>"}}.
--                Never stored or returned in the clear.
-- Whether the engine can run a definition is read from the definition each
-- time, not stored: a later engine may run what this one cannot.
--
-- Idempotent: every column is added only when missing, its CHECK with it.
ALTER TABLE indexers ADD COLUMN IF NOT EXISTS kind text NOT NULL DEFAULT 'newznab'
  CHECK (kind IN ('newznab', 'definition'));
ALTER TABLE indexers ADD COLUMN IF NOT EXISTS definition text NOT NULL DEFAULT '';
ALTER TABLE indexers ADD COLUMN IF NOT EXISTS settings jsonb NOT NULL DEFAULT '{}';
ALTER TABLE indexers ADD COLUMN IF NOT EXISTS secrets jsonb NOT NULL DEFAULT '{}';
