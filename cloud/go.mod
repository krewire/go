module pkg.krewire.com/go/cloud

go 1.27.3

require (
	pkg.krewire.com/go/data v0.1.0
	pkg.krewire.com/go/security v0.1.0
	golang.org/x/crypto v0.58.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/kr/pretty v0.3.0 // indirect
	golang.org/x/net v0.62.0 // indirect
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c // indirect
)

replace (
	pkg.krewire.com/go/data => ../data
	pkg.krewire.com/go/security => ../security
)
