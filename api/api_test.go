package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/krewire/services/cloud/billing"
	"github.com/krewire/services/cloud/controlplane"
	"github.com/krewire/services/cloud/gateway"
	"github.com/krewire/services/cloud/runner"
	"github.com/krewire/services/cloud/supervisor"
)

func TestAPI_Server(t *testing.T) {
	store := controlplane.NewStore()
	builder := runner.NewBuilder()
	sup := supervisor.NewSupervisor(18000)
	router := gateway.NewRouter("krewire.dev")
	meter := billing.NewMeter()

	srv := NewServer(Config{
		Store:      store,
		Builder:    builder,
		Supervisor: sup,
		Router:     router,
		Meter:      meter,
		BaseDomain: "krewire.dev",
	})

	handler := srv.Handler()

	// 1. Healthz
	req := httptest.NewRequest("GET", "/healthz", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Result().StatusCode)
	}

	// 2. Create Tenant
	tenantBody := []byte(`{"name":"Nusantara Corp","plan":"pro"}`)
	req = httptest.NewRequest("POST", "/api/v1/tenants", bytes.NewReader(tenantBody))
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", w.Result().StatusCode)
	}
	var createdTenant controlplane.Tenant
	_ = json.NewDecoder(w.Result().Body).Decode(&createdTenant)
	if createdTenant.ID == "" || createdTenant.Plan != "pro" {
		t.Fatalf("unexpected tenant: %+v", createdTenant)
	}

	// 3. Create Project
	projBody, _ := json.Marshal(map[string]any{
		"tenant_id": createdTenant.ID,
		"name":      "Portal Web",
		"slug":      "portal-web",
		"kind":      "site",
	})
	req = httptest.NewRequest("POST", "/api/v1/projects", bytes.NewReader(projBody))
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusCreated {
		t.Fatalf("expected 201, got %d", w.Result().StatusCode)
	}

	// 4. List Projects
	req = httptest.NewRequest("GET", "/api/v1/projects?tenant_id="+createdTenant.ID, nil)
	w = httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	if w.Result().StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", w.Result().StatusCode)
	}
	var projects []*controlplane.Project
	_ = json.NewDecoder(w.Result().Body).Decode(&projects)
	if len(projects) != 1 || projects[0].Slug != "portal-web" {
		t.Fatalf("unexpected projects: %+v", projects)
	}
}
