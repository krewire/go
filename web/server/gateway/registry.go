package gateway

import (
	"context"
	"errors"
	"sync"
)

// Service describes a registered upstream instance.
type Service struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Address string `json:"address"`
}

// Registry provides service discovery for gateway upstream routing.
type Registry interface {
	Register(ctx context.Context, svc Service) error
	Discover(ctx context.Context, name string) ([]Service, error)
}

// MemoryRegistry is a concurrency-safe in-memory Registry implementation.
type MemoryRegistry struct {
	mu       sync.RWMutex
	services map[string][]Service
}

// NewMemoryRegistry returns an empty MemoryRegistry.
func NewMemoryRegistry() *MemoryRegistry {
	return &MemoryRegistry{services: make(map[string][]Service)}
}

// Register adds or replaces a service instance by ID.
func (m *MemoryRegistry) Register(_ context.Context, svc Service) error {
	if svc.Name == "" || svc.Address == "" {
		return errors.New("gateway: service name and address are required")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	list := m.services[svc.Name]
	for i, existing := range list {
		if svc.ID != "" && existing.ID == svc.ID {
			list[i] = svc
			m.services[svc.Name] = list
			return nil
		}
	}
	m.services[svc.Name] = append(list, svc)
	return nil
}

// Discover returns a copy of registered instances for name.
func (m *MemoryRegistry) Discover(_ context.Context, name string) ([]Service, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	list := m.services[name]
	out := make([]Service, len(list))
	copy(out, list)
	return out, nil
}
