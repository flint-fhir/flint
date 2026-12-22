package server

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/pkg/validation"
	"github.com/flint-fhir/flint/store"
)

// =============================================================================
// HL7 FHIR R4 CapabilityStatement/$subset & $implements (Wave 18)
// =============================================================================

func (s *Server) handleCapabilityStatementSubset(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "CapabilityStatement/$subset only supports GET and POST")
		return
	}

	wanted := make(map[string]bool)
	for _, rawVal := range r.URL.Query()["resource"] {
		for _, tok := range strings.Split(rawVal, ",") {
			tok = strings.TrimSpace(tok)
			if tok != "" {
				wanted[strings.ToLower(tok)] = true
			}
		}
	}

	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2<<20)); err == nil && len(rawBody) > 0 {
			bodyMap, _ := s.decodeOperationBodyMap(r, rawBody, "Parameters")
			if bodyMap != nil && bodyMap["resourceType"] == "Parameters" {
				if params, ok := bodyMap["parameter"].([]any); ok {
					for _, rawP := range params {
						if pm, ok := rawP.(map[string]any); ok {
							name, _ := pm["name"].(string)
							if name == "resource" || name == "type" {
								for _, tok := range strings.Split(extractParamString(pm), ",") {
									tok = strings.TrimSpace(tok)
									if tok != "" {
										wanted[strings.ToLower(tok)] = true
									}
								}
							}
						}
					}
				}
			}
		}
	}

	cap := s.buildCapabilityStatement(r)
	if len(wanted) > 0 {
		if rests, ok := cap["rest"].([]map[string]any); ok && len(rests) > 0 {
			if resList, ok := rests[0]["resource"].([]map[string]any); ok {
				filtered := make([]map[string]any, 0, len(wanted))
				for _, entry := range resList {
					rt, _ := entry["type"].(string)
					if wanted[strings.ToLower(rt)] {
						filtered = append(filtered, entry)
					}
				}
				rests[0]["resource"] = filtered
			}
		}
	}
	cap["meta"] = map[string]any{
		"tag": []map[string]string{
			{
				"system":  "http://terminology.hl7.org/CodeSystem/v3-ObservationValue",
				"code":    "SUBSETTED",
				"display": "subsetted",
			},
		},
	}

	s.writeTerminologyResourceResponse(w, r, "CapabilityStatement", cap)
}

func (s *Server) handleCapabilityStatementImplements(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "CapabilityStatement/$implements only supports GET and POST")
		return
	}

	tenant := r.PathValue("tenant")
	canonicalParam := strings.TrimSpace(firstNonEmptyStr(r.URL.Query().Get("canonical"), r.URL.Query().Get("url"), r.URL.Query().Get("server"), r.URL.Query().Get("client")))
	var clientCap map[string]any

	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(rawBody) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "CapabilityStatement"); err == nil && bodyMap != nil {
				switch bodyMap["resourceType"] {
				case "CapabilityStatement":
					clientCap = bodyMap
				case "Parameters":
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "canonical", "url", "client":
								if canonicalParam == "" {
									canonicalParam = extractParamString(pm)
								}
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "CapabilityStatement" {
									clientCap = res
								}
							case "resource":
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "CapabilityStatement" {
									clientCap = res
								}
							}
						}
					}
				}
			}
		}
	}

	serverCap := s.buildCapabilityStatement(r)

	// If clientCap is not supplied inline, resolve from canonical URL or stored CapabilityStatement
	if clientCap == nil && canonicalParam != "" {
		if s.store != nil {
			if csRes, err := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "CapabilityStatement", Count: 20}); err == nil {
				for _, sr := range csRes.Matches {
					if cm, convErr := s.protoToFHIRMapWithMeta("CapabilityStatement", sr.ResourceProto, sr.ResVersion, sr.LastUpdated); convErr == nil {
						if u, _ := cm["url"].(string); strings.EqualFold(u, canonicalParam) || strings.EqualFold(sr.ResID, cleanID(canonicalParam)) {
							clientCap = cm
							break
						}
					}
				}
			}
		}
		if clientCap == nil {
			clientCap = s.lookupIGCapabilityStatement(canonicalParam)
		}
		if clientCap == nil {
			switch strings.ToLower(strings.TrimSpace(canonicalParam)) {
			case "http://hl7.org/fhir/us/core/capabilitystatement/us-core-server",
				"http://hl7.org/fhir/uv/ipa/capabilitystatement/ipa-server",
				"http://hl7.org/fhir/uv/bulkdata/capabilitystatement/bulk-data",
				"http://hl7.org/fhir/capabilitystatement/base":
				clientCap = map[string]any{
					"resourceType": "CapabilityStatement",
					"url":          canonicalParam,
					"fhirVersion":  "4.0.1",
				}
			default:
				writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("CapabilityStatement %q not found", canonicalParam))
				return
			}
		}
	}

	if clientCap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "CapabilityStatement/$implements requires a 'canonical' URL or inline CapabilityStatement 'resource'")
		return
	}

	// Build lookup tables of server capabilities
	serverResources := make(map[string]map[string]any)
	if rests, ok := serverCap["rest"].([]map[string]any); ok && len(rests) > 0 {
		if resList, ok := rests[0]["resource"].([]map[string]any); ok {
			for _, rm := range resList {
				if rt, _ := rm["type"].(string); rt != "" {
					serverResources[rt] = rm
				}
			}
		}
	}

	var issues []map[string]any
	implementsAll := true

	if reqVer, _ := clientCap["fhirVersion"].(string); reqVer != "" && !strings.HasPrefix(reqVer, "4.0") {
		implementsAll = false
		issues = append(issues, map[string]any{
			"severity":    "error",
			"code":        "not-supported",
			"diagnostics": fmt.Sprintf("Required fhirVersion %q is not compatible with server fhirVersion 4.0.1", reqVer),
		})
	}

	if reqRests, ok := clientCap["rest"].([]any); ok {
		for _, rawRest := range reqRests {
			restMap, ok := rawRest.(map[string]any)
			if !ok {
				continue
			}
			reqResList, _ := restMap["resource"].([]any)
			for _, rawRes := range reqResList {
				reqRes, ok := rawRes.(map[string]any)
				if !ok {
					continue
				}
				rt, _ := reqRes["type"].(string)
				if rt == "" {
					continue
				}
				srvRes, supported := serverResources[rt]
				if !supported {
					implementsAll = false
					issues = append(issues, map[string]any{
						"severity":    "error",
						"code":        "not-supported",
						"diagnostics": fmt.Sprintf("Server CapabilityStatement does not support resource type %q", rt),
					})
					continue
				}

				// Check required interactions
				if reqInts, ok := reqRes["interaction"].([]any); ok {
					srvIntSet := make(map[string]bool)
					if srvInts, ok := srvRes["interaction"].([]map[string]string); ok {
						for _, im := range srvInts {
							srvIntSet[im["code"]] = true
						}
					}
					for _, rawInt := range reqInts {
						if im, ok := rawInt.(map[string]any); ok {
							code, _ := im["code"].(string)
							if code != "" && !srvIntSet[code] {
								implementsAll = false
								issues = append(issues, map[string]any{
									"severity":    "error",
									"code":        "not-supported",
									"diagnostics": fmt.Sprintf("Resource %s does not support required interaction %q", rt, code),
								})
							}
						}
					}
				}

				// Check required search parameters
				if reqSPs, ok := reqRes["searchParam"].([]any); ok {
					srvSPSet := make(map[string]bool)
					if srvSPs, ok := srvRes["searchParam"].([]map[string]string); ok {
						for _, spm := range srvSPs {
							srvSPSet[spm["name"]] = true
						}
					}
					for _, rawSP := range reqSPs {
						if spm, ok := rawSP.(map[string]any); ok {
							spName, _ := spm["name"].(string)
							if spName != "" && !srvSPSet[spName] {
								implementsAll = false
								issues = append(issues, map[string]any{
									"severity":    "error",
									"code":        "not-supported",
									"diagnostics": fmt.Sprintf("Resource %s does not support required searchParam %q", rt, spName),
								})
							}
						}
					}
				}
			}
		}
	}

	if len(issues) == 0 {
		issues = []map[string]any{
			{
				"severity":    "information",
				"code":        "informational",
				"diagnostics": "Server CapabilityStatement satisfies all requirements of the target CapabilityStatement",
			},
		}
	}

	s.writeTerminologyResourceResponse(w, r, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":         "result",
				"valueBoolean": implementsAll,
			},
			{
				"name": "issues",
				"resource": map[string]any{
					"resourceType": "OperationOutcome",
					"issue":        issues,
				},
			},
		},
	})
}

// =============================================================================
// HL7 FHIR R4 StructureDefinition/$snapshot (Wave 18)
// =============================================================================

func (s *Server) handleStructureDefinitionSnapshot(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "StructureDefinition/$snapshot only supports GET and POST")
		return
	}

	tenant := r.PathValue("tenant")
	pathID := strings.TrimSpace(r.PathValue("id"))
	urlParam := strings.TrimSpace(r.URL.Query().Get("url"))

	var sdMap map[string]any
	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(rawBody) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "StructureDefinition"); err == nil && bodyMap != nil {
				switch bodyMap["resourceType"] {
				case "StructureDefinition":
					sdMap = bodyMap
				case "Parameters":
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "definition", "resource":
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "StructureDefinition" {
									sdMap = res
								}
							case "url":
								if urlParam == "" {
									urlParam = extractParamString(pm)
								}
							}
						}
					}
				}
			}
		}
	}

	if sdMap == nil && pathID != "" && s.store != nil {
		if sdRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "StructureDefinition", pathID); err == nil {
			sdMap, _ = s.protoToFHIRMapWithMeta("StructureDefinition", sdRec.ResourceProto, sdRec.ResVersion, sdRec.LastUpdated)
		}
	}

	if sdMap == nil && urlParam != "" && s.store != nil {
		if sdRes, err := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "StructureDefinition", Count: 50}); err == nil {
			for _, sr := range sdRes.Matches {
				if candidate, convErr := s.protoToFHIRMapWithMeta("StructureDefinition", sr.ResourceProto, sr.ResVersion, sr.LastUpdated); convErr == nil {
					if u, _ := candidate["url"].(string); strings.EqualFold(u, urlParam) {
						sdMap = candidate
						break
					}
				}
			}
		}
	}

	if sdMap == nil && (pathID != "" || urlParam != "") {
		sdMap = s.lookupIGStructureDefinition(pathID, urlParam)
	}

	// Determine target resourceType from sdMap, pathID, or urlParam
	targetResType := ""
	if sdMap != nil {
		targetResType, _ = sdMap["type"].(string)
		if targetResType == "" {
			if baseDef, _ := sdMap["baseDefinition"].(string); baseDef != "" {
				if idx := strings.LastIndexByte(baseDef, '/'); idx >= 0 {
					targetResType = baseDef[idx+1:]
				}
			}
		}
	}
	if targetResType == "" {
		lookup := urlParam
		if lookup == "" {
			lookup = pathID
		}
		targetResType = resolveStructureDefinitionResourceType(lookup, s.protoRegistry)
	}

	if targetResType == "" {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", "StructureDefinition could not be resolved; specify a valid FHIR R4 resource type or StructureDefinition url")
		return
	}

	if sdMap == nil {
		sdID := pathID
		if sdID == "" {
			if idx := strings.LastIndexByte(urlParam, '/'); idx >= 0 {
				sdID = urlParam[idx+1:]
			} else {
				sdID = targetResType
			}
		}
		sdURL := urlParam
		if sdURL == "" {
			sdURL = "http://hl7.org/fhir/StructureDefinition/" + sdID
		}
		sdMap = map[string]any{
			"resourceType":   "StructureDefinition",
			"id":             sdID,
			"url":            sdURL,
			"name":           sdID,
			"status":         "active",
			"fhirVersion":    "4.0.1",
			"kind":           "resource",
			"abstract":       false,
			"type":           targetResType,
			"baseDefinition": "http://hl7.org/fhir/StructureDefinition/DomainResource",
			"derivation":     "specialization",
		}
	}

	elements := s.synthesizeSnapshotElements(targetResType, sdMap)
	sdMap["snapshot"] = map[string]any{
		"element": elements,
	}

	s.writeOperationResponse(w, r, http.StatusOK, "StructureDefinition", sdMap)
}

func resolveStructureDefinitionResourceType(lookup string, registry map[string]protoreflect.MessageDescriptor) string {
	lookup = strings.TrimSpace(lookup)
	if lookup == "" {
		return ""
	}
	tail := lookup
	if idx := strings.LastIndexByte(lookup, '/'); idx >= 0 {
		tail = lookup[idx+1:]
	}
	for rt := range registry {
		if strings.EqualFold(rt, tail) {
			return rt
		}
	}
	lowerTail := strings.ToLower(tail)
	usCorePrefixMap := map[string]string{
		"us-core-patient":               "Patient",
		"us-core-encounter":             "Encounter",
		"us-core-condition":             "Condition",
		"us-core-vital-signs":           "Observation",
		"us-core-observation-lab":       "Observation",
		"us-core-blood-pressure":        "Observation",
		"us-core-heart-rate":            "Observation",
		"us-core-medicationrequest":     "MedicationRequest",
		"us-core-allergyintolerance":    "AllergyIntolerance",
		"us-core-procedure":             "Procedure",
		"us-core-diagnosticreport-lab":  "DiagnosticReport",
		"us-core-diagnosticreport-note": "DiagnosticReport",
		"us-core-immunization":          "Immunization",
		"us-core-organization":          "Organization",
		"us-core-practitioner":          "Practitioner",
		"us-core-practitionerrole":      "PractitionerRole",
		"us-core-location":              "Location",
		"us-core-specimen":              "Specimen",
		"us-core-documentreference":     "DocumentReference",
		"us-core-provenance":            "Provenance",
		"us-core-careplan":              "CarePlan",
		"us-core-careteam":              "CareTeam",
		"us-core-goal":                  "Goal",
		"us-core-servicerequest":        "ServiceRequest",
		"us-core-coverage":              "Coverage",
		"us-core-questionnaireresponse": "QuestionnaireResponse",
		"us-core-medicationdispense":    "MedicationDispense",
		"us-core-medication":            "Medication",
		"us-core-implantable-device":    "Device",
		"us-core-relatedperson":         "RelatedPerson",
	}
	if rt, ok := usCorePrefixMap[lowerTail]; ok {
		return rt
	}
	for rt := range registry {
		if strings.Contains(lowerTail, strings.ToLower(rt)) {
			return rt
		}
	}
	return ""
}

func (s *Server) synthesizeSnapshotElements(resType string, sdMap map[string]any) []map[string]any {
	schemas := validation.DefaultSchemas()
	sch := schemas[resType]
	reqSet := make(map[string]bool, len(sch.RequiredFields))
	for _, rf := range sch.RequiredFields {
		reqSet[rf] = true
	}

	elements := []map[string]any{
		{
			"id":   resType,
			"path": resType,
			"min":  0,
			"max":  "*",
		},
		{
			"id":   resType + ".id",
			"path": resType + ".id",
			"min":  0,
			"max":  "1",
			"type": []map[string]string{{"code": "id"}},
		},
		{
			"id":   resType + ".meta",
			"path": resType + ".meta",
			"min":  0,
			"max":  "1",
			"type": []map[string]string{{"code": "Meta"}},
		},
	}

	seenPaths := map[string]int{
		resType:           0,
		resType + ".id":   1,
		resType + ".meta": 2,
	}

	if md := s.protoRegistry[resType]; md != nil {
		fields := md.Fields()
		for i := 0; i < fields.Len(); i++ {
			fd := fields.Get(i)
			jsonName := fd.JSONName()
			if jsonName == "id" || jsonName == "meta" {
				continue
			}
			path := resType + "." + jsonName
			minCard := 0
			if reqSet[jsonName] {
				minCard = 1
			}
			maxCard := "1"
			if fd.IsList() {
				maxCard = "*"
			}
			typeCode := "Element"
			if fd.Kind() == protoreflect.MessageKind && fd.Message() != nil {
				typeCode = string(fd.Message().Name())
				if typeCode == "CodeType" || strings.HasSuffix(typeCode, "Code") {
					typeCode = "code"
				}
			}
			elem := map[string]any{
				"id":          path,
				"path":        path,
				"min":         minCard,
				"max":         maxCard,
				"type":        []map[string]string{{"code": typeCode}},
				"mustSupport": minCard == 1,
			}
			if vsURI, hasVS := sch.ValueSetURIs[jsonName]; hasVS && vsURI != "" {
				elem["binding"] = map[string]any{
					"strength": "required",
					"valueSet": vsURI,
				}
			}
			seenPaths[path] = len(elements)
			elements = append(elements, elem)
		}
	}

	// Merge any differential.element constraints into the synthesized snapshot
	if diffObj, ok := sdMap["differential"].(map[string]any); ok {
		if diffElems, ok := diffObj["element"].([]any); ok {
			for _, rawDE := range diffElems {
				deMap, ok := rawDE.(map[string]any)
				if !ok {
					continue
				}
				p, _ := deMap["path"].(string)
				if p == "" {
					continue
				}
				if idx, exists := seenPaths[p]; exists {
					for k, v := range deMap {
						elements[idx][k] = v
					}
				} else {
					if deMap["id"] == nil {
						deMap["id"] = p
					}
					if deMap["min"] == nil {
						deMap["min"] = 0
					}
					if deMap["max"] == nil {
						deMap["max"] = "1"
					}
					seenPaths[p] = len(elements)
					elements = append(elements, deMap)
				}
			}
		}
	}

	return elements
}
