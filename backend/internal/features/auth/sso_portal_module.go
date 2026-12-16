package auth

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gofiber/fiber/v3"
	"github.com/mohuganda/moh-sso-dashboard/backend/core/appauth/signin"

	"clims-backend/internal/features/users"
	"clims-backend/internal/pkg/response"
)

// portalModuleRoute is under ssoPath: POST /api/v1/auth/sso/portal-module.
const portalModuleRoute = "/portal-module"

// Messages the module shows as they are. They name who can fix the problem and never echo a token.
const (
	moduleTokenRejected = "the portal sign-in could not be verified; reload the page"
	moduleNoAccess      = "you do not have access to CLIMS; ask the portal administrator for the CLIMS access role"
	moduleNotLinked     = "your portal account is not linked to an active CLIMS account; ask the CLIMS administrator"
	moduleFailed        = "CLIMS could not check the portal sign-in; try again shortly"
)

// portalModule is the sign-in of the CLIMS module hosted inside the Integrated Health Portal.
//
// The module runs on the portal's page, so it cannot use the callback's redirects or cookies. It signs
// in silently to Keycloak with its own public client (check-sso with PKCE) and sends the access token
// here. CLIMS checks that token as strictly as the callback checks the ID token, then starts an
// ordinary CLIMS session for the linked account and returns it in the body, as a password login does.
type portalModule struct {
	verifier *oidc.IDTokenVerifier
	// client's back-channel logout tokens are accepted too, so signing out of the portal also ends
	// sessions the module started (sso_backchannel.go).
	client  string
	origins []string
}

// EnablePortalModule turns on sign-in for the module hosted in the portal. clientID is the module's
// public Keycloak client (such as clims-portal); its access tokens must name CLIMS's own client in
// aud, which Keycloak does when the token carries CLIMS's client roles. origins are the portal origins
// the module is served on: a request from any other page is refused.
func (s *SSO) EnablePortalModule(clientID string, origins []string) error {
	if clientID == "" || clientID == s.oauth.ClientID || len(origins) == 0 {
		return errors.New("the portal module needs its own public client (OIDC_PORTAL_CLIENT_ID) and OIDC_PORTAL_ORIGINS")
	}
	// The verifiers come from Keycloak's discovery document, so SSO.ready sets them up.
	s.module = &portalModule{client: clientID, origins: slices.Clone(origins)}
	return nil
}

// moduleClaims are the access token claims the module's sign-in reads.
type moduleClaims struct {
	Type            string   `json:"typ"`
	AuthorizedParty string   `json:"azp"`
	SessionID       string   `json:"sid"`
	Roles           []string `json:"clims_roles"`
	ResourceAccess  map[string]struct {
		Roles []string `json:"roles"`
	} `json:"resource_access"`
}

// hasAccess accepts the CLIMS access role from the clims_roles mapper or from Keycloak's own
// resource_access claim for CLIMS's client.
func (m moduleClaims) hasAccess(climsClient string) bool {
	return slices.Contains(m.Roles, accessRole) || slices.Contains(m.ResourceAccess[climsClient].Roles, accessRole)
}

func (s *SSO) portalModuleSignIn(c fiber.Ctx) error {
	if !slices.Contains(s.module.origins, c.Get(fiber.HeaderOrigin)) {
		return response.Error(c, 403, "request from the portal required", nil)
	}
	raw, ok := strings.CutPrefix(c.Get(fiber.HeaderAuthorization), "Bearer ")
	if !ok || raw == "" || len(raw) > 16<<10 {
		return response.Error(c, 401, moduleTokenRejected, nil)
	}
	ctx, cancel := context.WithTimeout(c.Context(), 10*time.Second)
	defer cancel()
	token, err := s.module.verifier.Verify(ctx, raw)
	if err != nil || token.Subject == "" {
		return response.Error(c, 401, moduleTokenRejected, nil)
	}
	var claims moduleClaims
	// An access token from the module's own client only: never an ID token, nor a token another
	// application obtained for CLIMS's audience.
	if err := token.Claims(&claims); err != nil || claims.Type != "Bearer" || claims.AuthorizedParty != s.module.client {
		return response.Error(c, 401, moduleTokenRejected, nil)
	}
	if !claims.hasAccess(s.oauth.ClientID) {
		return response.Error(c, 403, moduleNoAccess, nil)
	}
	switch s.checkPortalAccess(ctx, raw, token.Subject) {
	case "denied":
		return response.Error(c, 403, moduleNoAccess, nil)
	case "failed":
		return response.Error(c, 503, moduleFailed, nil)
	}
	// As at the callback: only the link the reconciler recorded opens an account.
	_, err = s.accounts.SignInAccount(ctx, s.issuer, token.Subject, token.IssuedAt)
	switch {
	case errors.Is(err, signin.ErrNotLinked), errors.Is(err, signin.ErrIneligible):
		return response.Error(c, 403, moduleNotLinked, nil)
	case errors.Is(err, signin.ErrRevoked):
		return response.Error(c, 403, moduleNoAccess, nil)
	case err != nil:
		slog.Warn("portal module sign-in: account lookup failed", "err", err)
		return response.Error(c, 503, moduleFailed, nil)
	}
	session, err := s.accounts.CreateOIDCSession(ctx, s.issuer, token.Subject, &token.IssuedAt,
		c.Get(fiber.HeaderUserAgent), c.IP(), claims.SessionID)
	switch {
	case errors.Is(err, users.ErrSignInRevoked):
		return response.Error(c, 403, moduleNoAccess, nil)
	case errors.Is(err, users.ErrIdentityAccountIneligible):
		return response.Error(c, 403, moduleNotLinked, nil)
	case err != nil:
		slog.Warn("portal module sign-in: session not created", "err", err)
		return response.Error(c, 503, moduleFailed, nil)
	}
	return s.sendSession(c, session)
}
