module github.com/krewire/services/cloud/server

go 1.27.3

require (
	github.com/krewire/services/cloud/api v0.0.0
	github.com/krewire/services/cloud/billing v0.0.0
	github.com/krewire/services/cloud/controlplane v0.0.0
	github.com/krewire/services/cloud/gateway v0.0.0
	github.com/krewire/services/cloud/runner v0.0.0
	github.com/krewire/services/cloud/supervisor v0.0.0
	github.com/krewire/services/cloud/version v0.0.0
	github.com/krewire/krewire/router v0.2.0
)

replace (
	github.com/krewire/services/cloud/api => ../api
	github.com/krewire/services/cloud/billing => ../billing
	github.com/krewire/services/cloud/controlplane => ../controlplane
	github.com/krewire/services/cloud/gateway => ../gateway
	github.com/krewire/services/cloud/runner => ../runner
	github.com/krewire/services/cloud/supervisor => ../supervisor
	github.com/krewire/services/cloud/version => ../version
	github.com/krewire/krewire/router => ../../../krewire/router
)
