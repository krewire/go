module pkg.krewire.com/go/runtime

go 1.27.3

require (
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/kiw v0.1.0
	pkg.krewire.com/go/testing v0.1.0
)

replace (
	github.com/krewire/ui/css => ../../ui/css
	github.com/krewire/ui/ts => ../../ui/ts
	github.com/krewire/ui/web => ../../ui/web
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/kiw => ../kiw
	pkg.krewire.com/go/testing => ../testing
)
