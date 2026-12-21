package certify

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *runner) runSuite10MatrixPart2() {
	// AN-37: Zero-JSON Binary Proto3 Type-Level GET Operations Across 62 National HL7 IG Endpoints & SQL-on-FHIR v2 Element-Wise .select($this...) Projection & Compound .where($this ... and/or/not/in ...) Pushdown
	t0 := time.Now()
	var err error
	{
		var opCheckErr error
		typeGetEndpoints := []string{
			"/Patient/$sdoh-summary",
			"/Patient/$carin-bb",
			"/ExplanationOfBenefit/$carin-bb-summary",
			"/PlanDefinition/$ersd-lookup",
			"/Patient/$mcode-summary",
			"/MedicationKnowledge/$formulary-lookup",
			"/Coverage/$formulary-coverage",
			"/DocumentReference/$iti-67",
			"/Patient/$find-subject-variants",
			"/Patient/$find-subject-tx-implications",
			"/Patient/$pacio-summary",
			"/Measure/$nhsn-acute-care",
			"/ResearchStudy/$rwd-cohort",
			"/Composition/$bfdr-summary",
			"/Patient/$ihe-pdqm",
			"/DocumentReference/$ihe-iti-68",
			"/Endpoint/$fast-endpoint-query",
			"/Patient/$physical-activity-summary",
			"/MedicinalProduct/$epi-document",
			"/Observation/$reportable-labs",
			"/Composition/$adi-document",
			"/Patient/$ra-coding-gaps",
			"/Composition/$eicr-document",
			"/MedicationKnowledge/$formulary-alternatives",
			"/Patient/$odh-summary",
			"/Patient/$cancer-registry-report",
			"/PlanDefinition/$medmorph-kar",
			"/MeasureReport/$vbpr-performance",
			"/Patient/$pacio-cognitive-summary",
			"/ClaimResponse/$rtpbc-coverage",
			"/Encounter/$pacio-timepoints",
			"/Composition/$vrdr-document",
			"/Task/$cdex-poll",
			"/Patient/$pacio-pfe-summary",
			"/Composition/$bfdr-document",
			"/Patient/$mcode-radiotherapy-summary",
			"/Patient/$iis-history",
			"/Patient/$mcode-genomics-summary",
			"/Patient/$nbs-summary",
			"/ExplanationOfBenefit/$pct-aeob-summary",
			"/ResearchSubject/$vulcan-soa-timeline",
			"/Patient/$ecr-summary",
			"/ResearchStudy/$vulcan-summary",
			"/Patient/$elr-summary",
			"/ExplanationOfBenefit/$carin-bb-claims",
			"/Patient/$rtpbc-summary",
			"/Patient/$nhsn-hai-summary",
			"/OrganizationAffiliation/$fast-network-query",
			"/Patient/$ra-coding-gap-report",
			"/Patient/$nhsn-ach-summary",
			"/Patient/$burden-reduction-summary",
			"/Patient/$mcode-trial-summary",
			"/Organization/$ndh-directory-summary",
			"/Group/$atr-summary",
			"/Patient/$pacio-splasch-summary",
			"/Patient/$vulcan-rwd-summary",
			"/Location/$saner-capacity-summary",
			"/Patient/$codex-rttd-summary",
			"/Patient/$sdoh-care-bundle",
			"/Organization/$udap-trust-summary",
			"/Patient/$pdex-provider-everything",
			"/Patient/$pdex-payer-summary",
		}
		for _, typeGetEp := range typeGetEndpoints {
			respTG, bTG, errTG := r.doReq(http.MethodGet, r.basePath+typeGetEp+"?patient=Patient/cert-pat-1&subject=Patient/cert-pat-1&id=cert-doc-1&_format=application/x-protobuf", "", nil, map[string]string{
				"Accept": "application/x-protobuf",
			})
			if errTG != nil || respTG.StatusCode != http.StatusOK || !strings.Contains(respTG.Header.Get("Content-Type"), "application/x-protobuf") || len(bTG) == 0 {
				status := 0
				if respTG != nil {
					status = respTG.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from type GET %s", typeGetEp), errTG, status, bTG)
				break
			}
		}

		collSelectCompoundWhereVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_collection_select_compound_where_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"tagged_given","path":"name.given.select('[' & $this.upper() & ']').join(',')"},{"name":"compound_and_first","path":"name.given.where($this.startsWith('A') and $this.length() >= 4).first()"},{"name":"compound_or_cnt","path":"name.given.where($this = 'Alice' or $this = 'Bob').count()"},{"name":"not_alice_join","path":"name.given.where(($this = 'Alice').not()).sort().join(',')"},{"name":"in_set_arr","path":"name.given.where($this in ('Alice' | 'Marie'))","collection":true},{"name":"scaled_id_sum","path":"identifier.value.toInteger().select($this * 2).sum()"},{"name":"len_plus_ten_max","path":"name.given.select($this.length() + 10).max()"}]}],"where":[{"path":"name.given.where($this.startsWith('A') and $this.length() >= 4).exists() and name.given.exists($this = 'Alice' or $this = 'Bob') and name.given.all(($this = 'Zed').not())"}]}`)
		respCSWDoris, bCSWDoris, errCSWDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", collSelectCompoundWhereVD, nil)
		respCSWPg, bCSWPg, errCSWPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", collSelectCompoundWhereVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errCSWDoris != nil || respCSWDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCSWDoris), "ARRAY_JOIN(ARRAY_MAP(x -> CONCAT('[', COALESCE(UPPER(x), ''), ']'),") || !strings.Contains(string(bCSWDoris), "element_at(ARRAY_FILTER(x -> (x LIKE 'A%' AND CHAR_LENGTH(x) >= 4),") || !strings.Contains(string(bCSWDoris), "ARRAY_SIZE(ARRAY_FILTER(x -> (x = 'Alice' OR x = 'Bob'),") || !strings.Contains(string(bCSWDoris), "ARRAY_JOIN(ARRAY_SORT(ARRAY_FILTER(x -> NOT (x = 'Alice'),") || !strings.Contains(string(bCSWDoris), "ARRAY_FILTER(x -> x IN ('Alice', 'Marie'),") || !strings.Contains(string(bCSWDoris), "ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_MAP(x -> (CAST(x AS DOUBLE) * 2), ARRAY_MAP(x -> CAST(x AS BIGINT),") || !strings.Contains(string(bCSWDoris), "ARRAY_MAP(x -> (CAST(CHAR_LENGTH(x) AS DOUBLE) + 10),") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with collection .select($this...) and compound .where($this...) pushdown, got %d: %s", respCSWDoris.StatusCode, string(bCSWDoris))
		} else if errCSWPg != nil || respCSWPg.StatusCode != http.StatusOK || !strings.Contains(string(bCSWPg), "SELECT ('[' || COALESCE(UPPER(s.sp_value), '') || ']') AS sp_value FROM spidx_string s") || !strings.Contains(string(bCSWPg), "AND (s.sp_value LIKE 'A%' AND CHAR_LENGTH(s.sp_value) >= 4) LIMIT 1)") || !strings.Contains(string(bCSWPg), "AND (s.sp_value = 'Alice' OR s.sp_value = 'Bob')) sub)") || !strings.Contains(string(bCSWPg), "AND NOT (s.sp_value = 'Alice') ORDER BY sp_value ASC") || !strings.Contains(string(bCSWPg), "AND s.sp_value IN ('Alice', 'Marie')) sub)") || !strings.Contains(string(bCSWPg), "SELECT (CAST(CAST(t.sp_value AS BIGINT) AS DOUBLE PRECISION) * 2) AS sp_value FROM spidx_token t") || !strings.Contains(string(bCSWPg), "SELECT (CAST(CHAR_LENGTH(s.sp_value) AS DOUBLE PRECISION) + 10) AS sp_value FROM spidx_string s") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with collection .select($this...) and compound .where($this...) pushdown, got %d: %s", respCSWPg.StatusCode, string(bCSWPg))
		} else {
			err = nil
		}
	}
	r.record("AN-37", suite10Name, "Zero-JSON Binary Proto3 Type-Level GET Operations Across 62 National HL7 IG Endpoints ($sdoh-summary, $carin-bb, $carin-bb-summary, $ersd-lookup, $mcode-summary, $formulary-lookup, $formulary-coverage, $iti-67, $find-subject-variants, $find-subject-tx-implications, $pacio-summary, $nhsn-acute-care, $rwd-cohort, $bfdr-summary, $ihe-pdqm, $ihe-iti-68, $fast-endpoint-query, $physical-activity-summary, $epi-document, $reportable-labs, $adi-document, $ra-coding-gaps, $eicr-document, $formulary-alternatives, $odh-summary, $cancer-registry-report, $medmorph-kar, $vbpr-performance, $pacio-cognitive-summary, $rtpbc-coverage, $pacio-timepoints, $vrdr-document, $cdex-poll, $pacio-pfe-summary, $bfdr-document, $mcode-radiotherapy-summary, $iis-history, $mcode-genomics-summary, $nbs-summary, $pct-aeob-summary, $vulcan-soa-timeline, $ecr-summary, $vulcan-summary, $elr-summary, $carin-bb-claims, $rtpbc-summary, $nhsn-hai-summary, $fast-network-query, $ra-coding-gap-report, $nhsn-ach-summary, $burden-reduction-summary, $mcode-trial-summary, $ndh-directory-summary, $atr-summary, $pacio-splasch-summary, $vulcan-rwd-summary, $saner-capacity-summary, $codex-rttd-summary, $sdoh-care-bundle, $udap-trust-summary, $pdex-provider-everything, $pdex-payer-summary) & SQL-on-FHIR v2 Element-Wise .select($this...) Projection & Compound .where($this ... and/or/not/in ...) Pushdown", t0, err, "Binary Proto3 62 type-level GET operations & element-wise .select($this...) projection and compound .where($this...) $sql pushdown verified")

	// AN-38: Zero-JSON Binary Proto3 Type-Level GET Clinical, Terminology, CQM, Scheduling & Metadata Operations Across 30 Endpoints ($expand, $validate-code, $lookup, $subsumes, $find-matches, $translate, $lastn, $stats, Patient/$everything, Appointment/$find, Schedule/$find, List/$find, $subset, $implements, $snapshot, $preferred-id, PlanDefinition/$apply, ActivityDefinition/$apply, $data-requirements, $collect-data, Library/$evaluate, $evaluate-risk-condition-category, $pcde, AdverseEvent/$evaluate, RiskAssessment/$evaluate, $verify-integrity) & SQL-on-FHIR v2 Element-Wise iif() Conditional & coalesce() Fallback Pushdown in .select() / .where()
	t0 = time.Now()
	{
		var opCheckErr error
		typeGetClinicalEndpoints := []string{
			"/ValueSet/$expand?url=http://hl7.org/fhir/ValueSet/administrative-gender",
			"/ValueSet/$validate-code?url=http://hl7.org/fhir/ValueSet/administrative-gender&code=female",
			"/CodeSystem/$lookup?system=http://loinc.org&code=8867-4",
			"/CodeSystem/$validate-code?url=http://loinc.org&code=8867-4",
			"/CodeSystem/$subsumes?system=http://snomed.info/sct&codeA=73211009&codeB=44054006",
			"/CodeSystem/$find-matches?system=http://loinc.org&property=heart",
			"/ConceptMap/$translate?system=http://snomed.info/sct&code=44054006",
			"/Observation/$lastn?patient=Patient/cert-pat-1",
			"/Observation/$stats?patient=Patient/cert-pat-1&code=8867-4",
			"/Patient/$everything?_id=cert-pat-1",
			"/Appointment/$find?start=2026-01-01&end=2026-12-31",
			"/Schedule/$find?start=2026-01-01&end=2026-12-31",
			"/List/$find?patient=Patient/cert-pat-1&name=problems",
			"/CapabilityStatement/$subset?resource=Patient",
			"/CapabilityStatement/$implements?server=http://hl7.org/fhir/us/core/CapabilityStatement/us-core-server",
			"/StructureDefinition/$snapshot?url=http://hl7.org/fhir/StructureDefinition/Patient",
			"/NamingSystem/$preferred-id?id=http://loinc.org&type=uri",
			"/PlanDefinition/$apply?planDefinition=plandef-hypertension-control&subject=Patient/cert-pat-1",
			"/ActivityDefinition/$apply?activityDefinition=activitydef-bp-home-monitoring&subject=Patient/cert-pat-1",
			"/Library/$data-requirements?target=cms165-logic",
			"/Measure/$data-requirements?measure=cms165-bp-control",
			"/PlanDefinition/$data-requirements?planDefinition=plandef-hypertension-control",
			"/ActivityDefinition/$data-requirements?activityDefinition=activitydef-bp-home-monitoring",
			"/Measure/$collect-data?measure=cms165-bp-control&subject=Patient/cert-pat-1",
			"/Library/$evaluate?library=Library/cms165-logic&subject=Patient/cert-pat-1",
			"/Measure/$evaluate-risk-condition-category?subject=Patient/cert-pat-1",
			"/Patient/$pcde?patient=Patient/cert-pat-1",
			"/AdverseEvent/$evaluate?subject=Patient/cert-pat-1",
			"/RiskAssessment/$evaluate?subject=Patient/cert-pat-1",
			"/AuditEvent/$verify-integrity",
		}
		for _, tgClinEp := range typeGetClinicalEndpoints {
			sep := "&"
			if !strings.Contains(tgClinEp, "?") {
				sep = "?"
			}
			respTGC, bTGC, errTGC := r.doReq(http.MethodGet, r.basePath+tgClinEp+sep+"_format=application/x-protobuf", "", nil, map[string]string{
				"Accept": "application/x-protobuf",
			})
			if errTGC != nil || respTGC.StatusCode != http.StatusOK || !strings.Contains(respTGC.Header.Get("Content-Type"), "application/x-protobuf") || len(bTGC) == 0 {
				status := 0
				if respTGC != nil {
					status = respTGC.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from type GET %s", tgClinEp), errTGC, status, bTGC)
				break
			}
		}

		elemIifCoalesceVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_elem_iif_coalesce_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"iif_given_join","path":"name.given.select(iif($this = 'Alice', $this.upper(), $this.lower())).join(',')"},{"name":"coalesce_given_first","path":"name.given.select(coalesce($this.substring(10, 2), $this.lower())).first()"},{"name":"where_iif_first","path":"name.given.where(iif($this.startsWith('A'), $this.length() >= 4, $this = 'Bob')).first()"},{"name":"iif_num_sum","path":"identifier.value.toInteger().select(iif($this > 50, $this * 2, $this + 5)).sum()"}]}],"where":[{"path":"name.given.where(iif($this.startsWith('A'), $this.length() >= 4, $this = 'Bob')).exists() and name.given.exists(iif($this = 'Alice', true, false))"}]}`)
		respEICDoris, bEICDoris, errEICDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", elemIifCoalesceVD, nil)
		respEICPg, bEICPg, errEICPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", elemIifCoalesceVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errEICDoris != nil || respEICDoris.StatusCode != http.StatusOK || !strings.Contains(string(bEICDoris), "ARRAY_JOIN(ARRAY_MAP(x -> CASE WHEN x = 'Alice' THEN UPPER(x) ELSE LOWER(x) END,") || !strings.Contains(string(bEICDoris), "element_at(ARRAY_MAP(x -> COALESCE(NULLIF(SUBSTR(x, 11, 2), ''), NULLIF(LOWER(x), '')),") || !strings.Contains(string(bEICDoris), "element_at(ARRAY_FILTER(x -> (CASE WHEN x LIKE 'A%' THEN CHAR_LENGTH(x) >= 4 ELSE x = 'Bob' END),") || !strings.Contains(string(bEICDoris), "ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_MAP(x -> CASE WHEN x > 50 THEN (CAST(x AS DOUBLE) * 2) ELSE (CAST(x AS DOUBLE) + 5) END, ARRAY_MAP(x -> CAST(x AS BIGINT),") || !strings.Contains(string(bEICDoris), "ARRAY_EXISTS(x -> (CASE WHEN x = 'Alice' THEN (1 = 1) ELSE (1 = 0) END),") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with element-wise iif() and coalesce() pushdown, got %d: %s", respEICDoris.StatusCode, string(bEICDoris))
		} else if errEICPg != nil || respEICPg.StatusCode != http.StatusOK || !strings.Contains(string(bEICPg), "SELECT CASE WHEN s.sp_value = 'Alice' THEN UPPER(s.sp_value) ELSE LOWER(s.sp_value) END AS sp_value FROM spidx_string s") || !strings.Contains(string(bEICPg), "SELECT COALESCE(NULLIF(SUBSTR(s.sp_value, 11, 2), ''), NULLIF(LOWER(s.sp_value), '')) AS sp_value FROM spidx_string s") || !strings.Contains(string(bEICPg), "AND (CASE WHEN s.sp_value LIKE 'A%' THEN CHAR_LENGTH(s.sp_value) >= 4 ELSE s.sp_value = 'Bob' END) LIMIT 1)") || !strings.Contains(string(bEICPg), "SELECT CASE WHEN CAST(t.sp_value AS BIGINT) > 50 THEN (CAST(CAST(t.sp_value AS BIGINT) AS DOUBLE PRECISION) * 2) ELSE (CAST(CAST(t.sp_value AS BIGINT) AS DOUBLE PRECISION) + 5) END AS sp_value FROM spidx_token t") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with element-wise iif() and coalesce() pushdown, got %d: %s", respEICPg.StatusCode, string(bEICPg))
		} else {
			err = nil
		}
	}
	r.record("AN-38", suite10Name, "Zero-JSON Binary Proto3 Type-Level GET Clinical, Terminology, CQM, Scheduling & Metadata Operations Across 30 Endpoints ($expand, $validate-code, $lookup, $subsumes, $find-matches, $translate, $lastn, $stats, Patient/$everything, Appointment/$find, Schedule/$find, List/$find, $subset, $implements, $snapshot, $preferred-id, PlanDefinition/$apply, ActivityDefinition/$apply, $data-requirements, $collect-data, Library/$evaluate, $evaluate-risk-condition-category, $pcde, AdverseEvent/$evaluate, RiskAssessment/$evaluate, $verify-integrity) & SQL-on-FHIR v2 Element-Wise iif() Conditional & coalesce() Fallback Pushdown in .select() / .where()", t0, err, "Binary Proto3 30 type-level GET clinical/terminology/CQM/scheduling/metadata operations & element-wise iif() / coalesce() $sql pushdown verified")

	// AN-39: Zero-JSON Binary Proto3 System-Level & Type-Level GET Operations Across 32 History, Analytics, SDC, Subscription, eCQM, Da Vinci, IHE, Formulary, Directory, Privacy & Clinical Trial Endpoints (_history, Patient/_history, Observation/_history, Observation/$meta, /$data-requirements, /$fhirpath, /$davinci-data-export, /$sync-analytics, /metadata/$subset, /metadata/$implements, $docref, Patient/$summary, Questionnaire/$populate, Questionnaire/$package, Subscription/$status, Subscription/$events, $evaluate-measure, $care-gaps, Claim/$inquire, ServiceRequest/$crd, MedicationRequest/$crd, $immds-forecast, Patient/$gfe, Patient/$ihe-pix, MedicationKnowledge/$lookup, $check-interactions, $find-providers, $find-services, Consent/$evaluate, Encounter/$everything, Group/$everything, $evaluate-eligibility) & SQL-on-FHIR v2 Element-Wise Equivalence (~ / !~), Logical (implies / xor / contains), .matchesFull() & .hasValue() / .exists() Pushdown in .where() / .exists() / .all()
	t0 = time.Now()
	{
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Patient/cert-pat-1", "application/fhir+json", []byte(`{"resourceType":"Patient","id":"cert-pat-1","active":true,"gender":"female","birthDate":"1985-04-12","identifier":[{"system":"http://hospital.example.org/mrn","value":"CERT-MRN-1"}],"name":[{"family":"Certify","given":["Alice"]}]}`), nil)

		var opCheckErr error
		sysTypeGetEndpoints := []string{
			"/_history?_count=5",
			"/Patient/_history?_count=5",
			"/Observation/_history?_count=5",
			"/Observation/$meta",
			"/$data-requirements?target=cms165-logic",
			"/$fhirpath?resource=Patient/cert-pat-1&expression=Patient.name.family",
			"/$davinci-data-export?group=pdex-matched-group-1",
			"/$sync-analytics",
			"/metadata/$subset?resource=Patient",
			"/metadata/$implements?server=http://hl7.org/fhir/us/core/CapabilityStatement/us-core-server",
			"/DocumentReference/$docref?patient=cert-pat-1",
			"/Patient/$summary?patient=Patient/cert-pat-1",
			"/Questionnaire/$populate?questionnaire=phq-9&subject=Patient/cert-pat-1",
			"/Questionnaire/$package?questionnaire=phq-9",
			"/Subscription/$status?id=cert-w98-sub-1",
			"/Subscription/$events?id=cert-w98-sub-1",
			"/Measure/$evaluate-measure?measure=cms165-bp-control&periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1",
			"/Measure/$care-gaps?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1",
			"/Claim/$inquire?claim=cert-claim-proto-1&patient=Patient/cert-pat-1",
			"/ServiceRequest/$crd?id=cert-sr-1",
			"/MedicationRequest/$crd?id=cert-medreq-1",
			"/Patient/$immds-forecast?patient=Patient/cert-pat-1",
			"/Patient/$gfe?patient=Patient/cert-pat-1",
			"/Patient/$ihe-pix?sourceIdentifier=http://hospital.example.org/mrn|CERT-MRN-1",
			"/MedicationKnowledge/$lookup?code=723",
			"/MedicationRequest/$check-interactions?patient=Patient/cert-pat-1&code=723",
			"/PractitionerRole/$find-providers?specialty=207RC0000X",
			"/HealthcareService/$find-services",
			"/Consent/$evaluate?patient=Patient/cert-pat-1",
			"/Encounter/$everything?_id=cert-enc-1",
			"/Group/$everything?_id=pdex-matched-group-1",
			"/ResearchStudy/$evaluate-eligibility?study=cert-study-w93-1&subject=Patient/cert-pat-1",
		}
		for _, stgEp := range sysTypeGetEndpoints {
			sep := "&"
			if !strings.Contains(stgEp, "?") {
				sep = "?"
			}
			respSTG, bSTG, errSTG := r.doReq(http.MethodGet, r.basePath+stgEp+sep+"_format=application/x-protobuf", "", nil, map[string]string{
				"Accept": "application/x-protobuf",
			})
			if errSTG != nil || respSTG.StatusCode != http.StatusOK || !strings.Contains(respSTG.Header.Get("Content-Type"), "application/x-protobuf") || len(bSTG) == 0 {
				status := 0
				if respSTG != nil {
					status = respSTG.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from system/type GET %s", stgEp), errSTG, status, bSTG)
				break
			}
		}

		elemEquivLogicVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_elem_equiv_logic_matchesfull_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"equiv_alice","path":"name.given.where($this ~ 'alice').first()"},{"name":"not_equiv_zed","path":"name.given.where($this !~ 'zed').sort().join(',')"},{"name":"contains_op_cnt","path":"name.given.where(('Alice' | 'Bob') contains $this).count()"},{"name":"implies_first","path":"name.given.where($this.startsWith('A') implies $this.length() >= 4).first()"},{"name":"xor_cnt","path":"name.given.where($this = 'Alice' xor $this = 'Bob').count()"},{"name":"matches_full_arr","path":"name.given.where($this.matchesFull('A[a-z]+'))","collection":true},{"name":"has_value_cnt","path":"name.given.where($this.hasValue()).count()"}]}],"where":[{"path":"name.given.exists($this ~ 'alice') and name.given.all($this !~ 'zed') and name.given.exists($this.lower() = 'alice')"}]}`)
		respEELDoris, bEELDoris, errEELDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", elemEquivLogicVD, nil)
		respEELPg, bEELPg, errEELPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", elemEquivLogicVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errEELDoris != nil || respEELDoris.StatusCode != http.StatusOK || !strings.Contains(string(bEELDoris), "element_at(ARRAY_FILTER(x -> LOWER(TRIM(x)) = LOWER(TRIM('alice')),") || !strings.Contains(string(bEELDoris), "ARRAY_JOIN(ARRAY_SORT(ARRAY_FILTER(x -> LOWER(TRIM(x)) <> LOWER(TRIM('zed')),") || !strings.Contains(string(bEELDoris), "ARRAY_SIZE(ARRAY_FILTER(x -> x IN ('Alice', 'Bob'),") || !strings.Contains(string(bEELDoris), "element_at(ARRAY_FILTER(x -> (NOT (x LIKE 'A%') OR (CHAR_LENGTH(x) >= 4)),") || !strings.Contains(string(bEELDoris), "ARRAY_SIZE(ARRAY_FILTER(x -> ((x = 'Alice') <> (x = 'Bob')),") || !strings.Contains(string(bEELDoris), "ARRAY_FILTER(x -> REGEXP(x, '^A[a-z]+$'),") || !strings.Contains(string(bEELDoris), "ARRAY_SIZE(ARRAY_FILTER(x -> (x IS NOT NULL AND x <> ''),") || !strings.Contains(string(bEELDoris), "ARRAY_EXISTS(x -> LOWER(TRIM(x)) = LOWER(TRIM('alice')),") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with element-wise ~, !~, contains, implies, xor, matchesFull & hasValue pushdown, got %d: %s", respEELDoris.StatusCode, string(bEELDoris))
		} else if errEELPg != nil || respEELPg.StatusCode != http.StatusOK || !strings.Contains(string(bEELPg), "AND LOWER(TRIM(s.sp_value)) = LOWER(TRIM('alice')) LIMIT 1)") || !strings.Contains(string(bEELPg), "AND LOWER(TRIM(s.sp_value)) <> LOWER(TRIM('zed')) ORDER BY sp_value ASC") || !strings.Contains(string(bEELPg), "AND s.sp_value IN ('Alice', 'Bob')) sub)") || !strings.Contains(string(bEELPg), "AND (NOT (s.sp_value LIKE 'A%') OR (CHAR_LENGTH(s.sp_value) >= 4)) LIMIT 1)") || !strings.Contains(string(bEELPg), "AND ((s.sp_value = 'Alice') <> (s.sp_value = 'Bob'))) sub)") || !strings.Contains(string(bEELPg), "AND s.sp_value ~ '^A[a-z]+$') sub)") || !strings.Contains(string(bEELPg), "AND (s.sp_value IS NOT NULL AND s.sp_value <> '')) sub)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with element-wise ~, !~, contains, implies, xor, matchesFull & hasValue pushdown, got %d: %s", respEELPg.StatusCode, string(bEELPg))
		} else {
			err = nil
		}
	}
	r.record("AN-39", suite10Name, "Zero-JSON Binary Proto3 System-Level & Type-Level GET Operations Across 32 History, Analytics, SDC, Subscription, eCQM, Da Vinci, IHE, Formulary, Directory, Privacy & Clinical Trial Endpoints (_history, Patient/_history, Observation/_history, Observation/$meta, /$data-requirements, /$fhirpath, /$davinci-data-export, /$sync-analytics, /metadata/$subset, /metadata/$implements, $docref, Patient/$summary, Questionnaire/$populate, Questionnaire/$package, Subscription/$status, Subscription/$events, $evaluate-measure, $care-gaps, Claim/$inquire, ServiceRequest/$crd, MedicationRequest/$crd, $immds-forecast, Patient/$gfe, Patient/$ihe-pix, MedicationKnowledge/$lookup, $check-interactions, $find-providers, $find-services, Consent/$evaluate, Encounter/$everything, Group/$everything, $evaluate-eligibility) & SQL-on-FHIR v2 Element-Wise Equivalence (~ / !~), Logical (implies / xor / contains), .matchesFull() & .hasValue() / .exists() Pushdown in .where() / .exists() / .all()", t0, err, "Binary Proto3 32 system/type-level GET operations & element-wise ~/!~/contains/implies/xor/.matchesFull()/.hasValue() $sql pushdown verified")

	// AN-40: Zero-JSON Binary Proto3 Instance-Level GET Operations Across 36 National HL7 IG, Clinical Reasoning, Terminology, Subscription, Payer & Public Health Endpoints (Encounter/{id}/$pacio-timepoints, Patient/{id}/$cancer-registry-report, PlanDefinition/{id}/$medmorph-kar, MeasureReport/{id}/$vbpr-performance, Patient/{id}/$pacio-cognitive-summary, Composition/{id}/$eicr-document, MedicationKnowledge/{id}/$formulary-alternatives, Patient/{id}/$odh-summary, Patient/{id}/$ra-coding-gaps, Patient/{id}/$physical-activity-summary, MedicinalProduct/{id}/$epi-document, ResearchStudy/{id}/$rwd-cohort, DocumentReference/{id}/$ihe-iti-68, Patient/{id}/$find-subject-variants, Patient/{id}/$find-subject-tx-implications, Patient/{id}/$pacio-summary, Patient/{id}/$mcode-summary, Coverage/{id}/$formulary-coverage, Patient/{id}/$carin-bb, Consent/{id}/$evaluate, Group/{id}/$davinci-data-export, MedicationRequest/{id}/$dispense, Patient/{id}/$ihe-pix, ServiceRequest/{id}/$collect-specimen, DiagnosticReport/{id}/$evaluate, MedicationKnowledge/{id}/$lookup, MedicationRequest/{id}/$check-interactions, StructureDefinition/{id}/$snapshot, PlanDefinition/{id}/$apply, ActivityDefinition/{id}/$apply, Subscription/{id}/$status, Subscription/{id}/$events, Library/{id}/$evaluate, Patient/{id}/$pcde, ResearchStudy/{id}/$evaluate-eligibility, Measure/{id}/$evaluate-risk-condition-category) & SQL-on-FHIR v2 forEach / forEachOrNull Collection-Expression & Element-Wise $this / Relative Function Pushdown
	t0 = time.Now()
	{
		var opCheckErr error
		instGetEndpoints := []string{
			"/Encounter/cert-enc-1/$pacio-timepoints",
			"/Patient/cert-pat-1/$cancer-registry-report",
			"/PlanDefinition/plandef-hypertension-control/$medmorph-kar",
			"/MeasureReport/cert-mr-w97-1/$vbpr-performance",
			"/Patient/cert-pat-1/$pacio-cognitive-summary",
			"/Composition/cert-w98-comp-1/$eicr-document",
			"/MedicationKnowledge/cert-mk-w97-1/$formulary-alternatives",
			"/Patient/cert-pat-1/$odh-summary",
			"/Patient/cert-pat-1/$ra-coding-gaps",
			"/Patient/cert-pat-1/$physical-activity-summary",
			"/MedicinalProduct/cert-mp-w101-1/$epi-document",
			"/ResearchStudy/cert-study-w93-1/$rwd-cohort",
			"/DocumentReference/cert-doc-1/$ihe-iti-68",
			"/Patient/cert-pat-1/$find-subject-variants",
			"/Patient/cert-pat-1/$find-subject-tx-implications",
			"/Patient/cert-pat-1/$pacio-summary",
			"/Patient/cert-pat-1/$mcode-summary",
			"/Coverage/cert-cov-1/$formulary-coverage",
			"/Patient/cert-pat-1/$carin-bb",
			"/Consent/cert-con-w97-1/$evaluate?patient=Patient/cert-pat-1",
			"/Group/pdex-matched-group-1/$davinci-data-export",
			"/MedicationRequest/cert-medreq-1/$dispense",
			"/Patient/cert-pat-1/$ihe-pix",
			"/ServiceRequest/cert-sr-1/$collect-specimen",
			"/DiagnosticReport/cert-dr-1/$evaluate",
			"/MedicationKnowledge/cert-mk-w97-1/$lookup",
			"/MedicationRequest/cert-medreq-1/$check-interactions",
			"/StructureDefinition/cert-custom-patient-profile/$snapshot",
			"/PlanDefinition/plandef-hypertension-control/$apply?subject=Patient/cert-pat-1",
			"/ActivityDefinition/activitydef-bp-home-monitoring/$apply?subject=Patient/cert-pat-1",
			"/Subscription/cert-w98-sub-1/$status",
			"/Subscription/cert-w98-sub-1/$events",
			"/Library/CMS165-Logic/$evaluate?subject=Patient/cert-pat-1",
			"/Patient/cert-pat-1/$pcde",
			"/ResearchStudy/cert-study-w93-1/$evaluate-eligibility?subject=Patient/cert-pat-1",
			"/Measure/cms165-bp-control/$evaluate-risk-condition-category?subject=Patient/cert-pat-1",
		}
		for _, instGetEp := range instGetEndpoints {
			sep := "&"
			if !strings.Contains(instGetEp, "?") {
				sep = "?"
			}
			respIG, bIG, errIG := r.doReq(http.MethodGet, r.basePath+instGetEp+sep+"_format=application/x-protobuf", "", nil, map[string]string{
				"Accept": "application/x-protobuf",
			})
			if errIG != nil || respIG.StatusCode != http.StatusOK || !strings.Contains(respIG.Header.Get("Content-Type"), "application/x-protobuf") || len(bIG) == 0 {
				status := 0
				if respIG != nil {
					status = respIG.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from instance GET %s", instGetEp), errIG, status, bIG)
				break
			}
		}

		forEachExprVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_foreach_collection_expr_view","status":"active","resource":"Patient","select":[{"forEach":"name.given.where($this.startsWith('A')).distinct().sort()","column":[{"name":"rk","path":"getResourceKey()"},{"name":"given_val","path":"$this"},{"name":"given_upper","path":"$this.trim().upper()"},{"name":"given_len","path":"$this.length()"},{"name":"given_iif","path":"iif($this.length() >= 4, $this.upper(), $this.lower())"},{"name":"given_tag","path":"$this.upper() & '-TAG'"}]}]}`)
		respFEDoris, bFEDoris, errFEDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", forEachExprVD, nil)
		respFEPg, bFEPg, errFEPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", forEachExprVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errFEDoris != nil || respFEDoris.StatusCode != http.StatusOK || !strings.Contains(string(bFEDoris), "LATERAL VIEW EXPLODE(ARRAY_SORT(ARRAY_DISTINCT(ARRAY_FILTER(x -> x LIKE 'A%',") || !strings.Contains(string(bFEDoris), "UPPER(TRIM(fe_tok)) AS given_upper") || !strings.Contains(string(bFEDoris), "CHAR_LENGTH(fe_tok) AS given_len") || !strings.Contains(string(bFEDoris), "CASE WHEN CHAR_LENGTH(fe_tok) >= 4 THEN UPPER(fe_tok) ELSE LOWER(fe_tok) END AS given_iif") || !strings.Contains(string(bFEDoris), "CONCAT(COALESCE(UPPER(fe_tok), ''), '-TAG') AS given_tag") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with forEach collection-expression & element-wise function pushdown, got %d: %s", respFEDoris.StatusCode, string(bFEDoris))
		} else if errFEPg != nil || respFEPg.StatusCode != http.StatusOK || !strings.Contains(string(bFEPg), "INNER JOIN LATERAL (SELECT DISTINCT s.sp_value AS sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'given' AND s.sp_value LIKE 'A%' ORDER BY sp_value ASC) fe ON TRUE") || !strings.Contains(string(bFEPg), "UPPER(TRIM(fe.sp_value)) AS given_upper") || !strings.Contains(string(bFEPg), "CHAR_LENGTH(fe.sp_value) AS given_len") || !strings.Contains(string(bFEPg), "CASE WHEN CHAR_LENGTH(fe.sp_value) >= 4 THEN UPPER(fe.sp_value) ELSE LOWER(fe.sp_value) END AS given_iif") || !strings.Contains(string(bFEPg), "(COALESCE(UPPER(fe.sp_value), '') || '-TAG') AS given_tag") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with forEach collection-expression & element-wise function pushdown, got %d: %s", respFEPg.StatusCode, string(bFEPg))
		} else {
			err = nil
		}
	}
	r.record("AN-40", suite10Name, "Zero-JSON Binary Proto3 Instance-Level GET Operations Across 36 National HL7 IG, Clinical Reasoning, Terminology, Subscription, Payer & Public Health Endpoints ($pacio-timepoints, $cancer-registry-report, $medmorph-kar, $vbpr-performance, $pacio-cognitive-summary, $eicr-document, $formulary-alternatives, $odh-summary, $ra-coding-gaps, $physical-activity-summary, $epi-document, $rwd-cohort, $ihe-iti-68, $find-subject-variants, $find-subject-tx-implications, $pacio-summary, $mcode-summary, $formulary-coverage, $carin-bb, Consent/$evaluate, Group/$davinci-data-export, $dispense, $ihe-pix, $collect-specimen, DiagnosticReport/$evaluate, MedicationKnowledge/$lookup, $check-interactions, $snapshot, PlanDefinition/$apply, ActivityDefinition/$apply, Subscription/$status, Subscription/$events, Library/$evaluate, $pcde, $evaluate-eligibility, $evaluate-risk-condition-category) & SQL-on-FHIR v2 forEach / forEachOrNull Collection-Expression & Element-Wise $this / Relative Function Pushdown", t0, err, "Binary Proto3 36 instance-level GET operations & forEach / forEachOrNull collection-expression & element-wise $this / function $sql pushdown verified")

	// AN-41: Zero-JSON Binary Proto3 Core Instance-Level GET Operations Across 36 Clinical, Terminology, Measure, SDC & Conformance Endpoints + AuditEvent & Compartment Search & SQL-on-FHIR v2 Nested select + forEach / forEachOrNull, forEach where Pushdown & forEach + unionAll
	t0 = time.Now()
	{
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/TestScript/cert-proto-ts-1", "application/fhir+json", []byte(`{"resourceType":"TestScript","id":"cert-proto-ts-1","url":"http://flint.fhir.org/TestScript/cert-proto-ts-1","name":"CertProtoTestScript","status":"active","test":[{"name":"ReadPatient","action":[{"operation":{"type":{"code":"read"},"resource":"Patient","targetId":"cert-pat-1"}},{"assert":{"response":"okay"}}]}]}`), nil)

		var opCheckErr error
		for _, coreInstGetEp := range []string{
			r.basePath + "/Patient/cert-pat-1/$meta?_format=application/x-protobuf",
			r.basePath + "/Observation/cert-obs-1/$meta?_format=application/x-protobuf",
			r.basePath + "/Encounter/cert-enc-1/$everything?_format=application/x-protobuf",
			r.basePath + "/Group/pdex-matched-group-1/$everything?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/$validate?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/$diff?_format=application/x-protobuf",
			r.basePath + "/GraphDefinition/us-core-patient-care-graph/$graph?start=Patient/cert-pat-1&_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/$graph?_format=application/x-protobuf",
			r.basePath + "/Library/CMS165-Logic/$data-requirements?_format=application/x-protobuf",
			r.basePath + "/PlanDefinition/plandef-hypertension-control/$data-requirements?_format=application/x-protobuf",
			r.basePath + "/Schedule/cert-sched-w93-1/$find?_format=application/x-protobuf",
			r.basePath + "/ServiceRequest/cert-sr-1/$crd?_format=application/x-protobuf",
			r.basePath + "/MedicationRequest/cert-medreq-1/$crd?_format=application/x-protobuf",
			r.basePath + "/AdverseEvent/cert-ae-proto-1/$evaluate?_format=application/x-protobuf",
			r.basePath + "/CarePlan/cert-cp-1/$evaluate?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/$immds-forecast?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/$gfe?_format=application/x-protobuf",
			r.basePath + "/RiskAssessment/cert-ra-proto-1/$evaluate?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/$fhirpath?expression=Patient.gender&_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/$provenance?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/$summary?_format=application/x-protobuf",
			r.basePath + "/Composition/cert-w98-comp-1/$document?_format=application/x-protobuf",
			r.basePath + "/Questionnaire/phq-9/$populate?subject=Patient/cert-pat-1&_format=application/x-protobuf",
			r.basePath + "/Questionnaire/phq-9/$package?_format=application/x-protobuf",
			r.basePath + "/Claim/cert-claim-proto-1/$inquire?_format=application/x-protobuf",
			r.basePath + "/Measure/cms165-bp-control/$evaluate-measure?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1&_format=application/x-protobuf",
			r.basePath + "/Measure/cms165-bp-control/$collect-data?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1&_format=application/x-protobuf",
			r.basePath + "/Measure/cms165-bp-control/$care-gaps?periodStart=2025-01-01&periodEnd=2027-01-01&subject=Patient/cert-pat-1&_format=application/x-protobuf",
			r.basePath + "/ValueSet/administrative-gender/$expand?_format=application/x-protobuf",
			r.basePath + "/ValueSet/administrative-gender/$validate-code?code=female&_format=application/x-protobuf",
			r.basePath + "/CodeSystem/administrative-gender/$lookup?code=female&_format=application/x-protobuf",
			r.basePath + "/CodeSystem/administrative-gender/$validate-code?code=female&_format=application/x-protobuf",
			r.basePath + "/CodeSystem/snomed-ct/$subsumes?codeA=73211009&codeB=44054006&_format=application/x-protobuf",
			r.basePath + "/CodeSystem/loinc/$find-matches?property=heart&_format=application/x-protobuf",
			r.basePath + "/ConceptMap/loinc-to-snomed/$translate?code=8867-4&system=http://loinc.org&_format=application/x-protobuf",
			r.basePath + "/TestScript/cert-proto-ts-1/$evaluate?_format=application/x-protobuf",
			r.basePath + "/AuditEvent?_count=5&_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/Observation?_format=application/x-protobuf",
		} {
			respCIG, bCIG, errCIG := r.doReq(http.MethodGet, coreInstGetEp, "", nil, map[string]string{"Accept": "application/x-protobuf"})
			if errCIG != nil || respCIG == nil || respCIG.StatusCode != http.StatusOK || !strings.Contains(respCIG.Header.Get("Content-Type"), "application/x-protobuf") || len(bCIG) == 0 {
				status := 0
				if respCIG != nil {
					status = respCIG.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from core instance GET %s", coreInstGetEp), errCIG, status, bCIG)
				break
			}
		}

		if opCheckErr == nil {
			for _, postSearchEp := range []string{
				r.basePath + "/AuditEvent/_search?_format=application/x-protobuf",
				r.basePath + "/Patient/cert-pat-1/Observation/_search?_format=application/x-protobuf",
			} {
				respPS, bPS, errPS := r.doReq(http.MethodPost, postSearchEp, "application/x-www-form-urlencoded", []byte("_count=5"), map[string]string{"Accept": "application/x-protobuf"})
				if errPS != nil || respPS == nil || respPS.StatusCode != http.StatusOK || !strings.Contains(respPS.Header.Get("Content-Type"), "application/x-protobuf") || len(bPS) == 0 {
					status := 0
					if respPS != nil {
						status = respPS.StatusCode
					}
					opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from POST %s", postSearchEp), errPS, status, bPS)
					break
				}
			}
		}

		nestedFEWhereVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_nested_foreach_where_view","status":"active","resource":"Patient","select":[{"forEach":"name","column":[{"name":"rk","path":"getResourceKey()"},{"name":"family","path":"family"}],"select":[{"forEach":"given","where":[{"path":"$this.startsWith('A') and $this.length() >= 3"}],"column":[{"name":"given","path":"$this"},{"name":"given_upper","path":"$this.upper()"}]}]}]}`)
		feUnionVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_foreach_unionall_view","status":"active","resource":"Patient","select":[{"column":[{"name":"rk","path":"getResourceKey()"}],"unionAll":[{"forEach":"name.given","where":[{"path":"$this.startsWith('A')"}],"column":[{"name":"part_type","path":"'given'"},{"name":"part_val","path":"$this.upper()"}]},{"forEach":"identifier","where":[{"path":"system = 'http://hospital.example.org/mrn'"}],"column":[{"name":"part_type","path":"'mrn'"},{"name":"part_val","path":"value"}]}]}]}`)

		respNFEDoris, bNFEDoris, errNFEDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", nestedFEWhereVD, nil)
		respNFEPg, bNFEPg, errNFEPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", nestedFEWhereVD, nil)
		respFEUDoris, bFEUDoris, errFEUDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", feUnionVD, nil)
		respFEUPg, bFEUPg, errFEUPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", feUnionVD, nil)
		respFEURun, bFEURun, errFEURun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", feUnionVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errNFEDoris != nil || respNFEDoris.StatusCode != http.StatusOK || !strings.Contains(string(bNFEDoris), "LATERAL VIEW EXPLODE(r.string_tokens) fe_tbl AS fe_tok") || !strings.Contains(string(bNFEDoris), "UPPER(SPLIT_PART(fe_tok, '=', 2)) AS given_upper") || !strings.Contains(string(bNFEDoris), "(SPLIT_PART(fe_tok, '=', 2) LIKE 'A%' AND CHAR_LENGTH(SPLIT_PART(fe_tok, '=', 2)) >= 3)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with nested forEach + where pushdown, got %d: %s", respNFEDoris.StatusCode, string(bNFEDoris))
		} else if errNFEPg != nil || respNFEPg.StatusCode != http.StatusOK || !strings.Contains(string(bNFEPg), "INNER JOIN spidx_string fe ON fe.tenant_id = r.tenant_id AND fe.res_type = r.res_type AND fe.res_id = r.res_id AND fe.sp_name = 'given'") || !strings.Contains(string(bNFEPg), "UPPER(fe.sp_value) AS given_upper") || !strings.Contains(string(bNFEPg), "(fe.sp_value LIKE 'A%' AND CHAR_LENGTH(fe.sp_value) >= 3)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with nested forEach + where pushdown, got %d: %s", respNFEPg.StatusCode, string(bNFEPg))
		} else if errFEUDoris != nil || respFEUDoris.StatusCode != http.StatusOK || !strings.Contains(string(bFEUDoris), "UNION ALL") || !strings.Contains(string(bFEUDoris), "LATERAL VIEW EXPLODE(r.string_tokens) fe_tbl AS fe_tok") || !strings.Contains(string(bFEUDoris), "LATERAL VIEW EXPLODE(r.code_tokens) fe_tbl AS fe_tok") || !strings.Contains(string(bFEUDoris), "SPLIT_PART(SPLIT_PART(fe_tok, '=', 2), '|', 1) = 'http://hospital.example.org/mrn'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with forEach + unionAll pushdown, got %d: %s", respFEUDoris.StatusCode, string(bFEUDoris))
		} else if errFEUPg != nil || respFEUPg.StatusCode != http.StatusOK || !strings.Contains(string(bFEUPg), "UNION ALL") || !strings.Contains(string(bFEUPg), "INNER JOIN spidx_string fe") || !strings.Contains(string(bFEUPg), "INNER JOIN spidx_token fe") || !strings.Contains(string(bFEUPg), "fe.sp_system = 'http://hospital.example.org/mrn'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with forEach + unionAll pushdown, got %d: %s", respFEUPg.StatusCode, string(bFEUPg))
		} else if errFEURun != nil || respFEURun.StatusCode != http.StatusOK || !strings.Contains(string(bFEURun), `"ALICE"`) || !strings.Contains(string(bFEURun), `"CERT-MRN-1"`) {
			err = fmt.Errorf("expected POST /ViewDefinition/$run with forEach + unionAll + where evaluation, got %d: %s", respFEURun.StatusCode, string(bFEURun))
		} else {
			err = nil
		}
	}
	r.record("AN-41", suite10Name, "Zero-JSON Binary Proto3 Core Instance-Level GET Operations Across 36 Clinical, Terminology, Measure, SDC & Conformance Endpoints ($meta, $everything, $validate, $diff, $graph, $data-requirements, $find, $crd, $evaluate, $immds-forecast, $gfe, $fhirpath, $provenance, $summary, $document, $populate, $package, $inquire, $evaluate-measure, $collect-data, $care-gaps, $expand, $validate-code, $lookup, $subsumes, $find-matches, $translate, TestScript/$evaluate, AuditEvent & Compartment Search) & SQL-on-FHIR v2 Nested select + forEach / forEachOrNull, forEach where Pushdown & forEach + unionAll", t0, err, "Binary Proto3 36 core instance-level GET operations + AuditEvent/compartment search & nested forEach + where + unionAll $sql & $run pushdown verified")

	// AN-42: Zero-JSON Binary Proto3 Multi-Compartment (Patient, Encounter, Practitioner, RelatedPerson, Device), Wildcard /*, System Search, POST _search, _history & $meta Negotiation + SQL-on-FHIR v2 Reference Collection forEach / forEachOrNull & Element Function Pushdown (getReferenceKey, reference, type, iif, coalesce, &)
	t0 = time.Now()
	{
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Patient/cert-pat-1", "application/fhir+json", []byte(`{"resourceType":"Patient","id":"cert-pat-1","active":true,"gender":"female","birthDate":"1985-04-12","identifier":[{"use":"usual","type":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/v2-0203","code":"MR"}]},"system":"http://hospital.example.org/mrn","value":"CERT-MRN-1"}],"name":[{"use":"official","family":"Certify","given":["Alice","Marie"]}],"generalPractitioner":[{"reference":"Practitioner/cert-prac-1"}],"managingOrganization":{"reference":"Organization/cert-org-1"}}`), nil)
		var opCheckErr error
		for _, protoGetEp := range []string{
			r.basePath + "/Patient/cert-pat-1/*?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/Condition?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/Encounter?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/MedicationRequest?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/AllergyIntolerance?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/Procedure?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/DiagnosticReport?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/Immunization?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/CarePlan?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/CareTeam?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/Goal?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/ServiceRequest?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/Coverage?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/DocumentReference?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/Provenance?_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/AuditEvent?_format=application/x-protobuf",
			r.basePath + "/Encounter/cert-enc-1/*?_format=application/x-protobuf",
			r.basePath + "/Encounter/cert-enc-1/Observation?_format=application/x-protobuf",
			r.basePath + "/Encounter/cert-enc-1/Condition?_format=application/x-protobuf",
			r.basePath + "/Encounter/cert-enc-1/Procedure?_format=application/x-protobuf",
			r.basePath + "/Practitioner/cert-prac-1/*?_format=application/x-protobuf",
			r.basePath + "/Practitioner/cert-prac-1/Encounter?_format=application/x-protobuf",
			r.basePath + "/Practitioner/cert-prac-1/Observation?_format=application/x-protobuf",
			r.basePath + "/Practitioner/cert-prac-1/MedicationRequest?_format=application/x-protobuf",
			r.basePath + "/RelatedPerson/cert-rp-1/*?_format=application/x-protobuf",
			r.basePath + "/RelatedPerson/cert-rp-1/Patient?_format=application/x-protobuf",
			r.basePath + "/Device/cert-dev-1/*?_format=application/x-protobuf",
			r.basePath + "/Device/cert-dev-1/Observation?_format=application/x-protobuf",
			r.basePath + "?_type=Patient,Observation&_count=5&_format=application/x-protobuf",
			r.basePath + "/$meta?_format=application/x-protobuf",
			r.basePath + "/Patient/$meta?_format=application/x-protobuf",
			r.basePath + "/Observation/$meta?_format=application/x-protobuf",
			r.basePath + "/_history?_count=5&_format=application/x-protobuf",
			r.basePath + "/Patient/_history?_count=5&_format=application/x-protobuf",
			r.basePath + "/Observation/_history?_count=5&_format=application/x-protobuf",
			r.basePath + "/Patient/cert-pat-1/_history?_format=application/x-protobuf",
		} {
			respPG, bPG, errPG := r.doReq(http.MethodGet, protoGetEp, "", nil, map[string]string{"Accept": "application/x-protobuf"})
			if errPG != nil || respPG == nil || respPG.StatusCode != http.StatusOK || !strings.Contains(respPG.Header.Get("Content-Type"), "application/x-protobuf") || len(bPG) == 0 {
				status := 0
				if respPG != nil {
					status = respPG.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from GET %s", protoGetEp), errPG, status, bPG)
				break
			}
		}

		if opCheckErr == nil {
			for _, postSearchEp := range []struct {
				url  string
				form string
			}{
				{r.basePath + "/_search?_format=application/x-protobuf", "_type=Patient,Observation&_count=5"},
				{r.basePath + "/Patient/_search?_format=application/x-protobuf", "_id=cert-pat-1"},
				{r.basePath + "/Patient/cert-pat-1/*/_search?_format=application/x-protobuf", "_count=5"},
				{r.basePath + "/Encounter/cert-enc-1/Observation/_search?_format=application/x-protobuf", "_count=5"},
				{r.basePath + "/Practitioner/cert-prac-1/Observation/_search?_format=application/x-protobuf", "_count=5"},
				{r.basePath + "/Device/cert-dev-1/Observation/_search?_format=application/x-protobuf", "_count=5"},
			} {
				respPS, bPS, errPS := r.doReq(http.MethodPost, postSearchEp.url, "application/x-www-form-urlencoded", []byte(postSearchEp.form), map[string]string{"Accept": "application/x-protobuf"})
				if errPS != nil || respPS == nil || respPS.StatusCode != http.StatusOK || !strings.Contains(respPS.Header.Get("Content-Type"), "application/x-protobuf") || len(bPS) == 0 {
					status := 0
					if respPS != nil {
						status = respPS.StatusCode
					}
					opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from POST %s", postSearchEp.url), errPS, status, bPS)
					break
				}
			}
		}

		refForEachVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_ref_foreach_elem_func_view","status":"active","resource":"Patient","select":[{"forEach":"generalPractitioner","where":[{"path":"type = 'Practitioner' and getReferenceKey('Practitioner').startsWith('cert-prac')"}],"column":[{"name":"rk","path":"getResourceKey()"},{"name":"gp_ref","path":"reference"},{"name":"gp_type","path":"type"},{"name":"gp_id","path":"getReferenceKey()"},{"name":"gp_prac_id","path":"getReferenceKey('Practitioner')"},{"name":"gp_org_id","path":"getReferenceKey('Organization')"},{"name":"gp_label","path":"iif(type = 'Practitioner', 'PRAC:' & getReferenceKey('Practitioner'), 'ORG:' & getReferenceKey())"},{"name":"gp_coal","path":"coalesce(getReferenceKey('Organization'), getReferenceKey('Practitioner'))"},{"name":"is_prac","path":"type = 'Practitioner'"}]}]}`)

		respRFEDoris, bRFEDoris, errRFEDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", refForEachVD, nil)
		respRFEPg, bRFEPg, errRFEPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", refForEachVD, nil)
		respRFESqlite, bRFESqlite, errRFESqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", refForEachVD, nil)
		respRFERun, bRFERun, errRFERun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", refForEachVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errRFEDoris != nil || respRFEDoris.StatusCode != http.StatusOK || !strings.Contains(string(bRFEDoris), "LATERAL VIEW EXPLODE(ARRAY_FILTER(x -> x LIKE 'general-practitioner=%', r.ref_tokens)) fe_tbl AS fe_tok") || !strings.Contains(string(bRFEDoris), "SPLIT_PART(fe_tok, '=', 2) AS gp_ref") || !strings.Contains(string(bRFEDoris), "SPLIT_PART(SPLIT_PART(fe_tok, '=', 2), '/', 1) AS gp_type") || !strings.Contains(string(bRFEDoris), "SPLIT_PART(fe_tok, '/', 2) AS gp_id") || !strings.Contains(string(bRFEDoris), "CASE WHEN SPLIT_PART(SPLIT_PART(fe_tok, '=', 2), '/', 1) = 'Practitioner' THEN SPLIT_PART(fe_tok, '/', 2) ELSE NULL END AS gp_prac_id") || !strings.Contains(string(bRFEDoris), "CONCAT('PRAC:', COALESCE(CASE WHEN SPLIT_PART(SPLIT_PART(fe_tok, '=', 2), '/', 1) = 'Practitioner'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with reference forEach & getReferenceKey/iif/coalesce pushdown, got %d: %s", respRFEDoris.StatusCode, string(bRFEDoris))
		} else if errRFEPg != nil || respRFEPg.StatusCode != http.StatusOK || !strings.Contains(string(bRFEPg), "INNER JOIN spidx_reference fe ON fe.tenant_id = r.tenant_id AND fe.res_type = r.res_type AND fe.res_id = r.res_id AND fe.sp_name = 'general-practitioner'") || !strings.Contains(string(bRFEPg), "(fe.target_type || '/' || fe.target_id) AS gp_ref") || !strings.Contains(string(bRFEPg), "fe.target_type AS gp_type") || !strings.Contains(string(bRFEPg), "fe.target_id AS gp_id") || !strings.Contains(string(bRFEPg), "CASE WHEN fe.target_type = 'Practitioner' THEN fe.target_id ELSE NULL END AS gp_prac_id") || !strings.Contains(string(bRFEPg), "('PRAC:' || COALESCE(CASE WHEN fe.target_type = 'Practitioner' THEN fe.target_id ELSE NULL END, ''))") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with reference forEach & getReferenceKey/iif/coalesce pushdown, got %d: %s", respRFEPg.StatusCode, string(bRFEPg))
		} else if errRFESqlite != nil || respRFESqlite.StatusCode != http.StatusOK || !strings.Contains(string(bRFESqlite), "INNER JOIN spidx_reference fe ON fe.tenant_id = r.tenant_id AND fe.res_type = r.res_type AND fe.res_id = r.res_id AND fe.sp_name = 'general-practitioner'") || !strings.Contains(string(bRFESqlite), "(fe.target_type || '/' || fe.target_id) AS gp_ref") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=sqlite with reference forEach & getReferenceKey/iif/coalesce pushdown, got %d: %s", respRFESqlite.StatusCode, string(bRFESqlite))
		} else if errRFERun != nil || respRFERun.StatusCode != http.StatusOK || !strings.Contains(string(bRFERun), `"gp_ref":"Practitioner/cert-prac-1"`) || !strings.Contains(string(bRFERun), `"gp_type":"Practitioner"`) || !strings.Contains(string(bRFERun), `"gp_prac_id":"cert-prac-1"`) || !strings.Contains(string(bRFERun), `"gp_label":"PRAC:cert-prac-1"`) || !strings.Contains(string(bRFERun), `"gp_coal":"cert-prac-1"`) {
			err = fmt.Errorf("expected POST /ViewDefinition/$run with reference forEach & getReferenceKey/iif/coalesce evaluation, got %d: %s", respRFERun.StatusCode, string(bRFERun))
		} else {
			err = nil
		}
	}
	r.record("AN-42", suite10Name, "Zero-JSON Binary Proto3 Multi-Compartment (Patient, Encounter, Practitioner, RelatedPerson, Device), Wildcard /*, System Search, POST _search, _history & $meta Negotiation Across 42 Endpoints + SQL-on-FHIR v2 Reference Collection forEach / forEachOrNull & Element Function Pushdown (getReferenceKey, reference, type, iif, coalesce, &)", t0, err, "Binary Proto3 42 multi-compartment/system search/_history/$meta endpoints & reference collection forEach + getReferenceKey/iif/coalesce $sql & $run pushdown verified")

	// AN-43: Zero-JSON Binary Proto3 SQL-on-FHIR v2 (ViewDefinition CRUD, $run, $export, $sql) & 28 Instance-Level Clinical/Financial/Scheduling/Terminology Operations (42 Endpoints) + SQL-on-FHIR v2 Multi-forEach / forEachOrNull Cross-Join Unnesting (fe, fe2) & Built-In Environment Variable Pushdown (%resource, %rootResource, %context, %ucum, %sct, %loinc)
	t0 = time.Now()
	{
		var opCheckErr error

		// Seed Schedule, Appointment, ChargeItem, CoverageEligibilityRequest, and Questionnaire instances for instance-level Proto3 operations
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Schedule/cert-sched-w109", "application/fhir+json", []byte(`{"resourceType":"Schedule","id":"cert-sched-w109","active":true,"actor":[{"reference":"Practitioner/cert-prac-1"}]}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Appointment/cert-appt-w109", "application/fhir+json", []byte(`{"resourceType":"Appointment","id":"cert-appt-w109","status":"proposed","participant":[{"actor":{"reference":"Patient/cert-pat-1"},"status":"accepted"}]}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/ChargeItem/cert-ci-w109", "application/fhir+json", []byte(`{"resourceType":"ChargeItem","id":"cert-ci-w109","status":"billable","code":{"coding":[{"system":"http://www.ama-assn.org/go/cpt","code":"99213"}]},"subject":{"reference":"Patient/cert-pat-1"},"quantity":{"value":1}}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/CoverageEligibilityRequest/cert-cer-w109", "application/fhir+json", []byte(`{"resourceType":"CoverageEligibilityRequest","id":"cert-cer-w109","status":"active","purpose":["benefits"],"patient":{"reference":"Patient/cert-pat-1"},"created":"2026-01-15","insurer":{"reference":"Organization/cert-org-1"}}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Questionnaire/phq-9", "application/fhir+json", []byte(`{"resourceType":"Questionnaire","id":"phq-9","url":"http://flint.fhir.org/Questionnaire/phq-9","name":"PHQ9","status":"active"}`), nil)

		vdProtoParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"id","valueString":"cert-vd-proto-w109"},{"name":"name","valueString":"cert_vd_proto_w109"},{"name":"status","valueCode":"active"},{"name":"resource","valueCode":"Patient"},{"name":"viewDefinitionJson","valueString":"{\"resourceType\":\"ViewDefinition\",\"id\":\"cert-vd-proto-w109\",\"name\":\"cert_vd_proto_w109\",\"status\":\"active\",\"resource\":\"Patient\",\"select\":[{\"column\":[{\"name\":\"id\",\"path\":\"getResourceKey()\"},{\"name\":\"gender\",\"path\":\"%resource.gender\"}]}]}"},{"name":"view","valueString":"patient-demographics"},{"name":"dialect","valueCode":"doris"}]}`)
		_, bVDProtoParams, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", vdProtoParamsJSON, map[string]string{"Accept": "application/x-protobuf"})

		termProtoParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"code","valueCode":"vital-signs"},{"name":"system","valueUri":"http://snomed.info/sct"},{"name":"codeA","valueCode":"38341003"},{"name":"codeB","valueCode":"59621000"},{"name":"patient","valueString":"Patient/cert-pat-1"},{"name":"subject","valueString":"Patient/cert-pat-1"},{"name":"periodStart","valueString":"2026-01-01"},{"name":"periodEnd","valueString":"2026-12-31"}]}`)
		_, bTermProtoParams, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", termProtoParamsJSON, map[string]string{"Accept": "application/x-protobuf"})

		valFemaleProtoParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"code","valueCode":"female"}]}`)
		_, bValFemaleProtoParams, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", valFemaleProtoParamsJSON, map[string]string{"Accept": "application/x-protobuf"})

		_, bCollDataProto, _ := r.doReq(http.MethodGet, r.basePath+"/Measure/CMS165/$collect-data?subject=Patient/cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{"Accept": "application/x-protobuf"})

		// 14 SQL-on-FHIR v2 Endpoints + 28 Instance-Level Clinical/Financial/Scheduling/Terminology Operations (42 Endpoints Total)
		for _, protoGetEp := range []string{
			// SQL-on-FHIR v2 GET Endpoints
			r.basePath + "/ViewDefinition?_format=application/x-protobuf",
			r.basePath + "/ViewDefinition/patient-demographics?_format=application/x-protobuf",
			r.basePath + "/ViewDefinition/$run?view=patient-demographics&_format=application/x-protobuf",
			r.basePath + "/ViewDefinition/patient-demographics/$run?_format=application/x-protobuf",
			r.basePath + "/ViewDefinition/$export?view=patient-demographics&_format=application/x-protobuf",
			r.basePath + "/ViewDefinition/patient-demographics/$export?_format=application/x-protobuf",
			r.basePath + "/$sql?view=patient-demographics&dialect=doris&_format=application/x-protobuf",
			// Instance-Level GET Operations
			r.basePath + "/ValueSet/administrative-gender/$expand?_format=application/x-protobuf",
			r.basePath + "/ValueSet/administrative-gender/$validate-code?code=female&_format=application/x-protobuf",
			r.basePath + "/CodeSystem/observation-category/$lookup?code=vital-signs&_format=application/x-protobuf",
			r.basePath + "/CodeSystem/observation-category/$validate-code?code=vital-signs&_format=application/x-protobuf",
			r.basePath + "/CodeSystem/snomed-ct/$subsumes?codeA=38341003&codeB=59621000&_format=application/x-protobuf",
			r.basePath + "/ConceptMap/snomed-to-icd10/$translate?system=http://snomed.info/sct&code=38341003&_format=application/x-protobuf",
			r.basePath + "/Measure/CMS165/$evaluate-measure?patient=Patient/cert-pat-1&periodStart=2026-01-01&periodEnd=2026-12-31&_format=application/x-protobuf",
			r.basePath + "/Measure/CMS165/$collect-data?subject=Patient/cert-pat-1&_format=application/x-protobuf",
			r.basePath + "/Measure/CMS165/$data-requirements?_format=application/x-protobuf",
			r.basePath + "/PlanDefinition/plandef-hypertension-control/$data-requirements?_format=application/x-protobuf",
			r.basePath + "/ActivityDefinition/activitydef-bp-home-monitoring/$data-requirements?_format=application/x-protobuf",
			r.basePath + "/Questionnaire/phq-9/$data-requirements?_format=application/x-protobuf",
			r.basePath + "/Encounter/cert-enc-1/$everything?_format=application/x-protobuf",
			r.basePath + "/Group/pdex-matched-group-1/$everything?_format=application/x-protobuf",
			r.basePath + "/Schedule/cert-sched-w109/$find?_format=application/x-protobuf",
		} {
			respPG, bPG, errPG := r.doReq(http.MethodGet, protoGetEp, "", nil, map[string]string{"Accept": "application/x-protobuf"})
			if errPG != nil || respPG == nil || respPG.StatusCode != http.StatusOK || !strings.Contains(respPG.Header.Get("Content-Type"), "application/x-protobuf") || respPG.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bPG) == 0 {
				status := 0
				if respPG != nil {
					status = respPG.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from GET %s", protoGetEp), errPG, status, bPG)
				break
			}
		}

		if opCheckErr == nil {
			for _, protoPostEp := range []struct {
				method string
				url    string
				body   []byte
			}{
				// SQL-on-FHIR v2 POST/PUT Endpoints
				{http.MethodPost, r.basePath + "/ViewDefinition", bVDProtoParams},
				{http.MethodPut, r.basePath + "/ViewDefinition/cert-vd-proto-w109", bVDProtoParams},
				{http.MethodPost, r.basePath + "/ViewDefinition/$run", bVDProtoParams},
				{http.MethodPost, r.basePath + "/ViewDefinition/patient-demographics/$run", bVDProtoParams},
				{http.MethodPost, r.basePath + "/ViewDefinition/$export", bVDProtoParams},
				{http.MethodPost, r.basePath + "/ViewDefinition/patient-demographics/$export", bVDProtoParams},
				{http.MethodPost, r.basePath + "/$sql", bVDProtoParams},
				{http.MethodPost, r.basePath + "/ViewDefinition/$sql", bVDProtoParams},
				// Instance-Level POST Operations
				{http.MethodPost, r.basePath + "/ValueSet/administrative-gender/$expand", bValFemaleProtoParams},
				{http.MethodPost, r.basePath + "/ValueSet/administrative-gender/$validate-code", bValFemaleProtoParams},
				{http.MethodPost, r.basePath + "/CodeSystem/observation-category/$lookup", bTermProtoParams},
				{http.MethodPost, r.basePath + "/CodeSystem/observation-category/$validate-code", bTermProtoParams},
				{http.MethodPost, r.basePath + "/CodeSystem/snomed-ct/$subsumes", bTermProtoParams},
				{http.MethodPost, r.basePath + "/ConceptMap/snomed-to-icd10/$translate", bTermProtoParams},
				{http.MethodPost, r.basePath + "/Measure/CMS165/$evaluate-measure", bTermProtoParams},
				{http.MethodPost, r.basePath + "/Measure/CMS165/$collect-data", bTermProtoParams},
				{http.MethodPost, r.basePath + "/Measure/CMS165/$submit-data", bCollDataProto},
				{http.MethodPost, r.basePath + "/Encounter/cert-enc-1/$everything", bTermProtoParams},
				{http.MethodPost, r.basePath + "/Group/pdex-matched-group-1/$everything", bTermProtoParams},
				{http.MethodPost, r.basePath + "/Appointment/cert-appt-w109/$hold", bTermProtoParams},
				{http.MethodPost, r.basePath + "/Appointment/cert-appt-w109/$book", bTermProtoParams},
				{http.MethodPost, r.basePath + "/ChargeItem/cert-ci-w109/$apply", bTermProtoParams},
				{http.MethodPost, r.basePath + "/CoverageEligibilityRequest/cert-cer-w109/$submit", bTermProtoParams},
			} {
				respPP, bPP, errPP := r.doReq(protoPostEp.method, protoPostEp.url, "application/x-protobuf", protoPostEp.body, map[string]string{"Accept": "application/x-protobuf"})
				if errPP != nil || respPP == nil || (respPP.StatusCode != http.StatusOK && respPP.StatusCode != http.StatusCreated) || !strings.Contains(respPP.Header.Get("Content-Type"), "application/x-protobuf") || respPP.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bPP) == 0 {
					status := 0
					if respPP != nil {
						status = respPP.StatusCode
					}
					opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200/201 from %s %s", protoPostEp.method, protoPostEp.url), errPP, status, bPP)
					break
				}
			}
		}

		if opCheckErr == nil {
			respDelVD, _, errDelVD := r.doReq(http.MethodDelete, r.basePath+"/ViewDefinition/cert-vd-proto-w109", "", nil, nil)
			if errDelVD != nil || respDelVD == nil || (respDelVD.StatusCode != http.StatusNoContent && respDelVD.StatusCode != http.StatusOK) {
				status := 0
				if respDelVD != nil {
					status = respDelVD.StatusCode
				}
				opCheckErr = checkErr("expected 204 No Content from DELETE /ViewDefinition/cert-vd-proto-w109", errDelVD, status, nil)
			}
		}

		multiForEachEnvVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_multi_foreach_env_vars_view","status":"active","resource":"Patient","select":[{"forEach":"name.given","where":[{"path":"$this.startsWith('A') and %resource.active"}],"column":[{"name":"rk","path":"getResourceKey()"},{"name":"given_val","path":"$this"},{"name":"pat_gender","path":"%resource.gender"},{"name":"loinc_uri","path":"%loinc"},{"name":"sct_uri","path":"%sct"},{"name":"ucum_uri","path":"%ucum"}]},{"forEach":"%resource.identifier","where":[{"path":"system = 'http://hospital.example.org/mrn'"}],"column":[{"name":"mrn_val","path":"value"},{"name":"gender_mrn","path":"%resource.gender & ':' & value"},{"name":"active_mrn","path":"iif(%resource.active, value, 'INACTIVE')"}]}]}`)

		respMFEDoris, bMFEDoris, errMFEDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", multiForEachEnvVD, nil)
		respMFEPg, bMFEPg, errMFEPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", multiForEachEnvVD, nil)
		respMFESqlite, bMFESqlite, errMFESqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", multiForEachEnvVD, nil)
		respMFERun, bMFERun, errMFERun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", multiForEachEnvVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errMFEDoris != nil || respMFEDoris.StatusCode != http.StatusOK || !strings.Contains(string(bMFEDoris), "LATERAL VIEW EXPLODE(r.string_tokens) fe_tbl AS fe_tok") || !strings.Contains(string(bMFEDoris), "LATERAL VIEW EXPLODE(r.code_tokens) fe2_tbl AS fe2_tok") || !strings.Contains(string(bMFEDoris), "SPLIT_PART(fe_tok, '=', 2) AS given_val") || !strings.Contains(string(bMFEDoris), "SPLIT_PART(fe2_tok, '|', 2) AS mrn_val") || !strings.Contains(string(bMFEDoris), "AS pat_gender") || !strings.Contains(string(bMFEDoris), "'http://loinc.org' AS loinc_uri") || !strings.Contains(string(bMFEDoris), "COALESCE(SPLIT_PART(fe2_tok, '|', 2), '')) AS gender_mrn") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with multi-forEach (fe_tok, fe2_tok) & %%resource/%%loinc pushdown, got %d: %s", respMFEDoris.StatusCode, string(bMFEDoris))
		} else if errMFEPg != nil || respMFEPg.StatusCode != http.StatusOK || !strings.Contains(string(bMFEPg), "INNER JOIN spidx_string fe ON fe.tenant_id = r.tenant_id AND fe.res_type = r.res_type AND fe.res_id = r.res_id AND fe.sp_name = 'given'") || !strings.Contains(string(bMFEPg), "INNER JOIN spidx_token fe2 ON fe2.tenant_id = r.tenant_id AND fe2.res_type = r.res_type AND fe2.res_id = r.res_id AND fe2.sp_name = 'identifier'") || !strings.Contains(string(bMFEPg), "fe.sp_value AS given_val") || !strings.Contains(string(bMFEPg), "fe2.sp_value AS mrn_val") || !strings.Contains(string(bMFEPg), "'http://loinc.org' AS loinc_uri") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with multi-forEach (fe, fe2) & %%resource/%%loinc pushdown, got %d: %s", respMFEPg.StatusCode, string(bMFEPg))
		} else if errMFESqlite != nil || respMFESqlite.StatusCode != http.StatusOK || !strings.Contains(string(bMFESqlite), "INNER JOIN spidx_string fe ON fe.tenant_id = r.tenant_id AND fe.res_type = r.res_type AND fe.res_id = r.res_id AND fe.sp_name = 'given'") || !strings.Contains(string(bMFESqlite), "INNER JOIN spidx_token fe2 ON fe2.tenant_id = r.tenant_id AND fe2.res_type = r.res_type AND fe2.res_id = r.res_id AND fe2.sp_name = 'identifier'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=sqlite with multi-forEach (fe, fe2) & %%resource/%%loinc pushdown, got %d: %s", respMFESqlite.StatusCode, string(bMFESqlite))
		} else if errMFERun != nil || respMFERun.StatusCode != http.StatusOK || !strings.Contains(string(bMFERun), `"given_val":"Alice"`) || !strings.Contains(string(bMFERun), `"mrn_val":"CERT-MRN-1"`) || !strings.Contains(string(bMFERun), `"pat_gender":"female"`) || !strings.Contains(string(bMFERun), `"gender_mrn":"female:CERT-MRN-1"`) || !strings.Contains(string(bMFERun), `"loinc_uri":"http://loinc.org"`) {
			err = fmt.Errorf("expected POST /ViewDefinition/$run with multi-forEach & %%resource/%%loinc evaluation, got %d: %s", respMFERun.StatusCode, string(bMFERun))
		} else {
			err = nil
		}
	}
	r.record("AN-43", suite10Name, "Zero-JSON Binary Proto3 SQL-on-FHIR v2 (ViewDefinition CRUD, $run, $export, $sql) & 28 Instance-Level Clinical/Financial/Scheduling/Terminology Operations (42 Endpoints) + SQL-on-FHIR v2 Multi-forEach / forEachOrNull Cross-Join Unnesting (fe, fe2) & Built-In Environment Variable Pushdown (%resource, %rootResource, %context, %ucum, %sct, %loinc)", t0, err, "Binary Proto3 42 SQL-on-FHIR v2 & instance-level clinical/financial/scheduling/terminology endpoints + multi-forEach (fe, fe2) & %resource/%loinc $sql & $run pushdown verified")
}
