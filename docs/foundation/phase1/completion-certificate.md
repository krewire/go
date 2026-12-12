---
title: "Phase 1 Completion Certificate"
description: "Evidence for Phase 1 (issues #170-#176) and the handoff to Phase 2."
date: "2026-12-11"
---

# Phase 1 Completion Certificate (#176)

**Status: prepared, awaiting maintainer sign-off.** The evidence below was
produced by the change set on branch `fino-p1`; the signature block must be
completed by a Krewire maintainer after review and merge. Two acceptance
items depend on the separate `krew` repository and are listed as open.

| Step | Issue | Deliverable | Evidence | Status |
| :--- | :--- | :--- | :--- | :--- |
| 00 Feasibility | #170 | Baselines, go/no-go | [feasibility-report.md](./feasibility-report.md) | Done; keep-alive connection *migration* is NO-GO (drain instead) |
| 01 Requirements | #171 | Contracts | [contracts.md](./contracts.md) | Done |
| 02 Architecture | #172 | Interfaces, CAS layout, handoff protocol | [architecture.md](./architecture.md) | Done |
| 03 Implementation | #173 | `runtime/{supervisor,pool,governor}`, `workgraph/{cas,hermetic}`, `lifecycle/handoff` | `go vet` clean, `CGO_ENABLED=0` builds for linux/darwin/windows | Done (engines in core; CLI in krew) |
| 04 Testing | #174 | Stress, reproducibility, CAS, handoff, race | [verification-report.md](./verification-report.md) | Done; all targets met |
| 05 Release | #175 | krew wiring, cross-compile matrix | [krew integration](../../tools/krew/phase1-integration.md), `hermetic.BuildMatrix` | Library done; `krew` wiring and canary `v0.1.0-canary.1` **open** |
| 06 Operations | #176 | Runbooks, daily parity CI, health hooks | [operational visibility §10-12](../../guides/operational-visibility-and-recovery.md), `.github/workflows/reproducibility.yaml`, `Runner.HealthHandler`, `pool.Stats.Saturated` | Done; first scheduled CI run pending merge |

## Exit criteria for handoff to Phase 2

- [x] All Phase 1 packages are Go standard library only and CGO-free.
- [x] Zero data races under `go test -race` in `runtime`, `lifecycle`, `workgraph`.
- [x] 1,000,000 tasks with no goroutine leak; 52/52 identical builds; 86.7% incremental hit rate; 100.00% request success through handoff.
- [ ] `krew build` / `krew dev` / `krew cache` wired to the engines (krew repository).
- [ ] Canary `v0.1.0-canary.1` published and verified.
- [ ] Daily reproducibility workflow green on Linux, macOS and Windows hosts.

## Known limitations carried into Phase 2

- Established keep-alive connections are drained, not migrated.
- Pool `Submit` allocates ~190 B per task (`Go` ~78 B); optimization target.
- CAS keys hash file bytes; a too-narrow `Spec.Inputs` gives stale restores.
- Copy-on-write restore is hard-link based; reflink (`clonefile`, `FICLONE`)
  would need non-stdlib or raw syscalls and is deferred.

## Sign-off

| Role | Name | Date | Signature |
| :--- | :--- | :--- | :--- |
| Core maintainer | | | |
| krew maintainer | | | |
