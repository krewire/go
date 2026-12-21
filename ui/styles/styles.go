package styles

import (
	_ "embed"
	"strings"
)

//go:embed src/tokens.css
var tokensCSS string

//go:embed src/base.css
var baseResetCSS string

//go:embed src/layout.css
var layoutCSS string

//go:embed src/utilities.css
var utilitiesCSS string

//go:embed src/components.css
var componentsCSS string

//go:embed src/animations.css
var animationsCSS string

//go:embed src/effects.css
var effectsCSS string

//go:embed src/shell.css
var shellCSS string

//go:embed src/reader.css
var readerCSS string

//go:embed src/resets.css
var resetsCSS string

//go:embed src/keyframes.css
var keyframesCSS string

// baseCSS concatenates all modular CSS source files in deterministic cascade order.
var baseCSS = strings.Join([]string{
	tokensCSS,
	baseResetCSS,
	layoutCSS,
	utilitiesCSS,
	componentsCSS,
	animationsCSS,
	effectsCSS,
	shellCSS,
	readerCSS,
}, "\n")

// CSS contains the canonical Krewire unified stylesheet bundle wrapped in CSS
// Cascade Layers (@layer base, components, utilities;) so Tailwind CSS v3/v4
// utilities override Krewire components automatically without !important.
var CSS = "@layer base, components, utilities;\n@layer components {\n" +
	pairKuiSelectors(baseCSS) +
	"\n}\n"

// Compile processes a directory and generates a tree-shaken, purged KrewireCSS stylesheet.
func Compile(root string, opts ...Option) (string, error) {
	c := NewCompiler(opts...)
	return c.CompileDir(root)
}

// CompileClasses generates a tree-shaken KrewireCSS stylesheet for explicit classes.
func CompileClasses(classes []string, opts ...Option) string {
	c := NewCompiler(opts...)
	return c.GenerateCSS(classes)
}
