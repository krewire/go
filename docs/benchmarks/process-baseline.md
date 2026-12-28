# Process-Level Baseline: Cold Start and Resident Memory

This report holds the process-level evidence behind Krewire's memory and cold-start statements. It complements the [operation microbenchmarks](./baseline-report.md), which measure per-operation latency and allocations inside a running process and **do not** measure whole-process RSS or process start.

## Method

[`conformance/cmd/procbench`](../../internal/devtools/conformance/cmd/procbench/main.go) builds three minimal HTTP services with `CGO_ENABLED=0 go build -trimpath` and launches each one `n` times on a free loopback port:

| Target | Package | What it links |
|---|---|---|
| `stdlib` | [`procbench/targets/stdlib`](../../internal/devtools/conformance/procbench/targets/stdlib/main.go) | `net/http` only (reference) |
| `router` | [`procbench/targets/router`](../../internal/devtools/conformance/procbench/targets/router/main.go) | `krewire/router` |
| `web` | [`procbench/targets/web`](../../internal/devtools/conformance/procbench/targets/web/main.go) | `krewire/web` (full web stack) |

- **Cold start**: time from `exec` to the first HTTP 200 from `GET /health` (process spawn, Go runtime init, listen; the client polls every 200 µs).
- **Idle RSS**: `ps -o rss` 200 ms after the first response.
- **Load RSS**: `ps -o rss` after 1,000 sequential keep-alive `GET /health` requests.

Reproduce:

```bash
cd conformance
go run ./cmd/procbench -n 30 -requests 1000 -out ../benchmarks/process-$(date +%F)-$(go env GOOS)-$(go env GOARCH).json
```

## Results — 2026-12-11, Apple M1

Artifact: [`benchmarks/process-2026-12-11-darwin-arm64.json`](../../benchmarks/process-2026-12-11-darwin-arm64.json) · commit `9afa95b0551b53e8be7b3c3bff429f3927f7b267` · Apple M1, 8 CPUs · Darwin 27.2.0 arm64 · go1.27.4 · 30 samples per target · 1,000 requests before load RSS.

| Target | Binary | Cold start median / p90 / max | Idle RSS median (max) | Load RSS median (max) |
|---|---:|---|---:|---:|
| `stdlib` | 7.8 MiB | 23.2 / 37.0 / 483.9 ms | 10.2 MiB (10.6) | 12.1 MiB (12.4) |
| `router` | 8.0 MiB | 37.3 / 195.9 / 459.7 ms | 10.2 MiB (10.5) | 11.1 MiB (12.5) |
| `web` | 14.5 MiB | 27.5 / 53.2 / 783.8 ms | 13.7 MiB (14.1) | 17.4 MiB (17.8) |

## What these numbers support

- **Memory**: minimal Krewire services run at roughly **10–14 MiB idle RSS and 11–18 MiB after a light request load** on this machine. This is evidence for minimal services only; application RSS depends on data, caches, connection pools, and traffic, and real workloads must be measured.
- **Cold start**: process start to first response is **tens of milliseconds** (median 23–37 ms) and is dominated by OS process spawn, as the `net/http`-only reference shows. The max column includes macOS first-launch outliers. Nothing here supports a **sub-millisecond** process cold start; that claim has been withdrawn from Core documentation.
- The [microbenchmark baseline](./baseline-report.md) records `krew version` process latency of about 5.3–5.7 ms on Linux amd64; that is a CLI process, not a server, and was measured on different hardware.

## Limitations

Single machine (laptop, not an isolated benchmark host), loopback traffic, one trivial route, no TLS, no database. Repeat on Linux server hardware before using these numbers in market-facing comparisons.
