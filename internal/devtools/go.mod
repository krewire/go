module pkg.krewire.com/go/internal/devtools

go 1.27.3

require (
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/security v0.1.0
	pkg.krewire.com/go/web v0.1.0
)

require (
	github.com/krewire/ui/css v0.1.0 // indirect
	github.com/krewire/ui/ts v0.1.0 // indirect
	github.com/krewire/ui/web v0.1.0 // indirect
	pkg.krewire.com/go/data v0.1.0 // indirect
	pkg.krewire.com/go/kiw v0.1.0 // indirect
	pkg.krewire.com/go/runtime v0.1.0 // indirect
)

replace (
	github.com/krewire/ui/css => ../../../ui/css
	github.com/krewire/ui/ts => ../../../ui/ts
	github.com/krewire/ui/web => ../../../ui/web
	pkg.krewire.com/go/async => ../../async
	pkg.krewire.com/go/config => ../../config
	pkg.krewire.com/go/core => ../../core
	pkg.krewire.com/go/data => ../../data
	pkg.krewire.com/go/kiw => ../../kiw
	pkg.krewire.com/go/runtime => ../../runtime
	pkg.krewire.com/go/security => ../../security
	pkg.krewire.com/go/testing => ../../testing
	pkg.krewire.com/go/web => ../../web
)
