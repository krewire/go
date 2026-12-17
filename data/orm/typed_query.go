package orm

import "context"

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
