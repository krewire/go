package styles

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Compiler orchestrates scanning and on-demand CSS generation for KrewireCSS.
type Compiler struct {
	tokens         ThemeTokens
	includeAll     bool
	prefix         string
	tailwindCompat bool
}

// Option configures the Compiler.
type Option func(*Compiler)

// WithAllSemantic includes all semantic components regardless of scan results.
func WithAllSemantic(all bool) Option {
	return func(c *Compiler) {
		c.includeAll = all
	}
}

// WithPrefix sets the scoped CSS class prefix (default: "" — prefix-free).
// Pass "kui-" to opt into scoped prefix emission.
func WithPrefix(prefix string) Option {
	return func(c *Compiler) {
		c.prefix = prefix
	}
}

// WithTailwindCompat enables Tailwind CSS v3/v4 compatibility mode.
// When true, GenerateCSS emits design tokens and @layer components only,
// omitting preflight resets and utility generation so Tailwind owns
// @layer base and @layer utilities with zero duplicate CSS.
func WithTailwindCompat(enabled bool) Option {
	return func(c *Compiler) {
		c.tailwindCompat = enabled
	}
}

// DetectTailwind reports whether dir appears to use Tailwind CSS v3 or v4.
func DetectTailwind(dir string) bool {
	for _, name := range []string{"tailwind.config.js", "tailwind.config.cjs", "tailwind.config.mjs", "tailwind.config.ts"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return true
		}
	}
	for _, cssPath := range []string{"public/app.css", "public/styles.css", "styles/app.css", "assets/app.css", "app.css"} {
		data, err := os.ReadFile(filepath.Join(dir, cssPath))
		if err == nil && strings.Contains(string(data), `@import "tailwindcss"`) {
			return true
		}
	}
	return false
}

// NewCompiler creates a new KrewireCSS compiler instance.
func NewCompiler(opts ...Option) *Compiler {
	c := &Compiler{
		tokens:     LightTheme,
		includeAll: false,
		prefix:     DefaultPrefix,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// CompileDir scans root for CSS class candidates and compiles only the CSS
// tokens, semantic components, and utility rules actually used.
func CompileDir(dir string, opts ...Option) (string, error) {
	classes, err := ScanDir(dir)
	if err != nil {
		return "", err
	}
	return NewCompiler(opts...).GenerateCSS(classes), nil
}

// GenerateCSS compiles on-demand CSS for the provided list of classes.
func (c *Compiler) GenerateCSS(classes []string) string {
	var sb strings.Builder

	// Cascade layer order so Tailwind CSS utilities override Krewire components cleanly.
	sb.WriteString("@layer base, components, utilities;\n")

	// 1. Base tokens & CSS custom properties
	sb.WriteString(c.renderTokens())
	sb.WriteString("\n")

	// 2. Base Resets (skipped in Tailwind compatibility mode)
	if !c.tailwindCompat {
		sb.WriteString("@layer base {\n")
		sb.WriteString(pairKuiSelectors(c.renderResets()))
		sb.WriteString("\n}\n")
	}

	// 3. Semantic Components
	usedMap := make(map[string]bool, len(classes))
	for _, cls := range classes {
		low := strings.ToLower(cls)
		usedMap[low] = true
		if c.prefix != "" && strings.HasPrefix(low, c.prefix) {
			usedMap[strings.TrimPrefix(low, c.prefix)] = true
		}
		if strings.HasPrefix(low, "kui-") {
			usedMap[strings.TrimPrefix(low, "kui-")] = true
		}
		if strings.HasPrefix(low, "kiw-") {
			usedMap[strings.TrimPrefix(low, "kiw-")] = true
		}
	}
	if c.includeAll {
		for _, comp := range SemanticComponents {
			usedMap[comp.Trigger] = true
		}
	}
	var compBuf strings.Builder
	semanticCSS := RenderSemanticCSS(usedMap)
	if semanticCSS != "" {
		compBuf.WriteString("/* --- Semantic Components --- */\n")
		compBuf.WriteString(pairKuiSelectors(semanticCSS))
	}
	if c.includeAll || hasAnyTrigger(usedMap, "layout", "docs-layout", "sidebar", "toc", "chapter", "crumbs", "pager", "learning-guide", "learning-progress", "overview-grid", "right-rail", "theme-toggle", "track-crumbs") {
		compBuf.WriteString("\n/* --- Unified Reader & Docs HUD Layout --- */\n")
		compBuf.WriteString(pairKuiSelectors(readerCSS))
		compBuf.WriteString("\n")
	}
	if c.includeAll || hasAnyTrigger(usedMap, "app-shell-v2", "app-body", "split-pane", "page-header", "auth-layout", "auth-card", "otp-group", "password-wrap", "command-backdrop", "command-dialog", "dropzone", "copy-btn", "data-table", "dl", "metric-grid", "log-viewer", "status-dot", "error-state", "toaster", "toast-item", "footer", "hero", "eyebrow") {
		compBuf.WriteString("\n/* --- Universal Framework Components --- */\n")
		compBuf.WriteString(frameworkCSS)
		compBuf.WriteString("\n")
	}
	if compBuf.Len() > 0 {
		sb.WriteString("@layer components {\n")
		sb.WriteString(compBuf.String())
		sb.WriteString("\n}\n")
	}

	// 4. Utility Classes (Purged / JIT On-Demand; skipped in Tailwind compatibility mode)
	if c.tailwindCompat {
		return sb.String()
	}
	baseRules := make([]*Rule, 0)
	mediaRules := make(map[string][]*Rule)
	seenSelectors := make(map[string]bool)

	for _, cls := range classes {
		rule, ok := ResolveUtilityWithPrefix(cls, c.prefix)
		if !ok {
			continue
		}
		if seenSelectors[rule.Selector] {
			continue
		}
		seenSelectors[rule.Selector] = true

		if rule.Media == "" {
			baseRules = append(baseRules, rule)
		} else {
			mediaRules[rule.Media] = append(mediaRules[rule.Media], rule)
		}
	}

	// Sort base rules deterministically
	sort.Slice(baseRules, func(i, j int) bool {
		return baseRules[i].Selector < baseRules[j].Selector
	})

	if len(baseRules) > 0 {
		sb.WriteString("@layer utilities {\n")
		sb.WriteString("/* --- Utility Classes (On-Demand) --- */\n")
		for _, r := range baseRules {
			sb.WriteString(fmt.Sprintf("%s { %s }\n", r.Selector, r.Declaration))
		}
		sb.WriteString("}\n\n")
	}

	// Render media queries in standard order
	mediaOrder := []string{
		"min-width: 640px",
		"min-width: 768px",
		"min-width: 1024px",
		"min-width: 1280px",
		"min-width: 1536px",
	}

	for _, m := range mediaOrder {
		rules, ok := mediaRules[m]
		if !ok || len(rules) == 0 {
			continue
		}
		sort.Slice(rules, func(i, j int) bool {
			return rules[i].Selector < rules[j].Selector
		})

		sb.WriteString(fmt.Sprintf("@media (%s) {\n", m))
		for _, r := range rules {
			sb.WriteString(fmt.Sprintf("  %s { %s }\n", r.Selector, r.Declaration))
		}
		sb.WriteString("}\n\n")
	}

	// 5. Animations & Keyframes
	sb.WriteString(c.renderAnimations())

	return sb.String()
}

// CompileDir scans all matching source files in root directory and compiles the purged CSS.
func (c *Compiler) CompileDir(root string) (string, error) {
	classes, err := ScanDir(root)
	if err != nil {
		return "", err
	}
	return c.GenerateCSS(classes), nil
}

// CompileSource scans a single source string and compiles the purged CSS.
func (c *Compiler) CompileSource(src string) string {
	classes := ScanSource(src)
	return c.GenerateCSS(classes)
}

func (c *Compiler) renderTokens() string {
	return `:root {
  --ui-font-sans: 'Inter', system-ui, -apple-system, BlinkMacSystemFont, 'Segoe UI', Roboto, Helvetica, Arial, sans-serif;
  --ui-font-display: 'Outfit', 'Inter', system-ui, sans-serif;
  --ui-font-mono: 'Fira Code', 'JetBrains Mono', ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;

  --ui-radius-xs: 4px;
  --ui-radius-sm: 6px;
  --ui-radius: 10px;
  --ui-radius-md: 12px;
  --ui-radius-lg: 14px;
  --ui-radius-xl: 18px;
  --radius: var(--ui-radius);
  --radius-sm: var(--ui-radius-sm);
  --radius-lg: var(--ui-radius-lg);

  --ui-duration-fast: 150ms;
  --ui-duration-normal: 220ms;
  --ui-ease-standard: cubic-bezier(0.16, 1, 0.3, 1);
  --ui-ease-in: cubic-bezier(0.4, 0, 1, 1);

  --shadow-sm: 0 1px 2px 0 rgba(11, 31, 59, 0.03);
  --shadow: 0 2px 6px -1px rgba(11, 31, 59, 0.04), 0 1px 2px -1px rgba(11, 31, 59, 0.03);
  --shadow-md: 0 6px 16px -4px rgba(11, 31, 59, 0.06), 0 2px 6px -2px rgba(11, 31, 59, 0.03);
  --shadow-lg: 0 12px 28px -6px rgba(11, 31, 59, 0.07), 0 4px 10px -4px rgba(11, 31, 59, 0.03);
  --shadow-xl: 0 20px 40px -8px rgba(11, 31, 59, 0.08), 0 8px 16px -6px rgba(11, 31, 59, 0.03);

  --ui-shadow-sm: var(--shadow-sm);
  --ui-shadow: var(--shadow);
  --ui-shadow-md: var(--shadow-md);
  --ui-shadow-lg: var(--shadow-lg);
  --ui-shadow-xl: var(--shadow-xl);

  --bg: #FAF8F4;
  --bg-2: #F2EDE4;
  --bg-3: #E8E2D5;
  --fg: #0B1F3B;
  --fg-muted: #57677d;
  --fg-subtle: #8fa2bc;
  --border: #e2ded4;
  --border-subtle: #ede9e0;
  --border-focus: #39D353;

  --primary: #39D353;
  --primary-content: #0B1F3B;
  --primary-hover: #2ecc50;
  --primary-subtle: rgba(57, 211, 83, 0.14);

  --secondary: #00D1C1;
  --secondary-content: #0B1F3B;
  --secondary-hover: #00b8aa;
  --secondary-subtle: rgba(0, 209, 193, 0.14);

  --accent: #FF3B2E;
  --accent-content: #ffffff;
  --accent-hover: #e0281b;
  --accent-subtle: rgba(255, 59, 46, 0.14);

  --success: #39D353;
  --info: #0284c7;
  --warning: #f59e0b;
  --error: #FF3B2E;

  --surface: #ffffff;
  --surface-muted: #F2EDE4;
  --surface-glass: rgba(255, 255, 255, 0.78);
  --border-glass: rgba(226, 222, 212, 0.75);
  --glass-blur: blur(12px);
  --accent-cyan: #00D1C1;
}

[data-theme="dark"],
html.dark,
.dark {
  --bg: #0B1F3B;
  --bg-2: #071527;
  --bg-3: #0f284a;
  --fg: #FAF8F4;
  --fg-muted: #9cb0cb;
  --fg-subtle: #657e9f;
  --border: #1c3a63;
  --border-subtle: #132c4d;
  --border-focus: #39D353;

  --primary: #39D353;
  --primary-content: #0B1F3B;
  --primary-hover: #5eed75;
  --primary-subtle: rgba(57, 211, 83, 0.18);

  --secondary: #00D1C1;
  --secondary-content: #0B1F3B;
  --secondary-hover: #33ddd0;
  --secondary-subtle: rgba(0, 209, 193, 0.18);

  --accent: #FF5C52;
  --accent-content: #ffffff;
  --accent-hover: #ff7870;
  --accent-subtle: rgba(255, 92, 82, 0.18);

  --success: #39D353;
  --info: #38bdf8;
  --warning: #fbbf24;
  --error: #f87171;

  --surface: #0f284a;
  --surface-muted: #071527;
  --surface-glass: rgba(17, 38, 70, 0.72);
  --border-glass: rgba(255, 255, 255, 0.08);
  --glass-blur: blur(14px);
}`
}

func (c *Compiler) renderResets() string {
	return `*, *::before, *::after {
  box-sizing: border-box;
}

:root {
  --kui-glow-primary: 0 0 24px rgba(57, 211, 83, 0.28);
  --kui-glow-secondary: 0 0 24px rgba(0, 209, 193, 0.24);
  --kui-glow-accent: 0 0 20px rgba(255, 59, 46, 0.22);
  --kui-hud-grid: rgba(11, 31, 59, 0.045);
}

html[data-theme="dark"],
.dark {
  --kui-glow-primary: 0 0 28px rgba(57, 211, 83, 0.36);
  --kui-glow-secondary: 0 0 28px rgba(0, 209, 193, 0.32);
  --kui-glow-accent: 0 0 24px rgba(255, 92, 82, 0.28);
  --kui-hud-grid: rgba(156, 176, 203, 0.055);
}

@keyframes kui-gradient-flow {
  0% { background-position: 0% 50%; }
  50% { background-position: 100% 50%; }
  100% { background-position: 0% 50%; }
}

@keyframes kui-pulse-ring {
  0% { box-shadow: 0 0 0 0 rgba(57, 211, 83, 0.55); }
  70% { box-shadow: 0 0 0 8px rgba(57, 211, 83, 0); }
  100% { box-shadow: 0 0 0 0 rgba(57, 211, 83, 0); }
}

body {
  margin: 0;
  position: relative;
  background-color: var(--bg);
  color: var(--fg);
  font-family: var(--ui-font-sans);
  line-height: 1.5;
  -webkit-font-smoothing: antialiased;
}

body::before {
  content: "";
  position: fixed;
  inset: 0;
  z-index: -2;
  pointer-events: none;
  background-image:
    linear-gradient(to right, var(--kui-hud-grid) 1px, transparent 1px),
    linear-gradient(to bottom, var(--kui-hud-grid) 1px, transparent 1px);
  background-size: 44px 44px;
  mask-image: radial-gradient(ellipse 85% 75% at 50% 8%, #000 35%, transparent 100%);
}

body::after {
  content: "";
  position: fixed;
  inset: 0;
  z-index: -1;
  pointer-events: none;
  background:
    radial-gradient(640px circle at 12% 6%, color-mix(in srgb, var(--primary, #39D353) 9%, transparent), transparent 65%),
    radial-gradient(680px circle at 88% 10%, color-mix(in srgb, var(--secondary, #00D1C1) 8%, transparent), transparent 65%);
}

header,
nav.navbar {
  backdrop-filter: blur(16px) saturate(160%);
  -webkit-backdrop-filter: blur(16px) saturate(160%);
  border-bottom: 1px solid color-mix(in srgb, var(--secondary, #00D1C1) 24%, var(--border-subtle, var(--border)));
  transition: box-shadow 220ms ease, border-color 220ms ease, background-color 220ms ease;
}

header[data-kui-scrolled="true"],
nav.navbar[data-kui-scrolled="true"] {
  border-bottom-color: color-mix(in srgb, var(--secondary, #00D1C1) 46%, transparent);
  box-shadow: 0 10px 30px rgba(2, 9, 20, 0.16);
}

.card,
.metric-card,
.stat-card {
  position: relative;
  overflow: hidden;
  backdrop-filter: blur(14px) saturate(160%);
  -webkit-backdrop-filter: blur(14px) saturate(160%);
  transform: perspective(900px) rotateX(var(--rx, 0deg)) rotateY(var(--ry, 0deg));
  transition: transform 220ms cubic-bezier(0.16, 1, 0.3, 1),
              border-color 200ms ease,
              box-shadow 220ms ease;
}

.card::before,
.metric-card::before,
.stat-card::before {
  content: "";
  position: absolute;
  inset: 0;
  pointer-events: none;
  opacity: 0;
  transition: opacity 220ms ease;
  background: radial-gradient(
    280px circle at var(--mx, 50%) var(--my, 50%),
    color-mix(in srgb, var(--secondary, #00D1C1) 16%, transparent),
    transparent 70%
  );
}

.card:hover,
.metric-card:hover,
.stat-card:hover {
  transform: perspective(900px) rotateX(var(--rx, 0deg)) rotateY(var(--ry, 0deg)) translateY(-2px);
  border-color: color-mix(in srgb, var(--secondary, #00D1C1) 52%, transparent);
  box-shadow: var(--kui-glow-secondary), var(--shadow-md);
}

.card:hover::before,
.metric-card:hover::before,
.stat-card:hover::before {
  opacity: 1;
}

.btn-primary,
.btn-secondary,
.btn-sso {
  position: relative;
  overflow: hidden;
  transform: translate(var(--mag-x, 0px), var(--mag-y, 0px));
}

.btn-primary::after,
.btn-secondary::after,
.btn-sso::after {
  content: "";
  position: absolute;
  top: 0;
  left: -120%;
  width: 60%;
  height: 100%;
  background: linear-gradient(90deg, transparent, rgba(255, 255, 255, 0.32), transparent);
  transform: skewX(-20deg);
  transition: left 480ms ease;
  pointer-events: none;
}

.btn-primary:hover::after,
.btn-secondary:hover::after,
.btn-sso:hover::after {
  left: 160%;
}

.btn[data-kui-pulse="1"] {
  box-shadow: 0 0 0 4px color-mix(in srgb, var(--primary, #39D353) 35%, transparent);
}

h1 span.kui-text-primary,
h1 span.text-primary {
  background: linear-gradient(120deg, var(--primary, #39D353), var(--secondary, #00D1C1), var(--primary, #39D353));
  background-size: 200% auto;
  -webkit-background-clip: text;
  background-clip: text;
  color: transparent;
  animation: kui-gradient-flow 7s ease infinite;
}

@media (prefers-reduced-motion: reduce) {
  *, *::before, *::after {
    animation-duration: 0.01ms !important;
    animation-iteration-count: 1 !important;
    transition-duration: 0.01ms !important;
    scroll-behavior: auto !important;
  }
}

a {
  color: inherit;
  text-decoration: none;
}

[kui-cloak], [data-kui-cloak] {
  display: none !important;
}

button, input, select, textarea {
  font-family: inherit;
  font-size: inherit;
  line-height: inherit;
  color: inherit;
  margin: 0;
}`
}

func (c *Compiler) renderAnimations() string {
	return `:root {
  --kui-duration-fast: 150ms;
  --kui-duration-normal: 200ms;
  --kui-duration-slow: 300ms;
  --kui-ease-standard: cubic-bezier(0.16, 1, 0.3, 1);
  --kui-ease-out: cubic-bezier(0, 0, 0.2, 1);
  --kui-ease-in: cubic-bezier(0.4, 0, 1, 1);
  --kui-ease-pop: var(--kui-ease-standard);
}

@keyframes kui-fade-in {
  from { opacity: 0; }
  to { opacity: 1; }
}

@keyframes kui-fade-out {
  from { opacity: 1; }
  to { opacity: 0; }
}

@keyframes kui-zoom-in {
  from { opacity: 0; transform: scale(0.97) translateY(4px); }
  to { opacity: 1; transform: scale(1) translateY(0); }
}

@keyframes kui-zoom-out {
  from { opacity: 1; transform: scale(1) translateY(0); }
  to { opacity: 0; transform: scale(0.97) translateY(4px); }
}

@keyframes kui-pop-in {
  from { opacity: 0; transform: scale(0.97) translateY(4px); }
  to { opacity: 1; transform: scale(1) translateY(0); }
}

@keyframes kui-pop-out {
  from { opacity: 1; transform: scale(1) translateY(0); }
  to { opacity: 0; transform: scale(0.97) translateY(4px); }
}

@keyframes kui-pulse {
  0%, 100% { opacity: 1; }
  50% { opacity: 0.5; }
}

@keyframes kui-spin {
  from { transform: rotate(0deg); }
  to { transform: rotate(360deg); }
}

.animate-in {
  animation-duration: var(--kui-duration-normal);
  animation-timing-function: var(--kui-ease-standard);
  animation-fill-mode: both;
}

.animate-out {
  animation-duration: var(--kui-duration-fast);
  animation-timing-function: var(--kui-ease-in);
  animation-fill-mode: both;
}

[data-state="open"] {
  display: block;
}

/* --- Scoped Enter / Leave & Scroll-Reveal Transitions --- */
.` + c.prefix + `enter,
.` + c.prefix + `leave {
  transition: opacity 0.28s cubic-bezier(0.16, 1, 0.3, 1), transform 0.28s cubic-bezier(0.16, 1, 0.3, 1);
}
.` + c.prefix + `enter-from,
.` + c.prefix + `leave-to {
  opacity: 0;
  transform: translateY(10px) scale(0.98);
}
.` + c.prefix + `enter-to,
.` + c.prefix + `leave-from {
  opacity: 1;
  transform: translateY(0) scale(1);
}

[data-` + c.prefix + `reveal],
[` + c.prefix + `reveal] {
  opacity: 0;
  transform: translateY(18px);
  transition: opacity 0.55s cubic-bezier(0.16, 1, 0.3, 1), transform 0.55s cubic-bezier(0.16, 1, 0.3, 1);
  will-change: opacity, transform;
}
[data-` + c.prefix + `reveal="fade-in"],
[` + c.prefix + `reveal="fade-in"] {
  transform: none;
}
[data-` + c.prefix + `reveal="zoom-in"],
[` + c.prefix + `reveal="zoom-in"] {
  transform: scale(0.96);
}
[data-` + c.prefix + `reveal="slide-left"],
[` + c.prefix + `reveal="slide-left"] {
  transform: translateX(-20px);
}
[data-` + c.prefix + `reveal="slide-right"],
[` + c.prefix + `reveal="slide-right"] {
  transform: translateX(20px);
}
.` + c.prefix + `reveal-in {
  opacity: 1 !important;
  transform: none !important;
}
.` + c.prefix + `reveal-out {
  opacity: 0;
  transform: translateY(12px);
}
@media (prefers-reduced-motion: reduce) {
  [data-` + c.prefix + `reveal],
  [` + c.prefix + `reveal] {
    opacity: 1 !important;
    transform: none !important;
    transition: none !important;
  }
}`
}

func hasAnyTrigger(used map[string]bool, keys ...string) bool {
	for _, k := range keys {
		if used[k] {
			return true
		}
	}
	return false
}
