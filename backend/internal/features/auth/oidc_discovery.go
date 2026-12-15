package auth

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
)

// How long one discovery attempt may take, and how long to wait between attempts after a failure:
// the wait doubles from discoveryRetryMin up to discoveryRetryMax. Variables so tests can shorten them.
var (
	discoveryAttemptTimeout = 10 * time.Second
	discoveryRetryMin       = 5 * time.Second
	discoveryRetryMax       = 5 * time.Minute
)

// providerSource is Keycloak's OpenID configuration, found without holding up CLIMS's startup.
//
// Portal sign-in and identity sync cannot work until CLIMS has read the realm's discovery document,
// but everything else in CLIMS can. So when Keycloak cannot be reached at startup, CLIMS starts anyway
// and keeps trying in the background; the features that need Keycloak answer "temporarily unavailable"
// until it answers.
type providerSource struct {
	issuer  string
	purpose string
	mu      sync.Mutex
	found   *oidc.Provider
}

// discoverProvider reads the issuer's discovery document within ctx. If that fails, it returns at
// once and keeps retrying in the background until it succeeds. purpose names what waits on it, for
// the logs.
func discoverProvider(ctx context.Context, issuer, purpose string) *providerSource {
	p := &providerSource{issuer: issuer, purpose: purpose}
	provider, err := oidc.NewProvider(ctx, issuer)
	if err == nil {
		p.found = provider
		return p
	}
	slog.Warn("cannot reach the OIDC provider; "+purpose+" is unavailable until it answers, everything else runs",
		"issuer", issuer, "err", err, "retry_in", discoveryRetryMin)
	go p.retry()
	return p
}

func (p *providerSource) retry() {
	for wait := discoveryRetryMin; ; wait = min(wait*2, discoveryRetryMax) {
		time.Sleep(wait)
		ctx, cancel := context.WithTimeout(context.Background(), discoveryAttemptTimeout)
		provider, err := oidc.NewProvider(ctx, p.issuer)
		cancel()
		if err == nil {
			p.mu.Lock()
			p.found = provider
			p.mu.Unlock()
			slog.Info("reached the OIDC provider; "+p.purpose+" is available", "issuer", p.issuer)
			return
		}
		slog.Warn("still cannot reach the OIDC provider; "+p.purpose+" stays unavailable",
			"issuer", p.issuer, "err", err, "retry_in", min(wait*2, discoveryRetryMax))
	}
}

// provider is the discovered provider, or nil while it has not been reached yet.
func (p *providerSource) provider() *oidc.Provider {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.found
}
