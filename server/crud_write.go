package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	automq "github.com/flint-fhir/flint/pkg/cdc"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

// handleCreate handles POST /{resourceType} — create a FHIR resource.
// Accepts FHIR JSON (standard flat R4 JSON or google/fhir protojson), converts to proto, stores in Postgres.
func (s *Server) handleCreate(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	s.recordTenantFHIRBaseURL(r, tenant)

	md, ok := s.protoRegistry[resType]
	if !ok {
		writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
			fmt.Sprintf("resource type %s not registered", resType))
		return
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok {
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	provSpec, err := parseXProvenanceHeader(r)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	// Read request body
	body, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024)) // 10MB max
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read body")
		return
	}

	msg := dynamicpb.NewMessage(md)
	if isProtoContentType(r) {
		if len(body) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "empty protobuf request body")
			return
		}
		if err := proto.Unmarshal(body, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR Protobuf wire payload: %v", err))
			return
		}
	} else {
		if isXMLContentType(r) {
			decodedJSON, xmlErr := decodeXMLBodyToFHIRJSON(body, resType)
			if xmlErr != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure",
					fmt.Sprintf("invalid FHIR XML: %v", xmlErr))
				return
			}
			body = decodedJSON
		}
		resolvedBody, refStatus, refErr := s.resolveConditionalReferencesInJSON(r.Context(), tenant, body, nil)
		if refErr != nil {
			writeOperationOutcome(w, refStatus, conditionalRefOutcomeCode(refStatus), refErr.Error())
			return
		}
		body = resolvedBody

		// Validate against FHIR R4 StructureDefinitions and ValueSets if validator configured
		if s.validator != nil {
			outcome := s.validator.ValidateJSON(resType, body)
			if !outcome.IsValid() {
				outcome.WriteHTTP(w, http.StatusBadRequest)
				return
			}
		}

		if err := s.validateSubscriptionResourceJSON(resType, body); err != nil {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "security", err.Error())
			return
		}
		body = normalizeSubscriptionOnWrite(resType, body)

		// Normalize standard flat HL7 FHIR R4 JSON to google/fhir protojson shape
		normalizedBody, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, body)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR JSON: %v", err))
			return
		}

		// Unmarshal JSON → proto
		unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
		if err := unmarshaler.Unmarshal(normalizedBody, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR JSON: %v", err))
			return
		}
	}

	// Extract resource ID from the proto
	resID := extractProtoResourceID(msg)
	if resID == "" {
		// Generate a unique ID if none provided
		resID = generateID()
		setProtoResourceID(msg, resID)
	}

	// Marshal proto → bytes for storage
	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception",
			"failed to encode resource")
		return
	}

	s.syncSearchParameterOnWrite(resType, resID, body)

	// Extract search indexes if available
	var idx *store.SearchIndexes
	if extractor, ok := s.extractors[resType]; ok {
		var extractErr error
		idx, extractErr = extractor(tenant, resID, protoBytes)
		if extractErr != nil {
			s.logger.Warn("index extraction failed, storing without indexes",
				"type", resType, "id", resID, "error", extractErr)
		}
	}
	if strings.EqualFold(resType, "Provenance") {
		s.enrichProvenancePatientIndex(r.Context(), tenant, resID, idx)
	}
	setAuditPatientID(r.Context(), extractPatientIDFromIndexes(resType, resID, idx))

	// Enforce patient compartment isolation on incoming resource payload
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if strings.EqualFold(resType, "Patient") || store.IsPatientCompartmentResourceType(resType) {
			if !store.IndexesBelongToPatientCompartment(resType, resID, idx, cleanID(secCtx.GetPatientId())) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot create %s outside patient compartment",
						secCtx.GetPatientId(), resType))
				return
			}
		}
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok {
		if wbErr := s.enforceWriteBoundary(r.Context(), secCtx, tenant, resType, msg, protoBytes, nil, nil); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	if refErr := s.verifyWriteReferences(r, tenant, resType, resID, msg, protoBytes, idx, nil, nil); refErr != nil {
		statusCode, issueCode := referenceCheckOutcome(refErr)
		writeOperationOutcome(w, statusCode, issueCode, refErr.Error())
		return
	}

	input := store.ResourceInput{
		TenantID:      tenant,
		ResType:       resType,
		ResID:         resID,
		ResourceProto: protoBytes,
		SearchIndexes: idx,
		CreateOnly:    true,
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "transient", "persistence store not configured")
		return
	}

	// Evaluate Conditional Create (If-None-Exist header) atomically per FHIR R4 3.1.0.5.1
	if ifNoneExist := strings.TrimSpace(r.Header.Get("If-None-Exist")); ifNoneExist != "" {
		condParams, err := store.ParseIfNoneExist(tenant, resType, ifNoneExist)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
			return
		}
		if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
			if err := validateAndScopeIfNoneExistForPatient(&condParams, resType, cleanID(secCtx.GetPatientId()), secCtx.GetPatientId()); err != nil {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
				return
			}
		}

		rec, created, err := s.store.ConditionalCreateResource(r.Context(), input, condParams)
		if errors.Is(err, store.ErrPreconditionFailed) {
			writeOperationOutcome(w, http.StatusPreconditionFailed, "duplicate", err.Error())
			return
		}
		if errors.Is(err, store.ErrResourceAlreadyExists) {
			writeOperationOutcome(w, http.StatusConflict, "duplicate", err.Error())
			return
		}
		if err != nil {
			if s.logger != nil {
				s.logger.Error("conditional create", "error", err, "type", resType)
			}
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "conditional create failed")
			return
		}
		if created {
			s.publishCDC(r.Context(), automq.Message{
				TenantID:  tenant,
				ResType:   resType,
				ResID:     rec.ResID,
				ProtoData: rec.ResourceProto,
				Op:        "U",
			})
			s.dispatchSubscriptions(r.Context(), tenant, resType, rec.ResID, rec.ResourceProto, rec.ResVersion, rec.LastUpdated, idx)
			s.recordAutoProvenance(r, w, tenant, resType, rec.ResID, rec.ResVersion, idx, provSpec)
		}
		w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, rec.ResID))
		w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
		w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
		status := http.StatusOK
		if created {
			status = http.StatusCreated
		}
		s.writeResourceWriteResponse(w, r, status, md, resType, rec.ResID, rec.ResVersion, rec.LastUpdated, rec.ResourceProto, body)
		return
	}

	// Store in Postgres (CreateOnly = true ensures POST does not overwrite existing active resources)
	rec, err := s.store.WriteResourceWithMeta(r.Context(), input)
	if errors.Is(err, store.ErrResourceAlreadyExists) {
		writeOperationOutcome(w, http.StatusConflict, "duplicate", err.Error())
		return
	}
	if err != nil {
		if s.logger != nil {
			s.logger.Error("create resource", "error", err, "type", resType, "id", resID)
		}
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to store resource")
		return
	}

	s.publishCDC(r.Context(), automq.Message{
		TenantID:  tenant,
		ResType:   resType,
		ResID:     resID,
		ProtoData: rec.ResourceProto,
		Op:        "U",
	})
	s.dispatchSubscriptions(r.Context(), tenant, resType, resID, rec.ResourceProto, rec.ResVersion, rec.LastUpdated, idx)
	s.recordAutoProvenance(r, w, tenant, resType, resID, rec.ResVersion, idx, provSpec)

	// Return the serialized resource (or Prefer representation/minimal/OperationOutcome) with 201 Created, Location, ETag, and Last-Modified
	w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, resID))
	w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
	w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
	s.writeResourceWriteResponse(w, r, http.StatusCreated, md, resType, resID, rec.ResVersion, rec.LastUpdated, rec.ResourceProto, body)
}

func validateAndScopeIfNoneExistForPatient(condParams *store.SearchParams, resType, allowedPatientID, rawPatientID string) error {
	if allowedPatientID == "" {
		return fmt.Errorf("patient-scoped token is missing required patient_id claim")
	}
	if strings.EqualFold(resType, "Patient") {
		if condParams.ID != "" {
			for part := range strings.SplitSeq(condParams.ID, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
					return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist for patient %s", rawPatientID, trimmed)
				}
			}
		}
		condParams.ID = allowedPatientID
		return nil
	}
	if store.IsPatientCompartmentResourceType(resType) {
		if condParams.References == nil {
			condParams.References = make(map[string]string)
		}
		if pRef := condParams.References["patient"]; pRef != "" {
			for part := range strings.SplitSeq(pRef, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
					return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist for patient %s", rawPatientID, trimmed)
				}
			}
		}
		if sRef := condParams.References["subject"]; sRef != "" {
			for part := range strings.SplitSeq(sRef, ",") {
				if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
					return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist for subject %s", rawPatientID, trimmed)
				}
			}
		}
		for _, ch := range condParams.Chained {
			if (ch.RefParam == "patient" || ch.RefParam == "subject") && ch.TargetParam == "_id" {
				for part := range strings.SplitSeq(ch.Value, ",") {
					if trimmed := strings.TrimSpace(part); trimmed != "" && cleanID(trimmed) != allowedPatientID {
						return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist for %s._id=%s", rawPatientID, ch.RefParam, trimmed)
					}
				}
			}
		}
		condParams.References["patient"] = "Patient/" + allowedPatientID
		if condParams.References["subject"] != "" {
			condParams.References["subject"] = "Patient/" + allowedPatientID
		}
		return nil
	}
	return fmt.Errorf("patient-scoped token (%s) cannot evaluate If-None-Exist on non-compartment resource %s", rawPatientID, resType)
}

// handleUpdate handles PUT /{resourceType}/{id} — update or create-on-update a FHIR resource.
// Supports optimistic concurrency control via the If-Match header (returning 412 Precondition Failed on conflict).
func (s *Server) handleUpdate(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")
	s.recordTenantFHIRBaseURL(r, tenant)

	md, ok := s.protoRegistry[resType]
	if !ok {
		writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
			fmt.Sprintf("resource type %s not registered", resType))
		return
	}
	if secCtx, ok := auth.FromContext(r.Context()); ok {
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	provSpec, err := parseXProvenanceHeader(r)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	expectedVersion := 0
	if ifMatch := strings.TrimSpace(r.Header.Get("If-Match")); ifMatch != "" {
		v, err := store.ParseETagVersion(ifMatch)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid If-Match header %q", ifMatch))
			return
		}
		expectedVersion = v
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024)) // 10MB max
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read body")
		return
	}

	msg := dynamicpb.NewMessage(md)
	if isProtoContentType(r) {
		if len(body) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid", "empty protobuf request body")
			return
		}
		if err := proto.Unmarshal(body, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR Protobuf wire payload: %v", err))
			return
		}
	} else {
		if isXMLContentType(r) {
			decodedJSON, xmlErr := decodeXMLBodyToFHIRJSON(body, resType)
			if xmlErr != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure",
					fmt.Sprintf("invalid FHIR XML: %v", xmlErr))
				return
			}
			body = decodedJSON
		}
		resolvedBody, refStatus, refErr := s.resolveConditionalReferencesInJSON(r.Context(), tenant, body, nil)
		if refErr != nil {
			writeOperationOutcome(w, refStatus, conditionalRefOutcomeCode(refStatus), refErr.Error())
			return
		}
		body = resolvedBody

		if s.validator != nil {
			outcome := s.validator.ValidateJSON(resType, body)
			if !outcome.IsValid() {
				outcome.WriteHTTP(w, http.StatusBadRequest)
				return
			}
		}

		if err := s.validateSubscriptionResourceJSON(resType, body); err != nil {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "security", err.Error())
			return
		}
		body = normalizeSubscriptionOnWrite(resType, body)

		normalizedBody, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, body)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR JSON: %v", err))
			return
		}

		unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
		if err := unmarshaler.Unmarshal(normalizedBody, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid FHIR JSON: %v", err))
			return
		}
	}

	bodyID := extractProtoResourceID(msg)
	if bodyID != "" && bodyID != resID {
		writeOperationOutcome(w, http.StatusBadRequest, "invariant",
			fmt.Sprintf("resource id %q in body does not match URL id %q", bodyID, resID))
		return
	}
	if bodyID == "" {
		setProtoResourceID(msg, resID)
	}

	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to encode resource")
		return
	}

	s.syncSearchParameterOnWrite(resType, resID, body)

	var idx *store.SearchIndexes
	if extractor, ok := s.extractors[resType]; ok {
		var extractErr error
		idx, extractErr = extractor(tenant, resID, protoBytes)
		if extractErr != nil {
			s.logger.Warn("index extraction failed on update, storing without indexes",
				"type", resType, "id", resID, "error", extractErr)
		}
	}
	if strings.EqualFold(resType, "Provenance") {
		s.enrichProvenancePatientIndex(r.Context(), tenant, resID, idx)
	}
	setAuditPatientID(r.Context(), extractPatientIDFromIndexes(resType, resID, idx))

	// Enforce patient compartment isolation on incoming resource payload
	if secCtx, ok := auth.FromContext(r.Context()); ok && auth.IsPatientRestricted(secCtx) {
		if strings.EqualFold(resType, "Patient") || store.IsPatientCompartmentResourceType(resType) {
			if !store.IndexesBelongToPatientCompartment(resType, resID, idx, cleanID(secCtx.GetPatientId())) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot update %s/%s outside patient compartment",
						secCtx.GetPatientId(), resType, resID))
				return
			}
		}
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok {
		if wbErr := s.enforceWriteBoundary(r.Context(), secCtx, tenant, resType, msg, protoBytes, nil, nil); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	if refErr := s.verifyWriteReferences(r, tenant, resType, resID, msg, protoBytes, idx, nil, nil); refErr != nil {
		statusCode, issueCode := referenceCheckOutcome(refErr)
		writeOperationOutcome(w, statusCode, issueCode, refErr.Error())
		return
	}

	rec, err := s.store.WriteResourceWithMeta(r.Context(), store.ResourceInput{
		TenantID:        tenant,
		ResType:         resType,
		ResID:           resID,
		ResourceProto:   protoBytes,
		SearchIndexes:   idx,
		ExpectedVersion: expectedVersion,
	})
	if errors.Is(err, store.ErrVersionConflict) {
		writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", err.Error())
		return
	}
	if err != nil {
		s.logger.Error("update resource", "error", err, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to update resource")
		return
	}

	s.publishCDC(r.Context(), automq.Message{
		TenantID:  tenant,
		ResType:   resType,
		ResID:     resID,
		ProtoData: protoBytes,
		Op:        "U",
	})
	s.dispatchSubscriptions(r.Context(), tenant, resType, resID, protoBytes, rec.ResVersion, rec.LastUpdated, idx)
	s.recordAutoProvenance(r, w, tenant, resType, resID, rec.ResVersion, idx, provSpec)

	w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
	w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
	status := http.StatusOK
	if rec.Created {
		w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, resID))
		status = http.StatusCreated
	}
	s.writeResourceWriteResponse(w, r, status, md, resType, resID, rec.ResVersion, rec.LastUpdated, protoBytes, body)
}

// handleDelete handles DELETE /{resourceType}/{id} — soft-delete a FHIR resource.
// Supports optimistic concurrency control via the If-Match header (returning 412 Precondition Failed on conflict).
func (s *Server) handleDelete(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")

	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && secCtx != nil {
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	cascade, cascadeErr := parseCascadeDelete(r.URL.Query())
	if cascadeErr != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", cascadeErr.Error())
		return
	}

	expectedVersion := 0
	if ifMatch := strings.TrimSpace(r.Header.Get("If-Match")); ifMatch != "" {
		v, err := store.ParseETagVersion(ifMatch)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid If-Match header %q", ifMatch))
			return
		}
		expectedVersion = v
	}

	refMode := s.effectiveReferentialIntegrity(r)
	cascadedCount, refErr := s.enforceInboundDeleteOrCascade(r.Context(), tenant, resType, resID, refMode, cascade, nil)
	if refErr != nil {
		if errors.Is(refErr, errReferentialIntegrityDeleteBlocked) {
			writeOperationOutcome(w, http.StatusConflict, "conflict", refErr.Error())
			return
		}
		if errors.Is(refErr, errForbiddenCompartment) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", refErr.Error())
			return
		}
		s.logger.Error("delete referential integrity check", "error", refErr, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to evaluate referential integrity for delete")
		return
	}

	rec, err := s.store.DeleteResourceWithExpectedVersion(r.Context(), tenant, resType, resID, expectedVersion)
	if errors.Is(err, store.ErrVersionConflict) {
		writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", err.Error())
		return
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.logger.Error("delete resource", "error", err, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to delete resource")
		return
	}
	if rec != nil && rec.ResVersion > 0 {
		s.syncSearchParameterOnDelete(resType, resID)
		w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
		s.publishCDC(r.Context(), automq.Message{
			TenantID: tenant,
			ResType:  resType,
			ResID:    resID,
			Op:       "D",
		})
		s.dispatchSubscriptionDelete(r.Context(), tenant, resType, resID, rec.ResVersion, rec.LastUpdated)
	}
	if parsePreferReturn(r) == "OperationOutcome" {
		diag := fmt.Sprintf("Successfully deleted %s/%s", resType, resID)
		if cascadedCount > 0 {
			diag = fmt.Sprintf("Successfully deleted %s/%s (cascade-deleted %d referencing resource(s))", resType, resID, cascadedCount)
		}
		s.writeOperationResponse(w, r, http.StatusOK, "OperationOutcome", map[string]any{
			"resourceType": "OperationOutcome",
			"issue": []map[string]any{
				{
					"severity":    "information",
					"code":        "informational",
					"diagnostics": diag,
				},
			},
		})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
