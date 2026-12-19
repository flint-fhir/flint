package server

import (
	"bytes"
	"context"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/flint-fhir/flint/store"
)

// sqlOnFHIRViewDefinition represents an HL7 SQL-on-FHIR v2 ViewDefinition resource
// (https://build.fhir.org/ig/FHIR/sql-on-fhir-v2/StructureDefinition-ViewDefinition.html).
type sqlOnFHIRViewDefinition struct {
	ResourceType string              `json:"resourceType"`
	ID           string              `json:"id,omitempty"`
	URL          string              `json:"url,omitempty"`
	Name         string              `json:"name,omitempty"`
	Title        string              `json:"title,omitempty"`
	Status       string              `json:"status,omitempty"`
	Resource     string              `json:"resource"`
	Constant     []sqlOnFHIRConstant `json:"constant,omitempty"`
	Where        []sqlOnFHIRWhere    `json:"where,omitempty"`
	Select       []sqlOnFHIRSelect   `json:"select"`
}

type sqlOnFHIRConstant struct {
	Name              string   `json:"name"`
	ValueBase64Binary *string  `json:"valueBase64Binary,omitempty"`
	ValueBoolean      *bool    `json:"valueBoolean,omitempty"`
	ValueCanonical    *string  `json:"valueCanonical,omitempty"`
	ValueCode         *string  `json:"valueCode,omitempty"`
	ValueDate         *string  `json:"valueDate,omitempty"`
	ValueDateTime     *string  `json:"valueDateTime,omitempty"`
	ValueDecimal      *float64 `json:"valueDecimal,omitempty"`
	ValueID           *string  `json:"valueId,omitempty"`
	ValueInstant      *string  `json:"valueInstant,omitempty"`
	ValueInteger      *int     `json:"valueInteger,omitempty"`
	ValueInteger64    any      `json:"valueInteger64,omitempty"`
	ValueOID          *string  `json:"valueOid,omitempty"`
	ValuePositiveInt  *int     `json:"valuePositiveInt,omitempty"`
	ValueString       *string  `json:"valueString,omitempty"`
	ValueTime         *string  `json:"valueTime,omitempty"`
	ValueUnsignedInt  *int     `json:"valueUnsignedInt,omitempty"`
	ValueURI          *string  `json:"valueUri,omitempty"`
	ValueURL          *string  `json:"valueUrl,omitempty"`
	ValueUUID         *string  `json:"valueUuid,omitempty"`
}

type sqlOnFHIRWhere struct {
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
}

type sqlOnFHIRSelect struct {
	Column        []sqlOnFHIRColumn `json:"column,omitempty"`
	Select        []sqlOnFHIRSelect `json:"select,omitempty"`
	ForEach       string            `json:"forEach,omitempty"`
	ForEachOrNull string            `json:"forEachOrNull,omitempty"`
	Repeat        []string          `json:"repeat,omitempty"`
	Where         []sqlOnFHIRWhere  `json:"where,omitempty"`
	UnionAll      []sqlOnFHIRSelect `json:"unionAll,omitempty"`
}

type sqlOnFHIRColumn struct {
	Name        string `json:"name"`
	Path        string `json:"path"`
	Description string `json:"description,omitempty"`
	Type        string `json:"type,omitempty"`
	Collection  bool   `json:"collection,omitempty"`
	forEachPath string `json:"-"`
	forEachIdx  int    `json:"-"`
}

func builtinViewDefinitions() map[string]sqlOnFHIRViewDefinition {
	return map[string]sqlOnFHIRViewDefinition{
		"patient-demographics": {
			ResourceType: "ViewDefinition",
			ID:           "patient-demographics",
			Name:         "patient_demographics",
			Title:        "US Core Patient Demographics Tabular View",
			Status:       "active",
			Resource:     "Patient",
			Select: []sqlOnFHIRSelect{
				{
					Column: []sqlOnFHIRColumn{
						{Name: "id", Path: "getResourceKey()", Type: "string"},
						{Name: "family", Path: "name.family.first()", Type: "string"},
						{Name: "given", Path: "name.given.first()", Type: "string"},
						{Name: "gender", Path: "gender", Type: "code"},
						{Name: "birth_date", Path: "birthDate", Type: "date"},
						{Name: "active", Path: "active", Type: "boolean"},
					},
				},
			},
		},
		"observation-vitals": {
			ResourceType: "ViewDefinition",
			ID:           "observation-vitals",
			Name:         "observation_vitals",
			Title:        "US Core Vital Signs & Laboratory Observations Tabular View",
			Status:       "active",
			Resource:     "Observation",
			Select: []sqlOnFHIRSelect{
				{
					Column: []sqlOnFHIRColumn{
						{Name: "id", Path: "getResourceKey()", Type: "string"},
						{Name: "patient_id", Path: "subject.getReferenceKey('Patient')", Type: "string"},
						{Name: "status", Path: "status", Type: "code"},
						{Name: "code", Path: "code.coding.code.first()", Type: "code"},
						{Name: "system", Path: "code.coding.system.first()", Type: "uri"},
						{Name: "value", Path: "valueQuantity.value", Type: "decimal"},
						{Name: "unit", Path: "valueQuantity.code", Type: "code"},
						{Name: "effective", Path: "effectiveDateTime", Type: "dateTime"},
					},
				},
			},
		},
		"condition-problems": {
			ResourceType: "ViewDefinition",
			ID:           "condition-problems",
			Name:         "condition_problems",
			Title:        "US Core Condition Problems & Health Concerns Tabular View",
			Status:       "active",
			Resource:     "Condition",
			Select: []sqlOnFHIRSelect{
				{
					Column: []sqlOnFHIRColumn{
						{Name: "id", Path: "getResourceKey()", Type: "string"},
						{Name: "patient_id", Path: "subject.getReferenceKey('Patient')", Type: "string"},
						{Name: "clinical_status", Path: "clinicalStatus.coding.code.first()", Type: "code"},
						{Name: "code", Path: "code.coding.code.first()", Type: "code"},
						{Name: "system", Path: "code.coding.system.first()", Type: "uri"},
					},
				},
			},
		},
	}
}

func (s *Server) saveViewDefinition(tenant string, vd sqlOnFHIRViewDefinition) sqlOnFHIRViewDefinition {
	vd.ResourceType = "ViewDefinition"
	if strings.TrimSpace(vd.ID) == "" {
		vd.ID = uuid.NewString()
	}
	if strings.TrimSpace(vd.Status) == "" {
		vd.Status = "active"
	}
	if s.store != nil {
		if rawJSON, err := json.Marshal(vd); err == nil {
			_, _ = s.store.PutClusterState(context.Background(), store.ClusterStateRecord{
				Namespace: "view_definition",
				Key:       tenant + "|" + vd.ID,
				TenantID:  tenant,
				Value:     rawJSON,
			})
			return vd
		}
	}
	s.viewDefsMu.Lock()
	if s.viewDefs == nil {
		s.viewDefs = make(map[string]map[string]sqlOnFHIRViewDefinition)
	}
	if s.viewDefs[tenant] == nil {
		s.viewDefs[tenant] = make(map[string]sqlOnFHIRViewDefinition)
	}
	s.viewDefs[tenant][vd.ID] = vd
	s.viewDefsMu.Unlock()
	return vd
}

func (s *Server) listStoredViewDefinitions(ctx context.Context, tenant string) []sqlOnFHIRViewDefinition {
	if s.store != nil {
		recs, err := s.store.ListClusterStates(ctx, "view_definition", tenant)
		if err != nil {
			return nil
		}
		out := make([]sqlOnFHIRViewDefinition, 0, len(recs))
		for _, rec := range recs {
			var vd sqlOnFHIRViewDefinition
			if json.Unmarshal(rec.Value, &vd) == nil && vd.ID != "" {
				out = append(out, vd)
			}
		}
		return out
	}
	s.viewDefsMu.RLock()
	defer s.viewDefsMu.RUnlock()
	out := make([]sqlOnFHIRViewDefinition, 0, len(s.viewDefs[tenant]))
	for _, vd := range s.viewDefs[tenant] {
		out = append(out, vd)
	}
	return out
}

func (s *Server) resolveViewDefinitionByID(ctx context.Context, tenant, id string) (sqlOnFHIRViewDefinition, bool) {
	id = strings.TrimSpace(id)
	if slash := strings.LastIndexByte(id, '/'); slash != -1 {
		id = id[slash+1:]
	}
	if id == "" {
		return sqlOnFHIRViewDefinition{}, false
	}

	if s.store != nil {
		if rec, found, err := s.store.GetClusterState(ctx, "view_definition", tenant+"|"+id); err == nil && found && rec != nil {
			var vd sqlOnFHIRViewDefinition
			if json.Unmarshal(rec.Value, &vd) == nil && vd.ID != "" {
				return vd, true
			}
		}
		for _, vd := range s.listStoredViewDefinitions(ctx, tenant) {
			if strings.EqualFold(vd.Name, id) || (vd.URL != "" && strings.EqualFold(vd.URL, id)) {
				return vd, true
			}
		}
	} else {
		s.viewDefsMu.RLock()
		if byTenant, ok := s.viewDefs[tenant]; ok {
			if vd, found := byTenant[id]; found {
				s.viewDefsMu.RUnlock()
				return vd, true
			}
			for _, vd := range byTenant {
				if strings.EqualFold(vd.Name, id) || (vd.URL != "" && strings.EqualFold(vd.URL, id)) {
					s.viewDefsMu.RUnlock()
					return vd, true
				}
			}
		}
		s.viewDefsMu.RUnlock()
	}

	builtins := builtinViewDefinitions()
	if vd, ok := builtins[id]; ok {
		return vd, true
	}
	for _, vd := range builtins {
		if strings.EqualFold(vd.Name, id) {
			return vd, true
		}
	}

	if s.store != nil {
		if rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "Basic", id); err == nil && rec != nil {
			if m, err := s.protoToFHIRMapWithMeta("Basic", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); err == nil {
				if vd, ok := viewDefinitionFromMap(m); ok {
					return vd, true
				}
			}
		}
	}
	return sqlOnFHIRViewDefinition{}, false
}

func viewDefinitionFromMap(m map[string]any) (sqlOnFHIRViewDefinition, bool) {
	if m == nil {
		return sqlOnFHIRViewDefinition{}, false
	}
	res, _ := m["resource"].(string)
	if res == "" {
		return sqlOnFHIRViewDefinition{}, false
	}
	rawSelects, _ := m["select"].([]any)
	selects := parseViewSelectsFromSlice(rawSelects)
	if len(selects) == 0 {
		return sqlOnFHIRViewDefinition{}, false
	}
	id, _ := m["id"].(string)
	url, _ := m["url"].(string)
	name, _ := m["name"].(string)
	title, _ := m["title"].(string)
	status, _ := m["status"].(string)
	return sqlOnFHIRViewDefinition{
		ResourceType: "ViewDefinition",
		ID:           id,
		URL:          url,
		Name:         name,
		Title:        title,
		Status:       status,
		Resource:     res,
		Select:       selects,
	}, true
}

func parseViewSelectsFromSlice(raw []any) []sqlOnFHIRSelect {
	if len(raw) == 0 {
		return nil
	}
	out := make([]sqlOnFHIRSelect, 0, len(raw))
	for _, item := range raw {
		sm, ok := item.(map[string]any)
		if !ok {
			continue
		}
		var sel sqlOnFHIRSelect
		sel.ForEach, _ = sm["forEach"].(string)
		sel.ForEachOrNull, _ = sm["forEachOrNull"].(string)
		if rawRep, hasRep := sm["repeat"]; hasRep {
			if repArr, ok := rawRep.([]any); ok {
				sel.Repeat = make([]string, 0, len(repArr))
				for _, r := range repArr {
					if rs, okS := r.(string); okS {
						sel.Repeat = append(sel.Repeat, rs)
					}
				}
			}
		}
		if rawCols, ok := sm["column"].([]any); ok {
			for _, rc := range rawCols {
				cm, ok := rc.(map[string]any)
				if !ok {
					continue
				}
				cName, _ := cm["name"].(string)
				cPath, _ := cm["path"].(string)
				cDesc, _ := cm["description"].(string)
				cType, _ := cm["type"].(string)
				cColl, _ := cm["collection"].(bool)
				sel.Column = append(sel.Column, sqlOnFHIRColumn{
					Name:        cName,
					Path:        cPath,
					Description: cDesc,
					Type:        cType,
					Collection:  cColl,
				})
			}
		}
		if rawWhere, ok := sm["where"].([]any); ok {
			for _, rw := range rawWhere {
				wm, ok := rw.(map[string]any)
				if !ok {
					continue
				}
				wPath, _ := wm["path"].(string)
				wDesc, _ := wm["description"].(string)
				if strings.TrimSpace(wPath) != "" {
					sel.Where = append(sel.Where, sqlOnFHIRWhere{
						Path:        wPath,
						Description: wDesc,
					})
				}
			}
		}
		if rawSub, ok := sm["select"].([]any); ok {
			sel.Select = parseViewSelectsFromSlice(rawSub)
		}
		if rawUnion, ok := sm["unionAll"].([]any); ok {
			sel.UnionAll = parseViewSelectsFromSlice(rawUnion)
		}
		out = append(out, sel)
	}
	return out
}

func viewDefinitionToParametersMap(vd sqlOnFHIRViewDefinition) map[string]any {
	rawJSON, _ := json.Marshal(vd)
	params := []any{
		map[string]any{"name": "resourceType", "valueCode": "ViewDefinition"},
		map[string]any{"name": "id", "valueString": vd.ID},
		map[string]any{"name": "name", "valueString": vd.Name},
		map[string]any{"name": "status", "valueCode": vd.Status},
		map[string]any{"name": "resource", "valueCode": vd.Resource},
		map[string]any{"name": "viewDefinitionJson", "valueString": string(rawJSON)},
	}
	if vd.URL != "" {
		params = append(params, map[string]any{"name": "url", "valueUri": vd.URL})
	}
	if vd.Title != "" {
		params = append(params, map[string]any{"name": "title", "valueString": vd.Title})
	}
	return map[string]any{
		"resourceType": "Parameters",
		"id":           vd.ID,
		"parameter":    params,
	}
}

func viewDefinitionFromParametersMap(pm map[string]any) (sqlOnFHIRViewDefinition, bool) {
	if pm == nil {
		return sqlOnFHIRViewDefinition{}, false
	}
	rawParams, _ := pm["parameter"].([]any)
	var vd sqlOnFHIRViewDefinition
	vd.ResourceType = "ViewDefinition"
	for _, rp := range rawParams {
		pMap, ok := rp.(map[string]any)
		if !ok {
			continue
		}
		pName, _ := pMap["name"].(string)
		switch pName {
		case "viewDefinitionJson", "viewJson", "json":
			if js, ok := pMap["valueString"].(string); ok && strings.TrimSpace(js) != "" {
				var parsed sqlOnFHIRViewDefinition
				if err := json.Unmarshal([]byte(js), &parsed); err == nil && parsed.Resource != "" {
					return parsed, true
				}
			}
		case "id":
			if v, ok := pMap["valueString"].(string); ok && v != "" {
				vd.ID = v
			}
		case "url":
			if v, ok := pMap["valueUri"].(string); ok && v != "" {
				vd.URL = v
			} else if v, ok := pMap["valueString"].(string); ok && v != "" {
				vd.URL = v
			}
		case "name":
			if v, ok := pMap["valueString"].(string); ok && v != "" {
				vd.Name = v
			}
		case "title":
			if v, ok := pMap["valueString"].(string); ok && v != "" {
				vd.Title = v
			}
		case "status":
			if v, ok := pMap["valueCode"].(string); ok && v != "" {
				vd.Status = v
			} else if v, ok := pMap["valueString"].(string); ok && v != "" {
				vd.Status = v
			}
		case "resource":
			if v, ok := pMap["valueCode"].(string); ok && v != "" {
				vd.Resource = v
			} else if v, ok := pMap["valueString"].(string); ok && v != "" {
				vd.Resource = v
			}
		}
	}
	if vd.ID == "" {
		if id, ok := pm["id"].(string); ok {
			vd.ID = id
		}
	}
	if vd.Resource != "" && len(vd.Select) == 0 {
		vd.Select = []sqlOnFHIRSelect{
			{
				Column: []sqlOnFHIRColumn{
					{Name: "id", Path: "getResourceKey()", Type: "string"},
				},
			},
		}
		return vd, true
	}
	return vd, vd.Resource != "" && len(vd.Select) > 0
}

func isProtoFormatRequested(r *http.Request) bool {
	ok, _ := wantsProtoResponse(r)
	return ok
}

// handleViewDefinitionCRUD handles RESTful CRUD operations on /fhir/r4/{tenant}/ViewDefinition
// and /fhir/r4/{tenant}/ViewDefinition/{id}.
func (s *Server) handleViewDefinitionCRUD(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	id := strings.TrimSpace(r.PathValue("id"))

	switch r.Method {
	case http.MethodGet, http.MethodHead:
		if id != "" {
			vd, ok := s.resolveViewDefinitionByID(r.Context(), tenant, id)
			if !ok {
				writeValidateErrorOutcome(w, r, http.StatusNotFound, "not-found", fmt.Sprintf("ViewDefinition/%s not found", id))
				return
			}
			if isProtoFormatRequested(r) {
				s.writeOperationResponse(w, r, http.StatusOK, "Parameters", viewDefinitionToParametersMap(vd))
				return
			}
			w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			if r.Method != http.MethodHead {
				_ = json.NewEncoder(w).Encode(vd)
			}
			return
		}
		var entries []map[string]any
		var protoEntries []any
		seen := make(map[string]bool)
		for _, vd := range s.listStoredViewDefinitions(r.Context(), tenant) {
			seen[vd.ID] = true
			entries = append(entries, map[string]any{
				"fullUrl":  fmt.Sprintf("ViewDefinition/%s", vd.ID),
				"resource": vd,
			})
			protoEntries = append(protoEntries, map[string]any{
				"fullUrl":  fmt.Sprintf("ViewDefinition/%s", vd.ID),
				"resource": viewDefinitionToParametersMap(vd),
			})
		}
		for k, vd := range builtinViewDefinitions() {
			if !seen[k] {
				entries = append(entries, map[string]any{
					"fullUrl":  fmt.Sprintf("ViewDefinition/%s", vd.ID),
					"resource": vd,
				})
				protoEntries = append(protoEntries, map[string]any{
					"fullUrl":  fmt.Sprintf("ViewDefinition/%s", vd.ID),
					"resource": viewDefinitionToParametersMap(vd),
				})
			}
		}
		sort.Slice(entries, func(i, j int) bool {
			return fmt.Sprint(entries[i]["fullUrl"]) < fmt.Sprint(entries[j]["fullUrl"])
		})
		sort.Slice(protoEntries, func(i, j int) bool {
			ei, _ := protoEntries[i].(map[string]any)
			ej, _ := protoEntries[j].(map[string]any)
			return fmt.Sprint(ei["fullUrl"]) < fmt.Sprint(ej["fullUrl"])
		})
		if isProtoFormatRequested(r) {
			s.writeOperationResponse(w, r, http.StatusOK, "Bundle", map[string]any{
				"resourceType": "Bundle",
				"type":         "searchset",
				"total":        len(protoEntries),
				"entry":        protoEntries,
			})
			return
		}
		w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		if r.Method != http.MethodHead {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"resourceType": "Bundle",
				"type":         "searchset",
				"total":        len(entries),
				"entry":        entries,
			})
		}

	case http.MethodPost, http.MethodPut:
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", "failed to read request body")
			return
		}
		var vd sqlOnFHIRViewDefinition
		if isProtoContentType(r) {
			if pm, pErr := s.protoToFHIRMap("Parameters", bytes.TrimSpace(body)); pErr == nil && pm != nil {
				if parsed, ok := viewDefinitionFromParametersMap(pm); ok {
					vd = parsed
				}
			}
		}
		if vd.Resource == "" {
			if err := json.Unmarshal(body, &vd); err != nil {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid ViewDefinition payload: %v", err))
				return
			}
		}
		if id != "" {
			vd.ID = id
		}
		if err := validateViewDefinition(vd); err != nil {
			writeValidateErrorOutcome(w, r, http.StatusUnprocessableEntity, "invalid", err.Error())
			return
		}
		_, existed := s.resolveViewDefinitionByID(r.Context(), tenant, vd.ID)
		saved := s.saveViewDefinition(tenant, vd)
		status := http.StatusCreated
		if r.Method == http.MethodPut && existed {
			status = http.StatusOK
		}
		w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/ViewDefinition/%s", tenant, saved.ID))
		if isProtoFormatRequested(r) {
			s.writeOperationResponse(w, r, status, "Parameters", viewDefinitionToParametersMap(saved))
			return
		}
		w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(saved)

	case http.MethodDelete:
		if id == "" {
			writeValidateErrorOutcome(w, r, http.StatusBadRequest, "required", "ViewDefinition id is required for DELETE")
			return
		}
		if s.store != nil {
			_, _ = s.store.DeleteClusterState(r.Context(), "view_definition", tenant+"|"+id)
		} else {
			s.viewDefsMu.Lock()
			if s.viewDefs != nil && s.viewDefs[tenant] != nil {
				delete(s.viewDefs[tenant], id)
			}
			s.viewDefsMu.Unlock()
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		writeValidateErrorOutcome(w, r, http.StatusMethodNotAllowed, "not-supported", fmt.Sprintf("method %s not allowed", r.Method))
	}
}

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

type viewRunOptions struct {
	viewDef            sqlOnFHIRViewDefinition
	format             string
	dialect            string
	limit              int
	patientID          string
	groupID            string
	since              *time.Time
	includeHdrs        bool
	hasInlineResources bool
	inlineResources    []map[string]any
}

func unmarshalFHIRMapPreservingNumbers(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	normalizeJSONNumbersInMap(root)
	return root, nil
}

func normalizeJSONNumbersInMap(m map[string]any) {
	if m == nil {
		return
	}
	type decMeta struct {
		key  string
		text string
	}
	var metas []decMeta
	for k, v := range m {
		switch tv := v.(type) {
		case json.Number:
			s := tv.String()
			fv, err := tv.Float64()
			if err != nil {
				continue
			}
			m[k] = fv
			if strings.ContainsAny(s, ".eE") && !strings.HasPrefix(k, "_") {
				metas = append(metas, decMeta{key: k, text: s})
			}
		case map[string]any:
			normalizeJSONNumbersInMap(tv)
		case []any:
			normalizeJSONNumbersInSlice(tv)
		}
	}
	for _, dm := range metas {
		metaKey := "_" + dm.key
		pm, ok := m[metaKey].(map[string]any)
		if !ok || pm == nil {
			pm = make(map[string]any, 1)
			m[metaKey] = pm
		}
		pm["_decimalText"] = dm.text
	}
}

func normalizeJSONNumbersInSlice(s []any) {
	for i, v := range s {
		switch tv := v.(type) {
		case json.Number:
			if fv, err := tv.Float64(); err == nil {
				s[i] = fv
			}
		case map[string]any:
			normalizeJSONNumbersInMap(tv)
		case []any:
			normalizeJSONNumbersInSlice(tv)
		}
	}
}

func (s *Server) parseViewRunRequest(r *http.Request, defaultFormat string) (viewRunOptions, int, error) {
	tenant := r.PathValue("tenant")
	instanceID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()

	opts := viewRunOptions{
		format:      strings.TrimSpace(q.Get("_format")),
		dialect:     strings.ToLower(strings.TrimSpace(q.Get("dialect"))),
		patientID:   strings.TrimSpace(q.Get("patient")),
		groupID:     strings.TrimSpace(q.Get("group")),
		includeHdrs: true,
	}
	if hdrParam := strings.TrimSpace(q.Get("header")); strings.EqualFold(hdrParam, "false") || hdrParam == "0" {
		opts.includeHdrs = false
	}
	if limStr := strings.TrimSpace(q.Get("_limit")); limStr != "" {
		if n, err := strconv.Atoi(limStr); err == nil && n > 0 {
			opts.limit = n
		}
	}
	if sinceStr := strings.TrimSpace(q.Get("_since")); sinceStr != "" {
		if t, err := time.Parse(time.RFC3339, sinceStr); err == nil {
			opts.since = &t
		}
	}
	viewRef := strings.TrimSpace(q.Get("view"))
	if viewRef == "" {
		viewRef = strings.TrimSpace(q.Get("viewReference"))
	}

	var parsedVD *sqlOnFHIRViewDefinition
	if r.Method == http.MethodPost && r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err != nil {
			return opts, http.StatusBadRequest, fmt.Errorf("failed to read request body")
		}
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 {
			if isProtoContentType(r) {
				if pm, pErr := s.protoToFHIRMap("Parameters", trimmed); pErr == nil && pm != nil {
					if jb, jErr := json.Marshal(pm); jErr == nil {
						trimmed = jb
					}
				}
			}
			var probe struct {
				ResourceType string `json:"resourceType"`
			}
			if err := json.Unmarshal(trimmed, &probe); err != nil {
				return opts, http.StatusBadRequest, fmt.Errorf("invalid JSON payload: %w", err)
			}
			switch probe.ResourceType {
			case "ViewDefinition", "":
				var vd sqlOnFHIRViewDefinition
				if err := json.Unmarshal(trimmed, &vd); err != nil {
					return opts, http.StatusBadRequest, fmt.Errorf("invalid ViewDefinition JSON: %w", err)
				}
				if probe.ResourceType == "ViewDefinition" || vd.Resource != "" || len(vd.Select) > 0 || len(vd.Where) > 0 || len(vd.Constant) > 0 || (instanceID == "" && viewRef == "") {
					parsedVD = &vd
				}
			case "Parameters":
				var params struct {
					Parameter []struct {
						Name           string `json:"name"`
						ValueString    string `json:"valueString"`
						ValueCode      string `json:"valueCode"`
						ValueInteger   *int   `json:"valueInteger"`
						ValueBoolean   *bool  `json:"valueBoolean"`
						ValueInstant   string `json:"valueInstant"`
						ValueDateTime  string `json:"valueDateTime"`
						ValueReference *struct {
							Reference string `json:"reference"`
						} `json:"valueReference"`
						Resource json.RawMessage `json:"resource"`
					} `json:"parameter"`
				}
				if err := json.Unmarshal(trimmed, &params); err != nil {
					return opts, http.StatusBadRequest, fmt.Errorf("invalid Parameters JSON: %w", err)
				}
				for _, p := range params.Parameter {
					switch p.Name {
					case "viewResource", "view", "viewDefinitionJson", "viewJson":
						if len(p.Resource) > 0 {
							var vd sqlOnFHIRViewDefinition
							if err := json.Unmarshal(p.Resource, &vd); err != nil {
								return opts, http.StatusBadRequest, fmt.Errorf("invalid viewResource parameter: %w", err)
							}
							parsedVD = &vd
						} else if p.ValueString != "" {
							trimmedVal := strings.TrimSpace(p.ValueString)
							if strings.HasPrefix(trimmedVal, "{") {
								var vd sqlOnFHIRViewDefinition
								if err := json.Unmarshal([]byte(trimmedVal), &vd); err != nil {
									return opts, http.StatusBadRequest, fmt.Errorf("invalid inline ViewDefinition JSON in %s: %w", p.Name, err)
								}
								if vd.Resource == "" {
									return opts, http.StatusBadRequest, fmt.Errorf("invalid inline ViewDefinition JSON in %s: missing resource", p.Name)
								}
								parsedVD = &vd
							} else {
								viewRef = trimmedVal
							}
						}
					case "viewReference":
						if p.ValueReference != nil && p.ValueReference.Reference != "" {
							viewRef = p.ValueReference.Reference
						} else if p.ValueString != "" {
							viewRef = p.ValueString
						}
					case "_format", "format":
						if p.ValueCode != "" {
							opts.format = p.ValueCode
						} else if p.ValueString != "" {
							opts.format = p.ValueString
						}
					case "dialect":
						if p.ValueCode != "" {
							opts.dialect = strings.ToLower(strings.TrimSpace(p.ValueCode))
						} else if p.ValueString != "" {
							opts.dialect = strings.ToLower(strings.TrimSpace(p.ValueString))
						}
					case "_limit", "limit":
						if p.ValueInteger != nil && *p.ValueInteger > 0 {
							opts.limit = *p.ValueInteger
						}
					case "patient":
						if p.ValueReference != nil && p.ValueReference.Reference != "" {
							opts.patientID = p.ValueReference.Reference
						} else if p.ValueString != "" {
							opts.patientID = p.ValueString
						}
					case "group":
						if p.ValueReference != nil && p.ValueReference.Reference != "" {
							opts.groupID = p.ValueReference.Reference
						} else if p.ValueString != "" {
							opts.groupID = p.ValueString
						}
					case "_since", "since":
						rawSince := p.ValueInstant
						if rawSince == "" {
							rawSince = p.ValueDateTime
						}
						if rawSince == "" {
							rawSince = p.ValueString
						}
						if t, err := time.Parse(time.RFC3339, strings.TrimSpace(rawSince)); err == nil {
							opts.since = &t
						}
					case "header":
						if p.ValueBoolean != nil {
							opts.includeHdrs = *p.ValueBoolean
						}
					case "resource":
						if len(p.Resource) > 0 {
							opts.hasInlineResources = true
							rm, uErr := unmarshalFHIRMapPreservingNumbers(p.Resource)
							if uErr != nil {
								return opts, http.StatusBadRequest, fmt.Errorf("invalid inline resource parameter: %w", uErr)
							}
							opts.inlineResources = append(opts.inlineResources, rm)
						}
					}
				}
			default:
				return opts, http.StatusBadRequest, fmt.Errorf("expected ViewDefinition or Parameters resource, got %q", probe.ResourceType)
			}
		}
	}

	if parsedVD != nil {
		opts.viewDef = *parsedVD
	} else {
		lookupID := instanceID
		if lookupID == "" {
			lookupID = viewRef
		}
		if lookupID == "" {
			return opts, http.StatusBadRequest, fmt.Errorf("ViewDefinition is required (provide instance ID, 'view' query parameter, or inline ViewDefinition / Parameters body)")
		}
		vd, ok := s.resolveViewDefinitionByID(r.Context(), tenant, lookupID)
		if !ok {
			return opts, http.StatusNotFound, fmt.Errorf("ViewDefinition/%s not found", lookupID)
		}
		opts.viewDef = vd
	}

	if err := validateViewDefinition(opts.viewDef); err != nil {
		return opts, http.StatusUnprocessableEntity, err
	}

	if opts.format == "" {
		accept := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept")))
		switch {
		case strings.Contains(accept, "x-protobuf") || strings.Contains(accept, "fhir+protobuf") || strings.Contains(accept, "application/protobuf"):
			opts.format = "application/x-protobuf"
		case strings.Contains(accept, "text/tab-separated-values") || strings.Contains(accept, "text/tsv"):
			opts.format = "text/tab-separated-values"
		case strings.Contains(accept, "text/csv"):
			opts.format = "text/csv"
		case strings.Contains(accept, "ndjson"):
			opts.format = "application/ndjson"
		case strings.Contains(accept, "json"):
			opts.format = "application/json"
		default:
			opts.format = defaultFormat
		}
	}
	return opts, http.StatusOK, nil
}

// handleViewDefinitionRun handles GET/POST /fhir/r4/{tenant}/ViewDefinition/$run
// and /fhir/r4/{tenant}/ViewDefinition/{id}/$run per the HL7 SQL-on-FHIR v2 specification.
func (s *Server) handleViewDefinitionRun(w http.ResponseWriter, r *http.Request) {
	s.executeViewDefinition(w, r, "application/json")
}

// handleViewDefinitionExport handles GET/POST /fhir/r4/{tenant}/ViewDefinition/$export
// and /fhir/r4/{tenant}/ViewDefinition/{id}/$export per the HL7 SQL-on-FHIR v2 specification.
func (s *Server) handleViewDefinitionExport(w http.ResponseWriter, r *http.Request) {
	s.executeViewDefinition(w, r, "application/ndjson")
}

func (s *Server) executeViewDefinition(w http.ResponseWriter, r *http.Request, defaultFormat string) {
	tenant := r.PathValue("tenant")
	opts, status, err := s.parseViewRunRequest(r, defaultFormat)
	if err != nil {
		if status == http.StatusNotFound {
			writeValidateErrorOutcome(w, r, status, "not-found", err.Error())
		} else {
			writeValidateErrorOutcome(w, r, status, "invalid", err.Error())
		}
		return
	}

	targetType := strings.TrimSpace(opts.viewDef.Resource)
	_, inProtoRegistry := s.protoRegistry[targetType]
	if !opts.hasInlineResources && !inProtoRegistry {
		writeValidateErrorOutcome(w, r, http.StatusUnprocessableEntity, "not-supported", fmt.Sprintf("unsupported ViewDefinition target resource type %q", targetType))
		return
	}

	constMap := buildViewConstantReplacements(opts.viewDef.Constant)
	columns := collectViewDefinitionColumns(opts.viewDef.Select)

	if s.metrics != nil {
		s.metrics.sqlOnFHIRRunsTotal.Add(1)
	}

	var rows []map[string]any
	if opts.hasInlineResources {
		for _, root := range opts.inlineResources {
			if opts.limit > 0 && len(rows) >= opts.limit {
				break
			}
			rt, _ := root["resourceType"].(string)
			if rt != targetType {
				continue
			}
			resRows, evalErr := evaluateViewDefinitionOnResource(root, opts.viewDef, constMap)
			if evalErr != nil {
				writeOperationOutcome(w, http.StatusUnprocessableEntity, "business-rule", evalErr.Error())
				return
			}
			for _, row := range resRows {
				rows = append(rows, row)
				if opts.limit > 0 && len(rows) >= opts.limit {
					break
				}
			}
		}
	} else {
		exportParams := store.ExportParams{
			TenantID:      tenant,
			ResourceTypes: []string{targetType},
			Since:         opts.since,
		}
		if opts.patientID != "" {
			patID := opts.patientID
			if slash := strings.LastIndexByte(patID, '/'); slash != -1 {
				patID = patID[slash+1:]
			}
			exportParams.PatientID = patID
		}
		if opts.groupID != "" {
			grpID := opts.groupID
			if slash := strings.LastIndexByte(grpID, '/'); slash != -1 {
				grpID = grpID[slash+1:]
			}
			grpRes, gErr := s.store.GroupEverything(r.Context(), store.GroupEverythingParams{
				TenantID: tenant,
				GroupID:  grpID,
			})
			if gErr == nil && grpRes != nil {
				var patIDs []string
				for _, m := range grpRes.Matches {
					if m.ResType == "Patient" {
						patIDs = append(patIDs, m.ResID)
					}
				}
				exportParams.PatientIDs = patIDs
			}
		}

		err = s.streamExportResources(r.Context(), exportParams, func(sr store.SearchResult) error {
			if opts.limit > 0 && len(rows) >= opts.limit {
				return nil
			}
			root, pErr := s.protoToFHIRMapWithMeta(sr.ResType, sr.ResourceProto, sr.ResVersion, sr.LastUpdated)
			if pErr != nil {
				return nil
			}
			resRows, evalErr := evaluateViewDefinitionOnResource(root, opts.viewDef, constMap)
			if evalErr != nil {
				return evalErr
			}
			for _, row := range resRows {
				rows = append(rows, row)
				if opts.limit > 0 && len(rows) >= opts.limit {
					break
				}
			}
			return nil
		})
		if err != nil {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "business-rule", err.Error())
			return
		}
	}

	w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
	w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
	if s.analyticalStore != nil {
		if backend := strings.TrimSpace(s.analyticalStore.BackendName()); backend != "" {
			w.Header().Set("X-Flint-Analytical-Backend", backend)
		}
	}
	if inProtoRegistry {
		if sqlRes, sqlErr := s.transpileViewDefinitionToZeroJSONSQL(tenant, opts); sqlErr == nil && sqlRes.sql != "" {
			w.Header().Set("X-Flint-Generated-SQL", strings.Join(strings.Fields(sqlRes.sql), " "))
		}
	}

	fmtLower := strings.ToLower(strings.TrimSpace(opts.format))
	switch {
	case strings.Contains(fmtLower, "protobuf") || isProtoFormatRequested(r):
		viewName := opts.viewDef.Name
		if viewName == "" {
			viewName = opts.viewDef.ID
		}
		paramList := []any{
			map[string]any{"name": "viewName", "valueString": viewName},
			map[string]any{"name": "resource", "valueCode": opts.viewDef.Resource},
			map[string]any{"name": "storageModel", "valueString": "zero-json-proto3"},
			map[string]any{"name": "rowCount", "valueInteger": len(rows)},
		}
		for _, row := range rows {
			var parts []any
			for _, c := range columns {
				val := row[c.Name]
				if val == nil {
					continue
				}
				switch v := val.(type) {
				case bool:
					parts = append(parts, map[string]any{"name": c.Name, "valueBoolean": v})
				case int:
					parts = append(parts, map[string]any{"name": c.Name, "valueInteger": v})
				case int64:
					parts = append(parts, map[string]any{"name": c.Name, "valueInteger": int(v)})
				default:
					parts = append(parts, map[string]any{"name": c.Name, "valueString": formatCSVCellValue(v)})
				}
			}
			paramList = append(paramList, map[string]any{
				"name": "row",
				"part": parts,
			})
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
			"resourceType": "Parameters",
			"parameter":    paramList,
		})

	case strings.Contains(fmtLower, "tab-separated-values") || strings.Contains(fmtLower, "tsv"):
		w.Header().Set("Content-Type", "text/tab-separated-values; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		cw := csv.NewWriter(w)
		cw.Comma = '\t'
		if opts.includeHdrs {
			hdr := make([]string, len(columns))
			for i, c := range columns {
				hdr[i] = c.Name
			}
			_ = cw.Write(hdr)
		}
		for _, row := range rows {
			rec := make([]string, len(columns))
			for i, c := range columns {
				rec[i] = formatCSVCellValue(row[c.Name])
			}
			_ = cw.Write(rec)
		}
		cw.Flush()

	case strings.Contains(fmtLower, "csv"):
		w.Header().Set("Content-Type", "text/csv; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		cw := csv.NewWriter(w)
		if opts.includeHdrs {
			hdr := make([]string, len(columns))
			for i, c := range columns {
				hdr[i] = c.Name
			}
			_ = cw.Write(hdr)
		}
		for _, row := range rows {
			rec := make([]string, len(columns))
			for i, c := range columns {
				rec[i] = formatCSVCellValue(row[c.Name])
			}
			_ = cw.Write(rec)
		}
		cw.Flush()

	case strings.Contains(fmtLower, "ndjson"):
		w.Header().Set("Content-Type", "application/ndjson; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		for _, row := range rows {
			line, _ := marshalOrderedViewRow(row, columns)
			_, _ = w.Write(line)
			_, _ = w.Write([]byte("\n"))
		}

	default:
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		var buf bytes.Buffer
		buf.WriteByte('[')
		for i, row := range rows {
			if i > 0 {
				buf.WriteByte(',')
			}
			b, _ := marshalOrderedViewRow(row, columns)
			buf.Write(b)
		}
		buf.WriteByte(']')
		_, _ = w.Write(buf.Bytes())
	}
}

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

// handleSyncAnalytics handles POST/GET /fhir/r4/{tenant}/$sync-analytics to backfill or verify
// synchronization between the primary transactional store and the analytical replica store.
func (s *Server) handleSyncAnalytics(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	if r.Method == http.MethodPost && r.Body != nil {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", "failed to read request body")
			return
		}
		trimmed := bytes.TrimSpace(body)
		if len(trimmed) > 0 {
			if isProtoContentType(r) {
				if _, err := s.protoToFHIRMap("Parameters", trimmed); err != nil {
					writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid Protobuf Parameters payload: %v", err))
					return
				}
			} else {
				var probe struct {
					ResourceType string `json:"resourceType"`
				}
				if err := json.Unmarshal(trimmed, &probe); err != nil || (probe.ResourceType != "" && probe.ResourceType != "Parameters") {
					writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", "invalid Parameters payload")
					return
				}
			}
		}
	}

	storageBackend := string(store.BackendPostgres)
	analyticalBackend := "none"

	if s.analyticalStore != nil {
		if b := strings.TrimSpace(s.analyticalStore.BackendName()); b != "" {
			analyticalBackend = b
			w.Header().Set("X-Flint-Analytical-Backend", b)
		}
	}
	if as, ok := s.primaryStore.(store.AnalyticalStore); ok && !store.IsNil(as) {
		if b := strings.TrimSpace(as.BackendName()); b != "" {
			storageBackend = b
		}
	}

	synced := 0
	var repWrites, repDeletes, repErrors, totalSynced uint64
	var lastSyncTime string

	if hyb, ok := s.store.(*store.HybridStore); ok && hyb != nil {
		n, err := hyb.SyncTenant(r.Context(), tenant)
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", fmt.Sprintf("analytical sync failed: %v", err))
			return
		}
		synced = n
		repWrites = hyb.ReplicatedWrites()
		repDeletes = hyb.ReplicatedDeletes()
		repErrors = hyb.ReplicationErrors()
		totalSynced = hyb.SyncedResources()
		if ts := hyb.LastSyncTime(); !ts.IsZero() {
			lastSyncTime = ts.Format(time.RFC3339)
		}
	} else if s.store != nil {
		_ = s.streamExportResources(r.Context(), store.ExportParams{TenantID: tenant}, func(_ store.SearchResult) error {
			synced++
			return nil
		})
		totalSynced = uint64(synced)
	}

	params := []map[string]any{
		{"name": "tenant", "valueString": tenant},
		{"name": "storageBackend", "valueCode": storageBackend},
		{"name": "analyticalBackend", "valueCode": analyticalBackend},
		{"name": "syncedResources", "valueInteger": synced},
		{"name": "totalSyncedResources", "valueInteger": int(totalSynced)},
		{"name": "replicatedWrites", "valueInteger": int(repWrites)},
		{"name": "replicatedDeletes", "valueInteger": int(repDeletes)},
		{"name": "replicationErrors", "valueInteger": int(repErrors)},
	}
	if lastSyncTime != "" {
		params = append(params, map[string]any{"name": "lastSyncTime", "valueDateTime": lastSyncTime})
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    params,
	})
}

type zeroJSONTranspiledSQL struct {
	dialect      string
	storageModel string
	targetTable  string
	sql          string
	columnMaps   []map[string]any
}

// handleViewDefinitionSQL handles GET/POST /fhir/r4/{tenant}/ViewDefinition/$sql,
// /fhir/r4/{tenant}/ViewDefinition/{id}/$sql, and /fhir/r4/{tenant}/$sql.
// It transpiles an HL7 SQL-on-FHIR v2 ViewDefinition directly into Zero-JSON SQL
// targeting either Apache Doris Unique Key Merge-on-Write columnar tables
// (fhir_patient, fhir_observation, fhir_condition, fhir_resource) or PostgreSQL/SQLite
// covering spidx_* tables (with zero JSONB / VARIANT / json_extract).
func (s *Server) handleViewDefinitionSQL(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	opts, status, err := s.parseViewRunRequest(r, "application/fhir+json")
	if err != nil {
		if status == http.StatusNotFound {
			writeValidateErrorOutcome(w, r, status, "not-found", err.Error())
		} else {
			writeValidateErrorOutcome(w, r, status, "invalid", err.Error())
		}
		return
	}

	targetType := strings.TrimSpace(opts.viewDef.Resource)
	if _, ok := s.protoRegistry[targetType]; !ok {
		writeValidateErrorOutcome(w, r, http.StatusUnprocessableEntity, "not-supported", fmt.Sprintf("unsupported ViewDefinition target resource type %q", targetType))
		return
	}

	res, err := s.transpileViewDefinitionToZeroJSONSQL(tenant, opts)
	if err != nil {
		writeValidateErrorOutcome(w, r, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	w.Header().Set("X-Flint-Storage-Model", res.storageModel)
	if s.analyticalStore != nil {
		if b := strings.TrimSpace(s.analyticalStore.BackendName()); b != "" {
			w.Header().Set("X-Flint-Analytical-Backend", b)
		}
	}

	fmtLower := strings.ToLower(strings.TrimSpace(opts.format))
	acceptLower := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept")))
	if strings.Contains(fmtLower, "sql") || strings.Contains(fmtLower, "text/plain") || strings.Contains(acceptLower, "application/sql") {
		w.Header().Set("Content-Type", "application/sql; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(res.sql + "\n"))
		return
	}

	viewName := opts.viewDef.Name
	if viewName == "" {
		viewName = opts.viewDef.ID
	}
	params := []map[string]any{
		{"name": "viewName", "valueString": viewName},
		{"name": "resource", "valueCode": targetType},
		{"name": "dialect", "valueCode": res.dialect},
		{"name": "storageModel", "valueString": res.storageModel},
		{"name": "targetTable", "valueString": res.targetTable},
		{"name": "sql", "valueString": res.sql},
	}
	params = append(params, res.columnMaps...)

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    params,
	})
}

func (s *Server) transpileViewDefinitionToZeroJSONSQL(tenant string, opts viewRunOptions) (zeroJSONTranspiledSQL, error) {
	dialect := strings.ToLower(strings.TrimSpace(opts.dialect))
	if dialect == "" {
		if s.analyticalStore != nil {
			b := strings.ToLower(strings.TrimSpace(s.analyticalStore.BackendName()))
			switch {
			case strings.Contains(b, "doris"):
				dialect = "doris"
			case strings.Contains(b, "sqlite"):
				dialect = "sqlite"
			default:
				dialect = "postgres"
			}
		} else {
			dialect = "postgres"
		}
	}
	switch dialect {
	case "doris", "postgres", "postgresql", "sqlite":
		if dialect == "postgresql" {
			dialect = "postgres"
		}
	default:
		return zeroJSONTranspiledSQL{}, fmt.Errorf("unsupported SQL dialect %q (valid: doris, postgres, sqlite)", dialect)
	}

	constMap := buildViewSQLConstantReplacements(opts.viewDef.Constant)
	forEachSpecs, columns, rootSelectWherePaths := extractViewForEachSpecsAndColumns(opts.viewDef.Select)
	for i := range forEachSpecs {
		forEachSpecs[i].forEachPath = substituteViewConstants(strings.TrimSpace(forEachSpecs[i].forEachPath), constMap)
	}
	branchSpecs := extractViewUnionBranchSpecs(opts.viewDef.Select)
	rawForEachPath, forEachOuter := extractViewForEachSpec(opts.viewDef.Select)
	forEachPath := substituteViewConstants(strings.TrimSpace(rawForEachPath), constMap)
	if len(forEachSpecs) > 0 && forEachPath == "" {
		forEachPath = forEachSpecs[0].forEachPath
		forEachOuter = forEachSpecs[0].isOuter
	}
	resType := strings.TrimSpace(opts.viewDef.Resource)
	escapedTenant := strings.ReplaceAll(tenant, "'", "''")

	resolveColForEach := func(col sqlOnFHIRColumn, exprPath string) (string, int) {
		if col.forEachIdx > 0 {
			return substituteViewConstants(strings.TrimSpace(col.forEachPath), constMap), col.forEachIdx
		}
		if len(forEachSpecs) == 1 && !isRootScopedColumnPath(exprPath) {
			return forEachSpecs[0].forEachPath, forEachSpecs[0].aliasIdx
		}
		if forEachPath != "" && len(forEachSpecs) == 0 && !isRootScopedColumnPath(exprPath) {
			return forEachPath, 1
		}
		for _, bs := range branchSpecs {
			for _, feSpec := range bs.forEachSpecs {
				bFE := substituteViewConstants(strings.TrimSpace(feSpec.forEachPath), constMap)
				if bFE != "" && (exprPath == bFE || strings.HasPrefix(exprPath, bFE+".")) {
					return bFE, feSpec.aliasIdx
				}
			}
			bFE := substituteViewConstants(strings.TrimSpace(bs.forEachPath), constMap)
			if bFE != "" && (exprPath == bFE || strings.HasPrefix(exprPath, bFE+".")) {
				return bFE, 1
			}
		}
		return "", 0
	}

	if dialect == "doris" {
		coreTable, isCore := store.CoreResourceTableName(resType)
		targetTable := "fhir_resource_index"
		if isCore {
			targetTable = coreTable
		}

		colMaps := make([]map[string]any, 0, len(columns))
		for _, col := range columns {
			exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
			colFE, colAliasIdx := resolveColForEach(col, exprPath)
			var sqlExpr, sourceCol string
			if col.Collection {
				sqlExpr, sourceCol = dorisZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
			} else {
				sqlExpr, sourceCol = dorisZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
			}
			colMaps = append(colMaps, map[string]any{
				"name": "column",
				"part": []map[string]any{
					{"name": "name", "valueString": col.Name},
					{"name": "fhirpath", "valueString": exprPath},
					{"name": "storageColumn", "valueString": sourceCol},
					{"name": "sqlExpression", "valueString": sqlExpr},
				},
			})
		}

		var whereConds []string
		whereConds = append(whereConds, fmt.Sprintf("r.tenant_id = '%s'", escapedTenant))
		if !isCore {
			whereConds = append(whereConds, fmt.Sprintf("r.res_type = '%s'", strings.ReplaceAll(resType, "'", "''")))
		}
		whereConds = append(whereConds, "r.is_deleted = FALSE")
		if opts.patientID != "" {
			patID := opts.patientID
			if slash := strings.LastIndexByte(patID, '/'); slash != -1 {
				patID = patID[slash+1:]
			}
			whereConds = append(whereConds, fmt.Sprintf("r.patient_id = '%s'", strings.ReplaceAll(patID, "'", "''")))
		}
		if opts.since != nil && !opts.since.IsZero() {
			whereConds = append(whereConds, fmt.Sprintf("r.last_updated >= '%s'", opts.since.UTC().Format("2006-01-02 15:04:05")))
		}
		for _, w := range opts.viewDef.Where {
			wPath := substituteViewConstants(strings.TrimSpace(w.Path), constMap)
			if forEachPath != "" && len(branchSpecs) <= 1 && strings.Contains(wPath, "$this") {
				valExpr, sysExpr := dorisForEachTokenExprsWithAlias(forEachPath, 1)
				if feSQL, ok := forEachElemWhereSQL(wPath, forEachPath, valExpr, sysExpr, "doris"); ok {
					whereConds = append(whereConds, feSQL)
					continue
				}
			}
			if wSQL := dorisZeroJSONWhereExpr(wPath, isCore); wSQL != "" {
				whereConds = append(whereConds, wSQL)
			} else if forEachPath != "" && len(branchSpecs) <= 1 {
				valExpr, sysExpr := dorisForEachTokenExprsWithAlias(forEachPath, 1)
				if feSQL, ok := forEachElemWhereSQL(wPath, forEachPath, valExpr, sysExpr, "doris"); ok {
					whereConds = append(whereConds, feSQL)
				}
			}
		}

		var sqlQuery string
		if len(branchSpecs) > 1 {
			branchQueries := make([]string, 0, len(branchSpecs))
			for _, bSpec := range branchSpecs {
				bFE := substituteViewConstants(strings.TrimSpace(bSpec.forEachPath), constMap)
				var bLateral strings.Builder
				bWhereConds := append([]string(nil), whereConds...)
				if len(bSpec.forEachSpecs) > 0 {
					for _, feSpec := range bSpec.forEachSpecs {
						fePath := substituteViewConstants(strings.TrimSpace(feSpec.forEachPath), constMap)
						bLateral.WriteString(buildDorisForEachLateralClauseWithAlias(fePath, feSpec.isOuter, feSpec.aliasIdx))
						valExpr, sysExpr := dorisForEachTokenExprsWithAlias(fePath, feSpec.aliasIdx)
						for _, sw := range feSpec.wherePaths {
							swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
							if feSQL, ok := forEachElemWhereSQL(swPath, fePath, valExpr, sysExpr, "doris"); ok {
								bWhereConds = append(bWhereConds, feSQL)
								continue
							}
							if wSQL := dorisZeroJSONWhereExpr(swPath, isCore); wSQL != "" {
								bWhereConds = append(bWhereConds, wSQL)
							}
						}
					}
				} else {
					bLateral.WriteString(buildDorisForEachLateralClause(bFE, bSpec.isOuter))
				}
				for _, sw := range bSpec.wherePaths {
					swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
					if bFE != "" && len(bSpec.forEachSpecs) == 0 {
						valExpr, sysExpr := dorisForEachTokenExprsWithAlias(bFE, 1)
						if feSQL, ok := forEachElemWhereSQL(swPath, bFE, valExpr, sysExpr, "doris"); ok {
							bWhereConds = append(bWhereConds, feSQL)
							continue
						}
					}
					if wSQL := dorisZeroJSONWhereExpr(swPath, isCore); wSQL != "" {
						bWhereConds = append(bWhereConds, wSQL)
					}
				}
				selectExprs := make([]string, 0, len(bSpec.columns))
				for _, col := range bSpec.columns {
					exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
					colFE := substituteViewConstants(strings.TrimSpace(col.forEachPath), constMap)
					colAliasIdx := col.forEachIdx
					if colAliasIdx == 0 && len(bSpec.forEachSpecs) <= 1 && bFE != "" && !isRootScopedColumnPath(exprPath) {
						colFE = bFE
						colAliasIdx = 1
					}
					var sqlExpr string
					if col.Collection {
						sqlExpr, _ = dorisZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
					} else {
						sqlExpr, _ = dorisZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
					}
					selectExprs = append(selectExprs, fmt.Sprintf("%s AS %s", sqlExpr, col.Name))
				}
				branchQueries = append(branchQueries, fmt.Sprintf("SELECT %s FROM %s r%s WHERE %s",
					strings.Join(selectExprs, ", "),
					targetTable,
					bLateral.String(),
					strings.Join(bWhereConds, " AND "),
				))
			}
			sqlQuery = strings.Join(branchQueries, " UNION ALL ")
		} else {
			var lateralClauses strings.Builder
			if len(forEachSpecs) > 0 {
				for _, feSpec := range forEachSpecs {
					lateralClauses.WriteString(buildDorisForEachLateralClauseWithAlias(feSpec.forEachPath, feSpec.isOuter, feSpec.aliasIdx))
					valExpr, sysExpr := dorisForEachTokenExprsWithAlias(feSpec.forEachPath, feSpec.aliasIdx)
					for _, sw := range feSpec.wherePaths {
						swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
						if feSQL, ok := forEachElemWhereSQL(swPath, feSpec.forEachPath, valExpr, sysExpr, "doris"); ok {
							whereConds = append(whereConds, feSQL)
							continue
						}
						if wSQL := dorisZeroJSONWhereExpr(swPath, isCore); wSQL != "" {
							whereConds = append(whereConds, wSQL)
						}
					}
				}
			} else {
				lateralClauses.WriteString(buildDorisForEachLateralClause(forEachPath, forEachOuter))
			}
			for _, sw := range rootSelectWherePaths {
				swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
				if wSQL := dorisZeroJSONWhereExpr(swPath, isCore); wSQL != "" {
					whereConds = append(whereConds, wSQL)
				}
			}
			whereClause := strings.Join(whereConds, " AND ")
			selectExprs := make([]string, 0, len(columns))
			for _, col := range columns {
				exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
				colFE, colAliasIdx := resolveColForEach(col, exprPath)
				var sqlExpr string
				if col.Collection {
					sqlExpr, _ = dorisZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
				} else {
					sqlExpr, _ = dorisZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, isCore)
				}
				selectExprs = append(selectExprs, fmt.Sprintf("%s AS %s", sqlExpr, col.Name))
			}
			sqlQuery = fmt.Sprintf("SELECT %s FROM %s r%s WHERE %s ORDER BY r.res_id ASC",
				strings.Join(selectExprs, ", "),
				targetTable,
				lateralClauses.String(),
				whereClause,
			)
		}
		if opts.limit > 0 {
			sqlQuery += fmt.Sprintf(" LIMIT %d", opts.limit)
		}

		return zeroJSONTranspiledSQL{
			dialect:      "doris",
			storageModel: "zero-json-proto3-doris-mow",
			targetTable:  targetTable,
			sql:          sqlQuery,
			columnMaps:   colMaps,
		}, nil
	}

	// PostgreSQL / SQLite Zero-JSONB spidx_* covering index transpilation
	colMaps := make([]map[string]any, 0, len(columns))
	for _, col := range columns {
		exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
		colFE, colAliasIdx := resolveColForEach(col, exprPath)
		var sqlExpr, sourceTbl string
		if col.Collection {
			sqlExpr, sourceTbl = spidxZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
		} else {
			sqlExpr, sourceTbl = spidxZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
		}
		colMaps = append(colMaps, map[string]any{
			"name": "column",
			"part": []map[string]any{
				{"name": "name", "valueString": col.Name},
				{"name": "fhirpath", "valueString": exprPath},
				{"name": "storageTable", "valueString": sourceTbl},
				{"name": "sqlExpression", "valueString": sqlExpr},
			},
		})
	}

	var whereConds []string
	whereConds = append(whereConds, fmt.Sprintf("r.tenant_id = '%s'", escapedTenant))
	whereConds = append(whereConds, fmt.Sprintf("r.res_type = '%s'", strings.ReplaceAll(resType, "'", "''")))
	if dialect == "sqlite" {
		whereConds = append(whereConds, "r.is_deleted = 0")
	} else {
		whereConds = append(whereConds, "r.is_deleted = FALSE")
	}
	if opts.patientID != "" {
		patID := opts.patientID
		if slash := strings.LastIndexByte(patID, '/'); slash != -1 {
			patID = patID[slash+1:]
		}
		escapedPat := strings.ReplaceAll(patID, "'", "''")
		if strings.EqualFold(resType, "Patient") {
			whereConds = append(whereConds, fmt.Sprintf("r.res_id = '%s'", escapedPat))
		} else {
			whereConds = append(whereConds, fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name IN ('patient', 'subject') AND ref.target_id = '%s')", escapedPat))
		}
	}
	feValExpr, feSysExpr := spidxForEachTokenExprsWithAlias(forEachPath, dialect, 1)
	for _, w := range opts.viewDef.Where {
		wPath := substituteViewConstants(strings.TrimSpace(w.Path), constMap)
		if forEachPath != "" && len(branchSpecs) <= 1 && strings.Contains(wPath, "$this") {
			if feSQL, ok := forEachElemWhereSQL(wPath, forEachPath, feValExpr, feSysExpr, dialect); ok {
				whereConds = append(whereConds, feSQL)
				continue
			}
		}
		if wSQL := spidxZeroJSONWhereExprForDialect(wPath, dialect); wSQL != "" {
			whereConds = append(whereConds, wSQL)
		} else if forEachPath != "" && len(branchSpecs) <= 1 {
			if feSQL, ok := forEachElemWhereSQL(wPath, forEachPath, feValExpr, feSysExpr, dialect); ok {
				whereConds = append(whereConds, feSQL)
			}
		}
	}

	var sqlQuery string
	if len(branchSpecs) > 1 {
		branchQueries := make([]string, 0, len(branchSpecs))
		for _, bSpec := range branchSpecs {
			bFE := substituteViewConstants(strings.TrimSpace(bSpec.forEachPath), constMap)
			var bJoin strings.Builder
			bWhereConds := append([]string(nil), whereConds...)
			if len(bSpec.forEachSpecs) > 0 {
				for _, feSpec := range bSpec.forEachSpecs {
					fePath := substituteViewConstants(strings.TrimSpace(feSpec.forEachPath), constMap)
					bJoin.WriteString(buildSpidxForEachJoinClauseWithAlias(fePath, feSpec.isOuter, dialect, feSpec.aliasIdx))
					specValExpr, specSysExpr := spidxForEachTokenExprsWithAlias(fePath, dialect, feSpec.aliasIdx)
					for _, sw := range feSpec.wherePaths {
						swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
						if feSQL, ok := forEachElemWhereSQL(swPath, fePath, specValExpr, specSysExpr, dialect); ok {
							bWhereConds = append(bWhereConds, feSQL)
							continue
						}
						if wSQL := spidxZeroJSONWhereExprForDialect(swPath, dialect); wSQL != "" {
							bWhereConds = append(bWhereConds, wSQL)
						}
					}
				}
			} else {
				bJoin.WriteString(buildSpidxForEachJoinClause(bFE, bSpec.isOuter, dialect))
			}
			bValExpr, bSysExpr := spidxForEachTokenExprsWithAlias(bFE, dialect, 1)
			for _, sw := range bSpec.wherePaths {
				swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
				if bFE != "" && len(bSpec.forEachSpecs) == 0 {
					if feSQL, ok := forEachElemWhereSQL(swPath, bFE, bValExpr, bSysExpr, dialect); ok {
						bWhereConds = append(bWhereConds, feSQL)
						continue
					}
				}
				if wSQL := spidxZeroJSONWhereExprForDialect(swPath, dialect); wSQL != "" {
					bWhereConds = append(bWhereConds, wSQL)
				}
			}
			selectExprs := make([]string, 0, len(bSpec.columns))
			for _, col := range bSpec.columns {
				exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
				colFE := substituteViewConstants(strings.TrimSpace(col.forEachPath), constMap)
				colAliasIdx := col.forEachIdx
				if colAliasIdx == 0 && len(bSpec.forEachSpecs) <= 1 && bFE != "" && !isRootScopedColumnPath(exprPath) {
					colFE = bFE
					colAliasIdx = 1
				}
				var sqlExpr string
				if col.Collection {
					sqlExpr, _ = spidxZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
				} else {
					sqlExpr, _ = spidxZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
				}
				selectExprs = append(selectExprs, fmt.Sprintf("%s AS %s", sqlExpr, col.Name))
			}
			branchQueries = append(branchQueries, fmt.Sprintf("SELECT %s FROM fhir_resource r%s WHERE %s",
				strings.Join(selectExprs, ", "),
				bJoin.String(),
				strings.Join(bWhereConds, " AND "),
			))
		}
		sqlQuery = strings.Join(branchQueries, " UNION ALL ")
	} else {
		var joinClauses strings.Builder
		if len(forEachSpecs) > 0 {
			for _, feSpec := range forEachSpecs {
				joinClauses.WriteString(buildSpidxForEachJoinClauseWithAlias(feSpec.forEachPath, feSpec.isOuter, dialect, feSpec.aliasIdx))
				specValExpr, specSysExpr := spidxForEachTokenExprsWithAlias(feSpec.forEachPath, dialect, feSpec.aliasIdx)
				for _, sw := range feSpec.wherePaths {
					swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
					if feSQL, ok := forEachElemWhereSQL(swPath, feSpec.forEachPath, specValExpr, specSysExpr, dialect); ok {
						whereConds = append(whereConds, feSQL)
						continue
					}
					if wSQL := spidxZeroJSONWhereExprForDialect(swPath, dialect); wSQL != "" {
						whereConds = append(whereConds, wSQL)
					}
				}
			}
		} else {
			joinClauses.WriteString(buildSpidxForEachJoinClause(forEachPath, forEachOuter, dialect))
		}
		for _, sw := range rootSelectWherePaths {
			swPath := substituteViewConstants(strings.TrimSpace(sw), constMap)
			if wSQL := spidxZeroJSONWhereExprForDialect(swPath, dialect); wSQL != "" {
				whereConds = append(whereConds, wSQL)
			}
		}
		whereClause := strings.Join(whereConds, " AND ")
		selectExprs := make([]string, 0, len(columns))
		for _, col := range columns {
			exprPath := substituteViewConstants(strings.TrimSpace(col.Path), constMap)
			colFE, colAliasIdx := resolveColForEach(col, exprPath)
			var sqlExpr string
			if col.Collection {
				sqlExpr, _ = spidxZeroJSONForEachCollectionColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
			} else {
				sqlExpr, _ = spidxZeroJSONForEachColumnExprWithAlias(exprPath, colFE, colAliasIdx, dialect)
			}
			selectExprs = append(selectExprs, fmt.Sprintf("%s AS %s", sqlExpr, col.Name))
		}
		sqlQuery = fmt.Sprintf("SELECT %s FROM fhir_resource r%s WHERE %s ORDER BY r.res_id ASC",
			strings.Join(selectExprs, ", "),
			joinClauses.String(),
			whereClause,
		)
	}
	if opts.limit > 0 {
		sqlQuery += fmt.Sprintf(" LIMIT %d", opts.limit)
	}

	return zeroJSONTranspiledSQL{
		dialect:      dialect,
		storageModel: "zero-jsonb-proto3-spidx",
		targetTable:  "fhir_resource",
		sql:          sqlQuery,
		columnMaps:   colMaps,
	}, nil
}

func dorisZeroJSONCollectionColumnExpr(fhirPath string) (string, string) {
	return dorisZeroJSONCollectionColumnExprWithCore(fhirPath, true)
}

func dorisZeroJSONCollectionColumnExprWithCore(fhirPath string, isCore bool) (string, string) {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(fhirPath))
	if expr, src, ok := tryCompileRootSplitCharsCollectionExpr(p, "doris", isCore); ok {
		return expr, src
	}
	if strings.HasSuffix(p, ".sort()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sort()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_SORT(%s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".sort[]"
	}
	if strings.HasSuffix(p, ".sortDesc()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sortDesc()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_REVERSE_SORT(%s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".sortDesc[]"
	}
	if strings.HasSuffix(p, ".distinct()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".distinct()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_DISTINCT(%s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".distinct[]"
	}
	if strings.HasSuffix(p, ".tail()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".tail()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_SLICE(%s, 2)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".tail[]"
	}
	if idx := strings.LastIndex(p, ".union("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".union("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".union(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("ARRAY_UNION(%s, %s)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".union[]"
	}
	if idx := strings.LastIndex(p, ".combine("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".combine("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".combine(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("ARRAY_CONCAT(%s, %s)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".combine[]"
	}
	if idx := strings.LastIndex(p, ".intersect("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".intersect("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".intersect(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("ARRAY_INTERSECT(%s, %s)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".intersect[]"
	}
	if idx := strings.LastIndex(p, ".exclude("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".exclude("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".exclude(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("ARRAY_EXCEPT(%s, %s)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".exclude[]"
	}
	if idx := strings.LastIndex(p, ".split("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".split("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".split("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, false)
		return fmt.Sprintf("SPLIT_BY_STRING(%s, '%s')", colExpr, escapedSep), colSrc + ".split[]"
	}
	if strings.HasSuffix(p, ".toChars()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toChars()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, true)
		return fmt.Sprintf("SPLIT_BY_STRING(%s, '')", colExpr), colSrc + ".toChars[]"
	}
	if idx := strings.LastIndex(p, ".skip("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".skip("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		if n, err := strconv.Atoi(strings.TrimSpace(p[idx+len(".skip(") : len(p)-1])); err == nil && n >= 0 {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("ARRAY_SLICE(%s, %d)", collExpr, n+1), strings.TrimSuffix(collSrc, "[]") + ".skip[]"
		}
	}
	if idx := strings.LastIndex(p, ".take("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".take("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		if n, err := strconv.Atoi(strings.TrimSpace(p[idx+len(".take(") : len(p)-1])); err == nil && n >= 0 {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("ARRAY_SLICE(%s, 1, %d)", collExpr, n), strings.TrimSuffix(collSrc, "[]") + ".take[]"
		}
	}
	if strings.HasSuffix(p, ".lower()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".lower()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> LOWER(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".lower[]"
	}
	if strings.HasSuffix(p, ".upper()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".upper()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> UPPER(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".upper[]"
	}
	if strings.HasSuffix(p, ".trim()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".trim()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> TRIM(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".trim[]"
	}
	if strings.HasSuffix(p, ".length()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".length()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CHAR_LENGTH(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".length[]"
	}
	if strings.HasSuffix(p, ".toInteger()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toInteger()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CAST(x AS BIGINT), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".toInteger[]"
	}
	if strings.HasSuffix(p, ".toDecimal()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDecimal()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CAST(x AS DOUBLE), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".toDecimal[]"
	}
	if strings.HasSuffix(p, ".toString()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toString()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CAST(x AS STRING), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".toString[]"
	}
	if idx := strings.LastIndex(p, ".indexOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".indexOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSub := strings.Trim(strings.TrimSpace(p[idx+len(".indexOf("):len(p)-1]), "'\"")
		escapedSub := strings.ReplaceAll(rawSub, "'", "''")
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> (LOCATE('%s', x) - 1), %s)", escapedSub, collExpr), strings.TrimSuffix(collSrc, "[]") + ".indexOf[]"
	}
	if idx := strings.LastIndex(p, ".replaceMatches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replaceMatches(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replaceMatches(") : len(p)-1])
		if len(args) == 2 {
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("ARRAY_MAP(x -> REGEXP_REPLACE(x, '%s', '%s'), %s)", pat, sub, collExpr), strings.TrimSuffix(collSrc, "[]") + ".replaceMatches[]"
		}
	}
	if idx := strings.LastIndex(p, ".replace("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replace(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replace(") : len(p)-1])
		if len(args) == 2 {
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(x, '%s', '%s'), %s)", pat, sub, collExpr), strings.TrimSuffix(collSrc, "[]") + ".replace[]"
		}
	}
	if idx := strings.LastIndex(p, ".substring("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".substring(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".substring(") : len(p)-1])
		if len(args) >= 1 {
			if startIdx, err := strconv.Atoi(strings.TrimSpace(args[0])); err == nil && startIdx >= 0 {
				collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
				if len(args) >= 2 {
					if length, err := strconv.Atoi(strings.TrimSpace(args[1])); err == nil && length >= 0 {
						return fmt.Sprintf("ARRAY_MAP(x -> SUBSTR(x, %d, %d), %s)", startIdx+1, length, collExpr), strings.TrimSuffix(collSrc, "[]") + ".substring[]"
					}
				}
				return fmt.Sprintf("ARRAY_MAP(x -> SUBSTR(x, %d), %s)", startIdx+1, collExpr), strings.TrimSuffix(collSrc, "[]") + ".substring[]"
			}
		}
	}
	if strings.HasSuffix(p, ".abs()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".abs()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> ABS(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".abs[]"
	}
	if strings.HasSuffix(p, ".ceiling()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ceiling()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> CEIL(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".ceiling[]"
	}
	if strings.HasSuffix(p, ".floor()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".floor()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> FLOOR(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".floor[]"
	}
	if strings.HasSuffix(p, ".truncate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".truncate()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> TRUNCATE(x, 0), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".truncate[]"
	}
	if idx := strings.LastIndex(p, ".round("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".round(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".round(") : len(p)-1])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if argStr == "" {
			return fmt.Sprintf("ARRAY_MAP(x -> ROUND(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".round[]"
		}
		if prec, err := strconv.Atoi(argStr); err == nil {
			return fmt.Sprintf("ARRAY_MAP(x -> ROUND(x, %d), %s)", prec, collExpr), strings.TrimSuffix(collSrc, "[]") + ".round[]"
		}
	}
	if strings.HasSuffix(p, ".sqrt()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sqrt()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> SQRT(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".sqrt[]"
	}
	if strings.HasSuffix(p, ".exp()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".exp()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> EXP(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".exp[]"
	}
	if strings.HasSuffix(p, ".ln()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ln()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> LN(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".ln[]"
	}
	if idx := strings.LastIndex(p, ".log("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".log(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".log(") : len(p)-1])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> LOG(%s, x), %s)", argStr, collExpr), strings.TrimSuffix(collSrc, "[]") + ".log[]"
	}
	if idx := strings.LastIndex(p, ".power("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".power(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".power(") : len(p)-1])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_MAP(x -> POW(x, %s), %s)", argStr, collExpr), strings.TrimSuffix(collSrc, "[]") + ".power[]"
	}
	if idx := strings.LastIndex(p, ".encode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".encode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".encode("):len(p)-1]), "'\""))
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if fmtArg == "hex" {
			return fmt.Sprintf("ARRAY_MAP(x -> HEX(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".encode(hex)[]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> TO_BASE64(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".encode(base64)[]"
	}
	if idx := strings.LastIndex(p, ".decode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".decode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".decode("):len(p)-1]), "'\""))
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if fmtArg == "hex" {
			return fmt.Sprintf("ARRAY_MAP(x -> UNHEX(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".decode(hex)[]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> FROM_BASE64(x), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".decode(base64)[]"
	}
	if idx := strings.LastIndex(p, ".escape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".escape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".escape("):len(p)-1]), "'\""))
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if fmtArg == "json" {
			return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(REPLACE(x, '\\\\', '\\\\\\\\'), '\"', '\\\\\"'), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".escape(json)[]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(REPLACE(REPLACE(x, '&', '&amp;'), '<', '&lt;'), '>', '&gt;'), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".escape(html)[]"
	}
	if idx := strings.LastIndex(p, ".unescape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".unescape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".unescape("):len(p)-1]), "'\""))
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		if fmtArg == "json" {
			return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(REPLACE(x, '\\\\\"', '\"'), '\\\\\\\\', '\\\\'), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".unescape(json)[]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> REPLACE(REPLACE(REPLACE(x, '&gt;', '>'), '&lt;', '<'), '&amp;', '&'), %s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".unescape(html)[]"
	}
	if idx := strings.LastIndex(p, ".select("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".select(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		proj := strings.TrimSpace(p[idx+len(".select(") : len(p)-1])
		if strings.Contains(proj, "$this") {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			if projSQL, _, okProj := buildElemSelectExprSQL(proj, "x", "doris"); okProj {
				return fmt.Sprintf("ARRAY_MAP(x -> %s, %s)", projSQL, collExpr), strings.TrimSuffix(collSrc, "[]") + ".select[]"
			}
		}
	}
	if idx := strings.LastIndex(p, ".where("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".where(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		crit := strings.TrimSpace(p[idx+len(".where(") : len(p)-1])
		if strings.Contains(crit, "$this") {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			baseMods := parseSpidxCollectionModifiers(basePath)
			if predSQL, okPred := buildElemWherePredicateSQL(crit, "x", "doris", baseMods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("ARRAY_FILTER(x -> %s, %s)", predSQL, collExpr), strings.TrimSuffix(collSrc, "[]") + ".where[]"
			}
		}
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '|', 2), ARRAY_FILTER(x -> x LIKE '%s=%s|%%', r.code_tokens))", spSys, escapedSys), "code_tokens[" + spSys + "|" + sysVal + "][]"
	}
	if spRef, refTail, okRef := parseReferenceCollectionPath(p); okRef {
		tailTrim := strings.TrimPrefix(refTail, ".")
		if targetType, rest, okRefKey := parseForEachGetReferenceKey(tailTrim); okRefKey && rest == "" {
			if targetType != "" {
				escapedType := strings.ReplaceAll(targetType, "'", "''")
				return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '/', 2), ARRAY_FILTER(x -> x LIKE '%s=%s/%%', r.ref_tokens))", spRef, escapedType), "ref_tokens[" + spRef + ":" + targetType + "][]"
			}
			return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '/', 2), ARRAY_FILTER(x -> x LIKE '%s=%%', r.ref_tokens))", spRef), "ref_tokens[" + spRef + "][]"
		}
		if tailTrim == "type" {
			return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(SPLIT_PART(x, '=', 2), '/', 1), ARRAY_FILTER(x -> x LIKE '%s=%%', r.ref_tokens))", spRef), "ref_tokens[" + spRef + ".type][]"
		}
		return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '=', 2), ARRAY_FILTER(x -> x LIKE '%s=%%', r.ref_tokens))", spRef), "ref_tokens[" + spRef + "][]"
	}
	sp := normalizeFHIRPathToSearchParam(p)
	if strings.HasPrefix(p, "name") || p == "given" || p == "family" || strings.HasPrefix(p, "address") || strings.HasPrefix(p, "telecom") {
		return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '=', 2), ARRAY_FILTER(x -> x LIKE '%s=%%', r.string_tokens))", sp), "string_tokens[" + sp + "][]"
	}
	return fmt.Sprintf("ARRAY_MAP(x -> SPLIT_PART(x, '|', 2), ARRAY_FILTER(x -> x LIKE '%s=|%%', r.code_tokens))", sp), "code_tokens[" + sp + "][]"
}

func splitTopLevelCommaArgs(inner string) []string {
	var out []string
	inQuote := false
	parenDepth := 0
	start := 0
	for i := 0; i < len(inner); i++ {
		ch := inner[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' && parenDepth > 0 {
			parenDepth--
			continue
		}
		if parenDepth == 0 && ch == ',' {
			if part := strings.TrimSpace(inner[start:i]); part != "" {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	if tail := strings.TrimSpace(inner[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

func isSetOpFHIRPath(p string) bool {
	for _, call := range []string{".union(", ".combine(", ".intersect(", ".exclude("} {
		if idx := strings.LastIndex(p, call); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(call):len(p)-1], ").") {
			return true
		}
	}
	return false
}

func spidxSubqueryForPath(fhirPath string) (string, string) {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(fhirPath))
	for _, setSpec := range []struct {
		call   string
		sqlOp  string
		suffix string
	}{
		{".union(", "UNION", ".union"},
		{".combine(", "UNION ALL", ".combine"},
		{".intersect(", "INTERSECT", ".intersect"},
		{".exclude(", "EXCEPT", ".exclude"},
	} {
		if idx := strings.LastIndex(p, setSpec.call); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(setSpec.call):len(p)-1], ").") {
			basePath := strings.TrimSpace(p[:idx])
			otherPath := strings.TrimSpace(p[idx+len(setSpec.call) : len(p)-1])
			lhsSub, lhsSrc := spidxSubqueryForPath(basePath)
			rhsSub, _ := spidxSubqueryForPath(otherPath)
			return fmt.Sprintf("%s %s %s", lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
		}
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf("SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s'", spSys, escapedSys), "spidx_token"
	}
	if spRef, refTail, okRef := parseReferenceCollectionPath(p); okRef {
		tailTrim := strings.TrimPrefix(refTail, ".")
		if targetType, rest, okRefKey := parseForEachGetReferenceKey(tailTrim); okRefKey && rest == "" {
			if targetType != "" {
				escapedType := strings.ReplaceAll(targetType, "'", "''")
				return fmt.Sprintf("SELECT ref.target_id AS sp_value FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s' AND ref.target_type = '%s'", spRef, escapedType), "spidx_reference"
			}
			return fmt.Sprintf("SELECT ref.target_id AS sp_value FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s'", spRef), "spidx_reference"
		}
		if tailTrim == "type" {
			return fmt.Sprintf("SELECT ref.target_type AS sp_value FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s'", spRef), "spidx_reference"
		}
		return fmt.Sprintf("SELECT (ref.target_type || '/' || ref.target_id) AS sp_value FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s'", spRef), "spidx_reference"
	}
	sp := normalizeFHIRPathToSearchParam(p)
	isStringParam := strings.HasPrefix(p, "name") || p == "given" || p == "family" || strings.HasPrefix(p, "address") || strings.HasPrefix(p, "telecom")
	if isStringParam {
		return fmt.Sprintf("SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s'", sp), "spidx_string"
	}
	return fmt.Sprintf("SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s'", sp), "spidx_token"
}

type spidxElemTransform struct {
	kind              string
	arg1              string
	arg2              string
	aggInit           string
	int1              int
	int2              int
	hasInt2           bool
	isToChars         bool
	isDistinct        bool
	sortDir           string
	offset            int
	takeLimit         int
	hasTake           bool
	whereCrit         string
	selectProj        string
	isNumProj         bool
	isBoolProj        bool
	selectBeforeWhere bool
	setOp             string
	lhsChain          *splitCharsModChain
	rhsChain          *splitCharsModChain
	setOther          *splitCharsModChain
	overrideExpr      string
	overrideCollExpr  string
}

func hasSplitOrToCharsCall(s string) bool {
	return strings.Contains(s, ".split(") || strings.Contains(s, ".toChars()")
}

func normalizeSplitCharsPipeUnion(expr string) string {
	s := strings.TrimSpace(expr)
	if !strings.Contains(s, "|") || !hasSplitOrToCharsCall(s) {
		return s
	}
	if lhs, rhs, ok := splitTopLevelPipeUnion(s); ok && hasSplitOrToCharsCall(lhs) && hasSplitOrToCharsCall(rhs) {
		return fmt.Sprintf("%s.union(%s)", stripOuterParens(normalizeSplitCharsPipeUnion(lhs)), stripOuterParens(normalizeSplitCharsPipeUnion(rhs)))
	}
	if len(s) >= 4 && s[0] == '(' {
		closeIdx := findMatchingCloseParen(s, 0)
		if closeIdx > 1 {
			inner := stripOuterParens(strings.TrimSpace(s[1:closeIdx]))
			if lhs, rhs, ok := splitTopLevelPipeUnion(inner); ok && hasSplitOrToCharsCall(lhs) && hasSplitOrToCharsCall(rhs) {
				return fmt.Sprintf("%s.union(%s)%s", stripOuterParens(normalizeSplitCharsPipeUnion(lhs)), stripOuterParens(normalizeSplitCharsPipeUnion(rhs)), s[closeIdx+1:])
			}
			normInner := normalizeSplitCharsPipeUnion(inner)
			if normInner != inner {
				return normInner + s[closeIdx+1:]
			}
		}
	}
	return s
}

func extractAggregateStringJoinSep(aggExpr string) string {
	s := strings.TrimSpace(aggExpr)
	lower := strings.ToLower(s)
	if strings.HasPrefix(lower, "iif(") && strings.HasSuffix(s, ")") {
		args := splitTopLevelCommaArgs(s[4 : len(s)-1])
		if len(args) == 3 {
			s = strings.TrimSpace(args[2])
		}
	}
	for _, pt := range splitTopLevelConcatOp(s) {
		pt = strings.TrimSpace(pt)
		if len(pt) >= 2 && pt[0] == '\'' && pt[len(pt)-1] == '\'' {
			return strings.ReplaceAll(pt[1:len(pt)-1], `\'`, `'`)
		}
	}
	return ""
}

type splitCharsModChain struct {
	basePath          string
	isToChars         bool
	splitSep          string
	isDistinct        bool
	sortDir           string
	offset            int
	hasSkip           bool
	isTail            bool
	hasTake           bool
	takeLimit         int
	whereCrit         string
	selectProj        string
	isNumProj         bool
	isBoolProj        bool
	selectBeforeWhere bool
	setOp             string
	lhsChain          *splitCharsModChain
	rhsChain          *splitCharsModChain
	setOther          *splitCharsModChain
	overrideExpr      string
	overrideCollExpr  string
	tagMiddle         string
}

func (c splitCharsModChain) hasMods() bool {
	return c.isDistinct || c.sortDir != "" || c.hasSkip || c.isTail || c.hasTake || c.whereCrit != "" || c.selectProj != "" || c.setOp != ""
}

func (c splitCharsModChain) toTransform(kind, arg2 string, int1 int) spidxElemTransform {
	return spidxElemTransform{
		kind:              kind,
		arg1:              c.splitSep,
		arg2:              arg2,
		int1:              int1,
		isToChars:         c.isToChars,
		isDistinct:        c.isDistinct,
		sortDir:           c.sortDir,
		offset:            c.offset,
		takeLimit:         c.takeLimit,
		hasTake:           c.hasTake,
		whereCrit:         c.whereCrit,
		selectProj:        c.selectProj,
		isNumProj:         c.isNumProj,
		isBoolProj:        c.isBoolProj,
		selectBeforeWhere: c.selectBeforeWhere,
		setOp:             c.setOp,
		lhsChain:          c.lhsChain,
		rhsChain:          c.rhsChain,
		setOther:          c.setOther,
		overrideExpr:      c.overrideExpr,
		overrideCollExpr:  c.overrideCollExpr,
	}
}

func (c splitCharsModChain) baseTag() string {
	if c.setOp != "" && c.lhsChain != nil {
		return c.lhsChain.baseTag() + c.tagMiddle
	}
	if c.isToChars {
		return ".toChars" + c.tagMiddle
	}
	return ".split" + c.tagMiddle
}

func parseCompatSplitOrToCharsChain(rhsStr, expectedBasePath string) (splitCharsModChain, bool) {
	rhsStr = normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(rhsStr)))
	if rhsChain, ok := parseSplitOrToCharsChain(rhsStr); ok {
		if rhsChain.basePath == expectedBasePath || (isRootSplitBasePath(expectedBasePath) && isRootSplitChain(rhsChain)) {
			return rhsChain, true
		}
	}
	norm := replaceForEachFieldRefsWithThis(strings.TrimSpace(rhsStr))
	for _, pfx := range []string{"$this.reference.", "reference.", "$this.system.", "system.", "$this.type.", "type."} {
		if strings.HasPrefix(norm, pfx) && expectedBasePath != "$this" {
			norm = expectedBasePath + "." + norm[len(pfx):]
			break
		}
	}
	if _, rest, okKey := parseForEachGetReferenceKey(norm); okKey && strings.HasPrefix(rest, ".") && expectedBasePath != "$this" {
		norm = expectedBasePath + rest
	}
	if strings.HasPrefix(norm, "$this.") && expectedBasePath != "$this" {
		norm = expectedBasePath + norm[len("$this"):]
	}
	if rhsChain, ok := parseSplitOrToCharsChain(norm); ok && rhsChain.basePath == expectedBasePath {
		return rhsChain, true
	}
	return splitCharsModChain{}, false
}

func parseSplitOrToCharsChain(prefix string) (splitCharsModChain, bool) {
	cur := normalizeSplitCharsPipeUnion(stripOuterParens(strings.TrimSpace(prefix)))
	var chain splitCharsModChain
	var midTags []string
	for {
		if strings.HasSuffix(cur, ".distinct()") {
			chain.isDistinct = true
			midTags = append([]string{".distinct"}, midTags...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".distinct()")])
			continue
		}
		if strings.HasSuffix(cur, ".sort()") {
			chain.sortDir = "ASC"
			midTags = append([]string{".sort"}, midTags...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sort()")])
			continue
		}
		if strings.HasSuffix(cur, ".sortDesc()") {
			chain.sortDir = "DESC"
			midTags = append([]string{".sortDesc"}, midTags...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".sortDesc()")])
			continue
		}
		if strings.HasSuffix(cur, ".tail()") {
			chain.isTail = true
			chain.offset++
			midTags = append([]string{".tail"}, midTags...)
			cur = strings.TrimSpace(cur[:len(cur)-len(".tail()")])
			continue
		}
		if idx := strings.LastIndex(cur, ".skip("); idx != -1 && strings.HasSuffix(cur, ")") && !strings.Contains(cur[idx+len(".skip("):len(cur)-1], ").") {
			if n, err := strconv.Atoi(strings.TrimSpace(cur[idx+len(".skip(") : len(cur)-1])); err == nil && n >= 0 {
				chain.hasSkip = true
				chain.offset += n
				midTags = append([]string{".skip"}, midTags...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".take("); idx != -1 && strings.HasSuffix(cur, ")") && !strings.Contains(cur[idx+len(".take("):len(cur)-1], ").") {
			if n, err := strconv.Atoi(strings.TrimSpace(cur[idx+len(".take(") : len(cur)-1])); err == nil && n >= 0 {
				if !chain.hasTake || n < chain.takeLimit {
					chain.takeLimit = n
				}
				chain.hasTake = true
				midTags = append([]string{".take"}, midTags...)
				cur = strings.TrimSpace(cur[:idx])
				continue
			}
		}
		if idx := strings.LastIndex(cur, ".select("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".select(")-1) == len(cur)-1 {
			proj := strings.TrimSpace(cur[idx+len(".select(") : len(cur)-1])
			if strings.Contains(proj, "$this") {
				if _, isNum, okProj := buildElemSelectExprSQL(proj, "x", "postgres"); okProj {
					chain.selectProj = proj
					chain.isNumProj = isNum
					chain.isBoolProj = strings.HasSuffix(proj, ".toBoolean()") || strings.HasSuffix(proj, ".isDistinct()") || strings.Contains(proj, ".convertsTo") || strings.Contains(proj, ".comparable(")
					if chain.whereCrit != "" {
						chain.selectBeforeWhere = true
					}
					midTags = append([]string{".select"}, midTags...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
				if _, okPred := buildElemWherePredicateSQL(proj, "x", "postgres", false); okPred {
					chain.selectProj = proj
					chain.isNumProj = false
					chain.isBoolProj = true
					if chain.whereCrit != "" {
						chain.selectBeforeWhere = true
					}
					midTags = append([]string{".select"}, midTags...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
			}
		}
		if idx := strings.LastIndex(cur, ".where("); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(".where(")-1) == len(cur)-1 {
			crit := strings.TrimSpace(cur[idx+len(".where(") : len(cur)-1])
			if strings.Contains(crit, "$this") {
				if _, okPred := buildElemWherePredicateSQL(crit, "x", "postgres", false); okPred {
					chain.whereCrit = crit
					midTags = append([]string{".where"}, midTags...)
					cur = strings.TrimSpace(cur[:idx])
					continue
				}
			}
		}
		break
	}
	cur = normalizeSplitCharsPipeUnion(stripOuterParens(cur))
	for _, setSpec := range []struct {
		call string
		op   string
		tag  string
	}{
		{".union(", "union", ".union"},
		{".combine(", "combine", ".combine"},
		{".intersect(", "intersect", ".intersect"},
		{".exclude(", "exclude", ".exclude"},
	} {
		if idx := strings.LastIndex(cur, setSpec.call); idx != -1 && strings.HasSuffix(cur, ")") && findMatchingCloseParen(cur, idx+len(setSpec.call)-1) == len(cur)-1 {
			lhsStr := strings.TrimSpace(cur[:idx])
			rhsStr := strings.TrimSpace(cur[idx+len(setSpec.call) : len(cur)-1])
			if lhsChain, okL := parseSplitOrToCharsChain(lhsStr); okL {
				if rhsChain, okR := parseCompatSplitOrToCharsChain(rhsStr, lhsChain.basePath); okR {
					chain.basePath = lhsChain.basePath
					chain.setOp = setSpec.op
					chain.lhsChain = &lhsChain
					chain.rhsChain = &rhsChain
					chain.tagMiddle = setSpec.tag + strings.Join(midTags, "")
					return chain, true
				}
			}
		}
	}
	chain.tagMiddle = strings.Join(midTags, "")
	if splitBase, rawSep, okSplit := parseTrailingSplitCall(cur); okSplit {
		chain.basePath = splitBase
		chain.splitSep = rawSep
		return chain, true
	}
	if strings.HasSuffix(cur, ".toChars()") {
		chain.basePath = strings.TrimSpace(cur[:len(cur)-len(".toChars()")])
		chain.isToChars = true
		return chain, true
	}
	return splitCharsModChain{}, false
}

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

func buildDorisSplitChainArray(expr string, tr spidxElemTransform) string {
	if tr.overrideExpr != "" {
		expr = tr.overrideExpr
	}
	var arrExpr string
	if tr.setOp != "" && tr.lhsChain != nil && tr.rhsChain != nil {
		lhsArr := buildDorisSplitChainArray(expr, tr.lhsChain.toTransform("", "", 0))
		rhsArr := buildDorisSplitChainArray(expr, tr.rhsChain.toTransform("", "", 0))
		switch tr.setOp {
		case "union":
			arrExpr = fmt.Sprintf("ARRAY_UNION(%s, %s)", lhsArr, rhsArr)
		case "combine":
			arrExpr = fmt.Sprintf("ARRAY_CONCAT(%s, %s)", lhsArr, rhsArr)
		case "intersect":
			arrExpr = fmt.Sprintf("ARRAY_INTERSECT(%s, %s)", lhsArr, rhsArr)
		case "exclude":
			arrExpr = fmt.Sprintf("ARRAY_EXCEPT(%s, %s)", lhsArr, rhsArr)
		}
	} else {
		escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
		if tr.overrideCollExpr != "" {
			arrExpr = fmt.Sprintf("ARRAY_FLATTEN(ARRAY_MAP(fe_el -> SPLIT_BY_STRING(fe_el, '%s'), %s))", escapedSep, tr.overrideCollExpr)
			if tr.isToChars {
				arrExpr = fmt.Sprintf("ARRAY_FLATTEN(ARRAY_MAP(fe_el -> SPLIT_BY_STRING(fe_el, ''), %s))", tr.overrideCollExpr)
			}
		} else {
			arrExpr = fmt.Sprintf("SPLIT_BY_STRING(%s, '%s')", expr, escapedSep)
			if tr.isToChars {
				arrExpr = fmt.Sprintf("SPLIT_BY_STRING(%s, '')", expr)
			}
		}
	}
	applySelect := func(inArr string) string {
		if tr.selectProj == "" {
			return inArr
		}
		if tr.isBoolProj {
			if predSQL, ok := buildElemWherePredicateSQL(tr.selectProj, "x", "doris", false); ok {
				return fmt.Sprintf("ARRAY_MAP(x -> %s, %s)", predSQL, inArr)
			}
		} else if projSQL, _, ok := buildElemSelectExprSQL(tr.selectProj, "x", "doris"); ok {
			return fmt.Sprintf("ARRAY_MAP(x -> %s, %s)", projSQL, inArr)
		}
		return inArr
	}
	if tr.selectBeforeWhere {
		arrExpr = applySelect(arrExpr)
		if tr.whereCrit != "" {
			if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, "x", "doris", tr.isNumProj); ok {
				arrExpr = fmt.Sprintf("ARRAY_FILTER(x -> %s, %s)", predSQL, arrExpr)
			}
		}
	} else {
		if tr.whereCrit != "" {
			if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, "x", "doris", false); ok {
				arrExpr = fmt.Sprintf("ARRAY_FILTER(x -> %s, %s)", predSQL, arrExpr)
			}
		}
		arrExpr = applySelect(arrExpr)
	}
	if tr.isDistinct {
		arrExpr = fmt.Sprintf("ARRAY_DISTINCT(%s)", arrExpr)
	}
	switch tr.sortDir {
	case "ASC":
		arrExpr = fmt.Sprintf("ARRAY_SORT(%s)", arrExpr)
	case "DESC":
		arrExpr = fmt.Sprintf("ARRAY_REVERSE_SORT(%s)", arrExpr)
	}
	if tr.offset > 0 && tr.hasTake {
		arrExpr = fmt.Sprintf("ARRAY_SLICE(%s, %d, %d)", arrExpr, tr.offset+1, tr.takeLimit)
	} else if tr.offset > 0 {
		arrExpr = fmt.Sprintf("ARRAY_SLICE(%s, %d)", arrExpr, tr.offset+1)
	} else if tr.hasTake {
		arrExpr = fmt.Sprintf("ARRAY_SLICE(%s, 1, %d)", arrExpr, tr.takeLimit)
	}
	return arrExpr
}

func buildSpidxSplitChainSubquery(expr string, tr spidxElemTransform, dialect string) (fromClause, orderExpr, orderClause, subQ string) {
	if tr.overrideExpr != "" {
		expr = tr.overrideExpr
	}
	escapedSep := strings.ReplaceAll(tr.arg1, "'", "''")
	distinctKw := ""
	if tr.isDistinct {
		distinctKw = "DISTINCT "
	}
	if tr.setOp != "" && tr.lhsChain != nil && tr.rhsChain != nil {
		_, _, _, lhsSub := buildSpidxSplitChainSubquery(expr, tr.lhsChain.toTransform("", "", 0), dialect)
		_, _, _, rhsSub := buildSpidxSplitChainSubquery(expr, tr.rhsChain.toTransform("", "", 0), dialect)
		sqlSetOp := "UNION"
		switch tr.setOp {
		case "combine":
			sqlSetOp = "UNION ALL"
		case "intersect":
			sqlSetOp = "INTERSECT"
		case "exclude":
			sqlSetOp = "EXCEPT"
		}
		lhsHasOrderOrLimit := tr.lhsChain.sortDir != "" || tr.lhsChain.hasTake || tr.lhsChain.offset > 0
		rhsHasOrderOrLimit := tr.rhsChain.sortDir != "" || tr.rhsChain.hasTake || tr.rhsChain.offset > 0
		var setCore string
		if lhsHasOrderOrLimit || rhsHasOrderOrLimit {
			setCore = fmt.Sprintf("SELECT s1.u FROM (%s) s1 %s SELECT s2.u FROM (%s) s2", lhsSub, sqlSetOp, rhsSub)
		} else {
			setCore = fmt.Sprintf("%s %s %s", lhsSub, sqlSetOp, rhsSub)
		}
		orderExpr = "u"
		if tr.isDistinct || tr.whereCrit != "" || tr.selectProj != "" {
			uSel := "u"
			if tr.selectProj != "" {
				if tr.isBoolProj {
					if predSQL, ok := buildElemWherePredicateSQL(tr.selectProj, "u", dialect, false); ok {
						uSel = predSQL + " AS u"
						orderExpr = predSQL
					}
				} else if projSQL, _, ok := buildElemSelectExprSQL(tr.selectProj, "u", dialect); ok {
					uSel = projSQL + " AS u"
					orderExpr = projSQL
				}
			}
			whereTarget := "u"
			whereIsNum := false
			if tr.selectBeforeWhere {
				whereTarget = orderExpr
				whereIsNum = tr.isNumProj
			}
			whereClause := ""
			if tr.whereCrit != "" {
				if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, whereTarget, dialect, whereIsNum); ok {
					whereClause = " WHERE " + predSQL
				}
			}
			fromClause = fmt.Sprintf("SELECT %s%s FROM (%s) u%s", distinctKw, uSel, setCore, whereClause)
		} else {
			fromClause = setCore
		}
		if tr.sortDir != "" {
			if dialect == "sqlite" {
				orderClause = " ORDER BY u " + tr.sortDir
			} else {
				orderClause = " ORDER BY " + orderExpr + " " + tr.sortDir
			}
		}
		limitOffset := ""
		if dialect == "sqlite" {
			if tr.hasTake && tr.offset > 0 {
				limitOffset = fmt.Sprintf(" LIMIT %d OFFSET %d", tr.takeLimit, tr.offset)
			} else if tr.hasTake {
				limitOffset = fmt.Sprintf(" LIMIT %d", tr.takeLimit)
			} else if tr.offset > 0 {
				limitOffset = fmt.Sprintf(" LIMIT -1 OFFSET %d", tr.offset)
			}
		} else {
			if tr.hasTake {
				limitOffset += fmt.Sprintf(" LIMIT %d", tr.takeLimit)
			}
			if tr.offset > 0 {
				limitOffset += fmt.Sprintf(" OFFSET %d", tr.offset)
			}
		}
		subQ = fromClause + orderClause + limitOffset
		return fromClause, orderExpr, orderClause, subQ
	}
	if dialect == "sqlite" {
		elemSrc := expr
		if tr.overrideCollExpr != "" {
			elemSrc = "base_el.sp_value"
		}
		rawElem := "j.value"
		if tr.isToChars {
			rawElem = fmt.Sprintf("SUBSTR(%s, j.value, 1)", elemSrc)
		}
		uExpr := rawElem
		if tr.selectProj != "" {
			if tr.isBoolProj {
				if predSQL, ok := buildElemWherePredicateSQL(tr.selectProj, rawElem, "sqlite", false); ok {
					uExpr = predSQL
				}
			} else if projSQL, _, ok := buildElemSelectExprSQL(tr.selectProj, rawElem, "sqlite"); ok {
				uExpr = projSQL
			}
		}
		whereTarget := rawElem
		whereIsNum := false
		if tr.selectBeforeWhere {
			whereTarget = uExpr
			whereIsNum = tr.isNumProj
		}
		whereSQL := ""
		if tr.whereCrit != "" {
			if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, whereTarget, "sqlite", whereIsNum); ok {
				whereSQL = predSQL
			}
		}
		if tr.overrideCollExpr != "" {
			fromClause = fmt.Sprintf("SELECT %s%s AS u FROM (%s) base_el, json_each('[\"' || REPLACE(base_el.sp_value, '%s', '\",\"') || '\"]') j", distinctKw, uExpr, tr.overrideCollExpr, escapedSep)
			if whereSQL != "" {
				fromClause += " WHERE " + whereSQL
			}
			if tr.isToChars {
				fromClause = fmt.Sprintf("SELECT %s%s AS u FROM (%s) base_el, json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(base_el.sp_value)", distinctKw, uExpr, tr.overrideCollExpr)
				if whereSQL != "" {
					fromClause += " AND " + whereSQL
				}
			}
		} else {
			fromClause = fmt.Sprintf("SELECT %s%s AS u FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j", distinctKw, uExpr, expr, escapedSep)
			if whereSQL != "" {
				fromClause += " WHERE " + whereSQL
			}
			if tr.isToChars {
				fromClause = fmt.Sprintf("SELECT %s%s AS u FROM json_each(json_array(1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16)) j WHERE j.value <= LENGTH(%s)", distinctKw, uExpr, expr)
				if whereSQL != "" {
					fromClause += " AND " + whereSQL
				}
			}
		}
		orderExpr = "u"
		if tr.sortDir != "" {
			orderClause = " ORDER BY u " + tr.sortDir
		}
		limitOffset := ""
		if tr.hasTake && tr.offset > 0 {
			limitOffset = fmt.Sprintf(" LIMIT %d OFFSET %d", tr.takeLimit, tr.offset)
		} else if tr.hasTake {
			limitOffset = fmt.Sprintf(" LIMIT %d", tr.takeLimit)
		} else if tr.offset > 0 {
			limitOffset = fmt.Sprintf(" LIMIT -1 OFFSET %d", tr.offset)
		}
		subQ = fromClause + orderClause + limitOffset
		return fromClause, orderExpr, orderClause, subQ
	}
	elemSrc := expr
	if tr.overrideCollExpr != "" {
		elemSrc = "base_el.sp_value"
	}
	unnestArr := fmt.Sprintf("STRING_TO_ARRAY(%s, '%s')", elemSrc, escapedSep)
	if tr.isToChars {
		unnestArr = fmt.Sprintf("REGEXP_SPLIT_TO_ARRAY(%s, '')", elemSrc)
	}
	uSel := "u"
	orderExpr = "u"
	if tr.selectProj != "" {
		if tr.isBoolProj {
			if predSQL, ok := buildElemWherePredicateSQL(tr.selectProj, "u", "postgres", false); ok {
				uSel = predSQL + " AS u"
				orderExpr = predSQL
			}
		} else if projSQL, _, ok := buildElemSelectExprSQL(tr.selectProj, "u", "postgres"); ok {
			uSel = projSQL + " AS u"
			orderExpr = projSQL
		}
	}
	whereTarget := "u"
	whereIsNum := false
	if tr.selectBeforeWhere {
		whereTarget = orderExpr
		whereIsNum = tr.isNumProj
	}
	whereClause := ""
	if tr.whereCrit != "" {
		if predSQL, ok := buildElemWherePredicateSQL(tr.whereCrit, whereTarget, "postgres", whereIsNum); ok {
			whereClause = " WHERE " + predSQL
		}
	}
	if tr.overrideCollExpr != "" {
		fromClause = fmt.Sprintf("SELECT %s%s FROM (%s) base_el, LATERAL UNNEST(%s) AS u%s", distinctKw, uSel, tr.overrideCollExpr, unnestArr, whereClause)
	} else {
		fromClause = fmt.Sprintf("SELECT %s%s FROM UNNEST(%s) AS u%s", distinctKw, uSel, unnestArr, whereClause)
	}
	if tr.sortDir != "" {
		orderClause = " ORDER BY " + orderExpr + " " + tr.sortDir
	}
	limitOffset := ""
	if tr.hasTake {
		limitOffset += fmt.Sprintf(" LIMIT %d", tr.takeLimit)
	}
	if tr.offset > 0 {
		limitOffset += fmt.Sprintf(" OFFSET %d", tr.offset)
	}
	subQ = fromClause + orderClause + limitOffset
	return fromClause, orderExpr, orderClause, subQ
}

func applySplitCharsChainTransform(expr string, tr spidxElemTransform, dialect string) string {
	escapedJoinSep := strings.ReplaceAll(tr.arg2, "'", "''")
	switch dialect {
	case "doris":
		arrExpr := buildDorisSplitChainArray(expr, tr)
		switch tr.kind {
		case "splitChainElem":
			return fmt.Sprintf("element_at(%s, %d)", arrExpr, tr.int1+1)
		case "splitChainLast":
			return fmt.Sprintf("element_at(%s, -1)", arrExpr)
		case "splitChainCount":
			return fmt.Sprintf("ARRAY_SIZE(%s)", arrExpr)
		case "splitChainJoin":
			return fmt.Sprintf("ARRAY_JOIN(%s, '%s')", arrExpr, escapedJoinSep)
		case "splitChainIsDistinct":
			return fmt.Sprintf("(ARRAY_SIZE(ARRAY_DISTINCT(%s)) = ARRAY_SIZE(%s))", arrExpr, arrExpr)
		case "splitChainExists":
			return fmt.Sprintf("(ARRAY_SIZE(%s) > 0)", arrExpr)
		case "splitChainEmpty":
			return fmt.Sprintf("(ARRAY_SIZE(%s) = 0)", arrExpr)
		case "splitChainExistsCrit":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "x", "doris", tr.isNumProj); ok {
				return fmt.Sprintf("ARRAY_EXISTS(x -> %s, %s)", predSQL, arrExpr)
			}
		case "splitChainAll":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "x", "doris", tr.isNumProj); ok {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> NOT (%s), %s)", predSQL, arrExpr)
			}
		case "splitChainAllTrue":
			if tr.isBoolProj {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> NOT (x), %s)", arrExpr)
			}
			return fmt.Sprintf("NOT ARRAY_EXISTS(x -> NOT (CAST(x AS BOOLEAN)), %s)", arrExpr)
		case "splitChainAnyTrue":
			if tr.isBoolProj {
				return fmt.Sprintf("ARRAY_EXISTS(x -> x, %s)", arrExpr)
			}
			return fmt.Sprintf("ARRAY_EXISTS(x -> CAST(x AS BOOLEAN), %s)", arrExpr)
		case "splitChainAllFalse":
			if tr.isBoolProj {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> x, %s)", arrExpr)
			}
			return fmt.Sprintf("NOT ARRAY_EXISTS(x -> CAST(x AS BOOLEAN), %s)", arrExpr)
		case "splitChainAnyFalse":
			if tr.isBoolProj {
				return fmt.Sprintf("ARRAY_EXISTS(x -> NOT (x), %s)", arrExpr)
			}
			return fmt.Sprintf("ARRAY_EXISTS(x -> NOT (CAST(x AS BOOLEAN)), %s)", arrExpr)
		case "splitChainSubsetOf":
			if tr.setOther != nil {
				rhsArr := buildDorisSplitChainArray(expr, tr.setOther.toTransform("", "", 0))
				return fmt.Sprintf("(ARRAY_SIZE(ARRAY_EXCEPT(%s, %s)) = 0)", arrExpr, rhsArr)
			}
		case "splitChainSupersetOf":
			if tr.setOther != nil {
				rhsArr := buildDorisSplitChainArray(expr, tr.setOther.toTransform("", "", 0))
				return fmt.Sprintf("(ARRAY_SIZE(ARRAY_EXCEPT(%s, %s)) = 0)", rhsArr, arrExpr)
			}
		case "splitChainSum":
			if tr.isNumProj {
				return fmt.Sprintf("COALESCE(ARRAY_SUM(%s), 0)", arrExpr)
			}
			return fmt.Sprintf("COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), %s)), 0)", arrExpr)
		case "splitChainAvg":
			if tr.isNumProj {
				return fmt.Sprintf("ARRAY_AVG(%s)", arrExpr)
			}
			return fmt.Sprintf("ARRAY_AVG(ARRAY_MAP(x -> CAST(x AS DOUBLE), %s))", arrExpr)
		case "splitChainMin":
			return fmt.Sprintf("ARRAY_MIN(%s)", arrExpr)
		case "splitChainMax":
			return fmt.Sprintf("ARRAY_MAX(%s)", arrExpr)
		case "splitChainAggregate":
			aggNorm := strings.ReplaceAll(strings.TrimSpace(tr.arg2), " ", "")
			initVal := strings.TrimSpace(tr.aggInit)
			if initVal == "" {
				initVal = "0"
			}
			if aggNorm == "$total+1" || aggNorm == "1+$total" {
				if initVal != "0" {
					return fmt.Sprintf("(ARRAY_SIZE(%s) + %s)", arrExpr, initVal)
				}
				return fmt.Sprintf("ARRAY_SIZE(%s)", arrExpr)
			}
			if aggNorm == "$total+$this.length()" || aggNorm == "$this.length()+$total" {
				sumExpr := fmt.Sprintf("COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x), %s)), 0)", arrExpr)
				if initVal != "0" {
					return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
				}
				return sumExpr
			}
			if strings.HasPrefix(initVal, "'") {
				joinSep := strings.ReplaceAll(extractAggregateStringJoinSep(tr.arg2), "'", "''")
				return fmt.Sprintf("ARRAY_JOIN(%s, '%s')", arrExpr, joinSep)
			}
			sumExpr := fmt.Sprintf("COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), %s)), 0)", arrExpr)
			if tr.isNumProj {
				sumExpr = fmt.Sprintf("COALESCE(ARRAY_SUM(%s), 0)", arrExpr)
			}
			if initVal != "0" {
				return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
			}
			return sumExpr
		}
	case "sqlite":
		fromClause, _, orderClause, subQ := buildSpidxSplitChainSubquery(expr, tr, "sqlite")
		boolCond := "(LOWER(CAST(sub.u AS TEXT)) IN ('true', '1'))"
		if tr.isBoolProj {
			boolCond = "sub.u"
		}
		switch tr.kind {
		case "splitChainElem":
			if !tr.hasTake || tr.int1 < tr.takeLimit {
				totalOff := tr.offset + tr.int1
				offSQL := ""
				if totalOff > 0 {
					offSQL = fmt.Sprintf(" OFFSET %d", totalOff)
				}
				return fmt.Sprintf("(%s%s LIMIT 1%s)", fromClause, orderClause, offSQL)
			}
			return fmt.Sprintf("(SELECT sub.u FROM (%s) sub LIMIT 1 OFFSET %d)", subQ, tr.int1)
		case "splitChainLast":
			if tr.sortDir != "" && !tr.hasTake && tr.offset == 0 {
				revDir := "DESC"
				if tr.sortDir == "DESC" {
					revDir = "ASC"
				}
				return fmt.Sprintf("(%s ORDER BY u %s LIMIT 1)", fromClause, revDir)
			}
			return fmt.Sprintf("(SELECT sub.u FROM (SELECT sub0.u, ROW_NUMBER() OVER () AS rn FROM (%s) sub0) sub ORDER BY sub.rn DESC LIMIT 1)", subQ)
		case "splitChainCount":
			return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ)
		case "splitChainJoin":
			return fmt.Sprintf("(SELECT COALESCE(GROUP_CONCAT(sub.u, '%s'), '') FROM (%s) sub)", escapedJoinSep, subQ)
		case "splitChainIsDistinct":
			return fmt.Sprintf("((SELECT COUNT(DISTINCT sub.u) FROM (%s) sub) = (SELECT COUNT(*) FROM (%s) sub))", subQ, subQ)
		case "splitChainExists":
			return fmt.Sprintf("EXISTS (%s)", subQ)
		case "splitChainEmpty":
			return fmt.Sprintf("NOT EXISTS (%s)", subQ)
		case "splitChainExistsCrit":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "sub.u", "sqlite", tr.isNumProj); ok {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, predSQL)
			}
		case "splitChainAll":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "sub.u", "sqlite", tr.isNumProj); ok {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, predSQL)
			}
		case "splitChainAllTrue":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, boolCond)
		case "splitChainAnyTrue":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, boolCond)
		case "splitChainAllFalse":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, boolCond)
		case "splitChainAnyFalse":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, boolCond)
		case "splitChainSubsetOf":
			if tr.setOther != nil {
				_, _, _, rhsSubQ := buildSpidxSplitChainSubquery(expr, tr.setOther.toTransform("", "", 0), "sqlite")
				return fmt.Sprintf("NOT EXISTS (SELECT sub.u FROM (%s) sub EXCEPT SELECT rhs.u FROM (%s) rhs)", subQ, rhsSubQ)
			}
		case "splitChainSupersetOf":
			if tr.setOther != nil {
				_, _, _, rhsSubQ := buildSpidxSplitChainSubquery(expr, tr.setOther.toTransform("", "", 0), "sqlite")
				return fmt.Sprintf("NOT EXISTS (SELECT rhs.u FROM (%s) rhs EXCEPT SELECT sub.u FROM (%s) sub)", rhsSubQ, subQ)
			}
		case "splitChainSum":
			if tr.isNumProj {
				return fmt.Sprintf("(SELECT COALESCE(SUM(sub.u), 0) FROM (%s) sub)", subQ)
			}
			return fmt.Sprintf("(SELECT COALESCE(SUM(CAST(sub.u AS REAL)), 0) FROM (%s) sub)", subQ)
		case "splitChainAvg":
			return fmt.Sprintf("(SELECT AVG(CAST(sub.u AS REAL)) FROM (%s) sub)", subQ)
		case "splitChainMin":
			return fmt.Sprintf("(SELECT MIN(sub.u) FROM (%s) sub)", subQ)
		case "splitChainMax":
			return fmt.Sprintf("(SELECT MAX(sub.u) FROM (%s) sub)", subQ)
		case "splitChainAggregate":
			aggNorm := strings.ReplaceAll(strings.TrimSpace(tr.arg2), " ", "")
			initVal := strings.TrimSpace(tr.aggInit)
			if initVal == "" {
				initVal = "0"
			}
			if aggNorm == "$total+1" || aggNorm == "1+$total" {
				if initVal != "0" {
					return fmt.Sprintf("((SELECT COUNT(*) FROM (%s) sub) + %s)", subQ, initVal)
				}
				return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ)
			}
			if aggNorm == "$total+$this.length()" || aggNorm == "$this.length()+$total" {
				sumExpr := fmt.Sprintf("(SELECT COALESCE(SUM(LENGTH(sub.u)), 0) FROM (%s) sub)", subQ)
				if initVal != "0" {
					return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
				}
				return sumExpr
			}
			if strings.HasPrefix(initVal, "'") {
				joinSep := strings.ReplaceAll(extractAggregateStringJoinSep(tr.arg2), "'", "''")
				return fmt.Sprintf("(SELECT COALESCE(GROUP_CONCAT(sub.u, '%s'), '') FROM (%s) sub)", joinSep, subQ)
			}
			sumExpr := fmt.Sprintf("(SELECT COALESCE(SUM(CAST(sub.u AS REAL)), 0) FROM (%s) sub)", subQ)
			if tr.isNumProj {
				sumExpr = fmt.Sprintf("(SELECT COALESCE(SUM(sub.u), 0) FROM (%s) sub)", subQ)
			}
			if initVal != "0" {
				return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
			}
			return sumExpr
		}
	default:
		fromClause, orderExpr, orderClause, subQ := buildSpidxSplitChainSubquery(expr, tr, "postgres")
		boolCond := "CAST(sub.u AS BOOLEAN)"
		if tr.isBoolProj {
			boolCond = "sub.u"
		}
		switch tr.kind {
		case "splitChainElem":
			if !tr.hasTake || tr.int1 < tr.takeLimit {
				totalOff := tr.offset + tr.int1
				offSQL := ""
				if totalOff > 0 {
					offSQL = fmt.Sprintf(" OFFSET %d", totalOff)
				}
				return fmt.Sprintf("(%s%s LIMIT 1%s)", fromClause, orderClause, offSQL)
			}
			return fmt.Sprintf("(SELECT sub.u FROM (%s) sub LIMIT 1 OFFSET %d)", subQ, tr.int1)
		case "splitChainLast":
			if tr.sortDir != "" && !tr.hasTake && tr.offset == 0 {
				revDir := "DESC"
				if tr.sortDir == "DESC" {
					revDir = "ASC"
				}
				return fmt.Sprintf("(%s ORDER BY %s %s LIMIT 1)", fromClause, orderExpr, revDir)
			}
			return fmt.Sprintf("(ARRAY(%s))[ARRAY_UPPER(ARRAY(%s), 1)]", subQ, subQ)
		case "splitChainCount":
			return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ)
		case "splitChainJoin":
			return fmt.Sprintf("(SELECT COALESCE(STRING_AGG(sub.u, '%s'), '') FROM (%s) sub)", escapedJoinSep, subQ)
		case "splitChainIsDistinct":
			return fmt.Sprintf("((SELECT COUNT(DISTINCT sub.u) FROM (%s) sub) = (SELECT COUNT(*) FROM (%s) sub))", subQ, subQ)
		case "splitChainExists":
			return fmt.Sprintf("EXISTS (%s)", subQ)
		case "splitChainEmpty":
			return fmt.Sprintf("NOT EXISTS (%s)", subQ)
		case "splitChainExistsCrit":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "sub.u", "postgres", tr.isNumProj); ok {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, predSQL)
			}
		case "splitChainAll":
			if predSQL, ok := buildElemWherePredicateSQL(tr.arg2, "sub.u", "postgres", tr.isNumProj); ok {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, predSQL)
			}
		case "splitChainAllTrue":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, boolCond)
		case "splitChainAnyTrue":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, boolCond)
		case "splitChainAllFalse":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, boolCond)
		case "splitChainAnyFalse":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, boolCond)
		case "splitChainSubsetOf":
			if tr.setOther != nil {
				_, _, _, rhsSubQ := buildSpidxSplitChainSubquery(expr, tr.setOther.toTransform("", "", 0), "postgres")
				return fmt.Sprintf("NOT EXISTS (SELECT sub.u FROM (%s) sub EXCEPT SELECT rhs.u FROM (%s) rhs)", subQ, rhsSubQ)
			}
		case "splitChainSupersetOf":
			if tr.setOther != nil {
				_, _, _, rhsSubQ := buildSpidxSplitChainSubquery(expr, tr.setOther.toTransform("", "", 0), "postgres")
				return fmt.Sprintf("NOT EXISTS (SELECT rhs.u FROM (%s) rhs EXCEPT SELECT sub.u FROM (%s) sub)", rhsSubQ, subQ)
			}
		case "splitChainSum":
			if tr.isNumProj {
				return fmt.Sprintf("(SELECT COALESCE(SUM(sub.u), 0) FROM (%s) sub)", subQ)
			}
			return fmt.Sprintf("(SELECT COALESCE(SUM(CAST(sub.u AS DOUBLE PRECISION)), 0) FROM (%s) sub)", subQ)
		case "splitChainAvg":
			return fmt.Sprintf("(SELECT AVG(CAST(sub.u AS DOUBLE PRECISION)) FROM (%s) sub)", subQ)
		case "splitChainMin":
			return fmt.Sprintf("(SELECT MIN(sub.u) FROM (%s) sub)", subQ)
		case "splitChainMax":
			return fmt.Sprintf("(SELECT MAX(sub.u) FROM (%s) sub)", subQ)
		case "splitChainAggregate":
			aggNorm := strings.ReplaceAll(strings.TrimSpace(tr.arg2), " ", "")
			initVal := strings.TrimSpace(tr.aggInit)
			if initVal == "" {
				initVal = "0"
			}
			if aggNorm == "$total+1" || aggNorm == "1+$total" {
				if initVal != "0" {
					return fmt.Sprintf("((SELECT COUNT(*) FROM (%s) sub) + %s)", subQ, initVal)
				}
				return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ)
			}
			if aggNorm == "$total+$this.length()" || aggNorm == "$this.length()+$total" {
				sumExpr := fmt.Sprintf("(SELECT COALESCE(SUM(CHAR_LENGTH(sub.u)), 0) FROM (%s) sub)", subQ)
				if initVal != "0" {
					return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
				}
				return sumExpr
			}
			if strings.HasPrefix(initVal, "'") {
				joinSep := strings.ReplaceAll(extractAggregateStringJoinSep(tr.arg2), "'", "''")
				return fmt.Sprintf("(SELECT COALESCE(STRING_AGG(sub.u, '%s'), '') FROM (%s) sub)", joinSep, subQ)
			}
			sumExpr := fmt.Sprintf("(SELECT COALESCE(SUM(CAST(sub.u AS DOUBLE PRECISION)), 0) FROM (%s) sub)", subQ)
			if tr.isNumProj {
				sumExpr = fmt.Sprintf("(SELECT COALESCE(SUM(sub.u), 0) FROM (%s) sub)", subQ)
			}
			if initVal != "0" {
				return fmt.Sprintf("(%s + %s)", sumExpr, initVal)
			}
			return sumExpr
		}
	}
	return expr
}

func isScalarRootSplitBasePath(basePath string) bool {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(basePath)))
	if p == "" || p == "$this" || strings.HasPrefix(p, "$this.") {
		return false
	}
	if (strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'")) || (strings.HasPrefix(p, "\"") && strings.HasSuffix(p, "\"")) {
		return true
	}
	if len(splitTopLevelConcatOp(p)) > 1 {
		return true
	}
	lowerP := strings.ToLower(p)
	if (strings.HasPrefix(lowerP, "iif(") || strings.HasPrefix(lowerP, "coalesce(")) && strings.HasSuffix(p, ")") {
		return true
	}
	if strings.HasSuffix(p, ".first()") || strings.HasSuffix(p, ".last()") || strings.HasSuffix(p, ".single()") {
		return true
	}
	if _, _, okSub := parseTrailingSubscriptIndex(p); okSub {
		return true
	}
	if idx := strings.LastIndex(p, ".join("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".join(")-1) == len(p)-1 {
		return true
	}
	for _, suf := range []string{".lower()", ".upper()", ".trim()", ".toString()"} {
		if strings.HasSuffix(p, suf) {
			return isScalarRootSplitBasePath(strings.TrimSpace(p[:len(p)-len(suf)]))
		}
	}
	for _, call := range []string{".replace(", ".replaceMatches(", ".substring(", ".encode(", ".decode(", ".escape(", ".unescape("} {
		if idx := strings.LastIndex(p, call); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(call)-1) == len(p)-1 {
			return isScalarRootSplitBasePath(strings.TrimSpace(p[:idx]))
		}
	}
	switch p {
	case "id", "getResourceKey()",
		"birthDate", "effectiveDateTime", "effectivePeriod.start", "effectivePeriod.end", "onsetDateTime", "abatementDateTime", "authoredOn", "issued",
		"gender", "status", "intent", "priority", "actuality",
		"code.coding.code", "code.coding.system",
		"valueQuantity.unit", "valueQuantity.code", "valueQuantity.system",
		"component.valueQuantity.unit", "component.valueQuantity.code", "component.valueQuantity.system",
		"subject.getReferenceKey('Patient')", "subject.getReferenceKey()",
		"patient.getReferenceKey('Patient')", "patient.getReferenceKey()",
		"encounter.getReferenceKey('Encounter')", "encounter.getReferenceKey()",
		"context.getReferenceKey('Encounter')", "context.getReferenceKey()":
		return true
	}
	return strings.EqualFold(p, "today()") || strings.EqualFold(p, "now()") || strings.EqualFold(p, "timeofday()")
}

func isScalarRootSplitChain(c splitCharsModChain) bool {
	if c.setOp != "" && c.lhsChain != nil && c.rhsChain != nil {
		return isScalarRootSplitChain(*c.lhsChain) && isScalarRootSplitChain(*c.rhsChain)
	}
	return isScalarRootSplitBasePath(c.basePath)
}

func isRootSplitBasePath(basePath string) bool {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(basePath)))
	if p == "" || p == "$this" || strings.HasPrefix(p, "$this.") || p == "x" || strings.HasPrefix(p, "x.") {
		return false
	}
	switch p {
	case "value", "system", "reference", "type", "text", "display":
		return false
	}
	return true
}

func isRootSplitChain(c splitCharsModChain) bool {
	if c.setOp != "" && c.lhsChain != nil && c.rhsChain != nil {
		return isRootSplitChain(*c.lhsChain) && isRootSplitChain(*c.rhsChain)
	}
	return isRootSplitBasePath(c.basePath)
}

func bindRootSplitChainBaseExprs(c *splitCharsModChain, dialect string, isCore bool) (string, string) {
	if c == nil {
		return "", ""
	}
	if c.setOther != nil {
		bindRootSplitChainBaseExprs(c.setOther, dialect, isCore)
	}
	if c.setOp != "" && c.lhsChain != nil && c.rhsChain != nil {
		lhsSQL, lhsSrc := bindRootSplitChainBaseExprs(c.lhsChain, dialect, isCore)
		bindRootSplitChainBaseExprs(c.rhsChain, dialect, isCore)
		return lhsSQL, lhsSrc
	}
	if isScalarRootSplitBasePath(c.basePath) {
		var sqlExpr, srcTag string
		if dialect == "doris" {
			sqlExpr, srcTag = dorisZeroJSONColumnExpr(c.basePath, isCore)
		} else {
			sqlExpr, srcTag = spidxZeroJSONColumnExpr(c.basePath, dialect)
		}
		c.overrideExpr = sqlExpr
		return sqlExpr, srcTag
	}
	if dialect == "doris" {
		collSQL, collSrc := dorisZeroJSONCollectionColumnExprWithCore(c.basePath, isCore)
		c.overrideCollExpr = collSQL
		return collSQL, strings.TrimSuffix(collSrc, "[]")
	}
	subSQL, subSrc := spidxSetOperandSubquery(c.basePath, dialect)
	c.overrideCollExpr = subSQL
	return subSQL, subSrc
}

func tryCompileRootSplitCharsCollectionExpr(fhirPath, dialect string, isCore bool) (string, string, bool) {
	p := normalizeSplitCharsPipeUnion(normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath))))
	chain, ok := parseSplitOrToCharsChain(p)
	if !ok || !isRootSplitChain(chain) || (!chain.hasMods() && isScalarRootSplitChain(chain)) {
		return "", "", false
	}
	baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
	tr := chain.toTransform("splitChainArray", "", 0)
	switch dialect {
	case "doris":
		return buildDorisSplitChainArray(baseSQL, tr), baseSrc + chain.baseTag() + "[]", true
	case "sqlite":
		_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, "sqlite")
		return fmt.Sprintf("(SELECT json_group_array(sub.u) FROM (%s) sub)", subQ), baseSrc + chain.baseTag() + "[]", true
	default:
		_, _, _, subQ := buildSpidxSplitChainSubquery(baseSQL, tr, "postgres")
		emptyArr := "ARRAY[]::text[]"
		if chain.isNumProj {
			emptyArr = "ARRAY[]::double precision[]"
		} else if chain.isBoolProj {
			emptyArr = "ARRAY[]::boolean[]"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_AGG(sub.u), %s) FROM (%s) sub)", emptyArr, subQ), baseSrc + chain.baseTag() + "[]", true
	}
}

func isRootSplitCharsBooleanExpr(fhirPath string) bool {
	p := normalizeSplitCharsPipeUnion(normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath))))
	if !hasSplitOrToCharsCall(p) {
		return false
	}
	for _, suf := range []string{".isDistinct()", ".exists()", ".empty()", ".allTrue()", ".anyTrue()", ".allFalse()", ".anyFalse()"} {
		if strings.HasSuffix(p, suf) {
			return true
		}
	}
	for _, call := range []string{".subsetOf(", ".supersetOf("} {
		if idx := strings.LastIndex(p, call); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(call)-1) == len(p)-1 {
			return true
		}
	}
	if _, crit, ok := parseCollectionCriteriaCall(p, ".exists("); ok && strings.Contains(crit, "$this") {
		return true
	}
	if _, crit, ok := parseCollectionCriteriaCall(p, ".all("); ok && strings.Contains(crit, "$this") {
		return true
	}
	for _, suf := range []string{".first()", ".last()", ".single()"} {
		if strings.HasSuffix(p, suf) {
			prefix := strings.TrimSpace(p[:len(p)-len(suf)])
			if chain, ok := parseSplitOrToCharsChain(prefix); ok && chain.isBoolProj && isRootSplitChain(chain) {
				return true
			}
		}
	}
	if basePath, _, okSub := parseTrailingSubscriptIndex(p); okSub {
		if chain, ok := parseSplitOrToCharsChain(basePath); ok && chain.isBoolProj && isRootSplitChain(chain) {
			return true
		}
	}
	return false
}

func tryCompileRootSplitCharsScalarExpr(fhirPath, dialect string, isCore bool) (string, string, bool) {
	p := normalizeSplitCharsPipeUnion(normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath))))
	if !hasSplitOrToCharsCall(p) {
		return "", "", false
	}
	if basePath, subIdx, okSub := parseTrailingSubscriptIndex(p); okSub {
		if chain, ok := parseSplitOrToCharsChain(basePath); ok && (chain.hasMods() || !isScalarRootSplitChain(chain)) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			tr := chain.toTransform("splitChainElem", "", subIdx)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), fmt.Sprintf("%s%s[%d]", baseSrc, chain.baseTag(), subIdx), true
		}
	}
	if strings.HasSuffix(p, ".first()") {
		prefix := strings.TrimSpace(p[:len(p)-len(".first()")])
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || (chain.isToChars && dialect != "doris")) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			if !chain.hasMods() && isScalarRootSplitChain(chain) && chain.isToChars {
				return fmt.Sprintf("SUBSTR(%s, 1, 1)", baseSQL), baseSrc + ".toChars.first", true
			}
			tr := chain.toTransform("splitChainElem", "", 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".first", true
		}
	}
	if strings.HasSuffix(p, ".single()") {
		prefix := strings.TrimSpace(p[:len(p)-len(".single()")])
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || dialect != "doris") && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			if !chain.hasMods() && isScalarRootSplitChain(chain) {
				if chain.isToChars {
					return fmt.Sprintf("SUBSTR(%s, 1, 1)", baseSQL), baseSrc + ".toChars.single", true
				}
				escapedSep := strings.ReplaceAll(chain.splitSep, "'", "''")
				if dialect == "sqlite" {
					return fmt.Sprintf("SUBSTR(%s, 1, CASE WHEN INSTR(%s, '%s') > 0 THEN INSTR(%s, '%s') - 1 ELSE LENGTH(%s) END)", baseSQL, baseSQL, escapedSep, baseSQL, escapedSep, baseSQL), baseSrc + ".split.single", true
				}
				return fmt.Sprintf("SPLIT_PART(%s, '%s', 1)", baseSQL, escapedSep), baseSrc + ".split.single", true
			}
			tr := chain.toTransform("splitChainElem", "", 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".single", true
		}
	}
	if strings.HasSuffix(p, ".last()") {
		prefix := strings.TrimSpace(p[:len(p)-len(".last()")])
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || (chain.isToChars && dialect != "doris")) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			if !chain.hasMods() && isScalarRootSplitChain(chain) && chain.isToChars {
				if dialect == "sqlite" {
					return fmt.Sprintf("SUBSTR(%s, -1, 1)", baseSQL), baseSrc + ".toChars.last", true
				}
				return fmt.Sprintf("RIGHT(%s, 1)", baseSQL), baseSrc + ".toChars.last", true
			}
			tr := chain.toTransform("splitChainLast", "", 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".last", true
		}
	}
	if strings.HasSuffix(p, ".count()") {
		prefix := strings.TrimSpace(p[:len(p)-len(".count()")])
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || (chain.isToChars && dialect != "doris")) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			if !chain.hasMods() && isScalarRootSplitChain(chain) && chain.isToChars {
				if dialect == "sqlite" {
					return fmt.Sprintf("COALESCE(LENGTH(%s), 0)", baseSQL), baseSrc + ".toChars.count", true
				}
				return fmt.Sprintf("COALESCE(CHAR_LENGTH(%s), 0)", baseSQL), baseSrc + ".toChars.count", true
			}
			tr := chain.toTransform("splitChainCount", "", 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".count", true
		}
	}
	if idx := strings.LastIndex(p, ".join("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".join(")-1) == len(p)-1 {
		prefix := strings.TrimSpace(p[:idx])
		joinSep := strings.Trim(strings.TrimSpace(p[idx+len(".join("):len(p)-1]), "'\"")
		if chain, ok := parseSplitOrToCharsChain(prefix); ok && (chain.hasMods() || !isScalarRootSplitChain(chain) || (chain.isToChars && dialect != "doris")) && isRootSplitChain(chain) {
			baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
			tr := chain.toTransform("splitChainJoin", joinSep, 0)
			return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".join", true
		}
	}
	for _, spec := range []struct {
		suffix string
		kind   string
		tag    string
	}{
		{".isDistinct()", "splitChainIsDistinct", ".isDistinct"},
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
		if strings.HasSuffix(p, spec.suffix) {
			prefix := strings.TrimSpace(p[:len(p)-len(spec.suffix)])
			if chain, ok := parseSplitOrToCharsChain(prefix); ok && isRootSplitChain(chain) {
				baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
				tr := chain.toTransform(spec.kind, "", 0)
				return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + spec.tag, true
			}
		}
	}
	for _, subSpec := range []struct {
		call string
		kind string
		tag  string
	}{
		{".subsetOf(", "splitChainSubsetOf", ".subsetOf"},
		{".supersetOf(", "splitChainSupersetOf", ".supersetOf"},
	} {
		if idx := strings.LastIndex(p, subSpec.call); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(subSpec.call)-1) == len(p)-1 {
			lhsPrefix := strings.TrimSpace(p[:idx])
			rhsStr := strings.TrimSpace(p[idx+len(subSpec.call) : len(p)-1])
			if lhsChain, okL := parseSplitOrToCharsChain(lhsPrefix); okL && isRootSplitChain(lhsChain) {
				if rhsChain, okR := parseCompatSplitOrToCharsChain(rhsStr, lhsChain.basePath); okR && isRootSplitChain(rhsChain) {
					baseSQL, baseSrc := bindRootSplitChainBaseExprs(&lhsChain, dialect, isCore)
					bindRootSplitChainBaseExprs(&rhsChain, dialect, isCore)
					lhsChain.setOther = &rhsChain
					tr := lhsChain.toTransform(subSpec.kind, "", 0)
					return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + lhsChain.baseTag() + subSpec.tag, true
				}
			}
		}
	}
	for _, critSpec := range []struct {
		call string
		kind string
		tag  string
	}{
		{".exists(", "splitChainExistsCrit", ".exists"},
		{".all(", "splitChainAll", ".all"},
	} {
		if prefix, crit, ok := parseCollectionCriteriaCall(p, critSpec.call); ok && strings.Contains(crit, "$this") {
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && isRootSplitChain(chain) {
				if _, okPred := buildElemWherePredicateSQL(crit, "x", "postgres", chain.isNumProj); okPred {
					baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
					tr := chain.toTransform(critSpec.kind, crit, 0)
					return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + critSpec.tag, true
				}
			}
		}
	}
	if idx := strings.LastIndex(p, ".aggregate("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".aggregate(")-1) == len(p)-1 {
		prefix := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".aggregate(") : len(p)-1])
		if len(args) >= 1 && len(args) <= 2 {
			if chain, okChain := parseSplitOrToCharsChain(prefix); okChain && isRootSplitChain(chain) {
				aggExpr := strings.TrimSpace(args[0])
				initVal := "0"
				if len(args) == 2 {
					initVal = strings.TrimSpace(args[1])
				}
				aggNorm := strings.ReplaceAll(aggExpr, " ", "")
				isSupportedAgg := aggNorm == "$total+1" || aggNorm == "1+$total" ||
					aggNorm == "$total+$this.length()" || aggNorm == "$this.length()+$total" ||
					aggNorm == "$total+$this" || aggNorm == "$this+$total" ||
					(strings.HasPrefix(initVal, "'") && strings.Contains(aggExpr, "$total") && strings.Contains(aggExpr, "$this"))
				if isSupportedAgg {
					baseSQL, baseSrc := bindRootSplitChainBaseExprs(&chain, dialect, isCore)
					tr := chain.toTransform("splitChainAggregate", aggExpr, 0)
					tr.aggInit = initVal
					return applySplitCharsChainTransform(baseSQL, tr, dialect), baseSrc + chain.baseTag() + ".aggregate", true
				}
			}
		}
	}
	return "", "", false
}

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

func findMatchingCloseParen(s string, openIdx int) int {
	if openIdx < 0 || openIdx >= len(s) || s[openIdx] != '(' {
		return -1
	}
	inQuote := false
	depth := 0
	for i := openIdx; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		switch ch {
		case '(':
			depth++
		case ')':
			depth--
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

func stripDiagnosticFHIRPathCalls(s string) string {
	for _, diagCall := range []string{".trace(", ".check(", ".defineVariable("} {
		for {
			idx := strings.Index(s, diagCall)
			if idx == -1 {
				break
			}
			openIdx := idx + len(diagCall) - 1
			closeIdx := findMatchingCloseParen(s, openIdx)
			if closeIdx == -1 {
				break
			}
			s = s[:idx] + s[closeIdx+1:]
		}
	}
	return s
}

func normalizePolymorphicFHIRPath(expr string) string {
	s := expr
	if stripped, ok := stripRootResourceEnvPrefix(s); ok {
		s = stripped
	}
	s = strings.ReplaceAll(s, "%resource.", "")
	s = strings.ReplaceAll(s, "%rootResource.", "")
	s = strings.ReplaceAll(s, "%context.", "")
	s = strings.ReplaceAll(s, ".children()", "")
	s = strings.ReplaceAll(s, ".descendants()", "")
	s = strings.TrimPrefix(s, "children().")
	s = strings.TrimPrefix(s, "descendants().")
	for strings.HasPrefix(s, "repeat(") {
		closeIdx := findMatchingCloseParen(s, len("repeat(")-1)
		if closeIdx == -1 {
			break
		}
		inner := strings.TrimPrefix(strings.TrimSpace(s[len("repeat("):closeIdx]), "$this.")
		tail := s[closeIdx+1:]
		if inner == "" || inner == "$this" {
			s = strings.TrimPrefix(tail, ".")
		} else {
			s = inner + tail
		}
	}
	for _, diagCall := range []string{".trace(", ".check(", ".defineVariable("} {
		for {
			idx := strings.Index(s, diagCall)
			if idx == -1 {
				break
			}
			openIdx := idx + len(diagCall) - 1
			closeIdx := findMatchingCloseParen(s, openIdx)
			if closeIdx == -1 {
				break
			}
			s = s[:idx] + s[closeIdx+1:]
		}
	}
	for _, unwrapCall := range []string{".select(", ".repeat("} {
		selectFrom := 0
		for selectFrom < len(s) {
			relIdx := strings.Index(s[selectFrom:], unwrapCall)
			if relIdx == -1 {
				break
			}
			idx := selectFrom + relIdx
			openIdx := idx + len(unwrapCall) - 1
			closeIdx := findMatchingCloseParen(s, openIdx)
			if closeIdx == -1 {
				break
			}
			inner := strings.TrimSpace(s[openIdx+1 : closeIdx])
			lowerInner := strings.ToLower(inner)
			_, _, _, hasArith := splitTopLevelArithmeticOp(inner)
			if _, _, _, hasComp := parseViewWhereComparison(inner); hasComp || hasArith || len(splitTopLevelConcatOp(inner)) > 1 || strings.HasPrefix(lowerInner, "iif(") || strings.HasPrefix(lowerInner, "coalesce(") || strings.Contains(s[:idx], ".split(") || strings.Contains(s[:idx], ".toChars()") {
				selectFrom = closeIdx + 1
				continue
			}
			inner = strings.TrimPrefix(inner, "$this.")
			if inner == "" || inner == "$this" {
				s = s[:idx] + s[closeIdx+1:]
			} else {
				s = s[:idx] + "." + inner + s[closeIdx+1:]
			}
		}
	}
	for _, spec := range []struct {
		call   string
		isPred bool
	}{
		{".ofType(", false},
		{".as(", false},
		{".is(", true},
	} {
		for {
			idx := strings.Index(s, spec.call)
			if idx == -1 {
				break
			}
			rest := s[idx+len(spec.call):]
			closeIdx := strings.IndexByte(rest, ')')
			if closeIdx == -1 {
				break
			}
			typeArg := strings.Trim(strings.TrimSpace(rest[:closeIdx]), "'\"")
			if typeArg == "" {
				break
			}
			capType := strings.ToUpper(typeArg[:1]) + typeArg[1:]
			replacement := capType
			if spec.isPred {
				replacement = capType + ".exists()"
			}
			s = s[:idx] + replacement + rest[closeIdx+1:]
		}
	}
	searchFrom := 0
	for searchFrom < len(s) {
		relIdx := strings.Index(s[searchFrom:], ".where(")
		if relIdx == -1 {
			break
		}
		idx := searchFrom + relIdx
		prefix := strings.TrimSpace(s[:idx])
		openIdx := idx + len(".where(") - 1
		closeIdx := findMatchingCloseParen(s, openIdx)
		if closeIdx == -1 {
			break
		}
		inner := strings.TrimSpace(s[openIdx+1 : closeIdx])
		tail := strings.TrimSpace(s[closeIdx+1:])
		lhs, op, _, okComp := parseViewWhereComparison(inner)
		if prefix == "extension" || (okComp && lhs == "system" && op == "=") || strings.Contains(inner, "$this") {
			searchFrom = closeIdx + 1
			continue
		}
		if tail == ".exists()" {
			s = prefix + ".exists(" + inner + ")"
			break
		}
		if strings.HasPrefix(tail, ".") && tail != ".empty()" {
			s = prefix + tail
			continue
		}
		searchFrom = closeIdx + 1
	}
	s = normalizeSplitCharsPipeUnion(s)
	if strings.HasPrefix(s, "(") {
		if closeIdx := findMatchingCloseParen(s, 0); closeIdx != -1 {
			inner := s[1:closeIdx]
			tail := s[closeIdx+1:]
			if l, r, okUnion := splitTopLevelPipeUnion(inner); okUnion {
				s = fmt.Sprintf("%s.union(%s)%s", l, r, tail)
			}
		}
	}
	if l, r, okUnion := splitTopLevelPipeUnion(s); okUnion {
		s = fmt.Sprintf("%s.union(%s)", l, r)
	}
	return s
}

func splitTopLevelPipeUnion(expr string) (lhs, rhs string, ok bool) {
	s := stripOuterParens(strings.TrimSpace(expr))
	if len(splitTopLevelBooleanWord(s, "in")) > 1 || len(splitTopLevelBooleanWord(s, "contains")) > 1 {
		return "", "", false
	}
	inQuote := false
	parenDepth := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' && parenDepth > 0 {
			parenDepth--
			continue
		}
		if parenDepth == 0 && ch == '|' {
			l := strings.TrimSpace(s[:i])
			r := strings.TrimSpace(s[i+1:])
			if l != "" && r != "" && !strings.HasPrefix(l, "'") && !strings.HasPrefix(r, "'") {
				return l, r, true
			}
		}
	}
	return "", "", false
}

func dorisZeroJSONColumnExpr(fhirPath string, isCore bool) (string, string) {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath)))
	if p == "{}" || strings.EqualFold(p, "null") {
		return "NULL", "null"
	}
	if strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'") {
		return p, "constant"
	}
	if _, err := strconv.ParseFloat(p, 64); err == nil {
		return p, "constant"
	}
	if strings.EqualFold(p, "today()") {
		return "CURRENT_DATE()", "today"
	}
	if strings.EqualFold(p, "now()") {
		return "NOW()", "now"
	}
	if strings.EqualFold(p, "timeofday()") {
		return "CURTIME()", "timeOfDay"
	}
	if concatParts := splitTopLevelConcatOp(p); len(concatParts) > 1 {
		exprs := make([]string, 0, len(concatParts))
		for _, cp := range concatParts {
			ce, _ := dorisZeroJSONColumnExpr(cp, isCore)
			exprs = append(exprs, ce)
		}
		return fmt.Sprintf("CONCAT(%s)", strings.Join(exprs, ", ")), "concat"
	}
	if lhsArith, opArith, rhsArith, ok := splitTopLevelArithmeticOp(p); ok {
		lSQL, lSrc := dorisZeroJSONColumnExpr(lhsArith, isCore)
		rSQL, _ := dorisZeroJSONColumnExpr(rhsArith, isCore)
		switch opArith {
		case "div":
			return fmt.Sprintf("CAST((%s / %s) AS BIGINT)", lSQL, rSQL), lSrc + ".div"
		case "mod":
			return fmt.Sprintf("MOD(%s, %s)", lSQL, rSQL), lSrc + ".mod"
		default:
			return fmt.Sprintf("(%s %s %s)", lSQL, opArith, rSQL), lSrc + ".arith"
		}
	}
	if strings.HasSuffix(p, ".toDate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDate()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS DATE)", colExpr), colSrc + ".toDate"
	}
	if strings.HasSuffix(p, ".toDateTime()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDateTime()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS DATETIME)", colExpr), colSrc + ".toDateTime"
	}
	if strings.HasSuffix(p, ".toTime()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toTime()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS TIME)", colExpr), colSrc + ".toTime"
	}
	if strings.HasSuffix(p, ".hasValue()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".hasValue()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("(%s IS NOT NULL AND CAST(%s AS STRING) != '')", colExpr, colExpr), colSrc + ".hasValue"
	}
	if expr, src, ok := tryCompileRootSplitCharsScalarExpr(p, "doris", isCore); ok {
		return expr, src
	}
	if idx := strings.LastIndex(p, ".aggregate("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".aggregate(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".aggregate(") : len(p)-1])
		if len(args) >= 1 {
			aggNoSpace := strings.ReplaceAll(strings.TrimSpace(args[0]), " ", "")
			initVal := "0"
			if len(args) >= 2 {
				initVal = strings.TrimSpace(args[1])
			}
			switch {
			case aggNoSpace == "$total+1" || aggNoSpace == "1+$total":
				cntExpr, cntSrc := dorisZeroJSONColumnExpr(basePath+".count()", isCore)
				if initVal != "0" && initVal != "0.0" {
					return fmt.Sprintf("(%s + %s)", cntExpr, initVal), cntSrc + ".aggregate"
				}
				return cntExpr, cntSrc + ".aggregate"
			case aggNoSpace == "$total+$this" || aggNoSpace == "$this+$total":
				sumExpr, sumSrc := dorisZeroJSONColumnExpr(basePath+".sum()", isCore)
				return fmt.Sprintf("COALESCE(%s, %s)", sumExpr, initVal), sumSrc + ".aggregate"
			case strings.Contains(aggNoSpace, "$this.length()"):
				collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
				return fmt.Sprintf("COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x), %s)), %s)", collExpr, initVal), strings.TrimSuffix(collSrc, "[]") + ".aggregate"
			default:
				collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
				return fmt.Sprintf("COALESCE(ARRAY_SIZE(%s), %s)", collExpr, initVal), strings.TrimSuffix(collSrc, "[]") + ".aggregate"
			}
		}
	}
	if basePath, isHigh, precArg, okBound := parseBoundaryCall(p); okBound {
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if isTemporalFHIRPath(basePath) {
			if isHigh {
				return fmt.Sprintf("LAST_DAY(CAST(%s AS DATE))", colExpr), colSrc + ".highBoundary"
			}
			return fmt.Sprintf("CAST(%s AS DATE)", colExpr), colSrc + ".lowBoundary"
		}
		halfStep := decimalBoundaryHalfStep(precArg)
		if isHigh {
			return fmt.Sprintf("(%s + %s)", colExpr, halfStep), colSrc + ".highBoundary"
		}
		return fmt.Sprintf("(%s - %s)", colExpr, halfStep), colSrc + ".lowBoundary"
	}
	if strings.HasPrefix(strings.ToLower(p), "iif(") && strings.HasSuffix(p, ")") {
		args := splitTopLevelCommaArgs(p[len("iif(") : len(p)-1])
		if len(args) >= 2 {
			condSQL := dorisZeroJSONWhereExpr(args[0], isCore)
			if condSQL == "" {
				condSQL, _ = dorisZeroJSONColumnExpr(args[0], isCore)
			}
			trueExpr, _ := dorisZeroJSONColumnExpr(args[1], isCore)
			falseExpr := "NULL"
			if len(args) >= 3 {
				falseExpr, _ = dorisZeroJSONColumnExpr(args[2], isCore)
			}
			return fmt.Sprintf("CASE WHEN %s THEN %s ELSE %s END", condSQL, trueExpr, falseExpr), "iif"
		}
	}
	if strings.HasPrefix(strings.ToLower(p), "coalesce(") && strings.HasSuffix(p, ")") {
		args := splitTopLevelCommaArgs(p[len("coalesce(") : len(p)-1])
		if len(args) > 0 {
			exprs := make([]string, 0, len(args))
			for _, a := range args {
				ce, _ := dorisZeroJSONColumnExpr(a, isCore)
				exprs = append(exprs, ce)
			}
			return fmt.Sprintf("COALESCE(%s)", strings.Join(exprs, ", ")), "coalesce"
		}
	}
	if idx := strings.LastIndex(p, ".replaceMatches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replaceMatches(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replaceMatches(") : len(p)-1])
		if len(args) == 2 {
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
			return fmt.Sprintf("REGEXP_REPLACE(%s, '%s', '%s')", colExpr, pat, sub), colSrc + ".replaceMatches"
		}
	}
	if idx := strings.LastIndex(p, ".replace("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replace(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replace(") : len(p)-1])
		if len(args) == 2 {
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
			return fmt.Sprintf("REPLACE(%s, '%s', '%s')", colExpr, pat, sub), colSrc + ".replace"
		}
	}
	if strings.HasSuffix(p, ".abs()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".abs()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("ABS(%s)", colExpr), colSrc + ".abs"
	}
	if strings.HasSuffix(p, ".ceiling()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ceiling()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CEIL(%s)", colExpr), colSrc + ".ceiling"
	}
	if strings.HasSuffix(p, ".floor()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".floor()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("FLOOR(%s)", colExpr), colSrc + ".floor"
	}
	if idx := strings.LastIndex(p, ".round("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".round(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".round(") : len(p)-1])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if argStr == "" {
			return fmt.Sprintf("ROUND(%s)", colExpr), colSrc + ".round"
		}
		if prec, err := strconv.Atoi(argStr); err == nil {
			return fmt.Sprintf("ROUND(%s, %d)", colExpr, prec), colSrc + ".round"
		}
	}
	if strings.HasSuffix(p, ".sqrt()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sqrt()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("SQRT(%s)", colExpr), colSrc + ".sqrt"
	}
	if strings.HasSuffix(p, ".exp()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".exp()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("EXP(%s)", colExpr), colSrc + ".exp"
	}
	if strings.HasSuffix(p, ".ln()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ln()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("LN(%s)", colExpr), colSrc + ".ln"
	}
	if idx := strings.LastIndex(p, ".log("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".log(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".log(") : len(p)-1])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		baseExpr, _ := dorisZeroJSONColumnExpr(argStr, isCore)
		return fmt.Sprintf("LOG(%s, %s)", baseExpr, colExpr), colSrc + ".log"
	}
	if idx := strings.LastIndex(p, ".power("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".power(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".power(") : len(p)-1])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		expExpr, _ := dorisZeroJSONColumnExpr(argStr, isCore)
		return fmt.Sprintf("POW(%s, %s)", colExpr, expExpr), colSrc + ".power"
	}
	if strings.HasSuffix(p, ".truncate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".truncate()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("TRUNCATE(%s, 0)", colExpr), colSrc + ".truncate"
	}
	if strings.HasSuffix(p, ".isDistinct()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".isDistinct()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("(ARRAY_SIZE(ARRAY_DISTINCT(%s)) = ARRAY_SIZE(%s))", collExpr, collExpr), strings.TrimSuffix(collSrc, "[]") + ".isDistinct"
	}
	if idx := strings.LastIndex(p, ".subsetOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".subsetOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".subsetOf(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("(ARRAY_SIZE(ARRAY_EXCEPT(%s, %s)) = 0)", lhsColl, rhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".subsetOf"
	}
	if idx := strings.LastIndex(p, ".supersetOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".supersetOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".supersetOf(") : len(p)-1])
		lhsColl, lhsSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		rhsColl, _ := dorisZeroJSONCollectionColumnExpr(otherPath)
		return fmt.Sprintf("(ARRAY_SIZE(ARRAY_EXCEPT(%s, %s)) = 0)", rhsColl, lhsColl), strings.TrimSuffix(lhsSrc, "[]") + ".supersetOf"
	}
	if idx := strings.LastIndex(p, ".split("); idx != -1 && strings.HasSuffix(p, ")") && !strings.Contains(p[idx+len(".split("):len(p)-1], ").") {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".split("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("SPLIT_BY_STRING(%s, '%s')", colExpr, escapedSep), colSrc + ".split[]"
	}
	if strings.HasSuffix(p, ".toChars()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toChars()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("SPLIT_BY_STRING(%s, '')", colExpr), colSrc + ".toChars[]"
	}
	if idx := strings.LastIndex(p, ".substring("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".substring(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".substring(") : len(p)-1])
		if len(args) >= 1 {
			if startIdx, err := strconv.Atoi(strings.TrimSpace(args[0])); err == nil && startIdx >= 0 {
				colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
				if len(args) >= 2 {
					if length, err := strconv.Atoi(strings.TrimSpace(args[1])); err == nil && length >= 0 {
						return fmt.Sprintf("SUBSTR(%s, %d, %d)", colExpr, startIdx+1, length), colSrc + ".substring"
					}
				}
				return fmt.Sprintf("SUBSTR(%s, %d)", colExpr, startIdx+1), colSrc + ".substring"
			}
		}
	}
	if strings.HasSuffix(p, ".trim()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".trim()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("TRIM(%s)", colExpr), colSrc + ".trim"
	}
	if idx := strings.LastIndex(p, ".join("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".join(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".join("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_JOIN(%s, '%s')", collExpr, escapedSep), strings.TrimSuffix(collSrc, "[]") + ".join"
	}
	if strings.HasSuffix(p, ".last()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".last()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("element_at(%s, -1)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".last"
	}
	if strings.HasSuffix(p, ".single()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".single()")])
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("element_at(%s, 1)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".single"
	}
	if strings.HasSuffix(p, ".first()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".first()")])
		_, _, okRef := parseReferenceCollectionPath(basePath)
		if mods := parseSpidxCollectionModifiers(basePath); okRef || mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) || strings.Contains(basePath, ".split(") || strings.Contains(basePath, ".toChars()") {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("element_at(%s, 1)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".first"
		}
	}
	if basePath, subIdx, okSub := parseTrailingSubscriptIndex(p); okSub {
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("element_at(%s, %d)", collExpr, subIdx+1), strings.TrimSuffix(collSrc, "[]") + fmt.Sprintf("[%d]", subIdx)
	}
	for _, aggSpec := range []struct {
		suffix  string
		dorisFn string
		tag     string
	}{
		{".sum()", "ARRAY_SUM", ".sum"},
		{".avg()", "ARRAY_AVG", ".avg"},
		{".min()", "ARRAY_MIN", ".min"},
		{".max()", "ARRAY_MAX", ".max"},
	} {
		if strings.HasSuffix(p, aggSpec.suffix) {
			basePath := strings.TrimSpace(p[:len(p)-len(aggSpec.suffix)])
			if mods := parseSpidxCollectionModifiers(basePath); !mods.hasAnyMods() && !isSetOpFHIRPath(mods.basePath) && strings.Contains(basePath, "Quantity") {
				return fmt.Sprintf("%s(ARRAY_MAP(x -> CAST(SPLIT_PART(x, '|', 2) AS DOUBLE), ARRAY_FILTER(x -> x LIKE 'value-quantity=|%%', r.code_tokens)))", aggSpec.dorisFn), "code_tokens[value-quantity]" + aggSpec.tag
			}
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
			return fmt.Sprintf("%s(ARRAY_MAP(x -> CAST(x AS DOUBLE), %s))", aggSpec.dorisFn, collExpr), strings.TrimSuffix(collSrc, "[]") + aggSpec.tag
		}
	}
	if strings.HasSuffix(p, ".count()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".count()")])
		if strings.HasSuffix(basePath, ".tail()") {
			rootPath := strings.TrimSpace(basePath[:len(basePath)-len(".tail()")])
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(rootPath)
			return fmt.Sprintf("GREATEST(ARRAY_SIZE(%s) - 1, 0)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".tail.count"
		}
		collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("ARRAY_SIZE(%s)", collExpr), strings.TrimSuffix(collSrc, "[]") + ".count"
	}
	if strings.HasSuffix(p, ".exists()") {
		return dorisZeroJSONWhereExpr(p, isCore), "exists"
	}
	if strings.HasSuffix(p, ".empty()") {
		return dorisZeroJSONWhereExpr(p, isCore), "empty"
	}
	if strings.HasSuffix(p, ".anyTrue()") {
		return dorisZeroJSONWhereExpr(p, isCore), "anyTrue"
	}
	if strings.HasSuffix(p, ".allTrue()") {
		return dorisZeroJSONWhereExpr(p, isCore), "allTrue"
	}
	if strings.HasSuffix(p, ".anyFalse()") {
		return dorisZeroJSONWhereExpr(p, isCore), "anyFalse"
	}
	if strings.HasSuffix(p, ".allFalse()") {
		return dorisZeroJSONWhereExpr(p, isCore), "allFalse"
	}
	if _, _, ok := parseCollectionCriteriaCall(p, ".all("); ok {
		return dorisZeroJSONWhereExpr(p, isCore), "all"
	}
	if _, _, ok := parseCollectionCriteriaCall(p, ".exists("); ok {
		return dorisZeroJSONWhereExpr(p, isCore), "exists"
	}
	if strings.HasSuffix(p, ".sort()") || strings.HasSuffix(p, ".sortDesc()") || strings.HasSuffix(p, ".distinct()") || strings.HasSuffix(p, ".tail()") || (strings.Contains(p, ".skip(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".take(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".union(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".combine(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".intersect(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".exclude(") && strings.HasSuffix(p, ")")) || isTrailingElemWherePath(p) {
		return dorisZeroJSONCollectionColumnExprWithCore(p, isCore)
	}
	if (strings.Contains(p, ".startsWith(") || strings.Contains(p, ".endsWith(") || strings.Contains(p, ".contains(") || strings.Contains(p, ".matches(") || strings.Contains(p, ".matchesFull(")) && strings.HasSuffix(p, ")") {
		return dorisZeroJSONWhereExpr(p, isCore), "predicate"
	}
	if extURL, extTail, ok := parseExtensionFilterPath(p); ok {
		if extTail == ".exists()" || extTail == ".empty()" {
			return dorisZeroJSONWhereExpr(p, isCore), "extension"
		}
		extKey := normalizeExtensionKey(extURL)
		return fmt.Sprintf("element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'ext:%s=|%%', r.code_tokens)), 1)", extKey), "code_tokens[ext:" + extKey + "]"
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(p); okSys {
		if sysTail == ".exists()" || sysTail == ".empty()" {
			return dorisZeroJSONWhereExpr(p, isCore), "code_tokens[" + spSys + "|" + sysVal + "]"
		}
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf("element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE '%s=%s|%%', r.code_tokens)), 1)", spSys, escapedSys), "code_tokens[" + spSys + "|" + sysVal + "]"
	}
	if strings.HasSuffix(p, ".lower()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".lower()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("LOWER(%s)", colExpr), colSrc + ".lower"
	}
	if strings.HasSuffix(p, ".upper()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".upper()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("UPPER(%s)", colExpr), colSrc + ".upper"
	}
	if strings.HasSuffix(p, ".length()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".length()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CHAR_LENGTH(%s)", colExpr), colSrc + ".length"
	}
	if strings.HasSuffix(p, ".toBoolean()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toBoolean()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS BOOLEAN)", colExpr), colSrc + ".toBoolean"
	}
	for _, convSpec := range []struct {
		suffix   string
		castType string
		tag      string
	}{
		{".convertsToBoolean()", "BOOLEAN", ".convertsToBoolean"},
		{".convertsToInteger()", "BIGINT", ".convertsToInteger"},
		{".convertsToDecimal()", "DOUBLE", ".convertsToDecimal"},
		{".convertsToString()", "STRING", ".convertsToString"},
		{".convertsToDate()", "DATE", ".convertsToDate"},
		{".convertsToDateTime()", "DATETIME", ".convertsToDateTime"},
		{".convertsToTime()", "TIME", ".convertsToTime"},
	} {
		if strings.HasSuffix(p, convSpec.suffix) {
			basePath := strings.TrimSpace(p[:len(p)-len(convSpec.suffix)])
			colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
			return fmt.Sprintf("(CAST(%s AS %s) IS NOT NULL)", colExpr, convSpec.castType), colSrc + convSpec.tag
		}
	}
	if strings.HasSuffix(p, ".toInteger()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toInteger()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS BIGINT)", colExpr), colSrc + ".toInteger"
	}
	if strings.HasSuffix(p, ".toDecimal()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDecimal()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS DOUBLE)", colExpr), colSrc + ".toDecimal"
	}
	if idx := strings.LastIndex(p, ".convertsToQuantity("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".convertsToQuantity(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		if basePath == "valueQuantity" || basePath == "component.valueQuantity" {
			basePath += ".value"
		}
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("(CAST(%s AS DOUBLE) IS NOT NULL)", colExpr), colSrc + ".convertsToQuantity"
	}
	if idx := strings.LastIndex(p, ".toQuantity("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".toQuantity(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		if basePath == "valueQuantity" || basePath == "component.valueQuantity" {
			basePath += ".value"
		}
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS DOUBLE)", colExpr), colSrc + ".toQuantity"
	}
	if strings.HasSuffix(p, ".toString()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toString()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CAST(%s AS STRING)", colExpr), colSrc + ".toString"
	}
	if idx := strings.LastIndex(p, ".encode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".encode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".encode("):len(p)-1]), "'\""))
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if fmtArg == "hex" {
			return fmt.Sprintf("HEX(%s)", colExpr), colSrc + ".encode(hex)"
		}
		return fmt.Sprintf("TO_BASE64(%s)", colExpr), colSrc + ".encode(base64)"
	}
	if idx := strings.LastIndex(p, ".decode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".decode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".decode("):len(p)-1]), "'\""))
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if fmtArg == "hex" {
			return fmt.Sprintf("UNHEX(%s)", colExpr), colSrc + ".decode(hex)"
		}
		return fmt.Sprintf("FROM_BASE64(%s)", colExpr), colSrc + ".decode(base64)"
	}
	if strings.HasSuffix(p, ".precision()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".precision()")])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("CHAR_LENGTH(CAST(%s AS STRING))", colExpr), colSrc + ".precision"
	}
	if idx := strings.LastIndex(p, ".escape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".escape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".escape("):len(p)-1]), "'\""))
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if fmtArg == "json" {
			return fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\', '\\\\\\\\'), '\"', '\\\\\"')", colExpr), colSrc + ".escape(json)"
		}
		return fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&', '&amp;'), '<', '&lt;'), '>', '&gt;')", colExpr), colSrc + ".escape(html)"
	}
	if idx := strings.LastIndex(p, ".unescape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".unescape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".unescape("):len(p)-1]), "'\""))
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		if fmtArg == "json" {
			return fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\\"', '\"'), '\\\\\\\\', '\\\\')", colExpr), colSrc + ".unescape(json)"
		}
		return fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&gt;', '>'), '&lt;', '<'), '&amp;', '&')", colExpr), colSrc + ".unescape(html)"
	}
	if idx := strings.LastIndex(p, ".comparable("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".comparable(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("(%s IS NOT NULL)", colExpr), colSrc + ".comparable"
	}
	if idx := strings.LastIndex(p, ".indexOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".indexOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSub := strings.Trim(strings.TrimSpace(p[idx+len(".indexOf("):len(p)-1]), "'\"")
		escapedSub := strings.ReplaceAll(rawSub, "'", "''")
		colExpr, colSrc := dorisZeroJSONColumnExpr(basePath, isCore)
		return fmt.Sprintf("(LOCATE('%s', %s) - 1)", escapedSub, colExpr), colSrc + ".indexOf"
	}
	if strings.HasSuffix(p, ".not()") || (strings.HasPrefix(p, "not(") && strings.HasSuffix(p, ")")) {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "not"
		}
	}
	if len(splitTopLevelBooleanWord(p, "implies")) == 2 || len(splitTopLevelBooleanWord(p, "xor")) == 2 || len(splitTopLevelBooleanWord(p, "or")) > 1 || len(splitTopLevelBooleanWord(p, "and")) > 1 {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "boolean"
		}
	}
	if _, _, okIn := parseTopLevelInOp(p); okIn {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "in"
		}
	}
	if _, _, okContains := parseTopLevelContainsOp(p); okContains {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "contains"
		}
	}
	if _, opComp, _, okComp := parseViewWhereComparison(p); okComp {
		if wExpr := dorisZeroJSONWhereExpr(p, isCore); wExpr != "" {
			return wExpr, "comparison(" + opComp + ")"
		}
	}
	codeCol := "r.primary_code"
	codeSysCol := "r.primary_code_sys"
	qtyCol := "r.primary_quantity"
	unitCodeCol := "r.primary_unit_code"
	unitSysCol := "r.primary_unit_sys"
	dateLowCol := "r.primary_date_low"
	dateHighCol := "r.primary_date_high"
	if isCore {
		codeCol = "r.code"
		codeSysCol = "r.code_system"
		qtyCol = "r.value_quantity"
		unitCodeCol = "r.value_unit_code"
		unitSysCol = "r.value_unit_sys"
		dateLowCol = "r.effective_start"
		dateHighCol = "r.effective_end"
	}

	switch p {
	case "id", "getResourceKey()":
		return "r.res_id", "res_id"
	case "subject.getReferenceKey('Patient')", "subject.getReferenceKey()", "patient.getReferenceKey('Patient')", "patient.getReferenceKey()":
		return "r.patient_id", "patient_id"
	case "encounter.getReferenceKey('Encounter')", "encounter.getReferenceKey()", "context.getReferenceKey('Encounter')":
		return "r.encounter_id", "encounter_id"
	case "code.coding.code.first()", "code.coding.code", "code.coding.first().code":
		return codeCol, strings.TrimPrefix(codeCol, "r.")
	case "code.coding.system.first()", "code.coding.system", "code.coding.first().system":
		return codeSysCol, strings.TrimPrefix(codeSysCol, "r.")
	case "valueQuantity.value", "component.valueQuantity.value":
		return qtyCol, strings.TrimPrefix(qtyCol, "r.")
	case "valueQuantity.code", "valueQuantity.unit", "component.valueQuantity.code", "component.valueQuantity.unit":
		return unitCodeCol, strings.TrimPrefix(unitCodeCol, "r.")
	case "valueQuantity.system", "component.valueQuantity.system":
		return unitSysCol, strings.TrimPrefix(unitSysCol, "r.")
	case "valueCodeableConcept.coding.code.first()", "valueCodeableConcept.coding.code":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'value-concept=|%', r.code_tokens)), 1)", "code_tokens[value-concept]"
	case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
		return dateLowCol, strings.TrimPrefix(dateLowCol, "r.")
	case "effectivePeriod.end", "abatementDateTime":
		return dateHighCol, strings.TrimPrefix(dateHighCol, "r.")
	case "name.family.first()", "name.family", "family":
		return "element_at(array_map(x -> split_part(x, '=', 2), array_filter(x -> x LIKE 'family=%', r.string_tokens)), 1)", "string_tokens[family]"
	case "name.given.first()", "name.given", "given":
		return "element_at(array_map(x -> split_part(x, '=', 2), array_filter(x -> x LIKE 'given=%', r.string_tokens)), 1)", "string_tokens[given]"
	case "gender":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'gender=|%', r.code_tokens)), 1)", "code_tokens[gender]"
	case "status":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'status=|%', r.code_tokens)), 1)", "code_tokens[status]"
	case "active":
		return "array_contains(r.code_tokens, 'active=|true')", "code_tokens[active]"
	case "clinicalStatus.coding.code.first()", "clinicalStatus.coding.code":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'clinical-status=|%', r.code_tokens)), 1)", "code_tokens[clinical-status]"
	case "verificationStatus.coding.code.first()", "verificationStatus.coding.code":
		return "element_at(array_map(x -> split_part(x, '|', 2), array_filter(x -> x LIKE 'verification-status=|%', r.code_tokens)), 1)", "code_tokens[verification-status]"
	default:
		if _, _, okRef := parseReferenceCollectionPath(p); okRef {
			collExpr, collSrc := dorisZeroJSONCollectionColumnExpr(p)
			return fmt.Sprintf("element_at(%s, 1)", collExpr), strings.TrimSuffix(collSrc, "[]")
		}
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("element_at(array_map(x -> split_part(x, '=', 2), array_filter(x -> x LIKE '%s=%%', r.string_tokens)), 1)", sp), "string_tokens[" + sp + "]"
	}
}

func dorisZeroJSONWhereExpr(fhirPath string, isCore bool) string {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath)))
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "not(") && strings.HasSuffix(p, ")") {
		inner := strings.TrimSpace(p[4 : len(p)-1])
		if sub := dorisZeroJSONWhereExpr(inner, isCore); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if strings.HasSuffix(p, ".not()") {
		inner := strings.TrimSpace(p[:len(p)-len(".not()")])
		if sub := dorisZeroJSONWhereExpr(inner, isCore); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if impParts := splitTopLevelBooleanWord(p, "implies"); len(impParts) == 2 {
		lhsSub := dorisZeroJSONWhereExpr(impParts[0], isCore)
		rhsSub := dorisZeroJSONWhereExpr(impParts[1], isCore)
		if lhsSub != "" && rhsSub != "" {
			return fmt.Sprintf("(NOT (%s) OR (%s))", lhsSub, rhsSub)
		}
	}
	if orParts := splitTopLevelBooleanWord(p, "or"); len(orParts) > 1 {
		var compiled []string
		for _, part := range orParts {
			if sub := dorisZeroJSONWhereExpr(part, isCore); sub != "" {
				compiled = append(compiled, sub)
			}
		}
		if len(compiled) > 0 {
			return "(" + strings.Join(compiled, " OR ") + ")"
		}
	}
	if xorParts := splitTopLevelBooleanWord(p, "xor"); len(xorParts) == 2 {
		lhsSub := dorisZeroJSONWhereExpr(xorParts[0], isCore)
		rhsSub := dorisZeroJSONWhereExpr(xorParts[1], isCore)
		if lhsSub != "" && rhsSub != "" {
			return fmt.Sprintf("((%s) <> (%s))", lhsSub, rhsSub)
		}
	}
	if andParts := splitTopLevelBooleanWord(p, "and"); len(andParts) > 1 {
		var compiled []string
		for _, part := range andParts {
			if sub := dorisZeroJSONWhereExpr(part, isCore); sub != "" {
				compiled = append(compiled, sub)
			}
		}
		if len(compiled) > 0 {
			return strings.Join(compiled, " AND ")
		}
	}
	if inLHS, inVals, okIn := parseTopLevelInOp(p); okIn {
		colExpr, _ := dorisZeroJSONColumnExpr(inLHS, isCore)
		quotedVals := make([]string, 0, len(inVals))
		for _, v := range inVals {
			quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
		}
		return fmt.Sprintf("%s IN (%s)", colExpr, strings.Join(quotedVals, ", "))
	}
	if contRHS, contVals, okContains := parseTopLevelContainsOp(p); okContains {
		colExpr, _ := dorisZeroJSONColumnExpr(contRHS, isCore)
		quotedVals := make([]string, 0, len(contVals))
		for _, v := range contVals {
			quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
		}
		return fmt.Sprintf("%s IN (%s)", colExpr, strings.Join(quotedVals, ", "))
	}
	if isRootSplitCharsBooleanExpr(p) {
		if expr, _, ok := tryCompileRootSplitCharsScalarExpr(p, "doris", isCore); ok {
			return expr
		}
	}

	codeCol := "r.primary_code"
	qtyCol := "r.primary_quantity"
	dateLowCol := "r.primary_date_low"
	if isCore {
		codeCol = "r.code"
		qtyCol = "r.value_quantity"
		dateLowCol = "r.effective_start"
	}
	if strings.HasSuffix(p, ".isDistinct()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".isDistinct()")])
		collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
		return fmt.Sprintf("(ARRAY_SIZE(ARRAY_DISTINCT(%s)) = ARRAY_SIZE(%s))", collExpr, collExpr)
	}
	if (strings.Contains(p, ".subsetOf(") || strings.Contains(p, ".supersetOf(")) && strings.HasSuffix(p, ")") {
		expr, _ := dorisZeroJSONColumnExpr(p, isCore)
		return expr
	}
	if strings.HasSuffix(p, ".anyTrue()") || strings.HasSuffix(p, ".allTrue()") || strings.HasSuffix(p, ".anyFalse()") || strings.HasSuffix(p, ".allFalse()") {
		fn := ""
		switch {
		case strings.HasSuffix(p, ".anyTrue()"):
			fn = "anyTrue"
		case strings.HasSuffix(p, ".allTrue()"):
			fn = "allTrue"
		case strings.HasSuffix(p, ".anyFalse()"):
			fn = "anyFalse"
		case strings.HasSuffix(p, ".allFalse()"):
			fn = "allFalse"
		}
		basePath := strings.TrimSpace(p[:len(p)-len("."+fn+"()")])
		if selBase, selCrit, ok := parseCollectionCriteriaCall(basePath, ".select("); ok {
			switch fn {
			case "anyTrue":
				return dorisZeroJSONWhereExpr(fmt.Sprintf("%s.exists(%s)", selBase, selCrit), isCore)
			case "allTrue":
				return dorisZeroJSONWhereExpr(fmt.Sprintf("%s.all(%s)", selBase, selCrit), isCore)
			case "anyFalse":
				if sub := dorisZeroJSONWhereExpr(fmt.Sprintf("%s.all(%s)", selBase, selCrit), isCore); sub != "" {
					return "NOT (" + sub + ")"
				}
			case "allFalse":
				if sub := dorisZeroJSONWhereExpr(fmt.Sprintf("%s.exists(%s)", selBase, selCrit), isCore); sub != "" {
					return "NOT (" + sub + ")"
				}
			}
		}
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			switch fn {
			case "anyTrue":
				return fmt.Sprintf("ARRAY_CONTAINS(%s, 'true')", collExpr)
			case "allTrue":
				return fmt.Sprintf("NOT ARRAY_CONTAINS(%s, 'false')", collExpr)
			case "anyFalse":
				return fmt.Sprintf("ARRAY_CONTAINS(%s, 'false')", collExpr)
			case "allFalse":
				return fmt.Sprintf("NOT ARRAY_CONTAINS(%s, 'true')", collExpr)
			}
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		switch fn {
		case "anyTrue":
			return fmt.Sprintf("array_contains(r.code_tokens, '%s=|true')", sp)
		case "allTrue":
			return fmt.Sprintf("NOT array_contains(r.code_tokens, '%s=|false')", sp)
		case "anyFalse":
			return fmt.Sprintf("array_contains(r.code_tokens, '%s=|false')", sp)
		case "allFalse":
			return fmt.Sprintf("NOT array_contains(r.code_tokens, '%s=|true')", sp)
		}
	}
	if basePath, criteria, ok := parseCollectionCriteriaCall(p, ".all("); ok {
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			if strings.HasSuffix(criteria, ".exists()") {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> x = '', %s)", collExpr)
			}
			if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
				negOp := negateComparisonOp(cOp)
				if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
					trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
					return fmt.Sprintf("NOT ARRAY_EXISTS(x -> CHAR_LENGTH(x) %s %s, %s)", negOp, trimmedRHS, collExpr)
				}
				if mods.isNumericElemTransform() && !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(strings.TrimSpace(cRHS), 64); err == nil {
						return fmt.Sprintf("NOT ARRAY_EXISTS(x -> x %s %s, %s)", negOp, strings.TrimSpace(cRHS), collExpr)
					}
				}
				escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> x %s '%s', %s)", negOp, escapedVal, collExpr)
			}
		}
		if strings.HasSuffix(criteria, ".exists()") {
			subField := strings.TrimSpace(criteria[:len(criteria)-len(".exists()")])
			fullPath := basePath
			if subField != "" && subField != "$this" {
				fullPath = basePath + "." + subField
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=%%' AND SPLIT_PART(x, '=', 2) = '', r.string_tokens)", sp)
			}
			return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=|%%' AND SPLIT_PART(x, '|', 2) = '', r.code_tokens)", sp)
		}
		if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
			negOp := negateComparisonOp(cOp)
			if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
				subField := strings.TrimSpace(cLHS[:len(cLHS)-len(".length()")])
				fullPath := basePath
				if subField != "" && subField != "$this" {
					fullPath = basePath + "." + subField
				}
				sp := normalizeFHIRPathToSearchParam(fullPath)
				trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
				isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
				if isStringParam {
					return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=%%' AND CHAR_LENGTH(SPLIT_PART(x, '=', 2)) %s %s, r.string_tokens)", sp, negOp, trimmedRHS)
				}
				return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=|%%' AND CHAR_LENGTH(SPLIT_PART(x, '|', 2)) %s %s, r.code_tokens)", sp, negOp, trimmedRHS)
			}
			fullPath := basePath
			if cLHS != "" && cLHS != "$this" {
				fullPath = basePath + "." + cLHS
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=%%' AND SPLIT_PART(x, '=', 2) %s '%s', r.string_tokens)", sp, negOp, escapedVal)
			}
			return fmt.Sprintf("NOT array_exists(x -> x LIKE '%s=|%%' AND SPLIT_PART(x, '|', 2) %s '%s', r.code_tokens)", sp, negOp, escapedVal)
		}
		if strings.Contains(criteria, "$this") {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			baseMods := parseSpidxCollectionModifiers(basePath)
			if pred, okPred := buildElemWherePredicateSQL(criteria, "x", "doris", baseMods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("NOT ARRAY_EXISTS(x -> NOT (%s), %s)", pred, collExpr)
			}
		}
	}
	if extURL, extTail, ok := parseExtensionFilterPath(p); ok {
		extKey := normalizeExtensionKey(extURL)
		if extTail == ".exists()" || extTail == "" {
			return fmt.Sprintf("array_exists(x -> x LIKE 'ext:%s=|%%', r.code_tokens)", extKey)
		}
		if extTail == ".empty()" {
			return fmt.Sprintf("NOT (array_exists(x -> x LIKE 'ext:%s=|%%', r.code_tokens))", extKey)
		}
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if sysTail == ".exists()" || sysTail == "" {
			return fmt.Sprintf("array_exists(x -> x LIKE '%s=%s|%%', r.code_tokens)", spSys, escapedSys)
		}
		if sysTail == ".empty()" {
			return fmt.Sprintf("NOT (array_exists(x -> x LIKE '%s=%s|%%', r.code_tokens))", spSys, escapedSys)
		}
	}
	if strings.HasSuffix(p, ".toBoolean()") || strings.HasSuffix(p, ".hasValue()") || (strings.Contains(p, ".convertsTo") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".comparable(") && strings.HasSuffix(p, ")")) {
		colExpr, _ := dorisZeroJSONColumnExpr(p, isCore)
		return colExpr
	}
	if strings.HasSuffix(p, ".exists()") {
		fieldPath := strings.TrimSpace(p[:len(p)-len(".exists()")])
		if strings.HasSuffix(fieldPath, ".tail()") && !strings.Contains(fieldPath[:len(fieldPath)-len(".tail()")], "(") {
			rootPath := strings.TrimSpace(fieldPath[:len(fieldPath)-len(".tail()")])
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(rootPath)
			return fmt.Sprintf("(ARRAY_SIZE(%s) > 1)", collExpr)
		}
		if mods := parseSpidxCollectionModifiers(fieldPath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(fieldPath)
			return fmt.Sprintf("(ARRAY_SIZE(%s) > 0)", collExpr)
		}
		switch fieldPath {
		case "valueQuantity", "valueQuantity.value":
			return fmt.Sprintf("%s IS NOT NULL", qtyCol)
		case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
			return fmt.Sprintf("%s IS NOT NULL", dateLowCol)
		case "subject", "patient":
			return "(r.patient_id IS NOT NULL AND r.patient_id <> '')"
		case "encounter", "context":
			return "(r.encounter_id IS NOT NULL AND r.encounter_id <> '')"
		case "code", "code.coding", "code.coding.code":
			return fmt.Sprintf("(%s IS NOT NULL AND %s <> '')", codeCol, codeCol)
		case "name", "name.family", "family", "name.given", "given", "address":
			sp := normalizeFHIRPathToSearchParam(fieldPath)
			return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%', r.string_tokens)", sp)
		default:
			if spRef, refTail, okRef := parseReferenceCollectionPath(fieldPath); okRef {
				if targetType, rest, okRefKey := parseForEachGetReferenceKey(strings.TrimPrefix(refTail, ".")); okRefKey && rest == "" && targetType != "" {
					escapedType := strings.ReplaceAll(targetType, "'", "''")
					return fmt.Sprintf("array_exists(x -> x LIKE '%s=%s/%%', r.ref_tokens)", spRef, escapedType)
				}
				return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%', r.ref_tokens)", spRef)
			}
			sp := normalizeFHIRPathToSearchParam(fieldPath)
			return fmt.Sprintf("array_exists(x -> x LIKE '%s=|%%', r.code_tokens)", sp)
		}
	}
	if strings.HasSuffix(p, ".empty()") {
		fieldPath := strings.TrimSpace(p[:len(p)-len(".empty()")])
		if strings.HasSuffix(fieldPath, ".tail()") && !strings.Contains(fieldPath[:len(fieldPath)-len(".tail()")], "(") {
			rootPath := strings.TrimSpace(fieldPath[:len(fieldPath)-len(".tail()")])
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(rootPath)
			return fmt.Sprintf("(ARRAY_SIZE(%s) <= 1)", collExpr)
		}
		if mods := parseSpidxCollectionModifiers(fieldPath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(fieldPath)
			return fmt.Sprintf("(ARRAY_SIZE(%s) = 0)", collExpr)
		}
		if sub := dorisZeroJSONWhereExpr(fieldPath+".exists()", isCore); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if idx := strings.LastIndex(p, ".matchesFull("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".matchesFull(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".matchesFull("):len(p)-1]), "'\"")
		rawArg = strings.TrimPrefix(strings.TrimSuffix(rawArg, "$"), "^")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
		return fmt.Sprintf("REGEXP(%s, '^%s$')", colExpr, escapedArg)
	}
	if idx := strings.LastIndex(p, ".matches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".matches(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".matches("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
		return fmt.Sprintf("REGEXP(%s, '%s')", colExpr, escapedArg)
	}
	if idx := strings.LastIndex(p, ".startsWith("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".startsWith(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".startsWith("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
			return fmt.Sprintf("%s LIKE '%s%%'", colExpr, escapedArg)
		}
		if fieldPath == "code" || fieldPath == "code.coding.code" {
			return fmt.Sprintf("%s LIKE '%s%%'", codeCol, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("array_exists(x -> x LIKE '%s=%s%%', r.string_tokens)", sp, escapedArg)
	}
	if idx := strings.LastIndex(p, ".contains("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".contains(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".contains("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
			return fmt.Sprintf("%s LIKE '%%%s%%'", colExpr, escapedArg)
		}
		if fieldPath == "code" || fieldPath == "code.coding.code" {
			return fmt.Sprintf("%s LIKE '%%%s%%'", codeCol, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%%s%%', r.string_tokens)", sp, escapedArg)
	}
	if idx := strings.LastIndex(p, ".endsWith("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".endsWith(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".endsWith("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := dorisZeroJSONColumnExpr(fieldPath, isCore)
			return fmt.Sprintf("%s LIKE '%%%s'", colExpr, escapedArg)
		}
		if fieldPath == "code" || fieldPath == "code.coding.code" {
			return fmt.Sprintf("%s LIKE '%%%s'", codeCol, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%%s', r.string_tokens)", sp, escapedArg)
	}
	if strings.HasPrefix(p, "code.coding.exists(") && strings.HasSuffix(p, ")") {
		inner := strings.TrimSpace(p[len("code.coding.exists(") : len(p)-1])
		if idx := strings.Index(inner, "code"); idx != -1 {
			if q1 := strings.IndexByte(inner[idx:], '\''); q1 != -1 {
				rest := inner[idx+q1+1:]
				if q2 := strings.IndexByte(rest, '\''); q2 != -1 {
					codeVal := strings.ReplaceAll(rest[:q2], "'", "''")
					return fmt.Sprintf("(%s = '%s' OR array_contains(r.code_tokens, 'code=|%s'))", codeCol, codeVal, codeVal)
				}
			}
		}
	}
	if basePath, criteria, ok := parseCollectionCriteriaCall(p, ".exists("); ok {
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			if strings.HasSuffix(criteria, ".exists()") {
				return fmt.Sprintf("ARRAY_EXISTS(x -> x <> '', %s)", collExpr)
			}
			if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
				sqlOp := cOp
				if sqlOp == "!=" {
					sqlOp = "<>"
				}
				if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
					trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
					return fmt.Sprintf("ARRAY_EXISTS(x -> CHAR_LENGTH(x) %s %s, %s)", sqlOp, trimmedRHS, collExpr)
				}
				if mods.isNumericElemTransform() && !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(strings.TrimSpace(cRHS), 64); err == nil {
						return fmt.Sprintf("ARRAY_EXISTS(x -> x %s %s, %s)", sqlOp, strings.TrimSpace(cRHS), collExpr)
					}
				}
				escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
				return fmt.Sprintf("ARRAY_EXISTS(x -> x %s '%s', %s)", sqlOp, escapedVal, collExpr)
			}
		}
		if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
			if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
				subField := strings.TrimSpace(cLHS[:len(cLHS)-len(".length()")])
				fullPath := basePath
				if subField != "" && subField != "$this" {
					fullPath = basePath + "." + subField
				}
				sp := normalizeFHIRPathToSearchParam(fullPath)
				trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
				sqlOp := cOp
				if sqlOp == "!=" {
					sqlOp = "<>"
				}
				isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
				if isStringParam {
					return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%' AND CHAR_LENGTH(SPLIT_PART(x, '=', 2)) %s %s, r.string_tokens)", sp, sqlOp, trimmedRHS)
				}
				return fmt.Sprintf("array_exists(x -> x LIKE '%s=|%%' AND CHAR_LENGTH(SPLIT_PART(x, '|', 2)) %s %s, r.code_tokens)", sp, sqlOp, trimmedRHS)
			}
			fullPath := basePath
			if cLHS != "" && cLHS != "$this" {
				fullPath = basePath + "." + cLHS
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				if cOp == "!=" || cOp == "<>" {
					return fmt.Sprintf("array_exists(x -> x LIKE '%s=%%' AND SPLIT_PART(x, '=', 2) <> '%s', r.string_tokens)", sp, escapedVal)
				}
				return fmt.Sprintf("array_exists(x -> x = '%s=%s', r.string_tokens)", sp, escapedVal)
			}
			if cOp == "!=" || cOp == "<>" {
				return fmt.Sprintf("array_exists(x -> x LIKE '%s=|%%' AND SPLIT_PART(x, '|', 2) <> '%s', r.code_tokens)", sp, escapedVal)
			}
			return fmt.Sprintf("array_contains(r.code_tokens, '%s=|%s')", sp, escapedVal)
		}
		if strings.Contains(criteria, "$this") {
			collExpr, _ := dorisZeroJSONCollectionColumnExpr(basePath)
			baseMods := parseSpidxCollectionModifiers(basePath)
			if pred, okPred := buildElemWherePredicateSQL(criteria, "x", "doris", baseMods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("ARRAY_EXISTS(x -> %s, %s)", pred, collExpr)
			}
		}
	}
	if p == "active" || p == "deceasedBoolean" {
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("array_contains(r.code_tokens, '%s=|true')", sp)
	}
	lhs, op, rhs, ok := parseViewWhereComparison(p)
	if !ok {
		return ""
	}
	trimmedRHS := strings.Trim(strings.TrimSpace(rhs), "'\"")
	escapedRHS := strings.ReplaceAll(trimmedRHS, "'", "''")
	if op == "~" || op == "!~" {
		lhsExpr, _ := dorisZeroJSONColumnExpr(lhs, isCore)
		cmpOp := "="
		if op == "!~" {
			cmpOp = "<>"
		}
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			return fmt.Sprintf("ROUND(%s, 4) %s ROUND(%s, 4)", lhsExpr, cmpOp, trimmedRHS)
		}
		return fmt.Sprintf("LOWER(TRIM(%s)) %s LOWER(TRIM('%s'))", lhsExpr, cmpOp, escapedRHS)
	}
	if extURL, _, okExt := parseExtensionFilterPath(lhs); okExt {
		extKey := normalizeExtensionKey(extURL)
		if op == "!=" || op == "<>" {
			return fmt.Sprintf("NOT array_contains(r.code_tokens, 'ext:%s=|%s')", extKey, escapedRHS)
		}
		return fmt.Sprintf("array_contains(r.code_tokens, 'ext:%s=|%s')", extKey, escapedRHS)
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(lhs); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if op == "!=" || op == "<>" {
			return fmt.Sprintf("NOT array_contains(r.code_tokens, '%s=%s|%s')", spSys, escapedSys, escapedRHS)
		}
		return fmt.Sprintf("array_contains(r.code_tokens, '%s=%s|%s')", spSys, escapedSys, escapedRHS)
	}
	_, _, _, isArithLHS := splitTopLevelArithmeticOp(lhs)

	if !strings.HasPrefix(strings.TrimSpace(rhs), "'") && (isArithLHS || strings.HasSuffix(lhs, ".count()") || strings.HasSuffix(lhs, ".sum()") || strings.HasSuffix(lhs, ".avg()") || strings.HasSuffix(lhs, ".min()") || strings.HasSuffix(lhs, ".max()") || strings.HasSuffix(lhs, ".length()") || strings.HasSuffix(lhs, ".precision()") || strings.HasSuffix(lhs, ".toInteger()") || strings.HasSuffix(lhs, ".toDecimal()") || strings.Contains(lhs, ".toQuantity(") || strings.Contains(lhs, ".indexOf(") || strings.HasSuffix(lhs, ".abs()") || strings.HasSuffix(lhs, ".ceiling()") || strings.HasSuffix(lhs, ".floor()") || strings.Contains(lhs, ".round(") || strings.HasSuffix(lhs, ".sqrt()") || strings.HasSuffix(lhs, ".exp()") || strings.HasSuffix(lhs, ".ln()") || strings.Contains(lhs, ".log(") || strings.Contains(lhs, ".power(") || strings.HasSuffix(lhs, ".truncate()") || strings.Contains(lhs, ".aggregate(") || strings.Contains(lhs, ".select(") || strings.Contains(lhs, ".lowBoundary(") || strings.Contains(lhs, ".highBoundary(")) {
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			lhsExpr, _ := dorisZeroJSONColumnExpr(lhs, isCore)
			sqlOp := op
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			return fmt.Sprintf("%s %s %s", lhsExpr, sqlOp, trimmedRHS)
		}
	}
	_, _, hasSubLHS := parseTrailingSubscriptIndex(lhs)
	if hasSubLHS || len(splitTopLevelConcatOp(lhs)) > 1 || strings.HasPrefix(strings.ToLower(lhs), "coalesce(") || strings.HasPrefix(strings.ToLower(lhs), "iif(") || strings.Contains(lhs, ".join(") || strings.HasSuffix(lhs, ".last()") || strings.HasSuffix(lhs, ".single()") || strings.Contains(lhs, ".sort(") || strings.Contains(lhs, ".sortDesc(") || strings.Contains(lhs, ".distinct()") || strings.Contains(lhs, ".skip(") || strings.Contains(lhs, ".take(") || strings.Contains(lhs, ".tail()") || strings.Contains(lhs, ".split(") || strings.Contains(lhs, ".toChars()") || strings.Contains(lhs, ".aggregate(") || strings.Contains(lhs, ".union(") || strings.Contains(lhs, ".combine(") || strings.Contains(lhs, ".intersect(") || strings.Contains(lhs, ".exclude(") || strings.Contains(lhs, ".lower(") || strings.Contains(lhs, ".upper(") || strings.Contains(lhs, ".trim(") || strings.HasSuffix(lhs, ".toString()") || strings.Contains(lhs, ".replace(") || strings.Contains(lhs, ".replaceMatches(") || strings.Contains(lhs, ".substring(") || strings.Contains(lhs, ".encode(") || strings.Contains(lhs, ".decode(") || strings.Contains(lhs, ".escape(") || strings.Contains(lhs, ".unescape(") || strings.Contains(lhs, ".where(") || strings.Contains(lhs, ".select(") {
		lhsExpr, _ := dorisZeroJSONColumnExpr(lhs, isCore)
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("%s %s '%s'", lhsExpr, sqlOp, escapedRHS)
	}
	if strings.HasSuffix(lhs, ".toDate()") || strings.HasSuffix(lhs, ".toDateTime()") || strings.HasSuffix(lhs, ".toTime()") || strings.Contains(lhs, ".lowBoundary(") || strings.Contains(lhs, ".highBoundary(") || strings.EqualFold(trimmedRHS, "today()") || strings.EqualFold(trimmedRHS, "now()") || strings.EqualFold(trimmedRHS, "timeOfDay()") {
		lhsExpr, _ := dorisZeroJSONColumnExpr(lhs, isCore)
		rhsExpr := fmt.Sprintf("'%s'", escapedRHS)
		if strings.EqualFold(trimmedRHS, "today()") {
			rhsExpr = "CURRENT_DATE()"
		} else if strings.EqualFold(trimmedRHS, "now()") {
			rhsExpr = "NOW()"
		} else if strings.EqualFold(trimmedRHS, "timeOfDay()") {
			rhsExpr = "CURTIME()"
		}
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("%s %s %s", lhsExpr, sqlOp, rhsExpr)
	}
	if lhs == "valueQuantity.value" {
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			sqlOp := op
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			return fmt.Sprintf("%s %s %s", qtyCol, sqlOp, trimmedRHS)
		}
	}
	switch lhs {
	case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("%s %s '%s'", dateLowCol, sqlOp, escapedRHS)
	}

	sp := normalizeFHIRPathToSearchParam(lhs)
	if op == "!=" || op == "<>" {
		return fmt.Sprintf("NOT array_contains(r.code_tokens, '%s=|%s')", sp, escapedRHS)
	}
	return fmt.Sprintf("array_contains(r.code_tokens, '%s=|%s')", sp, escapedRHS)
}

func negateComparisonOp(op string) string {
	switch strings.TrimSpace(op) {
	case "=":
		return "<>"
	case "!=", "<>":
		return "="
	case ">":
		return "<="
	case ">=":
		return "<"
	case "<":
		return ">="
	case "<=":
		return ">"
	default:
		return "<>"
	}
}

func spidxZeroJSONColumnExpr(fhirPath, dialect string) (string, string) {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath)))
	if p == "{}" || strings.EqualFold(p, "null") {
		return "NULL", "null"
	}
	if strings.HasPrefix(p, "'") && strings.HasSuffix(p, "'") {
		return p, "constant"
	}
	if _, err := strconv.ParseFloat(p, 64); err == nil {
		return p, "constant"
	}
	if strings.EqualFold(p, "today()") {
		return "CURRENT_DATE", "today"
	}
	if strings.EqualFold(p, "now()") {
		if dialect == "sqlite" {
			return "CURRENT_TIMESTAMP", "now"
		}
		return "NOW()", "now"
	}
	if strings.EqualFold(p, "timeofday()") {
		return "CURRENT_TIME", "timeOfDay"
	}
	if concatParts := splitTopLevelConcatOp(p); len(concatParts) > 1 {
		exprs := make([]string, 0, len(concatParts))
		for _, cp := range concatParts {
			ce, _ := spidxZeroJSONColumnExpr(cp, dialect)
			if strings.HasPrefix(ce, "'") && strings.HasSuffix(ce, "'") {
				exprs = append(exprs, ce)
			} else {
				exprs = append(exprs, fmt.Sprintf("COALESCE(%s, '')", ce))
			}
		}
		return fmt.Sprintf("(%s)", strings.Join(exprs, " || ")), "concat"
	}
	if lhsArith, opArith, rhsArith, ok := splitTopLevelArithmeticOp(p); ok {
		lSQL, lSrc := spidxZeroJSONColumnExpr(lhsArith, dialect)
		rSQL, _ := spidxZeroJSONColumnExpr(rhsArith, dialect)
		switch opArith {
		case "div":
			if dialect == "sqlite" {
				return fmt.Sprintf("CAST((%s / %s) AS INTEGER)", lSQL, rSQL), lSrc + ".div"
			}
			return fmt.Sprintf("CAST(TRUNC(%s / %s) AS BIGINT)", lSQL, rSQL), lSrc + ".div"
		case "mod":
			if dialect == "sqlite" {
				return fmt.Sprintf("(CAST(%s AS INTEGER) %% CAST(%s AS INTEGER))", lSQL, rSQL), lSrc + ".mod"
			}
			return fmt.Sprintf("MOD(CAST(%s AS NUMERIC), CAST(%s AS NUMERIC))", lSQL, rSQL), lSrc + ".mod"
		default:
			return fmt.Sprintf("(%s %s %s)", lSQL, opArith, rSQL), lSrc + ".arith"
		}
	}
	if strings.HasSuffix(p, ".toDate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDate()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("DATE(%s)", colExpr), colSrc + ".toDate"
		}
		return fmt.Sprintf("CAST(%s AS DATE)", colExpr), colSrc + ".toDate"
	}
	if strings.HasSuffix(p, ".toDateTime()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDateTime()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("DATETIME(%s)", colExpr), colSrc + ".toDateTime"
		}
		return fmt.Sprintf("CAST(%s AS TIMESTAMPTZ)", colExpr), colSrc + ".toDateTime"
	}
	if strings.HasSuffix(p, ".toTime()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toTime()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("TIME(%s)", colExpr), colSrc + ".toTime"
		}
		return fmt.Sprintf("CAST(%s AS TIME)", colExpr), colSrc + ".toTime"
	}
	if strings.HasSuffix(p, ".hasValue()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".hasValue()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("(%s IS NOT NULL AND CAST(%s AS TEXT) != '')", colExpr, colExpr), colSrc + ".hasValue"
	}
	if expr, src, ok := tryCompileRootSplitCharsScalarExpr(p, dialect, false); ok {
		return expr, src
	}
	if idx := strings.LastIndex(p, ".aggregate("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".aggregate(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".aggregate(") : len(p)-1])
		if len(args) >= 1 {
			aggNoSpace := strings.ReplaceAll(strings.TrimSpace(args[0]), " ", "")
			initVal := "0"
			if len(args) >= 2 {
				initVal = strings.TrimSpace(args[1])
			}
			switch {
			case aggNoSpace == "$total+1" || aggNoSpace == "1+$total":
				cntExpr, cntSrc := spidxZeroJSONColumnExpr(basePath+".count()", dialect)
				if initVal != "0" && initVal != "0.0" {
					return fmt.Sprintf("(%s + %s)", cntExpr, initVal), cntSrc + ".aggregate"
				}
				return cntExpr, cntSrc + ".aggregate"
			case aggNoSpace == "$total+$this" || aggNoSpace == "$this+$total":
				sumExpr, sumSrc := spidxZeroJSONColumnExpr(basePath+".sum()", dialect)
				return fmt.Sprintf("COALESCE(%s, %s)", sumExpr, initVal), sumSrc + ".aggregate"
			case strings.Contains(aggNoSpace, "$this.length()"):
				var subQ, subSrc string
				if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
					subQ, subSrc = buildModifiedSpidxSubquery(mods, dialect)
					subSrc += mods.tag
				} else {
					subQ, subSrc = spidxSubqueryForPath(basePath)
				}
				if dialect == "sqlite" {
					return fmt.Sprintf("COALESCE((SELECT SUM(LENGTH(sub.sp_value)) FROM (%s) sub), %s)", subQ, initVal), subSrc + ".aggregate"
				}
				return fmt.Sprintf("COALESCE((SELECT SUM(CHAR_LENGTH(sub.sp_value)) FROM (%s) sub), %s)", subQ, initVal), subSrc + ".aggregate"
			default:
				var subQ, subSrc string
				if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
					subQ, subSrc = buildModifiedSpidxSubquery(mods, dialect)
					subSrc += mods.tag
				} else {
					subQ, subSrc = spidxSubqueryForPath(basePath)
				}
				return fmt.Sprintf("COALESCE((SELECT COUNT(*) FROM (%s) sub), %s)", subQ, initVal), subSrc + ".aggregate"
			}
		}
	}
	if basePath, isHigh, precArg, okBound := parseBoundaryCall(p); okBound {
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if isTemporalFHIRPath(basePath) {
			if isHigh {
				if dialect == "sqlite" {
					return fmt.Sprintf("DATE(%s, 'start of month', '+1 month', '-1 day')", colExpr), colSrc + ".highBoundary"
				}
				return fmt.Sprintf("CAST((DATE_TRUNC('month', CAST(%s AS DATE)) + INTERVAL '1 month - 1 day') AS DATE)", colExpr), colSrc + ".highBoundary"
			}
			if dialect == "sqlite" {
				return fmt.Sprintf("DATE(%s)", colExpr), colSrc + ".lowBoundary"
			}
			return fmt.Sprintf("CAST(%s AS DATE)", colExpr), colSrc + ".lowBoundary"
		}
		halfStep := decimalBoundaryHalfStep(precArg)
		if isHigh {
			return fmt.Sprintf("(%s + %s)", colExpr, halfStep), colSrc + ".highBoundary"
		}
		return fmt.Sprintf("(%s - %s)", colExpr, halfStep), colSrc + ".lowBoundary"
	}
	if strings.HasPrefix(strings.ToLower(p), "coalesce(") && strings.HasSuffix(p, ")") {
		args := splitTopLevelCommaArgs(p[len("coalesce(") : len(p)-1])
		if len(args) > 0 {
			exprs := make([]string, 0, len(args))
			for _, a := range args {
				ce, _ := spidxZeroJSONColumnExpr(a, dialect)
				exprs = append(exprs, ce)
			}
			return fmt.Sprintf("COALESCE(%s)", strings.Join(exprs, ", ")), "coalesce"
		}
	}
	if strings.HasPrefix(strings.ToLower(p), "iif(") && strings.HasSuffix(p, ")") {
		args := splitTopLevelCommaArgs(p[len("iif(") : len(p)-1])
		if len(args) == 3 {
			condSQL := spidxZeroJSONWhereExprForDialect(args[0], dialect)
			if condSQL == "" {
				condSQL = "1 = 0"
			}
			trueExpr, _ := spidxZeroJSONColumnExpr(args[1], dialect)
			falseExpr, _ := spidxZeroJSONColumnExpr(args[2], dialect)
			return fmt.Sprintf("CASE WHEN %s THEN %s ELSE %s END", condSQL, trueExpr, falseExpr), "iif"
		}
	}
	if idx := strings.LastIndex(p, ".replaceMatches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replaceMatches(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replaceMatches(") : len(p)-1])
		if len(args) == 2 {
			colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			if dialect == "sqlite" {
				return fmt.Sprintf("REGEXP_REPLACE(%s, '%s', '%s')", colExpr, pat, sub), colSrc + ".replaceMatches"
			}
			return fmt.Sprintf("REGEXP_REPLACE(%s, '%s', '%s', 'g')", colExpr, pat, sub), colSrc + ".replaceMatches"
		}
	}
	if idx := strings.LastIndex(p, ".replace("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".replace(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".replace(") : len(p)-1])
		if len(args) == 2 {
			colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
			pat := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[0]), "'\""), "'", "''")
			sub := strings.ReplaceAll(strings.Trim(strings.TrimSpace(args[1]), "'\""), "'", "''")
			return fmt.Sprintf("REPLACE(%s, '%s', '%s')", colExpr, pat, sub), colSrc + ".replace"
		}
	}
	if strings.HasSuffix(p, ".abs()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".abs()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("ABS(%s)", colExpr), colSrc + ".abs"
	}
	if strings.HasSuffix(p, ".ceiling()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ceiling()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("CEIL(%s)", colExpr), colSrc + ".ceiling"
	}
	if strings.HasSuffix(p, ".floor()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".floor()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("FLOOR(%s)", colExpr), colSrc + ".floor"
	}
	if idx := strings.LastIndex(p, ".round("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".round(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".round(") : len(p)-1])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if argStr == "" {
			return fmt.Sprintf("ROUND(%s)", colExpr), colSrc + ".round"
		}
		if prec, err := strconv.Atoi(argStr); err == nil {
			return fmt.Sprintf("ROUND(%s, %d)", colExpr, prec), colSrc + ".round"
		}
	}
	if strings.HasSuffix(p, ".sqrt()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".sqrt()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("SQRT(%s)", colExpr), colSrc + ".sqrt"
	}
	if strings.HasSuffix(p, ".exp()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".exp()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("EXP(%s)", colExpr), colSrc + ".exp"
	}
	if strings.HasSuffix(p, ".ln()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".ln()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("LN(%s)", colExpr), colSrc + ".ln"
	}
	if idx := strings.LastIndex(p, ".log("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".log(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".log(") : len(p)-1])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		baseExpr, _ := spidxZeroJSONColumnExpr(argStr, dialect)
		return fmt.Sprintf("LOG(%s, %s)", baseExpr, colExpr), colSrc + ".log"
	}
	if idx := strings.LastIndex(p, ".power("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".power(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		argStr := strings.TrimSpace(p[idx+len(".power(") : len(p)-1])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		expExpr, _ := spidxZeroJSONColumnExpr(argStr, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("POW(%s, %s)", colExpr, expExpr), colSrc + ".power"
		}
		return fmt.Sprintf("POWER(%s, %s)", colExpr, expExpr), colSrc + ".power"
	}
	if strings.HasSuffix(p, ".truncate()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".truncate()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(%s AS INTEGER)", colExpr), colSrc + ".truncate"
		}
		return fmt.Sprintf("TRUNC(%s)", colExpr), colSrc + ".truncate"
	}
	if strings.HasSuffix(p, ".isDistinct()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".isDistinct()")])
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("((SELECT COUNT(DISTINCT sub.sp_value) FROM (%s) sub) = (SELECT COUNT(*) FROM (%s) sub))", subQ, subQ), subSrc + mods.tag + ".isDistinct"
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if isStringParam {
			return fmt.Sprintf("((SELECT COUNT(DISTINCT s.sp_value) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s') = (SELECT COUNT(*) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s'))", sp, sp), "spidx_string.isDistinct"
		}
		return fmt.Sprintf("((SELECT COUNT(DISTINCT t.sp_value) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s') = (SELECT COUNT(*) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s'))", sp, sp), "spidx_token.isDistinct"
	}
	if idx := strings.LastIndex(p, ".subsetOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".subsetOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".subsetOf(") : len(p)-1])
		lhsSub, lhsSrc := spidxSetOperandSubquery(basePath, dialect)
		rhsSub, _ := spidxSetOperandSubquery(otherPath, dialect)
		return fmt.Sprintf("NOT EXISTS (%s EXCEPT %s)", lhsSub, rhsSub), lhsSrc + ".subsetOf"
	}
	if idx := strings.LastIndex(p, ".supersetOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".supersetOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		otherPath := strings.TrimSpace(p[idx+len(".supersetOf(") : len(p)-1])
		lhsSub, lhsSrc := spidxSetOperandSubquery(basePath, dialect)
		rhsSub, _ := spidxSetOperandSubquery(otherPath, dialect)
		return fmt.Sprintf("NOT EXISTS (%s EXCEPT %s)", rhsSub, lhsSub), lhsSrc + ".supersetOf"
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
	if idx := strings.LastIndex(p, ".substring("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".substring(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		args := splitTopLevelCommaArgs(p[idx+len(".substring(") : len(p)-1])
		if len(args) >= 1 {
			if startIdx, err := strconv.Atoi(strings.TrimSpace(args[0])); err == nil && startIdx >= 0 {
				colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
				sqlStart := startIdx + 1
				if len(args) == 2 {
					if length, err := strconv.Atoi(strings.TrimSpace(args[1])); err == nil && length >= 0 {
						return fmt.Sprintf("SUBSTR(%s, %d, %d)", colExpr, sqlStart, length), colSrc + ".substring"
					}
				}
				return fmt.Sprintf("SUBSTR(%s, %d)", colExpr, sqlStart), colSrc + ".substring"
			}
		}
	}
	if strings.HasSuffix(p, ".trim()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".trim()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("TRIM(%s)", colExpr), colSrc + ".trim"
	}
	if idx := strings.LastIndex(p, ".join("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".join(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSep := strings.Trim(strings.TrimSpace(p[idx+len(".join("):len(p)-1]), "'\"")
		escapedSep := strings.ReplaceAll(rawSep, "'", "''")
		if splitBase, rawSplitSep, okSplit := parseTrailingSplitCall(basePath); okSplit {
			escapedSplitSep := strings.ReplaceAll(rawSplitSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(splitBase, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("REPLACE(%s, '%s', '%s')", colExpr, escapedSplitSep, escapedSep), colSrc + ".split.join"
			}
			return fmt.Sprintf("ARRAY_TO_STRING(STRING_TO_ARRAY(%s, '%s'), '%s')", colExpr, escapedSplitSep, escapedSep), colSrc + ".split.join"
		}
		for _, setSpec := range []struct {
			call   string
			sqlOp  string
			suffix string
		}{
			{".union(", "UNION", ".union.join"},
			{".combine(", "UNION ALL", ".combine.join"},
			{".intersect(", "INTERSECT", ".intersect.join"},
			{".exclude(", "EXCEPT", ".exclude.join"},
		} {
			if sIdx := strings.LastIndex(basePath, setSpec.call); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(setSpec.call):len(basePath)-1], ").") {
				lhsPath := strings.TrimSpace(basePath[:sIdx])
				rhsPath := strings.TrimSpace(basePath[sIdx+len(setSpec.call) : len(basePath)-1])
				lhsSub, lhsSrc := spidxSubqueryForPath(lhsPath)
				rhsSub, _ := spidxSubqueryForPath(rhsPath)
				if dialect == "sqlite" {
					return fmt.Sprintf("(SELECT COALESCE(group_concat(u.sp_value, '%s'), '') FROM (%s %s %s) u)", escapedSep, lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
				}
				return fmt.Sprintf("ARRAY_TO_STRING(ARRAY(SELECT u.sp_value FROM (%s %s %s) u), '%s')", lhsSub, setSpec.sqlOp, rhsSub, escapedSep), lhsSrc + setSpec.suffix
			}
		}
		mods := parseSpidxCollectionModifiers(basePath)
		basePath = mods.basePath
		if _, _, okRef := parseReferenceCollectionPath(basePath); okRef || mods.hasSubqueryMods() || isSetOpFHIRPath(basePath) {
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("(SELECT COALESCE(group_concat(sub.sp_value, '%s'), '') FROM (%s) sub)", escapedSep, subQ), subSrc + mods.tag + ".join"
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(sub.sp_value), '%s'), '') FROM (%s) sub)", escapedSep, subQ), subSrc + mods.tag + ".join"
		}
		if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(basePath); okSys {
			escapedSys := strings.ReplaceAll(sysVal, "'", "''")
			if dialect == "sqlite" {
				return fmt.Sprintf("(SELECT COALESCE(group_concat(t.sp_value, '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", escapedSep, spSys, escapedSys), "spidx_token.join"
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(t.sp_value), '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", escapedSep, spSys, escapedSys), "spidx_token.join"
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if mods.isDistinct {
			if dialect == "sqlite" {
				if isStringParam {
					return fmt.Sprintf("(SELECT COALESCE(group_concat(sub.sp_value, '%s'), '') FROM (SELECT DISTINCT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s') sub)", escapedSep, sp), "spidx_string.distinct.join"
				}
				return fmt.Sprintf("(SELECT COALESCE(group_concat(sub.sp_value, '%s'), '') FROM (SELECT DISTINCT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s') sub)", escapedSep, sp), "spidx_token.distinct.join"
			}
			if isStringParam {
				return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(DISTINCT s.sp_value), '%s'), '') FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", escapedSep, sp), "spidx_string.distinct.join"
			}
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(DISTINCT t.sp_value), '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", escapedSep, sp), "spidx_token.distinct.join"
		}
		if dialect == "sqlite" {
			if isStringParam {
				return fmt.Sprintf("(SELECT COALESCE(group_concat(s.sp_value, '%s'), '') FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", escapedSep, sp), "spidx_string.join"
			}
			return fmt.Sprintf("(SELECT COALESCE(group_concat(t.sp_value, '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", escapedSep, sp), "spidx_token.join"
		}
		if isStringParam {
			return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(s.sp_value), '%s'), '') FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", escapedSep, sp), "spidx_string.join"
		}
		return fmt.Sprintf("(SELECT COALESCE(ARRAY_TO_STRING(ARRAY_AGG(t.sp_value), '%s'), '') FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", escapedSep, sp), "spidx_token.join"
	}
	if strings.HasSuffix(p, ".last()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".last()")])
		if sIdx := strings.LastIndex(basePath, ".split("); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(".split("):len(basePath)-1], ").") {
			rootPath := strings.TrimSpace(basePath[:sIdx])
			rawSep := strings.Trim(strings.TrimSpace(basePath[sIdx+len(".split("):len(basePath)-1]), "'\"")
			escapedSep := strings.ReplaceAll(rawSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(rootPath, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("SUBSTR(%s, LENGTH(RTRIM(%s, REPLACE(%s, '%s', ''))) + 1)", colExpr, colExpr, colExpr, escapedSep), colSrc + ".split.last"
			}
			return fmt.Sprintf("(STRING_TO_ARRAY(%s, '%s'))[ARRAY_UPPER(STRING_TO_ARRAY(%s, '%s'), 1)]", colExpr, escapedSep, colExpr, escapedSep), colSrc + ".split.last"
		}
		if mods := parseSpidxCollectionModifiers(basePath); isSetOpFHIRPath(mods.basePath) || len(mods.elemTransforms) > 0 {
			if mods.sortDir == "DESC" {
				mods.sortDir = "ASC"
			} else {
				mods.sortDir = "DESC"
			}
			mods.hasTake = true
			mods.takeLimit = 1
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(%s)", subQ), subSrc + mods.tag + ".last"
		}
		if _, _, okRef := parseReferenceCollectionPath(basePath); okRef {
			mods := parseSpidxCollectionModifiers(basePath)
			if mods.sortDir == "DESC" {
				mods.sortDir = "ASC"
			} else {
				mods.sortDir = "DESC"
			}
			mods.hasTake = true
			mods.takeLimit = 1
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(%s)", subQ), subSrc + mods.tag + ".last"
		}
		isDistinct := false
		hasSort := false
		sortName := "sort"
		orderDir := "DESC"
		for {
			if strings.HasSuffix(basePath, ".sort()") {
				hasSort = true
				sortName = "sort"
				orderDir = "DESC"
				basePath = strings.TrimSpace(basePath[:len(basePath)-len(".sort()")])
				continue
			}
			if strings.HasSuffix(basePath, ".sortDesc()") {
				hasSort = true
				sortName = "sortDesc"
				orderDir = "ASC"
				basePath = strings.TrimSpace(basePath[:len(basePath)-len(".sortDesc()")])
				continue
			}
			if strings.HasSuffix(basePath, ".distinct()") {
				isDistinct = true
				basePath = strings.TrimSpace(basePath[:len(basePath)-len(".distinct()")])
				continue
			}
			break
		}
		distinctKw := ""
		tag := ".last"
		if isDistinct && hasSort {
			distinctKw = "DISTINCT "
			tag = ".distinct." + sortName + ".last"
		} else if isDistinct {
			distinctKw = "DISTINCT "
			tag = ".distinct.last"
		} else if hasSort {
			tag = "." + sortName + ".last"
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if isStringParam {
			return fmt.Sprintf("(SELECT %ss.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' ORDER BY s.sp_value %s LIMIT 1)", distinctKw, sp, orderDir), "spidx_string" + tag
		}
		return fmt.Sprintf("(SELECT %st.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' ORDER BY t.sp_value %s LIMIT 1)", distinctKw, sp, orderDir), "spidx_token" + tag
	}
	if strings.HasSuffix(p, ".single()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".single()")])
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			origTag := mods.tag
			if !mods.hasTake || mods.takeLimit > 1 {
				mods.hasTake = true
				mods.takeLimit = 1
			}
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(%s)", subQ), subSrc + origTag + ".single"
		}
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return colExpr, colSrc + ".single"
	}
	if strings.HasSuffix(p, ".first()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".first()")])
		if sIdx := strings.LastIndex(basePath, ".split("); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(".split("):len(basePath)-1], ").") {
			rootPath := strings.TrimSpace(basePath[:sIdx])
			rawSep := strings.Trim(strings.TrimSpace(basePath[sIdx+len(".split("):len(basePath)-1]), "'\"")
			escapedSep := strings.ReplaceAll(rawSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(rootPath, dialect)
			if dialect == "sqlite" {
				return fmt.Sprintf("SUBSTR(%s, 1, CASE WHEN INSTR(%s, '%s') > 0 THEN INSTR(%s, '%s') - 1 ELSE LENGTH(%s) END)", colExpr, colExpr, escapedSep, colExpr, escapedSep, colExpr), colSrc + ".split.first"
			}
			return fmt.Sprintf("SPLIT_PART(%s, '%s', 1)", colExpr, escapedSep), colSrc + ".split.first"
		}
		_, _, okRef := parseReferenceCollectionPath(basePath)
		if mods := parseSpidxCollectionModifiers(basePath); okRef || mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			if _, _, okRefBase := parseReferenceCollectionPath(mods.basePath); okRef || okRefBase || isSetOpFHIRPath(mods.basePath) || len(mods.elemTransforms) > 0 {
				if !mods.hasTake || mods.takeLimit > 1 {
					mods.hasTake = true
					mods.takeLimit = 1
				}
				subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
				return fmt.Sprintf("(%s)", subQ), subSrc + mods.tag + ".first"
			}
			rootPath := mods.basePath
			distinctKw := ""
			if mods.isDistinct {
				distinctKw = "DISTINCT "
			}
			sp := normalizeFHIRPathToSearchParam(rootPath)
			isStringParam := strings.HasPrefix(rootPath, "name") || rootPath == "given" || rootPath == "family" || strings.HasPrefix(rootPath, "address") || strings.HasPrefix(rootPath, "telecom")
			orderClause := ""
			if mods.sortDir != "" {
				if isStringParam {
					orderClause = fmt.Sprintf(" ORDER BY s.sp_value %s", mods.sortDir)
				} else {
					orderClause = fmt.Sprintf(" ORDER BY t.sp_value %s", mods.sortDir)
				}
			}
			offsetClause := ""
			if mods.offset > 0 {
				offsetClause = fmt.Sprintf(" OFFSET %d", mods.offset)
			}
			if isStringParam {
				return fmt.Sprintf("(SELECT %ss.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s'%s LIMIT 1%s)", distinctKw, sp, orderClause, offsetClause), "spidx_string" + mods.tag + ".first"
			}
			return fmt.Sprintf("(SELECT %st.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s'%s LIMIT 1%s)", distinctKw, sp, orderClause, offsetClause), "spidx_token" + mods.tag + ".first"
		}
	}
	if basePath, subIdx, okSub := parseTrailingSubscriptIndex(p); okSub {
		if splitBase, rawSep, okSplit := parseTrailingSplitCall(basePath); okSplit {
			escapedSep := strings.ReplaceAll(rawSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(splitBase, dialect)
			if dialect == "sqlite" {
				if subIdx == 0 {
					return fmt.Sprintf("SUBSTR(%s, 1, CASE WHEN INSTR(%s, '%s') > 0 THEN INSTR(%s, '%s') - 1 ELSE LENGTH(%s) END)", colExpr, colExpr, escapedSep, colExpr, escapedSep, colExpr), fmt.Sprintf("%s.split[%d]", colSrc, subIdx)
				}
				return fmt.Sprintf("(SELECT j.value FROM json_each('[\"' || REPLACE(%s, '%s', '\",\"') || '\"]') j LIMIT 1 OFFSET %d)", colExpr, escapedSep, subIdx), fmt.Sprintf("%s.split[%d]", colSrc, subIdx)
			}
			return fmt.Sprintf("SPLIT_PART(%s, '%s', %d)", colExpr, escapedSep, subIdx+1), fmt.Sprintf("%s.split[%d]", colSrc, subIdx)
		}
		if strings.HasSuffix(basePath, ".toChars()") {
			charBase := strings.TrimSpace(basePath[:len(basePath)-len(".toChars()")])
			colExpr, colSrc := spidxZeroJSONColumnExpr(charBase, dialect)
			return fmt.Sprintf("SUBSTR(%s, %d, 1)", colExpr, subIdx+1), fmt.Sprintf("%s.toChars[%d]", colSrc, subIdx)
		}
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			origTag := mods.tag
			mods.offset += subIdx
			if mods.hasTake {
				if subIdx >= mods.takeLimit {
					mods.takeLimit = 0
				} else {
					mods.takeLimit = 1
				}
			} else {
				mods.hasTake = true
				mods.takeLimit = 1
			}
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(%s)", subQ), fmt.Sprintf("%s%s[%d]", subSrc, origTag, subIdx)
		}
		subQ, subSrc := spidxSubqueryForPath(basePath)
		if subIdx == 0 {
			return fmt.Sprintf("(%s LIMIT 1)", subQ), subSrc + "[0]"
		}
		return fmt.Sprintf("(%s LIMIT 1 OFFSET %d)", subQ, subIdx), subSrc + fmt.Sprintf("[%d]", subIdx)
	}
	for _, aggSpec := range []struct {
		suffix string
		sqlFn  string
		tag    string
	}{
		{".sum()", "SUM", ".sum"},
		{".avg()", "AVG", ".avg"},
		{".min()", "MIN", ".min"},
		{".max()", "MAX", ".max"},
	} {
		if strings.HasSuffix(p, aggSpec.suffix) {
			basePath := strings.TrimSpace(p[:len(p)-len(aggSpec.suffix)])
			if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
				if strings.Contains(mods.basePath, "Quantity") {
					distinctKw := ""
					if mods.isDistinct {
						distinctKw = "DISTINCT "
					}
					subQ := fmt.Sprintf("SELECT %sq.sp_value FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity'", distinctKw)
					if mods.sortDir != "" {
						subQ += " ORDER BY q.sp_value " + mods.sortDir
					}
					if mods.hasTake {
						subQ += fmt.Sprintf(" LIMIT %d", mods.takeLimit)
					} else if mods.offset > 0 && dialect == "sqlite" {
						subQ += " LIMIT -1"
					}
					if mods.offset > 0 {
						subQ += fmt.Sprintf(" OFFSET %d", mods.offset)
					}
					return fmt.Sprintf("(SELECT %s(sub.sp_value) FROM (%s) sub)", aggSpec.sqlFn, subQ), "spidx_quantity" + mods.tag + aggSpec.tag
				}
				subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
				castType := "DOUBLE PRECISION"
				if dialect == "sqlite" {
					castType = "REAL"
				}
				return fmt.Sprintf("(SELECT %s(CAST(sub.sp_value AS %s)) FROM (%s) sub)", aggSpec.sqlFn, castType, subQ), subSrc + mods.tag + aggSpec.tag
			}
			if strings.Contains(basePath, "Quantity") {
				return fmt.Sprintf("(SELECT %s(q.sp_value) FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity')", aggSpec.sqlFn), "spidx_quantity" + aggSpec.tag
			}
			sp := normalizeFHIRPathToSearchParam(basePath)
			castType := "DOUBLE PRECISION"
			if dialect == "sqlite" {
				castType = "REAL"
			}
			return fmt.Sprintf("(SELECT %s(CAST(t.sp_value AS %s)) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", aggSpec.sqlFn, castType, sp), "spidx_token" + aggSpec.tag
		}
	}
	if strings.HasSuffix(p, ".count()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".count()")])
		if strings.HasSuffix(basePath, ".tail()") && !strings.Contains(basePath, ".skip(") && !strings.Contains(basePath, ".take(") {
			rootPath := strings.TrimSpace(basePath[:len(basePath)-len(".tail()")])
			subQ, subSrc := spidxSubqueryForPath(rootPath)
			if dialect == "sqlite" {
				return fmt.Sprintf("MAX((SELECT COUNT(*) FROM (%s) sub) - 1, 0)", subQ), subSrc + ".tail.count"
			}
			return fmt.Sprintf("GREATEST((SELECT COUNT(*) FROM (%s) sub) - 1, 0)", subQ), subSrc + ".tail.count"
		}
		for _, setSpec := range []struct {
			call   string
			sqlOp  string
			suffix string
		}{
			{".union(", "UNION", ".union.count"},
			{".combine(", "UNION ALL", ".combine.count"},
			{".intersect(", "INTERSECT", ".intersect.count"},
			{".exclude(", "EXCEPT", ".exclude.count"},
		} {
			if sIdx := strings.LastIndex(basePath, setSpec.call); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(setSpec.call):len(basePath)-1], ").") {
				lhsPath := strings.TrimSpace(basePath[:sIdx])
				rhsPath := strings.TrimSpace(basePath[sIdx+len(setSpec.call) : len(basePath)-1])
				lhsSub, lhsSrc := spidxSubqueryForPath(lhsPath)
				rhsSub, _ := spidxSubqueryForPath(rhsPath)
				return fmt.Sprintf("(SELECT COUNT(*) FROM (%s %s %s) u)", lhsSub, setSpec.sqlOp, rhsSub), lhsSrc + setSpec.suffix
			}
		}
		if sIdx := strings.LastIndex(basePath, ".split("); sIdx != -1 && strings.HasSuffix(basePath, ")") && !strings.Contains(basePath[sIdx+len(".split("):len(basePath)-1], ").") {
			rootPath := strings.TrimSpace(basePath[:sIdx])
			rawSep := strings.Trim(strings.TrimSpace(basePath[sIdx+len(".split("):len(basePath)-1]), "'\"")
			escapedSep := strings.ReplaceAll(rawSep, "'", "''")
			colExpr, colSrc := spidxZeroJSONColumnExpr(rootPath, dialect)
			if dialect == "sqlite" {
				sepLen := len(rawSep)
				if sepLen == 0 {
					sepLen = 1
				}
				return fmt.Sprintf("(CASE WHEN %s IS NULL OR %s = '' THEN 0 ELSE CAST((LENGTH(%s) - LENGTH(REPLACE(%s, '%s', ''))) / %d + 1 AS INTEGER) END)", colExpr, colExpr, colExpr, colExpr, escapedSep, sepLen), colSrc + ".split.count"
			}
			return fmt.Sprintf("COALESCE(ARRAY_LENGTH(STRING_TO_ARRAY(%s, '%s'), 1), 0)", colExpr, escapedSep), colSrc + ".split.count"
		}
		mods := parseSpidxCollectionModifiers(basePath)
		if _, _, okRef := parseReferenceCollectionPath(mods.basePath); okRef || mods.hasSkip || mods.hasTake || mods.isTail || isSetOpFHIRPath(mods.basePath) || len(mods.elemTransforms) > 0 {
			subQ, subSrc := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("(SELECT COUNT(*) FROM (%s) sub)", subQ), subSrc + mods.tag + ".count"
		}
		basePath = mods.basePath
		if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(basePath); okSys {
			escapedSys := strings.ReplaceAll(sysVal, "'", "''")
			return fmt.Sprintf("(SELECT COUNT(*) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", spSys, escapedSys), "spidx_token.count"
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		isStringParam := strings.HasPrefix(basePath, "name") || basePath == "given" || basePath == "family" || strings.HasPrefix(basePath, "address") || strings.HasPrefix(basePath, "telecom")
		if mods.isDistinct {
			if isStringParam {
				return fmt.Sprintf("(SELECT COUNT(DISTINCT s.sp_value) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string.distinct.count"
			}
			return fmt.Sprintf("(SELECT COUNT(DISTINCT t.sp_value) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token.distinct.count"
		}
		if isStringParam {
			return fmt.Sprintf("(SELECT COUNT(*) FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp), "spidx_string.count"
		}
		return fmt.Sprintf("(SELECT COUNT(*) FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp), "spidx_token.count"
	}
	if strings.HasSuffix(p, ".exists()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.exists"
	}
	if strings.HasSuffix(p, ".empty()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.empty"
	}
	if strings.HasSuffix(p, ".anyTrue()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.anyTrue"
	}
	if strings.HasSuffix(p, ".allTrue()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.allTrue"
	}
	if strings.HasSuffix(p, ".anyFalse()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.anyFalse"
	}
	if strings.HasSuffix(p, ".allFalse()") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.allFalse"
	}
	if _, _, ok := parseCollectionCriteriaCall(p, ".all("); ok {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.all"
	}
	if _, _, ok := parseCollectionCriteriaCall(p, ".exists("); ok {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.exists"
	}
	if strings.HasSuffix(p, ".sort()") || strings.HasSuffix(p, ".sortDesc()") || strings.HasSuffix(p, ".distinct()") || strings.HasSuffix(p, ".tail()") || (strings.Contains(p, ".skip(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".take(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".union(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".combine(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".intersect(") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".exclude(") && strings.HasSuffix(p, ")")) || isTrailingElemWherePath(p) {
		return spidxZeroJSONCollectionColumnExpr(p, dialect)
	}
	if (strings.Contains(p, ".startsWith(") || strings.Contains(p, ".endsWith(") || strings.Contains(p, ".contains(") || strings.Contains(p, ".matches(") || strings.Contains(p, ".matchesFull(")) && strings.HasSuffix(p, ")") {
		return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx.predicate"
	}
	if extURL, extTail, ok := parseExtensionFilterPath(p); ok {
		if extTail == ".exists()" || extTail == ".empty()" {
			return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx_token[extension]"
		}
		escapedURL := strings.ReplaceAll(extURL, "'", "''")
		return fmt.Sprintf("(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s' LIMIT 1)", escapedURL), "spidx_token[extension]"
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(p); okSys {
		if sysTail == ".exists()" || sysTail == ".empty()" {
			return spidxZeroJSONWhereExprForDialect(p, dialect), "spidx_token[" + spSys + "]"
		}
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		return fmt.Sprintf("(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s' LIMIT 1)", spSys, escapedSys), "spidx_token[" + spSys + "]"
	}
	if strings.HasSuffix(p, ".lower()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".lower()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("LOWER(%s)", colExpr), colSrc + ".lower"
	}
	if strings.HasSuffix(p, ".upper()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".upper()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("UPPER(%s)", colExpr), colSrc + ".upper"
	}
	if strings.HasSuffix(p, ".length()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".length()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("LENGTH(%s)", colExpr), colSrc + ".length"
	}
	if strings.HasSuffix(p, ".toBoolean()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toBoolean()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("(LOWER(CAST(%s AS TEXT)) IN ('true', '1'))", colExpr), colSrc + ".toBoolean"
		}
		return fmt.Sprintf("CAST(%s AS BOOLEAN)", colExpr), colSrc + ".toBoolean"
	}
	for _, convSpec := range []struct {
		suffix string
		tag    string
	}{
		{".convertsToBoolean()", ".convertsToBoolean"},
		{".convertsToInteger()", ".convertsToInteger"},
		{".convertsToDecimal()", ".convertsToDecimal"},
		{".convertsToString()", ".convertsToString"},
		{".convertsToDate()", ".convertsToDate"},
		{".convertsToDateTime()", ".convertsToDateTime"},
		{".convertsToTime()", ".convertsToTime"},
	} {
		if strings.HasSuffix(p, convSpec.suffix) {
			basePath := strings.TrimSpace(p[:len(p)-len(convSpec.suffix)])
			colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
			return fmt.Sprintf("(%s IS NOT NULL)", colExpr), colSrc + convSpec.tag
		}
	}
	if strings.HasSuffix(p, ".toInteger()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toInteger()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(%s AS INTEGER)", colExpr), colSrc + ".toInteger"
		}
		return fmt.Sprintf("CAST(%s AS BIGINT)", colExpr), colSrc + ".toInteger"
	}
	if strings.HasSuffix(p, ".toDecimal()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toDecimal()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(%s AS REAL)", colExpr), colSrc + ".toDecimal"
		}
		return fmt.Sprintf("CAST(%s AS DOUBLE PRECISION)", colExpr), colSrc + ".toDecimal"
	}
	if idx := strings.LastIndex(p, ".convertsToQuantity("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".convertsToQuantity(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		if basePath == "valueQuantity" || basePath == "component.valueQuantity" {
			basePath += ".value"
		}
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("(%s IS NOT NULL)", colExpr), colSrc + ".convertsToQuantity"
	}
	if idx := strings.LastIndex(p, ".toQuantity("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".toQuantity(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		if basePath == "valueQuantity" || basePath == "component.valueQuantity" {
			basePath += ".value"
		}
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(%s AS REAL)", colExpr), colSrc + ".toQuantity"
		}
		return fmt.Sprintf("CAST(%s AS DOUBLE PRECISION)", colExpr), colSrc + ".toQuantity"
	}
	if strings.HasSuffix(p, ".toString()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".toString()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("CAST(%s AS TEXT)", colExpr), colSrc + ".toString"
	}
	if idx := strings.LastIndex(p, ".encode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".encode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".encode("):len(p)-1]), "'\""))
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if fmtArg == "hex" {
			if dialect == "sqlite" {
				return fmt.Sprintf("HEX(%s)", colExpr), colSrc + ".encode(hex)"
			}
			return fmt.Sprintf("ENCODE(CAST(%s AS BYTEA), 'hex')", colExpr), colSrc + ".encode(hex)"
		}
		if dialect == "sqlite" {
			return fmt.Sprintf("HEX(%s)", colExpr), colSrc + ".encode(base64)"
		}
		return fmt.Sprintf("ENCODE(CAST(%s AS BYTEA), 'base64')", colExpr), colSrc + ".encode(base64)"
	}
	if idx := strings.LastIndex(p, ".decode("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".decode(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".decode("):len(p)-1]), "'\""))
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if fmtArg == "hex" {
			if dialect == "sqlite" {
				return fmt.Sprintf("CAST(UNHEX(%s) AS TEXT)", colExpr), colSrc + ".decode(hex)"
			}
			return fmt.Sprintf("CONVERT_FROM(DECODE(%s, 'hex'), 'UTF8')", colExpr), colSrc + ".decode(hex)"
		}
		if dialect == "sqlite" {
			return fmt.Sprintf("CAST(UNHEX(%s) AS TEXT)", colExpr), colSrc + ".decode(base64)"
		}
		return fmt.Sprintf("CONVERT_FROM(DECODE(%s, 'base64'), 'UTF8')", colExpr), colSrc + ".decode(base64)"
	}
	if strings.HasSuffix(p, ".precision()") {
		basePath := strings.TrimSpace(p[:len(p)-len(".precision()")])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("LENGTH(CAST(%s AS TEXT))", colExpr), colSrc + ".precision"
		}
		return fmt.Sprintf("CHAR_LENGTH(CAST(%s AS TEXT))", colExpr), colSrc + ".precision"
	}
	if idx := strings.LastIndex(p, ".escape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".escape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".escape("):len(p)-1]), "'\""))
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if fmtArg == "json" {
			return fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\', '\\\\\\\\'), '\"', '\\\\\"')", colExpr), colSrc + ".escape(json)"
		}
		return fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&', '&amp;'), '<', '&lt;'), '>', '&gt;')", colExpr), colSrc + ".escape(html)"
	}
	if idx := strings.LastIndex(p, ".unescape("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".unescape(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		fmtArg := strings.ToLower(strings.Trim(strings.TrimSpace(p[idx+len(".unescape("):len(p)-1]), "'\""))
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if fmtArg == "json" {
			return fmt.Sprintf("REPLACE(REPLACE(%s, '\\\\\"', '\"'), '\\\\\\\\', '\\\\')", colExpr), colSrc + ".unescape(json)"
		}
		return fmt.Sprintf("REPLACE(REPLACE(REPLACE(%s, '&gt;', '>'), '&lt;', '<'), '&amp;', '&')", colExpr), colSrc + ".unescape(html)"
	}
	if idx := strings.LastIndex(p, ".comparable("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".comparable(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		return fmt.Sprintf("(%s IS NOT NULL)", colExpr), colSrc + ".comparable"
	}
	if idx := strings.LastIndex(p, ".indexOf("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".indexOf(")-1) == len(p)-1 {
		basePath := strings.TrimSpace(p[:idx])
		rawSub := strings.Trim(strings.TrimSpace(p[idx+len(".indexOf("):len(p)-1]), "'\"")
		escapedSub := strings.ReplaceAll(rawSub, "'", "''")
		colExpr, colSrc := spidxZeroJSONColumnExpr(basePath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("(INSTR(%s, '%s') - 1)", colExpr, escapedSub), colSrc + ".indexOf"
		}
		return fmt.Sprintf("(STRPOS(%s, '%s') - 1)", colExpr, escapedSub), colSrc + ".indexOf"
	}
	if strings.HasSuffix(p, ".not()") || (strings.HasPrefix(p, "not(") && strings.HasSuffix(p, ")")) {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.not"
		}
	}
	if len(splitTopLevelBooleanWord(p, "implies")) == 2 || len(splitTopLevelBooleanWord(p, "xor")) == 2 || len(splitTopLevelBooleanWord(p, "or")) > 1 || len(splitTopLevelBooleanWord(p, "and")) > 1 {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.boolean"
		}
	}
	if _, _, okIn := parseTopLevelInOp(p); okIn {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.in"
		}
	}
	if _, _, okContains := parseTopLevelContainsOp(p); okContains {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.contains"
		}
	}
	if _, opComp, _, okComp := parseViewWhereComparison(p); okComp {
		if wExpr := spidxZeroJSONWhereExprForDialect(p, dialect); wExpr != "" {
			return wExpr, "spidx.comparison(" + opComp + ")"
		}
	}
	switch p {
	case "id", "getResourceKey()":
		return "r.res_id", "fhir_resource.res_id"
	case "subject.getReferenceKey('Patient')", "subject.getReferenceKey()", "patient.getReferenceKey('Patient')", "patient.getReferenceKey()":
		return "(SELECT ref.target_id FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name IN ('patient', 'subject') LIMIT 1)", "spidx_reference"
	case "encounter.getReferenceKey('Encounter')", "encounter.getReferenceKey()":
		return "(SELECT ref.target_id FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = 'encounter' LIMIT 1)", "spidx_reference"
	case "code.coding.code.first()", "code.coding.code", "code.coding.first().code":
		return "(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = 'code' LIMIT 1)", "spidx_token"
	case "code.coding.system.first()", "code.coding.system", "code.coding.first().system":
		return "(SELECT t.sp_system FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = 'code' LIMIT 1)", "spidx_token"
	case "valueQuantity.value", "component.valueQuantity.value":
		return "(SELECT q.sp_value FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' LIMIT 1)", "spidx_quantity"
	case "valueQuantity.code", "component.valueQuantity.code":
		ordCol := "q.ctid ASC"
		if dialect == "sqlite" {
			ordCol = "q.rowid ASC"
		}
		return fmt.Sprintf("(SELECT q.sp_code FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' ORDER BY %s LIMIT 1)", ordCol), "spidx_quantity"
	case "valueQuantity.unit", "component.valueQuantity.unit":
		ordCol := "q.ctid DESC"
		if dialect == "sqlite" {
			ordCol = "q.rowid DESC"
		}
		return fmt.Sprintf("(SELECT q.sp_code FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' ORDER BY %s LIMIT 1)", ordCol), "spidx_quantity"
	case "valueCodeableConcept.coding.code.first()", "valueCodeableConcept.coding.code":
		return "(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = 'value-concept' LIMIT 1)", "spidx_token"
	case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn":
		sp := "date"
		switch p {
		case "birthDate":
			sp = "birthdate"
		case "onsetDateTime":
			sp = "onset-date"
		case "authoredOn":
			sp = "authoredon"
		}
		return fmt.Sprintf("(SELECT d.sp_low FROM spidx_date d WHERE d.tenant_id = r.tenant_id AND d.res_type = r.res_type AND d.res_id = r.res_id AND d.sp_name = '%s' LIMIT 1)", sp), "spidx_date"
	case "name.family.first()", "name.family", "family":
		return "(SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'family' LIMIT 1)", "spidx_string"
	case "name.given.first()", "name.given", "given":
		return "(SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'given' LIMIT 1)", "spidx_string"
	case "gender", "status", "active", "clinicalStatus.coding.code.first()", "verificationStatus.coding.code.first()":
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("(SELECT t.sp_value FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' LIMIT 1)", sp), "spidx_token"
	default:
		if _, _, okRef := parseReferenceCollectionPath(p); okRef {
			subQ, subSrc := spidxSubqueryForPath(p)
			return fmt.Sprintf("(%s LIMIT 1)", subQ), subSrc
		}
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("(SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' LIMIT 1)", sp), "spidx_string"
	}
}

func spidxZeroJSONWhereExprForDialect(fhirPath, dialect string) string {
	p := normalizePolymorphicFHIRPath(stripOuterParens(strings.TrimSpace(fhirPath)))
	if p == "" {
		return ""
	}
	if strings.HasPrefix(p, "not(") && strings.HasSuffix(p, ")") {
		inner := strings.TrimSpace(p[4 : len(p)-1])
		if sub := spidxZeroJSONWhereExprForDialect(inner, dialect); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if strings.HasSuffix(p, ".not()") {
		inner := strings.TrimSpace(p[:len(p)-len(".not()")])
		if sub := spidxZeroJSONWhereExprForDialect(inner, dialect); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if impParts := splitTopLevelBooleanWord(p, "implies"); len(impParts) == 2 {
		lhsSub := spidxZeroJSONWhereExprForDialect(impParts[0], dialect)
		rhsSub := spidxZeroJSONWhereExprForDialect(impParts[1], dialect)
		if lhsSub != "" && rhsSub != "" {
			return fmt.Sprintf("(NOT (%s) OR (%s))", lhsSub, rhsSub)
		}
	}
	if orParts := splitTopLevelBooleanWord(p, "or"); len(orParts) > 1 {
		var compiled []string
		for _, part := range orParts {
			if sub := spidxZeroJSONWhereExprForDialect(part, dialect); sub != "" {
				compiled = append(compiled, sub)
			}
		}
		if len(compiled) > 0 {
			return "(" + strings.Join(compiled, " OR ") + ")"
		}
	}
	if xorParts := splitTopLevelBooleanWord(p, "xor"); len(xorParts) == 2 {
		lhsSub := spidxZeroJSONWhereExprForDialect(xorParts[0], dialect)
		rhsSub := spidxZeroJSONWhereExprForDialect(xorParts[1], dialect)
		if lhsSub != "" && rhsSub != "" {
			return fmt.Sprintf("((%s) <> (%s))", lhsSub, rhsSub)
		}
	}
	if andParts := splitTopLevelBooleanWord(p, "and"); len(andParts) > 1 {
		var compiled []string
		for _, part := range andParts {
			if sub := spidxZeroJSONWhereExprForDialect(part, dialect); sub != "" {
				compiled = append(compiled, sub)
			}
		}
		if len(compiled) > 0 {
			return strings.Join(compiled, " AND ")
		}
	}
	if inLHS, inVals, okIn := parseTopLevelInOp(p); okIn {
		colExpr, _ := spidxZeroJSONColumnExpr(inLHS, dialect)
		quotedVals := make([]string, 0, len(inVals))
		for _, v := range inVals {
			quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
		}
		return fmt.Sprintf("%s IN (%s)", colExpr, strings.Join(quotedVals, ", "))
	}
	if contRHS, contVals, okContains := parseTopLevelContainsOp(p); okContains {
		colExpr, _ := spidxZeroJSONColumnExpr(contRHS, dialect)
		quotedVals := make([]string, 0, len(contVals))
		for _, v := range contVals {
			quotedVals = append(quotedVals, fmt.Sprintf("'%s'", strings.ReplaceAll(v, "'", "''")))
		}
		return fmt.Sprintf("%s IN (%s)", colExpr, strings.Join(quotedVals, ", "))
	}
	if isRootSplitCharsBooleanExpr(p) {
		if expr, _, ok := tryCompileRootSplitCharsScalarExpr(p, dialect, false); ok {
			return expr
		}
	}

	if strings.HasSuffix(p, ".isDistinct()") {
		expr, _ := spidxZeroJSONColumnExpr(p, dialect)
		return expr
	}
	if (strings.Contains(p, ".subsetOf(") || strings.Contains(p, ".supersetOf(")) && strings.HasSuffix(p, ")") {
		expr, _ := spidxZeroJSONColumnExpr(p, dialect)
		return expr
	}
	if strings.HasSuffix(p, ".anyTrue()") || strings.HasSuffix(p, ".allTrue()") || strings.HasSuffix(p, ".anyFalse()") || strings.HasSuffix(p, ".allFalse()") {
		fn := ""
		switch {
		case strings.HasSuffix(p, ".anyTrue()"):
			fn = "anyTrue"
		case strings.HasSuffix(p, ".allTrue()"):
			fn = "allTrue"
		case strings.HasSuffix(p, ".anyFalse()"):
			fn = "anyFalse"
		case strings.HasSuffix(p, ".allFalse()"):
			fn = "allFalse"
		}
		basePath := strings.TrimSpace(p[:len(p)-len("."+fn+"()")])
		if selBase, selCrit, ok := parseCollectionCriteriaCall(basePath, ".select("); ok {
			switch fn {
			case "anyTrue":
				return spidxZeroJSONWhereExprForDialect(fmt.Sprintf("%s.exists(%s)", selBase, selCrit), dialect)
			case "allTrue":
				return spidxZeroJSONWhereExprForDialect(fmt.Sprintf("%s.all(%s)", selBase, selCrit), dialect)
			case "anyFalse":
				if sub := spidxZeroJSONWhereExprForDialect(fmt.Sprintf("%s.all(%s)", selBase, selCrit), dialect); sub != "" {
					return "NOT (" + sub + ")"
				}
			case "allFalse":
				if sub := spidxZeroJSONWhereExprForDialect(fmt.Sprintf("%s.exists(%s)", selBase, selCrit), dialect); sub != "" {
					return "NOT (" + sub + ")"
				}
			}
		}
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			switch fn {
			case "anyTrue":
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value = 'true')", subQ)
			case "allTrue":
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value = 'false')", subQ)
			case "anyFalse":
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value = 'false')", subQ)
			case "allFalse":
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value = 'true')", subQ)
			}
		}
		sp := normalizeFHIRPathToSearchParam(basePath)
		switch fn {
		case "anyTrue":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'true')", sp)
		case "allTrue":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'false')", sp)
		case "anyFalse":
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'false')", sp)
		case "allFalse":
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'true')", sp)
		}
	}
	if basePath, criteria, ok := parseCollectionCriteriaCall(p, ".all("); ok {
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			if strings.HasSuffix(criteria, ".exists()") {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value IS NULL OR sub.sp_value = '')", subQ)
			}
			if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
				negOp := negateComparisonOp(cOp)
				if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
					lenFn := "CHAR_LENGTH"
					if dialect == "sqlite" {
						lenFn = "LENGTH"
					}
					trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
					return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE %s(sub.sp_value) %s %s)", subQ, lenFn, negOp, trimmedRHS)
				}
				if mods.isNumericElemTransform() && !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(strings.TrimSpace(cRHS), 64); err == nil {
						return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value %s %s)", subQ, negOp, strings.TrimSpace(cRHS))
					}
				}
				escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value %s '%s')", subQ, negOp, escapedVal)
			}
		}
		if strings.HasSuffix(criteria, ".exists()") {
			subField := strings.TrimSpace(criteria[:len(criteria)-len(".exists()")])
			fullPath := basePath
			if subField != "" && subField != "$this" {
				fullPath = basePath + "." + subField
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND (s.sp_value IS NULL OR s.sp_value = ''))", sp)
			}
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND (t.sp_value IS NULL OR t.sp_value = ''))", sp)
		}
		if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
			negOp := negateComparisonOp(cOp)
			if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
				subField := strings.TrimSpace(cLHS[:len(cLHS)-len(".length()")])
				fullPath := basePath
				if subField != "" && subField != "$this" {
					fullPath = basePath + "." + subField
				}
				sp := normalizeFHIRPathToSearchParam(fullPath)
				lenFn := "CHAR_LENGTH"
				if dialect == "sqlite" {
					lenFn = "LENGTH"
				}
				trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
				isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
				if isStringParam {
					return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND %s(s.sp_value) %s %s)", sp, lenFn, negOp, trimmedRHS)
				}
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND %s(t.sp_value) %s %s)", sp, lenFn, negOp, trimmedRHS)
			}
			fullPath := basePath
			if cLHS != "" && cLHS != "$this" {
				fullPath = basePath + "." + cLHS
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value %s '%s')", sp, negOp, escapedVal)
			}
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value %s '%s')", sp, negOp, escapedVal)
		}
		if strings.Contains(criteria, "$this") {
			mods := parseSpidxCollectionModifiers(basePath)
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			if pred, okPred := buildElemWherePredicateSQL(criteria, "sub.sp_value", dialect, mods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM (%s) sub WHERE NOT (%s))", subQ, pred)
			}
		}
	}
	if extURL, extTail, ok := parseExtensionFilterPath(p); ok {
		escapedURL := strings.ReplaceAll(extURL, "'", "''")
		if extTail == ".exists()" || extTail == "" {
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s')", escapedURL)
		}
		if extTail == ".empty()" {
			return fmt.Sprintf("NOT (EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s'))", escapedURL)
		}
	}
	if spSys, sysVal, sysTail, okSys := parseSystemFilteredTokenPath(p); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if sysTail == ".exists()" || sysTail == "" {
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s')", spSys, escapedSys)
		}
		if sysTail == ".empty()" {
			return fmt.Sprintf("NOT (EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s'))", spSys, escapedSys)
		}
	}
	if strings.HasSuffix(p, ".toBoolean()") || strings.HasSuffix(p, ".hasValue()") || (strings.Contains(p, ".convertsTo") && strings.HasSuffix(p, ")")) || (strings.Contains(p, ".comparable(") && strings.HasSuffix(p, ")")) {
		colExpr, _ := spidxZeroJSONColumnExpr(p, dialect)
		return colExpr
	}
	if strings.HasSuffix(p, ".exists()") {
		fieldPath := strings.TrimSpace(p[:len(p)-len(".exists()")])
		if strings.HasSuffix(fieldPath, ".tail()") && !strings.Contains(fieldPath[:len(fieldPath)-len(".tail()")], "(") {
			rootPath := strings.TrimSpace(fieldPath[:len(fieldPath)-len(".tail()")])
			subQ, _ := spidxSubqueryForPath(rootPath)
			return fmt.Sprintf("EXISTS (%s LIMIT 1 OFFSET 1)", subQ)
		}
		if mods := parseSpidxCollectionModifiers(fieldPath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			return fmt.Sprintf("EXISTS (%s)", subQ)
		}
		switch fieldPath {
		case "valueQuantity", "valueQuantity.value":
			return "EXISTS (SELECT 1 FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity')"
		case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
			sp := "date"
			switch fieldPath {
			case "birthDate":
				sp = "birthdate"
			case "onsetDateTime":
				sp = "onset-date"
			case "authoredOn":
				sp = "authoredon"
			}
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_date d WHERE d.tenant_id = r.tenant_id AND d.res_type = r.res_type AND d.res_id = r.res_id AND d.sp_name = '%s')", sp)
		case "subject", "patient":
			return "EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name IN ('patient', 'subject'))"
		case "encounter", "context":
			return "EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = 'encounter')"
		case "name", "name.family", "family", "name.given", "given", "address":
			sp := normalizeFHIRPathToSearchParam(fieldPath)
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s')", sp)
		default:
			if spRef, refTail, okRef := parseReferenceCollectionPath(fieldPath); okRef {
				if targetType, rest, okRefKey := parseForEachGetReferenceKey(strings.TrimPrefix(refTail, ".")); okRefKey && rest == "" && targetType != "" {
					escapedType := strings.ReplaceAll(targetType, "'", "''")
					return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s' AND ref.target_type = '%s')", spRef, escapedType)
				}
				return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_reference ref WHERE ref.tenant_id = r.tenant_id AND ref.res_type = r.res_type AND ref.res_id = r.res_id AND ref.sp_name = '%s')", spRef)
			}
			sp := normalizeFHIRPathToSearchParam(fieldPath)
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s')", sp)
		}
	}
	if strings.HasSuffix(p, ".empty()") {
		fieldPath := strings.TrimSpace(p[:len(p)-len(".empty()")])
		if sub := spidxZeroJSONWhereExprForDialect(fieldPath+".exists()", dialect); sub != "" {
			return "NOT (" + sub + ")"
		}
	}
	if idx := strings.LastIndex(p, ".matchesFull("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".matchesFull(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".matchesFull("):len(p)-1]), "'\"")
		rawArg = strings.TrimPrefix(strings.TrimSuffix(rawArg, "$"), "^")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("%s REGEXP '^%s$'", colExpr, escapedArg)
		}
		return fmt.Sprintf("%s ~ '^%s$'", colExpr, escapedArg)
	}
	if idx := strings.LastIndex(p, ".matches("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".matches(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".matches("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
		if dialect == "sqlite" {
			return fmt.Sprintf("%s REGEXP '%s'", colExpr, escapedArg)
		}
		return fmt.Sprintf("%s ~ '%s'", colExpr, escapedArg)
	}
	if idx := strings.LastIndex(p, ".startsWith("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".startsWith(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".startsWith("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
			return fmt.Sprintf("%s LIKE '%s%%'", colExpr, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value LIKE '%s%%')", sp, escapedArg)
	}
	if idx := strings.LastIndex(p, ".contains("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".contains(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".contains("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
			return fmt.Sprintf("%s LIKE '%%%s%%'", colExpr, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value LIKE '%%%s%%')", sp, escapedArg)
	}
	if idx := strings.LastIndex(p, ".endsWith("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".endsWith(")-1) == len(p)-1 {
		fieldPath := strings.TrimSpace(p[:idx])
		rawArg := strings.Trim(strings.TrimSpace(p[idx+len(".endsWith("):len(p)-1]), "'\"")
		escapedArg := strings.ReplaceAll(rawArg, "'", "''")
		if isComputedStringFHIRPath(fieldPath) {
			colExpr, _ := spidxZeroJSONColumnExpr(fieldPath, dialect)
			return fmt.Sprintf("%s LIKE '%%%s'", colExpr, escapedArg)
		}
		sp := normalizeFHIRPathToSearchParam(fieldPath)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value LIKE '%%%s')", sp, escapedArg)
	}
	if strings.HasPrefix(p, "code.coding.exists(") && strings.HasSuffix(p, ")") {
		inner := strings.TrimSpace(p[len("code.coding.exists(") : len(p)-1])
		if idx := strings.Index(inner, "code"); idx != -1 {
			if q1 := strings.IndexByte(inner[idx:], '\''); q1 != -1 {
				rest := inner[idx+q1+1:]
				if q2 := strings.IndexByte(rest, '\''); q2 != -1 {
					codeVal := strings.ReplaceAll(rest[:q2], "'", "''")
					return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = 'code' AND t.sp_value = '%s')", codeVal)
				}
			}
		}
	}
	if basePath, criteria, ok := parseCollectionCriteriaCall(p, ".exists("); ok {
		if mods := parseSpidxCollectionModifiers(basePath); mods.hasAnyMods() || isSetOpFHIRPath(mods.basePath) {
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			if strings.HasSuffix(criteria, ".exists()") {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value IS NOT NULL AND sub.sp_value <> '')", subQ)
			}
			if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
				sqlOp := cOp
				if sqlOp == "!=" {
					sqlOp = "<>"
				}
				if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
					lenFn := "CHAR_LENGTH"
					if dialect == "sqlite" {
						lenFn = "LENGTH"
					}
					trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
					return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s(sub.sp_value) %s %s)", subQ, lenFn, sqlOp, trimmedRHS)
				}
				if mods.isNumericElemTransform() && !strings.HasPrefix(strings.TrimSpace(cRHS), "'") {
					if _, err := strconv.ParseFloat(strings.TrimSpace(cRHS), 64); err == nil {
						return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value %s %s)", subQ, sqlOp, strings.TrimSpace(cRHS))
					}
				}
				escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE sub.sp_value %s '%s')", subQ, sqlOp, escapedVal)
			}
		}
		if cLHS, cOp, cRHS, okComp := parseViewWhereComparison(criteria); okComp && cOp != "~" && cOp != "!~" && (!strings.Contains(cLHS, "$this") || cLHS == "$this" || cLHS == "$this.length()") {
			sqlOp := cOp
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			if cLHS == "$this.length()" || strings.HasSuffix(cLHS, ".length()") {
				subField := strings.TrimSpace(cLHS[:len(cLHS)-len(".length()")])
				fullPath := basePath
				if subField != "" && subField != "$this" {
					fullPath = basePath + "." + subField
				}
				sp := normalizeFHIRPathToSearchParam(fullPath)
				lenFn := "CHAR_LENGTH"
				if dialect == "sqlite" {
					lenFn = "LENGTH"
				}
				trimmedRHS := strings.Trim(strings.TrimSpace(cRHS), "'\"")
				isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
				if isStringParam {
					return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND %s(s.sp_value) %s %s)", sp, lenFn, sqlOp, trimmedRHS)
				}
				return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND %s(t.sp_value) %s %s)", sp, lenFn, sqlOp, trimmedRHS)
			}
			fullPath := basePath
			if cLHS != "" && cLHS != "$this" {
				fullPath = basePath + "." + cLHS
			}
			sp := normalizeFHIRPathToSearchParam(fullPath)
			escapedVal := strings.ReplaceAll(strings.Trim(strings.TrimSpace(cRHS), "'\""), "'", "''")
			isStringParam := strings.HasPrefix(fullPath, "name") || fullPath == "given" || fullPath == "family" || strings.HasPrefix(fullPath, "address") || strings.HasPrefix(fullPath, "telecom")
			if isStringParam {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = '%s' AND s.sp_value %s '%s')", sp, sqlOp, escapedVal)
			}
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value %s '%s')", sp, sqlOp, escapedVal)
		}
		if strings.Contains(criteria, "$this") {
			mods := parseSpidxCollectionModifiers(basePath)
			subQ, _ := buildModifiedSpidxSubquery(mods, dialect)
			if pred, okPred := buildElemWherePredicateSQL(criteria, "sub.sp_value", dialect, mods.isNumericElemTransform()); okPred {
				return fmt.Sprintf("EXISTS (SELECT 1 FROM (%s) sub WHERE %s)", subQ, pred)
			}
		}
	}
	if p == "active" || p == "deceasedBoolean" {
		sp := normalizeFHIRPathToSearchParam(p)
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = 'true')", sp)
	}
	lhs, op, rhs, ok := parseViewWhereComparison(p)
	if !ok {
		return ""
	}
	trimmedRHS := strings.Trim(strings.TrimSpace(rhs), "'\"")
	escapedRHS := strings.ReplaceAll(trimmedRHS, "'", "''")
	if op == "~" || op == "!~" {
		lhsExpr, _ := spidxZeroJSONColumnExpr(lhs, dialect)
		cmpOp := "="
		if op == "!~" {
			cmpOp = "<>"
		}
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			return fmt.Sprintf("ROUND(%s, 4) %s ROUND(%s, 4)", lhsExpr, cmpOp, trimmedRHS)
		}
		return fmt.Sprintf("LOWER(TRIM(%s)) %s LOWER(TRIM('%s'))", lhsExpr, cmpOp, escapedRHS)
	}
	if extURL, _, okExt := parseExtensionFilterPath(lhs); okExt {
		escapedURL := strings.ReplaceAll(extURL, "'", "''")
		if op == "!=" || op == "<>" {
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s' AND t.sp_value = '%s')", escapedURL, escapedRHS)
		}
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_system = '%s' AND t.sp_value = '%s')", escapedURL, escapedRHS)
	}
	if spSys, sysVal, _, okSys := parseSystemFilteredTokenPath(lhs); okSys {
		escapedSys := strings.ReplaceAll(sysVal, "'", "''")
		if op == "!=" || op == "<>" {
			return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s' AND t.sp_value = '%s')", spSys, escapedSys, escapedRHS)
		}
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_system = '%s' AND t.sp_value = '%s')", spSys, escapedSys, escapedRHS)
	}
	_, _, _, isArithLHS := splitTopLevelArithmeticOp(lhs)

	if !strings.HasPrefix(strings.TrimSpace(rhs), "'") && (isArithLHS || strings.HasSuffix(lhs, ".count()") || strings.HasSuffix(lhs, ".sum()") || strings.HasSuffix(lhs, ".avg()") || strings.HasSuffix(lhs, ".min()") || strings.HasSuffix(lhs, ".max()") || strings.HasSuffix(lhs, ".length()") || strings.HasSuffix(lhs, ".precision()") || strings.HasSuffix(lhs, ".toInteger()") || strings.HasSuffix(lhs, ".toDecimal()") || strings.Contains(lhs, ".toQuantity(") || strings.Contains(lhs, ".indexOf(") || strings.HasSuffix(lhs, ".abs()") || strings.HasSuffix(lhs, ".ceiling()") || strings.HasSuffix(lhs, ".floor()") || strings.Contains(lhs, ".round(") || strings.HasSuffix(lhs, ".sqrt()") || strings.HasSuffix(lhs, ".exp()") || strings.HasSuffix(lhs, ".ln()") || strings.Contains(lhs, ".log(") || strings.Contains(lhs, ".power(") || strings.HasSuffix(lhs, ".truncate()") || strings.Contains(lhs, ".aggregate(") || strings.Contains(lhs, ".select(") || strings.Contains(lhs, ".lowBoundary(") || strings.Contains(lhs, ".highBoundary(")) {
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			lhsExpr, _ := spidxZeroJSONColumnExpr(lhs, dialect)
			sqlOp := op
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			return fmt.Sprintf("%s %s %s", lhsExpr, sqlOp, trimmedRHS)
		}
	}
	_, _, hasSubLHS := parseTrailingSubscriptIndex(lhs)
	if hasSubLHS || len(splitTopLevelConcatOp(lhs)) > 1 || strings.HasPrefix(strings.ToLower(lhs), "coalesce(") || strings.HasPrefix(strings.ToLower(lhs), "iif(") || strings.Contains(lhs, ".join(") || strings.HasSuffix(lhs, ".last()") || strings.HasSuffix(lhs, ".single()") || strings.Contains(lhs, ".sort(") || strings.Contains(lhs, ".sortDesc(") || strings.Contains(lhs, ".distinct()") || strings.Contains(lhs, ".skip(") || strings.Contains(lhs, ".take(") || strings.Contains(lhs, ".tail()") || strings.Contains(lhs, ".split(") || strings.Contains(lhs, ".toChars()") || strings.Contains(lhs, ".aggregate(") || strings.Contains(lhs, ".union(") || strings.Contains(lhs, ".combine(") || strings.Contains(lhs, ".intersect(") || strings.Contains(lhs, ".exclude(") || strings.Contains(lhs, ".lower(") || strings.Contains(lhs, ".upper(") || strings.Contains(lhs, ".trim(") || strings.HasSuffix(lhs, ".toString()") || strings.Contains(lhs, ".replace(") || strings.Contains(lhs, ".replaceMatches(") || strings.Contains(lhs, ".substring(") || strings.Contains(lhs, ".encode(") || strings.Contains(lhs, ".decode(") || strings.Contains(lhs, ".escape(") || strings.Contains(lhs, ".unescape(") || strings.Contains(lhs, ".where(") || strings.Contains(lhs, ".select(") {
		lhsExpr, _ := spidxZeroJSONColumnExpr(lhs, dialect)
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("%s %s '%s'", lhsExpr, sqlOp, escapedRHS)
	}
	if strings.HasSuffix(lhs, ".toDate()") || strings.HasSuffix(lhs, ".toDateTime()") || strings.HasSuffix(lhs, ".toTime()") || strings.Contains(lhs, ".lowBoundary(") || strings.Contains(lhs, ".highBoundary(") || strings.EqualFold(trimmedRHS, "today()") || strings.EqualFold(trimmedRHS, "now()") || strings.EqualFold(trimmedRHS, "timeOfDay()") {
		lhsExpr, _ := spidxZeroJSONColumnExpr(lhs, dialect)
		rhsExpr := fmt.Sprintf("'%s'", escapedRHS)
		if strings.EqualFold(trimmedRHS, "today()") {
			rhsExpr = "CURRENT_DATE"
		} else if strings.EqualFold(trimmedRHS, "now()") {
			if dialect == "sqlite" {
				rhsExpr = "CURRENT_TIMESTAMP"
			} else {
				rhsExpr = "NOW()"
			}
		} else if strings.EqualFold(trimmedRHS, "timeOfDay()") {
			rhsExpr = "CURRENT_TIME"
		}
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("%s %s %s", lhsExpr, sqlOp, rhsExpr)
	}
	if lhs == "valueQuantity.value" {
		if _, err := strconv.ParseFloat(trimmedRHS, 64); err == nil {
			sqlOp := op
			if sqlOp == "!=" {
				sqlOp = "<>"
			}
			return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' AND q.sp_value %s %s)", sqlOp, trimmedRHS)
		}
	}
	switch lhs {
	case "effectiveDateTime", "effectivePeriod.start", "onsetDateTime", "birthDate", "authoredOn", "issued":
		sp := "date"
		switch lhs {
		case "birthDate":
			sp = "birthdate"
		case "onsetDateTime":
			sp = "onset-date"
		case "authoredOn":
			sp = "authoredon"
		}
		sqlOp := op
		if sqlOp == "!=" {
			sqlOp = "<>"
		}
		return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_date d WHERE d.tenant_id = r.tenant_id AND d.res_type = r.res_type AND d.res_id = r.res_id AND d.sp_name = '%s' AND d.sp_low %s '%s')", sp, sqlOp, escapedRHS)
	}

	sp := normalizeFHIRPathToSearchParam(lhs)
	if op == "!=" || op == "<>" {
		return fmt.Sprintf("NOT EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = '%s')", sp, escapedRHS)
	}
	return fmt.Sprintf("EXISTS (SELECT 1 FROM spidx_token t WHERE t.tenant_id = r.tenant_id AND t.res_type = r.res_type AND t.res_id = r.res_id AND t.sp_name = '%s' AND t.sp_value = '%s')", sp, escapedRHS)
}

func splitTopLevelBooleanWord(expr, keyword string) []string {
	kw := " " + strings.ToLower(keyword) + " "
	lower := strings.ToLower(expr)
	var out []string
	inQuote := false
	parenDepth := 0
	start := 0
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' && parenDepth > 0 {
			parenDepth--
			continue
		}
		if parenDepth == 0 && i+len(kw) <= len(expr) && lower[i:i+len(kw)] == kw {
			part := strings.TrimSpace(expr[start:i])
			if part != "" {
				out = append(out, part)
			}
			i += len(kw) - 1
			start = i + 1
		}
	}
	if len(out) == 0 {
		return nil
	}
	if tail := strings.TrimSpace(expr[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

func parseViewWhereComparison(expr string) (lhs, op, rhs string, ok bool) {
	if len(splitTopLevelBooleanWord(expr, "or")) > 1 || len(splitTopLevelBooleanWord(expr, "and")) > 1 || len(splitTopLevelBooleanWord(expr, "xor")) > 1 || len(splitTopLevelBooleanWord(expr, "implies")) > 1 || len(splitTopLevelBooleanWord(expr, "in")) > 1 || strings.HasSuffix(strings.TrimSpace(expr), ".not()") {
		return "", "", "", false
	}
	inQuote := false
	parenDepth := 0
	for i := 0; i < len(expr); i++ {
		ch := expr[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' && parenDepth > 0 {
			parenDepth--
			continue
		}
		if parenDepth > 0 {
			continue
		}
		if i+2 <= len(expr) {
			two := expr[i : i+2]
			if two == ">=" || two == "<=" || two == "!=" || two == "<>" || two == "!~" {
				return strings.TrimSpace(expr[:i]), two, strings.TrimSpace(expr[i+2:]), true
			}
		}
		if ch == '=' || ch == '>' || ch == '<' || ch == '~' {
			return strings.TrimSpace(expr[:i]), string(ch), strings.TrimSpace(expr[i+1:]), true
		}
	}
	return "", "", "", false
}

func parseTopLevelInOp(expr string) (lhs string, values []string, ok bool) {
	s := stripOuterParens(strings.TrimSpace(expr))
	parts := splitTopLevelBooleanWord(s, "in")
	if len(parts) != 2 {
		return "", nil, false
	}
	lhs = strings.TrimSpace(parts[0])
	rhs := stripOuterParens(strings.TrimSpace(parts[1]))
	if lhs == "" || rhs == "" {
		return "", nil, false
	}
	inQuote := false
	start := 0
	for i := 0; i < len(rhs); i++ {
		ch := rhs[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && (ch == '|' || ch == ',') {
			tok := strings.Trim(strings.TrimSpace(rhs[start:i]), "'\"")
			if tok != "" {
				values = append(values, tok)
			}
			start = i + 1
		}
	}
	if tail := strings.Trim(strings.TrimSpace(rhs[start:]), "'\""); tail != "" {
		values = append(values, tail)
	}
	if len(values) == 0 {
		return "", nil, false
	}
	return lhs, values, true
}

func parseTopLevelContainsOp(expr string) (rhs string, values []string, ok bool) {
	s := stripOuterParens(strings.TrimSpace(expr))
	parts := splitTopLevelBooleanWord(s, "contains")
	if len(parts) != 2 {
		return "", nil, false
	}
	rawLHS := strings.TrimSpace(parts[0])
	rhs = strings.TrimSpace(parts[1])
	if rawLHS == "" || rhs == "" {
		return "", nil, false
	}
	if !strings.HasPrefix(rawLHS, "(") && !strings.HasPrefix(rawLHS, "'") && !strings.Contains(rawLHS, "|") {
		return "", nil, false
	}
	lhs := stripOuterParens(rawLHS)
	inQuote := false
	start := 0
	for i := 0; i < len(lhs); i++ {
		ch := lhs[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if !inQuote && (ch == '|' || ch == ',') {
			tok := strings.Trim(strings.TrimSpace(lhs[start:i]), "'\"")
			if tok != "" {
				values = append(values, tok)
			}
			start = i + 1
		}
	}
	if tail := strings.Trim(strings.TrimSpace(lhs[start:]), "'\""); tail != "" {
		values = append(values, tail)
	}
	if len(values) == 0 {
		return "", nil, false
	}
	return rhs, values, true
}

func parseTrailingSubscriptIndex(expr string) (basePath string, idx int, ok bool) {
	s := strings.TrimSpace(expr)
	if !strings.HasSuffix(s, "]") {
		return "", 0, false
	}
	openIdx := strings.LastIndexByte(s, '[')
	if openIdx <= 0 {
		return "", 0, false
	}
	basePath = strings.TrimSpace(s[:openIdx])
	idxStr := strings.TrimSpace(s[openIdx+1 : len(s)-1])
	if basePath == "" || idxStr == "" {
		return "", 0, false
	}
	n, err := strconv.Atoi(idxStr)
	if err != nil || n < 0 {
		return "", 0, false
	}
	return basePath, n, true
}

func normalizeFHIRPathToSearchParam(path string) string {
	p := normalizePolymorphicFHIRPath(strings.TrimSpace(path))
	switch {
	case strings.HasPrefix(p, "clinicalStatus"):
		return "clinical-status"
	case strings.HasPrefix(p, "verificationStatus"):
		return "verification-status"
	case strings.HasPrefix(p, "valueCodeableConcept"):
		return "value-concept"
	case strings.HasPrefix(p, "valueQuantity") || strings.HasPrefix(p, "component.valueQuantity"):
		return "value-quantity"
	case strings.HasPrefix(p, "valueString"):
		return "value-string"
	case strings.HasPrefix(p, "deceased"):
		return "deceased"
	case strings.HasPrefix(p, "name.family"):
		return "family"
	case strings.HasPrefix(p, "name.given"):
		return "given"
	default:
		if dot := strings.IndexByte(p, '.'); dot != -1 {
			p = p[:dot]
		}
		return strings.ToLower(strings.ReplaceAll(p, "'", ""))
	}
}

func stripOuterParens(s string) string {
	s = strings.TrimSpace(s)
	for len(s) >= 2 && s[0] == '(' && s[len(s)-1] == ')' {
		inQuote := false
		depth := 0
		matchesOuter := true
		for i := 0; i < len(s); i++ {
			ch := s[i]
			if ch == '\'' {
				inQuote = !inQuote
				continue
			}
			if inQuote {
				continue
			}
			if ch == '(' {
				depth++
			} else if ch == ')' {
				depth--
				if depth == 0 && i < len(s)-1 {
					matchesOuter = false
					break
				}
			}
		}
		if !matchesOuter || depth != 0 {
			break
		}
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	return s
}

func splitTopLevelConcatOp(expr string) []string {
	s := stripOuterParens(expr)
	var out []string
	inQuote := false
	parenDepth := 0
	start := 0
	for i := 0; i < len(s); i++ {
		ch := s[i]
		if ch == '\'' {
			inQuote = !inQuote
			continue
		}
		if inQuote {
			continue
		}
		if ch == '(' {
			parenDepth++
			continue
		}
		if ch == ')' && parenDepth > 0 {
			parenDepth--
			continue
		}
		if parenDepth == 0 && ch == '&' {
			part := strings.TrimSpace(s[start:i])
			if part != "" {
				out = append(out, part)
			}
			start = i + 1
		}
	}
	if len(out) == 0 {
		return nil
	}
	if tail := strings.TrimSpace(s[start:]); tail != "" {
		out = append(out, tail)
	}
	return out
}

func splitTopLevelArithmeticOp(expr string) (lhs, op, rhs string, ok bool) {
	s := stripOuterParens(expr)
	lower := strings.ToLower(s)
	for _, passOps := range [][]string{{" + ", " - "}, {" * ", " / ", " div ", " mod "}} {
		inQuote := false
		parenDepth := 0
		lastIdx := -1
		lastOp := ""
		for i := 0; i < len(s); i++ {
			ch := s[i]
			if ch == '\'' {
				inQuote = !inQuote
				continue
			}
			if inQuote {
				continue
			}
			if ch == '(' {
				parenDepth++
				continue
			}
			if ch == ')' && parenDepth > 0 {
				parenDepth--
				continue
			}
			if parenDepth == 0 {
				for _, tok := range passOps {
					if i+len(tok) <= len(s) && lower[i:i+len(tok)] == tok {
						lastIdx = i
						lastOp = tok
					}
				}
			}
		}
		if lastIdx != -1 {
			l := strings.TrimSpace(s[:lastIdx])
			r := strings.TrimSpace(s[lastIdx+len(lastOp):])
			if l != "" && r != "" {
				return l, strings.TrimSpace(lastOp), r, true
			}
		}
	}
	return "", "", "", false
}

func isTrailingElemWherePath(p string) bool {
	if idx := strings.LastIndex(p, ".where("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".where(")-1) == len(p)-1 {
		crit := strings.TrimSpace(p[idx+len(".where(") : len(p)-1])
		return strings.Contains(crit, "$this")
	}
	if idx := strings.LastIndex(p, ".select("); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(".select(")-1) == len(p)-1 {
		crit := strings.TrimSpace(p[idx+len(".select(") : len(p)-1])
		return strings.Contains(crit, "$this")
	}
	return false
}

func parseCollectionCriteriaCall(expr, callPrefix string) (basePath, criteria string, ok bool) {
	s := strings.TrimSpace(expr)
	if !strings.HasSuffix(s, ")") {
		return "", "", false
	}
	idx := strings.LastIndex(s, callPrefix)
	if idx <= 0 {
		return "", "", false
	}
	if findMatchingCloseParen(s, idx+len(callPrefix)-1) != len(s)-1 {
		return "", "", false
	}
	base := strings.TrimSpace(s[:idx])
	crit := strings.TrimSpace(s[idx+len(callPrefix) : len(s)-1])
	if base == "" || crit == "" {
		return "", "", false
	}
	return base, crit, true
}

func parseSystemFilteredTokenPath(expr string) (spName, sysVal, tail string, ok bool) {
	s := strings.TrimSpace(expr)
	idx := strings.Index(s, ".where(")
	if idx <= 0 {
		return "", "", "", false
	}
	prefix := strings.TrimSpace(s[:idx])
	if prefix == "" || prefix == "extension" {
		return "", "", "", false
	}
	openIdx := idx + len(".where(") - 1
	closeIdx := findMatchingCloseParen(s, openIdx)
	if closeIdx == -1 {
		return "", "", "", false
	}
	inner := strings.TrimSpace(s[openIdx+1 : closeIdx])
	lhs, op, rhs, okComp := parseViewWhereComparison(inner)
	if !okComp || lhs != "system" || op != "=" {
		return "", "", "", false
	}
	u := strings.Trim(strings.TrimSpace(rhs), "'\"")
	if u == "" {
		return "", "", "", false
	}
	sp := normalizeFHIRPathToSearchParam(prefix)
	if prefix == "code.coding" || prefix == "coding" {
		sp = "code"
	}
	return sp, u, strings.TrimSpace(s[closeIdx+1:]), true
}

func parseExtensionFilterPath(expr string) (extURL, tail string, ok bool) {
	s := strings.TrimSpace(expr)
	if strings.HasPrefix(s, "extension(") {
		closeIdx := strings.IndexByte(s, ')')
		if closeIdx > len("extension(") {
			u := strings.Trim(strings.TrimSpace(s[len("extension("):closeIdx]), "'\"")
			if u != "" {
				return u, strings.TrimSpace(s[closeIdx+1:]), true
			}
		}
	}
	if strings.HasPrefix(s, "extension.where(") {
		closeIdx := strings.IndexByte(s, ')')
		if closeIdx > len("extension.where(") {
			inner := strings.TrimSpace(s[len("extension.where("):closeIdx])
			if lhs, op, rhs, okComp := parseViewWhereComparison(inner); okComp && lhs == "url" && op == "=" {
				u := strings.Trim(strings.TrimSpace(rhs), "'\"")
				if u != "" {
					return u, strings.TrimSpace(s[closeIdx+1:]), true
				}
			}
		}
	}
	return "", "", false
}

func normalizeExtensionKey(extURL string) string {
	u := strings.TrimSpace(extURL)
	if slash := strings.LastIndexByte(u, '/'); slash != -1 && slash+1 < len(u) {
		u = u[slash+1:]
	}
	return strings.ToLower(strings.ReplaceAll(u, "'", "''"))
}

func parseBoundaryCall(p string) (basePath string, isHigh bool, precArg string, ok bool) {
	for _, spec := range []struct {
		call   string
		isHigh bool
	}{
		{".lowBoundary(", false},
		{".highBoundary(", true},
	} {
		if idx := strings.LastIndex(p, spec.call); idx != -1 && strings.HasSuffix(p, ")") && findMatchingCloseParen(p, idx+len(spec.call)-1) == len(p)-1 {
			return strings.TrimSpace(p[:idx]), spec.isHigh, strings.TrimSpace(p[idx+len(spec.call) : len(p)-1]), true
		}
	}
	return "", false, "", false
}

func isTemporalFHIRPath(basePath string) bool {
	lower := strings.ToLower(basePath)
	return strings.Contains(lower, "date") || strings.Contains(lower, "time") || strings.Contains(lower, "effective") || strings.Contains(lower, "issued") || strings.Contains(lower, "authored")
}

func isComputedStringFHIRPath(fieldPath string) bool {
	s := strings.TrimSpace(fieldPath)
	if _, _, okRef := parseReferenceCollectionPath(s); okRef {
		return true
	}
	return strings.HasSuffix(s, ")") || strings.HasSuffix(s, "]") || len(splitTopLevelConcatOp(s)) > 1
}

func decimalBoundaryHalfStep(precArg string) string {
	prec := 2
	if precArg != "" {
		if n, err := strconv.Atoi(precArg); err == nil && n >= 0 && n <= 8 {
			prec = n
		}
	}
	if prec == 0 {
		return "0.5"
	}
	return "0." + strings.Repeat("0", prec) + "5"
}
