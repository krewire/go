package controlplane

import (
	"bytes"
	"sync"
	"time"
)

// LogEntry represents an individual streamed or persisted log event.
type LogEntry struct {
	DeploymentID string    `json:"deployment_id"`
	Timestamp    time.Time `json:"timestamp"`
	Level        string    `json:"level"` // "info", "warn", "error"
	Message      string    `json:"message"`
	Final        bool      `json:"final,omitempty"`
}

// LogBroadcaster manages real-time pub/sub distribution of build and deployment logs.
type LogBroadcaster struct {
	mu          sync.RWMutex
	subscribers map[string]map[chan LogEntry]struct{}
}

// NewLogBroadcaster creates an empty pub/sub broker.
func NewLogBroadcaster() *LogBroadcaster {
	return &LogBroadcaster{
		subscribers: make(map[string]map[chan LogEntry]struct{}),
	}
}

// Subscribe registers a listener channel for deployment logs.
// The caller must call Unsubscribe when finished.
func (b *LogBroadcaster) Subscribe(deploymentID string) chan LogEntry {
	b.mu.Lock()
	defer b.mu.Unlock()

	ch := make(chan LogEntry, 64)
	subs, ok := b.subscribers[deploymentID]
	if !ok {
		subs = make(map[chan LogEntry]struct{})
		b.subscribers[deploymentID] = subs
	}
	subs[ch] = struct{}{}
	return ch
}

// Unsubscribe removes a listener channel and closes it safely.
func (b *LogBroadcaster) Unsubscribe(deploymentID string, ch chan LogEntry) {
	b.mu.Lock()
	defer b.mu.Unlock()

	if subs, ok := b.subscribers[deploymentID]; ok {
		if _, exists := subs[ch]; exists {
			delete(subs, ch)
			close(ch)
		}
		if len(subs) == 0 {
			delete(b.subscribers, deploymentID)
		}
	}
}

// SubscriberCount returns the active subscriber count for a deployment.
func (b *LogBroadcaster) SubscriberCount(deploymentID string) int {
	b.mu.RLock()
	defer b.mu.RUnlock()
	return len(b.subscribers[deploymentID])
}

// Publish broadcasts a log entry to all active subscribers for the deployment.
func (b *LogBroadcaster) Publish(entry LogEntry) {
	b.mu.RLock()
	defer b.mu.RUnlock()

	if entry.Timestamp.IsZero() {
		entry.Timestamp = time.Now().UTC()
	}
	if entry.Level == "" {
		entry.Level = "info"
	}

	subs, ok := b.subscribers[entry.DeploymentID]
	if !ok {
		return
	}

	for ch := range subs {
		select {
		case ch <- entry:
		default:
			// Do not block publisher on slow subscribers
		}
	}
}

// CloseDeployment notifies all subscribers that the deployment has concluded and releases listeners.
func (b *LogBroadcaster) CloseDeployment(deploymentID string, finalStatus DeploymentStatus) {
	b.Publish(LogEntry{
		DeploymentID: deploymentID,
		Timestamp:    time.Now().UTC(),
		Level:        "info",
		Message:      "Deployment finished: " + string(finalStatus),
		Final:        true,
	})

	b.mu.Lock()
	defer b.mu.Unlock()

	if subs, ok := b.subscribers[deploymentID]; ok {
		for ch := range subs {
			close(ch)
		}
		delete(b.subscribers, deploymentID)
	}
}

// LineWriter splits incoming bytes by newline and dispatches each completed line.
type LineWriter struct {
	mu     sync.Mutex
	buf    bytes.Buffer
	onLine func(string)
}

// NewLineWriter creates a writer that calls onLine for each complete line written.
func NewLineWriter(onLine func(string)) *LineWriter {
	return &LineWriter{onLine: onLine}
}

func (w *LineWriter) Write(p []byte) (n int, err error) {
	w.mu.Lock()
	defer w.mu.Unlock()

	for _, b := range p {
		if b == '\n' {
			line := w.buf.String()
			w.buf.Reset()
			if w.onLine != nil {
				w.onLine(line)
			}
		} else {
			w.buf.WriteByte(b)
		}
	}
	return len(p), nil
}

// Flush flushes any remaining buffered text as a line.
func (w *LineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()

	if w.buf.Len() > 0 {
		line := w.buf.String()
		w.buf.Reset()
		if w.onLine != nil {
			w.onLine(line)
		}
	}
}
