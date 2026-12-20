// Package sec provides Krewire Security — browser hardening, CSRF, and
// policy. Authentication primitives have moved to pkg.krewire.com/go/security/auth
// (Krewire Auth); this file re-exports auth for backward compatibility.
package sec

import "pkg.krewire.com/go/security/auth"

// Identity is the authenticated caller.
//
// Deprecated: use auth.Identity.
type Identity = auth.Identity

var (
	// Deprecated: use auth.IdentityFrom.
	IdentityFrom = auth.IdentityFrom
	Unauthorized = auth.Unauthorized
	Forbidden    = auth.Forbidden
)
