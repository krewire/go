package commerce

import (
	"errors"
	"fmt"
	"strings"
)

// StatusMapping is one row of a provider's status table: which provider
// status, on which provider object, becomes which PaymentStatus, and the
// documentation page that defines the provider status. Adapters export their
// tables as data so reviewers and agents can audit them without reading code.
type StatusMapping struct {
	Provider string `json:"provider"`
	// Object is the provider object or field the status belongs to, for
	// example "payment_session.status".
	Object         string        `json:"object"`
	ProviderStatus string        `json:"provider_status"`
	Status         PaymentStatus `json:"status"`
	DocURL         string        `json:"doc_url"`
	Note           string        `json:"note,omitempty"`
}

// ErrUnknownProviderStatus is matched (errors.Is) by *UnknownStatusError.
var ErrUnknownProviderStatus = errors.New("commerce: unknown provider status")

// UnknownStatusError reports a provider status that is not in the adapter's
// table. It is never mapped to a PaymentStatus, so it can never settle.
type UnknownStatusError struct {
	Provider       string `json:"provider"`
	Object         string `json:"object"`
	ProviderStatus string `json:"provider_status"`
}

func (e *UnknownStatusError) Error() string {
	return fmt.Sprintf("commerce: %s %s status %q is not in the status table", e.Provider, e.Object, e.ProviderStatus)
}

// Is makes errors.Is(err, ErrUnknownProviderStatus) true.
func (e *UnknownStatusError) Is(target error) bool { return target == ErrUnknownProviderStatus }

// MapProviderStatus looks providerStatus up for object in table. Matching is
// exact after trimming spaces; anything else is an *UnknownStatusError.
func MapProviderStatus(table []StatusMapping, provider, object, providerStatus string) (PaymentStatus, error) {
	s := strings.TrimSpace(providerStatus)
	for _, m := range table {
		if m.Object == object && m.ProviderStatus == s {
			return m.Status, nil
		}
	}
	return "", &UnknownStatusError{Provider: provider, Object: object, ProviderStatus: s}
}

// ValidateStatusMap checks a status table: every row names a provider, an
// object, a provider status, a known PaymentStatus and a documentation link,
// and no (object, provider status) pair appears twice.
func ValidateStatusMap(table []StatusMapping) error {
	var problems []string
	seen := map[[2]string]bool{}
	for i, m := range table {
		if m.Provider == "" || m.Object == "" || m.ProviderStatus == "" || m.DocURL == "" {
			problems = append(problems, fmt.Sprintf("row %d: provider, object, provider_status and doc_url are required", i))
		}
		if statusRank(m.Status) == 0 && m.Status != StatusPending {
			problems = append(problems, fmt.Sprintf("row %d: %q is not a PaymentStatus", i, m.Status))
		}
		k := [2]string{m.Object, m.ProviderStatus}
		if seen[k] {
			problems = append(problems, fmt.Sprintf("row %d: %s %s mapped twice", i, m.Object, m.ProviderStatus))
		}
		seen[k] = true
	}
	if len(problems) > 0 {
		return fmt.Errorf("commerce: invalid status map: %s", strings.Join(problems, "; "))
	}
	return nil
}

// ErrProviderReadOnly is returned by CreatePayment on a provider configured
// read-only, for example while migrating to another provider. Status queries
// and notification verification keep working.
var ErrProviderReadOnly = errors.New("commerce: provider is read-only; new payments are refused")
