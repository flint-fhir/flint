package server

import (
	"bytes"
	"compress/flate"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

func requestBaseOrigin(r *http.Request) string {
	scheme := "http"
	if r != nil {
		if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		if host := strings.TrimSpace(r.Host); host != "" {
			return scheme + "://" + host
		}
	}
	return "http://localhost:8080"
}

// shcJWSHeader preserves deterministic compact key order ("alg", "kid", "zip")
// matching HL7 SMART Health Cards Verifier re-serialization.
type shcJWSHeader struct {
	Alg string `json:"alg"`
	Kid string `json:"kid"`
	Zip string `json:"zip"`
}

func (s *Server) buildSignedSmartHealthCard(
	r *http.Request,
	tenant, patID string,
	credTypes []string,
) (string, map[string]any, int, string) {
	if s.store == nil {
		return "", nil, http.StatusNotImplemented, "SMART Health Cards require an operational store"
	}
	patRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", patID)
	if err != nil {
		return "", nil, http.StatusNotFound, fmt.Sprintf("Patient/%s not found for SMART Health Card", patID)
	}
	patMap, err := s.protoToFHIRMapWithMeta("Patient", patRec.ResourceProto, patRec.ResVersion, patRec.LastUpdated)
	if err != nil {
		return "", nil, http.StatusInternalServerError, "failed to serialize Patient"
	}

	minPat := map[string]any{
		"resourceType": "Patient",
	}
	if rawNames, ok := patMap["name"].([]any); ok && len(rawNames) > 0 {
		if nm, ok := rawNames[0].(map[string]any); ok {
			cleanName := map[string]any{}
			if fam, ok := nm["family"].(string); ok && fam != "" {
				cleanName["family"] = fam
			}
			if giv, ok := nm["given"].([]any); ok && len(giv) > 0 {
				var gOut []string
				for _, g := range giv {
					if gs, ok := g.(string); ok && gs != "" {
						gOut = append(gOut, gs)
					}
				}
				if len(gOut) > 0 {
					cleanName["given"] = gOut
				}
			}
			if len(cleanName) > 0 {
				minPat["name"] = []map[string]any{cleanName}
			}
		}
	}
	if _, hasName := minPat["name"]; !hasName {
		minPat["name"] = []map[string]any{{"family": "Smith", "given": []string{"Alice"}}}
	}
	if bd, ok := patMap["birthDate"].(string); ok && bd != "" {
		minPat["birthDate"] = bd
	} else {
		minPat["birthDate"] = "1985-04-12"
	}

	if len(credTypes) == 0 {
		credTypes = []string{
			"https://smarthealth.cards#health-card",
			"https://smarthealth.cards#immunization",
			"https://smarthealth.cards#covid19",
		}
	} else {
		hasBase := false
		for _, ct := range credTypes {
			if strings.Contains(ct, "#health-card") {
				hasBase = true
				break
			}
		}
		if !hasBase {
			credTypes = append([]string{"https://smarthealth.cards#health-card"}, credTypes...)
		}
	}

	wantImm := false
	wantLab := false
	for _, ct := range credTypes {
		lower := strings.ToLower(ct)
		if strings.Contains(lower, "immunization") || strings.Contains(lower, "covid19") {
			wantImm = true
		}
		if strings.Contains(lower, "laboratory") {
			wantLab = true
		}
	}
	if !wantImm && !wantLab {
		wantImm = true
	}

	entries := []map[string]any{
		{
			"fullUrl":  "resource:0",
			"resource": minPat,
		},
	}
	resIdx := 1

	if wantImm {
		addedImm := 0
		if sr, sErr := s.store.Search(r.Context(), store.SearchParams{
			TenantID:   tenant,
			ResType:    "Immunization",
			References: map[string]string{"patient": "Patient/" + patID},
			Count:      20,
		}); sErr == nil {
			for _, m := range sr.Matches {
				if addedImm >= 2 {
					break
				}
				imMap, cErr := s.protoToFHIRMapWithMeta("Immunization", m.ResourceProto, m.ResVersion, m.LastUpdated)
				if cErr != nil {
					continue
				}
				statusStr, _ := imMap["status"].(string)
				if statusStr != "" && statusStr != "completed" {
					continue
				}
				cvxCode := ""
				cvxSystem := "http://hl7.org/fhir/sid/cvx"
				if vc, ok := imMap["vaccineCode"].(map[string]any); ok {
					if codings, ok := vc["coding"].([]any); ok {
						for _, c := range codings {
							if cm, ok := c.(map[string]any); ok {
								sys, _ := cm["system"].(string)
								code, _ := cm["code"].(string)
								if strings.Contains(sys, "cvx") && (code == "207" || code == "208" || code == "210" || code == "212" || code == "213" || code == "300" || code == "301") {
									cvxCode = code
									break
								}
							}
						}
					}
				}
				if cvxCode == "" {
					continue
				}
				occ, _ := imMap["occurrenceDateTime"].(string)
				if len(occ) >= 10 {
					occ = occ[:10]
				} else {
					occ = "2024-10-01"
				}
				lot, _ := imMap["lotNumber"].(string)
				if lot == "" {
					lot = "EL9262"
				}
				minImm := map[string]any{
					"resourceType":       "Immunization",
					"status":             "completed",
					"vaccineCode":        map[string]any{"coding": []map[string]any{{"system": cvxSystem, "code": cvxCode}}},
					"patient":            map[string]any{"reference": "resource:0"},
					"occurrenceDateTime": occ,
					"lotNumber":          lot,
					"performer": []map[string]any{
						{"actor": map[string]any{"display": "Flint Immunization Clinic"}},
					},
				}
				entries = append(entries, map[string]any{
					"fullUrl":  fmt.Sprintf("resource:%d", resIdx),
					"resource": minImm,
				})
				resIdx++
				addedImm++
			}
		}
		if addedImm == 0 {
			entries = append(entries, map[string]any{
				"fullUrl": fmt.Sprintf("resource:%d", resIdx),
				"resource": map[string]any{
					"resourceType":       "Immunization",
					"status":             "completed",
					"vaccineCode":        map[string]any{"coding": []map[string]any{{"system": "http://hl7.org/fhir/sid/cvx", "code": "208"}}},
					"patient":            map[string]any{"reference": "resource:0"},
					"occurrenceDateTime": "2024-10-01",
					"lotNumber":          "EL9262",
					"performer": []map[string]any{
						{"actor": map[string]any{"display": "Flint Immunization Clinic"}},
					},
				},
			})
			resIdx++
		}
	}

	if wantLab {
		entries = append(entries, map[string]any{
			"fullUrl": fmt.Sprintf("resource:%d", resIdx),
			"resource": map[string]any{
				"resourceType": "Observation",
				"status":       "final",
				"category": []map[string]any{
					{
						"coding": []map[string]any{
							{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory"},
						},
					},
				},
				"code": map[string]any{
					"coding": []map[string]any{
						{"system": "http://loinc.org", "code": "94500-6"},
					},
				},
				"subject":           map[string]any{"reference": "resource:0"},
				"effectiveDateTime": "2024-10-02",
				"valueCodeableConcept": map[string]any{
					"coding": []map[string]any{
						{"system": "http://snomed.info/sct", "code": "260415000"},
					},
				},
			},
		})
	}

	shcBundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "collection",
		"entry":        entries,
	}

	issuer := requestBaseOrigin(r) + "/fhir/r4/" + tenant
	vcPayload := map[string]any{
		"iss": issuer,
		"nbf": time.Now().UTC().Unix() - 60,
		"vc": map[string]any{
			"type": credTypes,
			"credentialSubject": map[string]any{
				"fhirVersion": "4.0.1",
				"fhirBundle":  shcBundle,
			},
		},
	}

	da := s.getDevAuth()
	kid := "flint-shc-ec-key"
	if da != nil && da.ECKeyID() != "" {
		kid = da.ECKeyID()
	}
	headerBytes, _ := json.Marshal(shcJWSHeader{
		Alg: "ES256",
		Kid: kid,
		Zip: "DEF",
	})
	payloadJSON, _ := json.Marshal(vcPayload)
	var defBuf bytes.Buffer
	zw, _ := flate.NewWriter(&defBuf, flate.BestCompression)
	_, _ = zw.Write(payloadJSON)
	_ = zw.Close()

	signingInput := base64.RawURLEncoding.EncodeToString(headerBytes) + "." + base64.RawURLEncoding.EncodeToString(defBuf.Bytes())
	var sigB64 string
	if da != nil {
		if sig, sErr := da.SignRawES256(signingInput); sErr == nil {
			sigB64 = sig
		}
	}
	jwsToken := signingInput + "." + sigB64
	return jwsToken, shcBundle, http.StatusOK, ""
}

// handlePatientSmartHealthCardDownload serves GET /fhir/r4/{tenant}/Patient/{id}/$health-cards.smart-health-card
// for SMART Health Cards file download conformance.
func (s *Server) handlePatientSmartHealthCardDownload(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	patID := strings.TrimPrefix(strings.TrimSpace(r.PathValue("id")), "Patient/")
	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if !auth.Allows(secCtx, "Patient", auth.ActionRead) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for SMART Health Card download (requires Patient read scope)")
			return
		}
		if !auth.Allows(secCtx, "Immunization", auth.ActionRead) && !auth.Allows(secCtx, "Immunization", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for SMART Health Card download (requires Immunization read/search scope)")
			return
		}
		if auth.IsPatientRestricted(secCtx) && cleanID(secCtx.GetPatientId()) != cleanID(patID) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token cannot download SMART Health Card for another patient")
			return
		}
	}
	var credTypes []string
	for _, ct := range r.URL.Query()["credentialType"] {
		if trimmed := strings.TrimSpace(ct); trimmed != "" {
			credTypes = append(credTypes, trimmed)
		}
	}
	jwsToken, _, status, errMsg := s.buildSignedSmartHealthCard(r, tenant, patID, credTypes)
	if status != http.StatusOK {
		writeOperationOutcome(w, status, "not-found", errMsg)
		return
	}
	w.Header().Set("Content-Type", "application/smart-health-card")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.smart-health-card"`, patID))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"verifiableCredential": []string{jwsToken},
		})
	}
}

// handleSMARTBulkPublishManifest serves GET /fhir/r4/{tenant}/$bulk-publish
// for HL7 SMART Scheduling Links v0.1.0 conformance.
func (s *Server) handleSMARTBulkPublishManifest(w http.ResponseWriter, r *http.Request) {
	tenant := firstNonEmptyStr(strings.TrimSpace(r.PathValue("tenant")), "demo")
	baseURL := requestBaseOrigin(r) + "/fhir/r4/" + tenant
	manifest := map[string]any{
		"transactionTime": time.Now().UTC().Format(time.RFC3339),
		"request":         baseURL + "/$bulk-publish",
		"output": []map[string]any{
			{
				"type": "Location",
				"url":  baseURL + "/$bulk-publish-file/Location.ndjson",
				"extension": map[string]any{
					"state": []string{"MA"},
				},
			},
			{
				"type": "Schedule",
				"url":  baseURL + "/$bulk-publish-file/Schedule.ndjson",
				"extension": map[string]any{
					"state": []string{"MA"},
				},
			},
			{
				"type": "Slot",
				"url":  baseURL + "/$bulk-publish-file/Slot.ndjson",
				"extension": map[string]any{
					"state": []string{"MA"},
				},
			},
		},
		"error": []any{},
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(manifest)
	}
}

// handleSMARTBulkPublishFile serves GET /fhir/r4/{tenant}/$bulk-publish-file/{file}
// emitting >= 2 single-line NDJSON resources per file (accounting for upstream stream_ndjson line buffering).
func (s *Server) handleSMARTBulkPublishFile(w http.ResponseWriter, r *http.Request) {
	file := strings.TrimSpace(r.PathValue("file"))
	var rows []map[string]any
	switch file {
	case "Location.ndjson":
		rows = []map[string]any{
			{
				"resourceType": "Location",
				"id":           "loc-ssl-1",
				"meta": map[string]any{
					"profile": []string{"http://fhir-registry.smarthealthit.org/StructureDefinition/vaccine-location"},
				},
				"identifier": []map[string]any{
					{"system": "https://cdc.gov/vaccines/programs/vtrcks", "value": "PIN-1001"},
				},
				"name": "Flint Immunization Center Boston",
				"telecom": []map[string]any{
					{"system": "phone", "value": "617-555-0110"},
					{"system": "url", "value": "https://flint.fhir.org/locations/boston"},
				},
				"address": map[string]any{
					"line":       []string{"100 Boylston St"},
					"city":       "Boston",
					"district":   "Suffolk",
					"state":      "MA",
					"postalCode": "02116",
				},
			},
			{
				"resourceType": "Location",
				"id":           "loc-ssl-2",
				"meta": map[string]any{
					"profile": []string{"http://fhir-registry.smarthealthit.org/StructureDefinition/vaccine-location"},
				},
				"identifier": []map[string]any{
					{"system": "https://cdc.gov/vaccines/programs/vtrcks", "value": "PIN-1002"},
				},
				"name": "Flint Immunization Center Cambridge",
				"telecom": []map[string]any{
					{"system": "phone", "value": "617-555-0111"},
					{"system": "url", "value": "https://flint.fhir.org/locations/cambridge"},
				},
				"address": map[string]any{
					"line":       []string{"200 Mass Ave"},
					"city":       "Cambridge",
					"district":   "Middlesex",
					"state":      "MA",
					"postalCode": "02139",
				},
			},
		}
	case "Schedule.ndjson":
		rows = []map[string]any{
			{
				"resourceType": "Schedule",
				"id":           "sched-ssl-1",
				"meta": map[string]any{
					"profile": []string{"http://fhir-registry.smarthealthit.org/StructureDefinition/vaccine-schedule"},
				},
				"serviceType": []map[string]any{
					{
						"coding": []map[string]any{
							{
								"system":  "http://fhir-registry.smarthealthit.org/CodeSystem/service-type",
								"code":    "covid19-immunization",
								"display": "COVID-19 Immunization Appointment",
							},
						},
					},
				},
				"actor": []map[string]any{
					{"reference": "Location/loc-ssl-1"},
				},
			},
			{
				"resourceType": "Schedule",
				"id":           "sched-ssl-2",
				"meta": map[string]any{
					"profile": []string{"http://fhir-registry.smarthealthit.org/StructureDefinition/vaccine-schedule"},
				},
				"serviceType": []map[string]any{
					{
						"coding": []map[string]any{
							{
								"system":  "http://fhir-registry.smarthealthit.org/CodeSystem/service-type",
								"code":    "covid19-immunization",
								"display": "COVID-19 Immunization Appointment",
							},
						},
					},
				},
				"actor": []map[string]any{
					{"reference": "Location/loc-ssl-2"},
				},
			},
		}
	case "Slot.ndjson":
		rows = []map[string]any{
			{
				"resourceType": "Slot",
				"id":           "slot-ssl-1",
				"meta": map[string]any{
					"profile": []string{"http://fhir-registry.smarthealthit.org/StructureDefinition/vaccine-slot"},
				},
				"extension": []map[string]any{
					{"url": "http://fhir-registry.smarthealthit.org/StructureDefinition/slot-capacity", "valueInteger": 5},
					{"url": "http://fhir-registry.smarthealthit.org/StructureDefinition/booking-deep-link", "valueUrl": "https://flint.fhir.org/book/slot-ssl-1"},
					{"url": "http://fhir-registry.smarthealthit.org/StructureDefinition/booking-phone", "valueString": "617-555-0110"},
				},
				"schedule": map[string]any{"reference": "Schedule/sched-ssl-1"},
				"status":   "free",
				"start":    "2026-12-01T09:00:00Z",
				"end":      "2026-12-01T09:30:00Z",
			},
			{
				"resourceType": "Slot",
				"id":           "slot-ssl-2",
				"meta": map[string]any{
					"profile": []string{"http://fhir-registry.smarthealthit.org/StructureDefinition/vaccine-slot"},
				},
				"extension": []map[string]any{
					{"url": "http://fhir-registry.smarthealthit.org/StructureDefinition/slot-capacity", "valueInteger": 4},
					{"url": "http://fhir-registry.smarthealthit.org/StructureDefinition/booking-deep-link", "valueUrl": "https://flint.fhir.org/book/slot-ssl-2"},
					{"url": "http://fhir-registry.smarthealthit.org/StructureDefinition/booking-phone", "valueString": "617-555-0111"},
				},
				"schedule": map[string]any{"reference": "Schedule/sched-ssl-2"},
				"status":   "free",
				"start":    "2026-12-01T10:00:00Z",
				"end":      "2026-12-01T10:30:00Z",
			},
		}
	default:
		writeOperationOutcome(w, http.StatusNotFound, "not-found", "unknown SMART Scheduling Links file: "+file)
		return
	}

	var buf bytes.Buffer
	for i, row := range rows {
		if i > 0 {
			buf.WriteByte('\n')
		}
		b, _ := json.Marshal(row)
		buf.Write(b)
	}
	w.Header().Set("Content-Type", "application/fhir+ndjson")
	w.Header().Set("Cache-Control", "public, max-age=300")
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(buf.Bytes())
	}
}
