module github.com/krewire/services/cloud/api

go 1.27.3

require (
	github.com/krewire/services/cloud/agentruntime v0.0.0
	github.com/krewire/services/cloud/billing v0.0.0
	github.com/krewire/services/cloud/compliance v0.0.0
	github.com/krewire/services/cloud/controlplane v0.0.0
	github.com/krewire/services/cloud/gateway v0.0.0
	github.com/krewire/services/cloud/mtls v0.0.0
	github.com/krewire/services/cloud/runner v0.0.0
	github.com/krewire/services/cloud/secrets v0.0.0
	github.com/krewire/services/cloud/supervisor v0.0.0
	github.com/krewire/krewire/router v0.2.0
)

replace (
	github.com/krewire/services/cloud/agentruntime => ../agentruntime
	github.com/krewire/services/cloud/billing => ../billing
	github.com/krewire/services/cloud/compliance => ../compliance
	github.com/krewire/services/cloud/controlplane => ../controlplane
	github.com/krewire/services/cloud/gateway => ../gateway
	github.com/krewire/services/cloud/mtls => ../mtls
	github.com/krewire/services/cloud/runner => ../runner
	github.com/krewire/services/cloud/secrets => ../secrets
	github.com/krewire/services/cloud/supervisor => ../supervisor
	github.com/krewire/krewire/router => ../../../krewire/router
)
