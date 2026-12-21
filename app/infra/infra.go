// Package infra provides composable infrastructure resource declaration and
// dependency readiness checks for Krewire Framework applications.
package infra

import (
	"context"
	"sync"

	observe "pkg.krewire.com/go/observability/telemetry"
)

// Resource describes an external or internal infrastructure dependency (database, cache, queue, storage).
type Resource struct {
	Name     string
	Type     string
	Endpoint string
}

// Registry tracks declared infrastructure resources and readiness probes.
type Registry struct {
	mu        sync.RWMutex
	resources []Resource
}

// NewRegistry constructs an infrastructure Registry.
func NewRegistry() *Registry {
	return &Registry{}
}

// Declare registers an infrastructure resource in the application topology.
func (r *Registry) Declare(res Resource) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.resources = append(r.resources, res)
}

// Resources returns a snapshot of declared infrastructure resources.
func (r *Registry) Resources() []Resource {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Resource, len(r.resources))
	copy(out, r.resources)
	return out
}

// AddReadinessCheck attaches a named infrastructure readiness probe to observe.Health.
func AddReadinessCheck(h *observe.Health, name string, fn func(context.Context) error) {
	if h == nil || fn == nil {
		return
	}
	h.Add(observe.Check{
		Name:   name,
		Probes: []observe.Probe{observe.ProbeReadiness},
		Func:   fn,
	})
}
