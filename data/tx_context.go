package data

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
)

type txContextKey struct{}

// WithTxContext attaches tx to ctx so downstream queries using WithContext(ctx)
// automatically execute inside the active transaction.
func WithTxContext(ctx context.Context, tx *Tx) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, txContextKey{}, tx)
}

// TxFromContext extracts an active *Tx from ctx, if present.
func TxFromContext(ctx context.Context) (*Tx, bool) {
	if ctx == nil {
		return nil, false
	}
	tx, ok := ctx.Value(txContextKey{}).(*Tx)
	return tx, ok && tx != nil
}

// WithTransaction executes fn inside a database transaction attached to txCtx.
// If ctx already carries an active transaction, fn reuses it without starting
// a nested transaction. Commits on nil return, rolls back on error or panic.
func (db *DB) WithTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	if fn == nil {
		return errors.New("orm: nil transaction callback")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if existing, ok := TxFromContext(ctx); ok && existing != nil {
		return fn(ctx)
	}

	tx, err := db.Begin(ctx)
	if err != nil {
		return err
	}

	committed := false
	defer func() {
		if r := recover(); r != nil {
			_ = tx.Rollback()
			panic(r)
		}
		if !committed {
			_ = tx.Rollback()
		}
	}()

	txCtx := WithTxContext(ctx, tx)
	if err := fn(txCtx); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	committed = true
	return nil
}

// Savepoint creates a named savepoint inside the active transaction.
func (tx *Tx) Savepoint(ctx context.Context, name string) error {
	if !isValidIdentifier(name) {
		return fmt.Errorf("orm: invalid savepoint name %q", name)
	}
	_, err := tx.Exec(ctx, "SAVEPOINT "+name)
	return err
}

// RollbackTo rolls back the active transaction to a previously created savepoint.
func (tx *Tx) RollbackTo(ctx context.Context, name string) error {
	if !isValidIdentifier(name) {
		return fmt.Errorf("orm: invalid savepoint name %q", name)
	}
	_, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT "+name)
	return err
}

// ReleaseSavepoint releases a named savepoint inside the active transaction.
func (tx *Tx) ReleaseSavepoint(ctx context.Context, name string) error {
	if !isValidIdentifier(name) {
		return fmt.Errorf("orm: invalid savepoint name %q", name)
	}
	_, err := tx.Exec(ctx, "RELEASE SAVEPOINT "+name)
	return err
}

// WithSavepoint executes fn inside a nested savepoint. If fn returns an error
// or panics, only work done inside fn is rolled back while the outer transaction
// remains valid.
func (tx *Tx) WithSavepoint(ctx context.Context, name string, fn func(txCtx context.Context) error) error {
	if fn == nil {
		return errors.New("orm: nil savepoint callback")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if name == "" {
		var b [6]byte
		_, _ = rand.Read(b[:])
		name = "sp_" + hex.EncodeToString(b[:])
	}
	if err := tx.Savepoint(ctx, name); err != nil {
		return err
	}
	released := false
	defer func() {
		if r := recover(); r != nil {
			_ = tx.RollbackTo(ctx, name)
			_ = tx.ReleaseSavepoint(ctx, name)
			panic(r)
		}
		if !released {
			_ = tx.RollbackTo(ctx, name)
			_ = tx.ReleaseSavepoint(ctx, name)
		}
	}()
	txCtx := WithTxContext(ctx, tx)
	if err := fn(txCtx); err != nil {
		return err
	}
	if err := tx.ReleaseSavepoint(ctx, name); err != nil {
		return err
	}
	released = true
	return nil
}

// WithSavepointTransaction starts a new transaction if ctx has none, or creates
// a nested savepoint if ctx already carries an active transaction.
func (db *DB) WithSavepointTransaction(ctx context.Context, fn func(txCtx context.Context) error) error {
	if existing, ok := TxFromContext(ctx); ok && existing != nil {
		return existing.WithSavepoint(ctx, "", fn)
	}
	return db.WithTransaction(ctx, fn)
}
