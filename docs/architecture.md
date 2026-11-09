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

## 2. Delivery forms

Auth is consumed in two independent ways. Neither requires the other.

1. **Go library** — the `pkg/*` packages are imported in-process. This is how
   `cloud` and `dash` use Auth today (for example `cloud/pkg/api/server.go`
   imports `identity`, `middleware`, `rbac`, `sso`, `webauth`, `audit`). No
   network call to an Auth service is involved.
2. **HTTP daemon** — `cmd/krewire-auth-server` serves the sign-in web flows,
   a userinfo endpoint, and a discovery document. Consumers that delegate
   sign-in use the core client `github.com/krewire/krewire/pkg/auth`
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

- **Passwords** — PBKDF2-HMAC-SHA256, 600,000 iterations, 16-byte salt,
  32-byte key, constant-time comparison; minimum length 8 — `password.go`.
  (Earlier documentation mentioning Argon2id or bcrypt was incorrect.)
- **TOTP (RFC 6238)** — SHA-1, 6 digits, 30-second period, ±1 step window;
  `otpauth://` provisioning URIs — `totp.go`. Used codes are not tracked, so a
  code can be replayed inside its validity window.
- **Backup codes** — `GenerateBackupCodes` produces codes and SHA-256 hashes,
  but nothing stores them and no flow accepts them. They are display-only.
- **Password reset** — 32-byte random token, stored as SHA-256 hash, single
  use, issuing a new token invalidates older ones, 30-minute TTL in the web
  flow; a successful reset deletes all of the user's sessions —
  `password_reset.go`, `pkg/webauth/handler.go`. Only an in-memory token
  store exists.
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
- The session identifier is stored **as-is** (not hashed) as the primary key,
  so read access to the session table is equivalent to holding every live
  session.
- `roles` are copied into the session at login. Role changes take effect for
  `pkg/middleware` consumers only after the user signs in again;
  `/api/userinfo` returns the user's current roles.
- A new identifier is issued on every login (no session fixation). There is no
  sliding renewal, idle timeout, or per-user session listing.
- Lifetime: 14 days in the daemon (`DefaultSessionDuration`), 7 days by
  default when embedding `webauth`.

### 3.4 Federation / SSO — `pkg/sso` (library only)

The daemon serves **no** SSO routes. The package offers building blocks that
an embedding product must wire itself (`cloud` mounts
`/auth/sso/{provider}` using them).

- **OAuth 2.0 / OIDC client** — authorization-code URL construction,
  optional PKCE (`GeneratePKCE`, S256), code exchange, and profile retrieval
  from the provider's userinfo endpoint — `oidc.go`. Presets for Google,
  GitHub (plain OAuth 2.0, not OIDC), and Microsoft Entra ID. ID tokens are
  returned but **not validated** (no JWKS retrieval, no signature, `aud`,
  `iss`, or `nonce` checks); identity comes from the userinfo call. `state`
  generation and verification are the caller's responsibility.
- **SAML 2.0 service provider helpers** — SP metadata generation and
  `ParseSAMLResponse` — `saml.go`. See section 8 for its limitations; it is
  not suitable for production federation.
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

- `Event` model and `Ledger` interface (`Record`, `Query`), plus an adapter
  from PAT lifecycle events — `audit.go`, `token.go`.
- The only implementation is `MemoryLedger`. It is append-only by API
  convention but stores the caller's pointer and has no hash chain or
  signature: it is **not tamper-evident** and is lost on restart.
- Events emitted by `webauth`: `auth.login` (success/failure),
  `auth.register` (success; failure when the e-mail exists),
  `auth.password_reset`, `auth.mfa.challenge` (success/failure),
  `auth.mfa_enabled`. Logout and reset requests are not audited. The daemon
  offers no way to read the ledger.

## 4. Consumer-facing HTTP API (`cmd/krewire-auth-server`)

These are all routes the daemon serves (`pkg/webauth/handler.go`
`RegisterRoutes`, `cmd/krewire-auth-server/main.go`). Anything not listed
here does not exist.

| Method | Path | Purpose |
| --- | --- | --- |
| GET | `/` | Redirects to `/login`. |
| GET, POST | `/login` | Password sign-in (HTML form). Accepts `return_to`. Redirects to `/2fa/challenge` when MFA is enabled. |
| GET, POST | `/register` | Open self-registration into `DEFAULT_TENANT` with role `developer`; `return_to` is ignored. |
| GET, POST | `/forgot-password` | Requests a reset e-mail. Always reports success (no account enumeration through this form). |
| GET, POST | `/reset-password` | Sets a new password with a reset token. |
| GET, POST | `/2fa/challenge` | Second-factor step of sign-in; at most 5 wrong codes per password sign-in. |
| GET, POST | `/2fa/setup` | Enrols TOTP for the signed-in session. |
| GET, POST | `/logout` | Deletes the session, clears the cookie, honours `return_to`. |
| GET | `/api/userinfo` | Returns `sub`, `email`, `name`, `tenant_id`, `roles`, `mfa_enabled`, `session_id` as JSON for a valid session (cookie first, else `Authorization: Bearer <session id>`); `401` otherwise. |
| GET | `/.well-known/openid-configuration` | Discovery-style metadata (see below). |
| GET | `/healthz` | `{"status":"healthy","service":"krewire-auth-server"}` |

**Session contract.** Successful sign-in sets cookie `krewire_session`
(`HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` when the request arrived over
TLS or a trusted proxy reported `https`). Its `Domain` is
`AUTH_COOKIE_DOMAIN`, or `.krewire.com` when that is unset and
`AUTH_PUBLIC_URL` contains `krewire.com`. The same value works as a bearer
token at `/api/userinfo`.

**`return_to` contract.** Accepted values are relative paths, or absolute
`https` URLs on `krewire.com`, `krewire.dev`, or their subdomains, or `http`
on `localhost`/`127.0.0.1`/`::1`. The allowlist is compiled in
(`isTrustedReturnHost`); other domains fall back to the post-login path.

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
delivery, rate limiting.

### Core client (`github.com/krewire/krewire/pkg/auth`)

`auth.Client` (`krewire/pkg/auth/client.go`) is the supported way for a
product to delegate sign-in to a daemon:

- `LoginURL`, `RegisterURL`, `LogoutURL` build redirects to the daemon.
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
- `webauth` assigns role `developer` to every self-registered user —
  `handleRegisterSubmit`.
- The `return_to` allowlist and the `.krewire.com` cookie-domain default are
  Krewire-deployment specific.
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
- **Shared cookie domain.** With `Domain=.krewire.com`, browsers send
  `krewire_session` to every `*.krewire.com` host. Any service on that domain
  receives the raw session token. If customer workloads are served under it
  (`cloud`'s Dockerfile sets `CLOUD_DOMAIN=cloud.krewire.com`, and
  `cloud/pkg/gateway/router.go` forwards `Cookie` headers unchanged),
  customer code receives visitors' Krewire sessions. Those hosts are also
  "same-site" with the Auth host, so `SameSite=Lax` does not stop them from
  submitting forms to Auth, and the daemon's forms carry no CSRF token.
  Workloads should be served from a separate registrable domain, or the
  gateway must strip `krewire_session`.
- **Reverse proxy.** `X-Forwarded-Proto`, `X-Real-IP`, and
  `X-Forwarded-For` are honoured only with `AUTH_TRUST_PROXY=true`
  (`pkg/middleware/proxy.go`). Enable it only when the daemon is reachable
  exclusively through that proxy.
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
   `auth.NewClient("https://auth.example.com")` in other Go services. Outside
   the `krewire.com`/`krewire.dev` domains, set `AUTH_COOKIE_DOMAIN`
   explicitly and expect absolute `return_to` URLs to be rejected (relative
   paths still work) until the allowlist becomes configurable.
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

- **Persisted when `AUTH_DATABASE_DSN` is set:** users and sessions.
- **Always in memory:** password-reset tokens, pending 2FA challenges, and
  the audit ledger. Without a DSN, users and sessions are in memory too.

Because some state is only in memory, the daemon supports a **single
replica**, and a restart cancels pending resets and 2FA challenges and loses
audit history.

## 8. Security posture and maturity

### Implemented controls (with evidence)

- Password hashing with PBKDF2-SHA256 at 600k iterations and constant-time
  comparison — `pkg/identity/password.go`.
- High-entropy random session, reset, PAT, and challenge tokens from
  `crypto/rand`; reset tokens and PATs are stored only as SHA-256 digests.
- Reset invalidates all of the user's sessions; reset tokens are single-use.
- At most 5 wrong TOTP codes per password sign-in, and abandoned challenges
  are pruned — `pkg/webauth/handler.go`, `webauth_security_test.go`.
- `return_to` open-redirect validation — `isSafeReturnTo`, tested in
  `webauth_test.go`.
- Proxy headers are ignored unless explicitly trusted —
  `pkg/middleware/proxy.go`.
- Uniform response for forgot-password requests.
- Reset e-mail bodies, which contain live tokens, are logged only at debug
  level because the daemon has no mail transport.
- `ParseSAMLResponse` rejects documents with more than one
  Assertion/Signature/SignedInfo, comments, CDATA, DTDs, or processing
  instructions, and takes the digest only from the verified SignedInfo —
  `pkg/sso/saml.go`, `saml_wrapping_test.go`.

### Known gaps

**High risk**

- No CSRF protection on the daemon's forms (`/2fa/setup`, `/logout`, and
  the other POST routes). `GET /logout` is also state-changing. Combined
  with the shared cookie domain (section 6), same-site hosts can enrol an
  attacker-chosen TOTP secret on a signed-in victim's account. The
  `middleware.CSRF` helper exists, but the templates do not render a token
  field.
- Session cookies are shared with every `*.krewire.com` host (section 6).
- SAML is not production-grade even after hardening. It uses byte-level
  "canonicalization" instead of exclusive C14N and does not check
  `Reference URI`, `Issuer`, `Destination`, `Recipient`, or `InResponseTo`.
  It has no replay cache, accepts SHA-1, accepts assertions that carry no
  `Audience`, and needs exactly one signature, which must sit inside the
  assertion. Interoperability with real IdPs has not been demonstrated; the
  tests use the package's own signer.
- OIDC ID tokens are not validated (section 3.4).

**Medium risk**

- No rate limiting or lockout for `/login`, `/register`, or
  `/forgot-password`.
- Sign-in reveals suspended accounts: the suspended message is shown before
  the password is checked.
- Session identifiers and TOTP secrets are stored in plaintext.
- `/2fa/setup` (GET) needs no session. Its provisioning URI names a
  placeholder account (`user@example.com`). Enrolment needs no
  re-authentication, and there is no flow to disable MFA. Backup codes are
  shown but never stored.
- Open self-registration into the default tenant, with no e-mail
  verification.
- The audit trail is in memory and not tamper-evident.
- The standalone daemon's post-login target is `/`, which redirects back to
  `/login`, so signing in without `return_to` lands on the login page.

**Operational**

- No e-mail delivery. Password reset in a deployed daemon works only if an
  operator reads the debug log.
- Single replica only (section 7).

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
