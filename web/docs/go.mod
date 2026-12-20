module pkg.krewire.com/go/web/docs

go 1.27.3

require (
	pkg.krewire.com/go/ui/styles v0.1.0
	pkg.krewire.com/go/ui/ts v0.1.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/kr/pretty v0.3.0 // indirect
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c // indirect
)

replace (
	pkg.krewire.com/go/ui/styles => ../../../ui/styles
	pkg.krewire.com/go/ui/ts => ../../../ui/ts
)
