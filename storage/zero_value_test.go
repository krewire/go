package storage

import (
	"context"
	"testing"
)

func TestZeroValueMemoryStoreAndKV(t *testing.T) {
	var s MemoryStore
	if err := s.Put("k", []byte("v")); err != nil {
		t.Fatalf("MemoryStore.Put: %v", err)
	}
	var kv MemoryKV
	if err := kv.Put(context.Background(), "k", []byte("v")); err != nil {
		t.Fatalf("MemoryKV.Put: %v", err)
	}
	if ok, err := kv.PutIfAbsent(context.Background(), "k", []byte("v2")); err != nil || ok {
		t.Fatalf("PutIfAbsent = (%v, %v)", ok, err)
	}
}
