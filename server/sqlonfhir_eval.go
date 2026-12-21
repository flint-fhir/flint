package server

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
)

func quoteFHIRPathStringConst(s string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), "'", `\'`) + "'"
}

func (c sqlOnFHIRConstant) fhirPathLiteral() (string, bool) {
	switch {
	case c.ValueString != nil:
		return quoteFHIRPathStringConst(*c.ValueString), true
	case c.ValueCode != nil:
		return quoteFHIRPathStringConst(*c.ValueCode), true
	case c.ValueBase64Binary != nil:
		return quoteFHIRPathStringConst(*c.ValueBase64Binary), true
	case c.ValueCanonical != nil:
		return quoteFHIRPathStringConst(*c.ValueCanonical), true
	case c.ValueID != nil:
		return quoteFHIRPathStringConst(*c.ValueID), true
	case c.ValueOID != nil:
		return quoteFHIRPathStringConst(*c.ValueOID), true
	case c.ValueURI != nil:
		return quoteFHIRPathStringConst(*c.ValueURI), true
	case c.ValueURL != nil:
		return quoteFHIRPathStringConst(*c.ValueURL), true
	case c.ValueUUID != nil:
		return quoteFHIRPathStringConst(*c.ValueUUID), true
	case c.ValueDate != nil:
		d := strings.TrimPrefix(strings.TrimSpace(*c.ValueDate), "@")
		return "@" + d, true
	case c.ValueDateTime != nil:
		dt := strings.TrimPrefix(strings.TrimSpace(*c.ValueDateTime), "@")
		if !strings.Contains(dt, "T") {
			dt += "T"
		}
		return "@" + dt, true
	case c.ValueInstant != nil:
		inst := strings.TrimPrefix(strings.TrimSpace(*c.ValueInstant), "@")
		return "@" + inst, true
	case c.ValueTime != nil:
		tm := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(*c.ValueTime), "@"), "T")
		return "@T" + tm, true
	case c.ValueInteger != nil:
		return strconv.Itoa(*c.ValueInteger), true
	case c.ValuePositiveInt != nil:
		return strconv.Itoa(*c.ValuePositiveInt), true
	case c.ValueUnsignedInt != nil:
		return strconv.Itoa(*c.ValueUnsignedInt), true
	case c.ValueInteger64 != nil:
		switch v := c.ValueInteger64.(type) {
		case string:
			if strings.TrimSpace(v) != "" {
				return strings.TrimSpace(v), true
			}
		case float64:
			return strconv.FormatInt(int64(v), 10), true
		case int64:
			return strconv.FormatInt(v, 10), true
		case int:
			return strconv.Itoa(v), true
		case json.Number:
			return v.String(), true
		}
	case c.ValueDecimal != nil:
		s := strconv.FormatFloat(*c.ValueDecimal, 'f', -1, 64)
		if !strings.Contains(s, ".") {
			s += ".0"
		}
		return s, true
	case c.ValueBoolean != nil:
		if *c.ValueBoolean {
			return "true", true
		}
		return "false", true
	}
	return "", false
}

func (c sqlOnFHIRConstant) sqlLiteral() (string, bool) {
	switch {
	case c.ValueDate != nil:
		return quoteFHIRPathStringConst(*c.ValueDate), true
	case c.ValueDateTime != nil:
		return quoteFHIRPathStringConst(*c.ValueDateTime), true
	case c.ValueInstant != nil:
		return quoteFHIRPathStringConst(*c.ValueInstant), true
	case c.ValueTime != nil:
		return quoteFHIRPathStringConst(*c.ValueTime), true
	default:
		return c.fhirPathLiteral()
	}
}

func buildViewConstantReplacements(constants []sqlOnFHIRConstant) map[string]string {
	out := map[string]string{
		"%ucum":  "'http://unitsofmeasure.org'",
		"%sct":   "'http://snomed.info/sct'",
		"%loinc": "'http://loinc.org'",
	}
	for _, c := range constants {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		if lit, ok := c.fhirPathLiteral(); ok && lit != "" {
			out["%"+name] = lit
		}
	}
	return out
}

func buildViewSQLConstantReplacements(constants []sqlOnFHIRConstant) map[string]string {
	out := map[string]string{
		"%ucum":  "'http://unitsofmeasure.org'",
		"%sct":   "'http://snomed.info/sct'",
		"%loinc": "'http://loinc.org'",
	}
	for _, c := range constants {
		name := strings.TrimSpace(c.Name)
		if name == "" {
			continue
		}
		if lit, ok := c.sqlLiteral(); ok && lit != "" {
			out["%"+name] = lit
		}
	}
	return out
}

func substituteViewConstants(expr string, constMap map[string]string) string {
	if len(constMap) == 0 || !strings.Contains(expr, "%") {
		return expr
	}
	var b strings.Builder
	b.Grow(len(expr) + 16)
	inQuote := byte(0)
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if inQuote != 0 {
			b.WriteByte(ch)
			if ch == inQuote && !isEscapedAt(expr, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			b.WriteByte(ch)
			continue
		}
		if ch == '%' && i+1 < len(expr) {
			if expr[i+1] == '`' {
				end := i + 2
				for end < len(expr) && expr[end] != '`' {
					end++
				}
				if end < len(expr) {
					name := expr[i+2 : end]
					if rep, ok := constMap["%"+name]; ok {
						b.WriteString(rep)
						i = end
						continue
					}
				}
			} else {
				c1 := expr[i+1]
				if (c1 >= 'a' && c1 <= 'z') || (c1 >= 'A' && c1 <= 'Z') || c1 == '_' {
					end := i + 2
					for end < len(expr) {
						ce := expr[end]
						if (ce >= 'a' && ce <= 'z') || (ce >= 'A' && ce <= 'Z') || (ce >= '0' && ce <= '9') || ce == '_' {
							end++
						} else {
							break
						}
					}
					key := expr[i:end]
					if rep, ok := constMap[key]; ok {
						b.WriteString(rep)
						i = end - 1
						continue
					}
				}
			}
		}
		b.WriteByte(ch)
	}
	return b.String()
}

func evaluateViewDefinitionOnResource(root map[string]any, vd sqlOnFHIRViewDefinition, constMap map[string]string) ([]map[string]any, error) {
	ctx := fhirPathContext{
		root:     root,
		thisItem: root,
		index:    0,
		total:    1,
		rowIndex: 0,
	}
	for _, w := range vd.Where {
		path := substituteViewConstants(strings.TrimSpace(w.Path), constMap)
		if path == "" {
			continue
		}
		vals := evalFHIRPathExpr([]any{root}, ctx, path)
		b, err := strictWhereBool(vals)
		if err != nil {
			return nil, err
		}
		if !b {
			return nil, nil
		}
	}
	return evaluateSelectList(root, root, vd.Select, constMap, 0)
}

func evaluateSelectList(root map[string]any, focus any, selects []sqlOnFHIRSelect, constMap map[string]string, enclosingRowIdx int) ([]map[string]any, error) {
	acc := []map[string]any{{}}
	for _, sel := range selects {
		selRows, err := evaluateSingleSelect(root, focus, sel, constMap, enclosingRowIdx)
		if err != nil {
			return nil, err
		}
		if len(selRows) == 0 {
			return nil, nil
		}
		acc = cartesianMergeRows(acc, selRows)
	}
	return acc, nil
}

type viewFocusEntry struct {
	item   any
	rowIdx int
}

func evalRepeatDirectiveItems(root map[string]any, startFocus any, repeatPaths []string, constMap map[string]string, enclosingRowIdx int) []any {
	var out []any
	var dfs func(node any, depth int)
	dfs = func(node any, depth int) {
		if node == nil || depth > 64 {
			return
		}
		for _, rawRP := range repeatPaths {
			rp := substituteViewConstants(strings.TrimSpace(rawRP), constMap)
			if rp == "" {
				continue
			}
			var children []any
			if stripped, isRoot := stripRootResourceEnvPrefix(rp); isRoot {
				children = evalFHIRPathExpr([]any{root}, fhirPathContext{root: root, thisItem: root, index: 0, total: 1, rowIndex: enclosingRowIdx}, stripped)
			} else {
				children = evalFHIRPathExpr([]any{node}, fhirPathContext{root: root, thisItem: node, index: 0, total: 1, rowIndex: enclosingRowIdx}, rp)
			}
			for _, ch := range children {
				if ch == nil {
					continue
				}
				out = append(out, ch)
				dfs(ch, depth+1)
			}
		}
	}
	dfs(startFocus, 0)
	return out
}

func unwrapViewColumnSlice(items []any) []any {
	if len(items) == 0 {
		return nil
	}
	out := make([]any, 0, len(items))
	for _, it := range items {
		if tv, ok := it.(fhirTypedValue); ok && tv.fhirType == "System.Quantity" {
			if m, okM := tv.val.(map[string]any); okM {
				if v, exists := m["value"]; exists && v != nil {
					out = append(out, v)
					continue
				}
			}
		}
		u := unwrapFHIRTyped(it)
		if u != nil {
			out = append(out, u)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func evaluateSingleSelect(root map[string]any, focus any, sel sqlOnFHIRSelect, constMap map[string]string, enclosingRowIdx int) ([]map[string]any, error) {
	var entries []viewFocusEntry
	isForEachOrNull := false

	switch {
	case strings.TrimSpace(sel.ForEach) != "":
		expr := substituteViewConstants(strings.TrimSpace(sel.ForEach), constMap)
		var focusItems []any
		if stripped, isRootFE := stripRootResourceEnvPrefix(expr); isRootFE {
			focusItems = evalFHIRPathExpr([]any{root}, fhirPathContext{root: root, thisItem: root, index: 0, total: 1, rowIndex: enclosingRowIdx}, stripped)
		} else {
			focusItems = evalFHIRPathExpr([]any{focus}, fhirPathContext{root: root, thisItem: focus, index: 0, total: 1, rowIndex: enclosingRowIdx}, expr)
		}
		if len(focusItems) == 0 {
			return nil, nil
		}
		entries = make([]viewFocusEntry, len(focusItems))
		for i, it := range focusItems {
			entries[i] = viewFocusEntry{item: it, rowIdx: i}
		}
	case strings.TrimSpace(sel.ForEachOrNull) != "":
		isForEachOrNull = true
		expr := substituteViewConstants(strings.TrimSpace(sel.ForEachOrNull), constMap)
		var focusItems []any
		if stripped, isRootFE := stripRootResourceEnvPrefix(expr); isRootFE {
			focusItems = evalFHIRPathExpr([]any{root}, fhirPathContext{root: root, thisItem: root, index: 0, total: 1, rowIndex: enclosingRowIdx}, stripped)
		} else {
			focusItems = evalFHIRPathExpr([]any{focus}, fhirPathContext{root: root, thisItem: focus, index: 0, total: 1, rowIndex: enclosingRowIdx}, expr)
		}
		if len(focusItems) == 0 {
			entries = []viewFocusEntry{{item: nil, rowIdx: 0}}
		} else {
			entries = make([]viewFocusEntry, len(focusItems))
			for i, it := range focusItems {
				entries[i] = viewFocusEntry{item: it, rowIdx: i}
			}
		}
	case len(sel.Repeat) > 0:
		focusItems := evalRepeatDirectiveItems(root, focus, sel.Repeat, constMap, enclosingRowIdx)
		if len(focusItems) == 0 {
			return nil, nil
		}
		entries = make([]viewFocusEntry, len(focusItems))
		for i, it := range focusItems {
			entries[i] = viewFocusEntry{item: it, rowIdx: i}
		}
	default:
		entries = []viewFocusEntry{{item: focus, rowIdx: enclosingRowIdx}}
	}

	if len(sel.Where) > 0 {
		var filtered []viewFocusEntry
		for _, entry := range entries {
			if entry.item == nil && isForEachOrNull {
				continue
			}
			keep := true
			for _, w := range sel.Where {
				wPath := substituteViewConstants(strings.TrimSpace(w.Path), constMap)
				if wPath == "" {
					continue
				}
				vals := evalFHIRPathExpr([]any{entry.item}, fhirPathContext{root: root, thisItem: entry.item, index: 0, total: 1, rowIndex: entry.rowIdx}, wPath)
				b, err := strictWhereBool(vals)
				if err != nil {
					return nil, err
				}
				if !b {
					keep = false
					break
				}
			}
			if keep {
				filtered = append(filtered, entry)
			}
		}
		if len(filtered) == 0 {
			if isForEachOrNull {
				entries = []viewFocusEntry{{item: nil, rowIdx: 0}}
			} else {
				return nil, nil
			}
		} else {
			entries = filtered
		}
	}

	var out []map[string]any
	for _, entry := range entries {
		item := entry.item
		curRowIdx := entry.rowIdx
		itemRows := []map[string]any{{}}

		if len(sel.Column) > 0 {
			colRow := make(map[string]any, len(sel.Column))
			for _, col := range sel.Column {
				expr := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
				if item == nil && isForEachOrNull {
					if isRootScopedColumnPath(expr) || expr == "%rowIndex" {
						vals := unwrapViewColumnSlice(evalFHIRPathExpr([]any{root}, fhirPathContext{root: root, thisItem: root, index: 0, total: 1, rowIndex: curRowIdx}, expr))
						if len(vals) > 0 {
							colRow[col.Name] = vals[0]
						} else {
							colRow[col.Name] = nil
						}
						continue
					}
					lowerExpr := strings.ToLower(stripOuterParens(expr))
					if strings.HasPrefix(lowerExpr, "coalesce(") || strings.HasPrefix(lowerExpr, "iif(") {
						vals := unwrapViewColumnSlice(evalFHIRPathExpr(nil, fhirPathContext{root: root, thisItem: nil, index: 0, total: 0, rowIndex: curRowIdx}, expr))
						if len(vals) > 0 {
							colRow[col.Name] = vals[0]
						} else {
							colRow[col.Name] = nil
						}
						continue
					}
					if col.Collection {
						colRow[col.Name] = []any{}
					} else {
						colRow[col.Name] = nil
					}
					continue
				}
				vals := unwrapViewColumnSlice(evalFHIRPathExpr([]any{item}, fhirPathContext{root: root, thisItem: item, index: 0, total: 1, rowIndex: curRowIdx}, expr))
				if len(vals) == 0 && expr == "id" && root != nil {
					vals = unwrapViewColumnSlice(evalFHIRPathExpr([]any{root}, fhirPathContext{root: root, thisItem: root, index: 0, total: 1, rowIndex: curRowIdx}, expr))
				}
				if col.Collection {
					if vals == nil {
						vals = []any{}
					}
					colRow[col.Name] = vals
				} else {
					if len(vals) > 1 {
						return nil, fmt.Errorf("column %q evaluated to %d values for single-valued column (set collection: true to allow multiple values)", col.Name, len(vals))
					}
					if len(vals) == 1 {
						colRow[col.Name] = vals[0]
					} else {
						colRow[col.Name] = nil
					}
				}
			}
			itemRows = []map[string]any{colRow}
		}

		if len(sel.Select) > 0 {
			if item == nil && isForEachOrNull {
				nestedCols := collectViewDefinitionColumns(sel.Select)
				nullNested := make(map[string]any, len(nestedCols))
				for _, nc := range nestedCols {
					if nc.Collection {
						nullNested[nc.Name] = []any{}
					} else {
						nullNested[nc.Name] = nil
					}
				}
				itemRows = cartesianMergeRows(itemRows, []map[string]any{nullNested})
			} else {
				nestedRows, err := evaluateSelectList(root, item, sel.Select, constMap, curRowIdx)
				if err != nil {
					return nil, err
				}
				if len(nestedRows) == 0 {
					continue
				}
				itemRows = cartesianMergeRows(itemRows, nestedRows)
			}
		}

		if len(sel.UnionAll) > 0 {
			var unionRows []map[string]any
			if item == nil && isForEachOrNull {
				uCols := collectViewDefinitionColumns(sel.UnionAll)
				nullUnion := make(map[string]any, len(uCols))
				for _, uc := range uCols {
					if uc.Collection {
						nullUnion[uc.Name] = []any{}
					} else {
						nullUnion[uc.Name] = nil
					}
				}
				unionRows = []map[string]any{nullUnion}
			} else {
				for _, branch := range sel.UnionAll {
					branchRows, err := evaluateSingleSelect(root, item, branch, constMap, curRowIdx)
					if err != nil {
						return nil, err
					}
					unionRows = append(unionRows, branchRows...)
				}
			}
			if len(unionRows) == 0 {
				continue
			}
			itemRows = cartesianMergeRows(itemRows, unionRows)
		}

		out = append(out, itemRows...)
	}
	return out, nil
}

func cartesianMergeRows(left, right []map[string]any) []map[string]any {
	if len(left) == 0 || len(right) == 0 {
		return nil
	}
	merged := make([]map[string]any, 0, len(left)*len(right))
	for _, l := range left {
		for _, r := range right {
			m := make(map[string]any, len(l)+len(r))
			for k, v := range l {
				m[k] = v
			}
			for k, v := range r {
				m[k] = v
			}
			merged = append(merged, m)
		}
	}
	return merged
}

func marshalOrderedViewRow(row map[string]any, columns []sqlOnFHIRColumn) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, c := range columns {
		if i > 0 {
			buf.WriteByte(',')
		}
		keyBytes, _ := json.Marshal(c.Name)
		buf.Write(keyBytes)
		buf.WriteByte(':')
		val, exists := row[c.Name]
		if !exists {
			val = nil
		}
		valBytes, err := json.Marshal(val)
		if err != nil {
			buf.WriteString("null")
		} else {
			buf.Write(valBytes)
		}
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func formatCSVCellValue(v any) string {
	if v == nil {
		return ""
	}
	switch val := v.(type) {
	case string:
		return val
	case bool:
		if val {
			return "true"
		}
		return "false"
	case int:
		return strconv.Itoa(val)
	case int64:
		return strconv.FormatInt(val, 10)
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64)
	case []any:
		b, _ := json.Marshal(val)
		return string(b)
	default:
		b, _ := json.Marshal(val)
		return string(b)
	}
}
