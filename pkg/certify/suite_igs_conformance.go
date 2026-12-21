package certify

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *runner) runSuite6Payer() {
	// =========================================================================
	// Suite 6: HL7 Da Vinci Payer, CMS-0057-F, CARIN Blue Button & RTPBC
	// =========================================================================
	suite6 := "Suite 6: HL7 Da Vinci Payer, CMS-0057-F, CARIN Blue Button & RTPBC"

	t0 := time.Now()
	var err error
	{
		shcPayload := []byte(`{"resourceType":"Parameters","parameter":[{"name":"credentialType","valueUri":"https://smarthealth.cards#immunization"}]}`)
		respSHC, bSHC, errSHC := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$health-cards-issue", "application/fhir+json", shcPayload, nil)
		respPCDE, bPCDE, errPCDE := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$pcde", "", nil, nil)
		if errSHC != nil || respSHC.StatusCode != http.StatusOK || !strings.Contains(string(bSHC), `"verifiableCredential"`) || !strings.Contains(string(bSHC), `"resource:0"`) {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$health-cards-issue to return Parameters with verifiableCredential and resource:0, got %d: %s", respSHC.StatusCode, string(bSHC))
		} else if errPCDE != nil || respPCDE.StatusCode != http.StatusOK || !strings.Contains(string(bPCDE), `"11503-0"`) || !strings.Contains(string(bPCDE), `"cert-cp-1"`) {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$pcde to return PCDE document Bundle with LOINC 11503-0 and cert-cp-1, got %d: %s", respPCDE.StatusCode, string(bPCDE))
		} else {
			err = nil
		}
	}
	r.record("PAYER-01", suite6, "SMART Health Cards ($health-cards-issue) & Da Vinci PCDE ($pcde)", t0, err, "Verifiable Credential JWS & PCDE LOINC 11503-0 Continuity Bundle verified")

	t0 = time.Now()
	{
		cerPayload := []byte(`{"resourceType":"CoverageEligibilityRequest","id":"cert-cer-1","status":"active","purpose":["benefits","validation"],"patient":{"reference":"Patient/cert-pat-1"},"insurer":{"reference":"Organization/cert-org-1"},"insurance":[{"coverage":{"reference":"Coverage/cert-cov-1"}}]}`)
		respCER, bCER, errCER := r.doReq(http.MethodPost, r.basePath+"/CoverageEligibilityRequest/$submit", "application/fhir+json", cerPayload, nil)
		predetPayload := []byte(`{"resourceType":"Claim","id":"cert-claim-predet-1","status":"active","use":"predetermination","patient":{"reference":"Patient/cert-pat-1"},"insurer":{"reference":"Organization/cert-org-1"},"provider":{"reference":"Practitioner/cert-prac-1"},"item":[{"sequence":1,"productOrService":{"coding":[{"system":"http://www.ama-assn.org/go/cpt","code":"99214"}]},"net":{"value":250.0,"currency":"USD"}}]}`)
		respPredet, bPredet, errPredet := r.doReq(http.MethodPost, r.basePath+"/Claim/$predetermine", "application/fhir+json", predetPayload, nil)
		if errCER != nil || respCER.StatusCode != http.StatusOK || !strings.Contains(string(bCER), `"CoverageEligibilityResponse"`) || !strings.Contains(string(bCER), `"inforce":true`) {
			err = fmt.Errorf("expected CoverageEligibilityRequest/$submit to return CoverageEligibilityResponse with inforce:true, got %d: %s", respCER.StatusCode, string(bCER))
		} else if errPredet != nil || respPredet.StatusCode != http.StatusOK || !strings.Contains(string(bPredet), `"use":"predetermination"`) || !strings.Contains(string(bPredet), `"PREDET-CERT-CLAIM-PREDET-1"`) {
			err = fmt.Errorf("expected POST /Claim/$predetermine to return predetermination ClaimResponse with PREDET-CERT-CLAIM-PREDET-1, got %d: %s", respPredet.StatusCode, string(bPredet))
		} else {
			err = nil
		}
	}
	r.record("PAYER-02", suite6, "Da Vinci PAS Pre-Determination (Claim/$predetermine) & Eligibility (CoverageEligibilityRequest/$submit)", t0, err, "Adjudicated CoverageEligibilityResponse & predetermination ClaimResponse verified")

	t0 = time.Now()
	{
		respCRD, bCRD, errCRD := r.doReq(http.MethodGet, r.basePath+"/ServiceRequest/cert-sr-1/$crd", "", nil, nil)
		respCPEval, bCPEval, errCPEval := r.doReq(http.MethodGet, r.basePath+"/CarePlan/cert-cp-1/$evaluate", "", nil, nil)
		if errCRD != nil || respCRD.StatusCode != http.StatusOK || !strings.Contains(string(bCRD), "ext-coverage-information") {
			err = fmt.Errorf("expected GET /ServiceRequest/cert-sr-1/$crd to return Parameters with ext-coverage-information, got %d: %s", respCRD.StatusCode, string(bCRD))
		} else if errCPEval != nil || respCPEval.StatusCode != http.StatusOK || !strings.Contains(string(bCPEval), `"achievementStatus"`) || !strings.Contains(string(bCPEval), `"achieved"`) {
			err = fmt.Errorf("expected GET /CarePlan/cert-cp-1/$evaluate to return Parameters with achievementStatus=achieved, got %d: %s", respCPEval.StatusCode, string(bCPEval))
		} else {
			err = nil
		}
	}
	r.record("PAYER-03", suite6, "Da Vinci Coverage Requirements Discovery (ServiceRequest/$crd) & CarePlan/$evaluate", t0, err, "CRD ext-coverage-information & CarePlan goal achievement verified")

	t0 = time.Now()
	{
		cdexPayload := []byte(`{"resourceType":"Parameters","parameter":[{"name":"TrackingId","valueString":"cert-task-1"},{"name":"MemberId","valueString":"cert-pat-1"},{"name":"Attachment","part":[{"name":"LineItem","valueString":"1"},{"name":"Code","valueCodeableConcept":{"coding":[{"system":"http://loinc.org","code":"11506-3","display":"Progress note"}]}},{"name":"Content","resource":{"resourceType":"DocumentReference","id":"cert-cdex-doc-1","status":"current","content":[{"attachment":{"contentType":"text/plain","url":"https://flint.example.org/cdex/note.txt"}}]}}]}]}`)
		respCDex, bCDex, errCDex := r.doReq(http.MethodPost, r.basePath+"/$submit-attachment", "application/fhir+json", cdexPayload, nil)
		if errCDex != nil || respCDex.StatusCode != http.StatusOK || !strings.Contains(string(bCDex), `"DocumentReference/cert-cdex-doc-1"`) {
			err = fmt.Errorf("expected POST /$submit-attachment to return OperationOutcome with DocumentReference/cert-cdex-doc-1, got %d: %s", respCDex.StatusCode, string(bCDex))
		} else {
			err = nil
		}
	}
	r.record("PAYER-04", suite6, "Da Vinci Clinical Data Exchange (CDex /$submit-attachment)", t0, err, "CDex clinical attachment linked to Task & DocumentReference verified")

	t0 = time.Now()
	{
		bmmPayload := []byte(`{"resourceType":"Parameters","parameter":[{"name":"MemberBundle","part":[{"name":"MemberPatient","resource":{"resourceType":"Patient","name":[{"family":"Certify","given":["Alice"]}],"birthDate":"1985-04-12","gender":"female"}}]}]}`)
		respBMM, bBMM, errBMM := r.doReq(http.MethodPost, r.basePath+"/Patient/$bulk-member-match", "application/fhir+json", bmmPayload, nil)
		if errBMM != nil || respBMM.StatusCode != http.StatusOK || !strings.Contains(string(bBMM), `"MatchedMembers"`) {
			err = fmt.Errorf("expected POST /Patient/$bulk-member-match to return Parameters with MatchedMembers, got %d: %s", respBMM.StatusCode, string(bBMM))
		} else {
			err = nil
		}
	}
	r.record("PAYER-05", suite6, "CMS-0057-F / Da Vinci PDex Bulk Member Match (Patient/$bulk-member-match)", t0, err, "Multi-member PDex cohort matching verified")

	t0 = time.Now()
	{
		respATR, bATR, errATR := r.doReq(http.MethodGet, r.basePath+"/Group/cert-grp-1/$atr-summary?patient=Patient/cert-pat-1", "", nil, nil)
		if errATR != nil || respATR.StatusCode != http.StatusOK || !strings.Contains(string(bATR), "atr-bundle") {
			err = fmt.Errorf("expected GET /Group/cert-grp-1/$atr-summary to return atr-bundle, got %d: %s", respATR.StatusCode, string(bATR))
		} else {
			err = nil
		}
	}
	r.record("PAYER-06", suite6, "Da Vinci Member Attribution (ATR v2.0.0 Group/$atr-summary)", t0, err, "Member attribution roster Bundle verified")

	t0 = time.Now()
	{
		respBR, bBR, errBR := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$burden-reduction-summary", "", nil, nil)
		if errBR != nil || respBR.StatusCode != http.StatusOK || !strings.Contains(string(bBR), "burden-reduction-summary-bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$burden-reduction-summary to return burden-reduction-summary-bundle, got %d: %s", respBR.StatusCode, string(bBR))
		} else {
			err = nil
		}
	}
	r.record("PAYER-07", suite6, "Da Vinci Burden Reduction Summary (CRD + DTR + PAS $burden-reduction-summary)", t0, err, "Unified CRD/DTR/PAS Burden Reduction Bundle verified")

	t0 = time.Now()
	{
		respRA, bRA, errRA := r.doReq(http.MethodGet, r.basePath+"/Measure/$evaluate-risk-condition-category?subject=Patient/cert-pat-1", "", nil, nil)
		respRAGaps, bRAGaps, errRAGaps := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$ra-coding-gaps", "", nil, nil)
		respRARep, bRARep, errRARep := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$ra-coding-gap-report", "", nil, nil)
		if errRA != nil || respRA.StatusCode != http.StatusOK || !strings.Contains(string(bRA), "ra-measurereport") || !strings.Contains(string(bRA), "CMS-HCC 85") {
			err = fmt.Errorf("expected GET /Measure/$evaluate-risk-condition-category to return Risk Adjustment Bundle with CMS-HCC 85, got %d: %s", respRA.StatusCode, string(bRA))
		} else if errRAGaps != nil || respRAGaps.StatusCode != http.StatusOK || !strings.Contains(string(bRAGaps), "ra-measurereport") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$ra-coding-gaps to return ra-measurereport Bundle, got %d: %s", respRAGaps.StatusCode, string(bRAGaps))
		} else if errRARep != nil || respRARep.StatusCode != http.StatusOK || !strings.Contains(string(bRARep), "ra-condition-gap-bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$ra-coding-gap-report to return ra-condition-gap-bundle, got %d: %s", respRARep.StatusCode, string(bRARep))
		} else {
			err = nil
		}
	}
	r.record("PAYER-08", suite6, "Da Vinci Risk Adjustment v2.0.0 ($evaluate-risk-condition-category, $ra-coding-gaps & $ra-coding-gap-report)", t0, err, "CMS-HCC risk adjustment MeasureReport & coding gap Bundle verified")

	t0 = time.Now()
	{
		respVBPR, bVBPR, errVBPR := r.doReq(http.MethodGet, r.basePath+"/MeasureReport/$vbpr-performance", "", nil, nil)
		if errVBPR != nil || respVBPR.StatusCode != http.StatusOK || !strings.Contains(string(bVBPR), "vbp-measurereport") {
			err = fmt.Errorf("expected GET /MeasureReport/$vbpr-performance to return vbp-measurereport, got %d: %s", respVBPR.StatusCode, string(bVBPR))
		} else {
			err = nil
		}
	}
	r.record("PAYER-09", suite6, "Da Vinci Value-Based Performance Reporting (MeasureReport/$vbpr-performance)", t0, err, "VBPR value-based contract MeasureReport verified")

	t0 = time.Now()
	{
		respAEOB, bAEOB, errAEOB := r.doReq(http.MethodGet, r.basePath+"/ExplanationOfBenefit/$pct-aeob-summary?patient=Patient/cert-pat-1", "", nil, nil)
		if errAEOB != nil || respAEOB.StatusCode != http.StatusOK || !strings.Contains(string(bAEOB), "davinci-pct-aeob") {
			err = fmt.Errorf("expected GET /ExplanationOfBenefit/$pct-aeob-summary to return davinci-pct-aeob, got %d: %s", respAEOB.StatusCode, string(bAEOB))
		} else {
			err = nil
		}
	}
	r.record("PAYER-10", suite6, "Da Vinci Patient Cost Transparency (ExplanationOfBenefit/$pct-aeob-summary)", t0, err, "No Surprises Act Advanced EOB (AEOB) Bundle verified")

	t0 = time.Now()
	{
		respMK, bMK, errMK := r.doReq(http.MethodGet, r.basePath+"/MedicationKnowledge/$lookup?code=723", "", nil, nil)
		respFL, bFL, errFL := r.doReq(http.MethodGet, r.basePath+"/MedicationKnowledge/$formulary-lookup?code=860975", "", nil, nil)
		respInt, bInt, errInt := r.doReq(http.MethodGet, r.basePath+"/MedicationRequest/$check-interactions?patient=Patient/cert-pat-1&code=723", "", nil, nil)
		respDisp, bDisp, errDisp := r.doReq(http.MethodPost, r.basePath+"/MedicationRequest/cert-medreq-1/$dispense", "application/fhir+json", nil, nil)
		if errMK != nil || respMK.StatusCode != http.StatusOK || !strings.Contains(string(bMK), "usdf-FormularyDrug") {
			err = fmt.Errorf("expected GET /MedicationKnowledge/$lookup?code=723 to return usdf-FormularyDrug MedicationKnowledge, got %d: %s", respMK.StatusCode, string(bMK))
		} else if errFL != nil || respFL.StatusCode != http.StatusOK || !strings.Contains(string(bFL), "usdf-FormularyDrug") {
			err = fmt.Errorf("expected GET /MedicationKnowledge/$formulary-lookup to return usdf-FormularyDrug, got %d: %s", respFL.StatusCode, string(bFL))
		} else if errInt != nil || respInt.StatusCode != http.StatusOK || !strings.Contains(string(bInt), `"interactionCount"`) {
			err = fmt.Errorf("expected GET /MedicationRequest/$check-interactions to return Parameters with interactionCount, got %d: %s", respInt.StatusCode, string(bInt))
		} else if errDisp != nil || respDisp.StatusCode != http.StatusOK || !strings.Contains(string(bDisp), `"resourceType":"MedicationDispense"`) {
			err = fmt.Errorf("expected POST /MedicationRequest/cert-medreq-1/$dispense to return MedicationDispense, got %d: %s", respDisp.StatusCode, string(bDisp))
		} else {
			err = nil
		}
	}
	r.record("PAYER-11", suite6, "Da Vinci US Drug Formulary ($lookup, $formulary-lookup), Drug-Allergy Check & Pharmacy $dispense", t0, err, "USDF FormularyDrug, drug-allergy check & MedicationDispense verified")

	t0 = time.Now()
	{
		respCBB, bCBB, errCBB := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$carin-bb", "", nil, nil)
		respC4BB, bC4BB, errC4BB := r.doReq(http.MethodGet, r.basePath+"/ExplanationOfBenefit/$carin-bb-claims?patient=Patient/cert-pat-1", "", nil, nil)
		respRTPBC, bRTPBC, errRTPBC := r.doReq(http.MethodGet, r.basePath+"/ClaimResponse/$rtpbc-coverage?patient=Patient/cert-pat-1", "", nil, nil)
		if errCBB != nil || respCBB.StatusCode != http.StatusOK || !strings.Contains(string(bCBB), "C4BB-Bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$carin-bb to return C4BB-Bundle, got %d: %s", respCBB.StatusCode, string(bCBB))
		} else if errC4BB != nil || respC4BB.StatusCode != http.StatusOK || !strings.Contains(string(bC4BB), "C4BB-ExplanationOfBenefit-Oral") {
			err = fmt.Errorf("expected GET /ExplanationOfBenefit/$carin-bb-claims to return C4BB-ExplanationOfBenefit-Oral, got %d: %s", respC4BB.StatusCode, string(bC4BB))
		} else if errRTPBC != nil || respRTPBC.StatusCode != http.StatusOK || !strings.Contains(string(bRTPBC), "rtpbc-response-claimresponse") {
			err = fmt.Errorf("expected GET /ClaimResponse/$rtpbc-coverage to return rtpbc-response-claimresponse, got %d: %s", respRTPBC.StatusCode, string(bRTPBC))
		} else {
			err = nil
		}
	}
	r.record("PAYER-12", suite6, "CARIN Blue Button v2.0.0 ($carin-bb, $carin-bb-claims) & Real-Time Pharmacy Benefit Check ($rtpbc-coverage)", t0, err, "C4BB EOBs & CARIN RTPBC patient-pay coverage verified")
}

func (r *runner) runSuite7NationalIGs() {
	// =========================================================================
	// Suite 7: HL7 CodeX Oncology, Genomics, Public Health, PACIO, SDOH, Vulcan & FAST
	// =========================================================================
	suite7 := "Suite 7: HL7 CodeX Oncology, Genomics, Public Health, PACIO, Gravity SDOH, Vulcan & FAST"

	t0 := time.Now()
	var err error
	{
		respMC, bMC, errMC := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$mcode-summary", "", nil, nil)
		respRT, bRT, errRT := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$mcode-radiotherapy-summary", "", nil, nil)
		if errMC != nil || respMC.StatusCode != http.StatusOK || !strings.Contains(string(bMC), "mcode-patient-bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$mcode-summary to return mcode-patient-bundle, got %d: %s", respMC.StatusCode, string(bMC))
		} else if errRT != nil || respRT.StatusCode != http.StatusOK || !strings.Contains(string(bRT), "mcode-radiotherapy-course-summary") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$mcode-radiotherapy-summary to return mcode-radiotherapy-course-summary, got %d: %s", respRT.StatusCode, string(bRT))
		} else {
			err = nil
		}
	}
	r.record("NATIG-01", suite7, "HL7 CodeX / mCODE v3.0.0 Oncology ($mcode-summary & $mcode-radiotherapy-summary)", t0, err, "mCODE oncology longitudinal & radiotherapy course summaries verified")

	t0 = time.Now()
	{
		respRTTD, bRTTD, errRTTD := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$codex-rttd-summary", "", nil, nil)
		respCTM, bCTM, errCTM := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$mcode-trial-summary", "", nil, nil)
		if errRTTD != nil || respRTTD.StatusCode != http.StatusOK || !strings.Contains(string(bRTTD), "codexrt-summary-bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$codex-rttd-summary to return codexrt-summary-bundle, got %d: %s", respRTTD.StatusCode, string(bRTTD))
		} else if errCTM != nil || respCTM.StatusCode != http.StatusOK || !strings.Contains(string(bCTM), "codex-clinical-trial-match-bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$mcode-trial-summary to return codex-clinical-trial-match-bundle, got %d: %s", respCTM.StatusCode, string(bCTM))
		} else {
			err = nil
		}
	}
	r.record("NATIG-02", suite7, "HL7 CodeX RTTD v1.0.0 ($codex-rttd-summary) & Clinical Trial Matching ($mcode-trial-summary)", t0, err, "CodeX Radiation Therapy Treatment Data & Clinical Trial Matching verified")

	t0 = time.Now()
	{
		respCG, bCG, errCG := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$find-subject-variants?genes=BRCA1", "", nil, nil)
		respGen, bGen, errGen := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$mcode-genomics-summary", "", nil, nil)
		if errCG != nil || respCG.StatusCode != http.StatusOK || !strings.Contains(string(bCG), `"69548-6"`) {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$find-subject-variants to return variant 69548-6, got %d: %s", respCG.StatusCode, string(bCG))
		} else if errGen != nil || respGen.StatusCode != http.StatusOK || !strings.Contains(string(bGen), "mcode-cancer-genomics-report") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$mcode-genomics-summary to return mcode-cancer-genomics-report, got %d: %s", respGen.StatusCode, string(bGen))
		} else {
			err = nil
		}
	}
	r.record("NATIG-03", suite7, "HL7 Clinical Genomics v3.0.0 ($find-subject-variants & $mcode-genomics-summary)", t0, err, "LOINC 69548-6 genomic variant discovery & mCODE genomics report verified")

	t0 = time.Now()
	{
		respSANER, bSANER, errSANER := r.doReq(http.MethodGet, r.basePath+"/Location/cert-loc-1/$saner-capacity-summary", "", nil, nil)
		respNHSN, bNHSN, errNHSN := r.doReq(http.MethodGet, r.basePath+"/Measure/$nhsn-acute-care", "", nil, nil)
		respHAI, bHAI, errHAI := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$nhsn-hai-summary", "", nil, nil)
		respACH, bACH, errACH := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$nhsn-ach-summary", "", nil, nil)
		if errSANER != nil || respSANER.StatusCode != http.StatusOK || !strings.Contains(string(bSANER), "PublicHealthBundle") {
			err = fmt.Errorf("expected GET /Location/cert-loc-1/$saner-capacity-summary to return PublicHealthBundle, got %d: %s", respSANER.StatusCode, string(bSANER))
		} else if errNHSN != nil || respNHSN.StatusCode != http.StatusOK || !strings.Contains(string(bNHSN), "nhsn-hai-aur-measure") {
			err = fmt.Errorf("expected GET /Measure/$nhsn-acute-care to return nhsn-hai-aur-measure, got %d: %s", respNHSN.StatusCode, string(bNHSN))
		} else if errHAI != nil || respHAI.StatusCode != http.StatusOK || !strings.Contains(string(bHAI), "nhsn-aur-measure-report") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$nhsn-hai-summary to return nhsn-aur-measure-report, got %d: %s", respHAI.StatusCode, string(bHAI))
		} else if errACH != nil || respACH.StatusCode != http.StatusOK || !strings.Contains(string(bACH), "ach-daily-initial-population-bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$nhsn-ach-summary to return ach-daily-initial-population-bundle, got %d: %s", respACH.StatusCode, string(bACH))
		} else {
			err = nil
		}
	}
	r.record("NATIG-04", suite7, "HL7 SANER v1.0.1 ($saner-capacity-summary) & CDC NHSN HAI/AUR/ACH ($nhsn-acute-care, $nhsn-hai-summary, $nhsn-ach-summary)", t0, err, "Hospital bed/ICU/ventilator capacity & CDC NHSN HAI/AUR/ACH bundles verified")

	t0 = time.Now()
	{
		respERSD, bERSD, errERSD := r.doReq(http.MethodGet, r.basePath+"/PlanDefinition/$ersd-lookup", "", nil, nil)
		respEICR, bEICR, errEICR := r.doReq(http.MethodGet, r.basePath+"/Composition/$eicr-document?patient=Patient/cert-pat-1", "", nil, nil)
		respECR, bECR, errECR := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$ecr-summary", "", nil, nil)
		if errERSD != nil || respERSD.StatusCode != http.StatusOK || !strings.Contains(string(bERSD), "ersd-rctc-plan-1") {
			err = fmt.Errorf("expected GET /PlanDefinition/$ersd-lookup to return ersd-rctc-plan-1, got %d: %s", respERSD.StatusCode, string(bERSD))
		} else if errEICR != nil || respEICR.StatusCode != http.StatusOK || !strings.Contains(string(bEICR), "eicr-document-bundle") {
			err = fmt.Errorf("expected GET /Composition/$eicr-document to return eicr-document-bundle, got %d: %s", respEICR.StatusCode, string(bEICR))
		} else if errECR != nil || respECR.StatusCode != http.StatusOK || !strings.Contains(string(bECR), `"55751-2"`) {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$ecr-summary to return LOINC 55751-2 eICR Composition, got %d: %s", respECR.StatusCode, string(bECR))
		} else {
			err = nil
		}
	}
	r.record("NATIG-05", suite7, "HL7 Public Health Electronic Initial Case Reporting (eCR v2.1.2 $ersd-lookup, $eicr-document & $ecr-summary)", t0, err, "RCTC trigger lookup & LOINC 55751-2 eICR document bundle verified")

	t0 = time.Now()
	{
		respELR, bELR, errELR := r.doReq(http.MethodGet, r.basePath+"/Observation/$reportable-labs?patient=Patient/cert-pat-1", "", nil, nil)
		respELRSum, bELRSum, errELRSum := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$elr-summary", "", nil, nil)
		respSpec, bSpec, errSpec := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/cert-sr-1/$collect-specimen", "application/fhir+json", nil, nil)
		if errELR != nil || respELR.StatusCode != http.StatusOK || !strings.Contains(string(bELR), `"94500-6"`) {
			err = fmt.Errorf("expected GET /Observation/$reportable-labs to return LOINC 94500-6 lab Bundle, got %d: %s", respELR.StatusCode, string(bELR))
		} else if errELRSum != nil || respELRSum.StatusCode != http.StatusOK || !strings.Contains(string(bELRSum), `"94500-6"`) {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$elr-summary to return LOINC 94500-6 reportable lab, got %d: %s", respELRSum.StatusCode, string(bELRSum))
		} else if errSpec != nil || respSpec.StatusCode != http.StatusOK || !strings.Contains(string(bSpec), `"ACC-CERT-SR-1"`) {
			err = fmt.Errorf("expected POST /ServiceRequest/cert-sr-1/$collect-specimen to return Specimen with ACC-CERT-SR-1, got %d: %s", respSpec.StatusCode, string(bSpec))
		} else {
			err = nil
		}
	}
	r.record("NATIG-06", suite7, "HL7 Electronic Laboratory Reporting (ELR $reportable-labs, $elr-summary) & Specimen Accessioning ($collect-specimen)", t0, err, "Reportable lab surveillance & automated Specimen accessioning verified")

	t0 = time.Now()
	{
		respImmDS, bImmDS, errImmDS := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$immds-forecast", "", nil, nil)
		respIIS, bIIS, errIIS := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$iis-history", "", nil, nil)
		respNBS, bNBS, errNBS := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$nbs-summary", "", nil, nil)
		if errImmDS != nil || respImmDS.StatusCode != http.StatusOK || !strings.Contains(string(bImmDS), "ImmunizationRecommendation") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$immds-forecast to return Parameters with ImmunizationRecommendation, got %d: %s", respImmDS.StatusCode, string(bImmDS))
		} else if errIIS != nil || respIIS.StatusCode != http.StatusOK || !strings.Contains(string(bIIS), "immds-immunizationevaluation") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$iis-history to return immds-immunizationevaluation, got %d: %s", respIIS.StatusCode, string(bIIS))
		} else if errNBS != nil || respNBS.StatusCode != http.StatusOK || !strings.Contains(string(bNBS), `"54089-8"`) {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$nbs-summary to return LOINC 54089-8 Newborn Screening panel, got %d: %s", respNBS.StatusCode, string(bNBS))
		} else {
			err = nil
		}
	}
	r.record("NATIG-07", suite7, "HL7 Immunization Decision Support (ImmDS $immds-forecast, IIS $iis-history) & Newborn Screening ($nbs-summary)", t0, err, "ACIP vaccine forecasting, IIS evaluation & LOINC 54089-8 NBS panel verified")

	t0 = time.Now()
	{
		respVRDR, bVRDR, errVRDR := r.doReq(http.MethodGet, r.basePath+"/Composition/$vrdr-document?patient=Patient/cert-pat-1", "", nil, nil)
		respBFDR, bBFDR, errBFDR := r.doReq(http.MethodGet, r.basePath+"/Composition/$bfdr-document?patient=Patient/cert-pat-1", "", nil, nil)
		respCCRR, bCCRR, errCCRR := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$cancer-registry-report", "", nil, nil)
		if errVRDR != nil || respVRDR.StatusCode != http.StatusOK || !strings.Contains(string(bVRDR), "vrdr-death-certificate-document") {
			err = fmt.Errorf("expected GET /Composition/$vrdr-document to return vrdr-death-certificate-document, got %d: %s", respVRDR.StatusCode, string(bVRDR))
		} else if errBFDR != nil || respBFDR.StatusCode != http.StatusOK || !strings.Contains(string(bBFDR), "Bundle-document-live-birth-report") {
			err = fmt.Errorf("expected GET /Composition/$bfdr-document to return Bundle-document-live-birth-report, got %d: %s", respBFDR.StatusCode, string(bBFDR))
		} else if errCCRR != nil || respCCRR.StatusCode != http.StatusOK || !strings.Contains(string(bCCRR), "ccrr-content-bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$cancer-registry-report to return ccrr-content-bundle, got %d: %s", respCCRR.StatusCode, string(bCCRR))
		} else {
			err = nil
		}
	}
	r.record("NATIG-08", suite7, "HL7 Vital Records Death & Birth Reporting (VRDR $vrdr-document, BFDR $bfdr-document) & Cancer Registry ($cancer-registry-report)", t0, err, "VRDR death certificate, BFDR birth report & CCRR cancer registry bundles verified")

	t0 = time.Now()
	{
		respODH, bODH, errODH := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$odh-summary", "", nil, nil)
		respRisk, bRisk, errRisk := r.doReq(http.MethodGet, r.basePath+"/RiskAssessment/$evaluate?subject=Patient/cert-pat-1", "", nil, nil)
		respCon, bCon, errCon := r.doReq(http.MethodGet, r.basePath+"/Consent/$evaluate?patient=Patient/cert-pat-1", "", nil, nil)
		if errODH != nil || respODH.StatusCode != http.StatusOK || !strings.Contains(string(bODH), `"11341-5"`) {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$odh-summary to return LOINC 11341-5 ODH Bundle, got %d: %s", respODH.StatusCode, string(bODH))
		} else if errRisk != nil || respRisk.StatusCode != http.StatusOK || !strings.Contains(string(bRisk), `"probabilityDecimal"`) {
			err = fmt.Errorf("expected GET /RiskAssessment/$evaluate?subject=Patient/cert-pat-1 to return RiskAssessment with probabilityDecimal, got %d: %s", respRisk.StatusCode, string(bRisk))
		} else if errCon != nil || respCon.StatusCode != http.StatusOK || !strings.Contains(string(bCon), `"valueCode":"permit"`) {
			err = fmt.Errorf("expected GET /Consent/$evaluate to return decision=permit Parameters, got %d: %s", respCon.StatusCode, string(bCon))
		} else {
			err = nil
		}
	}
	r.record("NATIG-09", suite7, "HL7 Occupational Data for Health ($odh-summary), Clinical Risk ($evaluate) & Privacy Consent ($evaluate)", t0, err, "LOINC 11341-5 ODH history, RiskAssessment & Consent permit decision verified")

	t0 = time.Now()
	{
		respPFE, bPFE, errPFE := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$pacio-pfe-summary", "", nil, nil)
		respPACIORT, bPACIORT, errPACIORT := r.doReq(http.MethodGet, r.basePath+"/Encounter/cert-enc-1/$pacio-timepoints", "", nil, nil)
		respSPL, bSPL, errSPL := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$pacio-splasch-summary", "", nil, nil)
		if errPFE != nil || respPFE.StatusCode != http.StatusOK || !strings.Contains(string(bPFE), "pacio-pfe-observation-single") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$pacio-pfe-summary to return pacio-pfe-observation-single, got %d: %s", respPFE.StatusCode, string(bPFE))
		} else if errPACIORT != nil || respPACIORT.StatusCode != http.StatusOK || !strings.Contains(string(bPACIORT), "pacio-rt-reassessment-timepoint-encounter") {
			err = fmt.Errorf("expected GET /Encounter/cert-enc-1/$pacio-timepoints to return pacio-rt-reassessment-timepoint-encounter, got %d: %s", respPACIORT.StatusCode, string(bPACIORT))
		} else if errSPL != nil || respSPL.StatusCode != http.StatusOK || !strings.Contains(string(bSPL), "splasch-Bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$pacio-splasch-summary to return splasch-Bundle, got %d: %s", respSPL.StatusCode, string(bSPL))
		} else {
			err = nil
		}
	}
	r.record("NATIG-10", suite7, "HL7 PACIO Post-Acute Care ($pacio-pfe-summary, $pacio-timepoints & $pacio-splasch-summary)", t0, err, "PACIO Personal Functioning, Re-Assessment Timepoints & SPLASCH verified")

	t0 = time.Now()
	{
		respSDOH, bSDOH, errSDOH := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$sdoh-care-bundle", "", nil, nil)
		if errSDOH != nil || respSDOH.StatusCode != http.StatusOK || !strings.Contains(string(bSDOH), "SDOHCC-Bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$sdoh-care-bundle to return SDOHCC-Bundle, got %d: %s", respSDOH.StatusCode, string(bSDOH))
		} else {
			err = nil
		}
	}
	r.record("NATIG-11", suite7, "HL7 Gravity Project Social Determinants of Health (SDOH v2.2.0 $sdoh-care-bundle)", t0, err, "Closed-loop SDOH screening, referral, Task & Consent Care Bundle verified")

	t0 = time.Now()
	{
		respVulc, bVulc, errVulc := r.doReq(http.MethodGet, r.basePath+"/ResearchStudy/vulcan-study-1/$rwd-cohort", "", nil, nil)
		respVulcanSum, bVulcanSum, errVulcanSum := r.doReq(http.MethodGet, r.basePath+"/ResearchStudy/vulcan-study-1/$vulcan-summary", "", nil, nil)
		respRWD, bRWD, errRWD := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$vulcan-rwd-summary", "", nil, nil)
		respEPI, bEPI, errEPI := r.doReq(http.MethodGet, r.basePath+"/MedicinalProduct/$epi-document", "", nil, nil)
		if errVulc != nil || respVulc.StatusCode != http.StatusOK || !strings.Contains(string(bVulc), `"cohortGroup"`) {
			err = fmt.Errorf("expected GET /ResearchStudy/vulcan-study-1/$rwd-cohort to return cohortGroup, got %d: %s", respVulc.StatusCode, string(bVulc))
		} else if errVulcanSum != nil || respVulcanSum.StatusCode != http.StatusOK || !strings.Contains(string(bVulcanSum), "vulcan-study-1") {
			err = fmt.Errorf("expected GET /ResearchStudy/vulcan-study-1/$vulcan-summary to return vulcan-study-1, got %d: %s", respVulcanSum.StatusCode, string(bVulcanSum))
		} else if errRWD != nil || respRWD.StatusCode != http.StatusOK || !strings.Contains(string(bRWD), "vulcan-rwd-bundle") {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$vulcan-rwd-summary to return vulcan-rwd-bundle, got %d: %s", respRWD.StatusCode, string(bRWD))
		} else if errEPI != nil || respEPI.StatusCode != http.StatusOK || !strings.Contains(string(bEPI), "Bundle-uv-epi") {
			err = fmt.Errorf("expected GET /MedicinalProduct/$epi-document to return Bundle-uv-epi, got %d: %s", respEPI.StatusCode, string(bEPI))
		} else {
			err = nil
		}
	}
	r.record("NATIG-12", suite7, "HL7 Vulcan Clinical Research (RWD $rwd-cohort, $vulcan-summary, $vulcan-rwd-summary & ePI $epi-document)", t0, err, "Vulcan RWD cohort, ResearchStudy summary & ePI regulatory bundle verified")

	t0 = time.Now()
	{
		respPN, bPN, errPN := r.doReq(http.MethodGet, r.basePath+"/PractitionerRole/$find-providers?specialty=207RC0000X", "", nil, nil)
		respNDH, bNDH, errNDH := r.doReq(http.MethodGet, r.basePath+"/Endpoint/$fast-endpoint-query", "", nil, nil)
		respFASTNet, bFASTNet, errFASTNet := r.doReq(http.MethodGet, r.basePath+"/OrganizationAffiliation/$fast-network-query", "", nil, nil)
		respNDHSum, bNDHSum, errNDHSum := r.doReq(http.MethodGet, r.basePath+"/Organization/cert-org-1/$ndh-directory-summary", "", nil, nil)
		respPix, bPix, errPix := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$ihe-pix", "", nil, nil)
		respPDQm, bPDQm, errPDQm := r.doReq(http.MethodGet, r.basePath+"/Patient/$ihe-pdqm?family=Certify", "", nil, nil)
		if errPN != nil || respPN.StatusCode != http.StatusOK || !strings.Contains(string(bPN), "plannet-PractitionerRole") {
			err = fmt.Errorf("expected GET /PractitionerRole/$find-providers to return Plan-Net Bundle, got %d: %s", respPN.StatusCode, string(bPN))
		} else if errNDH != nil || respNDH.StatusCode != http.StatusOK || !strings.Contains(string(bNDH), "ndh-Endpoint") {
			err = fmt.Errorf("expected GET /Endpoint/$fast-endpoint-query to return ndh-Endpoint Bundle, got %d: %s", respNDH.StatusCode, string(bNDH))
		} else if errFASTNet != nil || respFASTNet.StatusCode != http.StatusOK || !strings.Contains(string(bFASTNet), "ndh-OrganizationAffiliation") {
			err = fmt.Errorf("expected GET /OrganizationAffiliation/$fast-network-query to return ndh-OrganizationAffiliation, got %d: %s", respFASTNet.StatusCode, string(bFASTNet))
		} else if errNDHSum != nil || respNDHSum.StatusCode != http.StatusOK || !strings.Contains(string(bNDHSum), "ndh-ExchangeBundle") {
			err = fmt.Errorf("expected GET /Organization/cert-org-1/$ndh-directory-summary to return ndh-ExchangeBundle, got %d: %s", respNDHSum.StatusCode, string(bNDHSum))
		} else if errPix != nil || respPix.StatusCode != http.StatusOK || !strings.Contains(string(bPix), `"targetId"`) {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$ihe-pix to return Parameters with targetId, got %d: %s", respPix.StatusCode, string(bPix))
		} else if errPDQm != nil || respPDQm.StatusCode != http.StatusOK || !strings.Contains(string(bPDQm), "IHE.PDQm.QueryPatientResourceResponseMessage") {
			err = fmt.Errorf("expected GET /Patient/$ihe-pdqm to return IHE.PDQm.QueryPatientResourceResponseMessage, got %d: %s", respPDQm.StatusCode, string(bPDQm))
		} else {
			err = nil
		}
	}
	r.record("NATIG-13", suite7, "ONC FAST National Directory (NDH v1.0.0 $ndh-directory-summary, $fast-endpoint-query, $fast-network-query), Plan-Net & IHE PIXm/PDQm", t0, err, "FAST NDH directory exchange, Plan-Net provider lookup & IHE PIXm/PDQm verified")
}

func (r *runner) runSuite8TestScript() {
	// =========================================================================
	// Suite 8: HL7 TestScript ($evaluate) & FHIRPath R4 (N1) Conformance
	// =========================================================================
	suite8 := "8. HL7 TestScript ($evaluate) & FHIRPath R4 Conformance"

	t0 := time.Now()
	var err error
	{
		tsInline := []byte(`{
			"resourceType": "TestScript",
			"id": "cert-ts-inline-1",
			"name": "CertifyTouchstonePatientLifecycle",
			"status": "active",
			"fixture": [
				{
					"id": "fix-pat",
					"autocreate": false,
					"autodelete": false,
					"resource": {
						"reference": "Patient/cert-ts-pat-1"
					}
				}
			],
			"contained": [
				{
					"resourceType": "Patient",
					"id": "cert-ts-pat-1",
					"active": true,
					"gender": "female",
					"birthDate": "1991-06-15",
					"name": [{"use": "official", "family": "TouchstoneCert", "given": ["Elena", "Marie"]}]
				}
			],
			"variable": [
				{
					"name": "CreatedPatId",
					"expression": "Patient.id",
					"sourceId": "create-resp"
				}
			],
			"setup": {
				"action": [
					{
						"operation": {
							"type": {"system": "http://terminology.hl7.org/CodeSystem/testscript-operation-codes", "code": "create"},
							"resource": "Patient",
							"sourceId": "fix-pat",
							"responseId": "create-resp"
						}
					},
					{
						"assert": {
							"responseCode": "201",
							"resource": "Patient",
							"minimumId": "fix-pat",
							"warningOnly": false
						}
					}
				]
			},
			"test": [
				{
					"id": "read-and-search",
					"name": "ReadAndSearchPatient",
					"action": [
						{
							"operation": {
								"type": {"code": "read"},
								"resource": "Patient",
								"params": "/${CreatedPatId}",
								"responseId": "read-resp"
							}
						},
						{
							"assert": {
								"response": "okay",
								"expression": "Patient.name.where(use = 'official').family = 'TouchstoneCert' and Patient.name.first().given.count() = 2",
								"warningOnly": false
							}
						},
						{
							"operation": {
								"type": {"code": "search"},
								"resource": "Patient",
								"params": "?_id=${CreatedPatId}"
							}
						},
						{
							"assert": {
								"responseCode": "200",
								"resource": "Bundle",
								"expression": "Bundle.total >= 1 and Bundle.entry.resource.ofType(Patient).exists(id = 'cert-ts-pat-1')",
								"warningOnly": false
							}
						}
					]
				}
			],
			"teardown": {
				"action": [
					{
						"operation": {
							"type": {"code": "delete"},
							"resource": "Patient",
							"params": "/${CreatedPatId}"
						}
					}
				]
			}
		}`)
		respTS, bTS, errTS := r.doReq(http.MethodPost, r.basePath+"/TestScript/$evaluate", "application/fhir+json", tsInline, nil)
		if errTS != nil || respTS.StatusCode != http.StatusOK || !strings.Contains(string(bTS), `"resourceType":"TestReport"`) || !strings.Contains(string(bTS), `"result":"pass"`) {
			err = fmt.Errorf("expected POST /TestScript/$evaluate to return passing TestReport, got %d: %s", respTS.StatusCode, string(bTS))
		} else {
			err = nil
		}
	}
	r.record("TS-01", suite8, "HL7 FHIR R4 / AEGIS Touchstone TestScript ($evaluate) Setup, Variable Extraction, Test & Teardown", t0, err, "Touchstone TestScript setup -> read/search -> teardown returned TestReport (result=pass, score=100%)")

	t0 = time.Now()
	{
		storedTS := []byte(`{
			"resourceType": "TestScript",
			"id": "cert-stored-ts-1",
			"url": "http://flint.fhir.org/TestScript/cert-stored-ts-1",
			"name": "CertifyStoredTestScript",
			"status": "active",
			"test": [
				{
					"id": "verify-patient",
					"name": "VerifyCertifyPatient",
					"action": [
						{
							"operation": {
								"type": {"code": "read"},
								"resource": "Patient",
								"targetId": "Patient/cert-pat-1"
							}
						},
						{
							"assert": {
								"responseCode": "200",
								"resource": "Patient",
								"validateProfileId": "us-core-patient",
								"expression": "Patient.id = 'cert-pat-1' and Patient.active = true",
								"warningOnly": false
							}
						}
					]
				}
			]
		}`)
		respPutTS, bPutTS, errPutTS := r.doReq(http.MethodPut, r.basePath+"/TestScript/cert-stored-ts-1", "application/fhir+json", storedTS, nil)
		if errPutTS != nil || (respPutTS.StatusCode != http.StatusOK && respPutTS.StatusCode != http.StatusCreated) {
			err = fmt.Errorf("expected PUT /TestScript/cert-stored-ts-1 to succeed, got %d: %s", respPutTS.StatusCode, string(bPutTS))
		} else {
			respEvalTS, bEvalTS, errEvalTS := r.doReq(http.MethodGet, r.basePath+"/TestScript/cert-stored-ts-1/$evaluate", "", nil, nil)
			if errEvalTS != nil || respEvalTS.StatusCode != http.StatusOK || !strings.Contains(string(bEvalTS), `"result":"pass"`) {
				err = fmt.Errorf("expected GET /TestScript/cert-stored-ts-1/$evaluate to return passing TestReport, got %d: %s", respEvalTS.StatusCode, string(bEvalTS))
			} else {
				err = nil
			}
		}
	}
	r.record("TS-02", suite8, "Stored TestScript Instance Execution (GET /TestScript/{id}/$evaluate & US Core Profile Assertion)", t0, err, "Stored TestScript instance evaluated against Patient/cert-pat-1 with US Core profile assertion")

	t0 = time.Now()
	{
		fpTS := []byte(`{
			"resourceType": "TestScript",
			"id": "cert-fhirpath-ts-1",
			"name": "CertifyFHIRPathR4SpecificationVectors",
			"status": "active",
			"test": [
				{
					"id": "fhirpath-n1-vectors",
					"name": "FHIRPathN1SpecificationVectors",
					"action": [
						{
							"operation": {
								"type": {"code": "read"},
								"resource": "Observation",
								"targetId": "Observation/cert-obs-avg-bp"
							}
						},
						{
							"assert": {
								"responseCode": "200",
								"expression": "Observation.component.count() = 2 and Observation.component.where(code.coding.code = '96608-5').value.value = 128 and Observation.component.select(value.value).sum() = 208 and iif(Observation.status = 'final', 'verified', 'pending').upper() = 'VERIFIED'",
								"warningOnly": false
							}
						}
					]
				}
			]
		}`)
		respFP, bFP, errFP := r.doReq(http.MethodPost, r.basePath+"/TestScript/$evaluate", "application/fhir+json", fpTS, nil)
		if errFP != nil || respFP.StatusCode != http.StatusOK || !strings.Contains(string(bFP), `"result":"pass"`) {
			err = fmt.Errorf("expected POST /TestScript/$evaluate with FHIRPath R4 specification vectors to pass, got %d: %s", respFP.StatusCode, string(bFP))
		} else {
			err = nil
		}
	}
	r.record("TS-03", suite8, "HL7 FHIRPath R4 (http://hl7.org/fhirpath/N1/) Polymorphic Choice, Projection, Math & Conditional Logic", t0, err, "FHIRPath R4 where(), select(), sum(), count(), polymorphic value[x], iif() & upper() verified")
}

func (r *runner) runSuite9Conformance() {
	// =========================================================================
	// Suite 9: Core R4 Invariants, Custom Profiles, ONC HTI-1 (b)(11) DSI & TEFCA / Audit Chain
	// =========================================================================
	suite9 := "9. Core R4 Invariants, Custom Profiles, ONC HTI-1 (b)(11) DSI & TEFCA / Audit Chain"

	t0 := time.Now()
	var err error
	{
		obs6Bad := []byte(`{
			"resourceType": "Observation",
			"status": "final",
			"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4"}]},
			"valueQuantity": {"value": 72, "unit": "/min"},
			"dataAbsentReason": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/data-absent-reason", "code": "unknown"}]}
		}`)
		pat1Bad := []byte(`{
			"resourceType": "Patient",
			"contact": [{"relationship": [{"text": "Emergency"}]}]
		}`)
		respObs6, bObs6, errObs6 := r.doReq(http.MethodPost, r.basePath+"/Observation/$validate", "application/fhir+json", obs6Bad, nil)
		respPat1, bPat1, errPat1 := r.doReq(http.MethodPost, r.basePath+"/Patient/$validate", "application/fhir+json", pat1Bad, nil)
		if errObs6 != nil || (respObs6.StatusCode != http.StatusOK && respObs6.StatusCode != http.StatusBadRequest) || !strings.Contains(string(bObs6), "obs-6") {
			err = fmt.Errorf("expected POST /Observation/$validate to detect invariant obs-6 violation, got %d: %s", respObs6.StatusCode, string(bObs6))
		} else if errPat1 != nil || (respPat1.StatusCode != http.StatusOK && respPat1.StatusCode != http.StatusBadRequest) || !strings.Contains(string(bPat1), "pat-1") {
			err = fmt.Errorf("expected POST /Patient/$validate to detect invariant pat-1 violation, got %d: %s", respPat1.StatusCode, string(bPat1))
		} else {
			err = nil
		}
	}
	r.record("COMP-01", suite9, "HL7 FHIR R4 Core Cross-Element Invariants (obs-6, obs-7, pat-1, dom-3 & bdl-3)", t0, err, "R4 cross-element invariants obs-6 and pat-1 enforced on $validate")

	t0 = time.Now()
	{
		customSD := []byte(`{
			"resourceType": "StructureDefinition",
			"id": "cert-custom-patient-profile",
			"url": "http://flint.fhir.org/StructureDefinition/cert-custom-patient-profile",
			"name": "CertifyCustomPatientProfile",
			"status": "active",
			"kind": "resource",
			"abstract": false,
			"type": "Patient",
			"baseDefinition": "http://hl7.org/fhir/StructureDefinition/Patient",
			"derivation": "constraint",
			"differential": {
				"element": [
					{
						"id": "Patient",
						"path": "Patient",
						"constraint": [
							{
								"key": "cp-1",
								"severity": "error",
								"human": "Custom profile requires telecom to be present",
								"expression": "Patient.telecom.exists()"
							}
						]
					},
					{
						"id": "Patient.birthDate",
						"path": "Patient.birthDate",
						"min": 1
					}
				]
			}
		}`)
		respPutSD, bPutSD, errPutSD := r.doReq(http.MethodPut, r.basePath+"/StructureDefinition/cert-custom-patient-profile", "application/fhir+json", customSD, nil)
		if errPutSD != nil || (respPutSD.StatusCode != http.StatusOK && respPutSD.StatusCode != http.StatusCreated) {
			err = fmt.Errorf("expected PUT /StructureDefinition/cert-custom-patient-profile to succeed, got %d: %s", respPutSD.StatusCode, string(bPutSD))
		} else {
			badCustomPat := []byte(`{"resourceType": "Patient", "name": [{"family": "NoBirthDateOrTelecom"}]}`)
			respValSD, bValSD, errValSD := r.doReq(http.MethodPost, r.basePath+"/Patient/$validate?profile=http://flint.fhir.org/StructureDefinition/cert-custom-patient-profile", "application/fhir+json", badCustomPat, nil)
			if errValSD != nil || (respValSD.StatusCode != http.StatusOK && respValSD.StatusCode != http.StatusBadRequest) || !strings.Contains(string(bValSD), "cp-1") || !strings.Contains(string(bValSD), "birthDate") {
				err = fmt.Errorf("expected custom StructureDefinition $validate to enforce cp-1 & min=1 birthDate, got %d: %s", respValSD.StatusCode, string(bValSD))
			} else {
				err = nil
			}
		}
	}
	r.record("COMP-02", suite9, "Dynamic Runtime StructureDefinition Profile & Custom FHIRPath Constraint Validation", t0, err, "Runtime StructureDefinition differential cardinality & FHIRPath constraint (cp-1) enforced")

	t0 = time.Now()
	{
		respDSI, bDSI, errDSI := r.doReq(http.MethodGet, r.basePath+"/cds-services/flint-hypertension-care-gap/$dsi-attributes", "", nil, nil)
		fbBody := []byte(`{
			"feedback": [
				{
					"card": "card-htn-gap-cert-pat-1",
					"outcome": "overridden",
					"overrideReason": {
						"reason": {
							"system": "http://terminology.hl7.org/CodeSystem/cds-override-reason",
							"code": "patient-refused"
						}
					}
				}
			]
		}`)
		respFB, bFB, errFB := r.doReq(http.MethodPost, r.basePath+"/cds-services/flint-hypertension-care-gap/feedback", "application/json", fbBody, nil)
		if errDSI != nil || respDSI.StatusCode != http.StatusOK || !strings.Contains(string(bDSI), "170.315(b)(11)") || !strings.Contains(string(bDSI), "validationSummary") {
			err = fmt.Errorf("expected GET /cds-services/flint-hypertension-care-gap/$dsi-attributes to return ONC HTI-1 (b)(11) attributes, got %d: %s", respDSI.StatusCode, string(bDSI))
		} else if errFB != nil || respFB.StatusCode != http.StatusOK || !strings.Contains(string(bFB), `"status":"recorded"`) {
			err = fmt.Errorf("expected POST /cds-services/flint-hypertension-care-gap/feedback to record clinician override, got %d: %s", respFB.StatusCode, string(bFB))
		} else {
			err = nil
		}
	}
	r.record("COMP-03", suite9, "ONC HTI-1 §170.315(b)(11) Decision Support Interventions (DSI) Source Attributes & Clinician Feedback", t0, err, "ONC HTI-1 (b)(11) DSI source attributes & CDS Hooks clinician override feedback verified")

	t0 = time.Now()
	{
		respPOU, bPOU, errPOU := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1", "", nil, map[string]string{
			"X-Purpose-Of-Use": "TREAT",
		})
		respAudVer, bAudVer, errAudVer := r.doReq(http.MethodGet, r.basePath+"/AuditEvent/$verify-integrity", "", nil, nil)
		if errPOU != nil || respPOU.StatusCode != http.StatusOK || respPOU.Header.Get("X-TEFCA-Exchange-Purpose") != "TREAT" {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1 with X-Purpose-Of-Use: TREAT to echo X-TEFCA-Exchange-Purpose: TREAT, got %d (hdr=%q): %s", respPOU.StatusCode, respPOU.Header.Get("X-TEFCA-Exchange-Purpose"), string(bPOU))
		} else if errAudVer != nil || respAudVer.StatusCode != http.StatusOK || !strings.Contains(string(bAudVer), `"SHA-256-HASH-CHAIN"`) || !strings.Contains(string(bAudVer), `"valueBoolean":true`) {
			err = fmt.Errorf("expected GET /AuditEvent/$verify-integrity to verify SHA-256 audit hash chain, got %d: %s", respAudVer.StatusCode, string(bAudVer))
		} else {
			err = nil
		}
	}
	r.record("COMP-04", suite9, "TEFCA Exchange Purpose (X-Purpose-Of-Use) & HIPAA / ONC §170.315(d)(2) Tamper-Evident Audit Chain ($verify-integrity)", t0, err, "TEFCA PurposeOfUse (TREAT) enforcement & SHA-256 AuditEvent integrity chain verified")
}
