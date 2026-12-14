package web

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGenericBindAndParams(t *testing.T) {
	type payload struct {
		Name string `json:"name" validate:"required,min=2"`
	}

	req := httptest.NewRequest(http.MethodPost, "/users/42", strings.NewReader(`{"name":"Ada"}`))
	req.Header.Set("Content-Type", "application/json")
	wr := Wrap(req, Params{"id": "42"})

	if id, ok := wr.Params.Int("id"); !ok || id != 42 {
		t.Fatalf("Params.Int = (%d, %v)", id, ok)
	}
	if wr.Params.Or("missing", "def") != "def" {
		t.Fatal("Params.Or failed")
	}

	got, err := Bind[payload](wr)
	if err != nil || got.Name != "Ada" {
		t.Fatalf("Bind[payload] = (%+v, %v)", got, err)
	}
}
