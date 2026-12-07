# `gateway` — Edge Reverse Proxy, Rate Limiting & ACME TLS

**Import path:** `github.com/krewire/services/cloud/gateway`  
**Source directory:** `cloud/gateway/`

## Purpose & PaaS Role

`gateway` is the ingress reverse proxy that routes incoming HTTP/WebSocket/SSE traffic by `Host` header (`<slug>.<CLOUD_DOMAIN>` or custom domains) to the active workload's local loopback port (`127.0.0.1:<port>`). It enforces per-IP token-bucket rate limiting, baseline security headers, platform credential stripping (so browser session cookies or `kwp_` PATs never leak to tenant workloads), per-write streaming deadlines, and optional Let's Encrypt ACME TLS management.

## Architectural Position

- **Layer:** Layer 4 (PaaS subsystem).
- **Dependencies (`go.mod`):** Go standard library (`net/http`, `net/http/httputil`, `crypto/tls`) plus `golang.org/x/crypto/acme/autocert` and `github.com/krewire/hub/redis` (for optional distributed rate limiting).
- **Layering rules (`conformance/layering_test.go`):** Leaf subsystem; must never import `api`, `cmd`, or `internal`.

## Core Concepts & APIs

### Dynamic Host Router (`router.go`)

- `RouterOptions` & `NewRouter(baseDomain string)` / `NewRouterWithOptions(opts RouterOptions)`: Configures `BaseDomain` (defaults to `DefaultBaseDomain = "krewire.dev"`), `CertDir`, `CertEmail`, `DomainValidator`, `RateLimit`, `RateBurst`, `RateLimitStore`, `TrustedProxies`, `DisableSecurityHeaders`, `DisableRateLimit`, `Transport`, `UpstreamResponseHeaderTimeout` (`DefaultUpstreamResponseHeaderTimeout = 30s`), `StripCookies`, `StripBearerPrefixes`, `StripAuthorization`, and `StreamWriteTimeout`.
- `(*Router).Register(hostname string, port int)`: Registers or hot-reloads an unowned host route.
- `(*Router).RegisterOwned(owner string, port int, hostnames ...string) error`: Atomically binds one or more hostnames to `port` for `owner` (e.g., project ID). Returns `ErrHostOwned` if any hostname is already owned by a different project, preventing cross-tenant route hijacking.
- `(*Router).Owner(hostname string) string` and `(*Router).Unregister(hostname string)`: Inspect or remove routes.
- `(*Router).ServeHTTP(w http.ResponseWriter, req *http.Request)`:
  1. Applies `RateLimiter` (`X-RateLimit-Limit`, `X-RateLimit-Remaining`, `Retry-After`, HTTP 429).
  2. Sets security headers (`X-Content-Type-Options: nosniff`, `X-Frame-Options: SAMEORIGIN`, `Referrer-Policy: strict-origin-when-cross-origin`, `X-XSS-Protection: 1; mode=block`, and `Strict-Transport-Security` when HTTPS).
  3. Resolves the host's `httputil.ReverseProxy` (`FlushInterval = -1` for SSE/WebSockets) or returns HTTP 404 (`host_not_found`).

### Platform Credential Stripping (`credentials.go`)

Because browsers send domain-scoped cookies to subdomains (`<slug>.<CLOUD_DOMAIN>`), `gateway` strips platform credentials before forwarding requests to tenant workloads:

- `DefaultStripCookies`: `[]string{"krewire_session", "krewire_csrf"}` (preserves all other cookies byte-for-byte).
- `DefaultStripBearerPrefixes`: `[]string{"kwp_"}` (Krewire Auth personal access token prefix).
- Configurable via `RouterOptions.StripCookies`, `RouterOptions.StripBearerPrefixes`, and `RouterOptions.StripAuthorization`.

### Rate Limiting (`rate_limit.go`, `rate_limit_store.go`)

- `RateLimitStore` interface: `Allow(ctx, key, rate, burst) (allowed bool, remaining int, retryAfter int, err error)` and `Close() error`.
- `MemoryRateLimitStore` (`NewMemoryRateLimitStore()`): Local token-bucket store (`DefaultRate = 100.0`, `DefaultBurst = 200.0`) with automatic pruning (`DefaultPruneInterval = 5m`, `DefaultMaxIdleDuration = 10m`).
- `RedisRateLimitStore` (`NewRedisRateLimitStore(opts)`): Atomic Redis `EVAL` token-bucket store using `github.com/krewire/hub/redis`.
- `RateLimiter` (`NewRateLimiter`, `NewRateLimiterWithOptions`): Evaluates `store` with `DefaultEvaluationTimeout = 500ms` and gracefully falls back to an in-memory `MemoryRateLimitStore` if Redis fails or times out. Also provides `Middleware(next http.Handler)` and `ExtractClientIP(r, trustedCIDRs...)` (traversing `X-Forwarded-For` right-to-left only when the immediate peer is in `TrustedProxies`, defaulting to `DefaultTrustedProxies`).

### Connection Pooling, Streaming & ACME TLS (`transport.go`, `stream.go`, `tls.go`)

- `NewUpstreamTransport(responseHeaderTimeout time.Duration) *http.Transport`: Dedicated upstream pool (`DefaultMaxIdleConns = 500`, `DefaultMaxIdleConnsPerHost = 100`, `DefaultIdleConnTimeout = 90s`, `DefaultResponseHeaderTimeout = 30s`).
- `stream.go`: Wraps `http.ResponseWriter` with `deadlineWriter` (`DefaultStreamWriteTimeout = 30s`) using `http.ResponseController.SetWriteDeadline`, allowing long-lived SSE/downloads to run while making progress without hitting a fixed whole-response `WriteTimeout`.
- `TLSManager` (`NewTLSManager(opts TLSConfigOptions)`): `autocert.Manager` wrapper caching certificates in `CertDir` (`CLOUD_CERT_DIR` or `/var/lib/krewire/certs`), enforcing `HostPolicy` against `BaseDomain`, subdomains, and `DomainValidator`, plus `HTTPRedirectHandler()` for HTTP-01 challenges and HTTPS redirects.

### Trusted Reverse-Proxy & Host Configuration

When deploying the gateway behind an external reverse proxy (e.g., Cloudflare, Nginx, or AWS ALB):

1. **Host Header Integrity**: The external reverse proxy must preserve the incoming host authority (`proxy_set_header Host $host;`) or set `X-Forwarded-Host`. The gateway's `cleanAndValidateHost` parses and validates the authority, rejecting userinfo (`@`), control characters, trailing-dot ambiguity, IP literals, and invalid RFC 1123 label syntax with `HTTP 400 Bad Request`.
2. **Safe-by-Construction Redirects**: HTTP-to-HTTPS redirects constructed by `HTTPRedirectHandler` strictly validate the host against the configured `BaseDomain`, tenant subdomains, and registered custom domains (`DomainValidator`). Unregistered or unknown host headers are never emitted into `Location: https://...` headers and automatically fallback to the canonical `BaseDomain`, neutralizing Host-header injection and open redirect risks.
3. **Protocol & Client IP Verification**: When terminating TLS externally, ensure `X-Forwarded-Proto: https` is forwarded. Client IP extraction for rate limiting inspects `X-Forwarded-For` right-to-left exclusively when the immediate peer is in `TrustedProxies`.


## Realistic Usage Example

```go
package main

import (
	"log"
	"net/http"

	"github.com/krewire/services/cloud/gateway"
)

func main() {
	router := gateway.NewRouterWithOptions(gateway.RouterOptions{
		BaseDomain: "krewire.dev",
		RateLimit:  50,
		RateBurst:  100,
	})
	defer router.Close()

	if err := router.RegisterOwned("prj_123", 20001, "my-app.krewire.dev"); err != nil {
		log.Fatal(err)
	}

	log.Fatal(http.ListenAndServe(":8080", router))
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/gateway
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
