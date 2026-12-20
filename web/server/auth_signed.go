package web

import "pkg.krewire.com/go/security/auth"

// RequireSignedRequest verifies a service-to-service request signature for
// purpose before the handler runs: the body is buffered (bounded), verified
// with auth.VerifyRequest, and handed to the handler as a fresh reader.
// Missing configuration fails closed with 503 "not_configured".
func RequireSignedRequest(purpose string, cfg auth.RequestSigning, opts ...auth.SignedRequestOptions) Middleware {
	return Middleware(auth.RequireSignedRequest(purpose, cfg, opts...))
}
