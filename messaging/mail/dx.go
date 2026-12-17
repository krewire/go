package mail

import (
	"io"
	"strings"
)

// NewMemoryMailer creates a Mailer paired with an in-memory MemoryDriver for testing.
func NewMemoryMailer() (*Mailer, *MemoryDriver) {
	drv := NewMemoryDriver()
	return NewMailer(drv), drv
}

// AttachReader reads from r and attaches the bytes to msg.
func (m *Message) AttachReader(filename, contentType string, r io.Reader) (*Message, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return m, err
	}
	return m.Attach(filename, contentType, b), nil
}

// HasSentTo reports whether any recorded message was addressed to addr.
func (d *MemoryDriver) HasSentTo(addr string) bool {
	target := strings.TrimSpace(addr)
	for _, msg := range d.SentMessages() {
		for _, to := range msg.To {
			if strings.EqualFold(strings.TrimSpace(to), target) {
				return true
			}
		}
	}
	return false
}
