# Package Reference: `templates`

Import: `pkg.krewire.com/go/internal/devtools/templates`

## 1. Purpose & Architecture

The `templates` module embeds the Krewire project starters and renders them into a directory. It is the single source of a starter: `krew`, the conformance fixtures, and the documentation read it from here. It depends only on the standard library.

```text
templates/
├── templates.go   # embedded starters, Render, New
├── new/           # starters rendered by New (bootstrap, store)
├── init/          # reference blueprints for `krew init` layouts
└── boost/         # agent constitution files
```

Only `new/` is embedded. `init/` and `boost/` are reference material, see [Blueprints](../templates/blueprints.md).

---

## 2. Main API Reference

- **`templates.Names()`** lists the embedded starters: `bootstrap` and `store` (`templates.Store`).
- **`templates.New(name, dir, data)`** renders an embedded starter into `dir`, which must be missing or empty (`templates.ErrNotEmpty` otherwise), and returns the created paths, sorted.
- **`templates.Render(src, dir, data)`** renders a starter from any `fs.FS`, for example a checkout of another commit.
- **`templates.Data`** holds the project `Name` (a lower-case slug) and the Go `Module` path, which defaults to `Name`.

Files named `*.tmpl` are rendered with `text/template` using the delimiters `<%` and `%>` and lose the suffix; `gitignore` and `env.example` become dotfiles. Every other file is copied verbatim.

---

## 3. Qualification

`conformance/starter` renders the store starter from a clean clone, builds it, and probes the running server. The starter itself is described in [Store Starter](../templates/store.md).
