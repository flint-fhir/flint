package server

import (
	"errors"
	"fmt"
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

func (s *Server) executeBundleDeleteEntry(st *bundleExecState, ec *bundleEntryCtx) (aborted bool) {
	w := st.w
	r := st.r
	tenant := st.tenant
	secCtx := st.secCtx
	hasSecCtx := st.hasSecCtx
	isTransaction := st.isTransaction
	refMode := st.refMode
	opCascade := st.opCascade
	responseEntries := st.responseEntries
	i := ec.index
	resType := ec.resType
	resID := ec.resID
	expectedVersion := ec.expectedVersion
	entryCascadeDelete := ec.entryCascadeDelete
	entryCondParams := ec.entryCondParams
	if isTransaction && entryCondParams != nil {
		if entryCascadeDelete {
			opCascade[len(st.ops)] = true
		}
		capturedResType := resType
		st.ops = append(st.ops, store.BundleOperation{
			Method: "DELETE",
			Input: store.ResourceInput{
				TenantID:        tenant,
				ResType:         resType,
				ExpectedVersion: expectedVersion,
			},
			ConditionalParams: entryCondParams,
			VerifyDeleteMatch: func(matchedID string) error {
				if hasSecCtx && auth.IsPatientRestricted(secCtx) {
					exists, allowed, cErr := s.checkExistingResourceCompartment(r.Context(), tenant, capturedResType, matchedID, secCtx.GetPatientId())
					if cErr != nil {
						return cErr
					}
					if !exists || !allowed {
						return fmt.Errorf("%w: %s/%s", errForbiddenCompartment, capturedResType, matchedID)
					}
				}
				return nil
			},
		})
		st.opEntryIdx = append(st.opEntryIdx, i)
		return false
	}

	if resID == "" {
		if isTransaction {
			writeOperationOutcome(w, http.StatusBadRequest, "required",
				fmt.Sprintf("entry[%d]: DELETE requires resource ID", i))
			return true
		}
		responseEntries[i] = bundleErrorResponse(
			http.StatusBadRequest, fmt.Sprintf("entry[%d]: DELETE requires resource ID", i))
		return false
	}

	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), tenant, resType, resID, secCtx.GetPatientId())
		if err != nil {
			if isTransaction {
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
				return true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusInternalServerError, "internal security check error")
			return false
		}
		if !exists || !allowed {
			msg := fmt.Sprintf("entry[%d]: patient-scoped token (%s) cannot delete %s/%s outside patient compartment",
				i, secCtx.GetPatientId(), resType, resID)
			if isTransaction {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
				return true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusForbidden, msg)
			return false
		}
	}

	if isTransaction {
		if entryCascadeDelete {
			opCascade[len(st.ops)] = true
		}
		st.ops = append(st.ops, store.BundleOperation{
			Method: "DELETE",
			Input: store.ResourceInput{
				TenantID:        tenant,
				ResType:         resType,
				ResID:           resID,
				ExpectedVersion: expectedVersion,
			},
		})
		st.opEntryIdx = append(st.opEntryIdx, i)
		return false
	}

	// Batch mode: execute immediately
	if _, refErr := s.enforceInboundDeleteOrCascade(r.Context(), tenant, resType, resID, refMode, entryCascadeDelete, nil); refErr != nil {
		if errors.Is(refErr, errReferentialIntegrityDeleteBlocked) {
			responseEntries[i] = bundleErrorResponseWithCode(http.StatusConflict, "conflict", fmt.Sprintf("entry[%d]: %v", i, refErr))
		} else if errors.Is(refErr, errForbiddenCompartment) {
			responseEntries[i] = bundleErrorResponseWithCode(http.StatusForbidden, "forbidden", fmt.Sprintf("entry[%d]: %v", i, refErr))
		} else {
			responseEntries[i] = bundleErrorResponse(http.StatusInternalServerError, fmt.Sprintf("entry[%d]: %v", i, refErr))
		}
		return false
	}
	delRec, err := s.store.DeleteResourceWithExpectedVersion(r.Context(), tenant, resType, resID, expectedVersion)
	if errors.Is(err, store.ErrVersionConflict) {
		responseEntries[i] = bundleErrorResponse(http.StatusPreconditionFailed, err.Error())
		return false
	}
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		responseEntries[i] = bundleErrorResponse(
			http.StatusInternalServerError, fmt.Sprintf("entry[%d]: delete failed: %v", i, err))
		return false
	}
	respMap := map[string]any{
		"status": "204 No Content",
	}
	if delRec != nil && delRec.ResVersion > 0 {
		s.syncSearchParameterOnDelete(resType, resID)
		respMap["etag"] = store.FormatETag(delRec.ResVersion)
		s.publishCDC(r.Context(), automq.Message{
			TenantID: tenant,
			ResType:  resType,
			ResID:    resID,
			Op:       "D",
		})
		s.dispatchSubscriptionDelete(r.Context(), tenant, resType, resID, delRec.ResVersion, delRec.LastUpdated)
	}
	responseEntries[i] = map[string]any{
		"response": respMap,
	}
	return false
}

func (s *Server) executeBundleWriteEntry(st *bundleExecState, ec *bundleEntryCtx) (aborted bool) {
	w := st.w
	r := st.r
	tenant := st.tenant
	secCtx := st.secCtx
	hasSecCtx := st.hasSecCtx
	isTransaction := st.isTransaction
	preferReturn := st.preferReturn
	responseEntries := st.responseEntries
	preAssignedIDs := st.preAssignedIDs
	txPatientsWithAPID := st.txPatientsWithAPID
	i := ec.index
	entry := ec.entry
	method := ec.method
	resType := ec.resType
	resID := ec.resID
	expectedVersion := ec.expectedVersion
	entryCondParams := ec.entryCondParams
	// Validate resource entry against StructureDefinitions and ValueSets if validator configured
	if s.validator != nil && (method == "POST" || method == "PUT") {
		outcome := s.validator.ValidateJSON(resType, entry.Resource)
		if !outcome.IsValid() {
			if isTransaction {
				outcome.WriteHTTP(w, http.StatusBadRequest)
				return true
			}
			responseEntries[i] = map[string]any{
				"response": map[string]any{
					"status":  "400 Bad Request",
					"outcome": outcome.ToOperationOutcomeMap(),
				},
			}
			return false
		}
	}

	// For PUT/POST: convert JSON → proto → bytes
	md, ok := s.protoRegistry[resType]
	if !ok {
		if isTransaction {
			writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
				fmt.Sprintf("entry[%d]: resource type %s not registered", i, resType))
			return true
		}
		responseEntries[i] = bundleErrorResponse(
			http.StatusBadRequest, fmt.Sprintf("entry[%d]: resource type %s not registered", i, resType))
		return false
	}

	entry.Resource = normalizeSubscriptionOnWrite(resType, entry.Resource)

	normalizedEntry, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, entry.Resource)
	if err != nil {
		if isTransaction {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("entry[%d]: invalid %s JSON: %v", i, resType, err))
			return true
		}
		responseEntries[i] = bundleErrorResponse(
			http.StatusBadRequest, fmt.Sprintf("entry[%d]: invalid %s JSON: %v", i, resType, err))
		return false
	}

	msg := dynamicpb.NewMessage(md)
	unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := unmarshaler.Unmarshal(normalizedEntry, msg); err != nil {
		if isTransaction {
			writeOperationOutcome(w, http.StatusBadRequest, "structure",
				fmt.Sprintf("entry[%d]: invalid %s JSON: %v", i, resType, err))
			return true
		}
		responseEntries[i] = bundleErrorResponse(
			http.StatusBadRequest, fmt.Sprintf("entry[%d]: invalid %s JSON: %v", i, resType, err))
		return false
	}

	// Extract ID from proto if not in request URL
	bodyID := extractProtoResourceID(msg)
	if strings.HasPrefix(bodyID, "urn:uuid:") {
		bodyID = ""
	}
	if method == "PUT" && resID != "" && bodyID != "" && bodyID != resID {
		if isTransaction {
			writeOperationOutcome(w, http.StatusBadRequest, "invariant",
				fmt.Sprintf("entry[%d]: resource id %q in body does not match URL id %q", i, bodyID, resID))
			return true
		}
		responseEntries[i] = bundleErrorResponse(
			http.StatusBadRequest, fmt.Sprintf("entry[%d]: resource id %q in body does not match URL id %q", i, bodyID, resID))
		return false
	}
	if resID == "" {
		resID = preAssignedIDs[i]
	}
	if resID == "" {
		resID = bodyID
	}
	if resID == "" {
		resID = generateID()
	}
	setProtoResourceID(msg, resID)

	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		if isTransaction {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception",
				fmt.Sprintf("entry[%d]: proto encode failed", i))
			return true
		}
		responseEntries[i] = bundleErrorResponse(
			http.StatusInternalServerError, fmt.Sprintf("entry[%d]: proto encode failed", i))
		return false
	}

	s.syncSearchParameterOnWrite(resType, resID, entry.Resource)

	var idx *store.SearchIndexes
	if extractor, ok := s.extractors[resType]; ok {
		var extractErr error
		idx, extractErr = extractor(tenant, resID, protoBytes)
		if extractErr != nil {
			s.logger.Warn("index extraction failed in bundle, storing without indexes",
				"type", resType, "id", resID, "error", extractErr)
		}
	}
	st.inBundleIndexed = append(st.inBundleIndexed, inBundleIndexedResource{
		resType: resType,
		resID:   resID,
		idx:     idx,
	})
	setAuditPatientID(r.Context(), extractPatientIDFromIndexes(resType, resID, idx))

	// Enforce patient compartment isolation on existing target (PUT) and incoming payload (POST/PUT)
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		allowedPatientID := cleanID(secCtx.GetPatientId())
		if method == "PUT" && (strings.EqualFold(resType, "Patient") || store.IsPatientCompartmentResourceType(resType)) && s.store != nil {
			exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), tenant, resType, resID, allowedPatientID)
			if err != nil {
				if isTransaction {
					writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
					return true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusInternalServerError, "internal security check error")
				return false
			}
			if exists && !allowed {
				msg := fmt.Sprintf("entry[%d]: patient-scoped token (%s) cannot update %s/%s belonging to another patient",
					i, secCtx.GetPatientId(), resType, resID)
				if isTransaction {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
					return true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusForbidden, msg)
				return false
			}
		}
		if strings.EqualFold(resType, "Patient") || store.IsPatientCompartmentResourceType(resType) {
			if !store.IndexesBelongToPatientCompartment(resType, resID, idx, allowedPatientID) {
				msg := fmt.Sprintf("entry[%d]: patient-scoped token (%s) cannot write %s/%s outside patient compartment",
					i, secCtx.GetPatientId(), resType, resID)
				if isTransaction {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
					return true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusForbidden, msg)
				return false
			}
		}
	}

	var condParams *store.SearchParams
	if method == "POST" && entry.Request != nil && strings.TrimSpace(entry.Request.IfNoneExist) != "" {
		parsed, err := store.ParseIfNoneExist(tenant, resType, entry.Request.IfNoneExist)
		if err != nil {
			if isTransaction {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid",
					fmt.Sprintf("entry[%d]: %v", i, err))
				return true
			}
			responseEntries[i] = bundleErrorResponse(
				http.StatusBadRequest, fmt.Sprintf("entry[%d]: %v", i, err))
			return false
		}
		if hasSecCtx && auth.IsPatientRestricted(secCtx) {
			allowedPatientID := cleanID(secCtx.GetPatientId())
			if err := validateAndScopeIfNoneExistForPatient(&parsed, resType, allowedPatientID, secCtx.GetPatientId()); err != nil {
				msg := fmt.Sprintf("entry[%d]: %v", i, err)
				if isTransaction {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
					return true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusForbidden, msg)
				return false
			}
		}
		condParams = &parsed
	}

	input := store.ResourceInput{
		TenantID:        tenant,
		ResType:         resType,
		ResID:           resID,
		ResourceProto:   protoBytes,
		SearchIndexes:   idx,
		ExpectedVersion: expectedVersion,
		CreateOnly:      method == "POST",
	}

	if isTransaction {
		if hasSecCtx && s.SecurityPolicy().RequireCanonicalAPID && strings.EqualFold(resType, "Patient") {
			if !hasCanonicalPatientAPID(msg) {
				writeOperationOutcome(w, http.StatusUnprocessableEntity, "business-rule",
					fmt.Sprintf("entry[%d]: %s: Patient resource must carry a non-empty %s identifier", i, errCanonicalAPIDRequired.Error(), CanonicalAPIDSystem))
				return true
			}
			if resID != "" {
				txPatientsWithAPID[resID] = true
			}
		}
		bundleOp := store.BundleOperation{
			Method:            method,
			Input:             input,
			IfNoneExist:       condParams,
			ConditionalParams: entryCondParams,
		}
		if method == "PUT" && entryCondParams != nil {
			capturedBodyID := bodyID
			capturedResID := resID
			capturedResType := resType
			capturedExpectedVersion := expectedVersion
			capturedMsg := proto.Clone(msg).(*dynamicpb.Message)
			bundleOp.BuildWriteInput = func(matchedID string, isExisting bool) (store.ResourceInput, error) {
				targetID := capturedResID
				if isExisting {
					if capturedBodyID != "" && capturedBodyID != matchedID {
						return store.ResourceInput{}, fmt.Errorf("%w: body id %q != matched id %q", errConditionalIDMismatch, capturedBodyID, matchedID)
					}
					targetID = matchedID
				}
				setProtoResourceID(capturedMsg, targetID)
				pBytes, mErr := proto.Marshal(capturedMsg)
				if mErr != nil {
					return store.ResourceInput{}, mErr
				}
				var pIdx *store.SearchIndexes
				if extractor, ok := s.extractors[capturedResType]; ok {
					pIdx, _ = extractor(tenant, targetID, pBytes)
				}
				if hasSecCtx && auth.IsPatientRestricted(secCtx) {
					allowedPat := cleanID(secCtx.GetPatientId())
					if strings.EqualFold(capturedResType, "Patient") || store.IsPatientCompartmentResourceType(capturedResType) {
						if !store.IndexesBelongToPatientCompartment(capturedResType, targetID, pIdx, allowedPat) {
							return store.ResourceInput{}, fmt.Errorf("%w: %s/%s", errForbiddenCompartment, capturedResType, targetID)
						}
					}
				}
				return store.ResourceInput{
					TenantID:        tenant,
					ResType:         capturedResType,
					ResID:           targetID,
					ResourceProto:   pBytes,
					SearchIndexes:   pIdx,
					ExpectedVersion: capturedExpectedVersion,
				}, nil
			}
		}
		st.ops = append(st.ops, bundleOp)
		st.opEntryIdx = append(st.opEntryIdx, i)
		return false
	}

	// Batch mode: execute entry independently
	if hasSecCtx {
		if wbErr := s.enforceWriteBoundary(r.Context(), secCtx, tenant, resType, msg, protoBytes, nil, nil); wbErr != nil {
			statusCode, issueCode := writeBoundaryOutcome(wbErr)
			responseEntries[i] = bundleErrorResponseWithCode(statusCode, issueCode, fmt.Sprintf("entry[%d]: %v", i, wbErr))
			return false
		}
	}
	if refErr := s.verifyWriteReferences(r, tenant, resType, resID, msg, protoBytes, idx, nil, nil); refErr != nil {
		statusCode, issueCode := referenceCheckOutcome(refErr)
		responseEntries[i] = bundleErrorResponseWithCode(statusCode, issueCode, fmt.Sprintf("entry[%d]: %v", i, refErr))
		return false
	}
	if condParams != nil && s.store != nil {
		rec, created, err := s.store.ConditionalCreateResource(r.Context(), input, *condParams)
		if errors.Is(err, store.ErrPreconditionFailed) {
			responseEntries[i] = bundleErrorResponse(http.StatusPreconditionFailed, err.Error())
			return false
		}
		if errors.Is(err, store.ErrResourceAlreadyExists) {
			responseEntries[i] = bundleErrorResponse(http.StatusConflict, err.Error())
			return false
		}
		if err != nil {
			responseEntries[i] = bundleErrorResponse(http.StatusInternalServerError, err.Error())
			return false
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
		}
		status := "200 OK"
		if created {
			status = "201 Created"
		}
		responseEntries[i] = s.buildBundleWriteEntry(preferReturn, tenant, resType, rec.ResID, rec.ResVersion, rec.LastUpdated, rec.ResourceProto, status)
		return false
	}

	if s.store != nil {
		rec, err := s.store.WriteResourceWithMeta(r.Context(), input)
		if errors.Is(err, store.ErrVersionConflict) {
			responseEntries[i] = bundleErrorResponse(http.StatusPreconditionFailed, err.Error())
			return false
		}
		if errors.Is(err, store.ErrResourceAlreadyExists) {
			responseEntries[i] = bundleErrorResponse(http.StatusConflict, err.Error())
			return false
		}
		if err != nil {
			responseEntries[i] = bundleErrorResponse(http.StatusInternalServerError, err.Error())
			return false
		}
		s.publishCDC(r.Context(), automq.Message{
			TenantID:  tenant,
			ResType:   resType,
			ResID:     rec.ResID,
			ProtoData: rec.ResourceProto,
			Op:        "U",
		})
		s.dispatchSubscriptions(r.Context(), tenant, resType, rec.ResID, rec.ResourceProto, rec.ResVersion, rec.LastUpdated, idx)
		status := "200 OK"
		if method == "POST" || rec.Created {
			status = "201 Created"
		}
		responseEntries[i] = s.buildBundleWriteEntry(preferReturn, tenant, resType, rec.ResID, rec.ResVersion, rec.LastUpdated, rec.ResourceProto, status)
	}
	return false
}
