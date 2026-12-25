package data_test

import (
	"context"
	"testing"

	"pkg.krewire.com/go/core"
	"pkg.krewire.com/go/data"
)

func TestUnifiedData(t *testing.T) {
	if data.NewQueryBuilder(nil) == nil {
		t.Fatal("expected non-nil QueryBuilder")
	}
	memFS := core.NewMemoryFS()
	if err := data.WriteFileAtomic(memFS, "hello.txt", []byte("hi"), 0o644); err != nil {
		t.Fatalf("WriteFileAtomic: %v", err)
	}
	got, err := data.ReadFile(memFS, "hello.txt")
	if err != nil || string(got) != "hi" {
		t.Fatalf("ReadFile: %q %v", string(got), err)
	}
	ms, err := data.NewMemoryStore()
	if err != nil || ms == nil {
		t.Fatalf("NewMemoryStore: %v", err)
	}
	kv := data.NewMemoryKV()
	ctx := context.Background()
	if err := data.KVPutJSON(ctx, kv, "k", map[string]string{"a": "b"}); err != nil {
		t.Fatalf("KVPutJSON: %v", err)
	}
	out, ok, err := data.KVGetJSON[map[string]string](ctx, kv, "k")
	if err != nil || !ok || out["a"] != "b" {
		t.Fatalf("KVGetJSON: %+v ok=%v err=%v", out, ok, err)
	}
}
