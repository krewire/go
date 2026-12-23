// Package sms provides a Go-first SMS/OTP messaging abstraction with
// an in-memory driver for local development and unit testing.
package sms

import (
	"context"
	"errors"
	"sync"
)

// Message represents an SMS payload.
type Message struct {
	From string `json:"from,omitempty"`
	To   string `json:"to"`
	Body string `json:"body"`
}

// Driver delivers SMS messages via a concrete provider (e.g. Twilio/Vonage in hub).
type Driver interface {
	Send(ctx context.Context, msg Message) error
}

// Sender dispatches SMS messages using a Driver.
type Sender struct {
	driver      Driver
	defaultFrom string
}

// NewSender creates a Sender backed by driver.
func NewSender(driver Driver, defaultFrom string) *Sender {
	if driver == nil {
		driver = NewMemoryDriver()
	}
	return &Sender{driver: driver, defaultFrom: defaultFrom}
}

// Send validates and delivers an SMS message.
func (s *Sender) Send(ctx context.Context, msg Message) error {
	if msg.To == "" {
		return errors.New("sms: recipient (To) is required")
	}
	if msg.Body == "" {
		return errors.New("sms: body is required")
	}
	if msg.From == "" {
		msg.From = s.defaultFrom
	}
	return s.driver.Send(ctx, msg)
}

// MemoryDriver records sent SMS messages in memory for testing.
type MemoryDriver struct {
	mu       sync.RWMutex
	messages []Message
}

// NewMemoryDriver creates an empty MemoryDriver.
func NewMemoryDriver() *MemoryDriver { return &MemoryDriver{} }

func (m *MemoryDriver) Send(_ context.Context, msg Message) error {
	m.mu.Lock()
	m.messages = append(m.messages, msg)
	m.mu.Unlock()
	return nil
}

// Messages returns a snapshot of all recorded SMS messages.
func (m *MemoryDriver) Messages() []Message {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]Message, len(m.messages))
	copy(out, m.messages)
	return out
}
