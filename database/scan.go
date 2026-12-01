package database

import (
	"database/sql"
	"reflect"
	"strings"
	"sync"
	"time"
	"unicode"
)

type structMeta struct {
	byCol map[string][]int
}

var metaCache sync.Map // map[reflect.Type]*structMeta

func getStructMeta(t reflect.Type) *structMeta {
	if v, ok := metaCache.Load(t); ok {
		return v.(*structMeta)
	}
	m := &structMeta{byCol: make(map[string][]int)}
	indexFields(t, nil, m)
	actual, _ := metaCache.LoadOrStore(t, m)
	return actual.(*structMeta)
}

func indexFields(t reflect.Type, prefix []int, m *structMeta) {
	for i := range t.NumField() {
		sf := t.Field(i)
		if !sf.IsExported() && !sf.Anonymous {
			continue
		}
		idx := append(append([]int(nil), prefix...), i)
		if sf.Anonymous && sf.Type.Kind() == reflect.Struct && sf.Type != reflect.TypeFor[time.Time]() {
			indexFields(sf.Type, idx, m)
			continue
		}
		col := sf.Tag.Get("db")
		if col == "-" {
			continue
		}
		if col == "" {
			col = toSnakeCase(sf.Name)
		}
		m.byCol[col] = idx
	}
}

func scanRow[T any](rows *sql.Rows, cols []string) (T, error) {
	var item T
	rv := reflect.ValueOf(&item).Elem()
	rt := rv.Type()

	// Scalar or time.Time or sql.Scanner: scan first column directly.
	if rt.Kind() != reflect.Struct || rt == reflect.TypeFor[time.Time]() || rv.Addr().Type().Implements(reflect.TypeFor[sql.Scanner]()) {
		ptrs := make([]any, len(cols))
		ptrs[0] = rv.Addr().Interface()
		for i := 1; i < len(cols); i++ {
			var discard any
			ptrs[i] = &discard
		}
		if err := rows.Scan(ptrs...); err != nil {
			return item, err
		}
		return item, nil
	}

	meta := getStructMeta(rt)
	ptrs := make([]any, len(cols))
	for i, col := range cols {
		if idx, ok := meta.byCol[col]; ok {
			fv := rv.FieldByIndex(idx)
			if fv.CanAddr() {
				ptrs[i] = fv.Addr().Interface()
				continue
			}
		}
		var discard any
		ptrs[i] = &discard
	}
	if err := rows.Scan(ptrs...); err != nil {
		return item, err
	}
	return item, nil
}

func toSnakeCase(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				prev := rune(s[i-1])
				if unicode.IsLower(prev) || (i+1 < len(s) && unicode.IsLower(rune(s[i+1]))) {
					b.WriteByte('_')
				}
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
