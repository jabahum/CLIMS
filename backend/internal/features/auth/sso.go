package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"slices"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gofiber/fiber/v3"
	"github.com/mohuganda/moh-sso-dashboard/backend/core/appauth/signin"
	platform "github.com/mohuganda/moh-sso-dashboard/backend/core/platform/client"
	"golang.org/x/oauth2"

	"clims-backend/internal/features/users"
	"clims-backend/internal/pkg/response"
)

const (
	ssoPath       = "/api/v1/auth/sso"
	flowCookie    = "clims_oidc"
	handoffCookie = "clims_sso_handoff"
	accessRole    = "clims_access"
	// The SPA claims the session within this window, or the user starts again from the portal.
	handoffLifetime = 60
)

// Pages in the SPA that the callback sends the browser to.
const (
	completePath = "/sso/complete"
	signInPath   = "/sign-in"
)

// ssoAccounts is what portal sign-in needs from the users repository. SignInAccount (signin.Accounts)
// finds the linked account a sign-in may open; CreateOIDCSession repeats its checks under the
// account's row lock when it starts the session.
type ssoAccounts interface {
	signin.Accounts
	CreateOIDCSession(ctx context.Context, issuer, subject string, issuedAt *time.Time, userAgent, ip, oidcSessionID string) (users.IssuedSession, error)
	RefreshSession(ctx context.Context, refreshToken, userAgent, ip string) (users.IssuedSession, error)
	GetUserByID(context.Context, string) (*users.User, error)
}

// SSO signs portal users in to their linked CLIMS account.
//
// The portal's core module (appauth/signin) holds the flow's state, nonce and PKCE values and decides,
// in signin.Gate, whether a verified ID token may open an account. CLIMS keeps the code exchange and
// the ID token's verification (go-oidc), its sessions and the handoff to the SPA.
//
// The callback starts an ordinary CLIMS session and hands its refresh token to the browser in an
// HttpOnly cookie that only the exchange endpoint receives. The SPA then calls the exchange, which
// rotates that refresh token, so the handoff works once and no token appears in a URL.
type SSO struct {
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
	accounts ssoAccounts
	// logoutVerifier and backchannel serve OpenID back-channel logout (sso_backchannel.go).
	logoutVerifier *oidc.IDTokenVerifier
	backchannel    backchannelAccounts
	jwtSecret      string
	issuer, origin string
	secure         bool
	// portal, when set, is asked at sign-in whether the person may use CLIMS right now.
	portal signin.PortalAccess
	// provider and module serve sign-in for the module hosted in the portal (sso_portal_module.go).
	provider *oidc.Provider
	module   *portalModule
	// source is Keycloak's discovery. The fields above that come from it (provider, the verifiers and
	// oauth's endpoint) are set once, by ready, when it has been reached.
	source    *providerSource
	discovery sync.Once
}

// UsePortalAccess makes sign-in also check the portal's current decision. The ID token's role says
// what the person held when Keycloak signed them in; the portal knows whether CLIMS or their access
// has since been suspended or removed, so it is asked as well, and sign-in fails closed when the
// portal cannot answer.
//
// The person's access token must carry signin.PortalScope: the Keycloak client must offer it (as a
// default or optional client scope) with the platform audience.
func (s *SSO) UsePortalAccess(portal signin.PortalAccess) {
	s.portal = portal
	if !slices.Contains(s.oauth.Scopes, signin.PortalScope) {
		s.oauth.Scopes = append(s.oauth.Scopes, signin.PortalScope)
	}
}

// checkPortalAccess is the portal module's (sso_portal_module.go) portal check; the callback's is in
// signin.Gate. It returns the refusal reason for a sign-in the portal does not allow, or "" when
// it does. A portal refusal is "denied"; an outage or unexpected answer is "failed", never a pass.
func (s *SSO) checkPortalAccess(ctx context.Context, accessToken, subject string) string {
	if s.portal == nil {
		return ""
	}
	access, err := s.portal.Access(ctx, accessToken, s.oauth.ClientID)
	switch {
	case errors.Is(err, platform.ErrForbidden), errors.Is(err, platform.ErrUnauthorized):
		return "denied"
	case err != nil:
		slog.Warn("portal access check failed", "err", err)
		return "failed"
	}
	if access.Subject != subject || !slices.Contains(access.Roles, accessRole) {
		return "denied"
	}
	return ""
}

// NewSSO configures portal sign-in. It reads the realm's discovery document within ctx; when Keycloak
// cannot be reached it still returns, and the sign-in routes answer "unavailable" until a background
// retry reaches it, so CLIMS starts either way. Invalid settings are still an error.
func NewSSO(ctx context.Context, issuer, clientID, secret, publicOrigin, jwtSecret string, accounts ssoAccounts) (*SSO, error) {
	origin, originErr := url.Parse(publicOrigin)
	idp, issuerErr := url.Parse(issuer)
	if clientID == "" || secret == "" || originErr != nil || issuerErr != nil ||
		!validSSOURL(origin) || !validSSOURL(idp) || origin.Path != "" || publicOrigin != origin.Scheme+"://"+origin.Host {
		return nil, errors.New("configure OIDC_ISSUER, OIDC_CLIENT_ID, OIDC_CLIENT_SECRET and OIDC_PUBLIC_ORIGIN (scheme and host only)")
	}
	backchannel, _ := accounts.(backchannelAccounts)
	return &SSO{
		source:      discoverProvider(ctx, issuer, "portal sign-in"),
		backchannel: backchannel,
		oauth: oauth2.Config{ClientID: clientID, ClientSecret: secret,
			RedirectURL: publicOrigin + ssoPath + "/callback", Scopes: []string{oidc.ScopeOpenID}},
		accounts: accounts, jwtSecret: jwtSecret, issuer: issuer, origin: publicOrigin, secure: origin.Scheme == "https",
	}, nil
}

// ready reports whether Keycloak has been reached, and the first time it has, sets up everything
// that comes from its discovery document. Every sign-in route checks it before anything else.
func (s *SSO) ready() bool {
	provider := s.source.provider()
	if provider == nil {
		return false
	}
	s.discovery.Do(func() {
		clientID := s.oauth.ClientID
		s.provider = provider
		s.oauth.Endpoint = provider.Endpoint()
		s.verifier = provider.Verifier(&oidc.Config{ClientID: clientID})
		// A logout token need not carry exp; backchannel checks its iat instead, and its audience
		// against CLIMS's client and the portal module's.
		s.logoutVerifier = provider.Verifier(&oidc.Config{SkipClientIDCheck: true, SupportedSigningAlgs: []string{oidc.RS256}, SkipExpiryCheck: true})
		if s.module != nil {
			s.module.verifier = provider.Verifier(&oidc.Config{ClientID: clientID, SupportedSigningAlgs: []string{oidc.RS256}})
		}
	})
	return true
}

// unavailableMessage is what the JSON sign-in routes say while Keycloak has not been reached.
const unavailableMessage = "portal sign-in is not available right now; try again shortly"

// needProvider holds a route back with "unavailable" until Keycloak has been reached. Browser routes
// go to the sign-in page, which explains it (sso_error=failed); the others answer 503.
func (s *SSO) needProvider(browser bool) fiber.Handler {
	return func(c fiber.Ctx) error {
		if s.ready() {
			return c.Next()
		}
		if browser {
			return s.fail(c, "failed")
		}
		c.Set(fiber.HeaderRetryAfter, "30")
		return response.Error(c, fiber.StatusServiceUnavailable, unavailableMessage, nil)
	}
}

// validSSOURL accepts HTTPS, or plain HTTP on the local machine for development.
func validSSOURL(u *url.URL) bool {
	if u == nil || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return false
	}
	return u.Scheme == "https" ||
		(u.Scheme == "http" && slices.Contains([]string{"localhost", "127.0.0.1", "::1"}, u.Hostname()))
}

func (s *SSO) Register(app *fiber.App) {
	g := app.Group(ssoPath, func(c fiber.Ctx) error {
		c.Set("Cache-Control", "no-store")
		c.Set("Referrer-Policy", "no-referrer")
		return c.Next()
	})
	g.Get("/start", s.needProvider(true), s.start)
	g.Get("/callback", s.needProvider(true), s.callback)
	// The exchange only rotates a CLIMS session, but it completes a sign-in that needed Keycloak.
	g.Post("/exchange", authRateLimit(true), s.needProvider(false), s.exchange)
	if s.backchannel != nil {
		// Called by Keycloak itself, server to server: no Origin, no cookies.
		g.Post("/backchannel-logout", s.needProvider(false), s.backchannelLogout())
	}
	if s.module != nil {
		// Called by the module inside the portal, from the portal's origin, with a bearer token.
		g.Post(portalModuleRoute, authRateLimit(true), s.needProvider(false), s.portalModuleSignIn)
	}
}

func (s *SSO) cookie(c fiber.Ctx, name, value, path string, maxAge int) {
	cookie := &fiber.Cookie{Name: name, Value: value, Path: path, MaxAge: maxAge,
		Secure: s.secure, HTTPOnly: true, SameSite: fiber.CookieSameSiteLaxMode}
	if maxAge < 0 {
		cookie.MaxAge = 0
		cookie.Expires = time.Unix(1, 0).UTC()
	}
	c.Cookie(cookie)
}

func (s *SSO) start(c fiber.Ctx) error {
	flow := signin.NewFlow()
	s.cookie(c, flowCookie, flow.String(), ssoPath, signin.FlowMaxAge)
	return c.Redirect().To(signin.AuthorizationURL(s.oauth.Endpoint.AuthURL, s.oauth.ClientID, s.oauth.RedirectURL, s.oauth.Scopes, flow))
}

// fail sends the browser to the sign-in page, which explains the reason without exposing details.
func (s *SSO) fail(c fiber.Ctx, reason string) error {
	return c.Redirect().To(s.origin + signInPath + "?" + url.Values{"sso_error": {reason}}.Encode())
}

func (s *SSO) callback(c fiber.Ctx) error {
	flow, flowErr := signin.ParseFlow(c.Cookies(flowCookie))
	s.cookie(c, flowCookie, "", ssoPath, -1)
	code := c.Query("code")
	if flowErr != nil || code == "" || c.Query("error") != "" || !flow.MatchState(c.Query("state")) {
		return s.fail(c, "invalid")
	}
	ctx, cancel := context.WithTimeout(c.Context(), 10*time.Second)
	defer cancel()
	token, err := s.oauth.Exchange(ctx, code, oauth2.VerifierOption(flow.Verifier))
	if err != nil {
		return s.fail(c, "failed")
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := s.verifier.Verify(ctx, raw)
	if err != nil {
		return s.fail(c, "invalid")
	}
	var claims struct {
		Roles           []string `json:"clims_roles"`
		AuthorizedParty string   `json:"azp"`
		SessionID       string   `json:"sid"`
	}
	if err := id.Claims(&claims); err != nil {
		return s.fail(c, "invalid")
	}
	// The nonce, audience, access role, the portal's current decision, and the linked, eligible,
	// unrevoked account. Only the link the reconciler recorded opens an account; email is never a
	// fallback.
	if _, refusal := s.gate().Admit(ctx, flow, signin.IDToken{
		Issuer: id.Issuer, Subject: id.Subject, Audience: id.Audience, AuthorizedParty: claims.AuthorizedParty,
		Nonce: id.Nonce, SessionID: claims.SessionID, IssuedAt: id.IssuedAt, Roles: claims.Roles,
	}, token.AccessToken); refusal != "" {
		return s.fail(c, string(refusal))
	}
	// Re-checks the link and eligibility under the account lock, and refuses a token issued at or
	// before the account's last identity-sync revoke, so a sign-in that straddles the revoke does not
	// leave a live session.
	session, err := s.accounts.CreateOIDCSession(ctx, s.issuer, id.Subject, &id.IssuedAt, c.Get(fiber.HeaderUserAgent), c.IP(), claims.SessionID)
	switch {
	case errors.Is(err, users.ErrSignInRevoked):
		return s.fail(c, "denied")
	case errors.Is(err, users.ErrIdentityAccountIneligible):
		return s.fail(c, "unavailable")
	case err != nil:
		return s.fail(c, "failed")
	}
	s.cookie(c, handoffCookie, session.RefreshToken, ssoPath+"/exchange", handoffLifetime)
	return c.Redirect().To(s.origin + completePath)
}

// gate is the core sign-in decision for CLIMS: its client, the fixed clims_access role (the role
// claim is clims_roles whatever OIDC_CLIENT_ID is), the linked accounts, and the portal's live access
// decision when PORTAL_ORIGIN is set. A refusal's reason is the sign-in page's sso_error.
func (s *SSO) gate() signin.Gate {
	return signin.Gate{Issuer: s.issuer, ClientID: s.oauth.ClientID, AccessRole: accessRole,
		Accounts: s.accounts, Portal: s.portal,
		OnError: func(err error) { slog.Warn("portal sign-in check failed", "err", err) }}
}

// exchange gives the SPA the session the callback started, in the same shape as a password login.
func (s *SSO) exchange(c fiber.Ctx) error {
	if c.Get("Origin") != s.origin {
		return response.Error(c, 403, "same-origin request required", nil)
	}
	refreshToken := c.Cookies(handoffCookie)
	s.cookie(c, handoffCookie, "", ssoPath+"/exchange", -1)
	if refreshToken == "" || len(refreshToken) > 128 {
		return response.Error(c, 401, "start sign-in again from the portal", nil)
	}
	session, err := s.accounts.RefreshSession(c.Context(), refreshToken, c.Get(fiber.HeaderUserAgent), c.IP())
	switch {
	case errors.Is(err, users.ErrRefreshInvalid):
		return response.Error(c, 401, "start sign-in again from the portal", nil)
	case errors.Is(err, users.ErrAccountDisabled):
		return response.Error(c, 403, err.Error(), nil)
	case err != nil:
		return response.Error(c, 500, "failed to start session", nil)
	}
	return s.sendSession(c, session)
}

// sendSession answers with a started session in the same shape as a password login.
func (s *SSO) sendSession(c fiber.Ctx, session users.IssuedSession) error {
	tokens, err := signTokens(s.jwtSecret, session)
	if err != nil {
		return response.Error(c, 500, "failed to generate token", nil)
	}
	user, err := s.accounts.GetUserByID(c.Context(), session.UserID)
	if err != nil {
		return response.Error(c, 500, "failed to load account", nil)
	}
	tokens["user"] = user
	return response.Success(c, 200, "login successful", tokens)
}
