# Phase 0 · Step 00 — Architecture-Drift Baseline

Status: baseline snapshot, pending maintainer review (krewire/krewire#159).
This report records where the live repositories conform to the documented
architecture, where they drift, and which drift patterns become testable
requirements for the architecture contract (#161) and the boundary analyzer
(#166). It describes code as found; it does not change any rule.

## 1. Snapshot

| Repository | Commit inspected | Commit date | Inspection depth |
|---|---|---|---|
| `krewire/krewire` (core) | `9cdcaa9e3d532d3821e902cf75a21e2bd2c61fa4` | 2026-12-02 | exhaustive (all 35 `go.work` modules, prod + test imports) |
| `krewire/hub` | `25db5a7edc15d240b3211bb2ca34a691a8652b19` | 2026-12-02 | `go.mod` of the 9 adapter modules |
| `krewire/ui` | `be6aa837599792eccab197b429c126b468b032eb` | 2026-12-02 | `go.mod` of `core`, `kiw`, `node` (the modules core imports) |
| `krewire/krew` | `3e0d6048eb4ff2599173ef5f6a4e84e950bc8670` | 2026-12-11 | process launch sites, `core/config/load.go`, `krewire.yaml` references |

Other organization repositories (`agent`, `auth`, `cloud`, `dash`, `tui`,
`internal`, `krewire.com`, `krewire.github.io`) were not inspected for this
baseline; their layer placement is taken from the documentation only and is
marked as such in the contract (#161).

## 2. Method

- **Scope.** Import edges of every package in the core modules (35 at that commit) listed in
  `go.work`, including test imports. Sibling repositories only as listed above.
- **Sampling.** Exhaustive for core; no sampling. Every finding below names a
  path that can be opened at the commit in §1.
- **Reproduction.** For each module `m` in `go.work`:
  `cd m && go list -e -f '{{.ImportPath}}|{{join .Imports " "}}|{{join .TestImports " "}} {{join .XTestImports " "}}' ./...`
  (Go 1.27.4, darwin/arm64). Edges are aggregated to module level by the
  `github.com/krewire/krewire/<module>` prefix; an import whose first path
  element contains a dot and is outside that prefix is third-party.
  After #166 the same data is produced by `go run ./conformance/cmd/archcheck`.
- **Evidence window.** The snapshot commits only. History is consulted only
  for the commits cited by hash.
- **Limitations.** No review-time, defect-rate, or productivity data exists in
  the repositories, so none is claimed. Reflection, `go:linkname`, string
  coupling (other than the foundation literal guard) and runtime discovery are
  not visible to an import graph. `go list` evaluates the host's build tags;
  the analyzer (#166) parses all files regardless of tags to close that gap.

## 3. Measurements

| Metric | Value | Calculation |
|---|---|---|
| Core modules in `go.work` | 35 | `use` entries with `./` prefix |
| Sibling modules linked by `go.work` | 7 | `../hub/*` (4) + `../ui/*` (3) |
| Module-level core→core prod edges | 41 | distinct (from, to) pairs from §2 |
| Core modules with third-party prod imports | 13 / 35 (37%) | modules with ≥1 non-test import outside core and stdlib |
| Modules importing `gopkg.in/yaml.v3` | 8 | assets, book, cloud, config, i18n, toolchain, web, workgraph |
| Modules importing `golang.org/x/net` | 5 | markdown, runtime, sec, testing, web |
| `.go` files outside any `go.work` module | 20 | `find internal -name '*.go'` |
| Residual `krewire.yaml` references in krew non-test Go | 84 lines | `grep -rn krewire.yaml --include=*.go \| grep -v _test` |

## 4. Findings

Severity: **H** breaks a documented invariant silently; **M** documented
claim contradicts code; **L** hygiene.

### F1 (H) Port & Adapter rule is not true of the code
AGENTS.md and CONTRIBUTING.md §1.2 state the core is "100% Go Standard
Library". 13 modules import third-party code (§3). Examples:
`toolchain/projctx/config.go` (`gopkg.in/yaml.v3`), `sec/headers.go`
(`golang.org/x/net/html`), `web/ssg/pipeline.go` (`tdewolff/minify`,
`disintegration/imaging`), `web/ssg/pipeline_webp_cgo.go` (`chai2010/webp`,
behind `//go:build cgo`).

### F2 (H) Core imports adapters instead of adapters implementing core ports
`storage/redis.go` imports `github.com/krewire/hub/redis`; `web/app.go`,
`web/ssg/*` import `github.com/krewire/ui/core` and `github.com/krewire/ui/kiw`;
`orm/*_test.go` import `hub/sqlite|mysql|postgres`. The dependency points
from core into the adapter repositories, and `web/go.mod` carries relative
`replace` directives for `ui/*`. This is also the root cause of the nightly
source-archive failure tracked in #832.

### F3 (H) Several layering guards are vacuous after the multi-module refactor
`conformance/layering_test.go` still describes "a single Go module" and matches
`github.com/krewire/krewire/pkg/...` prefixes that no longer exist since
`b5f953d` (2026-11-25):
- `TestFoundationNamesNoHigherPackage` — prefix `…/pkg/` never matches.
- `TestWebDoesNotImportORMOrCloud` — matches `…/pkg/orm`, `…/pkg/cloud` and
  scans only top-level `web/*.go`; meanwhile `web/gateway/gateway.go` imports
  `github.com/krewire/krewire/cloud/service/registry` and the test passes.
- `TestSQLiteDriverIsOptIn` — wrapper path `…/pkg/orm/sqlite` never matches.
- `TestGoMod_NoRelativeReplaceDirectives` — empty body.
Only `TestFoundationLayering` and the `krew` part of
`TestPackagesNeverImportTooling` still bind to real paths.

### F4 (M) Layer documentation disagrees with itself and with ADR-001
`docs/foundation/architecture.md` §3.1 (diagram) places `krew` at Layer 3 and
`templates` at Layer 5; §3.2 (table) places `krew` at both Layer 3 and 4,
`lifecycle/env/log` at Layer 2 and `templates` at Layer 5 with different
names. ADR-001 §2.3 places `lifecycle` at Layer 1. The §3.3 heading promises
six invariants and lists five, and cites `TestUIDoesNotImportWeb` and
`TestPackagesNeverImportKiw`, which do not exist. AGENTS.md says 35 modules,
CONTRIBUTING.md says 37, `b5f953d` says 37; `go.work` has 35.

### F5 (M) Name collision between core modules and Layer 4 repositories
Core modules `auth` and `cloud` (Layer 2 libraries) share names with the
Layer 4 repositories `krewire/auth` and `krewire/cloud`. Edges such as
`sec → auth` (`sec/auth.go`), `app → cloud` (`app/bootstrap.go`) and
`web → cloud` (`web/gateway/gateway.go`) are legal library edges but read as
upward edges in prose. Any rule keyed by short name is ambiguous; the
contract must key by module path.

### F6 (M) Orphaned code outside the workspace
`internal/conformance/` (20 files; workload harness for #141) has no `go.mod`
and is not in `go.work`: `go build ./internal/...` fails with "directory
prefix internal does not contain modules listed in go.work". None of the four
quality gates compiles it.

### F7 (M) CI evidence can report success after a failure
`.github/workflows/conformance.yml` runs `go test … | tee …` under the default
`bash -e` shell (no `pipefail`), then writes a summary containing
"Status: PASSED" unconditionally. A failing test does not fail that step.
(`ci.yaml` job `architecture` runs the same tests without `tee` and is not
affected.)

### F8 (M) Ambient environment inheritance at process launch sites
`toolchain/workflow/runner.go:52` (`append(os.Environ(), g.Env...)`),
`runtime/build/build.go:65`, `cloud/apphost/orchestrator.go:77` and
`krew/core/commands/process.go:21` start children from the full host
environment, while `sec.SanitizeChildEnv` (`sec/env.go`) exists and is unused
by these sites. Detailed in the threat model (#160).

### F9 (M) Path-based mutation of agent-controlled paths
`toolchain/workflow/runner.go` `applyFile` validates with `sec.SafePath` in the
authorizer (`toolchain/policy/policy.go`) and later writes with
`os.WriteFile(filepath.Join(root, …))` — a check-then-use gap, while
`sec.SafeWorkspace` (`os.Root`) exists. Detailed in #160/#163.

### F10 (L) Disabled and platform-dependent checks
`conformance/toolchain_contract_test.go` skips `TestProjectContextLint`
("skipped in multi-module monorepo"); 7 `t.Skip(` calls exist under core
`*_test.go`. `sec/safepath_test.go` and `sec/assurance_test.go` compare
against un-resolved `t.TempDir()` paths and fail on macOS, where `/var` is a
symlink to `/private/var`; Linux CI does not see this.

### F11 (M) Configuration contract in transition
Core `34469c6` and krew `4e1647c` (2026-12-01) removed `krewire.yaml` in favour
of zero-config inference (`krew/core/config/load.go`), but 84 non-test lines in
krew and the orphaned `internal/conformance` fixtures still reference it.
Tracked as the decision in #162.

### F12 (M) Module cycle through test code (found by the analyzer, #166)
`runtime/conformance/conformance_test.go` imports `web`, and `web` imports
`runtime` in production code, so `runtime` ↔ `web` form a module-level cycle.
The `go list` aggregation in §2 did not surface it; the AST analyzer did.
`web/gateway/gateway_test.go` also imports `cloud` (in addition to F3).

## 5. Failure taxonomy

| ID | Pattern | Definition | Detection signal | Impact | Prevention point |
|---|---|---|---|---|---|
| T1 | Upward dependency | edge A→B where layer(B) > layer(A) | import path resolved to a unit with a higher layer | breaks isolation of lower layers | contract rule `ARCH-L001`, analyzer |
| T2 | Lateral peer coupling | edge between peers of a peer-isolated layer | import between two units of a layer marked `peerIsolated` | lockstep releases | `ARCH-L002` |
| T3 | Module cycle | cycle in the module graph | SCC of size > 1 | modules cannot be released independently | `ARCH-L003` |
| T4 | Adapter leakage | core imports a third-party or adapter module | non-stdlib import outside core prefix (F1, F2) | supply-chain surface; broken source archives (#832) | `ARCH-P001` with owned, expiring exceptions |
| T5 | Tooling import | library imports `krew` | import with prefix `github.com/krewire/krew` | CLI coupled into libraries | covered by `ARCH-L001` (krew is Layer 3) |
| T6 | Vacuous guard | a check matches nothing | guard scans zero files or stale prefixes (F3) | false assurance | analyzer must fail when it scans 0 files or a contract unit has no directory |
| T7 | Doc/contract drift | prose disagrees with code (F4) | doc lists modules/layers not in the contract | wrong decisions | docs derive from the contract; sync check (#169) |
| T8 | Orphaned code | Go files outside any workspace module (F6) | `.go` files not under a `go.work` module | unbuilt, untested code | analyzer reports `ARCH-W001` |
| T9 | Masked CI failure | pipeline step succeeds after a failing command (F7) | pipe without `pipefail`; hard-coded PASSED | false green | gate emits status from exit codes only (#167) |
| T10 | Ambient privilege at launch | child inherits full host env (F8) | `os.Environ()` passed to `exec.Cmd.Env` | credential exposure | #164 |
| T11 | Check-then-use path | validation and I/O use different resolution (F9) | `SafePath` followed by `os.*` path I/O | symlink escape | #163 |

## 6. Requirements handed to #161 (contract) and #166 (analyzer)

- R1. Units are keyed by full module path, never by short name (F5).
- R2. The contract lists every `go.work` core module; a module present in
  `go.work` but absent from the contract, or listed but missing on disk, fails.
- R3. Rules `ARCH-L001/L002/L003/P001` from §5 are expressed in the contract
  with stable IDs; the analyzer has no layer table of its own.
- R4. Every existing violation from F1/F2 is listed as an exception with
  owner, rationale, scope (`prod`/`test`), and review-by date; the analyzer
  prints excepted findings, fails on expired exceptions, and fails on stale
  exceptions that no longer match any edge.
- R5. Test files and all build-tag variants are analyzed (F2 test imports,
  `pipeline_webp_cgo.go`).
- R6. A scan that inspects zero files, or a unit with zero files, is an error
  (T6).
- R7. Go files outside any workspace module are reported (T8).
- R8. Output carries rule ID, file:line, offending import, and remediation;
  exit codes distinguish clean / violations / usage-or-contract error.

## 7. Open questions for maintainers

1. Should `env` and `log` be Layer 1 (as `conformance/layering_test.go`
   ranks them) or Layer 2 (as `architecture.md` §3.2 places them)? The
   contract follows the enforced test (Layer 1, ranked) until decided.
2. Is `golang.org/x/net/html` an accepted "extended standard library"
   dependency, or must it move behind a `hub` adapter?
3. Should `internal/conformance` become a module in `go.work` or move to
   `krewire/internal`?
