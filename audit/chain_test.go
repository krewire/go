package audit_test

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/krewire/services/auth/audit"
	"github.com/krewire/services/auth/state/statetest"
)

func provEvent(i int) *audit.Event {
	return &audit.Event{
		ActorID:  "usr_human",
		TenantID: "tenant_a",
		Action:   "tools.exec",
		Resource: "tools",
		TargetID: fmt.Sprintf("run_%d", i),
		Status:   audit.OutcomeSuccess,
		Source:   "delegation",
		Metadata: map[string]interface{}{"i": i},
		Provenance: &audit.Provenance{
			HumanID: "usr_human", ServiceID: "svc_toolchain", AgentID: "agt_coder",
			ApproverID: "usr_lead", DelegationID: "dlg_1", TaskID: "task_9", RunID: "run_1",
		},
	}
}

func TestMemoryLedger_ChainDetectsTampering(t *testing.T) {
	ctx := context.Background()
	l := audit.NewMemoryLedger()
	for i := 0; i < 3; i++ {
		if err := l.Record(ctx, provEvent(i)); err != nil {
			t.Fatal(err)
		}
	}
	rep, err := l.Verify(ctx)
	if err != nil || rep.Checked != 3 || rep.Head.Seq != 3 {
		t.Fatalf("Verify = %+v, %v", rep, err)
	}
	evs, _ := l.Query(ctx, audit.Filter{})
	evs[1].Status = audit.OutcomeFailure // seq 2, rewritten in place
	if _, err := l.Verify(ctx); !errors.Is(err, audit.ErrIntegrity) {
		t.Fatalf("tampered event not detected: %v", err)
	}
}

type sqlLedgerEnv struct {
	db     statetest.SQLDatabase
	key    []byte
	handle *sql.DB
}

func (e *sqlLedgerEnv) open(t *testing.T, db *sql.DB) *audit.SQLAuditLedger {
	t.Helper()
	l, err := audit.NewSQLAuditLedger(db, e.db.Driver)
	if err != nil {
		t.Fatal(err)
	}
	if e.key != nil {
		if err := l.SetHMACKey(e.key); err != nil {
			t.Fatal(err)
		}
	}
	if err := l.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return l
}

// TestSQLAuditLedger_Durable covers restart, field round trip, concurrent
// appends from two replicas, append-only enforcement and tamper evidence
// on SQLite and PostgreSQL.
func TestSQLAuditLedger_Durable(t *testing.T) {
	ctx := context.Background()
	for _, dbk := range statetest.SQLDatabases() {
		t.Run(dbk.Name, func(t *testing.T) {
			env := &sqlLedgerEnv{db: dbk, key: []byte("0123456789abcdef0123456789abcdef")}
			first := dbk.Open(t)
			l := env.open(t, first)
			if err := l.Record(ctx, provEvent(0)); err != nil {
				t.Fatal(err)
			}
			_ = first.Close()

			// Restart: a new process reads the event back with every field.
			a := env.open(t, dbk.Reopen(t))
			b := env.open(t, dbk.Reopen(t))
			got, err := a.Query(ctx, audit.Filter{TenantID: "tenant_a"})
			if err != nil || len(got) != 1 {
				t.Fatalf("after restart: %d events, %v", len(got), err)
			}
			ev := got[0]
			want := provEvent(0)
			if ev.ActorID != want.ActorID || ev.Action != want.Action || ev.TenantID != want.TenantID ||
				ev.Source != want.Source || ev.Status != want.Status || ev.Timestamp.IsZero() ||
				ev.Provenance == nil || *ev.Provenance != *want.Provenance || ev.Seq != 1 || ev.Hash == "" {
				t.Fatalf("round trip lost fields: %+v", ev)
			}

			// Concurrent appends from two replicas form one unbroken chain.
			var wg sync.WaitGroup
			errc := make(chan error, 40)
			for i := 1; i <= 40; i++ {
				wg.Add(1)
				go func(l *audit.SQLAuditLedger, i int) {
					defer wg.Done()
					if err := l.Record(ctx, provEvent(i)); err != nil {
						errc <- err
					}
				}([]*audit.SQLAuditLedger{a, b}[i%2], i)
			}
			wg.Wait()
			close(errc)
			for err := range errc {
				t.Fatalf("concurrent Record: %v", err)
			}
			rep, err := b.Verify(ctx)
			if err != nil || rep.Checked != 41 || rep.Head.Seq != 41 || rep.Unkeyed != 0 {
				t.Fatalf("Verify = %+v, %v", rep, err)
			}
			checkpoint := rep.Head

			// Append-only: the database refuses updates and deletes.
			if _, err := a.Query(ctx, audit.Filter{}); err != nil {
				t.Fatal(err)
			}
			raw := dbk.Reopen(t)
			if _, err := raw.Exec(`UPDATE auth_audit_events SET status = 'failure' WHERE seq = 2`); err == nil {
				t.Fatal("UPDATE accepted on the audit table")
			}
			if _, err := raw.Exec(`DELETE FROM auth_audit_events WHERE seq = 3`); err == nil {
				t.Fatal("DELETE accepted on the audit table")
			}

			// A verifier without the key cannot check keyed events.
			unkeyed := &sqlLedgerEnv{db: dbk}
			if _, err := unkeyed.open(t, dbk.Reopen(t)).Verify(ctx); !errors.Is(err, audit.ErrIntegrity) {
				t.Fatalf("keyed chain verified without key: %v", err)
			}

			// Someone with table-owner rights bypasses the triggers: the chain
			// still exposes the edit, the deletion and the truncation.
			dropTriggers(t, raw, dbk.Name)
			mustExec(t, raw, `UPDATE auth_audit_events SET status = 'failure' WHERE seq = 2`)
			if _, err := a.Verify(ctx); !isIntegrity(err, 2) {
				t.Fatalf("modified event: %v", err)
			}
			mustExec(t, raw, `DELETE FROM auth_audit_events WHERE seq = 2`)
			if _, err := a.Verify(ctx); !isIntegrity(err, 3) {
				t.Fatalf("deleted event: %v", err)
			}
			mustExec(t, raw, `DELETE FROM auth_audit_events WHERE seq >= 1`)
			if _, err := a.Verify(ctx, checkpoint); !errors.Is(err, audit.ErrIntegrity) {
				t.Fatalf("truncation past a checkpoint not detected: %v", err)
			}
		})
	}
}

func isIntegrity(err error, seq int64) bool {
	var ie *audit.IntegrityError
	return errors.As(err, &ie) && ie.Seq == seq
}

func mustExec(t *testing.T, db *sql.DB, q string) {
	t.Helper()
	if _, err := db.Exec(q); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func dropTriggers(t *testing.T, db *sql.DB, engine string) {
	t.Helper()
	if engine == "postgres" {
		mustExec(t, db, `DROP TRIGGER auth_audit_events_no_modify ON auth_audit_events`)
		return
	}
	mustExec(t, db, `DROP TRIGGER auth_audit_events_no_update`)
	mustExec(t, db, `DROP TRIGGER auth_audit_events_no_delete`)
}

// TestSQLAuditLedger_MigratesLegacyTable upgrades a table written by the
// previous release: old rows stay readable and are reported as legacy, new
// rows are chained.
func TestSQLAuditLedger_MigratesLegacyTable(t *testing.T) {
	ctx := context.Background()
	for _, dbk := range statetest.SQLDatabases() {
		t.Run(dbk.Name, func(t *testing.T) {
			db := dbk.Open(t)
			mustExec(t, db, `CREATE TABLE auth_audit_events (
  id TEXT PRIMARY KEY, timestamp BIGINT NOT NULL, actor_id TEXT NOT NULL,
  tenant_id TEXT NOT NULL, action TEXT NOT NULL, resource TEXT NOT NULL,
  target_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL,
  ip_address TEXT NOT NULL DEFAULT '', user_agent TEXT NOT NULL DEFAULT '',
  metadata TEXT NOT NULL DEFAULT '{}')`)
			mustExec(t, db, fmt.Sprintf(`INSERT INTO auth_audit_events (id, timestamp, actor_id, tenant_id, action, resource, status)
VALUES ('old1', %d, 'u', 't', 'auth.login', 'auth', 'success')`, time.Now().UnixNano()))
			env := &sqlLedgerEnv{db: dbk}
			l := env.open(t, db)
			_ = env.open(t, dbk.Reopen(t)) // a second replica migrating again is a no-op
			if err := l.Record(ctx, provEvent(1)); err != nil {
				t.Fatal(err)
			}
			rep, err := l.Verify(ctx)
			if err != nil || rep.Legacy != 1 || rep.Checked != 1 || rep.Unkeyed != 1 {
				t.Fatalf("Verify = %+v, %v", rep, err)
			}
			evs, err := l.Query(ctx, audit.Filter{})
			if err != nil || len(evs) != 2 {
				t.Fatalf("Query = %d, %v", len(evs), err)
			}
		})
	}
}
