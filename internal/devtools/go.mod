module pkg.krewire.com/go/internal/devtools

go 1.27.3

require (
	gopkg.in/yaml.v3 v3.0.1
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/security v0.1.0
	pkg.krewire.com/go/web v0.1.0
)

require (
	github.com/chai2010/webp v1.4.0 // indirect
	github.com/kr/pretty v0.1.0 // indirect
	github.com/tdewolff/minify/v2 v2.24.19 // indirect
	github.com/tdewolff/parse/v2 v2.8.16 // indirect
	golang.org/x/image v0.49.0 // indirect
	golang.org/x/net v0.65.0 // indirect
	gopkg.in/check.v1 v1.0.0-20180628173108-788fd7840127 // indirect
	pkg.krewire.com/go/data v0.1.0 // indirect
	pkg.krewire.com/go/runtime v0.1.0 // indirect
	github.com/krewire/ui/css v0.1.0 // indirect
	github.com/krewire/ui/kiw v0.1.0 // indirect
	github.com/krewire/ui/ts v0.1.0 // indirect
	github.com/krewire/ui/web v0.1.0 // indirect
)

replace (
	pkg.krewire.com/go/async => ../../async
	pkg.krewire.com/go/config => ../../config
	pkg.krewire.com/go/core => ../../core
	pkg.krewire.com/go/data => ../../data
	pkg.krewire.com/go/runtime => ../../runtime
	pkg.krewire.com/go/security => ../../security
	pkg.krewire.com/go/testing => ../../testing
	github.com/krewire/ui/css => ../../../ui/css
	github.com/krewire/ui/kiw => ../../../ui/kiw
	github.com/krewire/ui/ts => ../../../ui/ts
	github.com/krewire/ui/web => ../../../ui/web
	pkg.krewire.com/go/web => ../../web
)
