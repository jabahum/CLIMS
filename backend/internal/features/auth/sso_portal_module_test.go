package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"

	"clims-backend/internal/features/rbac"
	"clims-backend/internal/features/users"
)

func TestPortalModuleSignIn(t *testing.T) {
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	const (
		origin       = "https://clims.example.org"
		portalOrigin = "https://portal.example.org"
		subject      = "keycloak-user"
	)
	var issuer string
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": issuer, "authorization_endpoint": issuer + "/authorize",
			"token_endpoint": issuer + "/token", "jwks_uri": issuer + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{
			{Key: &key.PublicKey, KeyID: "test-key", Algorithm: "RS256"},
		}})
	})
	idp := httptest.NewServer(mux)
	defer idp.Close()
	issuer = idp.URL

	linked := &users.User{ID: "6f1c2a7e-0000-4000-8000-000000000001", Status: "active", Roles: []rbac.Role{{Name: "DCFP"}}}
	fixture := &ssoFixture{subject: subject, sessions: map[string]string{}}
	sso, err := NewSSO(context.Background(), issuer, "clims", "client-secret", origin, "test-secret", fixture)
	if err != nil {
		t.Fatal(err)
	}
	if err := sso.EnablePortalModule("clims", []string{portalOrigin}); err == nil {
		t.Fatal("the module must not share CLIMS's confidential client")
	}
	if err := sso.EnablePortalModule("clims-portal", nil); err == nil {
		t.Fatal("the module needs at least one portal origin")
	}
	if err := sso.EnablePortalModule("clims-portal", []string{portalOrigin}); err != nil {
		t.Fatal(err)
	}
	// Each app has its own rate limiter, which refuses after ten failed attempts a minute.
	newApp := func() *fiber.App {
		app := fiber.New()
		sso.Register(app)
		return app
	}
	app := newApp()

	// accessToken is a Keycloak access token from the module's client, changed by edit.
	accessToken := func(edit func(jwt.MapClaims)) string {
		t.Helper()
		claims := jwt.MapClaims{
			"iss": issuer, "sub": subject, "aud": []string{"clims", "account"}, "typ": "Bearer", "azp": "clims-portal",
			"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "sid": "kc-session-2",
			"resource_access": map[string]any{"clims": map[string]any{"roles": []string{accessRole}}},
		}
		if edit != nil {
			edit(claims)
		}
		token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
		token.Header["kid"] = "test-key"
		raw, err := token.SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	signInOn := func(t *testing.T, app *fiber.App, requestOrigin, bearer string, status int) *http.Response {
		t.Helper()
		req := httptest.NewRequest("POST", origin+ssoPath+portalModuleRoute, nil)
		req.Header.Set("Origin", requestOrigin)
		if bearer != "" {
			req.Header.Set("Authorization", "Bearer "+bearer)
		}
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		if res.StatusCode != status {
			t.Fatalf("portal module sign-in returned %d, want %d", res.StatusCode, status)
		}
		return res
	}
	signIn := func(requestOrigin, bearer string, status int) *http.Response {
		t.Helper()
		return signInOn(t, app, requestOrigin, bearer, status)
	}

	t.Run("linked user with access role", func(t *testing.T) {
		fixture.user = linked
		var body struct {
			Data struct {
				Token        string     `json:"token"`
				RefreshToken string     `json:"refresh_token"`
				User         users.User `json:"user"`
			} `json:"data"`
		}
		if err := json.NewDecoder(signIn(portalOrigin, accessToken(nil), 200).Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		if body.Data.Token == "" || body.Data.RefreshToken == "" || body.Data.User.ID != linked.ID {
			t.Fatalf("did not return the linked user's session: %+v", body.Data)
		}
		if fixture.oidcSID != "kc-session-2" {
			t.Fatalf("session saved Keycloak sid %q, want kc-session-2 so back-channel logout ends it", fixture.oidcSID)
		}
		claims := jwt.MapClaims{}
		if _, err := jwt.ParseWithClaims(body.Data.Token, claims, func(*jwt.Token) (any, error) { return []byte("test-secret"), nil }); err != nil ||
			claims["sub"] != linked.ID {
			t.Fatalf("access token is not a CLIMS session token: %v %v", claims, err)
		}
	})
	t.Run("role from the clims_roles mapper", func(t *testing.T) {
		fixture.user = linked
		signIn(portalOrigin, accessToken(func(c jwt.MapClaims) {
			delete(c, "resource_access")
			c["clims_roles"] = []string{accessRole}
		}), 200)
	})
	t.Run("refused", func(t *testing.T) {
		fixture.user = linked
		forged := func() string {
			token := jwt.NewWithClaims(jwt.SigningMethodRS256, jwt.MapClaims{
				"iss": issuer, "sub": subject, "aud": "clims", "typ": "Bearer", "azp": "clims-portal",
				"iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(),
				"resource_access": map[string]any{"clims": map[string]any{"roles": []string{accessRole}}},
			})
			token.Header["kid"] = "test-key"
			raw, _ := token.SignedString(otherKey)
			return raw
		}()
		for name, tc := range map[string]struct {
			origin, token string
			status        int
		}{
			"from another page":       {"https://attacker.example", accessToken(nil), 403},
			"from CLIMS's own origin": {origin, accessToken(nil), 403},
			"without a token":         {portalOrigin, "", 401},
			"with a forged token":     {portalOrigin, forged, 401},
			"with an expired token": {portalOrigin, accessToken(func(c jwt.MapClaims) {
				c["exp"] = time.Now().Add(-time.Minute).Unix()
			}), 401},
			"for another audience": {portalOrigin, accessToken(func(c jwt.MapClaims) { c["aud"] = "account" }), 401},
			"from another client":  {portalOrigin, accessToken(func(c jwt.MapClaims) { c["azp"] = "some-other-app" }), 401},
			"an ID token":          {portalOrigin, accessToken(func(c jwt.MapClaims) { c["typ"] = "ID" }), 401},
			"from another issuer":  {portalOrigin, accessToken(func(c jwt.MapClaims) { c["iss"] = "https://idp.example" }), 401},
			"without the access role": {portalOrigin, accessToken(func(c jwt.MapClaims) {
				c["resource_access"] = map[string]any{"clims": map[string]any{"roles": []string{"other_role"}}}
			}), 403},
			"with the role on another client": {portalOrigin, accessToken(func(c jwt.MapClaims) {
				c["resource_access"] = map[string]any{"partners": map[string]any{"roles": []string{accessRole}}}
			}), 403},
		} {
			t.Run(name, func(t *testing.T) {
				signInOn(t, newApp(), tc.origin, tc.token, tc.status)
			})
		}
	})
	t.Run("unlinked user", func(t *testing.T) {
		fixture.user = nil
		signInOn(t, newApp(), portalOrigin, accessToken(nil), 403)
	})
	t.Run("disabled account", func(t *testing.T) {
		disabled := *linked
		disabled.Status = "inactive"
		fixture.user = &disabled
		signInOn(t, newApp(), portalOrigin, accessToken(nil), 403)
	})
	t.Run("off unless enabled", func(t *testing.T) {
		plain, err := NewSSO(context.Background(), issuer, "clims", "client-secret", origin, "test-secret", fixture)
		if err != nil {
			t.Fatal(err)
		}
		app := fiber.New()
		plain.Register(app)
		req := httptest.NewRequest("POST", origin+ssoPath+portalModuleRoute, nil)
		req.Header.Set("Origin", portalOrigin)
		req.Header.Set("Authorization", "Bearer "+accessToken(nil))
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 404 && res.StatusCode != 405 {
			t.Fatalf("the route exists without EnablePortalModule: %d", res.StatusCode)
		}
	})
}
