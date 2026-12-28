# Package Reference: `ui`

Import: `github.com/krewire/ui/web`

## 1. Purpose & Architecture

The `ui` packages (maintained in `github.com/krewire/ui`: `css/`, `kiw/`, `ts/`, `web/`, `tui/`) implement Krewire's **universal futuristic HUD** UI design system: canonical Signal Green (`#39D353`) and Cyber Teal (`#00D1C1`) luminosity over Warm Ivory (`#FAF8F4`) and Deep Navy (`#0B1F3B`), frosted glassmorphic surfaces, TypeScript-authored interactive physics (`github.com/krewire/ui/ts`), composable `.kiw` components, and strongly typed Go widgets.

For full component specifications and design tokens, see [Web UI Component Toolkit Guide](./web-runtime/ui-tui.md).

---

## 2. Main API Reference

- **`widget.NewButton(label)`**: Creates button with variants (`Primary`, `Secondary`, `Destructive`, `Outline`, `Ghost`).
- **`widget.NewCard()`**: clean, modern card layout with Header, Body, and Footer slots.
- **`widget.NewModal(title)`**: Accessible modal dialog with backdrop blur and keyboard dismissal.
- **`widget.NewAlert(message, level)`**: Status alerts (`Success`, `Warning`, `Error`, `Info`).
- **`form.New(action, method)`**: Declarative form builder with CSRF tokens and field validation state.
- **`tokens.CSS()`**: Returns standard clean, modern CSS tokens and theme variables.

---

## 3. Usage Example

```go
package main

import (
    "fmt"
    "pkg.krewire.com/go/ui/widget"
)

func RenderUserProfileCard(username string) string {
    btn := widget.NewButton("Edit Profile").
        Variant(widget.VariantPrimary)

    card := widget.NewCard().
        Title("User Profile").
        AddChild(widget.NewText("Active Member: " + username)).
        Footer(btn)

    return card.Render()
}
```

---

## 4. Alignment with the Three Pillars (3S)

- **Secure (S1)**: Automatic CSRF token injection in forms; strict contextual HTML escaping on all text widgets.
- **Sustainable (S2)**: Go-First runtime dependencies; components compile via Go-first `embed.FS`.
- **Scalable (S3)**: Components follow the "Copy & Own" model or direct Go module imports.
- **Complete Interactive Catalog**: Includes `Alert`, `Form`, `Input`, `Select`, `Radio`, `Checkbox`, `Checklist`, `Toast`, `Toaster`, `Confirm`, `Dialog`, `Modal`, `Drawer`, `Navbar`, `Sidebar`, and `Footer`.
- **Canonical `.kiw` Syntax**: Only tag-style `<if={...}>`, `<else if={...}>`, `<else>`, `</if>` and `<for item in={...}>...</for>` control-flow syntax is supported (legacy `{{if}}`, `{{range}}`, `{#if}`, `{#each}`, `{#for}` syntax has been removed; `kiw.LintDeprecations` flags any leftover uses). Expressions support `nil`/`null`, negative numbers, `??` / `||` fallback coalescing, `&&`, `!`, comparisons (`==`, `!=`, `<`, `<=`, `>`, `>=`), bracket indexing (`items[0].Slug`, `meta["key"]`), chained ternaries in optional attributes (e.g., `rel?={rel ? rel : target ? 'noopener' : ''}`), and named default pairs in `class(...)` (e.g., `class="{class("btn", variant: "primary", size: "md", class)}"`). JS object literals (`data="{ tab: 0 }"`, `:class="{ 'is-active': tab === 0 }"`) are preserved untouched for KrewireTS.
- **`.kiw` Naming Convention** (enforced by `krew lint`):
  - `components/`, `layouts/`, `templates/`: **PascalCase** (`Button.kiw`, `AuthLayout.kiw`, `App.kiw`) because they define reusable template symbols.
  - `pages/`: **kebab-case** (`index.kiw`, `404.kiw`, `device-login.kiw`, `admin-dashboard.kiw`) because they map directly to URL routes.
- **Built-in Reactive Directives (Zero Ad-Hoc JS, CSP-Safe)**: `github.com/krewire/ui/ts` embeds a zero-`eval`, zero-`new Function`, CSP-safe Proxy reactive runtime directly into `krewire.js` (`data`, `init`, `show`, `text`, `html`, `effect`, `bind`/`:`, `on`/`@`, `model`, `if`, `for`, `ref`, `cloak`). Both prefixed (`kui-data`) and prefix-free (`data="{ tab: 0 }"`, `on:click="tab = 1"`, `@keydown.escape.window="open = false"`, `:class="{ 'is-active': tab === 1 }"`, `show="tab === 1"`, `model.trim.lazy="q"`) directives are automatically detected by `ts.ScanSource` / `ts.ScanDir` during tree-shaking, so tabs, toggles, filters, and form state work inside `.kiw` templates even under strict `script-src 'self'` CSP headers. `on:*` / `@*` supports `.prevent`, `.stop`, `.outside`, `.window`, `.document`, `.self`, `.once`, system modifiers (`.ctrl`, `.shift`, `.alt`, `.meta`), and key modifiers (`.enter`, `.escape`/`.esc`, `.tab`, `.space`, `.up`/`.down`/`.left`/`.right`). Open `<details class="dropdown">` and `<details class="dropdown-container">` menus also auto-dismiss on outside click and `Escape` via the built-in `dropdown` behavior.
- **Standalone Go Renderer**: `components.NewRenderer(extraFuncs)` compiles all 107 embedded `.kiw` components for any standard `html/template` Go application, supporting nested components, multi-mustache interpolated attributes (e.g., `Href="{{$.Prefix}}/items/{{$item.Slug}}"`), and dynamic Go expressions inside component bodies and loops. Anchor `<Button>` elements also accept an explicit `rel` prop (falling back to `noopener` when `target` is set).
- **Built-in Animations (`animate:enter`, `animate:leave`, `animate:onscroll`)**: Adding `animate:enter`/`animate:leave` (or `transition`) on a `show="..."` element automatically runs CSS enter/leave transitions via `api.enter`/`api.leave`, supporting `.duration`, `.delay`, `.from`, and `.to` modifiers (e.g., `animate:enter="enter" animate:enter.duration="300"`). `animate:onscroll` and `animate:reveal` support `fade-in`, `zoom-in`, `slide-left`, `slide-right`, `.delay`, `.duration`, `.threshold`, and `.once`, set `html.reveal-ready` automatically, respect `prefers-reduced-motion`, and emit `enter`/`leave` `CustomEvent`s. Legacy `reveal`/`onscroll`/`data-*` aliases remain supported.
- **Hidden Scrollbars by Default**: `Code`, `CodeWindow`, and `Terminal` hide scrollbars by default (`scrollbar-width: none`, `-ms-overflow-style: none`, and `::-webkit-scrollbar { display: none; width: 0; height: 0; }`) while preserving horizontal scrolling.
