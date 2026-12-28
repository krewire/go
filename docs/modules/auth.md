# Package Reference: `auth`

Import: `pkg.krewire.com/go/security/auth`

## 1. Purpose & Architecture

The `auth` package delivers core authentication primitives, type-safe JWT creation and verification (HS256), timing-safe HTTP Basic Authentication (RFC 7617), and context identity binding for HTTP workloads.

```text
auth/
├── jwt.go          # HS256 JWT creation, claims signing & verification
├── basic.go        # HTTP Basic authentication middleware
├── auth.go         # User identity models, claims & context propagation
└── middleware.go   # Authentication middleware chain
```

Resource-scoped authorization (tenant isolation, ownership, delegation, `sec`/`web` adapters) lives in the sub-package [`auth/authz`](./authz.md).

For full details on defensive security, SSRF guards, and password hashing, see [Security & Authentication Guide](./system/security-and-auth.md).

---

## 2. Main API Reference

- **`auth.SignJWT(claims Claims, secret []byte) (string, error)`**: Creates and signs a JSON Web Token using HMAC-SHA256.
- **`auth.VerifyJWT(tokenString string, secret []byte) (*Claims, error)`**: Validates signature, expiration (`exp`), and structure using constant-time comparison.
- **`auth.BasicAuthMiddleware(validator func(user, pass string) bool) func(http.Handler) http.Handler`**: Enforces RFC 7617 Basic Authentication.
- **`auth.JWTMiddleware(secret []byte) func(http.Handler) http.Handler`**: Extracts and validates bearer tokens from `Authorization: Bearer <token>` or cookies, injecting verified claims into `r.Context()`.
- **`auth.UserFromContext(ctx context.Context) (*Claims, bool)`**: Retrieves verified identity claims from request context.
- **`middleware.GlobalSuperAdmin(cfg SuperAdminConfig)`** (`pkg.krewire.com/go/security/auth/middleware`): Global HTTP middleware enforcing the single-superadmin invariant via the runtime `is_superadmin` toggle (`SuperAdminConfig.Enabled` + `SuperAdminConfig.SuperAdminEmail`) rather than trusting database-stored `superadmin` roles; automatically strips privileges, suspends (`status="suspended"`), revokes active sessions, and returns `403` for any rogue account.
- **`middleware.QuarantineRogueSuperAdmins(ctx, users, sessions, designatedEmail, onDetected)`**: Startup/on-demand scanner that detects and quarantines any unauthorized superadmin accounts created via manual database tampering.
- **`identity.GenerateLicenseKeyPair()` / `SignLicense` / `VerifyLicense` / `VerifyOfficialLicense` / `EvaluateLicensePosture` / `SplitSigningKey` / `CombineSigningKeyShares`** (`pkg.krewire.com/go/security/auth/identity`): Ed25519 asymmetric keypair licensing (`APP_KEY` / `OfficialPublicKeys` + signed `KREWIRE_LICENSE_KEY`, `krw_lic_...`) requiring no separate hash, supporting offline verification (zero SPOF), graceful fallback to `TierFree` when unlicensed, zero-downtime root key rotation, M-of-N XOR share splitting for root key backup, single-superadmin verification, and break-glass recovery.
- **`middleware.IsSuperAdmin(ctx context.Context) bool`**: Returns whether the current request caller is the single designated superadmin verified by `GlobalSuperAdmin`.

---

## 3. Usage Example

```go
package main

import (
    "net/http"
    "time"
    "pkg.krewire.com/go/security/auth"
)

func main() {
    secret := []byte("your-cryptographic-secret-at-least-32-bytes")

    // Generate token
    token, _ := auth.SignJWT(auth.Claims{
        Subject:   "usr_42",
        Email:     "admin@example.com",
        Roles:     []string{"admin"},
        ExpiresAt: time.Now().Add(2 * time.Hour).Unix(),
    }, secret)

    // Protect handler
    mux := http.NewServeMux()
    mux.HandleFunc("/api/data", func(w http.ResponseWriter, r *http.Request) {
        user, _ := auth.UserFromContext(r.Context())
        w.Write([]byte("Authorized: " + user.Email))
    })

    protected := auth.JWTMiddleware(secret)(mux)
    _ = token
    _ = protected
}
```

---

## 4. Alignment with the Three Pillars (3S)

- **Secure (S1)**: Timing-safe token verification; no tokens committed in source code; secrets sourced via environment variables (`${env:AUTH_SECRET}`).
- **Sustainable (S2)**: Go-First without heavyweight third-party JWT dependencies; lean RAM footprint.
- **Scalable (S3)**: Fully compatible with enterprise identity federation (OIDC / public JWKS).

---

## 5. Handoff Tokens and Signed Service Requests

Files: `handoff.go`, `signed_request.go`, `replay.go`, `keyset.go`. Standard library only.

### Single-use SSO handoff

One application signs a user into a companion application (for example an add-on console) with a short-lived, single-use, purpose-bound token `base64url(payload).base64url(HMAC-SHA256)`.

```go
keys := auth.KeySet{Current: secret} // >= 32 bytes, shared by both apps

// Platform: mint and redirect.
tok, err := (&auth.Handoff{Keys: keys}).Mint(auth.HandoffClaims{
    Audience: "cs-console", Purpose: "login",
    Subject: u.ID, Email: u.Email, Name: u.Name, Role: u.Role, Plan: u.Plan,
})

// Companion: verify exactly once.
h := &auth.Handoff{Keys: keys, Audience: "cs-console", Replay: auth.NewMemoryReplayStore()}
claims, err := h.Verify(tok, "login")
```

- `exp` defaults to 60 s (`DefaultHandoffTTL`), at most 5 min; `jti` is random; `Verify` checks signature, expiry, `aud` and `purpose`, then consumes `jti` in the `ReplayStore`. A second use fails with `ErrReplayed`; a failed attempt (wrong purpose, expired) does not consume the token.
- `auth.ReplayStore` (`Seen(id, until) bool`) is atomic and fails closed (empty id or a full in-memory store count as seen). `MemoryReplayStore` suits one instance; run several instances against a shared store backed by `data/db/redis` or `data/db/postgres`. `sec.NonceTrackerFromReplayStore` / `sec.ReplayStoreFromTracker` let approval signals share the same store.

**Claim minimisation.** `HandoffClaims` is a closed struct: subject, email, display name, platform role, plan and tenant id, plus `aud`, `purpose`, `iat`, `exp`, `jti`. A handoff must never carry a password or hash, the platform session or refresh token, API keys, payment data or other personal data the companion does not need; the payload is only encoded, not encrypted, so anything in it is visible in browser history and logs.

### Signed service-to-service requests

```go
cfg := auth.RequestSigning{Keys: keys, Replay: auth.NewMemoryReplayStore()}
_ = auth.SignRequest(req, body, "products", cfg)       // caller
err := auth.VerifyRequest(req, body, "products", cfg)  // receiver
r.Group("/hooks", web.RequireSignedRequest("inbound", cfg)) // web middleware
```

The HMAC covers method, escaped path and query, timestamp, a random nonce, the purpose and the SHA-256 of the raw body (headers `X-Krewire-Timestamp`, `X-Krewire-Nonce`, `X-Krewire-Purpose`, `X-Krewire-Signature`). Requests outside `MaxSkew` (default 2 min) fail with `ErrStaleTimestamp`; reused nonces with `ErrReplayed`; a signature for another purpose with `ErrWrongPurpose`. The middleware buffers the body up to `MaxBody` (default 1 MiB) and verifies it before the handler reads it. Handoff tokens and request signatures use distinct HMAC domains, so one can never stand in for the other. Sign and verify the same path: a proxy that rewrites the path breaks the signature.

### Keys, rotation and failures

- `KeySet{Current, Previous, PreviousUntil}`: signing uses `Current`; `Previous` verifies only until `PreviousUntil` (zero means never). All MAC comparisons use `hmac.Equal`.
- A missing or short (< 32 bytes) secret, a missing audience or replay store fails closed with `ErrNotConfigured` ("not connected"), never open; the middleware answers 503.
- Every failure is a `*auth.VerifyError` whose `Reason` is one of `not_configured`, `malformed`, `bad_signature`, `expired`, `wrong_audience`, `wrong_purpose`, `replayed`, `stale_timestamp`, `body_too_large` (`auth.FailureReason(err)`). Reasons never contain secrets or token contents, so they are safe for agents and audit logs (`SignedRequestOptions.OnFailure`).
