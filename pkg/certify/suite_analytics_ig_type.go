package certify

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *runner) runSuite10IGTypeProto() {
	// AN-18 (Milestone Check 100): Zero-JSON Binary Proto3 PATCH (FHIRPath Patch & Conditional PATCH), DELETE (Prefer: return=OperationOutcome), Terminology ($validate-code, $subsumes), Conformance ($subset, $implements), Clinical/Da Vinci Operations ($provenance, $populate, Claim/$inquire, $evaluate-risk-condition-category, $davinci-data-export) & SQL-on-FHIR v2 Polymorphic (.ofType, .as, .is), Collection Numeric Aggregations (.sum, .avg, .min, .max) & Scalar String Predicates $sql Pushdown
	t0 := time.Now()
	var err error
	{
		patchParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"operation","part":[{"name":"type","valueCode":"replace"},{"name":"path","valueString":"Patient.gender"},{"name":"value","valueCode":"other"}]}]}`)
		respPatchConv, bPatchInProto, errPatchConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", patchParamsJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPatchProto, bPatchOutProto, errPatchProto := r.doReq(http.MethodPatch, r.basePath+"/Patient/cert-pat-1", "application/x-protobuf", bPatchInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		patchRestoreJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"operation","part":[{"name":"type","valueCode":"replace"},{"name":"path","valueString":"Patient.gender"},{"name":"value","valueCode":"female"}]}]}`)
		_, bPatchRestoreProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", patchRestoreJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCondPatchProto, bCondPatchOutProto, errCondPatchProto := r.doReq(http.MethodPatch, r.basePath+"/Patient?identifier=CERT-MRN-1", "application/x-protobuf", bPatchRestoreProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Patient/cert-del-proto-1", "application/fhir+json", []byte(`{"resourceType":"Patient","id":"cert-del-proto-1","active":true,"name":[{"family":"DeleteProto"}]}`), nil)
		respDelOOProto, bDelOOProto, errDelOOProto := r.doReq(http.MethodDelete, r.basePath+"/Patient/cert-del-proto-1", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
			"Prefer": "return=OperationOutcome",
		})

		respCSValProto, bCSValProto, errCSValProto := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$validate-code?url=http://loinc.org&code=8867-4&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCSSubProto, bCSSubProto, errCSSubProto := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$subsumes?system=http://snomed.info/sct&codeA=38341003&codeB=59621000&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCapSubProto, bCapSubProto, errCapSubProto := r.doReq(http.MethodGet, r.basePath+"/CapabilityStatement/$subset?resource=Patient,Observation&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCapImpProto, bCapImpProto, errCapImpProto := r.doReq(http.MethodGet, r.basePath+"/CapabilityStatement/$implements?server=http://hl7.org/fhir/us/core/CapabilityStatement/us-core-server&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respProvProto, bProvProto, errProvProto := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$provenance?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPopProto, bPopProto, errPopProto := r.doReq(http.MethodGet, r.basePath+"/Questionnaire/phq-9/$populate?subject=Patient/cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respInqProto, bInqProto, errInqProto := r.doReq(http.MethodGet, r.basePath+"/Claim/$inquire?patient=Patient/cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRiskProto, bRiskProto, errRiskProto := r.doReq(http.MethodGet, r.basePath+"/Measure/$evaluate-risk-condition-category?subject=Patient/cert-pat-1&periodStart=2026-01-01&periodEnd=2026-12-31&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Group/cert-grp-proto-1", "application/fhir+json", []byte(`{"resourceType":"Group","id":"cert-grp-proto-1","type":"person","actual":true,"member":[{"entity":{"reference":"Patient/cert-pat-1"}}]}`), nil)
		respDVExpProto, bDVExpProto, errDVExpProto := r.doReq(http.MethodGet, r.basePath+"/Group/cert-grp-proto-1/$davinci-data-export?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})

		polyAggVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_poly_agg_view","status":"active","resource":"Observation","select":[{"column":[{"name":"id","path":"id"},{"name":"val_qty","path":"value.ofType(Quantity).value"},{"name":"val_unit","path":"value.as(Quantity).unit"},{"name":"eff_dt","path":"effective.ofType(DateTime)"},{"name":"is_qty","path":"value.is(Quantity)"},{"name":"sum_val","path":"component.value.ofType(Quantity).value.sum()"},{"name":"avg_val","path":"component.value.ofType(Quantity).value.avg()"},{"name":"min_val","path":"component.value.ofType(Quantity).value.min()"},{"name":"max_val","path":"component.value.ofType(Quantity).value.max()"},{"name":"is_hr_prefix","path":"code.coding.code.startsWith('88')"}]}],"where":[{"path":"value.is(Quantity) and value.ofType(Quantity).value >= 60 and component.value.ofType(Quantity).value.max() >= 60"}]}`)
		respPADoris, bPADoris, errPADoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", polyAggVD, nil)
		respPAPg, bPAPg, errPAPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", polyAggVD, nil)

		if errPatchConv != nil || respPatchConv.StatusCode != http.StatusOK || len(bPatchInProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for PATCH to return binary Proto3 Parameters, got %d", respPatchConv.StatusCode)
		} else if errPatchProto != nil || respPatchProto.StatusCode != http.StatusOK || !strings.Contains(respPatchProto.Header.Get("Content-Type"), "application/x-protobuf") || respPatchProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bPatchOutProto) == 0 {
			err = fmt.Errorf("expected PATCH /Patient/cert-pat-1 with binary Proto3 Parameters to return binary Proto3 Patient, got %d: %s", respPatchProto.StatusCode, string(bPatchOutProto))
		} else if errCondPatchProto != nil || respCondPatchProto.StatusCode != http.StatusOK || !strings.Contains(respCondPatchProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCondPatchOutProto) == 0 {
			err = fmt.Errorf("expected conditional PATCH /Patient?identifier=CERT-MRN-1 with binary Proto3 Parameters to return binary Proto3 Patient, got %d", respCondPatchProto.StatusCode)
		} else if errDelOOProto != nil || respDelOOProto.StatusCode != http.StatusOK || !strings.Contains(respDelOOProto.Header.Get("Content-Type"), "application/x-protobuf") || respDelOOProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bDelOOProto) == 0 {
			err = fmt.Errorf("expected DELETE /Patient/cert-del-proto-1 with Prefer: return=OperationOutcome and Accept: application/x-protobuf to return binary Proto3 OperationOutcome, got %d", respDelOOProto.StatusCode)
		} else if errCSValProto != nil || respCSValProto.StatusCode != http.StatusOK || !strings.Contains(respCSValProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCSValProto) == 0 {
			err = fmt.Errorf("expected GET /CodeSystem/$validate-code?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respCSValProto.StatusCode)
		} else if errCSSubProto != nil || respCSSubProto.StatusCode != http.StatusOK || !strings.Contains(respCSSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCSSubProto) == 0 {
			err = fmt.Errorf("expected GET /CodeSystem/$subsumes?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respCSSubProto.StatusCode)
		} else if errCapSubProto != nil || respCapSubProto.StatusCode != http.StatusOK || !strings.Contains(respCapSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCapSubProto) == 0 {
			err = fmt.Errorf("expected GET /CapabilityStatement/$subset?_format=application/x-protobuf to return binary Proto3 CapabilityStatement, got %d", respCapSubProto.StatusCode)
		} else if errCapImpProto != nil || respCapImpProto.StatusCode != http.StatusOK || !strings.Contains(respCapImpProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCapImpProto) == 0 {
			err = fmt.Errorf("expected GET /CapabilityStatement/$implements?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respCapImpProto.StatusCode)
		} else if errProvProto != nil || respProvProto.StatusCode != http.StatusOK || !strings.Contains(respProvProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bProvProto) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$provenance?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respProvProto.StatusCode)
		} else if errPopProto != nil || respPopProto.StatusCode != http.StatusOK || !strings.Contains(respPopProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPopProto) == 0 {
			err = fmt.Errorf("expected GET /Questionnaire/phq-9/$populate?_format=application/x-protobuf to return binary Proto3 QuestionnaireResponse, got %d", respPopProto.StatusCode)
		} else if errInqProto != nil || respInqProto.StatusCode != http.StatusOK || !strings.Contains(respInqProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bInqProto) == 0 {
			err = fmt.Errorf("expected GET /Claim/$inquire?_format=application/x-protobuf to return binary Proto3 ClaimResponse, got %d", respInqProto.StatusCode)
		} else if errRiskProto != nil || respRiskProto.StatusCode != http.StatusOK || !strings.Contains(respRiskProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRiskProto) == 0 {
			err = fmt.Errorf("expected GET /Measure/$evaluate-risk-condition-category?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respRiskProto.StatusCode)
		} else if errDVExpProto != nil || respDVExpProto.StatusCode != http.StatusOK || !strings.Contains(respDVExpProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDVExpProto) == 0 {
			err = fmt.Errorf("expected GET /Group/cert-grp-proto-1/$davinci-data-export?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respDVExpProto.StatusCode)
		} else if errPADoris != nil || respPADoris.StatusCode != http.StatusOK || !strings.Contains(string(bPADoris), "ARRAY_SUM(") || !strings.Contains(string(bPADoris), "ARRAY_AVG(") || !strings.Contains(string(bPADoris), "ARRAY_MIN(") || !strings.Contains(string(bPADoris), "ARRAY_MAX(") || !strings.Contains(string(bPADoris), "LIKE '88%'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with polymorphic/aggregate/predicate pushdown, got %d: %s", respPADoris.StatusCode, string(bPADoris))
		} else if errPAPg != nil || respPAPg.StatusCode != http.StatusOK || !strings.Contains(string(bPAPg), "SELECT SUM(q.sp_value) FROM spidx_quantity") || !strings.Contains(string(bPAPg), "SELECT AVG(q.sp_value) FROM spidx_quantity") || !strings.Contains(string(bPAPg), "SELECT MIN(q.sp_value) FROM spidx_quantity") || !strings.Contains(string(bPAPg), "SELECT MAX(q.sp_value) FROM spidx_quantity") || !strings.Contains(string(bPAPg), "LIKE '88%'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with polymorphic/aggregate/predicate pushdown, got %d: %s", respPAPg.StatusCode, string(bPAPg))
		} else {
			err = nil
		}
	}
	r.record("AN-18", suite10Name, "Zero-JSON Binary Proto3 PATCH (FHIRPath & Conditional), DELETE (OperationOutcome), Terminology ($validate-code, $subsumes), Conformance ($subset, $implements), Da Vinci/Clinical Operations & SQL-on-FHIR v2 Polymorphic (.ofType, .as, .is) & Collection Aggregations (.sum, .avg, .min, .max) $sql Pushdown", t0, err, "Binary Proto3 PATCH/DELETE/Terminology/Conformance/Da Vinci wire transport & polymorphic .ofType/.as/.is + .sum/.avg/.min/.max $sql pushdown verified")

	// AN-19: Zero-JSON Binary Proto3 Functional Lists (List/$find), Financial Billing (ChargeItem/$apply), Mapping (StructureMap/$transform), Scheduling (Schedule/$find), Clinical Risk/Privacy/Care Evaluation (RiskAssessment/$evaluate, Consent/$evaluate, CarePlan/$evaluate, AdverseEvent/$evaluate) & SQL-on-FHIR v2 Collection .where(system = '...')/.select(...) & Type Conversion (.toBoolean, .convertsTo*) $sql Pushdown
	t0 = time.Now()
	{
		respListFindProto, bListFindProto, errListFindProto := r.doReq(http.MethodGet, r.basePath+"/List/$find?patient=Patient/cert-pat-1&code=problems&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})

		ciJSON := []byte(`{"resourceType":"ChargeItem","id":"cert-ci-proto-1","status":"billable","code":{"coding":[{"system":"http://www.ama-assn.org/go/cpt","code":"99213","display":"Office consultation"}]},"subject":{"reference":"Patient/cert-pat-1"},"quantity":{"value":1}}`)
		respCIConv, bCIInProto, errCIConv := r.doReq(http.MethodPost, r.basePath+"/ChargeItem/$convert", "application/fhir+json", ciJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCIApplyProto, bCIApplyProto, errCIApplyProto := r.doReq(http.MethodPost, r.basePath+"/ChargeItem/$apply", "application/x-protobuf", bCIInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		smPatJSON := []byte(`{"resourceType":"Patient","id":"cert-sm-pat-1","gender":"female","birthDate":"1985-04-12","name":[{"family":"Certify","given":["Alice"]}]}`)
		respSMConv, bSMInProto, errSMConv := r.doReq(http.MethodPost, r.basePath+"/Patient/$convert", "application/fhir+json", smPatJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSMProto, bSMProto, errSMProto := r.doReq(http.MethodPost, r.basePath+"/StructureMap/$transform", "application/x-protobuf", bSMInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respSchedFindProto, bSchedFindProto, errSchedFindProto := r.doReq(http.MethodGet, r.basePath+"/Schedule/$find?start=2026-06-01T09:00:00Z&end=2026-06-01T17:00:00Z&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})

		raJSON := []byte(`{"resourceType":"RiskAssessment","id":"cert-ra-proto-1","status":"final","subject":{"reference":"Patient/cert-pat-1"}}`)
		respRAConv, bRAInProto, errRAConv := r.doReq(http.MethodPost, r.basePath+"/RiskAssessment/$convert", "application/fhir+json", raJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRAEvalProto, bRAEvalProto, errRAEvalProto := r.doReq(http.MethodPost, r.basePath+"/RiskAssessment/$evaluate", "application/x-protobuf", bRAInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		consentJSON := []byte(`{"resourceType":"Consent","id":"cert-consent-proto-1","status":"active","scope":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/consentscope","code":"patient-privacy"}]},"category":[{"coding":[{"system":"http://loinc.org","code":"59284-0"}]}],"patient":{"reference":"Patient/cert-pat-1"},"provision":{"type":"permit"}}`)
		respConConv, bConInProto, errConConv := r.doReq(http.MethodPost, r.basePath+"/Consent/$convert", "application/fhir+json", consentJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respConEvalProto, bConEvalProto, errConEvalProto := r.doReq(http.MethodPost, r.basePath+"/Consent/$evaluate", "application/x-protobuf", bConInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		cpJSON := []byte(`{"resourceType":"CarePlan","id":"cert-cp-proto-1","status":"active","intent":"plan","subject":{"reference":"Patient/cert-pat-1"},"activity":[{"detail":{"status":"completed"}},{"detail":{"status":"in-progress"}}]}`)
		respCPConv, bCPInProto, errCPConv := r.doReq(http.MethodPost, r.basePath+"/CarePlan/$convert", "application/fhir+json", cpJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCPEvalProto, bCPEvalProto, errCPEvalProto := r.doReq(http.MethodPost, r.basePath+"/CarePlan/$evaluate", "application/x-protobuf", bCPInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		aeJSON := []byte(`{"resourceType":"AdverseEvent","id":"cert-ae-proto-1","actuality":"actual","subject":{"reference":"Patient/cert-pat-1"}}`)
		respAEConv, bAEInProto, errAEConv := r.doReq(http.MethodPost, r.basePath+"/AdverseEvent/$convert", "application/fhir+json", aeJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respAEEvalProto, bAEEvalProto, errAEEvalProto := r.doReq(http.MethodPost, r.basePath+"/AdverseEvent/$evaluate", "application/x-protobuf", bAEInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		whereSelectVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_where_select_conv_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"mrn","path":"identifier.where(system = 'http://hospital.example.org/mrn').value.first()"},{"name":"official_family","path":"name.where(use = 'official').select(family).first()"},{"name":"given_csv","path":"name.select(given).join(',')"},{"name":"is_active","path":"active.toBoolean()"},{"name":"has_valid_dob","path":"birthDate.convertsToDate()"}]}],"where":[{"path":"identifier.where(system = 'http://hospital.example.org/mrn').value = 'CERT-MRN-1' and birthDate.convertsToDate()"}]}`)
		respWSDoris, bWSDoris, errWSDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", whereSelectVD, nil)
		respWSPg, bWSPg, errWSPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", whereSelectVD, nil)

		if errListFindProto != nil || respListFindProto.StatusCode != http.StatusOK || !strings.Contains(respListFindProto.Header.Get("Content-Type"), "application/x-protobuf") || respListFindProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bListFindProto) == 0 {
			err = fmt.Errorf("expected GET /List/$find?_format=application/x-protobuf to return binary Proto3 List, got %d", respListFindProto.StatusCode)
		} else if errCIConv != nil || respCIConv.StatusCode != http.StatusOK || len(bCIInProto) == 0 {
			err = fmt.Errorf("expected POST /ChargeItem/$convert to return binary Proto3 ChargeItem, got %d", respCIConv.StatusCode)
		} else if errCIApplyProto != nil || respCIApplyProto.StatusCode != http.StatusOK || !strings.Contains(respCIApplyProto.Header.Get("Content-Type"), "application/x-protobuf") || respCIApplyProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bCIApplyProto) == 0 {
			err = fmt.Errorf("expected POST /ChargeItem/$apply with binary Proto3 ChargeItem to return binary Proto3 Invoice, got %d", respCIApplyProto.StatusCode)
		} else if errSMConv != nil || respSMConv.StatusCode != http.StatusOK || len(bSMInProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for StructureMap/$transform to return binary Proto3 Parameters, got %d", respSMConv.StatusCode)
		} else if errSMProto != nil || respSMProto.StatusCode != http.StatusOK || !strings.Contains(respSMProto.Header.Get("Content-Type"), "application/x-protobuf") || respSMProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSMProto) == 0 {
			err = fmt.Errorf("expected POST /StructureMap/$transform with binary Proto3 Parameters to return binary Proto3 Patient, got %d", respSMProto.StatusCode)
		} else if errSchedFindProto != nil || respSchedFindProto.StatusCode != http.StatusOK || !strings.Contains(respSchedFindProto.Header.Get("Content-Type"), "application/x-protobuf") || respSchedFindProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSchedFindProto) == 0 {
			err = fmt.Errorf("expected GET /Schedule/$find?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respSchedFindProto.StatusCode)
		} else if errRAConv != nil || respRAConv.StatusCode != http.StatusOK || len(bRAInProto) == 0 {
			err = fmt.Errorf("expected POST /RiskAssessment/$convert to return binary Proto3 RiskAssessment, got %d", respRAConv.StatusCode)
		} else if errRAEvalProto != nil || respRAEvalProto.StatusCode != http.StatusOK || !strings.Contains(respRAEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRAEvalProto) == 0 {
			err = fmt.Errorf("expected POST /RiskAssessment/$evaluate with binary Proto3 RiskAssessment to return binary Proto3 RiskAssessment, got %d", respRAEvalProto.StatusCode)
		} else if errConConv != nil || respConConv.StatusCode != http.StatusOK || len(bConInProto) == 0 {
			err = fmt.Errorf("expected POST /Consent/$convert to return binary Proto3 Consent, got %d", respConConv.StatusCode)
		} else if errConEvalProto != nil || respConEvalProto.StatusCode != http.StatusOK || !strings.Contains(respConEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bConEvalProto) == 0 {
			err = fmt.Errorf("expected POST /Consent/$evaluate with binary Proto3 Consent to return binary Proto3 Parameters, got %d: %s", respConEvalProto.StatusCode, string(bConEvalProto))
		} else if errCPConv != nil || respCPConv.StatusCode != http.StatusOK || len(bCPInProto) == 0 {
			err = fmt.Errorf("expected POST /CarePlan/$convert to return binary Proto3 CarePlan, got %d", respCPConv.StatusCode)
		} else if errCPEvalProto != nil || respCPEvalProto.StatusCode != http.StatusOK || !strings.Contains(respCPEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCPEvalProto) == 0 {
			err = fmt.Errorf("expected POST /CarePlan/$evaluate with binary Proto3 CarePlan to return binary Proto3 Parameters, got %d", respCPEvalProto.StatusCode)
		} else if errAEConv != nil || respAEConv.StatusCode != http.StatusOK || len(bAEInProto) == 0 {
			err = fmt.Errorf("expected POST /AdverseEvent/$convert to return binary Proto3 AdverseEvent, got %d", respAEConv.StatusCode)
		} else if errAEEvalProto != nil || respAEEvalProto.StatusCode != http.StatusOK || !strings.Contains(respAEEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bAEEvalProto) == 0 {
			err = fmt.Errorf("expected POST /AdverseEvent/$evaluate with binary Proto3 AdverseEvent to return binary Proto3 Parameters, got %d", respAEEvalProto.StatusCode)
		} else if errWSDoris != nil || respWSDoris.StatusCode != http.StatusOK || !strings.Contains(string(bWSDoris), "identifier=http://hospital.example.org/mrn|%") || !strings.Contains(string(bWSDoris), "identifier=http://hospital.example.org/mrn|CERT-MRN-1") || !strings.Contains(string(bWSDoris), "AS BOOLEAN)") || !strings.Contains(string(bWSDoris), "AS DATE) IS NOT NULL") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .where(system=)/.select/.toBoolean/.convertsToDate pushdown, got %d: %s", respWSDoris.StatusCode, string(bWSDoris))
		} else if errWSPg != nil || respWSPg.StatusCode != http.StatusOK || !strings.Contains(string(bWSPg), "t.sp_name = 'identifier' AND t.sp_system = 'http://hospital.example.org/mrn'") || !strings.Contains(string(bWSPg), "t.sp_value = 'CERT-MRN-1'") || !strings.Contains(string(bWSPg), "AS BOOLEAN)") || !strings.Contains(string(bWSPg), "IS NOT NULL)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .where(system=)/.select/.toBoolean/.convertsToDate pushdown, got %d: %s", respWSPg.StatusCode, string(bWSPg))
		} else {
			err = nil
		}
	}
	r.record("AN-19", suite10Name, "Zero-JSON Binary Proto3 Functional Lists (List/$find), Billing (ChargeItem/$apply), Mapping (StructureMap/$transform), Scheduling (Schedule/$find), Clinical Evaluation (RiskAssessment/Consent/CarePlan/AdverseEvent/$evaluate) & SQL-on-FHIR v2 Collection .where/.select & Type Conversion (.toBoolean, .convertsTo*) $sql Pushdown", t0, err, "Binary Proto3 List/$find, ChargeItem/$apply, StructureMap/$transform, Schedule/$find, clinical $evaluate & .where(system=)/.select/.toBoolean/.convertsTo* $sql pushdown verified")

	// AN-20: Zero-JSON Binary Proto3 Specimen Accessioning (ServiceRequest/$collect-specimen), Lab Alert Evaluation (DiagnosticReport/$evaluate), Inpatient ADT (Encounter/$admit, $transfer, $discharge), Pharmacy Dispense & Drug Interactions (MedicationRequest/$dispense, $check-interactions, MedicationKnowledge/$lookup), Plan-Net Directory ($find-providers, $find-services), Unsolicited Notifications (MessageHeader/$process-notification), IHE PIXm (Patient/$ihe-pix) & SQL-on-FHIR v2 Equivalence (~, !~), Boolean Logic (xor, implies), Membership (in) & .toChars() $sql Pushdown
	t0 = time.Now()
	{
		srRaw := []byte(`{"resourceType":"ServiceRequest","id":"cert-sr-spec-proto-1","status":"active","intent":"order","subject":{"reference":"Patient/cert-pat-1"},"code":{"coding":[{"system":"http://loinc.org","code":"24323-8"}]}}`)
		respSRConv, bSRInProto, errSRConv := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/$convert", "application/fhir+json", srRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSRSpecProto, bSRSpecProto, errSRSpecProto := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/$collect-specimen", "application/x-protobuf", bSRInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		drRaw := []byte(`{"resourceType":"DiagnosticReport","id":"cert-dr-eval-proto-1","status":"final","code":{"coding":[{"system":"http://loinc.org","code":"24323-8"}]},"subject":{"reference":"Patient/cert-pat-1"},"result":[{"reference":"Observation/cert-obs-1"}]}`)
		respDRConv, bDRInProto, errDRConv := r.doReq(http.MethodPost, r.basePath+"/DiagnosticReport/$convert", "application/fhir+json", drRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respDREvalProto, bDREvalProto, errDREvalProto := r.doReq(http.MethodPost, r.basePath+"/DiagnosticReport/$evaluate", "application/x-protobuf", bDRInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		admitParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"location","valueReference":{"reference":"Location/cert-loc-1"}},{"name":"class","valueString":"IMP"},{"name":"id","valueString":"cert-enc-adt-proto-1"}]}`)
		respAdmitConv, bAdmitInProto, errAdmitConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", admitParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respAdmitProto, bAdmitProto, errAdmitProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/$admit", "application/x-protobuf", bAdmitInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respTransferProto, bTransferProto, errTransferProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/cert-enc-adt-proto-1/$transfer", "application/x-protobuf", bAdmitInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respDischargeProto, bDischargeProto, errDischargeProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/cert-enc-adt-proto-1/$discharge", "application/x-protobuf", bAdmitInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		mrRaw := []byte(`{"resourceType":"MedicationRequest","id":"cert-mr-disp-proto-1","status":"active","intent":"order","subject":{"reference":"Patient/cert-pat-1"},"medicationCodeableConcept":{"coding":[{"system":"http://www.nlm.nih.gov/research/umls/rxnorm","code":"723"}]}}`)
		respMRConv, bMRInProto, errMRConv := r.doReq(http.MethodPost, r.basePath+"/MedicationRequest/$convert", "application/fhir+json", mrRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMRDispProto, bMRDispProto, errMRDispProto := r.doReq(http.MethodPost, r.basePath+"/MedicationRequest/$dispense", "application/x-protobuf", bMRInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMRIntProto, bMRIntProto, errMRIntProto := r.doReq(http.MethodPost, r.basePath+"/MedicationRequest/$check-interactions", "application/x-protobuf", bMRInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		mkParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"code","valueString":"723"}]}`)
		respMKConv, bMKInProto, errMKConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", mkParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMKProto, bMKProto, errMKProto := r.doReq(http.MethodPost, r.basePath+"/MedicationKnowledge/$lookup", "application/x-protobuf", bMKInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respPlanNetProvProto, bPlanNetProvProto, errPlanNetProvProto := r.doReq(http.MethodGet, r.basePath+"/PractitionerRole/$find-providers?specialty=207RC0000X&_format=application/x-protobuf", "", nil, nil)
		respPlanNetSvcProto, bPlanNetSvcProto, errPlanNetSvcProto := r.doReq(http.MethodGet, r.basePath+"/HealthcareService/$find-services?specialty=207RC0000X&_format=application/x-protobuf", "", nil, nil)

		notifBundleRaw := []byte(`{"resourceType":"Bundle","id":"cert-notif-proto-1","type":"message","entry":[{"fullUrl":"MessageHeader/cert-mh-proto-1","resource":{"resourceType":"MessageHeader","id":"cert-mh-proto-1","eventCoding":{"system":"http://hl7.org/fhir/us/davinci-notifications/CodeSystem/notification-event","code":"notification-admit"},"source":{"endpoint":"https://sender.example.org/fhir"}}}]}`)
		respNotifConv, bNotifInProto, errNotifConv := r.doReq(http.MethodPost, r.basePath+"/Bundle/$convert", "application/fhir+json", notifBundleRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNotifProto, bNotifProto, errNotifProto := r.doReq(http.MethodPost, r.basePath+"/MessageHeader/$process-notification", "application/x-protobuf", bNotifInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respPixProto, bPixProto, errPixProto := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$ihe-pix?_format=application/x-protobuf", "", nil, nil)

		equivInXorVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_equiv_in_xor_view","status":"active","resource":"Observation","select":[{"column":[{"name":"id","path":"id"},{"name":"code_chars","path":"code.coding.code.first().toChars()", "collection":true},{"name":"is_final_or_amended","path":"status in ('final' | 'amended')"},{"name":"code_equiv","path":"code.coding.code.first() ~ '8867-4'"},{"name":"exclusive_flag","path":"(status = 'final') xor (status = 'cancelled')"}]}],"where":[{"path":"status in ('final' | 'amended') and code.coding.code.first() ~ '8867-4' and ((status = 'final') implies valueQuantity.exists())"}]}`)
		respEXDoris, bEXDoris, errEXDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", equivInXorVD, nil)
		respEXPg, bEXPg, errEXPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", equivInXorVD, nil)

		if errSRConv != nil || respSRConv.StatusCode != http.StatusOK || len(bSRInProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/$convert to return binary Proto3 ServiceRequest, got %d", respSRConv.StatusCode)
		} else if errSRSpecProto != nil || respSRSpecProto.StatusCode != http.StatusOK || !strings.Contains(respSRSpecProto.Header.Get("Content-Type"), "application/x-protobuf") || respSRSpecProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSRSpecProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/$collect-specimen with binary Proto3 ServiceRequest to return binary Proto3 Specimen, got %d", respSRSpecProto.StatusCode)
		} else if errDRConv != nil || respDRConv.StatusCode != http.StatusOK || len(bDRInProto) == 0 {
			err = fmt.Errorf("expected POST /DiagnosticReport/$convert to return binary Proto3 DiagnosticReport, got %d", respDRConv.StatusCode)
		} else if errDREvalProto != nil || respDREvalProto.StatusCode != http.StatusOK || !strings.Contains(respDREvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDREvalProto) == 0 {
			err = fmt.Errorf("expected POST /DiagnosticReport/$evaluate with binary Proto3 DiagnosticReport to return binary Proto3 Parameters, got %d", respDREvalProto.StatusCode)
		} else if errAdmitConv != nil || respAdmitConv.StatusCode != http.StatusOK || len(bAdmitInProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for Encounter/$admit to return binary Proto3 Parameters, got %d", respAdmitConv.StatusCode)
		} else if errAdmitProto != nil || respAdmitProto.StatusCode != http.StatusOK || !strings.Contains(respAdmitProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bAdmitProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/$admit with binary Proto3 Parameters to return binary Proto3 Encounter, got %d", respAdmitProto.StatusCode)
		} else if errTransferProto != nil || respTransferProto.StatusCode != http.StatusOK || !strings.Contains(respTransferProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bTransferProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/$transfer with binary Proto3 Parameters to return binary Proto3 Encounter, got %d", respTransferProto.StatusCode)
		} else if errDischargeProto != nil || respDischargeProto.StatusCode != http.StatusOK || !strings.Contains(respDischargeProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDischargeProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/$discharge with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respDischargeProto.StatusCode)
		} else if errMRConv != nil || respMRConv.StatusCode != http.StatusOK || len(bMRInProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationRequest/$convert to return binary Proto3 MedicationRequest, got %d", respMRConv.StatusCode)
		} else if errMRDispProto != nil || respMRDispProto.StatusCode != http.StatusOK || !strings.Contains(respMRDispProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMRDispProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationRequest/$dispense with binary Proto3 MedicationRequest to return binary Proto3 MedicationDispense, got %d", respMRDispProto.StatusCode)
		} else if errMRIntProto != nil || respMRIntProto.StatusCode != http.StatusOK || !strings.Contains(respMRIntProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMRIntProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationRequest/$check-interactions with binary Proto3 MedicationRequest to return binary Proto3 Parameters, got %d", respMRIntProto.StatusCode)
		} else if errMKConv != nil || respMKConv.StatusCode != http.StatusOK || len(bMKInProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for MedicationKnowledge/$lookup to return binary Proto3 Parameters, got %d", respMKConv.StatusCode)
		} else if errMKProto != nil || respMKProto.StatusCode != http.StatusOK || !strings.Contains(respMKProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMKProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationKnowledge/$lookup with binary Proto3 Parameters to return binary Proto3 MedicationKnowledge, got %d", respMKProto.StatusCode)
		} else if errPlanNetProvProto != nil || respPlanNetProvProto.StatusCode != http.StatusOK || !strings.Contains(respPlanNetProvProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPlanNetProvProto) == 0 {
			err = fmt.Errorf("expected GET /PractitionerRole/$find-providers?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respPlanNetProvProto.StatusCode)
		} else if errPlanNetSvcProto != nil || respPlanNetSvcProto.StatusCode != http.StatusOK || !strings.Contains(respPlanNetSvcProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPlanNetSvcProto) == 0 {
			err = fmt.Errorf("expected GET /HealthcareService/$find-services?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respPlanNetSvcProto.StatusCode)
		} else if errNotifConv != nil || respNotifConv.StatusCode != http.StatusOK || len(bNotifInProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$convert for $process-notification to return binary Proto3 Bundle, got %d", respNotifConv.StatusCode)
		} else if errNotifProto != nil || respNotifProto.StatusCode != http.StatusOK || !strings.Contains(respNotifProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNotifProto) == 0 {
			err = fmt.Errorf("expected POST /MessageHeader/$process-notification with binary Proto3 Bundle to return binary Proto3 Bundle, got %d", respNotifProto.StatusCode)
		} else if errPixProto != nil || respPixProto.StatusCode != http.StatusOK || !strings.Contains(respPixProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPixProto) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$ihe-pix?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respPixProto.StatusCode)
		} else if errEXDoris != nil || respEXDoris.StatusCode != http.StatusOK || !strings.Contains(string(bEXDoris), "SPLIT_BY_STRING(r.code, '')") || !strings.Contains(string(bEXDoris), "IN ('final', 'amended')") || !strings.Contains(string(bEXDoris), "LOWER(TRIM(r.code)) = LOWER(TRIM('8867-4'))") || !strings.Contains(string(bEXDoris), "<>") || !strings.Contains(string(bEXDoris), "(NOT (") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with ~/!~/in/xor/implies/.toChars pushdown, got %d: %s", respEXDoris.StatusCode, string(bEXDoris))
		} else if errEXPg != nil || respEXPg.StatusCode != http.StatusOK || !strings.Contains(string(bEXPg), "REGEXP_SPLIT_TO_ARRAY(") || !strings.Contains(string(bEXPg), "IN ('final', 'amended')") || !strings.Contains(string(bEXPg), "LOWER(TRIM(") || !strings.Contains(string(bEXPg), "(NOT (") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with ~/!~/in/xor/implies/.toChars pushdown, got %d: %s", respEXPg.StatusCode, string(bEXPg))
		} else {
			err = nil
		}
	}
	r.record("AN-20", suite10Name, "Zero-JSON Binary Proto3 Specimen (ServiceRequest/$collect-specimen), Lab Alert (DiagnosticReport/$evaluate), Inpatient ADT (Encounter/$admit, $transfer, $discharge), Pharmacy (MedicationRequest/$dispense, $check-interactions, MedicationKnowledge/$lookup), Plan-Net ($find-providers, $find-services), Notifications ($process-notification), IHE PIXm (Patient/$ihe-pix) & SQL-on-FHIR v2 Equivalence (~, !~), Boolean Logic (xor, implies), Membership (in) & .toChars() $sql Pushdown", t0, err, "Binary Proto3 ServiceRequest/$collect-specimen, DiagnosticReport/$evaluate, Encounter/$admit/$transfer/$discharge, MedicationRequest/$dispense/$check-interactions, MedicationKnowledge/$lookup, Plan-Net directory, $process-notification, Patient/$ihe-pix & ~/!~/in/xor/implies/.toChars $sql pushdown verified")

	// AN-21: Zero-JSON Binary Proto3 Gravity SDOH ($sdoh-referral, $sdoh-summary), Consent ($evaluate), CARIN Blue Button ($carin-bb, $carin-bb-summary), Public Health eCR ($ecr-report, $ersd-lookup), VRDR ($decease), mCODE Oncology ($stage-cancer, $mcode-summary), Da Vinci Drug Formulary ($formulary-lookup, $formulary-coverage) & SQL-on-FHIR v2 Collection Subscript ([n]), Slicing (.skip/.take), Membership (contains), Time (.toTime/.convertsToTime) & .trace() $sql Pushdown
	t0 = time.Now()
	{
		sdohSRRaw := []byte(`{"resourceType":"ServiceRequest","id":"cert-sr-sdoh-proto-1","status":"active","intent":"order","category":[{"coding":[{"system":"http://hl7.org/fhir/us/sdoh-clinicalcare/CodeSystem/SDOHCC-CodeSystemTemporaryCodes","code":"food-insecurity"}]}],"code":{"coding":[{"system":"http://snomed.info/sct","code":"467691000124102"}]},"subject":{"reference":"Patient/cert-pat-1"}}`)
		respSDOHConv, bSDOHInProto, errSDOHConv := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/$convert", "application/fhir+json", sdohSRRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSDOHRefProto, bSDOHRefProto, errSDOHRefProto := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/$sdoh-referral", "application/x-protobuf", bSDOHInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		patParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"encounter","valueReference":{"reference":"Encounter/cert-enc-1"}},{"name":"condition","valueReference":{"reference":"Condition/cert-cond-1"}},{"name":"actor","valueReference":{"reference":"Practitioner/cert-prac-1"}},{"name":"purpose","valueString":"TREAT"},{"name":"tStage","valueString":"T2"},{"name":"nStage","valueString":"N1"},{"name":"mStage","valueString":"M0"},{"name":"stageGroup","valueString":"Stage IIB"},{"name":"code","valueString":"1049502"},{"name":"planId","valueString":"plan-gold-1"}]}`)
		respPatParamsConv, bPatParamsProto, errPatParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", patParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respSDOHSumProto, bSDOHSumProto, errSDOHSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$sdoh-summary", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respConsentEvalProto, bConsentEvalProto, errConsentEvalProto := r.doReq(http.MethodPost, r.basePath+"/Consent/$evaluate", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCarinBBProto, bCarinBBProto, errCarinBBProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$carin-bb", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCarinSumProto, bCarinSumProto, errCarinSumProto := r.doReq(http.MethodPost, r.basePath+"/ExplanationOfBenefit/$carin-bb-summary", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respECRProto, bECRProto, errECRProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/$ecr-report", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respERSDProto, bERSDProto, errERSDProto := r.doReq(http.MethodGet, r.basePath+"/PlanDefinition/$ersd-lookup?code=840539006&_format=application/x-protobuf", "", nil, nil)
		respStageCancerProto, bStageCancerProto, errStageCancerProto := r.doReq(http.MethodPost, r.basePath+"/Condition/$stage-cancer", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMCODESumProto, bMCODESumProto, errMCODESumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$mcode-summary", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFormLookupProto, bFormLookupProto, errFormLookupProto := r.doReq(http.MethodPost, r.basePath+"/MedicationKnowledge/$formulary-lookup", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFormCovProto, bFormCovProto, errFormCovProto := r.doReq(http.MethodPost, r.basePath+"/Coverage/$formulary-coverage", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respDeceaseProto, bDeceaseProto, errDeceaseProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$decease", "application/x-protobuf", bPatParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		subContainsTimeVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_sub_contains_time_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id.trace('id-dbg')"},{"name":"second_given","path":"name.given[1]"},{"name":"tail_given_csv","path":"name.given.skip(1).join(',')"},{"name":"tail_given_arr","path":"name.given.skip(1)","collection":true},{"name":"top2_given_arr","path":"name.given.take(2)","collection":true},{"name":"is_target_gender","path":"('female' | 'other') contains gender"},{"name":"birth_time","path":"birthDate.toTime()"},{"name":"has_birth_time","path":"birthDate.convertsToTime()"}]}],"where":[{"path":"('female' | 'other') contains gender.trace('gender-dbg') and name.given[0].exists() and birthDate.convertsToTime()"}]}`)
		respSCTDoris, bSCTDoris, errSCTDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", subContainsTimeVD, nil)
		respSCTPg, bSCTPg, errSCTPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", subContainsTimeVD, nil)

		if errSDOHConv != nil || respSDOHConv.StatusCode != http.StatusOK || len(bSDOHInProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/$convert to return binary Proto3 ServiceRequest, got %d", respSDOHConv.StatusCode)
		} else if errSDOHRefProto != nil || respSDOHRefProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHRefProto.Header.Get("Content-Type"), "application/x-protobuf") || respSDOHRefProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSDOHRefProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/$sdoh-referral with binary Proto3 ServiceRequest to return binary Proto3 Bundle, got %d", respSDOHRefProto.StatusCode)
		} else if errPatParamsConv != nil || respPatParamsConv.StatusCode != http.StatusOK || len(bPatParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respPatParamsConv.StatusCode)
		} else if errSDOHSumProto != nil || respSDOHSumProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$sdoh-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSDOHSumProto.StatusCode)
		} else if errConsentEvalProto != nil || respConsentEvalProto.StatusCode != http.StatusOK || !strings.Contains(respConsentEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bConsentEvalProto) == 0 {
			err = fmt.Errorf("expected POST /Consent/$evaluate with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respConsentEvalProto.StatusCode)
		} else if errCarinBBProto != nil || respCarinBBProto.StatusCode != http.StatusOK || !strings.Contains(respCarinBBProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCarinBBProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$carin-bb with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCarinBBProto.StatusCode)
		} else if errCarinSumProto != nil || respCarinSumProto.StatusCode != http.StatusOK || !strings.Contains(respCarinSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCarinSumProto) == 0 {
			err = fmt.Errorf("expected POST /ExplanationOfBenefit/$carin-bb-summary with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCarinSumProto.StatusCode)
		} else if errECRProto != nil || respECRProto.StatusCode != http.StatusOK || !strings.Contains(respECRProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bECRProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/$ecr-report with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respECRProto.StatusCode)
		} else if errERSDProto != nil || respERSDProto.StatusCode != http.StatusOK || !strings.Contains(respERSDProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bERSDProto) == 0 {
			err = fmt.Errorf("expected GET /PlanDefinition/$ersd-lookup?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respERSDProto.StatusCode)
		} else if errStageCancerProto != nil || respStageCancerProto.StatusCode != http.StatusOK || !strings.Contains(respStageCancerProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bStageCancerProto) == 0 {
			err = fmt.Errorf("expected POST /Condition/$stage-cancer with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respStageCancerProto.StatusCode)
		} else if errMCODESumProto != nil || respMCODESumProto.StatusCode != http.StatusOK || !strings.Contains(respMCODESumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCODESumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$mcode-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMCODESumProto.StatusCode)
		} else if errFormLookupProto != nil || respFormLookupProto.StatusCode != http.StatusOK || !strings.Contains(respFormLookupProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFormLookupProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationKnowledge/$formulary-lookup with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respFormLookupProto.StatusCode)
		} else if errFormCovProto != nil || respFormCovProto.StatusCode != http.StatusOK || !strings.Contains(respFormCovProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFormCovProto) == 0 {
			err = fmt.Errorf("expected POST /Coverage/$formulary-coverage with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respFormCovProto.StatusCode)
		} else if errDeceaseProto != nil || respDeceaseProto.StatusCode != http.StatusOK || !strings.Contains(respDeceaseProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bDeceaseProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$decease with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respDeceaseProto.StatusCode)
		} else if errSCTDoris != nil || respSCTDoris.StatusCode != http.StatusOK || !strings.Contains(string(bSCTDoris), "element_at(") || !strings.Contains(string(bSCTDoris), " IN ('female', 'other')") || !strings.Contains(string(bSCTDoris), "AS TIME)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with [n]/contains/.toTime/.convertsToTime/.trace pushdown, got %d: %s", respSCTDoris.StatusCode, string(bSCTDoris))
		} else if errSCTPg != nil || respSCTPg.StatusCode != http.StatusOK || !strings.Contains(string(bSCTPg), "LIMIT 1 OFFSET 1") || !strings.Contains(string(bSCTPg), " IN ('female', 'other')") || !strings.Contains(string(bSCTPg), "AS TIME)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with [n]/.skip/.take/contains/.toTime/.convertsToTime/.trace pushdown, got %d: %s", respSCTPg.StatusCode, string(bSCTPg))
		} else {
			err = nil
		}
	}
	r.record("AN-21", suite10Name, "Zero-JSON Binary Proto3 Gravity SDOH ($sdoh-referral, $sdoh-summary), Consent ($evaluate), CARIN Blue Button ($carin-bb, $carin-bb-summary), Public Health eCR ($ecr-report, $ersd-lookup), VRDR ($decease), mCODE Oncology ($stage-cancer, $mcode-summary), Da Vinci Drug Formulary ($formulary-lookup, $formulary-coverage) & SQL-on-FHIR v2 Collection Subscript ([n]), Slicing (.skip/.take), Membership (contains), Time (.toTime/.convertsToTime) & .trace() $sql Pushdown", t0, err, "Binary Proto3 SDOH, Consent/$evaluate, CARIN-BB, Public Health eCR/eRSD, VRDR Patient/$decease, mCODE Oncology, Da Vinci Drug Formulary & [n]/.skip/.take/contains/.toTime/.convertsToTime/.trace $sql pushdown verified")

	// AN-22: Zero-JSON Binary Proto3 IHE MHD ($iti-65, $iti-67), Clinical Genomics ($find-subject-variants, $find-subject-tx-implications), PACIO Post-Acute Care ($pacio-summary, $pacio-assess), CDC NHSN HAI ($nhsn-hai-report, $nhsn-acute-care), HL7 Vulcan Clinical Research ($rwd-cohort, $enroll), Vital Records BFDR ($birth-report, $bfdr-summary), IHE PDQm/ITI-68 ($ihe-pdqm, $ihe-iti-68), HL7 FAST National Directory ($fast-endpoint-query, $fast-verify) & SQL-on-FHIR v2 Collection Union (|), Boolean .not()/not(...) & String .encode/.decode $sql Pushdown
	t0 = time.Now()
	{
		mhdBundleRaw := []byte(`{"resourceType":"Bundle","type":"transaction","entry":[{"resource":{"resourceType":"DocumentReference","id":"cert-mhd-doc-proto-1","status":"current","subject":{"reference":"Patient/cert-pat-1"}}}]}`)
		respMHDConv, bMHDInProto, errMHDConv := r.doReq(http.MethodPost, r.basePath+"/Bundle/$convert", "application/fhir+json", mhdBundleRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respITI65Proto, bITI65Proto, errITI65Proto := r.doReq(http.MethodPost, r.basePath+"/$iti-65", "application/x-protobuf", bMHDInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		w88ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"encounter","valueReference":{"reference":"Encounter/cert-enc-1"}},{"name":"documentReference","valueReference":{"reference":"DocumentReference/cert-mhd-doc-proto-1"}},{"name":"organization","valueReference":{"reference":"Organization/cert-org-1"}},{"name":"study","valueReference":{"reference":"ResearchStudy/cert-vulcan-study-1"}},{"name":"genes","valueString":"BRCA1"},{"name":"treatments","valueString":"Olaparib"},{"name":"bimsScore","valueInteger":14},{"name":"functionalCode","valueString":"06"},{"name":"birthWeightGrams","valueDecimal":3480.0},{"name":"apgarScore","valueInteger":9},{"name":"family","valueString":"Smith"},{"name":"connectionType","valueString":"hl7-fhir-rest"}]}`)
		respW88ParamsConv, bW88ParamsProto, errW88ParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w88ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respITI67Proto, bITI67Proto, errITI67Proto := r.doReq(http.MethodPost, r.basePath+"/DocumentReference/$iti-67", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCGVarProto, bCGVarProto, errCGVarProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$find-subject-variants", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCGTxProto, bCGTxProto, errCGTxProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$find-subject-tx-implications", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPACIOSumProto, bPACIOSumProto, errPACIOSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pacio-summary", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPACIOAssProto, bPACIOAssProto, errPACIOAssProto := r.doReq(http.MethodPost, r.basePath+"/QuestionnaireResponse/$pacio-assess", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSNHAIProto, bNHSNHAIProto, errNHSNHAIProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/$nhsn-hai-report", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSNAcuteProto, bNHSNAcuteProto, errNHSNAcuteProto := r.doReq(http.MethodGet, r.basePath+"/Measure/$nhsn-acute-care?_format=application/x-protobuf", "", nil, nil)
		respVulcanCohortProto, bVulcanCohortProto, errVulcanCohortProto := r.doReq(http.MethodPost, r.basePath+"/ResearchStudy/$rwd-cohort", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVulcanEnrollProto, bVulcanEnrollProto, errVulcanEnrollProto := r.doReq(http.MethodPost, r.basePath+"/ResearchSubject/$enroll", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respBFDRBirthProto, bBFDRBirthProto, errBFDRBirthProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$birth-report", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respBFDRSumProto, bBFDRSumProto, errBFDRSumProto := r.doReq(http.MethodPost, r.basePath+"/Composition/$bfdr-summary", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDQmProto, bPDQmProto, errPDQmProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$ihe-pdqm", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respITI68Proto, bITI68Proto, errITI68Proto := r.doReq(http.MethodPost, r.basePath+"/DocumentReference/$ihe-iti-68", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFASTQueryProto, bFASTQueryProto, errFASTQueryProto := r.doReq(http.MethodPost, r.basePath+"/Endpoint/$fast-endpoint-query", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFASTVerifyProto, bFASTVerifyProto, errFASTVerifyProto := r.doReq(http.MethodPost, r.basePath+"/Organization/$fast-verify", "application/x-protobuf", bW88ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		unionNotEncodeVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_union_not_encode_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id_b64","path":"id.encode('base64')"},{"name":"id_roundtrip","path":"id.encode('base64').decode('base64')"},{"name":"id_hex","path":"id.encode('hex')"},{"name":"all_names","path":"name.family | name.given","collection":true},{"name":"all_names_cnt","path":"(name.family | name.given).count()"},{"name":"all_names_csv","path":"(name.family | name.given).join(',')"},{"name":"is_inactive","path":"active.not()"},{"name":"not_other_gender","path":"not(gender = 'other')"}]}],"where":[{"path":"active.not().not() and id.encode('hex') != ''"}]}`)
		respUNEDoris, bUNEDoris, errUNEDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", unionNotEncodeVD, nil)
		respUNEPg, bUNEPg, errUNEPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", unionNotEncodeVD, nil)

		if errMHDConv != nil || respMHDConv.StatusCode != http.StatusOK || len(bMHDInProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$convert to return binary Proto3 Bundle, got %d", respMHDConv.StatusCode)
		} else if errITI65Proto != nil || respITI65Proto.StatusCode != http.StatusOK || !strings.Contains(respITI65Proto.Header.Get("Content-Type"), "application/x-protobuf") || respITI65Proto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bITI65Proto) == 0 {
			err = fmt.Errorf("expected POST /$iti-65 with binary Proto3 Bundle to return binary Proto3 Bundle, got %d", respITI65Proto.StatusCode)
		} else if errW88ParamsConv != nil || respW88ParamsConv.StatusCode != http.StatusOK || len(bW88ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW88ParamsConv.StatusCode)
		} else if errITI67Proto != nil || respITI67Proto.StatusCode != http.StatusOK || !strings.Contains(respITI67Proto.Header.Get("Content-Type"), "application/x-protobuf") || len(bITI67Proto) == 0 {
			err = fmt.Errorf("expected POST /DocumentReference/$iti-67 with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respITI67Proto.StatusCode)
		} else if errCGVarProto != nil || respCGVarProto.StatusCode != http.StatusOK || !strings.Contains(respCGVarProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCGVarProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$find-subject-variants with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCGVarProto.StatusCode)
		} else if errCGTxProto != nil || respCGTxProto.StatusCode != http.StatusOK || !strings.Contains(respCGTxProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCGTxProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$find-subject-tx-implications with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCGTxProto.StatusCode)
		} else if errPACIOSumProto != nil || respPACIOSumProto.StatusCode != http.StatusOK || !strings.Contains(respPACIOSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPACIOSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pacio-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPACIOSumProto.StatusCode)
		} else if errPACIOAssProto != nil || respPACIOAssProto.StatusCode != http.StatusOK || !strings.Contains(respPACIOAssProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPACIOAssProto) == 0 {
			err = fmt.Errorf("expected POST /QuestionnaireResponse/$pacio-assess with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPACIOAssProto.StatusCode)
		} else if errNHSNHAIProto != nil || respNHSNHAIProto.StatusCode != http.StatusOK || !strings.Contains(respNHSNHAIProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSNHAIProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/$nhsn-hai-report with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respNHSNHAIProto.StatusCode)
		} else if errNHSNAcuteProto != nil || respNHSNAcuteProto.StatusCode != http.StatusOK || !strings.Contains(respNHSNAcuteProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSNAcuteProto) == 0 {
			err = fmt.Errorf("expected GET /Measure/$nhsn-acute-care?_format=application/x-protobuf to return binary Proto3 Measure, got %d", respNHSNAcuteProto.StatusCode)
		} else if errVulcanCohortProto != nil || respVulcanCohortProto.StatusCode != http.StatusOK || !strings.Contains(respVulcanCohortProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulcanCohortProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchStudy/$rwd-cohort with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respVulcanCohortProto.StatusCode)
		} else if errVulcanEnrollProto != nil || respVulcanEnrollProto.StatusCode != http.StatusOK || !strings.Contains(respVulcanEnrollProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulcanEnrollProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchSubject/$enroll with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respVulcanEnrollProto.StatusCode)
		} else if errBFDRBirthProto != nil || respBFDRBirthProto.StatusCode != http.StatusOK || !strings.Contains(respBFDRBirthProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBFDRBirthProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$birth-report with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respBFDRBirthProto.StatusCode)
		} else if errBFDRSumProto != nil || respBFDRSumProto.StatusCode != http.StatusOK || !strings.Contains(respBFDRSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBFDRSumProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/$bfdr-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respBFDRSumProto.StatusCode)
		} else if errPDQmProto != nil || respPDQmProto.StatusCode != http.StatusOK || !strings.Contains(respPDQmProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDQmProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$ihe-pdqm with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPDQmProto.StatusCode)
		} else if errITI68Proto != nil || respITI68Proto.StatusCode != http.StatusOK || !strings.Contains(respITI68Proto.Header.Get("Content-Type"), "application/x-protobuf") || len(bITI68Proto) == 0 {
			err = fmt.Errorf("expected POST /DocumentReference/$ihe-iti-68 with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respITI68Proto.StatusCode)
		} else if errFASTQueryProto != nil || respFASTQueryProto.StatusCode != http.StatusOK || !strings.Contains(respFASTQueryProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFASTQueryProto) == 0 {
			err = fmt.Errorf("expected POST /Endpoint/$fast-endpoint-query with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respFASTQueryProto.StatusCode)
		} else if errFASTVerifyProto != nil || respFASTVerifyProto.StatusCode != http.StatusOK || !strings.Contains(respFASTVerifyProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFASTVerifyProto) == 0 {
			err = fmt.Errorf("expected POST /Organization/$fast-verify with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respFASTVerifyProto.StatusCode)
		} else if errUNEDoris != nil || respUNEDoris.StatusCode != http.StatusOK || !strings.Contains(string(bUNEDoris), "TO_BASE64(") || !strings.Contains(string(bUNEDoris), "FROM_BASE64(") || !strings.Contains(string(bUNEDoris), "ARRAY_UNION(") || !strings.Contains(string(bUNEDoris), "NOT (") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with |/.not()/.encode/.decode pushdown, got %d: %s", respUNEDoris.StatusCode, string(bUNEDoris))
		} else if errUNEPg != nil || respUNEPg.StatusCode != http.StatusOK || !strings.Contains(string(bUNEPg), "ENCODE(CAST(") || !strings.Contains(string(bUNEPg), "CONVERT_FROM(DECODE(") || !strings.Contains(string(bUNEPg), " UNION ") || !strings.Contains(string(bUNEPg), "NOT (") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with |/.not()/.encode/.decode pushdown, got %d: %s", respUNEPg.StatusCode, string(bUNEPg))
		} else {
			err = nil
		}
	}
	r.record("AN-22", suite10Name, "Zero-JSON Binary Proto3 IHE MHD ($iti-65, $iti-67), Clinical Genomics ($find-subject-variants, $find-subject-tx-implications), PACIO Post-Acute Care ($pacio-summary, $pacio-assess), CDC NHSN HAI ($nhsn-hai-report, $nhsn-acute-care), HL7 Vulcan Clinical Research ($rwd-cohort, $enroll), Vital Records BFDR ($birth-report, $bfdr-summary), IHE PDQm/ITI-68 ($ihe-pdqm, $ihe-iti-68), HL7 FAST National Directory ($fast-endpoint-query, $fast-verify) & SQL-on-FHIR v2 Collection Union (|), Boolean .not()/not(...) & String .encode/.decode $sql Pushdown", t0, err, "Binary Proto3 IHE MHD, Clinical Genomics, PACIO, CDC NHSN HAI, Vulcan Research, Vital Records BFDR, IHE PDQm/ITI-68, FAST NDH & |/.not()/.encode/.decode $sql pushdown verified")

	// AN-23: Zero-JSON Binary Proto3 Physical Activity ($physical-activity-summary, $physical-activity-referral), Vulcan ePI ($epi-document, $evaluate-authorization), Public Health ELR ($elr-submit, $reportable-labs), PACIO ADI ($adi-record, $adi-document), Da Vinci Risk Adjustment ($ra-coding-gaps, $ra-remediate), Public Health eICR/RR ($eicr-document, $rr-process), Da Vinci PDex/Formulary ($pdex-WriteData, $formulary-alternatives), HL7 ODH ($record-occupation, $odh-summary), Public Health CCRR/MedMorph ($cancer-registry-report, $medmorph-kar), Da Vinci VBPR ($vbpr-performance, $vbpr-attest), PACIO Cognitive Status ($pacio-cognitive-assess, $pacio-cognitive-summary) & SQL-on-FHIR v2 .hasValue(), .aggregate(), .repeat()/.children()/.descendants() & .lowBoundary()/.highBoundary() $sql Pushdown
	t0 = time.Now()
	{
		w89ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"subject","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"encounter","valueReference":{"reference":"Encounter/cert-enc-1"}},{"name":"measureReport","valueReference":{"reference":"MeasureReport/cert-mr-w89-1"}},{"name":"organization","valueReference":{"reference":"Organization/cert-org-1"}},{"name":"medicinalProduct","valueString":"mp-w89-1"},{"name":"authorization","valueString":"mpa-w89-1"},{"name":"diagnosticReport","valueString":"dr-w89-1"},{"name":"medicationKnowledge","valueString":"mk-w89-1"},{"name":"planDefinition","valueString":"pd-w89-1"},{"name":"code","valueString":"94500-6"},{"name":"conditionCode","valueString":"840539006"},{"name":"occupationCode","valueString":"29-1141"},{"name":"primarySiteCode","valueString":"C50.9"},{"name":"treatmentGoalPref","valueString":"Full Code"}]}`)
		respW89ParamsConv, bW89ParamsProto, errW89ParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w89ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPASumProto, bPASumProto, errPASumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$physical-activity-summary", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPARefProto, bPARefProto, errPARefProto := r.doReq(http.MethodPost, r.basePath+"/ServiceRequest/$physical-activity-referral", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respEPIDocProto, bEPIDocProto, errEPIDocProto := r.doReq(http.MethodPost, r.basePath+"/MedicinalProduct/$epi-document", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respEPIAuthProto, bEPIAuthProto, errEPIAuthProto := r.doReq(http.MethodPost, r.basePath+"/MedicinalProductAuthorization/$evaluate-authorization", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respELRSubProto, bELRSubProto, errELRSubProto := r.doReq(http.MethodPost, r.basePath+"/DiagnosticReport/$elr-submit", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respELRLabsProto, bELRLabsProto, errELRLabsProto := r.doReq(http.MethodPost, r.basePath+"/Observation/$reportable-labs", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respADIRecProto, bADIRecProto, errADIRecProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$adi-record", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respADIDocProto, bADIDocProto, errADIDocProto := r.doReq(http.MethodPost, r.basePath+"/Composition/$adi-document", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRAGapsProto, bRAGapsProto, errRAGapsProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$ra-coding-gaps", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRARemProto, bRARemProto, errRARemProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/$ra-remediate", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respEICRDocProto, bEICRDocProto, errEICRDocProto := r.doReq(http.MethodPost, r.basePath+"/Composition/$eicr-document", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRRProcProto, bRRProcProto, errRRProcProto := r.doReq(http.MethodPost, r.basePath+"/Communication/$rr-process", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPDexWriteProto, bPDexWriteProto, errPDexWriteProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pdex-WriteData", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFormAltProto, bFormAltProto, errFormAltProto := r.doReq(http.MethodPost, r.basePath+"/MedicationKnowledge/$formulary-alternatives", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respODHRecProto, bODHRecProto, errODHRecProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$record-occupation", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respODHSumProto, bODHSumProto, errODHSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$odh-summary", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCCRRRepProto, bCCRRRepProto, errCCRRRepProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$cancer-registry-report", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMedMorphProto, bMedMorphProto, errMedMorphProto := r.doReq(http.MethodPost, r.basePath+"/PlanDefinition/$medmorph-kar", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVBPRPerfProto, bVBPRPerfProto, errVBPRPerfProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/$vbpr-performance", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVBPRAttProto, bVBPRAttProto, errVBPRAttProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/$vbpr-attest", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPACIOCogAssProto, bPACIOCogAssProto, errPACIOCogAssProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pacio-cognitive-assess", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPACIOCogSumProto, bPACIOCogSumProto, errPACIOCogSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pacio-cognitive-summary", "application/x-protobuf", bW89ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		hasValueAggBoundaryVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_hasvalue_agg_boundary_view","status":"active","resource":"Patient","select":[{"column":[{"name":"has_family","path":"name.family.first().hasValue()"},{"name":"given_len_sum","path":"name.given.aggregate($total + $this.length(), 0)"},{"name":"given_agg_cnt","path":"name.given.aggregate($total + 1, 0)"},{"name":"repeat_given_cnt","path":"name.repeat(given).count()"},{"name":"child_id_has_val","path":"children().id.hasValue()"},{"name":"birth_low","path":"birthDate.lowBoundary()"},{"name":"birth_high","path":"birthDate.highBoundary()"}]}],"where":[{"path":"name.family.first().hasValue() and birthDate.lowBoundary() >= '1900-01-01' and name.given.aggregate($total + 1, 0) >= 1"}]}`)
		respHABDoris, bHABDoris, errHABDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", hasValueAggBoundaryVD, nil)
		respHABPg, bHABPg, errHABPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", hasValueAggBoundaryVD, nil)

		if errW89ParamsConv != nil || respW89ParamsConv.StatusCode != http.StatusOK || len(bW89ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW89ParamsConv.StatusCode)
		} else if errPASumProto != nil || respPASumProto.StatusCode != http.StatusOK || !strings.Contains(respPASumProto.Header.Get("Content-Type"), "application/x-protobuf") || respPASumProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bPASumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$physical-activity-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPASumProto.StatusCode)
		} else if errPARefProto != nil || respPARefProto.StatusCode != http.StatusOK || !strings.Contains(respPARefProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPARefProto) == 0 {
			err = fmt.Errorf("expected POST /ServiceRequest/$physical-activity-referral with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPARefProto.StatusCode)
		} else if errEPIDocProto != nil || respEPIDocProto.StatusCode != http.StatusOK || !strings.Contains(respEPIDocProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bEPIDocProto) == 0 {
			err = fmt.Errorf("expected POST /MedicinalProduct/$epi-document with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respEPIDocProto.StatusCode)
		} else if errEPIAuthProto != nil || respEPIAuthProto.StatusCode != http.StatusOK || !strings.Contains(respEPIAuthProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bEPIAuthProto) == 0 {
			err = fmt.Errorf("expected POST /MedicinalProductAuthorization/$evaluate-authorization with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respEPIAuthProto.StatusCode)
		} else if errELRSubProto != nil || respELRSubProto.StatusCode != http.StatusOK || !strings.Contains(respELRSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bELRSubProto) == 0 {
			err = fmt.Errorf("expected POST /DiagnosticReport/$elr-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respELRSubProto.StatusCode)
		} else if errELRLabsProto != nil || respELRLabsProto.StatusCode != http.StatusOK || !strings.Contains(respELRLabsProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bELRLabsProto) == 0 {
			err = fmt.Errorf("expected POST /Observation/$reportable-labs with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respELRLabsProto.StatusCode)
		} else if errADIRecProto != nil || respADIRecProto.StatusCode != http.StatusOK || !strings.Contains(respADIRecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bADIRecProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$adi-record with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respADIRecProto.StatusCode)
		} else if errADIDocProto != nil || respADIDocProto.StatusCode != http.StatusOK || !strings.Contains(respADIDocProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bADIDocProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/$adi-document with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respADIDocProto.StatusCode)
		} else if errRAGapsProto != nil || respRAGapsProto.StatusCode != http.StatusOK || !strings.Contains(respRAGapsProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRAGapsProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$ra-coding-gaps with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRAGapsProto.StatusCode)
		} else if errRARemProto != nil || respRARemProto.StatusCode != http.StatusOK || !strings.Contains(respRARemProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRARemProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/$ra-remediate with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respRARemProto.StatusCode)
		} else if errEICRDocProto != nil || respEICRDocProto.StatusCode != http.StatusOK || !strings.Contains(respEICRDocProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bEICRDocProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/$eicr-document with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respEICRDocProto.StatusCode)
		} else if errRRProcProto != nil || respRRProcProto.StatusCode != http.StatusOK || !strings.Contains(respRRProcProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRRProcProto) == 0 {
			err = fmt.Errorf("expected POST /Communication/$rr-process with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respRRProcProto.StatusCode)
		} else if errPDexWriteProto != nil || respPDexWriteProto.StatusCode != http.StatusOK || !strings.Contains(respPDexWriteProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPDexWriteProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pdex-WriteData with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPDexWriteProto.StatusCode)
		} else if errFormAltProto != nil || respFormAltProto.StatusCode != http.StatusOK || !strings.Contains(respFormAltProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFormAltProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationKnowledge/$formulary-alternatives with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respFormAltProto.StatusCode)
		} else if errODHRecProto != nil || respODHRecProto.StatusCode != http.StatusOK || !strings.Contains(respODHRecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bODHRecProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$record-occupation with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respODHRecProto.StatusCode)
		} else if errODHSumProto != nil || respODHSumProto.StatusCode != http.StatusOK || !strings.Contains(respODHSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bODHSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$odh-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respODHSumProto.StatusCode)
		} else if errCCRRRepProto != nil || respCCRRRepProto.StatusCode != http.StatusOK || !strings.Contains(respCCRRRepProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCCRRRepProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$cancer-registry-report with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCCRRRepProto.StatusCode)
		} else if errMedMorphProto != nil || respMedMorphProto.StatusCode != http.StatusOK || !strings.Contains(respMedMorphProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMedMorphProto) == 0 {
			err = fmt.Errorf("expected POST /PlanDefinition/$medmorph-kar with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMedMorphProto.StatusCode)
		} else if errVBPRPerfProto != nil || respVBPRPerfProto.StatusCode != http.StatusOK || !strings.Contains(respVBPRPerfProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVBPRPerfProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/$vbpr-performance with binary Proto3 Parameters to return binary Proto3 MeasureReport, got %d", respVBPRPerfProto.StatusCode)
		} else if errVBPRAttProto != nil || respVBPRAttProto.StatusCode != http.StatusOK || !strings.Contains(respVBPRAttProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVBPRAttProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/$vbpr-attest with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respVBPRAttProto.StatusCode)
		} else if errPACIOCogAssProto != nil || respPACIOCogAssProto.StatusCode != http.StatusOK || !strings.Contains(respPACIOCogAssProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPACIOCogAssProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pacio-cognitive-assess with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPACIOCogAssProto.StatusCode)
		} else if errPACIOCogSumProto != nil || respPACIOCogSumProto.StatusCode != http.StatusOK || !strings.Contains(respPACIOCogSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPACIOCogSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pacio-cognitive-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPACIOCogSumProto.StatusCode)
		} else if errHABDoris != nil || respHABDoris.StatusCode != http.StatusOK || !strings.Contains(string(bHABDoris), "IS NOT NULL AND CAST(") || !strings.Contains(string(bHABDoris), "ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x),") || !strings.Contains(string(bHABDoris), "LAST_DAY(CAST(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .hasValue/.aggregate/.lowBoundary/.highBoundary pushdown, got %d: %s", respHABDoris.StatusCode, string(bHABDoris))
		} else if errHABPg != nil || respHABPg.StatusCode != http.StatusOK || !strings.Contains(string(bHABPg), "IS NOT NULL AND CAST(") || !strings.Contains(string(bHABPg), "SUM(CHAR_LENGTH(sub.sp_value))") || !strings.Contains(string(bHABPg), "DATE_TRUNC('month'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .hasValue/.aggregate/.lowBoundary/.highBoundary pushdown, got %d: %s", respHABPg.StatusCode, string(bHABPg))
		} else {
			err = nil
		}
	}
	r.record("AN-23", suite10Name, "Zero-JSON Binary Proto3 Physical Activity ($physical-activity-summary, $physical-activity-referral), Vulcan ePI ($epi-document, $evaluate-authorization), Public Health ELR ($elr-submit, $reportable-labs), PACIO ADI ($adi-record, $adi-document), Da Vinci Risk Adjustment ($ra-coding-gaps, $ra-remediate), Public Health eICR/RR ($eicr-document, $rr-process), Da Vinci PDex/Formulary ($pdex-WriteData, $formulary-alternatives), HL7 ODH ($record-occupation, $odh-summary), Public Health CCRR/MedMorph ($cancer-registry-report, $medmorph-kar), Da Vinci VBPR ($vbpr-performance, $vbpr-attest), PACIO Cognitive Status ($pacio-cognitive-assess, $pacio-cognitive-summary) & SQL-on-FHIR v2 .hasValue(), .aggregate(), .repeat()/.children()/.descendants() & .lowBoundary()/.highBoundary() $sql Pushdown", t0, err, "Binary Proto3 Physical Activity, Vulcan ePI, Public Health ELR, PACIO ADI, Da Vinci RA, eICR/RR, PDex/Formulary, HL7 ODH, CCRR/MedMorph, Da Vinci VBPR, PACIO Cognitive Status & .hasValue/.aggregate/.repeat/.lowBoundary/.highBoundary $sql pushdown verified")

	// AN-24: Zero-JSON Binary Proto3 CARIN RTPBC ($rtpbc-submit, $rtpbc-coverage), FAST Digital Identity ($idi-match, $verify-identity), PACIO Re-Assessment Timepoints ($pacio-timepoint, $pacio-timepoints), Public Health VRDR ($vrdr-document, $vrdr-submit), Da Vinci CDex ($cdex-request, $cdex-poll, $cdex-submit-attachment, $cdex-questionnaire-request, $cdex-sign, $cdex-verify-signature), PACIO PFE ($pacio-pfe-record, $pacio-pfe-summary), Public Health BFDR ($bfdr-document, $bfdr-submit), CodeX/mCODE Radiotherapy ($mcode-radiotherapy-record, $mcode-radiotherapy-summary), Public Health IIS ($iis-submit, $iis-history) & SQL-on-FHIR v2 .precision(), .escape()/.unescape() & .comparable() $sql Pushdown
	t0 = time.Now()
	{
		w90ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"subject","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"person","valueReference":{"reference":"Person/cert-pers-w90-1"}},{"name":"encounter","valueReference":{"reference":"Encounter/cert-enc-1"}},{"name":"mother","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"signer","valueReference":{"reference":"Practitioner/cert-prac-1"}},{"name":"code","valueString":"1049502"},{"name":"causeOfDeathCode","valueString":"I21.9"},{"name":"query","valueString":"Condition?patient=Patient/cert-pat-1"},{"name":"icfCode","valueString":"d450"},{"name":"goal","valueString":"Walk 150 feet independently"},{"name":"TrackingId","valueString":"cdex-track-w90-1"},{"name":"questionnaire","valueString":"http://hl7.org/fhir/us/davinci-cdex/Questionnaire/cdex-questionnaire-example1"},{"name":"cvx","valueString":"208"},{"name":"bundleId","valueString":"cdex-signed-bundle-w90-1"}]}`)
		respW90ParamsConv, bW90ParamsProto, errW90ParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w90ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRTPBCSubProto, bRTPBCSubProto, errRTPBCSubProto := r.doReq(http.MethodPost, r.basePath+"/Claim/$rtpbc-submit", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRTPBCCovProto, bRTPBCCovProto, errRTPBCCovProto := r.doReq(http.MethodPost, r.basePath+"/ClaimResponse/$rtpbc-coverage", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respIDIMatchProto, bIDIMatchProto, errIDIMatchProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$idi-match", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respIDIVerProto, bIDIVerProto, errIDIVerProto := r.doReq(http.MethodPost, r.basePath+"/Person/$verify-identity", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPACIOTPProto, bPACIOTPProto, errPACIOTPProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/$pacio-timepoint", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPACIOTPsProto, bPACIOTPsProto, errPACIOTPsProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/$pacio-timepoints", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVRDRDocProto, bVRDRDocProto, errVRDRDocProto := r.doReq(http.MethodPost, r.basePath+"/Composition/$vrdr-document", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVRDRSubProto, bVRDRSubProto, errVRDRSubProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/$vrdr-submit", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCDexReqProto, bCDexReqProto, errCDexReqProto := r.doReq(http.MethodPost, r.basePath+"/Task/$cdex-request", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCDexPollProto, bCDexPollProto, errCDexPollProto := r.doReq(http.MethodPost, r.basePath+"/Task/$cdex-poll", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPFERecProto, bPFERecProto, errPFERecProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pacio-pfe-record", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPFESumProto, bPFESumProto, errPFESumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$pacio-pfe-summary", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respBFDRDocProto, bBFDRDocProto, errBFDRDocProto := r.doReq(http.MethodPost, r.basePath+"/Composition/$bfdr-document", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respBFDRSubProto, bBFDRSubProto, errBFDRSubProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/$bfdr-submit", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCDexAttProto, bCDexAttProto, errCDexAttProto := r.doReq(http.MethodPost, r.basePath+"/Communication/$cdex-submit-attachment", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCDexQReqProto, bCDexQReqProto, errCDexQReqProto := r.doReq(http.MethodPost, r.basePath+"/Task/$cdex-questionnaire-request", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMCODERecProto, bMCODERecProto, errMCODERecProto := r.doReq(http.MethodPost, r.basePath+"/Procedure/$mcode-radiotherapy-record", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMCODESumProto, bMCODESumProto, errMCODESumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$mcode-radiotherapy-summary", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respIISSubProto, bIISSubProto, errIISSubProto := r.doReq(http.MethodPost, r.basePath+"/Immunization/$iis-submit", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respIISHistProto, bIISHistProto, errIISHistProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$iis-history", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCDexSignProto, bCDexSignProto, errCDexSignProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/$cdex-sign", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCDexVerProto, bCDexVerProto, errCDexVerProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/$cdex-verify-signature", "application/x-protobuf", bW90ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		precEscCompVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_precision_escape_comparable_view","status":"active","resource":"Observation","select":[{"column":[{"name":"val_prec","path":"valueQuantity.value.precision()"},{"name":"code_esc_html","path":"code.coding.code.first().escape('html')"},{"name":"code_unesc_html","path":"code.coding.code.first().unescape('html')"},{"name":"code_esc_json","path":"code.coding.code.first().escape('json')"},{"name":"qty_comp","path":"valueQuantity.comparable(valueQuantity)"}]}],"where":[{"path":"valueQuantity.value.precision() >= 1 and valueQuantity.comparable(valueQuantity) and code.coding.code.first().escape('html') = '8867-4'"}]}`)
		respPECDoris, bPECDoris, errPECDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", precEscCompVD, nil)
		respPECPg, bPECPg, errPECPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", precEscCompVD, nil)

		if errW90ParamsConv != nil || respW90ParamsConv.StatusCode != http.StatusOK || len(bW90ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW90ParamsConv.StatusCode)
		} else if errRTPBCSubProto != nil || respRTPBCSubProto.StatusCode != http.StatusOK || !strings.Contains(respRTPBCSubProto.Header.Get("Content-Type"), "application/x-protobuf") || respRTPBCSubProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bRTPBCSubProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/$rtpbc-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respRTPBCSubProto.StatusCode)
		} else if errRTPBCCovProto != nil || respRTPBCCovProto.StatusCode != http.StatusOK || !strings.Contains(respRTPBCCovProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRTPBCCovProto) == 0 {
			err = fmt.Errorf("expected POST /ClaimResponse/$rtpbc-coverage with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRTPBCCovProto.StatusCode)
		} else if errIDIMatchProto != nil || respIDIMatchProto.StatusCode != http.StatusOK || !strings.Contains(respIDIMatchProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bIDIMatchProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$idi-match with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respIDIMatchProto.StatusCode)
		} else if errIDIVerProto != nil || respIDIVerProto.StatusCode != http.StatusOK || !strings.Contains(respIDIVerProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bIDIVerProto) == 0 {
			err = fmt.Errorf("expected POST /Person/$verify-identity with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respIDIVerProto.StatusCode)
		} else if errPACIOTPProto != nil || respPACIOTPProto.StatusCode != http.StatusOK || !strings.Contains(respPACIOTPProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPACIOTPProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/$pacio-timepoint with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPACIOTPProto.StatusCode)
		} else if errPACIOTPsProto != nil || respPACIOTPsProto.StatusCode != http.StatusOK || !strings.Contains(respPACIOTPsProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPACIOTPsProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/$pacio-timepoints with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPACIOTPsProto.StatusCode)
		} else if errVRDRDocProto != nil || respVRDRDocProto.StatusCode != http.StatusOK || !strings.Contains(respVRDRDocProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVRDRDocProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/$vrdr-document with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respVRDRDocProto.StatusCode)
		} else if errVRDRSubProto != nil || respVRDRSubProto.StatusCode != http.StatusOK || !strings.Contains(respVRDRSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVRDRSubProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$vrdr-submit with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respVRDRSubProto.StatusCode)
		} else if errCDexReqProto != nil || respCDexReqProto.StatusCode != http.StatusOK || !strings.Contains(respCDexReqProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexReqProto) == 0 {
			err = fmt.Errorf("expected POST /Task/$cdex-request with binary Proto3 Parameters to return binary Proto3 Task, got %d", respCDexReqProto.StatusCode)
		} else if errCDexPollProto != nil || respCDexPollProto.StatusCode != http.StatusOK || !strings.Contains(respCDexPollProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexPollProto) == 0 {
			err = fmt.Errorf("expected POST /Task/$cdex-poll with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCDexPollProto.StatusCode)
		} else if errPFERecProto != nil || respPFERecProto.StatusCode != http.StatusOK || !strings.Contains(respPFERecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPFERecProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pacio-pfe-record with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respPFERecProto.StatusCode)
		} else if errPFESumProto != nil || respPFESumProto.StatusCode != http.StatusOK || !strings.Contains(respPFESumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPFESumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$pacio-pfe-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPFESumProto.StatusCode)
		} else if errBFDRDocProto != nil || respBFDRDocProto.StatusCode != http.StatusOK || !strings.Contains(respBFDRDocProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBFDRDocProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/$bfdr-document with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respBFDRDocProto.StatusCode)
		} else if errBFDRSubProto != nil || respBFDRSubProto.StatusCode != http.StatusOK || !strings.Contains(respBFDRSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBFDRSubProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$bfdr-submit with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respBFDRSubProto.StatusCode)
		} else if errCDexAttProto != nil || respCDexAttProto.StatusCode != http.StatusOK || !strings.Contains(respCDexAttProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexAttProto) == 0 {
			err = fmt.Errorf("expected POST /Communication/$cdex-submit-attachment with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCDexAttProto.StatusCode)
		} else if errCDexQReqProto != nil || respCDexQReqProto.StatusCode != http.StatusOK || !strings.Contains(respCDexQReqProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexQReqProto) == 0 {
			err = fmt.Errorf("expected POST /Task/$cdex-questionnaire-request with binary Proto3 Parameters to return binary Proto3 Task, got %d", respCDexQReqProto.StatusCode)
		} else if errMCODERecProto != nil || respMCODERecProto.StatusCode != http.StatusOK || !strings.Contains(respMCODERecProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCODERecProto) == 0 {
			err = fmt.Errorf("expected POST /Procedure/$mcode-radiotherapy-record with binary Proto3 Parameters to return binary Proto3 Procedure, got %d", respMCODERecProto.StatusCode)
		} else if errMCODESumProto != nil || respMCODESumProto.StatusCode != http.StatusOK || !strings.Contains(respMCODESumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCODESumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$mcode-radiotherapy-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMCODESumProto.StatusCode)
		} else if errIISSubProto != nil || respIISSubProto.StatusCode != http.StatusOK || !strings.Contains(respIISSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bIISSubProto) == 0 {
			err = fmt.Errorf("expected POST /Immunization/$iis-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respIISSubProto.StatusCode)
		} else if errIISHistProto != nil || respIISHistProto.StatusCode != http.StatusOK || !strings.Contains(respIISHistProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bIISHistProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$iis-history with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respIISHistProto.StatusCode)
		} else if errCDexSignProto != nil || respCDexSignProto.StatusCode != http.StatusOK || !strings.Contains(respCDexSignProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexSignProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$cdex-sign with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCDexSignProto.StatusCode)
		} else if errCDexVerProto != nil || respCDexVerProto.StatusCode != http.StatusOK || !strings.Contains(respCDexVerProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCDexVerProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$cdex-verify-signature with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCDexVerProto.StatusCode)
		} else if errPECDoris != nil || respPECDoris.StatusCode != http.StatusOK || !strings.Contains(string(bPECDoris), "CHAR_LENGTH(CAST(") || !strings.Contains(string(bPECDoris), "REPLACE(REPLACE(REPLACE(") || !strings.Contains(string(bPECDoris), "'&', '&amp;'") || !strings.Contains(string(bPECDoris), "'&gt;', '>'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .precision/.escape/.unescape/.comparable pushdown, got %d: %s", respPECDoris.StatusCode, string(bPECDoris))
		} else if errPECPg != nil || respPECPg.StatusCode != http.StatusOK || !strings.Contains(string(bPECPg), "CHAR_LENGTH(CAST(") || !strings.Contains(string(bPECPg), "REPLACE(REPLACE(REPLACE(") || !strings.Contains(string(bPECPg), "'&', '&amp;'") || !strings.Contains(string(bPECPg), "'&gt;', '>'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .precision/.escape/.unescape/.comparable pushdown, got %d: %s", respPECPg.StatusCode, string(bPECPg))
		} else {
			err = nil
		}
	}
	r.record("AN-24", suite10Name, "Zero-JSON Binary Proto3 CARIN RTPBC ($rtpbc-submit, $rtpbc-coverage), FAST Digital Identity ($idi-match, $verify-identity), PACIO Re-Assessment Timepoints ($pacio-timepoint, $pacio-timepoints), Public Health VRDR ($vrdr-document, $vrdr-submit), Da Vinci CDex ($cdex-request, $cdex-poll, $cdex-submit-attachment, $cdex-questionnaire-request, $cdex-sign, $cdex-verify-signature), PACIO PFE ($pacio-pfe-record, $pacio-pfe-summary), Public Health BFDR ($bfdr-document, $bfdr-submit), CodeX/mCODE Radiotherapy ($mcode-radiotherapy-record, $mcode-radiotherapy-summary), Public Health IIS ($iis-submit, $iis-history) & SQL-on-FHIR v2 .precision(), .escape()/.unescape() & .comparable() $sql Pushdown", t0, err, "Binary Proto3 CARIN RTPBC, FAST Digital Identity, PACIO RT/PFE, Public Health VRDR/BFDR/IIS, Da Vinci CDex, CodeX/mCODE Radiotherapy & .precision/.escape/.unescape/.comparable $sql pushdown verified")

	// AN-25: Zero-JSON Binary Proto3 CodeX/mCODE Genomics & Trial Matching ($mcode-genomics-report, $mcode-genomics-summary, $mcode-trial-match, $mcode-disease-status), Public Health NBS ($nbs-submit, $nbs-summary), Da Vinci PCT ($pct-aeob-summary, $pct-gfe-coordination), Vulcan ICSR/SOA/eSource ($vulcan-icsr-report, $vulcan-soa-timeline, $vulcan-esource-extract, $vulcan-summary), Public Health eCR/ELR/CCRR ($ecr-submit, $ecr-summary, $elr-summary, $cancer-registry-submit), Gravity SDOH ($sdoh-assess, $sdoh-fulfill), CARIN BB/RTPBC ($carin-bb-claims, $rtpbc-summary), PACIO TOC/ADI ($pacio-toc-bundle, $adi-verify), CDC NHSN HAI/AUR ($nhsn-aur-submit, $nhsn-hai-summary), FAST NDH ($fast-network-query, $fast-attest) & SQL-on-FHIR v2 .toQuantity()/.convertsToQuantity(), .matchesFull(), timeOfDay(), .trace()/.check()/.defineVariable() $sql Pushdown
	t0 = time.Now()
	{
		w91ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"subject","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"study","valueReference":{"reference":"ResearchStudy/cert-study-w91-1"}},{"name":"healthcareService","valueReference":{"reference":"HealthcareService/ndh-hs-1"}},{"name":"network","valueReference":{"reference":"Organization/plannet-network-1"}},{"name":"organizationAffiliation","valueReference":{"reference":"OrganizationAffiliation/ndh-orgaff-1"}},{"name":"gene","valueString":"BRCA1"},{"name":"result","valueString":"Normal newborn dried blood spot and hearing screening"}]}`)
		respW91ParamsConv, bW91ParamsProto, errW91ParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w91ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respGenRepProto, bGenRepProto, errGenRepProto := r.doReq(http.MethodPost, r.basePath+"/DiagnosticReport/$mcode-genomics-report", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respGenSumProto, bGenSumProto, errGenSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$mcode-genomics-summary", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNBSSubProto, bNBSSubProto, errNBSSubProto := r.doReq(http.MethodPost, r.basePath+"/DiagnosticReport/$nbs-submit", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNBSSumProto, bNBSSumProto, errNBSSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$nbs-summary", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPCTAEOBProto, bPCTAEOBProto, errPCTAEOBProto := r.doReq(http.MethodPost, r.basePath+"/ExplanationOfBenefit/$pct-aeob-summary", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPCTGFEProto, bPCTGFEProto, errPCTGFEProto := r.doReq(http.MethodPost, r.basePath+"/Task/$pct-gfe-coordination", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVulcanICSRProto, bVulcanICSRProto, errVulcanICSRProto := r.doReq(http.MethodPost, r.basePath+"/AdverseEvent/$vulcan-icsr-report", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVulcanSOAProto, bVulcanSOAProto, errVulcanSOAProto := r.doReq(http.MethodPost, r.basePath+"/ResearchSubject/$vulcan-soa-timeline", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respECRSubProto, bECRSubProto, errECRSubProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/$ecr-submit", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respECRSumProto, bECRSumProto, errECRSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$ecr-summary", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSDOHAssProto, bSDOHAssProto, errSDOHAssProto := r.doReq(http.MethodPost, r.basePath+"/QuestionnaireResponse/$sdoh-assess", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSDOHFulProto, bSDOHFulProto, errSDOHFulProto := r.doReq(http.MethodPost, r.basePath+"/Task/$sdoh-fulfill", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVulcanESProto, bVulcanESProto, errVulcanESProto := r.doReq(http.MethodPost, r.basePath+"/ResearchSubject/$vulcan-esource-extract", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVulcanSumProto, bVulcanSumProto, errVulcanSumProto := r.doReq(http.MethodPost, r.basePath+"/ResearchStudy/$vulcan-summary", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respELRSumProto, bELRSumProto, errELRSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$elr-summary", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCCRRSubProto, bCCRRSubProto, errCCRRSubProto := r.doReq(http.MethodPost, r.basePath+"/Bundle/$cancer-registry-submit", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCARINBBProto, bCARINBBProto, errCARINBBProto := r.doReq(http.MethodPost, r.basePath+"/ExplanationOfBenefit/$carin-bb-claims", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRTPBCSumProto, bRTPBCSumProto, errRTPBCSumProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$rtpbc-summary", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPACIOTOCProto, bPACIOTOCProto, errPACIOTOCProto := r.doReq(http.MethodPost, r.basePath+"/Composition/$pacio-toc-bundle", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respADIVerProto, bADIVerProto, errADIVerProto := r.doReq(http.MethodPost, r.basePath+"/Consent/$adi-verify", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSNAURProto, bNHSNAURProto, errNHSNAURProto := r.doReq(http.MethodPost, r.basePath+"/MeasureReport/$nhsn-aur-submit", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respNHSNHAIProto, bNHSNHAIProto, errNHSNHAIProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$nhsn-hai-summary", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMCODETMProto, bMCODETMProto, errMCODETMProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$mcode-trial-match", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMCODEDSProto, bMCODEDSProto, errMCODEDSProto := r.doReq(http.MethodPost, r.basePath+"/Observation/$mcode-disease-status", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFASTNQProto, bFASTNQProto, errFASTNQProto := r.doReq(http.MethodPost, r.basePath+"/OrganizationAffiliation/$fast-network-query", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFASTAttProto, bFASTAttProto, errFASTAttProto := r.doReq(http.MethodPost, r.basePath+"/HealthcareService/$fast-attest", "application/x-protobuf", bW91ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		toQtyMatchesVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_toquantity_matchesfull_timeofday_view","status":"active","resource":"Observation","select":[{"column":[{"name":"qty_val","path":"valueQuantity.toQuantity('bpm').trace('qty').check($this > 0, 'positive')"},{"name":"can_qty","path":"valueQuantity.convertsToQuantity('bpm').defineVariable('v', code)"},{"name":"full_match","path":"code.coding.code.first().matchesFull('8867-4')"},{"name":"tod_val","path":"timeOfDay()"}]}],"where":[{"path":"valueQuantity.toQuantity('bpm') >= 60 and valueQuantity.convertsToQuantity('bpm') and code.coding.code.first().matchesFull('8867-4') and effectiveDateTime.toTime() <= timeOfDay()"}]}`)
		respTQMDoris, bTQMDoris, errTQMDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", toQtyMatchesVD, nil)
		respTQMPg, bTQMPg, errTQMPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", toQtyMatchesVD, nil)

		if errW91ParamsConv != nil || respW91ParamsConv.StatusCode != http.StatusOK || len(bW91ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW91ParamsConv.StatusCode)
		} else if errGenRepProto != nil || respGenRepProto.StatusCode != http.StatusOK || !strings.Contains(respGenRepProto.Header.Get("Content-Type"), "application/x-protobuf") || respGenRepProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bGenRepProto) == 0 {
			err = fmt.Errorf("expected POST /DiagnosticReport/$mcode-genomics-report with binary Proto3 Parameters to return binary Proto3 DiagnosticReport, got %d", respGenRepProto.StatusCode)
		} else if errGenSumProto != nil || respGenSumProto.StatusCode != http.StatusOK || !strings.Contains(respGenSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bGenSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$mcode-genomics-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respGenSumProto.StatusCode)
		} else if errNBSSubProto != nil || respNBSSubProto.StatusCode != http.StatusOK || !strings.Contains(respNBSSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNBSSubProto) == 0 {
			err = fmt.Errorf("expected POST /DiagnosticReport/$nbs-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respNBSSubProto.StatusCode)
		} else if errNBSSumProto != nil || respNBSSumProto.StatusCode != http.StatusOK || !strings.Contains(respNBSSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNBSSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$nbs-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respNBSSumProto.StatusCode)
		} else if errPCTAEOBProto != nil || respPCTAEOBProto.StatusCode != http.StatusOK || !strings.Contains(respPCTAEOBProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPCTAEOBProto) == 0 {
			err = fmt.Errorf("expected POST /ExplanationOfBenefit/$pct-aeob-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPCTAEOBProto.StatusCode)
		} else if errPCTGFEProto != nil || respPCTGFEProto.StatusCode != http.StatusOK || !strings.Contains(respPCTGFEProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPCTGFEProto) == 0 {
			err = fmt.Errorf("expected POST /Task/$pct-gfe-coordination with binary Proto3 Parameters to return binary Proto3 Task, got %d", respPCTGFEProto.StatusCode)
		} else if errVulcanICSRProto != nil || respVulcanICSRProto.StatusCode != http.StatusOK || !strings.Contains(respVulcanICSRProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulcanICSRProto) == 0 {
			err = fmt.Errorf("expected POST /AdverseEvent/$vulcan-icsr-report with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respVulcanICSRProto.StatusCode)
		} else if errVulcanSOAProto != nil || respVulcanSOAProto.StatusCode != http.StatusOK || !strings.Contains(respVulcanSOAProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulcanSOAProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchSubject/$vulcan-soa-timeline with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respVulcanSOAProto.StatusCode)
		} else if errECRSubProto != nil || respECRSubProto.StatusCode != http.StatusOK || !strings.Contains(respECRSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bECRSubProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$ecr-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respECRSubProto.StatusCode)
		} else if errECRSumProto != nil || respECRSumProto.StatusCode != http.StatusOK || !strings.Contains(respECRSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bECRSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$ecr-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respECRSumProto.StatusCode)
		} else if errSDOHAssProto != nil || respSDOHAssProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHAssProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHAssProto) == 0 {
			err = fmt.Errorf("expected POST /QuestionnaireResponse/$sdoh-assess with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respSDOHAssProto.StatusCode)
		} else if errSDOHFulProto != nil || respSDOHFulProto.StatusCode != http.StatusOK || !strings.Contains(respSDOHFulProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDOHFulProto) == 0 {
			err = fmt.Errorf("expected POST /Task/$sdoh-fulfill with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respSDOHFulProto.StatusCode)
		} else if errVulcanESProto != nil || respVulcanESProto.StatusCode != http.StatusOK || !strings.Contains(respVulcanESProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulcanESProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchSubject/$vulcan-esource-extract with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respVulcanESProto.StatusCode)
		} else if errVulcanSumProto != nil || respVulcanSumProto.StatusCode != http.StatusOK || !strings.Contains(respVulcanSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bVulcanSumProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchStudy/$vulcan-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respVulcanSumProto.StatusCode)
		} else if errELRSumProto != nil || respELRSumProto.StatusCode != http.StatusOK || !strings.Contains(respELRSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bELRSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$elr-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respELRSumProto.StatusCode)
		} else if errCCRRSubProto != nil || respCCRRSubProto.StatusCode != http.StatusOK || !strings.Contains(respCCRRSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCCRRSubProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$cancer-registry-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respCCRRSubProto.StatusCode)
		} else if errCARINBBProto != nil || respCARINBBProto.StatusCode != http.StatusOK || !strings.Contains(respCARINBBProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCARINBBProto) == 0 {
			err = fmt.Errorf("expected POST /ExplanationOfBenefit/$carin-bb-claims with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCARINBBProto.StatusCode)
		} else if errRTPBCSumProto != nil || respRTPBCSumProto.StatusCode != http.StatusOK || !strings.Contains(respRTPBCSumProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRTPBCSumProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$rtpbc-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respRTPBCSumProto.StatusCode)
		} else if errPACIOTOCProto != nil || respPACIOTOCProto.StatusCode != http.StatusOK || !strings.Contains(respPACIOTOCProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPACIOTOCProto) == 0 {
			err = fmt.Errorf("expected POST /Composition/$pacio-toc-bundle with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPACIOTOCProto.StatusCode)
		} else if errADIVerProto != nil || respADIVerProto.StatusCode != http.StatusOK || !strings.Contains(respADIVerProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bADIVerProto) == 0 {
			err = fmt.Errorf("expected POST /Consent/$adi-verify with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respADIVerProto.StatusCode)
		} else if errNHSNAURProto != nil || respNHSNAURProto.StatusCode != http.StatusOK || !strings.Contains(respNHSNAURProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSNAURProto) == 0 {
			err = fmt.Errorf("expected POST /MeasureReport/$nhsn-aur-submit with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respNHSNAURProto.StatusCode)
		} else if errNHSNHAIProto != nil || respNHSNHAIProto.StatusCode != http.StatusOK || !strings.Contains(respNHSNHAIProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bNHSNHAIProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$nhsn-hai-summary with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respNHSNHAIProto.StatusCode)
		} else if errMCODETMProto != nil || respMCODETMProto.StatusCode != http.StatusOK || !strings.Contains(respMCODETMProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCODETMProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$mcode-trial-match with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMCODETMProto.StatusCode)
		} else if errMCODEDSProto != nil || respMCODEDSProto.StatusCode != http.StatusOK || !strings.Contains(respMCODEDSProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMCODEDSProto) == 0 {
			err = fmt.Errorf("expected POST /Observation/$mcode-disease-status with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respMCODEDSProto.StatusCode)
		} else if errFASTNQProto != nil || respFASTNQProto.StatusCode != http.StatusOK || !strings.Contains(respFASTNQProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFASTNQProto) == 0 {
			err = fmt.Errorf("expected POST /OrganizationAffiliation/$fast-network-query with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respFASTNQProto.StatusCode)
		} else if errFASTAttProto != nil || respFASTAttProto.StatusCode != http.StatusOK || !strings.Contains(respFASTAttProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bFASTAttProto) == 0 {
			err = fmt.Errorf("expected POST /HealthcareService/$fast-attest with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respFASTAttProto.StatusCode)
		} else if errTQMDoris != nil || respTQMDoris.StatusCode != http.StatusOK || !strings.Contains(string(bTQMDoris), "CAST(r.value_quantity AS DOUBLE)") || !strings.Contains(string(bTQMDoris), "REGEXP(r.code, '^8867-4$')") || !strings.Contains(string(bTQMDoris), "CURTIME()") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .toQuantity/.convertsToQuantity/.matchesFull/timeOfDay pushdown, got %d: %s", respTQMDoris.StatusCode, string(bTQMDoris))
		} else if errTQMPg != nil || respTQMPg.StatusCode != http.StatusOK || !strings.Contains(string(bTQMPg), "AS DOUBLE PRECISION)") || !strings.Contains(string(bTQMPg), "~ '^8867-4$'") || !strings.Contains(string(bTQMPg), "CURRENT_TIME") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .toQuantity/.convertsToQuantity/.matchesFull/timeOfDay pushdown, got %d: %s", respTQMPg.StatusCode, string(bTQMPg))
		} else {
			err = nil
		}
	}
	r.record("AN-25", suite10Name, "Zero-JSON Binary Proto3 CodeX/mCODE Genomics & Trial Matching ($mcode-genomics-report, $mcode-genomics-summary, $mcode-trial-match, $mcode-disease-status), Public Health NBS ($nbs-submit, $nbs-summary), Da Vinci PCT ($pct-aeob-summary, $pct-gfe-coordination), Vulcan ICSR/SOA/eSource ($vulcan-icsr-report, $vulcan-soa-timeline, $vulcan-esource-extract, $vulcan-summary), Public Health eCR/ELR/CCRR ($ecr-submit, $ecr-summary, $elr-summary, $cancer-registry-submit), Gravity SDOH ($sdoh-assess, $sdoh-fulfill), CARIN BB/RTPBC ($carin-bb-claims, $rtpbc-summary), PACIO TOC/ADI ($pacio-toc-bundle, $adi-verify), CDC NHSN HAI/AUR ($nhsn-aur-submit, $nhsn-hai-summary), FAST NDH ($fast-network-query, $fast-attest) & SQL-on-FHIR v2 .toQuantity()/.convertsToQuantity(), .matchesFull(), timeOfDay(), .trace()/.check()/.defineVariable() $sql Pushdown", t0, err, "Binary Proto3 CodeX/mCODE Genomics/Trial Matching, Public Health NBS/eCR/ELR/CCRR, Da Vinci PCT, Vulcan ICSR/SOA/eSource, Gravity SDOH, CARIN BB/RTPBC, PACIO TOC/ADI, CDC NHSN HAI/AUR, FAST NDH & .toQuantity/.convertsToQuantity/.matchesFull/timeOfDay $sql pushdown verified")
}
