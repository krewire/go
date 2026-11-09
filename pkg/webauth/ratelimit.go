package webauth

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Rate-limit defaults applied when RateLimitConfig fields are zero.
const (
	DefaultRateLimitWindow     = 15 * time.Minute
	DefaultRateLimitPerIP      = 50
	DefaultRateLimitPerAccount = 10
)

// maxLimiterEntries bounds memory per limiter; expired windows are swept
// when it is reached.
const maxLimiterEntries = 100_000

// RateLimitConfig configures in-memory attempt limiting for the sign-in
// forms. Limits are per process: replicas do not share counters.
//
// Counted per window, separately for each route group:
//   - /login: failed sign-ins per client IP and per e-mail;
//   - /2fa/challenge: wrong codes per client IP and per user;
//   - /forgot-password: every request per client IP and per e-mail;
//   - /reset-password: failed submissions per client IP;
//   - /register: every submission per client IP.
//
// A blocked request gets HTTP 429 with Retry-After and is not processed.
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

func newRateLimits(cfg RateLimitConfig) *rateLimits {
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
	ip := func() *attemptLimiter { return newAttemptLimiter(cfg.PerIP, cfg.Window) }
	acct := func() *attemptLimiter { return newAttemptLimiter(cfg.PerAccount, cfg.Window) }
	return &rateLimits{
		loginIP: ip(), loginAccount: acct(),
		mfaIP: ip(), mfaAccount: acct(),
		resetIP: ip(), resetAccount: acct(),
		registerIP: ip(),
	}
}

// attemptLimiter counts attempts per key in fixed windows. A nil limiter
// never blocks.
type attemptLimiter struct {
	mu      sync.Mutex
	limit   int
	window  time.Duration
	entries map[string]*attemptWindow
	now     func() time.Time
}

type attemptWindow struct {
	start time.Time
	count int
}

func newAttemptLimiter(limit int, window time.Duration) *attemptLimiter {
	return &attemptLimiter{limit: limit, window: window, entries: make(map[string]*attemptWindow), now: time.Now}
}

// blocked reports whether key has used up its attempts, and for how long.
func (l *attemptLimiter) blocked(key string) (bool, time.Duration) {
	if l == nil || key == "" {
		return false, 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	e, ok := l.entries[key]
	if !ok {
		return false, 0
	}
	elapsed := l.now().Sub(e.start)
	if elapsed >= l.window {
		delete(l.entries, key)
		return false, 0
	}
	return e.count >= l.limit, l.window - elapsed
}

// hit counts one attempt for key.
func (l *attemptLimiter) hit(key string) {
	if l == nil || key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	e, ok := l.entries[key]
	if !ok || now.Sub(e.start) >= l.window {
		if len(l.entries) >= maxLimiterEntries {
			for k, v := range l.entries {
				if now.Sub(v.start) >= l.window {
					delete(l.entries, k)
				}
			}
		}
		e = &attemptWindow{start: now}
		l.entries[key] = e
	}
	e.count++
}

// reset forgets key, e.g. after a successful sign-in.
func (l *attemptLimiter) reset(key string) {
	if l == nil || key == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

// anyBlocked checks several (limiter, key) pairs and returns the longest wait.
func anyBlocked(checks ...limitCheck) (bool, time.Duration) {
	var blocked bool
	var wait time.Duration
	for _, c := range checks {
		if b, d := c.limiter.blocked(c.key); b {
			blocked = true
			if d > wait {
				wait = d
			}
		}
	}
	return blocked, wait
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
