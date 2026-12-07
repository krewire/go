module github.com/krewire/services/cloud/controlplane

go 1.27.3

require (
	github.com/krewire/hub/sqlite v0.0.0
)

replace github.com/krewire/hub/sqlite => ../../../hub/sqlite
