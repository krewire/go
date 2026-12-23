// Package container composes pkg.krewire.com/go/app/kernel into the Krewire App runtime
// dependency injection container with both typed and named service resolution.
package container

import (
	"log/slog"

	"pkg.krewire.com/go/app/kernel"
)

// Container wraps Krewire's typed DI container (pkg.krewire.com/go/app/kernel)
// so framework modules and applications share a single composition root.
type Container struct {
	raw *app.Container
}

// New creates a new Framework DI container backed by pkg.krewire.com/go/app/kernel.
func New(logger *slog.Logger) *Container {
	var opts []app.Option
	if logger != nil {
		opts = append(opts, app.WithLogger(logger))
	}
	return &Container{raw: app.NewContainer(opts...)}
}

// Raw returns the underlying pkg.krewire.com/go/app/kernel Container.
func (c *Container) Raw() *app.Container { return c.raw }

// Bind registers a named service instance in the container.
func (c *Container) Bind(key string, instance any) {
	_ = c.raw.Set(key, instance)
}

// Resolve retrieves a named service instance from the container.
func (c *Container) Resolve(key string) (any, bool) {
	return c.raw.Get(key)
}

// Provide registers a transient typed factory using pkg.krewire.com/go/app/kernel.
func Provide[T any](c *Container, factory any) error {
	return app.Provide[T](c.raw, factory)
}

// Singleton registers a singleton typed factory using pkg.krewire.com/go/app/kernel.
func Singleton[T any](c *Container, factory any) error {
	return app.Singleton[T](c.raw, factory)
}

// Get resolves a typed dependency from the container.
func Get[T any](c *Container) (T, error) {
	return app.Resolve[T](c.raw)
}
