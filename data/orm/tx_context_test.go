package orm_test

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"sync"
	"testing"

	"pkg.krewire.com/go/data/orm"
)

var (
	regTxCtxOnce   sync.Once
	sharedTxCtxDrv = &txTrackDriver{}
)

type txTrackDriver struct {
	mu        sync.Mutex
	commits   int
	rollbacks int
	execInTx  int
}

func (d *txTrackDriver) Open(string) (driver.Conn, error) { return &txTrackConn{d: d}, nil }

type txTrackConn struct{ d *txTrackDriver }

func (c *txTrackConn) Prepare(string) (driver.Stmt, error) { return &txTrackStmt{d: c.d}, nil }
func (c *txTrackConn) Close() error                        { return nil }
func (c *txTrackConn) Begin() (driver.Tx, error)           { return &txTrackTx{d: c.d}, nil }

type txTrackTx struct{ d *txTrackDriver }

func (t *txTrackTx) Commit() error {
	t.d.mu.Lock()
	t.d.commits++
	t.d.mu.Unlock()
	return nil
}
func (t *txTrackTx) Rollback() error {
	t.d.mu.Lock()
	t.d.rollbacks++
	t.d.mu.Unlock()
	return nil
}

type txTrackStmt struct{ d *txTrackDriver }

func (s *txTrackStmt) Close() error  { return nil }
func (s *txTrackStmt) NumInput() int { return -1 }
func (s *txTrackStmt) Exec([]driver.Value) (driver.Result, error) {
	s.d.mu.Lock()
	s.d.execInTx++
	s.d.mu.Unlock()
	return driver.RowsAffected(1), nil
}
func (s *txTrackStmt) Query([]driver.Value) (driver.Rows, error) {
	return &mockRows{cols: []string{"id", "name"}}, nil
}

func TestContextCarriedTransaction(t *testing.T) {
	drv := sharedTxCtxDrv
	drv.mu.Lock()
	drv.commits = 0
	drv.rollbacks = 0
	drv.execInTx = 0
	drv.mu.Unlock()
	regTxCtxOnce.Do(func() {
		sql.Register("tx_ctx_mock", drv)
	})
	sqlDB, err := sql.Open("tx_ctx_mock", "")
	if err != nil {
		t.Fatalf("sql.Open: %v", err)
	}
	defer sqlDB.Close()

	db := orm.New(sqlDB, "sqlite")

	// Commit path with nested WithTransaction call reusing the same tx.
	err = db.WithTransaction(context.Background(), func(txCtx context.Context) error {
		return db.WithTransaction(txCtx, func(innerCtx context.Context) error {
			_, err := orm.For[pageItem](db).WithContext(innerCtx).Insert(&pageItem{Name: "ada"})
			return err
		})
	})
	if err != nil {
		t.Fatalf("WithTransaction commit: %v", err)
	}
	if drv.commits != 1 || drv.rollbacks != 0 || drv.execInTx != 1 {
		t.Fatalf("unexpected counts after commit: commits=%d rollbacks=%d exec=%d", drv.commits, drv.rollbacks, drv.execInTx)
	}

	// Rollback path on error.
	err = db.WithTransaction(context.Background(), func(txCtx context.Context) error {
		_, _ = orm.For[pageItem](db).WithContext(txCtx).Insert(&pageItem{Name: "grace"})
		return errors.New("abort")
	})
	if err == nil || drv.rollbacks != 1 {
		t.Fatalf("expected rollback, err=%v rollbacks=%d", err, drv.rollbacks)
	}
}
