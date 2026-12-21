// Package ts provides KrewireTS, a scoped, zero-dependency, tree-shakeable
// interactive TypeScript/browser runtime compiler for Krewire UI and any web project.
package ts

import _ "embed"

//go:generate sh -c "cd ../../../ts && npm run build && cp ui/runtime/dist/index.js ../go/ui/ts/embedded/runtime.js && cp ui/runtime/dist/effects.js ../go/ui/ts/embedded/effects.js"

//go:embed embedded/runtime.js
var embeddedTSRuntime string

//go:embed embedded/effects.js
var embeddedTSEffects string

// EmbeddedTSRuntime returns the compiled @krewire/ui-runtime TypeScript module.
func EmbeddedTSRuntime() string {
	return embeddedTSRuntime
}

// EmbeddedTSEffects returns the compiled @krewire/ui-runtime interactive visual effects module.
func EmbeddedTSEffects() string {
	return embeddedTSEffects
}

// DefaultPrefix is the default scoped prefix used for KrewireTS data attributes
// and storage keys (e.g. data-kui-toggle, data-kui-modal, kui-theme).
const DefaultPrefix = "kui-"

// Runtime returns the complete standalone KrewireTS runtime containing all
// interactive behaviors using the default "kui-" scope prefix.
// Any web project (plain HTML, Go, Node, Python, etc.) can embed or serve this
// script directly without any build step.
func Runtime(opts ...Option) string {
	allOpts := append([]Option{WithAllBehaviors(true)}, opts...)
	return NewCompiler(allOpts...).GenerateJS(nil)
}

// Compile scans source text and returns a minimal, tree-shaken KrewireTS
// runtime containing only the behaviors referenced in src.
func Compile(src string, opts ...Option) string {
	return NewCompiler(opts...).CompileSource(src)
}

// CompileTokens generates a minimal, tree-shaken KrewireTS runtime for an
// explicit list of behavior or component tokens.
func CompileTokens(tokens []string, opts ...Option) string {
	return NewCompiler(opts...).GenerateJS(tokens)
}

// CompileDir scans dir for interactive behavior tokens and directives and
// returns a minimal, tree-shaken KrewireTS runtime using the scoped prefix.
func CompileDir(dir string, opts ...Option) (string, error) {
	tokens, err := ScanDir(dir)
	if err != nil {
		return "", err
	}
	return NewCompiler(opts...).GenerateJS(tokens), nil
}
