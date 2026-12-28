package view_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/krewire/ui/web/node"
	fwui "pkg.krewire.com/go/app/view"
	"pkg.krewire.com/go/web/router"
)

func TestUIBuildMountAndRender(t *testing.T) {
	html, err := fwui.RenderNode(context.Background(), node.Badge(node.BadgeProps{Variant: "primary"}, node.Text("OK")))
	if err != nil || !strings.Contains(html, "OK") {
		t.Fatalf("RenderNode = (%q, %v)", html, err)
	}

	root := t.TempDir()
	_ = os.MkdirAll(filepath.Join(root, "layouts"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "layouts", "Base.kiw"), []byte("<!doctype html><html><body>{{.Content}}</body></html>"), 0o644)
	_ = os.MkdirAll(filepath.Join(root, "pages"), 0o755)
	_ = os.WriteFile(filepath.Join(root, "pages", "index.kiw"), []byte("---\ntitle: Home\nlayout: Base\n---\n<h1>UI Test</h1>\n"), 0o644)

	outDir := filepath.Join(root, ".krewire", "build")
	written, err := fwui.BuildSite(root, outDir)
	if err != nil || len(written) == 0 {
		t.Fatalf("BuildSite = (%d, %v)", len(written), err)
	}

	r := router.New()
	if _, err := fwui.MountSite(r, root); err != nil {
		t.Fatalf("MountSite: %v", err)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "UI Test") {
		t.Fatalf("MountSite GET / = (%d, %q)", rec.Code, rec.Body.String())
	}
}
