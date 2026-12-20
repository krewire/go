package styles

import (
	_ "embed"
)

//go:embed krewire.css
var baseCSS string

//go:embed reader.css
var readerCSS string

//go:embed framework.css
var frameworkCSS string

// CSS contains the canonical Krewire unified stylesheet bundle wrapped in CSS
// Cascade Layers (@layer base, components, utilities;) so Tailwind CSS v3/v4
// utilities override Krewire components automatically without !important.
var CSS = "@layer base, components, utilities;\n@layer components {\n" +
	pairKuiSelectors(baseCSS) + "\n" +
	pairKuiSelectors(readerCSS) + "\n" +
	frameworkCSS +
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
