# `api` — Cloud Control-Plane HTTP API & Deployment Orchestrator

**Import path:** `github.com/krewire/services/cloud/api`  
**Source directory:** `cloud/api/`

## Purpose & PaaS Role

`api` is the HTTP control-plane facade of Krewire Cloud. It ties together authentication/RBAC, tenant and project management, source confinement, hermetic builds (`runner`), supervised process lifecycles (`supervisor`), edge routing (`gateway`), live deployment log streaming over Server-Sent Events (SSE), GitHub/GitLab push webhooks, startup workload restoration, and the embedded `.kiw` web console.

## Architectural Position

- **Layer:** Layer 4 (PaaS orchestrator).
- **Internal Cloud dependencies (`go.mod`):** `agentruntime`, `billing`, `compliance`, `controlplane`, `gateway`, `mtls`, `runner`, `secrets`, `supervisor`.
- **Ecosystem dependencies:**
  - `github.com/krewire/services/auth/{audit,identity,middleware,rbac,sso,webauth}` (Layer 4 IAM sibling interfaces/helpers)
  - `github.com/krewire/krewire/{auth,router}` (Layer 2 core libraries)
- **Lateral decoupling:** Never imports `github.com/krewire/dash`. Human, toolchain (`krew`), and AI agent deploys share a single admission, provenance, and audit path.

## Core Concepts & APIs

### Server & Configuration (`server.go`)

- `Config`: Injects `Store`, `Builder`, `Supervisor`, `Router`, `Meter`, `BaseDomain` (defaults to `"krewire.dev"`), `SessionStore`, `TokenService`, `UserStore`, `AuditLedger`, `Evaluator`, `Broadcaster`, `SSOProviders`, `AuthClient`, `AuthURL`, `LandingDir`, `DevAuth`, and `SourceRoot`.
- `NewServer(cfg Config) *Server`: Initializes defaults, creates a `"Development Tenant"` (`"pro"` plan) when `DevAuth` is enabled, configures `webauth.Handler` when `SessionStore` is provided, and binds `CLOUD_SOURCE_ROOT` / `CLOUD_LANDING_DIR` fallbacks.
- `(*Server).RegisterSSOProvider(name string, provider sso.Provider)`: Dynamically registers or updates an external OIDC/OAuth provider.
- `(*Server).Handler() http.Handler`: Mounts all routes on a standard `http.ServeMux`:
  - **Health & Console:** `GET /healthz`, `GET /console`, `GET /console/`, `GET /auth/sso/{provider}`, `GET /auth/sso/{provider}/callback`, plus delegated `/login`, `/register`, `/logout` (or local `webauth` with `middleware.CSRF()`).
  - **Tenants:** `POST /api/v1/tenants` and `PUT /api/v1/tenants/{id}/trust` (requires `PermCreateTenantAction` = `"create"` on `PermTenantsResource` = `"tenants"`).
  - **Projects:** `POST /api/v1/projects` (`create` on `apps`), `GET /api/v1/projects` (`read` on `apps`).
  - **Deployments:** `POST /api/v1/deploy` (`deploy` on `apps`), `GET /api/v1/deployments/{id}/logs` (`read` on `apps`, SSE), `GET /api/v1/deployments/{id}/usage` (`read` on `apps`), `GET /api/v1/deployments/` (`read` on `apps`).
  - **Webhooks:** `POST /api/v1/webhooks/git`.

### Launch Provenance & Admission (`provenance.go`)

Every workload launch (API, console, toolchain, agent, Git webhook, or startup restore) passes through `admitLaunch` and `auditLaunch`:

- `AuditActionWorkloadLaunch = "cloud.workload.launch"`: Recorded in `AuditLedger`; launches fail closed (`ErrLaunchAuditUnavailable`, HTTP 503) if the audit event cannot be written.
- `buildProvenance`: Validates client-supplied provenance (`origin`, `client`, `task_id`, `agent_id`, `agent_run_id`, `approval_id`, `approval_decision`, `approved_by`, `policy_context`) and binds `ActorID`/`SessionID` from the authenticated `identity.Session`.
- Agent launches (`origin == "agent"`) require `task_id`, `agent_run_id`, `approval_id`, and `approval_decision == "approved"`, returning `ErrAgentApprovalRequired` (HTTP 403) otherwise.
- `admitLaunch`: Checks `store.IsTenantTrusted(proj.TenantID)` and calls `supervisor.Admit(trusted)` to stamp `IsolationMode` and `IsolationProfile`.

### Source Confinement & Body Limits (`source.go`, `body.go`)

- `resolveSourceDir(root, tenantID, requested)`: Confines `POST /api/v1/deploy` `source_dir` paths to `<SourceRoot>/<tenantID>`, rejecting `..` traversal, NUL bytes, invalid tenant IDs, symlinks escaping the tenant directory (`ErrSourceOutsideRoot`), or missing `CLOUD_SOURCE_ROOT` (`ErrSourceDeployDisabled`).
- `MaxJSONBodyBytes = 1 << 20` (1 MiB) and `MaxWebhookBodyBytes = 2 << 20` (2 MiB) cap request bodies via `http.MaxBytesReader`, returning HTTP 413 (`ErrRequestTooLarge`) on overflow.

### Git Webhooks (`webhook.go`)

- `GitHubPushPayload`: Models `ref`, `after`, `repository`, and `head_commit`.
- `VerifyGitHubSignature(payload []byte, signature, secret string) bool`: Constant-time HMAC-SHA256 verification of `X-Hub-Signature-256`.
- `IsValidCommitSHA(sha string) bool`: Validates 7–64 hex characters or `"head"`.
- `GitCloneRunner`: Package-level shallow clone (`git clone --depth 1 -b <branch> -- <repoURL> <targetDir>`), rejecting hyphen-prefixed arguments.

### Startup Workload Restoration (`restore.go`)

- `RestoreTimeout = 30 * time.Second`.
- `(*Server).RestoreWorkloads(ctx context.Context) []RestoreResult`: Queries `store.ListRestoreTargets()`, re-runs `admitLaunch` and `auditLaunch` under the current isolation policy, verifies the binary exists as an executable regular file matching its recorded SHA-256 (`ArtifactSHA256`), allocates a fresh port, probes health, and updates the gateway route.

## Realistic Usage Example

```go
package main

import (
	"log"
	"net/http"

	"github.com/krewire/services/cloud/api"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/gateway"
	"github.com/krewire/services/cloud/runner"
	"github.com/krewire/services/cloud/supervisor"
)

func main() {
	store := controlplane.NewMemoryStore()
	srv := api.NewServer(api.Config{
		Store:      store,
		Builder:    runner.NewBuilder(),
		Supervisor: supervisor.NewSupervisor(20000),
		Router:     gateway.NewRouter("krewire.dev"),
		BaseDomain: "krewire.dev",
		SourceRoot: "/var/lib/krewire/sources",
		DevAuth:    true,
	})

	log.Fatal(http.ListenAndServe(":8443", srv.Handler()))
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/api
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
