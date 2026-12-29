package server

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/flint-fhir/flint/pkg/auth"
	automq "github.com/flint-fhir/flint/pkg/cdc"
	"github.com/flint-fhir/flint/store"
)

// handlePatientPurge handles POST /fhir/r4/{tenant}/Patient/{id}/$purge.
// Atomically deletes (or physically expunges when expunge=true) the target Patient and all clinical
// resources in their Patient compartment, leaving shared non-compartment resources untouched.
func (s *Server) handlePatientPurge(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")
	patientID := cleanID(r.PathValue("id"))
	if patientID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "missing Patient ID for $purge")
		return
	}

	hardExpunge := strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("expunge")), "true")
	if r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
		if err == nil && len(bytes.TrimSpace(body)) > 0 {
			if root, err := s.decodeOperationBodyMap(r, body, "Parameters"); err == nil {
				if params, ok := root["parameter"].([]any); ok {
					for _, p := range params {
						pm, ok := p.(map[string]any)
						if !ok {
							continue
						}
						if name, _ := pm["name"].(string); name == "expunge" {
							if bVal, ok := pm["valueBoolean"].(bool); ok {
								hardExpunge = bVal
							}
						}
					}
				}
			}
		}
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, "Patient"); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
		if hardExpunge && auth.IsPatientRestricted(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token cannot invoke physical hard-expunge $purge")
			return
		}
	}

	setAuditPatientID(r.Context(), patientID)
	purged, err := s.store.PurgePatientCompartment(r.Context(), tenant, patientID, hardExpunge)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Patient/%s not found", patientID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("Patient/%s has already been deleted", patientID))
		return
	}
	if err != nil {
		s.logger.Error("patient purge failed", "error", err, "tenant", tenant, "patientId", patientID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to purge patient compartment")
		return
	}

	cdcMsgs := make([]automq.Message, 0, len(purged))
	for _, rec := range purged {
		cdcMsgs = append(cdcMsgs, automq.Message{
			TenantID: tenant,
			ResType:  rec.ResType,
			ResID:    rec.ResID,
			Op:       "D",
		})
	}
	s.publishCDC(r.Context(), cdcMsgs...)

	modeLabel := "soft-deleted"
	if hardExpunge {
		modeLabel = "physically expunged"
	}
	s.writeOperationResponse(w, r, http.StatusOK, "OperationOutcome", map[string]any{
		"resourceType": "OperationOutcome",
		"issue": []map[string]any{
			{
				"severity":    "information",
				"code":        "informational",
				"diagnostics": fmt.Sprintf("Purged %d resource(s) from Patient/%s compartment (%s)", len(purged), patientID, modeLabel),
			},
		},
	})
}

// handleExpunge handles POST /fhir/r4/{tenant}/$expunge, POST /fhir/r4/{tenant}/{resourceType}/$expunge,
// and POST /fhir/r4/{tenant}/{resourceType}/{id}/$expunge.
func (s *Server) handleExpunge(w http.ResponseWriter, r *http.Request) {
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}
	tenant := r.PathValue("tenant")
	resType := strings.TrimSpace(r.PathValue("resourceType"))
	resID := strings.TrimSpace(r.PathValue("id"))

	if resType != "" {
		if _, ok := s.protoRegistry[resType]; !ok {
			writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
				fmt.Sprintf("resource type %q not registered", resType))
			return
		}
	}

	q := r.URL.Query()
	params := store.ExpungeParams{
		TenantID:                tenant,
		ResType:                 resType,
		ResID:                   resID,
		ExpungeDeletedResources: strings.EqualFold(strings.TrimSpace(q.Get("expungeDeletedResources")), "true"),
		ExpungePreviousVersions: strings.EqualFold(strings.TrimSpace(q.Get("expungePreviousVersions")), "true"),
		ExpungeEverything:       strings.EqualFold(strings.TrimSpace(q.Get("expungeEverything")), "true"),
	}
	if limStr := strings.TrimSpace(q.Get("limit")); limStr != "" {
		if n, err := strconv.Atoi(limStr); err == nil && n > 0 {
			params.Limit = n
		}
	}

	if r.Body != nil && r.ContentLength != 0 {
		body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024))
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read $expunge request body")
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			root, err := s.decodeOperationBodyMap(r, body, "Parameters")
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("invalid body in $expunge request: %v", err))
				return
			}
			if rt, _ := root["resourceType"].(string); rt != "" && rt != "Parameters" {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					fmt.Sprintf("$expunge POST body must be a FHIR Parameters resource (got %q)", rt))
				return
			}
			if paramList, ok := root["parameter"].([]any); ok {
				for _, p := range paramList {
					pm, ok := p.(map[string]any)
					if !ok {
						continue
					}
					name, _ := pm["name"].(string)
					switch name {
					case "expungeDeletedResources":
						if bVal, ok := pm["valueBoolean"].(bool); ok {
							params.ExpungeDeletedResources = bVal
						}
					case "expungePreviousVersions":
						if bVal, ok := pm["valueBoolean"].(bool); ok {
							params.ExpungePreviousVersions = bVal
						}
					case "expungeEverything":
						if bVal, ok := pm["valueBoolean"].(bool); ok {
							params.ExpungeEverything = bVal
						}
					case "limit":
						if fVal, ok := pm["valueInteger"].(float64); ok && int(fVal) > 0 {
							params.Limit = int(fVal)
						}
					}
				}
			}
		}
	}

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		targetType := resType
		if targetType == "" {
			targetType = "*"
		}
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, targetType); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	expungedCount, err := s.store.ExpungeResources(r.Context(), params)
	if err != nil {
		s.logger.Error("expunge failed", "error", err, "tenant", tenant, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to execute $expunge")
		return
	}

	s.writeOperationResponse(w, r, http.StatusOK, "OperationOutcome", map[string]any{
		"resourceType": "OperationOutcome",
		"issue": []map[string]any{
			{
				"severity":    "information",
				"code":        "informational",
				"diagnostics": fmt.Sprintf("Expunged %d record(s)", expungedCount),
			},
		},
	})
}
