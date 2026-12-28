# Ecosystem Dependency Model & Directed Acyclic Graph (DAG)

This specification defines the canonical architectural DAG, package ownership boundaries, and dependency invariants across the Krewire ecosystem.

---

## 1. The Ecosystem Capability & Dependency DAG

The Krewire ecosystem follows a strict downward dependency hierarchy:

```text
Layer 5: Applications & Portals (krewire.com, krewire.github.io)
   ↓
Layer 4: Platform Engines & Standalone Products
   ├── Standalone Products: Dash (Virtual Workspace)
   └── Horizontal Platform Capabilities: Cloud (PaaS) || Auth (IAM/SSO)
   ↓
Layer 3: Developer Driver & CLI (krew)
   ↓
Layer 2: UI Foundation (ui / .kiw components), Hub Adapters & Domain Modules
   ↓
Layer 1: Core Foundation & Kernel (model, errs, version, lifecycle)
   ↓
Layer 0: Go Standard Library & OS Primitives
```

---

## 2. Compile-Time vs. Runtime Integration Boundaries

A critical architectural distinction is maintained between **compile-time dependencies** and **runtime integrations**:

### Compile-Time Dependencies (Go Module Imports)
- **No Upward Imports**: A layer may import the same or a lower layer (`Layer N → Layer ≤ N`); same-layer imports must keep the graph acyclic. Lower layers must **never** import higher layers, and no direct or indirect cycle is allowed ([Dependency Policy](./dependency-policy.md)).
- **Zero Peer Coupling (Lateral Independence)**: Lateral Layer 4 and 5 platforms (`cloud`, `auth`, `krew`, `dash`) are lateral peers. They **never** import each other's Go packages or private source trees directly.
- **Tooling Isolation Guard**: Domain modules must never import the CLI tool (`krew`).

### Runtime / Service Integrations (Decoupled Protocols)
- **Horizontal Services**: `cloud` and `auth` are horizontal platform capabilities. Products (`dash` or third-party applications) integrate with them over standard decoupled interfaces:
  - OpenID Connect (OIDC) / OAuth 2.0 / JWKS public token verification.
  - HTTP REST APIs via edge reverse proxy / gateway (`https://api.krewire.com/auth`, `https://api.krewire.com/cloud`).
  - Asynchronous event bus / SSE event streams.
- **No Mandatory Coupling**: Hosted `cloud` and `auth` are never mandatory prerequisites for standalone product operation. `dash` can operate completely self-hosted and standalone without hosted cloud subscriptions.

---

## 3. Product Ownership & Autonomy

- **Dash**: Virtual developer workspace, execution sandboxes, and collaboration console.
- Sibling platforms never couple at compile time or deployment time.

---

## 4. Enforcement & Automated Quality Gates

Layering invariants are enforced automatically in CI and local testing:
- `internal/devtools/conformance/archcheck` (`go run ./internal/devtools/conformance/cmd/archcheck`): enforces the dependency policy — no upward imports, no cycles, no unapproved third-party imports.
- `gofmt` & `go vet`: Validates structural hygiene and absence of cyclic dependencies.
- `CGO_ENABLED=0 go build ./...`: Enforces Go-first portability without native C runtime dependencies.
