package server

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/flint-fhir/flint/pkg/txclient"
)

// handleValueSetExpand handles GET/POST /fhir/r4/{tenant}/ValueSet/$expand and /ValueSet/{id}/$expand.
func (s *Server) handleValueSetExpand(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	vsID := r.PathValue("id")
	req := s.extractTerminologyRequest(r, "ValueSet")
	params := req.Values
	inlineVS := req.InlineResource
	vsURL := params["url"]

	if vsID == "" && vsURL == "" && inlineVS == nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "ValueSet/$expand requires 'url' parameter, instance id, or inline ValueSet")
		return
	}

	ec := req.evalContext()
	ctx := withTxEvalContext(r.Context(), ec)

	if s.txClient != nil && len(req.TxResources) == 0 {
		localVSMap, needsExt := s.valueSetNeedsExternalFederation(ctx, tenant, vsID, vsURL, inlineVS)
		if needsExt {
			txVS, txErr := s.expandValueSetViaTxClient(ctx, params, vsID, vsURL, inlineVS, localVSMap)
			if txErr == nil && txVS != nil {
				if vsID != "" && txVS["id"] == nil {
					txVS["id"] = vsID
				}
				s.writeTerminologyResourceResponse(w, r, "ValueSet", txVS)
				return
			}
			if ue, ok := txclient.AsUpstreamError(txErr); !ok || !ue.IsTransient() || !s.txClient.FailOpen() {
				s.writeUpstreamTerminologyError(w, txErr)
				return
			}
			// Transient upstream error with FailOpen=true: try local partial fallback if available.
			if vsMeta, concepts, evalErr := s.evaluateValueSetFull(ctx, tenant, vsID, vsURL, inlineVS, 0, false); evalErr == nil && len(concepts) > 0 {
				if vsID != "" && vsMeta.ID == "" {
					vsMeta.ID = vsID
				}
				s.writeTerminologyResourceResponse(w, r, "ValueSet", buildExpansionFromEvaluation(vsMeta, ec, concepts, req))
				return
			}
			s.writeUpstreamTerminologyError(w, txErr)
			return
		}
	}

	vsMeta, concepts, evalErr := s.evaluateValueSetFull(ctx, tenant, vsID, vsURL, inlineVS, 0, false)
	if evalErr != nil {
		writeTxEvalError(w, r, evalErr)
		return
	}
	if !req.Explicit["count"] && len(concepts) > 1000 {
		writeTxEvalError(w, r, &txEvalError{
			HTTPStatus:  http.StatusUnprocessableEntity,
			IssueCode:   "too-costly",
			TxIssueType: "too-costly",
			MessageID:   "VALUESET_TOO_COSTLY",
			Message:     fmt.Sprintf("The value set expansion has too many codes to display (%d); specify count parameter", len(concepts)),
		})
		return
	}
	if vsID != "" && vsMeta.ID == "" {
		vsMeta.ID = vsID
	}
	out := buildExpansionFromEvaluation(vsMeta, ec, concepts, req)
	s.writeTerminologyResourceResponse(w, r, "ValueSet", out)
}

// handleValueSetValidateCode handles GET/POST /fhir/r4/{tenant}/ValueSet/$validate-code and /ValueSet/{id}/$validate-code.
func (s *Server) handleValueSetValidateCode(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	vsID := r.PathValue("id")
	req := s.extractTerminologyRequest(r, "ValueSet")
	vsURL := req.Values["url"]

	if vsID == "" && vsURL == "" && req.InlineResource == nil {
		writeTxEvalError(w, r, &txEvalError{
			HTTPStatus:  http.StatusBadRequest,
			IssueCode:   "required",
			TxIssueType: "invalid-data",
			Message:     "ValueSet/$validate-code requires 'url' parameter, instance id, or inline ValueSet",
		})
		return
	}

	ctx := withTxEvalContext(r.Context(), req.evalContext())
	outParams, evalErr := s.evaluateValidateCode(ctx, tenant, "ValueSet", vsID, vsURL, req.InlineResource, req)
	if evalErr != nil {
		writeTxEvalError(w, r, evalErr)
		return
	}
	s.writeTerminologyResourceResponse(w, r, "Parameters", outParams)
}

func (s *Server) handleValueSetBatchValidateCode(w http.ResponseWriter, r *http.Request) {
	s.handleBatchValidateCodeImpl(w, r, "ValueSet")
}

func (s *Server) handleCodeSystemBatchValidateCode(w http.ResponseWriter, r *http.Request) {
	s.handleBatchValidateCodeImpl(w, r, "CodeSystem")
}

// handleCodeSystemLookup handles GET/POST /fhir/r4/{tenant}/CodeSystem/$lookup and /CodeSystem/{id}/$lookup.
func (s *Server) handleCodeSystemLookup(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	csID := r.PathValue("id")
	req := s.extractTerminologyRequest(r, "CodeSystem")
	params := req.Values
	system := firstNonEmpty(params["system"], params["url"])
	code := params["code"]
	version := params["version"]
	if version != "" && system != "" && !strings.Contains(system, "|") {
		system = system + "|" + version
	}

	if code == "" || (system == "" && csID == "") {
		writeTxEvalError(w, r, &txEvalError{
			HTTPStatus:  http.StatusBadRequest,
			IssueCode:   "required",
			TxIssueType: "invalid-data",
			Message:     "CodeSystem/$lookup requires 'code' and 'system' (or CodeSystem instance id)",
		})
		return
	}

	ec := req.evalContext()
	ctx := withTxEvalContext(r.Context(), ec)
	csMeta, csConcepts, csErr := s.resolveCodeSystemFull(ctx, tenant, csID, system, req.InlineResource)
	var found *terminologyConcept
	if csErr == nil {
		if c, ok := codeExistsInCS(csConcepts, code, csMeta.isCaseSensitive()); ok {
			found = &c
		}
	}
	if found == nil {
		if s.txClient != nil && csID == "" && system != "" && len(req.TxResources) == 0 && !s.isCompleteLocalCodeSystem(ctx, tenant, "", system) {
			txParams, txErr := s.txClient.LookupCode(ctx, params)
			if txErr == nil && txParams != nil {
				s.writeTerminologyResourceResponse(w, r, "Parameters", txParams)
				return
			}
			s.writeUpstreamTerminologyError(w, txErr)
			return
		}
		if csErr != nil {
			writeTxEvalError(w, r, csErr)
			return
		}
		writeTxEvalError(w, r, &txEvalError{
			HTTPStatus:  http.StatusNotFound,
			IssueCode:   "not-found",
			TxIssueType: "invalid-code",
			MessageID:   "Unable_to_find_code__in_system",
			Message:     fmt.Sprintf("code %q not found in CodeSystem %q", code, firstNonEmpty(csMeta.URL, system, csID)),
		})
		return
	}

	var requestedProps []string
	for _, p := range req.Multi["property"] {
		for part := range strings.SplitSeq(p, ",") {
			if trimmed := strings.TrimSpace(part); trimmed != "" {
				requestedProps = appendUniqueString(requestedProps, trimmed)
			}
		}
	}
	out := formatLookupOutput(csMeta, *found, requestedProps, ec.DisplayLanguage, csConcepts, ec.UsedSupplements)
	s.writeTerminologyResourceResponse(w, r, "Parameters", out)
}

// handleCodeSystemValidateCode handles GET/POST /fhir/r4/{tenant}/CodeSystem/$validate-code and /CodeSystem/{id}/$validate-code
// per HL7 FHIR R4 OperationDefinition/CodeSystem-validate-code.
func (s *Server) handleCodeSystemValidateCode(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	csID := r.PathValue("id")
	req := s.extractTerminologyRequest(r, "CodeSystem")
	systemURL := firstNonEmpty(req.Values["url"], req.Values["system"])

	ctx := withTxEvalContext(r.Context(), req.evalContext())
	outParams, evalErr := s.evaluateValidateCode(ctx, tenant, "CodeSystem", csID, systemURL, req.InlineResource, req)
	if evalErr != nil {
		writeTxEvalError(w, r, evalErr)
		return
	}
	s.writeTerminologyResourceResponse(w, r, "Parameters", outParams)
}

// handleCodeSystemSubsumes handles GET/POST /fhir/r4/{tenant}/CodeSystem/$subsumes and /CodeSystem/{id}/$subsumes
// per HL7 FHIR R4 OperationDefinition/CodeSystem-subsumes.
func (s *Server) handleCodeSystemSubsumes(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	csID := r.PathValue("id")
	req := s.extractTerminologyRequest(r, "CodeSystem")
	params := req.Values
	inlineRes := req.InlineResource
	systemURL := firstNonEmpty(params["system"], params["url"])
	codeA := params["codeA"]
	codeB := params["codeB"]

	if req.CodingA != nil && req.CodingB != nil {
		sysA := strField(req.CodingA, "system")
		sysB := strField(req.CodingB, "system")
		if systemURL == "" {
			systemURL = firstNonEmpty(sysA, sysB)
		}
	}

	if csID == "" && systemURL == "" && inlineRes == nil {
		writeTxEvalError(w, r, &txEvalError{
			HTTPStatus:  http.StatusBadRequest,
			IssueCode:   "invalid",
			TxIssueType: "invalid-data",
			MessageID:   "SUBSUMPTION_NO_SYSTEM",
			Message:     "CodeSystem/$subsumes requires 'system' parameter or CodeSystem instance id",
		})
		return
	}
	if codeA == "" || codeB == "" {
		writeTxEvalError(w, r, &txEvalError{
			HTTPStatus:  http.StatusBadRequest,
			IssueCode:   "required",
			TxIssueType: "invalid-data",
			Message:     "CodeSystem/$subsumes requires 'codeA' and 'codeB' (or 'codingA' and 'codingB') parameters",
		})
		return
	}

	if ver := params["version"]; ver != "" && systemURL != "" && !strings.Contains(systemURL, "|") {
		systemURL = systemURL + "|" + ver
	}
	ec := req.evalContext()
	ctx := withTxEvalContext(r.Context(), ec)
	csMeta, csConcepts, csErr := s.resolveCodeSystemFull(ctx, tenant, csID, systemURL, inlineRes)
	var conceptA, conceptB terminologyConcept
	var foundA, foundB bool
	if csErr == nil {
		conceptA, foundA = codeExistsInCS(csConcepts, codeA, csMeta.isCaseSensitive())
		conceptB, foundB = codeExistsInCS(csConcepts, codeB, csMeta.isCaseSensitive())
	}

	if s.txClient != nil && csID == "" && inlineRes == nil && len(req.TxResources) == 0 && !s.isCompleteLocalCodeSystem(ctx, tenant, "", systemURL) {
		if csErr != nil || !foundA || !foundB || partialBuiltInCodeSystems[stripCanonicalVersion(systemURL)] {
			txParams, txErr := s.txClient.Subsumes(ctx, params, nil)
			if txErr == nil && txParams != nil {
				s.writeTerminologyResourceResponse(w, r, "Parameters", txParams)
				return
			}
			if ue, ok := txclient.AsUpstreamError(txErr); !ok || !ue.IsTransient() || !s.txClient.FailOpen() || csErr != nil || !foundA || !foundB {
				s.writeUpstreamTerminologyError(w, txErr)
				return
			}
		}
	}

	if csErr != nil {
		writeTxEvalError(w, r, csErr)
		return
	}
	if !foundA || !foundB {
		missing := codeA
		if foundA {
			missing = codeB
		}
		writeTxEvalError(w, r, &txEvalError{
			HTTPStatus:  http.StatusBadRequest,
			IssueCode:   "code-invalid",
			TxIssueType: "invalid-code",
			MessageID:   "Unknown_Code_in_Version",
			Message:     fmt.Sprintf("code %q is not valid in CodeSystem %q", missing, firstNonEmpty(csMeta.URL, systemURL, csID)),
		})
		return
	}

	parentsMap := buildCodeSystemParentsMap(csConcepts)
	outcome := "not-subsumed"
	// The hierarchy is keyed by the stored codes, which differ in case from the request in a case-insensitive system.
	if conceptA.Code == conceptB.Code {
		outcome = "equivalent"
	} else if codeIsAncestorOrEqual(conceptA.Code, conceptB.Code, parentsMap, false) {
		outcome = "subsumes"
	} else if codeIsAncestorOrEqual(conceptB.Code, conceptA.Code, parentsMap, false) {
		outcome = "subsumed-by"
	}

	s.writeTerminologyResourceResponse(w, r, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "outcome", "valueCode": outcome},
		},
	})
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// handleConceptMapTranslate handles GET/POST /fhir/r4/{tenant}/ConceptMap/$translate and /ConceptMap/{id}/$translate
// per HL7 FHIR R4 OperationDefinition/ConceptMap-translate.
func (s *Server) handleConceptMapTranslate(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	cmID := r.PathValue("id")
	req := s.extractTerminologyRequest(r, "ConceptMap")
	s.handleConceptMapTranslateFull(w, r, tenant, cmID, req)
}
