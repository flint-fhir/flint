package doris

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

// BuildInvertedSearchSQL compiles a store.SearchParams into a single-table, zero-join,
// zero-blob Apache Doris SQL query using Inverted Index predicates (array_contains) and columnar filters.
func BuildInvertedSearchSQL(params store.SearchParams) (string, []any) {
	var conds []string
	var args []any

	targetTable, isCore := ResolveTableForResourceType(params.ResType)
	selectPrefix := "SELECT res_type, patient_id, res_id, res_version, last_updated"
	if isCore {
		if IsPatientScopedCore(params.ResType) {
			selectPrefix = "SELECT ? AS res_type, patient_id, res_id, res_version, last_updated"
		} else {
			selectPrefix = "SELECT ? AS res_type, '' AS patient_id, res_id, res_version, last_updated"
		}
		args = append(args, params.ResType)
	}

	conds = append(conds, "tenant_id = ?")
	args = append(args, params.TenantID)

	conds = append(conds, "is_deleted = FALSE")

	if !isCore {
		if params.ResType != "" {
			conds = append(conds, "res_type = ?")
			args = append(args, params.ResType)
		} else if len(params.ResTypes) > 0 {
			placeholders := make([]string, len(params.ResTypes))
			for i, rt := range params.ResTypes {
				placeholders[i] = "?"
				args = append(args, rt)
			}
			conds = append(conds, "res_type IN ("+strings.Join(placeholders, ", ")+")")
		}
	}

	if params.ID != "" {
		var ids []string
		for part := range strings.SplitSeq(params.ID, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				ids = append(ids, trimmed)
			}
		}
		if len(ids) == 1 {
			conds = append(conds, "res_id = ?")
			args = append(args, ids[0])
		} else if len(ids) > 1 {
			ph := make([]string, len(ids))
			for i, id := range ids {
				ph[i] = "?"
				args = append(args, id)
			}
			conds = append(conds, "res_id IN ("+strings.Join(ph, ", ")+")")
		}
	}

	for spName, val := range params.Tokens {
		sys := ""
		code := val
		if parts := strings.SplitN(val, "|", 2); len(parts) == 2 {
			sys, code = parts[0], parts[1]
		}
		conds = append(conds, "array_contains(code_tokens, ?)")
		args = append(args, spName+"="+sys+"|"+code)
	}

	for spName, ref := range params.References {
		conds = append(conds, "array_contains(reference_tokens, ?)")
		args = append(args, spName+"="+ref)
	}

	for spName, strVal := range params.Strings {
		conds = append(conds, "array_contains(string_tokens, ?)")
		args = append(args, spName+"="+strings.ToLower(strings.TrimSpace(strVal)))
	}

	for spName, uriVal := range params.URIs {
		conds = append(conds, "array_contains(uri_tokens, ?)")
		args = append(args, spName+"="+uriVal)
	}

	count := params.Count
	if count <= 0 {
		count = 20
	}
	if count > store.MaxSearchCount {
		count = store.MaxSearchCount
	}
	offset := max(params.Offset, 0)

	query := fmt.Sprintf(
		"%s FROM %s WHERE %s ORDER BY last_updated DESC, res_id ASC LIMIT %d OFFSET %d",
		selectPrefix, targetTable, strings.Join(conds, " AND "), count, offset,
	)
	return query, args
}

func buildDorisArrayLiteral(tokens []string) (string, []any) {
	if len(tokens) == 0 {
		return "[]", nil
	}
	ph := make([]string, len(tokens))
	args := make([]any, len(tokens))
	for i, tok := range tokens {
		ph[i] = "?"
		args[i] = tok
	}
	return "[" + strings.Join(ph, ", ") + "]", args
}

// normalizeSQLArg converts typed-nil pointers to untyped nil and normalizes int32/time
// values so database/sql drivers (real Doris MySQL driver and SQLite test emulator) bind cleanly.
func normalizeSQLArg(v any) any {
	if v == nil {
		return nil
	}
	switch x := v.(type) {
	case time.Time:
		return x.UTC()
	case *time.Time:
		if x == nil {
			return nil
		}
		return x.UTC()
	case *string:
		if x == nil {
			return nil
		}
		return *x
	case *bool:
		if x == nil {
			return nil
		}
		return *x
	case *int32:
		if x == nil {
			return nil
		}
		return int64(*x)
	case *int64:
		if x == nil {
			return nil
		}
		return *x
	case *float64:
		if x == nil {
			return nil
		}
		return *x
	case int32:
		return int64(x)
	default:
		rv := reflect.ValueOf(v)
		if rv.Kind() == reflect.Pointer {
			if rv.IsNil() {
				return nil
			}
			return rv.Elem().Interface()
		}
		return v
	}
}

// buildDorisMultiRowInsertSQL constructs a batch `INSERT INTO <tableRef> (<cols...>) VALUES ...`
// statement, backtick-quoting reserved keywords like `system` and expanding DorisStringArray / []string
// into Doris `[?, ?]` / `[]` array literals.
func buildDorisMultiRowInsertSQL(tableRef string, cols []string, rows [][]any) (string, []any) {
	if len(rows) == 0 || len(cols) == 0 {
		return "", nil
	}
	quotedCols := formatDorisIdentList(cols)
	tuples := make([]string, 0, len(rows))
	args := make([]any, 0, len(rows)*len(cols))

	for _, row := range rows {
		ph := make([]string, len(cols))
		for i := range cols {
			var val any
			if i < len(row) {
				val = row[i]
			}
			switch arr := val.(type) {
			case dorisschema.DorisStringArray:
				expr, aArgs := buildDorisArrayLiteral([]string(arr))
				ph[i] = expr
				args = append(args, aArgs...)
			case []string:
				expr, aArgs := buildDorisArrayLiteral(arr)
				ph[i] = expr
				args = append(args, aArgs...)
			default:
				ph[i] = "?"
				args = append(args, normalizeSQLArg(val))
			}
		}
		tuples = append(tuples, "("+strings.Join(ph, ", ")+")")
	}

	stmt := fmt.Sprintf("INSERT INTO %s (%s) VALUES %s", tableRef, quotedCols, strings.Join(tuples, ", "))
	return stmt, args
}
