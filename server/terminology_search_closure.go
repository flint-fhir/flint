package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/flint-fhir/flint/store"
)

// ExpandTerminologySearchParams resolves terminology-aware token search modifiers
// (:in, :not-in, :below, :above) across direct and chained token search parameters,
// rewriting them into spidx_token-compatible filters.
func (s *Server) ExpandTerminologySearchParams(ctx context.Context, tenant string, params *store.SearchParams) error {
	return s.expandTerminologySearchParams(ctx, tenant, params)
}

// expandTerminologySearchParams resolves terminology-aware token search modifiers
// (:in, :not-in, :below, :above) across direct and chained token search parameters,
// rewriting them into spidx_token-compatible filters.
func (s *Server) expandTerminologySearchParams(ctx context.Context, tenant string, params *store.SearchParams) error {
	if params == nil {
		return nil
	}

	if len(params.TokenFilters) > 0 {
		newFilters := make(map[string][]string, len(params.TokenFilters))
		newTokens := make(map[string]string, len(params.Tokens))
		for spKey, filterVals := range params.TokenFilters {
			baseName := spKey
			mod := ""
			if colonIdx := strings.IndexByte(spKey, ':'); colonIdx != -1 {
				baseName = spKey[:colonIdx]
				mod = strings.ToLower(strings.TrimSpace(spKey[colonIdx+1:]))
			}
			switch mod {
			case "in", "not-in", "below", "above":
				for _, rawVal := range filterVals {
					rewrittenKey, rewrittenVal, err := s.expandSingleTerminologyTokenValue(ctx, tenant, baseName, mod, rawVal)
					if err != nil {
						return err
					}
					if rewrittenKey != "" && rewrittenVal != "" {
						newFilters[rewrittenKey] = append(newFilters[rewrittenKey], rewrittenVal)
						if _, exists := newTokens[rewrittenKey]; !exists {
							newTokens[rewrittenKey] = rewrittenVal
						}
					}
				}
			default:
				newFilters[spKey] = append(newFilters[spKey], filterVals...)
				if v, ok := params.Tokens[spKey]; ok {
					newTokens[spKey] = v
				} else if len(filterVals) > 0 {
					newTokens[spKey] = filterVals[0]
				}
			}
		}
		params.TokenFilters = newFilters
		params.Tokens = newTokens
	}

	for i := range params.Chained {
		ch := &params.Chained[i]
		mod := strings.ToLower(strings.TrimSpace(ch.TargetModifier))
		if ch.ParamType == "token" && (mod == "in" || mod == "not-in" || mod == "below" || mod == "above") {
			rewrittenKey, rewrittenVal, err := s.expandSingleTerminologyTokenValue(ctx, tenant, ch.TargetParam, mod, ch.Value)
			if err != nil {
				return err
			}
			if strings.HasSuffix(rewrittenKey, ":not") {
				ch.TargetModifier = "not"
			} else {
				ch.TargetModifier = ""
			}
			ch.Value = rewrittenVal
		}
	}

	for i := range params.Filters {
		if err := s.expandFilterExprTerminology(ctx, tenant, &params.Filters[i]); err != nil {
			return err
		}
	}

	return nil
}

func (s *Server) expandFilterExprTerminology(ctx context.Context, tenant string, expr *store.FilterExpr) error {
	if expr == nil {
		return nil
	}
	switch expr.Kind {
	case "and", "or", "not":
		for i := range expr.Children {
			if err := s.expandFilterExprTerminology(ctx, tenant, &expr.Children[i]); err != nil {
				return err
			}
		}
	case "param":
		op := strings.ToLower(strings.TrimSpace(expr.Op))
		var mod string
		switch op {
		case "in":
			mod = "in"
		case "ni":
			mod = "not-in"
		case "ss":
			mod = "above"
		case "sb":
			mod = "below"
		default:
			return nil
		}
		_, rewrittenVal, err := s.expandSingleTerminologyTokenValue(ctx, tenant, expr.Param, mod, expr.Value)
		if err != nil {
			return err
		}
		if op == "ni" {
			expr.Op = "ne"
		} else {
			expr.Op = "eq"
		}
		expr.Value = rewrittenVal
	}
	return nil
}

func (s *Server) expandSingleTerminologyTokenValue(ctx context.Context, tenant, baseName, modifier, rawVal string) (string, string, error) {
	switch modifier {
	case "in", "not-in":
		var tokens []string
		seen := make(map[string]bool)
		addTok := func(t string) {
			if t != "" && !seen[t] {
				seen[t] = true
				tokens = append(tokens, t)
			}
		}
		for part := range strings.SplitSeq(rawVal, ",") {
			vsRef := strings.TrimSpace(part)
			if vsRef == "" {
				continue
			}
			vsID := ""
			vsURL := ""
			if strings.HasPrefix(vsRef, "http://") || strings.HasPrefix(vsRef, "https://") || strings.HasPrefix(vsRef, "urn:") {
				vsURL = vsRef
			} else if strings.HasPrefix(vsRef, "ValueSet/") {
				vsID = strings.TrimPrefix(vsRef, "ValueSet/")
			} else {
				vsID = vsRef
				vsURL = vsRef
			}
			_, _, concepts, err := s.resolveValueSetConcepts(ctx, tenant, vsID, vsURL, nil)
			if err != nil && vsID != "" && vsURL != "" {
				_, _, concepts, err = s.resolveValueSetConcepts(ctx, tenant, "", vsURL, nil)
			}
			if err != nil {
				return "", "", fmt.Errorf("invalid :%s ValueSet %q: %w", modifier, vsRef, err)
			}
			for _, c := range concepts {
				if c.Code == "" {
					continue
				}
				if c.System != "" {
					addTok(c.System + "|" + c.Code)
				}
				if c.System == "" || baseName == "gender" || baseName == "status" || baseName == "clinical-status" || baseName == "verification-status" || baseName == "category" {
					addTok(c.Code)
				}
			}
		}
		if modifier == "in" {
			if len(tokens) == 0 {
				return baseName, "__empty_valueset__|__none__", nil
			}
			return baseName, strings.Join(tokens, ","), nil
		}
		if len(tokens) == 0 {
			return "", "", nil
		}
		return baseName + ":not", strings.Join(tokens, ","), nil

	case "below", "above":
		var tokens []string
		seen := make(map[string]bool)
		addTok := func(t string) {
			if t != "" && !seen[t] {
				seen[t] = true
				tokens = append(tokens, t)
			}
		}
		for part := range strings.SplitSeq(rawVal, ",") {
			item := strings.TrimSpace(part)
			if item == "" {
				continue
			}
			addTok(item)
			var sys, code string
			if p := strings.SplitN(item, "|", 2); len(p) == 2 {
				sys = strings.TrimSpace(p[0])
				code = strings.TrimSpace(p[1])
			} else {
				code = item
			}
			if sys == "" {
				switch baseName {
				case "clinical-status":
					sys = "http://terminology.hl7.org/CodeSystem/condition-clinical"
				case "gender":
					sys = "http://hl7.org/fhir/administrative-gender"
				case "status":
					sys = "http://hl7.org/fhir/observation-status"
				}
			}
			if sys != "" && code != "" {
				if concepts, _, err := s.resolveCodeSystemConcepts(ctx, tenant, "", sys); err == nil && len(concepts) > 0 {
					parentsByCode := make(map[string][]string, len(concepts))
					for _, c := range concepts {
						if len(c.Parents) > 0 {
							parentsByCode[c.Code] = c.Parents
						}
					}
					for _, c := range concepts {
						var matched bool
						if modifier == "below" {
							matched = codeIsAncestorOrEqual(code, c.Code, parentsByCode, true)
						} else {
							matched = codeIsAncestorOrEqual(c.Code, code, parentsByCode, true)
						}
						if matched {
							if c.System != "" {
								addTok(c.System + "|" + c.Code)
							}
							if !strings.Contains(item, "|") || baseName == "clinical-status" || baseName == "status" || baseName == "gender" {
								addTok(c.Code)
							}
						}
					}
				}
			}
		}
		return baseName, strings.Join(tokens, ","), nil
	}
	return baseName, rawVal, nil
}

type closureConceptEntry struct {
	System         string
	Code           string
	Display        string
	AddedAtVersion int
}

const (
	maxClosureTables         = 256
	maxClosureConceptsPerTbl = 5000
	maxClosureTxResources    = 64
)

type closureTableState struct {
	Version     int
	LastUsed    time.Time
	Concepts    []closureConceptEntry
	TxResources []map[string]any
}

var (
	closureTablesMu sync.Mutex
	closureTables   = map[string]*closureTableState{}
)

func evictOldestClosureTableLocked() {
	var oldestKey string
	var oldestAt time.Time
	for k, st := range closureTables {
		if oldestKey == "" || st.LastUsed.Before(oldestAt) {
			oldestKey = k
			oldestAt = st.LastUsed
		}
	}
	if oldestKey != "" {
		delete(closureTables, oldestKey)
	}
}

func appendClosureTxResourcesBounded(dst, src []map[string]any) []map[string]any {
	seen := make(map[string]struct{}, len(dst))
	for _, m := range dst {
		if u, _ := m["url"].(string); u != "" {
			v, _ := m["version"].(string)
			rt, _ := m["resourceType"].(string)
			seen[rt+"|"+u+"|"+v] = struct{}{}
		}
	}
	for _, m := range src {
		if len(dst) >= maxClosureTxResources {
			break
		}
		if u, _ := m["url"].(string); u != "" {
			v, _ := m["version"].(string)
			rt, _ := m["resourceType"].(string)
			k := rt + "|" + u + "|" + v
			if _, ok := seen[k]; ok {
				continue
			}
			seen[k] = struct{}{}
		}
		dst = append(dst, m)
	}
	return dst
}

// handleClosure handles POST /fhir/r4/{tenant}/$closure per HL7 FHIR R4 OperationDefinition/ConceptMap-closure (§4.8.15.6).
// Maintains a stateful transitive concept subsumption closure table identified by 'name',
// accepting new 'concept' Codings and/or a 'version' resynchronization parameter and returning a ConceptMap.
func (s *Server) handleClosure(w http.ResponseWriter, r *http.Request) {
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if tenant == "" {
		tenant = "default"
	}
	q := r.URL.Query()
	name := strings.TrimSpace(q.Get("name"))
	reqVersion := strings.TrimSpace(q.Get("version"))
	resetFlag := strings.EqualFold(strings.TrimSpace(q.Get("reset")), "true")
	disposeFlag := strings.EqualFold(strings.TrimSpace(q.Get("dispose")), "true")
	var inputConcepts []terminologyConcept
	var closureTxResources []map[string]any

	for _, rawC := range q["concept"] {
		for part := range strings.SplitSeq(rawC, ",") {
			trimmed := strings.TrimSpace(part)
			if trimmed == "" {
				continue
			}
			if p := strings.SplitN(trimmed, "|", 2); len(p) == 2 {
				inputConcepts = append(inputConcepts, terminologyConcept{
					System: strings.TrimSpace(p[0]),
					Code:   strings.TrimSpace(p[1]),
				})
			} else {
				inputConcepts = append(inputConcepts, terminologyConcept{
					System: "http://snomed.info/sct",
					Code:   trimmed,
				})
			}
		}
	}

	if r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read $closure request body")
			return
		}
		if len(strings.TrimSpace(string(body))) > 0 {
			var raw map[string]any
			if isProtoContentType(r) {
				var pErr error
				raw, pErr = s.protoToFHIRMapWithMeta("Parameters", body, 0, time.Time{})
				if pErr != nil {
					writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid Proto3 Parameters in $closure request: %v", pErr))
					return
				}
			} else if isXMLContentType(r) {
				var xmlErr error
				raw, xmlErr = decodeXMLBodyToFHIRMap(body)
				if xmlErr != nil {
					writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid XML in $closure request: %v", xmlErr))
					return
				}
			} else if err := json.Unmarshal(body, &raw); err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid JSON in $closure request: %v", err))
				return
			}
			if rt, _ := raw["resourceType"].(string); rt != "" && rt != "Parameters" {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("$closure body must be a Parameters resource (got %q)", rt))
				return
			}
			if paramsArr, ok := raw["parameter"].([]any); ok {
				for _, rawP := range paramsArr {
					pm, ok := rawP.(map[string]any)
					if !ok {
						continue
					}
					pName, _ := pm["name"].(string)
					switch pName {
					case "name":
						if name == "" {
							for _, k := range []string{"valueString", "valueCode", "valueId"} {
								if v, ok := pm[k].(string); ok && strings.TrimSpace(v) != "" {
									name = strings.TrimSpace(v)
									break
								}
							}
						}
					case "version":
						if reqVersion == "" {
							for _, k := range []string{"valueId", "valueString", "valueCode"} {
								if v, ok := pm[k].(string); ok && strings.TrimSpace(v) != "" {
									reqVersion = strings.TrimSpace(v)
									break
								}
							}
						}
					case "reset":
						if bVal, ok := pm["valueBoolean"].(bool); ok {
							resetFlag = bVal
						}
					case "dispose":
						if bVal, ok := pm["valueBoolean"].(bool); ok {
							disposeFlag = bVal
						}
					case "tx-resource":
						if resMap, ok := pm["resource"].(map[string]any); ok {
							closureTxResources = append(closureTxResources, resMap)
						}
					case "concept":
						if cm, ok := pm["valueCoding"].(map[string]any); ok {
							sys, _ := cm["system"].(string)
							code, _ := cm["code"].(string)
							disp, _ := cm["display"].(string)
							if strings.TrimSpace(code) != "" {
								if strings.TrimSpace(sys) == "" {
									sys = "http://snomed.info/sct"
								}
								inputConcepts = append(inputConcepts, terminologyConcept{
									System:  strings.TrimSpace(sys),
									Code:    strings.TrimSpace(code),
									Display: strings.TrimSpace(disp),
								})
							}
						} else if sVal, ok := pm["valueString"].(string); ok && strings.TrimSpace(sVal) != "" {
							if p := strings.SplitN(strings.TrimSpace(sVal), "|", 2); len(p) == 2 {
								inputConcepts = append(inputConcepts, terminologyConcept{
									System: strings.TrimSpace(p[0]),
									Code:   strings.TrimSpace(p[1]),
								})
							}
						}
					}
				}
			}
		}
	}

	if name == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "$closure requires 'name' parameter")
		return
	}

	tableKey := tenant + "/" + name
	closureTablesMu.Lock()
	if disposeFlag {
		delete(closureTables, tableKey)
		closureTablesMu.Unlock()
		s.writeTerminologyResourceResponse(w, r, "ConceptMap", map[string]any{
			"resourceType": "ConceptMap",
			"id":           name,
			"url":          fmt.Sprintf("http://flint.fhir.org/ConceptMap/%s", name),
			"version":      "0",
			"name":         name,
			"status":       "active",
			"experimental": true,
			"date":         time.Now().UTC().Format(time.RFC3339),
		})
		return
	}
	state, exists := closureTables[tableKey]
	if resetFlag {
		state = &closureTableState{Version: 0, LastUsed: time.Now().UTC(), TxResources: appendClosureTxResourcesBounded(nil, closureTxResources)}
		if !exists && len(closureTables) >= maxClosureTables {
			evictOldestClosureTableLocked()
		}
		closureTables[tableKey] = state
	} else if !exists {
		if len(closureTables) >= maxClosureTables {
			evictOldestClosureTableLocked()
		}
		state = &closureTableState{Version: 1, LastUsed: time.Now().UTC(), TxResources: appendClosureTxResourcesBounded(nil, closureTxResources)}
		closureTables[tableKey] = state
	} else {
		state.LastUsed = time.Now().UTC()
		if len(closureTxResources) > 0 {
			state.TxResources = appendClosureTxResourcesBounded(state.TxResources, closureTxResources)
		}
	}

	minVersionFilter := 0
	if reqVersion != "" {
		vNum, err := strconv.Atoi(reqVersion)
		if err != nil || vNum < 0 {
			closureTablesMu.Unlock()
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid $closure version %q", reqVersion))
			return
		}
		if vNum == 0 {
			// Re-initialize / full resync from version 1
			minVersionFilter = 1
		} else {
			minVersionFilter = vNum + 1
		}
	} else if len(inputConcepts) > 0 {
		hasNewConcept := false
		for _, ic := range inputConcepts {
			found := false
			for i := range state.Concepts {
				if strings.EqualFold(state.Concepts[i].System, ic.System) && strings.EqualFold(state.Concepts[i].Code, ic.Code) {
					found = true
					break
				}
			}
			if !found {
				hasNewConcept = true
				break
			}
		}
		if hasNewConcept {
			state.Version++
			minVersionFilter = state.Version
		}
	}

	curVersion := state.Version
	for _, ic := range inputConcepts {
		alreadyPresent := false
		for i := range state.Concepts {
			if strings.EqualFold(state.Concepts[i].System, ic.System) && strings.EqualFold(state.Concepts[i].Code, ic.Code) {
				alreadyPresent = true
				break
			}
		}
		if !alreadyPresent {
			if len(state.Concepts) >= maxClosureConceptsPerTbl {
				closureTablesMu.Unlock()
				writeOperationOutcome(w, http.StatusRequestEntityTooLarge, "too-costly",
					fmt.Sprintf("$closure table exceeds maximum concept limit of %d", maxClosureConceptsPerTbl))
				return
			}
			state.Concepts = append(state.Concepts, closureConceptEntry{
				System:         ic.System,
				Code:           ic.Code,
				Display:        ic.Display,
				AddedAtVersion: curVersion,
			})
		}
	}

	snapshot := make([]closureConceptEntry, len(state.Concepts))
	copy(snapshot, state.Concepts)
	tableTxRes := append([]map[string]any(nil), state.TxResources...)
	closureTablesMu.Unlock()

	// Group snapshot concepts by system and compute subsumption pairs
	bySystem := make(map[string][]closureConceptEntry)
	var systemOrder []string
	for _, c := range snapshot {
		if _, seen := bySystem[c.System]; !seen {
			systemOrder = append(systemOrder, c.System)
		}
		bySystem[c.System] = append(bySystem[c.System], c)
	}

	closureCtx := r.Context()
	if len(tableTxRes) > 0 {
		closureCtx = withTxEvalContext(closureCtx, &txEvalContext{
			TxResources: tableTxRes,
			ContainedVS: make(map[string]map[string]any),
			VisitedVS:   make(map[string]bool),
		})
	}
	groups := make([]map[string]any, 0, len(systemOrder))
	for _, sys := range systemOrder {
		entries := bySystem[sys]
		if len(entries) == 0 || minVersionFilter == 0 {
			continue
		}
		csConcepts, _, err := s.resolveCodeSystemConcepts(closureCtx, tenant, "", sys)
		if err != nil || len(csConcepts) == 0 {
			continue
		}
		parentsMap := buildCodeSystemParentsMap(csConcepts)

		var elements []map[string]any
		for i := range entries {
			src := entries[i]
			var targets []map[string]any
			for j := range entries {
				if i == j {
					continue
				}
				tgt := entries[j]
				if src.AddedAtVersion < minVersionFilter && tgt.AddedAtVersion < minVersionFilter {
					continue
				}
				if strings.EqualFold(src.Code, tgt.Code) {
					targets = append(targets, map[string]any{
						"code":        tgt.Code,
						"equivalence": "equal",
					})
				} else if codeIsAncestorOrEqual(tgt.Code, src.Code, parentsMap, false) {
					// tgt is an ancestor of src -> tgt subsumes src
					targets = append(targets, map[string]any{
						"code":        tgt.Code,
						"equivalence": "subsumes",
					})
				}
			}
			if len(targets) > 0 {
				el := map[string]any{
					"code":   src.Code,
					"target": targets,
				}
				if src.Display != "" {
					el["display"] = src.Display
				}
				elements = append(elements, el)
			}
		}
		if len(elements) > 0 {
			groups = append(groups, map[string]any{
				"source":  sys,
				"target":  sys,
				"element": elements,
			})
		}
	}

	out := map[string]any{
		"resourceType": "ConceptMap",
		"id":           name,
		"url":          fmt.Sprintf("http://flint.fhir.org/ConceptMap/%s", name),
		"version":      strconv.Itoa(curVersion),
		"name":         name,
		"status":       "active",
		"experimental": true,
		"date":         time.Now().UTC().Format(time.RFC3339),
	}
	if len(groups) > 0 {
		out["group"] = groups
	}

	s.writeTerminologyResourceResponse(w, r, "ConceptMap", out)
}
