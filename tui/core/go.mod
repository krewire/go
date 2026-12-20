module go.krewire.com/tui/core

go 1.27.3

require (
	go.krewire.com/core/errors v0.1.0
	go.krewire.com/tui/term v0.1.0
)

replace (
	go.krewire.com/core/errors => ../../core/errors
	go.krewire.com/tui/term => ../term
)
