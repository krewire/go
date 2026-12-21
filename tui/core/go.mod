module pkg.krewire.com/go/tui/core

go 1.27.3

require (
	pkg.krewire.com/go/core/errors v0.1.0
	pkg.krewire.com/go/tui/term v0.1.0
)

replace (
	pkg.krewire.com/go/core/errors => ../../core/errors
	pkg.krewire.com/go/tui/term => ../term
)
