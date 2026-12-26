# `pkg.krewire.com/go/app`

Composite Krewire application runtime wiring configuration, data, HTTP, security, UI, TUI, infrastructure, mail, workers, scaffolding, and test helpers.

## Packages

- `config` — typed application configuration integration
- `data` — database, migration, and storage providers
- `http` — HTTP server wiring and debug-aware error handler
- `infra` — infrastructure lifecycle integration
- `kernel` — application kernel, container, and service providers
- `mail` — mail provider wiring
- `scaffold` — project and vertical-slice scaffolding (`krew new` / generators)
- `security` — auth, CSRF, and security middleware wiring
- `testkit` — HTTP and BDD test client helpers
- `tui` — terminal UI showcase and helpers
- `ui` — `.kiw` UI rendering integration, asset mounting, landing serving (preserves caller-set `Cache-Control`), and showcase
- `worker` — background worker runtime wiring

## Documentation

- [Application runtime architecture specification](../docs/foundation/application-architecture.md)
- [Module reference](../docs/modules/app.md)
- [Directory structure standard](../docs/directory-structure.md)
