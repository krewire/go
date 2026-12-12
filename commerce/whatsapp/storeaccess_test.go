package whatsapp_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/krewire/krewire/auth/authz"
	"github.com/krewire/krewire/commerce/storeaccess"
	"github.com/krewire/krewire/commerce/whatsapp"
)

// storeRoleAccess is the documented hookup of the inbox to the store-role
// guard: the conversations of a store are its customers resource. Staff and
// tenants are resolved server-side; storeID is the one addressed by the route.
func storeRoleAccess(g *storeaccess.Guard, tenantOf map[string]string) whatsapp.AccessFunc {
	return func(ctx context.Context, s whatsapp.Staff, action whatsapp.Action, storeID string) error {
		kind := authz.KindUser
		if s.Agent {
			kind = authz.KindAgent
		}
		store := storeaccess.Store{ID: storeID, TenantID: tenantOf[storeID]}
		return g.Check(ctx, authz.Principal{Subject: s.ID, Kind: kind, TenantID: "ten_1"}, string(action),
			storeaccess.Target{Store: store, Type: storeaccess.ResCustomers}, storeaccess.InStore(storeID))
	}
}

// TestInboxWithStoreRoles runs the inbox on storeaccess.Guard instead of a
// stub: cs staff work their own store's conversations, a role without
// customers access and staff of another store are denied, an agent is bounded
// by its delegator, and removing a membership revokes access at once.
func TestInboxWithStoreRoles(t *testing.T) {
	w := newWorld(t)
	members := storeaccess.NewMemoryStore()
	put := func(store string, ms ...storeaccess.Membership) {
		t.Helper()
		for i := range ms {
			ms[i].StoreID, ms[i].TenantID, ms[i].Status = store, "ten_1", storeaccess.StatusActive
			if ms[i].Kind == "" {
				ms[i].Kind = storeaccess.MemberUser
			}
		}
		if err := members.Mutate(w.ctx, store, func([]storeaccess.Membership) ([]storeaccess.Membership, error) { return ms, nil }); err != nil {
			t.Fatal(err)
		}
	}
	cs := storeaccess.Membership{UserID: "ana", Role: storeaccess.RoleCS}
	editor := storeaccess.Membership{UserID: "eka", Role: storeaccess.RoleContentEditor}
	agent := storeaccess.Membership{UserID: "bot", Kind: storeaccess.MemberAgent, Role: storeaccess.RoleCS,
		DelegatedBy: "ana", ExpiresAt: w.now.Add(time.Hour)}
	put("A", cs, editor, agent)
	put("B", storeaccess.Membership{UserID: "budi", Role: storeaccess.RoleCS})

	g, err := storeaccess.NewGuard(members, nil)
	if err != nil {
		t.Fatal(err)
	}
	g.Now = func() time.Time { return w.now }
	w.inbox.Access = storeRoleAccess(g, map[string]string{"A": "ten_1", "B": "ten_1"})

	w.receive(phoneA, "wamid.1", "Is the blue shirt in stock?")
	list, err := w.inbox.List(w.ctx, ana, "A", whatsapp.Filter{})
	if err != nil || len(list) != 1 {
		t.Fatalf("cs list = %d conversations, %v", len(list), err)
	}
	id := list[0].ID
	if _, _, err := w.inbox.Get(w.ctx, ana, "A", id); err != nil {
		t.Fatalf("cs read: %v", err)
	}
	if _, err := w.inbox.Reply(w.ctx, ana, "A", id, "Yes, it is."); err != nil {
		t.Fatalf("cs reply: %v", err)
	}
	if _, err := w.inbox.Draft(w.ctx, bot, "A", id, "It is in stock."); err != nil {
		t.Fatalf("delegated agent draft: %v", err)
	}

	for name, try := range map[string]func() error{
		"content editor": func() error {
			_, err := w.inbox.List(w.ctx, whatsapp.Staff{ID: "eka"}, "A", whatsapp.Filter{})
			return err
		},
		"other store":   func() error { _, _, err := w.inbox.Get(w.ctx, budi, "A", id); return err },
		"unknown store": func() error { _, err := w.inbox.List(w.ctx, ana, "Z", whatsapp.Filter{}); return err },
		"anonymous":     func() error { _, err := w.inbox.List(w.ctx, whatsapp.Staff{}, "A", whatsapp.Filter{}); return err },
		"human posing as": func() error {
			_, err := w.inbox.List(w.ctx, whatsapp.Staff{ID: "bot"}, "A", whatsapp.Filter{})
			return err
		},
	} {
		if err := try(); !errors.Is(err, storeaccess.ErrDenied) {
			t.Errorf("%s: err = %v, want storeaccess.ErrDenied", name, err)
		}
	}

	put("A", editor, agent) // ana leaves: she and the agent she delegated lose access
	for _, s := range []whatsapp.Staff{ana, bot} {
		if _, err := w.inbox.List(w.ctx, s, "A", whatsapp.Filter{}); !errors.Is(err, storeaccess.ErrDenied) {
			t.Errorf("%s after removal: err = %v", s.ID, err)
		}
	}
}
