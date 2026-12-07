package secrets

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"sync"
	"time"
)

var (
	envPattern    = regexp.MustCompile(`\$\{env:([a-zA-Z_0-9]+)\}`)
	secretPattern = regexp.MustCompile(`\$\{secret:([a-zA-Z_0-9]+)\}`)
)

// SecretStore provides persistence and lifecycle for secret values.
type SecretStore interface {
	Get(ctx context.Context, name string) (string, error)
	Set(ctx context.Context, name, value string) error
	Rotate(ctx context.Context, name, newValue string) error
}

// MemorySecretStore stores secrets in memory with rotation support.
type MemorySecretStore struct {
	mu      sync.RWMutex
	secrets map[string]string
}

// NewMemorySecretStore creates an in-memory secret store.
func NewMemorySecretStore() *MemorySecretStore {
	return &MemorySecretStore{
		secrets: make(map[string]string),
	}
}

func (s *MemorySecretStore) Get(_ context.Context, name string) (string, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	val, ok := s.secrets[name]
	if !ok {
		return "", fmt.Errorf("secret %q not found", name)
	}
	return val, nil
}

func (s *MemorySecretStore) Set(_ context.Context, name, value string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.secrets[name] = value
	return nil
}

func (s *MemorySecretStore) Rotate(ctx context.Context, name, newValue string) error {
	return s.Set(ctx, name, newValue)
}

// RotationCallback is called when a secret has been rotated.
type RotationCallback func(name, oldValue, newValue string)

// Manager coordinates secret expansion and scheduled rotation per ADR-D1F3N.
type Manager struct {
	store     SecretStore
	mu        sync.RWMutex
	callbacks []RotationCallback
}

// NewManager creates a secret manager.
func NewManager(store SecretStore) *Manager {
	if store == nil {
		store = NewMemorySecretStore()
	}
	return &Manager{
		store: store,
	}
}

// OnRotate registers a callback notified when secrets rotate.
func (m *Manager) OnRotate(cb RotationCallback) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.callbacks = append(m.callbacks, cb)
}

// Resolve replaces all ${env:NAME} and ${secret:NAME} references in the input string.
func (m *Manager) Resolve(ctx context.Context, template string) (string, error) {
	// 1. Resolve ${env:NAME} references from system environment
	resolved := envPattern.ReplaceAllStringFunc(template, func(match string) string {
		sub := envPattern.FindStringSubmatch(match)
		if len(sub) > 1 {
			return os.Getenv(sub[1])
		}
		return match
	})

	// 2. Resolve ${secret:NAME} references from SecretStore
	var resolveErr error
	resolved = secretPattern.ReplaceAllStringFunc(resolved, func(match string) string {
		if resolveErr != nil {
			return match
		}
		sub := secretPattern.FindStringSubmatch(match)
		if len(sub) > 1 {
			val, err := m.store.Get(ctx, sub[1])
			if err != nil {
				resolveErr = err
				return match
			}
			return val
		}
		return match
	})

	if resolveErr != nil {
		return "", resolveErr
	}
	return resolved, nil
}

// Rotate updates a secret and triggers all registered rotation callbacks.
func (m *Manager) Rotate(ctx context.Context, name, newValue string) error {
	oldVal, _ := m.store.Get(ctx, name)
	if err := m.store.Rotate(ctx, name, newValue); err != nil {
		return err
	}

	m.mu.RLock()
	cbs := append([]RotationCallback(nil), m.callbacks...)
	m.mu.RUnlock()

	for _, cb := range cbs {
		cb(name, oldVal, newValue)
	}
	return nil
}

// ScheduleRotation initiates a background loop rotating a secret at periodic intervals.
func (m *Manager) ScheduleRotation(ctx context.Context, name string, interval time.Duration, generator func() string) {
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				newVal := generator()
				_ = m.Rotate(ctx, name, newVal)
			}
		}
	}()
}
