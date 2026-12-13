package config

import (
	"cmp"
	"fmt"
	"net"
	"net/url"
	"strings"

	"github.com/spf13/viper"
)

type Config struct {
	// AppEnv names the deployment: development, test or production. Unset means production.
	AppEnv    string `mapstructure:"APP_ENV"`
	Port      string `mapstructure:"PORT"`
	DBHost    string `mapstructure:"DB_HOST"`
	DBPort    string `mapstructure:"DB_PORT"`
	DBUser    string `mapstructure:"DB_USER"`
	DBPass    string `mapstructure:"DB_PASSWORD"`
	DBName    string `mapstructure:"DB_NAME"`
	DBSSLMode string `mapstructure:"DB_SSLMODE"`
	JWTSecret string `mapstructure:"JWT_SECRET"`
	// Portal sign-in through Keycloak. Leave OIDC_CLIENT_ID empty to turn it off.
	OIDCIssuer       string `mapstructure:"OIDC_ISSUER"`
	OIDCClientID     string `mapstructure:"OIDC_CLIENT_ID"`
	OIDCClientSecret string `mapstructure:"OIDC_CLIENT_SECRET"`
	OIDCPublicOrigin string `mapstructure:"OIDC_PUBLIC_ORIGIN"`
	// The CLIMS module hosted inside the Integrated Health Portal. OIDC_PORTAL_CLIENT_ID is the public
	// Keycloak client the module signs in with (such as clims-portal); OIDC_PORTAL_ORIGINS lists the
	// portal origins it runs on, comma-separated, and defaults to PORTAL_ORIGIN. Leave the client empty
	// to turn the module's sign-in off.
	OIDCPortalClientID       string   `mapstructure:"OIDC_PORTAL_CLIENT_ID"`
	OIDCPortalOriginsSetting string   `mapstructure:"OIDC_PORTAL_ORIGINS"`
	OIDCPortalOrigins        []string `mapstructure:"-"`
	// PortalOrigin is PORTAL_ORIGIN: the portal's origin (scheme and host, no path), for example
	// https://portals.health.go.ug. When set, portal sign-in also asks the portal's platform API
	// whether the person may use CLIMS right now. Leave empty to rely on the ID token's role alone.
	PortalOrigin string `mapstructure:"PORTAL_ORIGIN"`
	// The dashboard's reconciler client. Leave empty to turn identity sync off.
	IdentitySyncClientID string `mapstructure:"IDENTITY_SYNC_CLIENT_ID"`
	// "1" adds the identity-sync session probe for the conformance suite. It needs APP_ENV development
	// or test; see IdentitySyncProbe.
	IdentitySyncTestProbe string `mapstructure:"IDENTITY_SYNC_TEST_PROBE"`
	// TrustedProxiesSetting is TRUSTED_PROXIES: comma-separated IPs or CIDR ranges allowed to
	// report the client address. Empty trusts private networks, where nginx reaches the API.
	TrustedProxiesSetting string `mapstructure:"TRUSTED_PROXIES"`
	// FirebaseCredentialsJSON is FIREBASE_CREDENTIALS_JSON: a Firebase service account key, as JSON
	// or base64-encoded JSON, for push to the field app. FirebaseCredentialsFile
	// (FIREBASE_CREDENTIALS_FILE) names a key file instead, for running outside Docker. Both are
	// optional: without them the field app gets no pushes, and the inbox works as before.
	FirebaseCredentialsJSON string `mapstructure:"FIREBASE_CREDENTIALS_JSON"`
	FirebaseCredentialsFile string `mapstructure:"FIREBASE_CREDENTIALS_FILE"`
	// TrustedProxies is TrustedProxiesSetting parsed and validated.
	TrustedProxies []string `mapstructure:"-"`
}

func LoadConfig() (cfg Config, err error) {
	v := viper.New()
	v.SetDefault("PORT", "8080")
	v.SetDefault("DB_PORT", "5432")
	v.SetDefault("DB_HOST", "localhost")
	v.SetDefault("DB_SSLMODE", "disable")
	// Binding includes environment-only keys in Unmarshal.
	for _, key := range []string{"APP_ENV", "PORT", "DB_HOST", "DB_PORT", "DB_USER", "DB_PASSWORD", "DB_NAME", "DB_SSLMODE", "JWT_SECRET",
		"TRUSTED_PROXIES", "OIDC_ISSUER", "OIDC_CLIENT_ID", "OIDC_CLIENT_SECRET", "OIDC_PUBLIC_ORIGIN", "OIDC_PORTAL_CLIENT_ID", "OIDC_PORTAL_ORIGINS", "PORTAL_ORIGIN", "IDENTITY_SYNC_CLIENT_ID", "IDENTITY_SYNC_TEST_PROBE",
		"FIREBASE_CREDENTIALS_JSON", "FIREBASE_CREDENTIALS_FILE"} {
		if err := v.BindEnv(key); err != nil {
			return cfg, err
		}
	}
	if err = v.Unmarshal(&cfg); err != nil {
		return cfg, err
	}
	for _, setting := range []struct{ name, value string }{
		{"DB_USER", cfg.DBUser}, {"DB_PASSWORD", cfg.DBPass}, {"DB_NAME", cfg.DBName}, {"JWT_SECRET", cfg.JWTSecret},
	} {
		if setting.value == "" {
			return cfg, fmt.Errorf("%s is required", setting.name)
		}
	}
	if cfg.TrustedProxies, err = parseTrustedProxies(cfg.TrustedProxiesSetting); err != nil {
		return cfg, err
	}
	if cfg.OIDCPortalOrigins, err = parsePortalOrigins(cfg.OIDCPortalClientID, cmp.Or(cfg.OIDCPortalOriginsSetting, cfg.PortalOrigin)); err != nil {
		return cfg, err
	}
	return cfg, nil
}

// parsePortalOrigins splits OIDC_PORTAL_ORIGINS (or PORTAL_ORIGIN when that is empty). Each entry is a scheme and host only, HTTPS except
// on the local machine, and at least one is needed when the portal module's sign-in is on.
func parsePortalOrigins(clientID, setting string) ([]string, error) {
	var origins []string
	for _, entry := range strings.Split(setting, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		u, err := url.Parse(entry)
		local := u != nil && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")
		if err != nil || u.Host == "" || entry != u.Scheme+"://"+u.Host || (u.Scheme != "https" && !(u.Scheme == "http" && local)) {
			return nil, fmt.Errorf("OIDC_PORTAL_ORIGINS: %q must be a scheme and host only, such as https://portal.health.go.ug", entry)
		}
		origins = append(origins, entry)
	}
	if clientID != "" && len(origins) == 0 {
		return nil, fmt.Errorf("OIDC_PORTAL_ORIGINS or PORTAL_ORIGIN is required when OIDC_PORTAL_CLIENT_ID is set")
	}
	return origins, nil
}

// parseTrustedProxies splits TRUSTED_PROXIES and rejects anything that is not an IP or CIDR,
// so a typo fails at startup instead of trusting the wrong addresses.
func parseTrustedProxies(setting string) ([]string, error) {
	var proxies []string
	for _, entry := range strings.Split(setting, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		if net.ParseIP(entry) == nil {
			if _, _, err := net.ParseCIDR(entry); err != nil {
				return nil, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP address or CIDR range", entry)
			}
		}
		proxies = append(proxies, entry)
	}
	return proxies, nil
}

func (cfg *Config) DSN() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(cfg.DBUser, cfg.DBPass),
		Host:   net.JoinHostPort(cfg.DBHost, cfg.DBPort),
		Path:   "/" + cfg.DBName,
	}
	query := url.Values{"sslmode": {cfg.DBSSLMode}}
	u.RawQuery = query.Encode()
	return u.String()
}

// IdentitySyncProbe decides whether the identity-sync test session probe is on. appEnv and probe are
// the APP_ENV and IDENTITY_SYNC_TEST_PROBE values. The probe is on only with IDENTITY_SYNC_TEST_PROBE=1
// and APP_ENV set exactly to development or test. Any other non-empty probe value, or the probe in
// production (including an unset APP_ENV), is a configuration error, so the server refuses to start.
func IdentitySyncProbe(appEnv, probe string) (bool, error) {
	if probe == "" {
		return false, nil
	}
	if probe != "1" {
		return false, fmt.Errorf("IDENTITY_SYNC_TEST_PROBE must be unset or 1")
	}
	if appEnv != "development" && appEnv != "test" {
		return false, fmt.Errorf("IDENTITY_SYNC_TEST_PROBE=1 requires APP_ENV to be development or test; it must never be set in production")
	}
	return true, nil
}
