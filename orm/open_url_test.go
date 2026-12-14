package orm_test

import (
	"testing"

	"github.com/krewire/krewire/orm"
)

func TestParseDatabaseURL(t *testing.T) {
	tests := []struct {
		url        string
		wantDriver string
		wantDSN    string
	}{
		{"sqlite::memory:", "sqlite", ":memory:"},
		{"sqlite:storage/app.db", "sqlite", "storage/app.db"},
		{"sqlite:///tmp/app.db", "sqlite", "/tmp/app.db"},
		{"postgres://user:pass@localhost:5432/app?sslmode=disable", "pgx", "postgres://user:pass@localhost:5432/app?sslmode=disable"},
		{"mysql://root:secret@localhost:3306/app?parseTime=true", "mysql", "root:secret@tcp(localhost:3306)/app?parseTime=true"},
	}

	for _, tc := range tests {
		cfg, err := orm.ParseDatabaseURL(tc.url)
		if err != nil {
			t.Fatalf("ParseDatabaseURL(%q): %v", tc.url, err)
		}
		if cfg.DriverName != tc.wantDriver || cfg.DSN != tc.wantDSN {
			t.Fatalf("ParseDatabaseURL(%q) = (%q, %q), want (%q, %q)", tc.url, cfg.DriverName, cfg.DSN, tc.wantDriver, tc.wantDSN)
		}
	}
}
