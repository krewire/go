package ai_test

import (
	"testing"

	"pkg.krewire.com/go/ai"
)

func TestUnifiedAI(t *testing.T) {
	msg := ai.UserMessage("hello")
	if msg.Content != "hello" {
		t.Fatalf("unexpected content: %q", msg.Content)
	}
}
