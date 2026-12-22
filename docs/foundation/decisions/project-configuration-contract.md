# Decision Record — Project Configuration Contract: `krewire.yaml` vs. Zero-Config

| Field | Value |
|---|---|
| Status | **Proposed — needs maintainer approval** |
| Issue | krewire/krewire#162 (Phase 0, Step 03) |
| Date | 2026-12-11 |
| Deciders | Core and krew maintainers |
| Evidence snapshot | core `9cdcaa9e`, krew `3e0d6048` |

This record lays out the options and evidence. It does not decide. Until a
maintainer accepts one option, dependent work (#163–#165, #167) uses only
contracts that exist under **every** option (see §6).

## 1. Context

Three files are easily confused; they are distinct contracts:

| File | Owner | Responsibility | Parser |
|---|---|---|---|
| `krewire.yaml` | historically krew + core `model` | project identity, workload, build, environment | **removed** 2026-12-01 |
| `krewire.workspace.yaml` | core `workgraph` | multi-module workspace: modules, inputs, tasks, workloads | `workgraph/manifest.go` `ParseManifest` — strict (`KnownFields(true)`), versioned (`version` ≤ 1) |
| `.kiw-build-manifest` | krew build | list of generated outputs for pruning | `krew/core/commands/manifest.go` (`manifestName`) — tool-written, not user-authored |

Workload-specific declarations also exist: the app-host topology
(`cloud/apphost/parse.go`, YAML `topology:` key).

## 2. Evidence

- Core `34469c6` (2026-12-01, 33 files) removes `model.ConfigFileName`,
  `Project.ConfigPath`, `ValidateKrewireYamlPath`, manifest loading in
  `web/ssg/load.go`, and the `krewire.yaml` templates under `templates/init`
  and `templates/new`. Preceded by `90fef2d` and `4f24d13` (docs).
- Krew `4e1647c` makes the matching CLI change; `krew/core/config/load.go`
  `Load` now only calls `applyZeroConfigDefaults` (name from directory,
  output/base defaults, `pages/` + `content/` detection) and `Validate`.
- Residue: 84 non-test lines in krew Go code still mention `krewire.yaml`
  (e.g. `core/commands/init.go`, `core/scaffold/scaffold.go`,
  `core/config/config.go`); the orphaned workload harness
  `devtools/conformance/workload/testdata/{cli,app,service,worker,gateway,infra}` reads
  `krewire.yaml` through `config.Load`, including gateway routes, infra
  resources, and worker cron schedules (baseline F6, F11).
- `docs/tools/krew/configuration.md` was rewritten by text substitution: it
  calls zero-config "the SSOT", then shows a YAML "Minimal Configuration" and
  "Full Schema Reference" for a file that no longer loads.
- The former architecture record (`krewire/internal`, no longer available)
  named `${env:SECRET_NAME}` as the runtime secret-reference syntax and said
  the lifecycle is "driven by … zero-configuration conventions".
- `toolchain/projctx` already derives the project context from `go.mod`,
  sources, and conventions (diagnostic codes `KWC1001`, `KWC4001`, …) — a
  zero-config pattern with stable codes and source locations.

## 3. Options

### Option A — Retain a versioned `krewire.yaml` project manifest
Revert `34469c6`/`4e1647c`; restore schema, strict parser, templates.
- **+** One explicit, reviewable file; deterministic validation with source
  locations; natural home for routes, resources, cron, secret references.
- **−** Reverses two merged changes and the docs/website rewrite; duplicates
  facts already in `go.mod` and the directory tree (SSOT tension, AGENTS.md).
- **Cost:** high (two repositories, templates, docs, website).

### Option B — Zero-config is the canonical project contract
Keep the removal. Define the inference rules, precedence, overrides, and
diagnostics as the contract; workload-specific declarations live in typed Go
code or in workload-owned manifests (`krewire.workspace.yaml`, app-host
topology), never in a general project manifest.
- **+** Matches the default branch of both repositories; no duplicated facts;
  smallest surface for "unknown key" drift.
- **−** Inference must be specified and tested or behavior becomes implicit;
  existing `krewire.yaml` projects are silently ignored today (no migration
  diagnostic); gateway/infra/worker fixtures lose their declaration home.
- **Cost:** medium (specify + test inference, migration diagnostic, clean residue).

### Option C — Zero-config defaults with an optional, strict override file
Inference first; an optional versioned file may override inferred values only.
- **+** Keeps zero-config for simple projects and an explicit escape hatch.
- **−** Two sources of truth; every value needs a precedence rule; recreates
  most of Option A's surface.
- **Cost:** medium-high.

## 4. Recommendation (proposed)

**Option B**, with these binding conditions before it counts as decided:

1. **Inference rules** are written down with one golden fixture each: project
   name (directory → kebab-case), module path (`go.mod`), workload kind
   (directory conventions), output/base, book mount.
2. **Precedence:** CLI flag > process environment (`KREW_*`) > `.env` (non-secret
   development defaults) > directory conventions > built-in defaults. To be
   confirmed against `krew/core/config` before acceptance.
3. **Migration diagnostic:** if `krewire.yaml` exists, `krew config` and
   `krew vet` emit one stable diagnostic naming each ignored key and its
   zero-config replacement; it fails under `--strict`. No silent ignore.
4. **Secret references:** `${env:NAME}` is the only reference
   syntax, used in workload-owned manifests and gate/task environment
   declarations; values are resolved at execution time and never persisted.
5. **Residue removal:** krew references, `docs/tools/krew/configuration.md`,
   and the `devtools/conformance/workload` fixtures are updated in the same release.

## 5. Acceptance criteria impact

If Option B is accepted, #162's original criteria change as follows:
"versioned schema" → versioned inference specification with golden fixtures;
"unknown-field behavior" → applies to `krewire.workspace.yaml` (already
strict) and the migration diagnostic; "environment references" → item 4;
"compatibility tests" → fixtures for representative legacy `krewire.yaml`
projects asserting the migration diagnostic.

## 6. What dependent steps may rely on now

These hold under every option and are what #163–#165 implement against:
- The workspace root is the directory that contains `go.mod` (or `go.work`);
  SafeRoot (#163) and working-directory validation (#164) bind to it.
- Secret references use `${env:NAME}` and resolve at execution time (#165).
- `krewire.workspace.yaml` remains the workspace contract (strict, versioned).
