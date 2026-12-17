package broadcast

import (
	"context"
	"testing"
)

func TestZeroValueHub(t *testing.T) {
	var hub Hub
	rec := hub.Fake()
	if err := hub.Broadcast(context.Background(), "ch", "ev", "ok"); err != nil {
		t.Fatalf("Broadcast: %v", err)
	}
	if len(rec.Messages()) != 1 {
		t.Fatalf("expected 1 message, got %d", len(rec.Messages()))
	}
}
