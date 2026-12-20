package webauth

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"pkg.krewire.com/go/security/auth/state"
)

// Rate-limit defaults applied when RateLimitConfig fields are zero.
const (
	DefaultRateLimitWindow     = 15 * time.Minute
	DefaultRateLimitPerIP      = 50
	DefaultRateLimitPerAccount = 10
)

// RateLimitConfig configures attempt limiting for the sign-in forms.
// Counters live in Config.StateStore: with the default in-memory store each
// replica counts separately; with a shared store (Redis or SQL) limits
// apply across all replicas.
//
// Counted per window, separately for each route group:
//   - /login: failed sign-ins per client IP and per e-mail;
//   - /2fa/challenge: wrong codes per client IP and per user;
//   - /forgot-password: every request per client IP and per e-mail;
//   - /reset-password: failed submissions per client IP;
//   - /register: every submission per client IP.
//
// A blocked request gets HTTP 429 with Retry-After and is not processed.
// When the state store cannot be reached the forms answer 503 rather
// than run unlimited.
type RateLimitConfig struct {
	// Disabled turns rate limiting off.
	Disabled bool
	// Window is the fixed counting window (default 15 minutes).
	Window time.Duration
	// PerIP caps counted attempts per client IP per window (default 50).
	PerIP int
	// PerAccount caps counted attempts per account per window (default 10).
	PerAccount int
}

type rateLimits struct {
	loginIP, loginAccount *attemptLimiter
	mfaIP, mfaAccount     *attemptLimiter
	resetIP, resetAccount *attemptLimiter
	registerIP            *attemptLimiter
}

func newRateLimits(cfg RateLimitConfig, store state.Counter) *rateLimits {
	if cfg.Disabled {
		return &rateLimits{} // nil limiters never block
	}
	if cfg.Window <= 0 {
		cfg.Window = DefaultRateLimitWindow
	}
	if cfg.PerIP <= 0 {
		cfg.PerIP = DefaultRateLimitPerIP
	}
	if cfg.PerAccount <= 0 {
		cfg.PerAccount = DefaultRateLimitPerAccount
	}
	ip := func(name string) *attemptLimiter { return newAttemptLimiter(store, name, cfg.PerIP, cfg.Window) }
	acct := func(name string) *attemptLimiter { return newAttemptLimiter(store, name, cfg.PerAccount, cfg.Window) }
	return &rateLimits{
		loginIP: ip("login:ip"), loginAccount: acct("login:acct"),
		mfaIP: ip("mfa:ip"), mfaAccount: acct("mfa:acct"),
		resetIP: ip("reset:ip"), resetAccount: acct("reset:acct"),
		registerIP: ip("register:ip"),
	}
}

// attemptLimiter counts attempts per key in fixed windows of a shared
// counter store. A nil limiter never blocks.
type attemptLimiter struct {
	store  state.Counter
	name   string
	limit  int
	window time.Duration
}

func newAttemptLimiter(store state.Counter, name string, limit int, window time.Duration) *attemptLimiter {
	return &attemptLimiter{store: store, name: name, limit: limit, window: window}
}

// storeKey namespaces and hashes key, so e-mail addresses and IPs do not
// appear in the shared store verbatim.
func (l *attemptLimiter) storeKey(key string) string {
	return "rl:" + l.name + ":" + state.HashKey(key)
}

// blocked reports whether key has used up its attempts, and for how long.
func (l *attemptLimiter) blocked(ctx context.Context, key string) (bool, time.Duration, error) {
	if l == nil || key == "" {
		return false, 0, nil
	}
	n, ttl, err := l.store.Count(ctx, l.storeKey(key))
	if err != nil {
		return false, 0, err
	}
	return n >= int64(l.limit), ttl, nil
}

// hit counts one attempt for key. Errors are ignored: the next blocked
// check against the same store reports them.
func (l *attemptLimiter) hit(ctx context.Context, key string) {
	if l == nil || key == "" {
		return
	}
	_, _, _ = l.store.Incr(ctx, l.storeKey(key), l.window)
}

// reset forgets key, e.g. after a successful sign-in.
func (l *attemptLimiter) reset(ctx context.Context, key string) {
	if l == nil || key == "" {
		return
	}
	_ = l.store.Delete(ctx, l.storeKey(key))
}

// anyBlocked checks several (limiter, key) pairs and returns the longest
// wait. A store error is returned so the caller can fail closed.
func anyBlocked(ctx context.Context, checks ...limitCheck) (bool, time.Duration, error) {
	var blocked bool
	var wait time.Duration
	for _, c := range checks {
		b, d, err := c.limiter.blocked(ctx, c.key)
		if err != nil {
			return false, 0, err
		}
		if b {
			blocked = true
			if d > wait {
				wait = d
			}
		}
	}
	return blocked, wait, nil
}

type limitCheck struct {
	limiter *attemptLimiter
	key     string
}

// rateKeyIP returns the client address used as a rate-limit key, without
// the ephemeral source port.
func (h *Handler) rateKeyIP(r *http.Request) string {
	ip := h.clientIP(r)
	if host, _, err := net.SplitHostPort(ip); err == nil {
		return host
	}
	return ip
}

func accountKey(email string) string {
	return strings.ToLower(strings.TrimSpace(email))
}

// tooManyAttemptsMessage is shown on a 429 response.
const tooManyAttemptsMessage = "Terlalu banyak percobaan. Silakan tunggu beberapa menit lalu coba lagi."

func setRetryAfter(w http.ResponseWriter, wait time.Duration) {
	secs := int(wait.Round(time.Second) / time.Second)
	if secs < 1 {
		secs = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(secs))
}

// stateUnavailable answers 503 when the state store fails: the forms never
// run without their attempt limits or one-time checks.
func (h *Handler) stateUnavailable(w http.ResponseWriter, r *http.Request, err error) {
	h.recordAudit(r, "auth.state_store", "failure", "", nil, map[string]any{"error": err.Error()})
	h.logStoreOutage(r, "state store", err)
	w.Header().Set("Retry-After", "30")
	http.Error(w, "Layanan sementara tidak tersedia. Silakan coba lagi.", http.StatusServiceUnavailable)
}

// logStoreOutage tells the operator which store failed and where to look.
func (h *Handler) logStoreOutage(r *http.Request, store string, err error) {
	if h.logger == nil {
		return
	}
	h.logger.Error("authentication request refused: "+store+" unavailable (failing closed)",
		"path", r.URL.Path, "error", err,
		"hint", "check connectivity to the AUTH_STATE_STORE backend (AUTH_REDIS_URL or AUTH_DATABASE_DSN); GET /readyz reports each store")
}
