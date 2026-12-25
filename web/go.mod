module pkg.krewire.com/go/web

go 1.27.3

require (
	github.com/chai2010/webp v1.4.0
	github.com/disintegration/imaging v1.6.2
	github.com/kr/pretty v0.3.0
	github.com/tdewolff/minify/v2 v2.24.19
	golang.org/x/net v0.62.0
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c
	gopkg.in/yaml.v3 v3.0.1
	pkg.krewire.com/go/config v0.1.0
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/ui v0.1.0
)

replace (
	pkg.krewire.com/go/config => ../config
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/ui => ../ui
)
