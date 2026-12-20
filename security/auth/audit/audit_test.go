package audit_test

import (
	"context"
	"testing"
	"time"

	"pkg.krewire.com/go/security/auth/audit"
)

func TestAuditLedger_RecordAndQuery(t *testing.T) {
	ledger := audit.NewMemoryLedger()
	ctx := context.Background()

	_ = ledger.Record(ctx, &audit.Event{
		ActorID:  "user_1",
		TenantID: "tenant_a",
		Action:   "auth.login",
		Resource: "auth",
		Status:   "success",
	})

	_ = ledger.Record(ctx, &audit.Event{
		ActorID:  "user_2",
		TenantID: "tenant_b",
		Action:   "app.deploy",
		Resource: "apps",
		Status:   "success",
	})

	// Query for tenant_a only
	eventsA, err := ledger.Query(ctx, audit.Filter{TenantID: "tenant_a"})
	if err != nil {
		t.Fatalf("Query failed: %v", err)
	}
	if len(eventsA) != 1 || eventsA[0].ActorID != "user_1" {
		t.Errorf("unexpected query result for tenant_a: %+v", eventsA)
	}

	// Query with limit
	eventsAll, _ := ledger.Query(ctx, audit.Filter{Limit: 1})
	if len(eventsAll) != 1 {
		t.Errorf("expected 1 event with limit, got %d", len(eventsAll))
	}

	// Query with since filter in future must return 0
	eventsNone, _ := ledger.Query(ctx, audit.Filter{Since: time.Now().Add(1 * time.Hour)})
	if len(eventsNone) != 0 {
		t.Errorf("expected 0 events, got %d", len(eventsNone))
	}
}
