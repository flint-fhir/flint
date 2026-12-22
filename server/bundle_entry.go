package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

func (s *Server) processBundleEntry(st *bundleExecState, i int) (aborted bool) {
	w := st.w
	r := st.r
	tenant := st.tenant
	secCtx := st.secCtx
	hasSecCtx := st.hasSecCtx
	bundle := st.bundle
	isTransaction := st.isTransaction
	responseEntries := st.responseEntries
	urnMap := st.urnMap
	entry := bundle.Entry[i]
	method := "PUT"
	resTypeFromURL := ""
	resID := ""
	urlQuery := ""
	expectedVersion := 0

	if entry.Request != nil {
		if entry.Request.Method != "" {
			method = strings.ToUpper(strings.TrimSpace(entry.Request.Method))
		}
		cleanURL := strings.Trim(entry.Request.URL, "/")
		if strings.HasPrefix(cleanURL, "fhir/r4/"+tenant+"/") {
			cleanURL = strings.TrimPrefix(cleanURL, "fhir/r4/"+tenant+"/")
		}
		if cleanURL != "" {
			pathPart, qPart, hasQuery := strings.Cut(cleanURL, "?")
			if hasQuery {
				urlQuery = qPart
			}
			parts := strings.SplitN(strings.Trim(pathPart, "/"), "/", 2)
			resTypeFromURL = parts[0]
			if len(parts) == 2 {
				resID = parts[1]
			}
		}
		if strings.TrimSpace(entry.Request.IfMatch) != "" {
			v, err := store.ParseETagVersion(entry.Request.IfMatch)
			if err != nil {
				if isTransaction {
					writeOperationOutcome(w, http.StatusBadRequest, "invalid",
						fmt.Sprintf("entry[%d]: invalid ifMatch %q", i, entry.Request.IfMatch))
					return true
				}
				responseEntries[i] = bundleErrorResponse(
					http.StatusBadRequest, fmt.Sprintf("entry[%d]: invalid ifMatch %q", i, entry.Request.IfMatch))
				return false
			}
			expectedVersion = v
		}
	}

	if method != "POST" && method != "PUT" && method != "PATCH" && method != "DELETE" && method != "GET" && method != "HEAD" {
		msg := fmt.Sprintf("entry[%d]: unsupported bundle request method %q (expected POST, PUT, PATCH, DELETE, GET, or HEAD)", i, method)
		if isTransaction {
			writeOperationOutcome(w, http.StatusBadRequest, "not-supported", msg)
			return true
		}
		responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, msg)
		return false
	}

	if method == "GET" || method == "HEAD" {
		if method == "HEAD" && len(bytes.TrimSpace(entry.Resource)) > 0 && string(bytes.TrimSpace(entry.Resource)) != "null" {
			msg := fmt.Sprintf("entry[%d]: HEAD request in Bundle must not include a resource payload", i)
			if isTransaction {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", msg)
				return true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, msg)
			return false
		}
		if entry.Request == nil || strings.TrimSpace(entry.Request.URL) == "" {
			msg := fmt.Sprintf("entry[%d]: %s requires non-empty request.url", i, method)
			if isTransaction {
				writeOperationOutcome(w, http.StatusBadRequest, "required", msg)
				return true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, msg)
			return false
		}
		if resTypeFromURL != "" && s.isResourceTypeDenied(resTypeFromURL) {
			msg := fmt.Sprintf("entry[%d]: resource type %s is disabled by server security policy", i, resTypeFromURL)
			if isTransaction {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
				return true
			}
			responseEntries[i] = bundleErrorResponseWithCode(http.StatusForbidden, "forbidden", msg)
			return false
		}
		if hasSecCtx {
			if auth.IsPatientRestricted(secCtx) && cleanID(secCtx.GetPatientId()) == "" {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token is missing required patient_id claim")
				return true
			}
			if resTypeFromURL != "" && !strings.HasPrefix(resTypeFromURL, "$") && resTypeFromURL != "_history" && resTypeFromURL != "metadata" {
				var allowed bool
				if resID != "" {
					allowed = auth.Allows(secCtx, resTypeFromURL, auth.ActionRead)
				} else {
					allowed = auth.Allows(secCtx, resTypeFromURL, auth.ActionSearch) || auth.Allows(secCtx, resTypeFromURL, auth.ActionRead)
				}
				if !allowed {
					msg := fmt.Sprintf("entry[%d]: insufficient scope for %s on %s", i, method, resTypeFromURL)
					if isTransaction {
						writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
						return true
					}
					responseEntries[i] = bundleErrorResponse(http.StatusForbidden, msg)
					return false
				}
			}
		}
		if isTransaction {
			st.txGetIndices = append(st.txGetIndices, i)
			return false
		}
		getResp, _ := s.executeBundleGetEntry(r, tenant, entry.Request, urnMap)
		responseEntries[i] = getResp
		return false
	}

	resType := resTypeFromURL
	if method != "PATCH" && len(entry.Resource) > 0 && string(entry.Resource) != "null" {
		if len(urnMap) > 0 {
			if rewritten, err := fhirutil.RewriteURNReferences(entry.Resource, urnMap); err == nil {
				entry.Resource = rewritten
			}
		}
		resolvedRes, refStatus, refErr := s.resolveConditionalReferencesInJSON(r.Context(), tenant, entry.Resource, st.inBundleIndexed)
		if refErr != nil {
			msg := fmt.Sprintf("entry[%d]: %v", i, refErr)
			if isTransaction {
				writeOperationOutcome(w, refStatus, conditionalRefOutcomeCode(refStatus), msg)
				return true
			}
			responseEntries[i] = bundleErrorResponse(refStatus, msg)
			return false
		}
		entry.Resource = resolvedRes
		var resourceMeta struct {
			ResourceType string `json:"resourceType"`
		}
		if err := json.Unmarshal(entry.Resource, &resourceMeta); err != nil {
			if isTransaction {
				writeOperationOutcome(w, http.StatusBadRequest, "structure",
					fmt.Sprintf("entry[%d]: invalid resource JSON", i))
				return true
			}
			responseEntries[i] = bundleErrorResponse(
				http.StatusBadRequest, fmt.Sprintf("entry[%d]: invalid resource JSON", i))
			return false
		}
		if resourceMeta.ResourceType != "" {
			resType = resourceMeta.ResourceType
		}
	}

	if resType == "" {
		if isTransaction {
			writeOperationOutcome(w, http.StatusBadRequest, "required",
				fmt.Sprintf("entry[%d]: missing resourceType", i))
			return true
		}
		responseEntries[i] = bundleErrorResponse(
			http.StatusBadRequest, fmt.Sprintf("entry[%d]: missing resourceType", i))
		return false
	}

	if s.isResourceTypeDenied(resType) {
		msg := fmt.Sprintf("entry[%d]: resource type %s is disabled by server security policy", i, resType)
		if isTransaction {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
			return true
		}
		responseEntries[i] = bundleErrorResponseWithCode(http.StatusForbidden, "forbidden", msg)
		return false
	}

	// Per-entry SMART scope verification
	if hasSecCtx {
		if auth.IsPatientRestricted(secCtx) && cleanID(secCtx.GetPatientId()) == "" {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "patient-scoped token is missing required patient_id claim")
			return true
		}
		var requiredAction auth.Action
		switch method {
		case "POST":
			requiredAction = auth.ActionCreate
		case "PUT", "PATCH":
			requiredAction = auth.ActionUpdate
		case "DELETE":
			requiredAction = auth.ActionDelete
		default:
			requiredAction = auth.ActionUpdate
		}
		if !auth.Allows(secCtx, resType, requiredAction) {
			msg := fmt.Sprintf("entry[%d]: insufficient scope for %s on %s", i, method, resType)
			if isTransaction {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
			}
			responseEntries[i] = bundleErrorResponse(http.StatusForbidden, msg)
			return isTransaction
		}
		if auth.IsPatientRestricted(secCtx) && !strings.EqualFold(resType, "Patient") && !store.IsPatientCompartmentResourceType(resType) {
			msg := fmt.Sprintf("entry[%d]: patient-scoped token (%s) cannot %s non-compartment resource %s", i, secCtx.GetPatientId(), method, resType)
			if isTransaction {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
				return true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusForbidden, msg)
			return false
		}
		if method != "DELETE" {
			if wbErr := s.enforceWriteBoundaryRole(secCtx, tenant, resType); wbErr != nil {
				statusCode, issueCode := writeBoundaryOutcome(wbErr)
				msg := fmt.Sprintf("entry[%d]: %v", i, wbErr)
				if isTransaction {
					writeOperationOutcome(w, statusCode, issueCode, msg)
					return true
				}
				responseEntries[i] = bundleErrorResponseWithCode(statusCode, issueCode, msg)
				return false
			}
		}
	}

	entryCascadeDelete := false
	if method == "DELETE" && urlQuery != "" {
		cleanedQ, cDel, cErr := stripCascadeFromRawQuery(urlQuery)
		if cErr != nil {
			msg := fmt.Sprintf("entry[%d]: %v", i, cErr)
			if isTransaction {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", msg)
				return true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, msg)
			return false
		}
		urlQuery = cleanedQ
		entryCascadeDelete = cDel
	}

	// Parse Conditional PUT / Conditional PATCH / Conditional DELETE when urlQuery is present
	var entryCondParams *store.SearchParams
	if urlQuery != "" && (method == "PUT" || method == "PATCH" || method == "DELETE") && s.store != nil {
		condParams, err := store.ParseIfNoneExist(tenant, resType, urlQuery)
		if err != nil {
			if isTransaction {
				writeOperationOutcome(w, http.StatusBadRequest, "invalid", fmt.Sprintf("entry[%d]: %v", i, err))
				return true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, fmt.Sprintf("entry[%d]: %v", i, err))
			return false
		}
		if hasSecCtx && auth.IsPatientRestricted(secCtx) {
			if err := validateAndScopeIfNoneExistForPatient(&condParams, resType, cleanID(secCtx.GetPatientId()), secCtx.GetPatientId()); err != nil {
				if isTransaction {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden", fmt.Sprintf("entry[%d]: %v", i, err))
					return true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusForbidden, fmt.Sprintf("entry[%d]: %v", i, err))
				return false
			}
		}
		if isTransaction && method != "PATCH" {
			entryCondParams = &condParams
		} else {
			condParams.Count = 2
			sr, err := s.store.Search(r.Context(), condParams)
			if err != nil {
				if isTransaction {
					writeOperationOutcome(w, http.StatusInternalServerError, "exception", fmt.Sprintf("entry[%d]: conditional search failed", i))
					return true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusInternalServerError, fmt.Sprintf("entry[%d]: conditional search failed", i))
				return false
			}
			if sr.Total > 1 {
				msg := fmt.Sprintf("entry[%d]: conditional %s matched %d resources (expected 0 or 1)", i, method, sr.Total)
				if isTransaction {
					writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", msg)
					return true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusPreconditionFailed, msg)
				return false
			}
			if sr.Total == 1 {
				resID = sr.Matches[0].ResID
			} else if method == "PATCH" {
				msg := fmt.Sprintf("entry[%d]: conditional PATCH matched 0 %s resources", i, resType)
				if isTransaction {
					writeOperationOutcome(w, http.StatusNotFound, "not-found", msg)
					return true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusNotFound, msg)
				return false
			} else if method == "DELETE" {
				if expectedVersion > 0 {
					msg := fmt.Sprintf("entry[%d]: conditional DELETE matched 0 %s resources (expected version %d)", i, resType, expectedVersion)
					if isTransaction {
						writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", msg)
						return true
					}
					responseEntries[i] = bundleErrorResponse(http.StatusPreconditionFailed, msg)
					return false
				}
				// 0 matches on conditional DELETE is an idempotent 204 No Content
				responseEntries[i] = map[string]any{
					"response": map[string]any{"status": "204 No Content"},
				}
				return false
			}
		}
	}
	ec := &bundleEntryCtx{
		index:              i,
		entry:              entry,
		method:             method,
		resType:            resType,
		resID:              resID,
		expectedVersion:    expectedVersion,
		entryCascadeDelete: entryCascadeDelete,
		entryCondParams:    entryCondParams,
	}
	if ec.method == "PATCH" {
		if done, aborted := s.applyBundlePatchEntry(st, ec); done {
			return aborted
		}
	}
	if ec.method == "DELETE" {
		return s.executeBundleDeleteEntry(st, ec)
	}
	return s.executeBundleWriteEntry(st, ec)
}

// applyBundlePatchEntry handles PATCH entries by reading the current resource,
// applying RFC 6902 / RFC 7396 / FHIRPath patch, and converting the entry to PUT.
func (s *Server) applyBundlePatchEntry(st *bundleExecState, ec *bundleEntryCtx) (done, aborted bool) {
	w := st.w
	r := st.r
	tenant := st.tenant
	secCtx := st.secCtx
	hasSecCtx := st.hasSecCtx
	isTransaction := st.isTransaction
	responseEntries := st.responseEntries
	i := ec.index
	entry := ec.entry
	resType := ec.resType
	resID := ec.resID
	expectedVersion := ec.expectedVersion
	if resID == "" || s.store == nil {
		msg := fmt.Sprintf("entry[%d]: PATCH requires resource ID and active store", i)
		if isTransaction {
			writeOperationOutcome(w, http.StatusBadRequest, "required", msg)
			return true, true
		}
		responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, msg)
		return true, false
	}
	if _, ok := s.protoRegistry[resType]; !ok {
		msg := fmt.Sprintf("entry[%d]: resource type %s not registered", i, resType)
		if isTransaction {
			writeOperationOutcome(w, http.StatusBadRequest, "not-supported", msg)
			return true, true
		}
		responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, msg)
		return true, false
	}
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), tenant, resType, resID, secCtx.GetPatientId())
		if err != nil {
			if isTransaction {
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
				return true, true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusInternalServerError, "internal security check error")
			return true, false
		}
		if exists && !allowed {
			msg := fmt.Sprintf("entry[%d]: patient-scoped token (%s) cannot patch %s/%s outside patient compartment",
				i, secCtx.GetPatientId(), resType, resID)
			if isTransaction {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
				return true, true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusForbidden, msg)
			return true, false
		}
	}
	currentRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		msg := fmt.Sprintf("entry[%d]: %s/%s not found", i, resType, resID)
		if isTransaction {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", msg)
			return true, true
		}
		responseEntries[i] = bundleErrorResponse(http.StatusNotFound, msg)
		return true, false
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		msg := fmt.Sprintf("entry[%d]: %s/%s has been deleted", i, resType, resID)
		if isTransaction {
			writeOperationOutcome(w, http.StatusGone, "deleted", msg)
			return true, true
		}
		responseEntries[i] = bundleErrorResponse(http.StatusGone, msg)
		return true, false
	}
	if err != nil {
		if isTransaction {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", err.Error())
			return true, true
		}
		responseEntries[i] = bundleErrorResponse(http.StatusInternalServerError, err.Error())
		return true, false
	}
	if hasSecCtx {
		if constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionUpdate); constrained {
			if !s.resourceSatisfiesScopeConstraints(tenant, resType, resID, currentRec.ResourceProto, constraints) {
				msg := fmt.Sprintf("entry[%d]: insufficient granular SMART v2 scope to patch %s/%s", i, resType, resID)
				if isTransaction {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden", msg)
					return true, true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusForbidden, msg)
				return true, false
			}
		}
	}
	if expectedVersion > 0 && currentRec.ResVersion != expectedVersion {
		msg := fmt.Sprintf("entry[%d]: version conflict on %s/%s", i, resType, resID)
		if isTransaction {
			writeOperationOutcome(w, http.StatusPreconditionFailed, "conflict", msg)
			return true, true
		}
		responseEntries[i] = bundleErrorResponse(http.StatusPreconditionFailed, msg)
		return true, false
	}
	if expectedVersion == 0 {
		expectedVersion = currentRec.ResVersion
	}
	currentJSON, err := s.protoToJSONWithMeta(resType, currentRec.ResourceProto, 0, time.Time{})
	if err != nil {
		if isTransaction {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to decode existing resource")
			return true, true
		}
		responseEntries[i] = bundleErrorResponse(http.StatusInternalServerError, "failed to decode existing resource")
		return true, false
	}
	trimmedPatch := bytes.TrimSpace(entry.Resource)
	var patchedJSON []byte
	if len(trimmedPatch) > 0 && trimmedPatch[0] == '[' {
		var status int
		patchedJSON, status, err = ApplyJSONPatch(currentJSON, trimmedPatch)
		if err != nil {
			if isTransaction {
				writeOperationOutcome(w, status, "invalid", fmt.Sprintf("entry[%d]: %v", i, err))
				return true, true
			}
			responseEntries[i] = bundleErrorResponse(status, fmt.Sprintf("entry[%d]: %v", i, err))
			return true, false
		}
	} else if isFHIRParametersPatch(trimmedPatch) {
		var status int
		patchedJSON, status, err = ApplyFHIRPatch(currentJSON, trimmedPatch)
		if err != nil {
			if isTransaction {
				writeOperationOutcome(w, status, "invalid", fmt.Sprintf("entry[%d]: %v", i, err))
				return true, true
			}
			responseEntries[i] = bundleErrorResponse(status, fmt.Sprintf("entry[%d]: %v", i, err))
			return true, false
		}
	} else {
		patchedJSON, err = ApplyMergePatch(currentJSON, trimmedPatch)
		if err != nil {
			if isTransaction {
				writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("entry[%d]: %v", i, err))
				return true, true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, fmt.Sprintf("entry[%d]: %v", i, err))
			return true, false
		}
	}
	var patchedMap map[string]any
	if err := json.Unmarshal(patchedJSON, &patchedMap); err == nil {
		if rt, ok := patchedMap["resourceType"].(string); !ok || rt != resType {
			msg := fmt.Sprintf("entry[%d]: PATCH cannot change resourceType from %q to %v", i, resType, patchedMap["resourceType"])
			if isTransaction {
				writeOperationOutcome(w, http.StatusBadRequest, "invariant", msg)
				return true, true
			}
			responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, msg)
			return true, false
		}
		if rawID, hasID := patchedMap["id"]; hasID && rawID != nil {
			idStr, ok := rawID.(string)
			if !ok || (idStr != "" && idStr != resID) {
				msg := fmt.Sprintf("entry[%d]: PATCH cannot change resource id from %q to %v", i, resID, rawID)
				if isTransaction {
					writeOperationOutcome(w, http.StatusBadRequest, "invariant", msg)
					return true, true
				}
				responseEntries[i] = bundleErrorResponse(http.StatusBadRequest, msg)
				return true, false
			}
		}
		patchedMap["id"] = resID
		if remars, err := json.Marshal(patchedMap); err == nil {
			patchedJSON = remars
		}
	}
	resolvedPatch, refStatus, refErr := s.resolveConditionalReferencesInJSON(r.Context(), tenant, patchedJSON, st.inBundleIndexed)
	if refErr != nil {
		msg := fmt.Sprintf("entry[%d]: %v", i, refErr)
		if isTransaction {
			writeOperationOutcome(w, refStatus, conditionalRefOutcomeCode(refStatus), msg)
			return true, true
		}
		responseEntries[i] = bundleErrorResponse(refStatus, msg)
		return true, false
	}
	entry.Resource = resolvedPatch
	ec.entry = entry
	ec.method = "PUT"
	ec.expectedVersion = expectedVersion
	return false, false
}
