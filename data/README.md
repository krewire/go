# `pkg.krewire.com/go/data`

Unified persistence module for Krewire:

- **ORM & Query Builder** (root `pkg.krewire.com/go/data`): `DB`, `BaseModel`, `Timestamps`, `SoftDeletes`, `QueryBuilder`, `Open`, `OpenURL`, `OpenForEnv`, `OpenFromEnv`, and re-exports for `fs`, `file`, and `storage`.
- **Database & Search Drivers** (`data/db/*`): `data/db` (convenience opener registering all SQL drivers), `data/db/sqlite`, `data/db/postgres`, `data/db/mysql`, `data/db/mongodb`, `data/db/elasticsearch`, `data/db/redis`, `data/db/search`.
- **Schema, Migrations & Seeding**: `data/migrate`, `data/schema`, `data/repository` (`Repository[T]`, `BaseRepository[T]`, `Pagination[T]`), `data/seeder`, `data/faker`.
- **Filesystem & File I/O**: `data/fs` (`FileSystem`, `OS`, `Memory`, `Clean`), `data/file` (`Read`, `Write`, `WriteAtomic`, `WriteStream`, `Copy`).
- **Object & KV Storage**: `data/storage` (`Store`, `Local`, `S3`, `KV`, `MemoryKV`, `FileKV`).
- **Media**: `data/media` (upload, validation, compression, HTTP handlers).
