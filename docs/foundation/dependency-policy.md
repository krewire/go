# Krewire Go Libraries Dependency Policy

> Normative dependency policy for the Krewire Go Libraries (`pkg.krewire.com/go/*`, repository `krewire/go`).

## 1. Architectural Layers

Every module in `go.work` belongs to one architectural layer (`id` 1–3; Layer 0 is the Go standard library):

| Layer | Modules | May Import |
| :--- | :--- | :--- |
| **3** | `app`, `devtools` | Layer 0, Layer 1, Layer 2, and Layer 3 while acyclic |
| **2** | `ai`, `api`, `async`, `cloud`, `data`, `mcp`, `messaging`, `observability`, `runtime`, `security`, `testing`, `tui`, `ui`, `web` | Layer 0, Layer 1, and Layer 2 while acyclic |
| **1** | `core` | Layer 0, and Layer 1 while acyclic |
| **0** | Go standard library | — |

## 2. Allowed & Prohibited Imports

A governed Krewire Go Library package may import **only**:

1. **Go standard library** packages.
2. **First-party Krewire Libraries** on the same or a lower layer (`fromLayer >= toLayer`), provided the complete production-and-test dependency graph remains **acyclic**.
3. **Verified official drivers** strictly within the narrow adapter package named in their exception record.

Prohibited in all governed Krewire Go Libraries:

- **Upward imports** (`ARCH-L001`): importing a package from a higher architectural layer (`fromLayer < toLayer`) in production or test code.
- **Product/platform peer imports** (`ARCH-L002`): importing `github.com/krewire/{auth,cloud,dash,course,krewire.com,krewire.github.io}` or `github.com/krewire/krew`.
- **Dependency cycles** (`ARCH-L003`, `ARCH-L006`): any direct or indirect cycle across modules or packages, including cycles closed only through `_test.go` imports.
- **Unapproved third-party code** (`ARCH-P001`, `ARCH-P002`): arbitrary third-party utilities, convenience wrappers, ORMs, frameworks, or broad SDKs (including `golang.org/x/...` unless explicitly approved).

## 3. Official-Driver Exception

A **verified official driver** is a Go module whose canonical upstream owner is the database/system vendor or the project officially recognized by that system as its Go driver (verified via `go.mod`, module proxy origin, repository owner, and license—never by popularity or name).

Each approved driver exception must record:
- **Module & packages** and **adapter package** (the only package permitted to import it; typically a blank `database/sql` registration import)
- **Canonical upstream source & owner**
- **Integration target**, **exact version**, and **license**
- **Maintenance/security review** and **transitive dependency closure**
- **Rationale**, **maintainer**, and **review date**

Driver-specific types must never leak across the adapter package boundary; general-purpose APIs must use Go standard library interfaces (`database/sql`, `io/fs`, `net/http`, etc.).

## 4. Enforcement

Automated validation is provided by `pkg.krewire.com/go/devtools/conformance/archcheck` (and its test suite), which parses production and test imports across `go.work` and checks `ARCH-L001`, `ARCH-L002`, `ARCH-L003`, `ARCH-L006`, and `ARCH-P001`.
