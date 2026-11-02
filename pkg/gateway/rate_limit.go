package gateway

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// RateLimiterOptions configures a RateLimiter instance.
type RateLimiterOptions struct {
	Rate           float64
	Burst          float64
	Store          RateLimitStore
	TrustedProxies []string
	Timeout        time.Duration
}

// RateLimiter enforces edge rate limiting with pluggable storage and graceful fallback.
type RateLimiter struct {
	mu             sync.RWMutex
	rate           float64
	burst          float64
	store          RateLimitStore
	fallback       *MemoryRateLimitStore
	trustedProxies []string
	timeout        time.Duration
}

// NewRateLimiter creates a new rate limiter with default in-memory store.
// rate: requests per second allowed
// burst: maximum burst capacity
func NewRateLimiter(rate, burst float64) *RateLimiter {
	return NewRateLimiterWithOptions(RateLimiterOptions{
		Rate:  rate,
		Burst: burst,
	})
}

// NewRateLimiterWithOptions creates a new rate limiter with configurable backend storage and options.
func NewRateLimiterWithOptions(opts RateLimiterOptions) *RateLimiter {
	rate := opts.Rate
	if rate <= 0 {
		rate = DefaultRate
	}
	burst := opts.Burst
	if burst <= 0 {
		burst = DefaultBurst
	}

	trusted := opts.TrustedProxies
	if len(trusted) == 0 {
		trusted = DefaultTrustedProxies
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = DefaultEvaluationTimeout
	}

	fallback := NewMemoryRateLimitStore()
	store := opts.Store
	if store == nil {
		store = fallback
	}

	return &RateLimiter{
		rate:           rate,
		burst:          burst,
		store:          store,
		fallback:       fallback,
		trustedProxies: trusted,
		timeout:        timeout,
	}
}

// DefaultTrustedProxies contains loopback CIDRs trusted by default.
var DefaultTrustedProxies = []string{
	"127.0.0.1/32",
	"::1/128",
}

func parseCIDRs(cidrs []string) []*net.IPNet {
	var nets []*net.IPNet
	for _, c := range cidrs {
		c = strings.TrimSpace(c)
		if c == "" {
			continue
		}
		if !strings.Contains(c, "/") {
			if strings.Contains(c, ":") {
				c += "/128"
			} else {
				c += "/32"
			}
		}
		_, ipNet, err := net.ParseCIDR(c)
		if err == nil && ipNet != nil {
			nets = append(nets, ipNet)
		}
	}
	return nets
}

func isIPTrusted(ipStr string, trusted []*net.IPNet) bool {
	ip := net.ParseIP(ipStr)
	if ip == nil {
		return false
	}
	for _, n := range trusted {
		if n.Contains(ip) {
			return true
		}
	}
	return false
}

// ExtractClientIP extracts the validated client IP address considering trusted proxies.
func ExtractClientIP(r *http.Request, trustedCIDRs ...string) string {
	remoteHost, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		remoteHost = r.RemoteAddr
	}
	remoteHost = strings.TrimSpace(remoteHost)

	var trustedNets []*net.IPNet
	if len(trustedCIDRs) > 0 {
		trustedNets = parseCIDRs(trustedCIDRs)
	} else {
		trustedNets = parseCIDRs(DefaultTrustedProxies)
	}

	// If the immediate remote peer is not a trusted proxy, ignore X-Forwarded-For entirely
	if !isIPTrusted(remoteHost, trustedNets) {
		return remoteHost
	}

	// Immediate peer is trusted. Traverse X-Forwarded-For right-to-left skipping trusted proxies
	xff := r.Header.Get("X-Forwarded-For")
	if xff == "" {
		return remoteHost
	}

	parts := strings.Split(xff, ",")
	for i := len(parts) - 1; i >= 0; i-- {
		part := strings.TrimSpace(parts[i])
		if part == "" {
			continue
		}
		if host, _, err := net.SplitHostPort(part); err == nil {
			part = host
		}
		if !isIPTrusted(part, trustedNets) {
			return part
		}
	}

	// All hops in XFF were trusted; return the leftmost entry
	leftmost := strings.TrimSpace(parts[0])
	if host, _, err := net.SplitHostPort(leftmost); err == nil {
		leftmost = host
	}
	if leftmost != "" {
		return leftmost
	}

	return remoteHost
}

// ExtractIP extracts the client IP address from the request using default trusted proxies.
func ExtractIP(r *http.Request) string {
	return ExtractClientIP(r)
}

// SetTrustedProxies configures trusted proxy CIDRs for the rate limiter.
func (rl *RateLimiter) SetTrustedProxies(cidrs ...string) {
	rl.mu.Lock()
	defer rl.mu.Unlock()
	rl.trustedProxies = cidrs
}

// Rate returns the configured rate limit (tokens per second).
func (rl *RateLimiter) Rate() float64 {
	rl.mu.RLock()
	defer rl.mu.RUnlock()
	return rl.rate
}

// Burst returns the configured burst capacity.
func (rl *RateLimiter) Burst() float64 {
	rl.mu.RLock()
	defer rl.mu.RUnlock()
	return rl.burst
}

// Store returns the underlying primary RateLimitStore.
func (rl *RateLimiter) Store() RateLimitStore {
	rl.mu.RLock()
	defer rl.mu.RUnlock()
	return rl.store
}

// ExtractIP extracts client IP taking into account the rate limiter's configured trusted proxies.
func (rl *RateLimiter) ExtractIP(r *http.Request) string {
	rl.mu.RLock()
	trusted := rl.trustedProxies
	rl.mu.RUnlock()
	return ExtractClientIP(r, trusted...)
}

// Allow checks if a request from the given IP is allowed.
// If the primary distributed store fails or is unreachable, it gracefully falls back to the in-memory limiter.
// Returns (allowed bool, remaining int, retryAfterSec int).
func (rl *RateLimiter) Allow(ip string) (bool, int, int) {
	rl.mu.RLock()
	rate := rl.rate
	burst := rl.burst
	store := rl.store
	fallback := rl.fallback
	timeout := rl.timeout
	rl.mu.RUnlock()

	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()

	if store != nil {
		allowed, remaining, retryAfter, err := store.Allow(ctx, ip, rate, burst)
		if err == nil {
			return allowed, remaining, retryAfter
		}
		// Distributed store encountered an error or timed out; seamlessly fallback to local in-memory store
	}

	if fallback != nil {
		allowed, remaining, retryAfter, _ := fallback.Allow(ctx, ip, rate, burst)
		return allowed, remaining, retryAfter
	}

	return true, int(burst), 0
}

// Close closes the rate limiter and any backing stores.
func (rl *RateLimiter) Close() error {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	var err error
	if rl.store != nil {
		if closeErr := rl.store.Close(); closeErr != nil {
			err = closeErr
		}
	}
	if rl.fallback != nil && rl.fallback != rl.store {
		if closeErr := rl.fallback.Close(); closeErr != nil && err == nil {
			err = closeErr
		}
	}
	return err
}

// Middleware returns an HTTP middleware enforcing rate limits with RFC 6585 headers.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := rl.ExtractIP(r)
		allowed, remaining, retryAfter := rl.Allow(ip)

		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(int(rl.Rate())))
		w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))

		if !allowed {
			w.Header().Set("Retry-After", strconv.Itoa(retryAfter))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"too_many_requests","message":"Rate limit exceeded. Please retry later."}`))
			return
		}

		next.ServeHTTP(w, r)
	})
}
