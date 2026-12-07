package controlplane

import (
	"sync"
	"testing"
)

func TestLogBroadcaster_MultiSubscriber(t *testing.T) {
	b := NewLogBroadcaster()
	depID := "dep_broadcast_test"

	ch1 := b.Subscribe(depID)
	ch2 := b.Subscribe(depID)
	defer b.Unsubscribe(depID, ch1)
	defer b.Unsubscribe(depID, ch2)

	if b.SubscriberCount(depID) != 2 {
		t.Fatalf("expected 2 subscribers, got %d", b.SubscriberCount(depID))
	}

	var wg sync.WaitGroup
	wg.Add(2)

	var lines1, lines2 []string

	go func() {
		defer wg.Done()
		for entry := range ch1 {
			lines1 = append(lines1, entry.Message)
			if entry.Final {
				break
			}
		}
	}()

	go func() {
		defer wg.Done()
		for entry := range ch2 {
			lines2 = append(lines2, entry.Message)
			if entry.Final {
				break
			}
		}
	}()

	b.Publish(LogEntry{DeploymentID: depID, Level: "info", Message: "Line 1: Building"})
	b.Publish(LogEntry{DeploymentID: depID, Level: "info", Message: "Line 2: Starting"})
	b.CloseDeployment(depID, StatusRunning)

	wg.Wait()

	if len(lines1) != 3 || len(lines2) != 3 {
		t.Fatalf("expected 3 lines per subscriber, got %d and %d", len(lines1), len(lines2))
	}
	if lines1[0] != "Line 1: Building" || lines2[0] != "Line 1: Building" {
		t.Errorf("unexpected first line: %s, %s", lines1[0], lines2[0])
	}

	// Verify cleanup: subscribers map should be empty after close
	if b.SubscriberCount(depID) != 0 {
		t.Errorf("expected 0 subscribers after close, got %d", b.SubscriberCount(depID))
	}
}

func TestLineWriter_SplitsNewlines(t *testing.T) {
	var lines []string
	lw := NewLineWriter(func(l string) {
		lines = append(lines, l)
	})

	_, _ = lw.Write([]byte("Hello\nWorld\nPartial"))
	lw.Flush()

	if len(lines) != 3 {
		t.Fatalf("expected 3 lines, got %d: %v", len(lines), lines)
	}
	if lines[0] != "Hello" || lines[1] != "World" || lines[2] != "Partial" {
		t.Errorf("unexpected lines: %v", lines)
	}
}
