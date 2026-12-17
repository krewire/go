package orm

import (
	"context"
	"errors"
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
