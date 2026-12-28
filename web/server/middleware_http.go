package web

import (
	"context"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type clientIPCtxKey struct{}

type schemeCtxKey struct{}

// ClientIPFrom returns the resolved client IP stored by TrustProxies middleware.
func ClientIPFrom(ctx context.Context) string {
	v, _ := ctx.Value(clientIPCtxKey{}).(string)
	return v
}

// SchemeFrom returns the resolved request scheme stored by TrustProxies middleware.
func SchemeFrom(ctx context.Context) string {
	v, _ := ctx.Value(schemeCtxKey{}).(string)
	return v
}

// TrustProxies parses trusted proxy CIDR ranges (or "*" to trust any direct peer)
// and resolves the real client IP and scheme from forwarding headers into the
// request context. Forwarded headers from untrusted peers are ignored.
func TrustProxies(cidrs ...string) Middleware {
	trustAll := false
	nets := make([]*net.IPNet, 0, len(cidrs))
	for _, raw := range cidrs {
		c := strings.TrimSpace(raw)
		if c == "" {
			continue
		}
		if c == "*" {
			trustAll = true
			continue
		}
		if !strings.Contains(c, "/") {
			if ip := net.ParseIP(c); ip != nil {
				if ip.To4() != nil {
					c += "/32"
				} else {
					c += "/128"
				}
			}
		}
		if _, ipNet, err := net.ParseCIDR(c); err == nil {
			nets = append(nets, ipNet)
		}
	}
	isTrusted := func(remoteAddr string) bool {
		if trustAll {
			return true
		}
		ip := net.ParseIP(stripPort(remoteAddr))
		if ip == nil {
			return false
		}
		for _, n := range nets {
			if n.Contains(ip) {
				return true
			}
		}
		return false
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			ip := stripPort(r.RemoteAddr)
			scheme := "http"
			if r.TLS != nil {
				scheme = "https"
			}
			if isTrusted(r.RemoteAddr) {
				if cf := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); cf != "" {
					ip = cf
				} else if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
					if first, _, ok := strings.Cut(xff, ","); ok {
						ip = strings.TrimSpace(first)
					} else {
						ip = xff
					}
				} else if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
					ip = xri
				}
				if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
					if first, _, ok := strings.Cut(proto, ","); ok {
						proto = strings.TrimSpace(first)
					}
					if strings.EqualFold(proto, "https") || strings.EqualFold(proto, "http") {
						scheme = strings.ToLower(proto)
					}
				}
			}
			ctx := context.WithValue(r.Context(), clientIPCtxKey{}, ip)
			ctx = context.WithValue(ctx, schemeCtxKey{}, scheme)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// TrimStrings trims leading and trailing whitespace from query and form values.
// Sensitive fields (password, password_confirmation, current_password, token,
// secret) are excluded by default; additional field names may be passed via except.
func TrimStrings(except ...string) Middleware {
	skip := map[string]bool{
		"password":              true,
		"password_confirmation": true,
		"current_password":      true,
		"token":                 true,
		"secret":                true,
	}
	for _, k := range except {
		if k != "" {
			skip[k] = true
		}
	}
	trimValues := func(vals url.Values) {
		for k, slice := range vals {
			if skip[k] {
				continue
			}
			for i, v := range slice {
				slice[i] = strings.TrimSpace(v)
			}
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.RawQuery != "" {
				q := r.URL.Query()
				trimValues(q)
				r.URL.RawQuery = q.Encode()
			}
			ct := strings.ToLower(r.Header.Get("Content-Type"))
			if strings.Contains(ct, "application/x-www-form-urlencoded") {
				if err := r.ParseForm(); err == nil {
					trimValues(r.PostForm)
					trimValues(r.Form)
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// MethodOverride allows POST requests to override their HTTP method to PUT,
// PATCH, or DELETE using the X-HTTP-Method-Override header or the _method form field.
func MethodOverride() Middleware {
	allowed := map[string]bool{
		http.MethodPut:    true,
		http.MethodPatch:  true,
		http.MethodDelete: true,
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPost {
				override := strings.ToUpper(strings.TrimSpace(r.Header.Get("X-HTTP-Method-Override")))
				if override == "" {
					ct := strings.ToLower(r.Header.Get("Content-Type"))
					if strings.Contains(ct, "application/x-www-form-urlencoded") {
						_ = r.ParseForm()
						override = strings.ToUpper(strings.TrimSpace(r.PostForm.Get("_method")))
					}
				}
				if allowed[override] {
					r.Method = override
				}
			}
			next.ServeHTTP(w, r)
		})
	}
}

// ForceHTTPSOptions configures ForceHTTPS middleware.
type ForceHTTPSOptions struct {
	StatusCode int
	SkipHosts  []string
	SkipPaths  []string
}

// ForceHTTPSOption mutates ForceHTTPSOptions.
type ForceHTTPSOption func(*ForceHTTPSOptions)

// WithHTTPSRedirectCode sets the redirect status code (default 308 Permanent Redirect).
func WithHTTPSRedirectCode(code int) ForceHTTPSOption {
	return func(o *ForceHTTPSOptions) { o.StatusCode = code }
}

// WithHTTPSSkipPaths skips HTTPS redirection for the specified path prefixes.
func WithHTTPSSkipPaths(paths ...string) ForceHTTPSOption {
	return func(o *ForceHTTPSOptions) { o.SkipPaths = append(o.SkipPaths, paths...) }
}

// ForceHTTPS redirects non-HTTPS requests to HTTPS, honoring TrustProxies scheme.
// Loopback hosts (localhost, 127.0.0.1, ::1) are skipped by default.
func ForceHTTPS(opts ...ForceHTTPSOption) Middleware {
	o := ForceHTTPSOptions{
		StatusCode: http.StatusPermanentRedirect,
		SkipHosts:  []string{"localhost", "127.0.0.1", "::1"},
	}
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			scheme := SchemeFrom(r.Context())
			if scheme == "" {
				if r.TLS != nil {
					scheme = "https"
				} else {
					scheme = "http"
				}
			}
			if strings.EqualFold(scheme, "https") {
				next.ServeHTTP(w, r)
				return
			}
			host := stripPort(r.Host)
			for _, h := range o.SkipHosts {
				if strings.EqualFold(host, h) {
					next.ServeHTTP(w, r)
					return
				}
			}
			for _, p := range o.SkipPaths {
				if strings.HasPrefix(r.URL.Path, p) {
					next.ServeHTTP(w, r)
					return
				}
			}
			target := "https://" + r.Host + r.URL.RequestURI()
			http.Redirect(w, r, target, o.StatusCode)
		})
	}
}

// MaintenanceOptions configures MaintenanceMode middleware.
type MaintenanceOptions struct {
	RetryAfter  int
	Message     string
	BypassPaths []string
	Secret      string
	CookieName  string
}

// MaintenanceOption mutates MaintenanceOptions.
type MaintenanceOption func(*MaintenanceOptions)

// WithMaintenanceRetryAfter sets the Retry-After header value in seconds.
func WithMaintenanceRetryAfter(seconds int) MaintenanceOption {
	return func(o *MaintenanceOptions) { o.RetryAfter = seconds }
}

// WithMaintenanceMessage sets the message returned while maintenance mode is active.
func WithMaintenanceMessage(msg string) MaintenanceOption {
	return func(o *MaintenanceOptions) { o.Message = msg }
}

// WithMaintenanceBypassPaths exempts path prefixes (e.g. /healthz) from maintenance mode.
func WithMaintenanceBypassPaths(paths ...string) MaintenanceOption {
	return func(o *MaintenanceOptions) { o.BypassPaths = append(o.BypassPaths, paths...) }
}

// WithMaintenanceSecret allows operators holding secret via X-Maintenance-Secret
// header or cookie to bypass maintenance mode.
func WithMaintenanceSecret(secret string) MaintenanceOption {
	return func(o *MaintenanceOptions) { o.Secret = secret }
}

// MaintenanceMode returns 503 Service Unavailable whenever isDown() returns true.
func MaintenanceMode(isDown func() bool, opts ...MaintenanceOption) Middleware {
	o := MaintenanceOptions{
		RetryAfter:  60,
		Message:     "service temporarily unavailable for maintenance",
		BypassPaths: []string{"/healthz"},
		CookieName:  "krewire_maintenance_bypass",
	}
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if isDown == nil || !isDown() {
				next.ServeHTTP(w, r)
				return
			}
			for _, p := range o.BypassPaths {
				if strings.HasPrefix(r.URL.Path, p) {
					next.ServeHTTP(w, r)
					return
				}
			}
			if o.Secret != "" {
				if constantTimeEqual(strings.TrimSpace(r.Header.Get("X-Maintenance-Secret")), o.Secret) {
					next.ServeHTTP(w, r)
					return
				}
				if c, err := r.Cookie(o.CookieName); err == nil && constantTimeEqual(c.Value, o.Secret) {
					next.ServeHTTP(w, r)
					return
				}
			}
			if o.RetryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(o.RetryAfter))
			}
			ErrorFor(w, r, ServiceUnavailable(o.Message))
		})
	}
}

// ThrottleOptions configures Throttle middleware.
type ThrottleOptions struct {
	KeyFunc func(*http.Request) string
	Now     func() time.Time
}

// ThrottleOption mutates ThrottleOptions.
type ThrottleOption func(*ThrottleOptions)

// WithThrottleKey overrides the rate-limit bucket key function.
func WithThrottleKey(fn func(*http.Request) string) ThrottleOption {
	return func(o *ThrottleOptions) { o.KeyFunc = fn }
}

// WithThrottleClock overrides the clock used by Throttle (useful in tests).
func WithThrottleClock(fn func() time.Time) ThrottleOption {
	return func(o *ThrottleOptions) { o.Now = fn }
}

type throttleWindow struct {
	count int
	reset time.Time
}

// Throttle enforces a fixed-window request quota per client key, emitting
// X-RateLimit-Limit, X-RateLimit-Remaining, and Retry-After headers.
func Throttle(limit int, window time.Duration, opts ...ThrottleOption) Middleware {
	if limit <= 0 {
		limit = 60
	}
	if window <= 0 {
		window = time.Minute
	}
	o := ThrottleOptions{
		KeyFunc: func(r *http.Request) string {
			if ip := ClientIPFrom(r.Context()); ip != "" {
				return ip
			}
			return stripPort(r.RemoteAddr)
		},
		Now: time.Now,
	}
	for _, fn := range opts {
		if fn != nil {
			fn(&o)
		}
	}
	var (
		mu      sync.Mutex
		buckets = make(map[string]*throttleWindow)
	)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			now := o.Now()
			key := o.KeyFunc(r)
			mu.Lock()
			b, ok := buckets[key]
			if !ok || !now.Before(b.reset) {
				b = &throttleWindow{count: 0, reset: now.Add(window)}
				buckets[key] = b
			}
			b.count++
			remaining := limit - b.count
			reset := b.reset
			mu.Unlock()

			if remaining < 0 {
				remaining = 0
			}
			w.Header().Set("X-RateLimit-Limit", strconv.Itoa(limit))
			w.Header().Set("X-RateLimit-Remaining", strconv.Itoa(remaining))
			w.Header().Set("X-RateLimit-Reset", strconv.FormatInt(reset.Unix(), 10))
			if b.count > limit {
				retry := int(reset.Sub(now).Seconds())
				if retry < 1 {
					retry = 1
				}
				w.Header().Set("Retry-After", strconv.Itoa(retry))
				ErrorFor(w, r, TooManyRequests("too many requests"))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// Terminable wraps mw and runs terminate after the response has been written.
func Terminable(mw Middleware, terminate func(r *http.Request, status int)) Middleware {
	return func(next http.Handler) http.Handler {
		wrapped := next
		if mw != nil {
			wrapped = mw(next)
		}
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			sw := &statusRecorder{ResponseWriter: w}
			wrapped.ServeHTTP(sw, r)
			if terminate != nil {
				status := sw.status
				if status == 0 {
					status = http.StatusOK
				}
				terminate(r, status)
			}
		})
	}
}
