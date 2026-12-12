# Guide: Mutation Score Drop Triage

Policy: [contracts.md §4](../foundation/phase2/contracts.md#4-mutation-score-testingmutate).
Gate: `.github/workflows/test-gate.yml` (`mutation-diff`: `testgate mutate -diff <base> sec model`).

## Alert thresholds

All values come from `mutate.DefaultPolicy` and `mutate.Target`.

| Condition (per gated package) | Result | Annotation |
|---|---|---|
| score < 80% (`Min`) | job fails | `::error title=mutation score <pkg>::score … below the 80% minimum` |
| drop ≥ 5 points vs. `.krew/mutation-baseline.json` (`FailDrop`) | job fails | `::error …score dropped …` |
| drop ≥ 2 points (`WarnDrop`) | job passes | `::warning …score dropped …` |
| score < 85% (`Target`) but ≥ 80% | job passes | listed in the triage review |

The job summary table shows score, killed, survived, stillborn and pruned
counts; the log lists every surviving mutant as
`survived #<id> <file>:<line>:<col> <operator> "<original>" -> "<replacement>"`.

## Triage steps

1. **Is the drop caused by new code?** Re-run locally only on the changed
   lines:

   ```bash
   go run ./testing/cmd/testgate mutate -diff origin/main sec
   ```

   Survivors there are untested behaviour introduced by the PR: add tests
   that assert the result the mutant changes (a boundary value for a
   relational survivor, both branches for a boolean survivor, a non-zero
   operand for an arithmetic survivor).
2. **Is a survivor equivalent?** A mutant is equivalent when no input can
   distinguish it (for example `x > limit` → `x >= limit` in a clamp that
   returns `limit` when `x == limit`). Rewrite the code so the equivalent
   form disappears (here `if x >= limit`, or `min(x, limit)`), or record the
   mutant ID and reasoning in the PR; never weaken tests to change the score.
3. **Did tests get weaker?** Compare the PR's test diff for removed
   assertions, `t.Skip`, or broadened tolerances. Restore them.
4. **Is it noise?** Scores are deterministic for a given source tree: the same
   commit gives the same mutants, IDs and outcomes, unless a test is flaky. A
   mutant that flips between killed and survived across runs points to a
   flaky test: follow the
   [quarantine runbook](quarantine-rehabilitation-runbook.md).
5. **Updating the baseline.** When a PR legitimately raises a score (new
   tests), refresh the committed baseline in the same PR:

   ```bash
   go run ./testing/cmd/testgate mutate -json .krew/mutation-baseline.json sec model
   ```

   Lowering the baseline requires a maintainer's approval in review.

## Performance budget

The CI budget for the mutation step is **60 seconds** per job. The audit
procedure and the measured runtimes are in
[verification.md](../foundation/phase2/verification.md) and
[handoff.md](../foundation/phase2/handoff.md). When a run exceeds the budget:

1. Check `report.wallNs` and the per-mutant `durationNs` in the JSON report
   for a slow test (timeouts appear as `"status": "timeout"`).
2. Use `-diff <base>` for pull requests so only touched lines are mutated.
3. Raise `-workers` on larger runners; throughput scales with cores until
   the link step saturates the disk.
4. Never add `-limit` to the gate of a gated package: a partial score is not
   comparable with the baseline.
