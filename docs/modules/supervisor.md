# `supervisor` — Workload Process Supervision, Isolation & Linux Sandbox

**Import path:** `github.com/krewire/services/cloud/supervisor`  
**Source directory:** `cloud/supervisor/`

## Purpose & PaaS Role

`supervisor` manages the full runtime lifecycle of compiled workload binaries: local TCP port allocation, process spawning under an enforced `Isolation` policy, HTTP health probing (`/healthz` then `/`), zero-downtime blue/green swaps (`Swap`), exponential-backoff crash restarts (up to 5 restarts in 5 minutes), graceful `SIGTERM` → `SIGKILL` draining (`Stop`, `DrainAll`), and resource usage reporting (`Usage`).

For threat models and OS-level details, see [Tenant Workload Isolation Boundary](../tenant-isolation-boundary.md).

## Architectural Position

- **Layer:** Layer 4 (PaaS subsystem).
- **Dependencies (`go.mod`):** Go standard library plus `golang.org/x/sys` (for Linux `prlimit(2)`, namespaces, cgroups, and seccomp).
- **Layering rules (`conformance/layering_test.go`):** Leaf subsystem; must never import `api`, `cmd`, or `internal`.

## Core Concepts & APIs

### Process Lifecycle (`supervisor.go`)

- `ProcessState`: `StateStarting`, `StateHealthy`, `StateCrashed`, `StateStopped`.
- `Supervisor` (`NewSupervisor(startPort int) *Supervisor`, defaults to `DefaultStartPort = 12000`).
- `Start(ctx, id, projectID, binaryPath, env)` & `StartWithOptions(ctx, StartOptions)`: Allocates a free `127.0.0.1` port (`MaxPortSearchAttempts = 500`), spawns the binary with sanitized environment (`WorkloadEnv`), probes `http://127.0.0.1:<port>/healthz` then `/` (`DefaultProbeTimeout = 5s`), and starts `monitorProcess`.
- `Swap(ctx, opts, onSwap func(newPort int) error)`: Starts the new instance, invokes `onSwap(newInst.Port)` to atomically switch the `gateway.Router`, and drains the previous healthy instance (`DefaultDrainTimeout = 15s`).
- `Stop`, `StopWithTimeout`, `DrainAll(timeout)`: Sends `SIGTERM` and escalates to `SIGKILL` after `drainTimeout`.
- `GetInstance`, `ListInstances`, `HealthyInstance`, `Usage(id)`, `CheckMemoryLimit`, `ReadProcessMemoryMB`.

### Isolation Modes & Admission (`isolation.go`, `env.go`, `rlimit_linux.go`)

- `IsolationMode`:
  - `IsolationModeTrustedOnly` (`"trusted_only"`, default): `Admit(trusted)` allows trusted tenants as `ProfileHostProcess` (`"host_process"`) and rejects untrusted tenants with `ErrUntrustedTenantDeploymentRejected`.
  - `IsolationModeStrictEnforced` (`"strict_enforced"`): `Admit(trusted)` always returns `ProfileNamespaceSandbox` (`"namespace_sandbox"`). `SetIsolation` runs a real probe sandbox preflight and fails closed (`ErrMissingIsolationPrerequisites`) if the host cannot enforce it.
  - `IsolationModePermissiveDev` (`"permissive_dev"`): Runs all tenants as `ProfileHostProcess` (only allowed by `server` when `CLOUD_DEV_AUTH=true`).
- `IsolationFromEnv(getenv)` reads `CLOUD_ISOLATION_MODE`, `CLOUD_WORKLOAD_UID`, `CLOUD_WORKLOAD_GID`, `CLOUD_WORKLOAD_HOME`, `CLOUD_WORKLOAD_RLIMIT_NOFILE`, `CLOUD_WORKLOAD_RLIMIT_NPROC`, `CLOUD_WORKLOAD_RLIMIT_AS_MB`, plus `SandboxPolicyFromEnv`.
- `WorkloadEnv(host, project, port, homeOverride)`: Passes only `WorkloadEnvPassthrough` (`PATH`, `HOME`, `TMPDIR`, `TZ`, `LANG`, `SSL_CERT_FILE`, `SSL_CERT_DIR`), project env vars, and `PORT=<port>` last so project vars cannot override the allocated port.

### Linux Namespace Sandbox & Egress Proxy (`sandbox.go`, `egress.go`, `sandbox_linux.go`, `seccomp_linux*.go`)

- `SandboxPolicy` (`DefaultSandboxPolicy()`): Enforces kernel limits via cgroup v2 and size-limited tmpfs:
  - `MemoryMB` (`DefaultSandboxMemoryMB = 512`, min 16)
  - `CPUPercent` (`DefaultSandboxCPUPercent = 100`)
  - `PIDs` (`DefaultSandboxPIDs = 256`, min 8)
  - `TmpMB` (`DefaultSandboxTmpMB = 64`)
  - `EgressAllow` (`[]EgressRule`), `CgroupRoot`, `StateDir`.
- `EgressProxy` (`ParseEgressRules`, `Authorize`, `Serve`): Host-side HTTP/CONNECT proxy reached from inside the sandbox's isolated network namespace over a Unix socket. Rejects non-allow-listed destinations (`ErrEgressDenied`) and blocks host-name rules that resolve to loopback, private, link-local, or shared/benchmarking IP ranges (DNS rebinding protection).

## Realistic Usage Example

```go
package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/krewire/services/cloud/supervisor"
)

func main() {
	sup := supervisor.NewSupervisor(20000)
	iso, err := supervisor.IsolationFromEnv(os.Getenv)
	if err != nil {
		log.Fatal(err)
	}
	if err := sup.SetIsolation(iso); err != nil {
		log.Fatal(err)
	}

	if _, err := sup.Admit(true); err != nil {
		log.Fatal(err)
	}

	inst, err := sup.StartWithOptions(context.Background(), supervisor.StartOptions{
		ID:           "dep_001",
		ProjectID:    "prj_001",
		BinaryPath:   "/var/lib/krewire/dist/app",
		AutoRestart:  true,
		ProbeTimeout: 5 * time.Second,
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("healthy on port %d (pid=%d profile=%s)\n", inst.Port, inst.PID, inst.Profile)
	sup.DrainAll(5 * time.Second)
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/supervisor
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
