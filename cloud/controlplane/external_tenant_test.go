package controlplane

import (
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	_ "pkg.krewire.com/go/data/db/sqlite"
)

func testExternalTenantMapping(t *testing.T, store Store) {
	t.Helper()
	a1, err := store.GetOrCreateTenantByExternalID("auth:tenant:acme", "Acme Workspace", "pro")
	if err != nil {
		t.Fatalf("first lookup: %v", err)
	}
	if a1.ExternalID != "auth:tenant:acme" || a1.Plan != "pro" || a1.MaxProjects != 25 {
		t.Fatalf("unexpected tenant: %+v", a1)
	}
	a2, err := store.GetOrCreateTenantByExternalID("auth:tenant:acme", "Other Name", "free")
	if err != nil {
		t.Fatalf("second lookup: %v", err)
	}
	if a2.ID != a1.ID || a2.Name != "Acme Workspace" {
		t.Fatalf("expected the existing tenant %s, got %+v", a1.ID, a2)
	}
	b, err := store.GetOrCreateTenantByExternalID("auth:tenant:beta", "Beta", "free")
	if err != nil || b.ID == a1.ID {
		t.Fatalf("different external IDs must map to different tenants: %+v (%v)", b, err)
	}
	if got, err := store.GetTenant(a1.ID); err != nil || got.ExternalID != "auth:tenant:acme" {
		t.Fatalf("GetTenant must return the external ID: %+v (%v)", got, err)
	}
	if _, err := store.GetOrCreateTenantByExternalID("", "x", "free"); !errors.Is(err, ErrInvalidExternalID) {
		t.Fatalf("expected ErrInvalidExternalID, got %v", err)
	}

	var wg sync.WaitGroup
	ids := make([]string, 16)
	for i := range ids {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			ten, err := store.GetOrCreateTenantByExternalID("auth:user:race", "Race", "free")
			if err == nil {
				ids[i] = ten.ID
			}
		}(i)
	}
	wg.Wait()
	for _, id := range ids {
		if id == "" || id != ids[0] {
			t.Fatalf("concurrent lookups returned different tenants: %v", ids)
		}
	}
}

func TestMemoryStore_GetOrCreateTenantByExternalID(t *testing.T) {
	testExternalTenantMapping(t, NewMemoryStore())
}

func TestSQLiteStore_GetOrCreateTenantByExternalID(t *testing.T) {
	store, err := NewSQLiteStore(filepath.Join(t.TempDir(), "ext.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	testExternalTenantMapping(t, store)
}

func TestSQLiteStore_MigratesTenantExternalIDColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = legacy.Exec(`
		CREATE TABLE tenants (
			id TEXT PRIMARY KEY, name TEXT NOT NULL, plan TEXT NOT NULL,
			memory_limit_mb INTEGER NOT NULL, max_projects INTEGER NOT NULL,
			max_bandwidth_gb INTEGER NOT NULL DEFAULT 100, created_at TIMESTAMP NOT NULL);
		INSERT INTO tenants VALUES ('ten_legacy', 'Legacy', 'free', 512, 5, 100, ?);
	`, time.Now().UTC())
	if err != nil {
		t.Fatalf("seed legacy db: %v", err)
	}
	_ = legacy.Close()

	store, err := NewSQLiteStore(path)
	if err != nil {
		t.Fatalf("open legacy db: %v", err)
	}
	defer store.Close()

	old, err := store.GetTenant("ten_legacy")
	if err != nil || old.ExternalID != "" {
		t.Fatalf("legacy tenant unreadable after migration: %+v (%v)", old, err)
	}
	ten, err := store.GetOrCreateTenantByExternalID("auth:tenant:x", "X", "free")
	if err != nil || ten.ID == "ten_legacy" {
		t.Fatalf("mapping on migrated db failed: %+v (%v)", ten, err)
	}
}
