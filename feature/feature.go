// Package feature provides pure-Go feature flags and progressive rollout
// evaluation with in-memory and storage.KV persistence stores.
package feature

import (
	"context"
	"encoding/json"
	"hash/fnv"
	"strings"
	"sync"

	"github.com/krewire/krewire/storage"
)

const globalScope = "*"

// Resolver computes a feature flag value for a scope (e.g. user ID or tenant ID).
type Resolver func(ctx context.Context, scope string) (any, error)

// Store persists evaluated feature flag values per flag and scope.
type Store interface {
	Get(ctx context.Context, flag, scope string) (any, bool, error)
	Set(ctx context.Context, flag, scope string, val any) error
	Forget(ctx context.Context, flag, scope string) error
	Purge(ctx context.Context, flag string) error
}

// MemoryStore is an in-memory Store safe for concurrent use.
type MemoryStore struct {
	mu   sync.RWMutex
	data map[string]map[string]any
}

// NewMemoryStore constructs an empty MemoryStore.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{data: make(map[string]map[string]any)}
}

func (m *MemoryStore) Get(_ context.Context, flag, scope string) (any, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	byScope, ok := m.data[flag]
	if !ok {
		return nil, false, nil
	}
	v, ok := byScope[scope]
	return v, ok, nil
}

func (m *MemoryStore) Set(_ context.Context, flag, scope string, val any) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = make(map[string]map[string]any)
	}
	if _, ok := m.data[flag]; !ok {
		m.data[flag] = make(map[string]any)
	}
	m.data[flag][scope] = val
	return nil
}

func (m *MemoryStore) Forget(_ context.Context, flag, scope string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if byScope, ok := m.data[flag]; ok {
		delete(byScope, scope)
	}
	return nil
}

func (m *MemoryStore) Purge(_ context.Context, flag string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.data, flag)
	return nil
}

// KVStore persists feature flag values in a storage.KV backend.
type KVStore struct {
	kv     storage.KV
	prefix string
}

// NewKVStore creates a Store backed by kv with an optional key prefix.
func NewKVStore(kv storage.KV, prefix string) *KVStore {
	if prefix == "" {
		prefix = "feature:"
	}
	return &KVStore{kv: kv, prefix: prefix}
}

func (k *KVStore) key(flag, scope string) string {
	return k.prefix + flag + ":" + scope
}

func (k *KVStore) Get(ctx context.Context, flag, scope string) (any, bool, error) {
	raw, ok, err := k.kv.Get(ctx, k.key(flag, scope))
	if err != nil || !ok {
		return nil, false, err
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, false, err
	}
	return v, true, nil
}

func (k *KVStore) Set(ctx context.Context, flag, scope string, val any) error {
	b, err := json.Marshal(val)
	if err != nil {
		return err
	}
	return k.kv.Put(ctx, k.key(flag, scope), b)
}

func (k *KVStore) Forget(ctx context.Context, flag, scope string) error {
	return k.kv.Delete(ctx, k.key(flag, scope))
}

func (k *KVStore) Purge(ctx context.Context, flag string) error {
	keys, err := k.kv.List(ctx, k.prefix+flag+":")
	if err != nil {
		return err
	}
	for _, key := range keys {
		if strings.HasPrefix(key, k.prefix+flag+":") {
			if err := k.kv.Delete(ctx, key); err != nil {
				return err
			}
		}
	}
	return nil
}

// Manager evaluates and caches feature flags.
type Manager struct {
	mu        sync.RWMutex
	store     Store
	resolvers map[string]Resolver
}

// NewManager creates a Manager using store (defaults to MemoryStore if nil).
func NewManager(store Store) *Manager {
	if store == nil {
		store = NewMemoryStore()
	}
	return &Manager{
		store:     store,
		resolvers: make(map[string]Resolver),
	}
}

func (m *Manager) ensureInit() Store {
	m.mu.Lock()
	if m.store == nil {
		m.store = NewMemoryStore()
	}
	if m.resolvers == nil {
		m.resolvers = make(map[string]Resolver)
	}
	st := m.store
	m.mu.Unlock()
	return st
}

// Define registers a flag resolver.
func (m *Manager) Define(flag string, resolver Resolver) {
	m.mu.Lock()
	if m.resolvers == nil {
		m.resolvers = make(map[string]Resolver)
	}
	m.resolvers[flag] = resolver
	m.mu.Unlock()
}

// DefinePercent registers a deterministic percentage rollout (0..100) per scope.
func (m *Manager) DefinePercent(flag string, percent int) {
	m.Define(flag, func(_ context.Context, scope string) (any, error) {
		if percent <= 0 {
			return false, nil
		}
		if percent >= 100 {
			return true, nil
		}
		h := fnv.New32a()
		_, _ = h.Write([]byte(flag + ":" + scope))
		bucket := int(h.Sum32() % 100)
		return bucket < percent, nil
	})
}

// Value returns the flag's value for scope, resolving and caching it if absent.
func (m *Manager) Value(ctx context.Context, flag, scope string) (any, error) {
	store := m.ensureInit()
	if scope == "" {
		scope = globalScope
	}
	if v, ok, err := store.Get(ctx, flag, scope); err != nil {
		return nil, err
	} else if ok {
		return v, nil
	}

	// Check global override if querying a specific scope.
	if scope != globalScope {
		if v, ok, err := store.Get(ctx, flag, globalScope); err != nil {
			return nil, err
		} else if ok {
			return v, nil
		}
	}

	m.mu.RLock()
	resolver := m.resolvers[flag]
	m.mu.RUnlock()

	if resolver == nil {
		return false, nil
	}
	val, err := resolver(ctx, scope)
	if err != nil {
		return nil, err
	}
	if err := store.Set(ctx, flag, scope, val); err != nil {
		return nil, err
	}
	return val, nil
}

// Active reports whether flag is truthy for scope.
func (m *Manager) Active(ctx context.Context, flag, scope string) (bool, error) {
	val, err := m.Value(ctx, flag, scope)
	if err != nil {
		return false, err
	}
	return isTruthy(val), nil
}

// Activate sets flag to true for scope.
func (m *Manager) Activate(ctx context.Context, flag, scope string) error {
	store := m.ensureInit()
	if scope == "" {
		scope = globalScope
	}
	return store.Set(ctx, flag, scope, true)
}

// Deactivate sets flag to false for scope.
func (m *Manager) Deactivate(ctx context.Context, flag, scope string) error {
	store := m.ensureInit()
	if scope == "" {
		scope = globalScope
	}
	return store.Set(ctx, flag, scope, false)
}

// ActivateForEveryone purges per-scope overrides and sets a global value.
func (m *Manager) ActivateForEveryone(ctx context.Context, flag string, val any) error {
	store := m.ensureInit()
	if err := store.Purge(ctx, flag); err != nil {
		return err
	}
	return store.Set(ctx, flag, globalScope, val)
}

// Forget removes any cached/overridden value for flag and scope.
func (m *Manager) Forget(ctx context.Context, flag, scope string) error {
	store := m.ensureInit()
	if scope == "" {
		scope = globalScope
	}
	return store.Forget(ctx, flag, scope)
}

// For returns a Scoped evaluator bound to scope.
func (m *Manager) For(scope string) *Scoped {
	return &Scoped{mgr: m, scope: scope}
}

// Scoped evaluates flags for a fixed scope.
type Scoped struct {
	mgr   *Manager
	scope string
}

// Active reports whether flag is active for this scope.
func (s *Scoped) Active(ctx context.Context, flag string) (bool, error) {
	return s.mgr.Active(ctx, flag, s.scope)
}

// Value returns the flag value for this scope.
func (s *Scoped) Value(ctx context.Context, flag string) (any, error) {
	return s.mgr.Value(ctx, flag, s.scope)
}

func isTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case int:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != "" && x != "false" && x != "0"
	default:
		return true
	}
}
