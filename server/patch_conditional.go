package server

import (
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	automq "github.com/flint-fhir/flint/pkg/cdc"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

// handleConditionalUpdate handles PUT /fhir/r4/{tenant}/{resourceType}?{searchParams}.
func (s *Server) handleConditionalUpdate(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")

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

	q := r.URL.Query()
	if err := store.ValidateSearchQuery(q); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	condParams := store.BuildSearchParamsFromQuery(tenant, resType, q)
	if !store.HasSearchCriteria(condParams) {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"conditional update requires at least one search parameter in the query string")
		return
	}
	if err := s.expandTerminologySearchParams(r.Context(), tenant, &condParams); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && secCtx != nil {
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		if err := validateAndScopeIfNoneExistForPatient(&condParams, resType, cleanID(secCtx.GetPatientId()), secCtx.GetPatientId()); err != nil {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
			return
		}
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

	if hasSecCtx {
		if wbErr := s.enforceWriteBoundary(r.Context(), secCtx, tenant, resType, msg, nil, nil, nil); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}

	if refErr := s.verifyWriteReferences(r, tenant, resType, bodyID, msg, nil, nil, nil, nil); refErr != nil {
		statusCode, issueCode := referenceCheckOutcome(refErr)
		writeOperationOutcome(w, statusCode, issueCode, refErr.Error())
		return
	}

	var finalProtoBytes []byte
	var finalResID string
	var finalIdx *store.SearchIndexes

	rec, err := s.store.ConditionalUpdateResource(
		r.Context(),
		tenant,
		resType,
		condParams,
		func(matchedID string, isExisting bool) (store.ResourceInput, error) {
			if isExisting {
				if bodyID != "" && bodyID != matchedID {
					return store.ResourceInput{}, fmt.Errorf("%w: body id %q != matched id %q", errConditionalIDMismatch, bodyID, matchedID)
				}
				finalResID = matchedID
			} else {
				if bodyID != "" {
					finalResID = bodyID
				} else {
					finalResID = generateID()
				}
			}

			setProtoResourceID(msg, finalResID)
			pBytes, mErr := proto.Marshal(msg)
			if mErr != nil {
				return store.ResourceInput{}, mErr
			}
			finalProtoBytes = pBytes

			s.syncSearchParameterOnWrite(resType, finalResID, body)

			if extractor, ok := s.extractors[resType]; ok {
				finalIdx, _ = extractor(tenant, finalResID, finalProtoBytes)
			}
			if strings.EqualFold(resType, "Provenance") {
				s.enrichProvenancePatientIndex(r.Context(), tenant, finalResID, finalIdx)
			}

			if hasSecCtx && auth.IsPatientRestricted(secCtx) {
				if strings.EqualFold(resType, "Patient") || store.IsPatientCompartmentResourceType(resType) {
					if !store.IndexesBelongToPatientCompartment(resType, finalResID, finalIdx, cleanID(secCtx.GetPatientId())) {
						return store.ResourceInput{}, fmt.Errorf("%w: %s/%s", errForbiddenCompartment, resType, finalResID)
					}
				}
			}

			return store.ResourceInput{
				TenantID:        tenant,
				ResType:         resType,
				ResID:           finalResID,
				ResourceProto:   finalProtoBytes,
				SearchIndexes:   finalIdx,
				ExpectedVersion: expectedVersion,
			}, nil
		},
	)
	if errors.Is(err, store.ErrPreconditionFailed) || errors.Is(err, store.ErrVersionConflict) {
		writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", err.Error())
		return
	}
	if errors.Is(err, errConditionalIDMismatch) {
		writeOperationOutcome(w, http.StatusBadRequest, "invariant", err.Error())
		return
	}
	if errors.Is(err, errForbiddenCompartment) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
		return
	}
	if errors.Is(err, errReferentialIntegrityTargetMissing) {
		writeOperationOutcome(w, http.StatusUnprocessableEntity, "not-found", err.Error())
		return
	}
	if err != nil {
		s.logger.Error("conditional update resource", "error", err, "type", resType)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to execute conditional update")
		return
	}

	patID := extractPatientIDFromIndexes(resType, rec.ResID, finalIdx)
	setAuditPatientID(r.Context(), patID)

	s.publishCDC(r.Context(), automq.Message{
		TenantID:  tenant,
		ResType:   resType,
		ResID:     rec.ResID,
		ProtoData: finalProtoBytes,
		Op:        "U",
	})
	s.dispatchSubscriptions(r.Context(), tenant, resType, rec.ResID, finalProtoBytes, rec.ResVersion, rec.LastUpdated, finalIdx)
	s.recordAutoProvenance(r, w, tenant, resType, rec.ResID, rec.ResVersion, finalIdx, xProvTemplate)

	w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, rec.ResID))
	w.Header().Set("ETag", store.FormatETag(rec.ResVersion))
	w.Header().Set("Last-Modified", rec.LastUpdated.UTC().Format(http.TimeFormat))
	status := http.StatusOK
	if rec.Created {
		status = http.StatusCreated
	}
	s.writeResourceWriteResponse(w, r, status, md, resType, rec.ResID, rec.ResVersion, rec.LastUpdated, finalProtoBytes, body)
}

// handleConditionalPatch handles PATCH /fhir/r4/{tenant}/{resourceType}?{searchParams}
// per HL7 FHIR R4 Conditional Patch (§3.1.0.7.1).
func (s *Server) handleConditionalPatch(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")

	if _, ok := s.protoRegistry[resType]; !ok {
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
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}

	q := r.URL.Query()
	if err := store.ValidateSearchQuery(q); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	condParams := store.BuildSearchParamsFromQuery(tenant, resType, q)
	if !store.HasSearchCriteria(condParams) {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"conditional patch requires at least one search parameter in the query string")
		return
	}
	if err := s.expandTerminologySearchParams(r.Context(), tenant, &condParams); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && secCtx != nil {
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		if err := validateAndScopeIfNoneExistForPatient(&condParams, resType, cleanID(secCtx.GetPatientId()), secCtx.GetPatientId()); err != nil {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
			return
		}
	}

	condParams.Count = 2
	condParams.Offset = 0
	sr, err := s.store.Search(r.Context(), condParams)
	if err != nil {
		s.logger.Error("conditional patch search", "error", err, "type", resType)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to evaluate conditional patch search")
		return
	}
	if sr.Total == 0 || len(sr.Matches) == 0 {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("conditional patch matched 0 %s resources", resType))
		return
	}
	if sr.Total > 1 {
		writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict",
			fmt.Sprintf("%v: conditional patch matched %d existing %s resources", store.ErrPreconditionFailed, sr.Total, resType))
		return
	}

	matchedID := sr.Matches[0].ResID
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		if strings.EqualFold(resType, "Patient") && cleanID(matchedID) != cleanID(secCtx.GetPatientId()) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot patch patient %s", secCtx.GetPatientId(), matchedID))
			return
		}
		if !strings.EqualFold(resType, "Patient") && store.IsPatientCompartmentResourceType(resType) {
			exists, allowed, cErr := s.checkExistingResourceCompartment(r.Context(), tenant, resType, matchedID, secCtx.GetPatientId())
			if cErr != nil {
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
				return
			}
			if exists && !allowed {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot patch %s/%s outside patient compartment", secCtx.GetPatientId(), resType, matchedID))
				return
			}
		}
	}

	w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, matchedID))
	r.SetPathValue("id", matchedID)
	s.handlePatch(w, r)
}

// handleConditionalDelete handles DELETE /fhir/r4/{tenant}/{resourceType}?{searchParams}.
// Enforces single conditional delete (412 Precondition Failed on >1 matches) by default,
// and supports multiple conditional delete when _count (>1) is explicitly specified.
func (s *Server) handleConditionalDelete(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")

	q := r.URL.Query()
	cascade, cascadeErr := parseCascadeDelete(q)
	if cascadeErr != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", cascadeErr.Error())
		return
	}
	if err := store.ValidateSearchQuery(q); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}
	condParams := store.BuildSearchParamsFromQuery(tenant, resType, q)
	if !store.HasSearchCriteria(condParams) {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"conditional delete requires at least one search parameter in the query string")
		return
	}
	if err := s.expandTerminologySearchParams(r.Context(), tenant, &condParams); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", err.Error())
		return
	}

	if ifMatch := strings.TrimSpace(r.Header.Get("If-Match")); ifMatch != "" {
		v, err := store.ParseETagVersion(ifMatch)
		if err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "invalid",
				fmt.Sprintf("invalid If-Match header %q", ifMatch))
			return
		}
		condParams.ExpectedVersion = v
	}

	maxCount := 1
	if rawCount := strings.TrimSpace(q.Get("_count")); rawCount != "" {
		if n, cErr := strconv.Atoi(rawCount); cErr == nil && n > 1 {
			maxCount = n
		}
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && secCtx != nil {
		if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			writeOperationOutcome(w, statusCode, issueCode, wbErr.Error())
			return
		}
	}
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		if err := validateAndScopeIfNoneExistForPatient(&condParams, resType, cleanID(secCtx.GetPatientId()), secCtx.GetPatientId()); err != nil {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
			return
		}
	}

	refMode := s.effectiveReferentialIntegrity(r)
	totalCascaded := 0
	if cascade || refMode == ReferentialIntegrityStrict {
		preSearch := condParams
		if maxCount <= 1 {
			preSearch.Count = 2
		} else {
			preSearch.Count = maxCount
		}
		preSearch.Offset = 0
		if sr, sErr := s.store.Search(r.Context(), preSearch); sErr == nil && sr != nil && len(sr.Matches) > 0 && (maxCount > 1 || sr.Total <= 1) {
			exemptMatched := make(map[string]bool, len(sr.Matches))
			for _, m := range sr.Matches {
				exemptMatched[resType+"/"+m.ResID] = true
			}
			for _, m := range sr.Matches {
				if hasSecCtx && auth.IsPatientRestricted(secCtx) {
					if strings.EqualFold(resType, "Patient") && cleanID(m.ResID) != cleanID(secCtx.GetPatientId()) {
						writeOperationOutcome(w, http.StatusForbidden, "forbidden", errForbiddenCompartment.Error())
						return
					}
					if !strings.EqualFold(resType, "Patient") && store.IsPatientCompartmentResourceType(resType) {
						_, allowed, cErr := s.checkExistingResourceCompartment(r.Context(), tenant, resType, m.ResID, secCtx.GetPatientId())
						if cErr != nil {
							writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to execute conditional delete")
							return
						}
						if !allowed {
							writeOperationOutcome(w, http.StatusForbidden, "forbidden", errForbiddenCompartment.Error())
							return
						}
					}
				}
				cCount, refErr := s.enforceInboundDeleteOrCascade(r.Context(), tenant, resType, m.ResID, refMode, cascade, exemptMatched)
				if errors.Is(refErr, errReferentialIntegrityDeleteBlocked) {
					writeOperationOutcome(w, http.StatusConflict, "conflict", refErr.Error())
					return
				}
				if errors.Is(refErr, errForbiddenCompartment) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden", refErr.Error())
					return
				}
				if refErr != nil {
					s.logger.Error("conditional delete referential integrity check", "error", refErr, "type", resType)
					writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to check referential integrity")
					return
				}
				totalCascaded += cCount
			}
		}
	}

	recs, err := s.store.ConditionalDeleteResources(
		r.Context(),
		tenant,
		resType,
		condParams,
		maxCount,
		func(matchedID string) error {
			if hasSecCtx && auth.IsPatientRestricted(secCtx) {
				if strings.EqualFold(resType, "Patient") && cleanID(matchedID) != cleanID(secCtx.GetPatientId()) {
					return errForbiddenCompartment
				}
				if !strings.EqualFold(resType, "Patient") && store.IsPatientCompartmentResourceType(resType) {
					_, allowed, cErr := s.checkExistingResourceCompartment(r.Context(), tenant, resType, matchedID, secCtx.GetPatientId())
					if cErr != nil {
						return cErr
					}
					if !allowed {
						return errForbiddenCompartment
					}
				}
			}
			return nil
		},
	)
	if errors.Is(err, store.ErrPreconditionFailed) || errors.Is(err, store.ErrVersionConflict) {
		writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", err.Error())
		return
	}
	if errors.Is(err, errForbiddenCompartment) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden", err.Error())
		return
	}
	if errors.Is(err, errReferentialIntegrityDeleteBlocked) {
		writeOperationOutcome(w, http.StatusConflict, "conflict", err.Error())
		return
	}
	if err != nil {
		s.logger.Error("conditional delete resource", "error", err, "type", resType)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to execute conditional delete")
		return
	}

	if len(recs) > 0 {
		first := recs[0]
		if first.ResVersion > 0 {
			w.Header().Set("ETag", store.FormatETag(first.ResVersion))
			w.Header().Set("Location", fmt.Sprintf("/fhir/r4/%s/%s/%s", tenant, resType, first.ResID))
		}
		for _, rec := range recs {
			if rec.ResVersion > 0 {
				s.syncSearchParameterOnDelete(resType, rec.ResID)
				s.publishCDC(r.Context(), automq.Message{
					TenantID: tenant,
					ResType:  resType,
					ResID:    rec.ResID,
					Op:       "D",
				})
				s.dispatchSubscriptionDelete(r.Context(), tenant, resType, rec.ResID, rec.ResVersion, rec.LastUpdated)
			}
		}
	}
	if parsePreferReturn(r) == "OperationOutcome" {
		diag := fmt.Sprintf("Conditional delete soft-deleted %d %s resource(s)", len(recs), resType)
		if totalCascaded > 0 {
			diag = fmt.Sprintf("Conditional delete soft-deleted %d %s resource(s) (cascade-deleted %d referencing resource(s))", len(recs), resType, totalCascaded)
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
