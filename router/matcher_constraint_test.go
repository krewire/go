package router

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRouteWhereConstraints(t *testing.T) {
	r := New()
	r.GET("/users/{id}").Where("id", `[0-9]+`).Handle(func(w http.ResponseWriter, req *http.Request, p Params) {
		w.WriteHeader(http.StatusOK)
	})

	recOK := httptest.NewRecorder()
	r.ServeHTTP(recOK, httptest.NewRequest(http.MethodGet, "/users/123", nil))
	if recOK.Code != http.StatusOK {
		t.Fatalf("expected 200 for numeric id, got %d", recOK.Code)
	}

	recBad := httptest.NewRecorder()
	r.ServeHTTP(recBad, httptest.NewRequest(http.MethodGet, "/users/abc", nil))
	if recBad.Code != http.StatusNotFound {
		t.Fatalf("expected 404 for non-numeric id, got %d", recBad.Code)
	}
}
