package controlplane

import (
	"errors"
	"path/filepath"
	"testing"
)

func testSlugUniqueAcrossTenants(t *testing.T, store Store) {
	t.Helper()
	a := store.CreateTenant("A", "free")
	b := store.CreateTenant("B", "free")
	if _, err := store.CreateProject(a.ID, "Shop", "shop", "app", nil); err != nil {
		t.Fatalf("create in A: %v", err)
	}
	if _, err := store.CreateProject(b.ID, "Shop", "shop", "app", nil); !errors.Is(err, ErrSlugTaken) {
		t.Fatalf("expected ErrSlugTaken for another tenant, got %v", err)
	}
	if _, err := store.CreateProject(a.ID, "Shop 2", "shop", "app", nil); !errors.Is(err, ErrDuplicateSlug) {
		t.Fatalf("expected ErrDuplicateSlug within the tenant, got %v", err)
	}
	if got := store.ListProjects(b.ID); len(got) != 0 {
		t.Fatalf("rejected project was stored: %+v", got)
	}
}

func TestMemoryStore_SlugUniqueAcrossTenants(t *testing.T) {
	testSlugUniqueAcrossTenants(t, NewMemoryStore())
}

func TestSQLiteStore_SlugUniqueAcrossTenants(t *testing.T) {
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "slug.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	testSlugUniqueAcrossTenants(t, store)
}
