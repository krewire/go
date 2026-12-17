// Package sec — BasicAuth re-export.
//
// Deprecated: use go.krewire.com/auth.BasicAuth.
package sec

import "go.krewire.com/security/auth"

// BasicVerifier validates an identifier/password pair.
//
// Deprecated: use auth.BasicVerifier.
type BasicVerifier = auth.BasicVerifier

var (
	BasicAuth = auth.BasicAuth
)
