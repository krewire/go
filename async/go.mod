module pkg.krewire.com/go/async

go 1.27.3

require (
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/data v0.1.0
	pkg.krewire.com/go/messaging v0.1.0
)

replace (
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/data => ../data
	pkg.krewire.com/go/messaging => ../messaging
)
