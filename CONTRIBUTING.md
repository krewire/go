# Contributing to the Krewire Go Libraries

Welcome! This guide covers *how* to contribute to the **Krewire Go Libraries** (`pkg.krewire.com/go/*`, repository
[`krewire/go`](https://github.com/krewire/go)): the workspace layout, the dependency rules, conventions, and the quality
gates every change must pass.

> All stored code, comments, docstrings, commit messages, specifications, and repository docs are strictly in **English**.
> If communicating in Indonesian or another language in chat dialogue, reply in that language, but keep all repository files and code artifacts strictly in English.

---

## 1. Workspace Layout

This is a multi-module Go workspace: one `go.mod` per module, coordinated by `go.work`, and **no root `go.mod`** (never
add one). `go.work` has **18 entries**; the generated [Go Module Inventory](docs/modules/inventory.md) is the single
source for module and package counts.

| Class | Modules | Import root |
|---|---|---|
| Foundation library | `core` | `pkg.krewire.com/go/core` |
| Domain libraries | `ai`, `async`, `cache`, `config`, `data`, `infra`, `kiw`, `mcp`, `messaging`, `observability`, `runtime`, `security`, `testing`, `util`, `web` | `pkg.krewire.com/go/<module>` |
| Application runtime | `app` | `pkg.krewire.com/go/app` |
| Internal tooling | `internal/devtools` | `pkg.krewire.com/go/internal/devtools` (not importable outside `pkg.krewire.com/go/`) |

- **`kiw`** is the `.kiw` template DSL (parser, desugarer, formatter, linter) and uses only the standard library. It is a
  public library: [`krewire/ui`](https://github.com/krewire/ui) builds its components on it and
  [`krewire/krew`](https://github.com/krewire/krew) consumes it. See [`docs/modules/kiw.md`](docs/modules/kiw.md).
- **UI and TUI** packages live in the separate [`krewire/ui`](https://github.com/krewire/ui) repository (`css`, `ts`,
  `web`, `tui`). Change them there, not here. A local checkout of `krewire/ui` next to this one (`../ui`) is required to
  build, because several modules resolve `github.com/krewire/ui/*` through `replace` directives.
- **There is no `krewire/hub` repository.** Database drivers are official drivers inside `pkg.krewire.com/go/data/db/*`
  (see §2.3); the frontend compiler plugins (Tailwind, Svelte, Vue) were removed and are not replaced.

## 2. Dependency Rules (Do Not Violate)

The [Dependency Policy](docs/foundation/dependency-policy.md) is normative; this section summarizes it. The rules are
encoded in `internal/devtools/conformance/architecture.json` and checked by `archcheck` (§4).

### 2.1 Layers

Every `go.work` module sits on one contract layer. A **larger layer id is a higher layer**:

```text
Layer 3: app, internal/devtools
Layer 2: ai, async, cache, config, data, infra, kiw, mcp, messaging, observability, runtime, security, testing, util, web
Layer 1: core
Layer 0: Go standard library
```

These ids are internal to this repository. The [README](README.md) numbers the whole ecosystem from the top (1 = user
applications, 6 = standard libraries); its "Layer 5 Krewire Libraries" and "Layer 4 App Runtime" are layers 1–2 and 3
here.

### 2.2 What a module may import

1. **The Go standard library**, always. `golang.org/x/...` is *not* the standard library.
2. **First-party modules on the same or a lower layer.** Downward imports are allowed. Same-layer imports are allowed
   **only while the complete production-and-test graph stays acyclic**: if `web` imports `security`, `security` may not
   import `web`, not even from a `_test.go` file.
3. **Approved official drivers**, only from the adapter package named in the driver record (§2.3).

Forbidden, in production and test code alike:

- **Upward imports** (`ARCH-L001`): for example `core` importing `data`, or any library importing `app`.
- **Direct or indirect cycles** (`ARCH-L003` between modules, `ARCH-L006` between packages of one module), including
  cycles closed only by test imports.
- **Any other third-party code** (`ARCH-P001`, `ARCH-P002`): utilities, wrappers, ORMs, frameworks, broad SDKs.
- **Importing the CLI or products**: no module imports `krew`, `krewire`, or a product repository.

These rules govern the libraries in this repository. **Product and platform peer isolation** is a separate rule
(`ARCH-L002`): the product repositories (`krewire/auth`, `krewire/cloud`, `krewire/dash`, `krewire/course`,
`krewire/note`, `krewire.com`, `krewire.github.io`) never import each other; they collaborate through published APIs,
token federation, or events. They may import these libraries; these libraries never import them.

### 2.3 Official-driver exceptions

The only third-party code allowed is a verified official driver, scoped to `pkg.krewire.com/go/data/*` by maintainer
decision (2026-12-22). Each record in `drivers[]` of the contract states the upstream source and commit, owner, exact
version, license, maintenance review, compatibility (Go version, `CGO_ENABLED=0`), security review, transitive closure,
rationale, and maintainer:

| Record | Adapter package | Driver | Version | License |
|---|---|---|---|---|
| DRV-001 | `data/db/mysql` | `github.com/go-sql-driver/mysql` | v1.11.0 | MPL-2.0 |
| DRV-002 | `data/db/postgres` | `github.com/jackc/pgx/v5` | v5.14.0 | MIT |
| DRV-003 | `data/db/sqlite` | `modernc.org/sqlite` | v1.64.0 | BSD-3-Clause |

Changing a driver version means updating its record (version, closure, reviews) in the same change. Driver types never
cross the adapter's API. The evidence and the remaining third-party imports that still have to be removed are in the
[Dependency Audit](docs/foundation/dependency-audit.md); they are recorded as transitional exceptions, not approvals.

### 2.4 Other invariants

- **CGO-free**: all Go code compiles with `CGO_ENABLED=0`; never introduce native C dependencies.
- **Foundation stays small**: `core` holds ecosystem contracts only and names no higher module, even in string literals
  (`ARCH-L005`); general utilities belong in `util`.
- **No `src/` directories**: use domain directories (see [directory-structure.md](docs/directory-structure.md)).

---

## 3. Development Workflow

1. **GitHub Issues Single Source of Truth**:
   - Every pull request must be linked to an active GitHub Issue (`ref #<IssueNumber>`).
   - Mark off completed checklist items (`- [ ]` to `- [x]`) in the issue body.
   - Roadmap items are GitHub Issues in the repository that owns the implementation (Go libraries here in `krewire/go`, UI and TUI in `krewire/ui`, CLI/toolchain in `krewire/krew`, products in `krewire/auth`, `krewire/cloud`, `krewire/dash`, documentation sites in `krewire/krewire`, `krewire/krewire.com`, or `krewire/krewire.github.io`). Work that spans repositories gets one linked Issue per owning repository. There is no central roadmap repository; see [Repository ownership of roadmap work](docs/roadmap/repository-ownership.md).

2. **Branching Model (Trunk-Based)**:
   - `main` is protected; short-lived feature and bugfix branches are created from it.
   - Branch naming: `feat/<name>`, `fix/<name>`, `refactor/<name>`, `docs/<name>`.
   - Work in small, focused increments. One logical change per PR with atomic commits ($\le$ ~300 LOC per commit).

3. **Conventional Commits**:
   Commit messages strictly follow [Conventional Commits](https://www.conventionalcommits.org/):
   ```text
   feat(web): add support for chunked transfer encoding (ref #102)
   fix(data): resolve relative path handling in sqlite migrations
   test(core): assert workload kind detection precedence
   docs(core): update workspace layout and architecture index
   ```

---

## 4. Mandatory Quality Gates

Run these from the repository root before submitting (the repository has no hosted CI workflow; run them locally):

```bash
gofmt -l .                                                  # must print nothing
go vet ./...                                                # in each module
CGO_ENABLED=0 go build ./...                                # in each module
go test ./...                                               # in each module
go run ./internal/devtools/conformance/cmd/archcheck        # dependency policy: exit 0
go test ./internal/devtools/conformance/...                 # architecture contract, docs, and inventory checks
```

`./...` patterns do not cross module boundaries, so run the per-module commands in each `go.work` directory (or use
`krew compact go-vet` and `krew compact go-test`). After adding, removing, or renaming a module, update `go.work`, the
contract (`internal/devtools/conformance/architecture.json`), and regenerate the inventories:

```bash
cd internal/devtools/conformance && DOCSCHECK_UPDATE=1 go test ./docscheck -run TestModuleInventory && cd -
go run ./internal/devtools/conformance/cmd/depinventory
go test ./internal/devtools/conformance -run TestArchitectureDocs -update
```
