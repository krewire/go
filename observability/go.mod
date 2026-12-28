module pkg.krewire.com/go/observability

go 1.27.3

require (
	pkg.krewire.com/go/async v0.1.0
	pkg.krewire.com/go/core v0.1.0
)

require pkg.krewire.com/go/data v0.1.0 // indirect

replace (
	pkg.krewire.com/go/async => ../async
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/data => ../data
	pkg.krewire.com/go/testing => ../testing
)
