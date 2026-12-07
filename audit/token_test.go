package audit_test

import (
	"context"
	"testing"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/identity"
)

func TestTokenEventHook_RecordsLifecycle(t *testing.T) {
	ctx := context.Background()
	ledger := audit.NewMemoryLedger()
	hook := audit.TokenEventHook(ledger)

	hook(ctx, identity.TokenEvent{
		Action:   identity.TokenActionCreate,
		Status:   identity.TokenStatusSuccess,
		TokenID:  "pat_1",
		Prefix:   "kwp_a1b2",
		TenantID: "ten_1",
		UserID:   "usr_1",
	})

	hook(ctx, identity.TokenEvent{
		Action: identity.TokenActionAuthenticate,
		Status: identity.TokenStatusFailure,
		Prefix: "kwp_dead",
		Detail: identity.ErrTokenRevoked.Error(),
	})

	events, err := ledger.Query(ctx, audit.Filter{TenantID: "ten_1"})
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if len(events) != 1 {
		t.Fatalf("expected 1 tenant-scoped event, got %d", len(events))
	}

	ev := events[0]
	if ev.Action != identity.TokenActionCreate || ev.Status != identity.TokenStatusSuccess {
		t.Errorf("unexpected action/status: %q/%q", ev.Action, ev.Status)
	}
	if ev.ActorID != "usr_1" || ev.TargetID != "pat_1" {
		t.Errorf("unexpected actor/target: %q/%q", ev.ActorID, ev.TargetID)
	}
	if ev.Resource != audit.TokenResource {
		t.Errorf("expected resource %q, got %q", audit.TokenResource, ev.Resource)
	}
	if ev.Metadata["prefix"] != "kwp_a1b2" {
		t.Errorf("expected prefix metadata, got %v", ev.Metadata["prefix"])
	}
	if ev.ID == "" || ev.Timestamp.IsZero() {
		t.Error("expected ledger to assign an ID and timestamp")
	}

	failures, err := ledger.Query(ctx, audit.Filter{Action: identity.TokenActionAuthenticate})
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if len(failures) != 1 {
		t.Fatalf("expected 1 authentication event, got %d", len(failures))
	}
	if failures[0].Status != identity.TokenStatusFailure || failures[0].Metadata["detail"] == "" {
		t.Error("expected failure status and detail metadata")
	}
}

func TestTokenEventHook_NilLedger(t *testing.T) {
	hook := audit.TokenEventHook(nil)
	hook(context.Background(), identity.TokenEvent{Action: identity.TokenActionCreate})
}
