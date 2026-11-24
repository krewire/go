module github.com/krewire/cloud/services/gateway

go 1.27.3

require (
	github.com/krewire/krewire v0.2.0
	golang.org/x/crypto v0.58.0
)

replace github.com/krewire/krewire => ../../../krewire
replace github.com/krewire/krewire/pkg/router => ../../../krewire/pkg/router
replace github.com/krewire/ui => ../../../ui
replace github.com/krewire/ui/styles => ../../../ui/styles
replace github.com/krewire/ui/widget => ../../../ui/widget
