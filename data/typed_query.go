package data

import (
	"context"
	"fmt"
)

// TypedQuery provides a Go-generics Eloquent-style query API over *Query.
// Obtain one via For[T](db) or ForTx[T](tx).
type TypedQuery[T any] struct {
	q *Query
}

// For starts a type-safe query for model T against db.
func For[T any](db *DB) *TypedQuery[T] {
	var zero T
	return &TypedQuery[T]{q: db.Model(zero)}
}

// ForTx starts a type-safe query for model T within an active transaction tx.
func ForTx[T any](tx *Tx) *TypedQuery[T] {
	var zero T
	return &TypedQuery[T]{q: tx.Model(zero)}
}

// Query returns the underlying untyped *Query for advanced operations.
func (t *TypedQuery[T]) Query() *Query { return t.q }

// WithContext attaches ctx to the query.
func (t *TypedQuery[T]) WithContext(ctx context.Context) *TypedQuery[T] {
	t.q.WithContext(ctx)
	return t
}

// Table overrides the target table name.
func (t *TypedQuery[T]) Table(name string) *TypedQuery[T] {
	t.q.Table(name)
	return t
}

// Select sets the columns to retrieve.
func (t *TypedQuery[T]) Select(cols ...string) *TypedQuery[T] {
	t.q.Select(cols...)
	return t
}

// Distinct ensures unique rows are returned.
func (t *TypedQuery[T]) Distinct() *TypedQuery[T] {
	t.q.Distinct()
	return t
}

// Where adds an AND condition.
func (t *TypedQuery[T]) Where(col, op string, val any) *TypedQuery[T] {
	t.q.Where(col, op, val)
	return t
}

// OrWhere adds an OR condition.
func (t *TypedQuery[T]) OrWhere(col, op string, val any) *TypedQuery[T] {
	t.q.OrWhere(col, op, val)
	return t
}

// WhereIn adds an IN (...) condition.
func (t *TypedQuery[T]) WhereIn(col string, vals ...any) *TypedQuery[T] {
	t.q.WhereIn(col, vals...)
	return t
}

// WhereNotIn adds a NOT IN (...) condition.
func (t *TypedQuery[T]) WhereNotIn(col string, vals ...any) *TypedQuery[T] {
	t.q.WhereNotIn(col, vals...)
	return t
}

// WhereBetween adds a BETWEEN min AND max condition.
func (t *TypedQuery[T]) WhereBetween(col string, minVal, maxVal any) *TypedQuery[T] {
	t.q.WhereBetween(col, minVal, maxVal)
	return t
}

// WhereLike adds a LIKE condition.
func (t *TypedQuery[T]) WhereLike(col, pattern string) *TypedQuery[T] {
	t.q.WhereLike(col, pattern)
	return t
}

// WhereILike adds a case-insensitive LIKE condition across dialects.
func (t *TypedQuery[T]) WhereILike(col, pattern string) *TypedQuery[T] {
	t.q.WhereILike(col, pattern)
	return t
}

// LockForUpdate requests a row-level FOR UPDATE lock on supporting dialects.
func (t *TypedQuery[T]) LockForUpdate() *TypedQuery[T] {
	t.q.LockForUpdate()
	return t
}

// Take is an alias for Limit.
func (t *TypedQuery[T]) Take(n int) *TypedQuery[T] {
	return t.Limit(n)
}

// Skip is an alias for Offset.
func (t *TypedQuery[T]) Skip(n int) *TypedQuery[T] {
	return t.Offset(n)
}

// WhereNull adds an IS NULL condition.
func (t *TypedQuery[T]) WhereNull(col string) *TypedQuery[T] {
	t.q.WhereNull(col)
	return t
}

// WhereNotNull adds an IS NOT NULL condition.
func (t *TypedQuery[T]) WhereNotNull(col string) *TypedQuery[T] {
	t.q.WhereNotNull(col)
	return t
}

// WhereRaw adds a raw WHERE clause with bound arguments.
func (t *TypedQuery[T]) WhereRaw(clause string, args ...any) *TypedQuery[T] {
	t.q.WhereRaw(clause, args...)
	return t
}

// OrderBy adds an ORDER BY clause.
func (t *TypedQuery[T]) OrderBy(col, dir string) *TypedQuery[T] {
	t.q.OrderBy(col, dir)
	return t
}

// Limit sets the maximum number of rows returned.
func (t *TypedQuery[T]) Limit(n int) *TypedQuery[T] {
	t.q.Limit(n)
	return t
}

// Offset sets the number of rows skipped.
func (t *TypedQuery[T]) Offset(n int) *TypedQuery[T] {
	t.q.Offset(n)
	return t
}

// Preload eager-loads a relation (anti-N+1).
func (t *TypedQuery[T]) Preload(relation string, scopes ...func(*Query) *Query) *TypedQuery[T] {
	t.q.Preload(relation, scopes...)
	return t
}

// WithTrashed includes soft-deleted records.
func (t *TypedQuery[T]) WithTrashed() *TypedQuery[T] {
	t.q.WithTrashed()
	return t
}

// OnlyTrashed restricts results to soft-deleted records.
func (t *TypedQuery[T]) OnlyTrashed() *TypedQuery[T] {
	t.q.OnlyTrashed()
	return t
}

// Scope applies a reusable query scope.
func (t *TypedQuery[T]) Scope(fn func(*Query) *Query) *TypedQuery[T] {
	t.q.Scope(fn)
	return t
}

// Get executes the query and returns all matching T records.
func (t *TypedQuery[T]) Get() ([]T, error) {
	var out []T
	if err := t.q.FindAll(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// First returns the first matching record.
func (t *TypedQuery[T]) First() (T, error) {
	var out T
	err := t.q.First(&out)
	return out, err
}

// FirstOrFail returns the first matching record or ErrNotFound.
func (t *TypedQuery[T]) FirstOrFail() (T, error) {
	var out T
	err := t.q.FirstOrFail(&out)
	return out, err
}

// Find retrieves a single record by primary key id.
func (t *TypedQuery[T]) Find(id any) (T, error) {
	var out T
	err := t.q.Find(&out, id)
	return out, err
}

// FindOrFail retrieves a single record by primary key id or returns ErrNotFound.
func (t *TypedQuery[T]) FindOrFail(id any) (T, error) {
	var out T
	err := t.q.FindOrFail(&out, id)
	return out, err
}

// Count returns the number of matching records.
func (t *TypedQuery[T]) Count() (int64, error) {
	return t.q.Count()
}

// Exists reports whether at least one matching record exists.
func (t *TypedQuery[T]) Exists() (bool, error) {
	return t.q.Exists()
}

// Paginate returns an offset-paginated PageResult[T].
func (t *TypedQuery[T]) Paginate(page, perPage int) (PageResult[T], error) {
	return Paginate[T](t.q, page, perPage)
}

// CursorPaginate returns a cursor-paginated CursorPageResult[T].
func (t *TypedQuery[T]) CursorPaginate(cursorCol, after string, limit int, keyFn func(T) string) (CursorPageResult[T], error) {
	return CursorPaginate[T](t.q, cursorCol, after, limit, keyFn)
}

// Insert inserts record into the database and returns the inserted ID/rows.
func (t *TypedQuery[T]) Insert(record *T) (int64, error) {
	return t.q.Insert(record)
}

// Update updates matching records with values (struct or map).
func (t *TypedQuery[T]) Update(values any) (int64, error) {
	return t.q.Update(values)
}

// Delete deletes matching records (or by primary key id), using soft delete if enabled on T.
func (t *TypedQuery[T]) Delete(id ...any) (int64, error) {
	var zero T
	return t.q.Delete(&zero, id...)
}

// ForceDelete permanently deletes matching records (or by primary key id).
func (t *TypedQuery[T]) ForceDelete(id ...any) (int64, error) {
	var zero T
	return t.q.ForceDelete(&zero, id...)
}

// Restore restores soft-deleted records (or by primary key id).
func (t *TypedQuery[T]) Restore(id ...any) (int64, error) {
	var zero T
	return t.q.Restore(&zero, id...)
}

// FindMany is an alias for Get.
func (t *TypedQuery[T]) FindMany() ([]T, error) {
	return t.Get()
}

// FindFirst is an alias for First.
func (t *TypedQuery[T]) FindFirst() (T, error) {
	return t.First()
}

// FindUnique returns exactly one row where col = val, or an error if 0 or >1 rows match.
func (t *TypedQuery[T]) FindUnique(col string, val any) (T, error) {
	var zero T
	rows, err := t.Where(col, "=", val).Limit(2).Get()
	if err != nil {
		return zero, err
	}
	if len(rows) == 0 {
		return zero, fmt.Errorf("orm: record not found for %s", col)
	}
	if len(rows) > 1 {
		return zero, fmt.Errorf("orm: expected unique record for %s, found multiple", col)
	}
	return rows[0], nil
}

// Create is an alias for Insert.
func (t *TypedQuery[T]) Create(record *T) (int64, error) {
	return t.Insert(record)
}

// CreateMany inserts a slice of records in a single batch statement.
func (t *TypedQuery[T]) CreateMany(records []T) (int64, error) {
	return t.q.InsertMany(records)
}

// Upsert inserts record or updates updateCols on conflict in conflictCols.
func (t *TypedQuery[T]) Upsert(record *T, conflictCols, updateCols []string) (int64, error) {
	return t.q.Upsert(record, conflictCols, updateCols)
}

// UpdateMany updates all rows matching the query's WHERE conditions.
func (t *TypedQuery[T]) UpdateMany(values map[string]any) (int64, error) {
	return t.q.UpdateMany(values)
}

// DeleteMany permanently deletes all rows matching the query's WHERE conditions.
func (t *TypedQuery[T]) DeleteMany() (int64, error) {
	return t.q.DeleteMany()
}

// Increment atomically adds delta to col for matching rows.
func (t *TypedQuery[T]) Increment(col string, delta int64) (int64, error) {
	return t.q.Increment(col, delta)
}

// Decrement atomically subtracts delta from col for matching rows.
func (t *TypedQuery[T]) Decrement(col string, delta int64) (int64, error) {
	return t.q.Decrement(col, delta)
}

// Sum returns the SUM of col across matching rows.
func (t *TypedQuery[T]) Sum(col string) (float64, error) {
	return t.q.Sum(col)
}

// Avg returns the AVG of col across matching rows.
func (t *TypedQuery[T]) Avg(col string) (float64, error) {
	return t.q.Avg(col)
}

// Min returns the MIN value of col across matching rows.
func (t *TypedQuery[T]) Min(col string) (any, error) {
	return t.q.Min(col)
}

// Max returns the MAX value of col across matching rows.
func (t *TypedQuery[T]) Max(col string) (any, error) {
	return t.q.Max(col)
}
