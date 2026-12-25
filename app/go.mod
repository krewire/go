module pkg.krewire.com/go/app

go 1.27.3

require (
	pkg.krewire.com/go/config v0.1.0
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/data v0.1.0
	pkg.krewire.com/go/devtools v0.1.0
	pkg.krewire.com/go/messaging v0.1.0
	pkg.krewire.com/go/observability v0.1.0
	pkg.krewire.com/go/security v0.1.0
	pkg.krewire.com/go/tui v0.1.0
	pkg.krewire.com/go/ui v0.1.0
	pkg.krewire.com/go/web v0.1.0
)

replace (
	pkg.krewire.com/go/config => ../config
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/data => ../data
	pkg.krewire.com/go/devtools => ../devtools
	pkg.krewire.com/go/messaging => ../messaging
	pkg.krewire.com/go/observability => ../observability
	pkg.krewire.com/go/security => ../security
	pkg.krewire.com/go/tui => ../tui
	pkg.krewire.com/go/ui => ../ui
	pkg.krewire.com/go/web => ../web
)
