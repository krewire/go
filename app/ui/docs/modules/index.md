# Krewire UI (`pkg.krewire.com/go/ui`) — Module Reference

Krewire UI is a polyglot `.kiw` UI runtime & showcase (`pkg.krewire.com/go/ui`) consuming `pkg.krewire.com/go/ui/*` and `@krewire/ui*`, organized around **Model C package distribution** (ADR-003) and the **7-Layer Polyglot Pyramid Architecture** (ADR-001). ADR-001 and ADR-003 were records of the former `krewire/internal` repository, which is no longer available.

Nine of the ten modules are self-contained leaf or near-leaf packages with zero external dependencies, while `core` (`package ui`) serves as the ergonomic composition facade.

## Module Catalog

### Core & Composition
- [`core`](core.md) (`pkg.krewire.com/go/ui/core`, package `ui`) — Umbrella facade providing `App`, `Layout`, `Theme`, `Palette`, `Registry`, declarative `LayoutFromConfig`, and CSS helpers.

### Template Engine & Component Catalog
- [`components`](components.md) (`pkg.krewire.com/go/ui/components`) — Embedded catalog of 66+ clean, modern `.kiw` single-file components (`FS`, `Registry`, `Resolve`, starter `Packs`).
- [`kiw`](kiw.md) (`pkg.krewire.com/go/ui/kiw`) — Canonical `.kiw` parser, Svelte-style template desugarer (`{#if}`, `{#each}`, `{#snippet}`, `<slot>`), linter, diagnostic explainer, and `.kpkg` packager.
- [`dsl`](dsl.md) (`pkg.krewire.com/go/ui/dsl`) — Backward-compatible forwarding alias for `pkg.krewire.com/go/ui/kiw`.
- [`editors`](editors.md) (`pkg.krewire.com/go/ui/editors`) — TextMate grammar (`text.html.kiw`), VS Code extension manifest, language configuration, and grammar validation tests.

### Programmatic Go UI Primitives
- [`node`](node.md) (`pkg.krewire.com/go/ui/node`) — Streaming `Node` render tree (`io.Writer` + `template.HTML`), `Element`, `SafeURL` XSS guard, named `Slot` context propagation, layout primitives, and Go ↔ `.kiw` `Kiw()` adapter.
- [`widget`](widget.md) (`pkg.krewire.com/go/ui/widget`) — Fluent, builder-style `Widget` primitives (`Button`, `Badge`, `Card`, `Alert`, `Modal`, `Table`, `Grid`, `Stack`, `Heading`, `Text`, `Divider`) with `SafeURL` sanitization.
- [`form`](form.md) (`pkg.krewire.com/go/ui/form`) — Programmatic `Form` builder with `http.Request` binding, field-level validators, and accessible HTML rendering (`TextField`, `NumberField`, `SelectField`, `TextareaField`, `CheckboxField`).
- [`panel`](panel.md) (`pkg.krewire.com/go/ui/panel`) — Higher-level administrative `Panel`, KPI `Stat`, and `Dashboard` widgets built on `widget.Widget`.

### Design System & Tokens
- [`styles`](styles.md) (`pkg.krewire.com/go/ui/styles`) — Embedded canonical clean, modern stylesheet (`krewire.css` via `styles.CSS`) with `--ui-*` CSS custom properties, typography/spacing scales, dark mode, and layout utilities.

## Dependency & Layering Rules

Enforced by `core/architecture_test.go`:
1. **Strict Leaf Packages**: `node`, `widget`, `form`, `styles`, and `kiw` must never import `pkg.krewire.com/go/ui` or any sibling `ui/*` module.
2. **Scoped Intermediate Packages**: `panel` imports only `widget` (never `core`, `form`, or `kiw`); `dsl` imports only `kiw`.
3. **Ecosystem Isolation**: No module in `ui` may import Layer 3+ repositories (`krewire`, `krew`, `cloud`, `auth`, `dash`).
4. **Pure Go (`CGO_ENABLED=0`)**: Every module compiles with the Go standard library only.
