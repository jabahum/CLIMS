BEGIN;

-- Keycloak's session id (the ID token's sid) for each portal sign-in, so an OpenID back-channel
-- logout from Keycloak ends exactly the CLIMS sessions that came from the Keycloak session that
-- ended. Password and mobile sign-ins leave it NULL.
ALTER TABLE user_sessions ADD COLUMN oidc_sid text;
CREATE INDEX user_sessions_oidc_sid_idx ON user_sessions (oidc_sid) WHERE oidc_sid IS NOT NULL AND revoked_at IS NULL;

COMMIT;
