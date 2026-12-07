# Module `middleware`

**Import path:** `github.com/krewire/services/auth/middleware`

## Purpose & Security Role

The `middleware` module provides standard `net/http` middleware for request authentication, RBAC authorization, double-submit CSRF validation, and trusted reverse-proxy resolution. It is the primary integration boundary for Krewire products (`cloud`, `dash`) and `server` when protecting HTTP endpoints.

Security invariants enforced by `middleware`:

- **Unified Session & PAT Authentication**: `Authenticate` resolves `Authorization: Bearer <token>` or the `krewire_session` cookie against `identity.SessionStore`. `AuthenticateBearer` additionally recognizes `kwp_` Personal Access Tokens via `identity.TokenService` and projects them into an `*identity.Session` (`pat.Session()`) so downstream `RequirePermission` and `RequireRole` guards behave identically for interactive and machine callers.
- **Tenant-Isolated Authorization**: `RequirePermission` reads the target tenant from `X-Tenant-ID` (defaulting to `sess.TenantID`) and delegates to `rbac.Evaluator.Can`, blocking cross-tenant access for non-superadmin callers.
- **Double-Submit CSRF Protection**: `CSRF` issues a 32-byte random `krewire_csrf` cookie (`SameSite=Lax`) on demand and requires state-changing methods (`POST`, `PUT`, `DELETE`, `PATCH`) to present a matching `X-CSRF-Token` header or `csrf_token` form field, verified with `subtle.ConstantTimeCompare`.
- **Trusted-Hop Proxy Resolution**: `ClientIP` and `IsSecure` ignore `X-Forwarded-For`, `X-Real-IP`, and `X-Forwarded-Proto` unless `r.RemoteAddr` belongs to a configured `ProxyConfig.TrustedNetworks`. When trusted, `ClientIP` walks `X-Forwarded-For` from right to left, stopping at the first untrusted IP to prevent header-spoofing attacks.

## Architectural Position

- **Layer**: Layer 4 (IAM) HTTP transport middleware.
- **Dependencies**:
  - `github.com/krewire/services/auth/identity` (`Session`, `SessionStore`, `PersonalAccessToken`, `TokenService`, `IsPAT`)
  - `github.com/krewire/services/auth/rbac` (`Evaluator`, `RoleSuperAdmin`)
- **Layering & Lateral Decoupling**: Sits above `identity` and `rbac`. Leaf domain modules (`identity`, `rbac`, `audit`, `state`, `delegation`) are forbidden from importing `middleware`.

## Core Concepts & APIs

### Authentication & Context Helpers

- `Authenticate(store identity.SessionStore) func(http.Handler) http.Handler`: Enforces valid, non-expired session tokens (`401 Unauthorized` JSON error on failure).
- `AuthenticateBearer(sessions identity.SessionStore, tokens *identity.TokenService) func(http.Handler) http.Handler`: Accepts either `kwp_` PATs or session tokens; rejects PATs if `tokens == nil`.
- `WithSession(ctx, sess *identity.Session) context.Context`: Injects a session and tenant into context (useful for tests or custom authenticators).
- `SessionFromContext(ctx) *identity.Session`, `TenantFromContext(ctx) string`, `PATFromContext(ctx) *identity.PersonalAccessToken`.

### Authorization Guards

- `RequirePermission(eval *rbac.Evaluator, action, resource string) func(http.Handler) http.Handler`: Enforces `eval.Can(sess.TenantID, sess.Roles, targetTenant, action, resource)`.
- `RequireRole(roles ...string) func(http.Handler) http.Handler`: Allows access if the session holds any listed role or `rbac.RoleSuperAdmin.Name`.

### CSRF Protection

- `CSRF(opts ...CSRFOptions) func(http.Handler) http.Handler`: Double-submit cookie middleware configurable via `CSRFOptions` (`CookieName`, `FormField`, `HeaderName`, `Secure`).
- Constants: `CSRFCookieName` (`"krewire_csrf"`), `CSRFFormField` (`"csrf_token"`), `CSRFHeaderName` (`"X-CSRF-Token"`).
- `GenerateCSRFToken() string`: Generates a 32-byte hex-encoded random token.

### Trusted Proxy Resolution

- `ProxyConfig` (`TrustedNetworks []*net.IPNet`, `IsTrusted(ip net.IP) bool`).
- `ParseCIDRs(cidrs ...string) ([]*net.IPNet, error)` & `DefaultPrivateNetworks() []*net.IPNet` (loopback, RFC 1918, link-local, IPv6 ULA).
- `TrustProxy(trusted bool)` & `TrustProxyNetworks(networks ...*net.IPNet)`: Middleware attaching `*ProxyConfig` to request context.
- `ClientIP(r *http.Request) string` & `IsSecure(r *http.Request) bool`.

## Realistic Usage Examples

### Protecting an API Router with Trusted Proxy, Bearer Auth, and RBAC

```go
package main

import (
	"net/http"

	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/middleware"
	"github.com/krewire/services/auth/rbac"
)

func buildAPIMux(sessions identity.SessionStore, tokens *identity.TokenService, eval *rbac.Evaluator) http.Handler {
	mux := http.NewServeMux()
	deployHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sess := middleware.SessionFromContext(r.Context())
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte("deploying for tenant " + sess.TenantID))
	})

	authWrap := middleware.AuthenticateBearer(sessions, tokens)
	permWrap := middleware.RequirePermission(eval, "deploy", "apps")

	mux.Handle("POST /api/apps/deploy", authWrap(permWrap(deployHandler)))
	return middleware.TrustProxy(true)(mux)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./middleware
go vet ./middleware/...
go test -v ./middleware/...
CGO_ENABLED=0 go build ./middleware/...
```
