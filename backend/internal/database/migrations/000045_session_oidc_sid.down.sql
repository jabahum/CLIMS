BEGIN;

DROP INDEX IF EXISTS user_sessions_oidc_sid_idx;
ALTER TABLE user_sessions DROP COLUMN IF EXISTS oidc_sid;

COMMIT;
