// Package messaging provides a unified entry point for Krewire event buses
// and transactional mail drivers. Subpackages remain available for backward
// compatibility.
package messaging

import (
	"context"

	"pkg.krewire.com/go/messaging/event"
	"pkg.krewire.com/go/messaging/mail"
)

// Event bus.
type (
	Bus      = event.Bus
	Recorder = event.Recorder
)

var NewBus = event.NewBus

func Listen[E any](b *Bus, fn func(context.Context, E) error) {
	event.Listen(b, fn)
}

func ListenAsync[E any](b *Bus, fn func(context.Context, E) error) {
	event.ListenAsync(b, fn)
}

func Dispatch[E any](ctx context.Context, b *Bus, ev E) error {
	return event.Dispatch(ctx, b, ev)
}

func Dispatched[E any](r *Recorder) []E {
	return event.Dispatched[E](r)
}

func HasDispatched[E any](r *Recorder) bool {
	return event.HasDispatched[E](r)
}

// Mail drivers.
type (
	MemoryMailDriver = mail.MemoryDriver
	ResendConfig     = mail.ResendConfig
	PostmarkConfig   = mail.PostmarkConfig
	SendGridConfig   = mail.SendGridConfig
)

var (
	NewMemoryMailDriver = mail.NewMemoryDriver
	NewResendDriver     = mail.NewResendDriver
	NewPostmarkDriver   = mail.NewPostmarkDriver
	NewSendGridDriver   = mail.NewSendGridDriver
)
