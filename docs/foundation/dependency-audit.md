# Dependency Audit (krewire/go#859)

Status: phase 1 complete (inventory, classification, driver verification, validator); phase 2 (remediation) open.
Policy: [Dependency Policy](dependency-policy.md). Generated data: [Dependency Inventory](dependency-inventory.md)
([JSON](dependency-inventory.json)), inventoried at commit `5e4247b45520533fad5f5963500106057d09cb63` with `go1.27.4`.

This page records the judgments the generator cannot make: driver provenance, the revalidation of the historical
claim in [#156](https://github.com/krewire/go/issues/156), open maintainer decisions, and the phase-2 plan. Every fact
below was checked against a primary source on 2026-12-22; anything that could not be checked is marked
**unverified — needs maintainer decision**.

---

## 1. Method

1. `go run ./devtools/conformance/cmd/depinventory` (from the repository root) lists every workspace package with
   `go list -e -deps -test -json` for `linux/amd64`, `linux/amd64+cgo`, `darwin/arm64`, `windows/amd64`, and `js/wasm`,
   separating production closures (non-test packages) from test-only closures; reads every `go.mod`; runs
   `GOWORK=off go mod why -m` per module for the standalone justification of each requirement; takes direct imports from
   the `archcheck` file scan (all build tags, tests included); and classifies each external module against the
   `drivers[]` registry of the contract.
2. `go run ./devtools/conformance/cmd/archcheck` evaluates the same workspace against the policy.
3. Driver candidates were verified with the Go module proxy (`proxy.golang.org`: `go.mod` and origin of the exact
   version), the GitHub REST API (repository owner and type, license, archive state, recent commits, releases), the
   GitHub Advisory Database (`/advisories?ecosystem=go&affects=<module>`), the GitLab REST API for `gitlab.com/cznic/sqlite`,
   the `go-import` meta tag of `modernc.org/sqlite`, and the PostgreSQL wiki "List of drivers".

`TestDependencyInventoryIsCurrent` fails when a `go.mod`, `go.sum`, or `go.work` changes without regenerating the
inventory.

## 2. Summary

- 17 workspace modules; 30 external modules appear in a manifest or a build closure.
- Only `messaging`, `observability`, `async`, `ui`, and `tui` are free of third-party code in every closure and manifest.
- Direct third-party imports exist in `core`, `data`, `security`, `runtime`, `web`, `cloud`, `devtools`, and `testing`.
- Classification of the 30 external modules: 2 official-driver candidates (proposed), 1 rejected driver candidate,
  16 driver-closure modules, 7 prohibited third-party modules without a driver record, 4 manifest-only requirements.
  No module is an approved official driver yet, so no third-party import is currently permitted.
- Several modules compile third-party code they do not declare in their own `go.mod` (resolved through `go.work`), for
  example `cloud` (`golang.org/x/crypto`, `golang.org/x/sys`) and `security` (`golang.org/x/crypto`); a standalone
  consumer of those modules resolves different versions than the workspace tests.
- Validator findings at the inventoried commit: `ARCH-L001` 15, `ARCH-L003` 2, `ARCH-L005` 1, `ARCH-P001` 43,
  `ARCH-P002` 47 (108 blocking) and one `ARCH-W001` warning (12 Go files under `internal/` outside any module).

## 3. Driver Verification

The three database drivers are blank-imported by narrow adapter packages (`data/mysql`, `data/postgres`, `data/sqlite`)
that register a `database/sql` driver; no driver type crosses those packages' exported APIs, and `data/orm` does not
import any driver. The records are in `drivers[]` of the contract (generated table in the
[policy](dependency-policy.md#43-registry)).

| Check | `github.com/go-sql-driver/mysql` (DRV-001) | `github.com/jackc/pgx/v5` (DRV-002) | `modernc.org/sqlite` (DRV-003) |
|---|---|---|---|
| Version in workspace | v1.10.1 (2026-09-02) | v5.7.2 (2024-12-21) | v1.36.0 (2025-02-26) |
| Proxy origin | git `github.com/go-sql-driver/mysql`, tag v1.10.1, commit `7ca26e80` | git `github.com/jackc/pgx`, tag v5.7.2, commit `24fbe353` | git `gitlab.com/cznic/sqlite`, tag v1.36.0, commit `2a1d20d0` |
| Canonical owner | GitHub organization `go-sql-driver` ("Go SQL Drivers"), community | GitHub user `jackc` (Jack Christensen), individual | GitLab user namespace `cznic`; `github.com/modernc-org/sqlite` is a mirror |
| Vendor / recognized project? | Not the MySQL vendor. Recognition by the MySQL project: **unverified — needs maintainer decision** (Oracle's connector page returned an error page when checked) | Not the PostgreSQL Global Development Group. Listed in the PostgreSQL wiki "List of drivers", which says the list is "strictly informational": **unverified — needs maintainer decision** | No: a transpiled pure-Go port of the SQLite C sources, not published by the SQLite project |
| License (file at tag) | MPL-2.0 | MIT | BSD-3-Clause, plus `SQLITE-LICENSE` for the bundled sources |
| Activity | last commit 2026-12-14; latest release v1.11.0 (2026-11-27); not archived | last commit 2026-12-12; latest release v5.11.0 (2026-09-07); not archived | last commit 2026-12-19; latest tag v1.64.0 (2026-12-01) |
| Advisories (GitHub Advisory DB) | none | **v5.7.2 is affected**: GHSA-xgrm-4fwx-7qm8 (CVE-2026-33815, critical, fixed 5.9.0), GHSA-9jj7-4m8r-rfcm (CVE-2026-33816, critical, fixed 5.9.0), GHSA-j88v-2chj-qfwx (CVE-2026-41889, low, fixed 5.9.2) | none for the module; upstream SQLite advisories not reviewed |
| Measured closure | `filippo.io/edwards25519` | `jackc/pgpassfile`, `jackc/pgservicefile`, `jackc/puddle/v2`, `golang.org/x/crypto`, `golang.org/x/sync`, `golang.org/x/text` | `dustin/go-humanize`, `google/uuid`, `mattn/go-isatty`, `ncruces/go-strftime`, `remyoudompheng/bigfft`, `golang.org/x/sys`, `modernc.org/libc`, `modernc.org/mathutil`, `modernc.org/memory` |
| Record status | `proposed` | `proposed` (also blocked by the advisories) | `rejected` (fails provenance) |
| Maintainer of record | **unverified — needs maintainer decision** | **unverified — needs maintainer decision** | **unverified — needs maintainer decision** |

The measured closures equal the recorded ones (inventory §3). No candidate is approved, so the validator still reports
the three adapter imports (`ARCH-P001`) and the `data/go.mod` requirements (`ARCH-P002`).

## 4. Revalidation of #156

[#156](https://github.com/krewire/go/issues/156) (closed) states that all third-party drivers and external dependencies
were extracted to `krewire/hub`, that the monorepo has 37 modules, and that it is "100% Go Standard Library". Against the
current workspace:

| Claim in #156 | Evidence now | Verdict |
|---|---|---|
| Drivers extracted to `github.com/krewire/hub/{sqlite,postgres,mysql,redis}` | `GET /repos/krewire/hub` returns 404; `data/go.mod` requires `modernc.org/sqlite`, `github.com/jackc/pgx/v5`, `github.com/go-sql-driver/mysql`, imported by `data/sqlite`, `data/postgres`, `data/mysql` | Not true today |
| Residual requirements pruned from `orm/go.mod` in `1b9489a` | Commit `1b9489a6` exists ("decouple direct database driver dependencies to hub adapters"); the module layout has since been consolidated and the drivers are back in `data` | Historically true, since reverted |
| A monorepo of 37 modules | `go.work` lists 17 modules | Superseded by the consolidation |
| "100% Go Standard Library", zero third-party dependencies | 30 external modules; third-party code in 12 of 17 modules' closures or manifests | Not true today |
| `golang.org/x/image` replaced by pure-Go fallbacks | `golang.org/x/image` is in the production closure of `web` (through `github.com/disintegration/imaging`) | Not true today |

#156's resolution is therefore **superseded** by this audit and the [Dependency Policy](dependency-policy.md), which
replaces "zero third-party" with "standard library, first-party, and approved official drivers".

## 5. Phase-2 Remediation Plan

Ordered so that each step removes findings without creating new ones; the validator output in
[inventory §4](dependency-inventory.md#4-architecture-validator-findings-at-this-commit) is the worklist. Do not move
units between layers to silence findings, and do not add exceptions for third-party utilities.

1. **Maintainer decisions first** (§6): approve or reject DRV-001/DRV-002 and decide the SQLite strategy; this
   determines whether `data/*` adapters stay.
2. **Security: upgrade `github.com/jackc/pgx/v5` to ≥ v5.9.2** if PostgreSQL support stays, then update DRV-002's
   `version` and `closure` from a regenerated inventory. This is independent of the provenance decision.
3. **Upward imports from `core` (`ARCH-L001`, 15; also the edges that close the big cycle)**:
   - `core/app` → `cloud/{service,runner,storage,worker}` and `web/{i18n,server}`: `core/app` is application assembly,
     which belongs above the libraries. Move the assembly code to the `app` unit (layer 3), or define the provider
     interfaces in `core` and register implementations from `cloud`/`web`. Tests in `core/app` that import `cloud`/`web`
     move with the code.
   - `core/resolver` → `web/{svelte,tailwind,vue}` and the `"github.com/krewire/"` literal (`ARCH-L005`): invert into a
     registry in `core` that `web` populates, or move the resolver to `web`/`devtools`.
4. **Module cycles (`ARCH-L003`, 2)**:
   - `ai` ↔ `mcp`: `ai/agent/cli` → `mcp/transport` and `mcp/transport` → `ai/agent`. Extract the types `mcp/transport`
     needs from `ai/agent` into `mcp` (or a lower unit), or make the agent CLI depend on an interface `mcp` defines.
   - The nine-unit component `api`, `async`, `cloud`, `core`, `data`, `messaging`, `runtime`, `security`, `web`: re-run
     the validator after step 3, because most of it is closed by `core` → `cloud`/`web`; then break what remains, for
     example the test-only hop `cloud/worker` (external test) → `api/commerce/whatsapp` (move that test to `api`).
5. **Third-party utilities (`ARCH-P001`)**, replacing each with the standard library or first-party code:
   - `gopkg.in/yaml.v3` (`core/config`, `cloud/apphost`, `devtools/toolchain/projctx`, `runtime/workgraph`, `web/{assets,docs,i18n,server/ssg}`): a first-party YAML-subset parser in a low unit, or switching those files to JSON, which the standard library reads.
   - `golang.org/x/net/html` (`runtime/wasm/mount`, `security/http`, `testing`, `web/{markdown,server/ssg}`): a first-party HTML tokenizer/sanitizer.
   - `golang.org/x/crypto/pbkdf2` (`security/auth/identity`): standard library `crypto/pbkdf2`.
   - `golang.org/x/crypto/acme/autocert` (`cloud/gateway`): first-party ACME client or move TLS automation out of the libraries.
   - `golang.org/x/sys/unix` (`cloud/supervisor`, Linux sandbox and seccomp): `syscall` where it suffices; otherwise a maintainer decision (it is a Go project subrepository, but not the standard library).
   - `github.com/tdewolff/minify/v2`, `github.com/disintegration/imaging`, `github.com/chai2010/webp` (cgo) (`web/server/ssg`): standard-library `image/*` and a first-party minifier, or move the asset pipeline out of the governed libraries.
6. **Manifests (`ARCH-P002`)**: after each removal run `go mod tidy` in the module, declare the dependencies each module
   really compiles (no reliance on `go.work`), and regenerate the inventory.
7. **Orphan code (`ARCH-W001`)**: move or delete the 12 Go files under `internal/`.
8. When the validator is clean, the `architecture` and `phase0` CI gates pass again (`TestArchitectureAnalyzer`,
   `TestAllGatesPassCertifies`, `TestCertificationNeedsCleanIdentifiedCommit`).

## 6. Open Maintainer Decisions

1. **Provenance interpretation** for community drivers: does "the recognized project for that database/system" cover
   `go-sql-driver/mysql` and `jackc/pgx`, which are the most-used Go drivers but are not published by the vendor? If yes,
   assign a maintainer of record and approve; if no, the MySQL and PostgreSQL adapters must leave the governed libraries.
2. **SQLite**: `modernc.org/sqlite` fails the definition (DRV-003). Options: drop the `data/sqlite` adapter, move it to a
   non-governed integration repository, or amend the policy explicitly. Nine closure modules depend on this choice.
3. **`golang.org/x/*`**: the policy treats them as third-party. Confirm, or amend the policy with a named, narrow rule.
4. **Forbidden edges**: contract 1.x forbade `web/server` → `data/orm` and `web/server` → `cloud` (Pillar 2) and `ui` →
   `web` ("Decoupled Peers"); they were dropped in `84cb9aa8` and the contract now has none. `web/server/gateway`
   imports `cloud/service/registry`. Decide whether to restore them as `forbiddenEdges` (which would add findings).
5. **Ownership** of each driver record (`maintainer`) and of each phase-2 item.

## 7. Issue Reconciliation

[krewire/krewire#3](https://github.com/krewire/krewire/issues/3) and
[krewire/krewire#4](https://github.com/krewire/krewire/issues/4) describe the same audit; consolidate them. Their
"remove all third-party dependencies" criterion now reads "remove every third-party dependency without an approved
official-driver record" ([krewire/krewire#5](https://github.com/krewire/krewire/issues/5)).
