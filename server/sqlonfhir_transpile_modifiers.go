package server

import (
	"fmt"
	"strconv"
	"strings"
)

type spidxCollectionModifiers struct {
	basePath       string
	isDistinct     bool
	sortDir        string
	sortName       string
	isTail         bool
	hasSkip        bool
	hasTake        bool
	offset         int
	takeLimit      int
	elemTransforms []spidxElemTransform
	tag            string
}

func (m spidxCollectionModifiers) hasSubqueryMods() bool {
	return m.sortDir != "" || m.isTail || m.hasSkip || m.hasTake || len(m.elemTransforms) > 0
}

func (m spidxCollectionModifiers) hasAnyMods() bool {
	return m.isDistinct || m.hasSubqueryMods()
}

func isNumericTransformKind(kind string) bool {
	switch kind {
	case "length", "indexOf", "precision", "splitCount", "toCharsCount", "splitDistinctCount", "toCharsDistinctCount", "splitTailCount", "toCharsTailCount", "splitChainCount", "splitChainSum", "splitChainAvg", "splitChainAggregate", "lowBoundary", "highBoundary", "toInteger", "toDecimal", "toQuantity", "abs", "ceiling", "floor", "truncate", "round", "sqrt", "exp", "ln", "log", "power", "selectNumeric":
		return true
	default:
		return false
	}
}

func parseTrailingSplitCall(s string) (string, string, bool) {
	trimmed := strings.TrimSpace(s)
	idx := strings.LastIndex(trimmed, ".split(")
	if idx == -1 || !strings.HasSuffix(trimmed, ")") || findMatchingCloseParen(trimmed, idx+len(".split(")-1) != len(trimmed)-1 {
		return "", "", false
	}
	rawSep := strings.Trim(strings.TrimSpace(trimmed[idx+len(".split("):len(trimmed)-1]), "'\"")
	return strings.TrimSpace(trimmed[:idx]), rawSep, true
}

func (m spidxCollectionModifiers) isNumericElemTransform() bool {
	for i := len(m.elemTransforms) - 1; i >= 0; i-- {
		tr := m.elemTransforms[i]
		if tr.kind == "where" {
			continue
		}
		if tr.kind == "splitChainAggregate" {
			return !strings.HasPrefix(strings.TrimSpace(tr.aggInit), "'")
		}
		if tr.isNumProj && (tr.kind == "splitChainMin" || tr.kind == "splitChainMax" || tr.kind == "splitChainElem" || tr.kind == "splitChainLast") {
			return true
		}
		return isNumericTransformKind(tr.kind)
	}
	return false
}

func parseSpidxCollectionModifiers(fhirPath string) spidxCollectionModifiers {
	cur := normalizePolymorphicFHIRPath(strings.TrimSpace(fhirPath))
	var mods spidxCollectionModifiers
	var tagParts []string
	for {
		if strings.HasSuffix(cur, ".distinct()") {
			mods.isDistinct = true
			tagParts = append([]string{".distinct"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".distinct()")])
			continue
		}
		if strings.HasSuffix(cur, ".sort()") {
			mods.sortDir = "ASC"
			mods.sortName = "sort"
			tagParts = append([]string{".sort"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sort()")])
			continue
		}
		if strings.HasSuffix(cur, ".sortDesc()") {
			mods.sortDir = "DESC"
			mods.sortName = "sortDesc"
			tagParts = append([]string{".sortDesc"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sortDesc()")])
			continue
		}
		if strings.HasSuffix(cur, ".tail()") {
			mods.isTail = true
			mods.offset++
			tagParts = append([]string{".tail"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".tail()")])
			continue
		}
		if idx := strings.LastIndex(cur, ".skip("); idx != -1 && strings.HasSuffix(cur, ")") && !strings.Contains(cur[idx+len(".skip("):len(cur)-1], ").") {
			if n, err := strconv.Atoi(strings.TrimSpace(cur[idx+len(".skip(") : len(cur)-1])); err == nil && n >= 0 {
				mods.hasSkip = true
				mods.offset += n
				tagParts = append([]string{".skip"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".take("); idx != -1 && strings.HasSuffix(cur, ")") && !strings.Contains(cur[idx+len(".take("):len(cur)-1], ").") {
			if n, err := strconv.Atoi(strings.TrimSpace(cur[idx+len(".take(") : len(cur)-1])); err == nil && n >= 0 {
				if !mods.hasTake || n < mods.takeLimit {
					mods.takeLimit = n
				}
				mods.hasTake = true
				tagParts = append([]string{".take"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if strings.HasSuffix(cur, ".lower()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "lower"}}, mods.elemTransforms...)
			tagParts = append([]string{".lower"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".lower()")])
			continue
		}
		if strings.HasSuffix(cur, ".upper()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "upper"}}, mods.elemTransforms...)
			tagParts = append([]string{".upper"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".upper()")])
			continue
		}
		if strings.HasSuffix(cur, ".trim()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "trim"}}, mods.elemTransforms...)
			tagParts = append([]string{".trim"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".trim()")])
			continue
		}
		if strings.HasSuffix(cur, ".length()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "length"}}, mods.elemTransforms...)
			tagParts = append([]string{".length"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".length()")])
			continue
		}
		if strings.HasSuffix(cur, ".toInteger()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toInteger"}}, mods.elemTransforms...)
			tagParts = append([]string{".toInteger"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toInteger()")])
			continue
		}
		if strings.HasSuffix(cur, ".toDecimal()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toDecimal"}}, mods.elemTransforms...)
			tagParts = append([]string{".toDecimal"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toDecimal()")])
			continue
		}
		if strings.HasSuffix(cur, ".toString()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toString"}}, mods.elemTransforms...)
			tagParts = append([]string{".toString"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toString()")])
			continue
		}
		if strings.HasSuffix(cur, ".toBoolean()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toBoolean"}}, mods.elemTransforms...)
			tagParts = append([]string{".toBoolean"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toBoolean()")])
			continue
		}
		if strings.HasSuffix(cur, ".precision()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "precision"}}, mods.elemTransforms...)
			tagParts = append([]string{".precision"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".precision()")])
			continue
		}
		if strings.HasSuffix(cur, ".toDate()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toDate"}}, mods.elemTransforms...)
			tagParts = append([]string{".toDate"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toDate()")])
			continue
		}
		if strings.HasSuffix(cur, ".toDateTime()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toDateTime"}}, mods.elemTransforms...)
			tagParts = append([]string{".toDateTime"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toDateTime()")])
			continue
		}
		if strings.HasSuffix(cur, ".toTime()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toTime"}}, mods.elemTransforms...)
			tagParts = append([]string{".toTime"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".toTime()")])
			continue
		}
		if bBase, isHigh, precArg, okBound := parseBoundaryCall(cur); okBound {
			kind := "lowBoundary"
			tag := ".lowBoundary"
			if isHigh {
				kind = "highBoundary"
				tag = ".highBoundary"
			}
			mods.elemTransforms = append([]spidxElemTransform{{kind: kind, arg1: precArg}}, mods.elemTransforms...)
			tagParts = append([]string{tag}, tagParts...)
			cur = bBase
			continue
		}
		if idx := strings.LastIndex(cur, ".comparable("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".comparable(")-1) == len(cur)-1 {
			unitArg := strings.Trim(strings.TrimSpace(cur[idx+len(".comparable("):len(cur)-1]), "'\"")
			mods.elemTransforms = append([]spidxElemTransform{{kind: "comparable", arg1: unitArg}}, mods.elemTransforms...)
			tagParts = append([]string{".comparable"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".toQuantity("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".toQuantity(")-1) == len(cur)-1 {
			unitArg := strings.Trim(strings.TrimSpace(cur[idx+len(".toQuantity("):len(cur)-1]), "'\"")
			mods.elemTransforms = append([]spidxElemTransform{{kind: "toQuantity", arg1: unitArg}}, mods.elemTransforms...)
			tagParts = append([]string{".toQuantity"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".convertsToQuantity("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".convertsToQuantity(")-1) == len(cur)-1 {
			unitArg := strings.Trim(strings.TrimSpace(cur[idx+len(".convertsToQuantity("):len(cur)-1]), "'\"")
			mods.elemTransforms = append([]spidxElemTransform{{kind: "convertsToQuantity", arg1: unitArg}}, mods.elemTransforms...)
			tagParts = append([]string{".convertsToQuantity"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		matchedConv := false
		for _, convSpec := range []struct {
			suffix string
			kind   string
			tag    string
		}{
			{".convertsToBoolean()", "convertsToBoolean", ".convertsToBoolean"},
			{".convertsToInteger()", "convertsToInteger", ".convertsToInteger"},
			{".convertsToDecimal()", "convertsToDecimal", ".convertsToDecimal"},
			{".convertsToString()", "convertsToString", ".convertsToString"},
			{".convertsToDate()", "convertsToDate", ".convertsToDate"},
			{".convertsToDateTime()", "convertsToDateTime", ".convertsToDateTime"},
			{".convertsToTime()", "convertsToTime", ".convertsToTime"},
		} {
			if strings.HasSuffix(cur, convSpec.suffix) {
				mods.elemTransforms = append([]spidxElemTransform{{kind: convSpec.kind}}, mods.elemTransforms...)
				tagParts = append([]string{convSpec.tag}, tagParts...)
				cur = strings.TrimSpace(cur[:len(cur)-len(convSpec.suffix)])
				matchedConv = true
				break
			}
		}
		if matchedConv {
			continue
		}
		if subBase, subIdx, okSub := parseTrailingSubscriptIndex(cur); okSub {
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(subBase); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitIndex", arg1: rawSep, int1: subIdx}}, mods.elemTransforms...)
				tagParts = append([]string{fmt.Sprintf(".split[%d]", subIdx)}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(subBase, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsIndex", int1: subIdx}}, mods.elemTransforms...)
				tagParts = append([]string{fmt.Sprintf(".toChars[%d]", subIdx)}, tagParts...)
				cur = strings.TrimSpace(subBase[:len(subBase)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(subBase); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainElem", "", subIdx)}, mods.elemTransforms...)
				tagParts = append([]string{fmt.Sprintf("%s[%d]", chain.baseTag(), subIdx)}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".single()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".single()")])
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitFirst", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.single"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsFirst"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.single"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainElem", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".single"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".isDistinct()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".isDistinct()")])
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitIsDistinct", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.isDistinct"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsIsDistinct"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.isDistinct"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainIsDistinct", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".isDistinct"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".first()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".first()")])
			if strings.HasSuffix(prefix, ".tail()") {
				subPrefix := strings.TrimSpace(prefix[:len(prefix)-len(".tail()")])
				if splitBase, rawSep, okSplit := parseTrailingSplitCall(subPrefix); okSplit {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "splitIndex", arg1: rawSep, int1: 1}}, mods.elemTransforms...)
					tagParts = append([]string{".split.tail.first"}, tagParts...)
					cur = splitBase
					continue
				}
				if strings.HasSuffix(subPrefix, ".toChars()") {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsIndex", int1: 1}}, mods.elemTransforms...)
					tagParts = append([]string{".toChars.tail.first"}, tagParts...)
					cur = strings.TrimSpace(subPrefix[:len(subPrefix)-len(".toChars()")])
					continue
				}
			}
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitFirst", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.first"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsFirst"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.first"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainElem", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".first"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".last()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".last()")])
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitLast", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.last"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsLast"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.last"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainLast", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".last"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if strings.HasSuffix(cur, ".count()") {
			prefix := strings.TrimSpace(cur[:len(cur)-len(".count()")])
			if strings.HasSuffix(prefix, ".distinct()") {
				subPrefix := strings.TrimSpace(prefix[:len(prefix)-len(".distinct()")])
				if splitBase, rawSep, okSplit := parseTrailingSplitCall(subPrefix); okSplit {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "splitDistinctCount", arg1: rawSep}}, mods.elemTransforms...)
					tagParts = append([]string{".split.distinct.count"}, tagParts...)
					cur = splitBase
					continue
				}
				if strings.HasSuffix(subPrefix, ".toChars()") {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsDistinctCount"}}, mods.elemTransforms...)
					tagParts = append([]string{".toChars.distinct.count"}, tagParts...)
					cur = strings.TrimSpace(subPrefix[:len(subPrefix)-len(".toChars()")])
					continue
				}
			}
			if strings.HasSuffix(prefix, ".tail()") {
				subPrefix := strings.TrimSpace(prefix[:len(prefix)-len(".tail()")])
				if splitBase, rawSep, okSplit := parseTrailingSplitCall(subPrefix); okSplit {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "splitTailCount", arg1: rawSep}}, mods.elemTransforms...)
					tagParts = append([]string{".split.tail.count"}, tagParts...)
					cur = splitBase
					continue
				}
				if strings.HasSuffix(subPrefix, ".toChars()") {
					mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsTailCount"}}, mods.elemTransforms...)
					tagParts = append([]string{".toChars.tail.count"}, tagParts...)
					cur = strings.TrimSpace(subPrefix[:len(subPrefix)-len(".toChars()")])
					continue
				}
			}
			if splitBase, rawSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitCount", arg1: rawSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.count"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsCount"}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.count"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainCount", "", 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".count"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		if jIdx := strings.LastIndex(cur, ".join("); jIdx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, jIdx+len(".join(")-1) == len(cur)-1 {
			prefix := strings.TrimSpace(cur[:jIdx])
			rawJoinSep := strings.Trim(strings.TrimSpace(cur[jIdx+len(".join("):len(cur)-1]), "'\"")
			for _, subMod := range []struct {
				suffix    string
				splitKind string
				splitTag  string
				charsKind string
				charsTag  string
			}{
				{".distinct()", "splitDistinctJoin", ".split.distinct.join", "toCharsDistinctJoin", ".toChars.distinct.join"},
				{".sort()", "splitSortJoin", ".split.sort.join", "toCharsSortJoin", ".toChars.sort.join"},
				{".sortDesc()", "splitSortDescJoin", ".split.sortDesc.join", "toCharsSortDescJoin", ".toChars.sortDesc.join"},
				{".tail()", "splitTailJoin", ".split.tail.join", "toCharsTailJoin", ".toChars.tail.join"},
			} {
				if strings.HasSuffix(prefix, subMod.suffix) {
					subPrefix := strings.TrimSpace(prefix[:len(prefix)-len(subMod.suffix)])
					if splitBase, rawSplitSep, okSplit := parseTrailingSplitCall(subPrefix); okSplit {
						mods.elemTransforms = append([]spidxElemTransform{{kind: subMod.splitKind, arg1: rawSplitSep, arg2: rawJoinSep}}, mods.elemTransforms...)
						tagParts = append([]string{subMod.splitTag}, tagParts...)
						cur = splitBase
						prefix = ""
						break
					}
					if strings.HasSuffix(subPrefix, ".toChars()") {
						mods.elemTransforms = append([]spidxElemTransform{{kind: subMod.charsKind, arg1: rawJoinSep}}, mods.elemTransforms...)
						tagParts = append([]string{subMod.charsTag}, tagParts...)
						cur = strings.TrimSpace(subPrefix[:len(subPrefix)-len(".toChars()")])
						prefix = ""
						break
					}
				}
			}
			if prefix == "" {
				continue
			}
			if splitBase, rawSplitSep, okSplit := parseTrailingSplitCall(prefix); okSplit {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "splitJoin", arg1: rawSplitSep, arg2: rawJoinSep}}, mods.elemTransforms...)
				tagParts = append([]string{".split.join"}, tagParts...)
				cur = splitBase
				continue
			}
			if strings.HasSuffix(prefix, ".toChars()") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "toCharsJoin", arg1: rawJoinSep}}, mods.elemTransforms...)
				tagParts = append([]string{".toChars.join"}, tagParts...)
				cur = strings.TrimSpace(prefix[:len(prefix)-len(".toChars()")])
				continue
			}
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && chain.hasMods() {
				mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainJoin", rawJoinSep, 0)}, mods.elemTransforms...)
				tagParts = append([]string{chain.baseTag() + ".join"}, tagParts...)
				cur = chain.basePath
				continue
			}
		}
		matchedChainTerm := false
		for _, chainTerm := range []struct {
			suffix string
			kind   string
			tag    string
		}{
			{".exists()", "splitChainExists", ".exists"},
			{".empty()", "splitChainEmpty", ".empty"},
			{".allTrue()", "splitChainAllTrue", ".allTrue"},
			{".anyTrue()", "splitChainAnyTrue", ".anyTrue"},
			{".allFalse()", "splitChainAllFalse", ".allFalse"},
			{".anyFalse()", "splitChainAnyFalse", ".anyFalse"},
			{".sum()", "splitChainSum", ".sum"},
			{".avg()", "splitChainAvg", ".avg"},
			{".min()", "splitChainMin", ".min"},
			{".max()", "splitChainMax", ".max"},
		} {
			if strings.HasSuffix(cur, chainTerm.suffix) {
				prefix := strings.TrimSpace(cur[:len(cur)-len(chainTerm.suffix)])
				if chain, okChain := parseSplitOrToCharsChain(prefix); okChain {
					mods.elemTransforms = append([]spidxElemTransform{chain.toTransform(chainTerm.kind, "", 0)}, mods.elemTransforms...)
					tagParts = append([]string{chain.baseTag() + chainTerm.tag}, tagParts...)
					cur = chain.basePath
					matchedChainTerm = true
					break
				}
			}
		}
		if matchedChainTerm {
			continue
		}
		for _, relSpec := range []struct {
			call string
			kind string
			tag  string
		}{
			{".subsetOf(", "splitChainSubsetOf", ".subsetOf"},
			{".supersetOf(", "splitChainSupersetOf", ".supersetOf"},
		} {
			if idx := strings.LastIndex(cur, relSpec.call); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(relSpec.call)-1) == len(cur)-1 {
				lhsStr := strings.TrimSpace(cur[:idx])
				rhsStr := strings.TrimSpace(cur[idx+len(relSpec.call) : len(cur)-1])
				if lhsChain, okL := parseSplitOrToCharsChain(lhsStr); okL {
					if rhsChain, okR := parseCompatSplitOrToCharsChain(rhsStr, lhsChain.basePath); okR {
						tr := lhsChain.toTransform(relSpec.kind, "", 0)
						tr.setOther = &rhsChain
						mods.elemTransforms = append([]spidxElemTransform{tr}, mods.elemTransforms...)
						tagParts = append([]string{lhsChain.baseTag() + relSpec.tag}, tagParts...)
						cur = lhsChain.basePath
						matchedChainTerm = true
						break
					}
				}
			}
		}
		if matchedChainTerm {
			continue
		}
		if idx := strings.LastIndex(cur, ".exists("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".exists(")-1) == len(cur)-1 {
			crit := strings.TrimSpace(cur[idx+len(".exists(") : len(cur)-1])
			if crit != "" && strings.Contains(crit, "$this") {
				prefix := strings.TrimSpace(cur[:idx])
				if chain, okChain := parseSplitOrToCharsChain(prefix); okChain {
					if _, okPred := buildElemWherePredicateSQL(crit, "x", "postgres", chain.isNumProj); okPred {
						mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainExistsCrit", crit, 0)}, mods.elemTransforms...)
						tagParts = append([]string{chain.baseTag() + ".exists"}, tagParts...)
						cur = chain.basePath
						continue
					}
				}
			}
		}
		if idx := strings.LastIndex(cur, ".all("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".all(")-1) == len(cur)-1 {
			crit := strings.TrimSpace(cur[idx+len(".all(") : len(cur)-1])
			if crit != "" && strings.Contains(crit, "$this") {
				prefix := strings.TrimSpace(cur[:idx])
				if chain, okChain := parseSplitOrToCharsChain(prefix); okChain {
					if _, okPred := buildElemWherePredicateSQL(crit, "x", "postgres", chain.isNumProj); okPred {
						mods.elemTransforms = append([]spidxElemTransform{chain.toTransform("splitChainAll", crit, 0)}, mods.elemTransforms...)
						tagParts = append([]string{chain.baseTag() + ".all"}, tagParts...)
						cur = chain.basePath
						continue
					}
				}
			}
		}
		if idx := strings.LastIndex(cur, ".aggregate("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".aggregate(")-1) == len(cur)-1 {
			args := splitTopLevelCommaArgs(cur[idx+len(".aggregate(") : len(cur)-1])
			if len(args) >= 1 {
				prefix := strings.TrimSpace(cur[:idx])
				if chain, okChain := parseSplitOrToCharsChain(prefix); okChain {
					aggExpr := strings.TrimSpace(args[0])
					initVal := "0"
					if len(args) >= 2 && strings.TrimSpace(args[1]) != "" {
						initVal = strings.TrimSpace(args[1])
					}
					tr := chain.toTransform("splitChainAggregate", aggExpr, 0)
					tr.aggInit = initVal
					mods.elemTransforms = append([]spidxElemTransform{tr}, mods.elemTransforms...)
					tagParts = append([]string{chain.baseTag() + ".aggregate"}, tagParts...)
					cur = chain.basePath
					continue
				}
			}
		}
		if idx := strings.LastIndex(cur, ".indexOf("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".indexOf(")-1) == len(cur)-1 {
			rawSub := strings.Trim(strings.TrimSpace(cur[idx+len(".indexOf("):len(cur)-1]), "'\"")
			mods.elemTransforms = append([]spidxElemTransform{{kind: "indexOf", arg1: rawSub}}, mods.elemTransforms...)
			tagParts = append([]string{".indexOf"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".replaceMatches("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".replaceMatches(")-1) == len(cur)-1 {
			args := splitTopLevelCommaArgs(cur[idx+len(".replaceMatches(") : len(cur)-1])
			if len(args) == 2 {
				pat := strings.Trim(strings.TrimSpace(args[0]), "'\"")
				sub := strings.Trim(strings.TrimSpace(args[1]), "'\"")
				mods.elemTransforms = append([]spidxElemTransform{{kind: "replaceMatches", arg1: pat, arg2: sub}}, mods.elemTransforms...)
				tagParts = append([]string{".replaceMatches"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".replace("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".replace(")-1) == len(cur)-1 {
			args := splitTopLevelCommaArgs(cur[idx+len(".replace(") : len(cur)-1])
			if len(args) == 2 {
				pat := strings.Trim(strings.TrimSpace(args[0]), "'\"")
				sub := strings.Trim(strings.TrimSpace(args[1]), "'\"")
				mods.elemTransforms = append([]spidxElemTransform{{kind: "replace", arg1: pat, arg2: sub}}, mods.elemTransforms...)
				tagParts = append([]string{".replace"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".substring("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".substring(")-1) == len(cur)-1 {
			args := splitTopLevelCommaArgs(cur[idx+len(".substring(") : len(cur)-1])
			if len(args) >= 1 {
				if startIdx, err := strconv.Atoi(strings.TrimSpace(args[0])); err == nil && startIdx >= 0 {
					tr := spidxElemTransform{kind: "substring", int1: startIdx}
					if len(args) >= 2 {
						if length, err := strconv.Atoi(strings.TrimSpace(args[1])); err == nil && length >= 0 {
							tr.int2 = length
							tr.hasInt2 = true
						}
					}
					mods.elemTransforms = append([]spidxElemTransform{tr}, mods.elemTransforms...)
					tagParts = append([]string{".substring"}, tagParts...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
			}
		}
		if strings.HasSuffix(cur, ".abs()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "abs"}}, mods.elemTransforms...)
			tagParts = append([]string{".abs"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".abs()")])
			continue
		}
		if strings.HasSuffix(cur, ".ceiling()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "ceiling"}}, mods.elemTransforms...)
			tagParts = append([]string{".ceiling"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".ceiling()")])
			continue
		}
		if strings.HasSuffix(cur, ".floor()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "floor"}}, mods.elemTransforms...)
			tagParts = append([]string{".floor"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".floor()")])
			continue
		}
		if strings.HasSuffix(cur, ".truncate()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "truncate"}}, mods.elemTransforms...)
			tagParts = append([]string{".truncate"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".truncate()")])
			continue
		}
		if idx := strings.LastIndex(cur, ".round("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".round(")-1) == len(cur)-1 {
			argStr := strings.TrimSpace(cur[idx+len(".round(") : len(cur)-1])
			if argStr == "" {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "round"}}, mods.elemTransforms...)
				tagParts = append([]string{".round"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
			if prec, err := strconv.Atoi(argStr); err == nil {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "round", int1: prec, hasInt2: true}}, mods.elemTransforms...)
				tagParts = append([]string{".round"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if strings.HasSuffix(cur, ".sqrt()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "sqrt"}}, mods.elemTransforms...)
			tagParts = append([]string{".sqrt"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sqrt()")])
			continue
		}
		if strings.HasSuffix(cur, ".exp()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "exp"}}, mods.elemTransforms...)
			tagParts = append([]string{".exp"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".exp()")])
			continue
		}
		if strings.HasSuffix(cur, ".ln()") {
			mods.elemTransforms = append([]spidxElemTransform{{kind: "ln"}}, mods.elemTransforms...)
			tagParts = append([]string{".ln"}, tagParts...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".ln()")])
			continue
		}
		if idx := strings.LastIndex(cur, ".log("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".log(")-1) == len(cur)-1 {
			argStr := strings.TrimSpace(cur[idx+len(".log(") : len(cur)-1])
			if argStr != "" {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "log", arg1: argStr}}, mods.elemTransforms...)
				tagParts = append([]string{".log"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".power("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".power(")-1) == len(cur)-1 {
			argStr := strings.TrimSpace(cur[idx+len(".power(") : len(cur)-1])
			if argStr != "" {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "power", arg1: argStr}}, mods.elemTransforms...)
				tagParts = append([]string{".power"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".encode("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".encode(")-1) == len(cur)-1 {
			fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(cur[idx+len(".encode("):len(cur)-1]), "'\""))
			mods.elemTransforms = append([]spidxElemTransform{{kind: "encode", arg1: fmtArg}}, mods.elemTransforms...)
			tagParts = append([]string{".encode"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".decode("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".decode(")-1) == len(cur)-1 {
			fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(cur[idx+len(".decode("):len(cur)-1]), "'\""))
			mods.elemTransforms = append([]spidxElemTransform{{kind: "decode", arg1: fmtArg}}, mods.elemTransforms...)
			tagParts = append([]string{".decode"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".escape("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".escape(")-1) == len(cur)-1 {
			fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(cur[idx+len(".escape("):len(cur)-1]), "'\""))
			mods.elemTransforms = append([]spidxElemTransform{{kind: "escape", arg1: fmtArg}}, mods.elemTransforms...)
			tagParts = append([]string{".escape"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".unescape("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".unescape(")-1) == len(cur)-1 {
			fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(cur[idx+len(".unescape("):len(cur)-1]), "'\""))
			mods.elemTransforms = append([]spidxElemTransform{{kind: "unescape", arg1: fmtArg}}, mods.elemTransforms...)
			tagParts = append([]string{".unescape"}, tagParts...)
			cur = strings.TrimSpace(cur[:idx])
			continue
		}
		if idx := strings.LastIndex(cur, ".select("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".select(")-1) == len(cur)-1 {
			proj := strings.TrimSpace(cur[idx+len(".select(") : len(cur)-1])
			if strings.Contains(proj, "$this") {
				if _, isNum, okProj := buildElemSelectExprSQL(proj, "x", "postgres"); okProj {
					kind := "select"
					if isNum {
						kind = "selectNumeric"
					}
					mods.elemTransforms = append([]spidxElemTransform{{kind: kind, arg1: proj}}, mods.elemTransforms...)
					tagParts = append([]string{".select"}, tagParts...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
			}
		}
		if idx := strings.LastIndex(cur, ".where("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".where(")-1) == len(cur)-1 {
			crit := strings.TrimSpace(cur[idx+len(".where(") : len(cur)-1])
			if strings.Contains(crit, "$this") {
				mods.elemTransforms = append([]spidxElemTransform{{kind: "where", arg1: crit}}, mods.elemTransforms...)
				tagParts = append([]string{".where"}, tagParts...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		break
	}
	mods.basePath = cur
	mods.tag = strings.Join(tagParts, "")
	return mods
}
