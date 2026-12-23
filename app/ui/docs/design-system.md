# Krewire UI Design System Specification

The **Krewire UI Design System (`kui`)** is a universal, zero-dependency, accessible UI and Frontend Design System designed for **any web application, static site, documentation portal, SaaS dashboard, auth flow, or marketing landing page** — inside and beyond the [Krewire](https://krewire.com) ecosystem.

> **Single Source of Truth**: This document (`ui/docs/design-system.md`) is the canonical specification for Krewire UI visual design, tokens, classes, interactive physics, and `.kiw` component ergonomics.

---

## 1. Design Philosophy

1. **Universal UI & Frontend Framework First**:
   Developers and teams must be able to assemble complete interfaces out of the box using canonical `kui-*` utilities, semantic classes, and composable `.kiw` components (`<Navbar>`, `<AppShell>`, `<Card>`, `<Button>`, `<Input>`, `<Table>`, `<Modal>`, `<Alert>`, `<Tabs>`, etc.) without writing custom stylesheets or inventing app-local prefixes (such as `kc-*`, `auth-*`, `console-*`).

2. **Customizable by Tokens, Never Duplicated by Copies**:
   Override visual identity (brand colors, corner radii, surface contrast, glow intensity) via `:root` / container CSS custom properties (`--primary`, `--secondary`, `--bg`, `--fg`, `--ui-radius*`). Never fork or copy `krewire.css` or `krewire.js` into consumer apps or documentation engines (`go/web/docs`).

3. **Own Your Components (Copy-and-Own Model + Embedded Catalog)**:
   Use built-in `.kiw` components directly through `krew` / `pkg.krewire.com/go/ui/components` or eject them into `components/` (`components/.kui-lock.json`) when domain customization is needed.

4. **TypeScript-Authored Interactive Runtime, Zero App Toolchain Overhead**:
   Interactive behaviors (`data-kui-*`) and visual micro-physics are authored in TypeScript in `ts/ui/runtime` (`@krewire/ui-runtime`) and embedded/tree-shaken by **KrewireTS** (`pkg.krewire.com/go/ui/ts`). Downstream Go builds compile `.ts` inputs directly to `.js` during `krew build` under `CGO_ENABLED=0` with zero Node.js requirement in production.

5. **Futuristic Glassmorphic HUD Aesthetic (Single Default Theme)**:
   Futuristic luminosity, subtle HUD grid backdrops, frosted glass surfaces (`backdrop-filter: blur(...)`), cyber-teal framing borders, and interactive pointer physics apply directly to the canonical design system across light and dark modes — never fragmented into separate "theme variant" classes.

---

## 2. Canonical Color System & Surface Hierarchy

All variants preserve Krewire's canonical 5-color identity across both Dark HUD and Light surfaces:

| Role | CSS Custom Property | Value (Light) | Value (Dark) |
|---|---|---|---|
| **Primary (Signal Green)** | `--primary` | `#39D353` | `#39D353` |
| Primary Content Ink | `--primary-content` | `#0B1F3B` | `#0B1F3B` |
| Primary Hover | `--primary-hover` | `#2ecc50` | `#5eed75` |
| Primary Glow | `--kui-glow-primary` | `0 0 22px rgba(57, 211, 83, 0.24)` | `0 0 26px rgba(57, 211, 83, 0.34)` |
| **Secondary (Cyber Teal)** | `--secondary` | `#00D1C1` | `#00D1C1` |
| Secondary Content Ink | `--secondary-content` | `#0B1F3B` | `#0B1F3B` |
| Secondary Glow | `--kui-glow-secondary` | `0 0 24px rgba(0, 209, 193, 0.20)` | `0 0 26px rgba(0, 209, 193, 0.28)` |
| **Accent / Error (Krewire Red)** | `--accent` / `--error` | `#FF3B2E` | `#FF5C52` |
| Warning | `--warning` | `#f59e0b` | `#fbbf24` |
| Success | `--success` | `#39D353` | `#39D353` |
| Info | `--info` | `#00D1C1` | `#00D1C1` |
| **Surface Base 1** | `--bg` | `#FAF8F4` | `#0B1F3B` |
| **Surface Base 2** | `--bg-2` | `#F2EDE4` | `#071527` |
| **Surface Base 3** | `--bg-3` | `#E8E2D5` | `#112646` |
| **Glass Surface** | `--surface-glass` | `rgba(255, 255, 255, 0.78)` | `rgba(11, 31, 59, 0.72)` |
| **Foreground Text** | `--fg` | `#0B1F3B` | `#FAF8F4` |
| **Muted Text** | `--fg-muted` | `#57677d` | `#9ab0ce` |

---

## 3. Typography & Spacing Scale

- **Sans**: `Inter, system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, sans-serif`
- **Display**: `Outfit, Inter, system-ui, sans-serif`
- **Mono**: `'Fira Code', 'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace`

| Text Token | Size | Recommended Use |
|---|---|---|
| `--ui-text-2xs` | `0.625rem` (`10px`) | Badges, tags, micro-labels |
| `--ui-text-xs` | `0.6875rem` (`11px`) | Inline code, hints, metadata |
| `--ui-text-sm` | `0.8125rem` (`13px`) | Table cells, compact UI, captions |
| `--ui-text-base` | `0.90625rem` (`14.5px`) | Body copy, form inputs |
| `--ui-text-lg` | `1.0625rem` (`17px`) | Card titles, subheadings |
| `--ui-text-xl` .. `5xl` | `1.25rem` .. `3rem` | Section headings and display heroes |

- **Spacing Grid**: 4px/8px progression (`--ui-space-1: 4px` through `--ui-space-16: 64px`).
- **Corner Radii** (aligned across `go/ui/styles/compiler.go`, `krewire.css`, and `tokens.go`):
  - `--ui-radius-xs: 4px`
  - `--ui-radius-sm: 6px`
  - `--ui-radius: 10px`
  - `--ui-radius-md: 12px`
  - `--ui-radius-lg: 14px`
  - `--ui-radius-round: 9999px`

---

## 4. Class Naming, Prefix Standard & Unified Stylesheets

- **Prefix-Free Default & Optional `kui-*` Namespace**: Canonical classes default to **prefix-free** (`styles.prefix: ""` in `krewire.yaml` — `btn`, `btn-primary`, `card`, `badge`, `app-shell-v2`, `flex`, `p-4`) across **101 `.kiw` components** (including `AppShell`, `PageHeader`, `AuthLayout`, `AuthCard`, `OTPInput`, `PasswordInput`, `CommandPalette`, `SplitPane`, `DataTable`, `DescriptionList`, `LogViewer`, `StatusDot`, `ErrorState`, `Toaster`, `Dropzone`, `CopyButton`). Projects needing extra isolation may opt into `styles.prefix: "kui-"`.
- **Native CSS Cascade Layers & Tailwind CSS Compatibility**: `go/ui/styles` wraps emitted CSS in `@layer base, components, utilities;` so Tailwind CSS v3/v4 utilities override Krewire components cleanly without `!important`. Setting `styles.tailwind: "auto"` (default) enables `styles.WithTailwindCompat(true)` when `styles.DetectTailwind(dir)` detects `tailwind.config.*` or `@import "tailwindcss"`, emitting design tokens and `@layer components` only.
- **Modular SRP Architecture (`go/ui/styles/`)**: Separated into focused single-responsibility files: `styles.go` (bundle assembly), `compiler.go` (JIT orchestration), `tailwind.go` (`DetectTailwind`), `generator.go` (base utility resolution), `generator_extended.go` (arbitrary `[...]` values & extended utilities), `prefix.go` (`pairKuiSelectors`), and `framework.css` (universal component rules).
- **Modular SRP Architecture (`go/ui/ts/`)**: Go-First TypeScript transpiler split into `transpile_lex.go` (lexer & template literal scanning), `transpile.go` (parser & type stripping), and `transpile_emit.go` (import, enum, var-list, and parameter emission), alongside `behaviors.go` (runtime behaviors).
- **Extended & Arbitrary Utilities**: Supports arbitrary bracket values (`text-[11px]`, `min-h-[44px]`, `bg-[#0B1F3B]`, `grid-cols-[240px_1fr]`), gradients, `line-clamp-*`, `sr-only`, `tabular-nums`, `group-hover:*`, and `dark:*-dark` tokens.
- **Unified Asset Bundle**:
  - `assets/krewire.css` (generated from `go/ui/styles`, the single unified stylesheet containing base tokens, HUD resets, semantic components, JIT utilities, reader/docs layouts, and framework shell styles).
  - `assets/krewire.js` (generated from `go/ui/ts` + `@krewire/ui-runtime` FX/reader/`toast`/`command-palette`/`password-toggle` behaviors + compiled project `.ts` scripts).
- Both standalone SSG sites, Go web apps, and `book`/`docs` sites consume the exact same `krewire.css` + `krewire.js` assets.

---

## 5. Interactive HUD Visual Physics (`@krewire/ui-runtime`)

- **Pointer Spotlight & 3D Micro-Tilt**: Cards track bounded pointer coordinates (`--mx`, `--my`) and micro-tilt (`--rx`, `--ry`, capped cleanly by `computeCardPointerMetrics`) with subtle cyan/emerald rim luminescence on `:hover`.
- **Magnetic Actions & Tactile Pulse**: Primary/secondary action buttons compute subtle magnetic vector offsets (`--mag-x`, `--mag-y`), sheen sweep highlights, and click pulse rings (`data-kui-pulse="1"`).
- **Scroll-Aware Frosted Headers**: Headers transition seamlessly (`data-kui-scrolled="true"`) when scrolled past 12px.
- **Telemetry Count-Up**: Metrics tagged with `data-kui-count` animate smoothly via `easeOutCubic` on intersection.
- **Reader & Docs Enhancements**: Built-in `behaviors.reader` provides collapsible sidebar TOCs, `/` search filtering, code-block copy buttons, reading progress bars, learning streaks, and "On This Page" scrollspy without inline `<script>` tags.

---

## 6. Accessibility & Motion Discipline

- **Focus Visibility**: All interactive controls preserve crisp `:focus-visible` outlines (`outline: 2px solid var(--primary); outline-offset: 2px`).
- **Keyboard Operability**: Dialogs/Modals/Drawers close on `Escape`; reader search focuses with `/`; buttons, checkboxes, radios, tabs, and accordions carry semantic roles and ARIA state (`aria-expanded`, `aria-selected`, `aria-pressed`).
- **Reduced Motion**: `@media (prefers-reduced-motion: reduce)` disables ambient transforms/transitions, and `initVisualEffects()` skips pointer tilt/magnetic loops and count-up timers automatically.
