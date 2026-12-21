# TUI Module Catalog

`tui` is the polyglot TUI runtime & showcase consuming `pkg.krewire.com/go/tui/*` and `@krewire/tui*`:

| Module | Import Path | Package Name | Focus |
|---|---|---|---|
| [`core`](./core.md) | `pkg.krewire.com/go/tui/core` | `tui` | CLI application builder (`App`), command dispatcher (`Command`), progressive-disclosure help, `<APP>_` environment config (`Env`), deterministic JSON output (`RenderJSON`, `Result`), and Levenshtein typo suggestions (`Suggest`). |
| [`term`](./term.md) | `pkg.krewire.com/go/tui/term` | `term` | Zero-dependency leaf package providing ANSI 16-color/style painting (`Paint`, `RawPaint`), terminal injection sanitization (`Sanitize`), TTY/environment capability detection (`NewTerminal`, `IsTerminal`), and stdout/stderr stream separation. |

## Dependency Boundary

```text
pkg.krewire.com/go/tui/core  (package tui)
   ├── imports pkg.krewire.com/go/tui/term
   └── imports pkg.krewire.com/go/core/errors
          │
          ▼
pkg.krewire.com/go/tui/term  (package term — Leaf)
   └── imports Go standard library only
```
