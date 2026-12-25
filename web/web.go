// Package web provides a single unified entry point for Krewire HTTP services:
// Router, typed request-response handlers, security/CSRF/CORS middleware,
// service mounting, API key authentication, and the resilient HTTP client.
//
// Existing subpackages (web/router, web/server, web/http) remain available for
// backward compatibility.
package web

import (
	"net/http"

	httpclient "pkg.krewire.com/go/web/http"
	server "pkg.krewire.com/go/web/server"
)

// Core router and typed request-response types.
type (
	Router             = server.Router
	Route              = server.Route
	Request            = server.Request
	Response           = server.Response
	Params             = server.Params
	HandlerFunc        = server.HandlerFunc
	Middleware         = server.Middleware
	BaseController     = server.BaseController
	CSRFOptions        = server.CSRFOptions
	SecurityOptions    = server.SecurityOptions
	CORSOptions        = server.CORSOptions
	Session            = server.Session
	SessionStore       = server.SessionStore
	IdempotencyOptions = server.IdempotencyOptions
	IdempotencyStore   = server.IdempotencyStore
)

// HTTP client types.
type (
	Client         = httpclient.Client
	ClientOption   = httpclient.Option
	ClientResponse = httpclient.Response
)

// Router, handler, middleware, and response constructors.
var (
	NewRouter                 = server.NewRouter
	NewMemorySessionStore     = server.NewMemorySessionStore
	NewMemoryIdempotencyStore = server.NewMemoryIdempotencyStore
	CSRF                      = server.CSRF
	CORS                      = server.CORS
	SecurityHeaders           = server.SecurityHeaders
	Sessions                  = server.Sessions
	Idempotency               = server.Idempotency
	CSRFFrom                  = server.CSRFFrom
	SessionFrom               = server.SessionFrom
	ErrorFor                  = server.ErrorFor

	OK         = server.OK
	Created    = server.Created
	NoContent  = server.NoContent
	BadRequest = server.BadRequest
	Forbidden  = server.Forbidden
	NotFound   = server.NotFound
	Conflict   = server.Conflict
)

// Client constructors and options.
var (
	NewClient          = httpclient.New
	WithBaseURL        = httpclient.WithBaseURL
	WithHeader         = httpclient.WithHeader
	WithTimeout        = httpclient.WithTimeout
	WithRetry          = httpclient.WithRetry
	WithCircuitBreaker = httpclient.WithCircuitBreaker
)

// H adapts a typed request-response function into a Router HandlerFunc.
func H[In, Out any](fn func(*Request, *In) (Out, error)) HandlerFunc {
	return server.H(func(r *Request, in *In) (any, error) {
		return fn(r, in)
	})
}

// Wrap converts a standard http.HandlerFunc into a Router HandlerFunc.
func Wrap(fn http.HandlerFunc) HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request, p Params) {
		for k, v := range p {
			if v != "" {
				r.SetPathValue(k, v)
			}
		}
		fn(w, r)
	}
}
