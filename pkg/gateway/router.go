package gateway

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// DefaultBaseDomain is the default root domain for dynamic routing.
	DefaultBaseDomain = "krewire.dev"

	// DefaultUpstreamResponseHeaderTimeout is the default wait duration for upstream response headers.
	DefaultUpstreamResponseHeaderTimeout = 30 * time.Second

	// DefaultHSTSHeader is the Strict-Transport-Security header value applied to HTTPS requests.
	DefaultHSTSHeader = "max-age=31536000; includeSubDomains"
)

// Target describes the upstream destination for a routed hostname.
type Target struct {
	Host string // e.g. "my-app.krewire.dev" or "api.example.com"
	Port int    // e.g. 15001
}

// RouterOptions configures the edge reverse proxy and TLS gateway.
type RouterOptions struct {
	BaseDomain             string
	CertDir                string
	CertEmail              string
	DomainValidator        DomainValidator
	RateLimit              float64
	RateBurst              float64
	RateLimitStore         RateLimitStore
	TrustedProxies         []string
	DisableSecurityHeaders bool
	DisableRateLimit       bool
	// Transport overrides the pooled upstream transport. When nil, the router
	// builds one via NewUpstreamTransport.
	Transport *http.Transport
	// UpstreamResponseHeaderTimeout bounds the wait for upstream response
	// headers. Ignored when Transport is set. Defaults to 30s.
	UpstreamResponseHeaderTimeout time.Duration
	// StripCookies names cookies removed from requests before they reach a
	// workload. nil means DefaultStripCookies; an empty slice strips none.
	StripCookies []string
	// StripBearerPrefixes removes the Authorization header when it carries a
	// bearer token with one of these prefixes. nil means
	// DefaultStripBearerPrefixes; an empty slice strips none.
	StripBearerPrefixes []string
	// StripAuthorization removes every Authorization header. Workloads that
	// use their own Authorization scheme must leave this off.
	StripAuthorization bool
	// StreamWriteTimeout bounds each write of a proxied response and replaces
	// the server's WriteTimeout for it, so long responses (SSE, downloads)
	// are not cut while they make progress. Defaults to
	// DefaultStreamWriteTimeout; a negative value keeps the server's
	// WriteTimeout.
	StreamWriteTimeout time.Duration
}

// Router provides dynamic host-based reverse proxying, ACME TLS, and edge protections.
type Router struct {
	mu                     sync.RWMutex
	baseDomain             string
	routes                 map[string]*httputil.ReverseProxy
	ports                  map[string]int
	owners                 map[string]string
	transport              *http.Transport
	tlsManager             *TLSManager
	rateLimiter            *RateLimiter
	externalValidator      DomainValidator
	disableSecurityHeaders bool
	disableRateLimit       bool
	credentials            credentialFilter
	streamWriteTimeout     time.Duration
}

// NewRouter initializes an edge reverse proxy router with default options.
func NewRouter(baseDomain string) *Router {
	return NewRouterWithOptions(RouterOptions{
		BaseDomain: baseDomain,
	})
}

// NewRouterWithOptions initializes an edge reverse proxy router with custom options.
func NewRouterWithOptions(opts RouterOptions) *Router {
	baseDomain := strings.ToLower(strings.TrimPrefix(opts.BaseDomain, "."))
	if baseDomain == "" {
		baseDomain = DefaultBaseDomain
	}

	r := &Router{
		baseDomain:             baseDomain,
		routes:                 make(map[string]*httputil.ReverseProxy),
		ports:                  make(map[string]int),
		owners:                 make(map[string]string),
		externalValidator:      opts.DomainValidator,
		disableSecurityHeaders: opts.DisableSecurityHeaders,
		disableRateLimit:       opts.DisableRateLimit,
		credentials:            newCredentialFilter(opts),
		streamWriteTimeout:     opts.StreamWriteTimeout,
	}
	if r.streamWriteTimeout == 0 {
		r.streamWriteTimeout = DefaultStreamWriteTimeout
	}

	r.transport = opts.Transport
	if r.transport == nil {
		r.transport = NewUpstreamTransport(opts.UpstreamResponseHeaderTimeout)
	}

	if !opts.DisableRateLimit {
		r.rateLimiter = NewRateLimiterWithOptions(RateLimiterOptions{
			Rate:           opts.RateLimit,
			Burst:          opts.RateBurst,
			Store:          opts.RateLimitStore,
			TrustedProxies: opts.TrustedProxies,
		})
	}

	r.tlsManager = NewTLSManager(TLSConfigOptions{
		BaseDomain:      baseDomain,
		CertDir:         opts.CertDir,
		Email:           opts.CertEmail,
		DomainValidator: r,
	})

	return r
}

// IsDomainAllowed checks if a host is registered locally or in the external validator.
func (r *Router) IsDomainAllowed(ctx context.Context, host string) bool {
	host = strings.ToLower(host)
	if idx := strings.IndexByte(host, ':'); idx != -1 {
		host = host[:idx]
	}

	r.mu.RLock()
	_, exists := r.ports[host]
	r.mu.RUnlock()

	if exists {
		return true
	}

	if r.externalValidator != nil {
		return r.externalValidator.IsDomainAllowed(ctx, host)
	}

	return false
}

// TLSManager returns the gateway TLS manager.
func (r *Router) TLSManager() *TLSManager {
	return r.tlsManager
}

// Transport returns the pooled transport backing every registered route.
func (r *Router) Transport() *http.Transport {
	return r.transport
}

// Close releases pooled idle upstream connections.
func (r *Router) Close() {
	if r.transport != nil {
		r.transport.CloseIdleConnections()
	}
}

// TLSConfig returns the TLS configuration for the edge listener.
func (r *Router) TLSConfig() *tls.Config {
	if r.tlsManager == nil {
		return nil
	}
	return r.tlsManager.TLSConfig()
}

// HTTPRedirectHandler returns the port 80 redirect handler responding to ACME challenges.
func (r *Router) HTTPRedirectHandler() http.Handler {
	if r.tlsManager == nil {
		return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
			http.Redirect(w, req, "https://"+req.Host+req.URL.RequestURI(), http.StatusPermanentRedirect)
		})
	}
	return r.tlsManager.HTTPRedirectHandler()
}

// ErrHostOwned is returned when a hostname is already routed for a different owner.
var ErrHostOwned = errors.New("hostname is already routed to another project")

// Register registers or hot-reloads a host mapping to an internal port. It
// does not check ownership; use RegisterOwned for tenant workloads.
func (r *Router) Register(hostname string, port int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.registerLocked(strings.ToLower(hostname), port)
	delete(r.owners, strings.ToLower(hostname))
}

// RegisterOwned routes every hostname to port on behalf of owner (for
// example a project ID). If any hostname is already routed for a different
// owner, nothing is registered and ErrHostOwned is returned, so one tenant's
// deployment can never take over another tenant's route. Hosts registered
// with Register have no owner and can be claimed.
func (r *Router) RegisterOwned(owner string, port int, hostnames ...string) error {
	if owner == "" {
		return errors.New("route owner must not be empty")
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, h := range hostnames {
		h = strings.ToLower(h)
		if cur, ok := r.owners[h]; ok && cur != owner {
			return fmt.Errorf("%w: %s", ErrHostOwned, h)
		}
	}
	for _, h := range hostnames {
		h = strings.ToLower(h)
		r.registerLocked(h, port)
		r.owners[h] = owner
	}
	return nil
}

// Owner returns the owner of a routed hostname, or "" when it has none.
func (r *Router) Owner(hostname string) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.owners[strings.ToLower(hostname)]
}

func (r *Router) registerLocked(hostname string, port int) {
	targetURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))

	proxy := httputil.NewSingleHostReverseProxy(targetURL)
	// Reuse the router-wide connection pool instead of http.DefaultTransport,
	// whose two idle-connections-per-host cap starves a shared edge proxy.
	proxy.Transport = r.transport
	// FlushInterval = -1 enables unbuffered streaming for Server-Sent Events and WebSockets
	proxy.FlushInterval = -1

	originalDirector := proxy.Director
	credentials := r.credentials
	proxy.Director = func(req *http.Request) {
		originalDirector(req)
		// Never forward platform credentials to tenant code.
		credentials.apply(req.Header)
		// Preserve original Host and WebSocket upgrade headers
		req.Header.Set("X-Forwarded-Host", req.Host)
		if req.TLS != nil {
			req.Header.Set("X-Forwarded-Proto", "https")
		} else {
			req.Header.Set("X-Forwarded-Proto", "http")
		}
	}

	proxy.ErrorHandler = func(w http.ResponseWriter, req *http.Request, err error) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusBadGateway)
		_, _ = fmt.Fprintf(w, `{"error":"upstream_unavailable","message":"Workload on port %d is starting or unreachable"}`, port)
	}

	r.routes[hostname] = proxy
	r.ports[hostname] = port
}

// Unregister removes a host route.
func (r *Router) Unregister(hostname string) {
	r.mu.Lock()
	defer r.mu.Unlock()

	hostname = strings.ToLower(hostname)
	delete(r.routes, hostname)
	delete(r.ports, hostname)
	delete(r.owners, hostname)
}

// ServeHTTP inspects the incoming request Host, applies security and rate limiting, and proxies.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	// 1. Edge Rate Limiting per ADR-D1F3N
	if !r.disableRateLimit && r.rateLimiter != nil {
		ip := r.rateLimiter.ExtractIP(req)
		allowed, remaining, retryAfter := r.rateLimiter.Allow(ip)
		w.Header().Set("X-RateLimit-Limit", fmt.Sprintf("%d", int(r.rateLimiter.rate)))
		w.Header().Set("X-RateLimit-Remaining", fmt.Sprintf("%d", remaining))

		if !allowed {
			w.Header().Set("Retry-After", fmt.Sprintf("%d", retryAfter))
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = w.Write([]byte(`{"error":"too_many_requests","message":"Rate limit exceeded. Please retry later."}`))
			return
		}
	}

	// 2. Security Headers per ADR-D1F3N
	if !r.disableSecurityHeaders {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "SAMEORIGIN")
		w.Header().Set("Referrer-Policy", "strict-origin-when-cross-origin")
		w.Header().Set("X-XSS-Protection", "1; mode=block")

		if req.TLS != nil || req.Header.Get("X-Forwarded-Proto") == "https" {
			w.Header().Set("Strict-Transport-Security", DefaultHSTSHeader)
		}
	}

	// 3. Resolve upstream route
	host := strings.ToLower(req.Host)
	if idx := strings.IndexByte(host, ':'); idx != -1 {
		host = host[:idx]
	}

	r.mu.RLock()
	proxy, ok := r.routes[host]
	r.mu.RUnlock()

	if !ok {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprintf(w, `{"error":"host_not_found","message":"No active workload registered for domain '%s'"}`, host)
		return
	}

	if r.streamWriteTimeout > 0 {
		w = newDeadlineWriter(w, r.streamWriteTimeout)
	}
	proxy.ServeHTTP(w, req)
}
