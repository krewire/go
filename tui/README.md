# `pkg.krewire.com/go/tui`

Unified entry point for Krewire terminal UI:

- `term` — ANSI/TrueColor 24-bit RGB styling, sanitization, terminal width detection (`TIOCGWINSZ`/`COLUMNS`), and modern graphics (`DetectGraphics`, `PillBadge`, `GradientText`, `Sparkline`, `BrailleCanvas`, `RenderHalfBlockImage`, `RenderKittyImage`).
- `screen` — full-screen alternate-screen TUI engine with raw keyboard/SGR mouse input, rounded windows, progress gauges, and double-buffered TrueColor cell rendering.
- `core` & `core/prompt` — CLI app/help framework and responsive HUD components (`Intro`, `Cards`, `BarChart`, `Badge`, `KeyValues`, `Panel`, `Table`, `StyledTable`, `Progress`, `Spinner`).
