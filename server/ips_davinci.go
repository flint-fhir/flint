package server

import (
	"crypto/sha1"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// handlePatientSummary implements GET|POST /fhir/r4/{tenant}/Patient/{id}/$summary
// and GET|POST /fhir/r4/{tenant}/Patient/$summary
// per the HL7 FHIR R4 International Patient Summary (IPS) Implementation Guide.
// It assembles a FHIR document Bundle whose first entry is a Composition resource
// (LOINC 60591-5 "Patient summary Document") followed by the Patient and all
// clinical compartment resources organized into standard IPS sections.
func (s *Server) handlePatientSummary(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	patientID := cleanID(r.PathValue("id"))
	q := r.URL.Query()
	reqProfile := strings.TrimSpace(q.Get("profile"))
	if patientID == "" {
		for _, k := range []string{"patient", "id", "subject"} {
			if v := strings.TrimSpace(q.Get(k)); v != "" {
				patientID = cleanID(strings.TrimPrefix(v, "Patient/"))
				break
			}
		}
	}
	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2<<20)); err == nil && len(rawBody) > 0 {
			var bodyMap map[string]any
			if isProtoContentType(r) {
				bodyMap, _ = s.protoToFHIRMap("Parameters", rawBody)
			} else {
				_ = json.Unmarshal(rawBody, &bodyMap)
			}
			if bodyMap != nil {
				if params, ok := bodyMap["parameter"].([]any); ok {
					for _, rawP := range params {
						pm, ok := rawP.(map[string]any)
						if !ok {
							continue
						}
						name, _ := pm["name"].(string)
						switch name {
						case "patient", "id", "subject":
							if patientID == "" {
								if v := extractParamString(pm); v != "" {
									patientID = cleanID(strings.TrimPrefix(v, "Patient/"))
								}
							}
						case "profile":
							if reqProfile == "" {
								if v := extractParamString(pm); v != "" {
									reqProfile = v
								}
							}
						}
					}
				}
			}
		}
	}
	if patientID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Patient ID is required for $summary")
		return
	}
	bundle, status, code, msg := s.assembleIPSSummaryBundle(r, tenant, patientID, reqProfile)
	if status != http.StatusOK {
		writeOperationOutcome(w, status, code, msg)
		return
	}

	s.writeTerminologyResourceResponse(w, r, "Bundle", bundle)
}

func (s *Server) assembleIPSSummaryBundle(r *http.Request, tenant, patientID, reqProfile string) (map[string]any, int, string, string) {
	isAUPS := strings.Contains(strings.ToLower(reqProfile), "au-ps")
	if s.store == nil {
		return nil, http.StatusServiceUnavailable, "exception", "store not configured"
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		if cleanID(secCtx.GetPatientId()) != patientID {
			return nil, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot access $summary for Patient/%s",
					secCtx.GetPatientId(), patientID)
		}
	}

	sr, err := s.store.PatientEverything(r.Context(), store.PatientEverythingParams{
		TenantID:  tenant,
		PatientID: patientID,
		Count:     500,
	})
	if errors.Is(err, store.ErrNotFound) {
		return nil, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", patientID)
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		return nil, http.StatusGone, "deleted", fmt.Sprintf("Patient/%s has been deleted", patientID)
	}
	if err != nil {
		s.logger.Error("patient $summary everything query", "error", err, "patient", patientID)
		return nil, http.StatusInternalServerError, "exception", "failed to assemble Patient/$summary"
	}

	if hasSecCtx && len(sr.Includes) > 0 {
		sr.Includes = s.filterAuthorizedIncludes(r, tenant, secCtx, sr.Includes)
	}

	var patientRes map[string]any
	if len(sr.Matches) > 0 {
		if m, err := s.protoToFHIRMapWithMeta("Patient", sr.Matches[0].ResourceProto, sr.Matches[0].ResVersion, sr.Matches[0].LastUpdated); err == nil {
			patientRes = deepCloneFHIRMap(m)
			if rawExts, ok := patientRes["extension"].([]any); ok {
				kept := make([]any, 0, len(rawExts))
				for _, re := range rawExts {
					if em, ok := re.(map[string]any); ok {
						if u, _ := em["url"].(string); strings.HasPrefix(u, "http://hl7.org/fhir/us/core/StructureDefinition/") {
							continue
						}
					}
					kept = append(kept, re)
				}
				if len(kept) > 0 {
					patientRes["extension"] = kept
				} else {
					delete(patientRes, "extension")
				}
			}
		}
	}
	if patientRes == nil {
		patientRes = map[string]any{
			"resourceType": "Patient",
			"id":           patientID,
		}
	}

	var (
		medRefs           []map[string]any
		allergyRefs       []map[string]any
		problemRefs       []map[string]any
		procedureRefs     []map[string]any
		immunRefs         []map[string]any
		vitalRefs         []map[string]any
		resultRefs        []map[string]any
		socialHistoryRefs []map[string]any
		planRefs          []map[string]any
		deviceRefs        []map[string]any
		authorRef         string
		custodianRef      string
		clinicalBundle    []map[string]any
	)

	fhirBaseURL := strings.TrimRight(requestBaseURL(r), "/") + "/fhir/r4/" + tenant
	entryFullURL := func(rt, id string) string {
		return fmt.Sprintf("%s/%s/%s", fhirBaseURL, rt, id)
	}
	seenEntries := map[string]bool{
		"Patient/" + patientID: true,
	}
	addBundleEntry := func(rt, id string, res map[string]any) {
		if rt == "" || id == "" || res == nil {
			return
		}
		key := rt + "/" + id
		if seenEntries[key] {
			return
		}
		seenEntries[key] = true
		clinicalBundle = append(clinicalBundle, map[string]any{
			"fullUrl":  entryFullURL(rt, id),
			"resource": res,
		})
	}

	// Pre-scan Conditions to determine whether problem-list Conditions exist.
	hasProblemListCond := false
	for _, inc := range sr.Includes {
		if inc.ResType != "Condition" {
			continue
		}
		res, err := s.protoToFHIRMapWithMeta(inc.ResType, inc.ResourceProto, inc.ResVersion, inc.LastUpdated)
		if err == nil && isIPSProblemListCondition(res, true) {
			hasProblemListCond = true
			break
		}
	}

	var authorRes map[string]any
	var authorRT, authorID string

	for _, inc := range sr.Includes {
		res, err := s.protoToFHIRMapWithMeta(inc.ResType, inc.ResourceProto, inc.ResVersion, inc.LastUpdated)
		if err != nil {
			continue
		}
		ref := map[string]any{
			"reference": fmt.Sprintf("%s/%s", inc.ResType, inc.ResID),
		}

		switch inc.ResType {
		case "MedicationRequest", "MedicationStatement", "MedicationAdministration", "MedicationDispense":
			medRefs = append(medRefs, ref)
			addBundleEntry(inc.ResType, inc.ResID, res)
		case "AllergyIntolerance":
			allergyRefs = append(allergyRefs, ref)
			addBundleEntry(inc.ResType, inc.ResID, res)
		case "Condition":
			if isIPSProblemListCondition(res, hasProblemListCond) {
				problemRefs = append(problemRefs, ref)
				addBundleEntry(inc.ResType, inc.ResID, res)
			}
		case "Procedure":
			procedureRefs = append(procedureRefs, ref)
			addBundleEntry(inc.ResType, inc.ResID, res)
		case "Immunization":
			immunRefs = append(immunRefs, ref)
			addBundleEntry(inc.ResType, inc.ResID, res)
		case "Observation":
			if _, hasDAR := res["dataAbsentReason"]; hasDAR && res["valueQuantity"] == nil && res["valueCodeableConcept"] == nil && res["valueString"] == nil && res["component"] == nil {
				continue
			}
			if isVitalSignObservation(res) {
				vitalRefs = append(vitalRefs, ref)
				addBundleEntry(inc.ResType, inc.ResID, res)
			} else if isAUPS && isSocialHistoryObservation(res) {
				socialHistoryRefs = append(socialHistoryRefs, ref)
				addBundleEntry(inc.ResType, inc.ResID, res)
			} else if isIPSResultObservation(res) {
				resultRefs = append(resultRefs, ref)
				addBundleEntry(inc.ResType, inc.ResID, res)
			}
		case "DiagnosticReport":
			resultRefs = append(resultRefs, ref)
			addBundleEntry(inc.ResType, inc.ResID, res)
		case "CarePlan":
			planRefs = append(planRefs, ref)
			addBundleEntry(inc.ResType, inc.ResID, res)
		case "DeviceUseStatement":
			deviceRefs = append(deviceRefs, ref)
			addBundleEntry(inc.ResType, inc.ResID, res)
		case "Practitioner":
			if authorRef == "" {
				authorRef = fmt.Sprintf("%s/%s", inc.ResType, inc.ResID)
				authorRT = inc.ResType
				authorID = inc.ResID
				authorRes = res
			}
		case "Organization":
			if custodianRef == "" {
				custodianRef = "Organization/" + inc.ResID
				addBundleEntry("Organization", inc.ResID, res)
			}
			if authorRef == "" {
				authorRef = fmt.Sprintf("%s/%s", inc.ResType, inc.ResID)
				authorRT = inc.ResType
				authorID = inc.ResID
				authorRes = res
			}
		}
	}

	if authorRef == "" {
		authorRef = fmt.Sprintf("Patient/%s", patientID)
	} else if authorRes != nil {
		addBundleEntry(authorRT, authorID, authorRes)
	}

	// Resolve 1-hop relative references (e.g., Medication, Practitioner, Organization, Location, Specimen, Device, Encounter)
	// referenced inside included clinical entries so the FHIR document Bundle satisfies reference closure.
	var extraRefs []string
	collectRelativeRefsFromMap(patientRes, &extraRefs)
	for _, cb := range clinicalBundle {
		if rm, ok := cb["resource"].(map[string]any); ok {
			collectRelativeRefsFromMap(rm, &extraRefs)
		}
	}
	for _, relRef := range extraRefs {
		if isAUPS && custodianRef == "" && strings.HasPrefix(relRef, "Organization/") {
			custodianRef = relRef
		}
		if seenEntries[relRef] {
			continue
		}
		parts := strings.SplitN(relRef, "/", 2)
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			continue
		}
		if hasSecCtx && !auth.Allows(secCtx, parts[0], auth.ActionRead) {
			continue
		}
		stored, gErr := s.store.ReadResourceWithMeta(r.Context(), tenant, parts[0], parts[1])
		if gErr != nil || stored == nil || stored.IsDeleted {
			continue
		}
		if rm, mErr := s.protoToFHIRMapWithMeta(parts[0], stored.ResourceProto, stored.ResVersion, stored.LastUpdated); mErr == nil {
			addBundleEntry(parts[0], parts[1], rm)
		}
	}
	if isAUPS && custodianRef == "" && s.store != nil && (!hasSecCtx || auth.Allows(secCtx, "Organization", auth.ActionSearch)) {
		if orgSR, oErr := s.store.Search(r.Context(), store.SearchParams{TenantID: tenant, ResType: "Organization", Count: 1}); oErr == nil && orgSR != nil && len(orgSR.Matches) > 0 {
			m := orgSR.Matches[0]
			if rm, mErr := s.protoToFHIRMapWithMeta("Organization", m.ResourceProto, m.ResVersion, m.LastUpdated); mErr == nil {
				custodianRef = "Organization/" + m.ResID
				addBundleEntry("Organization", m.ResID, rm)
			}
		}
	}

	makeSection := func(title, loincCode, loincDisplay string, entries []map[string]any, required bool) (map[string]any, bool) {
		if len(entries) == 0 && !required {
			return nil, false
		}
		sec := map[string]any{
			"title": title,
			"code": map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://loinc.org",
						"code":    loincCode,
						"display": loincDisplay,
					},
				},
			},
			"text": map[string]any{
				"status": "generated",
				"div":    fmt.Sprintf(`<div xmlns="http://www.w3.org/1999/xhtml">%s (%d entries)</div>`, title, len(entries)),
			},
		}
		if len(entries) > 0 {
			sec["entry"] = entries
		} else {
			sec["emptyReason"] = map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://terminology.hl7.org/CodeSystem/list-empty-reason",
						"code":    "nilknown",
						"display": "Nil Known",
					},
				},
			}
		}
		return sec, true
	}

	var sections []any
	if sec, ok := makeSection("Medication Summary", "10160-0", "History of Medication use Narrative", medRefs, true); ok {
		sections = append(sections, sec)
	}
	if sec, ok := makeSection("Allergies and Intolerances", "48765-2", "Allergies and adverse reactions Document", allergyRefs, true); ok {
		sections = append(sections, sec)
	}
	if sec, ok := makeSection("Active Problems", "11450-4", "Problem list - Reported", problemRefs, true); ok {
		sections = append(sections, sec)
	}
	if sec, ok := makeSection("History of Procedures", "47519-4", "History of Procedures Document", procedureRefs, false); ok {
		sections = append(sections, sec)
	}
	if sec, ok := makeSection("Immunizations", "11369-6", "History of Immunization note", immunRefs, false); ok {
		sections = append(sections, sec)
	}
	if sec, ok := makeSection("History of Medical Device Use", "46264-8", "History of medical device use", deviceRefs, false); ok {
		sections = append(sections, sec)
	}
	if sec, ok := makeSection("Vital Signs", "8716-3", "Vital signs note", vitalRefs, false); ok {
		sections = append(sections, sec)
	}
	if sec, ok := makeSection("Diagnostic Results", "30954-2", "Relevant diagnostic tests/laboratory data note", resultRefs, false); ok {
		sections = append(sections, sec)
	}
	if isAUPS {
		if sec, ok := makeSection("Social History", "29762-2", "Social history Narrative", socialHistoryRefs, false); ok {
			sections = append(sections, sec)
		}
	}
	if sec, ok := makeSection("Plan of Treatment", "18776-5", "Plan of care note", planRefs, false); ok {
		sections = append(sections, sec)
	}

	nowStr := time.Now().UTC().Format(time.RFC3339)
	compID := "ips-" + patientID
	compProfile := "http://hl7.org/fhir/uv/ips/StructureDefinition/Composition-uv-ips"
	compTitle := "International Patient Summary"
	bundleProfile := "http://hl7.org/fhir/uv/ips/StructureDefinition/Bundle-uv-ips"
	if isAUPS {
		compProfile = "http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-composition"
		compTitle = "AU Patient Summary"
		bundleProfile = "http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-bundle"
	}
	composition := map[string]any{
		"resourceType": "Composition",
		"id":           compID,
		"meta": map[string]any{
			"profile": []string{compProfile},
		},
		"text": map[string]any{
			"status": "generated",
			"div":    fmt.Sprintf(`<div xmlns="http://www.w3.org/1999/xhtml">%s for Patient/%s</div>`, compTitle, patientID),
		},
		"status": "final",
		"type": map[string]any{
			"coding": []any{
				map[string]any{
					"system":  "http://loinc.org",
					"code":    "60591-5",
					"display": "Patient summary Document",
				},
			},
		},
		"subject": map[string]any{
			"reference": "Patient/" + patientID,
		},
		"date":  nowStr,
		"title": compTitle,
		"author": []any{
			map[string]any{
				"reference": authorRef,
			},
		},
		"section": sections,
	}
	if isAUPS {
		if custodianRef != "" && seenEntries[custodianRef] {
			composition["custodian"] = map[string]any{
				"reference": custodianRef,
			}
		}
		if authorRef != "" && authorRef != "Patient/"+patientID {
			composition["attester"] = []any{
				map[string]any{
					"mode":  "legal",
					"time":  nowStr,
					"party": map[string]any{"reference": authorRef},
				},
			}
		}
	}

	entries := make([]any, 0, 2+len(clinicalBundle))
	entries = append(entries,
		map[string]any{
			"fullUrl":  entryFullURL("Composition", compID),
			"resource": composition,
		},
		map[string]any{
			"fullUrl":  entryFullURL("Patient", patientID),
			"resource": patientRes,
		},
	)
	for _, cb := range clinicalBundle {
		entries = append(entries, cb)
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "ips-bundle-" + patientID,
		"meta": map[string]any{
			"profile": []string{bundleProfile},
		},
		"identifier": map[string]any{
			"system": "urn:ietf:rfc:3986",
			"value":  "urn:uuid:" + deterministicIPSUUID(tenant, patientID),
		},
		"type":      "document",
		"timestamp": nowStr,
		"entry":     entries,
	}
	return bundle, http.StatusOK, "", ""
}

func deterministicIPSUUID(tenant, patientID string) string {
	sum := sha1.Sum([]byte("flint-ips-v1:" + tenant + ":" + patientID))
	sum[6] = (sum[6] & 0x0f) | 0x50 // version 5
	sum[8] = (sum[8] & 0x3f) | 0x80 // RFC 4122 variant
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x",
		sum[0:4], sum[4:6], sum[6:8], sum[8:10], sum[10:16])
}

func isIPSProblemListCondition(cond map[string]any, strictProblemCategory bool) bool {
	if cond == nil {
		return false
	}
	if _, hasClinicalStatus := cond["clinicalStatus"]; !hasClinicalStatus {
		return false
	}
	cats, hasCats := cond["category"].([]any)
	if !hasCats || len(cats) == 0 {
		return true
	}
	if !strictProblemCategory {
		return true
	}
	for _, rawC := range cats {
		cm, ok := rawC.(map[string]any)
		if !ok {
			continue
		}
		codings, _ := cm["coding"].([]any)
		for _, rawCoding := range codings {
			cd, ok := rawCoding.(map[string]any)
			if !ok {
				continue
			}
			code, _ := cd["code"].(string)
			if code == "problem-list-item" || code == "75326-9" {
				return true
			}
		}
	}
	return false
}

func collectRelativeRefsFromMap(v any, out *[]string) {
	switch tv := v.(type) {
	case map[string]any:
		if ref, ok := tv["reference"].(string); ok {
			ref = strings.TrimSpace(ref)
			if ref != "" && !strings.HasPrefix(ref, "#") && !strings.Contains(ref, "://") && !strings.HasPrefix(ref, "urn:") {
				if idx := strings.Index(ref, "/_history/"); idx != -1 {
					ref = ref[:idx]
				}
				if strings.Count(ref, "/") == 1 {
					*out = append(*out, ref)
				}
			}
		}
		for k, child := range tv {
			if k == "contained" {
				continue
			}
			collectRelativeRefsFromMap(child, out)
		}
	case []any:
		for _, elem := range tv {
			collectRelativeRefsFromMap(elem, out)
		}
	}
}

func isIPSResultObservation(obs map[string]any) bool {
	if obs == nil {
		return false
	}
	if cats, ok := obs["category"].([]any); ok {
		for _, c := range cats {
			cm, ok := c.(map[string]any)
			if !ok {
				continue
			}
			codings, _ := cm["coding"].([]any)
			for _, cd := range codings {
				cdm, ok := cd.(map[string]any)
				if !ok {
					continue
				}
				code, _ := cdm["code"].(string)
				switch strings.ToLower(strings.TrimSpace(code)) {
				case "social-history", "survey", "sdoh", "functional-status",
					"disability-status", "cognitive-status",
					"care-experience-preference", "treatment-intervention-preference":
					return false
				}
			}
		}
	}
	if codeObj, ok := obs["code"].(map[string]any); ok {
		if codings, ok := codeObj["coding"].([]any); ok {
			for _, cd := range codings {
				cdm, ok := cd.(map[string]any)
				if !ok {
					continue
				}
				switch cdm["code"] {
				case "86645-9", "45473-6", "75773-2", "44250-9", "76690-7", "95541-9":
					return false
				}
			}
		}
	}
	return true
}

func isVitalSignObservation(obs map[string]any) bool {
	if cats, ok := obs["category"].([]any); ok {
		for _, c := range cats {
			if cm, ok := c.(map[string]any); ok {
				if codings, ok := cm["coding"].([]any); ok {
					for _, cd := range codings {
						if cdm, ok := cd.(map[string]any); ok {
							if code, _ := cdm["code"].(string); strings.EqualFold(code, "vital-signs") {
								return true
							}
						}
					}
				}
			}
		}
	}
	if codeObj, ok := obs["code"].(map[string]any); ok {
		if codings, ok := codeObj["coding"].([]any); ok {
			for _, cd := range codings {
				if cdm, ok := cd.(map[string]any); ok {
					switch cdm["code"] {
					case "85354-9", "8480-6", "8462-4", "96607-7", "96608-5", "96609-3", "8867-4", "8310-5", "9279-1", "2708-6", "59408-5", "29463-7", "8302-2", "39156-5":
						return true
					}
				}
			}
		}
	}
	return false
}

func isSocialHistoryObservation(obs map[string]any) bool {
	if cats, ok := obs["category"].([]any); ok {
		for _, c := range cats {
			if cm, ok := c.(map[string]any); ok {
				if codings, ok := cm["coding"].([]any); ok {
					for _, cd := range codings {
						if cdm, ok := cd.(map[string]any); ok {
							if code, _ := cdm["code"].(string); strings.EqualFold(strings.TrimSpace(code), "social-history") {
								return true
							}
						}
					}
				}
			}
		}
	}
	return false
}
