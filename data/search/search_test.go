package search

import (
	"context"
	"testing"
)

func TestMemoryEngineSearch(t *testing.T) {
	ctx := context.Background()
	eng := NewMemoryEngine()

	err := eng.Index(ctx, "posts",
		Document{ID: "1", Fields: map[string]any{"title": "Go Concurrency", "body": "goroutines and channels"}},
		Document{ID: "2", Fields: map[string]any{"title": "Laravel Go", "body": "idiomatic Go web apps"}},
	)
	if err != nil {
		t.Fatalf("Index: %v", err)
	}

	res, err := eng.Search(ctx, "posts", "laravel go", 10)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}
	if res.Total != 2 || len(res.Hits) != 2 {
		t.Fatalf("hits = %+v", res)
	}
	if res.Hits[0].ID != "2" {
		t.Fatalf("expected doc 2 to rank first (matches both terms), got %s", res.Hits[0].ID)
	}

	_ = eng.Delete(ctx, "posts", "2")
	res, _ = eng.Search(ctx, "posts", "laravel", 10)
	if res.Total != 0 {
		t.Fatalf("expected 0 hits after Delete, got %d", res.Total)
	}
}
