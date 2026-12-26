package scaffold

import (
	"os"
	"path/filepath"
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

	if err := MakeArtifact(root, "module", "Orders"); err == nil {
		t.Fatal("expected duplicate module generation to fail")
	}
}
