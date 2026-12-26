package event

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Event defines a named domain or integration event emitted by an application.
type Event interface {
	EventName() string
	OccurredAt() time.Time
}

// BaseEvent provides a standard Event implementation suitable for embedding in
// domain events.
type BaseEvent struct {
	Name      string    `json:"name"`
	Timestamp time.Time `json:"occurred_at"`
}

// NewBaseEvent constructs a BaseEvent stamped with the current UTC time.
func NewBaseEvent(name string) BaseEvent {
	return BaseEvent{
		Name:      name,
		Timestamp: time.Now().UTC(),
	}
}

// EventName returns the event identifier.
func (e BaseEvent) EventName() string { return e.Name }

// OccurredAt returns when the event was created.
func (e BaseEvent) OccurredAt() time.Time { return e.Timestamp }

// HandlerFunc processes a dispatched Event.
type HandlerFunc func(ctx context.Context, ev Event) error

// EventDispatcher publishes one or more Events to registered listeners.
type EventDispatcher interface {
	Dispatch(ctx context.Context, events ...Event) error
}

// EventBus combines EventDispatcher with named synchronous and asynchronous
// subscription registration and drain synchronization.
type EventBus interface {
	EventDispatcher
	Subscribe(eventName string, fn HandlerFunc)
	SubscribeAsync(eventName string, fn HandlerFunc)
	Wait(ctx context.Context) error
}

type namedListener struct {
	async bool
	fn    HandlerFunc
}

var _ Event = BaseEvent{}

// Subscribe registers a synchronous listener for events matching eventName.
func (b *Bus) Subscribe(eventName string, fn HandlerFunc) {
	b.subscribeNamed(eventName, false, fn)
}

// SubscribeAsync registers an asynchronous listener for events matching eventName.
func (b *Bus) SubscribeAsync(eventName string, fn HandlerFunc) {
	b.subscribeNamed(eventName, true, fn)
}

func (b *Bus) subscribeNamed(eventName string, async bool, fn HandlerFunc) {
	if b == nil || eventName == "" || fn == nil {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.namedListeners == nil {
		b.namedListeners = make(map[string][]namedListener)
	}
	b.namedListeners[eventName] = append(b.namedListeners[eventName], namedListener{
		async: async,
		fn:    fn,
	})
}

// Dispatch publishes events sequentially to registered named listeners while
// honoring Fake recorder mode and asynchronous error collection.
func (b *Bus) Dispatch(ctx context.Context, events ...Event) error {
	if b == nil || len(events) == 0 {
		return nil
	}
	if ctx == nil {
		ctx = context.Background()
	}

	var errs []error
	for _, ev := range events {
		if ev == nil {
			continue
		}
		name := ev.EventName()

		b.mu.RLock()
		rec := b.recorder
		fakeOnly := b.fakeOnly
		entries := append([]namedListener(nil), b.namedListeners[name]...)
		b.mu.RUnlock()

		if rec != nil {
			rec.record(ev)
		}
		if fakeOnly {
			continue
		}

		for _, entry := range entries {
			if entry.async {
				e := entry
				eventCopy := ev
				b.wg.Add(1)
				go func() {
					defer b.wg.Done()
					defer func() {
						if r := recover(); r != nil {
							b.pushAsyncErr(fmt.Errorf("event: async listener panic: %v", r))
						}
					}()
					if err := e.fn(ctx, eventCopy); err != nil {
						b.pushAsyncErr(err)
					}
				}()
				continue
			}
			if err := entry.fn(ctx, ev); err != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
