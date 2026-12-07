package middleware

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestCSRFMiddleware(t *testing.T) {
	dummyHandler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("success"))
	})

	csrfMiddleware := CSRF()
	handler := csrfMiddleware(dummyHandler)

	// 1. GET request sets cookie
	reqGet := httptest.NewRequest("GET", "/login", nil)
	wGet := httptest.NewRecorder()
	handler.ServeHTTP(wGet, reqGet)

	if wGet.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", wGet.Code)
	}
	cookies := wGet.Result().Cookies()
	var csrfCookie *http.Cookie
	for _, c := range cookies {
		if c.Name == CSRFCookieName {
			csrfCookie = c
			break
		}
	}
	if csrfCookie == nil || csrfCookie.Value == "" {
		t.Fatal("expected CSRF cookie to be set on GET")
	}

	// 2. POST without CSRF token or cookie -> 400 Bad Request
	reqPostNoCSRF := httptest.NewRequest("POST", "/login", strings.NewReader("email=test@example.com"))
	reqPostNoCSRF.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	wPostNoCSRF := httptest.NewRecorder()
	handler.ServeHTTP(wPostNoCSRF, reqPostNoCSRF)
	if wPostNoCSRF.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on missing CSRF, got %d", wPostNoCSRF.Code)
	}

	// 3. POST with cookie but mismatched form token -> 400 Bad Request
	formMismatched := url.Values{}
	formMismatched.Set("csrf_token", "invalid-token-123")
	reqPostMismatch := httptest.NewRequest("POST", "/login", strings.NewReader(formMismatched.Encode()))
	reqPostMismatch.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPostMismatch.AddCookie(csrfCookie)
	wPostMismatch := httptest.NewRecorder()
	handler.ServeHTTP(wPostMismatch, reqPostMismatch)
	if wPostMismatch.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request on mismatched CSRF, got %d", wPostMismatch.Code)
	}

	// 4. POST with matching token in form body -> 200 OK
	formValid := url.Values{}
	formValid.Set("csrf_token", csrfCookie.Value)
	reqPostValid := httptest.NewRequest("POST", "/login", strings.NewReader(formValid.Encode()))
	reqPostValid.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	reqPostValid.AddCookie(csrfCookie)
	wPostValid := httptest.NewRecorder()
	handler.ServeHTTP(wPostValid, reqPostValid)
	if wPostValid.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on valid CSRF, got %d: %s", wPostValid.Code, wPostValid.Body.String())
	}

	// 5. POST with matching token in header -> 200 OK
	reqPostHeader := httptest.NewRequest("POST", "/login", nil)
	reqPostHeader.Header.Set("X-CSRF-Token", csrfCookie.Value)
	reqPostHeader.AddCookie(csrfCookie)
	wPostHeader := httptest.NewRecorder()
	handler.ServeHTTP(wPostHeader, reqPostHeader)
	if wPostHeader.Code != http.StatusOK {
		t.Fatalf("expected 200 OK on valid header CSRF, got %d", wPostHeader.Code)
	}
}
