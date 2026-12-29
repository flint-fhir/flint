package server

import (
	"bytes"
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

var (
	errConditionalIDMismatch = errors.New("resource id in body does not match conditional update match id")
	errForbiddenCompartment  = errors.New("patient-scoped token cannot access resource outside patient compartment")
)

// handlePatch handles PATCH /fhir/r4/{tenant}/{resourceType}/{id}.
// Supports RFC 6902 JSON Patch (application/json-patch+json) and
// RFC 7396 JSON Merge Patch (application/merge-patch+json or application/fhir+json).
func (s *Server) handlePatch(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")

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

	xProvTemplate, err := parseXProvenanceHeader(r)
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

	body, err := io.ReadAll(io.LimitReader(r.Body, 10*1024*1024))
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "failed to read patch body")
		return
	}
	var trimmedBody []byte
	if isProtoContentType(r) {
		if len(body) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "required", "empty PATCH request body")
			return
		}
		decodedMap, err := s.decodeOperationBodyMap(r, body, "Parameters")
		if err != nil || len(decodedMap) == 0 || decodedMap["parameter"] == nil {
			if mergeMap, mErr := s.decodeOperationBodyMap(r, body, resType); mErr == nil && len(mergeMap) > 0 {
				decodedMap = mergeMap
			} else if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("invalid Protobuf PATCH body: %v", err))
				return
			}
		}
		trimmedBody, err = json.Marshal(decodedMap)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("failed to encode PATCH body: %v", err))
			return
		}
	} else if isXMLContentType(r) {
		if len(bytes.TrimSpace(body)) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "required", "empty PATCH request body")
			return
		}
		var xmlErr error
		trimmedBody, xmlErr = decodeXMLBodyToFHIRJSON(body, "")
		if xmlErr != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("invalid XML PATCH body: %v", xmlErr))
			return
		}
	} else {
		trimmedBody = bytes.TrimSpace(body)
		if len(trimmedBody) == 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "required", "empty PATCH request body")
			return
		}
	}

	var (
		existingRec *store.ResourceRecord
		rec         *store.ResourceRecord
		patchedJSON []byte
		protoBytes  []byte
		idx         *store.SearchIndexes
	)
	for attempt := 0; ; attempt++ {
		existingRec, err = s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
		if errors.Is(err, store.ErrNotFound) {
			writeOperationOutcome(w, http.StatusNotFound, "not-found",
				fmt.Sprintf("%s/%s not found", resType, resID))
			return
		}
		if errors.Is(err, store.ErrResourceDeleted) {
			if existingRec != nil && existingRec.ResVersion > 0 {
				w.Header().Set("ETag", store.FormatETag(existingRec.ResVersion))
			}
			writeOperationOutcome(w, http.StatusGone, "deleted",
				fmt.Sprintf("%s/%s has been deleted", resType, resID))
			return
		}
		if err != nil {
			s.logger.Error("read resource for patch", "error", err, "type", resType, "id", resID)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read resource for patch")
			return
		}

		if expectedVersion > 0 && existingRec.ResVersion != expectedVersion {
			writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict",
				fmt.Sprintf("%v: expected version %d, current version %d", store.ErrVersionConflict, expectedVersion, existingRec.ResVersion))
			return
		}

		currentJSON, err := s.protoToJSONWithMeta(resType, existingRec.ResourceProto, 0, time.Time{})
		if err != nil {
			s.logger.Error("denormalize resource for patch", "error", err, "type", resType, "id", resID)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to serialize resource for patch")
			return
		}

		contentType := strings.ToLower(strings.TrimSpace(r.Header.Get("Content-Type")))
		if strings.Contains(contentType, "json-patch+json") || trimmedBody[0] == '[' {
			var status int
			patchedJSON, status, err = ApplyJSONPatch(currentJSON, trimmedBody)
			if err != nil {
				code := "invalid"
				if status == http.StatusUnprocessableEntity {
					code = "invariant"
				}
				writeOperationOutcome(w, status, code, err.Error())
				return
			}
		} else if isFHIRParametersPatch(trimmedBody) {
			var status int
			patchedJSON, status, err = ApplyFHIRPatch(currentJSON, trimmedBody)
			if err != nil {
				code := "invalid"
				if status == http.StatusUnprocessableEntity {
					code = "invariant"
				}
				writeOperationOutcome(w, status, code, err.Error())
				return
			}
		} else {
			patchedJSON, err = ApplyMergePatch(currentJSON, trimmedBody)
			if err != nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure", err.Error())
				return
			}
		}

		var patchedMap map[string]any
		if err := json.Unmarshal(patchedJSON, &patchedMap); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("invalid patched JSON: %v", err))
			return
		}
		if rt, ok := patchedMap["resourceType"].(string); !ok || rt != resType {
			writeOperationOutcome(w, http.StatusBadRequest, "invariant",
				fmt.Sprintf("PATCH cannot change resourceType from %q to %v", resType, patchedMap["resourceType"]))
			return
		}
		if rawID, hasID := patchedMap["id"]; hasID && rawID != nil {
			idStr, ok := rawID.(string)
			if !ok || (idStr != "" && idStr != resID) {
				writeOperationOutcome(w, http.StatusBadRequest, "invariant",
					fmt.Sprintf("PATCH cannot change resource id from %q to %v", resID, rawID))
				return
			}
		}
		patchedMap["id"] = resID
		patchedJSON, err = json.Marshal(patchedMap)
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to marshal patched resource")
			return
		}

		resolvedPatch, refStatus, refErr := s.resolveConditionalReferencesInJSON(r.Context(), tenant, patchedJSON, nil)
		if refErr != nil {
			writeOperationOutcome(w, refStatus, conditionalRefOutcomeCode(refStatus), refErr.Error())
			return
		}
		patchedJSON = resolvedPatch

		if s.validator != nil {
			outcome := s.validator.ValidateJSON(resType, patchedJSON)
			if !outcome.IsValid() {
				outcome.WriteHTTP(w, http.StatusBadRequest)
				return
			}
		}

		if err := s.validateSubscriptionResourceJSON(resType, patchedJSON); err != nil {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "security", err.Error())
			return
		}
		patchedJSON = normalizeSubscriptionOnWrite(resType, patchedJSON)

		normalizedBody, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, patchedJSON)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid patched FHIR JSON: %v", err))
			return
		}

		msg := dynamicpb.NewMessage(md)
		unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
		if err := unmarshaler.Unmarshal(normalizedBody, msg); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("invalid patched FHIR JSON: %v", err))
			return
		}
		setProtoResourceID(msg, resID)

		protoBytes, err = proto.Marshal(msg)
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to encode patched resource")
			return
		}

		s.syncSearchParameterOnWrite(resType, resID, patchedJSON)

		idx = nil
		if extractor, ok := s.extractors[resType]; ok {
			idx, _ = extractor(tenant, resID, protoBytes)
		}
		if strings.EqualFold(resType, "Provenance") {
			s.enrichProvenancePatientIndex(r.Context(), tenant, resID, idx)
		}
		setAuditPatientID(r.Context(), extractPatientIDFromIndexes(resType, resID, idx))

		if secCtx, ok := auth.FromContext(r.Context()); ok {
			if auth.IsPatientRestricted(secCtx) {
				if strings.EqualFold(resType, "Patient") || store.IsPatientCompartmentResourceType(resType) {
					if !store.IndexesBelongToPatientCompartment(resType, resID, idx, cleanID(secCtx.GetPatientId())) {
						writeOperationOutcome(w, http.StatusForbidden, "forbidden",
							fmt.Sprintf("patient-scoped token (%s) cannot patch %s/%s outside patient compartment",
								secCtx.GetPatientId(), resType, resID))
						return
					}
				}
			}
			if constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionUpdate); constrained {
				if !s.resourceSatisfiesScopeConstraints(tenant, resType, resID, existingRec.ResourceProto, constraints) ||
					!s.resourceSatisfiesScopeConstraints(tenant, resType, resID, protoBytes, constraints) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("insufficient granular SMART v2 scope to patch %s/%s", resType, resID))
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

		rec, err = s.store.WriteResourceWithMeta(r.Context(), store.ResourceInput{
			TenantID:        tenant,
			ResType:         resType,
			ResID:           resID,
			ResourceProto:   protoBytes,
			SearchIndexes:   idx,
			ExpectedVersion: existingRec.ResVersion,
		})
		if errors.Is(err, store.ErrVersionConflict) {
			if expectedVersion == 0 && attempt < 16 {
				continue
			}
			writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", err.Error())
			return
		}
		if err != nil {
			s.logger.Error("write patched resource", "error", err, "type", resType, "id", resID)
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to store patched resource")
			return
		}
		break
	}

	s.publishCDC(r.Context(), automq.Message{
		TenantID:  tenant,
		ResType:   resType,
		ResID:     resID,
		ProtoData: protoBytes,
		Op:        "U",
	})
	s.dispatchSubscriptions(r.Context(), tenant, resType, resID, protoBytes, rec.ResVersion, rec.LastUpdated, idx)
	s.recordAutoProvenance(r, w, tenant, resType, resID, rec.ResVersion, idx, xProvTemplate)

	w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
	w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
	s.writeResourceWriteResponse(w, r, http.StatusOK, md, resType, resID, rec.ResVersion, rec.LastUpdated, protoBytes, patchedJSON)
}
