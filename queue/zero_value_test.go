package queue

import (
	"context"
	"testing"
)

func TestZeroValueWorker(t *testing.T) {
	var w Worker
	ran := false
	w.Register("ping", func(context.Context, []byte) error {
		ran = true
		return nil
	})
	if err := w.Dispatch(context.Background(), "ping", nil); err != nil {
		t.Fatalf("Dispatch: %v", err)
	}
	if ok, err := w.ProcessOne(context.Background()); err != nil || !ok || !ran {
		t.Fatalf("ProcessOne = (%v, %v), ran=%v", ok, err, ran)
	}
}
