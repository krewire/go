# Krewire Canonical Definition, Taxonomy, and Identity

| Field | Value |
|---|---|
| ID | STR-001 |
| Title | Krewire Canonical Definition, Taxonomy, and Brand Identity |
| Status | Approved (Canonical Single Source of Truth) |
| Date | 2026-11-21 |
| Owners | Krewire Strategy & Architecture Maintainers |
| Precedence | Precedence 1 (Core Ecosystem Identity) |

---

## 1. Executive Summary

This document establishes the canonical, approved identity, definition, taxonomy, and communication standards for **Krewire**.

Historically, Krewire has been described using overlapping formulations—such as a "Go-first software engineering ecosystem", an "end-to-end digital SDLC ecosystem", an "application ecosystem", or a "collection of modular Go libraries". While these terms capture related capabilities, this document resolves ambiguity by establishing one authoritative Single Source of Truth (SSOT).

Every repository, documentation portal, CLI command, presentation, and marketing surface across the Krewire organization must align with the definitions specified herein.

---

## 2. Canonical Definitions Across Communication Tiers

### 2.1 The Canonical One-Sentence Definition

> **Krewire is an end-to-end, Go-first digital SDLC ecosystem engineered to build, run, and scale secure, sustainable, and scalable software products from specification to production.**

---

### 2.2 Short Variant (~120–160 characters)
*Intended for GitHub repository descriptions, package manager tags, social media bios, and search engine metadata.*

- "The Go-first digital SDLC ecosystem for building secure, sustainable, and scalable software."

---

### 2.3 Standard Variant (~50 words)
*Intended for repository README headers, documentation overviews, landing page hero summaries, and press introductions.*

- "Krewire is a Go-first digital SDLC ecosystem that unifies developer tooling, modular domain libraries, and application runtimes under one cohesive architecture. Built around three immutable pillars—Secure, Sustain, and Scalable—it eliminates toolchain fragmentation and delivers near-zero cost software ownership from initial specification to cloud production."

---

### 2.4 Extended Variant (~150–250 words)
*Intended for executive summaries, whitepapers, keynote addresses, contributor guides, and institutional partnerships.*

- "Krewire is an end-to-end digital SDLC ecosystem engineered in Go to bridge the divide between software consumption and sovereign software creation. Modern engineering is plagued by deep toolchain fragmentation, bloated runtime dependencies, fragile build systems, and prohibitive operational costs. Krewire replaces this complexity with a unified, standard-library-aligned battery driven by a single developer CLI (`krew`).

  The ecosystem spans the entire software development lifecycle—from early specification and autonomous AI agents, to typed domain libraries, pure-Go UI rendering, enterprise identity (SSO/RBAC), hybrid PaaS, and self-hosted server orchestration.

  Everything in Krewire is governed by three non-negotiable architectural pillars: **Secure** (safety by default, stdlib-first, zero hardcoded secrets), **Sustain** (near-zero cost engineering, small RAM footprint (minimal services measured at 10–18 MiB RSS; [process baseline](../benchmarks/process-baseline.md))s, single static binary embed, permanent MIT open core), and **Scalable** (additive growth across seven pipeline stages without rewrites). Through this cohesive architecture, Krewire ensures that a single developer or small engineering team can build and afford sovereign, world-class digital products a decade into the future."

---

## 3. Taxonomy & Structural Distinctions

To prevent organizational confusion, maintainers and AI agents must strictly observe the following architectural distinctions:

### 3.1 Ecosystem
- **Definition**: The entire multi-repository federation, collective community, design system, specifications, developer tools, and platform engines.
- **Rule**: Never refer to the single core monorepo (`krewire/krewire`) as "the ecosystem". The core monorepo is merely the foundational component *of* the ecosystem.

### 3.2 Core Monorepo
- **Definition**: The repository [`krewire/krewire`](https://github.com/krewire/krewire).
- **Contents**: Foundational kernel packages (`model`, `lifecycle`, `errs`), modular domain packages (`pkg/*`), the developer CLI driver (`krew`), and official starter blueprints (`templates/`).
- **Licensing**: 100% MIT Open Source forever.

### 3.3 Framework & Modular Libraries
- **Definition**: The 36 independent Go modules housed under `krewire/*` (`web`, `orm`, `cache`, `sec`, `storage`, `resilience`, etc.; see the [Core Module Inventory](../modules/inventory.md)).
- **Rule**: Krewire is distributed as modular, composable libraries, not an inflexible mega-framework. Projects import only what they need; unreferenced packages add zero bytes and zero runtime cost.

### 3.4 Toolchain
- **Definition**: The unified developer CLI `krew` (`krew`), declarative configuration engine (zero-configuration conventions), code generators, formatters, and release qualification runners.
- **Rule**: `krew` drives all eight workload kinds (`app`, `cli`, `site`, `book`, `worker`, `service`, `gateway`, `infra`).

### 3.5 Platform Products & Design Primitives
- **Definition**: Distinct higher-tier applications, services, and design primitives built within the Krewire ecosystem:
  - **Krew** (`krew`): Unified developer toolchain and CLI driver (Open Source, MIT).
  - **Krewire Agent** (`agent`): Autonomous AI agent engine and multi-provider LLM runtime (Open Source, MIT).
  - **Krewire TUI** (`tui`): Lightweight, pure-Go TUI framework and terminal design primitives with zero external dependencies (Open Source).
  - **Krewire UI** (`ui`): clean, modern `.kiw` design system (66 components, Model C Go packages, pure Go & Tailwind CSS) (Open Source).
  - **Krewire Cloud** (`cloud`): Hybrid PaaS control plane, process supervisor, and edge gateway (Private Enterprise).
  - **Krewire Auth** (`auth`): Multi-tenant SSO (OIDC/SAML2), MFA (TOTP), and RBAC platform (Private Enterprise).
  - **Krewire Dash** (`dash`): AI-native virtual workspace, execution sandboxes, and collaboration console (Private Enterprise).
  - **Krewire Internal** (`internal`): Private engineering governance, ADRs, and roadmaps.
  - **Krewire Portal** (`krewire.com`): Official website and documentation hub.
  - **Community Portal** (`krewire.github.io`): Community launchpad, contributor portal, sponsorship information, and public release distribution.

---

## 4. Licensing Posture & Maturity Matrix

Licenses below summarize each repository's root `LICENSE`, verified 2026-12-11. The canonical inventory, including visibility and distribution model, is [GOV-001](./open-source-and-commercial-boundaries.md#2-repository-visibility-and-licensing-matrix); a repository's own `LICENSE` file is authoritative. Krewire as a whole is a mixed-license ecosystem.

| Repository | Scope | License | Posture / Tier | Maturity Level |
|---|---|---|---|---|
| `krewire` | Foundational monorepo (36 domain modules) | MIT | Open Core Foundation | Production-Ready |
| `hub` | Public Port & Adapter repository (3rd-party drivers & adapters) | MIT | Open Core Foundation | Production-Ready |
| `tui` | Terminal UI framework & ANSI primitives | MIT | Open Core Foundation | Production-Ready |
| `ui` | Component catalog & design tokens | MIT | Open Core Foundation | Production-Ready |
| `krewire.github.io` | Community portal & release distribution hub | MIT | Community Portal | Production-Ready |
| `krewire.com` | Official website & documentation portal | MIT | Official Production Workload | Production-Ready |
| `internal` | Private governance & architecture ADRs | Proprietary (private) | Internal Maintainer Hub | Active Governance |
| `cloud` | Hybrid PaaS & control plane | Proprietary (private) | Enterprise PaaS Platform | Staged / Preview |
| `auth` | Enterprise IAM, SSO & RBAC | Proprietary (private) | Enterprise Security Platform | Staged / Preview |
| `dash` | Virtual workspace & dev sandboxes | Proprietary (private) | Enterprise Collaboration | Staged / Preview |
| `krew` | Developer toolchain & CLI driver | MIT | Open Core Toolchain | Active Development |
| `agent` | Autonomous AI agent engine & LLM provider runtime | MIT | Open Core Agent Engine | Not yet assessed |

---

## 5. The Three Pillars (3S) Guardrail

The three architectural pillars of Krewire are non-negotiable and strictly invariant:

1. **Secure**: Safety by default, standard-library-first dependencies, path traversal guards (`SafePath`), zero hardcoded secrets, contextual escaping.
2. **Sustain**: Near-zero operational cost, small RAM footprint (minimal services measured at 10–18 MiB RSS; [process baseline](../benchmarks/process-baseline.md)), single static binary embed (`CGO_ENABLED=0`), pure Go runtime, permanent MIT open core.
3. **Scalable**: Additive growth across the 7-stage progressive pipeline without rewrites, reversible database/cache provider swapping, decoupled lateral gateways.

> [!IMPORTANT]
> The three pillars must remain exactly **Secure**, **Sustain**, and **Scalable**. Keep all three names explicit, immutable, and at the same architectural tier. Never rename, merge, reorder, or replace them with action verbs or synonyms (such as *Protect*, *Preserve*, or *Evolve*).

---

## 6. Documentation & Website Synchronization Checklist

When updating public documentation, repository descriptions, or marketing materials:

- [ ] Confirm repository description matches the **Short Variant**.
- [ ] Confirm README introduction uses the **Canonical One-Sentence** or **Standard Variant**.
- [ ] Ensure distinction between the open-source **Core Monorepo** and higher-tier **Platform Products** is preserved.
- [ ] Ensure open-source scope is accurate (do not claim closed-source or enterprise platforms are MIT-licensed).
- [ ] Ensure maturity claims accurately reflect the **Maturity Level** matrix.
- [ ] Verify the Three Pillars are explicitly written as **Secure**, **Sustain**, and **Scalable**.
