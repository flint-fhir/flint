package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

func (s *Server) authorizeFHIRTenantRequest(w http.ResponseWriter, r *http.Request, secCtx *auth.SecurityContext, reqTenant string, parts []string) bool {
	resType := parts[3]
	isBulkExportOp := resType == "$export" || resType == "$export-poll" || resType == "$export-file" ||
		resType == "$import" || resType == "$import-poll" || resType == "$certify" ||
		resType == "$bulk-publish" || resType == "$bulk-publish-file" ||
		resType == "$uds-plus-manifest" || resType == "$uds-plus-ndjson" || resType == "$uds-plus-resource" ||
		resType == "$mcp" ||
		(strings.EqualFold(resType, "Patient") && len(parts) == 5 && parts[4] == "$export") ||
		(strings.EqualFold(resType, "Patient") && len(parts) == 6 && parts[5] == "$export") ||
		(strings.EqualFold(resType, "Group") && len(parts) == 6 && parts[5] == "$export")

	if isBulkExportOp {
		return true
	}

	switch r.Method {
	case http.MethodGet, http.MethodHead:
		return s.authorizeFHIRReadRequest(w, r, secCtx, reqTenant, resType, parts)
	case http.MethodPost:
		return s.authorizeFHIRPostRequest(w, r, secCtx, reqTenant, resType, parts)
	case http.MethodPut, http.MethodPatch:
		return s.authorizeFHIRUpdateRequest(w, r, secCtx, reqTenant, resType, parts)
	case http.MethodDelete:
		return s.authorizeFHIRDeleteRequest(w, r, secCtx, reqTenant, resType, parts)
	default:
		return true
	}
}

func (s *Server) authorizeFHIRReadRequest(w http.ResponseWriter, r *http.Request, secCtx *auth.SecurityContext, reqTenant, resType string, parts []string) bool {
	if isTerminologyOp(parts) {
		if !auth.Allows(secCtx, resType, auth.ActionRead) && !auth.Allows(secCtx, resType, auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for terminology operation on %s", resType))
			return false
		}
	} else if isMeasureOp(parts) {
		if !auth.Allows(secCtx, "Measure", auth.ActionRead) && !auth.Allows(secCtx, "Measure", auth.ActionSearch) &&
			!auth.Allows(secCtx, "Patient", auth.ActionRead) && !auth.Allows(secCtx, "Patient", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Measure/$evaluate-measure")
			return false
		}
	} else if isPlanApplyOp(parts) {
		// Detailed SMART scope and patient compartment checks are enforced in handlePlanDefinitionApply / handleActivityDefinitionApply
		// alongside baseline scope and Patient/{id} compartment isolation here.
		if len(secCtx.GetScopes()) == 0 {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for operation")
			return false
		}
		if len(parts) == 6 && strings.EqualFold(resType, "Patient") {
			id := parts[4]
			if !auth.Allows(secCtx, "Patient", auth.ActionRead) && !auth.Allows(secCtx, "Patient", auth.ActionSearch) &&
				!auth.Allows(secCtx, "Patient", auth.ActionCreate) && !auth.Allows(secCtx, "Patient", auth.ActionUpdate) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for Patient/%s", parts[5]))
				return false
			}
			if auth.IsPatientRestricted(secCtx) && cleanID(id) != cleanID(secCtx.GetPatientId()) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot access %s for patient %s",
						secCtx.GetPatientId(), parts[5], id))
				return false
			}
		}
	} else if isQuestionnairePopulateOp(parts) {
		hasQScope := auth.Allows(secCtx, "Questionnaire", auth.ActionRead) ||
			auth.Allows(secCtx, "Questionnaire", auth.ActionSearch) ||
			auth.Allows(secCtx, "QuestionnaireResponse", auth.ActionCreate)
		hasPatScope := auth.Allows(secCtx, "Patient", auth.ActionRead) ||
			auth.Allows(secCtx, "Patient", auth.ActionSearch)
		if !hasQScope || !hasPatScope {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Questionnaire/$populate (requires Questionnaire and Patient read/search scope)")
			return false
		}
	} else if len(parts) == 5 && strings.EqualFold(resType, "DocumentReference") && parts[4] == "$docref" {
		hasDocScope := auth.Allows(secCtx, "DocumentReference", auth.ActionRead) || auth.Allows(secCtx, "DocumentReference", auth.ActionSearch)
		hasPatScope := auth.Allows(secCtx, "Patient", auth.ActionRead) || auth.Allows(secCtx, "Patient", auth.ActionSearch)
		if !hasDocScope || !hasPatScope {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for DocumentReference/$docref (requires DocumentReference and Patient read/search scope)")
			return false
		}
	} else if len(parts) == 6 && strings.EqualFold(resType, "Composition") && parts[5] == "$document" {
		if !auth.Allows(secCtx, "Composition", auth.ActionRead) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Composition/$document")
			return false
		}
		if auth.IsPatientRestricted(secCtx) && s.store != nil {
			exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), reqTenant, "Composition", parts[4], secCtx.GetPatientId())
			if err != nil {
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
				return false
			}
			if exists && !allowed {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot access Composition/%s outside patient compartment",
						secCtx.GetPatientId(), parts[4]))
				return false
			}
		}
	} else if len(parts) == 6 && parts[5] == "$provenance" {
		id := parts[4]
		if !auth.Allows(secCtx, "Provenance", auth.ActionRead) && !auth.Allows(secCtx, "Provenance", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for $provenance (requires Provenance read or search scope)")
			return false
		}
		if auth.IsPatientRestricted(secCtx) {
			if strings.EqualFold(resType, "Patient") && cleanID(id) != cleanID(secCtx.GetPatientId()) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot access patient %s",
						secCtx.GetPatientId(), id))
				return false
			}
			if !strings.EqualFold(resType, "Patient") && store.IsPatientCompartmentResourceType(resType) && s.store != nil {
				exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), reqTenant, resType, id, secCtx.GetPatientId())
				if err != nil {
					writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
					return false
				}
				if exists && !allowed {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot access $provenance for %s/%s outside patient compartment",
							secCtx.GetPatientId(), resType, id))
					return false
				}
			}
		}
	} else if resType == "$igs" || resType == "$install-ig" || resType == "$load-ig" {
		if !isAdminIGReadAllowed(secCtx) && !isAdminIGWriteAllowed(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient SMART scope for "+resType)
			return false
		}
	} else if resType == "$subscriptions-ws" {
		if !auth.Allows(secCtx, "Subscription", auth.ActionRead) && !auth.Allows(secCtx, "Subscription", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for $subscriptions-ws")
			return false
		}
	} else if resType == "_history" || resType == "$meta" {
		// System-level history or $meta: GET /{tenant}/_history or GET /{tenant}/$meta
		if len(secCtx.GetScopes()) == 0 {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for system operation "+resType)
			return false
		}
	} else if len(parts) == 5 && strings.EqualFold(resType, "Subscription") && isSubscriptionOpName(parts[4]) {
		if !auth.Allows(secCtx, "Subscription", auth.ActionRead) && !auth.Allows(secCtx, "Subscription", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for %s on Subscription", parts[4]))
			return false
		}
	} else if len(parts) == 5 && (parts[4] == "_history" || parts[4] == "$meta") {
		// Type-level history or $meta
		if !auth.Allows(secCtx, resType, auth.ActionRead) && !auth.Allows(secCtx, resType, auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for %s on %s", parts[4], resType))
			return false
		}
		if auth.IsPatientRestricted(secCtx) && !strings.EqualFold(resType, "Patient") && !store.IsPatientCompartmentResourceType(resType) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot read %s of non-compartment resource %s",
					secCtx.GetPatientId(), parts[4], resType))
			return false
		}
	} else if len(parts) == 6 && store.IsCompartmentType(resType) && !strings.HasPrefix(parts[5], "$") && parts[5] != "_history" {
		// Compartment search: GET /{tenant}/{compartmentType}/{compartmentId}/{targetType}
		compType := store.CanonicalCompartmentType(resType)
		compID := parts[4]
		targetType := parts[5]
		if auth.IsPatientRestricted(secCtx) {
			if strings.EqualFold(compType, "Patient") && cleanID(compID) != cleanID(secCtx.GetPatientId()) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot access patient %s",
						secCtx.GetPatientId(), compID))
				return false
			}
			if !strings.EqualFold(compType, "Patient") && store.IsPatientCompartmentResourceType(compType) && s.store != nil {
				exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), reqTenant, compType, compID, secCtx.GetPatientId())
				if err != nil {
					writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
					return false
				}
				if exists && !allowed {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot access %s/%s outside patient compartment",
							secCtx.GetPatientId(), compType, compID))
					return false
				}
			}
		}
		if targetType == "*" {
			if len(secCtx.GetScopes()) == 0 {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for wildcard compartment search")
				return false
			}
		} else if !s.enforceSearchScopeAndCompartment(w, r, secCtx, targetType) {
			return false
		}
	} else if len(parts) == 6 && strings.EqualFold(resType, "Group") && parts[5] == "$everything" {
		if !auth.Allows(secCtx, "Group", auth.ActionRead) && !auth.Allows(secCtx, "Group", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Group/$everything")
			return false
		}
		if auth.IsPatientRestricted(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"patient-scoped token cannot invoke multi-patient Group/$everything; use /Patient/{id}/$everything")
			return false
		}
	} else if len(parts) == 6 && strings.EqualFold(resType, "Subscription") && isSubscriptionOpName(parts[5]) {
		if !auth.Allows(secCtx, "Subscription", auth.ActionRead) && !auth.Allows(secCtx, "Subscription", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for %s on Subscription", parts[5]))
			return false
		}
	} else if len(parts) >= 5 {
		// Read / VRead / Instance History / $everything / $meta / Patient/{id}/$export: GET /{tenant}/{resourceType}/{id}...
		id := parts[4]
		if !auth.Allows(secCtx, resType, auth.ActionRead) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for read on %s", resType))
			return false
		}

		// Patient compartment enforcement on point reads, vread, _history, $everything, $meta, and $export
		if auth.IsPatientRestricted(secCtx) {
			if strings.EqualFold(resType, "Patient") && cleanID(id) != cleanID(secCtx.GetPatientId()) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot access patient %s",
						secCtx.GetPatientId(), id))
				return false
			}
			if !strings.EqualFold(resType, "Patient") && store.IsPatientCompartmentResourceType(resType) && s.store != nil {
				_, allowed, err := s.checkExistingResourceCompartment(r.Context(), reqTenant, resType, id, secCtx.GetPatientId())
				if err != nil {
					s.logger.Error("patient compartment check failed", "error", err, "type", resType, "id", id)
					writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
					return false
				}
				if !allowed {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot access %s/%s outside patient compartment",
							secCtx.GetPatientId(), resType, id))
					return false
				}
			}
		}
	} else if !s.enforceSearchScopeAndCompartment(w, r, secCtx, resType) {
		// Search: GET /{tenant}/{resourceType}
		return false
	}
	return true
}
