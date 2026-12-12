# Phase 2 Release: `testgate`, the Test-Gate Action, and the `krew test` Integration

Status: core side delivered on branch `fino-p2` (krewire/krewire#182). The
`krew` side and the canary tag are maintainer actions, listed in section 5.

## 1. What ships in core

| Artifact | Path |
|---|---|
| Engines | `testing/synctime`, `testing/perturb`, `testing/quarantine`, `testing/mutate`, `testing/gotest` |
| CI binary | `testing/cmd/testgate` |
| Composite action | `.github/actions/test-gate/action.yml` |
| Workflow | `.github/workflows/test-gate.yml`: `test-gate` (called by `ci.yaml`, required by `ci-ok`: lanes on every PR/push), `mutation-diff` (diff-scoped 80% mutation gate for `sec`,`model` on PRs, a separate check outside `ci-ok`), `mutation-full` (weekly full run, report-only minimum, drop alerts against the baseline, report artifact), `cross-compile` (6-target matrix) |
| Mutation baseline | `.krew/mutation-baseline.json` (pruned scores measured 2026-12-11) |

`testgate` commands:

```text
testgate test [-C dir] [-virtual-time] [-perturb N] [-quarantine FILE]
              [-mutate DIR,DIR] [-baseline FILE] [-diff REV] [-workers N]
              [-limit N] [-mutant-timeout D] [-min F] [-json FILE] [packages]
testgate mutate [mutation flags] DIR...
testgate quarantine detect [-C dir] [-runs N] [-list FILE] [-write] [packages]
testgate quarantine rehab  [-C dir] [-runs N] [-list FILE] [-write] [packages]
```

Exit status: 0 pass, 1 gate failed, 2 usage or infrastructure error. In
GitHub Actions, score failures and drops become `::error`/`::warning`
annotations and a Markdown table is appended to `$GITHUB_STEP_SUMMARY`.

## 2. The action

`krewire/actions/test-gate` is the roadmap name. Until that repository
exists, the action lives in this repository and is referenced as
`krewire/krewire/.github/actions/test-gate@<ref>`; it builds `testgate` from
the checked-out action source with `GOWORK=off CGO_ENABLED=0`, so it needs no
release binary and no network beyond the Go module proxy for `testing`'s
`go.sum`. Moving it to `krewire/actions` is a copy of `action.yml` plus a
`go install github.com/krewire/krewire/testing/cmd/testgate@<tag>` build
step once the `testing` module is tagged.

```yaml
- uses: krewire/krewire/.github/actions/test-gate@main
  with:
    packages: ./...
    virtual-time: "true"
    mutate: ./internal/billing
    mutation-baseline: .krew/mutation-baseline.json
```

## 3. Cross-compilation

The `cross-compile` job builds `testgate` for linux, darwin and windows on
amd64 and arm64 with `CGO_ENABLED=0 -trimpath -ldflags "-s -w"` and fails if
the Linux binary is not reported as statically linked. Local results are in
[verification.md](verification.md#5-release-checks). Platform limits, stated
plainly: Linux binaries have no dynamic linker dependency; macOS binaries
always link `/usr/lib/libSystem.B.dylib`, because Darwin offers no stable
syscall ABI; Windows binaries import system DLLs (`kernel32.dll` and others)
by design. No binary depends on a C toolchain or on non-system libraries.

## 4. Downstream compatibility

Running every core module through the canary runner (`testgate test` with
`KREW_VIRTUAL_TIME=1` and an empty quarantine list) must give the same
outcome as plain `go test`; the measured comparison is in
[verification.md](verification.md#5-release-checks). The engines only add
flags (`-json`, `-skip`, `-shuffle`, `-overlay`) to `go test`, so
packages that do not use `synctime` or `perturb` run unchanged.

## 5. Maintainer actions (not performed on the branch)

1. **Canary tag.** Tag `v0.1.0-canary.2` after merge (tags are not pushed from
   feature branches). Per-module tags follow the existing release pipeline;
   `testing/v0.1.0-canary.2` is the one `krew` needs.
2. **`krewire/actions` repository**, if a separate home is wanted (section 2).
3. **`krew test` integration**, below.

### `krew test` integration note (krewire/krew, `core/commands/test.go`)

* `core/go.mod`: `require github.com/krewire/krewire/testing v0.1.0-canary.2`.
  The `testing` module's root package imports `golang.org/x/net/html`; the
  packages `krew` imports do not, so only `go.sum` grows.
* `RegisterTest`: add
  `fs.Bool("virtual-time", false, "run tests with KREW_VIRTUAL_TIME=1")`,
  `fs.Int("perturb", 0, "re-run under N schedule-perturbation seeds")`,
  `fs.String("quarantine", ".krew/quarantine.json", "quarantine list; tests listed run non-blocking")`,
  `fs.Bool("mutate", false, "enforce the mutation score gate on the selected packages")`,
  `fs.Float64("mutate-min", -1, "override the policy minimum (0..1)")`,
  `fs.String("mutate-diff", "", "only mutate lines changed since this git revision")`,
  `fs.String("mutate-baseline", "", "previous report for score-drop alerts")`.
  `--min` is already the coverage threshold alias, hence the `mutate-` prefix.
* `RunTest`: when none of the new flags is set, keep today's path
  (`runTestOnce`) so existing behaviour is unchanged. Otherwise:
  1. `list, err := quarantine.Load(flagValue(fs, "quarantine"))`;
  2. `cfg := quarantine.Config{Dir: dir, Packages: pkgs, Args: <passthrough flags>, Exec: <executor>}`,
     appending `synctime.EnvVirtual+"=1"` to `cfg.Env` for `--virtual-time`;
  3. `rep := quarantine.RunLanes(ctx, cfg, list)`; fail with
     `errs.ExitCodeFailure` when `!rep.OK`, print the quarantine lane as
     informational;
  4. for `--perturb N`, repeat step 3 with
     `perturb.EnvSeed+"="+strconv.FormatUint(perturb.SeedFor(1, i), 10)` for
     `i` in `0..N-1`, printing the replay variable on failure;
  5. for `--mutate`, call `mutate.Run(ctx, mutate.Config{Dir: pkgDir, Scope: scope, Exec: <executor>})`
     per selected package directory and
     `mutate.DefaultPolicy.Judge(rep, baseline)`; fail on `Verdict.Fail`.
* `<executor>`: an adapter from `toolchain/sandbox` (Phase 0) to
  `gotest.Executor`, so child processes get process-group termination and
  secret masking:

  ```go
  type sandboxExec struct{ root string }

  func (s sandboxExec) Run(ctx context.Context, c gotest.Command) gotest.Result {
      env := map[string]string{}
      for _, kv := range c.Env {
          k, v, _ := strings.Cut(kv, "=")
          env[k] = v
      }
      dir, _ := filepath.Rel(s.root, c.Dir)
      r := sandbox.Run(ctx, sandbox.Spec{Argv: c.Args, Root: s.root, Dir: dir,
          Env: env, Timeout: c.Timeout, MaxOutput: gotest.DefaultMaxOutput})
      return gotest.Result{Output: []byte(r.Output), ExitCode: r.ExitCode,
          TimedOut: r.Reason == sandbox.ReasonTimeout, Duration: r.Duration, Err: r.Err}
  }
  ```

  `sandbox.Run` is in `toolchain/sandbox`. `gotest.Local` is the fallback.
* Tests: table tests for flag parsing, and one end-to-end test that runs
  `krew test --quarantine <file>` on a fixture module with a listed failing
  test and expects exit 0.
