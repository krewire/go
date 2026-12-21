// Package krewtest provides an expressive, PestPHP/Vitest-inspired testing
// framework for Go, featuring BDD suites (Describe, It, BeforeEach, AfterEach),
// fluent assertions (Expect(t, val).ToEqual(...)), and HTTP handler assertions.
package krewtest

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

// Suite represents a scoped test group with lifecycle hooks.
type Suite struct {
	t      *testing.T
	before []func()
	after  []func()
}

// Describe groups related test cases with optional BeforeEach/AfterEach hooks.
func Describe(t *testing.T, name string, fn func(s *Suite)) {
	t.Helper()
	t.Run(name, func(sub *testing.T) {
		sub.Helper()
		s := &Suite{t: sub}
		fn(s)
	})
}

// BeforeEach registers a hook that runs before every It in this Suite.
func (s *Suite) BeforeEach(fn func()) { s.before = append(s.before, fn) }

// AfterEach registers a hook that runs after every It in this Suite.
func (s *Suite) AfterEach(fn func()) { s.after = append(s.after, fn) }

// It defines an individual test case inside a Suite.
func (s *Suite) It(name string, fn func(t *testing.T)) {
	s.t.Helper()
	s.t.Run(name, func(sub *testing.T) {
		sub.Helper()
		for _, hook := range s.before {
			hook()
		}
		defer func() {
			for i := len(s.after) - 1; i >= 0; i-- {
				s.after[i]()
			}
		}()
		fn(sub)
	})
}

// Assertion wraps an actual value for fluent, Pest/Vitest-style expectations.
type Assertion[T any] struct {
	t       *testing.T
	actual  T
	negated bool
}

// Expect starts a fluent assertion chain for actual.
func Expect[T any](t *testing.T, actual T) *Assertion[T] {
	t.Helper()
	return &Assertion[T]{t: t, actual: actual}
}

// Not inverts the next assertion in the chain.
func (a *Assertion[T]) Not() *Assertion[T] {
	return &Assertion[T]{t: a.t, actual: a.actual, negated: !a.negated}
}

func (a *Assertion[T]) check(cond bool, msg string) *Assertion[T] {
	a.t.Helper()
	pass := cond
	if a.negated {
		pass = !cond
		msg = "not " + msg
	}
	if !pass {
		a.t.Fatalf("expectation failed (%s): actual=%#v", msg, a.actual)
	}
	return a
}

// ToBe asserts strict equality (reflect.DeepEqual).
func (a *Assertion[T]) ToBe(expected T) *Assertion[T] {
	a.t.Helper()
	return a.check(reflect.DeepEqual(a.actual, expected), fmt.Sprintf("to be %#v", expected))
}

// ToEqual aliases ToBe for Pest/Vitest ergonomics.
func (a *Assertion[T]) ToEqual(expected T) *Assertion[T] {
	a.t.Helper()
	return a.ToBe(expected)
}

// ToBeTrue asserts that actual is boolean true.
func (a *Assertion[T]) ToBeTrue() *Assertion[T] {
	a.t.Helper()
	b, ok := any(a.actual).(bool)
	return a.check(ok && b, "to be true")
}

// ToBeFalse asserts that actual is boolean false.
func (a *Assertion[T]) ToBeFalse() *Assertion[T] {
	a.t.Helper()
	b, ok := any(a.actual).(bool)
	return a.check(ok && !b, "to be false")
}

// ToBeNil asserts that actual is nil.
func (a *Assertion[T]) ToBeNil() *Assertion[T] {
	a.t.Helper()
	return a.check(isNil(a.actual), "to be nil")
}

// ToContain asserts substring containment (for strings) or slice element presence.
func (a *Assertion[T]) ToContain(needle any) *Assertion[T] {
	a.t.Helper()
	if s, ok := any(a.actual).(string); ok {
		sub, sok := needle.(string)
		return a.check(sok && strings.Contains(s, sub), fmt.Sprintf("to contain %q", needle))
	}
	rv := reflect.ValueOf(a.actual)
	if rv.Kind() == reflect.Slice || rv.Kind() == reflect.Array {
		found := false
		for i := 0; i < rv.Len(); i++ {
			if reflect.DeepEqual(rv.Index(i).Interface(), needle) {
				found = true
				break
			}
		}
		return a.check(found, fmt.Sprintf("to contain %#v", needle))
	}
	return a.check(false, fmt.Sprintf("to contain %#v", needle))
}

// ToHaveLen asserts length for strings, slices, maps, or arrays.
func (a *Assertion[T]) ToHaveLen(n int) *Assertion[T] {
	a.t.Helper()
	rv := reflect.ValueOf(a.actual)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Map, reflect.Array:
		return a.check(rv.Len() == n, fmt.Sprintf("to have len %d (got %d)", n, rv.Len()))
	default:
		return a.check(false, fmt.Sprintf("to have len %d", n))
	}
}

// HTTPClient provides fluent HTTP handler testing assertions.
type HTTPClient struct {
	t       *testing.T
	handler http.Handler
}

// HTTP creates a fluent HTTP test helper for handler.
func HTTP(t *testing.T, handler http.Handler) *HTTPClient {
	return &HTTPClient{t: t, handler: handler}
}

// HTTPResponse wraps an httptest.ResponseRecorder with fluent assertions.
type HTTPResponse struct {
	t   *testing.T
	rec *httptest.ResponseRecorder
}

// Get dispatches a GET request against the handler.
func (c *HTTPClient) Get(path string) *HTTPResponse {
	c.t.Helper()
	rec := httptest.NewRecorder()
	c.handler.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
	return &HTTPResponse{t: c.t, rec: rec}
}

// AssertStatus verifies the HTTP status code.
func (r *HTTPResponse) AssertStatus(code int) *HTTPResponse {
	r.t.Helper()
	if r.rec.Code != code {
		r.t.Fatalf("HTTP status = %d, want %d (body: %s)", r.rec.Code, code, r.rec.Body.String())
	}
	return r
}

// AssertContains verifies the response body contains substr.
func (r *HTTPResponse) AssertContains(substr string) *HTTPResponse {
	r.t.Helper()
	if !strings.Contains(r.rec.Body.String(), substr) {
		r.t.Fatalf("HTTP body missing %q:\n%s", substr, r.rec.Body.String())
	}
	return r
}

func isNil(v any) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Ptr, reflect.Interface, reflect.Slice, reflect.Map, reflect.Chan, reflect.Func:
		return rv.IsNil()
	default:
		return false
	}
}
