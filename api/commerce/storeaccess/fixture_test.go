package storeaccess

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/authz"
)

var (
	t0     = time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	storeA = Store{ID: "st_a", TenantID: "ten_1"}
	storeB = Store{ID: "st_b", TenantID: "ten_1"} // same merchant, other store
	storeC = Store{ID: "st_c", TenantID: "ten_2"} // other merchant
)

type env struct {
	t   *testing.T
	mem *MemoryStore
	svc *Service
	g   *Guard

	mu        sync.Mutex
	now       time.Time
	events    []Event
	failAudit bool
}

func newEnv(t *testing.T) *env {
	t.Helper()
	e := &env{t: t, mem: NewMemoryStore(), now: t0}
	svc, err := NewService(e.mem, e.mem, func(_ context.Context, ev Event) error {
		e.mu.Lock()
		defer e.mu.Unlock()
		if e.failAudit {
			return errors.New("ledger down")
		}
		e.events = append(e.events, ev)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	svc.Guard.Now = func() time.Time { e.mu.Lock(); defer e.mu.Unlock(); return e.now }
	e.svc, e.g = svc, svc.Guard
	return e
}

func (e *env) advance(d time.Duration) { e.mu.Lock(); e.now = e.now.Add(d); e.mu.Unlock() }

func (e *env) setFailAudit(v bool) { e.mu.Lock(); e.failAudit = v; e.mu.Unlock() }

func (e *env) eventsOf(typ string) []Event {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []Event
	for _, ev := range e.events {
		if ev.Type == typ {
			out = append(out, ev)
		}
	}
	return out
}

// seed writes memberships directly, bypassing Service checks, so guard
// tests can also cover inconsistent data.
func (e *env) seed(ms ...Membership) {
	e.t.Helper()
	for _, m := range ms {
		if m.Status == "" {
			m.Status = StatusActive
		}
		if m.Kind == "" {
			m.Kind = MemberUser
		}
		err := e.mem.Mutate(context.Background(), m.StoreID, func(cur []Membership) ([]Membership, error) {
			if i := find(cur, m.UserID); i >= 0 {
				cur[i] = m
				return cur, nil
			}
			return append(cur, m), nil
		})
		if err != nil {
			e.t.Fatal(err)
		}
	}
}

func member(s Store, user string, r Role) Membership {
	return Membership{StoreID: s.ID, TenantID: s.TenantID, UserID: user, Role: r, InvitedBy: "seed"}
}

func agentMember(s Store, agent string, r Role, delegator string, exp time.Time) Membership {
	return Membership{StoreID: s.ID, TenantID: s.TenantID, UserID: agent, Kind: MemberAgent, Role: r,
		DelegatedBy: delegator, ExpiresAt: exp, InvitedBy: delegator}
}

func userP(id, tenant string) authz.Principal {
	return authz.Principal{Subject: id, Kind: authz.KindUser, TenantID: tenant}
}

func agentP(id, tenant string) authz.Principal {
	return authz.Principal{Subject: id, Kind: authz.KindAgent, TenantID: tenant}
}

func platformP(id, tenant string) authz.Principal {
	p := userP(id, tenant)
	p.Platform = true
	return p
}

func on(s Store, typ, id string) Target { return Target{Store: s, Type: typ, ID: id} }

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if got := DenialCode(err); got != code {
		t.Fatalf("denial = %q (%v), want %q", got, err, code)
	}
	if !errors.Is(err, ErrDenied) {
		t.Fatalf("%v does not match ErrDenied", err)
	}
}
