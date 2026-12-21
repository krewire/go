package security_test

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pkg.krewire.com/go/app/security"
	"pkg.krewire.com/go/security/auth"
)

type createUserInput struct {
	Email string `json:"email" validate:"required,email"`
	Name  string `json:"name" validate:"required,min:2"`
}

func TestValidationAndGuards(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(`{"email":"alice@krewire.com","name":"Alice"}`))
	var input createUserInput
	if err := security.DecodeAndValidate(req, &input); err != nil {
		t.Fatalf("DecodeAndValidate valid: %v", err)
	}

	badReq := httptest.NewRequest(http.MethodPost, "/users", strings.NewReader(`{"email":"not-an-email","name":""}`))
	if err := security.DecodeAndValidate(badReq, &input); err == nil {
		t.Fatal("expected validation error for invalid input")
	}

	guard := security.BasicGuard("Krewire", func(user, pass string) (*auth.Identity, error) {
		if user == "admin" && pass == "secret" {
			return &auth.Identity{Subject: "admin"}, nil
		}
		return nil, errors.New("invalid credentials")
	})
	protected := guard(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	unauthRec := httptest.NewRecorder()
	protected.ServeHTTP(unauthRec, httptest.NewRequest(http.MethodGet, "/", nil))
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", unauthRec.Code)
	}

	authReq := httptest.NewRequest(http.MethodGet, "/", nil)
	authReq.SetBasicAuth("admin", "secret")
	authRec := httptest.NewRecorder()
	protected.ServeHTTP(authRec, authReq)
	if authRec.Code != http.StatusOK {
		t.Fatalf("authenticated status = %d, want 200", authRec.Code)
	}
}
