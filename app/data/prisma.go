package data

import (
	"context"
	"sort"
	"strings"

	"pkg.krewire.com/go/data/orm"
)

// FindArgs configures Prisma-style query filtering, ordering, and pagination.
type FindArgs struct {
	Where   map[string]any
	Select  []string
	OrderBy string
	Take    int
	Skip    int
	Preload []string
}

// ModelClient provides a Prisma-inspired, type-safe CRUD facade over pkg.krewire.com/go/data/orm.
type ModelClient[T any] struct {
	db *orm.DB
}

// Model returns a Prisma-style ModelClient[T] bound to db.
func Model[T any](db *orm.DB) *ModelClient[T] {
	return &ModelClient[T]{db: db}
}

// OpenDatabase opens an ORM database connection from a URL (sqlite, postgres, mysql) without vendor lock-in.
func OpenDatabase(rawURL string) (*orm.DB, error) {
	return orm.OpenURL(rawURL)
}

func (m *ModelClient[T]) build(ctx context.Context, args FindArgs) *orm.TypedQuery[T] {
	q := orm.For[T](m.db).WithContext(ctx)
	if len(args.Select) > 0 {
		q.Select(args.Select...)
	}
	if len(args.Where) > 0 {
		keys := make([]string, 0, len(args.Where))
		for k := range args.Where {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			q.Where(k, "=", args.Where[k])
		}
	}
	if args.OrderBy != "" {
		parts := strings.Fields(args.OrderBy)
		dir := "ASC"
		if len(parts) > 1 {
			dir = strings.ToUpper(parts[1])
		}
		q.OrderBy(parts[0], dir)
	}
	if args.Take > 0 {
		q.Limit(args.Take)
	}
	if args.Skip > 0 {
		q.Offset(args.Skip)
	}
	for _, rel := range args.Preload {
		q.Preload(rel)
	}
	return q
}

// FindMany returns all records matching args.
func (m *ModelClient[T]) FindMany(ctx context.Context, args FindArgs) ([]T, error) {
	return m.build(ctx, args).Get()
}

// FindFirst returns the first record matching args, or orm.ErrNotFound.
func (m *ModelClient[T]) FindFirst(ctx context.Context, args FindArgs) (T, error) {
	return m.build(ctx, args).FirstOrFail()
}

// FindUnique retrieves a single record matching the unique where filter.
func (m *ModelClient[T]) FindUnique(ctx context.Context, where map[string]any) (T, error) {
	return m.build(ctx, FindArgs{Where: where, Take: 1}).FirstOrFail()
}

// Create inserts a new record into the database and returns the inserted ID/rows.
func (m *ModelClient[T]) Create(ctx context.Context, record *T) (int64, error) {
	return orm.For[T](m.db).WithContext(ctx).Insert(record)
}

// Update modifies all records matching where with values (struct or map).
func (m *ModelClient[T]) Update(ctx context.Context, where map[string]any, values any) (int64, error) {
	return m.build(ctx, FindArgs{Where: where}).Update(values)
}

// Delete removes records matching where.
func (m *ModelClient[T]) Delete(ctx context.Context, where map[string]any) (int64, error) {
	return m.build(ctx, FindArgs{Where: where}).Delete()
}

// Count returns the number of records matching where.
func (m *ModelClient[T]) Count(ctx context.Context, where map[string]any) (int64, error) {
	return m.build(ctx, FindArgs{Where: where}).Count()
}
