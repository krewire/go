package cache

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCacheJSONAndPullHelpers(t *testing.T) {
	ctx := context.Background()
	c := NewMemory()
	defer c.Close()

	type profile struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}

	calls := 0
	got, err := RememberJSON(ctx, c, "user:1", time.Minute, func(context.Context) (profile, error) {
		calls++
		return profile{ID: 1, Name: "Ada"}, nil
	})
	if err != nil || got.Name != "Ada" {
		t.Fatalf("RememberJSON = (%+v, %v)", got, err)
	}
	// Second call hits cache.
	got2, err := RememberJSON(ctx, c, "user:1", time.Minute, func(context.Context) (profile, error) {
		calls++
		return profile{}, nil
	})
	if err != nil || got2.Name != "Ada" || calls != 1 {
		t.Fatalf("expected cache hit; calls=%d, got=%+v", calls, got2)
	}

	pulled, err := PullJSON[profile](ctx, c, "user:1")
	if err != nil || pulled.ID != 1 {
		t.Fatalf("PullJSON = (%+v, %v)", pulled, err)
	}
	if _, err := GetJSON[profile](ctx, c, "user:1"); !errors.Is(err, ErrCacheMiss) {
		t.Fatalf("expected ErrCacheMiss after Pull, got %v", err)
	}
}
