package async_test

import (
	"testing"
	"time"

	"pkg.krewire.com/go/async"
)

func TestUnifiedAsync(t *testing.T) {
	if async.NewCircuitBreaker(3, time.Second) == nil {
		t.Fatal("expected CircuitBreaker")
	}
	if async.NewMemoryQueue() == nil {
		t.Fatal("expected MemoryQueue")
	}
	if async.NewScheduler() == nil {
		t.Fatal("expected Scheduler")
	}
}
