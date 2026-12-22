package server

import (
	"fmt"
	"strings"
)

func applySpidxElemTransforms(colExpr string, transforms []spidxElemTransform, dialect string) string {
	expr := colExpr
	for _, tr := range transforms {
		switch tr.kind {
		case "select", "selectNumeric":
			if projSQL, _, okProj := buildElemSelectExprSQL(tr.arg1, expr, dialect); okProj {
				expr = projSQL
			}
		case "lower":
			expr = fmt.Sprintf("LOWER(%s)", expr)
		case "upper":
			expr = fmt.Sprintf("UPPER(%s)", expr)
		case "trim":
			expr = fmt.Sprintf("TRIM(%s)", expr)
		case "length":
			if dialect == "sqlite" {
				expr = fmt.Sprintf("LENGTH(%s)", expr)
			} else {
				expr = fmt.Sprintf("CHAR_LENGTH(%s)", expr)
			}
		case "toInteger":
			if dialect == "sqlite" {
				expr = fmt.Sprintf("CAST(%s AS INTEGER)", expr)
			} else {
				expr = fmt.Sprintf("CAST(%s AS BIGINT)", expr)
			}
		case "toDecimal", "toQuantity":
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("CAST(%s AS DOUBLE)", expr)
			case "sqlite":
				expr = fmt.Sprintf("CAST(%s AS REAL)", expr)
			default:
				expr = fmt.Sprintf("CAST(%s AS DOUBLE PRECISION)", expr)
			}
		case "toString":
			if dialect == "doris" {
				expr = fmt.Sprintf("CAST(%s AS STRING)", expr)
			} else {
				expr = fmt.Sprintf("CAST(%s AS TEXT)", expr)
			}
		case "toBoolean":
			if dialect == "sqlite" {
				expr = fmt.Sprintf("(LOWER(CAST(%s AS TEXT)) IN ('true', '1'))", expr)
			} else {
				expr = fmt.Sprintf("CAST(%s AS BOOLEAN)", expr)
			}
		case "precision":
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("CHAR_LENGTH(CAST(%s AS STRING))", expr)
			case "sqlite":
				expr = fmt.Sprintf("LENGTH(CAST(%s AS TEXT))", expr)
			default:
				expr = fmt.Sprintf("CHAR_LENGTH(CAST(%s AS TEXT))", expr)
			}
		case "toDate":
			if dialect == "sqlite" {
				expr = fmt.Sprintf("DATE(%s)", expr)
			} else {
				expr = fmt.Sprintf("CAST(%s AS DATE)", expr)
			}
		case "toDateTime":
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("CAST(%s AS DATETIME)", expr)
			case "sqlite":
				expr = fmt.Sprintf("DATETIME(%s)", expr)
			default:
				expr = fmt.Sprintf("CAST(%s AS TIMESTAMPTZ)", expr)
			}
		case "toTime":
			if dialect == "sqlite" {
				expr = fmt.Sprintf("TIME(%s)", expr)
			} else {
				expr = fmt.Sprintf("CAST(%s AS TIME)", expr)
			}
		case "lowBoundary", "highBoundary":
			halfStep := decimalBoundaryHalfStep(tr.arg1)
			op := "-"
			if tr.kind == "highBoundary" {
				op = "+"
			}
			if strings.HasPrefix(expr, "CAST(") && (strings.HasSuffix(expr, " AS DOUBLE)") || strings.HasSuffix(expr, " AS REAL)") || strings.HasSuffix(expr, " AS DOUBLE PRECISION)")) {
				expr = fmt.Sprintf("(%s %s %s)", expr, op, halfStep)
			} else {
				switch dialect {
				case "doris":
					expr = fmt.Sprintf("(CAST(%s AS DOUBLE) %s %s)", expr, op, halfStep)
				case "sqlite":
					expr = fmt.Sprintf("(CAST(%s AS REAL) %s %s)", expr, op, halfStep)
				default:
					expr = fmt.Sprintf("(CAST(%s AS DOUBLE PRECISION) %s %s)", expr, op, halfStep)
				}
			}
		case "comparable":
			if dialect == "doris" {
				expr = fmt.Sprintf("(%s IS NOT NULL AND CAST(%s AS STRING) <> '')", expr, expr)
			} else {
				expr = fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", expr, expr)
			}
		case "convertsToBoolean", "convertsToInteger", "convertsToDecimal", "convertsToQuantity", "convertsToString", "convertsToDate", "convertsToDateTime", "convertsToTime":
			if dialect == "doris" {
				dorisCast := "STRING"
				switch tr.kind {
				case "convertsToBoolean":
					dorisCast = "BOOLEAN"
				case "convertsToInteger":
					dorisCast = "BIGINT"
				case "convertsToDecimal", "convertsToQuantity":
					dorisCast = "DOUBLE"
				case "convertsToDate":
					dorisCast = "DATE"
				case "convertsToDateTime":
					dorisCast = "DATETIME"
				case "convertsToTime":
					dorisCast = "TIME"
				}
				expr = fmt.Sprintf("(CAST(%s AS %s) IS NOT NULL)", expr, dorisCast)
			} else {
				expr = fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", expr, expr)
			}
		case "splitChainElem", "splitChainLast", "splitChainCount", "splitChainJoin", "splitChainIsDistinct", "splitChainExists", "splitChainEmpty", "splitChainExistsCrit", "splitChainAll", "splitChainAllTrue", "splitChainAnyTrue", "splitChainAllFalse", "splitChainAnyFalse", "splitChainSubsetOf", "splitChainSupersetOf", "splitChainSum", "splitChainAvg", "splitChainMin", "splitChainMax", "splitChainAggregate":
			expr = applySplitCharsChainTransform(expr, tr, dialect)
		case "splitIsDistinct":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("(ARRAY_SIZE(ARRAY_DISTINCT(SPLIT_BY_STRING(%s, '%s'))) = ARRAY_SIZE(SPLIT_BY_STRING(%s, '%s')))", expr, escapedSep, expr, escapedSep)
			case "sqlite":
				expr = fmt.Sprintf("((SELECT COUNT(DISTINCT j.value) FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j) = (SELECT COUNT(*) FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j))", expr, escapedSep, expr, escapedSep)
			default:
				expr = fmt.Sprintf("((SELECT COUNT(DISTINCT u) FROM UNNEST(STRING_TO_ARRAY(%s, '%s')) AS u) = COALESCE(ARRAY_LENGTH(STRING_TO_ARRAY(%s, '%s'), 1), 0))", expr, escapedSep, expr, escapedSep)
			}
		case "toCharsIsDistinct":
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("(ARRAY_SIZE(ARRAY_DISTINCT(SPLIT_BY_STRING(%s, ''))) = ARRAY_SIZE(SPLIT_BY_STRING(%s, '')))", expr, expr)
			case "sqlite":
				expr = fmt.Sprintf("((SELECT COUNT(DISTINCT SUBSTR(%s, j.value, 1)) FROM json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(%s)) = LENGTH(%s))", expr, expr, expr)
			default:
				expr = fmt.Sprintf("((SELECT COUNT(DISTINCT u) FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(%s, '')) AS u) = CHAR_LENGTH(%s))", expr, expr)
			}
		case "splitDistinctCount":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_SIZE(ARRAY_DISTINCT(SPLIT_BY_STRING(%s, '%s')))", expr, escapedSep)
			case "sqlite":
				expr = fmt.Sprintf("(SELECT COUNT(DISTINCT j.value) FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j)", expr, escapedSep)
			default:
				expr = fmt.Sprintf("(SELECT COUNT(DISTINCT u) FROM UNNEST(STRING_TO_ARRAY(%s, '%s')) AS u)", expr, escapedSep)
			}
		case "toCharsDistinctCount":
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_SIZE(ARRAY_DISTINCT(SPLIT_BY_STRING(%s, '')))", expr)
			case "sqlite":
				expr = fmt.Sprintf("(SELECT COUNT(DISTINCT SUBSTR(%s, j.value, 1)) FROM json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(%s))", expr, expr)
			default:
				expr = fmt.Sprintf("(SELECT COUNT(DISTINCT u) FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(%s, '')) AS u)", expr)
			}
		case "splitTailCount":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("GREATEST(ARRAY_SIZE(SPLIT_BY_STRING(%s, '%s')) - 1, 0)", expr, escapedSep)
			case "sqlite":
				sepLen := len(tr.arg1)
				if sepLen == 0 {
					sepLen = 1
				}
				expr = fmt.Sprintf("(CASE WHEN %s IS NULL OR %s = '' THEN 0 ELSE CAST((LENGTH(%s) - LENGTH(REPLACE(%s, '%s', ''))) / %d AS INTEGER) END)", expr, expr, expr, expr, escapedSep, sepLen)
			default:
				expr = fmt.Sprintf("GREATEST(COALESCE(ARRAY_LENGTH(STRING_TO_ARRAY(%s, '%s'), 1), 0) - 1, 0)", expr, escapedSep)
			}
		case "toCharsTailCount":
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("GREATEST(CHAR_LENGTH(%s) - 1, 0)", expr)
			case "sqlite":
				expr = fmt.Sprintf("MAX(LENGTH(%s) - 1, 0)", expr)
			default:
				expr = fmt.Sprintf("GREATEST(CHAR_LENGTH(%s) - 1, 0)", expr)
			}
		case "splitDistinctJoin":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			escapedJoinSep := strings.ReplaceAll(tr.arg2, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(ARRAY_DISTINCT(SPLIT_BY_STRING(%s, '%s')), '%s')", expr, escapedSep, escapedJoinSep)
			case "sqlite":
				expr = fmt.Sprintf("(SELECT GROUP_CONCAT(sub.v, '%s') FROM (SELECT DISTINCT j.value AS v FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j) sub)", escapedJoinSep, expr, escapedSep)
			default:
				expr = fmt.Sprintf("(SELECT STRING_AGG(sub.u, '%s') FROM (SELECT DISTINCT u FROM UNNEST(STRING_TO_ARRAY(%s, '%s')) AS u) sub)", escapedJoinSep, expr, escapedSep)
			}
		case "splitSortJoin":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			escapedJoinSep := strings.ReplaceAll(tr.arg2, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(ARRAY_SORT(SPLIT_BY_STRING(%s, '%s')), '%s')", expr, escapedSep, escapedJoinSep)
			case "sqlite":
				expr = fmt.Sprintf("(SELECT GROUP_CONCAT(sub.v, '%s') FROM (SELECT j.value AS v FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j ORDER BY j.value ASC) sub)", escapedJoinSep, expr, escapedSep)
			default:
				expr = fmt.Sprintf("(SELECT STRING_AGG(u, '%s' ORDER BY u ASC) FROM UNNEST(STRING_TO_ARRAY(%s, '%s')) AS u)", escapedJoinSep, expr, escapedSep)
			}
		case "splitSortDescJoin":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			escapedJoinSep := strings.ReplaceAll(tr.arg2, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(ARRAY_REVERSE_SORT(SPLIT_BY_STRING(%s, '%s')), '%s')", expr, escapedSep, escapedJoinSep)
			case "sqlite":
				expr = fmt.Sprintf("(SELECT GROUP_CONCAT(sub.v, '%s') FROM (SELECT j.value AS v FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j ORDER BY j.value DESC) sub)", escapedJoinSep, expr, escapedSep)
			default:
				expr = fmt.Sprintf("(SELECT STRING_AGG(u, '%s' ORDER BY u DESC) FROM UNNEST(STRING_TO_ARRAY(%s, '%s')) AS u)", escapedJoinSep, expr, escapedSep)
			}
		case "splitTailJoin":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			escapedJoinSep := strings.ReplaceAll(tr.arg2, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(ARRAY_SLICE(SPLIT_BY_STRING(%s, '%s'), 2), '%s')", expr, escapedSep, escapedJoinSep)
			case "sqlite":
				expr = fmt.Sprintf("(SELECT GROUP_CONCAT(sub.v, '%s') FROM (SELECT j.value AS v FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j LIMIT -1 OFFSET 1) sub)", escapedJoinSep, expr, escapedSep)
			default:
				expr = fmt.Sprintf("ARRAY_TO_STRING((STRING_TO_ARRAY(%s, '%s'))[2:ARRAY_UPPER(STRING_TO_ARRAY(%s, '%s'), 1)], '%s')", expr, escapedSep, expr, escapedSep, escapedJoinSep)
			}
		case "toCharsDistinctJoin":
			escapedJoinSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(ARRAY_DISTINCT(SPLIT_BY_STRING(%s, '')), '%s')", expr, escapedJoinSep)
			case "sqlite":
				expr = fmt.Sprintf("(SELECT GROUP_CONCAT(sub.v, '%s') FROM (SELECT DISTINCT SUBSTR(%s, j.value, 1) AS v FROM json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(%s)) sub)", escapedJoinSep, expr, expr)
			default:
				expr = fmt.Sprintf("(SELECT STRING_AGG(sub.u, '%s') FROM (SELECT DISTINCT u FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(%s, '')) AS u) sub)", escapedJoinSep, expr)
			}
		case "toCharsSortJoin":
			escapedJoinSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(ARRAY_SORT(SPLIT_BY_STRING(%s, '')), '%s')", expr, escapedJoinSep)
			case "sqlite":
				expr = fmt.Sprintf("(SELECT GROUP_CONCAT(sub.v, '%s') FROM (SELECT SUBSTR(%s, j.value, 1) AS v FROM json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(%s) ORDER BY v ASC) sub)", escapedJoinSep, expr, expr)
			default:
				expr = fmt.Sprintf("(SELECT STRING_AGG(u, '%s' ORDER BY u ASC) FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(%s, '')) AS u)", escapedJoinSep, expr)
			}
		case "toCharsSortDescJoin":
			escapedJoinSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(ARRAY_REVERSE_SORT(SPLIT_BY_STRING(%s, '')), '%s')", expr, escapedJoinSep)
			case "sqlite":
				expr = fmt.Sprintf("(SELECT GROUP_CONCAT(sub.v, '%s') FROM (SELECT SUBSTR(%s, j.value, 1) AS v FROM json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(%s) ORDER BY v DESC) sub)", escapedJoinSep, expr, expr)
			default:
				expr = fmt.Sprintf("(SELECT STRING_AGG(u, '%s' ORDER BY u DESC) FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(%s, '')) AS u)", escapedJoinSep, expr)
			}
		case "toCharsTailJoin":
			escapedJoinSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(SPLIT_BY_STRING(SUBSTR(%s, 2), ''), '%s')", expr, escapedJoinSep)
			case "sqlite":
				if tr.arg1 != "" {
					expr = fmt.Sprintf("(SELECT GROUP_CONCAT(SUBSTR(%s, j.value, 1), '%s') FROM json_each(json_array(2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(%s))", expr, escapedJoinSep, expr)
				} else {
					expr = fmt.Sprintf("SUBSTR(%s, 2)", expr)
				}
			default:
				expr = fmt.Sprintf("ARRAY_TO_STRING(REGEXP_SPLIT_TO_ARRAY(SUBSTR(%s, 2), ''), '%s')", expr, escapedJoinSep)
			}
		case "splitIndex":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			sqlIdx := tr.int1 + 1
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("element_at(SPLIT_BY_STRING(%s, '%s'), %d)", expr, escapedSep, sqlIdx)
			case "sqlite":
				if tr.int1 == 0 {
					expr = fmt.Sprintf("SUBSTR(%s, 1, CASE WHEN INSTR(%s, '%s') > 0 THEN INSTR(%s, '%s') - 1 ELSE LENGTH(%s) END)", expr, expr, escapedSep, expr, escapedSep, expr)
				} else {
					expr = fmt.Sprintf("(SELECT j.value FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j LIMIT 1 OFFSET %d)", expr, escapedSep, tr.int1)
				}
			default:
				expr = fmt.Sprintf("SPLIT_PART(%s, '%s', %d)", expr, escapedSep, sqlIdx)
			}
		case "toCharsIndex":
			expr = fmt.Sprintf("SUBSTR(%s, %d, 1)", expr, tr.int1+1)
		case "toCharsFirst":
			expr = fmt.Sprintf("SUBSTR(%s, 1, 1)", expr)
		case "toCharsLast":
			if dialect == "postgres" {
				expr = fmt.Sprintf("RIGHT(%s, 1)", expr)
			} else {
				expr = fmt.Sprintf("SUBSTR(%s, -1, 1)", expr)
			}
		case "toCharsCount":
			if dialect == "sqlite" {
				expr = fmt.Sprintf("LENGTH(%s)", expr)
			} else {
				expr = fmt.Sprintf("CHAR_LENGTH(%s)", expr)
			}
		case "toCharsJoin":
			escapedJoinSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(SPLIT_BY_STRING(%s, ''), '%s')", expr, escapedJoinSep)
			case "sqlite":
				if tr.arg1 != "" {
					expr = fmt.Sprintf("(SELECT GROUP_CONCAT(SUBSTR(%s, j.value, 1), '%s') FROM json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(%s))", expr, escapedJoinSep, expr)
				}
			default:
				expr = fmt.Sprintf("ARRAY_TO_STRING(REGEXP_SPLIT_TO_ARRAY(%s, ''), '%s')", expr, escapedJoinSep)
			}
		case "splitFirst":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("element_at(SPLIT_BY_STRING(%s, '%s'), 1)", expr, escapedSep)
			case "sqlite":
				expr = fmt.Sprintf("SUBSTR(%s, 1, CASE WHEN INSTR(%s, '%s') > 0 THEN INSTR(%s, '%s') - 1 ELSE LENGTH(%s) END)", expr, expr, escapedSep, expr, escapedSep, expr)
			default:
				expr = fmt.Sprintf("SPLIT_PART(%s, '%s', 1)", expr, escapedSep)
			}
		case "splitLast":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("element_at(SPLIT_BY_STRING(%s, '%s'), -1)", expr, escapedSep)
			case "sqlite":
				expr = fmt.Sprintf("SUBSTR(%s, LENGTH(RTRIM(%s, REPLACE(%s, '%s', ''))) + 1)", expr, expr, expr, escapedSep)
			default:
				expr = fmt.Sprintf("(STRING_TO_ARRAY(%s, '%s'))[ARRAY_UPPER(STRING_TO_ARRAY(%s, '%s'), 1)]", expr, escapedSep, expr, escapedSep)
			}
		case "splitCount":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_SIZE(SPLIT_BY_STRING(%s, '%s'))", expr, escapedSep)
			case "sqlite":
				sepLen := len(tr.arg1)
				if sepLen == 0 {
					sepLen = 1
				}
				expr = fmt.Sprintf("(CASE WHEN %s IS NULL OR %s = '' THEN 0 ELSE CAST((LENGTH(%s) - LENGTH(REPLACE(%s, '%s', ''))) / %d + 1 AS INTEGER) END)", expr, expr, expr, expr, escapedSep, sepLen)
			default:
				expr = fmt.Sprintf("COALESCE(ARRAY_LENGTH(STRING_TO_ARRAY(%s, '%s'), 1), 0)", expr, escapedSep)
			}
		case "splitJoin":
			escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
			escapedJoinSep := strings.ReplaceAll(tr.arg2, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("ARRAY_JOIN(SPLIT_BY_STRING(%s, '%s'), '%s')", expr, escapedSep, escapedJoinSep)
			case "sqlite":
				expr = fmt.Sprintf("REPLACE(%s, '%s', '%s')", expr, escapedSep, escapedJoinSep)
			default:
				expr = fmt.Sprintf("ARRAY_TO_STRING(STRING_TO_ARRAY(%s, '%s'), '%s')", expr, escapedSep, escapedJoinSep)
			}
		case "indexOf":
			sub := strings.ReplaceAll(tr.arg1, "'", "''")
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("(LOCATE('%s', %s) - 1)", sub, expr)
			case "sqlite":
				expr = fmt.Sprintf("(INSTR(%s, '%s') - 1)", expr, sub)
			default:
				expr = fmt.Sprintf("(STRPOS(%s, '%s') - 1)", expr, sub)
			}
		case "replaceMatches":
			pat := strings.ReplaceAll(tr.arg1, "'", "''")
			sub := strings.ReplaceAll(tr.arg2, "'", "''")
			if dialect == "sqlite" || dialect == "doris" {
				expr = fmt.Sprintf("REGEXP_REPLACE(%s, '%s', '%s')", expr, pat, sub)
			} else {
				expr = fmt.Sprintf("REGEXP_REPLACE(%s, '%s', '%s', 'g')", expr, pat, sub)
			}
		case "replace":
			pat := strings.ReplaceAll(tr.arg1, "'", "''")
			sub := strings.ReplaceAll(tr.arg2, "'", "''")
			expr = fmt.Sprintf("REPLACE(%s, '%s', '%s')", expr, pat, sub)
		case "substring":
			sqlStart := tr.int1 + 1
			if tr.hasInt2 {
				expr = fmt.Sprintf("SUBSTR(%s, %d, %d)", expr, sqlStart, tr.int2)
			} else {
				expr = fmt.Sprintf("SUBSTR(%s, %d)", expr, sqlStart)
			}
		case "abs":
			expr = fmt.Sprintf("ABS(%s)", expr)
		case "ceiling":
			expr = fmt.Sprintf("CEIL(%s)", expr)
		case "floor":
			expr = fmt.Sprintf("FLOOR(%s)", expr)
		case "truncate":
			switch dialect {
			case "doris":
				expr = fmt.Sprintf("TRUNCATE(%s, 0)", expr)
			case "sqlite":
				expr = fmt.Sprintf("CAST(%s AS INTEGER)", expr)
			default:
				expr = fmt.Sprintf("TRUNC(%s)", expr)
			}
		case "round":
			if tr.hasInt2 {
				expr = fmt.Sprintf("ROUND(%s, %d)", expr, tr.int1)
			} else {
				expr = fmt.Sprintf("ROUND(%s)", expr)
			}
		case "sqrt":
			expr = fmt.Sprintf("SQRT(%s)", expr)
		case "exp":
			expr = fmt.Sprintf("EXP(%s)", expr)
		case "ln":
			expr = fmt.Sprintf("LN(%s)", expr)
		case "log":
			expr = fmt.Sprintf("LOG(%s, %s)", tr.arg1, expr)
		case "power":
			if dialect == "sqlite" || dialect == "doris" {
				expr = fmt.Sprintf("POW(%s, %s)", expr, tr.arg1)
			} else {
				expr = fmt.Sprintf("POWER(%s, %s)", expr, tr.arg1)
			}
		case "encode":
			if tr.arg1 == "hex" {
				if dialect == "sqlite" || dialect == "doris" {
					expr = fmt.Sprintf("HEX(%s)", expr)
				} else {
					expr = fmt.Sprintf("ENCODE(CAST(%s AS BYTEA), 'hex')", expr)
				}
			} else {
				switch dialect {
				case "doris":
					expr = fmt.Sprintf("TO_BASE64(%s)", expr)
				case "sqlite":
					expr = fmt.Sprintf("HEX(%s)", expr)
				default:
					expr = fmt.Sprintf("ENCODE(CAST(%s AS BYTEA), 'base64')", expr)
				}
			}
		case "decode":
			if tr.arg1 == "hex" {
				switch dialect {
				case "doris":
					expr = fmt.Sprintf("UNHEX(%s)", expr)
				case "sqlite":
					expr = fmt.Sprintf("CAST(UNHEX(%s) AS TEXT)", expr)
				default:
					expr = fmt.Sprintf("CONVERT_FROM(DECODE(%s, 'hex'), 'UTF8')", expr)
				}
			} else {
				switch dialect {
				case "doris":
					expr = fmt.Sprintf("FROM_BASE64(%s)", expr)
				case "sqlite":
					expr = fmt.Sprintf("CAST(UNHEX(%s) AS TEXT)", expr)
				default:
					expr = fmt.Sprintf("CONVERT_FROM(DECODE(%s, 'base64'), 'UTF8')", expr)
				}
			}
		case "escape":
			if tr.arg1 == "json" {
				expr = fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\', '\\\\\\\\'), '\"', '\\\\\"')", expr)
			} else {
				expr = fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&', '&amp;'), '<', '&lt;'), '>', '&gt;')", expr)
			}
		case "unescape":
			if tr.arg1 == "json" {
				expr = fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\\"', '\"'), '\\\\\\\\', '\\\\')", expr)
			} else {
				expr = fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&gt;', '>'), '&lt;', '<'), '&amp;', '&')", expr)
			}
		}
	}
	return expr
}

func splitTrailingElemMethodChain(expr string) (string, []spidxElemTransform, bool) {
	s := strings.TrimSpace(expr)
	if len(s) < 4 || s[0] != '(' {
		return "", nil, false
	}
	closeIdx := findMatchingCloseParen(s, 0)
	if closeIdx <= 1 || closeIdx >= len(s)-1 || s[closeIdx+1] != '.' {
		return "", nil, false
	}
	mods := parseSpidxCollectionModifiers("x" + s[closeIdx+1:])
	if mods.basePath != "x" || len(mods.elemTransforms) == 0 {
		return "", nil, false
	}
	return strings.TrimSpace(s[1:closeIdx]), mods.elemTransforms, true
}
