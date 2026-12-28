# Runbook: Quarantined Test Rehabilitation

Owner: test-health rotation. Policy: [contracts.md §3](../foundation/testing-contracts.md#3-quarantine-testingquarantine).
Tooling: `testgate quarantine …` (or `krew test --quarantine` once integrated).

## When this runbook applies

* The test-gate quarantine lane reports a failure (informational, never
  blocking), or
* `testgate quarantine detect` added an entry, or
* an entry in `.krew/quarantine.json` is older than 30 days (QP-6).

## 1. Triage (same day)

1. Open the entry; if `owner` or `issue` is empty, file an issue titled
   `flaky: <package>.<Test>` with the detection numbers from `reason`, assign
   the package owner, and write both fields back into the entry.
2. Reproduce the variance locally, independent of CI:

   ```bash
   cd <module>
   go test -run '^<Test>$' -count=50 -shuffle=on ./<pkg>     # ordering / shared state
   go test -run '^<Test>$' -count=50 -race ./<pkg>           # data races
   GOMAXPROCS=1 go test -run '^<Test>$' -count=50 ./<pkg>    # scheduling sensitivity
   ```

3. Classify with the taxonomy (QP-4) and set `category`:

   | Symptom | Category | Usual root cause |
   |---|---|---|
   | fails more under load, passes with longer sleeps | `timing` | `time.Sleep`, real deadlines, `time.Now` comparisons |
   | fails with `-shuffle` or under `GOMAXPROCS=1` | `ordering` | goroutine scheduling, map iteration, test order |
   | fails only after another test ran | `shared-state` | package globals, `os.Setenv`, working directory, temp files |
   | depends on host, network, time zone, OS | `external` | real network, `/tmp` symlinks, locale |

## 2. Root-cause fixes by category

* **timing**: inject `synctime.Clock` into the code under test and drive it
  with `synctime.NewVirtual()`; replace sleeps that wait for a goroutine with
  `WaitPending(ctx, n)` or an explicit channel handshake (VT-7). No fix may
  lengthen a sleep or a timeout.
* **ordering**: add `perturb` yield points at the suspected interleaving and
  run `perturb.Run(t, 20, …)`; a failing seed prints its replay command. Fix
  the synchronisation, then keep the perturbation test as the regression
  test.
* **shared-state**: use `t.Setenv`, `t.TempDir`, `t.Cleanup`; remove package
  globals from the test path or reset them in `t.Cleanup`.
* **external**: replace network with `httptest`, pin time zones with
  `time.FixedZone`, resolve symlinks (`filepath.EvalSymlinks`) before
  comparing paths.

## 3. Rehabilitation (exit criterion)

A fixed test leaves quarantine only after **100 consecutive passes under
virtual time** (`quarantine.DefaultPolicy.RehabRuns`, QP-5):

```bash
testgate quarantine rehab -list .krew/quarantine.json -write ./...
```

`rehab` runs each listed test with `-count=100` and `KREW_VIRTUAL_TIME=1`,
removes every test that passed all 100 runs from the list (with `-write`),
and leaves the rest. A single failure restarts the count: go back to step 2.
Commit the list change together with the fix, referencing the issue.

## 4. Escalation

* Entry older than 30 days without progress: raise in the weekly test-health
  review; the package owner either fixes it or deletes the test with a
  written rationale.
* Quarantine list above 1% of tests in gated packages: stop adding features
  to the affected package until the list is back under budget.
* A test that fails in every run is not flaky: it must not be quarantined;
  fix or revert the change that broke it.
