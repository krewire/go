# Architecture — Krewire Ecosystem

System architecture, layering rules, module hierarchy, and design decisions across the Krewire monorepo and its constituent subsystems.

---

## 1. Ecosystem Overview

Krewire is an integrated, full-stack application and developer ecosystem built in Go (1.27.1+). It unifies eight distinct software workload kinds under a single declarative control plane, standard-library-aligned domain packages, a consolidated developer CLI, and an AI-native agent constitution.

The ecosystem spans twelve active repositories (8 public, 4 private). Visibility and licenses differ per repository; the verified inventory is in [GOV-001](./open-source-and-commercial-boundaries.md#2-repository-visibility-and-licensing-matrix).

1. **`krewire`** (Core Monorepo): 17 modular domain modules without root `go.mod`, 100% Go Standard Library, CGO-free, autonomous AI engine at `ai`, `apps/`, `templates/`.
2. **`hub`**: Public Port & Adapter repository for third-party integrations, external database drivers (`hub/sqlite`, `hub/postgres`, `hub/mysql`, `hub/redis`), and frontend compiler adapters (`hub/svelte`, `hub/tailwind`, `hub/vue`) (`github.com/krewire/hub`).
3. **`krew`**: Unified developer toolchain, CLI driver, and autonomous AI agent runtime (`github.com/krewire/krew`).
4. **`tui`**: Lightweight, pure-Go TUI framework and terminal primitives with zero external dependencies (`github.com/krewire/tui`).
5. **`ui`**: clean, modern `.kiw` design system, component catalog, and Model C package distribution (`github.com/krewire/ui`).
6. **`cloud`**: Private enterprise hybrid PaaS engine, runner supervisor, and multi-tenant control plane (`github.com/krewire/cloud`).
7. **`auth`**: Private enterprise identity, Single Sign-On (OIDC/SAML2), MFA (TOTP), and hierarchical RBAC platform (`github.com/krewire/auth`).
8. **`dash`**: Krewire Dash — AI-native virtual workspace, execution sandboxes, and collaboration presence (`github.com/krewire/dash`).
9. **`internal`**: Private documentation hub and credential documents store: Architecture Decision Records (ADRs), roadmaps, contributor guides, and credential documents (`github.com/krewire/internal`).
10. **`krewire.com`**: Public marketing and documentation website built with the `site` workload (`github.com/krewire/krewire.com`).
11. **`krewire.github.io`**: Community launchpad, release distribution hub, contributor portal, and sponsorship information hub (`github.com/krewire/krewire.github.io`).
12. **`agent`**: Autonomous AI agent engine, multi-provider LLM integrations, and SDLC governance runtime (`github.com/krewire/agent`).

---

## 2. Monorepo Structure

```text
krewire/
├── docs/                 # Ecosystem documentation (foundation, modules, tools, templates, guides)
│   ├── foundation/       # Unified architecture & philosophy specifications
│   ├── modules/          # Domain module technical references
│   ├── templates/        # Starter template and Boost documentation
│   └── guides/           # Operational and quality playbooks
├── ai/                   # Native AI SDK: providers, streaming, tools, schema, object generation
├── apicontract/          # Type-safe contract definitions and OpenAPI 3.1 schemas
├── app/                  # Dependency injection container & application assembly
├── assets/               # Asset management, pipeline, bundling, and hash busting
├── auth/                 # Authentication & token verification primitives (Basic Auth, JWT)
├── book/                 # Markdown content compiler (chapters, TOC, search)
├── cache/                # Multi-driver cache (memory, file)
├── cloud/                # Runner, service, worker, storage, infra, deploy targets
├── cmd/
│   └── ai/               # AI engine entrypoint and CLI driver
├── collab/               # Team roles and per-environment collaboration policies
├── commerce/             # Payment gateway integration (Midtrans)
├── config/               # Declarative configuration loader (zero-configuration conventions)
├── conformance/          # Architectural layering and conformance test suites
├── env/                  # Target environment resolution (local, production, testing)
├── errs/                 # POSIX-compatible exit codes, diagnostics, stack traces
├── file/                 # Atomic file operations and safe replacement
├── fs/                   # Testable filesystem abstraction boundary
├── functional/           # Generic collection and functional utilities (Map, Filter, Reduce)
├── i18n/                 # Internationalization, message bundles, pluralization, middleware
├── lifecycle/            # Workload execution dispatch, registry, executor, supervisor
├── log/                  # Structured slog logging tailored to environments
├── mail/                 # Multi-driver email delivery (SMTP, Resend, SendGrid, Postmark)
├── markdown/             # Markdown parsing & rendering with link prefixing
├── model/                # Declarative domain models, workload matrix, scopes, tiers, opt-in rules
├── observe/              # Cross-workload observability contract (W3C trace, metrics, probes)
├── orm/                  # Pure-Go multi-driver ORM & SQL query builder
├── resilience/           # Retry policies with exponential backoff & circuit breakers
├── router/               # High-performance HTTP request routing
├── runtime/              # WebAssembly client runtime (VDOM, mounting, widgets)
├── sec/                  # Secure defaults (headers, CSRF, CORS, SSRF, PII redaction)
├── storage/              # Persistent object storage abstractions (disk, memory, cloud)
├── templates/            # Starter templates and scaffolding blueprints
├── testing/              # Test harnesses and browser automation utilities
├── toolchain/            # AI-native toolchain contract & engine adapter protocol
├── validation/           # Schema and struct validation
├── version/              # Semantic versioning, compatibility checks, build watermark
├── web/                  # HTTP router, middleware, SSR, SSG, gateway, HMR
└── workgraph/            # Multi-module task execution DAG and affected-task runner
```

---

## 3. Layering Invariants & Dependency Rules

The Krewire architecture strictly enforces a **topological Directed Acyclic Graph (DAG)** where import dependencies may **only point strictly downward**. Lateral coupling between distinct domains is minimized, and upward imports are strictly prohibited.

---

### 3.1. Architectural Layer Hierarchy

```mermaid
flowchart TD
    subgraph L6 ["Layer 6: Governance & AI Templates"]
        Governance["internal · AGENTS.md · llms.txt · .mcp.json"]
    end

    subgraph L5 ["Layer 5: Products & Portals"]
        Products["auth · cloud · dash · agent · course · krewire.com · krewire.github.io"]
    end

    subgraph L4 ["Layer 4: Single Developer Toolchain"]
        Driver["krew"]
    end

    subgraph L3 ["Layer 3: Krewire Framework"]
        Framework["krewire · @krewire/framework"]
    end

    subgraph L2 ["Layer 2: Domain & Interface Engines"]
        DomainLibs["go/* · ts/* · rs · php · py · test · ui · tui"]
    end

    subgraph L1 ["Layer 1: Kernel & Contracts"]
        Kernel["go/core/* · ts/core/*"]
    end

    subgraph L0 ["Layer 0: Language Runtimes & Stdlib"]
        StdLib["Go stdlib (CGO_ENABLED=0) · Web/Node stdlib · Rust · PHP · Python"]
    end

    Governance --> Products
    Products --> Framework
    Products --> Driver
    Driver --> Framework
    Framework --> DomainLibs
    DomainLibs --> Kernel
    Kernel --> StdLib
```

---

### 3.2. Layer Membership (generated)

The canonical layer membership, rules, and exceptions live in the machine-readable contract
[`conformance/architecture.json`](https://github.com/krewire/go/blob/84cb9aa884bb8980fbdcf74228117e73db4dccf6/devtools/conformance/architecture.json); see
[Architecture Contract](phase0/architecture-contract.md) for the data format and rule IDs.

<!-- archcontract:layers:begin -->
Generated from `devtools/conformance/architecture.json` (contract version 1.2.0). Do not edit by hand.

| Layer | Name | Intra-layer policy | Units |
|---|---|---|---|
| 5 | Unified Apex Portals & Workspaces | isolated | `github.com/krewire/dash` † |
| 4 | Application Engines & PaaS | isolated | `github.com/krewire/cloud` †, `github.com/krewire/auth` † |
| 3 | Universal Developer Driver & CLI | acyclic | `github.com/krewire/krew` † |
| 2 | Modular Domain Libraries & Adapters | acyclic | `api/contract`, `core/app`, `web/assets`, `security/auth`, `web/docs`, `data/cache`, `cloud`, `messaging/collab`, `api/commerce`, `core/config`, `devtools/conformance`, `data/file`, `data/fs`, `core/functional`, `web/i18n`, `messaging/mail`, `web/markdown`, `observability/telemetry`, `data/orm`, `async/resilience`, `web/router`, `runtime/wasm`, `security/http`, `data/storage`, `devtools/templates`, `testing`, `devtools/toolchain`, `security/validation`, `web/server`, `runtime/workgraph`, `github.com/krewire/go` †, `github.com/krewire/ui` †, `github.com/krewire/tui` †, `github.com/krewire/agent` †, `messaging/broadcast`, `cmd/krewire-go`, `security/crypto`, `data/db`, `messaging/event`, `async/feature`, `web/http`, `web/inertia`, `data/mysql`, `messaging/notification`, `core/plugin`, `data/postgres`, `async/process`, `async/queue`, `data/redis`, `core/resolver`, `async/schedule`, `data/search`, `messaging/sms`, `data/sqlite`, `web/svelte`, `web/tailwind`, `async/task`, `web/vanity`, `web/vue`, `async/workflow`, `ai/agent`, `ai/boost`, `ai/conformance`, `ai/core`, `ai/memory`, `ai/persona`, `ai/providers`, `ai/sdlc`, `ai/tools`, `mcp/transport`, `tui/core`, `tui/term`, `ui/components`, `ui/core`, `ui/dsl`, `ui/editors`, `ui/form`, `ui/ts`, `ui/kiw`, `ui/node`, `ui/panel`, `ui/styles`, `ui/widget` |
| 1 | Core Foundation & Kernel | ranked | `core/errors` (rank 0), `core/model` (rank 1), `core/version` (rank 1), `core/env` (rank 2), `core/lifecycle` (rank 2), `core/log` (rank 3) |
| 0 | Go Standard Library & OS Primitives | acyclic | Go standard library |

† placement taken from documentation; not verified against that repository's source.
<!-- archcontract:layers:end -->

---

### 3.3. Layering Invariants

Every invariant is a contract rule with a stable ID, enforced by
[`conformance/archcheck`](https://github.com/krewire/go/tree/84cb9aa884bb8980fbdcf74228117e73db4dccf6/devtools/conformance/archcheck) over all core modules (production and test files, all build tags):

1. **Downward-only directionality (`ARCH-L001`)** — an edge A → B requires layer(B) < layer(A), or, in the ranked kernel layer, rank(B) < rank(A).
2. **Peer isolation (`ARCH-L002`)** — units of an isolated layer (Layer 4 platforms, Layer 5 portals) never import each other; they collaborate through APIs, token federation, or events.
3. **Acyclic unit graph (`ARCH-L003`)** — no module-level dependency cycles, including test imports.
4. **Forbidden edges (`ARCH-L004`)** — explicit prohibitions such as `web` → `orm`/`cloud` (Pillar 2) and `ui` → `web`.
5. **Foundation names no higher unit (`ARCH-L005`)** — kernel packages contain no string literal naming a unit at or above them.
6. **Port & Adapter (`ARCH-P001`)** — core modules import only the standard library and other core modules; third-party drivers and compilers enter through `krewire/hub`. Existing violations are listed as owned, expiring exceptions in the contract.

`errs/dependency_test.go` and `model/dependency_test.go` additionally pin the kernel floor. The workspace inventory (`ARCH-C001`) keeps `go.work` and the contract in agreement.

---

## 4. Domain Model & Workload Spectrum

### The Workload Spectrum
The Krewire ecosystem progressively handles 8 canonical software capabilities without rigid silos or artificial kind boundaries:
- **Web Applications**: Full-stack dynamic web applications (HTTP router, DI container, SSR, client WASM).
- **CLI Tools**: Standalone terminal commands and developer utilities.
- **Static Sites**: Content and marketing sites with static site generation (SSG) and HMR.
- **Documentation Books**: Structured multi-chapter technical documentation books (powered by native `book`).
- **Workers**: Background processing queues, event consumers, and scheduled jobs.
- **Backend Services**: Headless backend microservices and RPC/REST APIs.
- **Gateways**: API gateways that proxy requests along a declarative route table and discover upstreams.
- **Infrastructure**: Declarative cloud infrastructure blueprints and state management.

### Scope Hierarchy as Code (`model.Scope`)
System boundaries are codified through five explicit scope levels:
```text
Workspace  ───►  Module  ───►  Domain  ───►  Service  ───►  Unit
```
- **Workspace:** Multi-module Go workspace rooted at `go.work`.
- **Module:** Deployable or distributable Go module (e.g. `github.com/krewire/krewire`).
- **Domain:** Functional subsystem or package group (e.g. `web`, `cloud`, `ui`).
- **Service:** Deployable service or autonomous process.
- **Unit:** Individual Go package, file, or component adhering to Single Responsibility Principle (SRP).

Scope levels structure architecture and testing across the workspace.

### Single Configuration Authority (zero-configuration conventions)
- zero-configuration conventions is the sole declarative configuration authority for the project. Obsolete formats (e.g., `ssg.yaml`) are strictly disallowed.
- Project name must follow kebab-case `^[a-z][a-z0-9-]*$`.
- Module path is validated against directory traversal risks (`CWE-22`).

---

## 5. Subsystem Architecture

### A. Core Control Plane & Base Primitives (`model`, `lifecycle`, `errs`)
- **Lifecycle & Module Registry (`lifecycle`):** Provides structured lifecycle phases (`Init`, `Start`, `Stop`) with supervisor capabilities, graceful shutdown, and context propagation.
- **Error Handling & Exit Codes (`errs`):** Structured error categorization (`UsageError`, `FailureError`), stack trace capture, and deterministic process exit codes (`0`, `1`, `2`).
- **Environment & Logging (`env`, `log`):** Standard-library-based structured logging (`log/slog`) with environment-aware formatting (JSON in production, styled text in local development) and automatic PII redaction.
- **Declarative Models & Boundaries (`model`):** Scope hierarchy, licensing tiers, and project validation constraints.
- **Versioning & Watermark (`version`):** Semantic version contracts, compatibility validation, and build signature watermarking.

### B. Domain Modules (36 Modules in `krewire`)
- **Web (`web`):** High-throughput HTTP routing, pipeline middleware, SSR templating, SSG asset pipeline, WebSocket-driven HMR, and API gateway routing.
- **Runtime (`runtime`):** WebAssembly client engine compiled with `GOOS=js`, providing a lightweight Virtual DOM (VDOM), declarative component mounting, and reactive widget islands.
- **Security (`sec`):** Secure defaults out-of-the-box: OWASP-compliant security headers, CSRF token generation/validation, CORS configuration, URL SSRF defense, and structured log sanitization.
- **Storage & Cloud (`storage`, `cloud`):** Pluggable object storage abstractions (local filesystem and cloud object stores) with deployment runners, service discovery, and worker queues.
- **Config & Validation (`config`, `validation`):** Type-safe YAML unmarshaling with struct tag validation (`validate:"required"`).

### C. Developer Tooling — `krew` (`krew`)
- **Unified Entry Point:** A single binary (`krew`) replacing fragmented shell scripts or separate CLI binaries.
- **Pipeline Dispatch:** `krew` inspects project markers and zero-configuration conventions to detect project kind (`shape`) and route commands:
  - `build` / `serve`: Dispatches SSG pipeline for `site`, book pipeline for `book`, or Go binary builds for `app`/`cli`.
  - `run` / `dev`: Executes local apps, standalone scripts, or defined tasks with hot-reload.
  - `deploy`: Prepares and stages production artifacts into `.krewire/dist/`.
  - `new` / `init`: Scaffolds projects from bootstrap blueprints and equips them with workload variants.
- **Dogfooding:** Built entirely on `tui` for interactive terminal UI, `errs` for status and error codes, and `version` for versioning.

### D. AI-Native Boost Engine (`boost` & `templates/boost`)
- **Embedded Agent Constitution:** Embedded via `//go:embed` into `boost`, providing a pre-configured multi-agent orchestration team (`.agents/`).
- **21 Specialized Agents & Workflows:** Covers planning, architecture, implementation, refactoring, security auditing, and continuous learning.
- **Project Governance:** Standardized rules and templates installed via `krew boost install` into any new or existing repository.

---

## 6. Progress Tracking & Quality Gates

### GitHub Issues as SSOT
Active tasks, features, and fixes are maintained as GitHub Issues under `krewire/krewire`. Every issue contains verifiable checklists (`- [ ]` / `- [x]`).

### Required Quality Gates
Every contribution must cleanly pass the monorepo quality gates:
```bash
gofmt -l .        # Must output nothing
go vet ./...      # Must pass without lint warnings
go test ./...     # All unit and integration tests must pass
go build -o bin/krew ./github.com/krewire/krew/cmd/krew # CLI binary must build cleanly
```
