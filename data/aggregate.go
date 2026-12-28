package data

import (
	"database/sql"
	"fmt"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

// AggregateResult holds common aggregate metrics for a query.
type AggregateResult struct {
	Count int64   `json:"count"`
	Sum   float64 `json:"sum"`
	Avg   float64 `json:"avg"`
	Min   any     `json:"min"`
	Max   any     `json:"max"`
}

func (q *Query) aggregateSQL(expr, col string) (string, []interface{}, error) {
	if !isValidIdentifier(col) {
		return "", nil, errs.UsageError(fmt.Sprintf("orm: invalid column name %q", col))
	}
	if q.model != nil {
		if tm, err := ParseModel(q.model); err == nil {
			if q.builder.table == "" {
				q.builder.Table(tm.TableName)
			}
			q.applySoftDeleteFilter(tm)
		}
	}
	if q.builder.table == "" {
		return "", nil, errs.UsageError("orm: missing table name")
	}

	var b strings.Builder
	argIndex := 1
	var args []interface{}
	b.WriteString(fmt.Sprintf("SELECT %s(%s) FROM %s", expr, q.builder.quote(col), q.builder.quote(q.builder.table)))
	if len(q.builder.wheres) > 0 {
		b.WriteString(" WHERE ")
		wSQL, wArgs := q.builder.compileWheres(&argIndex)
		b.WriteString(wSQL)
		args = append(args, wArgs...)
	}
	if err := q.builder.Error(); err != nil {
		return "", nil, errs.FailureError(fmt.Sprintf("orm: aggregate failed: %v", err))
	}
	return b.String(), args, nil
}

// Sum returns the SUM of col across matching rows (0 when no rows or all NULL).
func (q *Query) Sum(col string) (float64, error) {
	query, args, err := q.aggregateSQL("SUM", col)
	if err != nil {
		return 0, err
	}
	var out sql.NullFloat64
	if err := q.queryRow(query, args...).Scan(&out); err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: sum failed: %v", err))
	}
	if !out.Valid {
		return 0, nil
	}
	return out.Float64, nil
}

// Avg returns the AVG of col across matching rows (0 when no rows or all NULL).
func (q *Query) Avg(col string) (float64, error) {
	query, args, err := q.aggregateSQL("AVG", col)
	if err != nil {
		return 0, err
	}
	var out sql.NullFloat64
	if err := q.queryRow(query, args...).Scan(&out); err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: avg failed: %v", err))
	}
	if !out.Valid {
		return 0, nil
	}
	return out.Float64, nil
}

// Min returns the MIN value of col across matching rows (nil when empty).
func (q *Query) Min(col string) (any, error) {
	query, args, err := q.aggregateSQL("MIN", col)
	if err != nil {
		return nil, err
	}
	var out any
	if err := q.queryRow(query, args...).Scan(&out); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("orm: min failed: %v", err))
	}
	return out, nil
}

// Max returns the MAX value of col across matching rows (nil when empty).
func (q *Query) Max(col string) (any, error) {
	query, args, err := q.aggregateSQL("MAX", col)
	if err != nil {
		return nil, err
	}
	var out any
	if err := q.queryRow(query, args...).Scan(&out); err != nil {
		return nil, errs.FailureError(fmt.Sprintf("orm: max failed: %v", err))
	}
	return out, nil
}
