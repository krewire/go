---
title: "Phase 1 Feasibility Report: Concurrency, Memory, CAS Caching, Socket Handoff"
description: "Measured baselines and go/no-go criteria for Phase 1 (issue #170)."
date: "2026-12-11"
---

# Phase 1 Feasibility Report (#170)

All figures below were measured with `go test -bench` / `go test -v` from
`runtime/internal/feasibility` on one machine. Nothing is extrapolated. Re-run
with the commands in each section; numbers vary run to run, so ranges of three
runs are given.

**Environment:** Apple M1 (8 cores, 8 GiB) · macOS 27.2.1 · Go 1.27.4 darwin/arm64 · GOMAXPROCS=8.

## 1. Goroutine churn and heap under 100,000 requests

```bash
cd runtime && go test -run '^$' -bench Churn100k -benchtime=10x -count=3 ./internal/feasibility/
```

Each operation dispatches 100,000 simulated requests (I/O wait + SHA-256 of 64
bytes). `peak-*` columns are sampled every 500 µs, so they are lower bounds.

| I/O wait | Pattern | ns/op (100k req) | Peak goroutines | Peak heap+stack | B/op | allocs/op |
| :--- | :--- | ---: | ---: | ---: | ---: | ---: |
| 100 µs | goroutine per request | 65.0–76.6 ms | 2,736–3,729 | 12.7–15.1 MiB | 12.5–12.8 MB | ~300,000 |
| 100 µs | bounded, 256 workers | 68.2–105.5 ms | 260 | 7.7–8.2 MiB | 0.56 MB | ~100,450 |
| 100 µs | bounded, 1024 workers | 124.7–181.3 ms | 1,028 | 8.9–9.2 MiB | 0.67 MB | ~102,100 |
| 100 µs | bounded, 4096 workers | 172.6–215.0 ms | 4,100 | 16.9–17.3 MiB | 1.10 MB | ~108,500 |
| 5 ms | goroutine per request | 138–158 ms | 10,233–11,571 | 38.2–38.4 MiB | 13.5–14.7 MB | ~301,000 |
| 5 ms | bounded, 256 workers | 2.78–2.81 s | 260 | 14.7–16.2 MiB | 0.56 MB | ~100,450 |
| 5 ms | bounded, 1024 workers | 0.69–0.74 s | 1,028 | 13.2–13.9 MiB | 0.68 MB | ~102,100 |
| 5 ms | bounded, 4096 workers | 0.22–0.24 s | 4,100 | 20.9–21.0 MiB | 1.17 MB | ~108,850 |

`pprof` (`-memprofile`, `alloc_space`, 10 ops, io=100 µs):

- goroutine per request: 129 MB total; `time.Sleep` timers 91 MB (70%), goroutine
  creation in the dispatch loop 30.7 MB (24%).
- bounded-256: 6.3 MB total; 82% is the simulated workload itself
  (`strconv.FormatInt`); pool overhead is negligible.

**Finding:** a bounded pool cuts allocation volume ~22x and caps goroutines and
peak heap; the price is throughput when the pool is undersized for I/O-bound
work (Little's law: workers ≥ arrival rate × latency). Pool sizing must be
explicit, and an I/O-heavy pool needs thousands, not `GOMAXPROCS`, workers.

## 2. CAS warm-hit lookup latency

```bash
cd runtime && go test -run '^$' -bench CASPrototype -count=3 ./internal/feasibility/
```

Prototype: SHA-256 keyed objects in `{h[0:2]}/{h[2:4]}/{h}`, warm hit = read +
full re-hash verification.

| Object size | Store size | Warm hit (read + verify) |
| :--- | ---: | ---: |
| 4 KiB | 10,000 objects | 0.13–0.48 ms |
| 1 MiB | 64 objects | 1.09–2.18 ms |
| 16 MiB | 64 objects | 17.5–64.6 ms |

**Finding:** < 5 ms holds for objects up to ~1 MiB with full verification. A
16 MiB binary does **not** meet 5 ms when every hit re-hashes the payload. The
design therefore separates the *lookup* (action key → digest, a small metadata
file, verified) from the *restore* (hard link of an immutable read-only
object, no payload read); full payload verification is an explicit `Verify`
step, not on the hot path.

## 3. POSIX descriptor passing through process replacement

```bash
cd runtime && go test -run 'Handoff' -v -count=3 ./internal/feasibility/
```

- **Inherited fds (fork/exec `ExtraFiles`):** the server re-executes itself on
  SIGHUP, passes the listening socket as fd 3 and a readiness pipe as fd 4,
  waits for `ready`, then `Shutdown`s. Three replacements under continuous
  keep-alive load from 4 clients: 14,498 / 7,412 / 11,386 requests, **0
  failed**, 4 generations each run. Time from SIGHUP to first response from
  the successor: 16.5–88.7 ms.
- **SCM_RIGHTS:** the listening socket is sent over an `AF_UNIX` socketpair to
  an unrelated process, which then serves 200/200 requests.
- **Keep-alive connections are not migrated.** Accepted connections stay with
  the old process; `Shutdown` drains in-flight requests and closes idle
  connections, and clients re-dial the shared listening socket (12–16 new
  connections per run vs. 4 clients + 3 reloads). The listening socket is
  never closed, so no connection is refused. Migrating established HTTP/1.1
  connections would require hijacking idle connections out of `net/http`,
  which it does not support safely; this is out of scope for Phase 1.

## 4. Steady-state RSS

```bash
cd runtime && go test -run SteadyStateRSS -v ./internal/feasibility/
```

A plain `net/http` helper process under continuous keep-alive load (8
clients), RSS sampled with `ps` 12 times after a 1 s warm-up: **min 12.9 /
avg 17.0 / max 18.0 MiB** (an earlier run: 20.1 / 22.8 / 26.7 MiB). Inside the
10–30 MB envelope.

## 5. Go/no-go criteria for the Phase 1 architecture

| Criterion | Threshold | Measured | Decision |
| :--- | :--- | :--- | :--- |
| Bounded pool reduces allocation churn vs. goroutine-per-request | ≥ 5x fewer bytes | ~22x (0.56 vs 12.5 MB per 100k) | GO |
| Goroutine count bounded by pool size | peak ≤ workers + 4 | 260 for 256 workers | GO |
| CAS warm lookup | < 5 ms | 0.13–2.18 ms up to 1 MiB; 16 MiB needs link-based restore | GO with design constraint (§2) |
| Zero failed requests through process replacement | 100% | 0 failures in 33,296 requests | GO |
| Keep-alive connection retention | retained | not retained; drained + re-dialed | NO-GO for migration; GO for drain |
| Steady-state RSS | 10–30 MB | 12.9–26.7 MiB | GO |

Sign-off of these criteria is recorded in the Phase 1 completion certificate
(#176).
