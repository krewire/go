# Package Reference: `runtime`

Import: `github.com/krewire/krewire/runtime`

## 1. Purpose & Architecture

The `runtime` package delivers the client-side WebAssembly (WASM) execution engine, Virtual DOM (VDOM) reconciliation, Fiber component lifecycle scheduler, and multi-framework island hydration contracts (`mount.Hydrate`).

For full details on client WASM architecture and hydration contracts, see [Client-Side WASM & Island Hydration Guide](./web-runtime/runtime.md).

---

## 2. Main API Reference

- **`mount.Scan(doc)`**: Discovers server-rendered mount points (`data-kiw-mount`) and extracts JSON props.
- **`mount.Hydrate`**: Progressive hydration strategies (`Load`, `Idle`, `Visible`).
- **`vdom.H(tag, props, children...)`**: Constructs virtual DOM nodes.
- **`vdom.Diff(oldTree, newTree)`**: Computes the minimal DOM patch set.
- **`component.Register(name, factory)`**: Registers client-side reactive components.
- **`boot.Run()`**: Initializes client event loops and mounts interactive islands.

---

## 3. Usage Example

```go
package main

import (
    "github.com/krewire/krewire/runtime/boot"
    "github.com/krewire/krewire/runtime/component"
)

func main() {
    // Register reactive components in client WASM binary
    component.Register("Counter", NewCounterComponent)

    // Scan DOM and hydrate islands
    boot.Run()
}
```

---

## 4. Alignment with the Three Pillars (3S)

- **Secure (S1)**: Runs in browser's sandboxed WebAssembly execution environment; auto-escapes DOM text to prevent XSS.
- **Sustainable (S2)**: Pure Go runtime; compiled with standard Go WASM toolchain.
- **Scalable (S3)**: Unified hydration contract supporting Go WASM, Svelte 5, and Vue 3 islands.

---

## 5. Server Concurrency Primitives (Phase 1)

Server-side packages in the same module, standard library only
([contracts](../foundation/phase1/contracts.md), [architecture](../foundation/phase1/architecture.md)):

- **`runtime/supervisor`**: `New(ctx)`, `Group.Go`, `Group.Sub`, `Group.Wait`; first failure cancels the tree, children never outlive parents; `Protect` / `Guard` trap panics (`*PanicError`) and `runtime.Goexit` (`ErrGoexit`).
- **`runtime/pool`**: `New(Config{Workers, Queue, Policy})` with `Block`, `Reject` or `Shed`; `Submit` returns a `*Task` handle, `Go` is fire-and-forget; `Stats` for starvation diagnosis.
- **`runtime/governor`**: samples `runtime/metrics`, calls `debug.FreeOSMemory` above `SoftLimit`, scopes `debug.SetMemoryLimit(HardLimit)` to `Run`; `UnderPressure` feeds admission control.
