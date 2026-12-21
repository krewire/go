package mail_test

import (
	"context"
	"testing"

	fwmail "pkg.krewire.com/go/app/mail"
)

func TestMemoryMailer(t *testing.T) {
	m := fwmail.NewMemory()
	msg := fwmail.NewMessage().
		SetFrom("noreply@krewire.com").
		AddTo("alice@krewire.com").
		SetSubject("Welcome").
		SetText("Hello from Krewire")

	if err := m.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if len(m.SentMessages()) != 1 || m.SentMessages()[0].Subject != "Welcome" {
		t.Fatalf("SentMessages = %+v", m.SentMessages())
	}
}
