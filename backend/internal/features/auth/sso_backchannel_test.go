package auth

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-jose/go-jose/v4"
	"github.com/gofiber/fiber/v3"
	"github.com/golang-jwt/jwt/v5"
)

// backchannelStore records the logouts it is asked for and the sessions still live.
type backchannelStore struct {
	ssoFixture
	mu    sync.Mutex
	err   error
	calls []string // "subject|sid"
}

func (b *backchannelStore) RevokeBackchannelLogout(_ context.Context, _, subject, sid string) (int64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return 0, b.err
	}
	b.calls = append(b.calls, subject+"|"+sid)
	return 1, nil
}

type backchannelHarness struct {
	t      *testing.T
	key    *rsa.PrivateKey
	issuer string
	store  *backchannelStore
	app    *fiber.App
}

func newBackchannelHarness(t *testing.T) *backchannelHarness {
	t.Helper()
	return newBackchannelHarnessWith(t, nil)
}

// newBackchannelHarnessWith runs setup on the SSO before its routes are registered.
func newBackchannelHarnessWith(t *testing.T, setup func(*SSO)) *backchannelHarness {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	h := &backchannelHarness{t: t, key: key, store: &backchannelStore{ssoFixture: ssoFixture{sessions: map[string]string{}}}}
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(map[string]any{
			"issuer": h.issuer, "authorization_endpoint": h.issuer + "/authorize",
			"token_endpoint": h.issuer + "/token", "jwks_uri": h.issuer + "/keys",
			"id_token_signing_alg_values_supported": []string{"RS256"},
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "test-key", Algorithm: "RS256"}}})
	})
	idp := httptest.NewServer(mux)
	t.Cleanup(idp.Close)
	h.issuer = idp.URL
	sso, err := NewSSO(context.Background(), h.issuer, "clims", "client-secret", "https://clims.example.org", "test-secret", h.store)
	if err != nil {
		t.Fatal(err)
	}
	if setup != nil {
		setup(sso)
	}
	h.app = fiber.New()
	sso.Register(h.app)
	return h
}

func (h *backchannelHarness) sign(key *rsa.PrivateKey, claims jwt.MapClaims) string {
	h.t.Helper()
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"], token.Header["typ"] = "test-key", "logout+jwt"
	raw, err := token.SignedString(key)
	if err != nil {
		h.t.Fatal(err)
	}
	return raw
}

// logoutToken is a valid Keycloak logout token for sid, shaped like Keycloak 26's; edit adjusts it.
func (h *backchannelHarness) logoutToken(sid string, edit func(jwt.MapClaims)) string {
	h.t.Helper()
	claims := jwt.MapClaims{
		"iss": h.issuer, "aud": "clims", "sub": "keycloak-user", "sid": sid, "typ": "Logout",
		"iat": time.Now().Unix(), "exp": time.Now().Add(2 * time.Minute).Unix(),
		"jti":    "logout-" + sid + "-" + time.Now().Format(time.RFC3339Nano),
		"events": map[string]any{backchannelEvent: map[string]any{}},
	}
	if edit != nil {
		edit(claims)
	}
	return h.sign(h.key, claims)
}

func (h *backchannelHarness) post(token string) int {
	h.t.Helper()
	req := httptest.NewRequest("POST", "https://clims.example.org"+ssoPath+"/backchannel-logout",
		strings.NewReader(url.Values{"logout_token": {token}}.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := h.app.Test(req)
	if err != nil {
		h.t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode == 200 && res.Header.Get("Cache-Control") != "no-store" {
		h.t.Fatal("back-channel answer is cacheable")
	}
	return res.StatusCode
}

func TestBackchannelLogout(t *testing.T) {
	t.Run("ends the sessions the token names", func(t *testing.T) {
		h := newBackchannelHarness(t)
		if got := h.post(h.logoutToken("kc-1", nil)); got != 200 {
			t.Fatalf("got HTTP %d, want 200", got)
		}
		if got := h.post(h.logoutToken("", func(c jwt.MapClaims) { delete(c, "sid") })); got != 200 {
			t.Fatalf("sub-only: got HTTP %d, want 200", got)
		}
		if got := h.post(h.logoutToken("kc-2", func(c jwt.MapClaims) { delete(c, "sub") })); got != 200 {
			t.Fatalf("sid-only: got HTTP %d, want 200", got)
		}
		want := []string{"keycloak-user|kc-1", "keycloak-user|", "|kc-2"}
		if strings.Join(h.store.calls, ",") != strings.Join(want, ",") {
			t.Fatalf("revoked %v, want %v", h.store.calls, want)
		}
	})

	t.Run("refuses tokens that fail verification", func(t *testing.T) {
		h := newBackchannelHarness(t)
		otherKey, err := rsa.GenerateKey(rand.Reader, 2048)
		if err != nil {
			t.Fatal(err)
		}
		cases := map[string]string{
			"empty":         "",
			"not a JWT":     "junk",
			"wrong key":     h.sign(otherKey, jwt.MapClaims{"iss": h.issuer, "aud": "clims", "sid": "kc-1", "jti": "x", "iat": time.Now().Unix(), "events": map[string]any{backchannelEvent: map[string]any{}}}),
			"other client":  h.logoutToken("kc-1", func(c jwt.MapClaims) { c["aud"] = "poesgo" }),
			"other issuer":  h.logoutToken("kc-1", func(c jwt.MapClaims) { c["iss"] = "https://evil.example.org/realms/MoH" }),
			"no event":      h.logoutToken("kc-1", func(c jwt.MapClaims) { delete(c, "events") }),
			"other event":   h.logoutToken("kc-1", func(c jwt.MapClaims) { c["events"] = map[string]any{"urn:other": map[string]any{}} }),
			"has a nonce":   h.logoutToken("kc-1", func(c jwt.MapClaims) { c["nonce"] = "n" }),
			"no jti":        h.logoutToken("kc-1", func(c jwt.MapClaims) { delete(c, "jti") }),
			"no sub or sid": h.logoutToken("kc-1", func(c jwt.MapClaims) { delete(c, "sub"); delete(c, "sid") }),
			"no iat":        h.logoutToken("kc-1", func(c jwt.MapClaims) { delete(c, "iat") }),
			"issued too long ago": h.logoutToken("kc-1", func(c jwt.MapClaims) {
				c["iat"] = time.Now().Add(-logoutTokenMaxAge - time.Minute).Unix()
			}),
			"issued in the future": h.logoutToken("kc-1", func(c jwt.MapClaims) {
				c["iat"] = time.Now().Add(logoutTokenSkew + time.Minute).Unix()
			}),
		}
		for name, token := range cases {
			if got := h.post(token); got != 400 {
				t.Errorf("%s: got HTTP %d, want 400", name, got)
			}
		}
		if len(h.store.calls) != 0 {
			t.Fatalf("refused tokens still revoked sessions: %v", h.store.calls)
		}
	})

	t.Run("refuses a replayed token", func(t *testing.T) {
		h := newBackchannelHarness(t)
		token := h.logoutToken("kc-1", nil)
		if got := h.post(token); got != 200 {
			t.Fatalf("first: got HTTP %d", got)
		}
		if got := h.post(token); got != 400 {
			t.Fatalf("replay: got HTTP %d, want 400", got)
		}
	})

	t.Run("a failure answers 500 and the token can be retried", func(t *testing.T) {
		h := newBackchannelHarness(t)
		token := h.logoutToken("kc-1", nil)
		h.store.err = errors.New("database down")
		if got := h.post(token); got != 500 {
			t.Fatalf("during outage: got HTTP %d, want 500", got)
		}
		h.store.err = nil
		if got := h.post(token); got != 200 {
			t.Fatalf("retry: got HTTP %d, want 200", got)
		}
	})
}

func TestJTIStoreForgetsExpiredIDs(t *testing.T) {
	now := time.Now()
	j := newJTIStore()
	j.now = func() time.Time { return now }
	if !j.reserve("a", now.Add(time.Minute)) || j.reserve("a", now.Add(time.Minute)) {
		t.Fatal("reserve did not record the id")
	}
	now = now.Add(2 * time.Minute)
	if !j.reserve("b", now.Add(time.Minute)) || len(j.seen) != 1 {
		t.Fatalf("expired ids kept: %v", j.seen)
	}
}

func TestBackchannelLogoutForThePortalModule(t *testing.T) {
	moduleToken := func(h *backchannelHarness) string {
		return h.logoutToken("kc-module", func(c jwt.MapClaims) { c["aud"] = "clims-portal" })
	}
	t.Run("ends the module's sessions when the module is on", func(t *testing.T) {
		h := newBackchannelHarnessWith(t, func(sso *SSO) {
			if err := sso.EnablePortalModule("clims-portal", []string{"https://portal.example.org"}); err != nil {
				t.Fatal(err)
			}
		})
		if got := h.post(moduleToken(h)); got != 200 {
			t.Fatalf("logout for the module's client: %d, want 200", got)
		}
		if got := h.post(h.logoutToken("kc-1", func(c jwt.MapClaims) { c["aud"] = "poesgo" })); got != 400 {
			t.Fatalf("logout for another client: %d, want 400", got)
		}
	})
	t.Run("refuses the module's client when the module is off", func(t *testing.T) {
		h := newBackchannelHarness(t)
		if got := h.post(moduleToken(h)); got != 400 {
			t.Fatalf("logout for the module's client without the module: %d, want 400", got)
		}
	})
}
