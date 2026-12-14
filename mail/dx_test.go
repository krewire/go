package mail

import (
	"context"
	"strings"
	"testing"
)

func TestMailDXHelpers(t *testing.T) {
	mailer, mem := NewMemoryMailer()
	mailer.WithDefaultFrom("noreply@krewire.com")

	msg := NewMessage().
		AddTo("ada@example.com").
		SetSubject("Hi").
		SetText("Hello")
	if _, err := msg.AttachReader("note.txt", "text/plain", strings.NewReader("abc")); err != nil {
		t.Fatalf("AttachReader: %v", err)
	}

	if err := mailer.Send(context.Background(), msg); err != nil {
		t.Fatalf("Send: %v", err)
	}
	if !mem.HasSentTo("ada@example.com") {
		t.Fatal("expected HasSentTo(ada@example.com) to be true")
	}
	if mem.LastMessage().From != "noreply@krewire.com" {
		t.Fatalf("From = %q", mem.LastMessage().From)
	}
}
