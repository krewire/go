# `data`

Import: `pkg.krewire.com/go/data`

Module overview for the `data` Core module (a `go.work` member). Import its packages individually; the module root itself has no Go package.

Package and module counts are generated in the [module inventory](./inventory.md).

## Packages

| Package | Summary | Reference |
|---|---|---|
| `pkg.krewire.com/go/data/cache` | — | [cache](./cache.md) |
| `pkg.krewire.com/go/data/db` | Package db is a one-stop convenience entrypoint that registers all Krewire SQL database drivers (SQLite, PostgreSQL, MySQL) and exposes unified Open helpers for pkg.krewire.com/go/orm. | — |
| `pkg.krewire.com/go/data/file` | Package file provides file-oriented operations built on the fs boundary. | [file](./file.md) |
| `pkg.krewire.com/go/data/fs` | Package fs provides a small, testable filesystem boundary for Krewire packages. | [fs](./fs.md) |
| `pkg.krewire.com/go/data/mysql` | Package mysql bundles a pure-Go MySQL and MariaDB driver for pkg/orm. | — |
| `pkg.krewire.com/go/data/orm` | — | [orm](./orm.md) |
| `pkg.krewire.com/go/data/orm/elasticsearch` | Package elasticsearch bundles a high-performance pure-Go Elasticsearch adapter for pkg/orm. | — |
| `pkg.krewire.com/go/data/orm/faker` | — | — |
| `pkg.krewire.com/go/data/orm/migrate` | Package migrate applies the SQL migrations that `kiw make migration` generates, keeping track of them in a schema_migrations table. | — |
| `pkg.krewire.com/go/data/orm/mongodb` | Package mongodb bundles a pure-Go MongoDB document driver adapter for pkg/orm. | — |
| `pkg.krewire.com/go/data/orm/repository` | — | — |
| `pkg.krewire.com/go/data/orm/schema` | — | — |
| `pkg.krewire.com/go/data/orm/seeder` | — | — |
| `pkg.krewire.com/go/data/postgres` | Package postgres bundles a pure-Go PostgreSQL driver for pkg/orm based on pgx. | — |
| `pkg.krewire.com/go/data/redis` | — | [redis](./redis.md) |
| `pkg.krewire.com/go/data/search` | Package search provides a pure-Go full-text search abstraction with an in-memory engine for local development and testing. | — |
| `pkg.krewire.com/go/data/sqlite` | Package sqlite bundles a pure-Go SQLite driver for pkg/orm. | — |
| `pkg.krewire.com/go/data/storage` | Package storage defines a small object-storage boundary and a local filesystem implementation. | [storage](./storage.md) |
