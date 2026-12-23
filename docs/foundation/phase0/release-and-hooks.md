# Phase 0 · Packaging, Hooks, and CI

Status: partial (krewire/krewire#168). What exists in core, and what is left
for the krew repository and a release decision.

## Local pre-commit hook (opt-in)

Install a local `pre-commit` hook at `$(git rev-parse --git-path hooks)/pre-commit`
that runs `gofmt -l` on staged Go files and `archcheck` with an incremental cache
in the git directory. Never run `git config`; refuse when `core.hooksPath` points
outside the repository and back up any existing hook before replacing it.

Limitation: `archcheck` scans the working tree, not the staged snapshot, so
unstaged edits influence the result.

## Verification

- Run `archcheck` to produce `archcheck.json` alongside the workload evidence;
  use `set -o pipefail` in shell pipelines so a failing `go test` fails the run.
- Run the full Phase 0 gate locally before merging changes.

## Static binaries

`CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath ./conformance/cmd/{archcheck,phase0}`
produces ELF executables reported by `file` as *statically linked*;
`go version -m` records `CGO_ENABLED=0`. Windows builds also succeed. (macOS
executables always link the system library dynamically; that is a platform
property, not a cgo dependency.)

## Not done here

- `krew conformance layering`, `krew conformance sandbox`, `krew conformance
  phase0`, and `krew hook install` belong to `krewire/krew`. They should call
  `archcheck.(*Contract).Scan`, `phase0.Run`, and reuse this hook body instead
  of reimplementing them.
- Core releases ship no executables by design; shipping
  `archcheck`/`phase0` binaries is a maintainer decision.
- The canary tag `v0.1.0-canary.0` was **not** created or published: tagging
  and releasing require maintainer authorization.
