package data_test

import (
	"context"
	"testing"
	"time"

	"pkg.krewire.com/go/app/data"
)

func TestMemoryCachePort(t *testing.T) {
	c := data.NewMemoryCache()
	defer func() { _ = c.Close() }()

	ctx := context.Background()
	if err := c.SetString(ctx, "key", "value", time.Minute); err != nil {
		t.Fatalf("SetString: %v", err)
	}
	got, err := c.GetString(ctx, "key")
	if err != nil || got != "value" {
		t.Fatalf("GetString = (%q, %v), want (value, nil)", got, err)
	}
	if err := c.Delete(ctx, "key"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	has, err := c.Has(ctx, "key")
	if err != nil || has {
		t.Fatalf("Has after Delete = (%v, %v), want (false, nil)", has, err)
	}
}
