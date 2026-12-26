package http_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apphttp "pkg.krewire.com/go/app/http"
	"pkg.krewire.com/go/web/router"
)

type createUserDTO struct {
	Email string `json:"email" validate:"required,email"`
}

func TestRequestResponseAndHandlerAdapt(t *testing.T) {
	k := apphttp.NewKernel(apphttp.Options{
		AppName:     "ctx-test",
		Environment: "testing",
		DisableCSRF: true,
	})

	k.Router.Post("/users/{id}", apphttp.Adapt(func(req *apphttp.Request, res *apphttp.Response) error {
		id, ok := req.ParamInt("id")
		if !ok {
			return apphttp.BadRequest("invalid id", nil)
		}
		var dto createUserDTO
		if err := req.BindAndValidate(&dto); err != nil {
			return err
		}
		return res.JSON(http.StatusCreated, map[string]any{"id": id, "email": dto.Email})
	}, k.ErrorHandler()))

	// Validation error (422 Problem Details)
	badReq := httptest.NewRequest(http.MethodPost, "/users/7", bytes.NewBufferString(`{"email":"not-an-email"}`))
	badRec := httptest.NewRecorder()
	k.Router.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("got status %d, want 422: %s", badRec.Code, badRec.Body.String())
	}
	if !strings.Contains(badRec.Header().Get("Content-Type"), "application/problem+json") {
		t.Fatalf("expected problem+json content type, got %q", badRec.Header().Get("Content-Type"))
	}

	// Valid request (201 JSON)
	okReq := httptest.NewRequest(http.MethodPost, "/users/7", bytes.NewBufferString(`{"email":"ada@example.com"}`))
	okRec := httptest.NewRecorder()
	k.Router.ServeHTTP(okRec, okReq)
	if okRec.Code != http.StatusCreated {
		t.Fatalf("got status %d, want 201: %s", okRec.Code, okRec.Body.String())
	}
	var body map[string]any
	if err := json.Unmarshal(okRec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["id"] != float64(7) || body["email"] != "ada@example.com" {
		t.Fatalf("unexpected response body: %v", body)
	}

	// Global middleware via Kernel.Use
	k.Use(func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Global-Kernel", "active")
			next.ServeHTTP(w, r)
		})
	})
	k.Router.Get("/ping", func(w http.ResponseWriter, _ *http.Request, _ router.Params) {
		w.WriteHeader(http.StatusOK)
	})
	pingRec := httptest.NewRecorder()
	k.Router.ServeHTTP(pingRec, httptest.NewRequest(http.MethodGet, "/ping", nil))
	if pingRec.Header().Get("X-Global-Kernel") != "active" {
		t.Fatal("expected Kernel.Use global middleware header")
	}
}
