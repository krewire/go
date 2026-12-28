// Package event provides a Go-first, type-safe in-process event and listener bus
// with synchronous/asynchronous dispatch and testing recorders.
package event

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
)

type listenerEntry struct {
	async bool
	call  func(context.Context, any) error
}

// Bus dispatches typed and named events to registered listeners.
type Bus struct {
	mu             sync.RWMutex
	listeners      map[reflect.Type][]listenerEntry
	namedListeners map[string][]namedListener
	recorder       *Recorder
	fakeOnly       bool
	wg             sync.WaitGroup
	asyncErrs      chan error
}

// NewBus constructs a new event Bus implementing EventBus and EventDispatcher.
func NewBus() *Bus {
	return &Bus{
		listeners:      make(map[reflect.Type][]listenerEntry),
		namedListeners: make(map[string][]namedListener),
		asyncErrs:      make(chan error, 64),
	}
}

var (
	_ EventDispatcher = (*Bus)(nil)
	_ EventBus        = (*Bus)(nil)
)

// Listen registers a synchronous typed listener for event type E.
func Listen[E any](b *Bus, fn func(context.Context, E) error) {
	register(b, false, fn)
}

// ListenAsync registers an asynchronous typed listener for event type E.
func ListenAsync[E any](b *Bus, fn func(context.Context, E) error) {
	register(b, true, fn)
}

func register[E any](b *Bus, async bool, fn func(context.Context, E) error) {
	if b == nil || fn == nil {
		return
	}
	t := reflect.TypeFor[E]()
	entry := listenerEntry{
		async: async,
		call: func(ctx context.Context, ev any) error {
			typed, ok := ev.(E)
			if !ok {
				return fmt.Errorf("event: type mismatch, expected %s", t)
			}
			return fn(ctx, typed)
		},
	}
	b.mu.Lock()
	if b.listeners == nil {
		b.listeners = make(map[reflect.Type][]listenerEntry)
	}
	b.listeners[t] = append(b.listeners[t], entry)
	b.mu.Unlock()
}

// Dispatch sends event to all registered listeners for E.
// If Fake mode is enabled, events are recorded without executing listeners.
func Dispatch[E any](ctx context.Context, b *Bus, ev E) error {
	if b == nil {
		return nil
	}
	t := reflect.TypeFor[E]()

	b.mu.RLock()
	rec := b.recorder
	fakeOnly := b.fakeOnly
	entries := append([]listenerEntry(nil), b.listeners[t]...)
	b.mu.RUnlock()

	if rec != nil {
		rec.record(ev)
	}
	if fakeOnly {
		return nil
	}

	var errs []error
	for _, entry := range entries {
		if entry.async {
			e := entry
			b.wg.Add(1)
			go func() {
				defer b.wg.Done()
				defer func() {
					if r := recover(); r != nil {
						b.pushAsyncErr(fmt.Errorf("event: async listener panic: %v", r))
					}
				}()
				if err := e.call(ctx, ev); err != nil {
					b.pushAsyncErr(err)
				}
			}()
			continue
		}
		if err := entry.call(ctx, ev); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func (b *Bus) pushAsyncErr(err error) {
	b.mu.Lock()
	if b.asyncErrs == nil {
		b.asyncErrs = make(chan error, 64)
	}
	ch := b.asyncErrs
	b.mu.Unlock()
	select {
	case ch <- err:
	default:
	}
}

// Wait blocks until all pending async listeners finish (or ctx is canceled)
// and returns any errors emitted by async listeners.
func (b *Bus) Wait(ctx context.Context) error {
	done := make(chan struct{})
	go func() {
		b.wg.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}

	b.mu.RLock()
	ch := b.asyncErrs
	b.mu.RUnlock()
	if ch == nil {
		return nil
	}

	var errs []error
	for {
		select {
		case err := <-ch:
			errs = append(errs, err)
		default:
			return errors.Join(errs...)
		}
	}
}

// Fake enables test recording mode and suppresses listener execution.
func (b *Bus) Fake() *Recorder {
	return b.attachRecorder(true)
}

// Spy enables test recording mode while still executing registered listeners.
func (b *Bus) Spy() *Recorder {
	return b.attachRecorder(false)
}

func (b *Bus) attachRecorder(fakeOnly bool) *Recorder {
	rec := &Recorder{}
	b.mu.Lock()
	b.recorder = rec
	b.fakeOnly = fakeOnly
	b.mu.Unlock()
	return rec
}

// Recorder captures dispatched events for assertions in tests.
type Recorder struct {
	mu     sync.RWMutex
	events []any
}

func (r *Recorder) record(ev any) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
}

// Events returns a snapshot of all recorded events.
func (r *Recorder) Events() []any {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]any, len(r.events))
	copy(out, r.events)
	return out
}

// Reset clears all recorded events.
func (r *Recorder) Reset() {
	r.mu.Lock()
	r.events = nil
	r.mu.Unlock()
}

// Dispatched returns all recorded events of type E.
func Dispatched[E any](r *Recorder) []E {
	r.mu.RLock()
	defer r.mu.RUnlock()
	var out []E
	for _, ev := range r.events {
		if typed, ok := ev.(E); ok {
			out = append(out, typed)
		}
	}
	return out
}

// HasDispatched reports whether at least one event of type E was recorded.
func HasDispatched[E any](r *Recorder) bool {
	return len(Dispatched[E](r)) > 0
}
