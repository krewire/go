package feature

import (
	"context"
	"testing"
)

func TestZeroValueManagerAndStore(t *testing.T) {
	var st MemoryStore
	if err := st.Set(context.Background(), "f", "u1", true); err != nil {
		t.Fatalf("MemoryStore.Set: %v", err)
	}

	var mgr Manager
	mgr.Define("beta", func(context.Context, string) (any, error) { return true, nil })
	ok, err := mgr.Active(context.Background(), "beta", "u1")
	if err != nil || !ok {
		t.Fatalf("Manager.Active = (%v, %v)", ok, err)
	}
}
