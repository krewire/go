package scaffold

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func domainSlug(name string) string {
	s := strings.ReplaceAll(toSlug(name), "-", "_")
	if s == "" {
		return "app"
	}
	return s
}

func resolveDomainSlice(name string) (pkg, base string, nested bool) {
	norm := strings.TrimSuffix(strings.ReplaceAll(name, "\\", "/"), ".go")
	if idx := strings.IndexByte(norm, '/'); idx >= 0 {
		d := domainSlug(norm[:idx])
		b := strings.TrimSpace(norm[idx+1:])
		if b != "" {
			return d, b, true
		}
	}
	return domainSlug(norm) + "s", norm, false
}

func generateHandler(root, name string) error {
	clean := strings.TrimSuffix(name, ".go")
	if hasDir(root, "handlers") && !hasDir(root, filepath.Join("app", "modules")) {
		pascal := toPascal(clean)
		slug := toSlug(clean)
		destDir := filepath.Join(root, "handlers")
		fileName := strings.ReplaceAll(slug, "-", "_") + ".go"
		target := filepath.Join(destDir, fileName)
		if _, err := os.Stat(target); err == nil {
			rel, _ := filepath.Rel(root, target)
			return fmt.Errorf("handler already exists at %s", filepath.ToSlash(rel))
		}
		if err := safeWriteArtifact(root, target, []byte(handlerTemplate("handlers", pascal, clean))); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, target)
		fmt.Printf("created %s\n", filepath.ToSlash(rel))
		return nil
	}

	pkg, base, nested := resolveDomainSlice(clean)
	pascal := toPascal(base)
	destDir := filepath.Join(root, "app", "modules", pkg)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	fileName := "handler.go"
	if nested {
		fileName = domainSlug(base) + "_handler.go"
	}
	target := filepath.Join(destDir, fileName)
	if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		return fmt.Errorf("handler already exists at %s", filepath.ToSlash(rel))
	}

	if err := safeWriteArtifact(root, target, []byte(handlerTemplate(pkg, pascal, base))); err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, target)
	fmt.Printf("created %s\n", filepath.ToSlash(rel))
	return nil
}

func generateMiddleware(root, name string) error {
	name = strings.TrimSuffix(name, ".go")
	pascal := toPascal(name)
	slug := toSlug(name)

	destDir := filepath.Join(root, "app", "middleware")
	if hasDir(root, "middleware") && !hasDir(root, "app") {
		destDir = filepath.Join(root, "middleware")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	fileName := strings.ReplaceAll(slug, "-", "_") + ".go"
	target := filepath.Join(destDir, fileName)
	if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		return fmt.Errorf("middleware already exists at %s", filepath.ToSlash(rel))
	}

	if err := safeWriteArtifact(root, target, []byte(middlewareTemplate(pascal))); err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, target)
	fmt.Printf("created %s\n", filepath.ToSlash(rel))
	return nil
}

func generateService(root, name string) error {
	clean := strings.TrimSuffix(name, ".go")
	if hasDir(root, "services") && !hasDir(root, filepath.Join("app", "modules")) {
		pascal := toPascal(clean)
		lowerFirst := strings.ToLower(string(pascal[0])) + pascal[1:]
		destDir := filepath.Join(root, "services")
		target := filepath.Join(destDir, domainSlug(clean)+".go")
		if _, err := os.Stat(target); err == nil {
			rel, _ := filepath.Rel(root, target)
			return fmt.Errorf("service already exists at %s", filepath.ToSlash(rel))
		}
		if err := safeWriteArtifact(root, target, []byte(serviceTemplate("services", pascal, lowerFirst))); err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, target)
		fmt.Printf("created %s\n", filepath.ToSlash(rel))
		return nil
	}

	pkg, base, nested := resolveDomainSlice(clean)
	pascal := toPascal(base)
	lowerFirst := strings.ToLower(string(pascal[0])) + pascal[1:]
	destDir := filepath.Join(root, "app", "modules", pkg)
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}
	fileName := "service.go"
	if nested {
		fileName = domainSlug(base) + "_service.go"
	}
	target := filepath.Join(destDir, fileName)
	if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		return fmt.Errorf("service already exists at %s", filepath.ToSlash(rel))
	}

	if err := safeWriteArtifact(root, target, []byte(serviceTemplate(pkg, pascal, lowerFirst))); err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, target)
	fmt.Printf("created %s\n", filepath.ToSlash(rel))
	return nil
}

func generateJob(root, name string) error {
	name = strings.TrimSuffix(name, ".go")
	name = strings.TrimSuffix(name, "Job")
	name = strings.TrimSuffix(name, "job")
	pascal := toPascal(name)
	slug := toSlug(name)

	destDir := filepath.Join(root, "app", "jobs")
	if hasDir(root, "jobs") && !hasDir(root, "app") {
		destDir = filepath.Join(root, "jobs")
	}
	if err := os.MkdirAll(destDir, 0o755); err != nil {
		return err
	}

	fileName := strings.ReplaceAll(slug, "-", "_") + "_job.go"
	target := filepath.Join(destDir, fileName)
	if _, err := os.Stat(target); err == nil {
		rel, _ := filepath.Rel(root, target)
		return fmt.Errorf("job already exists at %s", filepath.ToSlash(rel))
	}

	if err := safeWriteArtifact(root, target, []byte(jobTemplate(pascal))); err != nil {
		return err
	}
	rel, _ := filepath.Rel(root, target)
	fmt.Printf("created %s\n", filepath.ToSlash(rel))
	return nil
}
