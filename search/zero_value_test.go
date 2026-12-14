package search

import (
	"context"
	"testing"
)

func TestZeroValueMemoryEngine(t *testing.T) {
	var eng MemoryEngine
	if err := eng.Index(context.Background(), "idx", Document{ID: "1", Fields: map[string]any{"title": "krewire"}}); err != nil {
		t.Fatalf("Index: %v", err)
	}
	res, err := eng.Search(context.Background(), "idx", "krewire", 10)
	if err != nil || res.Total != 1 {
		t.Fatalf("Search = (%+v, %v)", res, err)
	}
}
