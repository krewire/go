// Package mail composes pkg.krewire.com/go/messaging/mail into the Krewire App runtime
// mailer port with swappable memory and SMTP drivers.
package mail

import (
	"pkg.krewire.com/go/messaging/mail"
)

// Mailer is re-exported from pkg.krewire.com/go/messaging/mail Driver interface for swappable mail backends.
type Mailer = mail.Driver

// Message is re-exported from pkg.krewire.com/go/messaging/mail.
type Message = mail.Message

// NewMessage constructs an empty fluent email Message.
func NewMessage() *Message {
	return mail.NewMessage()
}

// NewMemory returns an in-memory Mailer suitable for local dev and tests.
func NewMemory() *mail.MemoryDriver {
	return mail.NewMemoryDriver()
}
