module github.com/krewire/cloud

go 1.27.1

require (
	github.com/krewire/auth v0.1.0
	github.com/krewire/krewire v0.1.0
	github.com/krewire/ui v0.2.3-0.20261122090259-4a9eb9a8999a
	golang.org/x/crypto v0.58.0
	golang.org/x/sys v0.49.0
	modernc.org/sqlite v1.62.0
)

require (
	github.com/chai2010/webp v1.4.0 // indirect
	github.com/disintegration/imaging v1.6.2 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/kr/pretty v0.3.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/tdewolff/minify/v2 v2.24.19 // indirect
	github.com/tdewolff/parse/v2 v2.8.16 // indirect
	golang.org/x/image v0.0.0-20211028202545-6944b10bf410 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	gopkg.in/check.v1 v1.0.0-20201130134442-10cb98267c6c // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

replace github.com/krewire/auth => ../auth

replace github.com/krewire/krewire => ../krewire
replace github.com/krewire/krewire/pkg/router => ../krewire/pkg/router

replace github.com/krewire/ui => ../ui

require (
	github.com/krewire/ui/styles v0.0.0-00010101000000-000000000000
	github.com/krewire/ui/widget v0.0.0-00010101000000-000000000000
	github.com/krewire/cloud/services/agentruntime v0.0.0-00010101000000-000000000000
	github.com/krewire/cloud/services/controlplane v0.0.0-00010101000000-000000000000
	github.com/krewire/cloud/services/gateway v0.0.0-00010101000000-000000000000
	github.com/krewire/cloud/services/runner v0.0.0-00010101000000-000000000000
	github.com/krewire/cloud/services/supervisor v0.0.0-00010101000000-000000000000
)

replace github.com/krewire/ui/styles => ../ui/styles
replace github.com/krewire/ui/widget => ../ui/widget
replace github.com/krewire/cloud/services/agentruntime => ./services/agentruntime
replace github.com/krewire/cloud/services/controlplane => ./services/controlplane
replace github.com/krewire/cloud/services/gateway => ./services/gateway
replace github.com/krewire/cloud/services/runner => ./services/runner
replace github.com/krewire/cloud/services/supervisor => ./services/supervisor
