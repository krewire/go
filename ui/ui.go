// Package ui provides a unified entry point for Krewire UI: .kiw template
// parsing, JIT CSS compilation, and the TypeScript behavior runtime.
package ui

import (
	"pkg.krewire.com/go/ui/kiw"
	"pkg.krewire.com/go/ui/styles"
	"pkg.krewire.com/go/ui/ts"
)

// .kiw template parser & diagnostics.
type Diagnostic = kiw.Diagnostic

var (
	ParseKiw        = kiw.ParseKiw
	DesugarTemplate = kiw.DesugarTemplate
)

// JIT CSS compiler.
type (
	StyleCompiler = styles.Compiler
	StyleOption   = styles.Option
)

var (
	NewStyleCompiler = styles.NewCompiler
	CompileCSS       = styles.CompileDir
	PurgeCSS         = styles.PurgeCSS
)

// TypeScript runtime compiler.
type (
	TSCompiler = ts.Compiler
	TSOption   = ts.Option
)

var (
	NewTSCompiler = ts.NewCompiler
	CompileTS     = ts.CompileDir
	TranspileTS   = ts.Transpile
)
