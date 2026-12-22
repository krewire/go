package ts

import (
	"fmt"
	"sort"
	"strings"
)

func stripESModuleSyntax(src string) string {
	var out []string
	inImport := false
	for _, line := range strings.Split(src, "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "//# sourceMappingURL=") {
			continue
		}
		if inImport {
			if strings.Contains(trimmed, ";") {
				inImport = false
			}
			continue
		}
		if strings.HasPrefix(trimmed, "import ") {
			if !strings.Contains(trimmed, ";") {
				inImport = true
			}
			continue
		}
		if strings.HasPrefix(trimmed, "export {") || strings.HasPrefix(trimmed, "export type ") {
			if !strings.Contains(trimmed, ";") {
				inImport = true
			}
			continue
		}
		line = strings.Replace(line, "export function ", "function ", 1)
		line = strings.Replace(line, "export const ", "const ", 1)
		line = strings.Replace(line, "export let ", "let ", 1)
		line = strings.Replace(line, "export var ", "var ", 1)
		out = append(out, line)
	}
	return strings.TrimSpace(strings.Join(out, "\n"))
}

func tsEffectsInline() string {
	var parts []string
	for _, mod := range embeddedTSEffectsModules {
		if cleaned := stripESModuleSyntax(mod); cleaned != "" {
			if transpiled := strings.TrimSpace(Transpile(cleaned)); transpiled != "" {
				parts = append(parts, transpiled)
			}
		}
	}
	return strings.Join(parts, "\n")
}

// Option configures a KrewireTS Compiler.
type Option func(*Compiler)

// WithPrefix sets the scoped directive/attribute prefix (e.g. "kui-" or "acme-").
// Defaults to DefaultPrefix ("kui-").
func WithPrefix(prefix string) Option {
	return func(c *Compiler) {
		if prefix != "" {
			c.prefix = prefix
		}
	}
}

// WithAllBehaviors includes every KrewireTS reactive directive and UI behavior
// regardless of scan results.
func WithAllBehaviors(all bool) Option {
	return func(c *Compiler) {
		c.includeAll = all
	}
}

// Compiler generates scoped, tree-shaken browser runtime code with
// TypeScript-backed visual effects, reactive directives, and declarative UI behaviors.
type Compiler struct {
	prefix     string
	includeAll bool
}

// NewCompiler constructs a KrewireTS compiler with optional configuration.
func NewCompiler(opts ...Option) *Compiler {
	c := &Compiler{prefix: DefaultPrefix}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

// GenerateJS compiles a scoped, tree-shaken vanilla JS runtime for the given
// tokens (e.g. "kui-data", "kui-show", "kui-on", "kui-toggle", etc.).
func (c *Compiler) GenerateJS(usedTokens []string) string {
	used := make(map[string]bool, len(usedTokens))
	for _, tok := range usedTokens {
		norm := strings.TrimPrefix(tok, c.prefix)
		used[tok] = true
		used[norm] = true
	}

	var activeDirectives []directiveSpec
	for _, spec := range directiveRegistry {
		if c.includeAll {
			activeDirectives = append(activeDirectives, spec)
			continue
		}
		for _, trig := range spec.triggers {
			if used[trig] || used[c.prefix+trig] {
				activeDirectives = append(activeDirectives, spec)
				break
			}
		}
	}

	includeReactive := c.includeAll || len(activeDirectives) > 0 || used["data"] || used[c.prefix+"data"] || used["init"] || used["ref"] || used["cloak"]

	var activeBehaviors []behaviorSpec
	for _, spec := range behaviorRegistry {
		if c.includeAll {
			activeBehaviors = append(activeBehaviors, spec)
			continue
		}
		for _, trig := range spec.triggers {
			if used[trig] || used[c.prefix+trig] {
				activeBehaviors = append(activeBehaviors, spec)
				break
			}
		}
	}

	var sb strings.Builder
	sb.WriteString("/* KrewireTS Scoped Reactive & FX Runtime (powered by @krewire/ui/runtime) */\n")
	sb.WriteString("(function (root) {\n")
	sb.WriteString("  'use strict';\n")
	sb.WriteString(fmt.Sprintf("  var P = %q;\n", c.prefix))
	sb.WriteString("  var behaviors = {};\n")
	sb.WriteString("  var directives = [];\n")
	sb.WriteString("  var api = { prefix: P, version: '1.1.0' };\n")
	sb.WriteString("  function qsa(scope, sel) { return Array.prototype.slice.call((scope || root.document).querySelectorAll(sel)); }\n")
	sb.WriteString("  function bound(el, key) {\n")
	sb.WriteString("    var attr = 'data-' + P + 'bound-' + key;\n")
	sb.WriteString("    if (el.hasAttribute(attr)) return true;\n")
	sb.WriteString("    el.setAttribute(attr, '1');\n")
	sb.WriteString("    return false;\n")
	sb.WriteString("  }\n")

	if includeReactive {
		sb.WriteString(reactiveCoreTS)
		sb.WriteString("\n  function applyDirectives(el, scope) {\n")
		sb.WriteString("    for (var i = 0; i < directives.length; i++) directives[i](el, scope);\n")
		sb.WriteString("  }\n\n")
		for _, d := range activeDirectives {
			sb.WriteString(fmt.Sprintf("  /* --- directive: %s --- */\n", d.name))
			sb.WriteString(d.body)
			sb.WriteString("\n\n")
		}
	}

	for _, spec := range activeBehaviors {
		sb.WriteString(fmt.Sprintf("  /* --- behavior: %s --- */\n", spec.name))
		sb.WriteString(spec.body)
		sb.WriteString("\n\n")
	}

	names := make([]string, len(activeBehaviors))
	for i, s := range activeBehaviors {
		names[i] = s.name
	}
	sort.Strings(names)

	if c.includeAll {
		if fx := tsEffectsInline(); fx != "" {
			sb.WriteString("  /* --- visual effects (@krewire/ui/runtime) --- */\n")
			sb.WriteString(fx)
			sb.WriteString("\n\n")
		}
	}

	sb.WriteString("  api.init = function (scope) {\n")
	sb.WriteString("    var target = scope || root.document;\n")
	if includeReactive {
		sb.WriteString("    qsa(target, '[' + P + 'data], [data-' + P + 'data]').forEach(initReactiveScope);\n")
	}
	for _, name := range names {
		sb.WriteString(fmt.Sprintf("    if (behaviors[%q]) behaviors[%q](target);\n", name, name))
	}
	sb.WriteString("  };\n\n")

	sb.WriteString("  function boot() {\n")
	sb.WriteString("    api.init(root.document);\n")
	sb.WriteString("    if (root.MutationObserver && root.document.body && !root.__kuiObserver) {\n")
	sb.WriteString("      root.__kuiObserver = true;\n")
	sb.WriteString("      new root.MutationObserver(function (muts) {\n")
	sb.WriteString("        muts.forEach(function (m) {\n")
	sb.WriteString("          m.addedNodes.forEach(function (n) {\n")
	sb.WriteString("            if (n.nodeType === 1) api.init(n.parentNode || root.document);\n")
	sb.WriteString("          });\n")
	sb.WriteString("        });\n")
	sb.WriteString("      }).observe(root.document.body, { childList: true, subtree: true });\n")
	sb.WriteString("    }\n")
	sb.WriteString("  }\n\n")

	sb.WriteString("  root.KrewireUI = Object.assign(root.KrewireUI || {}, api);\n")
	if c.prefix == DefaultPrefix {
		sb.WriteString("  root.kui = root.KrewireUI;\n")
	}
	sb.WriteString("  if (root.document.readyState === 'loading') {\n")
	sb.WriteString("    root.document.addEventListener('DOMContentLoaded', boot);\n")
	sb.WriteString("  } else {\n")
	sb.WriteString("    boot();\n")
	sb.WriteString("  }\n")
	sb.WriteString("})(typeof window !== 'undefined' ? window : globalThis);\n")

	return sb.String()
}

// CompileSource scans src and compiles a tree-shaken KrewireTS runtime.
func (c *Compiler) CompileSource(src string) string {
	return c.GenerateJS(ScanSource(src))
}

// CompileDir scans root and compiles a tree-shaken KrewireTS runtime.
func (c *Compiler) CompileDir(root string) (string, error) {
	tokens, err := ScanDir(root)
	if err != nil {
		return "", err
	}
	return c.GenerateJS(tokens), nil
}
