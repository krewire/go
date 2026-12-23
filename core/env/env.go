// Package env defines the target environments a Krewire workload runs in and
// how they are resolved from configuration.
package env

import (
	"fmt"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

// Env is the target environment a workload runs in.
type Env string

const (
	// EnvLocal is the developer-machine default.
	EnvLocal Env = "local"
	// EnvStaging is the pre-production verification environment.
	EnvStaging Env = "staging"
	// EnvTesting is the automated-test environment.
	EnvTesting Env = "testing"
	// EnvProduction is the live serving environment.
	EnvProduction Env = "production"
)

// DefaultEnv is assumed when no environment is declared anywhere.
const DefaultEnv = EnvLocal

// Envs returns every built-in environment in canonical order.
func Envs() []Env {
	return []Env{EnvLocal, EnvStaging, EnvTesting, EnvProduction}
}

// String returns the canonical lowercase name.
func (e Env) String() string { return string(e) }

// IsBuiltin reports whether e is one of the built-in environments.
func (e Env) IsBuiltin() bool {
	switch e {
	case EnvLocal, EnvStaging, EnvTesting, EnvProduction:
		return true
	default:
		return false
	}
}

// ParseEnv resolves s into an Env. Empty (after trimming) yields DefaultEnv;
// matching is case-insensitive. Built-in environments (local, staging, testing,
// production) as well as custom environment identifiers ([a-z0-9][a-z0-9_-]*)
// are accepted; invalid names return errs.UsageError.
func ParseEnv(s string) (Env, error) {
	norm := strings.ToLower(strings.TrimSpace(s))
	if norm == "" {
		return DefaultEnv, nil
	}
	if !isValidEnvName(norm) {
		return "", errs.UsageError(fmt.Sprintf("invalid environment %q: use alphanumeric characters, hyphens, or underscores", s))
	}
	return Env(norm), nil
}

func isValidEnvName(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlnum := (c >= 'a' && c <= 'z') || (c >= '0' && c <= '9')
		if i == 0 && !isAlnum {
			return false
		}
		if !isAlnum && c != '-' && c != '_' {
			return false
		}
	}
	return true
}
