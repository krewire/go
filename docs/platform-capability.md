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

- Cloud does **not** depend on Krewire Panel or Krewire Dash, at build time or at run time
  (see [section 6](#6-independence-from-panel-and-dash)).
- Panel and Dash may consume Cloud later. They do not consume it today
  (see [section 5](#5-consumers-current-and-planned)).
- No Krewire deployment requires Cloud. The `kiw` CLI deploys through its own targets
  (`binary`, `systemd`, `gh-pages`, `infra`) and never calls Cloud.
- Cloud depends on two ecosystem modules: `github.com/krewire/krewire` (core libraries)
  and `github.com/krewire/auth` (identity, sessions, RBAC, and audit packages). The
  release manifest in `krewire/tools/kiw/internal/release/release.go` records the same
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
  `CGO_ENABLED=0` in the deployment's source directory. The default target is
  `linux/amd64`.
- **Process supervision**: `pkg/supervisor` starts the built binary as a child process on
  a port from 20000 upward, waits until it answers HTTP 200, swaps traffic to it, and
  drains the previous instance (SIGTERM, then SIGKILL).
- **Host-based routing**: `pkg/gateway` reverse-proxies `<project-slug>.<CLOUD_DOMAIN>`
  to the active instance, with per-IP rate limiting and security headers.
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
| `POST /api/v1/tenants` | bearer | none beyond authentication | Create a tenant: `{"name","plan"}` (plan defaults to `free`). |
| `POST /api/v1/projects` | bearer | `create`, `apps` | Create a project: `{"tenant_id","name","slug","kind","env"}`. |
| `GET /api/v1/projects?tenant_id=` | bearer | `read`, `apps` | List a tenant's projects. |
| `POST /api/v1/deploy` | bearer | `deploy`, `apps` | Start a deployment: `{"tenant_id","project_id","source_dir","commit_sha"}`. Returns `202` and the deployment record; the build and start run in the background. |
| `GET /api/v1/deployments/{id}?tenant_id=` | bearer | `read`, `apps` | Get a deployment record. |
| `GET /api/v1/deployments/{id}/logs` | bearer | `read`, `apps` | Logs. JSON with `limit`, `offset`, `after_id`; SSE when `Accept: text/event-stream` or `?stream=true`. |
| `POST /api/v1/webhooks/git?project_slug=` or `?tenant_id=&project_id=` | `X-Hub-Signature-256` HMAC | none | GitHub-style push payload; clones the branch and deploys it. |

Behaviour that consumers depend on:

- **Tenant scoping.** When the caller has a session, an omitted `tenant_id` defaults to
  the session's tenant. A different `tenant_id` returns `403` unless the caller's roles
  grant `*` on `*` (the Auth `superadmin` role).
- **`source_dir` is a path on the Cloud server's filesystem.** The API does not accept
  uploads. A consumer can only deploy code that is already on the Cloud host, which means
  an API consumer has to be on the same host or share a filesystem with it. The Git webhook
  is the only way to deploy remote code.
- **`kind` is stored but not used.** Every deployment is built with `go build .`, so only
  a Go `main` package at the source root can be deployed. There is no support for the other
  Krewire workload kinds (`site`, `book`, `cli`, and so on).
- **No update or delete endpoints.** Projects, tenants, and deployments cannot be changed
  or removed through the API. `git_repo`, `git_branch`, `webhook_secret`, `custom_domain`,
  `build_cmd`, and `run_cmd` exist on the `Project` model, but no endpoint sets them.
- **Deployment states** used by the pipeline: `queued`, `building`, `running`, `failed`
  (`stopped` is defined but not set by the API).
- **Webhook secret resolution order:** project secret, then tenant secret, then the
  `CLOUD_WEBHOOK_SECRET` environment variable. An empty secret is always rejected.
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

- be a Go `main` package at the source root that builds with `CGO_ENABLED=0` for
  `linux/amd64`;
- listen on the port in the `PORT` environment variable;
- answer HTTP `200` on `/healthz` or `/` within 10 seconds of starting;
- shut down cleanly on SIGTERM. The previous instance gets a 15 second drain before
  SIGKILL.

Project `env` values are passed to both the build and the process.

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

Current integrations (verified by searching `auth`, `dash`, `panel`, `krewire`, `krew`,
`ui`, and `internal` on 2026-11-09):

- **No product calls the Cloud API.** No Go import of `github.com/krewire/cloud` and no HTTP
  client for `/api/v1/*` exists in any sibling repository.
- **`krewire` (`kiw` CLI)** defines `DefaultCloudAPIURL = "https://api.krewire.com/cloud"`
  and `Config.CloudURL()` in `tools/kiw/internal/config/config.go`, but nothing calls them.
  `kiw deploy` has no `--cloud` flag or Cloud target.
- **`ui`** links to `https://cloud.krewire.com` from its ecosystem and navigation components.
  This is a link only.
- **`dash`** mentions Cloud in its README and landing copy ("hands finished workloads to
  Krewire Cloud"), but its code has no integration.
- **`panel`** has no reference to Cloud.

Planned integrations (from `internal/docs`, not implemented):

- `kiw deploy --cloud` targeting managed or self-hosted Cloud (ADR-C9L2P,
  `internal/docs/roadmaps/2026/2026-Q4-CLOUD.md`).
- A one-click Dash-to-Cloud deployment pipeline (`dash/pkg/deploy`,
  `internal/docs/roadmaps/2027/2027-Q4-DASH.md`).
- Multi-node, air-gapped, and federated modes (`internal/docs/roadmaps/2027/*-CLOUD.md`,
  `internal/docs/roadmaps/2028/*-CLOUD.md`).

## 6. Independence from Panel and Dash

- `go.mod` neither requires nor replaces `github.com/krewire/panel` or `github.com/krewire/dash`.
- No Go file imports them, and `go list -deps -test ./...` contains no package from either.
- `boundary_test.go` enforces all three rules. `TestBoundary_NoPanelOrDashTransitiveDeps`
  runs only without `-short`.
- The root `Dockerfile` copies `dash/` and `panel/` into the build context because it builds
  from a workspace root with a `go.work` file that lists them. That is a build-context
  coupling, not a code dependency. Building with the `replace` directives alone does not
  need either directory.
- The console template (`pkg/api/templates/Console.kiw`) links to `https://dash.krewire.com`.
  This is a hyperlink, not a runtime call.
- The landing page's terminal demo (`apps/landing/pages/index.kiw`) shows things that are
  not implemented: `kiw deploy --cloud`, cgroup isolation, artifact digests, and log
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

What is not supported (do not assume it):

- **Auth-issued sessions and tokens are not accepted on `/api/v1/*`.** The server creates
  fresh in-memory session and token stores at startup and does not consult `AUTH_URL` for
  API calls. Only the console validates against Auth.
- **There is no endpoint to issue PATs or API keys.** In delegated mode, nothing outside
  the process can obtain a credential that `/api/v1/*` accepts.
- **No service-to-service authentication.** There are no client credentials, no mTLS on the
  API, and no JWT or OIDC token verification.
- **No tenant mapping between Auth and Cloud.** In delegated mode, `/console` looks up a
  Cloud tenant by the Auth user's `tenant_id` (or `ten_<user id>`). Cloud generates its own
  tenant IDs, so the lookup never matches, and every console load creates a new Cloud tenant.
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

- Routes and running instances live only in memory. After a restart, deployment records
  remain in SQLite, but no workload is restarted or re-routed.
- `/healthz` does not check SQLite, the supervisor, or Auth.
- If SQLite fails to open, the server silently falls back to the in-memory store (a warning
  is logged).
- A deployment's build and health probe share a 2 minute timeout.
- The HTTP server's `WriteTimeout` is 60 s, which also ends SSE log streams after 60 s.
  Clients should reconnect and resume with `after_id`.
- Hostnames are `<slug>.<CLOUD_DOMAIN>` with no tenant component. Slugs are unique only
  within a tenant, so two tenants with the same slug overwrite each other's route.
- Requests not addressed to the API host go to the workload gateway. Only that path is
  rate limited; `/api/v1/*` is not.

### Security

- Workloads run as child processes of the server, as the **same OS user**, with no
  container, namespace, or cgroup isolation. Untrusted tenants are not safe on the same host.
- Builds and workloads inherit the **server's full environment** (`os.Environ()`), including
  `CLOUD_WEBHOOK_SECRET` and anything else set for the server.
- `POST /api/v1/deploy` builds whatever `source_dir` the caller names on the server's
  filesystem. Any authenticated user with `deploy` on `apps` can choose that path.
- Any authenticated caller can create tenants. `POST /api/v1/tenants` has no permission check.
- The listener is plain HTTP. TLS must be terminated by a reverse proxy that forwards
  `Host` and `X-Forwarded-Proto`.
- `CLOUD_DEV_AUTH` must never be enabled on a reachable host (see section 7).

### Operational prerequisites

- A `linux/amd64` host. The runner builds for `linux/amd64` by default, so deployments fail
  with `exec format error` on other platforms (this is why `TestE2E_01_CLIDeployFlow` fails
  on macOS).
- `go` on the server's `PATH` at run time for builds, and `git` for the webhook. The root
  `Dockerfile` runtime image (`alpine:3.20`) installs neither, so deployments cannot build
  inside that image as written.
- A writable `CLOUD_DB_PATH`, and wildcard DNS for `*.<CLOUD_DOMAIN>` pointing at the reverse
  proxy.
- A reachable `AUTH_URL` for console login in delegated mode.
- To build from source: sibling checkouts of `auth`, `krew`, and `krewire` next to `cloud/`
  (the `replace` directives), or a `go.work` workspace.
