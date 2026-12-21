package certify

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *runner) runSuite10IGInstanceProto() {
	// AN-26: Zero-JSON Binary Proto3 Da Vinci RA/CDex ($ra-evaluate-risk, $ra-coding-gap-report, Task/$cdex-submit-attachment), CDC NHSN dQM/ACH ($nhsn-dqm-evaluate, $nhsn-ach-summary), Da Vinci DTR/PAS/Burden Reduction ($dtr-questionnaire-package, $pas-inquire, $burden-reduction-summary), CodeX mCODE ($mcode-trial-summary), FAST NDH ($ndh-verify, $ndh-directory-summary), Da Vinci ATR ($confirm-attribution-list, $atr-summary), PACIO SPLASCH ($pacio-splasch-record, $pacio-splasch-summary), Vulcan RWD ($vulcan-rwd-cohort, $vulcan-rwd-summary), Public Health SANER ($saner-report-capacity, $saner-capacity-summary), CodeX RTTD ($codex-rttd-plan, $codex-rttd-summary), Gravity SDOH ($sdoh-consent-record, $sdoh-care-bundle), FAST UDAP ($udap-register, $udap-trust-summary), Da Vinci PDex ($pdex-provider-member-match, $pdex-provider-everything, $pdex-payer-exchange, $pdex-payer-summary) & SQL-on-FHIR v2 .sort()/.sortDesc() + Chained String Predicates $sql Pushdown
	t0 := time.Now()
	var err error
	{
		w92ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"subject","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"group","valueReference":{"reference":"Group/atr-group-1"}},{"name":"organization","valueReference":{"reference":"Organization/ndh-org-1"}},{"name":"location","valueReference":{"reference":"Location/saner-loc-1"}},{"name":"study","valueReference":{"reference":"ResearchStudy/vulcan-rwd-study-1"}},{"name":"measure","valueReference":{"reference":"Measure/nhsn-ach-hypoglycemia-cdi"}},{"name":"codingGapType","valueCode":"suspected"},{"name":"purpose_of_use","valueCode":"TREAT"},{"name":"client_name","valueString":"Flint Certify UDAP Client"}]}`)
		respW92ParamsConv, bW92ParamsProto, errW92ParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w92ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRAEvalProto, bRAEvalProto, errRAEvalProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/$ra-evaluate-risk", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRAGapProto, bRAGapProto, errRAGapProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$ra-coding-gap-report", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCDexTaskAttProto, bCDexTaskAttProto, errCDexTaskAttProto := r.doReq(http.MethodPost, r.basePath+"/Task/$cdex-submit-attachment", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSNDQMProto, bNHSNDQMProto, errNHSNDQMProto := r.doReq(http.MethodPost, r.basePath+"/Measure/$nhsn-dqm-evaluate", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSNACHProto, bNHSNACHProto, errNHSNACHProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$nhsn-ach-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respDTRPkgProto, bDTRPkgProto, errDTRPkgProto := r.doReq(http.MethodPost, r.basePath+"/Questionnaire/$dtr-questionnaire-package", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPASInqProto, bPASInqProto, errPASInqProto := r.doReq(http.MethodPost, r.basePath+"/Claim/$pas-inquire", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respBRSumProto, bBRSumProto, errBRSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$burden-reduction-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMCODETSProto, bMCODETSProto, errMCODETSProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$mcode-trial-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNDHVerProto, bNDHVerProto, errNDHVerProto := r.doReq(http.MethodPost, r.basePath+"/VerificationResult/$ndh-verify", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNDHDirProto, bNDHDirProto, errNDHDirProto := r.doReq(http.MethodPost, r.basePath+"/Organization/$ndh-directory-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respATRConfProto, bATRConfProto, errATRConfProto := r.doReq(http.MethodPost, r.basePath+"/Group/$confirm-attribution-list", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respATRSumProto, bATRSumProto, errATRSumProto := r.doReq(http.MethodPost, r.basePath+"/Group/$atr-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSPLRecProto, bSPLRecProto, errSPLRecProto := r.doReq(http.MethodPost, r.basePath+"/Observation/$pacio-splasch-record", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSPLSumProto, bSPLSumProto, errSPLSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pacio-splasch-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRWDCohProto, bRWDCohProto, errRWDCohProto := r.doReq(http.MethodPost, r.basePath+"/ResearchStudy/$vulcan-rwd-cohort", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRWDSumProto, bRWDSumProto, errRWDSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$vulcan-rwd-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSANERRepProto, bSANERRepProto, errSANERRepProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/$saner-report-capacity", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSANERSumProto, bSANERSumProto, errSANERSumProto := r.doReq(http.MethodPost, r.basePath+"/Location/$saner-capacity-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRTTDPlanProto, bRTTDPlanProto, errRTTDPlanProto := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/$codex-rttd-plan", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRTTDSumProto, bRTTDSumProto, errRTTDSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$codex-rttd-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSDOHConProto, bSDOHConProto, errSDOHConProto := r.doReq(http.MethodPost, r.basePath+"/Consent/$sdoh-consent-record", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSDOHCareProto, bSDOHCareProto, errSDOHCareProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$sdoh-care-bundle", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respUDAPRegProto, bUDAPRegProto, errUDAPRegProto := r.doReq(http.MethodPost, r.basePath+"/Organization/$udap-register", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respUDAPSumProto, bUDAPSumProto, errUDAPSumProto := r.doReq(http.MethodPost, r.basePath+"/Organization/$udap-trust-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDexMMProto, bPDexMMProto, errPDexMMProto := r.doReq(http.MethodPost, r.basePath+"/Group/$pdex-provider-member-match", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDexEvProto, bPDexEvProto, errPDexEvProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pdex-provider-everything", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDexExProto, bPDexExProto, errPDexExProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pdex-payer-exchange", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDexSumProto, bPDexSumProto, errPDexSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pdex-payer-summary", "application/x-protobuf", bW92ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		sortChainVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_sort_sortdesc_chained_predicates_view","status":"active","resource":"Patient","select":[{"column":[{"name":"sorted_given","path":"name.given.sort().join(',')"},{"name":"reverse_given","path":"name.given.sortDesc().join(',')"},{"name":"first_sorted","path":"name.given.sort().first()"},{"name":"first_rev","path":"name.given.sortDesc().first()"}]}],"where":[{"path":"name.family.first().lower().startsWith('cert') and name.family.first().upper().endsWith('TIFY') and coalesce(name.family.first(), 'none').contains('ti') and name.given.sort().first() = 'Alice'"}]}`)
		respSortDoris, bSortDoris, errSortDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", sortChainVD, nil)
		respSortPg, bSortPg, errSortPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", sortChainVD, nil)

		if errW92ParamsConv != nil || respW92ParamsConv.StatusCode != http.StatusOK || len(bW92ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW92ParamsConv.StatusCode)
		} else if errRAEvalProto != nil || respRAEvalProto.StatusCode != http.StatusOK || !strings.Contains(respRAEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || respRAEvalProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bRAEvalProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/$ra-evaluate-risk with binary Proto3 Parameters to return binary Proto3 MeasureReport, got %d", respRAEvalProto.StatusCode)
		} else if errRAGapProto != nil || respRAGapProto.StatusCode != http.StatusOK || !strings.Contains(respRAGapProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRAGapProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$ra-coding-gap-report with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRAGapProto.StatusCode)
		} else if errCDexTaskAttProto != nil || respCDexTaskAttProto.StatusCode != http.StatusOK || !strings.Contains(respCDexTaskAttProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexTaskAttProto) == 0 {
			err = fmt.Errorf("expected POST /Task/$cdex-submit-attachment with binary Proto3 Parameters to return binary Proto3 Task, got %d", respCDexTaskAttProto.StatusCode)
		} else if errNHSNDQMProto != nil || respNHSNDQMProto.StatusCode != http.StatusOK || !strings.Contains(respNHSNDQMProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSNDQMProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/$nhsn-dqm-evaluate with binary Proto3 Parameters to return binary Proto3 MeasureReport, got %d", respNHSNDQMProto.StatusCode)
		} else if errNHSNACHProto != nil || respNHSNACHProto.StatusCode != http.StatusOK || !strings.Contains(respNHSNACHProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSNACHProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$nhsn-ach-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respNHSNACHProto.StatusCode)
		} else if errDTRPkgProto != nil || respDTRPkgProto.StatusCode != http.StatusOK || !strings.Contains(respDTRPkgProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDTRPkgProto) == 0 {
			err = fmt.Errorf("expected POST /Questionnaire/$dtr-questionnaire-package with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respDTRPkgProto.StatusCode)
		} else if errPASInqProto != nil || respPASInqProto.StatusCode != http.StatusOK || !strings.Contains(respPASInqProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPASInqProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/$pas-inquire with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPASInqProto.StatusCode)
		} else if errBRSumProto != nil || respBRSumProto.StatusCode != http.StatusOK || !strings.Contains(respBRSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBRSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$burden-reduction-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respBRSumProto.StatusCode)
		} else if errMCODETSProto != nil || respMCODETSProto.StatusCode != http.StatusOK || !strings.Contains(respMCODETSProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCODETSProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$mcode-trial-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMCODETSProto.StatusCode)
		} else if errNDHVerProto != nil || respNDHVerProto.StatusCode != http.StatusOK || !strings.Contains(respNDHVerProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNDHVerProto) == 0 {
			err = fmt.Errorf("expected POST /VerificationResult/$ndh-verify with binary Proto3 Parameters to return binary Proto3 VerificationResult, got %d", respNDHVerProto.StatusCode)
		} else if errNDHDirProto != nil || respNDHDirProto.StatusCode != http.StatusOK || !strings.Contains(respNDHDirProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNDHDirProto) == 0 {
			err = fmt.Errorf("expected POST /Organization/$ndh-directory-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respNDHDirProto.StatusCode)
		} else if errATRConfProto != nil || respATRConfProto.StatusCode != http.StatusOK || !strings.Contains(respATRConfProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bATRConfProto) == 0 {
			err = fmt.Errorf("expected POST /Group/$confirm-attribution-list with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respATRConfProto.StatusCode)
		} else if errATRSumProto != nil || respATRSumProto.StatusCode != http.StatusOK || !strings.Contains(respATRSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bATRSumProto) == 0 {
			err = fmt.Errorf("expected POST /Group/$atr-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respATRSumProto.StatusCode)
		} else if errSPLRecProto != nil || respSPLRecProto.StatusCode != http.StatusOK || !strings.Contains(respSPLRecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSPLRecProto) == 0 {
			err = fmt.Errorf("expected POST /Observation/$pacio-splasch-record with binary Proto3 Parameters to return binary Proto3 DiagnosticReport, got %d", respSPLRecProto.StatusCode)
		} else if errSPLSumProto != nil || respSPLSumProto.StatusCode != http.StatusOK || !strings.Contains(respSPLSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSPLSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pacio-splasch-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSPLSumProto.StatusCode)
		} else if errRWDCohProto != nil || respRWDCohProto.StatusCode != http.StatusOK || !strings.Contains(respRWDCohProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRWDCohProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchStudy/$vulcan-rwd-cohort with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respRWDCohProto.StatusCode)
		} else if errRWDSumProto != nil || respRWDSumProto.StatusCode != http.StatusOK || !strings.Contains(respRWDSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRWDSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$vulcan-rwd-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRWDSumProto.StatusCode)
		} else if errSANERRepProto != nil || respSANERRepProto.StatusCode != http.StatusOK || !strings.Contains(respSANERRepProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSANERRepProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/$saner-report-capacity with binary Proto3 Parameters to return binary Proto3 MeasureReport, got %d", respSANERRepProto.StatusCode)
		} else if errSANERSumProto != nil || respSANERSumProto.StatusCode != http.StatusOK || !strings.Contains(respSANERSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSANERSumProto) == 0 {
			err = fmt.Errorf("expected POST /Location/$saner-capacity-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSANERSumProto.StatusCode)
		} else if errRTTDPlanProto != nil || respRTTDPlanProto.StatusCode != http.StatusOK || !strings.Contains(respRTTDPlanProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRTTDPlanProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/$codex-rttd-plan with binary Proto3 Parameters to return binary Proto3 ServiceRequest, got %d", respRTTDPlanProto.StatusCode)
		} else if errRTTDSumProto != nil || respRTTDSumProto.StatusCode != http.StatusOK || !strings.Contains(respRTTDSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRTTDSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$codex-rttd-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRTTDSumProto.StatusCode)
		} else if errSDOHConProto != nil || respSDOHConProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHConProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHConProto) == 0 {
			err = fmt.Errorf("expected POST /Consent/$sdoh-consent-record with binary Proto3 Parameters to return binary Proto3 Consent, got %d", respSDOHConProto.StatusCode)
		} else if errSDOHCareProto != nil || respSDOHCareProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHCareProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHCareProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$sdoh-care-bundle with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSDOHCareProto.StatusCode)
		} else if errUDAPRegProto != nil || respUDAPRegProto.StatusCode != http.StatusOK || !strings.Contains(respUDAPRegProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bUDAPRegProto) == 0 {
			err = fmt.Errorf("expected POST /Organization/$udap-register with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respUDAPRegProto.StatusCode)
		} else if errUDAPSumProto != nil || respUDAPSumProto.StatusCode != http.StatusOK || !strings.Contains(respUDAPSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bUDAPSumProto) == 0 {
			err = fmt.Errorf("expected POST /Organization/$udap-trust-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respUDAPSumProto.StatusCode)
		} else if errPDexMMProto != nil || respPDexMMProto.StatusCode != http.StatusOK || !strings.Contains(respPDexMMProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexMMProto) == 0 {
			err = fmt.Errorf("expected POST /Group/$pdex-provider-member-match with binary Proto3 Parameters to return binary Proto3 Group, got %d", respPDexMMProto.StatusCode)
		} else if errPDexEvProto != nil || respPDexEvProto.StatusCode != http.StatusOK || !strings.Contains(respPDexEvProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexEvProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pdex-provider-everything with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPDexEvProto.StatusCode)
		} else if errPDexExProto != nil || respPDexExProto.StatusCode != http.StatusOK || !strings.Contains(respPDexExProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexExProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pdex-payer-exchange with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPDexExProto.StatusCode)
		} else if errPDexSumProto != nil || respPDexSumProto.StatusCode != http.StatusOK || !strings.Contains(respPDexSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pdex-payer-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPDexSumProto.StatusCode)
		} else if errSortDoris != nil || respSortDoris.StatusCode != http.StatusOK || !strings.Contains(string(bSortDoris), "ARRAY_SORT(") || !strings.Contains(string(bSortDoris), "ARRAY_REVERSE_SORT(") || !strings.Contains(string(bSortDoris), "LIKE 'cert%'") || !strings.Contains(string(bSortDoris), "LIKE '%TIFY'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .sort()/.sortDesc() and chained string predicates pushdown, got %d: %s", respSortDoris.StatusCode, string(bSortDoris))
		} else if errSortPg != nil || respSortPg.StatusCode != http.StatusOK || !strings.Contains(string(bSortPg), "ORDER BY sp_value ASC") || !strings.Contains(string(bSortPg), "ORDER BY sp_value DESC") || !strings.Contains(string(bSortPg), "LIKE 'cert%'") || !strings.Contains(string(bSortPg), "LIKE '%TIFY'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .sort()/.sortDesc() and chained string predicates pushdown, got %d: %s", respSortPg.StatusCode, string(bSortPg))
		} else {
			err = nil
		}
	}
	r.record("AN-26", suite10Name, "Zero-JSON Binary Proto3 Da Vinci RA/CDex ($ra-evaluate-risk, $ra-coding-gap-report, Task/$cdex-submit-attachment), CDC NHSN dQM/ACH ($nhsn-dqm-evaluate, $nhsn-ach-summary), Da Vinci DTR/PAS/Burden Reduction ($dtr-questionnaire-package, $pas-inquire, $burden-reduction-summary), CodeX mCODE ($mcode-trial-summary), FAST NDH ($ndh-verify, $ndh-directory-summary), Da Vinci ATR ($confirm-attribution-list, $atr-summary), PACIO SPLASCH ($pacio-splasch-record, $pacio-splasch-summary), Vulcan RWD ($vulcan-rwd-cohort, $vulcan-rwd-summary), Public Health SANER ($saner-report-capacity, $saner-capacity-summary), CodeX RTTD ($codex-rttd-plan, $codex-rttd-summary), Gravity SDOH ($sdoh-consent-record, $sdoh-care-bundle), FAST UDAP ($udap-register, $udap-trust-summary), Da Vinci PDex ($pdex-provider-member-match, $pdex-provider-everything, $pdex-payer-exchange, $pdex-payer-summary) & SQL-on-FHIR v2 .sort()/.sortDesc() + Chained String Predicates $sql Pushdown", t0, err, "Binary Proto3 Da Vinci RA/CDex/DTR/PAS/ATR/PDex, CDC NHSN dQM, CodeX mCODE/RTTD, FAST NDH/UDAP, PACIO SPLASCH, Vulcan RWD, Public Health SANER, Gravity SDOH & .sort()/.sortDesc() + chained string predicates $sql pushdown verified")

	// AN-27: Zero-JSON Binary Proto3 DEQM ($collect-data, $submit-data), Cohort Group ($add, $remove, $member-add, $member-remove, $davinci-data-export), Observation ($lastn, $stats), Patient Identity/PIXm/VRDR/SHC ($merge, $ihe-pix, $bulk-member-match, $decease, $health-cards-issue), Scheduling ($hold, $book), SDC ($package), CDex (/$submit-attachment), CQL (Library/$evaluate), Da Vinci PCDE/PAS/CRD/PCT/USDF/Notifications/Plan-Net/CARIN BB ($pcde, Claim/$predetermine, $crd, $gfe-submit, MedicationKnowledge/$lookup, $check-interactions, /$process-notification, $find-providers, $find-services, $carin-bb, $carin-bb-summary), ResearchStudy ($evaluate-eligibility), ImmDS ($immds-forecast), Risk/Lab/ADT/Pharmacy ($evaluate, $collect-specimen, $admit, $transfer, $discharge, $dispense), Gravity SDOH ($sdoh-referral, $sdoh-summary), Consent ($evaluate), Public Health eCR ($ecr-report, $ersd-lookup), CodeX mCODE ($stage-cancer, $mcode-summary) & SQL-on-FHIR v2 Chained .distinct().sort() + .split().first()/.last()/.count() $sql Pushdown
	t0 = time.Now()
	{
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Group/cert-grp-w93-1", "application/fhir+json", []byte(`{"resourceType":"Group","id":"cert-grp-w93-1","active":true,"type":"person","actual":true,"name":"Wave 93 Certify Cohort","member":[{"entity":{"reference":"Patient/cert-pat-1"}}]}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Slot/cert-slot-w93-1", "application/fhir+json", []byte(`{"resourceType":"Slot","id":"cert-slot-w93-1","schedule":{"reference":"Schedule/cert-sched-w93-1"},"status":"free","start":"2026-02-01T09:00:00Z","end":"2026-02-01T09:30:00Z"}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Slot/cert-slot-w93-2", "application/fhir+json", []byte(`{"resourceType":"Slot","id":"cert-slot-w93-2","schedule":{"reference":"Schedule/cert-sched-w93-1"},"status":"free","start":"2026-02-01T10:00:00Z","end":"2026-02-01T10:30:00Z"}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/ResearchStudy/cert-study-w93-1", "application/fhir+json", []byte(`{"resourceType":"ResearchStudy","id":"cert-study-w93-1","status":"active","title":"Wave 93 Hypertension Study"}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Patient/cert-pat-w93-src", "application/fhir+json", []byte(`{"resourceType":"Patient","id":"cert-pat-w93-src","active":true,"gender":"female","birthDate":"1985-04-12","name":[{"family":"CertifyDup","given":["Alice"]}]}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Questionnaire/phq-9", "application/fhir+json", []byte(`{"resourceType":"Questionnaire","id":"phq-9","url":"http://flint.fhir.org/Questionnaire/phq-9","status":"active","title":"PHQ-9 Depression Screening"}`), nil)

		w93ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/cert-pat-1"},{"name":"subject","valueString":"Patient/cert-pat-1"},{"name":"measure","valueString":"cms165-bp-control"},{"name":"library","valueString":"Library/CMS165-Logic"},{"name":"questionnaire","valueString":"Questionnaire/phq-9"},{"name":"study","valueString":"ResearchStudy/cert-study-w93-1"},{"name":"member","valueString":"Patient/cert-pat-1"},{"name":"memberId","valueString":"Patient/cert-pat-1"},{"name":"code","valueCode":"8867-4"},{"name":"max","valueInteger":1},{"name":"source-patient","valueString":"Patient/cert-pat-w93-src"},{"name":"target-patient","valueString":"Patient/cert-pat-1"},{"name":"preview","valueBoolean":true},{"name":"credentialType","valueUri":"https://smarthealth.cards#immunization"},{"name":"sourceIdentifier","valueString":"http://hospital.example.org/mrn|CERT-MRN-1"},{"name":"location","valueString":"Location/cert-loc-1"},{"name":"specialty","valueCode":"207RC0000X"},{"name":"category","valueCode":"food-insecurity"},{"name":"deceasedDateTime","valueString":"2026-01-16T12:00:00Z"},{"name":"TrackingId","valueString":"cert-task-1"},{"name":"MemberId","valueString":"cert-pat-1"},{"name":"Attachment","part":[{"name":"LineItem","valueString":"1"},{"name":"Content","resource":{"resourceType":"DocumentReference","id":"cert-cdex-doc-w93","status":"current","content":[{"attachment":{"contentType":"text/plain","url":"https://flint.example.org/cdex/w93.txt"}}]}}]},{"name":"measureReport","resource":{"resourceType":"MeasureReport","id":"cert-mr-w93-1","status":"complete","type":"data-collection","measure":"http://flint.fhir.org/Measure/cms165-bp-control","subject":{"reference":"Patient/cert-pat-1"},"period":{"start":"2026-01-01","end":"2026-12-31"}}},{"name":"claim","resource":{"resourceType":"Claim","id":"cert-claim-predet-w93","status":"active","use":"predetermination","patient":{"reference":"Patient/cert-pat-1"},"insurer":{"reference":"Organization/cert-org-1"},"provider":{"reference":"Practitioner/cert-prac-1"}}},{"name":"bundle","resource":{"resourceType":"Bundle","id":"cert-notif-w93","type":"history","entry":[{"resource":{"resourceType":"Encounter","id":"cert-enc-1","status":"in-progress","subject":{"reference":"Patient/cert-pat-1"}}}]}},{"name":"MemberBundle","part":[{"name":"MemberPatient","resource":{"resourceType":"Patient","name":[{"family":"Certify","given":["Alice"]}],"birthDate":"1985-04-12","gender":"female"}}]}]}`)
		respW93ParamsConv, bW93ParamsProto, errW93ParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w93ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bHoldParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"slot-id","valueString":"Slot/cert-slot-w93-1"},{"name":"patient-id","valueString":"Patient/cert-pat-1"}]}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bBookParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"slot-id","valueString":"Slot/cert-slot-w93-2"},{"name":"patient-id","valueString":"Patient/cert-pat-1"}]}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bMKLkpParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"code","valueCode":"723"},{"name":"patient","valueString":"Patient/cert-pat-1"}]}`), map[string]string{
			"Accept": "application/x-protobuf",
		})

		respCDProto, bCDProto, errCDProto := r.doReq(http.MethodPost, r.basePath+"/Measure/$collect-data", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respSDProto, bSDProto, errSDProto := r.doReq(http.MethodPost, r.basePath+"/Measure/$submit-data", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respGAddProto, bGAddProto, errGAddProto := r.doReq(http.MethodPost, r.basePath+"/Group/cert-grp-w93-1/$add", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respGRemProto, bGRemProto, errGRemProto := r.doReq(http.MethodPost, r.basePath+"/Group/cert-grp-w93-1/$remove", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respLastNProto, bLastNProto, errLastNProto := r.doReq(http.MethodPost, r.basePath+"/Observation/$lastn", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respStatsProto, bStatsProto, errStatsProto := r.doReq(http.MethodPost, r.basePath+"/Observation/$stats", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respMergeProto, bMergeProto, errMergeProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$merge", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respHoldProto, bHoldProto, errHoldProto := r.doReq(http.MethodPost, r.basePath+"/Appointment/$hold", "application/x-protobuf", bHoldParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respBookProto, bBookProto, errBookProto := r.doReq(http.MethodPost, r.basePath+"/Appointment/$book", "application/x-protobuf", bBookParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respQPkgProto, bQPkgProto, errQPkgProto := r.doReq(http.MethodPost, r.basePath+"/Questionnaire/$package", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respSubAttProto, bSubAttProto, errSubAttProto := r.doReq(http.MethodPost, r.basePath+"/$submit-attachment", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respLibEvProto, bLibEvProto, errLibEvProto := r.doReq(http.MethodPost, r.basePath+"/Library/$evaluate", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respSHCProto, bSHCProto, errSHCProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$health-cards-issue", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPCDEProto, bPCDEProto, errPCDEProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pcde", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respEligProto, bEligProto, errEligProto := r.doReq(http.MethodPost, r.basePath+"/ResearchStudy/$evaluate-eligibility", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPredetProto, bPredetProto, errPredetProto := r.doReq(http.MethodPost, r.basePath+"/Claim/$predetermine", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCRDProto, bCRDProto, errCRDProto := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/cert-sr-1/$crd", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respImmDSProto, bImmDSProto, errImmDSProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$immds-forecast", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respGFEProto, bGFEProto, errGFEProto := r.doReq(http.MethodPost, r.basePath+"/Claim/$gfe-submit", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respRiskProto, bRiskProto, errRiskProto := r.doReq(http.MethodPost, r.basePath+"/RiskAssessment/$evaluate", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respATRAddProto, bATRAddProto, errATRAddProto := r.doReq(http.MethodPost, r.basePath+"/Group/cert-grp-w93-1/$member-add", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respATRRemProto, bATRRemProto, errATRRemProto := r.doReq(http.MethodPost, r.basePath+"/Group/cert-grp-w93-1/$member-remove", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respMKLkpProto, bMKLkpProto, errMKLkpProto := r.doReq(http.MethodPost, r.basePath+"/MedicationKnowledge/$lookup", "application/x-protobuf", bMKLkpParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respChkIntProto, bChkIntProto, errChkIntProto := r.doReq(http.MethodPost, r.basePath+"/MedicationRequest/cert-medreq-1/$check-interactions", "application/x-protobuf", bMKLkpParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respNotifProto, bNotifProto, errNotifProto := r.doReq(http.MethodPost, r.basePath+"/$process-notification", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPIXProto, bPIXProto, errPIXProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$ihe-pix", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respSpecProto, bSpecProto, errSpecProto := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/cert-sr-1/$collect-specimen", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respDREvProto, bDREvProto, errDREvProto := r.doReq(http.MethodPost, r.basePath+"/DiagnosticReport/cert-dr-1/$evaluate", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respBMMProto, bBMMProto, errBMMProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$bulk-member-match", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respDVExpProto, bDVExpProto, errDVExpProto := r.doReq(http.MethodPost, r.basePath+"/Group/cert-grp-w93-1/$davinci-data-export", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respAdmitProto, bAdmitProto, errAdmitProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/$admit", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respTransProto, bTransProto, errTransProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/cert-enc-1/$transfer", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respDischProto, bDischProto, errDischProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/cert-enc-1/$discharge", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respDispProto, bDispProto, errDispProto := r.doReq(http.MethodPost, r.basePath+"/MedicationRequest/cert-medreq-1/$dispense", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respFPProto, bFPProto, errFPProto := r.doReq(http.MethodPost, r.basePath+"/PractitionerRole/$find-providers", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respFSProto, bFSProto, errFSProto := r.doReq(http.MethodPost, r.basePath+"/HealthcareService/$find-services", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respSDOHRefProto, bSDOHRefProto, errSDOHRefProto := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/$sdoh-referral", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respSDOHSumProto, bSDOHSumProto, errSDOHSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$sdoh-summary", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respConEvProto, bConEvProto, errConEvProto := r.doReq(http.MethodPost, r.basePath+"/Consent/$evaluate", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCBBProto, bCBBProto, errCBBProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$carin-bb", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCBBSumProto, bCBBSumProto, errCBBSumProto := r.doReq(http.MethodPost, r.basePath+"/ExplanationOfBenefit/$carin-bb-summary", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respECRRepProto, bECRRepProto, errECRRepProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/cert-enc-1/$ecr-report", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respERSDLkpProto, bERSDLkpProto, errERSDLkpProto := r.doReq(http.MethodPost, r.basePath+"/PlanDefinition/$ersd-lookup", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respDecProto, bDecProto, errDecProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-w93-src/$decease", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respStgProto, bStgProto, errStgProto := r.doReq(http.MethodPost, r.basePath+"/Condition/cert-cond-1/$stage-cancer", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respMCODESumProto, bMCODESumProto, errMCODESumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$mcode-summary", "application/x-protobuf", bW93ParamsProto, map[string]string{"Accept": "application/x-protobuf"})

		distSortSplitVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_distinct_sort_split_view","status":"active","resource":"Patient","select":[{"column":[{"name":"dist_sorted_given","path":"name.given.distinct().sort().join(',')"},{"name":"dist_rev_given","path":"name.given.distinct().sortDesc().join(',')"},{"name":"dist_first","path":"name.given.distinct().sort().first()"},{"name":"dist_last","path":"name.given.distinct().sort().last()"},{"name":"id_prefix","path":"id.split('-').first()"},{"name":"id_suffix","path":"id.split('-').last()"},{"name":"id_parts","path":"id.split('-').count()"}]}],"where":[{"path":"name.given.distinct().sort().first() = 'Alice' and id.split('-').first() = 'cert' and id.split('-').count() = 3"}]}`)
		respDSSDoris, bDSSDoris, errDSSDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", distSortSplitVD, nil)
		respDSSPg, bDSSPg, errDSSPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", distSortSplitVD, nil)

		if errW93ParamsConv != nil || respW93ParamsConv.StatusCode != http.StatusOK || len(bW93ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW93ParamsConv.StatusCode)
		} else if errCDProto != nil || respCDProto.StatusCode != http.StatusOK || !strings.Contains(respCDProto.Header.Get("Content-Type"), "application/x-protobuf") || respCDProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bCDProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/$collect-data with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCDProto.StatusCode)
		} else if errSDProto != nil || respSDProto.StatusCode != http.StatusOK || !strings.Contains(respSDProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/$submit-data with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSDProto.StatusCode)
		} else if errGAddProto != nil || respGAddProto.StatusCode != http.StatusOK || !strings.Contains(respGAddProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bGAddProto) == 0 {
			err = fmt.Errorf("expected POST /Group/cert-grp-w93-1/$add with binary Proto3 Parameters to return binary Proto3 Group, got %d", respGAddProto.StatusCode)
		} else if errGRemProto != nil || respGRemProto.StatusCode != http.StatusOK || !strings.Contains(respGRemProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bGRemProto) == 0 {
			err = fmt.Errorf("expected POST /Group/cert-grp-w93-1/$remove with binary Proto3 Parameters to return binary Proto3 Group, got %d", respGRemProto.StatusCode)
		} else if errLastNProto != nil || respLastNProto.StatusCode != http.StatusOK || !strings.Contains(respLastNProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bLastNProto) == 0 {
			err = fmt.Errorf("expected POST /Observation/$lastn with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respLastNProto.StatusCode)
		} else if errStatsProto != nil || respStatsProto.StatusCode != http.StatusOK || !strings.Contains(respStatsProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bStatsProto) == 0 {
			err = fmt.Errorf("expected POST /Observation/$stats with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respStatsProto.StatusCode)
		} else if errMergeProto != nil || respMergeProto.StatusCode != http.StatusOK || !strings.Contains(respMergeProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMergeProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$merge with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respMergeProto.StatusCode)
		} else if errHoldProto != nil || respHoldProto.StatusCode != http.StatusOK || !strings.Contains(respHoldProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bHoldProto) == 0 {
			err = fmt.Errorf("expected POST /Appointment/$hold with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respHoldProto.StatusCode)
		} else if errBookProto != nil || respBookProto.StatusCode != http.StatusOK || !strings.Contains(respBookProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBookProto) == 0 {
			err = fmt.Errorf("expected POST /Appointment/$book with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respBookProto.StatusCode)
		} else if errQPkgProto != nil || respQPkgProto.StatusCode != http.StatusOK || !strings.Contains(respQPkgProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bQPkgProto) == 0 {
			err = fmt.Errorf("expected POST /Questionnaire/$package with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respQPkgProto.StatusCode)
		} else if errSubAttProto != nil || respSubAttProto.StatusCode != http.StatusOK || !strings.Contains(respSubAttProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSubAttProto) == 0 {
			err = fmt.Errorf("expected POST /$submit-attachment with binary Proto3 Parameters to return binary Proto3 OperationOutcome, got %d", respSubAttProto.StatusCode)
		} else if errLibEvProto != nil || respLibEvProto.StatusCode != http.StatusOK || !strings.Contains(respLibEvProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bLibEvProto) == 0 {
			err = fmt.Errorf("expected POST /Library/$evaluate with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respLibEvProto.StatusCode)
		} else if errSHCProto != nil || respSHCProto.StatusCode != http.StatusOK || !strings.Contains(respSHCProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSHCProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$health-cards-issue with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respSHCProto.StatusCode)
		} else if errPCDEProto != nil || respPCDEProto.StatusCode != http.StatusOK || !strings.Contains(respPCDEProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPCDEProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pcde with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPCDEProto.StatusCode)
		} else if errEligProto != nil || respEligProto.StatusCode != http.StatusOK || !strings.Contains(respEligProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bEligProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchStudy/$evaluate-eligibility with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respEligProto.StatusCode)
		} else if errPredetProto != nil || respPredetProto.StatusCode != http.StatusOK || !strings.Contains(respPredetProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPredetProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/$predetermine with binary Proto3 Parameters to return binary Proto3 ClaimResponse, got %d", respPredetProto.StatusCode)
		} else if errCRDProto != nil || respCRDProto.StatusCode != http.StatusOK || !strings.Contains(respCRDProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCRDProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/cert-sr-1/$crd with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCRDProto.StatusCode)
		} else if errImmDSProto != nil || respImmDSProto.StatusCode != http.StatusOK || !strings.Contains(respImmDSProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bImmDSProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$immds-forecast with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respImmDSProto.StatusCode)
		} else if errGFEProto != nil || respGFEProto.StatusCode != http.StatusOK || !strings.Contains(respGFEProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bGFEProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/$gfe-submit with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respGFEProto.StatusCode)
		} else if errRiskProto != nil || respRiskProto.StatusCode != http.StatusOK || !strings.Contains(respRiskProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRiskProto) == 0 {
			err = fmt.Errorf("expected POST /RiskAssessment/$evaluate with binary Proto3 Parameters to return binary Proto3 RiskAssessment, got %d", respRiskProto.StatusCode)
		} else if errATRAddProto != nil || respATRAddProto.StatusCode != http.StatusOK || !strings.Contains(respATRAddProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bATRAddProto) == 0 {
			err = fmt.Errorf("expected POST /Group/cert-grp-w93-1/$member-add with binary Proto3 Parameters to return binary Proto3 Group, got %d", respATRAddProto.StatusCode)
		} else if errATRRemProto != nil || respATRRemProto.StatusCode != http.StatusOK || !strings.Contains(respATRRemProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bATRRemProto) == 0 {
			err = fmt.Errorf("expected POST /Group/cert-grp-w93-1/$member-remove with binary Proto3 Parameters to return binary Proto3 Group, got %d", respATRRemProto.StatusCode)
		} else if errMKLkpProto != nil || respMKLkpProto.StatusCode != http.StatusOK || !strings.Contains(respMKLkpProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMKLkpProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationKnowledge/$lookup with binary Proto3 Parameters to return binary Proto3 MedicationKnowledge, got %d", respMKLkpProto.StatusCode)
		} else if errChkIntProto != nil || respChkIntProto.StatusCode != http.StatusOK || !strings.Contains(respChkIntProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bChkIntProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationRequest/cert-medreq-1/$check-interactions with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respChkIntProto.StatusCode)
		} else if errNotifProto != nil || respNotifProto.StatusCode != http.StatusOK || !strings.Contains(respNotifProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNotifProto) == 0 {
			err = fmt.Errorf("expected POST /$process-notification with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respNotifProto.StatusCode)
		} else if errPIXProto != nil || respPIXProto.StatusCode != http.StatusOK || !strings.Contains(respPIXProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPIXProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$ihe-pix with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPIXProto.StatusCode)
		} else if errSpecProto != nil || respSpecProto.StatusCode != http.StatusOK || !strings.Contains(respSpecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSpecProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/cert-sr-1/$collect-specimen with binary Proto3 Parameters to return binary Proto3 Specimen, got %d", respSpecProto.StatusCode)
		} else if errDREvProto != nil || respDREvProto.StatusCode != http.StatusOK || !strings.Contains(respDREvProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDREvProto) == 0 {
			err = fmt.Errorf("expected POST /DiagnosticReport/cert-dr-1/$evaluate with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respDREvProto.StatusCode)
		} else if errBMMProto != nil || respBMMProto.StatusCode != http.StatusOK || !strings.Contains(respBMMProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBMMProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$bulk-member-match with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respBMMProto.StatusCode)
		} else if errDVExpProto != nil || respDVExpProto.StatusCode != http.StatusOK || !strings.Contains(respDVExpProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDVExpProto) == 0 {
			err = fmt.Errorf("expected POST /Group/cert-grp-w93-1/$davinci-data-export with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respDVExpProto.StatusCode)
		} else if errAdmitProto != nil || respAdmitProto.StatusCode != http.StatusOK || !strings.Contains(respAdmitProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bAdmitProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/$admit with binary Proto3 Parameters to return binary Proto3 Encounter, got %d", respAdmitProto.StatusCode)
		} else if errTransProto != nil || respTransProto.StatusCode != http.StatusOK || !strings.Contains(respTransProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bTransProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/cert-enc-1/$transfer with binary Proto3 Parameters to return binary Proto3 Encounter, got %d", respTransProto.StatusCode)
		} else if errDischProto != nil || respDischProto.StatusCode != http.StatusOK || !strings.Contains(respDischProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDischProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/cert-enc-1/$discharge with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respDischProto.StatusCode)
		} else if errDispProto != nil || respDispProto.StatusCode != http.StatusOK || !strings.Contains(respDispProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDispProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationRequest/cert-medreq-1/$dispense with binary Proto3 Parameters to return binary Proto3 MedicationDispense, got %d", respDispProto.StatusCode)
		} else if errFPProto != nil || respFPProto.StatusCode != http.StatusOK || !strings.Contains(respFPProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFPProto) == 0 {
			err = fmt.Errorf("expected POST /PractitionerRole/$find-providers with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respFPProto.StatusCode)
		} else if errFSProto != nil || respFSProto.StatusCode != http.StatusOK || !strings.Contains(respFSProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFSProto) == 0 {
			err = fmt.Errorf("expected POST /HealthcareService/$find-services with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respFSProto.StatusCode)
		} else if errSDOHRefProto != nil || respSDOHRefProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHRefProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHRefProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/$sdoh-referral with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respSDOHRefProto.StatusCode)
		} else if errSDOHSumProto != nil || respSDOHSumProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$sdoh-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSDOHSumProto.StatusCode)
		} else if errConEvProto != nil || respConEvProto.StatusCode != http.StatusOK || !strings.Contains(respConEvProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bConEvProto) == 0 {
			err = fmt.Errorf("expected POST /Consent/$evaluate with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respConEvProto.StatusCode)
		} else if errCBBProto != nil || respCBBProto.StatusCode != http.StatusOK || !strings.Contains(respCBBProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCBBProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$carin-bb with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCBBProto.StatusCode)
		} else if errCBBSumProto != nil || respCBBSumProto.StatusCode != http.StatusOK || !strings.Contains(respCBBSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCBBSumProto) == 0 {
			err = fmt.Errorf("expected POST /ExplanationOfBenefit/$carin-bb-summary with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCBBSumProto.StatusCode)
		} else if errECRRepProto != nil || respECRRepProto.StatusCode != http.StatusOK || !strings.Contains(respECRRepProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bECRRepProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/cert-enc-1/$ecr-report with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respECRRepProto.StatusCode)
		} else if errERSDLkpProto != nil || respERSDLkpProto.StatusCode != http.StatusOK || !strings.Contains(respERSDLkpProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bERSDLkpProto) == 0 {
			err = fmt.Errorf("expected POST /PlanDefinition/$ersd-lookup with binary Proto3 Parameters to return binary Proto3 PlanDefinition, got %d", respERSDLkpProto.StatusCode)
		} else if errDecProto != nil || respDecProto.StatusCode != http.StatusOK || !strings.Contains(respDecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDecProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-w93-src/$decease with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respDecProto.StatusCode)
		} else if errStgProto != nil || respStgProto.StatusCode != http.StatusOK || !strings.Contains(respStgProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bStgProto) == 0 {
			err = fmt.Errorf("expected POST /Condition/cert-cond-1/$stage-cancer with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respStgProto.StatusCode)
		} else if errMCODESumProto != nil || respMCODESumProto.StatusCode != http.StatusOK || !strings.Contains(respMCODESumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCODESumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$mcode-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMCODESumProto.StatusCode)
		} else if errDSSDoris != nil || respDSSDoris.StatusCode != http.StatusOK || !strings.Contains(string(bDSSDoris), "ARRAY_SORT(ARRAY_DISTINCT(") || !strings.Contains(string(bDSSDoris), "element_at(SPLIT_BY_STRING(r.res_id, '-'), 1)") || !strings.Contains(string(bDSSDoris), "ARRAY_SIZE(SPLIT_BY_STRING(r.res_id, '-'))") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .distinct().sort() and .split().first()/.last()/.count() pushdown, got %d: %s", respDSSDoris.StatusCode, string(bDSSDoris))
		} else if errDSSPg != nil || respDSSPg.StatusCode != http.StatusOK || !strings.Contains(string(bDSSPg), "SELECT DISTINCT s.sp_value") || !strings.Contains(string(bDSSPg), "SPLIT_PART(r.res_id, '-', 1)") || !strings.Contains(string(bDSSPg), "ARRAY_LENGTH(STRING_TO_ARRAY(r.res_id, '-'), 1)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .distinct().sort() and .split().first()/.last()/.count() pushdown, got %d: %s", respDSSPg.StatusCode, string(bDSSPg))
		} else {
			err = nil
		}
	}
	r.record("AN-27", suite10Name, "Zero-JSON Binary Proto3 DEQM ($collect-data, $submit-data), Cohort Group ($add, $remove, $member-add, $member-remove, $davinci-data-export), Observation ($lastn, $stats), Patient Identity/PIXm/VRDR/SHC ($merge, $ihe-pix, $bulk-member-match, $decease, $health-cards-issue), Scheduling ($hold, $book), SDC ($package), CDex (/$submit-attachment), CQL (Library/$evaluate), Da Vinci PCDE/PAS/CRD/PCT/USDF/Notifications/Plan-Net/CARIN BB ($pcde, Claim/$predetermine, $crd, $gfe-submit, MedicationKnowledge/$lookup, $check-interactions, /$process-notification, $find-providers, $find-services, $carin-bb, $carin-bb-summary), ResearchStudy ($evaluate-eligibility), ImmDS ($immds-forecast), Risk/Lab/ADT/Pharmacy ($evaluate, $collect-specimen, $admit, $transfer, $discharge, $dispense), Gravity SDOH ($sdoh-referral, $sdoh-summary), Consent ($evaluate), Public Health eCR ($ecr-report, $ersd-lookup), CodeX mCODE ($stage-cancer, $mcode-summary) & SQL-on-FHIR v2 Chained .distinct().sort() + .split().first()/.last()/.count() $sql Pushdown", t0, err, "Binary Proto3 DEQM, Cohort Group, Observation $lastn/$stats, Patient $merge/$ihe-pix/$bulk-member-match/$decease/$health-cards-issue, Scheduling $hold/$book, SDC $package, CDex /$submit-attachment, Library/$evaluate, Da Vinci PCDE/PAS/CRD/PCT/USDF/Notifications/Plan-Net/CARIN BB, ResearchStudy, ImmDS, Risk/Lab/ADT/Pharmacy, Gravity SDOH, Consent, eCR, CodeX mCODE & .distinct().sort() + .split().first()/.last()/.count() $sql pushdown verified")

	// AN-28: Zero-JSON Binary Proto3 Instance/Type Drug Formulary (Coverage/{id}/$formulary-coverage, MedicationKnowledge/{id}/$formulary-alternatives), IHE MHD (Bundle/$iti-65, DocumentReference/{id}/$ihe-iti-68), Clinical Genomics (Patient/{id}/$find-subject-variants, Patient/{id}/$find-subject-tx-implications), PACIO Functional/Cognitive/ADI (Patient/{id}/$pacio-summary, QuestionnaireResponse/{id}/$pacio-assess, Patient/{id}/$adi-record, Patient/{id}/$pacio-cognitive-assess, Patient/{id}/$pacio-cognitive-summary), CDC NHSN HAI/ACH (Encounter/{id}/$nhsn-hai-report, Measure/$nhsn-acute-care), Vulcan RWD/ePI (ResearchStudy/{id}/$rwd-cohort, ResearchSubject/{id}/$enroll, MedicinalProductDefinition/{id}/$epi-document, RegulatedAuthorization/{id}/$evaluate-authorization), Vital Records BFDR (Patient/{id}/$birth-report), FAST NDH (Organization/{id}/$fast-verify), Physical Activity (Patient/{id}/$physical-activity-summary), Public Health ELR/eICR/RR/CCRR/MedMorph (DiagnosticReport/{id}/$elr-submit, Composition/{id}/$eicr-document, Communication/{id}/$rr-process, Patient/{id}/$cancer-registry-report, PlanDefinition/{id}/$medmorph-kar), Da Vinci RA/PDex/VBPR (Patient/{id}/$ra-coding-gaps, MeasureReport/{id}/$ra-remediate, Patient/{id}/$pdex-WriteData, MeasureReport/{id}/$vbpr-performance, MeasureReport/{id}/$vbpr-attest), HL7 ODH (Patient/{id}/$record-occupation, Patient/{id}/$odh-summary) & SQL-on-FHIR v2 Chained .skip().take() + .sort().take()/.skip() $sql Pushdown
	t0 = time.Now()
	{
		w94ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/cert-pat-1"},{"name":"subject","valueString":"Patient/cert-pat-1"},{"name":"study","valueString":"ResearchStudy/cert-study-w93-1"},{"name":"code","valueCode":"860975"},{"name":"jurisdiction","valueCode":"US"},{"name":"action","valueCode":"confirm"},{"name":"hcc","valueCode":"18"},{"name":"conditionCode","valueCode":"840539006"},{"name":"sourcePayer","valueString":"Organization/cert-org-1"},{"name":"occupationCode","valueCode":"29-1141.00"},{"name":"industryCode","valueCode":"622110"},{"name":"bimsScore","valueInteger":14},{"name":"phq9Score","valueInteger":4},{"name":"bundle","resource":{"resourceType":"Bundle","id":"cert-mhd-iti65-w94","type":"transaction","entry":[{"resource":{"resourceType":"DocumentReference","id":"cert-mhd-doc-w94","status":"current","subject":{"reference":"Patient/cert-pat-1"},"content":[{"attachment":{"contentType":"text/plain","url":"https://flint.example.org/mhd/w94.txt"}}]}}]}}]}`)
		respW94ParamsConv, bW94ParamsProto, errW94ParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w94ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respFCovProto, bFCovProto, errFCovProto := r.doReq(http.MethodPost, r.basePath+"/Coverage/cert-cov-1/$formulary-coverage", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respITI65Proto, bITI65Proto, errITI65Proto := r.doReq(http.MethodPost, r.basePath+"/Bundle/$iti-65", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respFSVProto, bFSVProto, errFSVProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$find-subject-variants", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respFSTxProto, bFSTxProto, errFSTxProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$find-subject-tx-implications", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPSumProto, bPSumProto, errPSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pacio-summary", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPAssProto, bPAssProto, errPAssProto := r.doReq(http.MethodPost, r.basePath+"/QuestionnaireResponse/cert-qr-1/$pacio-assess", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respHAIProto, bHAIProto, errHAIProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/cert-enc-1/$nhsn-hai-report", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respACHProto, bACHProto, errACHProto := r.doReq(http.MethodPost, r.basePath+"/Measure/$nhsn-acute-care", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respRWDCProto, bRWDCProto, errRWDCProto := r.doReq(http.MethodPost, r.basePath+"/ResearchStudy/cert-study-w93-1/$rwd-cohort", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respEnrProto, bEnrProto, errEnrProto := r.doReq(http.MethodPost, r.basePath+"/ResearchSubject/cert-rsub-w94-1/$enroll", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respBFDRProto, bBFDRProto, errBFDRProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$birth-report", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respITI68Proto, bITI68Proto, errITI68Proto := r.doReq(http.MethodPost, r.basePath+"/DocumentReference/cert-doc-1/$ihe-iti-68", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respFVerProto, bFVerProto, errFVerProto := r.doReq(http.MethodPost, r.basePath+"/Organization/cert-org-1/$fast-verify", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPASumProto, bPASumProto, errPASumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$physical-activity-summary", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respEPIProto, bEPIProto, errEPIProto := r.doReq(http.MethodPost, r.basePath+"/MedicinalProductDefinition/cert-mpd-w94-1/$epi-document", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respEvAuthProto, bEvAuthProto, errEvAuthProto := r.doReq(http.MethodPost, r.basePath+"/RegulatedAuthorization/cert-ra-w94-1/$evaluate-authorization", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respELRProto, bELRProto, errELRProto := r.doReq(http.MethodPost, r.basePath+"/DiagnosticReport/cert-dr-1/$elr-submit", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respADIProto, bADIProto, errADIProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$adi-record", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respRAGapProto, bRAGapProto, errRAGapProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$ra-coding-gaps", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respRARemProto, bRARemProto, errRARemProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/cert-mr-w94-1/$ra-remediate", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respEICRProto, bEICRProto, errEICRProto := r.doReq(http.MethodPost, r.basePath+"/Composition/cert-comp-w94-1/$eicr-document", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respRRProto, bRRProto, errRRProto := r.doReq(http.MethodPost, r.basePath+"/Communication/cert-comm-w94-1/$rr-process", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPDexWProto, bPDexWProto, errPDexWProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pdex-WriteData", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respFAltProto, bFAltProto, errFAltProto := r.doReq(http.MethodPost, r.basePath+"/MedicationKnowledge/cert-mk-w94-1/$formulary-alternatives", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respODHRecProto, bODHRecProto, errODHRecProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$record-occupation", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respODHSumProto, bODHSumProto, errODHSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$odh-summary", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCCRRProto, bCCRRProto, errCCRRProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$cancer-registry-report", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respKARProto, bKARProto, errKARProto := r.doReq(http.MethodPost, r.basePath+"/PlanDefinition/cert-pd-w94-1/$medmorph-kar", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respVBPRPProto, bVBPRPProto, errVBPRPProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/cert-mr-w94-1/$vbpr-performance", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respVBPRAProto, bVBPRAProto, errVBPRAProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/cert-mr-w94-1/$vbpr-attest", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCogAssProto, bCogAssProto, errCogAssProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pacio-cognitive-assess", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCogSumProto, bCogSumProto, errCogSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pacio-cognitive-summary", "application/x-protobuf", bW94ParamsProto, map[string]string{"Accept": "application/x-protobuf"})

		sliceSortVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_slice_sort_view","status":"active","resource":"Patient","select":[{"column":[{"name":"sliced_given","path":"name.given.skip(1).take(2)","collection":true},{"name":"sliced_join","path":"name.given.skip(1).take(2).join(',')"},{"name":"sorted_top2","path":"name.given.sort().take(2).join(',')"},{"name":"sorted_second","path":"name.given.sort().skip(1).first()"},{"name":"sliced_count","path":"name.given.skip(1).take(2).count()"}]}],"where":[{"path":"name.given.sort().skip(1).first() = 'Bob' and name.given.skip(1).take(2).count() = 2"}]}`)
		respSSDoris, bSSDoris, errSSDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", sliceSortVD, nil)
		respSSPg, bSSPg, errSSPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", sliceSortVD, nil)

		if errW94ParamsConv != nil || respW94ParamsConv.StatusCode != http.StatusOK || len(bW94ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW94ParamsConv.StatusCode)
		} else if errFCovProto != nil || respFCovProto.StatusCode != http.StatusOK || !strings.Contains(respFCovProto.Header.Get("Content-Type"), "application/x-protobuf") || respFCovProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFCovProto) == 0 {
			err = fmt.Errorf("expected POST /Coverage/cert-cov-1/$formulary-coverage with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respFCovProto.StatusCode)
		} else if errITI65Proto != nil || respITI65Proto.StatusCode != http.StatusOK || !strings.Contains(respITI65Proto.Header.Get("Content-Type"), "application/x-protobuf") || len(bITI65Proto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$iti-65 with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respITI65Proto.StatusCode)
		} else if errFSVProto != nil || respFSVProto.StatusCode != http.StatusOK || !strings.Contains(respFSVProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFSVProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$find-subject-variants with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respFSVProto.StatusCode)
		} else if errFSTxProto != nil || respFSTxProto.StatusCode != http.StatusOK || !strings.Contains(respFSTxProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFSTxProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$find-subject-tx-implications with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respFSTxProto.StatusCode)
		} else if errPSumProto != nil || respPSumProto.StatusCode != http.StatusOK || !strings.Contains(respPSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pacio-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPSumProto.StatusCode)
		} else if errPAssProto != nil || respPAssProto.StatusCode != http.StatusOK || !strings.Contains(respPAssProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPAssProto) == 0 {
			err = fmt.Errorf("expected POST /QuestionnaireResponse/cert-qr-1/$pacio-assess with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPAssProto.StatusCode)
		} else if errHAIProto != nil || respHAIProto.StatusCode != http.StatusOK || !strings.Contains(respHAIProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bHAIProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/cert-enc-1/$nhsn-hai-report with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respHAIProto.StatusCode)
		} else if errACHProto != nil || respACHProto.StatusCode != http.StatusOK || !strings.Contains(respACHProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bACHProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/$nhsn-acute-care with binary Proto3 Parameters to return binary Proto3 Measure, got %d", respACHProto.StatusCode)
		} else if errRWDCProto != nil || respRWDCProto.StatusCode != http.StatusOK || !strings.Contains(respRWDCProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRWDCProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchStudy/cert-study-w93-1/$rwd-cohort with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respRWDCProto.StatusCode)
		} else if errEnrProto != nil || respEnrProto.StatusCode != http.StatusOK || !strings.Contains(respEnrProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bEnrProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchSubject/cert-rsub-w94-1/$enroll with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respEnrProto.StatusCode)
		} else if errBFDRProto != nil || respBFDRProto.StatusCode != http.StatusOK || !strings.Contains(respBFDRProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBFDRProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$birth-report with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respBFDRProto.StatusCode)
		} else if errITI68Proto != nil || respITI68Proto.StatusCode != http.StatusOK || !strings.Contains(respITI68Proto.Header.Get("Content-Type"), "application/x-protobuf") || len(bITI68Proto) == 0 {
			err = fmt.Errorf("expected POST /DocumentReference/cert-doc-1/$ihe-iti-68 with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respITI68Proto.StatusCode)
		} else if errFVerProto != nil || respFVerProto.StatusCode != http.StatusOK || !strings.Contains(respFVerProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFVerProto) == 0 {
			err = fmt.Errorf("expected POST /Organization/cert-org-1/$fast-verify with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respFVerProto.StatusCode)
		} else if errPASumProto != nil || respPASumProto.StatusCode != http.StatusOK || !strings.Contains(respPASumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPASumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$physical-activity-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPASumProto.StatusCode)
		} else if errEPIProto != nil || respEPIProto.StatusCode != http.StatusOK || !strings.Contains(respEPIProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bEPIProto) == 0 {
			err = fmt.Errorf("expected POST /MedicinalProductDefinition/cert-mpd-w94-1/$epi-document with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respEPIProto.StatusCode)
		} else if errEvAuthProto != nil || respEvAuthProto.StatusCode != http.StatusOK || !strings.Contains(respEvAuthProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bEvAuthProto) == 0 {
			err = fmt.Errorf("expected POST /RegulatedAuthorization/cert-ra-w94-1/$evaluate-authorization with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respEvAuthProto.StatusCode)
		} else if errELRProto != nil || respELRProto.StatusCode != http.StatusOK || !strings.Contains(respELRProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bELRProto) == 0 {
			err = fmt.Errorf("expected POST /DiagnosticReport/cert-dr-1/$elr-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respELRProto.StatusCode)
		} else if errADIProto != nil || respADIProto.StatusCode != http.StatusOK || !strings.Contains(respADIProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bADIProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$adi-record with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respADIProto.StatusCode)
		} else if errRAGapProto != nil || respRAGapProto.StatusCode != http.StatusOK || !strings.Contains(respRAGapProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRAGapProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$ra-coding-gaps with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRAGapProto.StatusCode)
		} else if errRARemProto != nil || respRARemProto.StatusCode != http.StatusOK || !strings.Contains(respRARemProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRARemProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/cert-mr-w94-1/$ra-remediate with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respRARemProto.StatusCode)
		} else if errEICRProto != nil || respEICRProto.StatusCode != http.StatusOK || !strings.Contains(respEICRProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bEICRProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/cert-comp-w94-1/$eicr-document with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respEICRProto.StatusCode)
		} else if errRRProto != nil || respRRProto.StatusCode != http.StatusOK || !strings.Contains(respRRProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRRProto) == 0 {
			err = fmt.Errorf("expected POST /Communication/cert-comm-w94-1/$rr-process with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respRRProto.StatusCode)
		} else if errPDexWProto != nil || respPDexWProto.StatusCode != http.StatusOK || !strings.Contains(respPDexWProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexWProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pdex-WriteData with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPDexWProto.StatusCode)
		} else if errFAltProto != nil || respFAltProto.StatusCode != http.StatusOK || !strings.Contains(respFAltProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFAltProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationKnowledge/cert-mk-w94-1/$formulary-alternatives with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respFAltProto.StatusCode)
		} else if errODHRecProto != nil || respODHRecProto.StatusCode != http.StatusOK || !strings.Contains(respODHRecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bODHRecProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$record-occupation with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respODHRecProto.StatusCode)
		} else if errODHSumProto != nil || respODHSumProto.StatusCode != http.StatusOK || !strings.Contains(respODHSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bODHSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$odh-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respODHSumProto.StatusCode)
		} else if errCCRRProto != nil || respCCRRProto.StatusCode != http.StatusOK || !strings.Contains(respCCRRProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCCRRProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$cancer-registry-report with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCCRRProto.StatusCode)
		} else if errKARProto != nil || respKARProto.StatusCode != http.StatusOK || !strings.Contains(respKARProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bKARProto) == 0 {
			err = fmt.Errorf("expected POST /PlanDefinition/cert-pd-w94-1/$medmorph-kar with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respKARProto.StatusCode)
		} else if errVBPRPProto != nil || respVBPRPProto.StatusCode != http.StatusOK || !strings.Contains(respVBPRPProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVBPRPProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/cert-mr-w94-1/$vbpr-performance with binary Proto3 Parameters to return binary Proto3 MeasureReport, got %d", respVBPRPProto.StatusCode)
		} else if errVBPRAProto != nil || respVBPRAProto.StatusCode != http.StatusOK || !strings.Contains(respVBPRAProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVBPRAProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/cert-mr-w94-1/$vbpr-attest with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respVBPRAProto.StatusCode)
		} else if errCogAssProto != nil || respCogAssProto.StatusCode != http.StatusOK || !strings.Contains(respCogAssProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCogAssProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pacio-cognitive-assess with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCogAssProto.StatusCode)
		} else if errCogSumProto != nil || respCogSumProto.StatusCode != http.StatusOK || !strings.Contains(respCogSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCogSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pacio-cognitive-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCogSumProto.StatusCode)
		} else if errSSDoris != nil || respSSDoris.StatusCode != http.StatusOK || !strings.Contains(string(bSSDoris), "ARRAY_SLICE(ARRAY_SLICE(") || !strings.Contains(string(bSSDoris), "ARRAY_SLICE(ARRAY_SORT(") || !strings.Contains(string(bSSDoris), "element_at(ARRAY_SLICE(ARRAY_SORT(") || !strings.Contains(string(bSSDoris), "ARRAY_SIZE(ARRAY_SLICE(ARRAY_SLICE(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with chained .skip().take() and .sort().take()/.skip() pushdown, got %d: %s", respSSDoris.StatusCode, string(bSSDoris))
		} else if errSSPg != nil || respSSPg.StatusCode != http.StatusOK || !strings.Contains(string(bSSPg), "LIMIT 2 OFFSET 1") || !strings.Contains(string(bSSPg), "ORDER BY sp_value ASC LIMIT 2") || !strings.Contains(string(bSSPg), "ORDER BY s.sp_value ASC LIMIT 1 OFFSET 1") || !strings.Contains(string(bSSPg), "SELECT COUNT(*) FROM (") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with chained .skip().take() and .sort().take()/.skip() pushdown, got %d: %s", respSSPg.StatusCode, string(bSSPg))
		} else {
			err = nil
		}
	}
	r.record("AN-28", suite10Name, "Zero-JSON Binary Proto3 Instance/Type Drug Formulary (Coverage/{id}/$formulary-coverage, MedicationKnowledge/{id}/$formulary-alternatives), IHE MHD (Bundle/$iti-65, DocumentReference/{id}/$ihe-iti-68), Clinical Genomics (Patient/{id}/$find-subject-variants, Patient/{id}/$find-subject-tx-implications), PACIO Functional/Cognitive/ADI (Patient/{id}/$pacio-summary, QuestionnaireResponse/{id}/$pacio-assess, Patient/{id}/$adi-record, Patient/{id}/$pacio-cognitive-assess, Patient/{id}/$pacio-cognitive-summary), CDC NHSN HAI/ACH (Encounter/{id}/$nhsn-hai-report, Measure/$nhsn-acute-care), Vulcan RWD/ePI (ResearchStudy/{id}/$rwd-cohort, ResearchSubject/{id}/$enroll, MedicinalProductDefinition/{id}/$epi-document, RegulatedAuthorization/{id}/$evaluate-authorization), Vital Records BFDR (Patient/{id}/$birth-report), FAST NDH (Organization/{id}/$fast-verify), Physical Activity (Patient/{id}/$physical-activity-summary), Public Health ELR/eICR/RR/CCRR/MedMorph (DiagnosticReport/{id}/$elr-submit, Composition/{id}/$eicr-document, Communication/{id}/$rr-process, Patient/{id}/$cancer-registry-report, PlanDefinition/{id}/$medmorph-kar), Da Vinci RA/PDex/VBPR (Patient/{id}/$ra-coding-gaps, MeasureReport/{id}/$ra-remediate, Patient/{id}/$pdex-WriteData, MeasureReport/{id}/$vbpr-performance, MeasureReport/{id}/$vbpr-attest), HL7 ODH (Patient/{id}/$record-occupation, Patient/{id}/$odh-summary) & SQL-on-FHIR v2 Chained .skip().take() + .sort().take()/.skip() $sql Pushdown", t0, err, "Binary Proto3 Instance/Type Drug Formulary, IHE MHD, Genomics, PACIO Functional/Cognitive/ADI, CDC NHSN HAI/ACH, Vulcan RWD/ePI, Vital Records BFDR, FAST NDH, Physical Activity, Public Health ELR/eICR/RR/CCRR/MedMorph, Da Vinci RA/PDex/VBPR, HL7 ODH & chained .skip().take() + .sort().take()/.skip() $sql pushdown verified")

	// AN-29: Zero-JSON Binary Proto3 Instance-Level CARIN RTPBC/BB (Claim/{id}/$rtpbc-submit, ClaimResponse/{id}/$rtpbc-coverage, Patient/{id}/$rtpbc-summary, ExplanationOfBenefit/{id}/$carin-bb-claims), FAST Identity (Person/{id}/$verify-identity), PACIO RT/PFE/TOC/ADI (Encounter/{id}/$pacio-timepoint, Encounter/{id}/$pacio-timepoints, Patient/{id}/$pacio-pfe-record, Patient/{id}/$pacio-pfe-summary, Composition/{id}/$pacio-toc-bundle, Consent/{id}/$adi-verify), Vital Records VRDR/BFDR (Composition/{id}/$vrdr-document, Composition/{id}/$bfdr-document), Da Vinci CDex/PCT (Task/{id}/$cdex-request, Task/{id}/$cdex-poll, Communication/{id}/$cdex-submit-attachment, Task/{id}/$cdex-questionnaire-request, Bundle/{id}/$cdex-sign, Bundle/{id}/$cdex-verify-signature, ExplanationOfBenefit/{id}/$pct-aeob-summary, Task/{id}/$pct-gfe-coordination), CodeX mCODE (Procedure/{id}/$mcode-radiotherapy-record, Patient/{id}/$mcode-radiotherapy-summary, DiagnosticReport/{id}/$mcode-genomics-report, Patient/{id}/$mcode-genomics-summary), Public Health IIS/NBS/eCR/ELR/CCRR (Immunization/{id}/$iis-submit, Patient/{id}/$iis-history, DiagnosticReport/{id}/$nbs-submit, Patient/{id}/$nbs-summary, Bundle/{id}/$ecr-submit, Patient/{id}/$ecr-summary, Patient/{id}/$elr-summary, Bundle/{id}/$cancer-registry-submit), Vulcan ICSR/SoA/eSource (AdverseEvent/{id}/$vulcan-icsr-report, ResearchSubject/{id}/$vulcan-soa-timeline, ResearchSubject/{id}/$vulcan-esource-extract, ResearchStudy/{id}/$vulcan-summary), Gravity SDOH (QuestionnaireResponse/{id}/$sdoh-assess, Task/{id}/$sdoh-fulfill) & SQL-on-FHIR v2 Chained Set Operations (.union/.combine/.intersect/.exclude + .distinct/.sort/.skip/.take/.first/.last/.join/.count) $sql Pushdown
	t0 = time.Now()
	{
		w95ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/cert-pat-1"},{"name":"subject","valueString":"Patient/cert-pat-1"},{"name":"ial","valueCode":"IAL2"},{"name":"domain","valueCode":"mobility"},{"name":"observationCode","valueCode":"89555-7"},{"name":"fractionsDelivered","valueInteger":25},{"name":"totalDoseCgy","valueInteger":5000},{"name":"gene","valueString":"EGFR"},{"name":"variant","valueString":"L858R"},{"name":"condition","valueCode":"73211009"},{"name":"signer","valueString":"Practitioner/cert-prac-1"},{"name":"signature","valueString":"eyJhbGciOiJFUzI1NiJ9.flint.sig"}]}`)
		respW95ParamsConv, bW95ParamsProto, errW95ParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w95ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respRTPBCSubProto, bRTPBCSubProto, errRTPBCSubProto := r.doReq(http.MethodPost, r.basePath+"/Claim/cert-claim-w95-1/$rtpbc-submit", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respRTPBCCovProto, bRTPBCCovProto, errRTPBCCovProto := r.doReq(http.MethodPost, r.basePath+"/ClaimResponse/cert-cr-w95-1/$rtpbc-coverage", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respVerIDProto, bVerIDProto, errVerIDProto := r.doReq(http.MethodPost, r.basePath+"/Person/cert-pers-w95-1/$verify-identity", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPTPProto, bPTPProto, errPTPProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/cert-enc-1/$pacio-timepoint", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPTPsProto, bPTPsProto, errPTPsProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/cert-enc-1/$pacio-timepoints", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respVRDRDocProto, bVRDRDocProto, errVRDRDocProto := r.doReq(http.MethodPost, r.basePath+"/Composition/cert-comp-w95-1/$vrdr-document", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCDexReqProto, bCDexReqProto, errCDexReqProto := r.doReq(http.MethodPost, r.basePath+"/Task/cert-task-1/$cdex-request", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCDexPollProto, bCDexPollProto, errCDexPollProto := r.doReq(http.MethodPost, r.basePath+"/Task/cert-task-1/$cdex-poll", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPFERecProto, bPFERecProto, errPFERecProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pacio-pfe-record", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPFESumProto, bPFESumProto, errPFESumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pacio-pfe-summary", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respBFDRDocProto, bBFDRDocProto, errBFDRDocProto := r.doReq(http.MethodPost, r.basePath+"/Composition/cert-comp-w95-1/$bfdr-document", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCDexAttProto, bCDexAttProto, errCDexAttProto := r.doReq(http.MethodPost, r.basePath+"/Communication/cert-comm-w95-1/$cdex-submit-attachment", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCDexQReqProto, bCDexQReqProto, errCDexQReqProto := r.doReq(http.MethodPost, r.basePath+"/Task/cert-task-1/$cdex-questionnaire-request", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respMCRadRecProto, bMCRadRecProto, errMCRadRecProto := r.doReq(http.MethodPost, r.basePath+"/Procedure/cert-proc-1/$mcode-radiotherapy-record", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respMCRadSumProto, bMCRadSumProto, errMCRadSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$mcode-radiotherapy-summary", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respIISSubProto, bIISSubProto, errIISSubProto := r.doReq(http.MethodPost, r.basePath+"/Immunization/cert-imm-1/$iis-submit", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respIISHistProto, bIISHistProto, errIISHistProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$iis-history", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCDexSignProto, bCDexSignProto, errCDexSignProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/cert-bundle-w95-1/$cdex-sign", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCDexVerProto, bCDexVerProto, errCDexVerProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/cert-bundle-w95-1/$cdex-verify-signature", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respMCGenRepProto, bMCGenRepProto, errMCGenRepProto := r.doReq(http.MethodPost, r.basePath+"/DiagnosticReport/cert-dr-1/$mcode-genomics-report", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respMCGenSumProto, bMCGenSumProto, errMCGenSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$mcode-genomics-summary", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respNBSSubProto, bNBSSubProto, errNBSSubProto := r.doReq(http.MethodPost, r.basePath+"/DiagnosticReport/cert-dr-1/$nbs-submit", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respNBSSumProto, bNBSSumProto, errNBSSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$nbs-summary", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPCTAEOBProto, bPCTAEOBProto, errPCTAEOBProto := r.doReq(http.MethodPost, r.basePath+"/ExplanationOfBenefit/cert-eob-w95-1/$pct-aeob-summary", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPCTGFEProto, bPCTGFEProto, errPCTGFEProto := r.doReq(http.MethodPost, r.basePath+"/Task/cert-task-1/$pct-gfe-coordination", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respVulICSRProto, bVulICSRProto, errVulICSRProto := r.doReq(http.MethodPost, r.basePath+"/AdverseEvent/cert-ae-w95-1/$vulcan-icsr-report", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respVulSoAProto, bVulSoAProto, errVulSoAProto := r.doReq(http.MethodPost, r.basePath+"/ResearchSubject/cert-rsubj-w95-1/$vulcan-soa-timeline", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respECRSubProto, bECRSubProto, errECRSubProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/cert-bundle-w95-1/$ecr-submit", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respECRSumProto, bECRSumProto, errECRSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$ecr-summary", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respSDOHAssProto, bSDOHAssProto, errSDOHAssProto := r.doReq(http.MethodPost, r.basePath+"/QuestionnaireResponse/cert-qr-1/$sdoh-assess", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respSDOHFulProto, bSDOHFulProto, errSDOHFulProto := r.doReq(http.MethodPost, r.basePath+"/Task/cert-task-1/$sdoh-fulfill", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respVulESrcProto, bVulESrcProto, errVulESrcProto := r.doReq(http.MethodPost, r.basePath+"/ResearchSubject/cert-rsubj-w95-1/$vulcan-esource-extract", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respVulSumProto, bVulSumProto, errVulSumProto := r.doReq(http.MethodPost, r.basePath+"/ResearchStudy/cert-study-w95-1/$vulcan-summary", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respELRSumProto, bELRSumProto, errELRSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$elr-summary", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCCRRSubProto, bCCRRSubProto, errCCRRSubProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/cert-bundle-w95-1/$cancer-registry-submit", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respCBBClmProto, bCBBClmProto, errCBBClmProto := r.doReq(http.MethodPost, r.basePath+"/ExplanationOfBenefit/cert-eob-w95-1/$carin-bb-claims", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respRTPBCSumProto, bRTPBCSumProto, errRTPBCSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$rtpbc-summary", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respPTOCProto, bPTOCProto, errPTOCProto := r.doReq(http.MethodPost, r.basePath+"/Composition/cert-comp-w95-1/$pacio-toc-bundle", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})
		respADIVerProto, bADIVerProto, errADIVerProto := r.doReq(http.MethodPost, r.basePath+"/Consent/cert-con-w95-1/$adi-verify", "application/x-protobuf", bW95ParamsProto, map[string]string{"Accept": "application/x-protobuf"})

		setOpSortSliceVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_setop_sort_slice_view","status":"active","resource":"Patient","select":[{"column":[{"name":"union_sorted_top2","path":"name.given.union(name.family).sort().take(2)","collection":true},{"name":"union_sorted_join","path":"name.given.union(name.family).sort().take(2).join(',')"},{"name":"union_second","path":"name.given.union(name.family).sort().skip(1).first()"},{"name":"union_last","path":"name.given.union(name.family).sort().last()"},{"name":"comb_dist_count","path":"name.given.combine(name.family).distinct().sort().take(2).count()"}]}],"where":[{"path":"name.given.union(name.family).sort().skip(1).first() = 'Certify' and name.given.combine(name.family).distinct().sort().take(2).count() = 2"}]}`)
		respSOSDoris, bSOSDoris, errSOSDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", setOpSortSliceVD, nil)
		respSOSPg, bSOSPg, errSOSPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", setOpSortSliceVD, nil)

		if errW95ParamsConv != nil || respW95ParamsConv.StatusCode != http.StatusOK || len(bW95ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW95ParamsConv.StatusCode)
		} else if errRTPBCSubProto != nil || respRTPBCSubProto.StatusCode != http.StatusOK || !strings.Contains(respRTPBCSubProto.Header.Get("Content-Type"), "application/x-protobuf") || respRTPBCSubProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bRTPBCSubProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/cert-claim-w95-1/$rtpbc-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respRTPBCSubProto.StatusCode)
		} else if errRTPBCCovProto != nil || respRTPBCCovProto.StatusCode != http.StatusOK || !strings.Contains(respRTPBCCovProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRTPBCCovProto) == 0 {
			err = fmt.Errorf("expected POST /ClaimResponse/cert-cr-w95-1/$rtpbc-coverage with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRTPBCCovProto.StatusCode)
		} else if errVerIDProto != nil || respVerIDProto.StatusCode != http.StatusOK || !strings.Contains(respVerIDProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVerIDProto) == 0 {
			err = fmt.Errorf("expected POST /Person/cert-pers-w95-1/$verify-identity with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respVerIDProto.StatusCode)
		} else if errPTPProto != nil || respPTPProto.StatusCode != http.StatusOK || !strings.Contains(respPTPProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPTPProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/cert-enc-1/$pacio-timepoint with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPTPProto.StatusCode)
		} else if errPTPsProto != nil || respPTPsProto.StatusCode != http.StatusOK || !strings.Contains(respPTPsProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPTPsProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/cert-enc-1/$pacio-timepoints with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPTPsProto.StatusCode)
		} else if errVRDRDocProto != nil || respVRDRDocProto.StatusCode != http.StatusOK || !strings.Contains(respVRDRDocProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVRDRDocProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/cert-comp-w95-1/$vrdr-document with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respVRDRDocProto.StatusCode)
		} else if errCDexReqProto != nil || respCDexReqProto.StatusCode != http.StatusOK || !strings.Contains(respCDexReqProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexReqProto) == 0 {
			err = fmt.Errorf("expected POST /Task/cert-task-1/$cdex-request with binary Proto3 Parameters to return binary Proto3 Task, got %d", respCDexReqProto.StatusCode)
		} else if errCDexPollProto != nil || respCDexPollProto.StatusCode != http.StatusOK || !strings.Contains(respCDexPollProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexPollProto) == 0 {
			err = fmt.Errorf("expected POST /Task/cert-task-1/$cdex-poll with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCDexPollProto.StatusCode)
		} else if errPFERecProto != nil || respPFERecProto.StatusCode != http.StatusOK || !strings.Contains(respPFERecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPFERecProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pacio-pfe-record with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPFERecProto.StatusCode)
		} else if errPFESumProto != nil || respPFESumProto.StatusCode != http.StatusOK || !strings.Contains(respPFESumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPFESumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pacio-pfe-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPFESumProto.StatusCode)
		} else if errBFDRDocProto != nil || respBFDRDocProto.StatusCode != http.StatusOK || !strings.Contains(respBFDRDocProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBFDRDocProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/cert-comp-w95-1/$bfdr-document with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respBFDRDocProto.StatusCode)
		} else if errCDexAttProto != nil || respCDexAttProto.StatusCode != http.StatusOK || !strings.Contains(respCDexAttProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexAttProto) == 0 {
			err = fmt.Errorf("expected POST /Communication/cert-comm-w95-1/$cdex-submit-attachment with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCDexAttProto.StatusCode)
		} else if errCDexQReqProto != nil || respCDexQReqProto.StatusCode != http.StatusOK || !strings.Contains(respCDexQReqProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexQReqProto) == 0 {
			err = fmt.Errorf("expected POST /Task/cert-task-1/$cdex-questionnaire-request with binary Proto3 Parameters to return binary Proto3 Task, got %d", respCDexQReqProto.StatusCode)
		} else if errMCRadRecProto != nil || respMCRadRecProto.StatusCode != http.StatusOK || !strings.Contains(respMCRadRecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCRadRecProto) == 0 {
			err = fmt.Errorf("expected POST /Procedure/cert-proc-1/$mcode-radiotherapy-record with binary Proto3 Parameters to return binary Proto3 Procedure, got %d", respMCRadRecProto.StatusCode)
		} else if errMCRadSumProto != nil || respMCRadSumProto.StatusCode != http.StatusOK || !strings.Contains(respMCRadSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCRadSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$mcode-radiotherapy-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMCRadSumProto.StatusCode)
		} else if errIISSubProto != nil || respIISSubProto.StatusCode != http.StatusOK || !strings.Contains(respIISSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bIISSubProto) == 0 {
			err = fmt.Errorf("expected POST /Immunization/cert-imm-1/$iis-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respIISSubProto.StatusCode)
		} else if errIISHistProto != nil || respIISHistProto.StatusCode != http.StatusOK || !strings.Contains(respIISHistProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bIISHistProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$iis-history with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respIISHistProto.StatusCode)
		} else if errCDexSignProto != nil || respCDexSignProto.StatusCode != http.StatusOK || !strings.Contains(respCDexSignProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexSignProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/cert-bundle-w95-1/$cdex-sign with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCDexSignProto.StatusCode)
		} else if errCDexVerProto != nil || respCDexVerProto.StatusCode != http.StatusOK || !strings.Contains(respCDexVerProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexVerProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/cert-bundle-w95-1/$cdex-verify-signature with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCDexVerProto.StatusCode)
		} else if errMCGenRepProto != nil || respMCGenRepProto.StatusCode != http.StatusOK || !strings.Contains(respMCGenRepProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCGenRepProto) == 0 {
			err = fmt.Errorf("expected POST /DiagnosticReport/cert-dr-1/$mcode-genomics-report with binary Proto3 Parameters to return binary Proto3 DiagnosticReport, got %d", respMCGenRepProto.StatusCode)
		} else if errMCGenSumProto != nil || respMCGenSumProto.StatusCode != http.StatusOK || !strings.Contains(respMCGenSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCGenSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$mcode-genomics-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMCGenSumProto.StatusCode)
		} else if errNBSSubProto != nil || respNBSSubProto.StatusCode != http.StatusOK || !strings.Contains(respNBSSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNBSSubProto) == 0 {
			err = fmt.Errorf("expected POST /DiagnosticReport/cert-dr-1/$nbs-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respNBSSubProto.StatusCode)
		} else if errNBSSumProto != nil || respNBSSumProto.StatusCode != http.StatusOK || !strings.Contains(respNBSSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNBSSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$nbs-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respNBSSumProto.StatusCode)
		} else if errPCTAEOBProto != nil || respPCTAEOBProto.StatusCode != http.StatusOK || !strings.Contains(respPCTAEOBProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPCTAEOBProto) == 0 {
			err = fmt.Errorf("expected POST /ExplanationOfBenefit/cert-eob-w95-1/$pct-aeob-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPCTAEOBProto.StatusCode)
		} else if errPCTGFEProto != nil || respPCTGFEProto.StatusCode != http.StatusOK || !strings.Contains(respPCTGFEProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPCTGFEProto) == 0 {
			err = fmt.Errorf("expected POST /Task/cert-task-1/$pct-gfe-coordination with binary Proto3 Parameters to return binary Proto3 Task, got %d", respPCTGFEProto.StatusCode)
		} else if errVulICSRProto != nil || respVulICSRProto.StatusCode != http.StatusOK || !strings.Contains(respVulICSRProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulICSRProto) == 0 {
			err = fmt.Errorf("expected POST /AdverseEvent/cert-ae-w95-1/$vulcan-icsr-report with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respVulICSRProto.StatusCode)
		} else if errVulSoAProto != nil || respVulSoAProto.StatusCode != http.StatusOK || !strings.Contains(respVulSoAProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulSoAProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchSubject/cert-rsubj-w95-1/$vulcan-soa-timeline with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respVulSoAProto.StatusCode)
		} else if errECRSubProto != nil || respECRSubProto.StatusCode != http.StatusOK || !strings.Contains(respECRSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bECRSubProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/cert-bundle-w95-1/$ecr-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respECRSubProto.StatusCode)
		} else if errECRSumProto != nil || respECRSumProto.StatusCode != http.StatusOK || !strings.Contains(respECRSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bECRSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$ecr-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respECRSumProto.StatusCode)
		} else if errSDOHAssProto != nil || respSDOHAssProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHAssProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHAssProto) == 0 {
			err = fmt.Errorf("expected POST /QuestionnaireResponse/cert-qr-1/$sdoh-assess with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respSDOHAssProto.StatusCode)
		} else if errSDOHFulProto != nil || respSDOHFulProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHFulProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHFulProto) == 0 {
			err = fmt.Errorf("expected POST /Task/cert-task-1/$sdoh-fulfill with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respSDOHFulProto.StatusCode)
		} else if errVulESrcProto != nil || respVulESrcProto.StatusCode != http.StatusOK || !strings.Contains(respVulESrcProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulESrcProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchSubject/cert-rsubj-w95-1/$vulcan-esource-extract with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respVulESrcProto.StatusCode)
		} else if errVulSumProto != nil || respVulSumProto.StatusCode != http.StatusOK || !strings.Contains(respVulSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulSumProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchStudy/cert-study-w95-1/$vulcan-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respVulSumProto.StatusCode)
		} else if errELRSumProto != nil || respELRSumProto.StatusCode != http.StatusOK || !strings.Contains(respELRSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bELRSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$elr-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respELRSumProto.StatusCode)
		} else if errCCRRSubProto != nil || respCCRRSubProto.StatusCode != http.StatusOK || !strings.Contains(respCCRRSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCCRRSubProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/cert-bundle-w95-1/$cancer-registry-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCCRRSubProto.StatusCode)
		} else if errCBBClmProto != nil || respCBBClmProto.StatusCode != http.StatusOK || !strings.Contains(respCBBClmProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCBBClmProto) == 0 {
			err = fmt.Errorf("expected POST /ExplanationOfBenefit/cert-eob-w95-1/$carin-bb-claims with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCBBClmProto.StatusCode)
		} else if errRTPBCSumProto != nil || respRTPBCSumProto.StatusCode != http.StatusOK || !strings.Contains(respRTPBCSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRTPBCSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$rtpbc-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRTPBCSumProto.StatusCode)
		} else if errPTOCProto != nil || respPTOCProto.StatusCode != http.StatusOK || !strings.Contains(respPTOCProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPTOCProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/cert-comp-w95-1/$pacio-toc-bundle with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPTOCProto.StatusCode)
		} else if errADIVerProto != nil || respADIVerProto.StatusCode != http.StatusOK || !strings.Contains(respADIVerProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bADIVerProto) == 0 {
			err = fmt.Errorf("expected POST /Consent/cert-con-w95-1/$adi-verify with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respADIVerProto.StatusCode)
		} else if errSOSDoris != nil || respSOSDoris.StatusCode != http.StatusOK || !strings.Contains(string(bSOSDoris), "ARRAY_SLICE(ARRAY_SORT(ARRAY_UNION(") || !strings.Contains(string(bSOSDoris), "element_at(ARRAY_SLICE(ARRAY_SORT(ARRAY_UNION(") || !strings.Contains(string(bSOSDoris), "element_at(ARRAY_SORT(ARRAY_UNION(") || !strings.Contains(string(bSOSDoris), "ARRAY_SIZE(ARRAY_SLICE(ARRAY_SORT(ARRAY_DISTINCT(ARRAY_CONCAT(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with chained set operations + .distinct()/.sort()/.skip()/.take()/.first()/.last()/.count() pushdown, got %d: %s", respSOSDoris.StatusCode, string(bSOSDoris))
		} else if errSOSPg != nil || respSOSPg.StatusCode != http.StatusOK || !strings.Contains(string(bSOSPg), "UNION SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'family' ORDER BY sp_value ASC LIMIT 2") || !strings.Contains(string(bSOSPg), "ORDER BY sp_value ASC LIMIT 1 OFFSET 1") || !strings.Contains(string(bSOSPg), "ORDER BY sp_value DESC LIMIT 1") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with chained set operations + .distinct()/.sort()/.skip()/.take()/.first()/.last()/.count() pushdown, got %d: %s", respSOSPg.StatusCode, string(bSOSPg))
		} else {
			err = nil
		}
	}
	r.record("AN-29", suite10Name, "Zero-JSON Binary Proto3 Instance-Level CARIN RTPBC/BB (Claim/{id}/$rtpbc-submit, ClaimResponse/{id}/$rtpbc-coverage, Patient/{id}/$rtpbc-summary, ExplanationOfBenefit/{id}/$carin-bb-claims), FAST Identity (Person/{id}/$verify-identity), PACIO RT/PFE/TOC/ADI (Encounter/{id}/$pacio-timepoint, Encounter/{id}/$pacio-timepoints, Patient/{id}/$pacio-pfe-record, Patient/{id}/$pacio-pfe-summary, Composition/{id}/$pacio-toc-bundle, Consent/{id}/$adi-verify), Vital Records VRDR/BFDR (Composition/{id}/$vrdr-document, Composition/{id}/$bfdr-document), Da Vinci CDex/PCT (Task/{id}/$cdex-request, Task/{id}/$cdex-poll, Communication/{id}/$cdex-submit-attachment, Task/{id}/$cdex-questionnaire-request, Bundle/{id}/$cdex-sign, Bundle/{id}/$cdex-verify-signature, ExplanationOfBenefit/{id}/$pct-aeob-summary, Task/{id}/$pct-gfe-coordination), CodeX mCODE (Procedure/{id}/$mcode-radiotherapy-record, Patient/{id}/$mcode-radiotherapy-summary, DiagnosticReport/{id}/$mcode-genomics-report, Patient/{id}/$mcode-genomics-summary), Public Health IIS/NBS/eCR/ELR/CCRR (Immunization/{id}/$iis-submit, Patient/{id}/$iis-history, DiagnosticReport/{id}/$nbs-submit, Patient/{id}/$nbs-summary, Bundle/{id}/$ecr-submit, Patient/{id}/$ecr-summary, Patient/{id}/$elr-summary, Bundle/{id}/$cancer-registry-submit), Vulcan ICSR/SoA/eSource (AdverseEvent/{id}/$vulcan-icsr-report, ResearchSubject/{id}/$vulcan-soa-timeline, ResearchSubject/{id}/$vulcan-esource-extract, ResearchStudy/{id}/$vulcan-summary), Gravity SDOH (QuestionnaireResponse/{id}/$sdoh-assess, Task/{id}/$sdoh-fulfill) & SQL-on-FHIR v2 Chained Set Operations (.union/.combine/.intersect/.exclude + .distinct/.sort/.skip/.take/.first/.last/.join/.count) $sql Pushdown", t0, err, "Binary Proto3 Instance-Level CARIN RTPBC/BB, FAST Identity, PACIO RT/PFE/TOC/ADI, Vital Records VRDR/BFDR, Da Vinci CDex/PCT, CodeX mCODE, Public Health IIS/NBS/eCR/ELR/CCRR, Vulcan ICSR/SoA/eSource, Gravity SDOH & chained set operations + .distinct()/.sort()/.skip()/.take()/.first()/.last()/.join()/.count() $sql pushdown verified")

	// AN-30: Zero-JSON Binary Proto3 Instance-Level Public Health NHSN/SANER (MeasureReport/{id}/$nhsn-aur-submit, Patient/{id}/$nhsn-hai-summary, Measure/{id}/$nhsn-dqm-evaluate, Patient/{id}/$nhsn-ach-summary, MeasureReport/{id}/$saner-report-capacity, Location/{id}/$saner-capacity-summary), CodeX mCODE/RTTD (Patient/{id}/$mcode-trial-match, Observation/{id}/$mcode-disease-status, Patient/{id}/$mcode-trial-summary, ServiceRequest/{id}/$codex-rttd-plan, Patient/{id}/$codex-rttd-summary), FAST NDH/UDAP (OrganizationAffiliation/{id}/$fast-network-query, HealthcareService/{id}/$fast-attest, VerificationResult/{id}/$ndh-verify, Organization/{id}/$ndh-directory-summary, Organization/{id}/$udap-register, Organization/{id}/$udap-trust-summary), Gravity SDOH (ServiceRequest/{id}/$sdoh-referral, Consent/{id}/$sdoh-consent-record, Patient/{id}/$sdoh-care-bundle), Da Vinci RA/CDex/DTR/PAS/ATR/PDex (MeasureReport/{id}/$ra-evaluate-risk, Patient/{id}/$ra-coding-gap-report, Task/{id}/$cdex-submit-attachment, Questionnaire/{id}/$dtr-questionnaire-package, Claim/{id}/$pas-inquire, Patient/{id}/$burden-reduction-summary, Group/{id}/$confirm-attribution-list, Group/{id}/$atr-summary, Group/{id}/$pdex-provider-member-match, Patient/{id}/$pdex-provider-everything, Patient/{id}/$pdex-payer-exchange, Patient/{id}/$pdex-payer-summary), PACIO SPLASCH (Observation/{id}/$pacio-splasch-record, Patient/{id}/$pacio-splasch-summary), Vulcan RWD (ResearchStudy/{id}/$vulcan-rwd-cohort, Patient/{id}/$vulcan-rwd-summary), ViewDefinition/{id}/$sql & SQL-on-FHIR v2 Chained Collection Existence, Distinctness & Set-Inclusion Predicates (.exists, .empty, .isDistinct, .subsetOf, .supersetOf on .skip/.take/.tail/.sort/.distinct/.union/.combine/.intersect/.exclude) $sql Pushdown
	t0 = time.Now()
	{
		w96ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/cert-pat-1"},{"name":"subject","valueString":"Patient/cert-pat-1"},{"name":"organization","valueString":"Organization/cert-org-1"},{"name":"location","valueString":"Location/cert-loc-1"},{"name":"condition","valueCode":"363346000"},{"name":"status","valueCode":"improved"},{"name":"dialect","valueCode":"doris"}]}`)
		respW96Conv, bW96ParamsProto, errW96Conv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w96ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSAURProto, bNHSAURProto, errNHSAURProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/cert-mr-w96-1/$nhsn-aur-submit", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSHAIProto, bNHSHAIProto, errNHSHAIProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$nhsn-hai-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMCTMProto, bMCTMProto, errMCTMProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$mcode-trial-match", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMCDSProto, bMCDSProto, errMCDSProto := r.doReq(http.MethodPost, r.basePath+"/Observation/cert-obs-1/$mcode-disease-status", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMCTSProto, bMCTSProto, errMCTSProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$mcode-trial-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFNQProto, bFNQProto, errFNQProto := r.doReq(http.MethodPost, r.basePath+"/OrganizationAffiliation/cert-oa-w96-1/$fast-network-query", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFAttProto, bFAttProto, errFAttProto := r.doReq(http.MethodPost, r.basePath+"/HealthcareService/cert-hs-w96-1/$fast-attest", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSDOHRefProto, bSDOHRefProto, errSDOHRefProto := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/cert-sr-1/$sdoh-referral", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRAEvalProto, bRAEvalProto, errRAEvalProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/cert-mr-w96-1/$ra-evaluate-risk", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRAGapProto, bRAGapProto, errRAGapProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$ra-coding-gap-report", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCDexTAttProto, bCDexTAttProto, errCDexTAttProto := r.doReq(http.MethodPost, r.basePath+"/Task/cert-task-1/$cdex-submit-attachment", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSDQMProto, bNHSDQMProto, errNHSDQMProto := r.doReq(http.MethodPost, r.basePath+"/Measure/cert-meas-w96-1/$nhsn-dqm-evaluate", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSACHProto, bNHSACHProto, errNHSACHProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$nhsn-ach-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respDTRPkgProto, bDTRPkgProto, errDTRPkgProto := r.doReq(http.MethodPost, r.basePath+"/Questionnaire/phq-9/$dtr-questionnaire-package", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPASInqProto, bPASInqProto, errPASInqProto := r.doReq(http.MethodPost, r.basePath+"/Claim/cert-claim-w96-1/$pas-inquire", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respBRSumProto, bBRSumProto, errBRSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$burden-reduction-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNDHVerProto, bNDHVerProto, errNDHVerProto := r.doReq(http.MethodPost, r.basePath+"/VerificationResult/cert-vr-w96-1/$ndh-verify", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNDHSumProto, bNDHSumProto, errNDHSumProto := r.doReq(http.MethodPost, r.basePath+"/Organization/cert-org-1/$ndh-directory-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respATRCfmProto, bATRCfmProto, errATRCfmProto := r.doReq(http.MethodPost, r.basePath+"/Group/cert-grp-w93-1/$confirm-attribution-list", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respATRSumProto, bATRSumProto, errATRSumProto := r.doReq(http.MethodPost, r.basePath+"/Group/cert-grp-w93-1/$atr-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSPLRecProto, bSPLRecProto, errSPLRecProto := r.doReq(http.MethodPost, r.basePath+"/Observation/cert-obs-1/$pacio-splasch-record", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSPLSumProto, bSPLSumProto, errSPLSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pacio-splasch-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRWDCohProto, bRWDCohProto, errRWDCohProto := r.doReq(http.MethodPost, r.basePath+"/ResearchStudy/cert-study-w96-1/$vulcan-rwd-cohort", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRWDSumProto, bRWDSumProto, errRWDSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$vulcan-rwd-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSANRepProto, bSANRepProto, errSANRepProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/cert-mr-w96-1/$saner-report-capacity", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSANSumProto, bSANSumProto, errSANSumProto := r.doReq(http.MethodPost, r.basePath+"/Location/cert-loc-1/$saner-capacity-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRTTDPlnProto, bRTTDPlnProto, errRTTDPlnProto := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/cert-sr-1/$codex-rttd-plan", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRTTDSumProto, bRTTDSumProto, errRTTDSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$codex-rttd-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSDOHConProto, bSDOHConProto, errSDOHConProto := r.doReq(http.MethodPost, r.basePath+"/Consent/cert-con-w96-1/$sdoh-consent-record", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSDOHBndProto, bSDOHBndProto, errSDOHBndProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$sdoh-care-bundle", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respUDAPRegProto, bUDAPRegProto, errUDAPRegProto := r.doReq(http.MethodPost, r.basePath+"/Organization/cert-org-1/$udap-register", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respUDAPSumProto, bUDAPSumProto, errUDAPSumProto := r.doReq(http.MethodPost, r.basePath+"/Organization/cert-org-1/$udap-trust-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDexMMProto, bPDexMMProto, errPDexMMProto := r.doReq(http.MethodPost, r.basePath+"/Group/cert-grp-w93-1/$pdex-provider-member-match", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDexEvProto, bPDexEvProto, errPDexEvProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pdex-provider-everything", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDexExProto, bPDexExProto, errPDexExProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pdex-payer-exchange", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDexSumProto, bPDexSumProto, errPDexSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$pdex-payer-summary", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVDSQLProto, bVDSQLProto, errVDSQLProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/observation-vitals/$sql", "application/x-protobuf", bW96ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		predSetOpVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_chained_set_predicates_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"has_second_given","path":"name.given.skip(1).exists()"},{"name":"no_extra_given","path":"name.given.exclude(name.family).empty()"},{"name":"top2_distinct","path":"name.given.combine(name.family).take(2).isDistinct()"},{"name":"top2_subset","path":"name.given.sort().take(2).subsetOf(name.family)"},{"name":"union_superset","path":"name.given.union(name.family).supersetOf(name.given.take(1))"}]}],"where":[{"path":"name.given.skip(1).exists() and name.given.exclude(name.family).empty() and name.given.combine(name.family).take(2).isDistinct() and name.given.sort().take(2).subsetOf(name.family)"}]}`)
		respPSODoris, bPSODoris, errPSODoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", predSetOpVD, nil)
		respPSOPg, bPSOPg, errPSOPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", predSetOpVD, nil)

		if errW96Conv != nil || respW96Conv.StatusCode != http.StatusOK || len(bW96ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW96Conv.StatusCode)
		} else if errNHSAURProto != nil || respNHSAURProto.StatusCode != http.StatusOK || !strings.Contains(respNHSAURProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSAURProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/cert-mr-w96-1/$nhsn-aur-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respNHSAURProto.StatusCode)
		} else if errNHSHAIProto != nil || respNHSHAIProto.StatusCode != http.StatusOK || !strings.Contains(respNHSHAIProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSHAIProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$nhsn-hai-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respNHSHAIProto.StatusCode)
		} else if errMCTMProto != nil || respMCTMProto.StatusCode != http.StatusOK || !strings.Contains(respMCTMProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCTMProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$mcode-trial-match with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMCTMProto.StatusCode)
		} else if errMCDSProto != nil || respMCDSProto.StatusCode != http.StatusOK || !strings.Contains(respMCDSProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCDSProto) == 0 {
			err = fmt.Errorf("expected POST /Observation/cert-obs-1/$mcode-disease-status with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respMCDSProto.StatusCode)
		} else if errMCTSProto != nil || respMCTSProto.StatusCode != http.StatusOK || !strings.Contains(respMCTSProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCTSProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$mcode-trial-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMCTSProto.StatusCode)
		} else if errFNQProto != nil || respFNQProto.StatusCode != http.StatusOK || !strings.Contains(respFNQProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFNQProto) == 0 {
			err = fmt.Errorf("expected POST /OrganizationAffiliation/cert-oa-w96-1/$fast-network-query with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respFNQProto.StatusCode)
		} else if errFAttProto != nil || respFAttProto.StatusCode != http.StatusOK || !strings.Contains(respFAttProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFAttProto) == 0 {
			err = fmt.Errorf("expected POST /HealthcareService/cert-hs-w96-1/$fast-attest with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respFAttProto.StatusCode)
		} else if errSDOHRefProto != nil || respSDOHRefProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHRefProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHRefProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/cert-sr-1/$sdoh-referral with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respSDOHRefProto.StatusCode)
		} else if errRAEvalProto != nil || respRAEvalProto.StatusCode != http.StatusOK || !strings.Contains(respRAEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRAEvalProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/cert-mr-w96-1/$ra-evaluate-risk with binary Proto3 Parameters to return binary Proto3 MeasureReport, got %d", respRAEvalProto.StatusCode)
		} else if errRAGapProto != nil || respRAGapProto.StatusCode != http.StatusOK || !strings.Contains(respRAGapProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRAGapProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$ra-coding-gap-report with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRAGapProto.StatusCode)
		} else if errCDexTAttProto != nil || respCDexTAttProto.StatusCode != http.StatusOK || !strings.Contains(respCDexTAttProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexTAttProto) == 0 {
			err = fmt.Errorf("expected POST /Task/cert-task-1/$cdex-submit-attachment with binary Proto3 Parameters to return binary Proto3 Task, got %d", respCDexTAttProto.StatusCode)
		} else if errNHSDQMProto != nil || respNHSDQMProto.StatusCode != http.StatusOK || !strings.Contains(respNHSDQMProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSDQMProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/cert-meas-w96-1/$nhsn-dqm-evaluate with binary Proto3 Parameters to return binary Proto3 MeasureReport, got %d", respNHSDQMProto.StatusCode)
		} else if errNHSACHProto != nil || respNHSACHProto.StatusCode != http.StatusOK || !strings.Contains(respNHSACHProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSACHProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$nhsn-ach-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respNHSACHProto.StatusCode)
		} else if errDTRPkgProto != nil || respDTRPkgProto.StatusCode != http.StatusOK || !strings.Contains(respDTRPkgProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDTRPkgProto) == 0 {
			err = fmt.Errorf("expected POST /Questionnaire/phq-9/$dtr-questionnaire-package with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respDTRPkgProto.StatusCode)
		} else if errPASInqProto != nil || respPASInqProto.StatusCode != http.StatusOK || !strings.Contains(respPASInqProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPASInqProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/cert-claim-w96-1/$pas-inquire with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPASInqProto.StatusCode)
		} else if errBRSumProto != nil || respBRSumProto.StatusCode != http.StatusOK || !strings.Contains(respBRSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBRSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$burden-reduction-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respBRSumProto.StatusCode)
		} else if errNDHVerProto != nil || respNDHVerProto.StatusCode != http.StatusOK || !strings.Contains(respNDHVerProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNDHVerProto) == 0 {
			err = fmt.Errorf("expected POST /VerificationResult/cert-vr-w96-1/$ndh-verify with binary Proto3 Parameters to return binary Proto3 VerificationResult, got %d", respNDHVerProto.StatusCode)
		} else if errNDHSumProto != nil || respNDHSumProto.StatusCode != http.StatusOK || !strings.Contains(respNDHSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNDHSumProto) == 0 {
			err = fmt.Errorf("expected POST /Organization/cert-org-1/$ndh-directory-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respNDHSumProto.StatusCode)
		} else if errATRCfmProto != nil || respATRCfmProto.StatusCode != http.StatusOK || !strings.Contains(respATRCfmProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bATRCfmProto) == 0 {
			err = fmt.Errorf("expected POST /Group/cert-grp-w93-1/$confirm-attribution-list with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respATRCfmProto.StatusCode)
		} else if errATRSumProto != nil || respATRSumProto.StatusCode != http.StatusOK || !strings.Contains(respATRSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bATRSumProto) == 0 {
			err = fmt.Errorf("expected POST /Group/cert-grp-w93-1/$atr-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respATRSumProto.StatusCode)
		} else if errSPLRecProto != nil || respSPLRecProto.StatusCode != http.StatusOK || !strings.Contains(respSPLRecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSPLRecProto) == 0 {
			err = fmt.Errorf("expected POST /Observation/cert-obs-1/$pacio-splasch-record with binary Proto3 Parameters to return binary Proto3 DiagnosticReport, got %d", respSPLRecProto.StatusCode)
		} else if errSPLSumProto != nil || respSPLSumProto.StatusCode != http.StatusOK || !strings.Contains(respSPLSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSPLSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pacio-splasch-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSPLSumProto.StatusCode)
		} else if errRWDCohProto != nil || respRWDCohProto.StatusCode != http.StatusOK || !strings.Contains(respRWDCohProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRWDCohProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchStudy/cert-study-w96-1/$vulcan-rwd-cohort with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respRWDCohProto.StatusCode)
		} else if errRWDSumProto != nil || respRWDSumProto.StatusCode != http.StatusOK || !strings.Contains(respRWDSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRWDSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$vulcan-rwd-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRWDSumProto.StatusCode)
		} else if errSANRepProto != nil || respSANRepProto.StatusCode != http.StatusOK || !strings.Contains(respSANRepProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSANRepProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/cert-mr-w96-1/$saner-report-capacity with binary Proto3 Parameters to return binary Proto3 MeasureReport, got %d", respSANRepProto.StatusCode)
		} else if errSANSumProto != nil || respSANSumProto.StatusCode != http.StatusOK || !strings.Contains(respSANSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSANSumProto) == 0 {
			err = fmt.Errorf("expected POST /Location/cert-loc-1/$saner-capacity-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSANSumProto.StatusCode)
		} else if errRTTDPlnProto != nil || respRTTDPlnProto.StatusCode != http.StatusOK || !strings.Contains(respRTTDPlnProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRTTDPlnProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/cert-sr-1/$codex-rttd-plan with binary Proto3 Parameters to return binary Proto3 ServiceRequest, got %d", respRTTDPlnProto.StatusCode)
		} else if errRTTDSumProto != nil || respRTTDSumProto.StatusCode != http.StatusOK || !strings.Contains(respRTTDSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRTTDSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$codex-rttd-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRTTDSumProto.StatusCode)
		} else if errSDOHConProto != nil || respSDOHConProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHConProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHConProto) == 0 {
			err = fmt.Errorf("expected POST /Consent/cert-con-w96-1/$sdoh-consent-record with binary Proto3 Parameters to return binary Proto3 Consent, got %d", respSDOHConProto.StatusCode)
		} else if errSDOHBndProto != nil || respSDOHBndProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHBndProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHBndProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$sdoh-care-bundle with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSDOHBndProto.StatusCode)
		} else if errUDAPRegProto != nil || respUDAPRegProto.StatusCode != http.StatusOK || !strings.Contains(respUDAPRegProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bUDAPRegProto) == 0 {
			err = fmt.Errorf("expected POST /Organization/cert-org-1/$udap-register with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respUDAPRegProto.StatusCode)
		} else if errUDAPSumProto != nil || respUDAPSumProto.StatusCode != http.StatusOK || !strings.Contains(respUDAPSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bUDAPSumProto) == 0 {
			err = fmt.Errorf("expected POST /Organization/cert-org-1/$udap-trust-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respUDAPSumProto.StatusCode)
		} else if errPDexMMProto != nil || respPDexMMProto.StatusCode != http.StatusOK || !strings.Contains(respPDexMMProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexMMProto) == 0 {
			err = fmt.Errorf("expected POST /Group/cert-grp-w93-1/$pdex-provider-member-match with binary Proto3 Parameters to return binary Proto3 Group, got %d", respPDexMMProto.StatusCode)
		} else if errPDexEvProto != nil || respPDexEvProto.StatusCode != http.StatusOK || !strings.Contains(respPDexEvProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexEvProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pdex-provider-everything with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPDexEvProto.StatusCode)
		} else if errPDexExProto != nil || respPDexExProto.StatusCode != http.StatusOK || !strings.Contains(respPDexExProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexExProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pdex-payer-exchange with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPDexExProto.StatusCode)
		} else if errPDexSumProto != nil || respPDexSumProto.StatusCode != http.StatusOK || !strings.Contains(respPDexSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$pdex-payer-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPDexSumProto.StatusCode)
		} else if errVDSQLProto != nil || respVDSQLProto.StatusCode != http.StatusOK || !strings.Contains(respVDSQLProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVDSQLProto) == 0 {
			err = fmt.Errorf("expected POST /ViewDefinition/observation-vitals/$sql with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respVDSQLProto.StatusCode)
		} else if errPSODoris != nil || respPSODoris.StatusCode != http.StatusOK || !strings.Contains(string(bPSODoris), "ARRAY_SIZE(ARRAY_SLICE(") || !strings.Contains(string(bPSODoris), "ARRAY_SIZE(ARRAY_EXCEPT(") || !strings.Contains(string(bPSODoris), "ARRAY_SIZE(ARRAY_DISTINCT(ARRAY_SLICE(ARRAY_CONCAT(") || !strings.Contains(string(bPSODoris), "ARRAY_EXCEPT(ARRAY_SLICE(ARRAY_SORT(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with chained collection existence/distinctness/subset predicates pushdown, got %d: %s", respPSODoris.StatusCode, string(bPSODoris))
		} else if errPSOPg != nil || respPSOPg.StatusCode != http.StatusOK || !strings.Contains(string(bPSOPg), "OFFSET 1)") || !strings.Contains(string(bPSOPg), "NOT (EXISTS (SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'given' EXCEPT") || !strings.Contains(string(bPSOPg), "SELECT COUNT(DISTINCT sub.sp_value) FROM (SELECT s.sp_value FROM spidx_string s") || !strings.Contains(string(bPSOPg), "NOT EXISTS (SELECT sub.sp_value FROM (SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'given' ORDER BY sp_value ASC LIMIT 2) sub EXCEPT") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with chained collection existence/distinctness/subset predicates pushdown, got %d: %s", respPSOPg.StatusCode, string(bPSOPg))
		} else {
			err = nil
		}
	}
	r.record("AN-30", suite10Name, "Zero-JSON Binary Proto3 Instance-Level Public Health NHSN/SANER (MeasureReport/{id}/$nhsn-aur-submit, Patient/{id}/$nhsn-hai-summary, Measure/{id}/$nhsn-dqm-evaluate, Patient/{id}/$nhsn-ach-summary, MeasureReport/{id}/$saner-report-capacity, Location/{id}/$saner-capacity-summary), CodeX mCODE/RTTD (Patient/{id}/$mcode-trial-match, Observation/{id}/$mcode-disease-status, Patient/{id}/$mcode-trial-summary, ServiceRequest/{id}/$codex-rttd-plan, Patient/{id}/$codex-rttd-summary), FAST NDH/UDAP (OrganizationAffiliation/{id}/$fast-network-query, HealthcareService/{id}/$fast-attest, VerificationResult/{id}/$ndh-verify, Organization/{id}/$ndh-directory-summary, Organization/{id}/$udap-register, Organization/{id}/$udap-trust-summary), Gravity SDOH (ServiceRequest/{id}/$sdoh-referral, Consent/{id}/$sdoh-consent-record, Patient/{id}/$sdoh-care-bundle), Da Vinci RA/CDex/DTR/PAS/ATR/PDex (MeasureReport/{id}/$ra-evaluate-risk, Patient/{id}/$ra-coding-gap-report, Task/{id}/$cdex-submit-attachment, Questionnaire/{id}/$dtr-questionnaire-package, Claim/{id}/$pas-inquire, Patient/{id}/$burden-reduction-summary, Group/{id}/$confirm-attribution-list, Group/{id}/$atr-summary, Group/{id}/$pdex-provider-member-match, Patient/{id}/$pdex-provider-everything, Patient/{id}/$pdex-payer-exchange, Patient/{id}/$pdex-payer-summary), PACIO SPLASCH (Observation/{id}/$pacio-splasch-record, Patient/{id}/$pacio-splasch-summary), Vulcan RWD (ResearchStudy/{id}/$vulcan-rwd-cohort, Patient/{id}/$vulcan-rwd-summary), ViewDefinition/{id}/$sql & SQL-on-FHIR v2 Chained Collection Predicates (.exists, .empty, .isDistinct, .subsetOf, .supersetOf) $sql Pushdown", t0, err, "Binary Proto3 Instance-Level NHSN/SANER, CodeX mCODE/RTTD, FAST NDH/UDAP, Gravity SDOH, Da Vinci RA/CDex/DTR/PAS/ATR/PDex, PACIO SPLASCH, Vulcan RWD, ViewDefinition/{id}/$sql & chained collection existence/distinctness/subset predicates $sql pushdown verified")
}
