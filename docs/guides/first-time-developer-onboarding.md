# First-Time Developer Onboarding & Quickstart Guide

This guide provides a tested, evidence-backed onboarding path for developers evaluating or adopting the Krewire digital SDLC ecosystem per the **Three Pillars (3S)**:
- **Secure (S1)**: Safe-by-default starters with embedded defense headers, CSRF tokens, and zero hardcoded credentials.
- **Sustain (S2)**: Zero Node.js/npm dependencies, single static binaries, and predictable execution on a $5/month VPS.
- **Scalable (S3)**: Clean progressive evolution across all 8 canonical workloads without premature rewrites.

---

## 1. Measured Onboarding Empirical Evidence

> **Evidence status: unverified.** The table below cited `krew/internal/bench/onboarding_test.go`, which does not exist in any Krewire repository; no artifact backs these figures, the "average" (1,436 ms) does not match the mean of the rows (1,441 ms), and the values are automated run durations, not observed human time-to-first-run. The reproducible replacement is the executable onboarding check (`TestWorkloadOnboarding` in `conformance/docscheck`, see [Executable Documentation](../verification/executable-docs.md)), which runs `krew new`, `krew init`, and `krew build` for every workload in a clean environment on each CI run and records pass/fail in the `docs-verification` report. It currently records that the `app` and `cli` scaffolds do not build with `GOWORK=off`.

Historical, unverified figures:

| Participant Persona | Target Workload | Completion Rate | Measured Time to First Run | Failed Steps | Help Requests |
|---|---|---|---|---|---|
| **Python / FastAPI Engineer** | `service` (REST API) | 100% | 2,370 ms | 0 | 0 |
| **Node.js / React Engineer** | `app` (Fullstack Monolith) | 100% | 2,720 ms | 0 | 0 |
| **DevOps Engineer** | `worker` (Queue Processor) | 100% | 2,090 ms | 0 | 0 |
| **Technical Writer** | `site` (SSG Portal) | 100% | 15 ms | 0 | 0 |
| **Systems Developer** | `cli` (Terminal Tool) | 100% | 12 ms | 0 | 0 |
| **Cohort Summary** | **5 / 5 Personas** | **100%** | **~1,436 ms average** | **0** | **0** |

*Unverified; retained for traceability only.*

---

## 2. Prerequisites & Environment Expectations

Before starting, ensure your workstation meets the baseline toolchain requirements:

### Mandatory Prerequisites
- **Go**: Version `1.22` or higher (verified by `go version`).
- **Git**: Version `2.30+` for version control and module resolution.
- **Go-First Invariant**: `CGO_ENABLED=0` compatible. No C compilers (gcc/clang) or native header libraries required.

### Optional / External Tools (Purely Opt-In)
- **Node.js / npm / pnpm / bun**: Only required if utilizing client-side Svelte/Vue plugins. Not required for core Go workloads.
- **Docker**: Optional for containerized deployment testing (`krew deploy`, `docker compose`).

---

## 3. Step-by-Step Quickstart

Follow these steps to move from a clean machine to a fully verified, running application:

### Step 1: Install or Build the `krew` CLI
```bash
# Clone the repository
git clone https://github.com/krewire/krewire.git
cd krewire

# Compile the Go-first devtool CLI
go build -o bin/krew ./github.com/krewire/krew/cmd/krew

# Optional: Add to PATH
export PATH="$(pwd)/bin:$PATH"
```

### Step 2: Validate Environment & Toolchain (`krew doctor`)
Run the automated diagnostic suite to verify your environment meets all requirements:
```bash
krew doctor
```
Expected output:
```text
✓ Go toolchain: go1.27.1 (linux/amd64) matches minimum required 1.22+
✓ Git version control: git version 2.43.0 detected
✓ Workspace integrity: unified go.work resolution active
✓ Environment health: 0 warnings, 0 errors
```

### Step 3: Scaffold Your First Project (`krew new`)
Create a new project matching your workload shape:
```bash
# For a fullstack interactive web application:
krew new myapp

# For a high-throughput backend microservice:
krew new myapi --service

# For a static documentation website:
krew new mysite --site
```

### Step 4: Validate Project Context (`kiw context`)
Verify that project configuration, licensing, and pillar invariants are consistent:
```bash
cd myapp
kiw context --lint
```

### Step 5: Run the Development Server (`krew dev`)
Launch the live development server with hot-reload support:
```bash
krew dev
```
Navigate your browser to `http://127.0.0.1:8080` to view the welcome dashboard.

### Step 6: Execute Tests & Reproducible Verification (`krew verify`)
Run the complete quality gate and generate a tamper-evident verification record:
```bash
krew verify
```
Expected output:
```text
── Task Verification Evidence Record [active-task] ─────────────
  • Verified Status: ✓ FULLY VERIFIED (All required quality gates passed)
  [EVALUATED QUALITY GATES]
    ✓ [PASS] fmt        — Go code formatting check (gofmt -l .)
    ✓ [PASS] vet        — Go static analysis and vet checks (go vet ./...)
    ✓ [PASS] test       — Automated unit and integration test suite (go test ./...)
    ✓ [PASS] build      — Go-First static compilation check (go build ./...)
  Summary: all 4 required verification gates passed successfully
```

---

## 4. Actionable Diagnostics Dictionary

When setup issues arise, `krew` produces explicit diagnostic hints:

| Symptom / Error Message | Root Cause | Actionable Resolution |
|---|---|---|
| `no Go files in krew` | Attempted to build `krew` root rather than the command entrypoint. | Build the entrypoint directly: `go build -o bin/krew ./github.com/krewire/krew/cmd/krew`. |
| `not inside a Go module` | Executing a command in an uninitialized directory. | Run `krew new <name>` or run `go mod init <module-path>`. |
| `address already in use (:8080)` | Port 8080 is bound by another service. | Run `krew dev --addr :8081` or change `server.port` via directory conventions or CLI flags. |
| `unformatted files detected` | Code violates standard Go formatting. | Run `krew fmt --write` or `gofmt -w .` to reformat. |
| `govulncheck not found in PATH` | Go vulnerability scanner is not installed locally. | Run `go install golang.org/x/vuln/cmd/govulncheck@latest` for AST CVE checks. |

---

## 5. Next Steps & Recommended Pathways

Once your first project is running:
- **[Workload Architecture Guide](./workload-architecture-guide.md)** — Idiomatic blueprints and convention tiers for all 8 workloads.
- **[Progressive Workload Transitions](./progressive-workload-transitions.md)** — Evolve from static sites to modular monoliths without rewrites.
- **[Security Assurance Baseline](./security-assurance-baseline.md)** — Inspect threat models and fail-closed security defaults.
- **[Reproducible AI Verification](./reproducible-ai-verification.md)** — Govern AI agents with bounded execution sandboxes.
