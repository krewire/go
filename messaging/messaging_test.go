package messaging_test

import (
	"context"
	"testing"

	"pkg.krewire.com/go/messaging"
)

func TestUnifiedMessaging(t *testing.T) {
	type ping struct{ Msg string }
	bus := messaging.NewBus()
	got := ""
	messaging.Listen(bus, func(_ context.Context, e ping) error {
		got = e.Msg
		return nil
	})
	if err := messaging.Dispatch(context.Background(), bus, ping{Msg: "hi"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if got != "hi" {
		t.Fatalf("got %q, want hi", got)
	}
	if messaging.NewMemoryMailDriver() == nil {
		t.Fatal("expected MemoryMailDriver")
	}
}
