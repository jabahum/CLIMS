package auth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/gofiber/fiber/v3"

	"clims-backend/internal/features/users"
)

// OpenID Connect Back-Channel Logout 1.0: when a Keycloak session ends (the person signs out of the
// portal, an administrator ends the session, or it times out), Keycloak POSTs a signed logout token
// to each client's back-channel logout URL. CLIMS answers at POST /api/v1/auth/sso/backchannel-logout
// by ending the portal sign-ins that came from that Keycloak session.
//
// Keycloak client settings: Backchannel logout URL <CLIMS origin>/api/v1/auth/sso/backchannel-logout,
// and "Backchannel logout session required" on, so the token names the Keycloak session (sid) rather
// than only the person (sub).

// backchannelEvent is the event a logout token must carry.
const backchannelEvent = "http://schemas.openid.net/event/backchannel-logout"

// Keycloak sends the logout token as the session ends, so a token issued longer ago than
// logoutTokenMaxAge, or further ahead than logoutTokenSkew, is refused.
const (
	logoutTokenMaxAge = 5 * time.Minute
	logoutTokenSkew   = time.Minute
)

// backchannelAccounts ends the sessions a logout token names. users.Repository implements it.
type backchannelAccounts interface {
	RevokeBackchannelLogout(ctx context.Context, issuer, subject, oidcSessionID string) (int64, error)
}

// The server passes users.Repository to NewSSO; the route is registered only when it implements this.
var _ backchannelAccounts = (*users.Repository)(nil)

var errLogoutToken = errors.New("invalid logout token")

// logoutRequest is what a verified logout token asks to end.
type logoutRequest struct {
	Subject, SessionID, JTI string
	IssuedAt                time.Time
}

// verifyLogoutToken checks a logout token as the specification requires: signed by the realm, issued
// by it for this client, recent, carrying the back-channel event and a jti, naming a subject or a
// session, and carrying no nonce (so an ID token can't be passed off as a logout token).
func (s *SSO) verifyLogoutToken(ctx context.Context, raw string) (logoutRequest, error) {
	if raw == "" {
		return logoutRequest{}, errLogoutToken
	}
	tok, err := s.logoutVerifier.Verify(ctx, raw)
	if err != nil && s.module != nil {
		// Sessions the portal module started belong to its own Keycloak client.
		tok, err = s.module.logoutVerifier.Verify(ctx, raw)
	}
	if err != nil {
		return logoutRequest{}, errLogoutToken
	}
	var claims struct {
		SessionID string                     `json:"sid"`
		JTI       string                     `json:"jti"`
		Nonce     *string                    `json:"nonce"`
		Events    map[string]json.RawMessage `json:"events"`
	}
	if err := tok.Claims(&claims); err != nil {
		return logoutRequest{}, errLogoutToken
	}
	now := time.Now()
	_, event := claims.Events[backchannelEvent]
	switch {
	case !event, claims.Nonce != nil, claims.JTI == "",
		tok.Subject == "" && claims.SessionID == "",
		tok.IssuedAt.IsZero(), tok.IssuedAt.Before(now.Add(-logoutTokenMaxAge)), tok.IssuedAt.After(now.Add(logoutTokenSkew)):
		return logoutRequest{}, errLogoutToken
	}
	return logoutRequest{Subject: tok.Subject, SessionID: claims.SessionID, JTI: claims.JTI, IssuedAt: tok.IssuedAt}, nil
}

// backchannelLogout handles Keycloak's back-channel logout call. It answers 200 once the sessions are
// ended (also when none matched), 400 for a token that fails verification or was already used, and
// 500 when the sessions could not be ended, which Keycloak reports as a failed logout.
func (s *SSO) backchannelLogout(c fiber.Ctx) error {
	req, err := s.verifyLogoutToken(c.Context(), strings.TrimSpace(c.FormValue("logout_token")))
	if err != nil {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid_request", "error_description": "invalid logout token"})
	}
	if !s.logoutJTIs.reserve(req.JTI, req.IssuedAt.Add(logoutTokenMaxAge+logoutTokenSkew)) {
		return c.Status(fiber.StatusBadRequest).JSON(fiber.Map{"error": "invalid_request", "error_description": "logout token already used"})
	}
	if _, err := s.backchannel.RevokeBackchannelLogout(c.Context(), s.issuer, req.Subject, req.SessionID); err != nil {
		// Let Keycloak's retry, if any, use the same token.
		s.logoutJTIs.release(req.JTI)
		slog.Error("back-channel logout", "err", err)
		return c.Status(fiber.StatusInternalServerError).JSON(fiber.Map{"error": "server_error"})
	}
	return c.SendStatus(fiber.StatusOK)
}

// jtiStore remembers logout token ids until the tokens would be refused as too old anyway, so a
// captured token can't be replayed. It is per process: with several replicas a replay to another
// replica would only repeat a logout.
type jtiStore struct {
	mu   sync.Mutex
	seen map[string]time.Time // jti -> forget after
	now  func() time.Time
}

func newJTIStore() *jtiStore {
	return &jtiStore{seen: map[string]time.Time{}, now: time.Now}
}

// reserve records jti and reports whether it was new.
func (j *jtiStore) reserve(jti string, forgetAfter time.Time) bool {
	j.mu.Lock()
	defer j.mu.Unlock()
	now := j.now()
	for id, until := range j.seen {
		if now.After(until) {
			delete(j.seen, id)
		}
	}
	if _, used := j.seen[jti]; used {
		return false
	}
	j.seen[jti] = forgetAfter
	return true
}

func (j *jtiStore) release(jti string) {
	j.mu.Lock()
	defer j.mu.Unlock()
	delete(j.seen, jti)
}
