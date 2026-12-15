package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
)

var fastRetries sync.Once

// fastDiscoveryRetries shortens the background retries for the whole test binary. It is set once and
// never restored, so a retry goroutine still running never races with a write.
func fastDiscoveryRetries() {
	fastRetries.Do(func() {
		discoveryAttemptTimeout = 2 * time.Second
		discoveryRetryMin = 10 * time.Millisecond
		discoveryRetryMax = 50 * time.Millisecond
	})
}

// eventually retries check until it passes or a few seconds have gone by.
func eventually(t *testing.T, what string, check func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if check() {
			return
		}
	}
	t.Fatalf("%s did not happen", what)
}

func send(t *testing.T, app *fiber.App, req *http.Request) *http.Response {
	t.Helper()
	res, err := app.Test(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	return res
}

// Identity sync must not keep CLIMS from starting when Keycloak can't be reached: its routes answer
// 503 until a background retry reaches Keycloak, then work as usual.
func TestIdentitySyncStartsWhileKeycloakIsDown(t *testing.T) {
	fastDiscoveryRetries()
	idp := newTestIdP(t)
	idp.down.Store(true)
	app := fiber.New()
	repo := newFakeAccounts()
	if err := RegisterIdentitySync(context.Background(), app, repo, IdentitySyncConfig{
		Issuer: idp.issuer, ServiceClient: syncClient,
	}); err != nil {
		t.Fatalf("Keycloak being unreachable stopped identity sync from starting: %v", err)
	}
	h := &syncHarness{t: t, app: app, idp: idp, repo: repo, token: idp.serviceToken(t, nil)}

	h.do("GET", "/", "", "", 401) // no token is still refused first
	req := httptest.NewRequest("GET", "https://clims.example.org"+identitySyncPath+"/", nil)
	req.Header.Set("Authorization", "Bearer "+h.token)
	if res := send(t, app, req); res.StatusCode != 503 || res.Header.Get("Retry-After") == "" {
		t.Fatalf("while Keycloak is down: %d, Retry-After %q; want 503 with Retry-After", res.StatusCode, res.Header.Get("Retry-After"))
	}

	idp.down.Store(false)
	eventually(t, "identity sync answering once Keycloak is back", func() bool {
		req := httptest.NewRequest("GET", "https://clims.example.org"+identitySyncPath+"/", nil)
		req.Header.Set("Authorization", "Bearer "+h.token)
		return send(t, app, req).StatusCode == 200
	})
	h.do("GET", "/", idp.serviceToken(t, func(c jwt.MapClaims) { c["azp"] = "someone-else" }), "", 403)
}

// Portal sign-in must not keep CLIMS from starting when Keycloak can't be reached: the browser routes
// send people to the sign-in page (sso_error=failed), the others answer 503, and everything works once
// a background retry reaches Keycloak, the portal module included.
func TestPortalSignInStartsWhileKeycloakIsDown(t *testing.T) {
	fastDiscoveryRetries()
	const origin = "https://clims.example.org"
	idp := newTestIdP(t)
	idp.down.Store(true)
	sso, err := NewSSO(context.Background(), idp.issuer, "clims", "client-secret", origin, syncSecret, newFakeAccounts())
	if err != nil {
		t.Fatalf("Keycloak being unreachable stopped portal sign-in from starting: %v", err)
	}
	if err := sso.EnablePortalModule("clims-portal", []string{"https://portal.example.org"}); err != nil {
		t.Fatal(err)
	}
	app := fiber.New()
	sso.Register(app)

	start := func() *http.Response {
		return send(t, app, httptest.NewRequest("GET", origin+ssoPath+"/start", nil))
	}
	if loc := start().Header.Get("Location"); loc != origin+signInPath+"?sso_error=failed" {
		t.Fatalf("start while Keycloak is down redirected to %q", loc)
	}
	for _, route := range []string{"/exchange", portalModuleRoute} {
		req := httptest.NewRequest("POST", origin+ssoPath+route, nil)
		req.Header.Set("Origin", "https://portal.example.org")
		if res := send(t, app, req); res.StatusCode != 503 || res.Header.Get("Retry-After") == "" {
			t.Fatalf("%s while Keycloak is down: %d, Retry-After %q; want 503 with Retry-After", route, res.StatusCode, res.Header.Get("Retry-After"))
		}
	}

	idp.down.Store(false)
	eventually(t, "sign-in starting at Keycloak once it is back", func() bool {
		return strings.HasPrefix(start().Header.Get("Location"), idp.issuer+"/authorize?")
	})
	// The module's verifier is set up too: a request without a token now reaches its own checks.
	req := httptest.NewRequest("POST", origin+ssoPath+portalModuleRoute, nil)
	req.Header.Set("Origin", "https://portal.example.org")
	if res := send(t, app, req); res.StatusCode != 401 {
		t.Fatalf("module sign-in without a token once Keycloak is back: %d, want 401", res.StatusCode)
	}
}
