package server

import (
	"fmt"
	"strconv"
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

func buildElemSelectExprSQL(proj, colExpr, dialect string) (string, bool, bool) {
	p := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(proj))))
	if p == "" {
		return "", false, false
	}
	lowerP := strings.ToLower(p)
	if strings.HasPrefix(lowerP, "iif(") && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, 3) == len(p)-1 {
		args := splitTopLevelCommaArgs(p[4 : len(p)-1])
		if len(args) >= 2 && len(args) <= 3 {
			condSQL, okCond := buildElemWherePredicateSQL(args[0], colExpr, dialect, false)
			trueSQL, trueIsNum, okTrue := buildElemSelectExprSQL(args[1], colExpr, dialect)
			falseSQL := "NULL"
			falseIsNum := false
			okFalse := true
			if len(args) == 3 {
				falseSQL, falseIsNum, okFalse = buildElemSelectExprSQL(args[2], colExpr, dialect)
			}
			if okCond && okTrue && okFalse {
				return fmt.Sprintf("CASE WHEN %s THEN %s ELSE %s END", condSQL, trueSQL, falseSQL), trueIsNum || falseIsNum, true
			}
		}
	}
	if strings.HasPrefix(lowerP, "coalesce(") && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, 8) == len(p)-1 {
		args := splitTopLevelCommaArgs(p[9 : len(p)-1])
		if len(args) >= 2 {
			exprs := make([]string, 0, len(args))
			allNum := true
			for _, a := range args {
				ce, isNum, okA := buildElemSelectExprSQL(a, colExpr, dialect)
				if !okA {
					return "", false, false
				}
				if !isNum {
					allNum = false
					if !strings.HasPrefix(strings.TrimSpace(a), "'") && ce != "NULL" {
						ce = fmt.Sprintf("NULLIF(%s, '')", ce)
					}
				}
				exprs = append(exprs, ce)
			}
			return fmt.Sprintf("COALESCE(%s)", strings.Join(exprs, ", ")), allNum, true
		}
	}
	if concatParts := splitTopLevelConcatOp(p); len(concatParts) > 1 {
		exprs := make([]string, 0, len(concatParts))
		for _, cp := range concatParts {
			ce, _, ok := buildElemSelectExprSQL(cp, colExpr, dialect)
			if !ok {
				return "", false, false
			}
			if !strings.HasPrefix(strings.TrimSpace(cp), "'") {
				ce = fmt.Sprintf("COALESCE(%s, '')", ce)
			}
			exprs = append(exprs, ce)
		}
		if dialect == "doris" {
			return fmt.Sprintf("CONCAT(%s)", strings.Join(exprs, ", ")), false, true
		}
		return fmt.Sprintf("(%s)", strings.Join(exprs, " || ")), false, true
	}
	if lhsArith, opArith, rhsArith, ok := splitTopLevelArithmeticOp(p); ok {
		lSQL, _, okL := buildElemSelectExprSQL(lhsArith, colExpr, dialect)
		rSQL, _, okR := buildElemSelectExprSQL(rhsArith, colExpr, dialect)
		if !okL || !okR {
			return "", false, false
		}
		switch opArith {
		case "div":
			if dialect == "doris" {
				return fmt.Sprintf("CAST((%s / %s) AS BIGINT)", lSQL, rSQL), true, true
			}
			if dialect == "sqlite" {
				return fmt.Sprintf("CAST((%s / %s) AS INTEGER)", lSQL, rSQL), true, true
			}
			return fmt.Sprintf("CAST(TRUNC(%s / %s) AS BIGINT)", lSQL, rSQL), true, true
		case "mod":
			if dialect == "doris" {
				return fmt.Sprintf("MOD(%s, %s)", lSQL, rSQL), true, true
			}
			if dialect == "sqlite" {
				return fmt.Sprintf("(CAST(%s AS INTEGER) %% CAST(%s AS INTEGER))", lSQL, rSQL), true, true
			}
			return fmt.Sprintf("MOD(CAST(%s AS NUMERIC), CAST(%s AS NUMERIC))", lSQL, rSQL), true, true
		default:
			castType := "DOUBLE PRECISION"
			switch dialect {
			case "doris":
				castType = "DOUBLE"
			case "sqlite":
				castType = "REAL"
			}
			if _, err := strconv.ParseFloat(strings.TrimSpace(lhsArith), 64); err != nil {
				lSQL = fmt.Sprintf("CAST(%s AS %s)", lSQL, castType)
			}
			if _, err := strconv.ParseFloat(strings.TrimSpace(rhsArith), 64); err != nil {
				rSQL = fmt.Sprintf("CAST(%s AS %s)", rSQL, castType)
			}
			return fmt.Sprintf("(%s %s %s)", lSQL, opArith, rSQL), true, true
		}
	}
	if p == "{}" || strings.EqualFold(p, "null") {
		return "NULL", false, true
	}
	if strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'") {
		return p, false, true
	}
	if _, err := strconv.ParseFloat(p, 64); err == nil {
		return p, true, true
	}
	if p == "$this" {
		return colExpr, false, true
	}
	if strings.EqualFold(p, "today()") {
		if dialect == "doris" {
			return "CURRENT_DATE()", false, true
		}
		return "CURRENT_DATE", false, true
	}
	if strings.EqualFold(p, "now()") {
		if dialect == "sqlite" {
			return "CURRENT_TIMESTAMP", false, true
		}
		return "NOW()", false, true
	}
	if strings.EqualFold(p, "timeofday()") {
		if dialect == "doris" {
			return "CURTIME()", false, true
		}
		return "CURRENT_TIME", false, true
	}
	for _, fnPrefix := range []string{"today().", "now().", "timeofday()."} {
		if strings.HasPrefix(lowerP, fnPrefix) {
			fnName := p[:len(fnPrefix)-1]
			if baseSQL, _, okB := buildElemSelectExprSQL(fnName, colExpr, dialect); okB {
				mods := parseSpidxCollectionModifiers("x" + p[len(fnPrefix)-1:])
				if mods.basePath == "x" && len(mods.elemTransforms) > 0 {
					mapped := applySpidxElemTransforms(baseSQL, mods.elemTransforms, dialect)
					return mapped, mods.isNumericElemTransform(), true
				}
			}
		}
	}
	if strings.HasPrefix(p, "$this.") {
		mods := parseSpidxCollectionModifiers("x" + p[len("$this"):])
		if mods.basePath == "x" && len(mods.elemTransforms) > 0 {
			mapped := applySpidxElemTransforms(colExpr, mods.elemTransforms, dialect)
			return mapped, mods.isNumericElemTransform(), true
		}
	}
	if baseExpr, transforms, okChain := splitTrailingElemMethodChain(p); okChain {
		if baseSQL, _, okB := buildElemSelectExprSQL(baseExpr, colExpr, dialect); okB {
			mapped := applySpidxElemTransforms(baseSQL, transforms, dialect)
			m := spidxCollectionModifiers{elemTransforms: transforms}
			return mapped, m.isNumericElemTransform(), true
		}
	}
	return "", false, false
}

func buildElemWherePredicateSQL(crit, colExpr, dialect string, isNumeric bool) (string, bool) {
	c := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(crit))))
	if c == "" {
		return "", false
	}
	if strings.EqualFold(c, "true") {
		return "(1 = 1)", true
	}
	if strings.EqualFold(c, "false") {
		return "(1 = 0)", true
	}
	lowerC := strings.ToLower(c)
	if strings.HasPrefix(lowerC, "iif(") && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, 3) == len(c)-1 {
		args := splitTopLevelCommaArgs(c[4 : len(c)-1])
		if len(args) >= 2 && len(args) <= 3 {
			condSQL, okCond := buildElemWherePredicateSQL(args[0], colExpr, dialect, isNumeric)
			trueSQL, okTrue := buildElemWherePredicateSQL(args[1], colExpr, dialect, isNumeric)
			falseSQL := "(1 = 0)"
			okFalse := true
			if len(args) == 3 {
				falseSQL, okFalse = buildElemWherePredicateSQL(args[2], colExpr, dialect, isNumeric)
			}
			if okCond && okTrue && okFalse {
				return fmt.Sprintf("(CASE WHEN %s THEN %s ELSE %s END)", condSQL, trueSQL, falseSQL), true
			}
		}
	}
	if strings.HasPrefix(c, "not(") && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, 3) == len(c)-1 {
		inner := strings.TrimSpace(c[4 : len(c)-1])
		if sub, ok := buildElemWherePredicateSQL(inner, colExpr, dialect, isNumeric); ok {
			return fmt.Sprintf("NOT (%s)", sub), true
		}
	}
	if strings.HasSuffix(c, ".not()") {
		inner := strings.TrimSpace(c[:len(c)-len(".not()")])
		if sub, ok := buildElemWherePredicateSQL(inner, colExpr, dialect, isNumeric); ok {
			return fmt.Sprintf("NOT (%s)", sub), true
		}
	}
	if impParts := splitTopLevelBooleanWord(c, "implies"); len(impParts) == 2 {
		lhsSub, okL := buildElemWherePredicateSQL(impParts[0], colExpr, dialect, isNumeric)
		rhsSub, okR := buildElemWherePredicateSQL(impParts[1], colExpr, dialect, isNumeric)
		if okL && okR {
			return fmt.Sprintf("(NOT (%s) OR (%s))", lhsSub, rhsSub), true
		}
	}
	if orParts := splitTopLevelBooleanWord(c, "or"); len(orParts) > 1 {
		compiled := make([]string, 0, len(orParts))
		for _, part := range orParts {
			sub, ok := buildElemWherePredicateSQL(part, colExpr, dialect, isNumeric)
			if !ok {
				return "", false
			}
			compiled = append(compiled, sub)
		}
		return "(" + strings.Join(compiled, " OR ") + ")", true
	}
	if xorParts := splitTopLevelBooleanWord(c, "xor"); len(xorParts) == 2 {
		lhsSub, okL := buildElemWherePredicateSQL(xorParts[0], colExpr, dialect, isNumeric)
		rhsSub, okR := buildElemWherePredicateSQL(xorParts[1], colExpr, dialect, isNumeric)
		if okL && okR {
			return fmt.Sprintf("((%s) <> (%s))", lhsSub, rhsSub), true
		}
	}
	if andParts := splitTopLevelBooleanWord(c, "and"); len(andParts) > 1 {
		compiled := make([]string, 0, len(andParts))
		for _, part := range andParts {
			sub, ok := buildElemWherePredicateSQL(part, colExpr, dialect, isNumeric)
			if !ok {
				return "", false
			}
			compiled = append(compiled, sub)
		}
		return "(" + strings.Join(compiled, " AND ") + ")", true
	}
	if inLHS, inVals, okIn := parseTopLevelInOp(c); okIn {
		if lhsSQL, _, okL := buildElemSelectExprSQL(inLHS, colExpr, dialect); okL {
			quotedVals := make([]string, 0, len(inVals))
			for _, v := range inVals {
				quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
			}
			return fmt.Sprintf("%s IN (%s)", lhsSQL, strings.Join(quotedVals, ", ")), true
		}
	}
	if contRHS, contVals, okContains := parseTopLevelContainsOp(c); okContains {
		if rhsSQL, _, okR := buildElemSelectExprSQL(contRHS, colExpr, dialect); okR {
			quotedVals := make([]string, 0, len(contVals))
			for _, v := range contVals {
				quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
			}
			return fmt.Sprintf("%s IN (%s)", rhsSQL, strings.Join(quotedVals, ", ")), true
		}
	}
	if c == "$this.hasValue()" || c == "$this.exists()" {
		return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", colExpr, colExpr), true
	}
	if c == "$this.empty()" {
		return fmt.Sprintf("(%s IS NULL OR %s = '')", colExpr, colExpr), true
	}
	if isSplitOrToCharsBoolChainExpr(c) {
		if lhsSQL, _, okL := buildElemSelectExprSQL(c, colExpr, dialect); okL {
			return lhsSQL, true
		}
	}
	for _, exSuf := range []string{".exists()", ".hasValue()"} {
		if strings.HasSuffix(c, exSuf) {
			if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:len(c)-len(exSuf)]), colExpr, dialect); okL {
				return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", lhsSQL, lhsSQL), true
			}
		}
	}
	if strings.HasSuffix(c, ".empty()") {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:len(c)-len(".empty()")]), colExpr, dialect); okL {
			return fmt.Sprintf("(%s IS NULL OR %s = '')", lhsSQL, lhsSQL), true
		}
	}
	if strings.HasSuffix(c, ".toBoolean()") || strings.HasSuffix(c, ".isDistinct()") || (strings.Contains(c, ".convertsTo") && strings.HasSuffix(c, ")")) || (strings.Contains(c, ".comparable(") && strings.HasSuffix(c, ")")) {
		if lhsSQL, _, okL := buildElemSelectExprSQL(c, colExpr, dialect); okL {
			return lhsSQL, true
		}
	}
	if idx := strings.LastIndex(c, ".startsWith("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".startsWith(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".startsWith("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%s%%'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".endsWith("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".endsWith(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".endsWith("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%%%s'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".contains("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".contains(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".contains("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%%%s%%'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".matchesFull("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".matchesFull(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".matchesFull("):len(c)-1]), "'\"")
			rawArg = strings.TrimPrefix(strings.TrimSuffix(rawArg, "$"), "^")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			switch dialect {
			case "doris":
				return fmt.Sprintf("REGEXP(%s, '^%s$')", lhsSQL, escapedArg), true
			case "sqlite":
				return fmt.Sprintf("%s REGEXP '^%s$'", lhsSQL, escapedArg), true
			default:
				return fmt.Sprintf("%s ~ '^%s$'", lhsSQL, escapedArg), true
			}
		}
	}
	if idx := strings.LastIndex(c, ".matches("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".matches(")-1) == len(c)-1 {
		if lhsSQL, _, okL := buildElemSelectExprSQL(strings.TrimSpace(c[:idx]), colExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".matches("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			switch dialect {
			case "doris":
				return fmt.Sprintf("REGEXP(%s, '%s')", lhsSQL, escapedArg), true
			case "sqlite":
				return fmt.Sprintf("%s REGEXP '%s'", lhsSQL, escapedArg), true
			default:
				return fmt.Sprintf("%s ~ '%s'", lhsSQL, escapedArg), true
			}
		}
	}
	if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(c); okComp {
		trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
		escapedRHS := strings.ReplaceAll(trimmedRHS, "'", "''")
		if cOp == "~" || cOp == "!~" {
			if lhsSQL, lhsIsNum, okL := buildElemSelectExprSQL(cLHS, colExpr, dialect); okL {
				cmpOp := "="
				if cOp == "!~" {
					cmpOp = "<>"
				}
				if isNumeric || lhsIsNum || !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
						return fmt.Sprintf("ROUND(%s, 4) %s ROUND(%s, 4)", lhsSQL, cmpOp, trimmedRHS), true
					}
				}
				return fmt.Sprintf("LOWER(TRIM(%s)) %s LOWER(TRIM('%s'))", lhsSQL, cmpOp, escapedRHS), true
			}
		}
		sqlOp := cOp
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		if cLHS == "$this.length()" {
			lenFn := "CHAR_LENGTH"
			if dialect == "sqlite" {
				lenFn = "LENGTH"
			}
			return fmt.Sprintf("%s(%s) %s %s", lenFn, colExpr, sqlOp, trimmedRHS), true
		}
		if cLHS == "$this" {
			if isNumeric || !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
				if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
					return fmt.Sprintf("%s %s %s", colExpr, sqlOp, trimmedRHS), true
				}
			}
			return fmt.Sprintf("%s %s '%s'", colExpr, sqlOp, escapedRHS), true
		}
		if lhsSQL, lhsIsNum, okL := buildElemSelectExprSQL(cLHS, colExpr, dialect); okL {
			if lhsIsNum || !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
				if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
					return fmt.Sprintf("%s %s %s", lhsSQL, sqlOp, trimmedRHS), true
				}
			}
			return fmt.Sprintf("%s %s '%s'", lhsSQL, sqlOp, escapedRHS), true
		}
	}
	return "", false
}

func applySpidxElemTransformsAndFilters(colExpr string, transforms []spidxElemTransform, dialect string) (string, []string) {
	expr := colExpr
	isNum := false
	var wherePreds []string
	for _, tr := range transforms {
		if tr.kind == "where" {
			if pred, ok := buildElemWherePredicateSQL(tr.arg1, expr, dialect, isNum); ok {
				wherePreds = append(wherePreds, pred)
			}
			continue
		}
		expr = applySpidxElemTransforms(expr, []spidxElemTransform{tr}, dialect)
		isNum = isNumericTransformKind(tr.kind)
	}
	return expr, wherePreds
}

func buildModifiedSpidxSubquery(mods spidxCollectionModifiers, dialect string) (string, string) {
	subQ, subSrc := spidxSubqueryForPath(mods.basePath)
	if len(mods.elemTransforms) > 0 {
		distinctKw := ""
		if mods.isDistinct {
			distinctKw = "DISTINCT "
		}
		if strings.Contains(subQ, " UNION ") || strings.Contains(subQ, " INTERSECT ") || strings.Contains(subQ, " EXCEPT ") {
			mapped, wherePreds := applySpidxElemTransformsAndFilters("u.sp_value", mods.elemTransforms, dialect)
			whereClause := ""
			if len(wherePreds) > 0 {
				whereClause = " WHERE " + strings.Join(wherePreds, " AND ")
			}
			subQ = fmt.Sprintf("SELECT %s%s AS sp_value FROM (%s) u%s", distinctKw, mapped, subQ, whereClause)
		} else if strings.HasPrefix(subQ, "SELECT s.sp_value FROM ") {
			mapped, wherePreds := applySpidxElemTransformsAndFilters("s.sp_value", mods.elemTransforms, dialect)
			whereSuffix := ""
			if len(wherePreds) > 0 {
				whereSuffix = " AND " + strings.Join(wherePreds, " AND ")
			}
			subQ = fmt.Sprintf("SELECT %s%s AS sp_value FROM %s%s", distinctKw, mapped, subQ[len("SELECT s.sp_value FROM "):], whereSuffix)
		} else if strings.HasPrefix(subQ, "SELECT t.sp_value FROM ") {
			mapped, wherePreds := applySpidxElemTransformsAndFilters("t.sp_value", mods.elemTransforms, dialect)
			whereSuffix := ""
			if len(wherePreds) > 0 {
				whereSuffix = " AND " + strings.Join(wherePreds, " AND ")
			}
			subQ = fmt.Sprintf("SELECT %s%s AS sp_value FROM %s%s", distinctKw, mapped, subQ[len("SELECT t.sp_value FROM "):], whereSuffix)
		} else {
			mapped, wherePreds := applySpidxElemTransformsAndFilters("u.sp_value", mods.elemTransforms, dialect)
			whereClause := ""
			if len(wherePreds) > 0 {
				whereClause = " WHERE " + strings.Join(wherePreds, " AND ")
			}
			subQ = fmt.Sprintf("SELECT %s%s AS sp_value FROM (%s) u%s", distinctKw, mapped, subQ, whereClause)
		}
	} else if mods.isDistinct {
		if strings.Contains(subQ, " UNION ALL ") {
			subQ = strings.ReplaceAll(subQ, " UNION ALL ", " UNION ")
		} else if !strings.Contains(subQ, " UNION ") && !strings.Contains(subQ, " INTERSECT ") && !strings.Contains(subQ, " EXCEPT ") {
			subQ = strings.Replace(subQ, "SELECT ", "SELECT DISTINCT ", 1)
		}
	}
	if mods.sortDir != "" {
		subQ += " ORDER BY sp_value " + mods.sortDir
	}
	if mods.hasTake {
		subQ += fmt.Sprintf(" LIMIT %d", mods.takeLimit)
	} else if mods.offset > 0 && dialect == "sqlite" {
		subQ += " LIMIT -1"
	}
	if mods.offset > 0 {
		subQ += fmt.Sprintf(" OFFSET %d", mods.offset)
	}
	return subQ, subSrc
}

func spidxSetOperandSubquery(fhirPath, dialect string) (string, string) {
	mods := parseSpidxCollectionModifiers(fhirPath)
	subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
	if mods.hasSubqueryMods() {
		return fmt.Sprintf("SELECT sub.sp_value FROM (%s) sub", subQ), subSrc + mods.tag
	}
	return subQ, subSrc + mods.tag
}

func spidxZeroJSONCollectionColumnExpr(fhirPath, dialect string) (string, string) {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(fhirPath))
	if expr, src, ok := tryCompileRootSplitCharsCollectionExpr(p, dialect, false); ok {
		return expr, src
	}
	if mods := parseSpidxCollectionModifiers(p); mods.hasAnyMods() {
		if _, _, okRef := parseReferenceCollectionPath(mods.basePath); okRef || mods.hasSubqueryMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("(SELECT json_group_array(sub.sp_value) FROM (%s) sub)", subQ), subSrc + mods.tag + "[]"
			}
			emptyArr := "ARRAY[]::text[]"
			for i := len(mods.elemTransforms) - 1; i >= 0; i-- {
				if mods.elemTransforms[i].kind == "where" {
					continue
				}
				switch mods.elemTransforms[i].kind {
				case "length", "indexOf", "precision", "splitCount", "toCharsCount", "splitDistinctCount", "toCharsDistinctCount", "splitTailCount", "toCharsTailCount", "splitChainCount":
					emptyArr = "ARRAY[]::int[]"
				case "toInteger":
					emptyArr = "ARRAY[]::bigint[]"
				case "toDecimal", "toQuantity", "lowBoundary", "highBoundary", "abs", "ceiling", "floor", "truncate", "round", "sqrt", "exp", "ln", "log", "power", "selectNumeric", "splitChainSum", "splitChainAvg":
					emptyArr = "ARRAY[]::double precision[]"
				}
				break
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(sub.sp_value), %s) FROM (%s) sub)", emptyArr, subQ), subSrc + mods.tag + "[]"
		}
		basePath := mods.basePath
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if dialect == "sqlite" {
			if isStringParam {
				return fmt.Sprintf("(SELECT json_group_array(sub.sp_value) FROM (SELECT DISTINCT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s') sub)", sp), "spidx_string.distinct[]"
			}
			return fmt.Sprintf("(SELECT json_group_array(sub.sp_value) FROM (SELECT DISTINCT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s') sub)", sp), "spidx_token.distinct[]"
		}
		if isStringParam {
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(DISTINCT s.sp_value), ARRAY[]::text[]) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string.distinct[]"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(DISTINCT t.sp_value), ARRAY[]::text[]) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token.distinct[]"
	}
	if idx := strings.LastIndex(p, ".split("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".split("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".split("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("json_array(%s)", colExpr), colSrc + ".split[]"
		}
		return fmt.Sprintf("STRING_TO_ARRAY(%s, '%s')", colExpr, escapedSep), colSrc + ".split[]"
	}
	if strings.HasSuffix(p, ".toChars()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toChars()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("json_array(%s)", colExpr), colSrc + ".toChars[]"
		}
		return fmt.Sprintf("REGEXP_SPLIT_TO_ARRAY(%s, '')", colExpr), colSrc + ".toChars[]"
	}
	for _, setSpec := range []struct {
		call   string
		sqlOp  string
		suffix string
	}{
		{".union(", "UNION", ".union[]"},
		{".combine(", "UNION ALL", ".combine[]"},
		{".intersect(", "INTERSECT", ".intersect[]"},
		{".exclude(", "EXCEPT", ".exclude[]"},
	} {
		if idx := strings.LastIndex(p, setSpec.call); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(setSpec.call):len(p)-1], ").") {
			basePath := strings.TrimSpace(p[:idx])
			otherPath := strings.TrimSpace(p[idx+len(setSpec.call) : len(p)-1])
			lhsSub, lhsSrc := spidxSubqueryForPath(basePath)
			rhsSub, _ := spidxSubqueryForPath(otherPath)
			if dialect == "sqlite" {
				return fmt.Sprintf("(SELECT json_group_array(u.sp_value) FROM (%s %s %s) u)", lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(u.sp_value), ARRAY[]::text[]) FROM (%s %s %s) u)", lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
		}
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if dialect == "sqlite" {
			return fmt.Sprintf("(SELECT json_group_array(t.sp_value) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", spSys, escapedSys), "spidx_token[" + spSys + "][]"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(t.sp_value), ARRAY[]::text[]) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", spSys, escapedSys), "spidx_token[" + spSys + "][]"
	}
	if _, _, okRef := parseReferenceCollectionPath(p); okRef {
		subQ, subSrc := spidxSubqueryForPath(p)
		if dialect == "sqlite" {
			return fmt.Sprintf("(SELECT json_group_array(u.sp_value) FROM (%s) u)", subQ), subSrc + "[]"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(u.sp_value), ARRAY[]::text[]) FROM (%s) u)", subQ), subSrc + "[]"
	}
	sp := normalizeFHIRPathToSearchParam(p)
	isStringParam := strings.HasPrefix(p, "name") || p == "given" || p == "family" || strings.HasPrefix(p, "address") || strings.HasPrefix(p, "telecom")
	if dialect == "sqlite" {
		if isStringParam {
			return fmt.Sprintf("(SELECT json_group_array(s.sp_value) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string[]"
		}
		return fmt.Sprintf("(SELECT json_group_array(t.sp_value) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token[]"
	}
	if isStringParam {
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(s.sp_value), ARRAY[]::text[]) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string[]"
	}
	return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(t.sp_value), ARRAY[]::text[]) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token[]"
}

func isModifiedForEachCollectionPath(forEachPath string) bool {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(forEachPath))
	if p == "" {
		return false
	}
	normP := normalizeSplitCharsPipeUnion(stripOuterParens(p))
	if chain, ok := parseSplitOrToCharsChain(normP); ok && isRootSplitChain(chain) {
		return true
	}
	if mods := parseSpidxCollectionModifiers(p); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
		return true
	}
	if strings.HasSuffix(p, ".toChars()") {
		return true
	}
	if idx := strings.LastIndex(p, ".split("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".split("):len(p)-1], ").") {
		return true
	}
	return false
}

func buildSpidxForEachSubquery(forEachPath, dialect string) (string, string) {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(forEachPath))
	normP := normalizeSplitCharsPipeUnion(stripOuterParens(p))
	if chain, ok := parseSplitOrToCharsChain(normP); ok && isRootSplitChain(chain) {
		if !chain.hasMods() && isScalarRootSplitChain(chain) && dialect != "sqlite" {
			colExpr, colSrc := spidxZeroJSONColumnExpr(chain.basePath, dialect)
			if chain.isToChars {
				return fmt.Sprintf("SELECT u AS sp_value FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(%s, '')) AS u", colExpr), colSrc + ".toChars"
			}
			escapedSep := strings.ReplaceAll(chain.splitSep, "'", "''")
			return fmt.Sprintf("SELECT u AS sp_value FROM UNNEST(STRING_TO_ARRAY(%s, '%s')) AS u", colExpr, escapedSep), colSrc + ".split"
		}
		baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, false)
		tr := chain.toTransform("splitChainArray", "", 0)
		_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, dialect)
		return fmt.Sprintf("SELECT sub.u AS sp_value FROM (%s) sub", subQ), baseSrc + chain.baseTag()
	}
	mods := parseSpidxCollectionModifiers(p)
	return buildModifiedSpidxSubquery(mods, dialect)
}

func replaceForEachFieldRefsWithThis(expr string) string {
	var b strings.Builder
	inQuote := false
	i := 0
	isIdentChar := func(ch byte) bool {
		return (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' || ch == '$'
	}
	for i < len(expr) {
		ch := expr[i]
		if ch == '\'' {
			inQuote = !inQuote
			b.WriteByte(ch)
			i++
			continue
		}
		if inQuote {
			b.WriteByte(ch)
			i++
			continue
		}
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') {
			prevOK := i == 0 || !isIdentChar(expr[i-1])
			j := i
			for j < len(expr) && isIdentChar(expr[j]) {
				j++
			}
			word := expr[i:j]
			if prevOK && (word == "value" || word == "family" || word == "given" || word == "code" || word == "text" || word == "display") {
				b.WriteString("$this")
				i = j
				continue
			}
			b.WriteString(word)
			i = j
			continue
		}
		b.WriteByte(ch)
		i++
	}
	return b.String()
}

func isReferenceForEachPath(forEachPath string) (string, bool) {
	fe := strings.TrimSpace(forEachPath)
	switch fe {
	case "generalPractitioner", "general-practitioner":
		return "general-practitioner", true
	case "performer":
		return "performer", true
	case "participant", "participant.individual", "participant.actor":
		return "participant", true
	case "author":
		return "author", true
	case "careTeam", "care-team":
		return "care-team", true
	case "basedOn", "based-on":
		return "based-on", true
	case "partOf", "part-of":
		return "part-of", true
	case "requester":
		return "requester", true
	case "location":
		return "location", true
	case "result":
		return "result", true
	case "specimen":
		return "specimen", true
	case "payor":
		return "payor", true
	case "beneficiary":
		return "beneficiary", true
	case "actor":
		return "actor", true
	case "link", "link.other":
		return "link", true
	}
	return "", false
}

func parseReferenceCollectionPath(base string) (spName string, refTail string, ok bool) {
	b := strings.TrimSpace(base)
	for _, prefix := range []string{
		"generalPractitioner", "general-practitioner",
		"participant.individual", "participant.actor", "participant",
		"performer", "author", "careTeam", "care-team",
		"basedOn", "based-on", "partOf", "part-of",
		"requester", "location", "result", "specimen", "payor", "beneficiary", "actor",
		"link.other", "link",
	} {
		if b == prefix || strings.HasPrefix(b, prefix+".") {
			sp, _ := isReferenceForEachPath(prefix)
			tail := ""
			if len(b) > len(prefix) {
				tail = strings.Replace(b[len(prefix):], ".first()", "", 1)
			}
			tailTrim := strings.TrimPrefix(tail, ".")
			if tail == "" || tailTrim == "reference" || tailTrim == "type" {
				return sp, tail, true
			}
			if _, rest, okKey := parseForEachGetReferenceKey(tailTrim); okKey && rest == "" {
				return sp, tail, true
			}
			return "", "", false
		}
	}
	return "", "", false
}

func forEachRefFullExpr(valExpr, sysExpr, dialect string) string {
	if dialect == "doris" && strings.HasPrefix(valExpr, "SPLIT_PART(") && strings.HasSuffix(valExpr, ", '/', 2)") {
		tokName := strings.TrimSuffix(strings.TrimPrefix(valExpr, "SPLIT_PART("), ", '/', 2)")
		return fmt.Sprintf("SPLIT_PART(%s, '=', 2)", tokName)
	}
	return fmt.Sprintf("(%s || '/' || %s)", sysExpr, valExpr)
}

func isForEachRefTargetValExpr(valExpr string) bool {
	return strings.HasSuffix(valExpr, ".target_id") || (strings.HasPrefix(valExpr, "SPLIT_PART(") && strings.HasSuffix(valExpr, ", '/', 2)"))
}

func parseForEachGetReferenceKey(t string) (targetType string, rest string, ok bool) {
	s := strings.TrimSpace(t)
	for _, pfx := range []string{"$this.", "reference."} {
		if strings.HasPrefix(s, pfx) {
			s = strings.TrimSpace(s[len(pfx):])
		}
	}
	lower := strings.ToLower(s)
	if !strings.HasPrefix(lower, "getreferencekey(") {
		return "", "", false
	}
	closeIdx := findMatchingCloseParen(s, len("getReferenceKey"))
	if closeIdx < 0 {
		return "", "", false
	}
	arg := strings.TrimSpace(s[len("getReferenceKey")+1 : closeIdx])
	if len(arg) >= 2 && arg[0] == '\'' && arg[len(arg)-1] == '\'' {
		arg = arg[1 : len(arg)-1]
	}
	after := strings.TrimSpace(s[closeIdx+1:])
	return arg, after, true
}

func isAlreadyNumericForEachSQL(sqlExpr string) bool {
	s := strings.TrimSpace(sqlExpr)
	if _, err := strconv.ParseFloat(s, 64); err == nil {
		return true
	}
	upper := strings.ToUpper(s)
	for _, pfx := range []string{
		"CAST(", "CHAR_LENGTH(", "LENGTH(", "ABS(", "CEIL(", "FLOOR(",
		"TRUNC(", "TRUNCATE(", "ROUND(", "SQRT(", "EXP(", "LN(", "LOG(",
		"POWER(", "POW(", "MOD(", "(LOCATE(", "(STRPOS(", "(INSTR(",
		"ARRAY_SIZE(", "ARRAY_SUM(", "ARRAY_AVG(", "ARRAY_MIN(", "ARRAY_MAX(", "COALESCE(ARRAY_SUM(",
		"COALESCE(ARRAY_LENGTH(", "GREATEST(", "MAX(", "(SELECT COUNT(", "(SELECT COALESCE(SUM(",
		"(SELECT AVG(", "(SELECT MIN(", "(SELECT MAX(", "(CASE WHEN ",
		"R.VALUE_QUANTITY", "R.PRIMARY_QUANTITY", "(SELECT Q.SP_VALUE",
	} {
		if strings.HasPrefix(upper, pfx) {
			return true
		}
	}
	if strings.HasPrefix(s, "(") && (strings.Contains(s, " + ") || strings.Contains(s, " - ") || strings.Contains(s, " * ") || strings.Contains(s, " / ")) {
		return true
	}
	return false
}

func forEachElemSelectSQL(tail, valExpr, sysExpr, dialect string) (string, bool) {
	t := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(tail))))
	if strings.HasPrefix(t, "split(") || strings.HasPrefix(t, "toChars()") {
		t = "$this." + t
	}
	if t == "" || t == "$this" || t == "value" || t == "family" || t == "given" || t == "code" || t == "text" || t == "display" {
		return valExpr, true
	}
	if t == "{}" || strings.EqualFold(t, "null") {
		return "NULL", true
	}
	if strings.HasPrefix(t, "'") && strings.HasSuffix(t, "'") {
		return t, true
	}
	if _, err := strconv.ParseFloat(t, 64); err == nil {
		return t, true
	}
	if isPureRootResourceExpr(t) {
		rootTail, _ := stripRootResourceEnvPrefix(t)
		if dialect == "doris" {
			sqlExpr, _ := dorisZeroJSONColumnExpr(rootTail, true)
			return sqlExpr, true
		}
		sqlExpr, _ := spidxZeroJSONColumnExpr(rootTail, dialect)
		return sqlExpr, true
	}
	lowerT := strings.ToLower(t)
	if strings.HasPrefix(lowerT, "iif(") && strings.HasSuffix(t, ")") && findMatchingCloseParen(t, 3) == len(t)-1 {
		args := splitTopLevelCommaArgs(t[4 : len(t)-1])
		if len(args) >= 2 && len(args) <= 3 {
			condSQL, okCond := forEachElemWhereSQL(args[0], "", valExpr, sysExpr, dialect)
			trueSQL, okTrue := forEachElemSelectSQL(args[1], valExpr, sysExpr, dialect)
			falseSQL := "NULL"
			okFalse := true
			if len(args) == 3 {
				falseSQL, okFalse = forEachElemSelectSQL(args[2], valExpr, sysExpr, dialect)
			}
			if okCond && okTrue && okFalse {
				return fmt.Sprintf("CASE WHEN %s THEN %s ELSE %s END", condSQL, trueSQL, falseSQL), true
			}
		}
	}
	if strings.HasPrefix(lowerT, "coalesce(") && strings.HasSuffix(t, ")") && findMatchingCloseParen(t, 8) == len(t)-1 {
		args := splitTopLevelCommaArgs(t[9 : len(t)-1])
		if len(args) >= 2 {
			exprs := make([]string, 0, len(args))
			allOK := true
			for _, a := range args {
				ce, okA := forEachElemSelectSQL(a, valExpr, sysExpr, dialect)
				if !okA {
					allOK = false
					break
				}
				if !strings.HasPrefix(strings.TrimSpace(a), "'") && ce != "NULL" {
					ce = fmt.Sprintf("NULLIF(%s, '')", ce)
				}
				exprs = append(exprs, ce)
			}
			if allOK {
				return fmt.Sprintf("COALESCE(%s)", strings.Join(exprs, ", ")), true
			}
		}
	}
	if concatParts := splitTopLevelConcatOp(t); len(concatParts) > 1 {
		exprs := make([]string, 0, len(concatParts))
		allOK := true
		for _, cp := range concatParts {
			ce, okC := forEachElemSelectSQL(cp, valExpr, sysExpr, dialect)
			if !okC {
				allOK = false
				break
			}
			if !strings.HasPrefix(strings.TrimSpace(cp), "'") {
				ce = fmt.Sprintf("COALESCE(%s, '')", ce)
			}
			exprs = append(exprs, ce)
		}
		if allOK {
			if dialect == "doris" {
				return fmt.Sprintf("CONCAT(%s)", strings.Join(exprs, ", ")), true
			}
			return fmt.Sprintf("(%s)", strings.Join(exprs, " || ")), true
		}
	}
	if lhsArith, opArith, rhsArith, ok := splitTopLevelArithmeticOp(t); ok {
		lSQL, okL := forEachElemSelectSQL(lhsArith, valExpr, sysExpr, dialect)
		rSQL, okR := forEachElemSelectSQL(rhsArith, valExpr, sysExpr, dialect)
		if okL && okR {
			switch opArith {
			case "div":
				if dialect == "doris" {
					return fmt.Sprintf("CAST((%s / %s) AS BIGINT)", lSQL, rSQL), true
				}
				if dialect == "sqlite" {
					return fmt.Sprintf("CAST((%s / %s) AS INTEGER)", lSQL, rSQL), true
				}
				return fmt.Sprintf("CAST(TRUNC(%s / %s) AS BIGINT)", lSQL, rSQL), true
			case "mod":
				if dialect == "doris" {
					return fmt.Sprintf("MOD(%s, %s)", lSQL, rSQL), true
				}
				if dialect == "sqlite" {
					return fmt.Sprintf("(CAST(%s AS INTEGER) %% CAST(%s AS INTEGER))", lSQL, rSQL), true
				}
				return fmt.Sprintf("MOD(CAST(%s AS NUMERIC), CAST(%s AS NUMERIC))", lSQL, rSQL), true
			default:
				castType := "DOUBLE PRECISION"
				switch dialect {
				case "doris":
					castType = "DOUBLE"
				case "sqlite":
					castType = "REAL"
				}
				if !isAlreadyNumericForEachSQL(lSQL) {
					lSQL = fmt.Sprintf("CAST(%s AS %s)", lSQL, castType)
				}
				if !isAlreadyNumericForEachSQL(rSQL) {
					rSQL = fmt.Sprintf("CAST(%s AS %s)", rSQL, castType)
				}
				return fmt.Sprintf("(%s %s %s)", lSQL, opArith, rSQL), true
			}
		}
	}
	if baseExpr, transforms, okChain := splitTrailingElemMethodChain(t); okChain {
		if baseSQL, okB := forEachElemSelectSQL(baseExpr, valExpr, sysExpr, dialect); okB {
			return applySpidxElemTransforms(baseSQL, transforms, dialect), true
		}
	}
	if targetType, rest, okRefKey := parseForEachGetReferenceKey(t); okRefKey {
		baseKeyExpr := valExpr
		if targetType != "" {
			escapedType := strings.ReplaceAll(targetType, "'", "''")
			baseKeyExpr = fmt.Sprintf("CASE WHEN %s = '%s' THEN %s ELSE NULL END", sysExpr, escapedType, valExpr)
		}
		if rest == "" {
			return baseKeyExpr, true
		}
		if strings.HasPrefix(rest, ".") {
			if sqlExpr, _, ok := buildElemSelectExprSQL("$this"+rest, baseKeyExpr, dialect); ok {
				return sqlExpr, true
			}
		}
	}
	if t == "reference" {
		if isForEachRefTargetValExpr(valExpr) {
			return forEachRefFullExpr(valExpr, sysExpr, dialect), true
		}
		return valExpr, true
	}
	if strings.HasPrefix(t, "reference.") {
		refExpr := valExpr
		if isForEachRefTargetValExpr(valExpr) {
			refExpr = forEachRefFullExpr(valExpr, sysExpr, dialect)
		}
		if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t[len("reference."):], refExpr, dialect); ok {
			return sqlExpr, true
		}
	}
	if t == "system" || t == "type" {
		return sysExpr, true
	}
	if strings.HasPrefix(t, "system.") {
		if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t[len("system."):], sysExpr, dialect); ok {
			return sqlExpr, true
		}
	}
	if strings.HasPrefix(t, "type.") {
		if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t[len("type."):], sysExpr, dialect); ok {
			return sqlExpr, true
		}
	}
	for _, fp := range []string{"value.", "family.", "given.", "code.", "text.", "display."} {
		if strings.HasPrefix(t, fp) {
			if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t[len(fp):], valExpr, dialect); ok {
				return sqlExpr, true
			}
		}
	}
	if sqlExpr, _, ok := buildElemSelectExprSQL(t, valExpr, dialect); ok {
		return sqlExpr, true
	}
	if sqlExpr, _, ok := buildElemSelectExprSQL("$this."+t, valExpr, dialect); ok {
		return sqlExpr, true
	}
	if norm := replaceForEachFieldRefsWithThis(t); norm != t {
		if sqlExpr, _, ok := buildElemSelectExprSQL(norm, valExpr, dialect); ok {
			return sqlExpr, true
		}
	}
	if predSQL, okPred := forEachElemWhereSQL(t, "", valExpr, sysExpr, dialect); okPred {
		return predSQL, true
	}
	return "", false
}

func dorisForEachTokenExprsWithAlias(forEachPath string, aliasIdx int) (valExpr, sysExpr string) {
	fe := strings.TrimSpace(forEachPath)
	_, tokAlias := forEachDorisAliases(aliasIdx)
	valExpr = fmt.Sprintf("SPLIT_PART(%s, '|', 2)", tokAlias)
	sysExpr = fmt.Sprintf("SPLIT_PART(SPLIT_PART(%s, '=', 2), '|', 1)", tokAlias)
	if isModifiedForEachCollectionPath(fe) {
		valExpr = tokAlias
	} else if _, okRef := isReferenceForEachPath(fe); okRef {
		valExpr = fmt.Sprintf("SPLIT_PART(%s, '/', 2)", tokAlias)
		sysExpr = fmt.Sprintf("SPLIT_PART(SPLIT_PART(%s, '=', 2), '/', 1)", tokAlias)
	} else if _, _, _, okSys := parseSystemFilteredTokenPath(fe); okSys {
		valExpr = fmt.Sprintf("SPLIT_PART(%s, '|', 2)", tokAlias)
	} else if strings.HasPrefix(fe, "name") || fe == "given" || fe == "family" || strings.HasPrefix(fe, "address") || strings.HasPrefix(fe, "telecom") {
		valExpr = fmt.Sprintf("SPLIT_PART(%s, '=', 2)", tokAlias)
	}
	return valExpr, sysExpr
}

func spidxForEachTokenExprsWithAlias(forEachPath, dialect string, aliasIdx int) (valExpr, sysExpr string) {
	fe := strings.TrimSpace(forEachPath)
	alias := forEachSpidxAlias(aliasIdx)
	if _, okRef := isReferenceForEachPath(fe); okRef {
		return alias + ".target_id", alias + ".target_type"
	}
	return alias + ".sp_value", alias + ".sp_system"
}

func buildDorisForEachLateralClause(forEachPath string, forEachOuter bool) string {
	return buildDorisForEachLateralClauseWithAlias(forEachPath, forEachOuter, 1)
}

func buildDorisForEachLateralClauseWithAlias(forEachPath string, forEachOuter bool, aliasIdx int) string {
	fe := strings.TrimSpace(forEachPath)
	if fe == "" {
		return ""
	}
	tblAlias, tokAlias := forEachDorisAliases(aliasIdx)
	explodeFunc := "EXPLODE"
	if forEachOuter {
		explodeFunc = "OUTER EXPLODE"
	}
	if isModifiedForEachCollectionPath(fe) {
		collExpr, _ := dorisZeroJSONCollectionColumnExpr(fe)
		return fmt.Sprintf(" LATERAL VIEW %s(%s) %s AS %s", explodeFunc, collExpr, tblAlias, tokAlias)
	}
	if spRef, okRef := isReferenceForEachPath(fe); okRef {
		return fmt.Sprintf(" LATERAL VIEW %s(ARRAY_FILTER(x -> x LIKE '%s=%%', r.ref_tokens)) %s AS %s", explodeFunc, spRef, tblAlias, tokAlias)
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(fe); okSys && (sysTail == "" || sysTail == ".value") {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf(" LATERAL VIEW %s(ARRAY_FILTER(x -> x LIKE '%s=%s|%%', r.code_tokens)) %s AS %s", explodeFunc, spSys, escapedSys, tblAlias, tokAlias)
	}
	arrCol := "r.code_tokens"
	if strings.HasPrefix(fe, "name") || fe == "given" || fe == "family" || strings.HasPrefix(fe, "address") || strings.HasPrefix(fe, "telecom") {
		arrCol = "r.string_tokens"
	}
	return fmt.Sprintf(" LATERAL VIEW %s(%s) %s AS %s", explodeFunc, arrCol, tblAlias, tokAlias)
}

func buildSpidxForEachJoinClause(forEachPath string, forEachOuter bool, dialect string) string {
	return buildSpidxForEachJoinClauseWithAlias(forEachPath, forEachOuter, dialect, 1)
}

func buildSpidxForEachJoinClauseWithAlias(forEachPath string, forEachOuter bool, dialect string, aliasIdx int) string {
	fe := strings.TrimSpace(forEachPath)
	if fe == "" {
		return ""
	}
	alias := forEachSpidxAlias(aliasIdx)
	joinType := "INNER JOIN"
	if forEachOuter {
		joinType = "LEFT JOIN"
	}
	if isModifiedForEachCollectionPath(fe) {
		subQ, _ := buildSpidxForEachSubquery(fe, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf(" %s (%s) %s ON 1=1", joinType, subQ, alias)
		}
		return fmt.Sprintf(" %s LATERAL (%s) %s ON TRUE", joinType, subQ, alias)
	}
	if spRef, okRef := isReferenceForEachPath(fe); okRef {
		return fmt.Sprintf(" %s spidx_reference %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = '%s'", joinType, alias, alias, alias, alias, alias, spRef)
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(fe); okSys && (sysTail == "" || sysTail == ".value") {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf(" %s spidx_token %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s.sp_name = '%s' AND %s.sp_system = '%s'", joinType, alias, alias, alias, alias, alias, spSys, alias, escapedSys)
	}
	feTable := "spidx_token"
	feSpCond := fmt.Sprintf("%s.sp_name = '%s'", alias, normalizeFHIRPathToSearchParam(fe))
	if fe == "name" {
		feTable = "spidx_string"
		feSpCond = fmt.Sprintf("%s.sp_name IN ('family', 'given', 'name')", alias)
	} else if strings.HasPrefix(fe, "name.") || fe == "given" || fe == "family" {
		feTable = "spidx_string"
		feSpCond = fmt.Sprintf("%s.sp_name = '%s'", alias, normalizeFHIRPathToSearchParam(fe))
	} else if strings.HasPrefix(fe, "address") {
		feTable = "spidx_string"
		feSpCond = fmt.Sprintf("%s.sp_name = 'address'", alias)
	}
	return fmt.Sprintf(" %s %s %s ON %s.tenant_id = r.tenant_id AND %s.res_type = r.res_type AND %s.res_id = r.res_id AND %s", joinType, feTable, alias, alias, alias, alias, feSpCond)
}

func forEachElemWhereSQL(rawExpr, forEachPath, valExpr, sysExpr, dialect string) (string, bool) {
	c := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(rawExpr))))
	if c == "" {
		return "", false
	}
	if strings.HasPrefix(c, "not(") && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, 3) == len(c)-1 {
		inner := strings.TrimSpace(c[4 : len(c)-1])
		if sub, ok := forEachElemWhereSQL(inner, forEachPath, valExpr, sysExpr, dialect); ok {
			return fmt.Sprintf("NOT (%s)", sub), true
		}
	}
	if strings.HasSuffix(c, ".not()") {
		inner := strings.TrimSpace(c[:len(c)-len(".not()")])
		if sub, ok := forEachElemWhereSQL(inner, forEachPath, valExpr, sysExpr, dialect); ok {
			return fmt.Sprintf("NOT (%s)", sub), true
		}
	}
	if impParts := splitTopLevelBooleanWord(c, "implies"); len(impParts) == 2 {
		lSub, okL := forEachElemWhereSQL(impParts[0], forEachPath, valExpr, sysExpr, dialect)
		rSub, okR := forEachElemWhereSQL(impParts[1], forEachPath, valExpr, sysExpr, dialect)
		if okL && okR {
			return fmt.Sprintf("(NOT (%s) OR (%s))", lSub, rSub), true
		}
	}
	if orParts := splitTopLevelBooleanWord(c, "or"); len(orParts) > 1 {
		compiled := make([]string, 0, len(orParts))
		for _, part := range orParts {
			sub, ok := forEachElemWhereSQL(part, forEachPath, valExpr, sysExpr, dialect)
			if !ok {
				return "", false
			}
			compiled = append(compiled, sub)
		}
		return "(" + strings.Join(compiled, " OR ") + ")", true
	}
	if xorParts := splitTopLevelBooleanWord(c, "xor"); len(xorParts) == 2 {
		lSub, okL := forEachElemWhereSQL(xorParts[0], forEachPath, valExpr, sysExpr, dialect)
		rSub, okR := forEachElemWhereSQL(xorParts[1], forEachPath, valExpr, sysExpr, dialect)
		if okL && okR {
			return fmt.Sprintf("((%s) <> (%s))", lSub, rSub), true
		}
	}
	if andParts := splitTopLevelBooleanWord(c, "and"); len(andParts) > 1 {
		compiled := make([]string, 0, len(andParts))
		for _, part := range andParts {
			sub, ok := forEachElemWhereSQL(part, forEachPath, valExpr, sysExpr, dialect)
			if !ok {
				return "", false
			}
			compiled = append(compiled, sub)
		}
		return "(" + strings.Join(compiled, " AND ") + ")", true
	}

	if rootPred, okRoot := stripRootResourceEnvPrefix(c); okRoot && isPureRootWhereExpr(c) {
		if dialect == "doris" {
			if wSQL := dorisZeroJSONWhereExpr(rootPred, true); wSQL != "" {
				return wSQL, true
			}
		} else {
			if wSQL := spidxZeroJSONWhereExprForDialect(rootPred, dialect); wSQL != "" {
				return wSQL, true
			}
		}
	}

	fe := strings.TrimSpace(forEachPath)
	if fe != "" {
		if strings.HasPrefix(c, fe+".") {
			c = strings.TrimSpace(c[len(fe)+1:])
		} else if c == fe {
			c = "$this"
		} else if strings.HasPrefix(c, fe+" ") {
			c = "$this" + c[len(fe):]
		}
	}
	if strings.HasPrefix(c, "split(") || strings.HasPrefix(c, "toChars()") {
		c = "$this." + c
	}

	if targetType, rest, okRefKey := parseForEachGetReferenceKey(c); okRefKey {
		keyExpr := valExpr
		if targetType != "" {
			escapedType := strings.ReplaceAll(targetType, "'", "''")
			keyExpr = fmt.Sprintf("CASE WHEN %s = '%s' THEN %s ELSE NULL END", sysExpr, escapedType, valExpr)
		}
		if rest == ".exists()" || rest == ".hasValue()" {
			if targetType != "" {
				escapedType := strings.ReplaceAll(targetType, "'", "''")
				return fmt.Sprintf("(%s = '%s' AND %s IS NOT NULL AND %s <> '')", sysExpr, escapedType, valExpr, valExpr), true
			}
			return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", valExpr, valExpr), true
		}
		if rest == ".empty()" {
			if targetType != "" {
				escapedType := strings.ReplaceAll(targetType, "'", "''")
				return fmt.Sprintf("(%s IS NULL OR %s <> '%s' OR %s IS NULL OR %s = '')", sysExpr, sysExpr, escapedType, valExpr, valExpr), true
			}
			return fmt.Sprintf("(%s IS NULL OR %s = '')", valExpr, valExpr), true
		}
		refKeyPred := "$this" + rest
		if rest != "" && rest[0] != '.' && rest[0] != '=' && rest[0] != '!' && rest[0] != '~' {
			refKeyPred = "$this " + rest
		}
		if sqlPred, ok := buildElemWherePredicateSQL(refKeyPred, keyExpr, dialect, false); ok {
			return sqlPred, true
		}
	}

	if c == "system.exists()" || c == "system.hasValue()" || c == "type.exists()" || c == "type.hasValue()" {
		return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", sysExpr, sysExpr), true
	}
	if c == "system.empty()" || c == "type.empty()" {
		return fmt.Sprintf("(%s IS NULL OR %s = '')", sysExpr, sysExpr), true
	}
	for _, sysField := range []string{"system", "type"} {
		if strings.HasPrefix(c, sysField) && (len(c) == len(sysField) || c[len(sysField)] == '.' || c[len(sysField)] == ' ' || c[len(sysField)] == '=' || c[len(sysField)] == '!' || c[len(sysField)] == '~') {
			sysPred := "$this" + c[len(sysField):]
			if sqlPred, ok := buildElemWherePredicateSQL(sysPred, sysExpr, dialect, false); ok {
				return sqlPred, true
			}
		}
	}
	if strings.HasPrefix(c, "reference") && (len(c) == len("reference") || c[len("reference")] == '.' || c[len("reference")] == ' ' || c[len("reference")] == '=' || c[len("reference")] == '!' || c[len("reference")] == '~') {
		refExpr := valExpr
		if isForEachRefTargetValExpr(valExpr) {
			refExpr = forEachRefFullExpr(valExpr, sysExpr, dialect)
		}
		if c == "reference.exists()" || c == "reference.hasValue()" {
			return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", valExpr, valExpr), true
		}
		if c == "reference.empty()" {
			return fmt.Sprintf("(%s IS NULL OR %s = '')", valExpr, valExpr), true
		}
		refPred := "$this" + c[len("reference"):]
		if sqlPred, ok := buildElemWherePredicateSQL(refPred, refExpr, dialect, false); ok {
			return sqlPred, true
		}
	}

	switch c {
	case "$this.exists()", "$this.hasValue()", "value.exists()", "value.hasValue()", "code.exists()", "code.hasValue()", "family.exists()", "family.hasValue()", "given.exists()", "given.hasValue()", "text.exists()", "display.exists()":
		return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", valExpr, valExpr), true
	case "$this.empty()", "value.empty()", "code.empty()", "family.empty()", "given.empty()", "text.empty()", "display.empty()":
		return fmt.Sprintf("(%s IS NULL OR %s = '')", valExpr, valExpr), true
	}

	norm := replaceForEachFieldRefsWithThis(c)
	if sqlPred, ok := buildElemWherePredicateSQL(norm, valExpr, dialect, false); ok {
		return sqlPred, true
	}
	if sqlPred, ok := buildForEachCompositeWhereSQL(c, valExpr, sysExpr, dialect); ok {
		return sqlPred, true
	}
	return "", false
}

func isSplitOrToCharsBoolChainExpr(c string) bool {
	if !strings.Contains(c, ".split(") && !strings.Contains(c, ".toChars()") {
		return false
	}
	for _, suf := range []string{".exists()", ".empty()", ".allTrue()", ".anyTrue()", ".allFalse()", ".anyFalse()"} {
		if strings.HasSuffix(c, suf) {
			return true
		}
	}
	for _, call := range []string{".exists(", ".all(", ".subsetOf(", ".supersetOf("} {
		if strings.Contains(c, call) && strings.HasSuffix(c, ")") {
			return true
		}
	}
	return false
}

func buildForEachCompositeWhereSQL(c, valExpr, sysExpr, dialect string) (string, bool) {
	if isSplitOrToCharsBoolChainExpr(c) {
		if baseExpr, transforms, okChain := splitTrailingElemMethodChain(c); okChain {
			if baseSQL, okB := forEachElemSelectSQL(baseExpr, valExpr, sysExpr, dialect); okB {
				return applySpidxElemTransforms(baseSQL, transforms, dialect), true
			}
		}
	}
	for _, exSuf := range []string{".exists()", ".hasValue()"} {
		if strings.HasSuffix(c, exSuf) {
			if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:len(c)-len(exSuf)]), valExpr, sysExpr, dialect); okL {
				return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", lhsSQL, lhsSQL), true
			}
		}
	}
	if strings.HasSuffix(c, ".empty()") {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:len(c)-len(".empty()")]), valExpr, sysExpr, dialect); okL {
			return fmt.Sprintf("(%s IS NULL OR %s = '')", lhsSQL, lhsSQL), true
		}
	}
	if strings.HasSuffix(c, ".toBoolean()") || strings.HasSuffix(c, ".isDistinct()") || (strings.Contains(c, ".convertsTo") && strings.HasSuffix(c, ")")) || (strings.Contains(c, ".comparable(") && strings.HasSuffix(c, ")")) {
		if lhsSQL, okL := forEachElemSelectSQL(c, valExpr, sysExpr, dialect); okL {
			return lhsSQL, true
		}
	}
	if inLHS, inVals, okIn := parseTopLevelInOp(c); okIn {
		if lhsSQL, okL := forEachElemSelectSQL(inLHS, valExpr, sysExpr, dialect); okL {
			quotedVals := make([]string, 0, len(inVals))
			for _, v := range inVals {
				quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
			}
			return fmt.Sprintf("%s IN (%s)", lhsSQL, strings.Join(quotedVals, ", ")), true
		}
	}
	if contRHS, contVals, okContains := parseTopLevelContainsOp(c); okContains {
		if rhsSQL, okR := forEachElemSelectSQL(contRHS, valExpr, sysExpr, dialect); okR {
			quotedVals := make([]string, 0, len(contVals))
			for _, v := range contVals {
				quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
			}
			return fmt.Sprintf("%s IN (%s)", rhsSQL, strings.Join(quotedVals, ", ")), true
		}
	}
	if idx := strings.LastIndex(c, ".startsWith("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".startsWith(")-1) == len(c)-1 {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".startsWith("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%s%%'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".endsWith("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".endsWith(")-1) == len(c)-1 {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".endsWith("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%%%s'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".contains("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".contains(")-1) == len(c)-1 {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".contains("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			return fmt.Sprintf("%s LIKE '%%%s%%'", lhsSQL, escapedArg), true
		}
	}
	if idx := strings.LastIndex(c, ".matchesFull("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".matchesFull(")-1) == len(c)-1 {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".matchesFull("):len(c)-1]), "'\"")
			rawArg = strings.TrimPrefix(strings.TrimSuffix(rawArg, "$"), "^")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			switch dialect {
			case "doris":
				return fmt.Sprintf("REGEXP(%s, '^%s$')", lhsSQL, escapedArg), true
			case "sqlite":
				return fmt.Sprintf("%s REGEXP '^%s$'", lhsSQL, escapedArg), true
			default:
				return fmt.Sprintf("%s ~ '^%s$'", lhsSQL, escapedArg), true
			}
		}
	}
	if idx := strings.LastIndex(c, ".matches("); idx != -1 && strings.HasSuffix(c, ")") && findMatchingCloseParen(c, idx+len(".matches(")-1) == len(c)-1 {
		if lhsSQL, okL := forEachElemSelectSQL(strings.TrimSpace(c[:idx]), valExpr, sysExpr, dialect); okL {
			rawArg := strings.Trim(strings.TrimSpace(c[idx+len(".matches("):len(c)-1]), "'\"")
			escapedArg := strings.ReplaceAll(rawArg, "'", "''")
			switch dialect {
			case "doris":
				return fmt.Sprintf("REGEXP(%s, '%s')", lhsSQL, escapedArg), true
			case "sqlite":
				return fmt.Sprintf("%s REGEXP '%s'", lhsSQL, escapedArg), true
			default:
				return fmt.Sprintf("%s ~ '%s'", lhsSQL, escapedArg), true
			}
		}
	}
	if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(c); okComp {
		if lhsSQL, okL := forEachElemSelectSQL(cLHS, valExpr, sysExpr, dialect); okL {
			trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
			escapedRHS := strings.ReplaceAll(trimmedRHS, "'", "''")
			if cOp == "~" || cOp == "!~" {
				cmpOp := "="
				if cOp == "!~" {
					cmpOp = "<>"
				}
				if !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
						return fmt.Sprintf("ROUND(%s, 4) %s ROUND(%s, 4)", lhsSQL, cmpOp, trimmedRHS), true
					}
				}
				return fmt.Sprintf("LOWER(TRIM(%s)) %s LOWER(TRIM('%s'))", lhsSQL, cmpOp, escapedRHS), true
			}
			sqlOp := cOp
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			if !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
				if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
					return fmt.Sprintf("%s %s %s", lhsSQL, sqlOp, trimmedRHS), true
				}
				if rhsSQL, okR := forEachElemSelectSQL(cRHS, valExpr, sysExpr, dialect); okR {
					return fmt.Sprintf("%s %s %s", lhsSQL, sqlOp, rhsSQL), true
				}
			}
			return fmt.Sprintf("%s %s '%s'", lhsSQL, sqlOp, escapedRHS), true
		}
	}
	return "", false
}

func dorisZeroJSONForEachColumnExprWithAlias(fhirPath, forEachPath string, aliasIdx int, isCore bool) (string, string) {
	p := strings.TrimSpace(fhirPath)
	fe := strings.TrimSpace(forEachPath)
	if fe != "" && aliasIdx > 0 && (p == fe || strings.HasPrefix(p, fe+".")) {
		_, tokAlias := forEachDorisAliases(aliasIdx)
		valExpr, sysExpr := dorisForEachTokenExprsWithAlias(fe, aliasIdx)
		tail := "$this"
		if strings.HasPrefix(p, fe+".") {
			tail = strings.TrimSpace(p[len(fe)+1:])
		}
		if sqlExpr, ok := forEachElemSelectSQL(tail, valExpr, sysExpr, "doris"); ok {
			return sqlExpr, tokAlias
		}
		return valExpr, tokAlias
	}
	return dorisZeroJSONColumnExpr(fhirPath, isCore)
}

func spidxZeroJSONForEachColumnExprWithAlias(fhirPath, forEachPath string, aliasIdx int, dialect string) (string, string) {
	p := strings.TrimSpace(fhirPath)
	fe := strings.TrimSpace(forEachPath)
	if fe != "" && aliasIdx > 0 && (p == fe || strings.HasPrefix(p, fe+".")) {
		feTable := "spidx_token"
		if isModifiedForEachCollectionPath(fe) {
			_, feTable = buildSpidxForEachSubquery(fe, dialect)
		} else if _, okRef := isReferenceForEachPath(fe); okRef {
			feTable = "spidx_reference"
		} else if strings.HasPrefix(fe, "name") || fe == "given" || fe == "family" || strings.HasPrefix(fe, "address") {
			feTable = "spidx_string"
		}
		valExpr, sysExpr := spidxForEachTokenExprsWithAlias(fe, dialect, aliasIdx)
		tail := "$this"
		if strings.HasPrefix(p, fe+".") {
			tail = strings.TrimSpace(p[len(fe)+1:])
		}
		if sqlExpr, ok := forEachElemSelectSQL(tail, valExpr, sysExpr, dialect); ok {
			return sqlExpr, feTable
		}
		return valExpr, feTable
	}
	return spidxZeroJSONColumnExpr(fhirPath, dialect)
}

func forEachElemCollectionSQL(tail, valExpr, sysExpr, dialect string) (string, bool) {
	t := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(stripDiagnosticFHIRPathCalls(tail))))
	if t == "" {
		return "", false
	}
	if strings.HasPrefix(t, "split(") || strings.HasPrefix(t, "toChars()") {
		t = "$this." + t
	}
	if isPureRootResourceExpr(t) {
		rootTail, _ := stripRootResourceEnvPrefix(t)
		if dialect == "doris" {
			sqlExpr, _ := dorisZeroJSONCollectionColumnExpr(rootTail)
			return sqlExpr, true
		}
		sqlExpr, _ := spidxZeroJSONCollectionColumnExpr(rootTail, dialect)
		return sqlExpr, true
	}
	if chain, okChain := parseSplitOrToCharsChain(t); okChain {
		if baseSQL, okB := forEachElemSelectSQL(chain.basePath, valExpr, sysExpr, dialect); okB {
			tr := chain.toTransform("splitChainArray", "", 0)
			switch dialect {
			case "doris":
				return buildDorisSplitChainArray(baseSQL, tr), true
			case "sqlite":
				_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, "sqlite")
				return fmt.Sprintf("(SELECT json_group_array(sub.u) FROM (%s) sub)", subQ), true
			default:
				if !chain.hasMods() {
					if chain.isToChars {
						return fmt.Sprintf("REGEXP_SPLIT_TO_ARRAY(%s, '')", baseSQL), true
					}
					escapedSep := strings.ReplaceAll(chain.splitSep, "'", "''")
					return fmt.Sprintf("STRING_TO_ARRAY(%s, '%s')", baseSQL, escapedSep), true
				}
				_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, "postgres")
				emptyArr := "ARRAY[]::text[]"
				if chain.isNumProj {
					emptyArr = "ARRAY[]::double precision[]"
				} else if chain.isBoolProj {
					emptyArr = "ARRAY[]::boolean[]"
				}
				return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(sub.u), %s) FROM (%s) sub)", emptyArr, subQ), true
			}
		}
	}
	return "", false
}

func dorisZeroJSONForEachCollectionColumnExprWithAlias(fhirPath, forEachPath string, aliasIdx int, isCore bool) (string, string) {
	p := strings.TrimSpace(fhirPath)
	fe := strings.TrimSpace(forEachPath)
	if fe != "" && aliasIdx > 0 {
		_, tokAlias := forEachDorisAliases(aliasIdx)
		valExpr, sysExpr := dorisForEachTokenExprsWithAlias(fe, aliasIdx)
		tail := p
		if p == fe {
			tail = "$this"
		} else if strings.HasPrefix(p, fe+".") {
			tail = strings.TrimSpace(p[len(fe)+1:])
		}
		if sqlExpr, ok := forEachElemCollectionSQL(tail, valExpr, sysExpr, "doris"); ok {
			return sqlExpr, tokAlias + "[]"
		}
	}
	return dorisZeroJSONCollectionColumnExprWithCore(fhirPath, isCore)
}

func spidxZeroJSONForEachCollectionColumnExprWithAlias(fhirPath, forEachPath string, aliasIdx int, dialect string) (string, string) {
	p := strings.TrimSpace(fhirPath)
	fe := strings.TrimSpace(forEachPath)
	if fe != "" && aliasIdx > 0 {
		feTable := "spidx_token"
		if isModifiedForEachCollectionPath(fe) {
			_, feTable = buildSpidxForEachSubquery(fe, dialect)
		} else if _, okRef := isReferenceForEachPath(fe); okRef {
			feTable = "spidx_reference"
		} else if strings.HasPrefix(fe, "name") || fe == "given" || fe == "family" || strings.HasPrefix(fe, "address") {
			feTable = "spidx_string"
		}
		valExpr, sysExpr := spidxForEachTokenExprsWithAlias(fe, dialect, aliasIdx)
		tail := p
		if p == fe {
			tail = "$this"
		} else if strings.HasPrefix(p, fe+".") {
			tail = strings.TrimSpace(p[len(fe)+1:])
		}
		if sqlExpr, ok := forEachElemCollectionSQL(tail, valExpr, sysExpr, dialect); ok {
			return sqlExpr, feTable + "[]"
		}
	}
	return spidxZeroJSONCollectionColumnExpr(fhirPath, dialect)
}
