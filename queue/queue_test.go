package queue

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/krewire/krewire/storage"
)

func TestWorkerDispatchAndProcess(t *testing.T) {
	ctx := context.Background()
	kv := storage.NewMemoryKV()
	w := NewWorker(NewKVDriver(kv, ""))

	var received string
	w.Register("send_email", func(_ context.Context, payload []byte) error {
		var p struct {
			To string `json:"to"`
		}
		if err := json.Unmarshal(payload, &p); err != nil {
			return err
		}
		received = p.To
		return nil
	})

	if err := w.Dispatch(ctx, "send_email", map[string]string{"to": "ada@example.com"}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	processed, err := w.ProcessOne(ctx)
	if err != nil || !processed {
		t.Fatalf("ProcessOne = (%v, %v)", processed, err)
	}
	if received != "ada@example.com" {
		t.Fatalf("received = %q, want ada@example.com", received)
	}
}

func TestFakeDriverAndRetryNack(t *testing.T) {
	ctx := context.Background()
	fake := NewFakeDriver()
	w := NewWorker(fake)

	if err := w.Dispatch(ctx, "billing.sync", map[string]int{"id": 5}); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if !fake.HasPushed("billing.sync") {
		t.Fatal("expected billing.sync to be recorded")
	}

	// Failing job gets Nacked.
	mem := NewMemoryDriver()
	w2 := NewWorker(mem)
	w2.Register("flaky", func(context.Context, []byte) error {
		return errors.New("boom")
	})
	_ = w2.Dispatch(ctx, "flaky", nil)
	if _, err := w2.ProcessOne(ctx); err == nil {
		t.Fatal("expected error from flaky job")
	}
	n, _ := mem.Len(ctx)
	if n != 1 {
		t.Fatalf("expected job re-queued on Nack, len = %d", n)
	}
}
