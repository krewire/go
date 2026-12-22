package sec

import (
	"errors"
	"fmt"
	"os"
	"regexp"
	"sort"
	"strings"
)

// Secret references use the syntax `${env:NAME}` (the configuration decision
// record, docs/foundation/decisions/project-configuration-contract.md, keeps
// it under every option). A reference is resolved at execution time and the
// value is never persisted (#165).
var (
	secretRefRe = regexp.MustCompile(`^\$\{env:([A-Za-z_][A-Za-z0-9_]*)\}$`)

	// ErrSecretRef reports a malformed reference declaration.
	ErrSecretRef = errors.New("sec: malformed secret reference")
	// ErrSecretMissing reports a declared reference with no value (fail closed).
	ErrSecretMissing = errors.New("sec: declared secret is not set")
	// ErrSecretWeak reports a resolved value too short to mask reliably.
	ErrSecretWeak = errors.New("sec: secret value too short to mask")
)

// IsSecretRef reports whether v is exactly one `${env:NAME}` reference.
func IsSecretRef(v string) bool { return secretRefRe.MatchString(v) }

// ResolvedSecrets holds resolved values in memory only. Its String and
// GoString methods never print values, so it is safe in logs and %v.
type ResolvedSecrets struct {
	env    map[string]string
	values []string
}

// Env returns the KEY=VALUE pairs for the child environment, sorted.
func (r *ResolvedSecrets) Env() []string {
	out := make([]string, 0, len(r.env))
	for k, v := range r.env {
		out = append(out, k+"="+v)
	}
	sort.Strings(out)
	return out
}

// Values returns the resolved values for masking.
func (r *ResolvedSecrets) Values() []string { return append([]string(nil), r.values...) }

func (r *ResolvedSecrets) String() string   { return fmt.Sprintf("ResolvedSecrets(%d)", len(r.env)) }
func (r *ResolvedSecrets) GoString() string { return r.String() }

// ResolveSecretRefs resolves declared references (child variable -> `${env:NAME}`)
// through lookup (nil: os.LookupEnv). Only declared references are read;
// every declaration must be well-formed, set, non-reserved, and at least
// MinSecretLen bytes, or nothing is resolved. Errors name variables, never
// values.
func ResolveSecretRefs(decl map[string]string, lookup func(string) (string, bool)) (*ResolvedSecrets, error) {
	if lookup == nil {
		lookup = os.LookupEnv
	}
	keys := make([]string, 0, len(decl))
	for k := range decl {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	r := &ResolvedSecrets{env: make(map[string]string, len(decl))}
	var errs []error
	for _, k := range keys {
		ref := decl[k]
		m := secretRefRe.FindStringSubmatch(strings.TrimSpace(ref))
		switch {
		case k == "" || strings.ContainsAny(k, "= \x00"):
			errs = append(errs, fmt.Errorf("%w: invalid variable name %q", ErrSecretRef, k))
		case IsReservedSecurityKey(k):
			errs = append(errs, fmt.Errorf("%w: %s", ErrReservedEnvOverride, k))
		case m == nil:
			errs = append(errs, fmt.Errorf("%w: %s must be ${env:NAME}", ErrSecretRef, k))
		default:
			v, ok := lookup(m[1])
			switch {
			case !ok || v == "":
				errs = append(errs, fmt.Errorf("%w: %s (from %s)", ErrSecretMissing, k, ref))
			case len(v) < MinSecretLen:
				errs = append(errs, fmt.Errorf("%w: %s (from %s)", ErrSecretWeak, k, ref))
			default:
				r.env[k] = v
				r.values = append(r.values, v)
			}
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return r, nil
}
