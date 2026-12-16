package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/gofiber/fiber/v3"
	"github.com/google/uuid"
	"github.com/mohuganda/moh-sso-dashboard/backend/core/appauth/signin"
	platform "github.com/mohuganda/moh-sso-dashboard/backend/core/platform/client"
)

// fakePortal answers the platform API's access check the way the portal does.
type fakePortal struct {
	status  int
	subject string
	roles   []string
	// Recorded from the last request.
	path, authorization string
	calls               int
}

func (p *fakePortal) serve(w http.ResponseWriter, r *http.Request) {
	p.calls++
	p.path, p.authorization = r.URL.Path, r.Header.Get("Authorization")
	w.Header().Set("Content-Type", "application/json")
	if p.status != http.StatusOK {
		w.WriteHeader(p.status)
		json.NewEncoder(w).Encode(map[string]any{
			"success": false, "error": map[string]string{"code": "REFUSED", "message": "refused"},
		})
		return
	}
	json.NewEncoder(w).Encode(map[string]any{"success": true, "data": map[string]any{
		"applicationId": "clims", "subject": p.subject, "roles": p.roles, "permissions": []string{},
	}})
}

// TestPortalSignInChecksCurrentPortalAccess: with PORTAL_ORIGIN set, the callback also asks the
// portal, with the person's own access token, whether they may use CLIMS now. A portal refusal, a
// different subject, a missing access role or an unreachable portal all refuse the sign-in and
// leave no session.
func TestPortalSignInChecksCurrentPortalAccess(t *testing.T) {
	const origin = "https://clims.example.org"
	idp := newTestIdP(t)
	repo := newFakeAccounts()
	linked := uuid.NewString()
	repo.add(linked, "active", "DCFP")
	repo.links["linked"] = linked

	portal := &fakePortal{}
	server := httptest.NewServer(http.HandlerFunc(portal.serve))
	t.Cleanup(server.Close)
	client, err := platform.New(platform.Config{PortalURL: server.URL, Timeout: 2 * time.Second, MaxAttempts: 1})
	if err != nil {
		t.Fatal(err)
	}

	sso, err := NewSSO(context.Background(), idp.issuer, "clims", "client-secret", origin, syncSecret, repo)
	if err != nil {
		t.Fatal(err)
	}
	sso.UsePortalAccess(client)
	app := fiber.New()
	sso.Register(app)
	idp.redirect = origin + ssoPath + "/callback"

	send := func(req *http.Request) *http.Response {
		t.Helper()
		res, err := app.Test(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { res.Body.Close() })
		return res
	}
	signIn := func(t *testing.T) (location string, handedOff bool) {
		t.Helper()
		start := send(httptest.NewRequest("GET", origin+ssoPath+"/start", nil))
		loc, err := start.Location()
		if err != nil {
			t.Fatal(err)
		}
		if scopes := strings.Fields(loc.Query().Get("scope")); !containsAll(scopes, "openid", signin.PortalScope) {
			t.Fatalf("authorization request scopes %v, want openid and %s", scopes, signin.PortalScope)
		}
		idp.nonce, idp.challenge = loc.Query().Get("nonce"), loc.Query().Get("code_challenge")
		req := httptest.NewRequest("GET", origin+ssoPath+"/callback?code=c&state="+url.QueryEscape(loc.Query().Get("state")), nil)
		for _, c := range start.Cookies() {
			if c.Name == flowCookie {
				req.AddCookie(c)
			}
		}
		res := send(req)
		for _, c := range res.Cookies() {
			handedOff = handedOff || (c.Name == handoffCookie && c.Value != "")
		}
		return res.Header.Get("Location"), handedOff
	}
	reset := func() {
		idp.subject, idp.roles, idp.editIDToken, idp.signingKey = "linked", []string{accessRole}, nil, nil
		portal.status, portal.subject, portal.roles = http.StatusOK, "linked", []string{accessRole}
	}

	t.Run("allowed by the portal signs in with the person's token", func(t *testing.T) {
		reset()
		before := len(repo.sessions)
		location, handedOff := signIn(t)
		if location != origin+completePath || !handedOff || len(repo.sessions) != before+1 {
			t.Fatalf("redirected to %q (handoff %v); want a completed sign-in", location, handedOff)
		}
		if portal.path != "/api/v1/platform/applications/clims/access" {
			t.Errorf("portal asked about %q, want the clims access check", portal.path)
		}
		// The test IdP issues the access token "test"; it, not a machine token, goes to the portal.
		if portal.authorization != "Bearer test" {
			t.Errorf("portal received %q, want the person's access token", portal.authorization)
		}
	})

	for _, tc := range []struct {
		name, reason string
		setup        func()
	}{
		{name: "portal refuses access", reason: "denied", setup: func() { portal.status = http.StatusForbidden }},
		{name: "portal rejects the token", reason: "denied", setup: func() { portal.status = http.StatusUnauthorized }},
		{name: "portal answers for another person", reason: "denied", setup: func() { portal.subject = "someone-else" }},
		{name: "portal no longer grants the access role", reason: "denied", setup: func() { portal.roles = []string{"poes_access"} }},
		{name: "portal unavailable", reason: "failed", setup: func() { portal.status = http.StatusServiceUnavailable }},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			reset()
			tc.setup()
			before := len(repo.sessions)
			location, handedOff := signIn(t)
			if location != origin+signInPath+"?sso_error="+tc.reason {
				t.Fatalf("redirected to %q, want refusal %q", location, tc.reason)
			}
			if handedOff || len(repo.sessions) != before {
				t.Fatal("a refused sign-in created a session")
			}
		})
	}

	t.Run("the ID token's role is still required", func(t *testing.T) {
		reset()
		idp.roles = []string{"poes_access"}
		calls := portal.calls
		if location, _ := signIn(t); location != origin+signInPath+"?sso_error=denied" {
			t.Fatalf("redirected to %q, want the denied refusal", location)
		}
		if portal.calls != calls {
			t.Error("the portal was asked although the ID token already refused the sign-in")
		}
	})
}

func containsAll(values []string, want ...string) bool {
	for _, w := range want {
		found := false
		for _, v := range values {
			found = found || v == w
		}
		if !found {
			return false
		}
	}
	return true
}
