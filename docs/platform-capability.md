# Krewire Cloud as a Horizontal Platform Capability

This document defines what Krewire Cloud (`github.com/krewire/cloud`) is responsible
for, what it exposes to consumers, how it relates to Krewire Auth, and how mature each
part is. It describes the code as it is, not as planned. Planned work is marked as
**planned** and points to its source.

Every claim below can be checked against the code at the commit that contains this
document. If the code and this document disagree, the code is right and this document
needs fixing.

## 1. Position in the ecosystem

Cloud is a **horizontal platform capability**: it builds, runs, and routes workloads for
any consumer that can reach its HTTP API. It is not part of any single product.

- Cloud does **not** depend on Krewire Dash, at build time or at run time
  (see [section 6](#6-independence-from-dash)).
- Dash may consume Cloud later. It does not consume it today
  (see [section 5](#5-consumers-current-and-planned)).
- No Krewire deployment requires Cloud. The `krew` CLI deploys through its own targets
  (`binary`, `systemd`, `gh-pages`, `infra`) and never calls Cloud.
- Cloud depends on two ecosystem modules: `github.com/krewire/krewire` (core libraries)
  and `github.com/krewire/auth` (identity, sessions, RBAC, and audit packages). The
  release manifest in `krew/internal/release/release.go` records the same
  edges: Cloud requires `krewire` and `auth`, and no module requires Cloud.

```text
   consumers (HTTP)                         Krewire Cloud (single process)
 ┌──────────────────┐   /api/v1/*    ┌──────────────────────────────────────────┐
 │ API clients      │ ─────────────► │ pkg/api ──► pkg/controlplane (SQLite/mem) │
 │ Git push webhook │ ─────────────► │    │                                     │
 │ Browser (console)│ ─────────────► │    ├──► pkg/runner   (go build)          │
 └──────────────────┘                │    ├──► pkg/supervisor (OS processes)   │
                                     │    └──► pkg/gateway  (host routing) ◄────┼── workload traffic
 ┌──────────────────┐  redirect +    │                                          │   <slug>.CLOUD_DOMAIN
 │ Krewire Auth     │ ◄───────────── │ console login / session check (optional) │
 └──────────────────┘ /api/userinfo  └──────────────────────────────────────────┘
```

## 2. Responsibilities and service boundaries

Cloud owns:

- **Tenants, projects, and deployment records**: `pkg/controlplane`, stored in SQLite
  (`SQLiteStore`) or in memory (`MemoryStore`).
- **Builds**: `pkg/runner` runs `go build -trimpath -ldflags="-s -w" .` with
  `CGO_ENABLED=0` in the deployment's source directory. The default target is the
  host's own `GOOS`/`GOARCH`, because the binary runs on the same host;
  `CLOUD_BUILD_GOOS` and `CLOUD_BUILD_GOARCH` override it.
- **Process supervision**: `pkg/supervisor` starts the built binary as a child process on
  a port from 20000 upward, in its own process group, waits until it answers HTTP 200,
  swaps traffic to it, and drains the previous instance's process group (SIGTERM, then
  SIGKILL). Optional isolation is described in [section 10](#security).
- **Restore after restart**: on startup the server relaunches every project's last
  running deployment from its recorded build artifact and re-registers its routes
  (`Server.RestoreWorkloads`, [section 10](#restore-after-restart)).
- **Host-based routing**: `pkg/gateway` reverse-proxies `<project-slug>.<CLOUD_DOMAIN>`
  to the active instance, with per-IP rate limiting and security headers. Each route is
  owned by one project, and Krewire credentials are stripped before proxying.
- **Deployment logs**: stored with the deployment, available as paginated JSON or as a
  Server-Sent Events stream.
- **Push-to-deploy**: an HMAC-signed Git push webhook that clones a branch and deploys it.

Cloud does not own:

- **User accounts and identity.** These belong to Krewire Auth. Cloud reuses Auth's Go
  packages and, in delegated mode, redirects to the Auth server (see [section 7](#7-auth-integration-boundaries)).
- **Product user interfaces.** Cloud serves only a minimal server-rendered console
  (`/console`) and an optional static landing page.
- **Payments.** There is no payment or billing provider integration in this repository.
- **Infrastructure provisioning.** Cloud runs processes on the host it runs on. It does
  not create VMs, containers, DNS records, or load balancers.

## 3. Consumer-facing interfaces

### 3.1 HTTP API

Registered in `pkg/api/server.go` (`Server.Handler`). Request bodies are JSON, capped at
1 MiB (webhook: 2 MiB); oversized bodies get `413`. Handler errors are JSON objects of
the form `{"error": "..."}`.

| Method and path | Auth | Permission (action, resource) | Purpose |
|---|---|---|---|
| `GET /healthz` | none | none | Liveness. Always returns `{"status":"healthy","time":...}`; it does not check the store. |
| `POST /api/v1/tenants` | bearer | `create`, `tenants` (only `superadmin` among Auth's built-in roles) | Create a tenant: `{"name","plan"}` (plan defaults to `free`). |
| `POST /api/v1/projects` | bearer | `create`, `apps` | Create a project: `{"tenant_id","name","slug","kind","env"}`. `slug` must be one DNS label (`[a-z0-9-]`, 1-63 characters) and unique across all tenants; a slug another tenant uses returns `409`. |
| `GET /api/v1/projects?tenant_id=` | bearer | `read`, `apps` | List a tenant's projects. |
| `POST /api/v1/deploy` | bearer | `deploy`, `apps` | Start a deployment: `{"tenant_id","project_id","source_dir","commit_sha"}`. `source_dir` must resolve inside `<CLOUD_SOURCE_ROOT>/<tenant_id>` (see below). Returns `202` and the deployment record; the build and start run in the background. |
| `GET /api/v1/deployments/{id}?tenant_id=` | bearer | `read`, `apps` | Get a deployment record. |
| `GET /api/v1/deployments/{id}/logs` | bearer | `read`, `apps` | Logs. JSON with `limit`, `offset`, `after_id`; SSE when `Accept: text/event-stream` or `?stream=true`. The SSE stream is exempt from the server `WriteTimeout`; each event has its own 30 s write deadline. |
| `POST /api/v1/webhooks/git?project_slug=` or `?tenant_id=&project_id=` | `X-Hub-Signature-256` HMAC | none | GitHub-style push payload; clones the branch and deploys it. |

Behaviour that consumers depend on:

- **Tenant scoping.** When the caller has a session, an omitted `tenant_id` defaults to
  the session's tenant. A different `tenant_id` returns `403` unless the caller's roles
  grant `*` on `*` (the Auth `superadmin` role).
- **`source_dir` is a path under `<CLOUD_SOURCE_ROOT>/<tenant_id>` on the Cloud server.**
  A relative `source_dir` is resolved against that tenant directory; an absolute one must
  point inside it. Any `..` element is rejected, symlinks are resolved before the check, and
  the result must be an existing directory. A path outside the tenant directory returns
  `403`; an empty, missing, or non-directory path returns `400`. When `CLOUD_SOURCE_ROOT` is
  not set, every API deploy returns `403`. The API does not accept uploads, so an API
  consumer has to place code under the source root (same host or shared filesystem). The Git
  webhook clones into a server-chosen directory and is the only way to deploy remote code.
- **`kind` is stored but not used.** Every deployment is built with `go build .`, so only
  a Go `main` package at the source root can be deployed. There is no support for the other
  Krewire workload kinds (`site`, `book`, `cli`, and so on).
- **No update or delete endpoints.** Projects, tenants, and deployments cannot be changed
  or removed through the API. `git_repo`, `git_branch`, `webhook_secret`, `custom_domain`,
  `build_cmd`, and `run_cmd` exist on the `Project` model, but no endpoint sets them.
- **Deployment states** used by the pipeline: `queued`, `building`, `running`, `failed`,
  and `stopped` (a running deployment that a newer deployment of the same project replaced).
  A failed deployment carries `failure_reason`; a built one carries `artifact_sha256`, the
  SHA-256 of its binary.
- **Projects** report `active_deployment_id` (the deployment that serves the project) and
  `desired_state` (`running` once a deployment has succeeded). Both are read-only; no
  endpoint changes them.
- **Webhook secret resolution order:** project secret, then tenant secret, then the
  `CLOUD_WEBHOOK_SECRET` environment variable. An empty secret is always rejected.
- **Breaking changes in this release (pre-1.0):** tenant creation needs `create` on
  `tenants`; API deploys need `CLOUD_SOURCE_ROOT` and a `source_dir` inside the tenant
  directory; slugs must be DNS labels and unique across tenants.
- **Authentication failures** come from Auth's `middleware.AuthenticateBearer` with
  status `401` and a JSON-like text body, for example `{"error":"unauthorized: missing token"}`.

### 3.2 Browser routes

The browser routes depend on the auth mode (see [section 7](#7-auth-integration-boundaries)):

- **Delegated mode** (default in `cmd/krewire-cloud-server`): `GET /login`,
  `GET /register`, `GET|POST /logout` redirect to the Auth server.
- **Local mode** (dev auth): Auth's `webauth` handler serves `/login`, `/register`,
  `/forgot-password`, `/reset-password`, `/2fa/challenge`, `/2fa/setup`, `/logout`,
  `/api/userinfo`, and `/.well-known/openid-configuration`, with double-submit CSRF
  protection on form routes.
- **Both modes:** `GET /console` (server-rendered project list),
  `GET /auth/sso/{provider}`, and `GET /auth/sso/{provider}/callback`.
  `cmd/krewire-cloud-server` registers no SSO providers, so the SSO routes return `404`
  unless an embedder calls `Server.RegisterSSOProvider`.
- **Landing page:** when `CLOUD_LANDING_DIR` (or a known build directory) exists, `/` serves
  its static files.

### 3.3 Workload contract

A deployed workload must:

- be a Go `main` package at the source root that builds with `CGO_ENABLED=0` for the Cloud
  host's platform (or `CLOUD_BUILD_GOOS`/`CLOUD_BUILD_GOARCH` when set);
- listen on the port in the `PORT` environment variable;
- answer HTTP `200` on `/healthz` or `/` within 10 seconds of starting;
- shut down cleanly on SIGTERM. The previous instance gets a 15 second drain before
  SIGKILL.
- tolerate being restarted from the same binary on a different `PORT` when the Cloud
  server restarts (see [restore after restart](#restore-after-restart)).

Environment:

- **Workload process:** only `PATH`, `HOME` (or `CLOUD_WORKLOAD_HOME`), `TMPDIR`, `TZ`,
  `LANG`, `SSL_CERT_FILE`, and `SSL_CERT_DIR` from the server environment, then the
  project's `env`, then `PORT`. A project cannot override `PORT`. Nothing else from the
  server environment (for example `CLOUD_WEBHOOK_SECRET`) reaches the workload.
- **Build:** `PATH`, `HOME`, `TMPDIR`, the Go toolchain, cache, and module proxy variables
  (`GOROOT`, `GOPATH`, `GOCACHE`, `GOMODCACHE`, `GOTOOLCHAIN`, `GOPROXY`, `GONOPROXY`,
  `GOPRIVATE`, `GONOSUMDB`, `GOSUMDB`, `GOINSECURE`, `GOFLAGS`), the HTTP proxy variables,
  and `SSL_CERT_FILE`/`SSL_CERT_DIR` from the server; then the project's `env` except
  reserved names; then `CGO_ENABLED=0`, `GOOS`, and `GOARCH`. Reserved project variables
  (`GO*`, `CGO_*`, `LD_*`, `DYLD_*`, `CC`, `CXX`, `AR`, `PKG_CONFIG`, `GCCGO`, `PATH`,
  `HOME`, `TMPDIR`, proxy and CA variables) are dropped and noted in the build log, because
  they could make `go build` run arbitrary programs as the server user.

### 3.4 Go packages

The module is private and has no importers in the Krewire workspace. Its packages
(`pkg/api`, `pkg/controlplane`, `pkg/gateway`, `pkg/runner`, `pkg/supervisor`,
`pkg/billing`, `pkg/secrets`, `pkg/mtls`, `pkg/compliance`) are internal building blocks
of the server, not a supported library API. Consumers should integrate over HTTP.

### 3.5 Server configuration

These environment variables are read by `cmd/krewire-cloud-server` and the packages it
wires:

- `PORT` (default `8443`): plain-HTTP listen port for the API, console, and gateway.
- `CLOUD_DOMAIN` (default `krewire.dev`; the Dockerfile sets `cloud.krewire.com`):
  requests for this host, `localhost`, or `127.0.0.1` go to the API. Any other host goes
  to the gateway.
- `CLOUD_DB_PATH` (default `./cloud.db`; `:memory:` for an in-memory store). If SQLite
  fails to open, the server logs a warning and falls back to the in-memory store.
- `CLOUD_CERT_DIR` (default `/var/lib/krewire/certs`): the ACME certificate cache for the
  gateway's TLS manager. This manager is not attached to the listener (see section 9).
- `AUTH_URL` (default `https://auth.krewire.com`): the Auth server used in delegated mode.
- `CLOUD_DEV_AUTH=true` or `--dev-auth`: switches to local auth with an implicit
  developer session (see section 7).
- `CLOUD_WEBHOOK_SECRET`: the fallback webhook HMAC secret.
- `CLOUD_LANDING_DIR`: the static landing page directory.
- `CLOUD_DRAIN_TIMEOUT` (default `10s`): how long shutdown waits for workloads to drain.
- `CLOUD_RESTORE_ON_START` (default `true`): on startup, relaunch and re-route the
  workloads that were running before the last stop ([section 10](#restore-after-restart)).
  `false` leaves them stopped; their records keep desired state `running`, so a later
  start with restore enabled brings them back. Restore needs the SQLite store: with
  `CLOUD_DB_PATH=:memory:` (or after the SQLite fallback) there is nothing to restore.
- `CLOUD_SOURCE_ROOT` (no default): the directory tree API deploys may build from. Each
  tenant's sources live in `<CLOUD_SOURCE_ROOT>/<tenant_id>`, which the operator creates.
  Unset disables `source_dir` deploys; the webhook still works.
- `CLOUD_BUILD_GOOS`, `CLOUD_BUILD_GOARCH` (default: the host platform): build target.
- `CLOUD_WORKLOAD_UID`, `CLOUD_WORKLOAD_GID` (GID defaults to the UID): run workloads as
  this unprivileged user. Requires the server to run as root; `0` is rejected, and the
  server refuses to start if it cannot honour the setting. When the server runs as root
  without `CLOUD_WORKLOAD_UID`, it logs a warning and workloads run as root.
- `CLOUD_WORKLOAD_HOME`: `HOME` for workload processes (useful with a workload UID).
- `CLOUD_WORKLOAD_RLIMIT_NOFILE`, `CLOUD_WORKLOAD_RLIMIT_NPROC`,
  `CLOUD_WORKLOAD_RLIMIT_AS_MB` (Linux only; the server refuses to start with them
  elsewhere): per-workload rlimits.
- `CLOUD_ISOLATION_MODE` (default `trusted_only`): `trusted_only` runs trusted tenants as
  host processes and rejects untrusted ones; `strict_enforced` runs every workload in the
  Linux namespace sandbox and refuses to start if the sandbox preflight fails;
  `permissive_dev` runs everyone as host processes and is only accepted with
  `CLOUD_DEV_AUTH=true`. Any other value fails startup.
- `CLOUD_SANDBOX_MEMORY_MB` (512), `CLOUD_SANDBOX_CPU_PERCENT` (100),
  `CLOUD_SANDBOX_PIDS` (256), `CLOUD_SANDBOX_TMP_MB` (64), `CLOUD_SANDBOX_EGRESS_ALLOW`
  (empty: no egress), `CLOUD_SANDBOX_CGROUP_ROOT` (the server's own cgroup),
  `CLOUD_SANDBOX_STATE_DIR`: sandbox limits and plumbing, only accepted with
  `strict_enforced`. See [tenant-isolation-boundary.md](tenant-isolation-boundary.md#10-configuration).
- `CLOUD_GATEWAY_STRIP_COOKIES` (default `krewire_session,krewire_csrf`): comma-separated
  cookie names the gateway removes before proxying. Setting it replaces the default list.
- `CLOUD_GATEWAY_STRIP_AUTHORIZATION=true`: remove every `Authorization` header before
  proxying. By default only `Bearer kwp_...` (Krewire PATs) is removed, so workloads keep
  their own `Authorization` schemes.

## 4. Versioning and compatibility

Facts:

- The only release tag is `v0.2.0` (commit `cd1130c`, 2026-11-05). `version.go` declares
  `0.2.0`. `krewire.yaml` still says `v0.1.0` and is stale.
- The HTTP API lives under the `/api/v1` prefix. No `/api/v2` exists, and the API does not
  report its version (no version endpoint or header).
- `go.mod` requires `github.com/krewire/auth v0.1.0` and `github.com/krewire/krewire v0.1.0`,
  but `replace` directives point both at sibling checkouts (`../auth`, `../krewire`). Builds
  therefore use whatever is checked out next to `cloud/`, not the tagged versions.
  `EcosystemRequires` in `version.go` declares minimum versions `0.2.0` for both.

Compatibility policy (set by this document for consumer-facing interfaces):

1. **Pre-1.0.** While the module version is `0.x`, the HTTP API, browser routes, and
   environment variables may change in any minor release. Breaking changes must be called
   out in the commit message (`!` or `BREAKING CHANGE:`) and in this document.
2. **Within `/api/v1`, prefer additive changes**: new endpoints, new optional request
   fields, and new response fields. Consumers must ignore unknown JSON fields.
3. **Breaking HTTP changes** (removing or renaming fields, changing types, status codes, or
   the meaning of `tenant_id` defaulting) should go into a new path prefix (`/api/v2`) once
   the module reaches `v1.0.0`. Until then they are allowed but must be documented.
4. **Go packages** are not covered by any compatibility promise (see section 3.4).
5. **The workload contract** (section 3.3) is part of the consumer interface and follows
   the same rules.

## 5. Consumers: current and planned

Current integrations (verified by searching `auth`, `dash`, `krewire`, `krew`,
`ui`, and `internal` on 2026-11-09):

- **No product calls the Cloud API.** No Go import of `github.com/krewire/cloud` and no HTTP
  client for `/api/v1/*` exists in any sibling repository.
- **`krew` CLI** defines `DefaultCloudAPIURL = "https://api.krewire.com/cloud"`
  and `Config.CloudURL()` in `internal/config/config.go`, but nothing calls them.
  `krew deploy` has no `--cloud` flag or Cloud target.
- **`ui`** links to `https://cloud.krewire.com` from its ecosystem and navigation components.
  This is a link only.
- **`dash`** mentions Cloud in its README and landing copy ("hands finished workloads to
  Krewire Cloud"), but its code has no integration.

Planned integrations (from `internal/docs`, not implemented):

- `krew deploy --cloud` targeting managed or self-hosted Cloud (ADR-C9L2P,
  `internal/docs/roadmaps/2026/2026-Q4-CLOUD.md`).
- A one-click Dash-to-Cloud deployment pipeline (`dash/pkg/deploy`,
  `internal/docs/roadmaps/2027/2027-Q4-DASH.md`).
- Multi-node, air-gapped, and federated modes (`internal/docs/roadmaps/2027/*-CLOUD.md`,
  `internal/docs/roadmaps/2028/*-CLOUD.md`).

## 6. Independence from Dash

- `go.mod` neither requires nor replaces `github.com/krewire/dash`.
- No Go file imports them, and `go list -deps -test ./...` contains no package from either.
- `boundary_test.go` enforces all three rules. `TestBoundary_NoPanelOrDashTransitiveDeps`
  runs only without `-short`.
- The root `Dockerfile` copies `dash/` into the build context because it builds
  from a workspace root with a `go.work` file that lists them. That is a build-context
  coupling, not a code dependency. Building with the `replace` directives alone does not
  need either directory.
- The console template (`pkg/api/templates/Console.kiw`) links to `https://dash.krewire.com`.
  This is a hyperlink, not a runtime call.
- The landing page's terminal demo (`apps/landing/pages/index.kiw`) shows things that are
  not implemented: `krew deploy --cloud`, cgroup isolation by default (cgroups are only used in `strict_enforced` mode), artifact digests, and log
  streaming to `dash.krewire.com`. Treat it as illustrative copy, not evidence of an
  integration.

## 7. Auth integration boundaries

Cloud uses Auth in two ways: as **Go libraries** compiled into the binary
(`auth/pkg/identity`, `middleware`, `rbac`, `audit`, `sso`, `webauth`), and optionally as a
**remote server** for console login. The Auth server never calls Cloud.

`cmd/krewire-cloud-server` always sets an Auth client (`AUTH_URL` has a default), so the
server runs in one of two modes:

- **Delegated mode** (default):
  - `/login`, `/register`, and `/logout` redirect to `AUTH_URL` with `return_to`.
  - `/console` reads the `krewire_session` cookie or bearer token and checks it with
    `GET AUTH_URL/api/userinfo` (`krewire/pkg/auth.Client.VerifySession`, 30 s cache).
- **Local mode** (`CLOUD_DEV_AUTH=true`):
  - Auth's `webauth` handler runs inside Cloud, backed by in-memory user and session stores.
  - Any `/api/v1/*` request **without** an `Authorization` header gets an implicit
    `developer` session in a development tenant. Never enable this on a reachable host.

What is supported:

- `/api/v1/*` authenticates through `middleware.AuthenticateBearer`. It accepts a bearer
  token or the `krewire_session` cookie, then looks it up in **Cloud's own in-process**
  session store or PAT token service.
- Authorization uses Auth's RBAC evaluator and built-in roles. For example, `developer`
  grants `read`, `create`, `update`, and `deploy` on `apps`, and `superadmin` grants `*` on `*`.
  Creating tenants needs `create` on `tenants`, which only `superadmin` grants.
- **Tenant mapping (console).** In delegated mode, `/console` maps the Auth identity to a
  Cloud tenant through the tenant's unique `external_id`: `auth:tenant:<Auth tenant_id>`,
  or `auth:user:<Auth user id>` when the user has no tenant. The first load creates the
  Cloud tenant (`GetOrCreateTenantByExternalID`, atomic); later loads, and other users of
  the same Auth tenant, reuse it. Auth tenant IDs are never used as Cloud tenant IDs. The
  mapping is used only by the console, because `/api/v1/*` does not accept Auth-issued
  credentials (below).

What is not supported (do not assume it):

- **Auth-issued sessions and tokens are not accepted on `/api/v1/*`.** The server creates
  fresh in-memory session and token stores at startup and does not consult `AUTH_URL` for
  API calls. Only the console validates against Auth.
- **There is no endpoint to issue PATs or API keys.** In delegated mode, nothing outside
  the process can obtain a credential that `/api/v1/*` accepts.
- **No service-to-service authentication.** There are no client credentials, no mTLS on the
  API, and no JWT or OIDC token verification.
- **Credentials do not survive a restart.** Sessions, PATs, users, and audit entries are all
  in memory and are lost when the process restarts.

## 8. Operating modes

- **Self-hosted, single node: implemented.** One `krewire-cloud-server` process on one host
  runs builds and workloads as child processes. Run it from source or from the root
  `Dockerfile`; see section 10 for the image's gaps.
- **Hosted (managed) at `cloud.krewire.com`: not live.** Probes on 2026-11-09:
  - `https://cloud.krewire.com/` returned the krewire.com ecosystem landing page.
  - `/healthz`, `/console`, `/login`, and `/api/v1/projects` on the same host returned `404`.
  - `https://api.krewire.com/cloud/` returned `502`.

  The repository contains an nginx edge config (`apps/landing/nginx/cloud.krewire.com.conf`)
  that proxies to `127.0.0.1:8093`, but the server is not serving behind it.
- **Hybrid (central control plane with remote runner nodes): not implemented.**
  `pkg/mtls` can issue certificates, but nothing uses it. There is no node registration,
  no remote runner protocol, and no multi-node scheduling.

## 9. Maturity by package

- **Wired into the server:**
  - `pkg/api`
  - `pkg/controlplane` (SQLite and memory)
  - `pkg/runner`
  - `pkg/supervisor` (health probe, blue/green swap, auto-restart with backoff: at most 5
    restarts in 5 minutes, then the instance is marked crashed)
  - `pkg/gateway` routing, rate limiting (in-memory store), and security headers
- **Library only (implemented and tested, not used by the server):**
  - `pkg/gateway` ACME TLS manager. The listener is plain HTTP.
  - `pkg/gateway` Redis rate-limit store.
  - `pkg/billing` (`Meter` is passed to the API server but never called). The project-count
    limit is enforced separately by the store from the tenant's `max_projects`.
  - `pkg/supervisor.CheckMemoryLimit` (never called, and the API sets no memory limit).
  - `pkg/secrets`, `pkg/mtls`, `pkg/compliance`.

## 10. Reliability, security, and operational prerequisites

### Reliability

- Routes, route ownership, and running instances live in memory, but the desired state
  that rebuilds them is in SQLite and is restored on startup (next section).
- `/healthz` does not check SQLite, the supervisor, or Auth.
- If SQLite fails to open, the server silently falls back to the in-memory store (a warning
  is logged).
- A deployment's build and health probe share a 2 minute timeout.
- The HTTP server's `WriteTimeout` is 60 s. The deployment log SSE stream and workload
  responses proxied through the gateway are exempt: each write of the response gets its
  own 30 s deadline (`SSEWriteTimeout`; `gateway.DefaultStreamWriteTimeout`, set with
  `RouterOptions.StreamWriteTimeout`). A workload's SSE stream or long download runs as long
  as it makes progress, and a client that stops reading is still cut. WebSocket
  connections are hijacked by the proxy and are not covered by this change.
  `ReadTimeout` (30 s) still bounds reading a request, including uploads.
- Hostnames are `<slug>.<CLOUD_DOMAIN>`. New slugs are unique across tenants, and each
  route is owned by the project that registered it: a deployment whose host is owned by a
  different project fails without touching the existing route. Databases created before
  this change may still hold the same slug in two tenants; only the first to deploy gets
  the host.
- Requests not addressed to the API host go to the workload gateway. Only that path is
  rate limited; `/api/v1/*` is not.

### Restore after restart

Implemented in `pkg/api/restore.go` and wired in `cmd/krewire-cloud-server`
(`CLOUD_RESTORE_ON_START`, default `true`).

- **What is persisted.** Each deployment records the absolute path and SHA-256 of its built
  binary (`artifact_path`, `artifact_sha256`) and a `failure_reason`. Each project records
  its `active_deployment_id` and `desired_state`. A deployment that reaches `running`
  becomes the project's active deployment with desired state `running`; the deployment it
  replaces becomes `stopped`.
- **Artifacts are per deployment.** Builds write to
  `<source_dir>/.krewire/dist/<deployment_id>/<slug>`, so a later build never overwrites the
  binary the active deployment runs. When a new deployment becomes active, the replaced
  deployment's artifact directory is deleted; a failed build's directory is deleted too.
- **Startup.** After the listener starts, the server takes every project whose desired
  state is `running` and whose active deployment is still `running`, most recently
  finished first, and for each one:
  1. checks that the recorded artifact exists, is an executable regular file (not a
     symlink), and still has the recorded SHA-256;
  2. checks that none of its hosts (`<slug>.<CLOUD_DOMAIN>`, custom domain) is already
     routed to another project;
  3. starts the binary through the same path as a deploy: the minimal environment plus the
     project's current `env`, the workload UID/GID, rlimits, and its own process group;
  4. registers the routes (owned by the project) only after the health probe passes, and
     records the new port on the deployment and project.

  If a check or the start fails, the deployment is marked `failed` with a
  `failure_reason` and a log line, no route is registered, and later starts do not retry
  it; redeploy the project to bring it back. Each restore has 30 s
  (`api.RestoreTimeout`). Restore runs beside the API: a host answers `404` until its
  workload is restored, and a project that a newer deployment already serves is skipped.
- **Ports are reassigned.** A restored workload always gets a freshly allocated port; the
  recorded port may now belong to another process. Routes follow the new port.
- **Shutdown.** SIGINT/SIGTERM cancels a running restore, stops the listener, and drains
  every workload, but leaves deployment records unchanged, so desired state stays
  `running` and the next start restores them.
- **Ownership.** When two projects claim the same host (only possible in databases created
  before slugs were unique across tenants), the most recently deployed one is restored and
  the other fails with "host ... is routed to another project".
- **Databases from before this change.** The migration adds the columns and makes each
  project's latest `running` deployment its active deployment. Those deployments have no
  recorded artifact, so the first start marks them `failed` ("build artifact was not
  recorded") instead of guessing a binary; redeploy them once.

Limits:

- Restore relaunches the recorded binary; it never rebuilds. An artifact that is deleted
  or changed after the build cannot be restored. Webhook deployments build under
  `$TMPDIR/krewire-cd/<project>/<commit>`, which a reboot or tmp cleaner may empty, and a
  push of the same commit re-clones that directory and deletes the active artifact. Set
  `TMPDIR` to persistent storage for webhook deploys you need to survive a reboot.
- The digest check and the start are not atomic: someone who can write to the artifact
  directory between them can still swap the binary. The same people can already deploy
  code, so this only guards against corruption.
- A workload that crashes past the supervisor's restart limit stays `running` in the store
  and is restored on the next start.
- If the server is killed without a graceful shutdown, its workloads may keep running as
  orphans on their old ports; restore starts new instances on new ports and does not stop
  the orphans.

### Security

- **Workload isolation and tenant trust policy.** In the default `trusted_only` mode
  workloads are host processes: they run as the server's OS user, or, with
  `CLOUD_WORKLOAD_UID` set and the server running as root, as that unprivileged user with
  no supplementary groups. Every workload gets its own process group, so stopping it also
  stops its children. On Linux, `CLOUD_WORKLOAD_RLIMIT_*` sets rlimits with `prlimit(2)`
  immediately after start (the first instants run under the server's limits). Untrusted
  tenants (`is_trusted=false`) are rejected in this mode, for deploys and restores alike.
  `CLOUD_ISOLATION_MODE=strict_enforced` (Linux only) runs every workload in a namespace
  sandbox: user, mount, PID, network, IPC, UTS and cgroup namespaces, a minimal read-only
  filesystem view, no capabilities, a seccomp filter, cgroup v2 memory/CPU/pids limits, a
  size-capped `/tmp`, and egress only through an allow-list proxy. The server refuses to
  start in that mode if a probe sandbox fails. Untrusted shared-host multi-tenancy is only
  supported in `strict_enforced` on hosts where the conformance suite passes. Threat
  model, exact guarantees and residual risks:
  [docs/tenant-isolation-boundary.md](tenant-isolation-boundary.md).
- **Every launch is admitted and audited the same way.** API, toolchain and AI-agent
  deploys, Git webhooks and restores all go through one admission decision and are written
  to the audit ledger as `cloud.workload.launch` with their provenance (origin, actor,
  task, agent run, approval). Agent launches need an approved approval reference. A launch
  whose audit record cannot be written does not run.
- **Builds run as the server's OS user**, not the workload user, and are not sandboxed.
  They receive an explicit environment (section 3.3) with toolchain-steering project
  variables removed and `GOWORK=off`, but a build is still `go build` on tenant code. For
  sandboxed tenants the build is confined to the source tree (no symlinks, `replace`
  paths or `go.work` reaching outside it).
- Builds and workloads receive an **explicit, minimal environment** (section 3.3), not
  `os.Environ()`.
- `POST /api/v1/deploy` builds only inside `<CLOUD_SOURCE_ROOT>/<tenant_id>`. The check
  resolves symlinks first, but it cannot stop someone who can write inside that directory
  from swapping a directory for a symlink between the check and the build. Do not give
  untrusted users direct write access to the source root.
- Creating tenants requires `create` on `tenants` (`superadmin`).
- The gateway removes the `krewire_session` and `krewire_csrf` cookies and Krewire PAT
  bearer tokens (`kwp_`) before proxying to a workload. Session IDs sent as a bearer token
  are not recognisable and pass through unless `CLOUD_GATEWAY_STRIP_AUTHORIZATION=true`.
- The listener is plain HTTP. TLS must be terminated by a reverse proxy that forwards
  `Host` and `X-Forwarded-Proto`.
- `CLOUD_DEV_AUTH` must never be enabled on a reachable host (see section 7).

### Operational prerequisites

- Any platform Go supports; builds target the host by default. Workload isolation by UID
  needs a Unix host and a root server; rlimits need Linux. `strict_enforced` needs Linux
  on amd64 or arm64 with user namespaces, cgroup v2 with `cpu`, `memory` and `pids`
  delegated (systemd `Delegate=yes`, or Docker `--cgroupns=private` with a writable
  cgroup; verified with `--privileged`), a server built with `CGO_ENABLED=0`, and, for a
  root server, `CLOUD_WORKLOAD_UID`.
- `go` on the server's `PATH` at run time for builds, and `git` for the webhook. The root
  `Dockerfile` runtime stage is `golang:1.27-alpine` with `git`, sets
  `CLOUD_SOURCE_ROOT=/data/src`, and runs workloads as the image's `workload` user
  (UID/GID 10001). Running that image with a non-root `--user` makes the server refuse to
  start unless `CLOUD_WORKLOAD_UID` is cleared or set to that user.
- A source root (`CLOUD_SOURCE_ROOT`) with one directory per tenant ID for API deploys.
  When workloads run as a dedicated UID, built binaries must be readable and executable by
  that UID (the runner writes them `0755` under
  `<source_dir>/.krewire/dist/<deployment_id>/`). Restore needs these artifacts to
  survive a restart.
- A writable, persistent `CLOUD_DB_PATH` (required for restore after restart), and wildcard DNS for `*.<CLOUD_DOMAIN>` pointing at the reverse
  proxy.
- A reachable `AUTH_URL` for console login in delegated mode.
- To build from source: sibling checkouts of `auth` and `krewire` next to `cloud/`
  (the `replace` directives), or a `go.work` workspace.
