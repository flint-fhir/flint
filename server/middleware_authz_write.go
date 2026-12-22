package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

func (s *Server) authorizeFHIRPostRequest(w http.ResponseWriter, r *http.Request, secCtx *auth.SecurityContext, reqTenant, resType string, parts []string) bool {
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
	} else if isQuestionnaireExtractOp(parts) {
		if !auth.Allows(secCtx, "QuestionnaireResponse", auth.ActionRead) && !auth.Allows(secCtx, "QuestionnaireResponse", auth.ActionCreate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for QuestionnaireResponse/$extract")
			return false
		}
		if len(parts) == 6 && auth.IsPatientRestricted(secCtx) && s.store != nil {
			exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), reqTenant, "QuestionnaireResponse", parts[4], secCtx.GetPatientId())
			if err != nil {
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
				return false
			}
			if exists && !allowed {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot access QuestionnaireResponse/%s outside patient compartment",
						secCtx.GetPatientId(), parts[4]))
				return false
			}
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
	} else if len(parts) == 5 && resType == "cds-services" {
		if !auth.Allows(secCtx, "Patient", auth.ActionRead) && !auth.Allows(secCtx, "Patient", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for CDS Hooks service invocation")
			return false
		}
	} else if len(parts) == 5 && strings.EqualFold(resType, "Patient") && (parts[4] == "$match" || parts[4] == "$member-match") {
		if !auth.Allows(secCtx, "Patient", auth.ActionSearch) && !auth.Allows(secCtx, "Patient", auth.ActionRead) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Patient/"+parts[4])
			return false
		}
	} else if len(parts) == 5 && strings.EqualFold(resType, "Patient") && parts[4] == "$reassign-patient" {
		if auth.IsPatientRestricted(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"patient-scoped token cannot invoke Patient/$reassign-patient")
			return false
		}
		if !s.hasPatientReassignAuthority(secCtx, reqTenant) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient role or scope for Patient/$reassign-patient")
			return false
		}
	} else if len(parts) == 4 && resType == "$refresh-analytics-views" {
		if auth.IsPatientRestricted(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"patient-scoped token cannot invoke $refresh-analytics-views")
			return false
		}
		if !s.hasPatientReassignAuthority(secCtx, reqTenant) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient role or scope for $refresh-analytics-views")
			return false
		}
	} else if len(parts) == 5 && strings.EqualFold(resType, "Claim") && parts[4] == "$submit" {
		if !auth.Allows(secCtx, "Claim", auth.ActionCreate) && !auth.Allows(secCtx, "Claim", auth.ActionUpdate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Claim/$submit (requires Claim create or update scope)")
			return false
		}
	} else if len(parts) == 6 && strings.EqualFold(resType, "Patient") && (parts[5] == "$summary" || parts[5] == "$everything") {
		id := parts[4]
		if !auth.Allows(secCtx, "Patient", auth.ActionRead) && !auth.Allows(secCtx, "Patient", auth.ActionSearch) {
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
	} else if len(parts) == 6 && strings.EqualFold(resType, "Encounter") && parts[5] == "$everything" {
		id := parts[4]
		if !auth.Allows(secCtx, "Encounter", auth.ActionRead) && !auth.Allows(secCtx, "Encounter", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Encounter/$everything")
			return false
		}
		if auth.IsPatientRestricted(secCtx) && s.store != nil {
			exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), reqTenant, "Encounter", id, secCtx.GetPatientId())
			if err != nil {
				writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
				return false
			}
			if exists && !allowed {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot access Encounter/%s outside patient compartment",
						secCtx.GetPatientId(), id))
				return false
			}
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
	} else if len(parts) == 6 && (parts[5] == "$meta-add" || parts[5] == "$meta-delete") {
		id := parts[4]
		if !auth.Allows(secCtx, resType, auth.ActionUpdate) && !auth.Allows(secCtx, resType, auth.ActionCreate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for %s on %s", parts[5], resType))
			return false
		}
		if auth.IsPatientRestricted(secCtx) {
			if strings.EqualFold(resType, "Patient") && cleanID(id) != cleanID(secCtx.GetPatientId()) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot mutate meta of patient %s",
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
						fmt.Sprintf("patient-scoped token (%s) cannot mutate meta of %s/%s outside patient compartment",
							secCtx.GetPatientId(), resType, id))
					return false
				}
			}
		}
	} else if len(parts) == 4 && resType == "_search" {
		// System-level POST search: POST /{tenant}/_search
		if len(secCtx.GetScopes()) == 0 {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for system search")
			return false
		}
	} else if len(parts) == 6 && parts[5] == "$graph" {
		id := parts[4]
		if !auth.Allows(secCtx, resType, auth.ActionRead) && !auth.Allows(secCtx, resType, auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for $graph on %s", resType))
			return false
		}
		if auth.IsPatientRestricted(secCtx) {
			if strings.EqualFold(resType, "Patient") && cleanID(id) != cleanID(secCtx.GetPatientId()) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot access $graph for patient %s",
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
						fmt.Sprintf("patient-scoped token (%s) cannot access $graph for %s/%s outside patient compartment",
							secCtx.GetPatientId(), resType, id))
					return false
				}
			}
		}
	} else if len(parts) == 7 && store.IsCompartmentType(resType) && !strings.HasPrefix(parts[5], "$") && parts[5] != "_history" && parts[6] == "_search" {
		// POST-based compartment search: POST /{tenant}/{compartmentType}/{compartmentId}/{targetType}/_search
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
	} else if len(parts) >= 5 && parts[4] == "_search" {
		// POST-based search: POST /{tenant}/{resourceType}/_search
		if !s.enforceSearchScopeAndCompartment(w, r, secCtx, resType) {
			return false
		}
	} else if len(parts) >= 5 && (parts[4] == "$validate" || (len(parts) == 6 && parts[5] == "$validate")) {
		// Validate operation: POST /{tenant}/{resourceType}/$validate or /{tenant}/{resourceType}/{id}/$validate
		if !auth.Allows(secCtx, resType, auth.ActionRead) && !auth.Allows(secCtx, resType, auth.ActionCreate) && !auth.Allows(secCtx, resType, auth.ActionUpdate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for validate on %s", resType))
			return false
		}
	} else if strings.EqualFold(resType, "Subscription") && ((len(parts) == 5 && isSubscriptionOpName(parts[4])) || (len(parts) == 6 && isSubscriptionOpName(parts[5]))) {
		if !auth.Allows(secCtx, "Subscription", auth.ActionRead) && !auth.Allows(secCtx, "Subscription", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Subscription operation")
			return false
		}
	} else if len(parts) == 6 && strings.EqualFold(resType, "Patient") && parts[5] == "$purge" {
		id := parts[4]
		if !auth.Allows(secCtx, "Patient", auth.ActionDelete) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for Patient/$purge (requires Patient delete scope)")
			return false
		}
		if auth.IsPatientRestricted(secCtx) && cleanID(id) != cleanID(secCtx.GetPatientId()) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot purge patient %s",
					secCtx.GetPatientId(), id))
			return false
		}
	} else if resType == "$expunge" || (len(parts) == 5 && parts[4] == "$expunge") || (len(parts) == 6 && parts[5] == "$expunge") {
		if auth.IsPatientRestricted(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"patient-scoped tokens cannot invoke $expunge")
			return false
		}
		targetType := resType
		if resType == "$expunge" {
			targetType = "*"
		}
		if !auth.Allows(secCtx, targetType, auth.ActionDelete) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for $expunge on %s (requires delete scope)", targetType))
			return false
		}
	} else if resType == "$reindex" || (len(parts) == 5 && parts[4] == "$reindex") || (len(parts) == 6 && parts[5] == "$reindex") {
		// Detailed SMART scope checks are enforced in handleReindex.
	} else if resType == "$install-ig" || resType == "$load-ig" {
		if !isAdminIGWriteAllowed(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient SMART scope for $install-ig (requires system or user ImplementationGuide write scope)")
			return false
		}
	} else if resType == "$igs" {
		if !isAdminIGReadAllowed(secCtx) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient SMART scope for $igs")
			return false
		}
	} else if resType == "$diff" || (len(parts) == 5 && parts[4] == "$diff") || (len(parts) == 6 && parts[5] == "$diff") {
		if resType == "$diff" {
			if len(secCtx.GetScopes()) == 0 {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for $diff")
				return false
			}
		} else {
			if !auth.Allows(secCtx, resType, auth.ActionRead) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient scope for $diff on %s", resType))
				return false
			}
			if len(parts) == 6 && auth.IsPatientRestricted(secCtx) {
				id := parts[4]
				if strings.EqualFold(resType, "Patient") && cleanID(id) != cleanID(secCtx.GetPatientId()) {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot access $diff for patient %s",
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
							fmt.Sprintf("patient-scoped token (%s) cannot access $diff for %s/%s outside patient compartment",
								secCtx.GetPatientId(), resType, id))
						return false
					}
				}
			}
		}
	} else if resType == "$validate" {
		// System-level validate: POST /{tenant}/$validate
		if !auth.Allows(secCtx, "*", auth.ActionRead) && !auth.Allows(secCtx, "*", auth.ActionCreate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				"insufficient scope for validate")
			return false
		}
	} else {
		// Create: POST /{tenant}/{resourceType}
		if !auth.Allows(secCtx, resType, auth.ActionCreate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope for create on %s", resType))
			return false
		}
		if auth.IsPatientRestricted(secCtx) && !strings.EqualFold(resType, "Patient") && !store.IsPatientCompartmentResourceType(resType) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot create non-compartment resource %s",
					secCtx.GetPatientId(), resType))
			return false
		}
	}
	return true
}

func (s *Server) authorizeFHIRUpdateRequest(w http.ResponseWriter, r *http.Request, secCtx *auth.SecurityContext, reqTenant, resType string, parts []string) bool {
	if !auth.Allows(secCtx, resType, auth.ActionUpdate) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden",
			fmt.Sprintf("insufficient scope for update on %s", resType))
		return false
	}
	if auth.IsPatientRestricted(secCtx) {
		if !strings.EqualFold(resType, "Patient") && !store.IsPatientCompartmentResourceType(resType) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot update non-compartment resource %s",
					secCtx.GetPatientId(), resType))
			return false
		}
		if len(parts) >= 5 {
			id := parts[4]
			if strings.EqualFold(resType, "Patient") && cleanID(id) != cleanID(secCtx.GetPatientId()) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot update patient %s",
						secCtx.GetPatientId(), id))
				return false
			}
			if !strings.EqualFold(resType, "Patient") && store.IsPatientCompartmentResourceType(resType) && s.store != nil {
				exists, allowed, err := s.checkExistingResourceCompartment(r.Context(), reqTenant, resType, id, secCtx.GetPatientId())
				if err != nil {
					s.logger.Error("patient compartment check on PUT/PATCH failed", "error", err, "type", resType, "id", id)
					writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
					return false
				}
				if exists && !allowed {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot update %s/%s belonging to another patient",
							secCtx.GetPatientId(), resType, id))
					return false
				}
			}
		}
	}
	return true
}

func (s *Server) authorizeFHIRDeleteRequest(w http.ResponseWriter, r *http.Request, secCtx *auth.SecurityContext, reqTenant, resType string, parts []string) bool {
	if !auth.Allows(secCtx, resType, auth.ActionDelete) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden",
			fmt.Sprintf("insufficient scope for delete on %s", resType))
		return false
	}
	if auth.IsPatientRestricted(secCtx) {
		if !strings.EqualFold(resType, "Patient") && !store.IsPatientCompartmentResourceType(resType) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("patient-scoped token (%s) cannot delete non-compartment resource %s",
					secCtx.GetPatientId(), resType))
			return false
		}
		if len(parts) >= 5 {
			id := parts[4]
			if strings.EqualFold(resType, "Patient") && cleanID(id) != cleanID(secCtx.GetPatientId()) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("patient-scoped token (%s) cannot delete patient %s",
						secCtx.GetPatientId(), id))
				return false
			}
			if !strings.EqualFold(resType, "Patient") && store.IsPatientCompartmentResourceType(resType) && s.store != nil {
				_, allowed, err := s.checkExistingResourceCompartment(r.Context(), reqTenant, resType, id, secCtx.GetPatientId())
				if err != nil {
					s.logger.Error("patient compartment check on DELETE failed", "error", err, "type", resType, "id", id)
					writeOperationOutcome(w, http.StatusInternalServerError, "exception", "internal security check error")
					return false
				}
				if !allowed {
					writeOperationOutcome(w, http.StatusForbidden, "forbidden",
						fmt.Sprintf("patient-scoped token (%s) cannot delete %s/%s outside patient compartment",
							secCtx.GetPatientId(), resType, id))
					return false
				}
			}
		}
	}
	return true
}
