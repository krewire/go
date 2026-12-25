# `pkg.krewire.com/go/data`

Unified entry point for Krewire database access: ORM (`orm`), query builder, migrations (`orm/migrate`), schema builder (`orm/schema`), and SQL/NoSQL drivers (`sqlite`, `postgres`, `mysql`, `redis`, `search`).

For file I/O, object/KV storage, and caching, use the dedicated modules:
- `pkg.krewire.com/go/file`
- `pkg.krewire.com/go/storage` (and `pkg.krewire.com/go/storage/media`)
- `pkg.krewire.com/go/cache`
