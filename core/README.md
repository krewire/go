# `pkg.krewire.com/go/core`

Minimal ecosystem-binding contracts and foundational structs shared across Krewire modules:

- `errors` — structured error attributes, hints, and error trees.
- `model` — shared domain/context/evidence structs.
- `env` — environment detection and application key derivation.
- `log` — structured logger and correlation IDs.
- `service` — `Provider`, `Registry`, `Starter`, `Stopper` contracts.
- `runner` — lifecycle `Runner` interface.
- `lifecycle` — kernel and supervisor lifecycle contracts.
- `plugin` — extension plugin contracts.
- `version` — semantic version and build metadata.

For typed configuration loading, use `pkg.krewire.com/go/config`. For standalone utilities (`id`, `money`, `pagination`, `functional`), use `pkg.krewire.com/go/util`.
