module pkg.krewire.com/go/web/server

go 1.27.3

require (
	github.com/chai2010/webp v1.4.0
	github.com/disintegration/imaging v1.6.2
	github.com/tdewolff/minify/v2 v2.24.19
	golang.org/x/net v0.62.0
	pkg.krewire.com/go/ui v0.1.0
)

replace (
	pkg.krewire.com/go/ui => ../../ui
)
