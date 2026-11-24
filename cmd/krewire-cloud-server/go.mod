module github.com/krewire/cloud/cmd/krewire-cloud-server

go 1.27.1

require (
	github.com/krewire/cloud v0.1.0
	github.com/krewire/krewire v0.1.0
)

replace github.com/krewire/cloud => ../..
replace github.com/krewire/auth => ../../../auth
replace github.com/krewire/krewire => ../../../krewire
replace github.com/krewire/krewire/pkg/router => ../../../krewire/pkg/router
replace github.com/krewire/cloud/services/agentruntime => ../../services/agentruntime
replace github.com/krewire/cloud/services/controlplane => ../../services/controlplane
replace github.com/krewire/cloud/services/gateway => ../../services/gateway
replace github.com/krewire/cloud/services/runner => ../../services/runner
replace github.com/krewire/cloud/services/supervisor => ../../services/supervisor
replace github.com/krewire/ui => ../../../ui
replace github.com/krewire/ui/styles => ../../../ui/styles
replace github.com/krewire/ui/widget => ../../../ui/widget
