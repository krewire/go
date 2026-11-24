module github.com/krewire/auth

go 1.27.1

require (
	github.com/jackc/pgx/v5 v5.12.0
	github.com/krewire/krewire v0.1.0
	github.com/krewire/ui v0.2.3-0.20261122090259-4a9eb9a8999a
	github.com/krewire/ui/styles v0.0.0-00010101000000-000000000000
	github.com/krewire/ui/widget v0.0.0-00010101000000-000000000000
	golang.org/x/crypto v0.58.0
	modernc.org/sqlite v1.62.0
)

require (
	github.com/chai2010/webp v1.4.0 // indirect
	github.com/disintegration/imaging v1.6.2 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	github.com/tdewolff/minify/v2 v2.24.19 // indirect
	github.com/tdewolff/parse/v2 v2.8.16 // indirect
	golang.org/x/image v0.0.0-20211028202545-6944b10bf410 // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sync v0.24.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

replace github.com/krewire/krewire => ../krewire
replace github.com/krewire/krewire/pkg/router => ../krewire/pkg/router
replace github.com/krewire/ui => ../ui
replace github.com/krewire/ui/styles => ../ui/styles
replace github.com/krewire/ui/widget => ../ui/widget
