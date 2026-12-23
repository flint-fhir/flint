package store

import (
	"fmt"
	"strings"
)

type filterToken struct {
	val    string
	quoted bool
}

func tokenizeFilterExpr(raw string) ([]filterToken, error) {
	var tokens []filterToken
	n := len(raw)
	for i := 0; i < n; {
		ch := raw[i]
		if ch == ' ' || ch == '\t' || ch == '\r' || ch == '\n' {
			i++
			continue
		}
		if ch == '(' || ch == ')' {
			tokens = append(tokens, filterToken{val: string(ch)})
			i++
			continue
		}
		if ch == '"' || ch == '\'' {
			quote := ch
			i++
			var sb strings.Builder
			closed := false
			for i < n {
				c := raw[i]
				if c == '\\' && i+1 < n {
					sb.WriteByte(raw[i+1])
					i += 2
					continue
				}
				if c == quote {
					closed = true
					i++
					break
				}
				sb.WriteByte(c)
				i++
			}
			if !closed {
				return nil, fmt.Errorf("unterminated quoted string in _filter %q", raw)
			}
			tokens = append(tokens, filterToken{val: sb.String(), quoted: true})
			continue
		}
		start := i
		for i < n {
			c := raw[i]
			if c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '(' || c == ')' || c == '"' || c == '\'' {
				break
			}
			i++
		}
		tokens = append(tokens, filterToken{val: raw[start:i]})
	}
	return tokens, nil
}

// ParseFilterExpr parses a FHIR R4 _filter expression (§3.1.1.3.1) into a FilterExpr AST.
func ParseFilterExpr(raw string) (FilterExpr, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return FilterExpr{}, fmt.Errorf("empty _filter expression")
	}
	tokens, err := tokenizeFilterExpr(trimmed)
	if err != nil {
		return FilterExpr{}, err
	}
	if len(tokens) == 0 {
		return FilterExpr{}, fmt.Errorf("empty _filter expression")
	}

	pos := 0
	var parseOr func() (FilterExpr, error)
	var parseAnd func() (FilterExpr, error)
	var parseUnary func() (FilterExpr, error)
	var parseAtom func() (FilterExpr, error)

	parseOr = func() (FilterExpr, error) {
		left, err := parseAnd()
		if err != nil {
			return FilterExpr{}, err
		}
		children := []FilterExpr{left}
		for pos < len(tokens) && !tokens[pos].quoted && strings.EqualFold(tokens[pos].val, "or") {
			pos++
			right, err := parseAnd()
			if err != nil {
				return FilterExpr{}, err
			}
			children = append(children, right)
		}
		if len(children) == 1 {
			return children[0], nil
		}
		return FilterExpr{Kind: "or", Children: children}, nil
	}

	parseAnd = func() (FilterExpr, error) {
		left, err := parseUnary()
		if err != nil {
			return FilterExpr{}, err
		}
		children := []FilterExpr{left}
		for pos < len(tokens) && !tokens[pos].quoted && strings.EqualFold(tokens[pos].val, "and") {
			pos++
			right, err := parseUnary()
			if err != nil {
				return FilterExpr{}, err
			}
			children = append(children, right)
		}
		if len(children) == 1 {
			return children[0], nil
		}
		return FilterExpr{Kind: "and", Children: children}, nil
	}

	parseUnary = func() (FilterExpr, error) {
		if pos >= len(tokens) {
			return FilterExpr{}, fmt.Errorf("unexpected end of _filter expression %q", raw)
		}
		tok := tokens[pos]
		if !tok.quoted && strings.EqualFold(tok.val, "not") {
			pos++
			child, err := parseUnary()
			if err != nil {
				return FilterExpr{}, err
			}
			return FilterExpr{Kind: "not", Children: []FilterExpr{child}}, nil
		}
		if !tok.quoted && tok.val == "(" {
			pos++
			inner, err := parseOr()
			if err != nil {
				return FilterExpr{}, err
			}
			if pos >= len(tokens) || tokens[pos].quoted || tokens[pos].val != ")" {
				return FilterExpr{}, fmt.Errorf("missing closing ')' in _filter expression %q", raw)
			}
			pos++
			return inner, nil
		}
		return parseAtom()
	}

	parseAtom = func() (FilterExpr, error) {
		if pos+2 >= len(tokens) {
			return FilterExpr{}, fmt.Errorf("expected '<param> <op> <value>' in _filter expression %q", raw)
		}
		paramTok := tokens[pos]
		opTok := tokens[pos+1]
		valTok := tokens[pos+2]
		pos += 3

		if paramTok.quoted || paramTok.val == "(" || paramTok.val == ")" {
			return FilterExpr{}, fmt.Errorf("invalid parameter path %q in _filter expression %q", paramTok.val, raw)
		}
		if !IsKnownSearchParam(paramTok.val) {
			return FilterExpr{}, fmt.Errorf("unknown or unsupported search parameter %q in _filter", paramTok.val)
		}
		op := strings.ToLower(strings.TrimSpace(opTok.val))
		if opTok.quoted || !knownFilterOps[op] {
			return FilterExpr{}, fmt.Errorf("invalid comparison operator %q in _filter expression %q", opTok.val, raw)
		}
		if !valTok.quoted && (valTok.val == "(" || valTok.val == ")") {
			return FilterExpr{}, fmt.Errorf("invalid comparison value %q in _filter expression %q", valTok.val, raw)
		}
		valStr := strings.TrimSpace(valTok.val)
		if valStr == "" {
			return FilterExpr{}, fmt.Errorf("empty comparison value for %s %s in _filter", paramTok.val, op)
		}

		baseParam, _ := SplitParamModifier(paramTok.val)
		if strings.Contains(paramTok.val, ".") {
			if ch, ok := ParseChainedParam(paramTok.val, valStr); ok && ch != nil {
				baseParam = ch.TargetParam
			}
		}
		if op == "pr" {
			lower := strings.ToLower(valStr)
			if lower != "true" && lower != "false" {
				return FilterExpr{}, fmt.Errorf("invalid 'pr' value %q for %s in _filter: expected true or false", valStr, paramTok.val)
			}
		} else if paramTok.val == "_lastUpdated" || knownDateSearchParams.has(baseParam) {
			if _, err := ParseDateOp(valStr); err != nil {
				return FilterExpr{}, fmt.Errorf("invalid date value %q for %s in _filter: %w", valStr, paramTok.val, err)
			}
		} else if knownQuantitySearchParams.has(baseParam) {
			if _, err := ParseQuantityOp(valStr); err != nil {
				return FilterExpr{}, fmt.Errorf("invalid quantity value %q for %s in _filter: %w", valStr, paramTok.val, err)
			}
		}

		return FilterExpr{
			Kind:  "param",
			Param: paramTok.val,
			Op:    op,
			Value: valStr,
		}, nil
	}

	expr, err := parseOr()
	if err != nil {
		return FilterExpr{}, err
	}
	if pos < len(tokens) {
		return FilterExpr{}, fmt.Errorf("unexpected token %q in _filter expression %q", tokens[pos].val, raw)
	}
	return expr, nil
}
