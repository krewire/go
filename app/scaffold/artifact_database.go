package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func generateMigration(root, name string) error {
	dir := filepath.Join("database", "migrations")
	if !hasDir(root, filepath.Join("database", "migrations")) && hasDir(root, "migrations") {
		dir = "migrations"
	}
	_, err := MakeMigration(root, dir, name)
	return err
}

// MakeMigration writes a timestamped migration into dir (relative to root)
// and returns its path relative to root. By default, it generates a programmatic
// Go migration (.go) with fluent schema.Builder syntax.
// If name has a ".sql" extension, it creates a raw SQL migration with "-- +up"
// and "-- +down" sections.
// When another migration already uses the current second, the timestamp moves
// forward so versions stay unique.
func MakeMigration(root, dir, name string) (string, error) {
	isSQL := strings.HasSuffix(name, ".sql")
	name = strings.TrimSuffix(name, ".sql")
	name = strings.TrimSuffix(name, ".go")
	slug := strings.ReplaceAll(toSlug(name), "-", "_")
	if slug == "" {
		return "", fmt.Errorf("migration name %q has no letters or digits", name)
	}
	full := filepath.Join(root, dir)
	if err := os.MkdirAll(full, 0o755); err != nil {
		return "", err
	}

	ext := ".go"
	if isSQL {
		ext = ".sql"
	}

	now := time.Now().UTC()
	for {
		takenGo, err := filepath.Glob(filepath.Join(full, now.Format("20060102150405")+"_*.go"))
		if err != nil {
			return "", err
		}
		takenSQL, err := filepath.Glob(filepath.Join(full, now.Format("20060102150405")+"_*.sql"))
		if err != nil {
			return "", err
		}
		if len(takenGo) == 0 && len(takenSQL) == 0 {
			break
		}
		now = now.Add(time.Second)
	}
	version := now.Format("20060102150405")
	fileName := fmt.Sprintf("%s_%s%s", version, slug, ext)
	target := filepath.Join(full, fileName)

	var content string
	if isSQL {
		content = migrationTemplate(name, now.Format(time.RFC3339))
	} else {
		pkgName := "migrations"
		if base := filepath.Base(dir); base != "" && base != "." {
			cleanBase := strings.ReplaceAll(toSlug(base), "-", "_")
			if cleanBase != "" {
				pkgName = cleanBase
			}
		}

		// Ensure a package entry point exists if dir has no other Go files
		entryFile := filepath.Join(full, pkgName+".go")
		if _, err := os.Stat(entryFile); os.IsNotExist(err) {
			_ = safeWriteArtifact(root, entryFile, []byte(migrationsPackageTemplate(pkgName)))
		}

		content = goMigrationTemplate(pkgName, version, slug)
	}

	if err := safeWriteArtifact(root, target, []byte(content)); err != nil {
		return "", err
	}
	rel, _ := filepath.Rel(root, target)
	rel = filepath.ToSlash(rel)
	fmt.Printf("created %s\n", rel)
	return rel, nil
}

func generateModel(root, name string) error {
	name = strings.TrimSuffix(name, ".go")
	pascal := toPascal(name)
	slug := toSlug(name)

	if hasDir(root, "models") && !hasDir(root, filepath.Join("app", "modules")) {
		destDir := filepath.Join(root, "models")
		fileName := strings.ReplaceAll(slug, "-", "_") + ".go"
		target := filepath.Join(destDir, fileName)
		if _, err := os.Stat(target); err == nil {
			rel, _ := filepath.Rel(root, target)
			return fmt.Errorf("model already exists at %s", filepath.ToSlash(rel))
		}
		if err := safeWriteArtifact(root, target, []byte(modelTemplate(pascal))); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, target)
		fmt.Printf("created %s\n", filepath.ToSlash(rel))
		return nil
	}

	// Domain-first layout: scaffold a pure domain entity, model, and dedicated
	// repository under app/modules/<domain>/.
	pkg := strings.ReplaceAll(slug, "-", "_") + "s"
	table := pkg
	destDir := filepath.Join(root, "app", "modules", pkg)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	modelPath := filepath.Join(destDir, "model.go")
	if _, err := os.Stat(modelPath); err == nil {
		rel, _ := filepath.Rel(root, modelPath)
		return fmt.Errorf("model already exists at %s", filepath.ToSlash(rel))
	}
	if err := safeWriteArtifact(root, modelPath, []byte(domainModelTemplate(pkg, pascal))); err != nil {
		return err
	}
	relModel, _ := filepath.Rel(root, modelPath)
	fmt.Printf("created %s\n", filepath.ToSlash(relModel))

	entityPath := filepath.Join(destDir, "entity.go")
	if _, err := os.Stat(entityPath); os.IsNotExist(err) {
		if err := safeWriteArtifact(root, entityPath, []byte(domainEntityTemplate(pkg, pascal))); err != nil {
			return err
		}
		relEntity, _ := filepath.Rel(root, entityPath)
		fmt.Printf("created %s\n", filepath.ToSlash(relEntity))
	}

	dtoPath := filepath.Join(destDir, "dto.go")
	if _, err := os.Stat(dtoPath); os.IsNotExist(err) {
		if err := safeWriteArtifact(root, dtoPath, []byte(domainDTOTemplate(pkg, pascal, true))); err != nil {
			return err
		}
		relDTO, _ := filepath.Rel(root, dtoPath)
		fmt.Printf("created %s\n", filepath.ToSlash(relDTO))
	}

	repoPath := filepath.Join(destDir, "repository.go")
	if _, err := os.Stat(repoPath); os.IsNotExist(err) {
		if err := safeWriteArtifact(root, repoPath, []byte(domainRepositoryTemplate(pkg, pascal, table))); err != nil {
			return err
		}
		relRepo, _ := filepath.Rel(root, repoPath)
		fmt.Printf("created %s\n", filepath.ToSlash(relRepo))
	}
	return nil
}

func generateEntity(root, name string) error {
	name = strings.TrimSuffix(name, ".go")
	pascal := toPascal(name)
	pascal = strings.TrimSuffix(pascal, "Entity")
	slug := toSlug(pascal)

	if hasDir(root, "entities") && !hasDir(root, filepath.Join("app", "modules")) {
		destDir := filepath.Join(root, "entities")
		fileName := strings.ReplaceAll(slug, "-", "_") + ".go"
		target := filepath.Join(destDir, fileName)
		if _, err := os.Stat(target); err == nil {
			rel, _ := filepath.Rel(root, target)
			return fmt.Errorf("entity already exists at %s", filepath.ToSlash(rel))
		}
		if err := safeWriteArtifact(root, target, []byte(domainEntityTemplate("entities", pascal))); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, target)
		fmt.Printf("created %s\n", filepath.ToSlash(rel))
		return nil
	}

	pkg := strings.ReplaceAll(slug, "-", "_") + "s"
	destDir := filepath.Join(root, "app", "modules", pkg)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	target := filepath.Join(destDir, "entity.go")
	if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		return fmt.Errorf("entity already exists at %s", filepath.ToSlash(rel))
	}
	if err := safeWriteArtifact(root, target, []byte(domainEntityTemplate(pkg, pascal))); err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, target)
	fmt.Printf("created %s\n", filepath.ToSlash(rel))
	return nil
}

func generateDTO(root, name string) error {
	name = strings.TrimSuffix(name, ".go")
	pascal := toPascal(name)
	pascal = strings.TrimSuffix(pascal, "DTO")
	pascal = strings.TrimSuffix(pascal, "Dto")
	pascal = strings.TrimSuffix(pascal, "Data")
	slug := toSlug(pascal)

	if hasDir(root, "dto") && !hasDir(root, filepath.Join("app", "modules")) {
		destDir := filepath.Join(root, "dto")
		fileName := strings.ReplaceAll(slug, "-", "_") + ".go"
		target := filepath.Join(destDir, fileName)
		if _, err := os.Stat(target); err == nil {
			rel, _ := filepath.Rel(root, target)
			return fmt.Errorf("dto already exists at %s", filepath.ToSlash(rel))
		}
		if err := safeWriteArtifact(root, target, []byte(domainDTOTemplate("dto", pascal, false))); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, target)
		fmt.Printf("created %s\n", filepath.ToSlash(rel))
		return nil
	}

	pkg := strings.ReplaceAll(slug, "-", "_") + "s"
	destDir := filepath.Join(root, "app", "modules", pkg)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	target := filepath.Join(destDir, "dto.go")
	if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		return fmt.Errorf("dto already exists at %s", filepath.ToSlash(rel))
	}
	_, err := os.Stat(filepath.Join(destDir, "entity.go"))
	withEntity := err == nil
	if err := safeWriteArtifact(root, target, []byte(domainDTOTemplate(pkg, pascal, withEntity))); err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, target)
	fmt.Printf("created %s\n", filepath.ToSlash(rel))
	return nil
}

func generateSeeder(root, name string) error {
	name = strings.TrimSuffix(name, ".go")
	pascal := toPascal(name)
	if !strings.HasSuffix(pascal, "Seeder") {
		pascal += "Seeder"
	}
	slug := toSlug(pascal)

	destDir := filepath.Join(root, "database", "seeds")
	if hasDir(root, "seeds") && !hasDir(root, "database") {
		destDir = filepath.Join(root, "seeds")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	fileName := strings.ReplaceAll(slug, "-", "_") + ".go"
	target := filepath.Join(destDir, fileName)
	if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		return fmt.Errorf("seeder already exists at %s", filepath.ToSlash(rel))
	}

	content := seederTemplate(pascal)
	if err := safeWriteArtifact(root, target, []byte(content)); err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, target)
	fmt.Printf("created %s\n", filepath.ToSlash(rel))
	return nil
}

func generateFactory(root, name string) error {
	name = strings.TrimSuffix(name, ".go")
	pascal := toPascal(name)
	if !strings.HasSuffix(pascal, "Factory") {
		pascal += "Factory"
	}
	slug := toSlug(pascal)

	destDir := filepath.Join(root, "database", "factories")
	if hasDir(root, "factories") && !hasDir(root, "database") {
		destDir = filepath.Join(root, "factories")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	fileName := strings.ReplaceAll(slug, "-", "_") + ".go"
	target := filepath.Join(destDir, fileName)
	if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		return fmt.Errorf("factory already exists at %s", filepath.ToSlash(rel))
	}

	content := factoryTemplate(pascal)
	if err := safeWriteArtifact(root, target, []byte(content)); err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, target)
	fmt.Printf("created %s\n", filepath.ToSlash(rel))
	return nil
}

func generateRepository(root, name string) error {
	name = strings.TrimSuffix(name, ".go")
	pascal := toPascal(name)
	if strings.HasSuffix(pascal, "Repository") {
		pascal = strings.TrimSuffix(pascal, "Repository")
	}
	if hasDir(root, "repositories") && !hasDir(root, filepath.Join("app", "modules")) {
		slug := toSlug(pascal) + "_repository"
		destDir := filepath.Join(root, "repositories")
		fileName := strings.ReplaceAll(slug, "-", "_") + ".go"
		target := filepath.Join(destDir, fileName)
		if _, err := os.Stat(target); err == nil {
			rel, _ := filepath.Rel(root, target)
			return fmt.Errorf("repository already exists at %s", filepath.ToSlash(rel))
		}
		if err := safeWriteArtifact(root, target, []byte(repositoryTemplate("repositories", pascal))); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, target)
		fmt.Printf("created %s\n", filepath.ToSlash(rel))
		return nil
	}

	pkg := strings.ReplaceAll(toSlug(pascal), "-", "_") + "s"
	destDir := filepath.Join(root, "app", "modules", pkg)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	target := filepath.Join(destDir, "repository.go")
	if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		return fmt.Errorf("repository already exists at %s", filepath.ToSlash(rel))
	}

	if err := safeWriteArtifact(root, target, []byte(domainRepositoryTemplate(pkg, pascal, pkg))); err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, target)
	fmt.Printf("created %s\n", filepath.ToSlash(rel))
	return nil
}

// generateResource scaffolds a domain-first model, ORM repository, and migration.
func generateResource(root, name string) error {
	if err := os.MkdirAll(filepath.Join(root, "app", "modules"), 0o755); err != nil {
		return err
	}
	if err := generateModel(root, name); err != nil {
		return err
	}
	slug := strings.ReplaceAll(toSlug(strings.TrimSuffix(name, ".go")), "-", "_")
	return generateMigration(root, "create_"+slug+"s")
}
