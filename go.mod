module github.com/krewire/cloud

go 1.27.1

require (
	github.com/krewire/auth v0.1.0
	github.com/krewire/krew v0.0.0-00010101000000-000000000000
	github.com/krewire/krewire v0.1.0
	golang.org/x/crypto v0.58.0
	modernc.org/sqlite v1.61.0
)

require (
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/net v0.62.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.43.0 // indirect
	gopkg.in/yaml.v3 v3.0.1 // indirect
	modernc.org/libc v1.79.0 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
)

replace github.com/krewire/auth => ../auth

replace github.com/krewire/krew => ../krew

replace github.com/krewire/krewire => ../krewire
