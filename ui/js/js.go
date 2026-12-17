// Package js provides KrewireJS, a scoped, zero-dependency, tree-shakeable
// interactive JavaScript runtime for Krewire UI and any web project.
package js

import _ "embed"

//go:generate sh -c "cd ../../../ts && npm run build && cp ui/runtime/dist/index.js ../go/ui/js/embedded/runtime.js"

//go:embed embedded/runtime.js
var embeddedTSRuntime string

// EmbeddedTSRuntime returns the compiled @krewire/ui-runtime TypeScript module.
func EmbeddedTSRuntime() string {
	return embeddedTSRuntime
}

// DefaultPrefix is the default scoped prefix used for KrewireJS data attributes
// and storage keys (e.g. data-kui-toggle, data-kui-modal, kui-theme).
const DefaultPrefix = "kui-"

// Runtime returns the complete standalone KrewireJS runtime containing all
// interactive behaviors using the default "kui-" scope prefix.
// Any web project (plain HTML, Go, Node, Python, etc.) can embed or serve this
// script directly without any build step.
func Runtime(opts ...Option) string {
	allOpts := append([]Option{WithAllBehaviors(true)}, opts...)
	return NewCompiler(allOpts...).GenerateJS(nil)
}

// Compile scans source text and returns a minimal, tree-shaken KrewireJS
// runtime containing only the behaviors referenced in src.
func Compile(src string, opts ...Option) string {
	return NewCompiler(opts...).CompileSource(src)
}

// CompileTokens generates a minimal, tree-shaken KrewireJS runtime for an
// explicit list of behavior or component tokens.
func CompileTokens(tokens []string, opts ...Option) string {
	return NewCompiler(opts...).GenerateJS(tokens)
}

// CompileDir scans dir for interactive behavior tokens and directives and
// returns a minimal, tree-shaken KrewireJS runtime using the scoped prefix.
func CompileDir(dir string, opts ...Option) (string, error) {
	tokens, err := ScanDir(dir)
	if err != nil {
		return "", err
	}
	return NewCompiler(opts...).GenerateJS(tokens), nil
}
