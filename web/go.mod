module pkg.krewire.com/go/web

go 1.27.3

require (
	github.com/chai2010/webp v1.4.0
	github.com/tdewolff/minify/v2 v2.24.19
	golang.org/x/image v0.49.0
	golang.org/x/net v0.65.0
	gopkg.in/yaml.v3 v3.0.1
	pkg.krewire.com/go/async v0.1.0
	pkg.krewire.com/go/config v0.1.0
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/data v0.1.0
	pkg.krewire.com/go/runtime v0.1.0
	pkg.krewire.com/go/security v0.1.0
	pkg.krewire.com/go/testing v0.1.0
	github.com/krewire/ui/css v0.1.0
	github.com/krewire/ui/kiw v0.1.0
	github.com/krewire/ui/ts v0.1.0
	github.com/krewire/ui/web v0.1.0
)

require (
	github.com/kr/text v0.2.0 // indirect
	github.com/rogpeppe/go-internal v1.6.1 // indirect
	github.com/tdewolff/parse/v2 v2.8.16 // indirect
)

replace (
	pkg.krewire.com/go/async => ../async
	pkg.krewire.com/go/config => ../config
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/data => ../data
	pkg.krewire.com/go/runtime => ../runtime
	pkg.krewire.com/go/security => ../security
	pkg.krewire.com/go/testing => ../testing
	github.com/krewire/ui/css => ../../ui/css
	github.com/krewire/ui/kiw => ../../ui/kiw
	github.com/krewire/ui/ts => ../../ui/ts
	github.com/krewire/ui/web => ../../ui/web
)
