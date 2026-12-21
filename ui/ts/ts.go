// Package ts provides KrewireTS, a scoped, zero-dependency, tree-shakeable
// interactive TypeScript/browser runtime compiler for Krewire UI and any web project.
package ts

import (
	_ "embed"
	"strings"
)

//go:generate sh -c "rm -rf embedded && mkdir -p embedded/effects embedded/reactive/directives embedded/behaviors && cp ../../../ts/ui/src/runtime.ts embedded/runtime.ts && cp ../../../ts/ui/src/effects.ts embedded/effects.ts && cp ../../../ts/ui/src/effects/*.ts embedded/effects/ && cp ../../../ts/ui/browser/reactive/core.ts embedded/reactive/core.ts && cp ../../../ts/ui/browser/reactive/directives/*.ts embedded/reactive/directives/ && cp ../../../ts/ui/browser/behaviors/*.ts embedded/behaviors/"

//go:embed embedded/runtime.ts
var embeddedTSRuntime string

//go:embed embedded/effects/metrics.ts
var embeddedTSEffectsMetrics string

//go:embed embedded/effects/pointer.ts
var embeddedTSEffectsPointer string

//go:embed embedded/effects/navbar.ts
var embeddedTSEffectsNavbar string

//go:embed embedded/effects/counters.ts
var embeddedTSEffectsCounters string

//go:embed embedded/effects/preloader.ts
var embeddedTSEffectsPreloader string

//go:embed embedded/effects.ts
var embeddedTSEffectsBarrel string

// embeddedTSEffectsModules lists the modular effects TypeScript sources in dependency order.
var embeddedTSEffectsModules = []string{
	embeddedTSEffectsMetrics,
	embeddedTSEffectsPointer,
	embeddedTSEffectsNavbar,
	embeddedTSEffectsCounters,
	embeddedTSEffectsPreloader,
	embeddedTSEffectsBarrel,
}

// EmbeddedTSRuntime returns the synced @krewire/ui/runtime TypeScript source.
func EmbeddedTSRuntime() string {
	return embeddedTSRuntime
}

// EmbeddedTSEffects returns the concatenated @krewire/ui/runtime interactive visual effects TypeScript sources.
func EmbeddedTSEffects() string {
	return strings.Join(embeddedTSEffectsModules, "\n")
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
