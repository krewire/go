package data

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"

	"pkg.krewire.com/go/core/errors"
)

// Update updates a record in the database using its primary key, or performs a
// WHERE-filtered partial/bulk update when record is a map[string]any.
func (q *Query) Update(record interface{}) (int64, error) {
	if values, ok := record.(map[string]any); ok {
		return q.UpdateMany(values)
	}

	tm, err := ParseModel(record)
	if err != nil {
		return 0, err
	}

	if tm.PrimaryKey == nil {
		return 0, errs.UsageError("orm: update requires a primary key on model")
	}

	now := time.Now()
	val := reflect.ValueOf(record)
	for val.Kind() == reflect.Ptr {
		val = val.Elem()
	}

	applyUpdateTimestamps(val, tm, now)

	// Before hooks & observers
	if err := runBeforeUpdateHooks(q.ctx, record); err != nil {
		return 0, err
	}
	if err := q.notifyObservers(q.ctx, record, Observer.Saving); err != nil {
		return 0, err
	}
	if err := q.notifyObservers(q.ctx, record, Observer.Updating); err != nil {
		return 0, err
	}

	pkVal := val.FieldByName(tm.PrimaryKey.FieldName).Interface()

	var cols []string
	var vals []interface{}

	for _, col := range tm.Columns {
		if col.IsPrimaryKey {
			continue
		}
		fieldVal := val.FieldByName(col.FieldName)
		if !fieldVal.IsValid() {
			continue
		}
		cols = append(cols, col.Name)
		vals = append(vals, fieldVal.Interface())
	}

	if q.builder.table == "" {
		q.builder.Table(tm.TableName)
	}

	q.builder.Where(tm.PrimaryKey.Name, "=", pkVal)
	query, args := q.builder.BuildUpdate(cols, vals)
	if err := q.builder.Error(); err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: update failed: %v", err))
	}

	res, err := q.exec(query, args...)
	if err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: update failed: %v", err))
	}

	rowsAffected, _ := res.RowsAffected()

	// After hooks & observers
	if err := runAfterUpdateHooks(q.ctx, record); err != nil {
		return rowsAffected, err
	}
	if err := q.notifyObservers(q.ctx, record, Observer.Updated); err != nil {
		return rowsAffected, err
	}
	if err := q.notifyObservers(q.ctx, record, Observer.Saved); err != nil {
		return rowsAffected, err
	}

	return rowsAffected, nil
}

// UpdateMany updates all rows matching the query's WHERE conditions.
// It refuses unconditioned full-table updates.
func (q *Query) UpdateMany(values map[string]any) (int64, error) {
	if len(values) == 0 {
		return 0, errs.UsageError("orm: UpdateMany requires at least one column")
	}
	if len(q.builder.wheres) == 0 {
		return 0, errs.UsageError("orm: UpdateMany requires at least one WHERE condition")
	}

	var tm *TableModel
	if q.model != nil {
		if parsed, err := ParseModel(q.model); err == nil {
			tm = parsed
			if q.builder.table == "" {
				q.builder.Table(tm.TableName)
			}
		}
	}
	if q.builder.table == "" {
		return 0, errs.UsageError("orm: missing table name for UpdateMany")
	}

	cols := make([]string, 0, len(values)+1)
	hasUpdatedAt := false
	for col := range values {
		if !isValidIdentifier(col) {
			return 0, errs.UsageError(fmt.Sprintf("orm: invalid column name %q", col))
		}
		if tm != nil && tm.UpdatedAtCol != nil && col == tm.UpdatedAtCol.Name {
			hasUpdatedAt = true
		}
		cols = append(cols, col)
	}
	sort.Strings(cols)

	vals := make([]interface{}, 0, len(cols)+1)
	for _, col := range cols {
		vals = append(vals, values[col])
	}
	if tm != nil && tm.UpdatedAtCol != nil && !hasUpdatedAt {
		cols = append(cols, tm.UpdatedAtCol.Name)
		vals = append(vals, time.Now())
	}

	query, args := q.builder.BuildUpdate(cols, vals)
	if err := q.builder.Error(); err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: update many failed: %v", err))
	}

	res, err := q.exec(query, args...)
	if err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: update many failed: %v", err))
	}
	return res.RowsAffected()
}

// DeleteMany permanently deletes all rows matching the query's WHERE conditions.
// It refuses unconditioned full-table deletes.
func (q *Query) DeleteMany() (int64, error) {
	if len(q.builder.wheres) == 0 {
		return 0, errs.UsageError("orm: DeleteMany requires at least one WHERE condition")
	}
	if q.builder.table == "" && q.model != nil {
		if tm, err := ParseModel(q.model); err == nil {
			q.builder.Table(tm.TableName)
		}
	}
	query, args := q.builder.BuildDelete()
	if err := q.builder.Error(); err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: delete many failed: %v", err))
	}
	res, err := q.exec(query, args...)
	if err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: delete many failed: %v", err))
	}
	return res.RowsAffected()
}

// Increment atomically adds delta to col for rows matching the query's WHERE conditions.
func (q *Query) Increment(col string, delta int64) (int64, error) {
	return q.adjustColumn(col, delta)
}

// Decrement atomically subtracts delta from col for rows matching the query's WHERE conditions.
func (q *Query) Decrement(col string, delta int64) (int64, error) {
	return q.adjustColumn(col, -delta)
}

func (q *Query) adjustColumn(col string, delta int64) (int64, error) {
	if !isValidIdentifier(col) {
		return 0, errs.UsageError(fmt.Sprintf("orm: invalid column name %q", col))
	}
	if len(q.builder.wheres) == 0 {
		return 0, errs.UsageError("orm: atomic increment/decrement requires at least one WHERE condition")
	}
	if q.builder.table == "" && q.model != nil {
		if tm, err := ParseModel(q.model); err == nil {
			q.builder.Table(tm.TableName)
		}
	}
	if q.builder.table == "" {
		return 0, errs.UsageError("orm: missing table name")
	}

	var b strings.Builder
	argIndex := 1
	quotedCol := q.builder.quote(col)
	b.WriteString("UPDATE ")
	b.WriteString(q.builder.quote(q.builder.table))
	b.WriteString(" SET ")
	b.WriteString(fmt.Sprintf("%s = %s + %s", quotedCol, quotedCol, q.builder.dialect.Placeholder(argIndex)))
	argIndex++
	args := []interface{}{delta}

	b.WriteString(" WHERE ")
	wSQL, wArgs := q.builder.compileWheres(&argIndex)
	b.WriteString(wSQL)
	args = append(args, wArgs...)

	if err := q.builder.Error(); err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: atomic update failed: %v", err))
	}
	res, err := q.exec(b.String(), args...)
	if err != nil {
		return 0, errs.FailureError(fmt.Sprintf("orm: atomic update failed: %v", err))
	}
	return res.RowsAffected()
}
