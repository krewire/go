module pkg.krewire.com/go/runtime

go 1.27.3

require (
	golang.org/x/net v0.65.0
	gopkg.in/yaml.v3 v3.0.1
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/testing v0.1.0
	pkg.krewire.com/go/ui v0.1.0
)

replace (
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/testing => ../testing
	pkg.krewire.com/go/ui => ../ui
)
