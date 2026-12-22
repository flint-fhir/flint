package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strconv"
	"strings"
)

// jsonPatchOp represents a single RFC 6902 JSON Patch operation.
type jsonPatchOp struct {
	Op    string          `json:"op"`
	Path  string          `json:"path"`
	From  string          `json:"from,omitempty"`
	Value json.RawMessage `json:"value,omitempty"`
}

// ApplyJSONPatch applies an RFC 6902 JSON Patch document to docJSON.
// Returns (patchedJSON, httpStatusOnError, error).
func ApplyJSONPatch(docJSON []byte, patchJSON []byte) ([]byte, int, error) {
	var ops []jsonPatchOp
	if err := json.Unmarshal(patchJSON, &ops); err != nil {
		return nil, http.StatusBadRequest, fmt.Errorf("malformed JSON Patch array: %w", err)
	}
	if len(ops) == 0 {
		return nil, http.StatusBadRequest, fmt.Errorf("JSON Patch array must contain at least one operation")
	}

	var doc any
	if err := json.Unmarshal(docJSON, &doc); err != nil {
		return nil, http.StatusInternalServerError, fmt.Errorf("unmarshal target document: %w", err)
	}

	for i, op := range ops {
		opName := strings.ToLower(strings.TrimSpace(op.Op))
		if op.Path == "" && opName != "" {
			return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (%s): missing required 'path'", i, opName)
		}
		if op.Path != "" && !strings.HasPrefix(op.Path, "/") {
			return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (%s): path %q must start with '/'", i, opName, op.Path)
		}

		switch opName {
		case "add":
			if len(op.Value) == 0 {
				return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (add): missing required 'value'", i)
			}
			var val any
			if err := json.Unmarshal(op.Value, &val); err != nil {
				return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (add): invalid value JSON: %w", i, err)
			}
			var err error
			doc, err = jsonPointerAdd(doc, parseJSONPointer(op.Path), val)
			if err != nil {
				return nil, http.StatusUnprocessableEntity, fmt.Errorf("patch op[%d] (add %s): %w", i, op.Path, err)
			}

		case "remove":
			var err error
			doc, _, err = jsonPointerRemove(doc, parseJSONPointer(op.Path))
			if err != nil {
				return nil, http.StatusUnprocessableEntity, fmt.Errorf("patch op[%d] (remove %s): %w", i, op.Path, err)
			}

		case "replace":
			if len(op.Value) == 0 {
				return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (replace): missing required 'value'", i)
			}
			var val any
			if err := json.Unmarshal(op.Value, &val); err != nil {
				return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (replace): invalid value JSON: %w", i, err)
			}
			var err error
			doc, err = jsonPointerReplace(doc, parseJSONPointer(op.Path), val)
			if err != nil {
				return nil, http.StatusUnprocessableEntity, fmt.Errorf("patch op[%d] (replace %s): %w", i, op.Path, err)
			}

		case "move":
			if op.From == "" || !strings.HasPrefix(op.From, "/") {
				return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (move): invalid or missing 'from' pointer", i)
			}
			var movedVal any
			var err error
			doc, movedVal, err = jsonPointerRemove(doc, parseJSONPointer(op.From))
			if err != nil {
				return nil, http.StatusUnprocessableEntity, fmt.Errorf("patch op[%d] (move from %s): %w", i, op.From, err)
			}
			doc, err = jsonPointerAdd(doc, parseJSONPointer(op.Path), movedVal)
			if err != nil {
				return nil, http.StatusUnprocessableEntity, fmt.Errorf("patch op[%d] (move to %s): %w", i, op.Path, err)
			}

		case "copy":
			if op.From == "" || !strings.HasPrefix(op.From, "/") {
				return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (copy): invalid or missing 'from' pointer", i)
			}
			copiedVal, err := jsonPointerGet(doc, parseJSONPointer(op.From))
			if err != nil {
				return nil, http.StatusUnprocessableEntity, fmt.Errorf("patch op[%d] (copy from %s): %w", i, op.From, err)
			}
			cloned := deepCopyJSONValue(copiedVal)
			doc, err = jsonPointerAdd(doc, parseJSONPointer(op.Path), cloned)
			if err != nil {
				return nil, http.StatusUnprocessableEntity, fmt.Errorf("patch op[%d] (copy to %s): %w", i, op.Path, err)
			}

		case "test":
			if len(op.Value) == 0 {
				return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (test): missing required 'value'", i)
			}
			var expectedVal any
			if err := json.Unmarshal(op.Value, &expectedVal); err != nil {
				return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d] (test): invalid value JSON: %w", i, err)
			}
			actualVal, err := jsonPointerGet(doc, parseJSONPointer(op.Path))
			if err != nil {
				return nil, http.StatusUnprocessableEntity, fmt.Errorf("patch op[%d] (test %s): %w", i, op.Path, err)
			}
			if !reflect.DeepEqual(actualVal, expectedVal) {
				return nil, http.StatusUnprocessableEntity, fmt.Errorf("patch op[%d] (test %s) failed: expected %v, got %v", i, op.Path, expectedVal, actualVal)
			}

		default:
			return nil, http.StatusBadRequest, fmt.Errorf("patch op[%d]: unsupported operation %q", i, op.Op)
		}
	}

	out, err := json.Marshal(doc)
	if err != nil {
		return nil, http.StatusInternalServerError, err
	}
	return out, http.StatusOK, nil
}

func parseJSONPointer(path string) []string {
	if path == "" || path == "/" {
		return nil
	}
	rawTokens := strings.Split(path[1:], "/")
	tokens := make([]string, len(rawTokens))
	for i, t := range rawTokens {
		t = strings.ReplaceAll(t, "~1", "/")
		t = strings.ReplaceAll(t, "~0", "~")
		tokens[i] = t
	}
	return tokens
}

func jsonPointerGet(node any, tokens []string) (any, error) {
	curr := node
	for _, tok := range tokens {
		switch c := curr.(type) {
		case map[string]any:
			val, exists := c[tok]
			if !exists {
				return nil, fmt.Errorf("key %q not found", tok)
			}
			curr = val
		case []any:
			idx, err := strconv.Atoi(tok)
			if err != nil || idx < 0 || idx >= len(c) {
				return nil, fmt.Errorf("array index %q out of bounds (len %d)", tok, len(c))
			}
			curr = c[idx]
		default:
			return nil, fmt.Errorf("cannot traverse %T at token %q", curr, tok)
		}
	}
	return curr, nil
}

func jsonPointerAdd(node any, tokens []string, val any) (any, error) {
	if len(tokens) == 0 {
		return val, nil
	}
	tok := tokens[0]
	if len(tokens) == 1 {
		switch c := node.(type) {
		case map[string]any:
			c[tok] = val
			return c, nil
		case []any:
			if tok == "-" {
				return append(c, val), nil
			}
			idx, err := strconv.Atoi(tok)
			if err != nil || idx < 0 || idx > len(c) {
				return nil, fmt.Errorf("array index %q out of bounds for add (len %d)", tok, len(c))
			}
			c = append(c, nil)
			copy(c[idx+1:], c[idx:])
			c[idx] = val
			return c, nil
		default:
			return nil, fmt.Errorf("cannot add property %q to %T", tok, node)
		}
	}

	switch c := node.(type) {
	case map[string]any:
		child, exists := c[tok]
		if !exists {
			return nil, fmt.Errorf("parent key %q does not exist", tok)
		}
		updated, err := jsonPointerAdd(child, tokens[1:], val)
		if err != nil {
			return nil, err
		}
		c[tok] = updated
		return c, nil
	case []any:
		idx, err := strconv.Atoi(tok)
		if err != nil || idx < 0 || idx >= len(c) {
			return nil, fmt.Errorf("array index %q out of bounds (len %d)", tok, len(c))
		}
		updated, err := jsonPointerAdd(c[idx], tokens[1:], val)
		if err != nil {
			return nil, err
		}
		c[idx] = updated
		return c, nil
	default:
		return nil, fmt.Errorf("cannot traverse %T at token %q", node, tok)
	}
}

func jsonPointerRemove(node any, tokens []string) (any, any, error) {
	if len(tokens) == 0 {
		return nil, nil, fmt.Errorf("cannot remove root document")
	}
	tok := tokens[0]
	if len(tokens) == 1 {
		switch c := node.(type) {
		case map[string]any:
			removed, exists := c[tok]
			if !exists {
				return nil, nil, fmt.Errorf("key %q does not exist", tok)
			}
			delete(c, tok)
			return c, removed, nil
		case []any:
			idx, err := strconv.Atoi(tok)
			if err != nil || idx < 0 || idx >= len(c) {
				return nil, nil, fmt.Errorf("array index %q out of bounds for remove (len %d)", tok, len(c))
			}
			removed := c[idx]
			c = append(c[:idx], c[idx+1:]...)
			return c, removed, nil
		default:
			return nil, nil, fmt.Errorf("cannot remove property %q from %T", tok, node)
		}
	}

	switch c := node.(type) {
	case map[string]any:
		child, exists := c[tok]
		if !exists {
			return nil, nil, fmt.Errorf("parent key %q does not exist", tok)
		}
		updated, removed, err := jsonPointerRemove(child, tokens[1:])
		if err != nil {
			return nil, nil, err
		}
		c[tok] = updated
		return c, removed, nil
	case []any:
		idx, err := strconv.Atoi(tok)
		if err != nil || idx < 0 || idx >= len(c) {
			return nil, nil, fmt.Errorf("array index %q out of bounds (len %d)", tok, len(c))
		}
		updated, removed, err := jsonPointerRemove(c[idx], tokens[1:])
		if err != nil {
			return nil, nil, err
		}
		c[idx] = updated
		return c, removed, nil
	default:
		return nil, nil, fmt.Errorf("cannot traverse %T at token %q", node, tok)
	}
}

func jsonPointerReplace(node any, tokens []string, val any) (any, error) {
	if len(tokens) == 0 {
		return val, nil
	}
	tok := tokens[0]
	if len(tokens) == 1 {
		switch c := node.(type) {
		case map[string]any:
			if _, exists := c[tok]; !exists {
				return nil, fmt.Errorf("key %q does not exist for replace", tok)
			}
			c[tok] = val
			return c, nil
		case []any:
			idx, err := strconv.Atoi(tok)
			if err != nil || idx < 0 || idx >= len(c) {
				return nil, fmt.Errorf("array index %q out of bounds for replace (len %d)", tok, len(c))
			}
			c[idx] = val
			return c, nil
		default:
			return nil, fmt.Errorf("cannot replace property %q on %T", tok, node)
		}
	}

	switch c := node.(type) {
	case map[string]any:
		child, exists := c[tok]
		if !exists {
			return nil, fmt.Errorf("parent key %q does not exist", tok)
		}
		updated, err := jsonPointerReplace(child, tokens[1:], val)
		if err != nil {
			return nil, err
		}
		c[tok] = updated
		return c, nil
	case []any:
		idx, err := strconv.Atoi(tok)
		if err != nil || idx < 0 || idx >= len(c) {
			return nil, fmt.Errorf("array index %q out of bounds (len %d)", tok, len(c))
		}
		updated, err := jsonPointerReplace(c[idx], tokens[1:], val)
		if err != nil {
			return nil, err
		}
		c[idx] = updated
		return c, nil
	default:
		return nil, fmt.Errorf("cannot traverse %T at token %q", node, tok)
	}
}

func deepCopyJSONValue(v any) any {
	raw, err := json.Marshal(v)
	if err != nil {
		return v
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		return v
	}
	return out
}

// ApplyMergePatch applies an RFC 7396 JSON Merge Patch object to docJSON.
func ApplyMergePatch(docJSON []byte, mergePatchJSON []byte) ([]byte, error) {
	var target map[string]any
	if err := json.Unmarshal(docJSON, &target); err != nil {
		return nil, fmt.Errorf("unmarshal target JSON: %w", err)
	}
	var patch map[string]any
	if err := json.Unmarshal(mergePatchJSON, &patch); err != nil {
		return nil, fmt.Errorf("malformed JSON Merge Patch object: %w", err)
	}
	merged := applyMergePatchMap(target, patch)
	return json.Marshal(merged)
}

func applyMergePatchMap(target map[string]any, patch map[string]any) map[string]any {
	if target == nil {
		target = make(map[string]any)
	}
	for k, v := range patch {
		if v == nil {
			delete(target, k)
			continue
		}
		if patchSub, isMap := v.(map[string]any); isMap {
			targetSub, _ := target[k].(map[string]any)
			target[k] = applyMergePatchMap(targetSub, patchSub)
		} else {
			target[k] = v
		}
	}
	return target
}
