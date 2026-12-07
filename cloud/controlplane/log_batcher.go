package controlplane

import (
	"errors"
	"sync"
	"time"
)

// Batched log persistence defaults. Deployment builds routinely emit thousands
// of lines; flushing them in chunks collapses one SQL transaction per line into
// one transaction per chunk and removes SQLite write-lock contention.
const (
	DefaultLogBatchSize     = 100
	DefaultLogFlushInterval = 250 * time.Millisecond
	maxBufferedLogLines     = 10_000
)

// ErrLogBatcherClosed reports a write after the batcher has been closed.
var ErrLogBatcherClosed = errors.New("log batcher is closed")

// LogBatcher buffers deployment log lines and persists them in chunks.
//
// Lines are flushed when the batch reaches its configured size, when the flush
// interval elapses, or when Flush/Close is called. Every flush is a single
// atomic Store.AppendDeploymentLogs call, so a failed batch is re-queued
// without duplicating already-persisted lines.
type LogBatcher struct {
	store        Store
	deploymentID string
	batchSize    int
	flushEvery   time.Duration
	onError      func(error)

	mu     sync.Mutex
	buffer []string
	closed bool
	err    error

	stop chan struct{}
	done chan struct{}
}

// LogBatcherOption customises a LogBatcher.
type LogBatcherOption func(*LogBatcher)

// WithLogBatchSize sets how many buffered lines trigger a synchronous flush.
func WithLogBatchSize(size int) LogBatcherOption {
	return func(b *LogBatcher) {
		if size > 0 {
			b.batchSize = size
		}
	}
}

// WithLogFlushInterval sets the background flush cadence.
func WithLogFlushInterval(interval time.Duration) LogBatcherOption {
	return func(b *LogBatcher) {
		if interval > 0 {
			b.flushEvery = interval
		}
	}
}

// WithLogBatcherErrorHandler observes flush failures (for logging/metrics).
func WithLogBatcherErrorHandler(onError func(error)) LogBatcherOption {
	return func(b *LogBatcher) {
		b.onError = onError
	}
}

// NewLogBatcher starts a batcher for a single deployment. Callers must Close it
// to flush the tail of the log and stop the background flusher.
func NewLogBatcher(store Store, deploymentID string, opts ...LogBatcherOption) *LogBatcher {
	b := &LogBatcher{
		store:        store,
		deploymentID: deploymentID,
		batchSize:    DefaultLogBatchSize,
		flushEvery:   DefaultLogFlushInterval,
		stop:         make(chan struct{}),
		done:         make(chan struct{}),
	}
	for _, opt := range opts {
		opt(b)
	}
	go b.loop()
	return b
}

func (b *LogBatcher) loop() {
	ticker := time.NewTicker(b.flushEvery)
	defer ticker.Stop()
	defer close(b.done)

	for {
		select {
		case <-ticker.C:
			_ = b.Flush()
		case <-b.stop:
			return
		}
	}
}

// Write buffers a log line and flushes synchronously once the batch is full.
func (b *LogBatcher) Write(line string) error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return ErrLogBatcherClosed
	}
	b.buffer = append(b.buffer, line)
	full := len(b.buffer) >= b.batchSize
	b.mu.Unlock()

	if full {
		return b.Flush()
	}
	return nil
}

// Flush persists every buffered line in one store call.
func (b *LogBatcher) Flush() error {
	b.mu.Lock()
	lines := b.buffer
	b.buffer = nil
	b.mu.Unlock()

	if len(lines) == 0 {
		return nil
	}

	if err := b.store.AppendDeploymentLogs(b.deploymentID, lines); err != nil {
		b.mu.Lock()
		// Re-queue so the lines survive a transient failure, keeping the
		// buffer bounded if the store stays unavailable.
		b.buffer = append(lines, b.buffer...)
		if len(b.buffer) > maxBufferedLogLines {
			b.buffer = b.buffer[len(b.buffer)-maxBufferedLogLines:]
		}
		b.err = err
		onError := b.onError
		b.mu.Unlock()

		if onError != nil {
			onError(err)
		}
		return err
	}
	return nil
}

// Err returns the most recent flush failure, if any.
func (b *LogBatcher) Err() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.err
}

// Close stops the background flusher and flushes the remaining lines.
func (b *LogBatcher) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	b.mu.Unlock()

	close(b.stop)
	<-b.done

	return b.Flush()
}
