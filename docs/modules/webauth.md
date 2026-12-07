# Module `webauth`

**Import path:** `github.com/krewire/services/auth/webauth`

## Purpose & Security Role

The `webauth` module implements the complete browser-facing authentication HTTP surface for Krewire Auth: sign-in, self-registration, password recovery, TOTP two-factor challenge & enrollment, account view, logout, OIDC discovery (`/.well-known/openid-configuration`), and session userinfo (`GET /api/userinfo`).

Security invariants enforced by `webauth`:

- **Origin/Referer + Double-Submit CSRF (`csrfProtect`)**: State-changing form handlers bound request bodies to 64 KiB (`maxFormBytes`), verify that `Origin` (or `Referer` if `Origin` is absent) matches `r.Host`, `Config.Issuer`, or `Config.TrustedOrigins`, and validate the `csrf_token` form field / `X-CSRF-Token` header against the `CSRFCookieName` cookie using constant-time comparison.
- **Fail-Closed Rate Limiting (`rateLimits`)**: Tracks attempts in `Config.StateStore` across fixed windows (`DefaultRateLimitWindow = 15m`, `DefaultRateLimitPerIP = 50`, `DefaultRateLimitPerAccount = 10`) for `/login`, `/2fa/challenge`, `/forgot-password`, `/reset-password`, and `/register`. Returns `429 Too Many Requests` with `Retry-After` when exceeded, and `503 Service Unavailable` if the backing `state.Store` is unreachable.
- **2FA Challenge Bounding**: Pending 2FA challenges live in `StateStore` with a 5-minute TTL (`twoFactorChallengeTTL`) and a hard cap of `MaxTwoFactorAttempts` (`5`) failed TOTP/backup-code attempts before invalidation.
- **Open-Redirect Prevention**: `return_to` targets are validated against relative paths, `krewire.com`, `krewire.dev`, `localhost`, and explicit `Config.ReturnToHosts`.
- **Session Fixation & Cookie Scoping**: Every successful login issues a fresh session ID and clears any legacy cookies listed in `Config.ClearCookieDomains`.
- **Audit Emission**: Records `auth.login`, `auth.register`, `auth.logout`, `auth.password_reset`, `auth.mfa`, and `auth.csrf` events to `Config.Audit` under `AuditSource` (`"webauth"`).

## Architectural Position

- **Layer**: Layer 4 (IAM) HTTP presentation & flow controller.
- **Dependencies**:
  - Auth modules: `audit`, `identity`, `middleware`, `state`, `web`
  - Core & UI: `github.com/krewire/krewire/web`, `github.com/krewire/ui/kiw`, `github.com/krewire/ui/styles`
- **Layering & Lateral Decoupling**: Mounted by `server` or embedded into downstream Go HTTP servers. Leaf modules (`state`, `identity`, `audit`, `rbac`, `delegation`) must never import `webauth`.

## Core Concepts & APIs

### Handler & Routing

- `Config`: Configures `BrandName`, `DefaultTenantID`, `UserStore`, `SessionStore`, `ResetTokenStore`, `StateStore`, `BackupCodes`, `TOTPReplays`, `Audit`, `EmailSender`, `CookieName`, `CookieSecure`, `CookieDomain`, `ClearCookieDomains`, `SessionDuration` (default 7 days), `LoginRedirect`, `ClientIPFrom`, `SecureFrom`, `Issuer`, `CSRFCookieName`, `TrustedOrigins`, `ReturnToHosts`, `RateLimit` (`RateLimitConfig`), `DisableSignup`, `SignupRoles`, and `Logger`.
- `NewHandler(cfg Config) *Handler`: Initializes the handler with safe defaults (falling back to `state.NewMemory()` if `StateStore` is nil, and `UserStore` for `BackupCodes`/`TOTPReplays` if implemented).
- `(*Handler).RegisterRoutes(router Router)` & `(*Handler).ServeHTTP(w, r)`: Mounts all routes:
  - Static: `GET /static/krewire.css`, `GET /favicon.svg`, `GET /favicon.ico`
  - Auth flows: `GET/POST /login`, `GET/POST /register`, `GET/POST /forgot-password`, `GET/POST /reset-password`, `GET/POST /2fa/challenge`, `GET/POST /2fa/setup`, `GET/POST /logout`, `GET /account`
  - APIs: `GET /api/userinfo`, `GET /.well-known/openid-configuration`

### Supporting Types & Constants

- `RateLimitConfig`, `DefaultRateLimitWindow`, `DefaultRateLimitPerIP`, `DefaultRateLimitPerAccount`.
- `PendingChallenge`, `MaxTwoFactorAttempts` (`5`).
- `PageData`, `Logger`, `Router`, `AuditSource` (`"webauth"`).

## Realistic Usage Examples

### Mounting `webauth.Handler` on a `net/http.ServeMux`

```go
package main

import (
	"net/http"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/identity"
	"github.com/krewire/services/auth/middleware"
	"github.com/krewire/services/auth/state"
	"github.com/krewire/services/auth/webauth"
)

func newAuthRouter(users identity.UserStore, sessions identity.SessionStore, st state.Store, ledger audit.Ledger) http.Handler {
	h := webauth.NewHandler(webauth.Config{
		BrandName:       "Acme ID",
		UserStore:       users,
		SessionStore:    sessions,
		ResetTokenStore: identity.NewStateResetTokenStore(st),
		StateStore:      st,
		Audit:           ledger,
		Issuer:          "https://auth.acme.example",
		ClientIPFrom:    middleware.ClientIP,
		SecureFrom:      middleware.IsSecure,
	})

	mux := http.NewServeMux()
	h.RegisterRoutes(mux)
	return middleware.TrustProxy(true)(mux)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/auth
gofmt -l ./webauth
go vet ./webauth/...
go test -v ./webauth/...
CGO_ENABLED=0 go build ./webauth/...
```
