package data

import (
	"context"
	"reflect"
	"strings"
	"sync"
)

// Observer reacts to model persistence lifecycle events (Creating, Created,
// Updating, Updated, Deleting, Deleted, Saving, Saved) without coupling
// lifecycle side effects directly into domain structs.
type Observer interface {
	Creating(ctx context.Context, model any) error
	Created(ctx context.Context, model any) error
	Updating(ctx context.Context, model any) error
	Updated(ctx context.Context, model any) error
	Deleting(ctx context.Context, model any) error
	Deleted(ctx context.Context, model any) error
	Saving(ctx context.Context, model any) error
	Saved(ctx context.Context, model any) error
}

// BaseObserver provides no-op defaults for every Observer hook so concrete
// observers can embed it and override only relevant lifecycle methods.
type BaseObserver struct{}

func (BaseObserver) Creating(context.Context, any) error { return nil }
func (BaseObserver) Created(context.Context, any) error  { return nil }
func (BaseObserver) Updating(context.Context, any) error { return nil }
func (BaseObserver) Updated(context.Context, any) error  { return nil }
func (BaseObserver) Deleting(context.Context, any) error { return nil }
func (BaseObserver) Deleted(context.Context, any) error  { return nil }
func (BaseObserver) Saving(context.Context, any) error   { return nil }
func (BaseObserver) Saved(context.Context, any) error    { return nil }

// ObserverRegistry stores model-to-observer registrations keyed by model type
// or table name.
type ObserverRegistry struct {
	mu        sync.RWMutex
	observers map[string][]Observer
}

// NewObserverRegistry constructs an empty ObserverRegistry.
func NewObserverRegistry() *ObserverRegistry {
	return &ObserverRegistry{
		observers: make(map[string][]Observer),
	}
}

// Register binds one or more observers to key (table name or type key).
func (r *ObserverRegistry) Register(key string, obs ...Observer) {
	if r == nil || len(obs) == 0 {
		return
	}
	norm := strings.ToLower(strings.TrimSpace(key))
	if norm == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.observers == nil {
		r.observers = make(map[string][]Observer)
	}
	for _, o := range obs {
		if o != nil {
			r.observers[norm] = append(r.observers[norm], o)
		}
	}
}

// For returns all observers registered for the model's table name or type name.
func (r *ObserverRegistry) For(model any, tm *TableModel) []Observer {
	if r == nil || model == nil {
		return nil
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	if len(r.observers) == 0 {
		return nil
	}

	var out []Observer
	seen := make(map[Observer]struct{})
	appendKey := func(k string) {
		norm := strings.ToLower(strings.TrimSpace(k))
		if norm == "" {
			return
		}
		for _, o := range r.observers[norm] {
			if _, ok := seen[o]; !ok {
				seen[o] = struct{}{}
				out = append(out, o)
			}
		}
	}

	if tm != nil && tm.TableName != "" {
		appendKey(tm.TableName)
	}
	if m, ok := model.(Model); ok {
		appendKey(m.TableName())
	}
	t := reflect.TypeOf(model)
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t != nil {
		appendKey(t.Name())
	}
	return out
}

// Observe registers one or more observers for model (string table/type name or
// struct/pointer sample) on this DB instance.
func (db *DB) Observe(model any, obs ...Observer) {
	if db == nil || model == nil || len(obs) == 0 {
		return
	}
	db.ensureObservers()
	if key, ok := model.(string); ok {
		db.observers.Register(key, obs...)
		return
	}
	if tm, err := ParseModel(model); err == nil && tm != nil && tm.TableName != "" {
		db.observers.Register(tm.TableName, obs...)
		return
	}
	t := reflect.TypeOf(model)
	for t != nil && t.Kind() == reflect.Ptr {
		t = t.Elem()
	}
	if t != nil {
		db.observers.Register(t.Name(), obs...)
	}
}

// Observers returns the DB's ObserverRegistry, initializing it lazily.
func (db *DB) Observers() *ObserverRegistry {
	if db == nil {
		return nil
	}
	db.ensureObservers()
	return db.observers
}

func (db *DB) ensureObservers() {
	db.obsMu.Lock()
	defer db.obsMu.Unlock()
	if db.observers == nil {
		db.observers = NewObserverRegistry()
	}
}

func (q *Query) notifyObservers(ctx context.Context, record any, fn func(Observer, context.Context, any) error) error {
	if q == nil || q.db == nil {
		return nil
	}
	q.db.obsMu.RLock()
	reg := q.db.observers
	q.db.obsMu.RUnlock()
	if reg == nil {
		return nil
	}
	for _, obs := range reg.For(record, q.tm) {
		if err := fn(obs, ctx, record); err != nil {
			return err
		}
	}
	return nil
}

var _ Observer = BaseObserver{}
