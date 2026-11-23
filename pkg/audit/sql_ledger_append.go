package audit

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/krewire/krewire/pkg/errs"
)

// maxAppendAttempts bounds retries when concurrent appenders race for the
// next sequence number (SQLite) or the database reports a transient lock.
const maxAppendAttempts = 64

// Record appends an event to the hash chain. Concurrent appenders on any
// number of replicas are serialised (a PostgreSQL advisory lock, or the
// unique seq index plus retry on SQLite), so the chain never forks.
func (l *SQLAuditLedger) Record(ctx context.Context, event *Event) error {
	if event == nil {
		return errs.UsageError("audit: event is required")
	}
	if event.ID == "" {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		event.ID = hex.EncodeToString(b)
	}
	if event.Timestamp.IsZero() {
		event.Timestamp = time.Now().UTC()
	}
	metaJSON := encodeMeta(event.Metadata)
	provJSON := encodeProvenance(event.Provenance)

	var err error
	for attempt := 0; attempt < maxAppendAttempts; attempt++ {
		if err = l.appendOnce(ctx, event, metaJSON, provJSON); err == nil {
			return nil
		}
		if !retryableAppend(err) || ctx.Err() != nil {
			break
		}
		backoff := time.Duration(attempt+1) * time.Millisecond
		if backoff > 20*time.Millisecond {
			backoff = 20 * time.Millisecond
		}
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
	}
	event.Seq, event.PrevHash, event.Hash = 0, "", ""
	return errs.FailureError(fmt.Sprintf("audit: record event: %v", err))
}

func (l *SQLAuditLedger) appendOnce(ctx context.Context, event *Event, metaJSON, provJSON string) error {
	tx, err := l.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if l.postgres {
		if _, err := tx.ExecContext(ctx, fmt.Sprintf("SELECT pg_advisory_xact_lock(%d)", auditLockKey)); err != nil {
			return err
		}
	}
	head, err := l.head(ctx, tx)
	if err != nil {
		return err
	}
	event.Seq = head.Seq + 1
	event.PrevHash = head.Hash
	if err := l.chain.seal(event, metaJSON, provJSON); err != nil {
		return err
	}
	query := fmt.Sprintf(`INSERT INTO %s (%s) VALUES (%s)`, sqlAuditTable, sqlAuditColumns, l.placeholders(16))
	if _, err := tx.ExecContext(ctx, query,
		event.ID, event.Timestamp.UnixNano(), event.ActorID, event.TenantID,
		event.Action, event.Resource, event.TargetID, event.Status,
		event.IPAddress, event.UserAgent, metaJSON, event.Source, provJSON,
		event.Seq, event.PrevHash, event.Hash,
	); err != nil {
		return err
	}
	return tx.Commit()
}

func (l *SQLAuditLedger) placeholders(n int) string {
	p := make([]string, n)
	for i := range p {
		p[i] = l.dialect.Placeholder(i + 1)
	}
	return strings.Join(p, ", ")
}

// retryableAppend reports a lost race for the next seq or a transient lock.
func retryableAppend(err error) bool {
	msg := strings.ToLower(err.Error())
	for _, s := range []string{"unique", "duplicate", "busy", "locked", "serializ", "deadlock"} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

type querier interface {
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (l *SQLAuditLedger) head(ctx context.Context, q querier) (Checkpoint, error) {
	var c Checkpoint
	err := q.QueryRowContext(ctx, `SELECT seq, hash FROM `+sqlAuditTable+
		` WHERE seq IS NOT NULL ORDER BY seq DESC LIMIT 1`).Scan(&c.Seq, &c.Hash)
	if errors.Is(err, sql.ErrNoRows) {
		return Checkpoint{}, nil
	}
	return c, err
}

// Head implements ChainedLedger.
func (l *SQLAuditLedger) Head(ctx context.Context) (Checkpoint, error) {
	c, err := l.head(ctx, l.db)
	if err != nil {
		return Checkpoint{}, errs.FailureError(fmt.Sprintf("audit: read chain head: %v", err))
	}
	return c, nil
}

// Verify implements ChainedLedger: it streams the chain in seq order,
// recomputing every hash, and fails on the first modified, missing or
// reordered event, or a checkpoint the chain no longer contains.
func (l *SQLAuditLedger) Verify(ctx context.Context, checkpoints ...Checkpoint) (VerifyReport, error) {
	v := newVerifier(l.chain.key, checkpoints)
	if err := l.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM `+sqlAuditTable+` WHERE seq IS NULL`).Scan(&v.report.Legacy); err != nil {
		return v.report, errs.FailureError(fmt.Sprintf("audit: verify: %v", err))
	}
	rows, err := l.db.QueryContext(ctx, "SELECT "+sqlAuditColumns+" FROM "+sqlAuditTable+" WHERE seq IS NOT NULL ORDER BY seq ASC")
	if err != nil {
		return v.report, errs.FailureError(fmt.Sprintf("audit: verify: %v", err))
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		ev, metaJSON, provJSON, err := scanEvent(rows)
		if err != nil {
			return v.report, err
		}
		if err := v.next(ev, metaJSON, provJSON); err != nil {
			return v.report, err
		}
	}
	if err := rows.Err(); err != nil {
		return v.report, errs.FailureError(fmt.Sprintf("audit: verify: %v", err))
	}
	return v.finish()
}
