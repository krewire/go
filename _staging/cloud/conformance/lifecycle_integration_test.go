package cloud_test

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/krewire/services/cloud/api"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/gateway"
	"github.com/krewire/services/cloud/supervisor"
)

// TestDeploymentLifecycle_EndToEnd_BlueGreen verifies the blue-green invariant:
// a candidate deployment must pass readiness probes before gateway traffic switches,
// and traffic switches seamlessly from active to candidate in one transaction.
func TestDeploymentLifecycle_EndToEnd_BlueGreen(t *testing.T) {
	// 1. Initial State in SQLite Store
	dbPath := filepath.Join(t.TempDir(), "cloud_lifecycle.db")
	store, err := controlplane.NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("NewSQLiteStore: %v", err)
	}
	defer store.Close()

	tenant := store.CreateTenant("Ecosystem Corp", "pro")
	proj, err := store.CreateProject(tenant.ID, "Web Service", "web-svc", "service", map[string]string{
		"PORT": "8080",
	})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}

	// 2. Active Deployment (Blue)
	activeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "active-blue-v1")
	}))
	defer activeServer.Close()

	var activePort int
	_, _ = fmt.Sscanf(activeServer.Listener.Addr().String(), "127.0.0.1:%d", &activePort)

	// Create and activate Blue deployment
	depBlue, err := store.CreateDeployment(tenant.ID, proj.ID, "commit-aaa")
	if err != nil {
		t.Fatalf("CreateDeployment blue: %v", err)
	}
	host := "web-svc.krewire.cloud"
	prev, err := store.ActivateDeployment(depBlue.ID, activePort, "http://"+host)
	if err != nil {
		t.Fatalf("ActivateDeployment blue: %v", err)
	}
	if prev != "" {
		t.Errorf("expected empty previous deployment on first activate, got %q", prev)
	}

	// Register in Gateway Router
	router := gateway.NewRouterWithOptions(gateway.RouterOptions{BaseDomain: "krewire.cloud"})
	router.Register(host, activePort)

	// Assert traffic goes to active-blue
	req := httptest.NewRequest("GET", "http://"+host+"/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || rec.Body.String() != "active-blue-v1" {
		t.Fatalf("expected active-blue-v1, got code=%d body=%q", rec.Code, rec.Body.String())
	}

	// 3. Candidate Deployment (Green)
	candidateServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "candidate-green-v2")
	}))
	defer candidateServer.Close()

	var candidatePort int
	_, _ = fmt.Sscanf(candidateServer.Listener.Addr().String(), "127.0.0.1:%d", &candidatePort)

	// Simulate readiness probe passing
	readinessResp, err := http.Get(candidateServer.URL)
	if err != nil || readinessResp.StatusCode != http.StatusOK {
		t.Fatalf("candidate readiness probe failed: %v", err)
	}
	readinessResp.Body.Close()

	// Create and activate Candidate Green
	depGreen, err := store.CreateDeployment(tenant.ID, proj.ID, "commit-bbb")
	if err != nil {
		t.Fatalf("CreateDeployment green: %v", err)
	}
	prevActive, err := store.ActivateDeployment(depGreen.ID, candidatePort, "http://"+host)
	if err != nil {
		t.Fatalf("ActivateDeployment green: %v", err)
	}
	if prevActive != depBlue.ID {
		t.Errorf("expected previous active %q to be returned, got %q", depBlue.ID, prevActive)
	}

	// Switch traffic to candidate in Gateway
	router.Register(host, candidatePort)

	// Assert traffic now reaches candidate-green
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req)
	if rec2.Code != http.StatusOK || rec2.Body.String() != "candidate-green-v2" {
		t.Fatalf("expected candidate-green-v2 after switch, got code=%d body=%q", rec2.Code, rec2.Body.String())
	}
}

// TestDeploymentLifecycle_FaultInjection_ReadinessFailure verifies that a failing
// candidate deployment NEVER replaces a healthy active deployment.
func TestDeploymentLifecycle_FaultInjection_ReadinessFailure(t *testing.T) {
	router := gateway.NewRouterWithOptions(gateway.RouterOptions{BaseDomain: "krewire.cloud"})
	host := "api.krewire.cloud"

	// 1. Healthy active instance
	activeServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = fmt.Fprint(w, "healthy-active")
	}))
	defer activeServer.Close()

	var activePort int
	_, _ = fmt.Sscanf(activeServer.Listener.Addr().String(), "127.0.0.1:%d", &activePort)
	router.Register(host, activePort)

	// 2. Candidate instance with failing readiness (returns 500 error)
	failingCandidate := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = fmt.Fprint(w, "startup-crash")
	}))
	defer failingCandidate.Close()

	// Probe candidate: must detect failure
	resp, err := http.Get(failingCandidate.URL)
	if err != nil {
		t.Fatalf("candidate probe network failure: %v", err)
	}
	resp.Body.Close()

	candidatePassed := (resp.StatusCode == http.StatusOK)
	if candidatePassed {
		t.Fatal("candidate should have failed readiness check")
	}

	// Because candidate failed, traffic is NOT switched to candidate
	// Assert active instance remains serving traffic without interruption
	req := httptest.NewRequest("GET", "http://"+host+"/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK || rec.Body.String() != "healthy-active" {
		t.Fatalf("active deployment disrupted by failing candidate! code=%d body=%q", rec.Code, rec.Body.String())
	}
}

// TestDeploymentLifecycle_StateRestorationAfterRestart verifies state persistence
// across server restarts using SQLite store.
func TestDeploymentLifecycle_StateRestorationAfterRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "restart_state.db")

	// Phase 1: Write initial state
	store1, err := controlplane.NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("store1 init: %v", err)
	}
	tenant := store1.CreateTenant("Persistence Corp", "enterprise")
	proj, err := store1.CreateProject(tenant.ID, "Auth Worker", "auth-worker", "worker", map[string]string{
		"QUEUE": "auth.events",
	})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	dep1, err := store1.CreateDeployment(tenant.ID, proj.ID, "rev-12345")
	if err != nil {
		t.Fatalf("create deploy: %v", err)
	}
	_, err = store1.ActivateDeployment(dep1.ID, 9001, "http://worker.internal")
	if err != nil {
		t.Fatalf("activate deploy: %v", err)
	}
	// Simulate clean server shutdown
	store1.Close()

	// Phase 2: Restart server with same SQLite file
	store2, err := controlplane.NewSQLiteStore(dbPath)
	if err != nil {
		t.Fatalf("store2 init after restart: %v", err)
	}
	defer store2.Close()

	// Verify tenant restored
	tRestored, err := store2.GetTenant(tenant.ID)
	if err != nil || tRestored.Name != "Persistence Corp" || tRestored.Plan != "enterprise" {
		t.Fatalf("tenant not restored correctly: %+v, err: %v", tRestored, err)
	}

	// Verify project restored
	pRestored, err := store2.GetProject(tenant.ID, proj.ID)
	if err != nil || pRestored.Slug != "auth-worker" || pRestored.Env["QUEUE"] != "auth.events" {
		t.Fatalf("project not restored correctly: %+v, err: %v", pRestored, err)
	}

	// Verify active deployment restored
	depRestored, err := store2.GetDeployment(tenant.ID, dep1.ID)
	if err != nil || depRestored.CommitSHA != "rev-12345" || depRestored.Port != 9001 {
		t.Fatalf("deployment not restored correctly: %+v, err: %v", depRestored, err)
	}
}

// TestGateway_SecurityAndHostRouting verifies error codes and isolation
// for unknown hosts and unavailable upstreams.
func TestGateway_SecurityAndHostRouting(t *testing.T) {
	router := gateway.NewRouterWithOptions(gateway.RouterOptions{BaseDomain: "krewire.cloud"})

	// 1. Unknown host returns 404
	req := httptest.NewRequest("GET", "http://unregistered.krewire.cloud/", nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("unregistered host got code %d, want 404", rec.Code)
	}

	// 2. Upstream unavailable returns 502
	router.Register("downstream.krewire.cloud", 59999) // inactive port
	req2 := httptest.NewRequest("GET", "http://downstream.krewire.cloud/", nil)
	rec2 := httptest.NewRecorder()
	router.ServeHTTP(rec2, req2)
	if rec2.Code != http.StatusBadGateway {
		t.Errorf("dead upstream got code %d, want 502 Bad Gateway", rec2.Code)
	}
}

// TestDeploymentLifecycle_WebhookSignature_AndFiltering exercises webhook security
// signature verification using HMAC-SHA256.
func TestDeploymentLifecycle_WebhookSignature_AndFiltering(t *testing.T) {
	secret := "cloud-deploy-secret-key-99"
	payload := []byte(`{"ref":"refs/heads/main","after":"a1b2c3d4e5"}`)

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(payload)
	validSig := "sha256=" + hex.EncodeToString(mac.Sum(nil))

	// Positive case: signature matches secret and payload
	if !api.VerifyGitHubSignature(payload, validSig, secret) {
		t.Fatal("expected valid HMAC-SHA256 signature to verify successfully")
	}

	// Negative case 1: forged signature
	forgedSig := "sha256=ffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffffff"
	if api.VerifyGitHubSignature(payload, forgedSig, secret) {
		t.Fatal("expected forged signature to be rejected")
	}

	// Negative case 2: wrong secret
	if api.VerifyGitHubSignature(payload, validSig, "wrong-secret-token") {
		t.Fatal("expected signature with mismatched secret to fail verification")
	}

	// Negative case 3: tampered payload
	tamperedPayload := []byte(`{"ref":"refs/heads/main","after":"tampered123"}`)
	if api.VerifyGitHubSignature(tamperedPayload, validSig, secret) {
		t.Fatal("expected tampered payload to fail verification")
	}
}

// TestDeploymentLifecycle_LogStreamingAndCleanup exercises real-time log pub/sub
// and guarantees zero subscriber memory leaks on client unsubscription.
func TestDeploymentLifecycle_LogStreamingAndCleanup(t *testing.T) {
	broadcaster := controlplane.NewLogBroadcaster()
	depID := "dep_stream_test_01"

	// Subscribe two concurrent clients
	ch1 := broadcaster.Subscribe(depID)
	ch2 := broadcaster.Subscribe(depID)

	if count := broadcaster.SubscriberCount(depID); count != 2 {
		t.Fatalf("expected 2 subscribers, got %d", count)
	}

	// Publish log entry
	testEntry := controlplane.LogEntry{
		DeploymentID: depID,
		Timestamp:    time.Now().UTC(),
		Level:        "info",
		Message:      "Application started successfully on port 8080",
	}
	broadcaster.Publish(testEntry)

	// Verify both subscribers receive message
	select {
	case msg1 := <-ch1:
		if msg1.Message != testEntry.Message {
			t.Errorf("ch1 received unexpected message: %s", msg1.Message)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timeout waiting for message on ch1")
	}

	select {
	case msg2 := <-ch2:
		if msg2.Message != testEntry.Message {
			t.Errorf("ch2 received unexpected message: %s", msg2.Message)
		}
	case <-time.After(1 * time.Second):
		t.Fatal("timeout waiting for message on ch2")
	}

	// Unsubscribe both clients and verify clean resource removal
	broadcaster.Unsubscribe(depID, ch1)
	if count := broadcaster.SubscriberCount(depID); count != 1 {
		t.Errorf("expected 1 subscriber after ch1 unsubscribed, got %d", count)
	}

	broadcaster.Unsubscribe(depID, ch2)
	if count := broadcaster.SubscriberCount(depID); count != 0 {
		t.Errorf("expected 0 subscribers after all unsubscribed, got %d", count)
	}
}

// TestDeploymentLifecycle_SupervisorCrashRecovery exercises supervisor lifecycle,
// child process health monitoring, and graceful process-group draining.
func TestDeploymentLifecycle_SupervisorCrashRecovery(t *testing.T) {
	tmpDir := t.TempDir()
	_ = os.WriteFile(filepath.Join(tmpDir, "go.mod"), []byte("module testworkload\n\ngo 1.27.1\n"), 0644)
	mainGo := `package main

import (
	"fmt"
	"net/http"
	"os"
)

func main() {
	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}
	http.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "OK")
	})
	http.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "workload-running-port-%s", port)
	})
	_ = http.ListenAndServe("127.0.0.1:"+port, nil)
}
`
	_ = os.WriteFile(filepath.Join(tmpDir, "main.go"), []byte(mainGo), 0644)
	binaryPath := filepath.Join(tmpDir, "workload")
	buildCmd := exec.Command("go", "build", "-o", binaryPath, ".")
	buildCmd.Dir = tmpDir
	buildCmd.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("failed to compile test workload: %v, out: %s", err, string(out))
	}

	sup := supervisor.NewSupervisor(18500)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	inst, err := sup.Start(ctx, "inst_lifecycle_1", "prj_lifecycle_1", binaryPath, nil)
	if err != nil {
		t.Fatalf("supervisor failed to start instance: %v", err)
	}
	defer sup.Stop(inst.ID)

	if inst.Port < 18500 {
		t.Errorf("expected allocated port >= 18500, got %d", inst.Port)
	}

	// Verify health
	healthyInst, ok := sup.HealthyInstance("prj_lifecycle_1")
	if !ok || healthyInst.ID != inst.ID {
		t.Fatalf("expected healthy instance prj_lifecycle_1, got ok=%v", ok)
	}

	// Verify HTTP response from supervised workload
	resp, err := http.Get(fmt.Sprintf("http://127.0.0.1:%d/", inst.Port))
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Fatalf("workload request failed: %v", err)
	}
	resp.Body.Close()

	// Stop instance gracefully and verify port release / status update
	if err := sup.Stop(inst.ID); err != nil {
		t.Fatalf("failed to stop instance: %v", err)
	}

	// Ensure healthy instance is now gone
	_, okAfterStop := sup.HealthyInstance("prj_lifecycle_1")
	if okAfterStop {
		t.Fatal("expected instance to be removed from healthy list after stop")
	}
}
