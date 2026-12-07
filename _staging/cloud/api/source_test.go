package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/krewire/services/auth/rbac"
)

func mkdirAll(t *testing.T, p string) string {
	t.Helper()
	if err := os.MkdirAll(p, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", p, err)
	}
	return p
}

func TestResolveSourceDir(t *testing.T) {
	root := t.TempDir()
	tenantDir := mkdirAll(t, filepath.Join(root, "ten_a", "app"))
	mkdirAll(t, filepath.Join(root, "ten_b", "secret"))
	outside := t.TempDir()
	realTenantDir, _ := filepath.EvalSymlinks(tenantDir)

	if err := os.Symlink(outside, filepath.Join(root, "ten_a", "escape")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := os.Symlink(filepath.Join(root, "ten_b", "secret"), filepath.Join(root, "ten_a", "cross")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if err := os.WriteFile(filepath.Join(root, "ten_a", "file"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	ok := []string{"app", "./app", "app/", tenantDir}
	for _, req := range ok {
		got, err := resolveSourceDir(root, "ten_a", req)
		if err != nil {
			t.Errorf("%q: unexpected error %v", req, err)
			continue
		}
		if got != realTenantDir {
			t.Errorf("%q: resolved to %q, want %q", req, got, realTenantDir)
		}
	}

	bad := []struct {
		root, tenant, req string
		want              error
	}{
		{"", "ten_a", "app", ErrSourceDeployDisabled},
		{root, "ten_a", "", ErrInvalidSourceDir},
		{root, "ten_a", "../ten_b/secret", ErrSourceOutsideRoot},
		{root, "ten_a", "app/../../ten_b/secret", ErrSourceOutsideRoot},
		{root, "ten_a", `app\..\..\ten_b`, ErrSourceOutsideRoot},
		{root, "ten_a", filepath.Join(root, "ten_b", "secret"), ErrSourceOutsideRoot},
		{root, "ten_a", "/etc", ErrSourceOutsideRoot},
		{root, "ten_a", outside, ErrSourceOutsideRoot},
		{root, "ten_a", "escape", ErrSourceOutsideRoot},
		{root, "ten_a", "cross", ErrSourceOutsideRoot},
		{root, "ten_a", "missing", ErrInvalidSourceDir},
		{root, "ten_a", "file", ErrInvalidSourceDir},
		{root, "../ten_b", "secret", ErrInvalidSourceDir},
		{root, "ten_missing", "app", ErrInvalidSourceDir},
		{root, "ten_a", "app\x00", ErrInvalidSourceDir},
	}
	for _, tc := range bad {
		_, err := resolveSourceDir(tc.root, tc.tenant, tc.req)
		if !errors.Is(err, tc.want) {
			t.Errorf("root=%q tenant=%q req=%q: got %v, want %v", tc.root, tc.tenant, tc.req, err, tc.want)
		}
	}
}

func TestResolveSourceDir_TenantDirSymlinkOutsideRoot(t *testing.T) {
	root := t.TempDir()
	outside := mkdirAll(t, filepath.Join(t.TempDir(), "app"))
	if err := os.Symlink(filepath.Dir(outside), filepath.Join(root, "ten_a")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	if _, err := resolveSourceDir(root, "ten_a", "app"); !errors.Is(err, ErrSourceOutsideRoot) {
		t.Fatalf("expected ErrSourceOutsideRoot, got %v", err)
	}
}

func TestAPI_Deploy_RejectsSourceOutsideTenantRoot(t *testing.T) {
	srv, sessionStore, _, store := setupAuthServer(t, false)
	handler := srv.Handler()

	tenant := store.CreateTenant("Root Org", "free")
	other := store.CreateTenant("Other Org", "free")
	proj, _ := store.CreateProject(tenant.ID, "App", "root-app", "app", nil)
	mkdirAll(t, filepath.Join(srv.sourceRoot, other.ID, "app"))
	sess := createTestSession(t, sessionStore, "sess_src", tenant.ID, rbac.RoleDeveloper.Name)

	for _, dir := range []string{"/etc", "../" + other.ID + "/app", filepath.Join(srv.sourceRoot, other.ID, "app"), ""} {
		body, _ := json.Marshal(map[string]string{"project_id": proj.ID, "source_dir": dir})
		req := httptest.NewRequest("POST", "/api/v1/deploy", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+sess.ID)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusForbidden && w.Code != http.StatusBadRequest {
			t.Errorf("source_dir %q: expected 403/400, got %d: %s", dir, w.Code, w.Body.String())
		}
	}
}

func TestAPI_Deploy_DisabledWithoutSourceRoot(t *testing.T) {
	srv, sessionStore, _, store := setupAuthServer(t, false)
	srv.sourceRoot = ""
	handler := srv.Handler()

	tenant := store.CreateTenant("No Root", "free")
	proj, _ := store.CreateProject(tenant.ID, "App", "noroot-app", "app", nil)
	sess := createTestSession(t, sessionStore, "sess_noroot", tenant.ID, rbac.RoleDeveloper.Name)

	body, _ := json.Marshal(map[string]string{"project_id": proj.ID, "source_dir": t.TempDir()})
	req := httptest.NewRequest("POST", "/api/v1/deploy", bytes.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+sess.ID)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Code != http.StatusForbidden {
		t.Fatalf("expected 403 when CLOUD_SOURCE_ROOT is unset, got %d: %s", w.Code, w.Body.String())
	}
}
