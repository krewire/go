package main

import (
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/krewire/services/auth/middleware"
	"github.com/krewire/services/auth/state"
	"github.com/krewire/services/auth/webauth"
)

const (
	// DefaultServerPort is the default HTTP listen port for the identity daemon.
	DefaultServerPort = "8088"

	// DefaultBrandName is the default brand label displayed across web flows.
	DefaultBrandName = "Krewire ID"

	// DefaultTenantID is the default workspace tenant identifier.
	DefaultTenantID = "default"

	// DefaultDatabaseDriver is the fallback SQL engine for persistence.
	DefaultDatabaseDriver = "sqlite"

	// DefaultSessionCookieName is the cookie identifier storing the auth token.
	DefaultSessionCookieName = "krewire_session"

	// DefaultSessionDuration is the validity window for newly issued sessions.
	DefaultSessionDuration = 14 * 24 * time.Hour

	// DefaultLoginRedirect is the landing route following successful
	// authentication without return_to: the signed-in account page.
	DefaultLoginRedirect = "/account"

	// DefaultReadTimeout is the maximum duration for reading the entire request.
	DefaultReadTimeout = 15 * time.Second

	// DefaultWriteTimeout is the maximum duration before timing out writes of the response.
	DefaultWriteTimeout = 30 * time.Second

	// DefaultIdleTimeout is the maximum amount of time to wait for the next request.
	DefaultIdleTimeout = 60 * time.Second

	// DefaultShutdownTimeout is the maximum time allowed for in-flight requests to complete.
	DefaultShutdownTimeout = 5 * time.Second

	// DefaultMigrationTimeout is the maximum duration allocated for SQL schema migration.
	DefaultMigrationTimeout = 10 * time.Second
)

// Logger is the minimal logging interface required by the app.
type Logger interface {
	Info(msg string, args ...any)
	Warn(msg string, args ...any)
	Error(msg string, args ...any)
	Debug(msg string, args ...any)
}

// Config holds runtime configuration settings.
type Config struct {
	Port               string
	Brand              string
	DefaultTenant      string
	Driver             string
	DSN                string
	MFAKey             []byte
	TLSCert            string
	TLSKey             string
	TrustProxy         bool
	TrustedProxies     []string
	TrustedProxyRanges []*net.IPNet
	PublicURL          string
	CookieDomain       string
	ClearCookieDomains []string
	ReturnToHosts      []string
	AllowSignup        bool
	SignupRoles        []string
	RateLimit          webauth.RateLimitConfig
	AdminEmail         string
	AdminPassword      string
	AdminName          string
	SMTPHost           string
	SMTPPort           string
	SMTPUser           string
	SMTPPassword       string
	SMTPFrom           string
	// StateStore (AUTH_STATE_STORE) selects where rate-limit counters, 2FA
	// challenges and reset tokens live: "memory", "sql" or "redis". Empty
	// follows the session store: "sql" with AUTH_DATABASE_DSN, else
	// "memory".
	StateStore string
	// RedisURL (AUTH_REDIS_URL) is the Redis server for StateStore=redis.
	RedisURL string
	// AuditKey (AUTH_AUDIT_HMAC_KEY) keys the audit hash chain with
	// HMAC-SHA256; nil chains with plain SHA-256.
	AuditKey []byte
	// RequireDurable (AUTH_REQUIRE_DURABLE_STATE) refuses to start in
	// development mode, i.e. when any security-critical state would live
	// only in process memory.
	RequireDurable bool
}

// Persistence modes reported at startup and by /readyz.
const (
	// ModeDurable keeps users, sessions, one-time tokens, the audit ledger
	// and rate-limit/2FA state in shared, persistent stores.
	ModeDurable = "durable"
	// ModeDevelopment keeps some security-critical state in process memory:
	// it is lost on restart and not shared between replicas. Use it for
	// development and single-process deployments only.
	ModeDevelopment = "development"
)

// PersistenceMode classifies the configuration: ModeDurable only when the
// identity database is configured and the state store is not memory.
func (c *Config) PersistenceMode() string {
	if c.DSN != "" && c.StateStore != "memory" {
		return ModeDurable
	}
	return ModeDevelopment
}

// HasTLS reports whether TLS certificate and private key are both configured.
func (c *Config) HasTLS() bool { return c.TLSCert != "" && c.TLSKey != "" }

// LoadConfig resolves settings from the environment.
func LoadConfig(logger Logger) (*Config, error) {
	c := &Config{
		Port:          EnvOr("PORT", DefaultServerPort),
		Brand:         EnvOr("AUTH_BRAND", DefaultBrandName),
		DefaultTenant: EnvOr("DEFAULT_TENANT", DefaultTenantID),
		Driver:        EnvOr("AUTH_DATABASE_DRIVER", DefaultDatabaseDriver),
		DSN:           strings.TrimSpace(os.Getenv("AUTH_DATABASE_DSN")),
		TLSCert:       os.Getenv("AUTH_TLS_CERT"),
		TLSKey:        os.Getenv("AUTH_TLS_KEY"),
		TrustProxy:    EnvFlag("AUTH_TRUST_PROXY"),
		PublicURL:     strings.TrimSuffix(strings.TrimRight(os.Getenv("AUTH_PUBLIC_URL"), " "), "/"),
		CookieDomain:  strings.TrimSpace(os.Getenv("AUTH_COOKIE_DOMAIN")),
	}

	trustedProxiesRaw := strings.TrimSpace(os.Getenv("AUTH_TRUSTED_PROXIES"))
	if trustedProxiesRaw != "" {
		c.TrustedProxies = SplitList(trustedProxiesRaw)
		ranges, err := middleware.ParseCIDRs(c.TrustedProxies...)
		if err != nil {
			return nil, fmt.Errorf("AUTH_TRUSTED_PROXIES: %w", err)
		}
		c.TrustedProxyRanges = ranges
		c.TrustProxy = true
	} else if c.TrustProxy {
		c.TrustedProxyRanges = middleware.DefaultPrivateNetworks()
		if logger != nil {
			logger.Warn("AUTH_TRUST_PROXY is enabled without explicit AUTH_TRUSTED_PROXIES; defaulting to private and loopback networks")
		}
	}
	if raw, ok := os.LookupEnv("AUTH_TRUST_PROXY"); ok {
		switch strings.ToLower(strings.TrimSpace(raw)) {
		case "0", "false", "no", "off":
			c.TrustProxy = false
			c.TrustedProxyRanges = nil
		}
	}

	if err := ValidateCookieDomain(c.CookieDomain); err != nil {
		return nil, err
	}
	for _, d := range SplitList(os.Getenv("AUTH_COOKIE_CLEAR_DOMAINS")) {
		if err := ValidateCookieDomain(d); err != nil {
			return nil, fmt.Errorf("AUTH_COOKIE_CLEAR_DOMAINS: %w", err)
		}
		c.ClearCookieDomains = append(c.ClearCookieDomains, d)
	}
	if c.CookieDomain != "" && logger != nil {
		logger.Warn("session cookie shared with every host under AUTH_COOKIE_DOMAIN; those hosts receive raw session tokens",
			"domain", c.CookieDomain)
	}

	if raw := strings.TrimSpace(os.Getenv("AUTH_MFA_ENCRYPTION_KEY")); raw != "" {
		key, err := DecodeKey(raw)
		if err != nil {
			return nil, fmt.Errorf("AUTH_MFA_ENCRYPTION_KEY: %w", err)
		}
		c.MFAKey = key
	}

	c.AllowSignup = true
	switch strings.ToLower(strings.TrimSpace(os.Getenv("AUTH_ALLOW_SIGNUP"))) {
	case "", "1", "true", "yes", "on":
	case "0", "false", "no", "off":
		c.AllowSignup = false
	default:
		return nil, fmt.Errorf("AUTH_ALLOW_SIGNUP: expected true or false, got %q", os.Getenv("AUTH_ALLOW_SIGNUP"))
	}

	c.SignupRoles = []string{"developer"}
	if raw, ok := os.LookupEnv("AUTH_SIGNUP_ROLES"); ok {
		c.SignupRoles = SplitList(raw)
		if c.SignupRoles == nil {
			c.SignupRoles = []string{}
		}
	}

	c.ReturnToHosts = SplitList(os.Getenv("AUTH_RETURN_TO_HOSTS"))
	for _, host := range c.ReturnToHosts {
		if strings.ContainsAny(host, "/:@") {
			return nil, fmt.Errorf("AUTH_RETURN_TO_HOSTS: %q must be a bare hostname", host)
		}
	}

	c.StateStore = strings.ToLower(strings.TrimSpace(os.Getenv("AUTH_STATE_STORE")))
	c.RedisURL = strings.TrimSpace(os.Getenv("AUTH_REDIS_URL"))
	switch c.StateStore {
	case "":
		c.StateStore = "memory"
		if c.DSN != "" {
			c.StateStore = "sql"
		}
	case "memory":
	case "sql":
		if c.DSN == "" {
			return nil, fmt.Errorf("AUTH_STATE_STORE=sql requires AUTH_DATABASE_DSN")
		}
	case "redis":
		if c.RedisURL == "" {
			return nil, fmt.Errorf("AUTH_STATE_STORE=redis requires AUTH_REDIS_URL")
		}
		if _, err := state.ParseRedisURL(c.RedisURL); err != nil {
			return nil, fmt.Errorf("AUTH_REDIS_URL: %w", err)
		}
	default:
		return nil, fmt.Errorf("AUTH_STATE_STORE: expected memory, sql or redis, got %q", os.Getenv("AUTH_STATE_STORE"))
	}

	if raw := strings.TrimSpace(os.Getenv("AUTH_AUDIT_HMAC_KEY")); raw != "" {
		key, err := DecodeKey(raw)
		if err != nil {
			return nil, fmt.Errorf("AUTH_AUDIT_HMAC_KEY: %w", err)
		}
		c.AuditKey = key
	}
	c.RequireDurable = EnvFlag("AUTH_REQUIRE_DURABLE_STATE")
	if c.RequireDurable && c.PersistenceMode() != ModeDurable {
		return nil, fmt.Errorf("AUTH_REQUIRE_DURABLE_STATE is set but security-critical state would be kept in process memory: " +
			"set AUTH_DATABASE_DSN and AUTH_STATE_STORE=sql or redis")
	}

	rl, err := LoadRateLimit()
	if err != nil {
		return nil, err
	}
	c.RateLimit = rl
	if rl.Disabled && logger != nil {
		logger.Warn("rate limiting disabled (AUTH_RATE_LIMIT=off)")
	}

	c.AdminEmail = EnvOr("AUTH_ADMIN_EMAIL", os.Getenv("AUTH_INITIAL_ADMIN_EMAIL"))
	c.AdminPassword = EnvOr("AUTH_ADMIN_PASSWORD", os.Getenv("AUTH_INITIAL_ADMIN_PASSWORD"))
	c.AdminName = EnvOr("AUTH_ADMIN_NAME", os.Getenv("AUTH_INITIAL_ADMIN_NAME"))

	c.SMTPHost = strings.TrimSpace(os.Getenv("AUTH_SMTP_HOST"))
	c.SMTPPort = EnvOr("AUTH_SMTP_PORT", "587")
	c.SMTPUser = strings.TrimSpace(os.Getenv("AUTH_SMTP_USER"))
	c.SMTPPassword = os.Getenv("AUTH_SMTP_PASSWORD")
	c.SMTPFrom = EnvOr("AUTH_SMTP_FROM", c.AdminEmail)

	if (c.TLSCert == "") != (c.TLSKey == "") {
		return nil, fmt.Errorf("AUTH_TLS_CERT and AUTH_TLS_KEY must be set together")
	}
	if c.HasTLS() && c.TrustProxy && logger != nil {
		logger.Warn("behind a reverse proxy; AUTH_TLS_CERT is ignored when traffic is terminated upstream")
	}
	return c, nil
}

// DecodeKey parses a 32-byte key given as hex or base64.
func DecodeKey(raw string) ([]byte, error) {
	if b, err := hex.DecodeString(raw); err == nil && len(b) == 32 {
		return b, nil
	}
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		if b, err := enc.DecodeString(raw); err == nil && len(b) == 32 {
			return b, nil
		}
	}
	return nil, fmt.Errorf("expected 32 bytes encoded as hex or base64 (e.g. openssl rand -base64 32)")
}

// LoadRateLimit parses rate limit configuration from environment.
func LoadRateLimit() (webauth.RateLimitConfig, error) {
	var rl webauth.RateLimitConfig
	switch strings.ToLower(strings.TrimSpace(os.Getenv("AUTH_RATE_LIMIT"))) {
	case "off", "false", "0", "no":
		rl.Disabled = true
	}
	if v := strings.TrimSpace(os.Getenv("AUTH_RATE_LIMIT_WINDOW")); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil || d <= 0 {
			return rl, fmt.Errorf("AUTH_RATE_LIMIT_WINDOW: invalid duration %q", v)
		}
		rl.Window = d
	}
	for key, dst := range map[string]*int{"AUTH_RATE_LIMIT_PER_IP": &rl.PerIP, "AUTH_RATE_LIMIT_PER_ACCOUNT": &rl.PerAccount} {
		if v := strings.TrimSpace(os.Getenv(key)); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 {
				return rl, fmt.Errorf("%s: expected a positive integer, got %q", key, v)
			}
			*dst = n
		}
	}
	return rl, nil
}

// ValidateCookieDomain checks cookie domain validity.
func ValidateCookieDomain(domain string) error {
	if domain == "" {
		return nil
	}
	name := strings.TrimPrefix(domain, ".")
	if name == "" || strings.ContainsAny(name, "/:@ \t") || !strings.Contains(name, ".") && name != "localhost" {
		return fmt.Errorf("invalid cookie domain %q: use a bare domain such as .example.com, or leave empty for a host-only cookie", domain)
	}
	return nil
}

// SplitList parses a comma-separated list.
func SplitList(raw string) []string {
	var out []string
	for _, part := range strings.Split(raw, ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}

// EnvOr returns an environment variable or fallback.
func EnvOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

// EnvFlag checks boolean-style flags.
func EnvFlag(keys ...string) bool {
	for _, key := range keys {
		switch strings.ToLower(strings.TrimSpace(os.Getenv(key))) {
		case "1", "true", "yes", "on":
			return true
		}
	}
	return false
}
