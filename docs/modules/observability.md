# `observability` (`pkg.krewire.com/go/observability`)

Domain module for tracing, metrics, health probes, and diagnostics.

## Submodules
- `telemetry` — [observe.md](./observe.md): W3C trace context, redacting logs, bounded metrics, health probes, diagnostics bundles, and structured server log files (`storage/logs/krewire_<timestamps>_<LogID>.log` via `WriteLogFile`, `ListLogFiles`, `ReadLogFile`, and `DefaultLogDir`).
