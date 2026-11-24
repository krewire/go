# Krewire Auth — Architecture, Integration Contracts, and Trust Boundaries

This document defines what Krewire Auth (`github.com/krewire/auth`) is as a
shared identity and access platform, what consumers can rely on, and where its
responsibilities end. Every statement describes behaviour implemented in this
repository; planned work is labelled as such. Source paths are given so claims
can be checked against the code.

Status: **pre-1.0 (`v0.1.0`, see `version.go`)**. Package APIs, the HTTP
surface, and storage schemas may change without a deprecation period.

## 1. Scope

Auth provides identity and access *primitives* that several Krewire products
can share:

- who a user is (identity records, credentials, tenant membership, role names);
- how a user proves it (password, TOTP second factor, sessions, personal access
  tokens);
- a generic, tenant-aware permission evaluator that products can feed with their
  own roles;
- an audit event model for security-relevant actions.

Auth does **not** own product authorization policy (what a "project", "deploy",
or "workspace" may do), product tenancy models (organizations, plans, billing),
or product user interfaces beyond the sign-in pages it serves.

## 2. Delivery forms & Internal Subsystems

Auth is consumed in two independent ways. Neither requires the other.

1. **Go library** — the `pkg/*` packages are imported in-process. This is how
   `cloud` and `dash` use Auth today (for example `dash/pkg/api/server.go`
   imports `identity` and `middleware`). Only stable public contracts live in `pkg/`.
2. **HTTP daemon** — `cmd/krewire-auth-server` serves the sign-in web flows,
   a userinfo endpoint, and a discovery document. Service orchestration, configuration,
   and database pooling are decoupled behind private packages:
   - `internal/app`: Configuration parsing, HTTP server lifecycle, request logging, and CLI user management.
   - `internal/platform`: Database connection pooling and SQL driver abstraction.
   - `web/`: Embedded `.kiw` presentation layer (layouts, login pages, and styling assets).
   - `apps/landing`: Standalone promotional landing site workload.
   Consumers that delegate sign-in use the core client `github.com/krewire/krewire/pkg/auth`
   (`auth.Client`), which redirects browsers to the daemon and verifies sessions
   by calling `GET /api/userinfo`.

## 3. Responsibilities by subsystem

Each item states what is implemented and what is not.

### 3.1 Identity — `pkg/identity`

- `User` records: `id`, `tenant_id`, `email` (lower-cased), `name`,
  `password_hash`, `mfa_enabled`, `mfa_secret`, `roles` (plain strings),
  `status` (`active` / `suspended` / `pending`) — `user.go`, `session.go`.
- Stores: in-memory (`MemoryUserStore`) and SQL (`SQLUserStore`, PostgreSQL or
  SQLite, table `auth_users`, unique on `(tenant_id, email)`) — `sqlstore.go`.
- Not implemented: user administration API, invitations, e-mail verification,
  account deletion, tenant/organization records.

### 3.2 Authentication

- **Passwords** — PBKDF2-HMAC-SHA256 (`$pbkdf2-sha256$i=600000$<salt>$<hash>`), 600,000 iterations default (bounded to [10,000, 2,000,000]), 16-byte salt (bounded to [16, 64] bytes), 32-byte key (bounded to [32, 64] bytes), constant-time comparison; minimum length 8 — `password.go`. Iterations, salt length, and key length are validated before executing PBKDF2 to prevent parameter poisoning and CPU exhaustion. Hashes with outdated parameters are transparently upgraded via `NeedsRehash` upon successful authentication.
- **TOTP (RFC 6238)** — SHA-1, 6 digits, 30-second period, ±1 step window;
  `otpauth://` provisioning URIs — `totp.go`. Replay prevention: consumed
  time steps are recorded per identity via `TOTPReplayStore` (`auth_totp_consumed`
  table in SQL stores, thread-safe memory map in `MemoryUserStore`), preventing
  any valid step from being reused within its validity window. Atomic checks
  guarantee that concurrent requests cannot both consume the same code.
  `SQLUserStore` can seal secrets at rest with AES-256-GCM (`SetSecretKey`,
  `EncryptMFASecrets`, daemon `AUTH_MFA_ENCRYPTION_KEY`) — `secretbox.go`;
  without a key they are stored in plaintext.
- **Recovery (backup) codes** — eight codes are generated when TOTP
  enrolment succeeds, shown once, and stored as SHA-256 digests through
  `BackupCodeStore` (implemented by the memory and SQL user stores, table
  `auth_mfa_backup_codes`). `/2fa/challenge` accepts one in place of a TOTP
  code and consumes it atomically — `totp.go`, `user.go`, `sqlstore.go`.
- **Password reset** — 32-byte random token, stored as SHA-256 hash, single
  use, issuing a new token invalidates older ones, 30-minute TTL in the web
  flow; a successful reset deletes all of the user's sessions —
  `password_reset.go`, `pkg/webauth/handler.go`. `MemoryResetTokenStore`
  is process-local; `StateResetTokenStore` keeps digests in a shared
  `pkg/state` store (memory, Redis or SQL) and consumes tokens with an
  atomic take, so a link issued by one replica works once on any replica —
  `password_reset_state.go`. The daemon uses the latter.
- **Rate limiting** — the sign-in, 2FA, password-reset and registration
  forms are limited per client IP and per account in fixed windows
  (`webauth.Config.RateLimit`, on by default). Counters, like pending 2FA
  challenges, live in `webauth.Config.StateStore` (section 3.5) —
  `pkg/webauth/ratelimit.go`.
- **Personal access tokens (PATs)** — `kwp_` prefix, 16-byte id + 32-byte
  secret, only the SHA-256 digest is stored, expiry and revocation, audit hook
  — `pat.go`. Only an in-memory token store exists, and the daemon exposes no
  endpoint to issue, list, or revoke PATs; they are usable only by products
  that embed `identity.TokenService` (as `cloud` does).

### 3.3 Sessions

- A session is an opaque 256-bit random identifier (`NewSessionID`, 64 hex
  characters) mapped to `{user_id, tenant_id, roles, expires_at, ip, ua}`.
- Stores: in-memory, SQL (`auth_sessions`), and Redis (`redis.go`; library
  only, not selectable in the daemon).
- The SQL and Redis stores persist only `identity.HashSessionID(id)`
  (`sha256:` + hex digest) and hash the presented token on lookup, so read
  access to the store does not yield usable sessions. `SQLSessionStore.Migrate`
  rewrites plaintext identifiers left by earlier versions; Redis entries under
  legacy plaintext keys stay readable until their TTL ends. The in-memory
  store keys sessions by the raw token in process memory.
- `roles` are copied into the session at login. Role changes take effect for
  `pkg/middleware` consumers only after the user signs in again;
  `/api/userinfo` returns the user's current roles.
- A new identifier is issued on every login (no session fixation). There is no
  sliding renewal, idle timeout, or per-user session listing.
- Lifetime: 14 days in the daemon (`DefaultSessionDuration`), 7 days by
  default when embedding `webauth`.

### 3.5 Shared short-lived state — `pkg/state`

Rate-limit counters, pending 2FA challenges, password-reset tokens and SAML
replay claims must be shared by every replica. `pkg/state` defines
`Counter` (fixed-window `Incr`/`Count`/`Delete`), `Claimer` (`ClaimOnce`)
and `KV` (`Put`/`Get`/`Take`/`Delete`), combined as `Store`, with three
implementations:

- `Memory` — process-local; the default for `webauth.NewHandler` and for
  the daemon without a database.
- `Redis` — RESP over TCP without a client library (like the session
  store), pooled connections, `AUTH`/ACL user, `SELECT`, `rediss://`.
  `Incr` (INCR + PEXPIRE) and `Take` (GET + DEL) are Lua scripts;
  `ClaimOnce` is `SET NX PX`.
- `SQL` — table `auth_state` on PostgreSQL or SQLite (3.35+); `Incr` is one
  upsert that restarts an expired window, `ClaimOnce` only replaces an
  expired row, `Take` is `DELETE … RETURNING`; expired rows are swept at
  most once a minute.

Keys derived from e-mail addresses or bearer tokens are hashed
(`state.HashKey`). If the store fails, the web forms answer `503` rather
than run without limits, and SAML parsing rejects the response.
`pkg/state/statetest` runs one contract suite against all backends
(`state_test.go`) and `webauth/multireplica_test.go` drives two handler
instances over one backend.

### 3.4 Federation / SSO — `pkg/sso` (library only)

The daemon serves **no** SSO routes. The package offers building blocks that
an embedding product must wire itself (`cloud` mounts
`/auth/sso/{provider}` using them).

- **OAuth 2.0 / OIDC client** — authorization-code URL construction,
  optional PKCE (`GeneratePKCE`, S256), code exchange, and profile retrieval
  from the provider's userinfo endpoint — `oidc.go`. Presets for Google,
  GitHub (plain OAuth 2.0, not OIDC), and Microsoft Entra ID.
  `OIDCProvider.VerifyIDToken(ctx, idToken, nonce)` verifies an ID token with
  the standard library: JWS signature (RS/PS/ES 256–512; `none` and HMAC
  rejected) against the provider JWKS (`OIDCConfig.JWKSURL` or discovery from
  `Issuer`, cached one hour, refetched on unknown `kid`), `iss`, `aud`/`azp`,
  `exp`/`iat`/`nbf` with clock skew, and the required `nonce` (`WithNonce`,
  `GenerateNonce`) — `idtoken.go`. The Google and single-tenant Entra presets
  carry their issuer; multi-tenant Entra and GitHub do not, and verification
  refuses to run without one. `Exchange` itself does not verify; callers
  must call `VerifyIDToken`. `state` generation and verification remain the
  caller's responsibility, and `Exchange` does not send a PKCE
  `code_verifier`.
- **SAML 2.0 service provider helpers** — SP metadata generation and
  `ParseSAMLResponseForRequest` / `ParseSAMLResponse` — `saml.go`. They
  verify XML-DSig enveloped signatures with Exclusive XML Canonicalization
  (standard library only: `xmltree.go`, `xmldsig.go`) on a signed
  Response, a signed Assertion, or both, and check issuer, destination,
  audience, subject confirmation, validity window, `InResponseTo` and
  assertion replay (section 8). `SAMLConfig.ReplayStore` takes a shared
  `pkg/state` store for deployments with several replicas. Encrypted
  assertions, inclusive C14N 1.0 and non-RSA signatures are not supported.
- Not implemented: Auth acting as an OIDC Provider or SAML Identity Provider,
  account linking between federated and local identities, SCIM provisioning.

### 3.5 Authorization primitives — `pkg/rbac`, `pkg/middleware`

- `Permission{Resource, Action}` with `*` wildcards and compound matching
  (`tools` + `fs:read` ⇔ `tools:fs` + `read`) — `rbac.go`.
- `Role{Name, Permissions, Inherits}`; `Evaluator` resolves inheritance and
  answers `HasPermission(roles, action, resource)` and
  `Can(userTenant, roles, targetTenant, action, resource)`, which denies any
  cross-tenant request unless a role is literally named `superadmin` —
  `policy.go`.
- Middleware: `Authenticate` (session store lookup), `AuthenticateBearer`
  (sessions or PATs), `RequirePermission` (compares `X-Tenant-ID` with the
  session tenant through `Evaluator.Can`), `RequireRole`, `CSRF`
  (double-submit cookie), `TrustProxy`/`ClientIP`/`IsSecure` —
  `pkg/middleware`. Token extraction always reads the `krewire_session`
  cookie name.

### 3.6 Audit — `pkg/audit`

- `Event` records **who** (`ActorID`; for delegated work also `Provenance`:
  human, toolchain service, agent, approver, delegation, task, run), **what**
  (`Action` on `Resource`/`TargetID`), **tenant** (`TenantID`), **when**
  (`Timestamp`), **source** (`Source` — the emitting component such as
  `webauth`, `pat` or `delegation` — plus `IPAddress`/`UserAgent`) and
  **outcome** (`Status`: `success`, `failure`, `denied`).
- `Ledger` (`Record`, `Query`) is extended by `ChainedLedger` (`Head`,
  `Verify`). There is no update or delete operation.
- `SQLAuditLedger` (`auth_audit_events`, PostgreSQL or SQLite) is the durable
  implementation and the daemon's ledger whenever `AUTH_DATABASE_DSN` is
  set. `MemoryLedger` chains the same way but is process-local and lost on
  restart (development only).

**Integrity model.**

1. *Hash chain.* Each event gets `Seq` (1, 2, …), `PrevHash` (the previous
   event's `Hash`) and `Hash = v1:<alg>:hex(H(canonical))`, where
   `canonical` is the JSON array of the version, algorithm, `Seq`,
   `PrevHash`, ID, timestamp (ns), actor, tenant, action, resource, target,
   status, IP, user agent, source and the stored metadata and provenance
   JSON. `H` is SHA-256, or HMAC-SHA256 with `AUTH_AUDIT_HMAC_KEY`
   (`SetHMACKey`).
2. *One chain across replicas.* Appends take a PostgreSQL advisory
   transaction lock (`pg_advisory_xact_lock`) before reading the head; on
   SQLite a unique index on `seq` plus bounded retry resolves races. The
   chain never forks (tested with 40 concurrent appends from two handles).
3. *Append-only storage.* Migration installs triggers that abort `UPDATE`
   and `DELETE` (and `TRUNCATE` on PostgreSQL) on `auth_audit_events`.
4. *Verification.* `Verify` streams events by `Seq` and fails with an
   `IntegrityError` (wrapping `ErrIntegrity`) at the first gap or reorder
   (missing `Seq`), broken `PrevHash` link, hash mismatch (modified event),
   or a keyed → unkeyed downgrade. Checkpoints (`Head()` output recorded
   outside the database) are checked too: a checkpoint whose `Seq` is gone
   or whose hash differs reveals truncation or a rewritten history.
   `krewire-auth-server audit head|verify [-checkpoint seq:hash]` exposes
   this to operators.

**What it does and does not protect.** The triggers stop application bugs
and ordinary accounts from altering history; they do not stop a database
owner, who can drop them. The chain makes any such edit or deletion
detectable. Without an HMAC key someone with write access can recompute the
whole chain; with a key held outside the database (secret manager) they
cannot. Removing the newest events is only detectable against a checkpoint
recorded elsewhere, so export `audit head` periodically. Rows written before
the chain was introduced have `seq` NULL and are reported as `legacy`, not
verified. Audit writes from `webauth` are best-effort (a failed write is
logged as an error, the sign-in continues); delegated agent executions are
refused when they cannot be audited (section 3.7).

- Events emitted by `webauth` (`Source` `webauth`): `auth.login` (success
  with a 16-hex-digit `session_ref` digest prefix, never the token; failure,
  including reasons `suspended` and `rate_limited`), `auth.register`
  (success; failure when the e-mail exists), `auth.password_reset`,
  `auth.password_reset.request` (failure when the token store is down),
  `auth.mfa.challenge` (success with `method` `totp` or `backup_code`;
  failure), `auth.mfa_enabled`, `auth.logout`, `auth.csrf` (rejected form
  posts) and `auth.state_store` (store outages). PAT lifecycle events use
  `Source` `pat`. The daemon offers no HTTP API to read the ledger.

### 3.7 Agent and toolchain principals — `pkg/delegation`

The unified developer toolchain acts for humans through non-human
principals. `delegation.PrincipalKind` names the three kinds — `human`,
`service` (a toolchain service identity such as the CLI or task
orchestrator) and `agent` (an AI agent executing tools) — and an agent is
never treated as an unrestricted user:

- A signed-in human issues a `Grant` (`Service.Issue`) to exactly one
  service and one agent. It is **tenant-bound** (`TenantID`, defaulting to
  the delegator's; cross-tenant only where `rbac.Evaluator.Can` allows it),
  **scope-limited** (explicit `resource:action` permissions, wildcards
  refused, each one held by the delegator), **time-bounded** (`TTL` ≤
  `MaxTTL`, default 8 h) and carries the task, run and approver it belongs
  to. The bearer token (`kwd_…`) is returned once; only its SHA-256 is
  stored (`MemoryStore`, or `SQLStore` table `auth_delegations`).
- `Service.Authorize(token, Request{TenantID, AgentID, ServiceID, Action,
  Resource})` runs on **every** tool execution and denies (`ErrDenied`
  wrapping `ErrRevoked`, `ErrExpired`, `ErrTenantMismatch`,
  `ErrPrincipalMismatch`, `ErrScopeDenied` or `ErrDelegatorInactive`) unless
  the grant is unrevoked, unexpired, for this tenant and these principals,
  and delegates the permission; with `Config.Users` the delegator must
  still be active and still hold the permission. Nothing is cached, so a
  `Revoke` on one replica stops the next execution on all replicas sharing
  the SQL store.
- Each `delegation.issue`, `delegation.revoke` and `delegation.authorize`
  decision is audited with `Source` `delegation`, the agent as actor and
  `Provenance{HumanID, ServiceID, AgentID, ApproverID, DelegationID,
  TaskID, RunID}` — the human → toolchain → agent → action chain. If the
  grant store or the audit ledger fails, the execution is refused with
  `ErrUnavailable` and audited as `failure` where possible.
- The scopes are ordinary `pkg/rbac` permissions (for example
  `tools:exec`, `tools:fs:read`, `apps:deploy`), so they line up with the
  task and policy contracts products already evaluate. The daemon does not
  expose delegation endpoints yet; products (toolchain, Dash, Cloud) embed
  the package against the shared database.

## 4. Consumer-facing HTTP API (`cmd/krewire-auth-server`)

These are all routes the daemon serves (`pkg/webauth/handler.go`
`RegisterRoutes`, `cmd/krewire-auth-server/main.go`). Anything not listed
here does not exist.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/` | Redirects to `/account`. |
| GET, POST | `/login` | Password sign-in (HTML form). Accepts `return_to`; without it lands on `/account`. Redirects to `/2fa/challenge` when MFA is enabled. |
| GET, POST | `/register` | Self-registration into `DEFAULT_TENANT` with `AUTH_SIGNUP_ROLES` (default `developer`); `403` when `AUTH_ALLOW_SIGNUP=false`; `return_to` is ignored. |
| GET, POST | `/forgot-password` | Requests a reset e-mail. Always reports success (no account enumeration through this form). |
| GET, POST | `/reset-password` | Sets a new password with a reset token. |
| GET, POST | `/2fa/challenge` | Second-factor step of sign-in with a TOTP or recovery code; at most 5 wrong codes per password sign-in, plus the per-user rate limit. |
| GET, POST | `/2fa/setup` | Enrols TOTP for the signed-in user (redirects to `/login` without a session; `409` when MFA is already on) and shows recovery codes once. |
| GET | `/logout` | No state change: with a session, a confirmation page whose form POSTs to `/logout`; otherwise a redirect to `return_to` or `/login`. |
| POST | `/logout` | Deletes every session cookie the browser presents, clears the cookie, honours `return_to`. |
| GET | `/account` | Signed-in landing page (e-mail, 2FA status, sign-out form); redirects to `/login` without a session. |
| GET | `/api/userinfo` | Returns `sub`, `email`, `name`, `tenant_id`, `roles`, `mfa_enabled`, `session_id` as JSON for a valid session (cookie first, else `Authorization: Bearer <session id>`); `401` otherwise. |
| GET | `/.well-known/openid-configuration` | Discovery-style metadata (see below). |
| GET | `/healthz` | `{"status":"healthy","service":"krewire-auth-server"}` |

**Form protection.** Every POST route requires the `csrf_token` field (or
`X-CSRF-Token` header) to equal the `krewire_csrf` cookie that each rendered
page issues, and, when the browser sends `Origin` (or else `Referer`), that
it names the request host or `AUTH_PUBLIC_URL`; otherwise the request gets
`403`. The forms are rate limited (`429` with `Retry-After`). HTML pages are
sent with `X-Frame-Options: DENY`, `frame-ancestors 'none'`, `no-store` and
`Referrer-Policy: same-origin`. Sign-in failures for unknown e-mails, wrong
passwords and suspended accounts are indistinguishable.

**Session contract.** Successful sign-in sets cookie `krewire_session`
(`HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when the request arrived over
TLS or a trusted proxy reported `https`). It is host-only unless
`AUTH_COOKIE_DOMAIN` names a parent domain. The same value works as a bearer
token at `/api/userinfo`.

**`return_to` contract.** Accepted values are relative paths, or absolute
`https` URLs on `krewire.com`, `krewire.dev`, or their subdomains, or `http`
on `localhost`/`127.0.0.1`/`::1`. Hosts listed in `AUTH_RETURN_TO_HOSTS`
(comma-separated bare hostnames, exact match) are also accepted, which lets a
self-hosted deployment redirect back to its own products. Unlisted domains
fall back to the post-login path.

**Discovery document.** The document publishes `issuer`,
`authorization_endpoint` (`/login`), `userinfo_endpoint`, and
`response_types_supported: ["none"]`, `grant_types_supported: ["none"]`. It
lets tools locate the sign-in page and userinfo endpoint. It is **not** an
OpenID Provider configuration: there is no token endpoint, no `jwks_uri`, no
ID tokens, no client registration, and `/login` ignores `client_id`,
`redirect_uri`, `scope`, `state`, and `nonce`. Standard OIDC relying-party
libraries cannot complete a login against it.

**Not provided by the daemon:** OAuth 2.0 authorization or token endpoints,
JWT access or ID tokens, JWKS, SAML endpoints, SSO login with external
providers, PAT issuance, user/role/tenant administration, audit query, e-mail
delivery, MFA disable/reset.

### Core client (`github.com/krewire/krewire/pkg/auth`)

`auth.Client` (`krewire/pkg/auth/client.go`) is the supported way for a
product to delegate sign-in to a daemon:

- `LoginURL`, `RegisterURL`, `LogoutURL` build redirects to the daemon.
  `LogoutURL` leads to the confirmation page; the user's click performs the
  CSRF-protected POST.
- `VerifySession` calls `GET /api/userinfo` with the session as bearer token
  and cookie, and caches successful results in memory for 30 seconds by
  default (`WithCacheTTL`). Logout or revocation therefore reaches a consumer
  within the cache TTL, not immediately.
- `RequireAuth` is `net/http` middleware that redirects HTML requests to the
  login page and answers other requests with `401`.
- `NewClient("")` falls back to `https://auth.krewire.com`; pass an explicit
  URL to use any other deployment.

## 5. Authorization ownership: primitives versus product policy

Auth owns the mechanism; products own the policy.

- **Auth owns:** the `Permission`/`Role`/`Evaluator` types, wildcard and
  inheritance semantics, the tenant-isolation rule in `Evaluator.Can`, and
  the list of role *names* attached to a user.
- **Products own:** which resources and actions exist, which roles grant
  them, and how roles are assigned. Products should register their own roles
  (`Evaluator.RegisterRole`) or build their own evaluator, and keep that
  policy in their own repository.

Product-specific policy that currently lives in Auth (candidates to move to
the owning product or make configurable):

- `rbac.NewEvaluator` pre-registers `org_admin`, `developer`, `viewer` with
  Cloud/Dash-shaped permissions (`apps`, `members`, `billing`, `audit`), and
  agent persona roles (`CodingAssistant`, `DevOpsRunner`,
  `ViewerAssistant`) with `agent:*` and `tools:*` permissions —
  `pkg/rbac/rbac.go`. None of the built-in roles uses `Inherits`.
- `webauth` assigns `Config.SignupRoles` to self-registered users, which
  defaults to `developer` (daemon: `AUTH_SIGNUP_ROLES`).
- The `return_to` allowlist defaults to Krewire-owned domains and localhost;
  operators extend it with `AUTH_RETURN_TO_HOSTS` for self-hosted products.
  The hosted `Dockerfile` opts into `AUTH_COOKIE_DOMAIN=.krewire.com`; the
  daemon itself defaults to host-only cookies.
- `superadmin` is a hard-coded cross-tenant bypass in `Evaluator.Can` and
  `RequireRole`.

## 6. Integration and trust boundaries

- **Credentials and signing.** Nothing in Auth is signed: sessions and PATs
  are random bearer secrets checked against a store. Auth holds no signing
  keys and publishes no key set. Consumers cannot verify a credential
  offline; they either share the store in-process (library mode) or ask the
  daemon (`/api/userinfo`).
- **Service-to-service.** There are no client credentials, service accounts,
  or mTLS. A consumer service authenticates nothing to the daemon; it
  forwards the user's session token and trusts the response because it chose
  the URL and uses TLS. Any holder of a user's session token can call
  `/api/userinfo` directly.
- **Cookie scope.** The session cookie is host-only by default. When an
  operator sets `AUTH_COOKIE_DOMAIN` (the hosted image sets `.krewire.com` so
  that `cloud.krewire.com` can read sessions issued by `auth.krewire.com`),
  browsers send `krewire_session` to every host under that domain, and any
  service there receives the raw session token. Hosts serving customer
  workloads under such a domain must strip the cookie (owned by `cloud`'s
  gateway), or workloads should live on a separate registrable domain.
  Sibling hosts are also "same-site", so `SameSite=Lax` does not stop their
  form posts; the daemon's CSRF token plus `Origin`/`Referer` check does.
  Migration: set `AUTH_COOKIE_CLEAR_DOMAINS` to the old domain when narrowing
  the scope, so stale shared cookies are expired at the next sign-in or
  sign-out (users with an old cookie stay signed in on sibling hosts until
  then or until it expires).
- **Reverse proxy.** `X-Forwarded-Proto`, `X-Real-IP`, and
  `X-Forwarded-For` are honoured only when the immediate peer belongs to a
  configured trusted proxy network (`AUTH_TRUSTED_PROXIES` or `AUTH_TRUST_PROXY=true`,
  `pkg/middleware/proxy.go`). Multi-hop `X-Forwarded-For` chains are evaluated right-to-left
  using a trusted-hop algorithm, ignoring untrusted or spoofed upstream headers.
- **Tenancy.** `tenant_id` is a label on users and sessions. The daemon
  creates every user in one `DEFAULT_TENANT`; there is no API to create
  tenants or move users. Isolation is enforced only where a consumer calls
  `Evaluator.Can`/`RequirePermission`. The SQL schema allows the same e-mail
  in two tenants, but sign-in looks users up by e-mail alone
  (`GetUserByEmail`), so such duplicates are ambiguous at login.
- **Return URLs.** Absolute `return_to` targets are limited to the compiled
  allowlist in section 4.

## 7. Deployment modes

Hosted Auth is **not** required for a product to run.

1. **Embedded (no Auth service).** A product imports `pkg/identity` stores,
   `pkg/webauth` handlers, and `pkg/middleware`, and serves sign-in itself.
   `cloud` falls back to this when it is started with `CLOUD_DEV_AUTH=true`
   or `--dev-auth`. In that mode cloud also grants a development identity to
   unauthenticated requests, so it is for development only (owned by
   `krewire/cloud`).
2. **Self-hosted daemon.** Run `krewire-auth-server` and point consumers at
   it: `AUTH_URL=https://auth.example.com` for `cloud`, or
   `auth.NewClient("https://auth.example.com")` in other Go services. The
   session cookie is host-only unless `AUTH_COOKIE_DOMAIN` is set. Outside
   the `krewire.com`/`krewire.dev` domains, expect absolute `return_to` URLs
   to be rejected (relative paths still work) until the allowlist becomes
   configurable.
3. **Hosted (`auth.krewire.com`).** The `Dockerfile` targets this
   (`AUTH_PUBLIC_URL=https://auth.krewire.com`,
   `AUTH_COOKIE_DOMAIN=.krewire.com`). **Observed on 2026-11-09:**
   `https://auth.krewire.com/` returns a static HTML page (not the daemon),
   `/login`, `/healthz` and `/.well-known/openid-configuration` do not reach
   the daemon, and `https://api.krewire.com/auth` redirects to
   `http://api.krewire.com/auth/`, which answers `502`. No hosted Auth
   service was reachable.

Hosted Auth is assumed by default in some places:

- `krewire/pkg/auth.NewClient("")` defaults to `https://auth.krewire.com`.
- `cloud/cmd/krewire-cloud-server` defaults `AUTH_URL` to
  `https://auth.krewire.com`. Set `AUTH_URL` to a self-hosted daemon, or use
  dev auth for local work.
- `dash` does not call the Auth service. Without `AUTH_URL` it runs an
  unauthenticated development mode; with `AUTH_URL` set, its API rejects
  requests (see `dash/cmd/krewire-dash-server/auth.go`). Dash owns this
  behaviour.

### Daemon configuration and state

Environment variables are listed in [getting-started.md](getting-started.md).
State held by one daemon process:

- **Persisted when `AUTH_DATABASE_DSN` is set:** users, sessions (as
  digests), PAT digests, password-reset and e-mail verification token
  digests, recovery-code digests, used TOTP steps, and the hash-chained,
  append-only audit ledger.
- **In the state store (`AUTH_STATE_STORE`):** pending 2FA challenges and
  rate-limit counters (and reset token digests when there is no DSN). `sql` (the
  default when `AUTH_DATABASE_DSN` is set) uses the `auth_state` table in
  the same database; `redis` uses `AUTH_REDIS_URL`; `memory` (the default
  without a DSN) keeps them in the process.
- **In memory only in development mode:** without a DSN, users, sessions,
  tokens and the audit ledger; with `AUTH_STATE_STORE=memory`, rate limits
  and 2FA challenges.

The daemon classifies this at start-up as **durable** (DSN set and state
store `sql` or `redis`) or **development** (anything in process memory:
lost on restart, not shared between replicas; single process only), logs a
warning naming the in-memory state in development mode, and reports the
mode on `GET /readyz`. `AUTH_REQUIRE_DURABLE_STATE=true` makes development
mode a start-up error. `/readyz` answers `503` and names the failing store
(`database`, `state_store:<backend>`, `audit_ledger`) when one is
unreachable; `/healthz` stays a liveness probe.

**Several replicas** are supported when all of them share the database
(`AUTH_DATABASE_DSN`) and a shared state store (`AUTH_STATE_STORE=sql` or
`redis`): limits then count across replicas, a 2FA challenge or reset link
issued by one replica can be completed on another exactly once, and no
sticky sessions are needed. All replicas append to one audit chain. With
`AUTH_STATE_STORE=memory` run a single replica; a restart then cancels
pending resets and 2FA challenges and resets rate-limit counters.

## 8. Security posture and maturity

### Implemented controls (with evidence)

- Password hashing with PBKDF2-SHA256 at 600k iterations and constant-time
  comparison — `pkg/identity/password.go`.
- High-entropy random session, reset, PAT, CSRF, and challenge tokens from
  `crypto/rand`; reset tokens, PATs, recovery codes, and (in the SQL and
  Redis stores) session identifiers are stored only as SHA-256 digests —
  `password_reset.go`, `pat.go`, `session.go`, `sqlstore.go`, `redis.go`.
- Optional AES-256-GCM encryption of TOTP secrets at rest, bound to the user
  ID (`AUTH_MFA_ENCRYPTION_KEY`) — `pkg/identity/secretbox.go`.
- CSRF protection on every daemon form post (double-submit token plus
  `Origin`/`Referer` check); `GET /logout` changes nothing and sign-out is
  POST-only; pages forbid framing — `pkg/webauth/csrf.go`,
  `webauth_csrf_test.go`.
- Host-only session cookie by default (`Secure`, `HttpOnly`,
  `SameSite=Lax`); a shared domain is an explicit opt-in, with
  `AUTH_COOKIE_CLEAR_DOMAINS` to retire an old one —
  `cmd/krewire-auth-server/main.go`, `pkg/webauth/handler.go`.
- Rate limiting per client IP and per account on sign-in, 2FA, password
  reset and registration (`429` + `Retry-After`) —
  `pkg/webauth/ratelimit.go`, `webauth_ratelimit_test.go`.
- Sign-in does not reveal whether an account exists or is suspended:
  identical responses, and unknown e-mails pay for a dummy password hash.
- Reset invalidates all of the user's sessions; reset tokens are single-use.
- At most 5 wrong TOTP codes per password sign-in, abandoned challenges are
  pruned, and wrong codes also count against a per-user limit across
  sign-ins — `pkg/webauth/handler.go`, `webauth_security_test.go`.
- TOTP enrolment requires a signed-in session, names the real account, and
  cannot overwrite an active secret; recovery codes are stored hashed and
  accepted once — `webauth_mfa_test.go`.
- TOTP replay prevention: consumed time steps are tracked atomically per
  identity (`auth_totp_consumed` table, RFC 6238 §5.2), persisting across daemon
  restarts and guaranteeing that concurrent submissions result in at most one
  successful authentication — `totp_replay_test.go`, `webauth_mfa_test.go`.
- Self-registration and its role are configurable (`AUTH_ALLOW_SIGNUP`,
  `AUTH_SIGNUP_ROLES`).
- `return_to` open-redirect validation — `isSafeReturnTo`, tested in
  `webauth_test.go`.
- Proxy headers are ignored unless explicitly trusted —
  `pkg/middleware/proxy.go`.
- Uniform response for forgot-password requests.
- Reset tokens, verification links, and email bodies are protected by central redaction and are never written to application logs, audit events, or debug output.
- OIDC ID token verification (signature via JWKS, `iss`, `aud`/`azp`, `exp`,
  `iat`, `nbf`, `nonce`) using only the standard library —
  `pkg/sso/idtoken.go`, `idtoken_test.go`.
- `ParseSAMLResponse*` verifies XML-DSig with Exclusive XML
  Canonicalization (with or without comments, `InclusiveNamespaces
  PrefixList` including `#default`) and the enveloped-signature transform:
  SignedInfo is canonicalised and its RSA signature verified with the
  configured IdP certificate (never `KeyInfo`) before the reference digest
  over the canonicalised Response or Assertion is compared. Every signature
  present must verify; it must sit directly in the Response or the
  Assertion (at most one each) and reference that element's ID.
  RSA-SHA256/384/512 with SHA-256/384/512 digests are accepted, SHA-1 only
  with `AllowSHA1`. The document must have exactly one Assertion, a direct
  child of the Response, unique IDs, and no comments, CDATA, DTDs,
  processing instructions or markup in attribute values. Claims are read
  only after verification. It then checks `Status`, `Issuer`,
  `Destination`, every `AudienceRestriction`, the bearer
  `SubjectConfirmationData` (`Recipient`, `NotOnOrAfter`, `InResponseTo`),
  `Conditions` validity, unsolicited responses (off unless
  `AllowIdPInitiated`), and assertion replay (`ReplayStore`, shared across
  replicas via `pkg/state`, or the bounded, fail-closed in-memory `ReplayCache` namespaced by IdP and SP identity) — `pkg/sso/saml.go`,
  `xmldsig.go`, `xmltree.go`. Evidence: the canonicaliser matches 80
  libxml2 (lxml) Exclusive C14N vectors (`c14n_test.go`); responses signed
  by xmlsec1 in Okta/Shibboleth-, AD FS- and default-namespace layouts
  (signed Response, signed Assertion, both; PrefixList; CRLF; SHA-512;
  SHA-1) and three published SimpleSAMLphp responses from the python3-saml
  test suite verify, while tampered, prefix-renamed and wrapped variants
  fail (`saml_fixtures_test.go`, `testdata/saml`); xmlsec1 verifies
  `SignSAMLResponse` output; the earlier wrapping tests still fail closed
  (`saml_wrapping_test.go`, `saml_checks_test.go`).
- Rate-limit counters, pending 2FA challenges, password-reset tokens and
  SAML replay claims can live in a shared Redis or SQL store with atomic
  operations, so limits and single-use guarantees hold across replicas;
  the forms fail closed (`503`) when the store is unavailable —
  `pkg/state`, `webauth/multireplica_test.go`.
- Durable one-time state: reset and e-mail verification tokens, pending 2FA
  challenges and recovery codes are single-use under concurrency (atomic
  conditional `UPDATE`/`DELETE … RETURNING`/`GETDEL`), honour their TTL, and
  survive restarts; integration tests race 8–16 consumers over two replica
  handles on SQLite, PostgreSQL (`AUTH_TEST_POSTGRES_DSN`) and Redis —
  `identity/onetime_token_test.go`, `webauth/multireplica_test.go`.
- Durable, append-only, hash-chained audit ledger with verification and
  checkpoints, legacy-table migration, and a provenance chain for delegated
  agent work — `pkg/audit/chain.go`, `sql_ledger*.go`, `chain_test.go`.
- Agent and toolchain principals with scope-limited, tenant-bound,
  expiring, revocable delegation checked on every execution —
  `pkg/delegation`, `delegation_test.go`.
- Store outages fail closed with diagnostics: `503` plus an error log naming
  the store and what to check, `/readyz`, and
  `AUTH_REQUIRE_DURABLE_STATE` — `webauth/webauth_diagnostics_test.go`,
  `cmd/krewire-auth-server/durability_test.go`.

### Known gaps

**High risk**

- When an operator opts into a shared `AUTH_COOKIE_DOMAIN` (the hosted
  image does), every host under that domain receives session tokens; safety
  depends on those hosts stripping `krewire_session` (section 6).

**Medium risk**

- The SAML helpers are library-only and have not yet been run against a
  live IdP integration in a product; encrypted assertions, inclusive C14N
  1.0, ECDSA signatures and metadata-driven key rollover are unsupported
  (responses using them are rejected). Signatures are verified against the
  single configured IdP certificate; certificate validity dates are not
  checked.
- Without `AUTH_DATABASE_DSN` the audit ledger is per process and in memory
  (development mode). With a DSN it is durable and hash-chained, but tail
  truncation is only detected against checkpoints recorded outside the
  database, and without `AUTH_AUDIT_HMAC_KEY` a database owner can rewrite
  and re-chain history (section 3.6).
- Audit writes from the sign-in forms are best-effort: an outage is logged
  but does not block sign-in (delegated agent executions do block).
- `pkg/sso` keeps no OIDC `state`, `nonce` or PKCE verifier itself; an
  embedding product running several replicas must keep them in shared
  storage (a `state.KV` with `Take` fits). `identity.MemoryTokenStore`
  (PATs) is process-local; use `identity.SQLTokenStore`.
- Recovery codes have 40 bits of entropy and are stored as unsalted
  SHA-256, which resists casual disclosure but not offline brute force of a
  leaked database. TOTP enrolment needs no password re-entry, and there is
  no flow to disable MFA, reset it, or regenerate recovery codes.
- TOTP secrets are plaintext at rest unless `AUTH_MFA_ENCRYPTION_KEY` is
  set; there is no key rotation.
- Self-registration is open by default (`AUTH_ALLOW_SIGNUP=true`, kept for
  compatibility), with no e-mail verification flow yet (durable
  verification token stores exist: `identity.NewSQLEmailVerificationStore`,
  `identity.NewStateEmailVerificationStore`).
- The CSRF `Origin` check is skipped for requests that carry neither
  `Origin` nor `Referer` (non-browser clients); the double-submit token is
  still required.
- `sso.OIDCProvider.Exchange` does not send a PKCE `code_verifier`, and
  `VerifyIDToken` must be called explicitly by the embedding product.
- The default `return_to` allowlist covers only Krewire-owned domains and
  localhost; self-hosted products must add their hostnames with
  `AUTH_RETURN_TO_HOSTS`.

**Operational**

- Outbound mail delivery: When no mail provider is configured (`AUTH_SMTP_*` unset), dispatches fail closed with `delivery_unavailable` and emit sanitized audit logs without leaking recovery tokens or email bodies. In production, configure standard SMTP via `AUTH_SMTP_HOST`, `AUTH_SMTP_PORT`, `AUTH_SMTP_USER`, and `AUTH_SMTP_PASSWORD`.
- Several replicas need a shared database and `AUTH_STATE_STORE=sql` or
  `redis` (section 7); the in-memory default is single-replica only.

## 9. Compatibility expectations for consumers

- Treat `krewire_session` as an opaque bearer secret. Never log it, put it in
  URLs, or forward it to third parties.
- Depend only on the `/api/userinfo` fields listed in section 4. Treat
  `roles` as input to *your* policy, not as a grant in itself.
- Configure the Auth URL explicitly. Do not rely on the
  `https://auth.krewire.com` fallback.
- Expect revocation to take effect within the client cache TTL (30 seconds
  by default).
- Library consumers build against the `v0.x` API with no stability
  guarantee. Pin a commit, and expect the built-in roles in `pkg/rbac` to
  move to product repositories.
