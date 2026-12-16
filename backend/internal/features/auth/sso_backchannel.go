package auth

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/mohuganda/moh-sso-dashboard/backend/core/appauth/backchannel"

	"clims-backend/internal/features/users"
)

// OpenID Connect Back-Channel Logout 1.0: when a Keycloak session ends (the person signs out of the
// portal, an administrator ends the session, or it times out), Keycloak POSTs a signed logout token
// to each client's back-channel logout URL. CLIMS answers at POST /api/v1/auth/sso/backchannel-logout
// by ending the portal sign-ins that came from that Keycloak session.
//
// The portal's core module (appauth/backchannel) checks the logout token as the specification
// requires and refuses replays; CLIMS verifies the signature with go-oidc and ends the sessions.
//
// Keycloak client settings: Backchannel logout URL <CLIMS origin>/api/v1/auth/sso/backchannel-logout,
// and "Backchannel logout session required" on, so the token names the Keycloak session (sid) rather
// than only the person (sub).

// backchannelAccounts ends the sessions a logout token names. users.Repository implements it.
type backchannelAccounts interface {
	RevokeBackchannelLogout(ctx context.Context, issuer, subject, oidcSessionID string) (int64, error)
}

// The server passes users.Repository to NewSSO; the route is registered only when it implements this.
var _ backchannelAccounts = (*users.Repository)(nil)

// backchannelLogout returns the handler for Keycloak's back-channel logout call. It answers 200 once
// the sessions are ended (also when none matched), 400 for a token that fails verification or was
// already used, and 500 when the sessions could not be ended, which Keycloak reports as a failed
// logout. Tokens for CLIMS's client and, when it is on, the portal module's client are accepted, so
// signing out of the portal also ends sessions the module started.
func (s *SSO) backchannelLogout() fiber.Handler {
	clients := []string{s.oauth.ClientID}
	if s.module != nil {
		clients = append(clients, s.module.client)
	}
	handler, err := backchannel.New(backchannel.Config{
		Issuer: s.issuer, ClientIDs: clients,
		Verifier: backchannel.TokenVerifierFunc(s.verifyLogoutToken),
		// With a Keycloak session id it ends the sessions started from it; otherwise every session of
		// the linked account (users.Repository.RevokeBackchannelLogout).
		Revoker: backchannel.RevokerFunc(func(ctx context.Context, issuer, subject, sid string) error {
			_, err := s.backchannel.RevokeBackchannelLogout(ctx, issuer, subject, sid)
			return err
		}),
		OnError: func(err error) { slog.Error("back-channel logout", "err", err) },
	})
	if err != nil {
		// NewSSO has already required the issuer and client ID.
		panic(err)
	}
	return adaptor.HTTPHandler(handler)
}

// verifyLogoutToken checks a logout token's RS256 signature, issuer and audience against the realm
// with go-oidc and returns its claims. A logout token need not carry exp; backchannel checks iat, the
// audience against both clients, and the rest.
func (s *SSO) verifyLogoutToken(ctx context.Context, raw string) (backchannel.Claims, error) {
	tok, err := s.logoutVerifier.Verify(ctx, raw)
	if err != nil {
		return backchannel.Claims{}, err
	}
	var claims struct {
		SessionID string                     `json:"sid"`
		JTI       string                     `json:"jti"`
		Nonce     *string                    `json:"nonce"`
		Events    map[string]json.RawMessage `json:"events"`
	}
	if err := tok.Claims(&claims); err != nil {
		return backchannel.Claims{}, err
	}
	out := backchannel.Claims{Issuer: tok.Issuer, Audience: tok.Audience, Subject: tok.Subject,
		SessionID: claims.SessionID, JTI: claims.JTI, IssuedAt: tok.IssuedAt, HasNonce: claims.Nonce != nil}
	for event := range claims.Events {
		out.Events = append(out.Events, event)
	}
	return out, nil
}
