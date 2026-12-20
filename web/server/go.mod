module pkg.krewire.com/go/web/server

go 1.27.3

require (
	github.com/chai2010/webp v1.4.0
	github.com/disintegration/imaging v1.6.2
	github.com/tdewolff/minify/v2 v2.24.19
	golang.org/x/net v0.62.0
	pkg.krewire.com/go/ui/components v0.1.0
	pkg.krewire.com/go/ui/core v0.1.0
	pkg.krewire.com/go/ui/kiw v0.1.0
	pkg.krewire.com/go/ui/node v0.1.0
	pkg.krewire.com/go/ui/ts v0.1.0
	pkg.krewire.com/go/ui/widget v0.1.0
)

replace (
	pkg.krewire.com/go/ui/components => ../../../ui/components
	pkg.krewire.com/go/ui/core => ../../../ui/core
	pkg.krewire.com/go/ui/kiw => ../../../ui/kiw
	pkg.krewire.com/go/ui/node => ../../../ui/node
	pkg.krewire.com/go/ui/ts => ../../../ui/ts
	pkg.krewire.com/go/ui/widget => ../../../ui/widget
)
