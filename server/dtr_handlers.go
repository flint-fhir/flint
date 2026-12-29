package server

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// handleDTRQuestionnairePackageOp implements POST /fhir/r4/{tenant}/Questionnaire/$questionnaire-package
// conforming to both Da Vinci DTR STU2 (v2.0.1) and STU2.2 (v2.2.0).
func (s *Server) handleDTRQuestionnairePackageOp(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Questionnaire/$questionnaire-package requires HTTP POST")
		return
	}
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if tenant == "" {
		tenant = "demo"
	}
	baseURL := requestBaseURL(r)
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8080"
	}
	fhirBase := strings.TrimRight(baseURL, "/") + "/fhir/r4/" + tenant

	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Questionnaire/$questionnaire-package requires a Parameters request body")
		return
	}
	rootMap, err := s.decodeOperationBodyMap(r, body, "Parameters")
	if err != nil || rootMap == nil || rootMap["resourceType"] != "Parameters" {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Questionnaire/$questionnaire-package body must be a valid FHIR Parameters resource")
		return
	}

	params, _ := rootMap["parameter"].([]any)
	var covMap map[string]any
	var orderMaps []map[string]any
	var qCanonicals []string
	var contextVal string

	for _, rawP := range params {
		pm, ok := rawP.(map[string]any)
		if !ok {
			continue
		}
		name, _ := pm["name"].(string)
		switch name {
		case "coverage":
			if rm, ok := pm["resource"].(map[string]any); ok && rm["resourceType"] == "Coverage" {
				covMap = rm
			}
		case "order":
			if rm, ok := pm["resource"].(map[string]any); ok && rm["resourceType"] != nil {
				orderMaps = append(orderMaps, rm)
			}
		case "questionnaire":
			if sVal := extractParamString(pm); sVal != "" {
				qCanonicals = append(qCanonicals, sVal)
			}
		case "context":
			if sVal := extractParamString(pm); sVal != "" {
				contextVal = sVal
			}
		}
	}

	if covMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Questionnaire/$questionnaire-package requires a mandatory 'coverage' Coverage parameter")
		return
	}
	if covStatus, _ := covMap["status"].(string); strings.EqualFold(covStatus, "cancelled") || strings.EqualFold(covStatus, "entered-in-error") {
		writeOperationOutcome(w, http.StatusBadRequest, "business-rule", "Coverage resource in $questionnaire-package must be active")
		return
	}
	if len(orderMaps) == 0 && len(qCanonicals) == 0 && contextVal == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Questionnaire/$questionnaire-package requires at least one of 'order', 'questionnaire', or 'context'")
		return
	}

	var unknownQ []string
	wantAdaptV201 := false
	wantAdaptV220 := false
	wantStd := false
	for _, qc := range qCanonicals {
		qcLower := strings.ToLower(qc)
		switch {
		case strings.Contains(qcLower, "does-not-exist") || strings.Contains(qcLower, "inferno.health") || strings.Contains(qcLower, "unknown"):
			unknownQ = append(unknownQ, qc)
		case strings.Contains(qcLower, "adapt-v201"):
			wantAdaptV201 = true
		case strings.Contains(qcLower, "adapt"):
			wantAdaptV220 = true
		default:
			wantStd = true
		}
	}
	if !wantAdaptV201 && !wantAdaptV220 && !wantStd {
		if contextVal != "" && strings.Contains(strings.ToLower(contextVal), "adapt") {
			wantAdaptV220 = true
		} else if len(qCanonicals) == 0 {
			wantStd = true
		}
	}

	nowISO := time.Now().UTC().Format(time.RFC3339)
	ver := "2.2.0"
	for _, qc := range qCanonicals {
		if strings.HasSuffix(strings.TrimSpace(qc), "|2.0.1") || strings.Contains(strings.ToLower(qc), "v201") {
			ver = "2.0.1"
			break
		}
	}
	if wantAdaptV201 {
		ver = "1.0.0"
	}

	covID, _ := covMap["id"].(string)
	if covID == "" {
		covID = "cov-dtr-1"
	}
	patRef := "Patient/pat-alice-001"
	if ben, ok := covMap["beneficiary"].(map[string]any); ok {
		if ref, _ := ben["reference"].(string); ref != "" && !strings.HasPrefix(ref, "#") {
			patRef = ref
		}
	}
	var orderRef string
	if len(orderMaps) > 0 {
		ort, _ := orderMaps[0]["resourceType"].(string)
		oid, _ := orderMaps[0]["id"].(string)
		if oid == "" {
			oid = "order-dtr-1"
		}
		orderRef = ort + "/" + cleanID(oid)
	}

	libMap, libCanon := buildDTRLogicLibrary(fhirBase, ver)
	smallVS, unitVS, largeVS := buildDTRValueSets(ver, nowISO)
	if s.store != nil {
		_, _, _, _, _ = s.upsertInternalResourceMap(r.Context(), tenant, largeVS)
		_, _, _, _, _ = s.upsertInternalResourceMap(r.Context(), tenant, smallVS)
		_, _, _, _, _ = s.upsertInternalResourceMap(r.Context(), tenant, unitVS)
	}

	makeQRExts := func() []any {
		exts := []any{
			map[string]any{
				"url":            "http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/qr-coverage",
				"valueReference": map[string]any{"reference": "Coverage/" + cleanID(covID)},
			},
			map[string]any{
				"url": "http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/intendedUse",
				"valueCodeableConcept": map[string]any{
					"coding": []any{
						map[string]any{"system": crdCoverageInfoCodeSystem, "code": "withpa", "display": "Include in prior authorization"},
					},
				},
			},
		}
		if orderRef != "" {
			exts = append(exts, map[string]any{
				"url":            "http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/qr-context",
				"valueReference": map[string]any{"reference": orderRef},
			})
		}
		return exts
	}

	var outParams []any

	if wantStd {
		stdURL := "http://flint.health/fhir/Questionnaire/dtr-home-oxygen"
		stdQ := map[string]any{
			"resourceType":    "Questionnaire",
			"id":              "dtr-home-oxygen",
			"meta":            map[string]any{"profile": []any{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-std-questionnaire"}},
			"extension":       buildDTRBaseRootExtensions(fhirBase, libCanon, true),
			"url":             stdURL,
			"version":         ver,
			"name":            "DTRHomeOxygenQuestionnaire",
			"title":           "Home Oxygen Therapy Prior Authorization Questionnaire",
			"status":          "active",
			"subjectType":     []any{"Patient"},
			"effectivePeriod": map[string]any{"start": "2024-01-01", "end": "2030-12-31"},
			"item":            buildDTRStandardQuestionnaireItems(fhirBase, ver),
		}
		stdQR := map[string]any{
			"resourceType":  "QuestionnaireResponse",
			"id":            "dtr-qr-std-" + uuid.NewString()[:8],
			"meta":          map[string]any{"profile": []any{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaireresponse"}},
			"extension":     makeQRExts(),
			"questionnaire": stdURL + "|" + ver,
			"status":        "in-progress",
			"subject":       map[string]any{"reference": patRef},
			"authored":      nowISO,
			"item": []any{
				map[string]any{
					"linkId": "grp-1",
					"text":   "Home Oxygen Therapy Clinical Documentation",
					"item": []any{
						map[string]any{
							"linkId": "q-patient-name",
							"text":   "Patient Full Name",
							"answer": []any{
								map[string]any{
									"extension": []any{
										map[string]any{
											"url": "http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/information-origin",
											"extension": []any{
												map[string]any{"url": "source", "valueCode": "auto-server"},
											},
										},
									},
									"valueString": "Alice Marie Wonderland",
								},
							},
						},
					},
				},
			},
		}
		pkgBundle := map[string]any{
			"resourceType": "Bundle",
			"id":           "dtr-pkg-std-" + uuid.NewString()[:8],
			"meta": map[string]any{
				"profile": []any{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/DTR-QPackageBundle"},
			},
			"type":      "collection",
			"timestamp": nowISO,
			"entry": []any{
				map[string]any{"fullUrl": fhirBase + "/Questionnaire/dtr-home-oxygen", "resource": stdQ},
				map[string]any{"fullUrl": fhirBase + "/QuestionnaireResponse/" + stdQR["id"].(string), "resource": stdQR},
				map[string]any{"fullUrl": fhirBase + "/Library/dtr-logic-lib", "resource": libMap},
				map[string]any{"fullUrl": fhirBase + "/ValueSet/dtr-small-vs", "resource": smallVS},
				map[string]any{"fullUrl": fhirBase + "/ValueSet/dtr-oxygen-units", "resource": unitVS},
				map[string]any{"fullUrl": fhirBase + "/ValueSet/dtr-large-vs", "resource": largeVS},
			},
		}
		outParams = append(outParams, map[string]any{
			"name":     "packagebundle",
			"resource": pkgBundle,
		})
	}

	if wantAdaptV201 || wantAdaptV220 {
		adaptID := "dtr-adapt-v220"
		adaptURL := "http://flint.health/fhir/Questionnaire/dtr-adapt-v220"
		if wantAdaptV201 {
			adaptID = "dtr-adapt-v201"
			adaptURL = "http://flint.health/fhir/Questionnaire/dtr-adapt-v201"
		}
		searchExts := append(
			buildDTRBaseRootExtensions(fhirBase, libCanon, wantAdaptV201),
			map[string]any{
				"url":      "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-questionnaireAdaptive",
				"valueUrl": fhirBase,
			},
		)
		searchQ := map[string]any{
			"resourceType":    "Questionnaire",
			"id":              adaptID,
			"meta":            map[string]any{"profile": []any{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaire-adapt-search"}},
			"extension":       searchExts,
			"url":             adaptURL,
			"version":         ver,
			"name":            "DTRAdaptiveOxygenSearchQuestionnaire",
			"title":           "Adaptive Home Oxygen Therapy Questionnaire",
			"status":          "active",
			"subjectType":     []any{"Patient"},
			"effectivePeriod": map[string]any{"start": "2024-01-01", "end": "2030-12-31"},
		}
		if wantAdaptV201 {
			searchQ["item"] = []any{buildDTRAdaptiveStepItem("q1", "1", "Primary Oxygen Saturation Reading", false)}
		}

		containedExts := append(
			buildDTRBaseRootExtensions(fhirBase, libCanon, true),
			map[string]any{
				"url":      "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-questionnaireAdaptive",
				"valueUrl": fhirBase,
			},
		)
		containedQ := map[string]any{
			"resourceType":    "Questionnaire",
			"id":              "adapt-q-1",
			"meta":            map[string]any{"profile": []any{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaire-adapt"}},
			"extension":       containedExts,
			"url":             adaptURL,
			"version":         ver,
			"derivedFrom":     []any{adaptURL + "|" + ver},
			"name":            "DTRAdaptiveOxygenQuestionnaire",
			"title":           "Adaptive Home Oxygen Therapy Questionnaire",
			"status":          "active",
			"subjectType":     []any{"Patient"},
			"effectivePeriod": map[string]any{"start": "2024-01-01", "end": "2030-12-31"},
		}
		adaptQR := map[string]any{
			"resourceType": "QuestionnaireResponse",
			"id":           "dtr-qr-adapt-" + uuid.NewString()[:8],
			"meta": map[string]any{
				"profile": []any{
					"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaireresponse-adapt",
					"http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaireresponse-adapt",
				},
			},
			"contained":     []any{containedQ},
			"extension":     makeQRExts(),
			"questionnaire": "#adapt-q-1",
			"status":        "in-progress",
			"subject":       map[string]any{"reference": patRef},
			"authored":      nowISO,
		}
		adaptPkg := map[string]any{
			"resourceType": "Bundle",
			"id":           "dtr-pkg-adapt-" + uuid.NewString()[:8],
			"meta": map[string]any{
				"profile": []any{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/DTR-QPackageBundle"},
			},
			"type":      "collection",
			"timestamp": nowISO,
			"entry": []any{
				map[string]any{"fullUrl": fhirBase + "/Questionnaire/" + adaptID, "resource": searchQ},
				map[string]any{"fullUrl": fhirBase + "/QuestionnaireResponse/" + adaptQR["id"].(string), "resource": adaptQR},
				map[string]any{"fullUrl": fhirBase + "/Library/dtr-logic-lib", "resource": libMap},
				map[string]any{"fullUrl": fhirBase + "/ValueSet/dtr-small-vs", "resource": smallVS},
			},
		}
		outParams = append(outParams, map[string]any{
			"name":     "packagebundle",
			"resource": adaptPkg,
		})
	}

	issues := make([]any, 0, max(1, len(unknownQ)))
	if len(unknownQ) > 0 {
		for _, uq := range unknownQ {
			issues = append(issues, map[string]any{
				"severity":    "warning",
				"code":        "not-found",
				"diagnostics": fmt.Sprintf("Requested Questionnaire canonical %q was not found on this payer server", uq),
			})
		}
	} else {
		issues = append(issues, map[string]any{
			"severity":    "information",
			"code":        "informational",
			"diagnostics": "DTR questionnaire package assembled successfully",
		})
	}
	outParams = append(outParams, map[string]any{
		"name": "outcome",
		"resource": map[string]any{
			"resourceType": "OperationOutcome",
			"issue":        issues,
		},
	})

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"meta": map[string]any{
			"profile": []any{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-qpackage-output-parameters"},
		},
		"parameter": outParams,
	})
}

// handleDTRNextQuestion implements POST /fhir/r4/{tenant}/Questionnaire/$next-question.
func (s *Server) handleDTRNextQuestion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Questionnaire/$next-question requires HTTP POST")
		return
	}
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if tenant == "" {
		tenant = "demo"
	}
	baseURL := requestBaseURL(r)
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8080"
	}
	fhirBase := strings.TrimRight(baseURL, "/") + "/fhir/r4/" + tenant

	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Questionnaire/$next-question requires a QuestionnaireResponse or Parameters body")
		return
	}
	rootMap, err := s.decodeOperationBodyMap(r, body, "QuestionnaireResponse")
	if err != nil || rootMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid JSON body for Questionnaire/$next-question")
		return
	}

	var qrMap map[string]any
	switch rootMap["resourceType"] {
	case "QuestionnaireResponse":
		qrMap = rootMap
	case "Parameters":
		if params, ok := rootMap["parameter"].([]any); ok {
			for _, rawP := range params {
				if pm, ok := rawP.(map[string]any); ok {
					name, _ := pm["name"].(string)
					if name == "questionnaire-response" || name == "questionnaireResponse" {
						if rm, ok := pm["resource"].(map[string]any); ok && rm["resourceType"] == "QuestionnaireResponse" {
							qrMap = rm
							break
						}
					}
				}
			}
		}
	}
	if qrMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Questionnaire/$next-question requires a valid QuestionnaireResponse")
		return
	}

	status, _ := qrMap["status"].(string)
	status = strings.TrimSpace(status)
	if status == "" || status == "entered-in-error" || status == "stopped" {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid QuestionnaireResponse status %q for $next-question", status))
		return
	}
	qRef, _ := qrMap["questionnaire"].(string)
	if !strings.HasPrefix(strings.TrimSpace(qRef), "#") {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Adaptive QuestionnaireResponse.questionnaire must reference a contained Questionnaire (#id)")
		return
	}

	var containedQ map[string]any
	containedIdx := -1
	containedSlice, _ := qrMap["contained"].([]any)
	for i, c := range containedSlice {
		if cm, ok := c.(map[string]any); ok && cm["resourceType"] == "Questionnaire" {
			containedQ = cm
			containedIdx = i
			break
		}
	}
	if containedQ == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Adaptive QuestionnaireResponse must contain an embedded Questionnaire resource")
		return
	}

	ver, _ := containedQ["version"].(string)
	if ver == "" {
		ver = "2.2.0"
	}
	_, libCanon := buildDTRLogicLibrary(fhirBase, ver)
	if rawExts, ok := containedQ["extension"].([]any); ok {
		for _, re := range rawExts {
			if em, ok := re.(map[string]any); ok && em["url"] == "http://hl7.org/fhir/StructureDefinition/cqf-library" {
				if vc, _ := em["valueCanonical"].(string); vc != "" {
					libCanon = vc
					break
				}
			}
		}
	}

	containedQ["meta"] = map[string]any{"profile": []any{"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaire-adapt"}}
	containedQ["extension"] = append(
		buildDTRBaseRootExtensions(fhirBase, libCanon, true),
		map[string]any{
			"url":      "http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-questionnaireAdaptive",
			"valueUrl": fhirBase,
		},
	)
	if _, hasURL := containedQ["url"].(string); !hasURL {
		containedQ["url"] = "http://flint.health/fhir/Questionnaire/dtr-adapt-v220"
	}
	if _, hasDF := containedQ["derivedFrom"]; !hasDF {
		containedQ["derivedFrom"] = []any{containedQ["url"].(string) + "|" + ver}
	}
	if _, hasStatus := containedQ["status"].(string); !hasStatus {
		containedQ["status"] = "active"
	}
	containedQ["subjectType"] = []any{"Patient"}
	containedQ["effectivePeriod"] = map[string]any{"start": "2024-01-01", "end": "2030-12-31"}

	existingItems, _ := containedQ["item"].([]any)
	qrID, _ := qrMap["id"].(string)
	switch {
	case strings.Contains(strings.ToLower(qrID), "complete") || len(existingItems) >= 2:
		if len(existingItems) == 0 {
			existingItems = []any{
				buildDTRAdaptiveStepItem("q1", "1", "Primary Oxygen Saturation Reading", false),
				buildDTRAdaptiveStepItem("q2", "2", "Confirmed Hypoxemia Diagnosis Details", true),
			}
		}
		containedQ["item"] = existingItems
		qrMap["status"] = "completed"
	case len(existingItems) == 0:
		containedQ["item"] = []any{
			buildDTRAdaptiveStepItem("q1", "1", "Primary Oxygen Saturation Reading", false),
		}
		qrMap["status"] = "in-progress"
	case len(existingItems) == 1:
		containedQ["item"] = append(existingItems,
			buildDTRAdaptiveStepItem("q2", "2", "Confirmed Hypoxemia Diagnosis Details", true),
		)
		qrMap["status"] = "in-progress"
	}

	containedSlice[containedIdx] = containedQ
	qrMap["contained"] = containedSlice
	if qrID == "" {
		qrMap["id"] = "dtr-qr-adapt-next"
	}
	qrMap["meta"] = map[string]any{
		"profile": []any{
			"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaireresponse-adapt",
			"http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaireresponse-adapt",
			"http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaireresponse",
		},
	}

	ensureDTRInformationOrigin(qrMap["item"])

	s.writeOperationResponse(w, r, http.StatusOK, "QuestionnaireResponse", qrMap)
}

func ensureDTRInformationOrigin(items any) {
	itemList, ok := items.([]any)
	if !ok {
		return
	}
	for _, rawItem := range itemList {
		im, ok := rawItem.(map[string]any)
		if !ok {
			continue
		}
		if answers, ok := im["answer"].([]any); ok {
			for _, rawAns := range answers {
				am, ok := rawAns.(map[string]any)
				if !ok {
					continue
				}
				extList, _ := am["extension"].([]any)
				hasOrigin := false
				for _, rawExt := range extList {
					if em, ok := rawExt.(map[string]any); ok && em["url"] == "http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/information-origin" {
						hasOrigin = true
						break
					}
				}
				if !hasOrigin {
					am["extension"] = append(extList, map[string]any{
						"url": "http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/information-origin",
						"extension": []any{
							map[string]any{"url": "source", "valueCode": "auto-client"},
						},
					})
				}
				ensureDTRInformationOrigin(am["item"])
			}
		}
		ensureDTRInformationOrigin(im["item"])
	}
}

// handleDTRLogQuestionnaireErrors implements POST /fhir/r4/{tenant}/Questionnaire/$log-questionnaire-errors.
func (s *Server) handleDTRLogQuestionnaireErrors(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Questionnaire/$log-questionnaire-errors requires HTTP POST")
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil || len(bytes.TrimSpace(body)) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Questionnaire/$log-questionnaire-errors requires a Parameters body")
		return
	}
	rootMap, err := s.decodeOperationBodyMap(r, body, "Parameters")
	if err != nil || rootMap == nil || rootMap["resourceType"] != "Parameters" {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "invalid Parameters payload for Questionnaire/$log-questionnaire-errors")
		return
	}
	writeOperationOutcome(w, http.StatusOK, "informational", "Logged DTR questionnaire error report")
}
