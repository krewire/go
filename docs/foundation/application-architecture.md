---
title: "Application Runtime Architecture Specification"
description: "Industry-standard runtime specification covering composition root, two-phase bootstrap, IoC container, service providers, HTTP/controller orchestration, data persistence, and frontend-agnostic view lifecycles."
date: "2026-12-26"
---

# Application Runtime Architecture Specification

Canonical architectural specification for building and running fullstack, service, and modular applications on `pkg.krewire.com/go/app`. It defines the separation of concerns, execution sequence, dependency boundaries, fault-tolerance model, persistence layering, and presentation lifecycle from initial instantiation to graceful shutdown.

---

## 1. Architectural Topology & Separation of Concerns

The application runtime enforces strict **Separation of Concerns (SoC)** across four foundational control components, each owning a single architectural responsibility:

| Component | Architectural Role | Primary Responsibility | Package / Anchor |
| :--- | :--- | :--- | :--- |
| **Application Kernel** | Control Plane & Execution Engine | Governs request dispatching, middleware pipelines, health/readiness probes, metrics, and runtime execution state. | `pkg.krewire.com/go/app/http.Kernel` |
| **Application Bootstrapper** | Lifecycle Runner & Signal Orchestrator | Drives initialization, two-phase provider mounting, worker startup, OS signal handling (`SIGINT`/`SIGTERM`), and graceful shutdown. | `(*Application).Boot`, `(*Application).Run` |
| **IoC / DI Container** | Service Registry & Dependency Graph | Manages service bindings, singleton/transient lifetimes, and decoupled dependency resolution across modules and providers. | `pkg.krewire.com/go/app/kernel.Container` |
| **Configuration Manager** | Configuration & Environment Adapter | Normalizes configuration defaults, resolves environment overrides, validates startup invariants, and projects runtime settings. | `pkg.krewire.com/go/app/config.Config` |

### End-to-End Runtime Execution Flow

```text
Composition Root: app.New(cfg)
  │
  ├─▶ Normalize Config & Resolve ENV Precedence (Defaults < File < ENV)
  ├─▶ Initialize Structured Logger & Root Error/Panic Recovery Boundary
  ├─▶ Allocate IoC Container & Bind Core Primitives (config, logger, error_handler, cache, mailer)
  └─▶ Construct Unbooted Application & HTTP Kernel
        │
        ▼
Lifecycle Runner: app.Boot(ctx) / app.Run(ctx)
  │
  ├─▶ Validate Startup Security Posture & Environment Invariants
  ├─▶ Connect Data Store & Execute Embedded Migrations (if configured)
  ├─▶ Phase 1 — Register: Modules.Register() ──▶ Providers.Register()
  │     └─ Bind services, sub-providers, plugins, and routes into Container (no cross-service side effects)
  ├─▶ Phase 2 — Boot: Modules.Boot() ──▶ Providers.Boot()
  │     └─ Activate services, register lifecycle hooks, global middleware, and plugins
  ├─▶ Start Background Workers & Mark Readiness Probes Started
  └─▶ Delegate Runtime Traffic to app.Kernel
        │
        ▼
Transport Pipeline: Kernel.Router
  │
  └─▶ Global Middleware ──▶ Route Match ──▶ Route Middleware ──▶ Request/Response Context
        │
        ▼
Application Adapter: Controller
  │
  ├─▶ Input Binding & DTO Validation
  ├─▶ Application-Level Error Handler (Domain/Validation → Standardized Protocol Response)
  ├─▶ Domain Event Dispatcher (Sync/Async Side Effects)
  ├─▶ Action / Application Service Method
  │     └─▶ Repository Contract ──▶ Query Builder / Tx ──▶ Domain Model / Entity ──▶ Database
  └─▶ Presentation Layer: View Renderer Adapter (.kiw, React, Vue, or Headless)
        └─▶ Mount ──▶ Boot (SSR) ──▶ Hydrate ──▶ BeforeUpdate ──▶ OnUpdate ──▶ AfterUpdate
              (Full-Page Navigation or Partial / Fragment Refresh)
```

---

## 2. Composition Root & Application Instantiation (`app.New`)

Application execution begins at the **Composition Root** (`cmd/<app>/main.go`), where the consumer declares and instantiates the application via `app.New(cfg)`:

1. **Zero Side-Effect Construction:** `app.New` returns an unbooted `*Application` instance. It does not open network listeners or execute blocking I/O during construction, ensuring deterministic unit testing and fast dry-run inspection.
2. **Primordial Wiring:** During instantiation, `app.New` normalizes configuration, initializes the structured logger, constructs the IoC `Container` and HTTP `Kernel`, and binds foundational primitives (`"config"`, `"logger"`, `"log_dir"`, `"error_handler"`, `"cache"`, `"mailer"`).
3. **Default Capabilities:** Core platform providers (such as `LoggingServiceProvider`) and default view filesystems (resolving `views/`, `web/views/`, or `resources/views/` when present) are attached automatically unless explicitly overridden.

---

## 3. Two-Stage Bootstrap & Kernel Delegation (`Boot` → `Kernel`)

The runtime separates **assembly** (`app.New`) from **activation** (`Boot`) and **execution** (`Kernel`):

1. **Idempotent Initialization (`Boot`):** `Application.Boot(ctx)` acquires an exclusive lock, ensures single execution, evaluates runtime posture, connects configured databases and runs migrations, executes the two-phase provider lifecycle, invokes `OnStart` hooks, starts background workers, and transitions the health probe to started (`MarkStarted()`).
2. **Runtime Execution (`Run` & `Kernel`):** `Application.Run(ctx)` enforces required environment invariants (such as application keys), runs `Boot(ctx)`, binds the hardened HTTP server from `Kernel.NewServer(addr)`, and listens for termination signals (`os.Interrupt`, `syscall.SIGTERM`).
3. **Graceful Teardown (`Shutdown`):** Upon signal cancellation, the server enters a bounded drain window (`ShutdownTimeout`):
   * Readiness probes transition to draining (`MarkDraining()`).
   * In-flight HTTP requests complete before the listener closes.
   * Background workers stop and flush pending tasks.
   * `OnStop` hooks and module `Shutdown` hooks execute in **reverse registration order** (LIFO).
   * Cache and database connection pools close cleanly.

---

## 4. Configuration Resolution, 12-Factor Precedence & IoC Container

### 4.1 Configuration Precedence & Environment Alignment

Configuration adheres to **12-Factor App** principles to ensure parity across local, testing, staging, and production environments:

1. **Deterministic Precedence:** Settings resolve in strict ascending priority:
   ```text
   Struct / Code Defaults  <  Configuration File (krewire.yaml)  <  Environment Variables (ENV)
   ```
2. **Schema Normalization:** `Config.Normalize()` enforces safe production defaults (bind address, health/readiness/metrics paths, trusted proxy CIDRs, log level/format, and debug flags) before any subsystem consumes the configuration.
3. **Single Source of Truth & Controlled Projection:** Once normalized, the immutable `Config` snapshot is bound inside the IoC `Container` so `Boot`, `Kernel`, and user modules resolve configuration identically without scattered `os.Getenv` lookups. When external plugins, child processes, or runtime adapters require environment variables, `AppConfig` projects explicitly scoped variables rather than mutating global state unpredictably.

### 4.2 IoC / Dependency Injection Container

The `Container` (`pkg.krewire.com/go/app/kernel`) serves as the runtime service registry:

* **Lifetime Management:** Supports singleton instances (`Singleton`), per-resolution factories (`Provide`), and named bindings (`Bind` / `ResolveNamed`).
* **Dependency Decoupling:** High-level business modules depend on abstract ports (interfaces) resolved through the container rather than concrete infrastructure drivers, enabling driver substitution (e.g., swapping in-memory cache for Redis or disk storage for object storage) without changing domain logic.

---

## 5. Root-Level Observability & Fault-Tolerance Boundary

Before any user provider or module executes, the bootstrapper establishes an outer **Fault-Tolerance and Observability Boundary**:

1. **Structured Logging:** Configures a `slog.Logger` with environment-appropriate output (`json` in production, `text` in local development), configurable severity (`debug`, `info`, `warn`, `error`), and automatic request/error correlation IDs (`X-Request-Id`, `X-Error-Id`).
2. **Root Panic & Boot Error Recovery:**
   * Startup failures in `Boot` and server transport failures in `Run` are intercepted via `ReportError`, logged with full structured attributes, and returned with deterministic exit semantics.
   * Runtime panics inside HTTP handlers or background workers are recovered at the boundary so a single fault never crashes the process uncontrollably.
3. **Environment-Aware Redaction & Persistence:**
   * In production (`Debug == false`), 5xx and panic responses redact internal stack traces and expose only a safe message alongside a correlation `log_id`. Full redacted diagnostics are persisted under `LogDir` (`data/logs/`) for operator inspection.
   * In development (`Debug == true`), diagnostic responses surface error types, request context, and stack traces to accelerate debugging.

---

## 6. Service Providers & Two-Phase Lifecycle

**Service Providers** (`Provider`, `BootableProvider`, `AppProvider`) and **Modules** (`Module`) are the canonical extension units that govern all user application capabilities.

### 6.1 Two-Phase Execution (`Register` → `Boot`)

Executing all providers in two distinct phases eliminates ordering fragility and circular dependency errors:

1. **`Register` Phase (Declaration & Binding):**
   * Registers service factories, interface implementations, sub-providers, and plugin contracts into the `Container`.
   * **Invariant:** `Register` must not resolve or invoke services owned by other providers, because peer registrations may not yet be complete.
2. **`Boot` Phase (Activation & Wiring):**
   * Executes after every module and provider has finished `Register`.
   * Safely resolves cross-provider dependencies from the `Container` and attaches runtime behavior.

### 6.2 Provider Capabilities

A provider orchestrates five distinct application concerns:

| Subsystem | Role | Execution Timing |
| :--- | :--- | :--- |
| **Provider / Service Registration** | Registers domain services, sub-providers, and infrastructure adapters into the `Container`. | `Register` phase |
| **Application Lifecycle Hooks** | Attaches `OnStart`, `OnStop`, and module `Shutdown` callbacks for startup warmup and graceful teardown. | `Boot` / `Shutdown` phases |
| **Router & Endpoint Binding** | Mounts domain route registrars (`routes/web.go`, `routes/api.go`, `routes/webhook.go`, `routes/mcp.go`). | `Register` / `Boot` |
| **Global Middleware** | Configures cross-cutting transport policies (CORS, CSRF, security headers, trusted proxies, input trimming, method override, telemetry). | `Kernel` / `Boot` |
| **Plugin Extensions** | Mounts self-contained third-party or ecosystem plugins conforming to the framework plugin contract. | `Register` & `Boot` |

---

## 7. HTTP Transport & Front-Controller Pipeline (`Router`)

Incoming network traffic enters `Kernel.Router` (`pkg.krewire.com/go/web/router`), following the **Front Controller** pattern:

1. **Global Middleware Pipeline:** Every request traverses security, observability, and normalization layers (request ID injection, panic recovery, metrics counters, trusted-proxy extraction, CORS/CSRF enforcement) before route matching or dispatch.
2. **HTTP Routing:** Resolves method/path patterns, extracts route and query parameters, enforces route group prefixes, and supports content negotiation.
3. **Request / Response Abstraction:** Provides a typed execution context carrying request metadata, validated inputs, authentication/authorization principals, CSRF tokens, and standardized response writers (JSON, HTML, streams, status codes).
4. **Route-Scoped Middleware Chain:** Executes composable, onion-model middleware attached to specific route groups or individual endpoints (e.g., authentication guards, RBAC policies, rate limiters, idempotency checks) around the target handler.
5. **Controller Dispatching:** Invokes the matched controller method or functional handler.

---

## 8. Application Adapter & Orchestration Layer (`Controller`)

The **Controller** acts as a thin **transport-to-domain adapter**. It translates protocol inputs into application commands and converts application outcomes into protocol responses without embedding business rules:

1. **Input Binding & DTO Validation:** Unmarshals headers, path/query parameters, and request bodies into strongly-typed **Data Transfer Objects (DTOs)** and validates structural and field invariants before domain execution.
2. **Action / Application Service Invocation:** Delegates business workflows to dedicated **Action Handlers** or **Application Services** (use cases) inside `app/modules/<domain>/service.go`.
3. **Domain Event Dispatching:** Emits domain or integration events via an **Event Dispatcher / Bus** so secondary side effects (audit logs, notifications, webhooks, cache invalidation) execute decoupled from the primary transaction.
4. **Application-Level Error Handling:** Translates domain, authorization, and validation errors into standardized protocol responses (such as structured JSON error envelopes / RFC 9457 Problem Details for APIs or localized validation error bags for UI forms), distinct from root-level panic recovery.
5. **Response / View Resolution:** Selects between structured API serialization or delegating a `ViewModel` to the Presentation Layer.

---

## 9. Data Persistence & Infrastructure Layer

Persistence follows **Clean / Hexagonal Architecture** principles so business logic remains independent of storage engines:

```text
Controller ──▶ Action / Service Method ──▶ Repository Interface (Domain Port)
                                                  │
                                                  ▼ (Implemented by Infrastructure)
                                           Repository Implementation
                                                  │
                                                  ▼
                                           Query Builder / ORM & Transaction (Tx)
                                                  │
                                                  ▼
                                           Domain Model / Entity ◀──▶ Database Pool
```

1. **Access Path:** Persistence operations are orchestrated by **Action / Service Methods** (and only directly by controllers in trivial read-only or CRUD passthroughs where no domain invariants exist).
2. **Domain Model / Entity:** Represents core business entities and value objects (`model.go`), encapsulating domain invariants independent of transport DTOs and database driver specifics.
3. **Repository:** Defines domain-oriented persistence contracts (`FindByID`, `Save`, `List`) in `store.go`, isolating application services from SQL syntax or storage backends and enabling fast in-memory test doubles.
4. **Query Builder & Transaction Boundary:** Translates repository calls into parameterized, injection-safe queries (`pkg.krewire.com/go/data`), supporting schema migrations and explicit **Unit of Work / Transaction (`Tx`)** boundaries across multi-step writes.
5. **Database Engine & Connection Pool:** Manages driver connections, pooling limits, readiness health checks, and clean shutdown closure.

---

## 10. Frontend-Agnostic Presentation & View Lifecycle Layer

The **Presentation Layer** decouples server-side application data from rendering engines via a pluggable **View Renderer Contract** (`ViewEngine` / `SetViewRenderer`) and a deterministic **View Lifecycle**.

### 10.1 Frontend-Agnostic Renderer Adapter

Controllers and services pass view names and serializable `ViewModel` payloads to the application view interface (`Application.View` / `Application.RenderView` / `Application.RenderViewResult`), which infers the engine from the file extension (`DetectViewEngine`) and delegates to the registered renderer adapter:

* **Native SSR Templates (`.kiw`):** Zero-runtime server-side rendering via `pkg.krewire.com/go/app/view.KiwRenderer` with automatic component catalog resolution and POST-form CSRF token injection.
* **Declarative Go UI (`.go`):** Flutter-style Go component trees rendered via `pkg.krewire.com/go/app/view.GoUIRenderer` and `pkg.krewire.com/go/ui/node`.
* **Safe Markdown Content (`.md` / `.markdown`):** Sanitized Markdown-to-HTML rendering via `pkg.krewire.com/go/app/view.MarkdownRenderer` and `pkg.krewire.com/go/web/markdown`.
* **External Component & Island Adapters (`.vue`, `.jsx`, `.tsx`, `.astro`, `.svelte`, `.blade.php`, Livewire):** Pluggable `IslandRenderer`, `BladeRenderer` (`.blade.php`), and `LivewireRenderer` (`.livewire.php` / `.livewire.blade.php`) adapters that delegate to real server-side rendering via `HTTPSSRAdapter` (HTTP SSR worker) or `CommandSSRAdapter` (direct executable execution without a shell) when attached via `(*RendererRegistry).AttachSSR`, or emit safe progressive `<krewire-island>` / Livewire `wire:snapshot` hydration envelopes by default.

### 10.2 Application Phase State Machine (`AppPhase`)

The runtime exposes deterministic, thread-safe phase transitions via `(*Application).Phase()` and `(*Application).OnPhaseChange(fn)`:

`created` → `before_boot` → `migrating` → `registering` → `booting` → `starting` → `ready` → `draining` → `stopping` → `stopped`.

### 10.3 Platform-Agnostic Targets & Runners (`app.New` → Any Platform)

The same `app.New(cfg)`, `Container`, `AppPhase`, `Provider`, `Plugin`, `EventBus`, `Gate`, `Service`/`Action`, `Repository`/`DB`, and `View`/`Renderer` contracts run across every execution surface. Only the active `Runner` (and its transport kernel / view adapter) changes:

| Target Constant | Default Kernel / Adapter | View Surface |
| :--- | :--- | :--- |
| `TargetWeb` (`"web"`) | `app/http.Kernel` (`DefaultHTTPRunner`) | `.kiw`, `.go`, `.md`, `.vue`, `.jsx`, `.tsx`, `.astro`, `.svelte`, `.blade.php`, Livewire |
| `TargetCLI` (`"cli"`) | `app/term.Kernel` (`DefaultTermRunner`) | `view/tui` (`.tui` / `"tui"` / `"term"` via `TUIRenderer` & `prompt.IO`) |
| `TargetService` / `TargetWorker` | `DefaultServiceRunner` | Headless background workers, queues, schedulers, event consumers |
| `TargetDesktop` / `TargetNative` / `TargetMobile` / `TargetIoT` / `TargetCustom` | `PlatformKernel` / `RunnerFor(target, name, fn)` | Native windowing, mobile bridge, embedded/IoT loop, or custom renderer |

Switch targets via `Config.Target` (`APP_TARGET`), `(*Application).UseRunner(r)`, or `(*Application).UsePlatformKernel(pk)`.

### 10.4 Standalone Libraries (`go/<module>`) vs. Runtime Adapters (`go/app/<module>`)

To keep downward-only dependencies acyclic and allow developers to consume individual Krewire Libraries without pulling in the full application runtime, standalone libraries remain separate from `go/app/*` composition adapters:

| Standalone Library | `go/app/*` Runtime Adapter | Why Both Exist |
| :--- | :--- | :--- |
| `go/ui` | `go/app/view` | `go/ui` holds zero-dependency UI primitives (`.kiw`, `components`, `styles`, `node`); `go/app/view` composes `go/ui` + `go/web` + `go/tui` into `RendererRegistry`, SSR bridges, CSRF injection, and HTTP asset mounting (`go/app/ui` remains as a deprecated alias shim for backward compatibility). |
| `go/tui` | `go/app/term` | `go/tui` holds standalone terminal/CLI/screen primitives; `go/app/term` wires them into `Application` as a `PlatformKernel`, `Runner`, and CLI/prompt helper (`go/app/tui` remains as a deprecated alias shim for backward compatibility). |
| `go/data` | `go/app/data` | `go/data` holds ORM/drivers/repositories; `go/app/data` composes DB opening, `MigrateFS`, cache, and storage into `Application`. |
| `go/config` | `go/app/config` | `go/config` is the generic YAML+ENV loader; `go/app/config` defines the typed `Application` runtime `Config` struct and 12-Factor normalization/projection. |
| `go/security` | `go/app/security` | `go/security` holds crypto/auth/authz/validation primitives; `go/app/security` wires HTTP guards, DTO binding, and `PolicyGate` into `Application`. |

### 10.2 Component & View Lifecycle

Views and interactive UI components progress through a structured, predictable lifecycle spanning server rendering and client reactivity:

| Phase | Hook / Stage | Execution Context | Responsibility |
| :--- | :--- | :--- | :--- |
| **Initialization** | `Mount` | Server / App | Resolves route context, authorization state, initial props, and server-side dependencies. |
| **Rendering** | `Boot` | Server / App | Compiles templates, resolves nested components, injects security tokens (CSRF), and produces initial HTML or state payload. |
| **Activation** | `Hydrate` | Client / Browser | Attaches event listeners, client runtime bindings, and reactive state onto server-rendered DOM without destructive re-renders. |
| **Pre-Update** | `BeforeUpdate` | Client / Hybrid | Captures pre-mutation snapshots, validates pending state changes, or prepares optimistic UI transitions before DOM reconciliation. |
| **Reconciliation** | `OnUpdate` | Client / Hybrid | Computes state diffs and applies targeted DOM patches or server-streamed fragment morphs. |
| **Post-Update** | `AfterUpdate` | Client / Hybrid | Executes post-DOM-commit effects (focus restoration, scroll anchoring, third-party widget sync, telemetry). |

### 10.3 Navigation & Refresh Strategies

The presentation layer supports two complementary update strategies depending on route and component requirements:

1. **Full-Page Refresh (MPA / Standard SSR):** Executes a complete server-side `Mount → Boot` cycle, returning a full HTML document with updated layout, metadata, and security headers.
2. **Partial / Fragment Refresh (Progressive / Streaming):** Executes targeted server rendering or state reconciliation for a bounded component subtree, updating only affected DOM regions via fragment morphing, island hydration, or reactive JSON patches while preserving surrounding client state.

---

## 11. Architectural Invariants Checklist

| Invariant | Enforcement Rule |
| :--- | :--- |
| **Acyclic Dependency Flow** | Dependencies flow downward only: Transport (`Router`/`Controller`) → Application (`Service`/`Action`/`DTO`) → Domain (`Entity`/`Repository Port`) → Infrastructure (`Query`/`Database`/`Renderer`). |
| **Two-Phase Provider Isolation** | Providers never resolve peer services during `Register`; cross-service wiring occurs exclusively during `Boot`. |
| **Dual Error Boundaries** | Infrastructure faults and panics terminate at the **Root-Level Error Boundary** (`Boot`/`Kernel`); domain and validation faults are handled by the **Application-Level Error Handler** (`Controller`). |
| **Thin Transport Adapters** | Controllers handle DTO validation, service invocation, event dispatch, and response mapping—never raw SQL or core business rules. |
| **12-Factor Configuration** | `Defaults < File < ENV` precedence resolved once into `Config` and bound into `Container` as the runtime Single Source of Truth. |
| **Renderer Agnosticism** | Application logic interacts only with `View(name, data)` / `ViewRenderer` contracts, keeping domain code independent of `.kiw`, React, or Vue. |

---

## Related Documentation

- [Architecture — Krewire Ecosystem](./architecture.md)
- [Directory Structure Standard](../directory-structure.md)
- [Module Reference: `app`](../modules/app.md)
- [Runtime Architecture](./runtime-architecture.md)
