module github.com/krewire/krewire/cloud

go 1.27.3

require (
	github.com/krewire/hub/sqlite v0.0.0
	github.com/krewire/krewire/auth v0.0.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/kr/pretty v0.3.0 // indirect
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c // indirect
)

replace (
	github.com/krewire/hub/sqlite => ../../hub/sqlite
	github.com/krewire/krewire/auth => ../auth
)
