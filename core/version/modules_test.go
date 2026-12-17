package version

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestModuleVersionsMatchesGoWork(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "go.work"))
	if err != nil {
		t.Fatalf("read ../go.work: %v", err)
	}

	inGoWork := make(map[string]bool)
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "./") {
			mod := strings.TrimPrefix(trimmed, "./")
			inGoWork[mod] = true
		}
	}

	if len(inGoWork) == 0 {
		t.Fatal("no local modules found in ../go.work")
	}

	for mod := range inGoWork {
		if _, ok := ModuleVersion(mod); !ok {
			t.Errorf("module %q in go.work is missing from ModuleVersions", mod)
		}
	}

	for mod := range ModuleVersions {
		if !inGoWork[mod] {
			t.Errorf("module %q in ModuleVersions is not listed in go.work", mod)
		}
	}
}

func TestModuleVersionLookup(t *testing.T) {
	v, ok := ModuleVersion("core/version")
	if !ok {
		t.Fatal("expected version module to be registered")
	}
	if v.String() != CurrentVersion.String() {
		t.Fatalf("version module = %s, want %s", v, CurrentVersion)
	}

	if v, ok := ModuleVersion("./cmd/krewire-go"); !ok || v.Major != 0 {
		t.Fatalf("expected ./cmd/krewire-go to resolve, got (%v, %v)", v, ok)
	}

	if _, ok := ModuleVersion("nonexistent-module"); ok {
		t.Fatal("expected nonexistent-module to return false")
	}
}

func TestModuleTagAndParseModuleTag(t *testing.T) {
	v := MustParseVersion("0.3.1-canary.2")
	cases := []struct {
		mod string
		tag string
	}{
		{"orm", "orm/v0.3.1-canary.2"},
		{"./orm", "orm/v0.3.1-canary.2"},
		{"cmd/go-krewire", "cmd/go-krewire/v0.3.1-canary.2"},
	}

	for _, tc := range cases {
		got := ModuleTag(tc.mod, v)
		if got != tc.tag {
			t.Errorf("ModuleTag(%q, %s) = %q, want %q", tc.mod, v, got, tc.tag)
		}
		mod, parsed, ok := ParseModuleTag(got)
		if !ok {
			t.Errorf("ParseModuleTag(%q) returned ok=false", got)
			continue
		}
		wantMod := strings.TrimPrefix(tc.mod, "./")
		if mod != wantMod || parsed.String() != v.String() {
			t.Errorf("ParseModuleTag(%q) = (%q, %s), want (%q, %s)", got, mod, parsed, wantMod, v)
		}
	}

	invalid := []string{"", "v0.2.0", "/v0.2.0", "orm/0.2.0", "orm/vbad"}
	for _, tag := range invalid {
		if _, _, ok := ParseModuleTag(tag); ok {
			t.Errorf("ParseModuleTag(%q) = ok=true, want false", tag)
		}
	}
}
