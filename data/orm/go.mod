module pkg.krewire.com/go/data/orm

go 1.27.3

require (
	pkg.krewire.com/go/data/mysql v0.1.0
	pkg.krewire.com/go/data/postgres v0.1.0
	pkg.krewire.com/go/data/sqlite v0.1.0
	pkg.krewire.com/go/core/errors v0.1.0
)

replace (
	pkg.krewire.com/go/core/errors => ../../core/errors
	pkg.krewire.com/go/data/mysql => ../mysql
	pkg.krewire.com/go/data/postgres => ../postgres
	pkg.krewire.com/go/data/sqlite => ../sqlite
)

require (
	filippo.io/edwards25519 v1.2.0 // indirect
	github.com/dustin/go-humanize v1.1.0 // indirect
	github.com/go-sql-driver/mysql v1.10.1 // indirect
	github.com/google/uuid v1.6.0 // indirect
	github.com/jackc/pgpassfile v1.0.0 // indirect
	github.com/jackc/pgservicefile v0.0.0-20240606120523-5a60cdf6a761 // indirect
	github.com/jackc/pgx/v5 v5.12.0 // indirect
	github.com/jackc/puddle/v2 v2.2.3 // indirect
	github.com/mattn/go-isatty v0.0.24 // indirect
	github.com/ncruces/go-strftime v1.1.0 // indirect
	github.com/remyoudompheng/bigfft v0.0.0-20230129092748-24d4a6f8daec // indirect
	golang.org/x/sync v0.24.0 // indirect
	golang.org/x/sys v0.49.0 // indirect
	golang.org/x/text v0.41.0 // indirect
	modernc.org/libc v1.80.1 // indirect
	modernc.org/mathutil v1.7.1 // indirect
	modernc.org/memory v1.12.1 // indirect
	modernc.org/sqlite v1.62.0 // indirect
)
