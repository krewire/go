package ssg_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pkg.krewire.com/go/web/server/ssg"
)

func TestConformance_Hydration_LoaderInjection(t *testing.T) {
	dir := t.TempDir()

	_ = os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module site\n\ngo 1.26\n"), 0o644)
	_ = os.MkdirAll(filepath.Join(dir, "layouts"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "layouts", "Base.kiw"), []byte("<!DOCTYPE html><html><head></head><body>{{.Content}}</body></html>"), 0o644)

	_ = os.MkdirAll(filepath.Join(dir, "components"), 0o755)
	_ = os.WriteFile(filepath.Join(dir, "components", "Widget.kiw"), []byte("<div><span>Widget</span></div>"), 0o644)

	_ = os.MkdirAll(filepath.Join(dir, "pages"), 0o755)
	pageContent := `---
title: Island Page
layout: Base
---
<Widget:svelte hydrate="load" />
`
	_ = os.WriteFile(filepath.Join(dir, "pages", "index.kiw"), []byte(pageContent), 0o644)

	site, err := ssg.LoadFromDir(dir)
	if err != nil {
		t.Fatalf("LoadFromDir failed: %v", err)
	}

	out := t.TempDir()
	created, err := site.Build(out)
	if err != nil {
		t.Fatalf("site.Build failed: %v", err)
	}

	indexHTML, err := os.ReadFile(filepath.Join(out, "index.html"))
	if err != nil {
		t.Fatalf("ReadFile index.html failed: %v", err)
	}

	htmlStr := string(indexHTML)
	loaderScript := `<script type="module" src="/assets/kui-islands.js"></script>`
	if !strings.Contains(htmlStr, loaderScript) {
		t.Errorf("expected kui-islands.js loader script injected before </body>, got:\n%s", htmlStr)
	}

	if strings.Count(htmlStr, "kui-islands.js") != 1 {
		t.Errorf("expected exactly 1 kui-islands.js reference, found %d", strings.Count(htmlStr, "kui-islands.js"))
	}

	foundAsset := false
	for _, c := range created {
		if c == ssg.DefaultIslandsAssetPath {
			foundAsset = true
			break
		}
	}
	if !foundAsset {
		t.Errorf("expected %s in created asset list: %v", ssg.DefaultIslandsAssetPath, created)
	}
}
