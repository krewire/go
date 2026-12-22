# Contributing to Krewire

Welcome! This guide covers *how* to contribute to the **Krewire Core Monorepo** (`github.com/krewire/krewire`): the workflow, architectural invariants, conventions, and quality gates every change must pass.

> All stored code, comments, docstrings, commit messages, specifications, and repository docs are strictly in **English**.
> If communicating in Indonesian or another language in chat dialogue, reply in that language, but keep all repository files and code artifacts strictly in English.

---

## 1. Architectural Rules & Invariants (Do Not Violate)

The [Dependency Policy](docs/foundation/dependency-policy.md) is normative and enforced by
`go run ./devtools/conformance/cmd/archcheck` (CI job `architecture`):

```text
Layer 3: devtools, app ──► Layer 2: <domain-modules> ──► Layer 1: core ──► Layer 0: Go Stdlib
```

- Same-layer imports are allowed while the module and package graphs stay acyclic; downward imports are allowed.
- Upward imports and every direct or indirect cycle (test imports included) are forbidden.

1. **Pure Multi-Module Monorepo**:
   - The repository contains 17 independent Go modules (`core/`, `data/`, `web/`, `security/`, etc.); the generated [Core Module Inventory](docs/modules/inventory.md) is the single source for this count.
   - Never add a `go.mod` file to the root of the repository; local resolution is managed via `go.work`.
2. **Third-Party Isolation Guard (Port & Adapter Invariant)**:
   - Governed modules import only the Go standard library, first-party modules, and **approved official drivers** (from the adapter packages their `drivers[]` record in `devtools/conformance/architecture.json` names; see the [Dependency Policy](docs/foundation/dependency-policy.md) and [#859](https://github.com/krewire/go/issues/859)). `golang.org/x/...` is third-party. Utilities, wrappers, ORMs, frameworks, and SDKs are never allowed. All code stays CGO-free.
   - The former `github.com/krewire/hub` repository no longer exists: there is no separate adapter repository. Do not route driver or adapter work to it; the existing drivers live in the `data` module (`data/sqlite`, `data/postgres`, `data/mysql`, `data/redis`).
3. **Kernel Boundary (`model`, `errs`)**:
   - `model` may depend only on standard library packages and `errs` — never on higher-level packages and never on `krew`.
4. **Complete Tooling Isolation**:
   - No module or library under `krewire` may ever import the CLI toolchain (`krew`). Enforced via conformance layering tests.
5. **Pure Go / Zero CGO (`CGO_ENABLED=0`)**:
   - All Go code must compile cleanly with `CGO_ENABLED=0`. Never introduce native C dependencies or shared library linkages.
6. **Decoupled Peers**:
   - Sibling domain modules may import each other only while the graph stays acyclic: if `web` uses `ui`, `ui` may not use `web`. Product and platform repositories never import each other.

---

## 2. Development Workflow

1. **GitHub Issues Single Source of Truth**:
   - Every pull request must be linked to an active GitHub Issue (`ref #<IssueNumber>`).
   - Mark off completed checklist items (`- [ ]` to `- [x]`) in the issue body.
   - Roadmap items are GitHub Issues in the repository that owns the implementation (Go libraries here in `krewire/go`, CLI/toolchain in `krewire/krew`, products in `krewire/auth`, `krewire/cloud`, `krewire/dash`, documentation sites in `krewire/krewire`, `krewire/krewire.com`, or `krewire/krewire.github.io`). Work that spans repositories gets one linked Issue per owning repository. There is no central roadmap repository; see [Repository ownership of roadmap work](docs/roadmap/repository-ownership.md).

2. **Branching Model (Trunk-Based)**:
   - `main` is protected; short-lived feature and bugfix branches are created from it.
   - Branch naming: `feat/<name>`, `fix/<name>`, `refactor/<name>`, `docs/<name>`.
   - Work in small, focused increments. One logical change per PR with atomic commits ($\le$ ~300 LOC per commit).

3. **Conventional Commits**:
   Commit messages strictly follow [Conventional Commits](https://www.conventionalcommits.org/):
   ```text
   feat(web): add support for chunked transfer encoding (ref #102)
   fix(orm): resolve relative path handling in sqlite migrations
   test(model): assert workload kind detection precedence
   docs(core): update monorepo layout and architecture index
   ```

---

## 3. Mandatory Quality Gates

Before submitting code, all 4 gates must pass:

```bash
gofmt -l .        # Must return 0 lines
go vet ./...      # Must exit code 0
go test ./...     # All unit and layering tests pass
CGO_ENABLED=0 go build ./... # Pure-Go compilation succeeds
```
