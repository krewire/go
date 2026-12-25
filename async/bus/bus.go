// Package bus provides typed Command and Query buses with middleware pipelines
// for request/handler decoupling (CQRS). For pub/sub domain events, use
// pkg.krewire.com/go/messaging/event.
package bus

import (
	"context"
	"fmt"
	"reflect"
	"sync"
)

// CommandHandler processes a command and returns an error.
type CommandHandler[C any] func(ctx context.Context, cmd C) error

// QueryHandler processes a query and returns a typed result or error.
type QueryHandler[Q any, R any] func(ctx context.Context, query Q) (R, error)

// CommandMiddleware wraps command execution.
type CommandMiddleware func(next func(ctx context.Context, cmd any) error) func(ctx context.Context, cmd any) error

// QueryMiddleware wraps query execution.
type QueryMiddleware func(next func(ctx context.Context, query any) (any, error)) func(ctx context.Context, query any) (any, error)

// CommandBus dispatches typed commands to a single registered handler.
type CommandBus struct {
	mu          sync.RWMutex
	handlers    map[reflect.Type]func(ctx context.Context, cmd any) error
	middlewares []CommandMiddleware
}

// NewCommandBus returns an empty CommandBus.
func NewCommandBus() *CommandBus {
	return &CommandBus{
		handlers: make(map[reflect.Type]func(ctx context.Context, cmd any) error),
	}
}

// Use appends middleware executed in registration order around command handlers.
func (b *CommandBus) Use(mw ...CommandMiddleware) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.middlewares = append(b.middlewares, mw...)
}

// RegisterCommand binds a single handler for command type C.
// It returns an error if a handler for C is already registered.
func RegisterCommand[C any](b *CommandBus, handler CommandHandler[C]) error {
	if handler == nil {
		return fmt.Errorf("bus: nil command handler")
	}
	t := reflect.TypeFor[C]()
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.handlers[t]; exists {
		return fmt.Errorf("bus: command handler already registered for %s", t)
	}
	b.handlers[t] = func(ctx context.Context, cmd any) error {
		return handler(ctx, cmd.(C))
	}
	return nil
}

// Dispatch invokes the registered handler for cmd through configured middleware.
func Dispatch[C any](ctx context.Context, b *CommandBus, cmd C) error {
	t := reflect.TypeFor[C]()
	b.mu.RLock()
	h, ok := b.handlers[t]
	mws := append([]CommandMiddleware(nil), b.middlewares...)
	b.mu.RUnlock()
	if !ok {
		return fmt.Errorf("bus: no command handler registered for %s", t)
	}
	exec := h
	for i := len(mws) - 1; i >= 0; i-- {
		exec = mws[i](exec)
	}
	return exec(ctx, cmd)
}

// QueryBus executes typed queries against a single registered handler.
type QueryBus struct {
	mu          sync.RWMutex
	handlers    map[reflect.Type]func(ctx context.Context, query any) (any, error)
	middlewares []QueryMiddleware
}

// NewQueryBus returns an empty QueryBus.
func NewQueryBus() *QueryBus {
	return &QueryBus{
		handlers: make(map[reflect.Type]func(ctx context.Context, query any) (any, error)),
	}
}

// Use appends middleware executed in registration order around query handlers.
func (b *QueryBus) Use(mw ...QueryMiddleware) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.middlewares = append(b.middlewares, mw...)
}

// RegisterQuery binds a single handler for query type Q returning R.
// It returns an error if a handler for Q is already registered.
func RegisterQuery[Q any, R any](b *QueryBus, handler QueryHandler[Q, R]) error {
	if handler == nil {
		return fmt.Errorf("bus: nil query handler")
	}
	t := reflect.TypeFor[Q]()
	b.mu.Lock()
	defer b.mu.Unlock()
	if _, exists := b.handlers[t]; exists {
		return fmt.Errorf("bus: query handler already registered for %s", t)
	}
	b.handlers[t] = func(ctx context.Context, query any) (any, error) {
		return handler(ctx, query.(Q))
	}
	return nil
}

// Ask invokes the registered handler for query through configured middleware.
func Ask[Q any, R any](ctx context.Context, b *QueryBus, query Q) (R, error) {
	var zero R
	t := reflect.TypeFor[Q]()
	b.mu.RLock()
	h, ok := b.handlers[t]
	mws := append([]QueryMiddleware(nil), b.middlewares...)
	b.mu.RUnlock()
	if !ok {
		return zero, fmt.Errorf("bus: no query handler registered for %s", t)
	}
	exec := h
	for i := len(mws) - 1; i >= 0; i-- {
		exec = mws[i](exec)
	}
	res, err := exec(ctx, query)
	if err != nil {
		return zero, err
	}
	if res == nil {
		return zero, nil
	}
	typed, ok := res.(R)
	if !ok {
		return zero, fmt.Errorf("bus: query %s returned %T, expected %s", t, res, reflect.TypeFor[R]())
	}
	return typed, nil
}
