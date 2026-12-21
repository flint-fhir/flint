package server

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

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
