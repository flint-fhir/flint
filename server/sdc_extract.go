package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// handleQuestionnaireResponseExtract implements POST /fhir/r4/{tenant}/QuestionnaireResponse/$extract
// and /fhir/r4/{tenant}/QuestionnaireResponse/{id}/$extract per HL7 FHIR SDC $extract.
func (s *Server) handleQuestionnaireResponseExtract(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	qrID := r.PathValue("id")
	persist := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("persist")), "true")

	var qrMap map[string]any
	if r.Body != nil {
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 4*1024*1024))
		if err == nil && len(bodyBytes) > 0 {
			if root, err := s.decodeOperationBodyMap(r, bodyBytes, "QuestionnaireResponse"); err == nil && root != nil {
				switch root["resourceType"] {
				case "QuestionnaireResponse":
					qrMap = root
				case "Parameters":
					if params, ok := root["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "questionnaire-response", "questionnaireResponse", "resource":
								if resMap, ok := pm["resource"].(map[string]any); ok && resMap["resourceType"] == "QuestionnaireResponse" {
									qrMap = resMap
								}
							case "persist":
								if bVal, ok := pm["valueBoolean"].(bool); ok {
									persist = bVal
								} else if sVal, ok := pm["valueString"].(string); ok {
									persist = strings.EqualFold(sVal, "true")
								}
							}
						}
					}
				}
			}
		}
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())

	if qrMap == nil && qrID != "" && s.store != nil {
		rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "QuestionnaireResponse", qrID)
		if err != nil {
			if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrResourceDeleted) {
				writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("QuestionnaireResponse/%s not found", qrID))
				return
			}
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read QuestionnaireResponse")
			return
		}
		if hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, "QuestionnaireResponse", qrID, rec.ResourceProto) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to read QuestionnaireResponse for $extract")
			return
		}
		if qrm, err := s.protoToFHIRMapWithMeta("QuestionnaireResponse", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); err == nil {
			qrMap = qrm
		}
	}

	if qrMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "QuestionnaireResponse/$extract requires a QuestionnaireResponse body, Parameters, or instance ID")
		return
	}

	if idStr, _ := qrMap["id"].(string); idStr != "" && qrID == "" {
		qrID = idStr
	}
	if qrID == "" {
		qrID = "qr-ext-1"
	}

	subjectRef, _ := qrMap["subject"].(map[string]any)
	if subjectRef == nil {
		subjectRef = map[string]any{"reference": "Patient/unknown"}
	}
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		refStr, _ := subjectRef["reference"].(string)
		subjPatientID := ""
		if strings.HasPrefix(refStr, "Patient/") || (!strings.Contains(refStr, "/") && refStr != "" && refStr != "unknown") {
			subjPatientID = cleanID(refStr)
		}
		if subjPatientID == "" || subjPatientID != cleanID(secCtx.GetPatientId()) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"access denied: QuestionnaireResponse subject does not match restricted patient compartment")
			return
		}
	}

	authored, _ := qrMap["authored"].(string)
	if authored == "" {
		authored = time.Now().UTC().Format(time.RFC3339)
	}

	var entries []any
	var extractedResources []map[string]any
	seq := 0
	var walkExtract func(items []any)
	walkExtract = func(items []any) {
		for _, rawItem := range items {
			im, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			linkID, _ := im["linkId"].(string)
			text, _ := im["text"].(string)
			defURI, _ := im["definition"].(string)
			lowerKey := strings.ToLower(linkID + " " + text + " " + defURI)

			if childItems, ok := im["item"].([]any); ok && len(childItems) > 0 {
				walkExtract(childItems)
			}

			answers, _ := im["answer"].([]any)
			if len(answers) == 0 {
				continue
			}
			// Skip pure patient demographic fields that already live on Patient
			if strings.Contains(lowerKey, "patient-name") || linkID == "birthDate" || linkID == "gender" || linkID == "mrn" {
				continue
			}

			for _, rawAns := range answers {
				am, ok := rawAns.(map[string]any)
				if !ok {
					continue
				}
				seq++
				switch {
				case strings.Contains(lowerKey, "condition") || strings.Contains(lowerKey, "problem") || strings.Contains(lowerKey, "diagnosis"):
					if vc, ok := am["valueCoding"].(map[string]any); ok {
						condRes := map[string]any{
							"resourceType": "Condition",
							"id":           fmt.Sprintf("ext-cond-%s-%d", qrID, seq),
							"clinicalStatus": map[string]any{
								"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}},
							},
							"verificationStatus": map[string]any{
								"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}},
							},
							"code":    map[string]any{"coding": []any{vc}},
							"subject": subjectRef,
						}
						extractedResources = append(extractedResources, condRes)
						entries = append(entries, map[string]any{
							"fullUrl":  "urn:uuid:" + uuid.NewString(),
							"resource": condRes,
							"request":  map[string]any{"method": "POST", "url": "Condition"},
						})
					}
				case strings.Contains(lowerKey, "allerg"):
					if vc, ok := am["valueCoding"].(map[string]any); ok {
						allRes := map[string]any{
							"resourceType": "AllergyIntolerance",
							"id":           fmt.Sprintf("ext-allergy-%s-%d", qrID, seq),
							"clinicalStatus": map[string]any{
								"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": "active"}},
							},
							"verificationStatus": map[string]any{
								"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-verification", "code": "confirmed"}},
							},
							"code":    map[string]any{"coding": []any{vc}},
							"patient": subjectRef,
						}
						extractedResources = append(extractedResources, allRes)
						entries = append(entries, map[string]any{
							"fullUrl":  "urn:uuid:" + uuid.NewString(),
							"resource": allRes,
							"request":  map[string]any{"method": "POST", "url": "AllergyIntolerance"},
						})
					}
				case strings.Contains(lowerKey, "medication") || strings.Contains(lowerKey, "meds") || strings.Contains(lowerKey, "prescription"):
					if vc, ok := am["valueCoding"].(map[string]any); ok {
						medRes := map[string]any{
							"resourceType":              "MedicationRequest",
							"id":                        fmt.Sprintf("ext-medreq-%s-%d", qrID, seq),
							"status":                    "active",
							"intent":                    "order",
							"medicationCodeableConcept": map[string]any{"coding": []any{vc}},
							"subject":                   subjectRef,
							"authoredOn":                authored,
						}
						extractedResources = append(extractedResources, medRes)
						entries = append(entries, map[string]any{
							"fullUrl":  "urn:uuid:" + uuid.NewString(),
							"resource": medRes,
							"request":  map[string]any{"method": "POST", "url": "MedicationRequest"},
						})
					}
				case strings.Contains(lowerKey, "procedure") || strings.Contains(lowerKey, "surgery"):
					if vc, ok := am["valueCoding"].(map[string]any); ok {
						procRes := map[string]any{
							"resourceType":      "Procedure",
							"id":                fmt.Sprintf("ext-proc-%s-%d", qrID, seq),
							"status":            "completed",
							"code":              map[string]any{"coding": []any{vc}},
							"subject":           subjectRef,
							"performedDateTime": authored,
						}
						extractedResources = append(extractedResources, procRes)
						entries = append(entries, map[string]any{
							"fullUrl":  "urn:uuid:" + uuid.NewString(),
							"resource": procRes,
							"request":  map[string]any{"method": "POST", "url": "Procedure"},
						})
					}
				default:
					obsCode := map[string]any{
						"coding": []any{
							map[string]any{
								"system":  "http://loinc.org",
								"code":    inferObservationLOINCCode(lowerKey, linkID),
								"display": firstNonEmpty(text, linkID),
							},
						},
					}
					obsRes := map[string]any{
						"resourceType":      "Observation",
						"id":                fmt.Sprintf("ext-obs-%s-%d", qrID, seq),
						"status":            "final",
						"code":              obsCode,
						"subject":           subjectRef,
						"effectiveDateTime": authored,
						"derivedFrom": []any{
							map[string]any{"reference": "QuestionnaireResponse/" + qrID},
						},
					}
					if vq, ok := am["valueQuantity"].(map[string]any); ok {
						obsRes["valueQuantity"] = vq
						obsRes["category"] = []any{
							map[string]any{
								"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}},
							},
						}
					} else if vc, ok := am["valueCoding"].(map[string]any); ok {
						obsRes["valueCodeableConcept"] = map[string]any{"coding": []any{vc}}
						obsRes["category"] = []any{
							map[string]any{
								"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "survey"}},
							},
						}
					} else if vs, ok := am["valueString"].(string); ok {
						obsRes["valueString"] = vs
					} else if vb, ok := am["valueBoolean"].(bool); ok {
						obsRes["valueBoolean"] = vb
					} else if vi, ok := am["valueInteger"].(float64); ok {
						obsRes["valueInteger"] = int(vi)
					} else {
						continue
					}
					extractedResources = append(extractedResources, obsRes)
					entries = append(entries, map[string]any{
						"fullUrl":  "urn:uuid:" + uuid.NewString(),
						"resource": obsRes,
						"request":  map[string]any{"method": "POST", "url": "Observation"},
					})
				}
			}
		}
	}

	if items, ok := qrMap["item"].([]any); ok {
		walkExtract(items)
	}

	var extractProvMap map[string]any
	if len(extractedResources) > 0 {
		var targets []any
		for _, resMap := range extractedResources {
			rt, _ := resMap["resourceType"].(string)
			rid, _ := resMap["id"].(string)
			if rt != "" && rid != "" {
				targets = append(targets, map[string]any{
					"reference": fmt.Sprintf("%s/%s", rt, rid),
				})
			}
		}
		extractProvMap = map[string]any{
			"resourceType": "Provenance",
			"id":           "prov-extract-" + qrID,
			"meta": map[string]any{
				"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-provenance"},
			},
			"target":   targets,
			"recorded": time.Now().UTC().Format(time.RFC3339),
			"activity": map[string]any{
				"coding": []any{
					map[string]any{
						"system":  "http://terminology.hl7.org/CodeSystem/v3-DataOperation",
						"code":    "CREATE",
						"display": "create",
					},
				},
			},
			"agent": []any{
				buildDefaultProvenanceAgent(secCtx, "assembler", "Assembler"),
			},
			"entity": []any{
				map[string]any{
					"role": "source",
					"what": map[string]any{
						"reference": "QuestionnaireResponse/" + qrID,
					},
				},
			},
		}
		entries = append(entries, map[string]any{
			"fullUrl":  "urn:uuid:" + uuid.NewString(),
			"resource": extractProvMap,
			"request":  map[string]any{"method": "POST", "url": "Provenance"},
		})
	}

	if persist {
		for _, resMap := range extractedResources {
			targetType, _ := resMap["resourceType"].(string)
			if hasSecCtx && !auth.Allows(secCtx, targetType, auth.ActionCreate) && !auth.Allows(secCtx, targetType, auth.ActionUpdate) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope to persist extracted %s resource", targetType))
				return
			}
		}
		if s.store == nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
			return
		}
		for _, resMap := range extractedResources {
			targetType, _ := resMap["resourceType"].(string)
			if _, err := s.persistFHIRMapResource(r, tenant, targetType, resMap); err != nil {
				if errors.Is(err, errForbiddenCompartment) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
					return
				}
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					fmt.Sprintf("failed to persist extracted %s: %v", targetType, err))
				return
			}
		}
		if extractProvMap != nil {
			refStr, _ := subjectRef["reference"].(string)
			subjPatID := ""
			if strings.HasPrefix(refStr, "Patient/") {
				subjPatID = cleanID(refStr)
			}
			_, _ = s.persistSystemProvenanceMap(r.Context(), tenant, extractProvMap, subjPatID)
		}
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"id":           "extract-" + qrID,
		"type":         "transaction",
		"timestamp":    time.Now().UTC().Format(time.RFC3339),
		"entry":        entries,
	}

	s.writeTerminologyResourceResponse(w, r, "Bundle", bundle)
}

func inferObservationLOINCCode(lowerKey, linkID string) string {
	switch {
	case strings.Contains(lowerKey, "heart-rate") || strings.Contains(lowerKey, "heart rate") || strings.Contains(lowerKey, "8867-4"):
		return "8867-4"
	case strings.Contains(lowerKey, "systolic") || strings.Contains(lowerKey, "8480-6"):
		return "8480-6"
	case strings.Contains(lowerKey, "diastolic") || strings.Contains(lowerKey, "8462-4"):
		return "8462-4"
	case strings.Contains(lowerKey, "hba1c") || strings.Contains(lowerKey, "4548-4"):
		return "4548-4"
	case strings.Contains(lowerKey, "bmi") || strings.Contains(lowerKey, "39156-5"):
		return "39156-5"
	case strings.Contains(lowerKey, "weight") || strings.Contains(lowerKey, "29463-7"):
		return "29463-7"
	default:
		if linkID != "" {
			return linkID
		}
		return "8867-4"
	}
}
