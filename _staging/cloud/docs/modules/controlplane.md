# `controlplane` — Tenant, Project, Deployment & Log State Store

**Import path:** `github.com/krewire/services/cloud/controlplane`  
**Source directory:** `cloud/controlplane/`

## Purpose & PaaS Role

`controlplane` is the state persistence and log-distribution backbone of Krewire Cloud. It stores tenants, projects, deployments, built artifact metadata (path + SHA-256 digest), launch provenance, and paginated deployment logs. It also provides real-time pub/sub log streaming (`LogBroadcaster`) and batched SQLite log persistence (`LogBatcher`) to eliminate write-lock contention during noisy builds.

## Architectural Position

- **Layer:** Layer 4 (PaaS subsystem).
- **Dependencies (`go.mod`):** Pure Go standard library plus `modernc.org/sqlite` (via `github.com/krewire/hub/sqlite` in `sqlite.go`) for CGO-free embedded SQLite.
- **Layering rules (`conformance/layering_test.go`):** Must never import `api`, `cmd`, `internal`, or `agentruntime`.

## Core Concepts & APIs

### Domain Models (`models.go`, `provenance.go`)

- `Tenant`: Account/organization with `ID`, `Name`, `Plan` (`free`, `pro`, `team`, `enterprise`), `MaxProjects`, `MemoryLimitMB`, `MaxBandwidthGB`, `WebhookSecret`, `ExternalID` (unique external link such as `"auth:tenant:<id>"`), and `IsTrusted` (controls host-process eligibility under `trusted_only` isolation).
- `Project`: Application record with `ID`, `TenantID`, `Name`, `Slug` (globally unique across tenants because it names `<slug>.<CLOUD_DOMAIN>`), `Kind`, `Env`, `CustomDomain`, `ActivePort`, `ActiveDeploymentID`, and `DesiredState` (`DesiredUnset`, `DesiredRunning`, `DesiredStopped`).
- `Deployment`: Build and run record with `ID`, `ProjectID`, `TenantID`, `CommitSHA`, `Status` (`StatusQueued`, `StatusBuilding`, `StatusRunning`, `StatusFailed`, `StatusStopped`), `Port`, `URL`, `ArtifactPath` (`json:"-"`), `ArtifactSHA256`, `FailureReason`, and `Provenance` (`*LaunchProvenance`).
- `LaunchProvenance` (`provenance.go`): Records `Origin` (`OriginAPI`, `OriginConsole`, `OriginToolchain`, `OriginAgent`, `OriginGitWebhook`), `ActorID`, `SessionID`, `Client`, `TaskID`, `AgentID`, `AgentRunID`, `ApprovalID`, `ApprovalDecision`, `ApprovedBy`, `PolicyContext`, `IsolationMode`, and `IsolationProfile`.
- `RestoreTarget`: Pairs a `Project` whose `DesiredState == DesiredRunning` with its active `Deployment`.

### Persistence Contract & Implementations (`store.go`, `sqlite.go`)

`Store` defines the persistence contract implemented by both `MemoryStore` (`NewMemoryStore()`) and `SQLiteStore` (`NewSQLiteStore(dbPath string)`):

- **Tenants:** `CreateTenant`, `GetTenant`, `SetTenantTrusted`, `IsTenantTrusted`, `GetOrCreateTenantByExternalID` (atomic lookup-or-create).
- **Projects:** `CreateProject` (enforces global slug uniqueness via `ErrSlugTaken` / `ErrDuplicateSlug` and `tenant.MaxProjects` via `ErrQuotaExceeded`), `GetProject` (tenant-scoped), `GetProjectBySlug`, `ListProjects`.
- **Deployments:** `CreateDeployment`, `UpdateDeploymentStatus`, `GetDeployment`, `SetDeploymentArtifact`, `SetDeploymentProvenance`, `ActivateDeployment` (atomically marks the deployment running, updates `ActiveDeploymentID`/`DesiredState`/`ActivePort`, and stops the previous active deployment), `FailDeployment`, `ListRestoreTargets`.
- **Logs:** `AppendDeploymentLog`, `AppendDeploymentLogs`, `GetDeploymentLogs` (supports `LogQueryOptions{Limit, Offset, AfterID}` with `DefaultDeploymentLogsLimit = 500` and `MaxDeploymentLogsLimit = 10000`).
- `SQLiteStore` configures `PRAGMA journal_mode=WAL`, `busy_timeout=5000`, `foreign_keys=ON`, and `DefaultDBPath()` (`CLOUD_DB_PATH` or `./cloud.db`).

### Real-Time & Batched Logging (`logs.go`, `log_batcher.go`)

- `LogBroadcaster` (`NewLogBroadcaster()`): Non-blocking in-memory pub/sub (`Subscribe`, `Unsubscribe`, `Publish`, `CloseDeployment`, `SubscriberCount`) delivering `LogEntry` events to SSE listeners.
- `LineWriter` (`NewLineWriter(onLine func(string))`): `io.Writer` adapter that splits build/process output on `\n` and dispatches complete lines (with `Flush()` for trailing bytes).
- `LogBatcher` (`NewLogBatcher(store, deploymentID, opts...)`): Buffers log lines and flushes them in chunks via `Store.AppendDeploymentLogs` when reaching `DefaultLogBatchSize` (`100`), every `DefaultLogFlushInterval` (`250ms`), or on `Flush()`/`Close()`. Re-queues lines on transient store errors up to `10_000` lines. Options: `WithLogBatchSize`, `WithLogFlushInterval`, `WithLogBatcherErrorHandler`.

## Realistic Usage Example

```go
package main

import (
	"fmt"
	"log"

	"github.com/krewire/services/cloud/controlplane"
)

func main() {
	store, err := controlplane.NewSQLiteStore(":memory:")
	if err != nil {
		log.Fatal(err)
	}
	defer store.Close()

	ten, err := store.GetOrCreateTenantByExternalID("auth:tenant:acme", "Acme Corp", "pro")
	if err != nil {
		log.Fatal(err)
	}

	proj, err := store.CreateProject(ten.ID, "Hello API", "hello-api", "app", map[string]string{"ENV": "prod"})
	if err != nil {
		log.Fatal(err)
	}

	dep, err := store.CreateDeployment(ten.ID, proj.ID, "a1b2c3d")
	if err != nil {
		log.Fatal(err)
	}

	batcher := controlplane.NewLogBatcher(store, dep.ID)
	_ = batcher.Write("building binary...")
	_ = batcher.Close()

	prev, err := store.ActivateDeployment(dep.ID, 20001, "https://hello-api.krewire.dev")
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("activated %s (previous=%q)\n", dep.ID, prev)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/controlplane
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
