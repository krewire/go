package marketing

import (
	"context"
	"errors"
	"sync"
)

// FeatureEmails is the entitlement key for campaign emails.
const FeatureEmails = "emails"

// ErrQuotaExceeded is returned when a campaign needs more emails than the
// plan has left and the policy is QuotaReject.
var ErrQuotaExceeded = errors.New("marketing: email quota exceeded")

// Quota is an account's remaining email allowance. Unlimited plans are never
// capped, whatever Remaining says.
type Quota struct {
	Plan      string `json:"plan,omitempty"`
	Remaining int64  `json:"remaining"`
	Unlimited bool   `json:"unlimited"`
}

// Reservation is quota held for a campaign before anything is enqueued.
type Reservation struct {
	Granted   int64 `json:"granted"`
	Unlimited bool  `json:"unlimited"`
}

// Entitlements is the port to the plan and entitlement system (#848). mail
// cannot import commerce, so commerce (or the application) implements this
// small interface. ReserveEmails must be atomic: concurrent reservations
// never grant more than the plan allows. With partial it grants
// min(n, remaining); without it, it grants n or fails with ErrQuotaExceeded.
// ReleaseEmails returns quota for messages that were never delivered.
type Entitlements interface {
	EmailQuota(ctx context.Context, account string) (Quota, error)
	ReserveEmails(ctx context.Context, account string, n int64, partial bool) (Reservation, error)
	ReleaseEmails(ctx context.Context, account string, n int64) error
}

// PlanLimit is the email allowance of one plan; Unlimited wins over Max.
type PlanLimit struct {
	Max       int64
	Unlimited bool
}

// MemoryEntitlements is a mutex-guarded reference Entitlements: plans map to
// limits, accounts to plans, and usage is tracked per account.
type MemoryEntitlements struct {
	mu       sync.Mutex
	plans    map[string]PlanLimit
	accounts map[string]string
	used     map[string]int64
}

// NewMemoryEntitlements returns an Entitlements over the given plan limits.
func NewMemoryEntitlements(plans map[string]PlanLimit) *MemoryEntitlements {
	p := make(map[string]PlanLimit, len(plans))
	for k, v := range plans {
		p[k] = v
	}
	return &MemoryEntitlements{plans: p, accounts: map[string]string{}, used: map[string]int64{}}
}

// SetPlan assigns a plan to an account.
func (m *MemoryEntitlements) SetPlan(account, plan string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.accounts[account] = plan
}

// Used returns the emails reserved for an account.
func (m *MemoryEntitlements) Used(account string) int64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.used[account]
}

func (m *MemoryEntitlements) quota(account string) (Quota, error) {
	plan, ok := m.accounts[account]
	if !ok {
		return Quota{}, ErrQuotaExceeded
	}
	l := m.plans[plan]
	if l.Unlimited {
		return Quota{Plan: plan, Unlimited: true}, nil
	}
	return Quota{Plan: plan, Remaining: max(0, l.Max-m.used[account])}, nil
}

func (m *MemoryEntitlements) EmailQuota(_ context.Context, account string) (Quota, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.quota(account)
}

func (m *MemoryEntitlements) ReserveEmails(_ context.Context, account string, n int64, partial bool) (Reservation, error) {
	if n < 0 {
		return Reservation{}, ErrInvalidInput
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	q, err := m.quota(account)
	if err != nil {
		return Reservation{}, err
	}
	if q.Unlimited {
		m.used[account] += n
		return Reservation{Granted: n, Unlimited: true}, nil
	}
	g := n
	if g > q.Remaining {
		if !partial {
			return Reservation{}, ErrQuotaExceeded
		}
		g = q.Remaining
	}
	m.used[account] += g
	return Reservation{Granted: g}, nil
}

func (m *MemoryEntitlements) ReleaseEmails(_ context.Context, account string, n int64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.used[account] = max(0, m.used[account]-n)
	return nil
}

var _ Entitlements = (*MemoryEntitlements)(nil)
