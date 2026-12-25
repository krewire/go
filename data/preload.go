package data

import (
	"fmt"
	"reflect"
	"strings"

	"pkg.krewire.com/go/core/errors"
)

type preloadItem struct {
	relation string
	scope    func(*Query) *Query
}

// Preload registers an association to be eagerly loaded with the query results.
func (q *Query) Preload(relation string, conditions ...func(*Query) *Query) *Query {
	var scope func(*Query) *Query
	if len(conditions) > 0 {
		scope = conditions[0]
	}
	q.preloads = append(q.preloads, preloadItem{
		relation: relation,
		scope:    scope,
	})
	return q
}

func (q *Query) execPreloads(dest interface{}, tm *TableModel) error {
	if len(q.preloads) == 0 || tm == nil || q.db == nil {
		return nil
	}

	parentRecords := extractRecordValues(dest)
	if len(parentRecords) == 0 {
		return nil
	}

	return q.execPreloadItems(parentRecords, tm, q.preloads)
}

func (q *Query) execPreloadItems(parentRecords []reflect.Value, tm *TableModel, items []preloadItem) error {
	nested := make(map[string][]preloadItem)
	var nestedOrder []string
	directLoaded := make(map[string]bool)

	for _, item := range items {
		head := item.relation
		rest := ""
		var scope func(*Query) *Query
		if idx := strings.Index(item.relation, "."); idx >= 0 {
			head = item.relation[:idx]
			rest = item.relation[idx+1:]
		} else {
			scope = item.scope
		}

		headKey := strings.ToLower(strings.TrimSpace(head))
		rel, ok := tm.RelationshipMap[headKey]
		if !ok {
			return errs.UsageError(fmt.Sprintf("orm: relationship %q not defined on model %s", head, tm.ModelType.Name()))
		}

		if !directLoaded[headKey] {
			switch rel.Type {
			case RelationHasOne, RelationHasMany, RelationMorphOne, RelationMorphMany:
				if err := q.preloadHas(parentRecords, tm, rel, scope); err != nil {
					return err
				}
			case RelationBelongsTo:
				if err := q.preloadBelongsTo(parentRecords, tm, rel, scope); err != nil {
					return err
				}
			case RelationManyToMany, RelationMorphToMany:
				if err := q.preloadManyToMany(parentRecords, tm, rel, scope); err != nil {
					return err
				}
			case RelationMorphTo:
				if err := q.preloadMorphTo(parentRecords, tm, rel, scope); err != nil {
					return err
				}
			}
			directLoaded[headKey] = true
		}

		if rest != "" {
			if _, exists := nested[headKey]; !exists {
				nestedOrder = append(nestedOrder, headKey)
			}
			nested[headKey] = append(nested[headKey], preloadItem{
				relation: rest,
				scope:    item.scope,
			})
		}
	}

	for _, headKey := range nestedOrder {
		rel := tm.RelationshipMap[headKey]
		if rel.Type == RelationMorphTo {
			continue
		}
		children := collectChildValues(parentRecords, rel)
		if len(children) == 0 {
			continue
		}
		childTM, err := ParseModel(reflect.New(rel.FieldType).Interface())
		if err != nil {
			return err
		}
		if err := q.execPreloadItems(children, childTM, nested[headKey]); err != nil {
			return err
		}
	}
	return nil
}

func collectChildValues(parents []reflect.Value, rel *Relationship) []reflect.Value {
	var children []reflect.Value
	for _, p := range parents {
		fv := p.FieldByName(rel.Name)
		if !fv.IsValid() {
			continue
		}
		if rel.IsSlice {
			for i := 0; i < fv.Len(); i++ {
				elem := fv.Index(i)
				for elem.Kind() == reflect.Ptr {
					if elem.IsNil() {
						break
					}
					elem = elem.Elem()
				}
				if elem.IsValid() && elem.Kind() == reflect.Struct {
					children = append(children, elem)
				}
			}
		} else {
			elem := fv
			for elem.Kind() == reflect.Ptr {
				if elem.IsNil() {
					break
				}
				elem = elem.Elem()
			}
			if elem.IsValid() && elem.Kind() == reflect.Struct {
				children = append(children, elem)
			}
		}
	}
	return children
}

func extractRecordValues(dest interface{}) []reflect.Value {
	val := reflect.ValueOf(dest)
	for val.Kind() == reflect.Ptr {
		val = val.Elem()
	}
	if val.Kind() == reflect.Slice {
		var list []reflect.Value
		for i := 0; i < val.Len(); i++ {
			elem := val.Index(i)
			for elem.Kind() == reflect.Ptr {
				elem = elem.Elem()
			}
			if elem.IsValid() && elem.Kind() == reflect.Struct {
				list = append(list, elem)
			}
		}
		return list
	}
	if val.Kind() == reflect.Struct {
		return []reflect.Value{val}
	}
	return nil
}
