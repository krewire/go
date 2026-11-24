module github.com/krewire/cloud/server

go 1.27.3

require (
	github.com/krewire/cloud/api v0.0.0
	github.com/krewire/cloud/billing v0.0.0
	github.com/krewire/cloud/controlplane v0.0.0
	github.com/krewire/cloud/gateway v0.0.0
	github.com/krewire/cloud/runner v0.0.0
	github.com/krewire/cloud/supervisor v0.0.0
	github.com/krewire/cloud/version v0.0.0
	github.com/krewire/krewire/router v0.2.0
)

replace (
	github.com/krewire/cloud/api => ../api
	github.com/krewire/cloud/billing => ../billing
	github.com/krewire/cloud/controlplane => ../controlplane
	github.com/krewire/cloud/gateway => ../gateway
	github.com/krewire/cloud/runner => ../runner
	github.com/krewire/cloud/supervisor => ../supervisor
	github.com/krewire/cloud/version => ../version
	github.com/krewire/krewire/router => ../../krewire/router
)
