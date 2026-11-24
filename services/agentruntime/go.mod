module github.com/krewire/cloud/services/agentruntime

go 1.27.3

require (
	github.com/krewire/krewire v0.2.0
)

replace github.com/krewire/krewire => ../../../krewire
replace github.com/krewire/krewire/pkg/router => ../../../krewire/pkg/router
replace github.com/krewire/ui => ../../../ui
replace github.com/krewire/ui/styles => ../../../ui/styles
replace github.com/krewire/ui/widget => ../../../ui/widget
