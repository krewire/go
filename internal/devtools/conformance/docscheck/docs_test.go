package docscheck

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

var (
	sharedRoot string
	sharedEx   *Exceptions
	sharedErr  error
)

// TestMain loads the exception register once so that, after a full run,
// exceptions no finding used are reported as stale.
func TestMain(m *testing.M) {
	flag.Parse()
	if sharedRoot, sharedErr = RepoRoot("."); sharedErr == nil {
		sharedEx, sharedErr = LoadExceptions(sharedRoot)
	}
	code := m.Run()
	if path := os.Getenv("DOCSCHECK_REPORT"); path != "" && sharedErr == nil {
		if err := writeReport(path); err != nil {
			fmt.Fprintln(os.Stderr, "docscheck: write report:", err)
			code = 1
		}
	}
	if code == 0 && sharedErr == nil && flag.Lookup("test.run").Value.String() == "" {
		checks := []string{"link", "module-count", "workload-count", "import", "cli-command", "cli-flag"}
		if strict() { // executable checks only run everywhere in strict mode
			checks = append(checks, "snippet", "onboarding")
		}
		if unused := sharedEx.Unused(checks...); len(unused) > 0 {
			fmt.Fprintf(os.Stderr, "stale exceptions in %s (no finding uses them; delete them): %v\n", ExceptionsFile, unused)
			code = 1
		}
	}
	os.Exit(code)
}

func repo(t *testing.T) (string, *Exceptions) {
	t.Helper()
	if sharedErr != nil {
		t.Fatal(sharedErr)
	}
	return sharedRoot, sharedEx
}

func read(t *testing.T, root, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(root, rel))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestMarkdownLinks fails on any relative link that does not resolve inside
// the repository, and on any anchor that the target document lacks.
// Cross-repository targets must be absolute URLs.
func TestMarkdownLinks(t *testing.T) {
	root, ex := repo(t)
	files, err := MarkdownFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	anchors := map[string]map[string]bool{}
	anchorsOf := func(rel string) map[string]bool {
		if a, ok := anchors[rel]; ok {
			return a
		}
		data, err := os.ReadFile(filepath.Join(root, rel))
		if err != nil {
			return nil
		}
		anchors[rel] = Anchors(data)
		return anchors[rel]
	}
	checked := 0
	for _, f := range files {
		for _, l := range Links(read(t, root, f)) {
			if IsExternal(l.Target) {
				continue
			}
			checked++
			rel, frag, ok := Resolve(f, l.Target)
			var problem string
			switch info, err := os.Stat(filepath.Join(root, rel)); {
			case !ok:
				problem = "escapes the repository (use an absolute https://github.com/krewire/... URL)"
			case err != nil:
				problem = "target does not exist"
			case frag != "" && !info.IsDir() && strings.HasSuffix(rel, ".md") && !anchorsOf(rel)[frag]:
				problem = "anchor #" + frag + " not found in " + rel
			}
			if problem != "" && !ex.Allows("link", f, l.Target) {
				t.Errorf("%s:%d: link %q: %s", f, l.Line, l.Target, problem)
			}
		}
	}
	t.Logf("checked %d local links in %d Markdown files", checked, len(files))
}

// TestModuleInventory keeps docs/modules/inventory.md generated from go.work.
func TestModuleInventory(t *testing.T) {
	root, _ := repo(t)
	mods, ws, err := LoadModules(root)
	if err != nil {
		t.Fatal(err)
	}
	want := RenderInventory(mods, ws)
	path := filepath.Join(root, InventoryFile)
	if os.Getenv("DOCSCHECK_UPDATE") == "1" {
		if err := os.WriteFile(path, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, _ := os.ReadFile(path)
	if string(got) != want {
		t.Fatalf("%s is stale; regenerate: cd internal/devtools/conformance && DOCSCHECK_UPDATE=1 go test ./docscheck -run TestModuleInventory", InventoryFile)
	}
	for _, m := range mods {
		if m.Page == "" {
			t.Errorf("module %s has no reference page docs/modules/%s.md", m.Dir, m.Dir)
		}
	}
}

var numberWords = map[string]int{"one": 1, "two": 2, "three": 3, "four": 4, "five": 5, "six": 6, "seven": 7,
	"eight": 8, "nine": 9, "ten": 10, "eleven": 11, "twelve": 12}

func claimValue(s string) int {
	if n, err := strconv.Atoi(s); err == nil {
		return n
	}
	return numberWords[strings.ToLower(s)]
}

// countClaims scans documentation prose for numeric claims matching re and
// reports every one whose value is not in want.
func countClaims(t *testing.T, check string, re *regexp.Regexp, source string, want func(claim string) []int) {
	t.Helper()
	root, ex := repo(t)
	files, err := MarkdownFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, f := range files {
		if strings.HasPrefix(f, "templates/") { // scaffolded into user projects
			continue
		}
		for i, line := range ProseLines(read(t, root, f)) {
			for _, m := range re.FindAllStringSubmatch(line, -1) {
				seen++
				ok := false
				for _, w := range want(m[0]) {
					ok = ok || claimValue(m[1]) == w
				}
				if !ok && !ex.Allows(check, f, m[0]) {
					t.Errorf("%s:%d: %q contradicts %s %v", f, i+1, m[0], source, want(m[0]))
				}
			}
		}
	}
	t.Logf("%d %s claims checked against %s", seen, check, source)
}

var moduleClaim = regexp.MustCompile(`(?i)\b(\d+)\s+(?:(?:independent|modular|foundational|pure-go|core|domain|go|library|and)\s+)+(?:modules|packages)\b`)

// TestModuleCountClaims ties every "N ... modules/packages" claim to go.work.
func TestModuleCountClaims(t *testing.T) {
	root, _ := repo(t)
	mods, _, err := LoadModules(root)
	if err != nil {
		t.Fatal(err)
	}
	pkgs := 0
	for _, m := range mods {
		pkgs += len(m.Packages)
	}
	// "N modules" must equal the Core module count. Older prose uses
	// "packages" for modules, so a "packages" claim may state either the
	// module count or the package count from the generated inventory.
	countClaims(t, "module-count", moduleClaim, "go.work (modules, packages)", func(claim string) []int {
		if strings.HasSuffix(strings.ToLower(claim), "packages") {
			return []int{len(mods), pkgs}
		}
		return []int{len(mods)}
	})
}

var workloadClaim = regexp.MustCompile(`(?i)\b(\d+|one|two|three|four|five|six|seven|eight|nine|ten)\s+(?:(?:unified|software|supported|canonical)\s+)*workload(?:s|\s+kinds|\s+targets)\b`)

// TestWorkloads ties workload pages and counts to telemetry.Workload constants.
func TestWorkloads(t *testing.T) {
	root, _ := repo(t)
	kinds, err := StringConsts(filepath.Join(root, WorkloadsFile), "Workload")
	if err != nil {
		t.Fatal(err)
	}
	if len(kinds) == 0 {
		t.Fatal("no telemetry.Workload constants found in " + WorkloadsFile)
	}
	index := string(read(t, root, "docs/workloads/index.md"))
	for _, k := range kinds {
		page := "docs/workloads/" + k + ".md"
		if _, err := os.Stat(filepath.Join(root, page)); err != nil {
			t.Errorf("workload %q has no page %s", k, page)
		}
		if !strings.Contains(index, "("+k+".md)") && !strings.Contains(index, "(./"+k+".md)") {
			t.Errorf("docs/workloads/index.md does not link %s.md", k)
		}
	}
	countClaims(t, "workload-count", workloadClaim, "telemetry.Workload constants", func(string) []int { return []int{len(kinds)} })
}

var importLine = regexp.MustCompile("(?m)^Import:\\s*`([^`]+)`")

// CoreImportPrefix is the module path root of every Core module (go.work
// member), e.g. pkg.krewire.com/go/core/errors lives in core/errors.
const CoreImportPrefix = "pkg.krewire.com/go/"

// TestModulePageImports checks the "Import:" line of every module reference
// page: Core paths (pkg.krewire.com/go/...) must exist in this repository;
// sibling paths (github.com/krewire/<repo>/...) must name a known repository
// and, when its checkout is present, an existing directory.
func TestModulePageImports(t *testing.T) {
	root, ex := repo(t)
	files, err := MarkdownFiles(filepath.Join(root, "docs/modules"))
	if err != nil {
		t.Fatal(err)
	}
	siblings := map[string]bool{"ui": true, "ts": true, "krew": true, "cloud": true, "auth": true, "dash": true, "course": true, "note": true}
	for _, f := range files {
		rel := "docs/modules/" + f
		for _, m := range importLine.FindAllStringSubmatch(string(read(t, root, rel)), -1) {
			imp := m[1]
			var problem string
			if sub, ok := strings.CutPrefix(imp, CoreImportPrefix); ok {
				if !isPackageOrModule(filepath.Join(root, sub)) {
					problem = "no Go package or module at " + sub
				}
				if problem != "" && !ex.Allows("import", rel, imp) {
					t.Errorf("%s: import %q: %s", rel, imp, problem)
				}
				continue
			}
			rest, ok := strings.CutPrefix(imp, "github.com/krewire/")
			if !ok {
				t.Errorf("%s: import %q is neither a Core path (%s...) nor a github.com/krewire sibling", rel, imp, CoreImportPrefix)
				continue
			}
			repoName, sub, _ := strings.Cut(rest, "/")
			switch {
			case repoName == "krewire" || repoName == "go":
				problem = "Core packages are imported as " + CoreImportPrefix + "<module>/<package>"
			case !siblings[repoName]:
				problem = "unknown repository " + repoName
			default:
				dir := filepath.Join(root, "..", repoName, sub)
				if _, err := os.Stat(filepath.Join(root, "..", repoName)); err == nil && !isPackageOrModule(dir) {
					problem = fmt.Sprintf("no Go package at ../%s/%s", repoName, sub)
				}
			}
			if problem != "" && !ex.Allows("import", rel, imp) {
				t.Errorf("%s: import %q: %s", rel, imp, problem)
			}
		}
	}
}

// isPackageOrModule reports whether dir holds non-test Go files, a go.mod,
// or (for a repository root) a go.work.
func isPackageOrModule(dir string) bool {
	for _, f := range []string{"go.mod", "go.work"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err == nil {
			return true
		}
	}
	return hasGoFiles(dir)
}

func hasGoFiles(dir string) bool {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".go") && !strings.HasSuffix(e.Name(), "_test.go") {
			return true
		}
	}
	return false
}

// TestExceptionRegister keeps the exception register owned, dated, and used.
func TestExceptionRegister(t *testing.T) {
	_, ex := repo(t)
	for _, p := range ex.Validate(time.Now()) {
		t.Error(p)
	}
}

var moduleCatalogHeading = regexp.MustCompile(`(?m)^## \d+\. [^\n]*Module Catalog`)

var catalogRow = regexp.MustCompile("^\\|\\s*`([a-z0-9/]+)`\\s*\\|")

// TestModuleCatalogTable keeps the hand-written catalog table in
// docs/modules/index.md section 4 in step with go.work: every Core module
// has a row and every row names a Core module or one of its packages.
func TestModuleCatalogTable(t *testing.T) {
	root, _ := repo(t)
	mods, _, err := LoadModules(root)
	if err != nil {
		t.Fatal(err)
	}
	core := map[string]bool{}
	for _, m := range mods {
		core[m.Dir] = true
	}
	src := string(read(t, root, "docs/modules/index.md"))
	start := moduleCatalogHeading.FindStringIndex(src)
	if start == nil {
		t.Fatal("docs/modules/index.md: the Module Catalog section (a \"## N. ... Module Catalog ...\" heading) was not found")
	}
	section := src[start[0]:]
	if end := strings.Index(section[3:], "\n## "); end >= 0 {
		section = section[:end+3]
	}
	rows := map[string]bool{}
	for _, line := range strings.Split(section, "\n") {
		m := catalogRow.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		name := m[1]
		rows[name] = true
		inCore := false
		for dir := range core {
			inCore = inCore || name == dir || strings.HasPrefix(name, dir+"/")
		}
		if !inCore || !isPackageOrModule(filepath.Join(root, name)) {
			t.Errorf("catalog row %q is not a Core module or package (move it to the sibling section)", name)
		}
	}
	for _, m := range mods {
		if !rows[m.Dir] {
			t.Errorf("workspace module %q has no row in the Module Catalog section of docs/modules/index.md", m.Dir)
		}
	}
}

func writeReport(path string) error {
	report.Commit = os.Getenv("GITHUB_SHA")
	if report.Commit == "" {
		if out, err := exec.Command("git", "-C", sharedRoot, "rev-parse", "HEAD").Output(); err == nil {
			report.Commit = strings.TrimSpace(string(out))
		}
	}
	report.Version = os.Getenv("DOCSCHECK_VERSION")
	report.Strict = strict()
	if out, err := exec.Command("go", "version").Output(); err == nil {
		report.Toolchain["go"] = strings.TrimSpace(string(out))
	}
	return report.Write(path)
}
