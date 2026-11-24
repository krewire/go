module github.com/krewire/auth/cmd/krewire-auth-server

go 1.27.1

require (
	github.com/krewire/auth v0.1.0
	github.com/krewire/krewire v0.1.0
	github.com/krewire/ui/styles v0.0.0-00010101000000-000000000000
	github.com/krewire/ui/widget v0.0.0-00010101000000-000000000000
)

replace github.com/krewire/auth => ../..
replace github.com/krewire/krewire => ../../../krewire
replace github.com/krewire/krewire/pkg/router => ../../../krewire/pkg/router
replace github.com/krewire/ui => ../../../ui
replace github.com/krewire/ui/styles => ../../../ui/styles
replace github.com/krewire/ui/widget => ../../../ui/widget
