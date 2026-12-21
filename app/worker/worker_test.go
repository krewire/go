package worker_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"pkg.krewire.com/go/app/worker"
)

func TestWorkerManagerStartAndDrain(t *testing.T) {
	mgr := worker.NewManager(nil)
	var started atomic.Bool
	var drained atomic.Bool

	mgr.Add("heartbeat", func(ctx context.Context) error {
		started.Store(true)
		<-ctx.Done()
		drained.Store(true)
		return nil
	})

	if mgr.Count() != 1 {
		t.Fatalf("Count = %d, want 1", mgr.Count())
	}

	mgr.Start(context.Background())
	deadline := time.Now().Add(time.Second)
	for !started.Load() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !started.Load() {
		t.Fatal("worker did not start")
	}

	mgr.Stop()
	if !drained.Load() {
		t.Fatal("worker did not drain on Stop")
	}
}
