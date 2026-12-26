package scaffold

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMakeArtifact_Module(t *testing.T) {
	root := t.TempDir()
	if err := MakeArtifact(root, "module", "Orders"); err != nil {
		t.Fatalf("MakeArtifact module failed: %v", err)
	}

	expected := []string{
		"app/modules/orders/module.go",
		"app/modules/orders/entity.go",
		"app/modules/orders/model.go",
		"app/modules/orders/dto.go",
		"app/modules/orders/store.go",
		"app/modules/orders/service.go",
		"app/modules/orders/handler.go",
		"app/modules/orders/orders_test.go",
	}
	for _, rel := range expected {
		if _, err := os.Stat(filepath.Join(root, rel)); err != nil {
			t.Errorf("expected %s to exist: %v", rel, err)
		}
	}

	handlerSrc, err := os.ReadFile(filepath.Join(root, "app/modules/orders/handler.go"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"app.BaseController", "app.Router", "app.Request", "app.Response"} {
		if !strings.Contains(string(handlerSrc), want) {
			t.Errorf("generated handler.go missing %q", want)
		}
	}

	moduleSrc, err := os.ReadFile(filepath.Join(root, "app/modules/orders/module.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(moduleSrc), `a.RegisterController("/api/orders", m.handler)`) {
		t.Errorf("generated module.go missing RegisterController wiring: %s", string(moduleSrc))
	}

	serviceSrc, err := os.ReadFile(filepath.Join(root, "app/modules/orders/service.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(serviceSrc), "var _ app.Service = (*Service)(nil)") {
		t.Errorf("generated service.go missing app.Service conformance assertion")
	}

	if err := MakeArtifact(root, "module", "Orders"); err == nil {
		t.Fatal("expected duplicate module generation to fail")
	}
}
