package data

import (
	"database/sql"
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

func (q *Query) preloadHas(parents []reflect.Value, parentTM *TableModel, rel *Relationship, scope func(*Query) *Query) error {
	refCol := parentTM.PrimaryKey
	if rel.References != "" && strings.ToLower(rel.References) != "id" {
		if c, ok := parentTM.ColumnMap[strings.ToLower(rel.References)]; ok {
			refCol = c
		}
	}
	if refCol == nil {
		return errs.UsageError("orm: cannot preload relation without referenced column on parent model")
	}

	var parentIDs []interface{}
	seen := make(map[string]bool)
	for _, p := range parents {
		fVal := p.FieldByName(refCol.FieldName)
		if !fVal.IsValid() {
			continue
		}
		id := fVal.Interface()
		key := fmt.Sprintf("%v", id)
		if !seen[key] && !isZeroVal(id) {
			seen[key] = true
			parentIDs = append(parentIDs, id)
		}
	}
	if len(parentIDs) == 0 {
		return nil
	}

	fkColName := rel.ForeignKey
	if rel.Type == RelationMorphOne || rel.Type == RelationMorphMany {
		fkColName = rel.PolymorphicID
	}

	targetPtr := reflect.New(rel.FieldType).Interface()
	targetQuery := q.db.Model(targetPtr)
	if q.tx != nil {
		targetQuery = targetQuery.WithTx(q.tx)
	}
	if rel.Type == RelationMorphOne || rel.Type == RelationMorphMany {
		targetQuery = targetQuery.Where(rel.PolymorphicType, "=", rel.PolymorphicValue)
	}
	targetQuery = targetQuery.WhereIn(fkColName, parentIDs...)
	if scope != nil {
		targetQuery = scope(targetQuery)
	}

	targetSlicePtr := reflect.New(reflect.SliceOf(reflect.PointerTo(rel.FieldType)))
	if err := targetQuery.FindAll(targetSlicePtr.Interface()); err != nil {
		return err
	}

	targetTM, err := ParseModel(targetPtr)
	if err != nil {
		return err
	}
	targetFKCol := targetTM.ColumnMap[strings.ToLower(fkColName)]
	if targetFKCol == nil {
		return errs.UsageError(fmt.Sprintf("orm: foreign key column %q not found on target model %s", fkColName, rel.FieldType.Name()))
	}

	targetSlice := targetSlicePtr.Elem()
	grouped := make(map[string][]reflect.Value)
	for i := 0; i < targetSlice.Len(); i++ {
		targetElem := targetSlice.Index(i)
		elemDeref := targetElem
		for elemDeref.Kind() == reflect.Ptr {
			elemDeref = elemDeref.Elem()
		}
		fkVal := elemDeref.FieldByName(targetFKCol.FieldName).Interface()
		key := fmt.Sprintf("%v", fkVal)
		grouped[key] = append(grouped[key], elemDeref)
	}

	for _, p := range parents {
		pkVal := p.FieldByName(refCol.FieldName).Interface()
		key := fmt.Sprintf("%v", pkVal)
		matches := grouped[key]

		fieldVal := p.FieldByName(rel.Name)
		if !fieldVal.IsValid() || !fieldVal.CanSet() {
			continue
		}

		if rel.Type == RelationHasOne || rel.Type == RelationMorphOne {
			if len(matches) > 0 {
				if rel.IsPtr {
					fieldVal.Set(matches[0].Addr())
				} else {
					fieldVal.Set(matches[0])
				}
			}
		} else { // RelationHasMany / RelationMorphMany
			newSlice := reflect.MakeSlice(rel.Field.Type, len(matches), len(matches))
			for j, m := range matches {
				if rel.IsPtr {
					newSlice.Index(j).Set(m.Addr())
				} else {
					newSlice.Index(j).Set(m)
				}
			}
			fieldVal.Set(newSlice)
		}
	}
	return nil
}

func (q *Query) preloadBelongsTo(parents []reflect.Value, parentTM *TableModel, rel *Relationship, scope func(*Query) *Query) error {
	fkCol := parentTM.ColumnMap[strings.ToLower(rel.ForeignKey)]
	if fkCol == nil {
		return errs.UsageError(fmt.Sprintf("orm: foreign key column %q not found on parent model %s", rel.ForeignKey, parentTM.ModelType.Name()))
	}

	var targetIDs []interface{}
	seen := make(map[string]bool)
	for _, p := range parents {
		fVal := p.FieldByName(fkCol.FieldName)
		if !fVal.IsValid() {
			continue
		}
		id := fVal.Interface()
		key := fmt.Sprintf("%v", id)
		if !seen[key] && !isZeroVal(id) {
			seen[key] = true
			targetIDs = append(targetIDs, id)
		}
	}
	if len(targetIDs) == 0 {
		return nil
	}

	targetPtr := reflect.New(rel.FieldType).Interface()
	targetTM, err := ParseModel(targetPtr)
	if err != nil {
		return err
	}
	refCol := targetTM.PrimaryKey
	if rel.References != "" && strings.ToLower(rel.References) != "id" {
		if c, ok := targetTM.ColumnMap[strings.ToLower(rel.References)]; ok {
			refCol = c
		}
	}
	if refCol == nil {
		return errs.UsageError("orm: target model lacks primary key for belongs_to association")
	}

	targetQuery := q.db.Model(targetPtr)
	if q.tx != nil {
		targetQuery = targetQuery.WithTx(q.tx)
	}
	targetQuery = targetQuery.WhereIn(refCol.Name, targetIDs...)
	if scope != nil {
		targetQuery = scope(targetQuery)
	}

	targetSlicePtr := reflect.New(reflect.SliceOf(reflect.PointerTo(rel.FieldType)))
	if err := targetQuery.FindAll(targetSlicePtr.Interface()); err != nil {
		return err
	}

	targetSlice := targetSlicePtr.Elem()
	lookup := make(map[string]reflect.Value)
	for i := 0; i < targetSlice.Len(); i++ {
		targetElem := targetSlice.Index(i)
		elemDeref := targetElem
		for elemDeref.Kind() == reflect.Ptr {
			elemDeref = elemDeref.Elem()
		}
		idVal := elemDeref.FieldByName(refCol.FieldName).Interface()
		lookup[fmt.Sprintf("%v", idVal)] = elemDeref
	}

	for _, p := range parents {
		fkVal := p.FieldByName(fkCol.FieldName).Interface()
		key := fmt.Sprintf("%v", fkVal)
		if match, ok := lookup[key]; ok {
			fieldVal := p.FieldByName(rel.Name)
			if fieldVal.IsValid() && fieldVal.CanSet() {
				if rel.IsPtr {
					fieldVal.Set(match.Addr())
				} else {
					fieldVal.Set(match)
				}
			}
		}
	}
	return nil
}

func (q *Query) preloadManyToMany(parents []reflect.Value, parentTM *TableModel, rel *Relationship, scope func(*Query) *Query) error {
	refCol := parentTM.PrimaryKey
	if refCol == nil {
		return errs.UsageError("orm: many_to_many requires a primary key on owner model")
	}

	var parentIDs []interface{}
	seen := make(map[string]bool)
	for _, p := range parents {
		fVal := p.FieldByName(refCol.FieldName)
		if !fVal.IsValid() {
			continue
		}
		id := fVal.Interface()
		key := fmt.Sprintf("%v", id)
		if !seen[key] && !isZeroVal(id) {
			seen[key] = true
			parentIDs = append(parentIDs, id)
		}
	}
	if len(parentIDs) == 0 {
		return nil
	}

	targetPtr := reflect.New(rel.FieldType).Interface()
	targetTM, err := ParseModel(targetPtr)
	if err != nil {
		return err
	}

	targetTable := targetTM.TableName
	targetRef := targetTM.PrimaryKey.Name

	relQuery := q.db.Table(targetTable)
	if q.tx != nil {
		relQuery = relQuery.WithTx(q.tx)
	}

	joinOn := fmt.Sprintf("%s.%s = %s.%s", rel.JoinTable, rel.JoinReferences, targetTable, targetRef)
	relQuery = relQuery.InnerJoin(rel.JoinTable, joinOn)
	if rel.Type == RelationMorphToMany {
		relQuery = relQuery.Where(fmt.Sprintf("%s.%s", rel.JoinTable, rel.PolymorphicType), "=", rel.PolymorphicValue)
	}
	relQuery = relQuery.WhereIn(fmt.Sprintf("%s.%s", rel.JoinTable, rel.JoinForeignKey), parentIDs...)
	if scope != nil {
		relQuery = scope(relQuery)
	}

	relQuery.Select(
		fmt.Sprintf("%s.*", targetTable),
		fmt.Sprintf("%s.%s AS __krew_join_fk", rel.JoinTable, rel.JoinForeignKey),
	)

	querySQL, args := relQuery.builder.BuildSelect()
	if err := relQuery.builder.Error(); err != nil {
		return err
	}

	rows, err := relQuery.query(querySQL, args...)
	if err != nil {
		return err
	}
	defer rows.Close()

	grouped := make(map[string][]reflect.Value)
	for rows.Next() {
		newElem := reflect.New(rel.FieldType).Elem()
		joinFK, err := scanManyToManyRow(rows, newElem, targetTM)
		if err != nil {
			return err
		}
		key := fmt.Sprintf("%v", joinFK)
		grouped[key] = append(grouped[key], newElem)
	}
	if err := rows.Err(); err != nil {
		return err
	}

	for _, p := range parents {
		pkVal := p.FieldByName(refCol.FieldName).Interface()
		key := fmt.Sprintf("%v", pkVal)
		matches := grouped[key]

		fieldVal := p.FieldByName(rel.Name)
		if !fieldVal.IsValid() || !fieldVal.CanSet() {
			continue
		}

		newSlice := reflect.MakeSlice(rel.Field.Type, len(matches), len(matches))
		for j, m := range matches {
			if rel.IsPtr {
				newSlice.Index(j).Set(m.Addr())
			} else {
				newSlice.Index(j).Set(m)
			}
		}
		fieldVal.Set(newSlice)
	}
	return nil
}

func scanManyToManyRow(rows *sql.Rows, dest reflect.Value, tm *TableModel) (interface{}, error) {
	cols, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	var joinFK interface{}
	scanPointers := make([]interface{}, len(cols))
	for i, colName := range cols {
		if strings.EqualFold(colName, "__krew_join_fk") {
			scanPointers[i] = &joinFK
			continue
		}
		col, ok := tm.ColumnMap[strings.ToLower(colName)]
		if ok {
			fieldVal := dest.FieldByName(col.FieldName)
			if fieldVal.IsValid() && fieldVal.CanAddr() {
				scanPointers[i] = fieldVal.Addr().Interface()
				continue
			}
		}
		var dummy interface{}
		scanPointers[i] = &dummy
	}
	if err := rows.Scan(scanPointers...); err != nil {
		return nil, err
	}
	return joinFK, nil
}

func isZeroVal(v interface{}) bool {
	if v == nil {
		return true
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return rv.Uint() == 0
	case reflect.String:
		return rv.String() == ""
	default:
		return rv.IsZero()
	}
}

func (q *Query) preloadMorphTo(parents []reflect.Value, parentTM *TableModel, rel *Relationship, scope func(*Query) *Query) error {
	typeCol := parentTM.ColumnMap[strings.ToLower(rel.PolymorphicType)]
	idCol := parentTM.ColumnMap[strings.ToLower(rel.PolymorphicID)]
	if typeCol == nil || idCol == nil {
		return errs.UsageError(fmt.Sprintf("orm: morph_to %q requires columns %s and %s on %s", rel.Name, rel.PolymorphicType, rel.PolymorphicID, parentTM.ModelType.Name()))
	}

	type morphGroup struct {
		ids     []interface{}
		seen    map[string]bool
		parents []reflect.Value
	}
	groups := make(map[string]*morphGroup)
	var typeOrder []string

	for _, p := range parents {
		tv := strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", p.FieldByName(typeCol.FieldName).Interface())))
		iv := p.FieldByName(idCol.FieldName).Interface()
		if tv == "" || isZeroVal(iv) {
			continue
		}
		g, ok := groups[tv]
		if !ok {
			g = &morphGroup{seen: make(map[string]bool)}
			groups[tv] = g
			typeOrder = append(typeOrder, tv)
		}
		g.parents = append(g.parents, p)
		ik := fmt.Sprintf("%v", iv)
		if !g.seen[ik] {
			g.seen[ik] = true
			g.ids = append(g.ids, iv)
		}
	}

	for _, tv := range typeOrder {
		targetType, ok := q.db.lookupMorphTarget(tv)
		if !ok {
			continue
		}
		g := groups[tv]
		targetPtr := reflect.New(targetType).Interface()
		targetTM, err := ParseModel(targetPtr)
		if err != nil {
			return err
		}
		refCol := targetTM.PrimaryKey
		if rel.References != "" && strings.ToLower(rel.References) != "id" {
			if c, ok := targetTM.ColumnMap[strings.ToLower(rel.References)]; ok {
				refCol = c
			}
		}
		if refCol == nil {
			continue
		}

		targetQuery := q.db.Model(targetPtr)
		if q.tx != nil {
			targetQuery = targetQuery.WithTx(q.tx)
		}
		targetQuery = targetQuery.WhereIn(refCol.Name, g.ids...)
		if scope != nil {
			targetQuery = scope(targetQuery)
		}

		slicePtr := reflect.New(reflect.SliceOf(reflect.PointerTo(targetType)))
		if err := targetQuery.FindAll(slicePtr.Interface()); err != nil {
			return err
		}

		byID := make(map[string]reflect.Value)
		sliceVal := slicePtr.Elem()
		for i := 0; i < sliceVal.Len(); i++ {
			elem := sliceVal.Index(i)
			deref := elem
			for deref.Kind() == reflect.Ptr {
				deref = deref.Elem()
			}
			key := fmt.Sprintf("%v", deref.FieldByName(refCol.FieldName).Interface())
			byID[key] = deref
		}

		for _, p := range g.parents {
			key := fmt.Sprintf("%v", p.FieldByName(idCol.FieldName).Interface())
			match, ok := byID[key]
			if !ok {
				continue
			}
			fv := p.FieldByName(rel.Name)
			if !fv.IsValid() || !fv.CanSet() {
				continue
			}
			if fv.Kind() == reflect.Interface || rel.IsPtr {
				fv.Set(match.Addr())
			} else if fv.Type() == match.Type() {
				fv.Set(match)
			}
		}
	}
	return nil
}
