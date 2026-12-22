package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/audit"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/pkg/fhirxml"
	"github.com/flint-fhir/flint/pkg/validation"
	"github.com/flint-fhir/flint/store"
)

// handleValidate handles POST /{tenant}/{resourceType}/$validate, POST /{tenant}/$validate,
// and GET/POST /{tenant}/{resourceType}/{id}/$validate.
// Validates the target resource against FHIR R4 StructureDefinitions, ValueSets,
// optional $validate mode (create/update/delete), and US Core v6.1.0/v7.0.0 profiles
// without persisting to the database, returning an OperationOutcome (JSON or binary Proto3).
func (s *Server) handleValidate(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := strings.TrimSpace(r.PathValue("resourceType"))
	if strings.HasPrefix(resType, "$") {
		resType = ""
	}
	resID := strings.TrimSpace(r.PathValue("id"))
	q := r.URL.Query()

	var profiles []string
	for _, p := range q["profile"] {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			profiles = append(profiles, trimmed)
		}
	}
	mode := strings.TrimSpace(q.Get("mode"))

	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(io.LimitReader(r.Body, 10*1024*1024)) // 10MB max
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeInvalid, "failed to read body")
			return
		}
	}

	var targetMap map[string]any
	var targetJSON []byte

	unwrapValidateParameters := func(rootMap map[string]any) {
		if rootType, _ := rootMap["resourceType"].(string); rootType == "Parameters" {
			foundResourceParam := false
			if params, ok := rootMap["parameter"].([]any); ok {
				for _, p := range params {
					pMap, ok := p.(map[string]any)
					if !ok {
						continue
					}
					pName, _ := pMap["name"].(string)
					switch pName {
					case "resource":
						if resObj, ok := pMap["resource"].(map[string]any); ok {
							targetMap = resObj
							foundResourceParam = true
						}
					case "profile":
						for _, k := range []string{"valueUri", "valueCanonical", "valueString", "valueCode"} {
							if v, ok := pMap[k].(string); ok && strings.TrimSpace(v) != "" {
								profiles = append(profiles, strings.TrimSpace(v))
								break
							}
						}
					case "mode":
						if mode == "" {
							for _, k := range []string{"valueCode", "valueString"} {
								if v, ok := pMap[k].(string); ok && strings.TrimSpace(v) != "" {
									mode = strings.TrimSpace(v)
									break
								}
							}
						}
					}
				}
			}
			if !foundResourceParam {
				if strings.EqualFold(resType, "Parameters") {
					targetMap = rootMap
				} else if resID != "" {
					targetMap = nil
				} else {
					targetMap = rootMap
				}
			}
			return
		}
		targetMap = rootMap
	}

	if isProtoContentType(r) {
		if len(body) > 0 {
			protoType := resType
			if protoType == "" {
				protoType = strings.TrimSpace(q.Get("resourceType"))
			}
			if protoType == "" {
				protoType = strings.TrimSpace(q.Get("type"))
			}
			if protoType == "" {
				protoType = "Parameters"
			}
			md, ok := s.protoRegistry[protoType]
			if !ok {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeNotSupported,
					fmt.Sprintf("unsupported FHIR resourceType %q for $validate", protoType))
				return
			}
			msg := dynamicpb.NewMessage(md)
			if err := proto.Unmarshal(body, msg); err != nil {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeStructure,
					fmt.Sprintf("invalid FHIR Protobuf wire payload: %v", err))
				return
			}
			rootMap, err := fhirutil.ProtoBytesToFHIRMap(md, protoType, body, 0, time.Time{})
			if err != nil {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeStructure,
					fmt.Sprintf("failed to decode FHIR Protobuf wire payload: %v", err))
				return
			}
			if protoType != "Parameters" && len(rootMap) <= 1 {
				if paramMD, ok := s.protoRegistry["Parameters"]; ok {
					if pMap, pErr := fhirutil.ProtoBytesToFHIRMap(paramMD, "Parameters", body, 0, time.Time{}); pErr == nil {
						if params, ok := pMap["parameter"].([]any); ok && len(params) > 0 {
							rootMap = pMap
						}
					}
				}
			} else if protoType == "Parameters" {
				hasNamedParam := false
				if params, ok := rootMap["parameter"].([]any); ok {
					for _, p := range params {
						if pm, ok := p.(map[string]any); ok {
							if n, _ := pm["name"].(string); strings.TrimSpace(n) != "" && len(pm) >= 2 {
								hasNamedParam = true
								break
							}
						}
					}
				}
				if !hasNamedParam {
					if patMD, ok := s.protoRegistry["Patient"]; ok {
						if patMap, pErr := fhirutil.ProtoBytesToFHIRMap(patMD, "Patient", body, 0, time.Time{}); pErr == nil && len(patMap) > 1 {
							rootMap = patMap
						}
					}
				}
			}
			unwrapValidateParameters(rootMap)
		}
	} else if isXMLContentType(r) {
		if len(bytes.TrimSpace(body)) > 0 {
			rootMap, xmlErr := fhirxml.UnmarshalFHIRMap(body)
			if xmlErr != nil {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeStructure, fmt.Sprintf("malformed XML: %v", xmlErr))
				return
			}
			unwrapValidateParameters(rootMap)
		}
	} else {
		targetJSON = bytes.TrimSpace(body)
		if len(targetJSON) > 0 {
			var rootMap map[string]any
			if err := json.Unmarshal(targetJSON, &rootMap); err != nil {
				writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeStructure, fmt.Sprintf("malformed JSON: %v", err))
				return
			}
			unwrapValidateParameters(rootMap)
		}
	}

	// Instance-level $validate (GET/POST /{tenant}/{resourceType}/{id}/$validate without an inline resource body):
	// load the stored resource from Postgres and validate it against the requested profile/mode.
	if len(targetMap) == 0 && resID != "" && resType != "" {
		if s.store == nil {
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", "operational store is not configured")
			return
		}
		rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
		if errors.Is(err, store.ErrNotFound) {
			writeValidateErrorOutcome(w, r, http.StatusNotFound, "not-found",
				fmt.Sprintf("%s/%s not found", resType, resID))
			return
		}
		if errors.Is(err, store.ErrResourceDeleted) {
			writeValidateErrorOutcome(w, r, http.StatusGone, "deleted",
				fmt.Sprintf("%s/%s has been deleted", resType, resID))
			return
		}
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", "failed to read resource for $validate")
			return
		}
		rm, err := s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if err != nil {
			writeValidateErrorOutcome(w, r, http.StatusInternalServerError, "exception", "failed to decode resource for $validate")
			return
		}
		targetMap = rm
	}

	if len(targetMap) == 0 {
		writeValidateErrorOutcome(w, r, http.StatusBadRequest, validation.CodeRequired, "empty request body for $validate")
		return
	}

	if s.validator == nil {
		outcome := validation.NewOutcome()
		writeValidationOutcome(w, r, outcome, http.StatusOK)
		return
	}

	var outcome *validation.Outcome
	if pv, ok := s.validator.(validation.ProfileValidator); ok {
		outcome = pv.ValidateResourceWithProfiles(resType, targetMap, profiles, mode)
	} else {
		outcome = s.validator.ValidateResource(resType, targetMap)
	}

	if resID != "" {
		if bodyID, ok := targetMap["id"].(string); ok && strings.TrimSpace(bodyID) != "" && bodyID != resID {
			outcome.AddError(validation.CodeInvariant,
				fmt.Sprintf("Resource id %q does not match instance endpoint id %q", bodyID, resID),
				resType+".id")
		}
	}

	effectiveType := resType
	if effectiveType == "" {
		effectiveType, _ = targetMap["resourceType"].(string)
	}
	if effectiveType == "Subscription" {
		subBytes := targetJSON
		if len(subBytes) == 0 {
			subBytes, _ = json.Marshal(targetMap)
		}
		if err := s.validateSubscriptionResourceJSON("Subscription", subBytes); err != nil {
			outcome.AddError(validation.CodeValue, err.Error(), "Subscription")
		}
	}

	writeValidationOutcome(w, r, outcome, http.StatusOK)
}

// generateID creates a collision-free unique ID for resources and audit events.
func generateID() string {
	return fmt.Sprintf("%d-%d", time.Now().UnixNano(), idSeq.Add(1))
}

// handleReadAuditEvent handles GET /{tenant}/AuditEvent/{id}.
func (s *Server) handleReadAuditEvent(w http.ResponseWriter, r *http.Request) {
	if s.auditRecorder == nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", "AuditEvent recorder not configured")
		return
	}
	tenant := r.PathValue("tenant")
	auditID := r.PathValue("id")

	rec, err := s.auditRecorder.Read(r.Context(), tenant, auditID)
	if err != nil {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("AuditEvent/%s not found", auditID))
		return
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if cleanID(rec.AgentPatient) != cleanID(secCtx.GetPatientId()) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot read AuditEvent/%s outside patient compartment",
					secCtx.GetPatientId(), auditID))
			return
		}
	}

	s.writeOperationResponse(w, r, http.StatusOK, "AuditEvent", audit.ToFHIRResource(*rec))
}

// handleSearchAuditEvents handles GET /{tenant}/AuditEvent?{params}.
func (s *Server) handleSearchAuditEvents(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	q := r.URL.Query()

	params := store.AuditQueryParams{
		TenantID:     tenant,
		Action:       q.Get("action"),
		SubtypeCode:  q.Get("subtype"),
		Outcome:      q.Get("outcome"),
		AgentSubject: q.Get("agent"),
		AgentPatient: q.Get("patient"),
		EntityType:   q.Get("entity-type"),
		EntityID:     q.Get("entity-id"),
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		allowedPatientID := cleanID(secCtx.GetPatientId())
		if params.AgentPatient != "" && cleanID(params.AgentPatient) != allowedPatientID {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot query AuditEvents for patient %s",
					secCtx.GetPatientId(), params.AgentPatient))
			return
		}
		params.AgentPatient = allowedPatientID
	}
	if entityRef := q.Get("entity"); entityRef != "" {
		if parts := strings.SplitN(entityRef, "/", 2); len(parts) == 2 {
			params.EntityType = parts[0]
			params.EntityID = parts[1]
		} else {
			params.EntityID = entityRef
		}
	}
	if v := strings.TrimSpace(q.Get("_count")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n <= 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _count parameter %q: must be a positive integer", v))
			return
		}
		params.Count = n
	}
	if v := strings.TrimSpace(q.Get("_offset")); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid _offset parameter %q: must be a non-negative integer", v))
			return
		}
		params.Offset = n
	}

	var records []store.AuditRecord
	var total int
	if s.auditRecorder != nil {
		var err error
		records, total, err = s.auditRecorder.Query(r.Context(), params)
		if err != nil {
			s.logger.Error("query audit events", "error", err, "tenant", tenant)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to query AuditEvents")
			return
		}
	}

	entries := make([]any, 0, len(records))
	for _, rec := range records {
		entries = append(entries, map[string]any{
			"fullUrl":  fmt.Sprintf("AuditEvent/%s", rec.AuditID),
			"resource": audit.ToFHIRResource(rec),
			"search": map[string]any{
				"mode": "match",
			},
		})
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "searchset",
		"total":        total,
		"entry":        entries,
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

// handleAuditVerifyIntegrity handles GET/POST /fhir/r4/{tenant}/AuditEvent/$verify-integrity
// per HIPAA 45 CFR §164.312(b) and ONC §170.315(d)(2)/(d)(3) tamper-evident audit log verification.
func (s *Server) handleAuditVerifyIntegrity(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	var records []store.AuditRecord
	var total int
	if s.auditRecorder != nil {
		var err error
		records, total, err = s.auditRecorder.Query(r.Context(), store.AuditQueryParams{
			TenantID: tenant,
			Count:    1000,
		})
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to query AuditEvents for integrity verification")
			return
		}
	}

	chainHead, verifiedCount, chainEntries, valid := audit.VerifyAuditChain(records)
	params := []map[string]any{
		{
			"name":         "verified",
			"valueBoolean": valid,
		},
		{
			"name":        "algorithm",
			"valueString": "SHA-256-HASH-CHAIN",
		},
		{
			"name":        "regulatoryStandard",
			"valueString": "HIPAA 45 CFR §164.312(b) / ONC 45 CFR §170.315(d)(2)-(d)(3)",
		},
		{
			"name":         "totalRecords",
			"valueInteger": total,
		},
		{
			"name":         "verifiedCount",
			"valueInteger": verifiedCount,
		},
		{
			"name":        "chainHeadDigest",
			"valueString": chainHead,
		},
	}
	if len(chainEntries) > 0 {
		latest := chainEntries[len(chainEntries)-1]
		if latestID, ok := latest["auditId"].(string); ok && latestID != "" {
			params = append(params, map[string]any{
				"name":        "latestAuditId",
				"valueString": latestID,
			})
		}
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    params,
	})
}
