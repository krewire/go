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
		{VariantORM, []string{"app/config/database.go", "database/migrations/202612250001_init.go", "database/seeds/database_seeder.go"}},
		{VariantAuth, []string{"app/middleware/auth.go"}},
		{VariantMCP, []string{"app/modules/mcp/server.go", "app/modules/mcp/server_test.go"}},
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

	assertFileContains(t, filepath.Join(dir, "Dockerfile"), "./cmd/demo-app")
}

func TestEquipDockerSkipsExistingEnvExample(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env.example"), []byte("APP_NAME=custom\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	created, err := Equip(EquipOptions{Dir: dir, Name: "demo-app", Variant: VariantDocker})
	if err != nil {
		t.Fatalf("Equip(VariantDocker) with existing .env.example failed: %v", err)
	}
	if len(created) != 2 {
		t.Fatalf("expected 2 files (Dockerfile, docker-compose.yml), got %v", created)
	}
	assertFileContains(t, filepath.Join(dir, ".env.example"), "APP_NAME=custom")
}
