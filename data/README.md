# `pkg.krewire.com/go/data`

Single unified persistence module for Krewire:

- **Database & ORM**: `orm` (`BaseModel`, `Timestamps`, `SoftDeletes`), `orm/repository` (`Repository[T]`, `BaseRepository[T]`, `Pagination[T]`, `NewRepository[T]`), `orm/migrate`, `orm/schema`, `sqlite`, `postgres`, `mysql`, `redis`, `search`, `db`.
- **Filesystem & File I/O**: `data/fs` (`FileSystem`, `OS`, `Memory`, `Clean`), `data/file` (`Read`, `Write`, `WriteAtomic`, `WriteStream`, `Copy`).
- **Object & KV Storage**: `data/storage` (`Store`, `Local`, `S3`, `KV`, `MemoryKV`, `FileKV`).
- **Media**: `data/media` (upload, validation, compression, HTTP handlers).
