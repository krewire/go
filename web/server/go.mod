module go.krewire.com/web/server

go 1.27.3

require (
	github.com/chai2010/webp v1.4.0
	github.com/disintegration/imaging v1.6.2
	github.com/tdewolff/minify/v2 v2.24.19
	golang.org/x/net v0.62.0
	go.krewire.com/ui/components v0.0.0
	go.krewire.com/ui/core v0.0.0
	go.krewire.com/ui/kiw v0.0.0
	go.krewire.com/ui/node v0.0.0
	go.krewire.com/ui/ts v0.0.0
	go.krewire.com/ui/widget v0.0.0
)

replace (
	go.krewire.com/ui/components => ../../ui/components
	go.krewire.com/ui/core => ../../ui/core
	go.krewire.com/ui/kiw => ../../ui/kiw
	go.krewire.com/ui/node => ../../ui/node
	go.krewire.com/ui/ts => ../../ui/ts
	go.krewire.com/ui/widget => ../../ui/widget
)
