# Phase 0 · Packaging, Hooks, and CI

Status: partial (krewire/krewire#168). What exists in core, and what is left
for the krew repository and a release decision.

## Local pre-commit hook (opt-in)

```bash
.github/scripts/sh/install-hooks.sh            # install
.github/scripts/sh/install-hooks.sh uninstall  # remove (restores a backed-up hook)
```

The script writes only `$(git rev-parse --git-path hooks)/pre-commit` of this
repository, never runs `git config`, refuses when `core.hooksPath` points
outside the repository, and will not replace a hook it did not write unless
`--force` is given (the old hook is backed up). The hook runs `gofmt -l` on
staged Go files and `archcheck` with an incremental cache in the git
directory. Verified in a scratch clone: a planted `model → web` import was
rejected (ARCH-L001, commit not created), a clean commit passed, uninstall
removed the hook, and a foreign hook was left untouched.

Limitation: `archcheck` scans the working tree, not the staged snapshot, so
unstaged edits influence the result.

## CI

- `.github/workflows/conformance.yml` (pull requests, pushes to `main`) runs
  `archcheck` and uploads `archcheck.json` with the workload evidence; its
  test step now uses `shell: bash` so a failing piped `go test` fails the job.
- `.github/workflows/ci.yaml` job `phase0` runs the full Phase 0 gate and is
  required by `ci-ok`.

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
- Core's release script ships no executables by design
  (`.github/scripts/sh/build-release.sh`, `BINARIES=""`); shipping
  `archcheck`/`phase0` binaries is a maintainer decision.
- The canary tag `v0.1.0-canary.0` was **not** created or published: tagging
  and releasing require maintainer authorization.
