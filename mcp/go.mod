module pkg.krewire.com/go/mcp

go 1.27.3

require pkg.krewire.com/go/security v0.1.0

require (
	pkg.krewire.com/go/core v0.1.0 // indirect
	pkg.krewire.com/go/data v0.1.0 // indirect
)

replace (
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/data => ../data
	pkg.krewire.com/go/security => ../security
	pkg.krewire.com/go/testing => ../testing
	pkg.krewire.com/go/ui => ../ui
)
