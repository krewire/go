package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/krewire/services/cloud/controlplane"
)

func TestAPI_Logs_NonStreamingJSON(t *testing.T) {
	srv, _, _, store := setupAuthServer(t, true)
	handler := srv.Handler()

	tenantID := srv.devTenantID
	proj, _ := store.CreateProject(tenantID, "demo-app", "demo", "app", nil)
	dep, _ := store.CreateDeployment(tenantID, proj.ID, "abcdef1")
	_ = store.AppendDeploymentLog(dep.ID, "Line 1: init")
	_ = store.AppendDeploymentLog(dep.ID, "Line 2: compiling")

	req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/deployments/%s/logs?tenant_id=%s", dep.ID, tenantID), nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var resp struct {
		DeploymentID string   `json:"deployment_id"`
		Logs         []string `json:"logs"`
	}
	if err := json.NewDecoder(w.Body).Decode(&resp); err != nil {
		t.Fatalf("failed to decode json response: %v", err)
	}

	if resp.DeploymentID != dep.ID {
		t.Errorf("expected deployment ID %s, got %s", dep.ID, resp.DeploymentID)
	}
	if len(resp.Logs) != 2 {
		t.Errorf("expected 2 log lines, got %d", len(resp.Logs))
	}
}

func TestAPI_Logs_PaginationAndFiltering(t *testing.T) {
	srv, _, _, store := setupAuthServer(t, true)
	handler := srv.Handler()

	tenantID := srv.devTenantID
	proj, _ := store.CreateProject(tenantID, "paged-app", "paged", "app", nil)
	dep, _ := store.CreateDeployment(tenantID, proj.ID, "abcdef2")
	_ = store.AppendDeploymentLog(dep.ID, "Log line 1")
	_ = store.AppendDeploymentLog(dep.ID, "Log line 2")
	_ = store.AppendDeploymentLog(dep.ID, "Log line 3")

	// Page 1: limit=2, offset=0
	req := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/deployments/%s/logs?tenant_id=%s&limit=2&offset=0", dep.ID, tenantID), nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d: %s", w.Code, w.Body.String())
	}

	var page1 struct {
		DeploymentID string                   `json:"deployment_id"`
		Total        int64                    `json:"total"`
		Limit        int                      `json:"limit"`
		Offset       int                      `json:"offset"`
		HasMore      bool                     `json:"has_more"`
		Logs         []string                 `json:"logs"`
		Records      []controlplane.LogRecord `json:"records"`
	}
	if err := json.NewDecoder(w.Body).Decode(&page1); err != nil {
		t.Fatalf("failed to decode json response: %v", err)
	}

	if page1.Total != 3 || page1.Limit != 2 || page1.Offset != 0 || !page1.HasMore {
		t.Errorf("unexpected page 1 metadata: %+v", page1)
	}
	if len(page1.Logs) != 2 || len(page1.Records) != 2 {
		t.Fatalf("expected 2 logs in page 1, got %d", len(page1.Logs))
	}
	if page1.Logs[0] != "Log line 1" || page1.Logs[1] != "Log line 2" {
		t.Errorf("page 1 unexpected logs: %v", page1.Logs)
	}

	// Page 2: limit=2, offset=2
	req2 := httptest.NewRequest("GET", fmt.Sprintf("/api/v1/deployments/%s/logs?tenant_id=%s&limit=2&offset=2", dep.ID, tenantID), nil)
	w2 := httptest.NewRecorder()
	handler.ServeHTTP(w2, req2)

	var page2 struct {
		Total   int64    `json:"total"`
		HasMore bool     `json:"has_more"`
		Logs    []string `json:"logs"`
	}
	if err := json.NewDecoder(w2.Body).Decode(&page2); err != nil {
		t.Fatalf("failed to decode json response: %v", err)
	}
	if page2.HasMore {
		t.Errorf("expected has_more=false on last page")
	}
	if len(page2.Logs) != 1 || page2.Logs[0] != "Log line 3" {
		t.Errorf("page 2 unexpected logs: %v", page2.Logs)
	}
}

func TestAPI_Logs_SSEStreaming(t *testing.T) {
	srv, _, _, store := setupAuthServer(t, true)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	tenantID := srv.devTenantID
	proj, _ := store.CreateProject(tenantID, "stream-app", "stream", "app", nil)
	dep, _ := store.CreateDeployment(tenantID, proj.ID, "commit123")
	_ = store.AppendDeploymentLog(dep.ID, "Historical line 1")

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	url := fmt.Sprintf("%s/api/v1/deployments/%s/logs?tenant_id=%s", ts.URL, dep.ID, tenantID)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}
	req.Header.Set("Accept", "text/event-stream")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("failed to execute request: %v", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected status 200, got %d", resp.StatusCode)
	}
	contentType := resp.Header.Get("Content-Type")
	if !strings.Contains(contentType, "text/event-stream") {
		t.Fatalf("expected Content-Type text/event-stream, got %s", contentType)
	}

	reader := bufio.NewReader(resp.Body)

	// In background, broadcast new log entries
	go func() {
		time.Sleep(50 * time.Millisecond)
		srv.broadcaster.Publish(controlplane.LogEntry{
			DeploymentID: dep.ID,
			Timestamp:    time.Now().UTC(),
			Level:        "info",
			Message:      "Live line 2",
		})
		time.Sleep(50 * time.Millisecond)
		srv.broadcaster.CloseDeployment(dep.ID, controlplane.StatusRunning)
	}()

	var receivedMessages []string
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		line = strings.TrimSpace(line)
		if strings.HasPrefix(line, "data: ") {
			dataPayload := strings.TrimPrefix(line, "data: ")
			var entry controlplane.LogEntry
			if err := json.Unmarshal([]byte(dataPayload), &entry); err != nil {
				t.Errorf("failed to unmarshal SSE entry %q: %v", dataPayload, err)
			} else {
				receivedMessages = append(receivedMessages, entry.Message)
				if entry.Final {
					break
				}
			}
		}
	}

	if len(receivedMessages) < 3 {
		t.Fatalf("expected at least 3 messages (historical, live, final), got %d: %v", len(receivedMessages), receivedMessages)
	}
	if receivedMessages[0] != "Historical line 1" {
		t.Errorf("expected first message 'Historical line 1', got %q", receivedMessages[0])
	}
	if receivedMessages[1] != "Live line 2" {
		t.Errorf("expected second message 'Live line 2', got %q", receivedMessages[1])
	}
	if !strings.Contains(receivedMessages[2], "finished: running") {
		t.Errorf("expected final message to contain 'finished: running', got %q", receivedMessages[2])
	}
}

func TestAPI_Logs_MemoryCleanupOnClientDisconnect(t *testing.T) {
	srv, _, _, store := setupAuthServer(t, true)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	tenantID := srv.devTenantID
	proj, _ := store.CreateProject(tenantID, "disc-app", "disc", "app", nil)
	dep, _ := store.CreateDeployment(tenantID, proj.ID, "commit456")

	ctx, cancel := context.WithCancel(context.Background())
	url := fmt.Sprintf("%s/api/v1/deployments/%s/logs?tenant_id=%s", ts.URL, dep.ID, tenantID)
	req, err := http.NewRequestWithContext(ctx, "GET", url, nil)
	if err != nil {
		t.Fatalf("failed to create request: %v", err)
	}
	req.Header.Set("Accept", "text/event-stream")

	client := &http.Client{}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("request failed: %v", err)
	}

	// Wait for subscription registration
	time.Sleep(50 * time.Millisecond)
	count := srv.broadcaster.SubscriberCount(dep.ID)
	if count != 1 {
		t.Errorf("expected 1 subscriber, got %d", count)
	}

	// Abruptly cancel client context and close body
	cancel()
	_ = resp.Body.Close()

	// Wait for handler to handle r.Context().Done() and unsubscribe
	time.Sleep(100 * time.Millisecond)
	countAfter := srv.broadcaster.SubscriberCount(dep.ID)
	if countAfter != 0 {
		t.Errorf("expected 0 subscribers after client disconnect, got %d", countAfter)
	}
}

func TestAPI_Logs_MultiSubscribers(t *testing.T) {
	broadcaster := controlplane.NewLogBroadcaster()
	depID := "dep_multi"

	var wg sync.WaitGroup
	subscriberCount := 5
	receivedCounts := make([]int, subscriberCount)

	for i := 0; i < subscriberCount; i++ {
		idx := i
		ch := broadcaster.Subscribe(depID)
		wg.Add(1)
		go func() {
			defer wg.Done()
			for entry := range ch {
				receivedCounts[idx]++
				if entry.Final {
					break
				}
			}
		}()
	}

	// Publish 10 messages
	for m := 0; m < 10; m++ {
		broadcaster.Publish(controlplane.LogEntry{
			DeploymentID: depID,
			Message:      fmt.Sprintf("Message %d", m),
		})
	}

	// Close deployment
	broadcaster.CloseDeployment(depID, controlplane.StatusRunning)
	wg.Wait()

	for i := 0; i < subscriberCount; i++ {
		// 10 messages + 1 final message = 11
		if receivedCounts[i] != 11 {
			t.Errorf("subscriber %d received %d messages, expected 11", i, receivedCounts[i])
		}
	}
}
