package server

import (
	"fmt"
	"strings"
)

func evalFHIRPathFunction(current []any, scopeInput []any, ctx fhirPathContext, fnName string, args []string) []any {
	if res, handled := evalFHIRPathCollectionFunc(current, scopeInput, ctx, fnName, args); handled {
		return res
	}
	if res, handled := evalFHIRPathStringAndConvertFunc(current, scopeInput, ctx, fnName, args); handled {
		return res
	}
	if res, handled := evalFHIRPathMathAndFHIRFunc(current, scopeInput, ctx, fnName, args); handled {
		return res
	}
	return nil
}

func evalFHIRPathCollectionFunc(current []any, scopeInput []any, ctx fhirPathContext, fnName string, args []string) ([]any, bool) {
	handled := true
	res := func() []any {
		switch strings.ToLower(fnName) {
		case "exists":
			if len(args) == 0 {
				return []any{len(current) > 0}
			}
			for i, it := range current {
				subCtx := ctx
				subCtx.thisItem = it
				subCtx.index = i
				subCtx.total = len(current)
				vals := evalFHIRPathExpr([]any{it}, subCtx, args[0])
				if b, ok := fhirPathSingletonBool(vals); ok && b {
					return []any{true}
				}
			}
			return []any{false}

		case "empty":
			return []any{len(current) == 0}

		case "all":
			if len(args) == 0 {
				return []any{true}
			}
			for i, it := range current {
				subCtx := ctx
				subCtx.thisItem = it
				subCtx.index = i
				subCtx.total = len(current)
				vals := evalFHIRPathExpr([]any{it}, subCtx, args[0])
				if b, ok := fhirPathSingletonBool(vals); !ok || !b {
					return []any{false}
				}
			}
			return []any{true}

		case "alltrue":
			for _, it := range current {
				b, ok := unwrapFHIRTyped(it).(bool)
				if !ok {
					ctx.setExecErr("allTrue() requires all input items to be Boolean")
					return nil
				}
				if !b {
					return []any{false}
				}
			}
			return []any{true}

		case "anytrue":
			for _, it := range current {
				b, ok := unwrapFHIRTyped(it).(bool)
				if !ok {
					ctx.setExecErr("anyTrue() requires all input items to be Boolean")
					return nil
				}
				if b {
					return []any{true}
				}
			}
			return []any{false}

		case "allfalse":
			for _, it := range current {
				b, ok := unwrapFHIRTyped(it).(bool)
				if !ok {
					ctx.setExecErr("allFalse() requires all input items to be Boolean")
					return nil
				}
				if b {
					return []any{false}
				}
			}
			return []any{true}

		case "anyfalse":
			for _, it := range current {
				b, ok := unwrapFHIRTyped(it).(bool)
				if !ok {
					ctx.setExecErr("anyFalse() requires all input items to be Boolean")
					return nil
				}
				if !b {
					return []any{true}
				}
			}
			return []any{false}

		case "subsetof":
			if len(args) != 1 {
				return nil
			}
			other := evalFHIRPathExpr(scopeInput, ctx, args[0])
			for _, it := range current {
				found := false
				for _, ov := range other {
					if fhirPathEqual(it, ov) {
						found = true
						break
					}
				}
				if !found {
					return []any{false}
				}
			}
			return []any{true}

		case "supersetof":
			if len(args) != 1 {
				return nil
			}
			other := evalFHIRPathExpr(scopeInput, ctx, args[0])
			for _, ov := range other {
				found := false
				for _, it := range current {
					if fhirPathEqual(it, ov) {
						found = true
						break
					}
				}
				if !found {
					return []any{false}
				}
			}
			return []any{true}

		case "count":
			return []any{len(current)}

		case "distinct":
			return fhirPathDistinct(current)

		case "isdistinct":
			return []any{len(fhirPathDistinct(current)) == len(current)}

		case "where":
			if len(args) == 0 {
				return current
			}
			var filtered []any
			for i, it := range current {
				subCtx := ctx
				subCtx.thisItem = it
				subCtx.index = i
				subCtx.total = len(current)
				vals := evalFHIRPathExpr([]any{it}, subCtx, args[0])
				if b, ok := fhirPathSingletonBool(vals); ok && b {
					filtered = append(filtered, it)
				}
			}
			return filtered

		case "select":
			if len(args) == 0 {
				return current
			}
			var projected []any
			for i, it := range current {
				subCtx := ctx
				subCtx.thisItem = it
				subCtx.index = i
				subCtx.total = len(current)
				vals := evalFHIRPathExpr([]any{it}, subCtx, args[0])
				projected = append(projected, vals...)
			}
			return projected

		case "repeat":
			if len(args) == 0 {
				return current
			}
			const maxRepeatIterations = 1000
			const maxRepeatItems = 10000
			var result []any
			queue := append([]any{}, current...)
			for iters := 0; len(queue) > 0 && iters < maxRepeatIterations && len(result) < maxRepeatItems; iters++ {
				it := queue[0]
				queue = queue[1:]
				subCtx := ctx
				subCtx.thisItem = it
				subCtx.index = 0
				subCtx.total = 1
				children := evalFHIRPathExpr([]any{it}, subCtx, args[0])
				for _, ch := range children {
					if len(result) >= maxRepeatItems {
						break
					}
					already := false
					for _, existing := range result {
						if fhirPathEqual(existing, ch) {
							already = true
							break
						}
					}
					if !already {
						result = append(result, ch)
						queue = append(queue, ch)
					}
				}
			}
			return result

		case "children":
			var out []any
			for _, it := range current {
				out = append(out, fhirElementChildren(it)...)
			}
			return out

		case "descendants":
			var out []any
			for _, it := range current {
				out = append(out, fhirElementDescendants(it)...)
			}
			return out

		case "type":
			var out []any
			for _, it := range current {
				ns, name := fhirPathTypeInfo(it)
				if ns != "" && name != "" {
					out = append(out, map[string]any{"namespace": ns, "name": name})
				}
			}
			return out

		case "is":
			if len(args) != 1 {
				return nil
			}
			typeSpec := cleanTypeSpecifier(args[0])
			if !isKnownFHIRPathTypeName(typeSpec) {
				ctx.setExecErr(fmt.Sprintf("unknown type specifier %q in is()", typeSpec))
				return nil
			}
			if len(current) > 1 {
				ctx.setExecErr("is() requires singleton or empty input collection")
				return nil
			}
			if len(current) == 0 {
				return nil
			}
			return []any{fhirPathMatchesType(current[0], typeSpec)}

		case "as":
			if len(args) != 1 {
				return nil
			}
			typeSpec := cleanTypeSpecifier(args[0])
			if !isKnownFHIRPathTypeName(typeSpec) {
				ctx.setExecErr(fmt.Sprintf("unknown type specifier %q in as()", typeSpec))
				return nil
			}
			if len(current) > 1 {
				ctx.setExecErr("as() requires singleton or empty input collection")
				return nil
			}
			if len(current) == 1 && fhirPathMatchesExactOrResourceType(current[0], typeSpec) {
				return current
			}
			return nil

		case "oftype":
			if len(args) != 1 {
				return nil
			}
			typeSpec := cleanTypeSpecifier(args[0])
			if !isKnownFHIRPathTypeName(typeSpec) {
				ctx.setExecErr(fmt.Sprintf("unknown type specifier %q in ofType()", typeSpec))
				return nil
			}
			var matched []any
			for _, it := range current {
				if fhirPathMatchesExactOrResourceType(it, typeSpec) {
					matched = append(matched, it)
				}
			}
			return matched

		case "conformsto":
			if len(args) != 1 || len(current) != 1 {
				if len(current) > 1 {
					ctx.setExecErr("conformsTo() requires singleton input")
				}
				return nil
			}
			uVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(uVals) != 1 {
				return nil
			}
			profURL, ok := unwrapFHIRTyped(uVals[0]).(string)
			if !ok || !strings.HasPrefix(profURL, "http://hl7.org/fhir/StructureDefinition/") {
				ctx.setExecErr(fmt.Sprintf("unknown StructureDefinition profile URL %q in conformsTo()", profURL))
				return nil
			}
			targetType := strings.TrimPrefix(profURL, "http://hl7.org/fhir/StructureDefinition/")
			if idx := strings.IndexByte(targetType, '|'); idx != -1 {
				targetType = targetType[:idx]
			}
			if m, okM := unwrapFHIRTyped(current[0]).(map[string]any); okM {
				if rt, _ := m["resourceType"].(string); rt != "" {
					if rt == targetType || targetType == "Resource" || targetType == "DomainResource" {
						return []any{true}
					}
					if meta, okMeta := m["meta"].(map[string]any); okMeta {
						if profs, okP := meta["profile"].([]any); okP {
							for _, p := range profs {
								if ps, _ := p.(string); ps == profURL {
									return []any{true}
								}
							}
						}
					}
					return []any{false}
				}
			}
			return nil

		case "single":
			if len(current) == 1 {
				return current
			}
			if len(current) > 1 {
				ctx.setExecErr(fmt.Sprintf("single() expected at most 1 item, got %d", len(current)))
			}
			return nil

		case "first":
			if len(current) > 0 {
				return []any{current[0]}
			}
			return nil

		case "last":
			if len(current) > 0 {
				return []any{current[len(current)-1]}
			}
			return nil

		case "tail":
			if len(current) > 1 {
				return current[1:]
			}
			return nil

		case "skip":
			if len(args) != 1 {
				return current
			}
			nVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(nVals) != 1 {
				return nil
			}
			n, ok := toInt(nVals[0])
			if !ok {
				return nil
			}
			if n <= 0 {
				return current
			}
			if n >= len(current) {
				return nil
			}
			return current[n:]

		case "take":
			if len(args) != 1 {
				return nil
			}
			nVals := evalFHIRPathExpr(scopeInput, ctx, args[0])
			if len(nVals) != 1 {
				return nil
			}
			n, ok := toInt(nVals[0])
			if !ok || n <= 0 {
				return nil
			}
			if n >= len(current) {
				return current
			}
			return current[:n]

		case "union":
			if len(args) != 1 {
				return current
			}
			other := evalFHIRPathExpr(scopeInput, ctx, args[0])
			return fhirPathDistinct(append(append([]any{}, current...), other...))

		case "combine":
			if len(args) != 1 {
				return current
			}
			other := evalFHIRPathExpr(scopeInput, ctx, args[0])
			return append(append([]any{}, current...), other...)

		case "intersect":
			if len(args) != 1 {
				return nil
			}
			other := evalFHIRPathExpr(scopeInput, ctx, args[0])
			var out []any
			for _, it := range current {
				for _, ov := range other {
					if fhirPathEqual(it, ov) {
						out = append(out, it)
						break
					}
				}
			}
			return fhirPathDistinct(out)

		case "exclude":
			if len(args) != 1 {
				return current
			}
			other := evalFHIRPathExpr(scopeInput, ctx, args[0])
			var out []any
			for _, it := range current {
				found := false
				for _, ov := range other {
					if fhirPathEqual(it, ov) {
						found = true
						break
					}
				}
				if !found {
					out = append(out, it)
				}
			}
			return out

		case "iif":
			if len(args) < 2 {
				return nil
			}
			if len(current) > 1 {
				ctx.setExecErr("iif() cannot be invoked on a collection with more than 1 item")
				return nil
			}
			subCtx := ctx
			if len(current) == 1 {
				subCtx.thisItem = current[0]
			}
			condVals := evalFHIRPathExpr(current, subCtx, args[0])
			if len(condVals) > 1 {
				ctx.setExecErr("iif() criterion evaluated to more than 1 item")
				return nil
			}
			if len(condVals) == 1 {
				b, ok := unwrapFHIRTyped(condVals[0]).(bool)
				if !ok {
					return nil
				}
				if b {
					return evalFHIRPathExpr(current, subCtx, args[1])
				}
			}
			if len(args) >= 3 {
				return evalFHIRPathExpr(current, subCtx, args[2])
			}
			return nil

		case "coalesce":
			for _, rawArg := range args {
				vals := evalFHIRPathExpr(current, ctx, strings.TrimSpace(rawArg))
				var nonEmpty []any
				for _, v := range vals {
					u := unwrapFHIRTyped(v)
					if u == nil {
						continue
					}
					if s, isStr := u.(string); isStr && s == "" {
						continue
					}
					nonEmpty = append(nonEmpty, v)
				}
				if len(nonEmpty) > 0 {
					return nonEmpty
				}
			}
			return nil

		case "not":
			target := current
			if len(args) == 1 {
				target = evalFHIRPathExpr(current, ctx, strings.TrimSpace(args[0]))
			}
			if len(target) == 0 {
				return nil
			}
			if len(target) > 1 {
				ctx.setExecErr("not() cannot be invoked on a collection with more than 1 item")
				return nil
			}
			b, ok := fhirPathSingletonBool(target)
			if !ok {
				return nil
			}
			return []any{!b}

		case "hasvalue":
			if len(current) != 1 || current[0] == nil {
				return []any{false}
			}
			u := unwrapFHIRTyped(current[0])
			if u == nil {
				return []any{false}
			}
			switch v := u.(type) {
			case string:
				return []any{v != ""}
			case bool, int, int64, float64:
				return []any{true}
			default:
				return []any{false}
			}

		default:
			handled = false
			return nil
		}
	}()
	return res, handled
}
