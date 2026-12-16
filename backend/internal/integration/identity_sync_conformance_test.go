package integration

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"
	"time"

	"clims-backend/internal/database"
	"clims-backend/internal/features/audit"
	"clims-backend/internal/features/auth"
	"clims-backend/internal/features/users"

	"github.com/go-jose/go-jose/v4"
	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/mohuganda/moh-sso-dashboard/backend/core/identitysync/adapter"
	"github.com/mohuganda/moh-sso-dashboard/backend/core/identitysync/conformance"
)

// TestIdentitySyncConformance runs the portal's identity-sync conformance suite (core
// identitysync/conformance, every check of contract 1.1 including the test session probe) against
// CLIMS's real identity-sync routes over HTTPS, backed by PostgreSQL. A local stand-in for Keycloak
// publishes the realm's keys and signs the tokens the suite presents, so neither the portal nor
// Keycloak is needed. Run it alone with `make identity-sync-conformance`.
func TestIdentitySyncConformance(t *testing.T) {
	dsn := os.Getenv("TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("set TEST_DATABASE_URL to a PostgreSQL instance with CREATE DATABASE permission")
	}
	ctx := context.Background()
	admin, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	name := fmt.Sprintf("clims_idsync_conformance_%d", time.Now().UnixNano())
	if _, err = admin.Exec(ctx, `CREATE DATABASE `+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := admin.Exec(ctx, `DROP DATABASE `+name+` WITH (FORCE)`); err != nil {
			t.Error(err)
		}
	})
	u, err := url.Parse(dsn)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	if err = database.RunMigrations(u.String()); err != nil {
		t.Fatal(err)
	}
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	auditor := audit.NewService(pool)
	repo := users.NewRepository(pool, auditor)

	// Fixtures: two eligible, unlinked accounts and one that exists but has no role.
	var roleID string
	if err = pool.QueryRow(ctx, `SELECT id::text FROM roles ORDER BY id LIMIT 1`).Scan(&roleID); err != nil {
		t.Fatal(err)
	}
	newUser := func(username string, roles ...string) string {
		t.Helper()
		id, err := repo.CreateUserWithRoles(ctx, users.AccountInput{Username: username, Email: username + "@example.org"}, "x", roles)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	first, second, roleless := newUser("conformance-a", roleID), newUser("conformance-b", roleID), newUser("conformance-roleless")

	// The Keycloak stand-in: discovery and keys over HTTPS. CLIMS reaches it through the default
	// transport, which trusts its certificate for this test.
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	var issuer string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"issuer": issuer, "authorization_endpoint": issuer + "/authorize", "token_endpoint": issuer + "/token",
			"jwks_uri": issuer + "/keys", "id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
			{Key: &key.PublicKey, KeyID: "conformance", Algorithm: "RS256"},
		}})
	})
	idp := httptest.NewTLSServer(mux)
	t.Cleanup(idp.Close)
	issuer = idp.URL
	previous := http.DefaultTransport
	http.DefaultTransport = idp.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = previous })

	const application, syncClient = "clims", "clims-identity-sync"
	token := func(edit func(jwt.MapClaims)) conformance.TokenSource {
		return func(context.Context) (string, error) {
			now := time.Now()
			claims := jwt.MapClaims{
				"iss": issuer, "sub": "service-account", "aud": []string{application, "account"}, "typ": "Bearer",
				"azp": syncClient, "iat": now.Unix(), "nbf": now.Add(-time.Second).Unix(), "exp": now.Add(5 * time.Minute).Unix(),
				"resource_access": map[string]any{application: map[string]any{"roles": []string{"identity_sync"}}},
			}
			if edit != nil {
				edit(claims)
			}
			signed := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
			signed.Header["kid"] = "conformance"
			return signed.SignedString(key)
		}
	}

	// CLIMS's identity-sync routes, wired as cmd/server wires them, served over HTTPS.
	app := fiber.New()
	app.Use(audit.Middleware(auditor))
	if err := auth.RegisterIdentitySync(ctx, app, repo, auth.IdentitySyncConfig{
		Issuer: issuer, Audience: application, ServiceClient: syncClient, TestProbe: true, JWTSecret: "conformance-secret",
	}); err != nil {
		t.Fatal(err)
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	go func() {
		_ = app.Listener(tls.NewListener(listener, &tls.Config{Certificates: idp.TLS.Certificates}),
			fiber.ListenConfig{DisableStartupMessage: true})
	}()
	t.Cleanup(func() { _ = app.Shutdown() })

	report, err := conformance.Run(ctx, conformance.Config{
		BaseURL: "https://" + listener.Addr().String() + adapter.BasePath,
		Client:  idp.Client(),
		Tokens: conformance.Tokens{
			Sync:             token(nil),
			ExpiredOrGarbage: token(func(c jwt.MapClaims) { c["exp"] = time.Now().Add(-time.Hour).Unix() }),
			WrongAudience:    token(func(c jwt.MapClaims) { c["aud"] = []string{"poesgo", "account"} }),
			User: token(func(c jwt.MapClaims) {
				c["azp"], c["sub"] = application, "keycloak-user"
				delete(c, "resource_access")
			}),
			OtherClient: token(func(c jwt.MapClaims) { c["azp"] = "poesgo-identity-sync" }),
			MissingRole: token(func(c jwt.MapClaims) { delete(c, "resource_access") }),
		},
		Fixtures: conformance.Fixtures{Application: application, Issuer: issuer,
			LinkableAccounts: []string{first, second}, IneligibleAccount: roleless},
		Probe: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, result := range report.Results {
		t.Logf("%-4s %-40s %s %s", result.Status, result.ID, result.Name, result.Detail)
	}
	pass, fail, skip := report.Counts()
	t.Logf("identity-sync conformance: %d passed, %d failed, %d skipped", pass, fail, skip)
	if fail > 0 || skip > 0 {
		t.Fatalf("identity-sync conformance: %d failed, %d skipped; every check must pass", fail, skip)
	}

	// The store ran with the request's context: links and revokes are audited as the service client,
	// with the request's address, and the probe's sessions record it too.
	var linked, revoked int
	if err := pool.QueryRow(ctx, `SELECT
			count(*) FILTER (WHERE action = 'user.identity_linked'),
			count(*) FILTER (WHERE action = 'user.sessions_revoked')
		FROM audit_log WHERE system_actor = $1 AND actor_id IS NULL AND ip_address IS NOT NULL`,
		"identity-sync:"+syncClient).Scan(&linked, &revoked); err != nil {
		t.Fatal(err)
	}
	if linked == 0 || revoked == 0 {
		t.Fatalf("identity-sync audit entries as the service client: %d links, %d revokes", linked, revoked)
	}
	var probeSessions int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM user_sessions
		WHERE user_agent = 'identity-sync test probe' AND ip_address = '127.0.0.1'`).Scan(&probeSessions); err != nil || probeSessions == 0 {
		t.Fatalf("probe sessions recording the client address: %d %v", probeSessions, err)
	}
}
