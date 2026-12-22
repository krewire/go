# `async`

Import: `pkg.krewire.com/go/async`

Module overview for the `async` Core module (a `go.work` member). Import its packages individually; the module root itself has no Go package.

Package and module counts are generated in the [module inventory](./inventory.md).

## Packages

| Package | Summary | Reference |
|---|---|---|
| `pkg.krewire.com/go/async/feature` | Package feature provides pure-Go feature flags and progressive rollout evaluation with in-memory and storage.KV persistence stores. | — |
| `pkg.krewire.com/go/async/process` | Package process provides a fluent wrapper around os/exec with timeout, directory/env configuration, and a FakeRunner for unit testing. | — |
| `pkg.krewire.com/go/async/queue` | Package queue provides a minimal, pure-Go background job queue and worker with in-memory, storage.KV, and fake testing drivers. | — |
| `pkg.krewire.com/go/async/resilience` | Package resilience provides failure-handling utilities for closure-based workloads: a retry policy with exponential backoff (retry.go), and a circuit breaker that stops calling an operation which is already failing (breaker.go). | [resilience](./resilience.md) |
| `pkg.krewire.com/go/async/schedule` | Package schedule provides a pure-Go fluent task scheduler supporting fixed intervals and 5-field cron expressions. | — |
| `pkg.krewire.com/go/async/task` | Package task provides structured concurrency helpers (Both, All, Race) over goroutines with context cancellation and panic recovery. | — |
| `pkg.krewire.com/go/async/workflow` | Package workflow provides a pure-Go durable multi-step workflow engine with deterministic replay, persisted step outputs, and non-blocking sleeps. | — |
