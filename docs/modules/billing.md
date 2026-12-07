# `billing` — Plan Tiers, Quotas & Usage Metering

**Import path:** `github.com/krewire/services/cloud/billing`  
**Source directory:** `cloud/billing/`

## Purpose & PaaS Role

`billing` defines Krewire Cloud's subscription plan tiers, canonical resource quota limits, and an in-memory usage meter. It provides a single source of truth for plan capacities (`MaxProjects`, `MaxMemoryMB`, `MaxBandwidthGB`, `BuildMinutes`) and thread-safe bandwidth/project quota checks.

> **Current wiring status:** `server` instantiates `billing.NewMeter()` and passes it into `api.Config.Meter`, while `controlplane` currently enforces per-tenant project count limits directly via `Tenant.MaxProjects`.

## Architectural Position

- **Layer:** Layer 4 (PaaS subsystem).
- **Dependencies (`go.mod`):** 100% Go standard library (`errors`, `sync`, `time`). Zero external dependencies.
- **Layering rules (`conformance/layering_test.go`):** Leaf subsystem; must never import `api`, `cmd`, or `internal`.

## Core Concepts & APIs (`quota.go`)

### Plan Tiers & Default Limits

`PlanTier` defines four tiers:

- `PlanFree` (`"free"`): 5 projects, 512 MB RAM, 100 GB bandwidth, 300 build minutes.
- `PlanPro` (`"pro"`): 25 projects, 2048 MB RAM, 500 GB bandwidth, 1500 build minutes.
- `PlanTeam` (`"team"`): 100 projects, 8192 MB RAM, 2000 GB bandwidth, 5000 build minutes.
- `PlanEnterprise` (`"enterprise"`): 1000 projects, 65536 MB RAM, 50000 GB bandwidth, 50000 build minutes.

These are stored in the exported `DefaultLimits` map (`map[PlanTier]QuotaLimits`).

### Usage Tracking & Quota Checks

- `TenantUsage`: Tracks `TenantID`, `Plan`, `ActiveProjects`, `UsedBandwidthGB`, `UsedBuildMins`, and `CycleStart`.
- `Meter` (`NewMeter() *Meter`): Thread-safe in-memory meter guarded by `sync.RWMutex`.
  - `GetOrCreateUsage(tenantID string, plan PlanTier) *TenantUsage`: Lazily initializes a `TenantUsage` record with `CycleStart: time.Now().UTC()`.
  - `CheckCanCreateProject(tenantID string, plan PlanTier, currentProjects int) error`: Returns `ErrProjectLimitExceeded` if `currentProjects >= limits.MaxProjects` (unknown plans fall back to `PlanFree`).
  - `RecordBandwidth(tenantID string, gb int64) error`: Increments `UsedBandwidthGB` and returns `ErrBandwidthExceeded` if it exceeds `DefaultLimits[u.Plan].MaxBandwidthGB`.

### Sentinel Errors

- `ErrProjectLimitExceeded`: `"project limit exceeded for current plan"`
- `ErrBandwidthExceeded`: `"bandwidth quota exceeded for current cycle"`

## Realistic Usage Example

```go
package main

import (
	"fmt"
	"log"

	"github.com/krewire/services/cloud/billing"
)

func main() {
	meter := billing.NewMeter()
	usage := meter.GetOrCreateUsage("ten_acme", billing.PlanPro)
	fmt.Printf("Tenant %s on %s plan (cycle started %s)\n", usage.TenantID, usage.Plan, usage.CycleStart)

	if err := meter.CheckCanCreateProject("ten_acme", billing.PlanPro, 10); err != nil {
		log.Fatalf("quota check failed: %v", err)
	}

	if err := meter.RecordBandwidth("ten_acme", 42); err != nil {
		log.Fatalf("bandwidth check failed: %v", err)
	}
}
```

## Verification

```bash
cd /home/krewire/workspace/krewire/cloud/billing
gofmt -l .
go vet ./...
go test -v ./...
CGO_ENABLED=0 go build ./...
```
