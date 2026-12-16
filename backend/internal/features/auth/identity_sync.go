package auth

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/gofiber/fiber/v3"
	"github.com/gofiber/fiber/v3/middleware/adaptor"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/mohuganda/moh-sso-dashboard/backend/core/identitysync"
	"github.com/mohuganda/moh-sso-dashboard/backend/core/identitysync/adapter"

	"clims-backend/internal/features/audit"
	"clims-backend/internal/features/users"
	"clims-backend/internal/pkg/request"
)

// The MoH identity-sync contract, version 1.1. The MoH SSO Dashboard calls these endpoints to link
// existing CLIMS accounts to Keycloak identities and to end their sessions when portal access is
// removed. The portal's core module (identitysync/adapter) serves the contract: it authorizes each
// call, validates requests and writes every response. CLIMS supplies the token signature check, its
// accounts and its sessions, below. See
// https://github.com/mohuganda/moh-sso-dashboard/blob/main/docs/integrations/core-flows.md.
const (
	identitySyncPath = adapter.BasePath
	// DefaultIdentitySyncAudience is CLIMS's Keycloak client ID when OIDC_CLIENT_ID is not set.
	DefaultIdentitySyncAudience = "clims"
	// testSessionHeader carries the session token the test probe issued.
	testSessionHeader = "X-Test-Session"
)

// IdentitySyncAccounts is what the identity-sync endpoints need from the users repository.
type IdentitySyncAccounts interface {
	ListIdentitySyncAccounts(ctx context.Context, issuer string, after *uuid.UUID, limit int) ([]users.IdentitySyncAccount, bool, error)
	LinkOIDCIdentity(ctx context.Context, id uuid.UUID, issuer, subject string) error
	RevokeOIDCSessions(ctx context.Context, issuer, subject string) (int64, error)

	// The test session probe uses these to start and inspect real CLIMS sessions.
	CreateOIDCSession(ctx context.Context, issuer, subject string, issuedAt *time.Time, userAgent, ip, oidcSessionID string) (users.IssuedSession, error)
	GetUserByID(ctx context.Context, id string) (*users.User, error)
	SessionActive(ctx context.Context, userID, sessionID string) (bool, error)
}

// IdentitySyncConfig configures the identity-sync endpoints.
type IdentitySyncConfig struct {
	// Issuer is the public Keycloak realm issuer, exactly as it appears in iss.
	Issuer string
	// Audience is CLIMS's own Keycloak client ID (OIDC_CLIENT_ID). Tokens must name it in aud and hold
	// the identity_sync role on it, and the descriptor reports it as the application. Empty means
	// DefaultIdentitySyncAudience.
	Audience string
	// ServiceClient is the dashboard's dedicated client, such as clims-identity-sync.
	ServiceClient string
	// TestProbe adds the session probe routes the conformance suite uses. Turn it on only in a test
	// environment (config.IdentitySyncProbe decides); otherwise the routes do not exist.
	TestProbe bool
	// JWTSecret signs and checks the probe's session tokens, exactly as for a password login.
	JWTSecret string
}

// RegisterIdentitySync exposes the identity-sync contract to one dedicated Keycloak client. It reads
// the realm's discovery document within ctx; when Keycloak cannot be reached it still registers the
// routes, which answer 503 until a background retry reaches it, so CLIMS starts either way.
func RegisterIdentitySync(ctx context.Context, app *fiber.App, repo IdentitySyncAccounts, cfg IdentitySyncConfig) error {
	if cfg.Audience == "" {
		cfg.Audience = DefaultIdentitySyncAudience
	}
	if cfg.TestProbe && cfg.JWTSecret == "" {
		return errors.New("the identity-sync test probe needs the JWT secret")
	}
	s := &identitySync{repo: repo, cfg: cfg}
	var probe adapter.SessionProbe
	if cfg.TestProbe {
		probe = s
	}
	handler, err := adapter.New(adapter.Config{
		Application: cfg.Audience, Issuer: cfg.Issuer, SyncClientID: cfg.ServiceClient,
		AccountIDFormat: identitysync.AccountIDUUID,
		Store:           s, Verifier: s, ProbeEnabled: cfg.TestProbe, Probe: probe,
		OnError: func(r *http.Request, err error) {
			// Database failures (unavailable) and an unreachable Keycloak are logged where they happen.
			if !errors.Is(err, adapter.ErrUnavailable) {
				slog.Error("identity sync", "method", r.Method, "path", r.URL.Path, "err", err)
			}
		},
	})
	if err != nil {
		return fmt.Errorf("CLIMS identity sync requires an HTTPS issuer and a dedicated service client: %w", err)
	}
	s.source = discoverProvider(ctx, cfg.Issuer, "identity sync")

	serve := adaptor.HTTPHandlerWithContext(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Run the adapter, and so the store, with the Fiber request's context: it carries the
		// request's audit details and client address.
		if ctx, ok := adaptor.LocalContextFromHTTPRequest(r); ok {
			r = r.WithContext(ctx)
		}
		handler.ServeHTTP(w, r)
	}))
	route := func(c fiber.Ctx) error {
		// Audit entries name the service client, since no person signed in. The store writes them only
		// after the adapter has authorized the call.
		ctx := audit.AsSystemActor(c.Context(), "identity-sync:"+cfg.ServiceClient)
		c.SetContext(context.WithValue(ctx, clientIPKey{}, c.IP()))
		return serve(c)
	}
	app.All(identitySyncPath, route)
	app.All(identitySyncPath+"/*", route)
	return nil
}

// clientIPKey holds the request's client address (fiber.Ctx.IP, which honours trusted proxies), which
// the probe records on its sessions as the callback does.
type clientIPKey struct{}

type identitySync struct {
	repo   IdentitySyncAccounts
	cfg    IdentitySyncConfig
	source *providerSource
	mu     sync.Mutex
	tokens *oidc.IDTokenVerifier
}

// verifier checks the service client's tokens, or is nil while Keycloak has not been reached.
func (s *identitySync) verifier() *oidc.IDTokenVerifier {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tokens == nil {
		if provider := s.source.provider(); provider != nil {
			s.tokens = provider.Verifier(&oidc.Config{ClientID: s.cfg.Audience, SupportedSigningAlgs: []string{oidc.RS256}})
		}
	}
	return s.tokens
}

// VerifyAccessToken implements adapter.TokenVerifier: go-oidc checks the RS256 signature against the
// realm's keys, the issuer, the expiry and that aud names CLIMS; the adapter checks the rest. It
// answers adapter.ErrUnavailable (503) while CLIMS has not yet reached Keycloak.
func (s *identitySync) VerifyAccessToken(ctx context.Context, raw string) (adapter.Claims, error) {
	verifier := s.verifier()
	if verifier == nil {
		return adapter.Claims{}, adapter.ErrUnavailable
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	token, err := verifier.Verify(ctx, raw)
	if err != nil {
		return adapter.Claims{}, err
	}
	var claims struct {
		Type      string `json:"typ"`
		Client    string `json:"azp"`
		NotBefore int64  `json:"nbf"`
		Roles     map[string]struct {
			Roles []string `json:"roles"`
		} `json:"resource_access"`
	}
	if err := token.Claims(&claims); err != nil {
		return adapter.Claims{}, err
	}
	out := adapter.Claims{Issuer: token.Issuer, Audience: token.Audience, AuthorizedParty: claims.Client,
		Type: claims.Type, ExpiresAt: token.Expiry, ResourceAccess: map[string][]string{}}
	if claims.NotBefore != 0 {
		out.NotBefore = time.Unix(claims.NotBefore, 0)
	}
	for client, access := range claims.Roles {
		out.ResourceAccess[client] = access.Roles
	}
	return out, nil
}

// unavailable reports a database failure as temporary (503 with Retry-After), as CLIMS always has,
// so the dashboard retries. The details stay in CLIMS's log.
func unavailable(op string, err error) error {
	slog.Error("identity sync: "+op, "err", err)
	return fmt.Errorf("%w: %s", adapter.ErrUnavailable, op)
}

// ListEligibleAccounts implements adapter.Store. The cursor is the last account ID of the previous
// page, a canonical lowercase UUID.
func (s *identitySync) ListEligibleAccounts(ctx context.Context, cursor string, limit int) (identitysync.AccountPage, error) {
	var after *uuid.UUID
	if cursor != "" {
		id, err := uuid.Parse(cursor)
		if err != nil || id == uuid.Nil || id.String() != cursor {
			return identitysync.AccountPage{}, adapter.ErrInvalidCursor
		}
		after = &id
	}
	rows, more, err := s.repo.ListIdentitySyncAccounts(ctx, s.cfg.Issuer, after, limit)
	if err != nil {
		return identitysync.AccountPage{}, unavailable("list accounts", err)
	}
	page := identitysync.AccountPage{Accounts: make([]identitysync.Account, 0, len(rows))}
	for _, row := range rows {
		account := identitysync.Account{ID: row.ID.String(), Email: row.Email}
		if row.LinkSubject != nil {
			account.Link = identitysync.Identity{Issuer: s.cfg.Issuer, Subject: *row.LinkSubject}
		}
		page.Accounts = append(page.Accounts, account)
	}
	if more && len(page.Accounts) > 0 {
		page.NextCursor = page.Accounts[len(page.Accounts)-1].ID
	}
	return page, nil
}

// LinkIdentity implements adapter.Store. The adapter has already checked that accountID is a
// canonical UUID and that the identity is for the configured issuer.
func (s *identitySync) LinkIdentity(ctx context.Context, accountID string, identity identitysync.Identity) error {
	id, err := uuid.Parse(accountID)
	if err != nil {
		return identitysync.ErrAccountNotFound
	}
	switch err := s.repo.LinkOIDCIdentity(ctx, id, identity.Issuer, identity.Subject); {
	case err == nil:
		return nil
	case errors.Is(err, users.ErrIdentityAccountIneligible):
		return identitysync.ErrAccountNotFound
	case errors.Is(err, users.ErrIdentityLinkConflict):
		return identitysync.ErrLinkConflict
	default:
		return unavailable("link identity", err)
	}
}

// RevokeSessions implements adapter.Store: it ends every CLIMS session of the linked account and
// records the revocation time (users.Repository.RevokeOIDCSessions). Each authenticated request checks
// its session in the database, so access tokens stop working at once and refresh tokens are refused.
func (s *identitySync) RevokeSessions(ctx context.Context, identity identitysync.Identity) error {
	if _, err := s.repo.RevokeOIDCSessions(ctx, identity.Issuer, identity.Subject); err != nil {
		return unavailable("revoke sessions", err)
	}
	return nil
}

// CreateTestSession implements adapter.SessionProbe. It starts a real CLIMS session for the linked
// account through the portal callback's own session path (CreateOIDCSession, with "now" in place of
// an ID token's iat), so only an account the callback would sign in (active, with a role) gets one.
func (s *identitySync) CreateTestSession(ctx context.Context, identity identitysync.Identity) (string, error) {
	ip, _ := ctx.Value(clientIPKey{}).(string)
	session, err := s.repo.CreateOIDCSession(ctx, identity.Issuer, identity.Subject, nil, "identity-sync test probe", ip, "")
	switch {
	case errors.Is(err, users.ErrIdentityAccountIneligible), errors.Is(err, users.ErrSignInRevoked):
		return "", identitysync.ErrAccountNotFound
	case err != nil:
		return "", unavailable("create test session", err)
	}
	tokens, err := signTokens(s.cfg.JWTSecret, session)
	if err != nil {
		return "", unavailable("sign test session", err)
	}
	token, _ := tokens["token"].(string)
	return token, nil
}

// CheckTestSession implements adapter.SessionProbe. It reports whether the probe's session would still
// authorize a CLIMS request, applying the checks of middleware.NewJWTMiddleware and users.ActiveUser:
// an HS256 token with an expiry that names a nonzero user and session UUID, an active account, and a
// live session.
func (s *identitySync) CheckTestSession(ctx context.Context, token string) (bool, error) {
	claims := jwt.MapClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(*jwt.Token) (any, error) {
		return []byte(s.cfg.JWTSecret), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}), jwt.WithExpirationRequired())
	if err != nil {
		return false, nil
	}
	subject, _ := claims.GetSubject()
	rawSession, _ := claims["sid"].(string)
	userID, err := request.ParseUUID(subject)
	if err != nil {
		return false, nil
	}
	sessionID, err := request.ParseUUID(rawSession)
	if err != nil {
		return false, nil
	}
	user, err := s.repo.GetUserByID(ctx, userID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return false, nil
	case err != nil:
		return false, unavailable("load test session account", err)
	case user.Status != "active":
		return false, nil
	}
	active, err := s.repo.SessionActive(ctx, userID, sessionID)
	if err != nil {
		return false, unavailable("check test session", err)
	}
	return active, nil
}
