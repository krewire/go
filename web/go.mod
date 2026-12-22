module pkg.krewire.com/go/web

go 1.27.3

require (
	github.com/chai2010/webp v1.4.0
	github.com/disintegration/imaging v1.6.2
	github.com/tdewolff/minify/v2 v2.24.19
	golang.org/x/net v0.62.0
	gopkg.in/yaml.v3 v3.0.1
	pkg.krewire.com/go/async v0.0.0-00010101000000-000000000000
	pkg.krewire.com/go/cloud v0.0.0-00010101000000-000000000000
	pkg.krewire.com/go/core v0.1.0
	pkg.krewire.com/go/data v0.1.0
	pkg.krewire.com/go/runtime v0.0.0-00010101000000-000000000000
	pkg.krewire.com/go/security v0.1.0
	pkg.krewire.com/go/testing v0.0.0-00010101000000-000000000000
	pkg.krewire.com/go/ui v0.1.0
)

require (
	github.com/kr/text v0.2.0 // indirect
	github.com/rogpeppe/go-internal v1.6.1 // indirect
	github.com/tdewolff/parse/v2 v2.8.16 // indirect
	golang.org/x/image v0.0.0-20211028202545-6944b10bf410 // indirect
)

// Sibling modules of this repository resolve to their checkout, so the module
// builds and vets without go.work (e.g. web/server/cookie.go imports
// pkg.krewire.com/go/security/crypto; krewire/go#856).
replace (
	pkg.krewire.com/go/async => ../async
	pkg.krewire.com/go/cloud => ../cloud
	pkg.krewire.com/go/core => ../core
	pkg.krewire.com/go/data => ../data
	pkg.krewire.com/go/runtime => ../runtime
	pkg.krewire.com/go/security => ../security
	pkg.krewire.com/go/testing => ../testing
	pkg.krewire.com/go/ui => ../ui
)
