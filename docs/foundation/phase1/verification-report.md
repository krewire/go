---
title: "Phase 1 Verification Report: Concurrency, Reproducibility, CAS, Socket Handoff"
description: "Measured results of the Phase 1 stress, reproducibility, cache and handoff suites (issue #174)."
date: "2026-12-11"
---

# Phase 1 Verification Report (#174)

All numbers are from `go test` on one machine; ranges are across repeated
runs. Nothing is extrapolated.

**Environment:** Apple M1 (8 cores, 8 GiB) · macOS 27.2.1 · Go 1.27.4 darwin/arm64.

| Criterion | Target | Measured | Result |
| :--- | :--- | :--- | :--- |
| 1,000,000 tasks, zero leaked goroutines | `NumGoroutine` back to baseline | baseline 3 → 3 (pool, all policies); 2 → 2 (1000 supervised subtrees × 1000 tasks) | PASS |
| 50 identical builds byte-for-byte | 100% identical | 52/52 identical (50 from different checkout paths + 2 with an empty `GOCACHE`) | PASS |
| Incremental CAS hit rate | ≥ 85% | 86.7% (104 hits / 120 builds, scenario below) | PASS |
| Socket handoff success under ≥ 10,000 requests | 100.00% | 100.00% in every run (17,694 / 20,723 / 22,049 requests over 20 reloads; 10,000–10,397 over 10 self-upgrades) | PASS |
| Data races | zero under `go test -race ./...` | see §5 | PASS |
| Reload latency (krew dev) | < 200 ms | successor start→ready p50 16.5–17.7 ms, max 81.5 ms | PASS |
| CAS warm hit | < 5 ms | 1.2–2.7 ms, flat from 4 KiB to 64 MiB | PASS |
| RSS with governor under load | 10–30 MB | 16.3–23.3 MiB | PASS |

## 1. Concurrency stress (`runtime/pool`, `runtime/supervisor`)

```bash
cd runtime && go test -v -run Million ./pool
```

1,000,000 tasks from 8 producers into a 1024-worker pool (queue 4096); 1 in
1000 tasks panics, 1 in 997 returns an error.

| Policy | Wall time | Admitted | Refused | Ran | Shed | Panicked | Goroutines before → after |
| :--- | ---: | ---: | ---: | ---: | ---: | ---: | :--- |
| Block | 1.38 s | 1,000,000 | 0 | 1,000,000 | 0 | 1,000 | 3 → 3 |
| Reject | 1.07 s | 736,091 | 263,909 | 736,091 | 0 | 787 | 3 → 3 |
| Shed | 0.98 s | 1,000,000 | 0 | 848,427 | 151,573 | 839 | 3 → 3 |

Supervision tree: 1000 `Sub` groups started from pool workers, 1000 `Go`
tasks each: 1,000,000 ran in 0.89 s, `Wait` returned nil, goroutines 2 → 2.
Panics never killed a worker; `Goexit` is reported as `ErrGoexit` and the
worker is replaced.

Production pool vs. the feasibility prototype (`BenchmarkPool100k`, 100,000
requests with a 5 ms wait):

| Workers | API | ns/op | B/op | allocs/op |
| :--- | :--- | ---: | ---: | ---: |
| 256 | `Submit` (handle) | 2.22–2.25 s | 19.0 MB | ~500,800 |
| 256 | `Go` (no handle) | 2.26–2.42 s | 7.8 MB | ~400,600 |
| 4096 | `Submit` | 0.15–0.16 s | 20.0–20.4 MB | ~513,200 |
| 4096 | `Go` | 0.17 s | 8.7–8.8 MB | ~412,700 |

The production pool allocates more than the channel-only prototype (0.56 MB)
because every task carries a context, a result and, for `Submit`, a
completion channel; `Go` drops the channel. Goroutine count stays bounded by
the worker count, which was the point of the change; per-task allocation is
a known optimization target, not a regression of the feasibility goal.

## 2. Bit-for-bit reproducibility (`workgraph/hermetic`)

```bash
cd workgraph && go test -v -run Reproducible50 ./hermetic
```

A program using `net/http`, `crypto/tls`, `encoding/json` and `//go:embed`
was built 50 times, each from a different absolute checkout path, plus twice
with a fresh empty `GOCACHE` (cold: 11.2 s and 12.4 s; warm average 485 ms).
All 52 binaries have SHA-256
`aee6434749ae64954fad57f389c913bfbe1db8345d77b4ef6e93b6605bb29428`.
Cross-compiled `linux/amd64` and `linux/arm64` binaries have no `PT_INTERP`
and no `DT_NEEDED` entries (ldd clean, checked with `debug/elf`).

## 3. CAS hit, miss and invalidation (`workgraph/cas`, `workgraph/hermetic`)

```bash
cd workgraph && go test -v -run IncrementalHitRate ./hermetic
cd workgraph && go test -run '^$' -bench . ./cas
```

Scenario: a `go.work` workspace with 3 libraries and 12 apps (app *i*
imports lib *i mod 3*). Each app is keyed on its module, its library and
`go.work`. After a cold build of all 12, 10 edit rounds (8 single-app edits,
2 shared-library edits) each rebuild all 12 apps: 120 builds, 104 hits, 16
misses, **86.7%**. A shared-library edit invalidates 4 apps, so the rate
depends on the edit mix; an all-library mix would fall to 66.7%.

Unit tests cover the remaining cycles: miss, hit, content change, mode
change, tampered action entry (deleted and rebuilt), missing output blob,
LRU pruning and `Clean`.

Warm hit (`GetAction` + hard-link `Restore`): 4 KiB 1.46–2.27 ms, 1 MiB
1.18–1.57 ms, 16 MiB 1.55–2.14 ms, 64 MiB 1.83–2.70 ms. The feasibility
prototype re-hashed the payload and needed 17–65 ms at 16 MiB; the
production path does not read the payload.

## 4. Socket handoff (`lifecycle/handoff`)

```bash
cd lifecycle && go test -v -run Under10k -count=3 ./handoff
```

- **Master-child (`Runner`, the `krew dev` shape):** 20 reloads 20 ms apart
  while 8 keep-alive clients send requests: 0 failed requests in 3 runs
  (17,694 / 20,723 / 22,049 requests), 21 generations, 0 reload failures.
  Successor start→ready p50 16.5–17.7 ms (max 81.5 ms); reload
  start→predecessor drained p50 19.7–22.6 ms (max 86 ms).
- **Self-upgrade (SIGHUP → `Upgrade`):** 10 re-executions under the same load:
  0 failed of 10,000–10,397 requests, 11 generations; SIGHUP→first response
  from the successor p50 18.5–19.5 ms.
- A successor that exits or misses its deadline is killed and the
  predecessor keeps serving (`TestFailedSuccessorLeavesPredecessorServing`).

Defect found and fixed during verification: listener files from
`(*net.TCPListener).File` switch the shared socket to blocking mode when
`os/exec` calls `Fd`. The predecessor's accept loop could then sit in a
blocking `accept(2)`, so `Close` hung and a connection was taken after the
handoff (≈1 EOF per run). `FileOf` now duplicates the descriptor into a
plain file, and `HTTPServer.Drain` closes the listener and waits for the
accept loop before `Shutdown`.

## 5. Race detector

```bash
for m in runtime lifecycle workgraph; do (cd $m && go test -race ./...); done
```

Full suites (stress and measurement tests included) with the race detector:
every package in `runtime` (including `pool` 27.7 s, `supervisor`,
`governor`, `internal/feasibility`), `lifecycle` (including `handoff`
32.9 s) and `workgraph` (including `cas`, `hermetic` 89.4 s) passed with
**zero data races reported**. `TestGovernedRSSUnderLoad` is skipped under
`-race`: the instrumented helper measured 71–106 MiB, which reflects
race-detector shadow memory, not the governor.

## 6. Memory envelope

```bash
cd runtime && go test -v -run GovernedRSS ./governor
```

Server with a 256-worker pool and the governor at 16 MiB soft / 24 MiB hard,
32 keep-alive clients, 32 KiB working set per request, 20 RSS samples per
run: min 20.8–21.5, avg 21.6–22.9, max 22.2–23.3 MiB at 109k–115k requests
per 4 s (an earlier run with connection churn: 16.3–20.8 MiB).
