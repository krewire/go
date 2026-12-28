package authz

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
)

// ErrForbidden indicates that a subject is not authorized to perform the
// requested action on a resource.
var ErrForbidden = errors.New("authz: forbidden")

// ResourcePolicy defines typed resource-level authorization rules evaluated for a
// subject, action, and resource instance.
type ResourcePolicy[T any] interface {
	Can(ctx context.Context, subject any, action string, resource T) (bool, error)
}

// ResourcePolicyFunc adapts a function into a ResourcePolicy[T].
type ResourcePolicyFunc[T any] func(ctx context.Context, subject any, action string, resource T) (bool, error)

// Can implements ResourcePolicy[T].
func (fn ResourcePolicyFunc[T]) Can(ctx context.Context, subject any, action string, resource T) (bool, error) {
	return fn(ctx, subject, action, resource)
}

// Gate defines the application-level authorization gate for evaluating
// typed or registered resource policies.
type Gate interface {
	Allows(ctx context.Context, subject any, action string, resource any) (bool, error)
	Authorize(ctx context.Context, subject any, action string, resource any) error
}

// PolicyGate evaluates registered Policy[T] rules by resource type or explicit
// ability name. Unregistered abilities/resources fail closed (deny).
type PolicyGate struct {
	mu        sync.RWMutex
	policies  map[reflect.Type]func(ctx context.Context, subject any, action string, resource any) (bool, error)
	abilities map[string]func(ctx context.Context, subject any, resource any) (bool, error)
}

// NewGate constructs an empty PolicyGate.
func NewGate() *PolicyGate {
	return &PolicyGate{
		policies:  make(map[reflect.Type]func(ctx context.Context, subject any, action string, resource any) (bool, error)),
		abilities: make(map[string]func(ctx context.Context, subject any, resource any) (bool, error)),
	}
}

// RegisterResourcePolicy binds a typed ResourcePolicy[T] onto gate.
func RegisterResourcePolicy[T any](g *PolicyGate, policy ResourcePolicy[T]) {
	if g == nil || policy == nil {
		return
	}
	t := reflect.TypeFor[T]()
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.policies == nil {
		g.policies = make(map[reflect.Type]func(ctx context.Context, subject any, action string, resource any) (bool, error))
	}
	g.policies[t] = func(ctx context.Context, subject any, action string, resource any) (bool, error) {
		typed, ok := resource.(T)
		if !ok {
			if ptr, isPtr := resource.(*T); isPtr && ptr != nil {
				typed = *ptr
				ok = true
			}
		}
		if !ok {
			return false, fmt.Errorf("authz: policy type mismatch for %s", t)
		}
		return policy.Can(ctx, subject, action, typed)
	}
}

// Define registers a named ability check on the PolicyGate.
func (g *PolicyGate) Define(ability string, fn func(ctx context.Context, subject any, resource any) (bool, error)) {
	if g == nil || ability == "" || fn == nil {
		return
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.abilities == nil {
		g.abilities = make(map[string]func(ctx context.Context, subject any, resource any) (bool, error))
	}
	g.abilities[ability] = fn
}

// Allows evaluates whether subject is permitted to perform action on resource.
func (g *PolicyGate) Allows(ctx context.Context, subject any, action string, resource any) (bool, error) {
	if g == nil {
		return false, nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	g.mu.RLock()
	abilityFn := g.abilities[action]
	var policyFn func(ctx context.Context, subject any, action string, resource any) (bool, error)
	if resource != nil {
		t := reflect.TypeOf(resource)
		policyFn = g.policies[t]
		if policyFn == nil && t.Kind() == reflect.Ptr {
			policyFn = g.policies[t.Elem()]
		}
	}
	g.mu.RUnlock()

	if policyFn != nil {
		return policyFn(ctx, subject, action, resource)
	}
	if abilityFn != nil {
		return abilityFn(ctx, subject, resource)
	}
	return false, nil
}

// Authorize returns nil if Allows returns true, or ErrForbidden otherwise.
func (g *PolicyGate) Authorize(ctx context.Context, subject any, action string, resource any) error {
	ok, err := g.Allows(ctx, subject, action, resource)
	if err != nil {
		return err
	}
	if !ok {
		return fmt.Errorf("%w: action %q denied", ErrForbidden, action)
	}
	return nil
}

var _ Gate = (*PolicyGate)(nil)
