package styles

import (
	"fmt"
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
		sb.WriteString(applyPrefixSelectors(c.renderResets(), c.prefix))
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
		compBuf.WriteString(applyPrefixSelectors(semanticCSS, c.prefix))
	}
	if c.includeAll {
		compBuf.WriteString("\n/* --- Core Krewire Components & Reader Layout --- */\n")
		compBuf.WriteString(applyPrefixSelectors(baseCSS, c.prefix))
		compBuf.WriteString("\n")
	} else {
		if purgedBase := strings.TrimSpace(PurgeCSS(applyPrefixSelectors(baseCSS, c.prefix), usedMap)); purgedBase != "" {
			compBuf.WriteString("\n/* --- Core Krewire Components (Purged) --- */\n")
			compBuf.WriteString(purgedBase)
			compBuf.WriteString("\n")
		}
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
			rule, ok = ResolveJITUtility(cls, c.prefix)
		}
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
	return tokensCSS
}

func (c *Compiler) renderResets() string {
	return resetsCSS
}

func (c *Compiler) renderAnimations() string {
	css := applyPrefixSelectors(keyframesCSS, c.prefix)
	if c.prefix != "" {
		css = strings.ReplaceAll(css, "[data-reveal", "[data-"+c.prefix+"reveal")
		css = strings.ReplaceAll(css, "[reveal", "["+c.prefix+"reveal")
	}
	return css
}

func hasAnyTrigger(used map[string]bool, keys ...string) bool {
	for _, k := range keys {
		if used[k] {
			return true
		}
	}
	return false
}
