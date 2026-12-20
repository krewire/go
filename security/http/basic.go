// Package sec — BasicAuth re-export.
//
// Deprecated: use pkg.krewire.com/go/auth.BasicAuth.
package sec

import "pkg.krewire.com/go/security/auth"

// BasicVerifier validates an identifier/password pair.
//
// Deprecated: use auth.BasicVerifier.
type BasicVerifier = auth.BasicVerifier

var (
	BasicAuth = auth.BasicAuth
)
