package storage

import (
	"context"
	"testing"
)

func TestStorageDXHelpers(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()

	ok, err := Exists(ctx, s, "missing.txt")
	if err != nil || ok {
		t.Fatalf("Exists(missing) = (%v, %v)", ok, err)
	}

	if err := PutString(ctx, s, "hello.txt", "world"); err != nil {
		t.Fatalf("PutString: %v", err)
	}
	if ok, err := Exists(ctx, s, "hello.txt"); err != nil || !ok {
		t.Fatalf("Exists(hello.txt) = (%v, %v)", ok, err)
	}
	gotStr, err := GetString(ctx, s, "hello.txt")
	if err != nil || gotStr != "world" {
		t.Fatalf("GetString = (%q, %v)", gotStr, err)
	}

	type item struct {
		ID int `json:"id"`
	}
	if err := PutJSON(ctx, s, "item.json", item{ID: 7}); err != nil {
		t.Fatalf("PutJSON: %v", err)
	}
	gotItem, err := GetJSON[item](ctx, s, "item.json")
	if err != nil || gotItem.ID != 7 {
		t.Fatalf("GetJSON = (%+v, %v)", gotItem, err)
	}

	kv := NewMemoryKV()
	if err := KVPutJSON(ctx, kv, "k1", item{ID: 9}); err != nil {
		t.Fatalf("KVPutJSON: %v", err)
	}
	gotKV, found, err := KVGetJSON[item](ctx, kv, "k1")
	if err != nil || !found || gotKV.ID != 9 {
		t.Fatalf("KVGetJSON = (%+v, %v, %v)", gotKV, found, err)
	}
}
