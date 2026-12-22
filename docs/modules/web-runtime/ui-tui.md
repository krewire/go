# Package: `ui` & `tui` (Web UI Component Toolkit & Terminal UI Engine)

The `ui` and `tui` libraries provide user interface authoring surfaces across two mediums: clean, modern web interfaces with pure Go runtime efficiency, and expressive, interactive terminal UI applications.

---

## 1. Architectural Map & Responsibility Boundaries

```text
├── ui/ (pkg.krewire.com/go/ui) # clean, modern Web UI & Component Architecture
│   ├── tokens.go       # CSS design tokens, palettes, modern borders & soft elevation shadows
│   ├── theme.go        # Theme management & dark/light mode toggle contracts
│   ├── app_builder.go  # Fluent web layout and application assembler
│   ├── widget/         # Strongly typed HTML widget primitives (Button, Card, Modal, Table, Alert)
│   ├── form/           # Declarative form builder (TextField, Select, Checkbox, Textarea)
│   ├── panel/          # Structured dashboard layouts & sidebar navigation panels
│   └── node/           # UI virtual node tree & .kiw template compiler adapter
└── tui/                # Terminal UI application builder powering the krew CLI
    ├── tui.go          # App & Command runner, flag parsing, lifecycle
    ├── help.go         # Styled ANSI help screens and usage formatters
    ├── output.go       # Terminal banners, spinners, progress bars & color styles
    └── suggest.go      # Typo distance calculation (Levenshtein) for command suggestions
```

---

## 2. Universal Web UI Engine (`ui`)

`ui` implements Krewire's **universal futuristic HUD** design system: frosted glassmorphic surfaces, 1px cyber-teal/subtle borders, canonical `#39D353` / `#00D1C1` glow accents over `#FAF8F4` (light) and `#0B1F3B` (dark), interactive TypeScript FX (`pkg.krewire.com/go/ui/ts`), and accessible dark/light mode switching.

### Strongly Typed Widgets (`ui/widget`)

Developers can construct accessible HTML interfaces directly in Go with typed widgets:

```go
package main

import (
    "fmt"
    "pkg.krewire.com/go/ui/widget"
)

func BuildDashboardCard() string {
    // 1. Create a Primary Action Button
    saveBtn := widget.NewButton("Save Changes").
        Variant(widget.VariantPrimary).
        Size(widget.SizeMedium).
        Attr("type", "submit")

    // 2. Create an Alert Banner
    alert := widget.NewAlert("Deployment successful!", widget.AlertSuccess).
        Dismissible(true)

    // 3. Assemble Card Layout
    card := widget.NewCard().
        Title("System Status").
        AddChild(alert).
        AddChild(widget.NewText("All cluster runners are operating normally.")).
        Footer(saveBtn)

    return card.Render()
}
```

### Declarative Form Engine (`ui/form`)

Construct validated HTML forms with automatic CSRF fields and error state styling:

```go
package main

import (
    "pkg.krewire.com/go/ui/form"
)

func CreateLoginForm(csrfToken string) string {
    f := form.New("/login", "POST").
        AddHidden("csrf_token", csrfToken).
        AddField(form.NewTextField("email", "Email Address").
            Required(true).
            Placeholder("developer@example.com")).
        AddField(form.NewTextField("password", "Password").
            Type("password").
            Required(true)).
        AddField(form.NewCheckboxField("remember", "Remember me on this machine")).
        SubmitLabel("Sign In")

    return f.Render()
}
```

### CSS Tokens & Scoped Styling (`ui/tokens.go`)

Tokens are distributed as native CSS custom properties without requiring CSS preprocessors:

```css
:root {
  --primary: #39D353;
  --secondary: #00D1C1;
  --accent: #FF3B2E;
  --bg: #FAF8F4;
  --fg: #0B1F3B;
  --radius: 10px;
}

[data-theme="dark"] {
  --bg: #0B1F3B;
  --fg: #FAF8F4;
  --surface-glass: rgba(11, 31, 59, 0.72);
  --accent: #FF5C52;
}
```

---

## 3. Terminal UI Toolkit (`tui`)

`tui` powers the `krew` devtool CLI and terminal applications, providing argument parsing, flags, subcommands, interactive prompts, spinners, and help documentation.

### Core Contracts & Types

```go
type App struct {
    Name        string
    Version     string
    Description string
    Commands    []*Command
}

type Command struct {
    Name        string
    Aliases     []string
    Description string
    Run         func(ctx *Context) error
    Flags       []Flag
}
```

### Complete CLI Application Example

```go
package main

import (
    "context"
    "fmt"
    "os"
    tui "pkg.krewire.com/go/tui/core"
)

func main() {
    app := tui.NewApp("mycli", "1.0.0", "Developer Automation CLI")

    deployCmd := tui.NewCommand("deploy").
        Description("Deploy project artifacts to remote targets").
        Aliases("dp").
        Flag(tui.StringFlag{
            Name:    "env",
            Short:   "e",
            Default: "staging",
            Usage:   "Target deployment environment",
        }).
        Flag(tui.BoolFlag{
            Name:    "dry-run",
            Usage:   "Simulate deployment without mutations",
        }).
        Action(func(c *tui.Context) error {
            env := c.String("env")
            dryRun := c.Bool("dry-run")

            c.Banner("Starting Deployment Pipeline", tui.ColorGreen)
            c.Info(fmt.Sprintf("Target Environment: %s (Dry Run: %t)", env, dryRun))

            // Run with interactive spinner
            spinner := c.NewSpinner("Connecting to cloud gateway...")
            spinner.Start()
            // simulate work...
            spinner.Success("Gateway connected!")

            c.Success("Deployment successfully completed!")
            return nil
        })

    app.AddCommand(deployCmd)
    if err := app.Run(context.Background(), os.Args[1:]); err != nil {
        tui.ErrorExit(err)
    }
}
```

### Levenshtein Typo Suggestions (`tui/suggest.go`)

If a user enters an unrecognized command (e.g. typing `buld` instead of `build`), `tui` computes the Levenshtein edit distance and suggests the closest valid command:

```text
Error: unknown command "buld"
Did you mean "build"?

Run 'krew --help' for usage.
```

---

## 4. Alignment with the Three Pillars (3S)

- **Secure (S1)**:
  - Form widgets automatically include anti-CSRF token fields and enforce strict input escaping.
  - TUI sanitizes ANSI control sequences to prevent terminal escape injection attacks.
- **Sustainable (S2)**:
  - Web UI compiles in pure Go; styles and widgets compile in pure Go (`embed.FS`).
  - Terminal applications require no external ncurses/C libraries, preserving static pure-Go binaries (`CGO_ENABLED=0`).
- **Scalable (S3)**:
  - UI widgets and forms share the exact same validation rules and schemas defined in `validation`.
