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

// CSS contains the canonical Krewire unified stylesheet bundle with design tokens,
// CSS variables, base resets, atomic controls, reader/docs layout, universal
// framework components, and futuristic HUD primitives. Every semantic and reader
// class resolves under its canonical `kui-*` prefix (with deprecated aliases).
var CSS = pairKuiSelectors(baseCSS) + "\n" + pairKuiSelectors(readerCSS) + "\n" + frameworkCSS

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
