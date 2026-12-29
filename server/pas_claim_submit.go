package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	automq "github.com/flint-fhir/flint/pkg/cdc"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

// handleClaimSubmit implements POST /fhir/r4/{tenant}/Claim/$submit
// per HL7 FHIR R4 and the Da Vinci Prior Authorization Support (PAS) IG.
// It persists the submitted Claim (and any supporting resources when wrapped in a Bundle)
// and generates, persists, and returns a ClaimResponse.
func (s *Server) handleClaimSubmit(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")

	body, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024))
	if err != nil || len(body) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "request body is required for Claim/$submit")
		return
	}

	payload, err := s.decodeOperationBodyMap(r, body, "Claim")
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("malformed payload in Claim/$submit: %v", err))
		return
	}

	var claimMap map[string]any
	var pasReqBundle map[string]any
	var supportingResources []map[string]any

	switch payload["resourceType"] {
	case "Claim":
		claimMap = payload
	case "Bundle":
		pasReqBundle = payload
		if bType, _ := payload["type"].(string); bType != "" && bType != "collection" {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("PAS Claim/$submit Bundle must have type 'collection', got %q", bType))
			return
		}
		claimMap, supportingResources = extractClaimFromBundle(payload)
	case "Parameters":
		if paramsList, ok := payload["parameter"].([]any); ok {
			for _, rawP := range paramsList {
				pm, ok := rawP.(map[string]any)
				if !ok {
					continue
				}
				res, _ := pm["resource"].(map[string]any)
				if res == nil {
					continue
				}
				switch res["resourceType"] {
				case "Claim":
					claimMap = res
				case "Bundle":
					pasReqBundle = res
					claimMap, supportingResources = extractClaimFromBundle(res)
				}
			}
		}
	}

	if claimMap == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"Claim/$submit requires a Claim resource (directly, inside a Bundle, or in a Parameters.resource parameter)")
		return
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		claimPatientID := ""
		if patRef, ok := claimMap["patient"].(map[string]any); ok {
			if refStr, _ := patRef["reference"].(string); refStr != "" {
				claimPatientID = cleanID(refStr)
			}
		}
		if claimPatientID == "" || claimPatientID != cleanID(secCtx.GetPatientId()) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"access denied: Claim patient does not match restricted patient compartment")
			return
		}
	}

	// Verify scopes and compartment rules on any supporting resources from a PAS Bundle before writing
	for _, supRes := range supportingResources {
		supType, _ := supRes["resourceType"].(string)
		if supType == "" || supType == "Claim" {
			continue
		}
		if hasSecCtx {
			if !auth.Allows(secCtx, supType, auth.ActionCreate) && !auth.Allows(secCtx, supType, auth.ActionUpdate) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope to persist supporting %s resource in Claim/$submit Bundle", supType))
				return
			}
			if auth.IsPatientRestricted(secCtx) && !strings.EqualFold(supType, "Patient") && !store.IsPatientCompartmentResourceType(supType) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot create non-compartment supporting resource %s in Claim/$submit",
						secCtx.GetPatientId(), supType))
				return
			}
		}
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}

	// Persist any supporting resources from a PAS Bundle first
	for _, supRes := range supportingResources {
		supType, _ := supRes["resourceType"].(string)
		if supType == "" || supType == "Claim" {
			continue
		}
		if _, err := s.persistFHIRMapResource(r, tenant, supType, supRes); err != nil {
			if errors.Is(err, errForbiddenCompartment) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
				return
			}
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid supporting %s resource: %v", supType, err))
			return
		}
	}

	// Persist the submitted Claim
	claimID, err := s.persistFHIRMapResource(r, tenant, "Claim", claimMap)
	if err != nil {
		if errors.Is(err, errForbiddenCompartment) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
			return
		}
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid Claim resource: %v", err))
		return
	}

	if pasReqBundle != nil {
		respBundle, _, pasCR, _, isPended, _ := s.buildPASResponseBundle(tenant, "submit", pasReqBundle, claimMap, claimID, "", "")
		_, _ = s.persistFHIRMapResource(r, tenant, "ClaimResponse", pasCR)
		if isPended {
			s.schedulePASPendedFinalization(r.Context(), tenant, pasReqBundle, claimMap, claimID)
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Bundle", respBundle)
		return
	}

	useStr, _ := claimMap["use"].(string)
	if useStr == "" {
		useStr = "preauthorization"
	}
	claimType := claimMap["type"]
	if claimType == nil {
		claimType = map[string]any{
			"coding": []any{
				map[string]any{
					"system": "http://terminology.hl7.org/CodeSystem/claim-type",
					"code":   "professional",
				},
			},
		}
	}
	patientRef := claimMap["patient"]
	if patientRef == nil {
		patientRef = map[string]any{"reference": "Patient/unknown"}
	}
	insurerRef := claimMap["insurer"]
	if insurerRef == nil {
		insurerRef = map[string]any{"display": "Flint Health Plan"}
	}

	var responseItems []any
	if items, ok := claimMap["item"].([]any); ok {
		for idx, rawItem := range items {
			im, ok := rawItem.(map[string]any)
			if !ok {
				continue
			}
			seq := idx + 1
			if sNum, ok := im["sequence"].(float64); ok && sNum > 0 {
				seq = int(sNum)
			}
			adjAmount := 100.0
			currency := "USD"
			if net, ok := im["net"].(map[string]any); ok {
				if val, ok := net["value"].(float64); ok {
					adjAmount = val
				}
				if cur, ok := net["currency"].(string); ok && cur != "" {
					currency = cur
				}
			} else if up, ok := im["unitPrice"].(map[string]any); ok {
				if val, ok := up["value"].(float64); ok {
					adjAmount = val
				}
				if cur, ok := up["currency"].(string); ok && cur != "" {
					currency = cur
				}
			}
			responseItems = append(responseItems, map[string]any{
				"itemSequence": seq,
				"adjudication": []any{
					map[string]any{
						"category": map[string]any{
							"coding": []any{
								map[string]any{
									"system":  "http://terminology.hl7.org/CodeSystem/adjudication",
									"code":    "submitted",
									"display": "Submitted Amount",
								},
							},
						},
						"amount": map[string]any{
							"value":    adjAmount,
							"currency": currency,
						},
					},
					map[string]any{
						"category": map[string]any{
							"coding": []any{
								map[string]any{
									"system":  "http://terminology.hl7.org/CodeSystem/adjudication",
									"code":    "benefit",
									"display": "Benefit Amount",
								},
							},
						},
						"amount": map[string]any{
							"value":    adjAmount,
							"currency": currency,
						},
					},
				},
			})
		}
	}

	claimRespID := "claimresp-" + claimID
	claimResp := map[string]any{
		"resourceType": "ClaimResponse",
		"id":           claimRespID,
		"status":       "active",
		"type":         claimType,
		"use":          useStr,
		"patient":      patientRef,
		"created":      time.Now().UTC().Format(time.RFC3339),
		"insurer":      insurerRef,
		"request": map[string]any{
			"reference": "Claim/" + claimID,
		},
		"outcome":     "complete",
		"disposition": "Approved",
		"preAuthRef":  "PA-" + strings.ToUpper(claimID),
	}
	if len(responseItems) > 0 {
		claimResp["item"] = responseItems
	}

	_, _ = s.persistFHIRMapResource(r, tenant, "ClaimResponse", claimResp)

	s.writeOperationResponse(w, r, http.StatusOK, "ClaimResponse", claimResp)
}

func extractClaimFromBundle(bundle map[string]any) (map[string]any, []map[string]any) {
	var claimMap map[string]any
	var supporting []map[string]any
	if entries, ok := bundle["entry"].([]any); ok {
		for _, rawE := range entries {
			em, ok := rawE.(map[string]any)
			if !ok {
				continue
			}
			res, ok := em["resource"].(map[string]any)
			if !ok {
				continue
			}
			if res["resourceType"] == "Claim" && claimMap == nil {
				claimMap = res
			} else {
				supporting = append(supporting, res)
			}
		}
	}
	return claimMap, supporting
}

func (s *Server) persistFHIRMapResource(r *http.Request, tenant, resType string, resMap map[string]any) (string, error) {
	md, ok := s.protoRegistry[resType]
	if !ok {
		return "", fmt.Errorf("resource type %s not registered", resType)
	}
	resID, _ := resMap["id"].(string)
	if resID == "" {
		resID = generateID()
		resMap["id"] = resID
	}
	rawJSON, err := json.Marshal(resMap)
	if err != nil {
		return "", err
	}
	if s.validator != nil {
		outcome := s.validator.ValidateJSON(resType, rawJSON)
		if !outcome.IsValid() {
			return "", fmt.Errorf("validation failed for %s/%s", resType, resID)
		}
	}
	normalizedBody, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON)
	if err != nil {
		return "", err
	}
	msg := dynamicpb.NewMessage(md)
	unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := unmarshaler.Unmarshal(normalizedBody, msg); err != nil {
		return "", err
	}
	setProtoResourceID(msg, resID)
	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		return "", err
	}
	var idx *store.SearchIndexes
	if extractor, ok := s.extractors[resType]; ok {
		idx, _ = extractor(tenant, resID, protoBytes)
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if s.isResourceTypeDenied(resType) {
			return "", fmt.Errorf("%w: resource type %s is disabled by server security policy", errForbiddenCompartment, resType)
		}
		if !auth.Allows(secCtx, resType, auth.ActionCreate) && !auth.Allows(secCtx, resType, auth.ActionUpdate) {
			return "", fmt.Errorf("%w: insufficient scope to write %s", errForbiddenCompartment, resType)
		}
		if err := s.enforceWriteBoundary(r.Context(), secCtx, tenant, resType, msg, protoBytes, nil, nil); err != nil {
			return "", err
		}
		if auth.IsPatientRestricted(secCtx) {
			allowedPatientID := cleanID(secCtx.GetPatientId())
			if strings.EqualFold(resType, "Patient") || store.IsPatientCompartmentResourceType(resType) {
				if !store.IndexesBelongToPatientCompartment(resType, resID, idx, allowedPatientID) {
					return "", fmt.Errorf("%w: %s/%s does not belong to restricted patient compartment %s",
						errForbiddenCompartment, resType, resID, allowedPatientID)
				}
				if s.store != nil {
					exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), tenant, resType, resID, allowedPatientID)
					if err != nil {
						return "", err
					}
					if exists && !allowed {
						return "", fmt.Errorf("%w: cannot overwrite existing %s/%s belonging to another patient",
							errForbiddenCompartment, resType, resID)
					}
				}
			} else if resType != "Bundle" {
				return "", fmt.Errorf("%w: patient-scoped token (%s) cannot persist non-compartment resource %s/%s",
					errForbiddenCompartment, secCtx.GetPatientId(), resType, resID)
			}
		}
		if resType != "ClaimResponse" && !auth.Allows(secCtx, resType, auth.ActionUpdate) && s.store != nil {
			if rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID); err == nil && rec != nil && !rec.IsDeleted {
				return "", fmt.Errorf("%w: cannot overwrite existing %s/%s without update scope",
					errForbiddenCompartment, resType, resID)
			}
		}
	}

	rec, err := s.store.WriteResourceWithMeta(r.Context(), store.ResourceInput{
		TenantID:      tenant,
		ResType:       resType,
		ResID:         resID,
		ResourceProto: protoBytes,
		SearchIndexes: idx,
	})
	if err != nil {
		return "", err
	}
	s.publishCDC(r.Context(), automq.Message{
		TenantID:  tenant,
		ResType:   resType,
		ResID:     resID,
		ProtoData: rec.ResourceProto,
		Op:        "U",
	})
	return resID, nil
}
