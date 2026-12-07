package controlplane

import (
	"errors"
	"sync"
	"testing"
	"time"
)

// recordingStore wraps a Store and records AppendDeploymentLogs batches.
type recordingStore struct {
	Store

	mu       sync.Mutex
	batches  [][]string
	failures int
}

func (r *recordingStore) AppendDeploymentLogs(_ string, lines []string) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	if r.failures > 0 {
		r.failures--
		return errors.New("simulated store failure")
	}
	r.batches = append(r.batches, append([]string(nil), lines...))
	return nil
}

func (r *recordingStore) snapshot() (calls, lines int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, batch := range r.batches {
		lines += len(batch)
	}
	return len(r.batches), lines
}

func TestLogBatcher_FlushesWhenBatchIsFull(t *testing.T) {
	store := &recordingStore{Store: NewMemoryStore()}
	batcher := NewLogBatcher(store, "dep_1", WithLogBatchSize(5), WithLogFlushInterval(time.Hour))
	defer batcher.Close()

	for i := 0; i < 4; i++ {
		if err := batcher.Write("line"); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	if calls, _ := store.snapshot(); calls != 0 {
		t.Fatalf("expected no flush before batch is full, got %d calls", calls)
	}

	if err := batcher.Write("line"); err != nil {
		t.Fatalf("Write: %v", err)
	}
	calls, lines := store.snapshot()
	if calls != 1 || lines != 5 {
		t.Fatalf("expected one 5-line batch, got %d calls / %d lines", calls, lines)
	}
}

func TestLogBatcher_FlushesOnInterval(t *testing.T) {
	store := &recordingStore{Store: NewMemoryStore()}
	batcher := NewLogBatcher(store, "dep_2",
		WithLogBatchSize(1000),
		WithLogFlushInterval(20*time.Millisecond),
	)
	defer batcher.Close()

	if err := batcher.Write("periodic line"); err != nil {
		t.Fatalf("Write: %v", err)
	}

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if calls, lines := store.snapshot(); calls == 1 && lines == 1 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("expected the background flusher to persist the buffered line")
}

func TestLogBatcher_CloseFlushesRemainder(t *testing.T) {
	store := &recordingStore{Store: NewMemoryStore()}
	batcher := NewLogBatcher(store, "dep_3", WithLogBatchSize(100), WithLogFlushInterval(time.Hour))

	for i := 0; i < 3; i++ {
		if err := batcher.Write("tail line"); err != nil {
			t.Fatalf("Write: %v", err)
		}
	}
	if err := batcher.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	calls, lines := store.snapshot()
	if calls != 1 || lines != 3 {
		t.Fatalf("expected Close to flush 3 lines in one batch, got %d calls / %d lines", calls, lines)
	}
	if err := batcher.Write("after close"); !errors.Is(err, ErrLogBatcherClosed) {
		t.Fatalf("expected ErrLogBatcherClosed, got %v", err)
	}
}

func TestLogBatcher_RequeuesFailedBatch(t *testing.T) {
	store := &recordingStore{Store: NewMemoryStore(), failures: 1}
	batcher := NewLogBatcher(store, "dep_4", WithLogBatchSize(2), WithLogFlushInterval(time.Hour))
	defer batcher.Close()

	_ = batcher.Write("a")
	if err := batcher.Write("b"); err == nil {
		t.Fatal("expected the simulated store failure to surface")
	}
	if batcher.Err() == nil {
		t.Fatal("expected batcher to retain the last error")
	}
	if calls, _ := store.snapshot(); calls != 0 {
		t.Fatalf("expected no persisted batch after failure, got %d", calls)
	}

	if err := batcher.Flush(); err != nil {
		t.Fatalf("retry Flush: %v", err)
	}
	calls, lines := store.snapshot()
	if calls != 1 || lines != 2 {
		t.Fatalf("expected re-queued batch to persist once, got %d calls / %d lines", calls, lines)
	}
}
