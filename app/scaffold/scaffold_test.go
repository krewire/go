package scaffold

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewCreatesBootstrap(t *testing.T) {
	parent := t.TempDir()
	created, err := New(Options{Name: "demo", Dir: parent})
	if err != nil {
		t.Fatal(err)
	}
	// Bootstrap creates 4 entries: .git, .gitignore, go.mod, main.go.
	if len(created) < 3 {
		t.Fatalf("created %d files, want at least 3: %v", len(created), created)
	}

	assertFileContains(t, filepath.Join(parent, "demo", "go.mod"), "module demo")
	assertFileContains(t, filepath.Join(parent, "demo", "go.mod"), "go "+GoVersion)
	// The scaffolded directive must never be older than the workspace modules
	// it requires, otherwise `go build` rejects the generated module.
	if lessThan(GoVersion, requiredGoBaseline(t)) {
		t.Errorf("GoVersion = %q is older than the krew module baseline %q", GoVersion, requiredGoBaseline(t))
	}
	assertFileNotContains(t, filepath.Join(parent, "demo", "go.mod"), "pkg.krewire.com/go/kern")
	assertFileContains(t, filepath.Join(parent, "demo", "main.go"), "package main")
	assertFileNotContains(t, filepath.Join(parent, "demo", "main.go"), "pkg.krewire.com/go/kern")
	assertFileContains(t, filepath.Join(parent, "demo", ".gitignore"), "/demo")
}

func TestNewNestedPathResolution(t *testing.T) {
	parent := t.TempDir()
	created, err := New(Options{Name: "services/auth", Dir: parent})
	if err != nil {
		t.Fatal(err)
	}
	if len(created) < 3 {
		t.Fatalf("created %d files, want at least 3", len(created))
	}
	assertFileContains(t, filepath.Join(parent, "services", "auth", "go.mod"), "module auth")
	if _, err := os.Stat(filepath.Join(parent, "services", "auth", ".git")); err != nil {
		t.Errorf("expected .git in nested target: %v", err)
	}
}

func TestInitNestedPathResolution(t *testing.T) {
	parent := t.TempDir()
	target := filepath.Join(parent, "deep", "nested", "site")
	created, err := Init(InitOptions{Dir: target})
	if err != nil {
		t.Fatal(err)
	}
	if len(created) < 1 {
		t.Fatalf("created %d files, want at least 1", len(created))
	}
	assertFileContains(t, filepath.Join(target, ".gitignore"), "/site")
}

func TestNewModuleOverride(t *testing.T) {
	parent := t.TempDir()
	if _, err := New(Options{Name: "demo", Dir: parent, Module: "github.com/acme/demo"}); err != nil {
		t.Fatal(err)
	}
	assertFileContains(t, filepath.Join(parent, "demo", "go.mod"), "module github.com/acme/demo")
}

func TestNewRefusesNonEmptyDirectory(t *testing.T) {
	parent := t.TempDir()
	dir := filepath.Join(parent, "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := New(Options{Name: "demo", Dir: parent}); !errors.Is(err, ErrProjectExists) {
		t.Errorf("New() error = %v, want ErrProjectExists", err)
	}
}

func TestNewInvalidName(t *testing.T) {
	parent := t.TempDir()
	if _, err := New(Options{Name: "invalid:name", Dir: parent}); !errors.Is(err, ErrInvalidName) {
		t.Errorf("New() error = %v, want ErrInvalidName", err)
	}
}

// newBootstrap creates a bootstrap project named "demo" inside parent and returns its path.
func newBootstrap(t *testing.T, parent string) string {
	t.Helper()
	if _, err := New(Options{Name: "demo", Dir: parent, Module: "example.com/demo"}); err != nil {
		t.Fatal(err)
	}
	return filepath.Join(parent, "demo")
}

func TestEquipApp(t *testing.T) {
	dir := newBootstrap(t, t.TempDir())
	created, err := Equip(EquipOptions{
		Dir:     dir,
		Variant: VariantApp,
		Name:    "demo",
		Module:  "example.com/demo",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertFileContains(t, filepath.Join(dir, "go.mod"), "module example.com/demo")
	assertFileContains(t, filepath.Join(dir, "krewire.yaml"), "kind: app")
	assertFileContains(t, filepath.Join(dir, "cmd/demo/main.go"), "config.Load")
	assertFileContains(t, filepath.Join(dir, "cmd/demo/main.go"), "var Signature = \"build with krewire\"")
	assertFileNotContains(t, filepath.Join(dir, "cmd/demo/main.go"), "cfg.yaml")
	if _, err := os.Stat(filepath.Join(dir, "main.go")); !os.IsNotExist(err) {
		t.Error("bootstrap root main.go should be removed for canonical single-app layout")
	}
	assertFileContains(t, filepath.Join(dir, "app/providers/app.go"), "func NewApp(cfg *config.Config) (*rvweb.App, error)")
	for _, path := range []string{
		"krewire.yaml",
		"cmd/demo/main.go",
		"app/config/config.go",
		"app/config/logging.go",
		"app/config/config_test.go",
		"app/providers/app_provider.go",
		"app/providers/app.go",
		"app/modules/home/model.go",
		"app/modules/home/store.go",
		"app/modules/home/service.go",
		"app/modules/home/handler.go",
		"app/modules/home/module.go",
		"app/modules/home/home_test.go",
		"routes/web.go",
		"routes/api.go",
		"routes/mcp.go",
		"views/layouts/shell.go",
		"views/pages/pages.go",
		"views/components/components.go",
		"views/theme/theme.go",
		"public/embed.go",
		"public/assets/app.css",
		"public/assets/app.js",
		"lang/en/common.json",
		"lang/id/common.json",
		".editorconfig",
		".gitattributes",
		"README.md",
		"SECURITY.md",
		"CHANGELOG.md",
		".gitignore",
		".env.example",
		".env",
	} {
		found := false
		for _, c := range created {
			if c == path {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("created files missing %s: %v", path, created)
		}
	}
	assertFileContains(t, filepath.Join(dir, ".gitignore"), ".env")
	assertFileContains(t, filepath.Join(dir, ".gitignore"), "data/")
	assertFileContains(t, filepath.Join(dir, ".gitignore"), ".krewire/")
	assertFileContains(t, filepath.Join(dir, ".env.example"), "APP_NAME=demo")
	assertFileContains(t, filepath.Join(dir, "app/config/config.go"), "func Env(key, fallback string) string")
}

func TestEquipAppRefusesNonBootstrapOverwrite(t *testing.T) {
	dir := newBootstrap(t, t.TempDir())
	if err := os.MkdirAll(filepath.Join(dir, "app/providers"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app/providers/app.go"), []byte("user code"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Equip(EquipOptions{Dir: dir, Variant: VariantApp, Name: "demo", Module: "example.com/demo"})
	if !errors.Is(err, ErrConflict) {
		t.Errorf("Equip() error = %v, want ErrConflict", err)
	}
}

func TestEquipMonorepo(t *testing.T) {
	dir := t.TempDir()
	created, err := Equip(EquipOptions{
		Dir:     dir,
		Variant: VariantMonorepo,
		Name:    "my-platform",
		Module:  "example.com/my-platform",
		Apps:    []string{"web", "api", "admin"},
	})
	if err != nil {
		t.Fatalf("Equip(VariantMonorepo) error: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected monorepo files created")
	}
	if _, err := os.Stat(filepath.Join(dir, "go.mod")); !os.IsNotExist(err) {
		t.Error("monorepo root must not have a root go.mod")
	}
	assertFileContains(t, filepath.Join(dir, "go.work"), "./packages/shared")
	assertFileContains(t, filepath.Join(dir, "go.work"), "./apps/web")
	assertFileContains(t, filepath.Join(dir, "go.work"), "./apps/api")
	assertFileContains(t, filepath.Join(dir, "go.work"), "./apps/admin")
	assertFileContains(t, filepath.Join(dir, ".gitignore"), "**/.krewire/")
	assertFileContains(t, filepath.Join(dir, ".gitignore"), "**/data/")
	assertFileContains(t, filepath.Join(dir, ".gitignore"), "__pycache__/")
	assertFileContains(t, filepath.Join(dir, "krewire.yaml"), "kind: monorepo")
	for _, appName := range []string{"web", "api", "admin"} {
		assertFileContains(t, filepath.Join(dir, "apps", appName, "go.mod"), "module example.com/my-platform/apps/"+appName)
		assertFileContains(t, filepath.Join(dir, "apps", appName, "cmd", appName, "main.go"), "providers.NewApp(cfg)")
		assertFileContains(t, filepath.Join(dir, "apps", appName, "app/config/logging.go"), "data/logs")
		assertFileContains(t, filepath.Join(dir, "apps", appName, "app/modules/home/module.go"), "type Module struct")
	}
	assertFileContains(t, filepath.Join(dir, "packages/shared/go.mod"), "module example.com/my-platform/packages/shared")
	assertFileContains(t, filepath.Join(dir, "deploy/docker/docker-compose.yml"), "my-platform-web")
}

func TestEquipAppMissingModule(t *testing.T) {
	dir := t.TempDir()
	if _, err := Equip(EquipOptions{Dir: dir, Variant: VariantApp}); err == nil {
		t.Error("Equip() = nil error, want module error")
	}
}

func TestEquipCLI(t *testing.T) {
	dir := newBootstrap(t, t.TempDir())
	created, err := Equip(EquipOptions{
		Dir:     dir,
		Variant: VariantCLI,
		Name:    "demo",
		Module:  "example.com/demo",
	})
	if err != nil {
		t.Fatal(err)
	}
	assertFileContains(t, filepath.Join(dir, "go.mod"), "module example.com/demo")
	assertFileContains(t, filepath.Join(dir, "krewire.yaml"), "name: demo")
	assertFileContains(t, filepath.Join(dir, "cmd/demo/main.go"), "var Signature = \"build with krewire\"")
	assertFileContains(t, filepath.Join(dir, "cmd/demo/main.go"), "Target: string(app.TargetCLI)")
	assertFileContains(t, filepath.Join(dir, "cmd/demo/main.go"), "TermRouter()")
	assertFileContains(t, filepath.Join(dir, "cmd/demo/main.go"), "app/modules/commands")
	assertFileContains(t, filepath.Join(dir, "app/modules/commands/commands.go"), "func Hello(_ *flag.FlagSet) errs.ExitCode")
	assertFileContains(t, filepath.Join(dir, "app/modules/commands/commands.go"), "hello, demo")
	if _, err := os.Stat(filepath.Join(dir, "main.go")); !os.IsNotExist(err) {
		t.Error("bootstrap root main.go should be removed for CLI layout")
	}
	for _, path := range []string{"README.md", ".gitignore", "krewire.yaml"} {
		found := false
		for _, c := range created {
			if c == path {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("created files missing %s: %v", path, created)
		}
	}
	if len(created) != 7 {
		t.Fatalf("equip cli created %d files, want 7: %v", len(created), created)
	}
}

func TestEquipCLIMissingModule(t *testing.T) {
	dir := t.TempDir()
	if _, err := Equip(EquipOptions{Dir: dir, Variant: VariantCLI, Name: "demo"}); err == nil {
		t.Error("Equip() = nil error, want module error")
	}
}

func TestEquipStatic(t *testing.T) {
	dir := newBootstrap(t, t.TempDir())
	created, err := Equip(EquipOptions{Dir: dir, Variant: VariantStatic, Name: "demo", Title: "My Site"})
	if err != nil {
		t.Fatal(err)
	}
	assertFileContains(t, filepath.Join(dir, "views/pages/index.kiw"), "My Site")
	assertFileContains(t, filepath.Join(dir, "views/layouts/Base.kiw"), "{{.Content}}")
	assertFileContains(t, filepath.Join(dir, "views/components/Hero.kiw"), "Getting Started")
	if _, err := os.Stat(filepath.Join(dir, "public/favicon.svg")); err != nil {
		t.Errorf("public/favicon.svg should exist: %v", err)
	}
	// No ssg.yaml is produced.
	if _, err := os.Stat(filepath.Join(dir, "ssg.yaml")); !os.IsNotExist(err) {
		t.Error("ssg.yaml should not exist")
	}
	// The bootstrap main.go is removed so static pages are previewed cleanly.
	if _, err := os.Stat(filepath.Join(dir, "main.go")); !os.IsNotExist(err) {
		t.Error("bootstrap main.go should be removed for a static project")
	}
	if len(created) != 5 {
		t.Fatalf("equip static created %d files, want 5: %v", len(created), created)
	}
}

func TestEquipBook(t *testing.T) {
	dir := newBootstrap(t, t.TempDir())
	created, err := Equip(EquipOptions{Dir: dir, Variant: VariantBook, Name: "demo", Title: "My Book"})
	if err != nil {
		t.Fatal(err)
	}
	assertFileContains(t, filepath.Join(dir, "content/docs/01-introduction.md"), "# Introduction")
	if _, err := os.Stat(filepath.Join(dir, "main.go")); !os.IsNotExist(err) {
		t.Error("bootstrap main.go should be removed for a book project")
	}
	if len(created) == 0 {
		t.Fatal("equip book created no files")
	}
}

func TestEquipStaticKeepsModifiedMain(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n\n// user main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Equip(EquipOptions{Dir: dir, Variant: VariantStatic, Name: "demo"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "main.go")); err != nil {
		t.Fatalf("user-modified main.go should be kept: %v", err)
	}
}

func TestEquipUnknownVariant(t *testing.T) {
	dir := t.TempDir()
	if _, err := Equip(EquipOptions{Dir: dir, Variant: Variant("nope")}); err == nil {
		t.Error("Equip() = nil error, want unknown variant error")
	}
}

func TestEquipTemplateRequiresEmptyDir(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keep.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := Equip(EquipOptions{Dir: dir, Variant: VariantTemplate, TemplateURL: "https://example.com/x.git"})
	if !errors.Is(err, ErrNotEmpty) {
		t.Errorf("Equip() error = %v, want ErrNotEmpty", err)
	}
}

func TestEquipTemplateMissingURL(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "empty")
	if _, err := Equip(EquipOptions{Dir: dir, Variant: VariantTemplate}); err == nil {
		t.Error("Equip() = nil error, want missing URL error")
	}
}

func TestEquipTemplateClonesLocalRepo(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	src := t.TempDir()
	if err := gitInitCommit(src); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "clone")
	created, err := Equip(EquipOptions{Dir: dir, Variant: VariantTemplate, TemplateURL: filepath.ToSlash(src)})
	if err != nil {
		t.Fatal(err)
	}
	assertFileContains(t, filepath.Join(dir, "hello.txt"), "from template")
	if len(created) == 0 {
		t.Fatal("clone created no files")
	}
}

func assertFileContains(t *testing.T, path, want string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), want) {
		t.Errorf("%s does not contain %q", filepath.Base(path), want)
	}
}

func assertFileNotContains(t *testing.T, path, notWant string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(body), notWant) {
		t.Errorf("%s should not contain %q", filepath.Base(path), notWant)
	}
}

// gitInitCommit creates a tiny git repository whose tracked files are listed
// by walkCreated.
func gitInitCommit(dir string) error {
	for _, f := range []struct{ name, body string }{
		{"hello.txt", "from template"},
	} {
		if err := os.WriteFile(filepath.Join(dir, f.name), []byte(f.body), 0o644); err != nil {
			return err
		}
	}
	cmd := exec.Command("git", "-C", dir, "init", "-q")
	if err := cmd.Run(); err != nil {
		return err
	}
	cmd = exec.Command("git", "-C", dir, "add", ".")
	if err := cmd.Run(); err != nil {
		return err
	}
	cmd = exec.Command("git", "-C", dir, "-c", "user.name=test", "-c", "user.email=test@example.com", "commit", "-q", "-m", "init")
	return cmd.Run()
}

// requiredGoBaseline is the `go` directive declared by the krew module itself,
// read from ../../go.mod. A generated project depends on the pkg/* packages,
// so the scaffolded directive must be at least this new. Reading the
// real file means raising the baseline elsewhere cannot silently desync.
func requiredGoBaseline(t *testing.T) string {
	t.Helper()
	dir := "."
	for i := 0; i < 6; i++ {
		path := filepath.Join(dir, "go.mod")
		data, err := os.ReadFile(path)
		if err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				if rest, ok := strings.CutPrefix(strings.TrimSpace(line), "go "); ok {
					return strings.TrimSpace(rest)
				}
			}
			t.Fatalf("%s has no go directive", path)
		}
		dir = filepath.Join("..", dir)
	}
	t.Fatal("could not find go.mod in parent directories")
	return ""
}

// lessThan reports whether Go version a is older than b, comparing dotted
// numeric components and ignoring any patch suffix. Missing components count
// as zero, so "1.27" < "1.27.1".
func lessThan(a, b string) bool {
	fa, fb := goComponents(a), goComponents(b)
	for i := 0; i < 3; i++ {
		if fa[i] != fb[i] {
			return fa[i] < fb[i]
		}
	}
	return false
}

// goComponents splits a dotted Go version into three numeric components,
// returning zeros for absent parts. A non-numeric part becomes zero.
func goComponents(v string) [3]int {
	var out [3]int
	for i, part := range strings.SplitN(strings.TrimSpace(v), ".", 3) {
		n := 0
		for _, r := range part {
			if r < '0' || r > '9' {
				n = 0
				break
			}
			n = n*10 + int(r-'0')
		}
		out[i] = n
	}
	return out
}

func TestNew_SideBySideInNodeJSProject(t *testing.T) {
	nodeDir := t.TempDir()

	// 1. Setup Node.js project
	pkgJSON := `{"name": "my-node-app", "version": "1.0.0"}`
	if err := os.WriteFile(filepath.Join(nodeDir, "package.json"), []byte(pkgJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	hostGitignore := "node_modules/\ndist/\n"
	if err := os.WriteFile(filepath.Join(nodeDir, ".gitignore"), []byte(hostGitignore), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Scaffold Krewire service side-by-side in api/
	created, err := New(Options{
		Name:   "api",
		Dir:    nodeDir,
		Module: "my-node-app/api",
	})
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected files to be created")
	}

	// 3. Verify Node.js files remain untouched
	assertFileContains(t, filepath.Join(nodeDir, "package.json"), "my-node-app")
	assertFileContains(t, filepath.Join(nodeDir, ".gitignore"), "node_modules/")

	// 4. Verify Krewire files created inside api/ subdirectory
	assertFileContains(t, filepath.Join(nodeDir, "api", "go.mod"), "module my-node-app/api")
	assertFileContains(t, filepath.Join(nodeDir, "api", ".gitignore"), ".krewire")
}

func TestNew_SideBySideInLaravelProject(t *testing.T) {
	laraDir := t.TempDir()

	// 1. Setup Laravel project
	compJSON := `{"name": "laravel/laravel", "require": {"php": "^8.2"}}`
	if err := os.WriteFile(filepath.Join(laraDir, "composer.json"), []byte(compJSON), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(laraDir, "artisan"), []byte("#!/usr/bin/env php"), 0o755); err != nil {
		t.Fatal(err)
	}
	hostGitignore := "/vendor\n.env\n"
	if err := os.WriteFile(filepath.Join(laraDir, ".gitignore"), []byte(hostGitignore), 0o644); err != nil {
		t.Fatal(err)
	}

	// 2. Scaffold Krewire worker side-by-side in worker/
	created, err := New(Options{
		Name:   "worker",
		Dir:    laraDir,
		Module: "laravel-app/worker",
	})
	if err != nil {
		t.Fatalf("New() failed: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected files to be created")
	}

	// 3. Verify Laravel files remain untouched
	assertFileContains(t, filepath.Join(laraDir, "composer.json"), "laravel/laravel")
	assertFileContains(t, filepath.Join(laraDir, ".gitignore"), "/vendor")

	// 4. Verify Krewire files created inside worker/ subdirectory
	assertFileContains(t, filepath.Join(laraDir, "worker", "go.mod"), "module laravel-app/worker")
	assertFileContains(t, filepath.Join(laraDir, "worker", ".gitignore"), ".krewire")
}

func TestEquip_Worker(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":  "module testworker\n\ngo 1.22\n",
		"main.go": bootstrapBody,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	created, err := Equip(EquipOptions{
		Dir:     dir,
		Name:    "testworker",
		Module:  "testworker",
		Variant: VariantWorker,
	})
	if err != nil {
		t.Fatalf("Equip(VariantWorker) failed: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected files created")
	}

	assertFileContains(t, filepath.Join(dir, "cmd/testworker/main.go"), "Target: string(app.TargetWorker)")
	assertFileContains(t, filepath.Join(dir, "cmd/testworker/main.go"), "AddWorker")
	assertFileContains(t, filepath.Join(dir, "app", "jobs", "jobs.go"), "ExampleJob")
}

func TestEquip_Service(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":  "module testsvc\n\ngo 1.22\n",
		"main.go": bootstrapBody,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	created, err := Equip(EquipOptions{
		Dir:     dir,
		Name:    "testsvc",
		Module:  "testsvc",
		Variant: VariantService,
	})
	if err != nil {
		t.Fatalf("Equip(VariantService) failed: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected files created")
	}

	assertFileContains(t, filepath.Join(dir, "cmd/testsvc/main.go"), "Target: string(app.TargetService)")
	assertFileContains(t, filepath.Join(dir, "cmd/testsvc/main.go"), "DefaultHTTPRunner()")
	assertFileContains(t, filepath.Join(dir, "app", "modules", "health", "handler.go"), "func Health")
}

func TestEquip_Gateway(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":  "module testgw\n\ngo 1.22\n",
		"main.go": bootstrapBody,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	created, err := Equip(EquipOptions{
		Dir:     dir,
		Name:    "testgw",
		Module:  "testgw",
		Variant: VariantGateway,
	})
	if err != nil {
		t.Fatalf("Equip(VariantGateway) failed: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected files created")
	}

	assertFileContains(t, filepath.Join(dir, "cmd/testgw/main.go"), "pkg.krewire.com/go/web/server/gateway")
	assertFileContains(t, filepath.Join(dir, "cmd/testgw/main.go"), "registry.NewMemoryRegistry()")
	assertFileContains(t, filepath.Join(dir, "app", "config", "config.go"), "func (c *Config) Routes()")
}

func TestEquip_Infra(t *testing.T) {
	dir := t.TempDir()
	for name, content := range map[string]string{
		"go.mod":  "module testinfra\n\ngo 1.22\n",
		"main.go": bootstrapBody,
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	created, err := Equip(EquipOptions{
		Dir:     dir,
		Name:    "testinfra",
		Variant: VariantInfra,
	})
	if err != nil {
		t.Fatalf("Equip(VariantInfra) failed: %v", err)
	}
	if len(created) == 0 {
		t.Fatal("expected files created")
	}

	assertFileContains(t, filepath.Join(dir, "infra", "blueprint.go"), "DesiredResources")
	// Verify placeholder main.go was removed for infra
	if _, err := os.Stat(filepath.Join(dir, "main.go")); !os.IsNotExist(err) {
		t.Errorf("expected placeholder main.go to be removed for infra variant")
	}
}
