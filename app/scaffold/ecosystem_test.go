package scaffold

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEquipEcosystemVariants(t *testing.T) {
	dir := t.TempDir()
	cases := []struct {
		variant Variant
		files   []string
	}{
		{VariantORM, []string{"data/db.go", "data/migrations/202612250001_init.go", "data/seeds/database_seeder.go"}},
		{VariantAuth, []string{"auth/middleware.go"}},
		{VariantMCP, []string{"mcp/server.go", "mcp/server_test.go"}},
		{VariantDocker, []string{"Dockerfile", "docker-compose.yml", ".env.example"}},
	}
	for _, tc := range cases {
		created, err := Equip(EquipOptions{
			Dir:     dir,
			Name:    "demo-app",
			Module:  "example.com/demo-app",
			Variant: tc.variant,
		})
		if err != nil {
			t.Fatalf("Equip(%s) error: %v", tc.variant, err)
		}
		if len(created) != len(tc.files) {
			t.Fatalf("Equip(%s) created %v, want %v", tc.variant, created, tc.files)
		}
		for _, f := range tc.files {
			if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
				t.Fatalf("Equip(%s) missing file %s: %v", tc.variant, f, err)
			}
		}
	}
}
