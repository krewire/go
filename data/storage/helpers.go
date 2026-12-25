package storage

import (
	"context"
	"encoding/json"
	"errors"
	"os"
)

// Exists reports whether key exists in s.
func Exists(ctx context.Context, s Store, key string) (bool, error) {
	var err error
	if cs, ok := s.(ContextStore); ok {
		_, err = cs.StatContext(ctx, key)
	} else {
		_, err = s.Stat(key)
	}
	if err == nil {
		return true, nil
	}
	if errors.Is(err, ErrNotFound) || errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// PutString writes a UTF-8 string under key.
func PutString(ctx context.Context, s Store, key, val string) error {
	if cs, ok := s.(ContextStore); ok {
		return cs.PutContext(ctx, key, []byte(val))
	}
	return s.Put(key, []byte(val))
}

// GetString reads key as a UTF-8 string.
func GetString(ctx context.Context, s Store, key string) (string, error) {
	var (
		b   []byte
		err error
	)
	if cs, ok := s.(ContextStore); ok {
		b, err = cs.GetContext(ctx, key)
	} else {
		b, err = s.Get(key)
	}
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// PutJSON marshals val as JSON and writes it under key.
func PutJSON[T any](ctx context.Context, s Store, key string, val T) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	if cs, ok := s.(ContextStore); ok {
		return cs.PutContext(ctx, key, b)
	}
	return s.Put(key, b)
}

// GetJSON reads key and unmarshals its JSON payload into T.
func GetJSON[T any](ctx context.Context, s Store, key string) (T, error) {
	var (
		zero T
		b    []byte
		err  error
	)
	if cs, ok := s.(ContextStore); ok {
		b, err = cs.GetContext(ctx, key)
	} else {
		b, err = s.Get(key)
	}
	if err != nil {
		return zero, err
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return zero, err
	}
	return out, nil
}

// KVPutJSON marshals val as JSON and stores it in kv under key.
func KVPutJSON[T any](ctx context.Context, kv KV, key string, val T) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return kv.Put(ctx, key, b)
}

// KVGetJSON retrieves key from kv and unmarshals its JSON payload into T.
func KVGetJSON[T any](ctx context.Context, kv KV, key string) (T, bool, error) {
	var zero T
	b, ok, err := kv.Get(ctx, key)
	if err != nil || !ok {
		return zero, false, err
	}
	var out T
	if err := json.Unmarshal(b, &out); err != nil {
		return zero, false, err
	}
	return out, true, nil
}
