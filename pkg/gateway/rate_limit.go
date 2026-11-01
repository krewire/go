package gateway

import (
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// clientBucket tracks token-bucket rate limit state for a single client IP.
type clientBucket struct {
	tokens     float64
	lastRefill time.Time
}

// RateLimiter implements an in-memory token-bucket rate limiter per IP per ADR-D1F3N.
type RateLimiter struct {
	mu             sync.Mutex
	rate           float64 // tokens added per second
	burst          float64 // maximum tokens bucket can hold
	buckets        map[string]*clientBucket
	lastPruned     time.Time
	trustedProxies []string
}

// NewRateLimiter creates a new rate limiter.
// rate: requests per second allowed
// burst: maximum burst capacity
func NewRateLimiter(rate, burst float64) *RateLimiter {
	if rate <= 0 {
		rate = 100 // default 100 req/sec
	}
	if burst <= 0 {
		burst = 200 // default burst of 200
	}
	return &RateLimiter{
		rate:           rate,
		burst:          burst,
		buckets:        make(map[string]*clientBucket),
		lastPruned:     time.Now(),
		trustedProxies: DefaultTrustedProxies,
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

// ExtractIP extracts client IP taking into account the rate limiter's configured trusted proxies.
func (rl *RateLimiter) ExtractIP(r *http.Request) string {
	rl.mu.Lock()
	trusted := rl.trustedProxies
	rl.mu.Unlock()
	return ExtractClientIP(r, trusted...)
}

// Allow checks if a request from the given IP is allowed.
// Returns (allowed bool, remaining int, retryAfterSec int).
func (rl *RateLimiter) Allow(ip string) (bool, int, int) {
	rl.mu.Lock()
	defer rl.mu.Unlock()

	now := time.Now()

	// Prune inactive buckets every 5 minutes to prevent memory leak
	if now.Sub(rl.lastPruned) > 5*time.Minute {
		for k, b := range rl.buckets {
			if now.Sub(b.lastRefill) > 10*time.Minute {
				delete(rl.buckets, k)
			}
		}
		rl.lastPruned = now
	}

	b, ok := rl.buckets[ip]
	if !ok {
		b = &clientBucket{
			tokens:     rl.burst,
			lastRefill: now,
		}
		rl.buckets[ip] = b
	}

	// Refill tokens based on elapsed time
	elapsed := now.Sub(b.lastRefill).Seconds()
	b.tokens += elapsed * rl.rate
	if b.tokens > rl.burst {
		b.tokens = rl.burst
	}
	b.lastRefill = now

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, int(b.tokens), 0
	}

	// Rate limit exceeded: calculate retry-after seconds
	missing := 1.0 - b.tokens
	retryAfter := int(missing/rl.rate) + 1
	return false, 0, retryAfter
}

// Middleware returns an HTTP middleware enforcing rate limits with RFC 6585 headers.
func (rl *RateLimiter) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := rl.ExtractIP(r)
		allowed, remaining, retryAfter := rl.Allow(ip)

		w.Header().Set("X-RateLimit-Limit", strconv.Itoa(int(rl.rate)))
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
