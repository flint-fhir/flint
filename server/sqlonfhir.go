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
	outboxReplayed := 0
	outboxPending := 0
	var repWrites, repDeletes, repErrors, totalSynced uint64
	var lastSyncTime string

	if hyb := s.hybridStore(); hyb != nil {
		outboxReplayed, outboxPending, _ = hyb.ReplayReplicationOutbox(r.Context(), tenant)
		n, err := hyb.SyncTenant(r.Context(), tenant)
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", fmt.Sprintf("analytical sync failed: %v", err))
			return
		}
		synced = n
		if pending, pErr := hyb.PendingOutboxCount(r.Context(), tenant); pErr == nil {
			outboxPending = pending
		}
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
		{"name": "outboxReplayed", "valueInteger": outboxReplayed},
		{"name": "outboxPending", "valueInteger": outboxPending},
	}
	if lastSyncTime != "" {
		params = append(params, map[string]any{"name": "lastSyncTime", "valueDateTime": lastSyncTime})
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    params,
	})
}
