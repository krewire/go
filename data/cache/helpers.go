package cache

import (
	"context"
	"encoding/json"
	"time"
)

// NewMemory creates an in-memory cache with sensible defaults (no cleanup ticker
// required by the caller).
func NewMemory() *MemoryCache {
	return NewMemoryCache(0)
}

// GetJSON retrieves key from c and unmarshals its JSON payload into T.
func GetJSON[T any](ctx context.Context, c Cache, key string) (T, error) {
	var zero T
	b, err := c.Get(ctx, key)
	if err != nil {
		return zero, err
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return zero, err
	}
	return out, nil
}

// SetJSON marshals val as JSON and stores it under key for ttl.
func SetJSON[T any](ctx context.Context, c Cache, key string, val T, ttl time.Duration) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return c.Set(ctx, key, b, ttl)
}

// RememberJSON returns the cached JSON value for key or computes, caches, and
// returns it via fn on a cache miss.
func RememberJSON[T any](ctx context.Context, c Cache, key string, ttl time.Duration, fn func(context.Context) (T, error)) (T, error) {
	if out, err := GetJSON[T](ctx, c, key); err == nil {
		return out, nil
	}
	val, err := fn(ctx)
	if err != nil {
		var zero T
		return zero, err
	}
	if err := SetJSON(ctx, c, key, val, ttl); err != nil {
		var zero T
		return zero, err
	}
	return val, nil
}

// Pull retrieves key and deletes it from the cache.
func Pull(ctx context.Context, c Cache, key string) ([]byte, error) {
	b, err := c.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	_ = c.Delete(ctx, key)
	return b, nil
}

// PullJSON retrieves key as T and deletes it from the cache.
func PullJSON[T any](ctx context.Context, c Cache, key string) (T, error) {
	out, err := GetJSON[T](ctx, c, key)
	if err != nil {
		var zero T
		return zero, err
	}
	_ = c.Delete(ctx, key)
	return out, nil
}
