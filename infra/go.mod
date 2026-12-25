module pkg.krewire.com/go/infra

go 1.27.3

require (
	gopkg.in/yaml.v3 v3.0.1
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/security v0.1.0
)

replace (
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/security => ../security
)
