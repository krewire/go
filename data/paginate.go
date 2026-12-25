package data

import (
	"fmt"

	"pkg.krewire.com/go/core/errors"
)

// PageResult holds offset-paginated query results and metadata.
type PageResult[T any] struct {
	Items    []T
	Total    int64
	Page     int
	PerPage  int
	LastPage int
	HasMore  bool
}

// CursorPageResult holds keyset/cursor-paginated query results.
type CursorPageResult[T any] struct {
	Items      []T
	NextCursor string
	HasMore    bool
}

// Paginate executes an offset-based paginated query using Go generics.
func Paginate[T any](q *Query, page, perPage int) (PageResult[T], error) {
	var out PageResult[T]
	if q == nil {
		return out, errs.FailureError("orm: nil query")
	}
	if page < 1 {
		page = 1
	}
	if perPage < 1 {
		perPage = 15
	}

	// Preserve columns before Count() mutates q.builder.columns.
	origCols := append([]string(nil), q.builder.columns...)
	total, err := q.Count()
	if err != nil {
		return out, err
	}
	q.builder.columns = origCols

	lastPage := int((total + int64(perPage) - 1) / int64(perPage))
	if lastPage < 1 {
		lastPage = 1
	}

	var items []T
	offset := (page - 1) * perPage
	if err := q.Limit(perPage).Offset(offset).FindAll(&items); err != nil {
		return out, err
	}

	out = PageResult[T]{
		Items:    items,
		Total:    total,
		Page:     page,
		PerPage:  perPage,
		LastPage: lastPage,
		HasMore:  page < lastPage,
	}
	return out, nil
}

// CursorPaginate executes a keyset/cursor-paginated query ordered ascending by cursorCol.
// keyFn extracts the cursor string from the last returned item when HasMore is true.
func CursorPaginate[T any](q *Query, cursorCol, after string, limit int, keyFn func(T) string) (CursorPageResult[T], error) {
	var out CursorPageResult[T]
	if q == nil {
		return out, errs.FailureError("orm: nil query")
	}
	if cursorCol == "" {
		return out, errs.FailureError("orm: cursor column is required")
	}
	if limit < 1 {
		limit = 15
	}

	if after != "" {
		q = q.Where(cursorCol, ">", after)
	}

	var items []T
	if err := q.OrderBy(cursorCol, "ASC").Limit(limit + 1).FindAll(&items); err != nil {
		return out, fmt.Errorf("orm: cursor paginate: %w", err)
	}

	if len(items) > limit {
		items = items[:limit]
		out.HasMore = true
		if keyFn != nil && len(items) > 0 {
			out.NextCursor = keyFn(items[len(items)-1])
		}
	}
	out.Items = items
	return out, nil
}
