package audit_test

import (
	"context"
	"database/sql"
	"testing"
	"time"

	_ "pkg.krewire.com/go/data/db/sqlite"
	"pkg.krewire.com/go/security/auth/audit"
)

func TestSQLAuditLedger_RecordAndQuery(t *testing.T) {
	ctx := context.Background()
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatalf("sql.Open failed: %v", err)
	}
	db.SetMaxOpenConns(1)
	defer func() { _ = db.Close() }()

	ledger, err := audit.NewSQLAuditLedger(db, "sqlite")
	if err != nil {
		t.Fatalf("NewSQLAuditLedger failed: %v", err)
	}
	if err := ledger.Migrate(ctx); err != nil {
		t.Fatalf("Migrate failed: %v", err)
	}

	t0 := time.Now().UTC()
	events := []*audit.Event{
		{
			ActorID:  "usr_1",
			TenantID: "ten_a",
			Action:   "auth.login",
			Resource: "auth",
			Status:   "success",
			Metadata: map[string]interface{}{"ip": "1.2.3.4"},
		},
		{
			ActorID:  "usr_2",
			TenantID: "ten_a",
			Action:   "user.create",
			Resource: "users",
			Status:   "success",
		},
		{
			ActorID:  "usr_1",
			TenantID: "ten_b",
			Action:   "auth.login",
			Resource: "auth",
			Status:   "failure",
		},
	}

	for _, ev := range events {
		if err := ledger.Record(ctx, ev); err != nil {
			t.Fatalf("Record failed: %v", err)
		}
	}

	// Query tenant_a
	resA, err := ledger.Query(ctx, audit.Filter{TenantID: "ten_a"})
	if err != nil || len(resA) != 2 {
		t.Fatalf("expected 2 events for ten_a, got %d, err: %v", len(resA), err)
	}

	// Query action auth.login
	resLogin, err := ledger.Query(ctx, audit.Filter{Action: "auth.login"})
	if err != nil || len(resLogin) != 2 {
		t.Fatalf("expected 2 login events, got %d, err: %v", len(resLogin), err)
	}

	// Query since t0 with limit 1
	resLimit, err := ledger.Query(ctx, audit.Filter{Since: t0, Limit: 1})
	if err != nil || len(resLimit) != 1 {
		t.Fatalf("expected 1 event with limit, got %d, err: %v", len(resLimit), err)
	}
}
