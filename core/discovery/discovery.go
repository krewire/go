// Package discovery defines the service-discovery read contract shared by
// the packages that resolve upstreams (for example the web API gateway) and
// the packages that implement a registry (cloud/service/registry and its
// backends).
//
// Only the read side lives here: a consumer that resolves endpoints by name
// depends on this package alone and pays for no registry implementation.
// Registration, watching and backoff stay with the registry implementation.
package discovery

import "context"

// Endpoint is a resolved service instance (FRK-SVC-001).
type Endpoint struct {
	ID      string            `json:"id"`
	Address string            `json:"address"`
	Meta    map[string]string `json:"meta,omitempty"`
}

// Discoverer resolves the live endpoints registered under a service name.
// Implementations return an empty slice or an error when the name is unknown.
type Discoverer interface {
	Discover(ctx context.Context, name string) ([]Endpoint, error)
}
