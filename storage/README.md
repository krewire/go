# `pkg.krewire.com/go/storage`

Single unified module for all filesystem, file I/O, object/KV storage, and media handling in Krewire:

- `pkg.krewire.com/go/storage` — Object storage (`Store`, `Local`, `S3`) and KV storage (`KV`, `MemoryKV`, `FileKV`, `Redis`).
- `pkg.krewire.com/go/storage/fs` — Filesystem abstraction (`FileSystem`, `OS`, `Memory`, `Clean`).
- `pkg.krewire.com/go/storage/file` — Atomic file I/O (`Read`, `Write`, `WriteAtomic`, `WriteStream`, `Copy`).
- `pkg.krewire.com/go/storage/media` — Media upload, validation, auto-compression, and HTTP handlers.
