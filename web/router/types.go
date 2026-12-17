package router

import (
	"net/http"
	"strconv"
)

// Middleware wraps an http.Handler with cross-cutting functionality.
type Middleware func(next http.Handler) http.Handler

// Params holds the path variables extracted from a route pattern.
type Params map[string]string

// Get returns the parameter value for key, or "" if absent.
func (p Params) Get(key string) string {
	return p[key]
}

// Or returns the parameter value for key, or fallback when absent or empty.
func (p Params) Or(key, fallback string) string {
	if v := p[key]; v != "" {
		return v
	}
	return fallback
}

// Int parses the parameter value for key as an int.
func (p Params) Int(key string) (int, bool) {
	v := p[key]
	if v == "" {
		return 0, false
	}
	n, err := strconv.Atoi(v)
	return n, err == nil
}

// Int64 parses the parameter value for key as an int64.
func (p Params) Int64(key string) (int64, bool) {
	v := p[key]
	if v == "" {
		return 0, false
	}
	n, err := strconv.ParseInt(v, 10, 64)
	return n, err == nil
}

// HandlerFunc handles an HTTP request with route parameters.
type HandlerFunc func(http.ResponseWriter, *http.Request, Params)

// Controller is a cohesive set of routes.
type Controller interface {
	Register(r *Router)
}

// Registrar is the manual-registry counterpart to Controller.
type Registrar interface {
	RegisterRoutes(r *Router)
}

type registrarFunc func(*Router)

func (fn registrarFunc) RegisterRoutes(r *Router) { fn(r) }

// AsRegistrar wraps fn as a Registrar.
func AsRegistrar(fn func(*Router)) Registrar { return registrarFunc(fn) }

// PathParams supplies values for {param} segments in reverse URL generation.
type PathParams map[string]string
