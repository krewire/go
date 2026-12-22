# Proposed issue edits for krewire/go#860

Nothing here has been applied. Each block is an exact text replacement in the
issue body (or title where stated). The inventory and owner decisions are in
`docs/roadmap/repository-ownership.md` (krewire/go, branch `fino`).

Conventions used in new text:
- "krewire/go#860" is the stable link for the ownership decision.
- Packages are written as `pkg.krewire.com/go/...` paths or as directories of krewire/go.

## 1. Roadmap links to krewire/internal (go#159 to go#183)

### go#159 — [P0] Establish an evidence-based architecture-drift baseline

Replace:

```text
[Q1 2027 — Phase 0, Step 00: Architecture Drift Research](https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-00-drift-research.md)
```

With:

```text
Q1 2027 — Phase 0, Step 00: Architecture Drift Research. This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#160 — [P0] Define the process-escape threat model and execution containment requirements

Replace:

```text
[Q1 2027 — Phase 0, Step 01: Process Escape Research](https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-01-sandbox-research.md)
```

With:

```text
Q1 2027 — Phase 0, Step 01: Process Escape Research. This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#161 — [P0] Formalize the six-layer architecture and dependency invariants

Replace:

```text
[Q1 2027 — Phase 0, Step 02: Layering Invariant Formulation](https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-02-layering-invariants.md)
```

With:

```text
Q1 2027 — Phase 0, Step 02: Layering Invariant Formulation. This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#162 — [P0][Decision] Resolve project configuration contract: krewire.yaml vs zero-config

Replace:

```text
[Q1 2027 — Phase 0, Step 03: Project Manifest Contract & Engine](https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-03-manifest-contract.md)
```

With:

```text
Q1 2027 — Phase 0, Step 03: Project Manifest Contract & Engine. This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (decision) and krewire/krew (CLI) (krewire/go#860).
```

### go#163 — [P0] Enforce SafeRoot confinement for all agent-controlled workspace mutations

Replace:

```text
[Q1 2027 — Phase 0, Step 04: Filesystem SafeRoot Confinement](https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-04-saferoot-boundary.md)
```

With:

```text
Q1 2027 — Phase 0, Step 04: Filesystem SafeRoot Confinement. This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#164 — [P0] Enforce least-privilege child-process execution and bounded lifecycles

Replace:

```text
[Q1 2027 — Phase 0, Step 05: Least-Privilege Process Sandboxing](https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-05-process-sandbox.md)
```

With:

```text
Q1 2027 — Phase 0, Step 05: Least-Privilege Process Sandboxing. This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#165 — [P0] Resolve secrets dynamically and redact process output before capture

Replace:

```text
[Q1 2027 — Phase 0, Step 06: Dynamic Secret Hygiene & Stream Masking](https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-06-secret-hygiene.md)
```

With:

```text
Q1 2027 — Phase 0, Step 06: Dynamic Secret Hygiene & Stream Masking. This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#166 — [P0] Implement a reusable AST architecture-boundary enforcer

Replace:

```text
[Q1 2027 — Phase 0, Step 07: Shift-Left AST Boundary Enforcer](https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-07-boundary-enforcer.md)
```

With:

```text
Q1 2027 — Phase 0, Step 07: Shift-Left AST Boundary Enforcer. This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#167 — [P0] Integrate and enforce the Phase 0 conformance gate

Replace:

```text
[Q1 2027 — Phase 0, Step 08: Conformance Gate & Handoff](https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-08-conformance-gate.md)
```

With:

```text
Q1 2027 — Phase 0, Step 08: Conformance Gate & Handoff. This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#168 — [P0] Package and release Phase 0 boundary enforcement and pre-commit hooks

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-05-deployment-and-release.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go; a linked krewire/krew Issue if hooks ship through the CLI (krewire/go#860).
```

### go#169 — [P0] Operationalize Phase 0 boundary incident triage runbooks and living ADR sync

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-00-06-operations-and-maintenance.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#170 — [P1] Benchmark goroutine churn, heap ceilings, and CAS build caching feasibility

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-01-00-planning-and-feasibility.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#171 — [P1] Define structured concurrency contracts, fault boundaries, and hermetic build invariants

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-01-01-requirements-and-analysis.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#172 — [P1] Architect structured worker pools, Merkle CAS storage layout, and zero-downtime socket handoff

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-01-02-architecture-and-design.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#173 — [P1] Implement pure-Go worker pools, runtime memory governors, CAS caching, and socket handoff

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-01-03-implementation-and-build.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#174 — [P1] Verify concurrency stress resilience, bit-for-bit build reproducibility, and socket handoff

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-01-04-testing-and-qa.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#175 — [P1] Package and release hermetic build toolchain and live-reload dev runner in krew

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-01-05-deployment-and-release.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/krew (packaging) with krewire/go; create the linked krewire/krew Issue (krewire/go#860).
```

### go#176 — [P1] Operationalize CAS cache pruning runbooks, pool starvation alerts, and Phase 1 handoff

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-01-06-operations-and-maintenance.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#177 — [P2] Profile flaky test pathologies, virtual clock feasibility, and AST mutation throughput

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-02-00-planning-and-feasibility.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#178 — [P2] Define deterministic virtual time contracts, perturbation rules, and mutation score thresholds

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-02-01-requirements-and-analysis.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#179 — [P2] Architect priority queue virtual clock, perturbation interceptor, and AST mutation pipeline

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-02-02-architecture-and-design.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#180 — [P2] Implement pure-Go virtual clock (synctime), schedule perturbator, quarantine runner, and AST mutator

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-02-03-implementation-and-build.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#181 — [P2] Verify virtual time determinism, perturbation race detection, and mutation scoring accuracy

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-02-04-testing-and-qa.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

### go#182 — [P2] Package and release krew test --virtual-time --mutate CLI and CI test-gate action

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-02-05-deployment-and-release.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/krew (`krew test` flags) and krewire/go (`testing/cmd/testgate`); create the linked krewire/krew Issue (krewire/go#860).
```

### go#183 — [P2] Operationalize quarantine test rehabilitation runbooks, mutation triage, and Phase 2 handoff

Replace:

```text
https://github.com/krewire/internal/blob/main/docs/roadmap/2027/Q1/2027-Q1-02-06-operations-and-maintenance.md
```

With:

```text
This Issue is the roadmap item; the former roadmap file in `krewire/internal` is no longer available. Owner: krewire/go (krewire/go#860).
```

## 2. ui/tui repository scope, 2026-Q3 (go#240 to go#267)

Applies to every issue go#240 to go#267 (28 issues).

Replace:

```text
- **Repository Scope**: `ui` and `tui` repositories (`github.com/krewire/ui/*`, `github.com/krewire/tui/*`)
```

With:

```text
- **Repository Scope**: krewire/go, `ui/` and `tui/` modules (`pkg.krewire.com/go/ui/*`, `pkg.krewire.com/go/tui/*`). The former `krewire/ui` and `krewire/tui` repositories no longer exist (krewire/go#860).
```

For go#252 and go#266 append to the new line: ` CLI integration is tracked in a linked krewire/krew Issue.`

go#259 title and body:

Replace:

```text
Publish github.com/krewire/ui/* Go packages and documentation component gallery
```

With:

```text
Publish pkg.krewire.com/go/ui/* Go packages and documentation component gallery
```

## 3. ui/tui scope, 2027-Q3 (go#373 to go#414)

Applies to every issue go#373 to go#414 (42 issues).

Replace:

```text
- **Repository Scope**: Krewire digital SDLC ecosystem (`ui`, `krew`, `krewire`, `tui`, `agent`)
```

With:

```text
- **Repository Scope**: krewire/go (`ui/`, `tui/`, `web/` modules); CLI packaging in krewire/krew; agent work in krewire/agent. One linked Issue per owning repository (krewire/go#860).
```

Replace:

```text
- [ ] Enforce ADR-003 Model C package-based component distribution (`github.com/krewire/ui/*`).
```

With:

```text
- [ ] Enforce ADR-003 Model C package-based component distribution (`pkg.krewire.com/go/ui/*`).
```

go#392 title and body:

Replace:

```text
Publish github.com/krewire/ui/components packages and release KrewireCSS CLI in krew
```

With:

```text
Publish pkg.krewire.com/go/ui/components packages and release KrewireCSS CLI in krew
```

go#406 title and body (optional clarity):

Replace:

```text
release TUI cockpit in krew and tui
```

With:

```text
release TUI cockpit in krew and the tui module of krewire/go
```

go#411: ownership of the "AI component generator in agent" needs a maintainer decision (krewire/agent or krewire/go `ai/`). No text change proposed until decided.

## 4. hub scope, 2027-Q2 (go#331 to go#372)

Applies to every issue go#331 to go#372 (42 issues).

Replace:

```text
- **Repository Scope**: Krewire digital SDLC ecosystem (`krew`, `krewire`, `hub`, `cloud`)
```

With:

```text
- **Repository Scope**: krewire/go (`data/*`, `data/orm`); CLI work in krewire/krew; Cloud work in krewire/cloud. One linked Issue per owning repository (krewire/go#860).
```

Replace:

```text
- [ ] Enforce ADR-004 Port & Adapter boundary (third-party drivers strictly isolated in `hub/*`).
```

With:

```text
- [ ] Enforce the Port & Adapter boundary: third-party code only as verified official drivers, each in a narrowly scoped integration package with a recorded exception (krewire/go#859).
```

Replace:

```text
- Strict Port & Adapter driver decoupling (`hub/*` isolation).
```

With:

```text
- Strict Port & Adapter driver decoupling (official-driver exceptions only, krewire/go#859).
```

go#346 title and the matching sentence in the body:

Replace:

```text
Specify hub boundary isolation rules and connection supervisor reconnect contracts
```

With:

```text
Specify driver integration boundary rules and connection supervisor reconnect contracts
```

go#347 title and the matching sentence in the body:

Replace:

```text
Design pluggable database adapters architecture in hub for SQLite, Postgres, MySQL, and Redis
```

With:

```text
Design pluggable database adapters architecture in the data module for SQLite, Postgres, MySQL, and Redis
```

go#348 title and the matching sentence in the body:

Replace:

```text
Implement pluggable hub adapters and resilient connection pool supervisor
```

With:

```text
Implement pluggable database adapters in the data module and resilient connection pool supervisor
```

go#350 title and the matching sentence in the body:

Replace:

```text
Publish hub database adapters and release dynamic connection supervisor in krewire/orm
```

With:

```text
Publish data-module database adapters and release dynamic connection supervisor in data/orm
```

For go#357 and go#371 also create the linked krewire/krew Issue for the CLI part.

## 5. 2029 items naming hub packages

### go#760 (title and Description line)

Replace:

```text
sovereign proxy mirror registry in hub/resolver
```

With:

```text
sovereign proxy mirror registry in core/resolver
```

### go#683 (title and Description line) — needs maintainer decision first

Replace:

```text
and HSM adapter in hub/hsm
```

With:

```text
and HSM adapter (placement pending maintainer decision, krewire/go#860)
```

### go#686 (title and Description line) — needs maintainer decision first

Replace:

```text
updating auth and hub platforms
```

With:

```text
updating the auth platform (HSM adapter placement pending maintainer decision, krewire/go#860)
```

### go#725 (title and Description line) — needs maintainer decision first

Replace:

```text
external solver bridge adapter in hub/z3
```

With:

```text
external solver bridge adapter (placement pending maintainer decision; not an official driver under krewire/go#859)
```

### go#728 (title and Description line) — needs maintainer decision first

Replace:

```text
updating krewire and hub modules
```

With:

```text
updating the affected krewire/go modules
```

## 6. Commerce EPIC go#833 and children

### go#833 — [EPIC] Commerce capabilities proven in the Niaga reference platform

Replace:

```text
| 10a | Section-based landing page components | `krewire/ui` | P1 | krewire/ui#13 |
```

With:

```text
| 10a | Section-based landing page components | krewire/go `ui/components` (landing pack) | P1 | present in `ui/components` (formerly krewire/ui#13); maintainer to confirm completion |
```

Replace:

```text
| 12 | Tracking pixels and consent | `krewire/web` + `krewire/ui` | P2 | #845 |
```

With:

```text
| 12 | Tracking pixels and consent | krewire/go `web` + `ui` | P2 | #845 |
```

Replace:

```text
- Core stays 100% Go standard library and CGO-free, with downward-only layering (ADR-001).
```

With:

```text
- Core uses the Go standard library, first-party Krewire libraries, and recorded official-driver exceptions only (#859); it stays CGO-free with downward-only layering (ADR-001).
```

Replace:

```text
- Third-party SDKs and drivers live in `krewire/hub` as adapters. Plain HTTPS integrations written with the standard library may live in core; `commerce/midtrans.go` is the precedent.
```

With:

```text
- Third-party code is limited to verified official drivers, each kept in a narrowly scoped integration package with a recorded exception (#859). There is no separate adapter repository (#860). Plain HTTPS integrations written with the standard library may live in core; `commerce/midtrans.go` is the precedent.
```

Replace:

```text
- [ ] krewire/ui#13 — Section-based landing page components (P1)
```

With:

```text
- [ ] krewire/go `ui/components` landing pack (formerly krewire/ui#13) — Section-based landing page components (P1); maintainer to confirm completion
```

### go#834 — [Commerce][P0] Provider-neutral payment contract with status-confirmed settlement

Replace:

```text
(in-memory implementation in core; database implementations in `hub`).
```

With:

```text
(in-memory implementation in core; database implementations in applications or a narrowly scoped integration package, see #859).
```

### go#838 — [Commerce][P1] Catalog: products, variants, order bumps, coupons and checkout design

Replace:

```text
- `krewire/ui` has a `form` module with
```

With:

```text
- The `ui` module of krewire/go has a `form` package with
```

Replace:

```text
Database implementations belong in `hub` or in applications.
```

With:

```text
Database implementations belong in applications or in a narrowly scoped integration package (#859).
```

Replace:

```text
(krewire/ui#13, #843)
```

With:

```text
(`ui/components` landing pack, #843)
```

### go#843 — [Web][P1] Landing page section model and SSR/SSG renderer

Replace:

```text
using the section components from krewire/ui#13.
```

With:

```text
using the section components in `ui/components` (landing pack; formerly krewire/ui#13).
```

Replace:

```text
Depends on: #842, krewire/ui#13.
```

With:

```text
Depends on: #842, `ui/components` landing pack (formerly krewire/ui#13).
```

### go#845 — [Web][P2] Tracking pixels and consent

Replace:

```text
and `krewire/ui` (element event attributes).
```

With:

```text
and `ui` (element event attributes), both in krewire/go.
```

Replace:

```text
The landing components (krewire/ui#13)
```

With:

```text
The landing components (`ui/components` landing pack)
```

Replace:

```text
5. Event attributes on buttons and forms in `krewire/ui`, coordinated with krewire/ui#13.
```

With:

```text
5. Event attributes on buttons and forms in `ui/components`.
```

Replace:

```text
Adapters for the platforms' conversion APIs belong in `hub`.
```

With:

```text
Adapters for the platforms' conversion APIs use the standard library; a third-party SDK needs an approved official-driver exception (#859).
```

Replace:

```text
Depends on: krewire/ui#13, #843.
```

With:

```text
Depends on: `ui/components` landing pack, #843.
```

### go#852 — [Commerce][P2] Shipping-rate provider interface

Replace:

```text
It is written with the standard library from official docs, or placed in `hub` if it needs third-party dependencies.
```

With:

```text
It is written with the standard library from official docs; a third-party dependency is allowed only as a verified official driver in a narrowly scoped integration package with a recorded exception (#859).
```

### go#854 — [Auth][P1] Single-use SSO handoff tokens and signed service-to-service requests

Replace:

```text
persistent implementations live in `hub` (for example Redis or Postgres).
```

With:

```text
persistent implementations (for example Redis or Postgres) use the `data` drivers of krewire/go or live in applications.
```

### go#855 — [Commerce][P2] WhatsApp customer-service channel: inbox, broadcast and opt-out

Replace:

```text
- [ ] The Cloud API adapter is standard-library only, or is placed in `hub` with the reason stated if it needs a third-party dependency.
```

With:

```text
- [ ] The Cloud API adapter is standard-library only; a third-party dependency needs an approved official-driver exception in a narrowly scoped integration package (#859).
```

Replace:

```text
If the community wants one, it belongs in `hub`, clearly labelled with the provider terms-of-service risk.
```

With:

```text
It is out of scope for the Krewire libraries; wherever the community publishes one, it must be clearly labelled with the provider terms-of-service risk.
```

## 7. Links to krewire/internal decision issues

### go#831 — [Docs][P1] Reconcile canonical license-boundary policy with current repository inventory

Replace:

```text
- Ecosystem-wide capability and traceability work is coordinated by [Internal #14](https://github.com/krewire/internal/issues/14).
```

With:

```text
- Ecosystem-wide capability and traceability work was coordinated by `krewire/internal#14`, which is no longer available; this Issue now coordinates it (pending maintainer decision, krewire/go#860).
```

Replace:

```text
, and [Internal #14](https://github.com/krewire/internal/issues/14).
```

With:

```text
, and [Krewire.github.io #22](https://github.com/krewire/krewire.github.io/issues/22).
```

### go#832 — [P1][Release] Make Core source archive workspace-complete or explicitly standalone

Replace:

```text
- [Core #162 — Project configuration contract decision](https://github.com/krewire/krewire/issues/162)
- [Internal #14 — Ecosystem capability map](https://github.com/krewire/internal/issues/14)
```

With:

```text
- [Core #162 — Project configuration contract decision](https://github.com/krewire/go/issues/162)
- [krewire/go#831 — license and repository inventory](https://github.com/krewire/go/issues/831) (formerly `krewire/internal#14`, no longer available)
```

### go#829 — [Research Evidence][P1] Reconcile developer validation and performance claims with reproducible artifacts

Replace:

```text
- [Internal #14 — Versioned ecosystem capability map](https://github.com/krewire/internal/issues/14)
```

With:

```text
- `krewire/internal#14` — Versioned ecosystem capability map (repository no longer available; see krewire/go#831)
```

Replace:

```text
- [Internal #24 — Commercial willingness-to-pay validation](https://github.com/krewire/internal/issues/24)
```

With:

```text
- `krewire/internal#24` — Commercial willingness-to-pay validation (repository no longer available; new owner needs a maintainer decision, krewire/go#860)
```

### krew#27 — [Docs][P1] Reconcile Krew README and licensing policy with current MIT LICENSE

Replace:

```text
is tracked by [Internal #14](https://github.com/krewire/internal/issues/14).
```

With:

```text
was tracked by `krewire/internal#14` (no longer available) and is now coordinated in [krewire/go#831](https://github.com/krewire/go/issues/831).
```

Replace:

```text
- Coordinate the ecosystem-wide inventory with [Internal #14](https://github.com/krewire/internal/issues/14).
```

With:

```text
- Coordinate the ecosystem-wide inventory with [krewire/go#831](https://github.com/krewire/go/issues/831).
```

### krewire.com#48 — [Docs][P1] Clarify community guide licensing boundaries against current repository licenses

Replace:

```text
is tracked by [Internal #14](https://github.com/krewire/internal/issues/14).
```

With:

```text
was tracked by `krewire/internal#14` (no longer available) and is now coordinated in [krewire/go#831](https://github.com/krewire/go/issues/831).
```

Replace:

```text
the canonical boundary decision in [Internal #14](https://github.com/krewire/internal/issues/14).
```

With:

```text
the canonical boundary decision coordinated in [krewire/go#831](https://github.com/krewire/go/issues/831).
```

Replace:

```text
- [ ] The guide links to the canonical licensing/capability decision in Internal #14.
```

With:

```text
- [ ] The guide links to the canonical licensing/capability decision coordinated in krewire/go#831.
```

### krewire.github.io#22 — [Docs][P1] Align community portal description with current licensing boundaries

Replace:

```text
is coordinated in [Internal #14](https://github.com/krewire/internal/issues/14).
```

With:

```text
is coordinated in [krewire/go#831](https://github.com/krewire/go/issues/831) (formerly `krewire/internal#14`, no longer available).
```

Replace:

```text
- Link the change to the ecosystem license inventory in Internal #14.
```

With:

```text
- Link the change to the ecosystem license inventory in krewire/go#831.
```

go#829 evidence lines that cite commit `ee82e551` in `krewire/internal` are historical and stay. go#832 run-log evidence stays; note for the maintainer: `build-release.sh` now bundles only this checkout (`-repo krewire=.`), so the defect may already be fixed.

## 8. krewire/ui in krewire.com CI issues

### krewire.com#34 — [MCP][P1] Generate the remote component catalog from the authoritative 66-component UI source

Replace:

```text
The current `krewire/ui` repository contains **66 `.kiw` component files** under `components/`.
```

With:

```text
The `ui/components` package of krewire/go (formerly the `krewire/ui` repository) contains **66 `.kiw` component files**.
```

Replace:

```text
- Generate or synchronize the remote MCP catalog from `krewire/ui` at build/CI time.
```

With:

```text
- Generate or synchronize the remote MCP catalog from `ui/components` in krewire/go at build/CI time.
```

### krewire.com#51 — [P1][Release CI] Prevent nightly publication when required MCP catalog drift gate fails

Replace:

```text
runs `./scripts/sh/mcp-gates.sh` against `origin/main` of `krewire/ui`.
```

With:

```text
runs `./scripts/sh/mcp-gates.sh` against `origin/main` of `krewire/ui` (now `ui/components` in krewire/go; the gate was moved on the `fino` branch in 549954e).
```

### krewire.com#52 — [P1][CI] Align MCP workspace verification with the current UI module layout

Replace:

```text
but that directory does not exist in the checked-out `krewire/ui` revision.
```

With:

```text
but that directory does not exist in the checked-out `krewire/ui` revision. `krewire/ui` no longer exists; the components are in `ui/components` of krewire/go (gate moved on the `fino` branch in 549954e, pending merge to `main`).
```

Replace:

```text
- Compare every UI module path referenced by the gate with the current `krewire/ui` default branch.
```

With:

```text
- Compare every UI module path referenced by the gate with the current krewire/go default branch (`ui/`).
```

Replace:

```text
Coordinate with `krewire/ui` if the module layout changed intentionally.
```

With:

```text
The layout change was intentional: `krewire/ui` was absorbed into krewire/go (krewire/go#860).
```

## 9. Old krewire/krewire links (not counted in #860)

In go#139, go#142, go#162, go#829, go#830, go#832, go#856, go#857, krew#27, krewire.com#48, krewire.com#49 and krewire.github.io#22, replace every `https://github.com/krewire/krewire/` (issues, blob, actions, commit links) with `https://github.com/krewire/go/`, and `krewire/krewire#853` with `krewire/go#853`. Do not change go#859: its links to krewire/krewire#1 to #4 mean the new framework repository.

go#162 also has the roadmap link handled in section 1; its sentence about `hub/*` and `ui/*` sibling modules is CI evidence and stays.

go#142 is a dated baseline (2026-11-21) and is historical. Optional clarification:

Replace:

```text
- The committed core module depends on a relative sibling checkout for `github.com/krewire/ui/* (e.g. `github.com/krewire/ui/core`, `styles`, `components`)`.
```

With:

```text
- The committed core module depends on a relative sibling checkout for `github.com/krewire/ui/* (e.g. `github.com/krewire/ui/core`, `styles`, `components`)`. (Resolved since: `ui` is now a module of krewire/go.)
```
