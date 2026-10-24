package gateway

import (
	"fmt"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strings"
	"sync"
)

// Target describes the upstream destination for a routed hostname.
type Target struct {
	Host string // e.g. "my-app.krewire.dev" or "api.example.com"
	Port int    // e.g. 15001
}

// Router provides dynamic host-based reverse proxying.
type Router struct {
	mu           sync.RWMutex
	baseDomain   string // e.g. "krewire.dev"
	routes       map[string]*httputil.ReverseProxy
	ports        map[string]int
	errorHandler func(w http.ResponseWriter, r *http.Request, err error)
}

// NewRouter initializes an edge reverse proxy router.
func NewRouter(baseDomain string) *Router {
	baseDomain = strings.ToLower(strings.TrimPrefix(baseDomain, "."))
	return &Router{
		baseDomain: baseDomain,
		routes:     make(map[string]*httputil.ReverseProxy),
		ports:      make(map[string]int),
	}
}

// Register registers or hot-reloads a host mapping to an internal port.
func (r *Router) Register(hostname string, port int) {
	r.mu.Lock()
	defer r.mu.Unlock()

	hostname = strings.ToLower(hostname)
	targetURL, _ := url.Parse(fmt.Sprintf("http://127.0.0.1:%d", port))

	proxy := httputil.NewSingleHostReverseProxy(targetURL)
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
}

// ServeHTTP inspects the incoming request Host and proxies to the registered upstream.
func (r *Router) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	// Strip port from host header if present (e.g. "my-app.krewire.dev:8080" -> "my-app.krewire.dev")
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

	// Add standard proxy headers
	req.Header.Set("X-Forwarded-Host", req.Host)
	if req.TLS != nil {
		req.Header.Set("X-Forwarded-Proto", "https")
	} else {
		req.Header.Set("X-Forwarded-Proto", "http")
	}

	proxy.ServeHTTP(w, req)
}
