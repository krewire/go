# Open-Source Core and Commercial Boundaries

| Field | Value |
|---|---|
| ID | GOV-001 |
| Title | Krewire Open-Source Core and Commercial Boundaries Policy |
| Status | Approved (Canonical Governance Policy); revision 2 (repository inventory reconciliation) pending maintainer approval — [#831](https://github.com/krewire/krewire/issues/831) |
| Date | 2026-12-11 (revision 2); original approval 2026-11-21 |
| Inventory verified | 2026-12-11, against GitHub organization metadata and each repository's root `LICENSE` |
| Owners | Krewire Governance & Open-Source Maintainers |
| Precedence | Precedence 1 (Core Governance Baseline) |

---

## 1. Executive Summary

This document establishes the official governance policy for **Krewire**, defining the boundary between the MIT-licensed foundation repositories, self-hostable developer tools, private enterprise platforms, and proprietary products.

Krewire is a **mixed-license ecosystem**. Some repositories are public and MIT-licensed; others are private and proprietary. Krewire as a whole is **not** an open-source project, and the MIT License of any single repository is not a license grant for the ecosystem, its hosted services, or its commercial offerings. Developer trust requires honesty about exactly which code is MIT-licensed, which is proprietary, and which offerings are commercial.

> [!NOTE]
> This policy summarizes repository metadata. It is not legal advice. For any repository, the root `LICENSE` file is the authoritative statement of the rights granted for that repository's code; if this policy and a `LICENSE` file disagree, the `LICENSE` file governs and this policy must be corrected.

---

## 2. Repository Visibility and Licensing Matrix

The Krewire GitHub organization contains **12 active, non-archived repositories**: 8 public and 4 private. Visibility and root `LICENSE` were verified on 2026-12-11 (`gh repo list krewire --json name,visibility,isArchived` and `GET /repos/krewire/<repo>/license`).

> **Repository inventory drift (2026-12-22):** the `hub`, `tui`, `ui`, and `internal` rows below describe repositories that are no longer in the organization. The code of `hub`, `tui`, and `ui` now lives in [`krewire/go`](https://github.com/krewire/go) (formerly `krewire/krewire`); `krewire/krewire` is now the composite framework repository. Do not route work to the removed repositories. Re-verifying this matrix against the live inventory is tracked in [krewire/go#831](https://github.com/krewire/go/issues/831); roadmap ownership is recorded in [Repository ownership of roadmap work](../roadmap/repository-ownership.md).

| Repository | Visibility | Root `LICENSE` | Product Role | Distribution Model | License Authority |
|---|---|---|---|---|---|
| **`krewire`** | Public | MIT | Foundation monorepo (17 domain modules) | Public source; Go modules | [`krewire/LICENSE`](https://github.com/krewire/krewire/blob/main/LICENSE) |
| **`krew`** | Public | MIT | Developer toolchain & CLI driver | Public source; CLI releases | [`krew/LICENSE`](https://github.com/krewire/krew/blob/main/LICENSE) |
| **`agent`** | Public | MIT | AI agent engine & LLM provider runtime | Public source; Go modules | [`agent/LICENSE`](https://github.com/krewire/agent/blob/main/LICENSE) |
| **`hub`** | Public | MIT | Port & Adapter repository (`hub/*`) | Public source; Go modules | [`hub/LICENSE`](https://github.com/krewire/hub/blob/main/LICENSE) |
| **`tui`** | Public | MIT | Go-First Terminal UI framework | Public source; Go modules | [`tui/LICENSE`](https://github.com/krewire/tui/blob/main/LICENSE) |
| **`ui`** | Public | MIT | Design system & `.kiw` components | Public source; Go modules | [`ui/LICENSE`](https://github.com/krewire/ui/blob/main/LICENSE) |
| **`krewire.com`** | Public | MIT | Official website & documentation portal | Public source; hosted official site | [`krewire.com/LICENSE`](https://github.com/krewire/krewire.com/blob/main/LICENSE) |
| **`krewire.github.io`** | Public | MIT | Community portal & release distribution hub | Public source; GitHub Pages | [`krewire.github.io/LICENSE`](https://github.com/krewire/krewire.github.io/blob/main/LICENSE) |
| **`internal`** | Private | Proprietary | Maintainer governance hub | Not distributed | Repository `LICENSE` (private) |
| **`cloud`** | Private | Proprietary | Enterprise platform | Commercial only | Repository `LICENSE` (private) and commercial agreement |
| **`auth`** | Private | Proprietary | Enterprise platform | Commercial only | Repository `LICENSE` (private) and commercial agreement |
| **`dash`** | Private | Proprietary | Enterprise platform | Commercial only | Repository `LICENSE` (private) and commercial agreement |

Notes:

- "MIT" means GitHub identifies the root `LICENSE` as SPDX `MIT`. "Proprietary" means the private repository's root `LICENSE` is not an SPDX-recognized open-source license (GitHub reports `NOASSERTION`); its terms are not published.
- Visibility and license are independent. A public repository is not automatically open source, and only the repositories marked MIT above grant MIT rights.
- The `krewire.com` source is MIT-licensed. The MIT License covers that repository's code; it does not address the Krewire name or logos, and it does not extend to other repositories.
- This matrix covers root `LICENSE` files only. It does not independently verify the license of every vendored dependency or submodule.

### 2.1 Changes from revision 1 (2026-11-21)

| Repository | Revision 1 | Revision 2 (verified) | Reason |
|---|---|---|---|
| `krew` | Private, Proprietary | Public, MIT | Root `LICENSE` changed to MIT in [`krew@4486acf`](https://github.com/krewire/krew/commit/4486acf2f4083d6c1b03d9e0fa0551a797fdd515) (2026-12-01); repository is public |
| `krewire.com` | Public workload, Proprietary | Public, MIT | Root `LICENSE` is MIT |
| `agent` | Not listed | Public, MIT | Active repository omitted from revision 1 |
| Repository count | 11 | 12 | `agent` added |

### 2.2 Related tracking

- [krewire/go#831](https://github.com/krewire/go/issues/831) — this inventory reconciliation and, from 2026-12-22, the ecosystem capability and licensing decision.
- [krewire/krew#27](https://github.com/krewire/krew/issues/27) — Krew README license section.
- [krewire/krewire.com#48](https://github.com/krewire/krewire.com/issues/48) — public community guide licensing wording (EN/ID).
- [krewire/krewire.github.io#22](https://github.com/krewire/krewire.github.io/issues/22) — community portal description.
- The ecosystem capability and licensing decision formerly tracked in `krewire/internal#14` (repository no longer available) continues in [krewire/go#831](https://github.com/krewire/go/issues/831) (maintainer decision, 2026-12-22).

---

## 3. The Open-Core Covenant

Krewire adheres to a permanent Open-Core Covenant. The covenant applies **only** to the MIT-licensed repositories listed in §2; it does not apply to the proprietary repositories (`internal`, `cloud`, `auth`, `dash`) or to hosted and commercial services.

1. **Permanent MIT Open Core**:
   - Architectural Layers 0 through 3—the core kernel (`model`, `lifecycle`, `errs`) and all 17 modular domain modules in `krewire/go`, the developer CLI in `krew`, starter templates (`krewire/templates/`), and the UI design system in `ui`—are MIT-licensed, and the maintainers commit to keeping them MIT-licensed.
2. **Zero Artificial Crippleware**:
   - No feature in the open-core free tier will ever be crippled, seat-limited, time-bombed, or telemetry-gated to force upgrades to commercial tiers.
   - An independent builder or team can build, compile, deploy, and operate any of the eight workload kinds (`app`, `cli`, `site`, `book`, `worker`, `service`, `gateway`, `infra`) indefinitely without purchasing any commercial license.
3. **Additive Commercial Model**:
   - Commercial offerings (`cloud`, `auth`, `dash`) represent additive enterprise capabilities—such as managed multi-tenant PaaS orchestration, centralized enterprise SSO/SAML federation, compliance auditing, and hosted cloud execution sandboxes.
   - Commercial offerings build upon the open-core interfaces (`web/gateway`, `auth`, `cloud`) via standard APIs and tokens, without altering the open-core code.

---

## 4. Self-Hosting Guarantees and Prerequisites

### 4.1 What Is 100% Self-Hostable?
Any software built using Krewire's open-core toolchain (`krew`) is completely sovereign:
- **No License Keys**: Binaries require zero activation keys or account registrations.
- **Zero Phone-Home Telemetry**: Compiled binaries make zero network requests to Krewire servers.
- **Single Static Executable**: Applications compile to standalone binaries with static assets embedded via Go `embed.FS` (`CGO_ENABLED=0`, `-ldflags="-s -w"`).

### 4.2 Minimum Self-Hosting Prerequisites
- **Hardware**: 1 vCPU, 512 MB–1 GB RAM (easily accommodated on a $5/month VPS).
- **Operating System**: Linux (amd64, arm64), macOS, or Windows.
- **Database**: Embedded SQLite (zero-config) or external PostgreSQL/MySQL.
- **Reverse Proxy**: Host Nginx, Caddy, or built-in Krewire gateway (`web/gateway`).

---

## 5. Contribution and Redistribution Policy

- **Open Source Contributions**:
  - Contributions to the MIT-licensed repositories listed in §2 (`krewire`, `krew`, `agent`, `hub`, `tui`, `ui`, `krewire.com`, `krewire.github.io`) are licensed under the MIT License of the receiving repository.
  - Contributors retain copyright of their submissions while granting Krewire the irrevocable right to distribute the code under the MIT license.
- **Redistribution**:
  - Anyone may fork, modify, vendor, package, or redistribute code from the MIT-licensed repositories under the terms of the MIT License in each repository's root `LICENSE`. These rights do not extend to code in the proprietary repositories.
- **Commercial Platforms**:
  - Code in the private repositories (`internal`, `cloud`, `auth`, `dash`) is proprietary; `cloud`, `auth`, and `dash` are subject to commercial licensing agreements. Redistribution without written consent is prohibited.

---

## 6. Architectural Invariants (The Three Pillars)

Governance policies across the ecosystem must enforce Krewire's Three Pillars:

1. **Secure**:
   - Security is not a paid add-on. Baseline defenses (`SafePath`, CSRF, CORS, secure HTTP headers, PBKDF2 hashing) are built directly into the free MIT open-core foundation.
2. **Sustain**:
   - Near-zero cost engineering guarantees that developers can afford to run their software a decade from now without being subjected to surprise licensing changes or cloud vendor lock-in.
3. **Scalable**:
   - Applications scale smoothly from free single-node modular monoliths to enterprise multi-tenant architectures without requiring code rewrites.

> [!IMPORTANT]
> The three pillars must remain explicitly named **Secure**, **Sustain**, and **Scalable**. They define Krewire's enduring technical and moral contract with the developer community.
