module go.krewire.com/cloud

go 1.27.3

require (
	go.krewire.com/data/sqlite v0.0.0
	go.krewire.com/security/auth v0.0.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	github.com/kr/pretty v0.3.0 // indirect
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c // indirect
)

replace (
	go.krewire.com/data/sqlite => ../data/sqlite
	go.krewire.com/security/auth => ../security/auth
)
