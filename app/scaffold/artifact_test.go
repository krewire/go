package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMakeArtifact(t *testing.T) {
	tmpDir := t.TempDir()

	tests := []struct {
		kind     string
		name     string
		expected string
	}{
		{"component", "Button", filepath.Join("components", "Button.kiw")},
		{"component", "Card.Header", filepath.Join("components", "Card", "Header.kiw")},
		{"component", "Card/Footer", filepath.Join("components", "Card", "Footer.kiw")},
		{"page", "about-us", filepath.Join("pages", "about-us.kiw")},
		{"handler", "User", filepath.Join("app", "modules", "users", "handler.go")},
		{"model", "Account", filepath.Join("app", "modules", "accounts", "model.go")},
		{"entity", "Invoice", filepath.Join("app", "modules", "invoices", "entity.go")},
		{"dto", "Invoice", filepath.Join("app", "modules", "invoices", "dto.go")},
		{"data", "Payment", filepath.Join("app", "modules", "payments", "dto.go")},
		{"seeder", "User", filepath.Join("database", "seeds", "user_seeder.go")},
		{"factory", "User", filepath.Join("database", "factories", "user_factory.go")},
		{"repository", "User", filepath.Join("app", "modules", "users", "repository.go")},
		{"middleware", "Auth", filepath.Join("app", "middleware", "auth.go")},
		{"service", "Payment", filepath.Join("app", "modules", "payments", "service.go")},
		{"job", "EmailDelivery", filepath.Join("app", "jobs", "email_delivery_job.go")},
		{"worker", "ReportExport", filepath.Join("app", "jobs", "report_export_job.go")},
		{"chapter", "getting-started", filepath.Join("content", "01-getting-started.md")},
		{"doc", "api-guide", filepath.Join("content", "02-api-guide.md")},
	}

	for _, tc := range tests {
		t.Run(tc.kind+"_"+tc.name, func(t *testing.T) {
			if err := MakeArtifact(tmpDir, tc.kind, tc.name); err != nil {
				t.Fatalf("MakeArtifact failed for %s %s: %v", tc.kind, tc.name, err)
			}
			target := filepath.Join(tmpDir, tc.expected)
			if _, err := os.Stat(target); os.IsNotExist(err) {
				t.Fatalf("expected file was not created: %s", target)
			}

			// Duplicate test
			if err := MakeArtifact(tmpDir, tc.kind, tc.name); err == nil {
				t.Fatalf("expected error on duplicate creation for %s, got nil", tc.kind)
			}
		})
	}

	// Test migration (Go Laravel-style by default)
	t.Run("migration", func(t *testing.T) {
		if err := MakeArtifact(tmpDir, "migration", "create_users"); err != nil {
			t.Fatalf("MakeArtifact migration failed: %v", err)
		}
		files, err := os.ReadDir(filepath.Join(tmpDir, "database", "migrations"))
		if err != nil || len(files) == 0 {
			t.Fatalf("expected migration file in database/migrations dir, got %v", files)
		}
		var foundGo bool
		for _, f := range files {
			if strings.HasSuffix(f.Name(), "_create_users.go") {
				foundGo = true
				break
			}
		}
		if !foundGo {
			t.Errorf("migration filename mismatch, expected *_create_users.go in %v", files)
		}
	})

	// Test SQL migration when .sql extension is explicitly provided
	t.Run("migration_sql", func(t *testing.T) {
		if err := MakeArtifact(tmpDir, "migration", "create_orders.sql"); err != nil {
			t.Fatalf("MakeArtifact migration with .sql failed: %v", err)
		}
		files, err := os.ReadDir(filepath.Join(tmpDir, "database", "migrations"))
		if err != nil || len(files) == 0 {
			t.Fatalf("expected migration file in database/migrations dir, got %v", files)
		}
		var foundSQL bool
		for _, f := range files {
			if strings.HasSuffix(f.Name(), "_create_orders.sql") {
				foundSQL = true
				break
			}
		}
		if !foundSQL {
			t.Errorf("migration filename mismatch, expected *_create_orders.sql in %v", files)
		}
	})

	// Test invalid kind
	t.Run("invalid_kind", func(t *testing.T) {
		if err := MakeArtifact(tmpDir, "unknown_kind", "Test"); err == nil {
			t.Fatal("expected error for unknown kind, got nil")
		}
	})
}

func TestMakeArtifact_PathTraversalSanitization(t *testing.T) {
	tmpDir := t.TempDir()

	// Attempt path traversal when generating an artifact
	err := MakeArtifact(tmpDir, "component", "../../evil")
	if err == nil {
		// If it succeeded, verify it was normalized and contained inside tmpDir/components/
		target := filepath.Join(tmpDir, "components", "Evil.kiw")
		if _, err := os.Stat(target); os.IsNotExist(err) {
			t.Errorf("expected sanitized file inside components/, got: %v", err)
		}
	}

	// Verify nothing escaped outside tmpDir
	parent := filepath.Dir(tmpDir)
	if _, err := os.Stat(filepath.Join(parent, "evil.kiw")); err == nil {
		t.Fatal("CRITICAL: file written outside project root via path traversal!")
	}
}

func TestMakeArtifact_DomainFirstModel(t *testing.T) {
	tmpDir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(tmpDir, "app", "modules"), 0o755); err != nil {
		t.Fatalf("mkdir app/modules: %v", err)
	}
	if err := MakeArtifact(tmpDir, "model", "Task"); err != nil {
		t.Fatalf("MakeArtifact model Task failed: %v", err)
	}
	modelBytes, err := os.ReadFile(filepath.Join(tmpDir, "app", "modules", "tasks", "model.go"))
	if err != nil {
		t.Fatalf("read domain model.go: %v", err)
	}
	modelSrc := string(modelBytes)
	if strings.Contains(modelSrc, "TableName") || strings.Contains(modelSrc, "db:") {
		t.Errorf("domain model.go must not contain TableName or db tags:\n%s", modelSrc)
	}
	if !strings.Contains(modelSrc, "func (m Task) ToEntity() TaskEntity") {
		t.Errorf("domain model.go missing ToEntity() conversion:\n%s", modelSrc)
	}
	entityBytes, err := os.ReadFile(filepath.Join(tmpDir, "app", "modules", "tasks", "entity.go"))
	if err != nil {
		t.Fatalf("read domain entity.go: %v", err)
	}
	entitySrc := string(entityBytes)
	if !strings.Contains(entitySrc, "type TaskEntity struct") || !strings.Contains(entitySrc, "func (e TaskEntity) ToModel() Task") {
		t.Errorf("entity.go missing TaskEntity or ToModel():\n%s", entitySrc)
	}
	if strings.Contains(entitySrc, "json:") || strings.Contains(entitySrc, "db:") || strings.Contains(entitySrc, "orm:") {
		t.Errorf("entity.go must remain free of transport or database tags:\n%s", entitySrc)
	}
	dtoBytes, err := os.ReadFile(filepath.Join(tmpDir, "app", "modules", "tasks", "dto.go"))
	if err != nil {
		t.Fatalf("read domain dto.go: %v", err)
	}
	dtoSrc := string(dtoBytes)
	for _, want := range []string{"type TaskDTO struct", "type CreateTaskRequest struct", "func (r *CreateTaskRequest) Validate() error", "type UpdateTaskRequest struct", "func (r *UpdateTaskRequest) Validate() error", "func (e TaskEntity) ToDTO() TaskDTO", "func (d TaskDTO) ToEntity() TaskEntity"} {
		if !strings.Contains(dtoSrc, want) {
			t.Errorf("dto.go missing %q:\n%s", want, dtoSrc)
		}
	}
	repoBytes, err := os.ReadFile(filepath.Join(tmpDir, "app", "modules", "tasks", "repository.go"))
	if err != nil {
		t.Fatalf("read domain repository.go: %v", err)
	}
	repoSrc := string(repoBytes)
	if !strings.Contains(repoSrc, `const tasksTable = "tasks"`) || !strings.Contains(repoSrc, "repository.New[Task](db, tasksTable)") {
		t.Errorf("repository.go missing expected ORM repository binding:\n%s", repoSrc)
	}
	if strings.Contains(repoSrc, "taskRecord") || strings.Contains(repoSrc, "toDomain") {
		t.Errorf("repository.go should reuse orm/repository without duplicate record struct:\n%s", repoSrc)
	}
}

func TestMakeArtifact_Resource(t *testing.T) {
	tmpDir := t.TempDir()
	if err := MakeArtifact(tmpDir, "resource", "Order"); err != nil {
		t.Fatalf("MakeArtifact resource Order failed: %v", err)
	}
	for _, rel := range []string{
		filepath.Join("app", "modules", "orders", "entity.go"),
		filepath.Join("app", "modules", "orders", "dto.go"),
		filepath.Join("app", "modules", "orders", "model.go"),
		filepath.Join("app", "modules", "orders", "repository.go"),
	} {
		if _, err := os.Stat(filepath.Join(tmpDir, rel)); err != nil {
			t.Errorf("expected %s to exist: %v", rel, err)
		}
	}
	files, err := os.ReadDir(filepath.Join(tmpDir, "database", "migrations"))
	if err != nil {
		t.Fatalf("read migrations dir: %v", err)
	}
	var found bool
	for _, f := range files {
		if strings.HasSuffix(f.Name(), "_create_orders.go") {
			found = true
			break
		}
	}
	if !found {
		t.Errorf("expected *_create_orders.go migration, got %v", files)
	}
}
