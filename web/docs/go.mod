module go.krewire.com/web/docs

go 1.27.3

require (
	go.krewire.com/ui/styles v0.0.0
	go.krewire.com/ui/ts v0.0.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/kr/pretty v0.3.0 // indirect
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c // indirect
)

replace (
	go.krewire.com/ui/styles => ../../ui/styles
	go.krewire.com/ui/ts => ../../ui/ts
)
