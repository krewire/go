module github.com/krewire/cloud/conformance

go 1.27.3

require (
	github.com/krewire/cloud/agentruntime v0.0.0
	github.com/krewire/cloud/api v0.0.0
	github.com/krewire/cloud/billing v0.0.0
	github.com/krewire/cloud/compliance v0.0.0
	github.com/krewire/cloud/controlplane v0.0.0
	github.com/krewire/cloud/gateway v0.0.0
	github.com/krewire/cloud/mtls v0.0.0
	github.com/krewire/cloud/runner v0.0.0
	github.com/krewire/cloud/secrets v0.0.0
	github.com/krewire/cloud/server v0.0.0
	github.com/krewire/cloud/supervisor v0.0.0
	github.com/krewire/cloud/version v0.0.0
)

replace (
	github.com/krewire/cloud/agentruntime => ../agentruntime
	github.com/krewire/cloud/api => ../api
	github.com/krewire/cloud/billing => ../billing
	github.com/krewire/cloud/compliance => ../compliance
	github.com/krewire/cloud/controlplane => ../controlplane
	github.com/krewire/cloud/gateway => ../gateway
	github.com/krewire/cloud/mtls => ../mtls
	github.com/krewire/cloud/runner => ../runner
	github.com/krewire/cloud/secrets => ../secrets
	github.com/krewire/cloud/server => ../server
	github.com/krewire/cloud/supervisor => ../supervisor
	github.com/krewire/cloud/version => ../version
)
