package api

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/krewire/services/cloud/controlplane"
)

// The log stream must outlive the server's WriteTimeout while other
// handlers keep it.
func TestAPI_Logs_SSEOutlivesServerWriteTimeout(t *testing.T) {
	srv, _, _, store := setupAuthServer(t, true)
	ts := httptest.NewUnstartedServer(srv.Handler())
	ts.Config.WriteTimeout = 300 * time.Millisecond
	ts.Start()
	defer ts.Close()

	tenantID := srv.devTenantID
	proj, _ := store.CreateProject(tenantID, "long-app", "long", "app", nil)
	dep, _ := store.CreateDeployment(tenantID, proj.ID, "c0ffee1")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	url := fmt.Sprintf("%s/api/v1/deployments/%s/logs?tenant_id=%s", ts.URL, dep.ID, tenantID)
	req, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	req.Header.Set("Accept", "text/event-stream")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer resp.Body.Close()

	go func() {
		for i := 1; i <= 3; i++ {
			time.Sleep(350 * time.Millisecond) // each gap exceeds WriteTimeout
			srv.broadcaster.Publish(controlplane.LogEntry{DeploymentID: dep.ID, Message: fmt.Sprintf("live %d", i)})
		}
		time.Sleep(100 * time.Millisecond)
		srv.broadcaster.CloseDeployment(dep.ID, controlplane.StatusRunning)
	}()

	var got []string
	reader := bufio.NewReader(resp.Body)
	for {
		line, err := reader.ReadString('\n')
		if err != nil {
			break
		}
		if payload, ok := strings.CutPrefix(strings.TrimSpace(line), "data: "); ok {
			var entry controlplane.LogEntry
			if err := json.Unmarshal([]byte(payload), &entry); err == nil {
				got = append(got, entry.Message)
				if entry.Final {
					break
				}
			}
		}
	}
	if len(got) != 4 || got[0] != "live 1" || got[2] != "live 3" || !strings.Contains(got[3], "finished") {
		t.Fatalf("stream was cut or incomplete after %d events: %v", len(got), got)
	}
}
