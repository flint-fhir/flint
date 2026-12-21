package server

import (
	"fmt"
	"strings"
)

var knownSQLOnFHIREnvVars = map[string]bool{
	"resource":     true,
	"rootResource": true,
	"context":      true,
	"rowIndex":     true,
	"ucum":         true,
	"sct":          true,
	"loinc":        true,
}

func validateViewFHIRPathExpr(rawExpr string, constMap map[string]string) error {
	s := strings.TrimSpace(rawExpr)
	if s == "" {
		return fmt.Errorf("FHIRPath expression cannot be empty")
	}
	inQuote := byte(0)
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if inQuote != 0 {
			if ch == inQuote && !isEscapedAt(s, i) {
				inQuote = 0
			}
			continue
		}
		if ch == '\'' || ch == '"' || ch == '`' {
			inQuote = ch
			continue
		}
		if ch == '%' {
			if i+1 >= len(s) {
				return fmt.Errorf("invalid trailing '%%' in FHIRPath expression %q", rawExpr)
			}
			if s[i+1] == '`' {
				end := i + 2
				for end < len(s) && s[end] != '`' {
					end++
				}
				if end >= len(s) {
					return fmt.Errorf("unterminated delimited environment variable in %q", rawExpr)
				}
				name := s[i+2 : end]
				if constMap["%"+name] == "" && !knownSQLOnFHIREnvVars[name] && !strings.HasPrefix(name, "vs-") && !strings.HasPrefix(name, "ext-") {
					return fmt.Errorf("undefined ViewDefinition constant %%%s", name)
				}
				i = end
				continue
			}
			c1 := s[i+1]
			isIdentStart := (c1 >= 'a' && c1 <= 'z') || (c1 >= 'A' && c1 <= 'Z') || c1 == '_'
			if !isIdentStart {
				return fmt.Errorf("invalid environment variable syntax in %q", rawExpr)
			}
			end := i + 2
			for end < len(s) {
				ce := s[end]
				if (ce >= 'a' && ce <= 'z') || (ce >= 'A' && ce <= 'Z') || (ce >= '0' && ce <= '9') || ce == '_' {
					end++
				} else {
					break
				}
			}
			name := s[i+1 : end]
			// Check hyphenated %vs-* / %ext-* as well
			extEnd := end
			if (name == "vs" || name == "ext") && extEnd < len(s) && s[extEnd] == '-' {
				for extEnd < len(s) {
					ce := s[extEnd]
					if (ce >= 'a' && ce <= 'z') || (ce >= 'A' && ce <= 'Z') || (ce >= '0' && ce <= '9') || ce == '_' || ce == '-' {
						extEnd++
					} else {
						break
					}
				}
				i = extEnd - 1
				continue
			}
			if constMap["%"+name] == "" && !knownSQLOnFHIREnvVars[name] {
				return fmt.Errorf("undefined ViewDefinition constant %%%s", name)
			}
			i = end - 1
		}
	}
	sub := substituteViewConstants(s, constMap)
	if _, err := validateAndCleanFHIRPath(sub); err != nil {
		return err
	}
	return nil
}

func validateViewDefinition(vd sqlOnFHIRViewDefinition) error {
	if strings.TrimSpace(vd.Resource) == "" {
		return fmt.Errorf("ViewDefinition.resource is required")
	}
	if len(vd.Select) == 0 {
		return fmt.Errorf("ViewDefinition.select must contain at least one select clause")
	}
	seenConst := make(map[string]bool, len(vd.Constant))
	for _, c := range vd.Constant {
		cName := strings.TrimSpace(c.Name)
		if cName == "" {
			return fmt.Errorf("ViewDefinition.constant.name is required")
		}
		if seenConst[cName] {
			return fmt.Errorf("duplicate ViewDefinition.constant.name %q", cName)
		}
		seenConst[cName] = true
		if _, ok := c.fhirPathLiteral(); !ok {
			return fmt.Errorf("ViewDefinition.constant %q must define a value[x]", cName)
		}
	}
	constMap := buildViewConstantReplacements(vd.Constant)
	for _, w := range vd.Where {
		if err := validateViewFHIRPathExpr(w.Path, constMap); err != nil {
			return fmt.Errorf("invalid ViewDefinition.where: %w", err)
		}
	}
	cols, err := validateViewSelectSlice(vd.Select, constMap)
	if err != nil {
		return err
	}
	if len(cols) == 0 {
		return fmt.Errorf("ViewDefinition must declare at least one column")
	}
	return nil
}

func validateViewSelectSlice(sels []sqlOnFHIRSelect, constMap map[string]string) ([]string, error) {
	var allCols []string
	seen := make(map[string]bool)
	for _, sel := range sels {
		sCols, err := validateViewSingleSelect(sel, constMap)
		if err != nil {
			return nil, err
		}
		for _, c := range sCols {
			if seen[c] {
				return nil, fmt.Errorf("duplicate ViewDefinition column name %q", c)
			}
			seen[c] = true
			allCols = append(allCols, c)
		}
	}
	return allCols, nil
}

func validateViewSingleSelect(sel sqlOnFHIRSelect, constMap map[string]string) ([]string, error) {
	iterCount := 0
	if strings.TrimSpace(sel.ForEach) != "" {
		iterCount++
		if err := validateViewFHIRPathExpr(sel.ForEach, constMap); err != nil {
			return nil, fmt.Errorf("invalid select.forEach: %w", err)
		}
	}
	if strings.TrimSpace(sel.ForEachOrNull) != "" {
		iterCount++
		if err := validateViewFHIRPathExpr(sel.ForEachOrNull, constMap); err != nil {
			return nil, fmt.Errorf("invalid select.forEachOrNull: %w", err)
		}
	}
	if sel.Repeat != nil {
		iterCount++
		if len(sel.Repeat) == 0 {
			return nil, fmt.Errorf("select.repeat must contain at least one FHIRPath expression")
		}
		for _, rp := range sel.Repeat {
			if err := validateViewFHIRPathExpr(rp, constMap); err != nil {
				return nil, fmt.Errorf("invalid select.repeat path: %w", err)
			}
		}
	}
	if iterCount > 1 {
		return nil, fmt.Errorf("select clause may specify at most one of forEach, forEachOrNull, or repeat")
	}
	for _, w := range sel.Where {
		if err := validateViewFHIRPathExpr(w.Path, constMap); err != nil {
			return nil, fmt.Errorf("invalid select.where: %w", err)
		}
	}
	if len(sel.Column) == 0 && len(sel.Select) == 0 && len(sel.UnionAll) == 0 {
		return nil, fmt.Errorf("select clause must contain at least one of column, select, or unionAll")
	}

	var cols []string
	seen := make(map[string]bool)
	for _, c := range sel.Column {
		if strings.TrimSpace(c.Name) == "" {
			return nil, fmt.Errorf("ViewDefinition column name is required")
		}
		if strings.TrimSpace(c.Path) == "" {
			return nil, fmt.Errorf("ViewDefinition column %q path is required", c.Name)
		}
		if err := validateViewFHIRPathExpr(c.Path, constMap); err != nil {
			return nil, fmt.Errorf("invalid column %q path: %w", c.Name, err)
		}
		if seen[c.Name] {
			return nil, fmt.Errorf("duplicate ViewDefinition column name %q", c.Name)
		}
		seen[c.Name] = true
		cols = append(cols, c.Name)
	}
	if len(sel.Select) > 0 {
		subCols, err := validateViewSelectSlice(sel.Select, constMap)
		if err != nil {
			return nil, err
		}
		for _, sc := range subCols {
			if seen[sc] {
				return nil, fmt.Errorf("duplicate ViewDefinition column name %q", sc)
			}
			seen[sc] = true
			cols = append(cols, sc)
		}
	}
	if len(sel.UnionAll) > 0 {
		var expected []string
		for i, branch := range sel.UnionAll {
			bCols, err := validateViewSingleSelect(branch, constMap)
			if err != nil {
				return nil, err
			}
			if i == 0 {
				expected = bCols
			} else {
				if len(bCols) != len(expected) {
					return nil, fmt.Errorf("unionAll branch %d declares %d columns, expected %d", i, len(bCols), len(expected))
				}
				for j := range expected {
					if bCols[j] != expected[j] {
						return nil, fmt.Errorf("unionAll branch %d column %d is %q, expected %q", i, j, bCols[j], expected[j])
					}
				}
			}
		}
		for _, uc := range expected {
			if seen[uc] {
				return nil, fmt.Errorf("duplicate ViewDefinition column name %q", uc)
			}
			seen[uc] = true
			cols = append(cols, uc)
		}
	}
	return cols, nil
}

func collectViewDefinitionColumns(selects []sqlOnFHIRSelect) []sqlOnFHIRColumn {
	return collectViewDefinitionColumnsWithPrefix(selects, "")
}

func collectViewDefinitionColumnsWithPrefix(selects []sqlOnFHIRSelect, initPrefix string) []sqlOnFHIRColumn {
	var out []sqlOnFHIRColumn
	seen := make(map[string]bool)
	var walk func(sels []sqlOnFHIRSelect, prefix string)
	walk = func(sels []sqlOnFHIRSelect, prefix string) {
		for _, sel := range sels {
			curPrefix := prefix
			fe := strings.TrimSpace(sel.ForEach)
			if fe == "" {
				fe = strings.TrimSpace(sel.ForEachOrNull)
			}
			if fe == "" && len(sel.Repeat) == 1 {
				fe = strings.TrimSpace(sel.Repeat[0])
			}
			if fe != "" {
				curPrefix = qualifyForEachColumnPath(prefix, fe)
			}
			for _, col := range sel.Column {
				if !seen[col.Name] {
					seen[col.Name] = true
					c := col
					c.Path = qualifyForEachColumnPath(curPrefix, c.Path)
					out = append(out, c)
				}
			}
			walk(sel.Select, curPrefix)
			walk(sel.UnionAll, curPrefix)
		}
	}
	walk(selects, initPrefix)
	return out
}

func stripRootResourceEnvPrefix(expr string) (string, bool) {
	s := strings.TrimSpace(expr)
	for _, pfx := range []string{"%resource.", "%rootResource.", "%context."} {
		if strings.HasPrefix(s, pfx) {
			return strings.TrimSpace(s[len(pfx):]), true
		}
	}
	if s == "%resource" || s == "%rootResource" || s == "%context" {
		return "$this", true
	}
	return s, false
}

func hasRootResourceEnvPrefix(expr string) bool {
	_, ok := stripRootResourceEnvPrefix(expr)
	return ok
}

func isPureRootResourceExpr(expr string) bool {
	s := strings.TrimSpace(expr)
	if !hasRootResourceEnvPrefix(s) {
		return false
	}
	if len(splitTopLevelConcatOp(s)) > 1 {
		return false
	}
	if _, _, _, hasArith := splitTopLevelArithmeticOp(s); hasArith {
		return false
	}
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "iif(") || strings.HasPrefix(lower, "coalesce(") {
		return false
	}
	return true
}

func isPureRootWhereExpr(expr string) bool {
	s := strings.TrimSpace(expr)
	if !hasRootResourceEnvPrefix(s) {
		return false
	}
	if cLHS, _, _, okComp := parseViewWhereComparison(s); okComp {
		return isPureRootResourceExpr(cLHS)
	}
	return isPureRootResourceExpr(s)
}

func qualifyForEachColumnPath(forEachPrefix, colPath string) string {
	p := strings.TrimSpace(colPath)
	prefix := strings.TrimSpace(forEachPrefix)
	if stripped, ok := stripRootResourceEnvPrefix(prefix); ok {
		prefix = stripped
	}
	if prefix == "" || p == "" {
		return p
	}
	if isPureRootResourceExpr(p) {
		return p
	}
	isNullLit := p == "{}" || strings.EqualFold(p, "null")
	isPureLiteral := (strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'") && len(splitTopLevelConcatOp(p)) <= 1) || isNullLit
	isPureConst := strings.HasPrefix(p, "%") && !strings.ContainsAny(p, " .&+-*/(")
	if isPureLiteral || isPureConst || strings.HasPrefix(p, "getResourceKey(") || p == "id" || strings.HasPrefix(p, prefix+".") || p == prefix {
		return p
	}
	if p == "$this" {
		return prefix
	}
	if strings.HasPrefix(p, "$this.") {
		return prefix + p[len("$this"):]
	}
	return prefix + "." + p
}

func isRootScopedColumnPath(rawColPath string) bool {
	p := strings.TrimSpace(rawColPath)
	if p == "" {
		return true
	}
	if isPureRootResourceExpr(p) {
		return true
	}
	isNullLit := p == "{}" || strings.EqualFold(p, "null")
	isPureLiteral := (strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'") && len(splitTopLevelConcatOp(p)) <= 1) || isNullLit
	isPureConst := strings.HasPrefix(p, "%") && !strings.ContainsAny(p, " .&+-*/(")
	return isPureLiteral || isPureConst || strings.HasPrefix(p, "getResourceKey(") || p == "id"
}

type viewForEachSpec struct {
	aliasIdx    int
	forEachPath string
	isOuter     bool
	wherePaths  []string
}

func forEachDorisAliases(aliasIdx int) (tblAlias, tokAlias string) {
	if aliasIdx <= 1 {
		return "fe_tbl", "fe_tok"
	}
	return fmt.Sprintf("fe%d_tbl", aliasIdx), fmt.Sprintf("fe%d_tok", aliasIdx)
}

func forEachSpidxAlias(aliasIdx int) string {
	if aliasIdx <= 1 {
		return "fe"
	}
	return fmt.Sprintf("fe%d", aliasIdx)
}

// extractViewForEachSpecsAndColumns extracts all forEach / forEachOrNull clauses across sibling
// and nested select blocks along with the qualified columns and their bound forEach alias index.
func extractViewForEachSpecsAndColumns(selects []sqlOnFHIRSelect) ([]viewForEachSpec, []sqlOnFHIRColumn, []string) {
	var specs []viewForEachSpec
	var cols []sqlOnFHIRColumn
	var rootWherePaths []string
	seenCols := make(map[string]bool)

	var walk func(sels []sqlOnFHIRSelect, prefix string, parentSpecIdx int, outerAcc bool)
	walk = func(sels []sqlOnFHIRSelect, prefix string, parentSpecIdx int, outerAcc bool) {
		for _, sel := range sels {
			fe := strings.TrimSpace(sel.ForEach)
			outer := false
			if fe == "" {
				fe = strings.TrimSpace(sel.ForEachOrNull)
				outer = fe != ""
			}
			curPrefix := prefix
			curSpecIdx := parentSpecIdx
			curOuter := outerAcc || outer

			if fe != "" {
				if stripped, isRootFE := stripRootResourceEnvPrefix(fe); isRootFE {
					curPrefix = stripped
					specs = append(specs, viewForEachSpec{
						aliasIdx:    len(specs) + 1,
						forEachPath: curPrefix,
						isOuter:     outer,
					})
					curSpecIdx = len(specs) - 1
				} else if parentSpecIdx >= 0 && specs[parentSpecIdx].forEachPath == prefix {
					// Relative nested forEach refines its parent forEach path (e.g. forEach: "name" -> select: [{forEach: "given"}])
					curPrefix = qualifyForEachColumnPath(prefix, fe)
					specs[parentSpecIdx].forEachPath = curPrefix
					specs[parentSpecIdx].isOuter = specs[parentSpecIdx].isOuter || outer
					curSpecIdx = parentSpecIdx
				} else {
					curPrefix = qualifyForEachColumnPath(prefix, fe)
					specs = append(specs, viewForEachSpec{
						aliasIdx:    len(specs) + 1,
						forEachPath: curPrefix,
						isOuter:     curOuter,
					})
					curSpecIdx = len(specs) - 1
				}
			}

			for _, w := range sel.Where {
				if p := strings.TrimSpace(w.Path); p != "" {
					if curSpecIdx >= 0 {
						specs[curSpecIdx].wherePaths = append(specs[curSpecIdx].wherePaths, p)
					} else {
						rootWherePaths = append(rootWherePaths, p)
					}
				}
			}

			colStartIdx := len(cols)
			for _, col := range sel.Column {
				if !seenCols[col.Name] {
					seenCols[col.Name] = true
					c := col
					rawPath := strings.TrimSpace(col.Path)
					c.Path = qualifyForEachColumnPath(curPrefix, rawPath)
					if curSpecIdx >= 0 && !isRootScopedColumnPath(rawPath) {
						c.forEachPath = specs[curSpecIdx].forEachPath
						c.forEachIdx = specs[curSpecIdx].aliasIdx
					}
					cols = append(cols, c)
				}
			}

			beforeSpecPath := ""
			if curSpecIdx >= 0 {
				beforeSpecPath = specs[curSpecIdx].forEachPath
			}
			walk(sel.Select, curPrefix, curSpecIdx, curOuter)
			if curSpecIdx >= 0 && beforeSpecPath != "" && specs[curSpecIdx].forEachPath != beforeSpecPath {
				// Parent forEach was refined by a relative child forEach (e.g. "name" -> "name.given");
				// keep parent-level columns (like "name.family") bound to the root resource table.
				for i := colStartIdx; i < len(cols); i++ {
					if cols[i].forEachIdx == specs[curSpecIdx].aliasIdx && cols[i].forEachPath == beforeSpecPath {
						if !strings.HasPrefix(cols[i].Path, specs[curSpecIdx].forEachPath+".") && cols[i].Path != specs[curSpecIdx].forEachPath {
							cols[i].forEachPath = ""
							cols[i].forEachIdx = 0
						} else {
							cols[i].forEachPath = specs[curSpecIdx].forEachPath
						}
					}
				}
			}
			walk(sel.UnionAll, curPrefix, curSpecIdx, curOuter)
		}
	}
	walk(selects, "", -1, false)
	return specs, cols, rootWherePaths
}

// extractViewForEachSpec returns the deepest qualified forEach / forEachOrNull path and whether
// outer unnesting (forEachOrNull) was requested.
func extractViewForEachSpec(selects []sqlOnFHIRSelect) (forEachPath string, isOuter bool) {
	var walk func(sels []sqlOnFHIRSelect, prefix string)
	walk = func(sels []sqlOnFHIRSelect, prefix string) {
		for _, sel := range sels {
			fe := strings.TrimSpace(sel.ForEach)
			outer := false
			if fe == "" {
				fe = strings.TrimSpace(sel.ForEachOrNull)
				outer = fe != ""
			}
			curPrefix := prefix
			if fe != "" {
				if stripped, isRootFE := stripRootResourceEnvPrefix(fe); isRootFE {
					curPrefix = stripped
				} else {
					curPrefix = qualifyForEachColumnPath(prefix, fe)
				}
				forEachPath = curPrefix
				isOuter = isOuter || outer
				if len(sel.Select) > 0 {
					walk(sel.Select, curPrefix)
				}
				return
			}
			walk(sel.Select, curPrefix)
			if forEachPath != "" {
				return
			}
		}
	}
	walk(selects, "")
	return forEachPath, isOuter
}

type viewUnionBranchSpec struct {
	columns      []sqlOnFHIRColumn
	forEachPath  string
	isOuter      bool
	wherePaths   []string
	forEachSpecs []viewForEachSpec
}

func expandUnionBranchSelectTrees(selects []sqlOnFHIRSelect) [][]sqlOnFHIRSelect {
	for i, sel := range selects {
		if len(sel.UnionAll) > 0 {
			var out [][]sqlOnFHIRSelect
			for _, u := range sel.UnionAll {
				branchSel := sel
				branchSel.UnionAll = []sqlOnFHIRSelect{u}
				cloned := make([]sqlOnFHIRSelect, len(selects))
				copy(cloned, selects)
				cloned[i] = branchSel
				out = append(out, cloned)
			}
			return out
		}
		if len(sel.Select) > 0 {
			if subBranches := expandUnionBranchSelectTrees(sel.Select); len(subBranches) > 1 {
				var out [][]sqlOnFHIRSelect
				for _, sb := range subBranches {
					branchSel := sel
					branchSel.Select = sb
					cloned := make([]sqlOnFHIRSelect, len(selects))
					copy(cloned, selects)
					cloned[i] = branchSel
					out = append(out, cloned)
				}
				return out
			}
		}
	}
	return nil
}

func extractViewUnionBranchSpecs(selects []sqlOnFHIRSelect) []viewUnionBranchSpec {
	allCols := collectViewDefinitionColumns(selects)
	branchTrees := expandUnionBranchSelectTrees(selects)
	if len(branchTrees) == 0 {
		specs, cols, rootWhere := extractViewForEachSpecsAndColumns(selects)
		fePath, feOuter := extractViewForEachSpec(selects)
		return []viewUnionBranchSpec{
			{
				columns:      cols,
				forEachPath:  fePath,
				isOuter:      feOuter,
				wherePaths:   rootWhere,
				forEachSpecs: specs,
			},
		}
	}

	out := make([]viewUnionBranchSpec, 0, len(branchTrees))
	for _, bTree := range branchTrees {
		bSpecs, bCols, bRootWhere := extractViewForEachSpecsAndColumns(bTree)
		bMap := make(map[string]sqlOnFHIRColumn, len(bCols))
		for _, c := range bCols {
			bMap[c.Name] = c
		}
		aligned := make([]sqlOnFHIRColumn, 0, len(allCols))
		for _, schemaCol := range allCols {
			if bc, ok := bMap[schemaCol.Name]; ok {
				aligned = append(aligned, bc)
			} else {
				aligned = append(aligned, sqlOnFHIRColumn{Name: schemaCol.Name, Path: "''"})
			}
		}
		fePath := ""
		feOuter := false
		if len(bSpecs) > 0 {
			fePath = bSpecs[len(bSpecs)-1].forEachPath
			feOuter = bSpecs[len(bSpecs)-1].isOuter
		}
		out = append(out, viewUnionBranchSpec{
			columns:      aligned,
			forEachPath:  fePath,
			isOuter:      feOuter,
			wherePaths:   bRootWhere,
			forEachSpecs: bSpecs,
		})
	}
	return out
}
