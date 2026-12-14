package feature

import (
	"context"
	"testing"

	"github.com/krewire/krewire/storage"
)

func TestManagerDefineAndOverrides(t *testing.T) {
	ctx := context.Background()
	mgr := NewManager(NewMemoryStore())

	calls := 0
	mgr.Define("new-ui", func(_ context.Context, scope string) (any, error) {
		calls++
		return scope == "user-1", nil
	})

	active, err := mgr.For("user-1").Active(ctx, "new-ui")
	if err != nil || !active {
		t.Fatalf("user-1 Active = (%v, %v), want (true, nil)", active, err)
	}
	// Second call must hit store cache.
	active2, _ := mgr.For("user-1").Active(ctx, "new-ui")
	if !active2 || calls != 1 {
		t.Fatalf("expected cached evaluation; calls=%d", calls)
	}

	if err := mgr.Activate(ctx, "new-ui", "user-2"); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	if ok, _ := mgr.For("user-2").Active(ctx, "new-ui"); !ok {
		t.Fatal("expected user-2 to be active after Activate")
	}
	if err := mgr.Deactivate(ctx, "new-ui", "user-2"); err != nil {
		t.Fatalf("Deactivate: %v", err)
	}
	if ok, _ := mgr.For("user-2").Active(ctx, "new-ui"); ok {
		t.Fatal("expected user-2 to be inactive after Deactivate")
	}
}

func TestKVStoreAndPercentRollout(t *testing.T) {
	ctx := context.Background()
	kv := storage.NewMemoryKV()
	mgr := NewManager(NewKVStore(kv, ""))

	mgr.DefinePercent("beta-api", 50)
	first, err := mgr.Active(ctx, "beta-api", "tenant-42")
	if err != nil {
		t.Fatalf("Active: %v", err)
	}
	second, err := mgr.Active(ctx, "beta-api", "tenant-42")
	if err != nil || first != second {
		t.Fatalf("expected deterministic rollout, got %v vs %v", first, second)
	}

	if err := mgr.ActivateForEveryone(ctx, "beta-api", true); err != nil {
		t.Fatalf("ActivateForEveryone: %v", err)
	}
	if ok, _ := mgr.Active(ctx, "beta-api", "tenant-999"); !ok {
		t.Fatal("expected global override to be active")
	}
}
