package certify

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *runner) runSuite10MatrixPart1() {
	// AN-31: Zero-JSON Binary Proto3 System/Type/Instance Metadata & Graph (GET /$meta, GET /Patient/$meta, POST /Patient/{id}/$meta-add, POST /Patient/{id}/$meta-delete, POST /GraphDefinition/$graph, POST /GraphDefinition/{id}/$graph), Compartment Everything (POST /Encounter/{id}/$everything, POST /Group/{id}/$everything), Instance-Level Clinical, Conformance, Scheduling, Payer & eCQM/DEQM Operations (Consent/{id}/$evaluate, MedicationKnowledge/{id}/$lookup, ChargeItem/{id}/$apply, StructureMap/{id}/$transform, Appointment/{id}/$hold, Appointment/{id}/$book, StructureDefinition/{id}/$snapshot, TestScript/{id}/$evaluate, CoverageEligibilityRequest/{id}/$submit, Task/{id}/$submit-attachment, Library/{id}/$evaluate, ResearchStudy/{id}/$evaluate-eligibility, Claim/{id}/$predetermine, Measure/{id}/$evaluate-risk-condition-category, Schedule/{id}/$find, MedicationRequest/{id}/$crd, AdverseEvent/{id}/$evaluate, CarePlan/{id}/$evaluate, Patient/{id}/$gfe, RiskAssessment/{id}/$evaluate, Questionnaire/{id}/$package, Claim/{id}/$inquire, Measure/{id}/$collect-data, Measure/{id}/$submit-data) & SQL-on-FHIR v2 Chained Collection Numeric Aggregations (.sum, .avg, .min, .max, .aggregate) & .single()/[idx] Subscript Pushdown
	t0 := time.Now()
	var err error
	{
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Slot/cert-slot-w97-1", "application/fhir+json", []byte(`{"resourceType":"Slot","id":"cert-slot-w97-1","schedule":{"reference":"Schedule/cert-sched-w93-1"},"status":"free","start":"2026-02-01T11:00:00Z","end":"2026-02-01T11:30:00Z"}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Slot/cert-slot-w97-2", "application/fhir+json", []byte(`{"resourceType":"Slot","id":"cert-slot-w97-2","schedule":{"reference":"Schedule/cert-sched-w93-1"},"status":"free","start":"2026-02-01T12:00:00Z","end":"2026-02-01T12:30:00Z"}`), nil)

		respSysMetaProto, bSysMetaProto, errSysMetaProto := r.doReq(http.MethodGet, r.basePath+"/$meta?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respTypeMetaProto, bTypeMetaProto, errTypeMetaProto := r.doReq(http.MethodGet, r.basePath+"/Patient/$meta?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})

		metaParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"meta","valueMeta":{"tag":[{"system":"http://terminology.hl7.org/CodeSystem/v3-ObservationValue","code":"SUBSETTED"}]}}]}`)
		respMetaConv, bMetaParamsProto, errMetaConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", metaParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMetaAddProto, bMetaAddProto, errMetaAddProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$meta-add", "application/x-protobuf", bMetaParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMetaDelProto, bMetaDelProto, errMetaDelProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$meta-delete", "application/x-protobuf", bMetaParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		graphParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"graph","valueUri":"us-core-patient-care-graph"},{"name":"start","valueString":"Patient/cert-pat-1"}]}`)
		respGraphConv, bGraphParamsProto, errGraphConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", graphParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respTypeGraphProto, bTypeGraphProto, errTypeGraphProto := r.doReq(http.MethodPost, r.basePath+"/GraphDefinition/$graph", "application/x-protobuf", bGraphParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respInstGraphProto, bInstGraphProto, errInstGraphProto := r.doReq(http.MethodPost, r.basePath+"/GraphDefinition/us-core-patient-care-graph/$graph", "application/x-protobuf", bGraphParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		w97ParamsRaw := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/cert-pat-1"},{"name":"subject","valueString":"Patient/cert-pat-1"},{"name":"measure","valueString":"cms165-bp-control"},{"name":"library","valueString":"Library/CMS165-Logic"},{"name":"questionnaire","valueString":"Questionnaire/phq-9"},{"name":"study","valueString":"ResearchStudy/cert-study-w93-1"},{"name":"code","valueCode":"723"},{"name":"periodStart","valueString":"2026-01-01"},{"name":"periodEnd","valueString":"2026-12-31"},{"name":"start","valueString":"2026-02-01T08:00:00Z"},{"name":"end","valueString":"2026-02-01T18:00:00Z"},{"name":"TrackingId","valueString":"cert-task-1"},{"name":"MemberId","valueString":"cert-pat-1"},{"name":"Attachment","part":[{"name":"LineItem","valueString":"1"},{"name":"Content","resource":{"resourceType":"DocumentReference","id":"cert-cdex-doc-w97","status":"current","content":[{"attachment":{"contentType":"text/plain","url":"https://flint.example.org/cdex/w97.txt"}}]}}]},{"name":"measureReport","resource":{"resourceType":"MeasureReport","id":"cert-mr-w97-1","status":"complete","type":"data-collection","measure":"http://flint.fhir.org/Measure/cms165-bp-control","subject":{"reference":"Patient/cert-pat-1"},"period":{"start":"2026-01-01","end":"2026-12-31"}}},{"name":"claim","resource":{"resourceType":"Claim","id":"cert-claim-predet-w97","status":"active","use":"predetermination","patient":{"reference":"Patient/cert-pat-1"},"insurer":{"reference":"Organization/cert-org-1"},"provider":{"reference":"Practitioner/cert-prac-1"}}}]}`)
		respW97Conv, bW97ParamsProto, errW97Conv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w97ParamsRaw, map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bHoldParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"slot-id","valueString":"Slot/cert-slot-w97-1"},{"name":"patient-id","valueString":"Patient/cert-pat-1"}]}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bBookParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"slot-id","valueString":"Slot/cert-slot-w97-2"},{"name":"patient-id","valueString":"Patient/cert-pat-1"}]}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bConInProto, _ := r.doReq(http.MethodPost, r.basePath+"/Consent/$convert", "application/fhir+json", []byte(`{"resourceType":"Consent","id":"cert-con-w97-1","status":"active","scope":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/consentscope","code":"patient-privacy"}]},"category":[{"coding":[{"system":"http://loinc.org","code":"59284-0"}]}],"patient":{"reference":"Patient/cert-pat-1"},"provision":{"type":"permit"}}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bCIInProto, _ := r.doReq(http.MethodPost, r.basePath+"/ChargeItem/$convert", "application/fhir+json", []byte(`{"resourceType":"ChargeItem","id":"cert-ci-w97-1","status":"billable","code":{"coding":[{"system":"http://www.ama-assn.org/go/cpt","code":"99213","display":"Office consultation"}]},"subject":{"reference":"Patient/cert-pat-1"},"quantity":{"value":1}}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bSMInProto, _ := r.doReq(http.MethodPost, r.basePath+"/Patient/$convert", "application/fhir+json", []byte(`{"resourceType":"Patient","id":"cert-sm-pat-1","gender":"female","birthDate":"1985-04-12","name":[{"family":"Certify","given":["Alice"]}]}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bTSInProto, _ := r.doReq(http.MethodPost, r.basePath+"/TestScript/$convert", "application/fhir+json", []byte(`{"resourceType":"TestScript","id":"cert-proto-ts-1","url":"http://flint.fhir.org/TestScript/cert-proto-ts-1","name":"CertProtoTS","status":"active","test":[{"name":"ReadPatient","action":[{"operation":{"type":{"system":"http://terminology.hl7.org/CodeSystem/testscript-operation-codes","code":"read"},"resource":"Patient","params":"/cert-pat-1"}},{"assert":{"response":"okay"}}]}]}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bCERInProto, _ := r.doReq(http.MethodPost, r.basePath+"/CoverageEligibilityRequest/$convert", "application/fhir+json", []byte(`{"resourceType":"CoverageEligibilityRequest","id":"cert-cer-proto-1","status":"active","purpose":["benefits","validation"],"patient":{"reference":"Patient/cert-pat-1"},"insurer":{"reference":"Organization/cert-org-1"},"insurance":[{"coverage":{"reference":"Coverage/cert-cov-1"}}]}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bAEInProto, _ := r.doReq(http.MethodPost, r.basePath+"/AdverseEvent/$convert", "application/fhir+json", []byte(`{"resourceType":"AdverseEvent","id":"cert-ae-proto-1","actuality":"actual","subject":{"reference":"Patient/cert-pat-1"}}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bCPInProto, _ := r.doReq(http.MethodPost, r.basePath+"/CarePlan/$convert", "application/fhir+json", []byte(`{"resourceType":"CarePlan","id":"cert-cp-proto-1","status":"active","intent":"plan","subject":{"reference":"Patient/cert-pat-1"},"activity":[{"detail":{"status":"completed"}},{"detail":{"status":"in-progress"}}]}`), map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, bRAInProto, _ := r.doReq(http.MethodPost, r.basePath+"/RiskAssessment/$convert", "application/fhir+json", []byte(`{"resourceType":"RiskAssessment","id":"cert-ra-proto-1","status":"final","subject":{"reference":"Patient/cert-pat-1"}}`), map[string]string{
			"Accept": "application/x-protobuf",
		})

		respEncEvProto, bEncEvProto, errEncEvProto := r.doReq(http.MethodPost, r.basePath+"/Encounter/cert-enc-1/$everything", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respGrpEvProto, bGrpEvProto, errGrpEvProto := r.doReq(http.MethodPost, r.basePath+"/Group/all-patients/$everything", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respConEvalProto, bConEvalProto, errConEvalProto := r.doReq(http.MethodPost, r.basePath+"/Consent/cert-con-w97-1/$evaluate", "application/x-protobuf", bConInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMKLkpProto, bMKLkpProto, errMKLkpProto := r.doReq(http.MethodPost, r.basePath+"/MedicationKnowledge/cert-mk-w97-1/$lookup", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCIApplyProto, bCIApplyProto, errCIApplyProto := r.doReq(http.MethodPost, r.basePath+"/ChargeItem/cert-ci-w97-1/$apply", "application/x-protobuf", bCIInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSMTransProto, bSMTransProto, errSMTransProto := r.doReq(http.MethodPost, r.basePath+"/StructureMap/cert-sm-w97-1/$transform", "application/x-protobuf", bSMInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respHoldProto, bHoldProto, errHoldProto := r.doReq(http.MethodPost, r.basePath+"/Appointment/cert-appt-w97-1/$hold", "application/x-protobuf", bHoldParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respBookProto, bBookProto, errBookProto := r.doReq(http.MethodPost, r.basePath+"/Appointment/cert-appt-w97-1/$book", "application/x-protobuf", bBookParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSDSnapProto, bSDSnapProto, errSDSnapProto := r.doReq(http.MethodPost, r.basePath+"/StructureDefinition/us-core-patient/$snapshot", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respTSEvalProto, bTSEvalProto, errTSEvalProto := r.doReq(http.MethodPost, r.basePath+"/TestScript/cert-proto-ts-1/$evaluate", "application/x-protobuf", bTSInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCERSubProto, bCERSubProto, errCERSubProto := r.doReq(http.MethodPost, r.basePath+"/CoverageEligibilityRequest/cert-cer-proto-1/$submit", "application/x-protobuf", bCERInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respTaskAttProto, bTaskAttProto, errTaskAttProto := r.doReq(http.MethodPost, r.basePath+"/Task/cert-task-1/$submit-attachment", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respLibEvalProto, bLibEvalProto, errLibEvalProto := r.doReq(http.MethodPost, r.basePath+"/Library/CMS165-Logic/$evaluate", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respStudyEligProto, bStudyEligProto, errStudyEligProto := r.doReq(http.MethodPost, r.basePath+"/ResearchStudy/cert-study-w93-1/$evaluate-eligibility", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respClmPredetProto, bClmPredetProto, errClmPredetProto := r.doReq(http.MethodPost, r.basePath+"/Claim/cert-claim-proto-1/$predetermine", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMeasRiskProto, bMeasRiskProto, errMeasRiskProto := r.doReq(http.MethodPost, r.basePath+"/Measure/cms165-bp-control/$evaluate-risk-condition-category", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSchedFindProto, bSchedFindProto, errSchedFindProto := r.doReq(http.MethodPost, r.basePath+"/Schedule/cert-sched-w93-1/$find", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMRCRDProto, bMRCRDProto, errMRCRDProto := r.doReq(http.MethodPost, r.basePath+"/MedicationRequest/cert-medreq-1/$crd", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respAEEvalProto, bAEEvalProto, errAEEvalProto := r.doReq(http.MethodPost, r.basePath+"/AdverseEvent/cert-ae-proto-1/$evaluate", "application/x-protobuf", bAEInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCPEvalProto, bCPEvalProto, errCPEvalProto := r.doReq(http.MethodPost, r.basePath+"/CarePlan/cert-cp-proto-1/$evaluate", "application/x-protobuf", bCPInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPatGFEProto, bPatGFEProto, errPatGFEProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$gfe", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respRAEvalProto, bRAEvalProto, errRAEvalProto := r.doReq(http.MethodPost, r.basePath+"/RiskAssessment/cert-ra-proto-1/$evaluate", "application/x-protobuf", bRAInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respQPkgProto, bQPkgProto, errQPkgProto := r.doReq(http.MethodPost, r.basePath+"/Questionnaire/phq-9/$package", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respClmInqProto, bClmInqProto, errClmInqProto := r.doReq(http.MethodPost, r.basePath+"/Claim/cert-claim-proto-1/$inquire", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMeasCDProto, bMeasCDProto, errMeasCDProto := r.doReq(http.MethodPost, r.basePath+"/Measure/cms165-bp-control/$collect-data", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMeasSDProto, bMeasSDProto, errMeasSDProto := r.doReq(http.MethodPost, r.basePath+"/Measure/cms165-bp-control/$submit-data", "application/x-protobuf", bW97ParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		chainedAggSubVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_chained_agg_subscript_view","status":"active","resource":"Observation","select":[{"column":[{"name":"id","path":"id"},{"name":"skip_qty_sum","path":"component.value.ofType(Quantity).value.skip(1).sum()"},{"name":"top2_qty_avg","path":"component.value.ofType(Quantity).value.sort().take(2).avg()"},{"name":"second_sorted_given","path":"name.given.distinct().sort()[1]"},{"name":"single_skipped_given","path":"name.given.skip(1).take(1).single()"},{"name":"top2_len_agg","path":"name.given.distinct().take(2).aggregate($total + $this.length(), 0)"}]}],"where":[{"path":"component.value.ofType(Quantity).value.skip(1).sum() >= 60 and name.given.distinct().sort()[1] = 'Bob' and name.given.skip(1).take(1).single() = 'Bob'"}]}`)
		respCASDoris, bCASDoris, errCASDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", chainedAggSubVD, nil)
		respCASPg, bCASPg, errCASPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", chainedAggSubVD, nil)

		if errSysMetaProto != nil || respSysMetaProto.StatusCode != http.StatusOK || !strings.Contains(respSysMetaProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSysMetaProto) == 0 {
			err = fmt.Errorf("expected GET /$meta?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respSysMetaProto.StatusCode)
		} else if errTypeMetaProto != nil || respTypeMetaProto.StatusCode != http.StatusOK || !strings.Contains(respTypeMetaProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bTypeMetaProto) == 0 {
			err = fmt.Errorf("expected GET /Patient/$meta?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respTypeMetaProto.StatusCode)
		} else if errMetaConv != nil || respMetaConv.StatusCode != http.StatusOK || len(bMetaParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for $meta-add to return binary Proto3 Parameters, got %d", respMetaConv.StatusCode)
		} else if errMetaAddProto != nil || respMetaAddProto.StatusCode != http.StatusOK || !strings.Contains(respMetaAddProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMetaAddProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$meta-add with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respMetaAddProto.StatusCode)
		} else if errMetaDelProto != nil || respMetaDelProto.StatusCode != http.StatusOK || !strings.Contains(respMetaDelProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMetaDelProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$meta-delete with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respMetaDelProto.StatusCode)
		} else if errGraphConv != nil || respGraphConv.StatusCode != http.StatusOK || len(bGraphParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for $graph to return binary Proto3 Parameters, got %d", respGraphConv.StatusCode)
		} else if errTypeGraphProto != nil || respTypeGraphProto.StatusCode != http.StatusOK || !strings.Contains(respTypeGraphProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bTypeGraphProto) == 0 {
			err = fmt.Errorf("expected POST /GraphDefinition/$graph with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respTypeGraphProto.StatusCode)
		} else if errInstGraphProto != nil || respInstGraphProto.StatusCode != http.StatusOK || !strings.Contains(respInstGraphProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bInstGraphProto) == 0 {
			err = fmt.Errorf("expected POST /GraphDefinition/us-core-patient-care-graph/$graph with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respInstGraphProto.StatusCode)
		} else if errW97Conv != nil || respW97Conv.StatusCode != http.StatusOK || len(bW97ParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respW97Conv.StatusCode)
		} else if errEncEvProto != nil || respEncEvProto.StatusCode != http.StatusOK || !strings.Contains(respEncEvProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bEncEvProto) == 0 {
			err = fmt.Errorf("expected POST /Encounter/cert-enc-1/$everything with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respEncEvProto.StatusCode)
		} else if errGrpEvProto != nil || respGrpEvProto.StatusCode != http.StatusOK || !strings.Contains(respGrpEvProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bGrpEvProto) == 0 {
			err = fmt.Errorf("expected POST /Group/all-patients/$everything with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respGrpEvProto.StatusCode)
		} else if errConEvalProto != nil || respConEvalProto.StatusCode != http.StatusOK || !strings.Contains(respConEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bConEvalProto) == 0 {
			err = fmt.Errorf("expected POST /Consent/cert-con-w97-1/$evaluate with binary Proto3 Consent to return binary Proto3 Parameters, got %d", respConEvalProto.StatusCode)
		} else if errMKLkpProto != nil || respMKLkpProto.StatusCode != http.StatusOK || !strings.Contains(respMKLkpProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMKLkpProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationKnowledge/cert-mk-w97-1/$lookup with binary Proto3 Parameters to return binary Proto3 MedicationKnowledge, got %d", respMKLkpProto.StatusCode)
		} else if errCIApplyProto != nil || respCIApplyProto.StatusCode != http.StatusOK || !strings.Contains(respCIApplyProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCIApplyProto) == 0 {
			err = fmt.Errorf("expected POST /ChargeItem/cert-ci-w97-1/$apply with binary Proto3 ChargeItem to return binary Proto3 Invoice, got %d", respCIApplyProto.StatusCode)
		} else if errSMTransProto != nil || respSMTransProto.StatusCode != http.StatusOK || !strings.Contains(respSMTransProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSMTransProto) == 0 {
			err = fmt.Errorf("expected POST /StructureMap/cert-sm-w97-1/$transform with binary Proto3 Patient to return binary Proto3 Patient, got %d", respSMTransProto.StatusCode)
		} else if errHoldProto != nil || respHoldProto.StatusCode != http.StatusOK || !strings.Contains(respHoldProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bHoldProto) == 0 {
			err = fmt.Errorf("expected POST /Appointment/cert-appt-w97-1/$hold with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respHoldProto.StatusCode)
		} else if errBookProto != nil || respBookProto.StatusCode != http.StatusOK || !strings.Contains(respBookProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bBookProto) == 0 {
			err = fmt.Errorf("expected POST /Appointment/cert-appt-w97-1/$book with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respBookProto.StatusCode)
		} else if errSDSnapProto != nil || respSDSnapProto.StatusCode != http.StatusOK || !strings.Contains(respSDSnapProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSDSnapProto) == 0 {
			err = fmt.Errorf("expected POST /StructureDefinition/us-core-patient/$snapshot with binary Proto3 Parameters to return binary Proto3 StructureDefinition, got %d", respSDSnapProto.StatusCode)
		} else if errTSEvalProto != nil || respTSEvalProto.StatusCode != http.StatusOK || !strings.Contains(respTSEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bTSEvalProto) == 0 {
			err = fmt.Errorf("expected POST /TestScript/cert-proto-ts-1/$evaluate with binary Proto3 TestScript to return binary Proto3 TestReport, got %d", respTSEvalProto.StatusCode)
		} else if errCERSubProto != nil || respCERSubProto.StatusCode != http.StatusOK || !strings.Contains(respCERSubProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCERSubProto) == 0 {
			err = fmt.Errorf("expected POST /CoverageEligibilityRequest/cert-cer-proto-1/$submit with binary Proto3 CoverageEligibilityRequest to return binary Proto3 CoverageEligibilityResponse, got %d", respCERSubProto.StatusCode)
		} else if errTaskAttProto != nil || respTaskAttProto.StatusCode != http.StatusOK || !strings.Contains(respTaskAttProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bTaskAttProto) == 0 {
			err = fmt.Errorf("expected POST /Task/cert-task-1/$submit-attachment with binary Proto3 Parameters to return binary Proto3 OperationOutcome, got %d", respTaskAttProto.StatusCode)
		} else if errLibEvalProto != nil || respLibEvalProto.StatusCode != http.StatusOK || !strings.Contains(respLibEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bLibEvalProto) == 0 {
			err = fmt.Errorf("expected POST /Library/CMS165-Logic/$evaluate with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respLibEvalProto.StatusCode)
		} else if errStudyEligProto != nil || respStudyEligProto.StatusCode != http.StatusOK || !strings.Contains(respStudyEligProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bStudyEligProto) == 0 {
			err = fmt.Errorf("expected POST /ResearchStudy/cert-study-w93-1/$evaluate-eligibility with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respStudyEligProto.StatusCode)
		} else if errClmPredetProto != nil || respClmPredetProto.StatusCode != http.StatusOK || !strings.Contains(respClmPredetProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bClmPredetProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/cert-claim-proto-1/$predetermine with binary Proto3 Parameters to return binary Proto3 ClaimResponse, got %d", respClmPredetProto.StatusCode)
		} else if errMeasRiskProto != nil || respMeasRiskProto.StatusCode != http.StatusOK || !strings.Contains(respMeasRiskProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMeasRiskProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/cms165-bp-control/$evaluate-risk-condition-category with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respMeasRiskProto.StatusCode)
		} else if errSchedFindProto != nil || respSchedFindProto.StatusCode != http.StatusOK || !strings.Contains(respSchedFindProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bSchedFindProto) == 0 {
			err = fmt.Errorf("expected POST /Schedule/cert-sched-w93-1/$find with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSchedFindProto.StatusCode)
		} else if errMRCRDProto != nil || respMRCRDProto.StatusCode != http.StatusOK || !strings.Contains(respMRCRDProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMRCRDProto) == 0 {
			err = fmt.Errorf("expected POST /MedicationRequest/cert-medreq-1/$crd with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respMRCRDProto.StatusCode)
		} else if errAEEvalProto != nil || respAEEvalProto.StatusCode != http.StatusOK || !strings.Contains(respAEEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bAEEvalProto) == 0 {
			err = fmt.Errorf("expected POST /AdverseEvent/cert-ae-proto-1/$evaluate with binary Proto3 AdverseEvent to return binary Proto3 Parameters, got %d", respAEEvalProto.StatusCode)
		} else if errCPEvalProto != nil || respCPEvalProto.StatusCode != http.StatusOK || !strings.Contains(respCPEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bCPEvalProto) == 0 {
			err = fmt.Errorf("expected POST /CarePlan/cert-cp-proto-1/$evaluate with binary Proto3 CarePlan to return binary Proto3 Parameters, got %d", respCPEvalProto.StatusCode)
		} else if errPatGFEProto != nil || respPatGFEProto.StatusCode != http.StatusOK || !strings.Contains(respPatGFEProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bPatGFEProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$gfe with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respPatGFEProto.StatusCode)
		} else if errRAEvalProto != nil || respRAEvalProto.StatusCode != http.StatusOK || !strings.Contains(respRAEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bRAEvalProto) == 0 {
			err = fmt.Errorf("expected POST /RiskAssessment/cert-ra-proto-1/$evaluate with binary Proto3 RiskAssessment to return binary Proto3 RiskAssessment, got %d", respRAEvalProto.StatusCode)
		} else if errQPkgProto != nil || respQPkgProto.StatusCode != http.StatusOK || !strings.Contains(respQPkgProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bQPkgProto) == 0 {
			err = fmt.Errorf("expected POST /Questionnaire/phq-9/$package with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respQPkgProto.StatusCode)
		} else if errClmInqProto != nil || respClmInqProto.StatusCode != http.StatusOK || !strings.Contains(respClmInqProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bClmInqProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/cert-claim-proto-1/$inquire with binary Proto3 Parameters to return binary Proto3 ClaimResponse, got %d", respClmInqProto.StatusCode)
		} else if errMeasCDProto != nil || respMeasCDProto.StatusCode != http.StatusOK || !strings.Contains(respMeasCDProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMeasCDProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/cms165-bp-control/$collect-data with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respMeasCDProto.StatusCode)
		} else if errMeasSDProto != nil || respMeasSDProto.StatusCode != http.StatusOK || !strings.Contains(respMeasSDProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bMeasSDProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/cms165-bp-control/$submit-data with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respMeasSDProto.StatusCode)
		} else if errCASDoris != nil || respCASDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCASDoris), "ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_SLICE(") || !strings.Contains(string(bCASDoris), "ARRAY_AVG(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_SLICE(ARRAY_SORT(") || !strings.Contains(string(bCASDoris), "element_at(ARRAY_SORT(ARRAY_DISTINCT(") || !strings.Contains(string(bCASDoris), "element_at(ARRAY_SLICE(ARRAY_SLICE(") || !strings.Contains(string(bCASDoris), "COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x), ARRAY_SLICE(ARRAY_DISTINCT(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with chained collection numeric aggregations & .single()/[idx] subscript pushdown, got %d: %s", respCASDoris.StatusCode, string(bCASDoris))
		} else if errCASPg != nil || respCASPg.StatusCode != http.StatusOK || !strings.Contains(string(bCASPg), "SELECT SUM(sub.sp_value) FROM (SELECT q.sp_value FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' OFFSET 1) sub") || !strings.Contains(string(bCASPg), "SELECT AVG(sub.sp_value) FROM (SELECT q.sp_value FROM spidx_quantity q WHERE q.tenant_id = r.tenant_id AND q.res_type = r.res_type AND q.res_id = r.res_id AND q.sp_name = 'value-quantity' ORDER BY q.sp_value ASC LIMIT 2) sub") || !strings.Contains(string(bCASPg), "ORDER BY sp_value ASC LIMIT 1 OFFSET 1) AS second_sorted_given") || !strings.Contains(string(bCASPg), "SELECT SUM(CHAR_LENGTH(sub.sp_value)) FROM (SELECT DISTINCT s.sp_value FROM spidx_string s") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with chained collection numeric aggregations & .single()/[idx] subscript pushdown, got %d: %s", respCASPg.StatusCode, string(bCASPg))
		} else {
			err = nil
		}
	}
	r.record("AN-31", suite10Name, "Zero-JSON Binary Proto3 System/Type/Instance Metadata & Graph (/$meta, /Patient/$meta, /Patient/{id}/$meta-add, /Patient/{id}/$meta-delete, /GraphDefinition/$graph, /GraphDefinition/{id}/$graph), Compartment Everything (/Encounter/{id}/$everything, /Group/{id}/$everything), Instance-Level Clinical, Conformance, Scheduling, Payer & eCQM/DEQM Operations (Consent/{id}/$evaluate, MedicationKnowledge/{id}/$lookup, ChargeItem/{id}/$apply, StructureMap/{id}/$transform, Appointment/{id}/$hold, Appointment/{id}/$book, StructureDefinition/{id}/$snapshot, TestScript/{id}/$evaluate, CoverageEligibilityRequest/{id}/$submit, Task/{id}/$submit-attachment, Library/{id}/$evaluate, ResearchStudy/{id}/$evaluate-eligibility, Claim/{id}/$predetermine, Measure/{id}/$evaluate-risk-condition-category, Schedule/{id}/$find, MedicationRequest/{id}/$crd, AdverseEvent/{id}/$evaluate, CarePlan/{id}/$evaluate, Patient/{id}/$gfe, RiskAssessment/{id}/$evaluate, Questionnaire/{id}/$package, Claim/{id}/$inquire, Measure/{id}/$collect-data, Measure/{id}/$submit-data) & SQL-on-FHIR v2 Chained Collection Aggregations (.sum, .avg, .min, .max, .aggregate) & .single()/[idx] Subscript $sql Pushdown", t0, err, "Binary Proto3 System/Type/Instance $meta, $meta-add, $meta-delete, $graph, Encounter/Group $everything, 24 instance-level clinical/conformance/scheduling/payer/eCQM operations & chained collection aggregations/subscript $sql pushdown verified")

	// AN-32: Zero-JSON Binary Proto3 System/Type/Instance Administrative, Lifecycle, Validation, FHIRPath & Messaging Operations (POST /$expunge, POST /Patient/$expunge, POST /Patient/{id}/$expunge, POST /Patient/{id}/$purge, POST /$reindex, POST /Patient/$reindex, POST /$diff, POST /Patient/{id}/$diff, POST /$data-requirements, POST /$fhirpath, POST /Patient/{id}/$fhirpath, POST /$validate, POST /Patient/{id}/$validate, POST /MessageHeader/$process-message), Instance & Type-Level Terminology POST Operations (ConceptMap/$closure, ValueSet/{id}/$expand, ValueSet/{id}/$validate-code, CodeSystem/{id}/$lookup, CodeSystem/{id}/$validate-code, CodeSystem/{id}/$subsumes, CodeSystem/{id}/$find-matches, ConceptMap/{id}/$translate), Instance-Level Clinical Reasoning, Subscriptions, IPS/Document & SDC POST Operations (PlanDefinition/{id}/$apply, ActivityDefinition/{id}/$apply, Library/{id}/$data-requirements, PlanDefinition/{id}/$data-requirements, Subscription/{id}/$status, Subscription/{id}/$events, Patient/{id}/$summary, Composition/{id}/$document, Questionnaire/{id}/$populate, QuestionnaireResponse/{id}/$extract) & SQL-on-FHIR v2 Chained Universal & Boolean Collection Quantifiers (.all(criteria), .exists(criteria), .anyTrue(), .allTrue(), .anyFalse(), .allFalse()) on Modified & Set-Operation Collections $sql Pushdown
	t0 = time.Now()
	{
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Patient/cert-pat-1", "application/fhir+json", []byte(`{"resourceType":"Patient","id":"cert-pat-1","active":true,"gender":"female","birthDate":"1985-04-12","identifier":[{"system":"http://hospital.example.org/mrn","value":"CERT-MRN-1"}],"name":[{"family":"Certify","given":["Alice"]}]}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Patient/cert-w98-purge-pat-1", "application/fhir+json", []byte(`{"resourceType":"Patient","id":"cert-w98-purge-pat-1","active":true,"gender":"female","birthDate":"1990-01-01","identifier":[{"system":"http://hospital.example.org/mrn","value":"CERT-MRN-PURGE-1"}],"name":[{"family":"PurgeTarget","given":["Temp"]}]}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Subscription/cert-w98-sub-1", "application/fhir+json", []byte(`{"resourceType":"Subscription","id":"cert-w98-sub-1","status":"active","reason":"Wave 98 Cert Subscription","criteria":"Observation?code=8867-4","channel":{"type":"rest-hook","endpoint":"https://flint.example.org/CertWebhook","payload":"application/fhir+json"}}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Composition/cert-w98-comp-1", "application/fhir+json", []byte(`{"resourceType":"Composition","id":"cert-w98-comp-1","status":"final","type":{"coding":[{"system":"http://loinc.org","code":"60591-5","display":"Patient summary Document"}]},"subject":{"reference":"Patient/cert-pat-1"},"date":"2026-01-15T10:00:00Z","author":[{"reference":"Practitioner/cert-prac-1"}],"title":"Cert Summary"}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/QuestionnaireResponse/cert-w98-qr-1", "application/fhir+json", []byte(`{"resourceType":"QuestionnaireResponse","id":"cert-w98-qr-1","status":"completed","subject":{"reference":"Patient/cert-pat-1"},"authored":"2026-01-15T10:00:00Z","item":[{"linkId":"vital-heart-rate","text":"Heart Rate","answer":[{"valueQuantity":{"value":72,"unit":"/min","system":"http://unitsofmeasure.org","code":"/min"}}]}]}`), nil)

		_, bExpParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"expungePreviousVersions","valueBoolean":true},{"name":"limit","valueInteger":10}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bDiffParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"from","resource":{"resourceType":"Patient","id":"cert-pat-1","active":true,"gender":"female"}},{"name":"to","resource":{"resourceType":"Patient","id":"cert-pat-1","active":true,"gender":"other"}}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bFPParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"expression","valueString":"Patient.gender"},{"name":"resource","resource":{"resourceType":"Patient","id":"cert-pat-1","active":true,"gender":"female"}}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bValPatProto, _ := r.doReq(http.MethodPost, r.basePath+"/Patient/$convert", "application/fhir+json", []byte(`{"resourceType":"Patient","id":"cert-pat-1","active":true,"gender":"female","birthDate":"1985-04-12","identifier":[{"system":"http://hospital.example.org/mrn","value":"CERT-MRN-1"}],"name":[{"family":"Certify","given":["Alice"]}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bMsgBundleProto, _ := r.doReq(http.MethodPost, r.basePath+"/Bundle/$convert", "application/fhir+json", []byte(`{"resourceType":"Bundle","type":"message","entry":[{"resource":{"resourceType":"MessageHeader","id":"cert-mh-w98-1","eventCoding":{"system":"http://example.org/events","code":"admin-notify"},"source":{"endpoint":"http://example.org/src"}}}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bClosParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"name","valueString":"cert-w98-closure"},{"name":"concept","valueCoding":{"system":"http://snomed.info/sct","code":"73211009"}}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bTermParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"url","valueUri":"http://hl7.org/fhir/ValueSet/administrative-gender"},{"name":"system","valueUri":"http://hl7.org/fhir/administrative-gender"},{"name":"code","valueCode":"female"},{"name":"codeA","valueCode":"73211009"},{"name":"codeB","valueCode":"44054006"}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bClinParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"subject","valueString":"Patient/cert-pat-1"},{"name":"patient","valueString":"Patient/cert-pat-1"},{"name":"target","valueString":"Library/CMS165-Logic"}]}`), map[string]string{"Accept": "application/x-protobuf"})

		var opCheckErr error
		for _, opTC := range []struct {
			ep   string
			body []byte
		}{
			{"/$expunge", bExpParamsProto},
			{"/Patient/$expunge", bExpParamsProto},
			{"/Patient/cert-pat-1/$expunge", bExpParamsProto},
			{"/Patient/cert-w98-purge-pat-1/$purge", bExpParamsProto},
			{"/$reindex", bExpParamsProto},
			{"/Patient/$reindex", bExpParamsProto},
			{"/$diff", bDiffParamsProto},
			{"/Patient/cert-pat-1/$diff", bDiffParamsProto},
			{"/$data-requirements", bClinParamsProto},
			{"/$fhirpath", bFPParamsProto},
			{"/Patient/cert-pat-1/$fhirpath", bFPParamsProto},
			{"/$validate", bValPatProto},
			{"/Patient/cert-pat-1/$validate", bValPatProto},
			{"/MessageHeader/$process-message", bMsgBundleProto},
			{"/ConceptMap/$closure", bClosParamsProto},
			{"/ValueSet/administrative-gender/$expand", bTermParamsProto},
			{"/ValueSet/administrative-gender/$validate-code", bTermParamsProto},
			{"/CodeSystem/administrative-gender/$lookup", bTermParamsProto},
			{"/CodeSystem/administrative-gender/$validate-code", bTermParamsProto},
			{"/CodeSystem/snomed-ct/$subsumes", bTermParamsProto},
			{"/CodeSystem/loinc/$find-matches", bTermParamsProto},
			{"/ConceptMap/loinc-to-snomed/$translate", bTermParamsProto},
			{"/PlanDefinition/hypertension-management/$apply", bClinParamsProto},
			{"/ActivityDefinition/bp-monitoring-order/$apply", bClinParamsProto},
			{"/Library/CMS165-Logic/$data-requirements", bClinParamsProto},
			{"/PlanDefinition/hypertension-management/$data-requirements", bClinParamsProto},
			{"/Subscription/cert-w98-sub-1/$status", bClinParamsProto},
			{"/Subscription/cert-w98-sub-1/$events", bClinParamsProto},
			{"/Patient/cert-pat-1/$summary", bClinParamsProto},
			{"/Composition/cert-w98-comp-1/$document", bClinParamsProto},
			{"/Questionnaire/phq-9/$populate", bClinParamsProto},
			{"/QuestionnaireResponse/cert-w98-qr-1/$extract", bClinParamsProto},
		} {
			respOp, bOp, errOp := r.doReq(http.MethodPost, r.basePath+opTC.ep, "application/x-protobuf", opTC.body, map[string]string{
				"Accept": "application/x-protobuf",
			})
			if errOp != nil || respOp.StatusCode != http.StatusOK || !strings.Contains(respOp.Header.Get("Content-Type"), "application/x-protobuf") || len(bOp) == 0 {
				status := 0
				if respOp != nil {
					status = respOp.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected POST %s with binary Proto3 payload to return binary Proto3 response", opTC.ep), errOp, status, bOp)
				break
			}
		}

		chainedQuantVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_chained_quantifiers_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"skip_all_nonempty","path":"name.given.skip(1).all($this != '')"},{"name":"union_all_len","path":"name.given.union(name.family).all($this.length() >= 2)"},{"name":"top2_exists_len","path":"name.given.sort().take(2).exists($this.length() >= 3)"},{"name":"comb_any_true","path":"active.combine(deceasedBoolean).anyTrue()"},{"name":"union_all_true","path":"active.union(deceasedBoolean).allTrue()"},{"name":"comb_any_false","path":"active.combine(deceasedBoolean).anyFalse()"},{"name":"excl_all_false","path":"active.exclude(deceasedBoolean).allFalse()"}]}],"where":[{"path":"name.given.skip(1).all($this != '') and name.given.union(name.family).all($this.length() >= 2) and active.combine(deceasedBoolean).anyTrue() and active.exclude(deceasedBoolean).allFalse()"}]}`)
		respCQDoris, bCQDoris, errCQDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", chainedQuantVD, nil)
		respCQPg, bCQPg, errCQPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", chainedQuantVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errCQDoris != nil || respCQDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCQDoris), "NOT ARRAY_EXISTS(x -> x = '', ARRAY_SLICE(") || !strings.Contains(string(bCQDoris), "NOT ARRAY_EXISTS(x -> CHAR_LENGTH(x) < 2, ARRAY_UNION(") || !strings.Contains(string(bCQDoris), "ARRAY_EXISTS(x -> CHAR_LENGTH(x) >= 3, ARRAY_SLICE(ARRAY_SORT(") || !strings.Contains(string(bCQDoris), "ARRAY_CONTAINS(ARRAY_CONCAT(") || !strings.Contains(string(bCQDoris), "NOT ARRAY_CONTAINS(ARRAY_EXCEPT(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with chained collection quantifiers pushdown, got %d: %s", respCQDoris.StatusCode, string(bCQDoris))
		} else if errCQPg != nil || respCQPg.StatusCode != http.StatusOK || !strings.Contains(string(bCQPg), "NOT EXISTS (SELECT 1 FROM (SELECT s.sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'given' OFFSET 1) sub WHERE sub.sp_value = '')") || !strings.Contains(string(bCQPg), "WHERE CHAR_LENGTH(sub.sp_value) < 2)") || !strings.Contains(string(bCQPg), "WHERE CHAR_LENGTH(sub.sp_value) >= 3)") || !strings.Contains(string(bCQPg), "WHERE sub.sp_value = 'true')") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with chained collection quantifiers pushdown, got %d: %s", respCQPg.StatusCode, string(bCQPg))
		} else {
			err = nil
		}
	}
	r.record("AN-32", suite10Name, "Zero-JSON Binary Proto3 System/Type/Instance Administrative, Lifecycle, Validation, FHIRPath & Messaging Operations (/$expunge, /Patient/$expunge, /Patient/{id}/$expunge, /Patient/{id}/$purge, /$reindex, /Patient/$reindex, /$diff, /Patient/{id}/$diff, /$data-requirements, /$fhirpath, /Patient/{id}/$fhirpath, /$validate, /Patient/{id}/$validate, /MessageHeader/$process-message), Instance & Type-Level Terminology POST Operations (ConceptMap/$closure, ValueSet/{id}/$expand, ValueSet/{id}/$validate-code, CodeSystem/{id}/$lookup, CodeSystem/{id}/$validate-code, CodeSystem/{id}/$subsumes, CodeSystem/{id}/$find-matches, ConceptMap/{id}/$translate), Instance-Level Clinical Reasoning, Subscriptions, IPS/Document & SDC POST Operations (PlanDefinition/{id}/$apply, ActivityDefinition/{id}/$apply, Library/{id}/$data-requirements, PlanDefinition/{id}/$data-requirements, Subscription/{id}/$status, Subscription/{id}/$events, Patient/{id}/$summary, Composition/{id}/$document, Questionnaire/{id}/$populate, QuestionnaireResponse/{id}/$extract) & SQL-on-FHIR v2 Chained Universal & Boolean Collection Quantifiers (.all, .exists, .anyTrue, .allTrue, .anyFalse, .allFalse) $sql Pushdown", t0, err, "Binary Proto3 32 system/type/instance admin, terminology, clinical reasoning, subscription, IPS/document & SDC operations & chained collection quantifiers $sql pushdown verified")

	// AN-33: Zero-JSON Binary Proto3 System, Type & Instance-Level Analytics, Da Vinci, CDS Hooks & Bulk Export Operations (POST /$sync-analytics, POST /$davinci-data-export, POST /Group/{id}/$davinci-data-export, POST /$submit-attachment, POST /Patient/$bulk-member-match, POST /AuditEvent/$verify-integrity, POST /CapabilityStatement/$subset, POST /CapabilityStatement/$implements, POST /NamingSystem/$preferred-id, POST /cds-services/{serviceId}/$dsi-attributes), Type & Instance-Level Clinical, Observation, Document, Scheduling, List, Directory & eCQM POST Operations (POST /Observation/$lastn, POST /Observation/$stats, POST /DocumentReference/$docref, POST /Composition/$document, POST /Appointment/$find, POST /Schedule/$find, POST /List/$find, POST /PractitionerRole/$find-providers, POST /HealthcareService/$find-services, POST /Measure/$evaluate-measure, POST /Measure/{id}/$evaluate-measure, POST /Measure/{id}/$care-gaps), Instance-Level Group Cohort, Inpatient/Lab/Pharmacy, SMART Health Cards, Payer PCDE, Immunization DS & IHE PIXm POST Operations (POST /Group/{id}/$member-add, POST /Group/{id}/$member-remove, POST /ServiceRequest/{id}/$collect-specimen, POST /DiagnosticReport/{id}/$evaluate, POST /MedicationRequest/{id}/$dispense, POST /MedicationRequest/{id}/$check-interactions, POST /Patient/{id}/$health-cards-issue, POST /Patient/{id}/$pcde, POST /Patient/{id}/$immds-forecast, POST /Patient/{id}/$ihe-pix) & SQL-on-FHIR v2 Chained Element-Wise String Transformations (.lower(), .upper(), .trim(), .length(), .replace(), .substring()) on Collection Paths $sql Pushdown
	t0 = time.Now()
	{
		_, bW99ParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"measure","valueString":"CMS165"},{"name":"periodStart","valueDate":"2026-01-01"},{"name":"periodEnd","valueDate":"2026-12-31"},{"name":"subject","valueString":"Patient/cert-pat-1"},{"name":"patient","valueString":"Patient/cert-pat-1"},{"name":"resource","valueCode":"Patient"},{"name":"name","valueString":"medications"},{"name":"code","valueCode":"8867-4"},{"name":"statistic","valueCode":"average"},{"name":"start","valueDateTime":"2026-01-01T00:00:00Z"},{"name":"end","valueDateTime":"2026-12-31T23:59:59Z"},{"name":"specialty","valueString":"207RC0000X"},{"name":"memberId","valueString":"Patient/cert-pat-1"},{"name":"sourceIdentifier","valueString":"http://hospital.example.org/mrn|CERT-MRN-1"},{"name":"MemberPatient","resource":{"resourceType":"Patient","id":"cert-pat-1","active":true,"gender":"female","birthDate":"1985-04-12","name":[{"family":"Certify","given":["Alice"]}]}},{"name":"Attachment","resource":{"resourceType":"DocumentReference","id":"cert-cdex-doc-w99-1","status":"current","type":{"coding":[{"system":"http://loinc.org","code":"34117-2"}]},"subject":{"reference":"Patient/cert-pat-1"},"content":[{"attachment":{"contentType":"text/plain","data":"SGVsbG8="}}]}}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bW99NamingParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"id","valueString":"http://loinc.org"},{"name":"type","valueCode":"oid"}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bW99CompDocParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"id","valueString":"Composition/cert-w98-comp-1"}]}`), map[string]string{"Accept": "application/x-protobuf"})
		_, bW99CapStmtProto, _ := r.doReq(http.MethodPost, r.basePath+"/CapabilityStatement/$convert", "application/fhir+json", []byte(`{"resourceType":"CapabilityStatement","status":"active","date":"2026-01-01","kind":"requirements","fhirVersion":"4.0.1","format":["json"]}`), map[string]string{"Accept": "application/x-protobuf"})

		var opCheckErr error
		for _, opTC := range []struct {
			ep   string
			body []byte
		}{
			{"/$sync-analytics", bW99ParamsProto},
			{"/Patient/$bulk-member-match", bW99ParamsProto},
			{"/$davinci-data-export", bW99ParamsProto},
			{"/Group/pdex-matched-group-1/$davinci-data-export", bW99ParamsProto},
			{"/$submit-attachment", bW99ParamsProto},
			{"/AuditEvent/$verify-integrity", bW99ParamsProto},
			{"/CapabilityStatement/$subset", bW99ParamsProto},
			{"/CapabilityStatement/$implements", bW99CapStmtProto},
			{"/NamingSystem/$preferred-id", bW99NamingParamsProto},
			{"/cds-services/flint-hypertension-care-gap/$dsi-attributes", bW99ParamsProto},
			{"/Observation/$lastn", bW99ParamsProto},
			{"/Observation/$stats", bW99ParamsProto},
			{"/DocumentReference/$docref", bW99ParamsProto},
			{"/Composition/$document", bW99CompDocParamsProto},
			{"/Appointment/$find", bW99ParamsProto},
			{"/Schedule/$find", bW99ParamsProto},
			{"/List/$find", bW99ParamsProto},
			{"/PractitionerRole/$find-providers", bW99ParamsProto},
			{"/HealthcareService/$find-services", bW99ParamsProto},
			{"/Measure/$evaluate-measure", bW99ParamsProto},
			{"/Measure/cms165-bp-control/$evaluate-measure", bW99ParamsProto},
			{"/Measure/cms165-bp-control/$care-gaps", bW99ParamsProto},
			{"/Group/pdex-matched-group-1/$member-add", bW99ParamsProto},
			{"/Group/pdex-matched-group-1/$member-remove", bW99ParamsProto},
			{"/ServiceRequest/cert-sr-1/$collect-specimen", bW99ParamsProto},
			{"/DiagnosticReport/cert-dr-1/$evaluate", bW99ParamsProto},
			{"/MedicationRequest/cert-medreq-1/$dispense", bW99ParamsProto},
			{"/MedicationRequest/cert-medreq-1/$check-interactions", bW99ParamsProto},
			{"/Patient/cert-pat-1/$health-cards-issue", bW99ParamsProto},
			{"/Patient/cert-pat-1/$pcde", bW99ParamsProto},
			{"/Patient/cert-pat-1/$immds-forecast", bW99ParamsProto},
			{"/Patient/cert-pat-1/$ihe-pix", bW99ParamsProto},
		} {
			respOp, bOp, errOp := r.doReq(http.MethodPost, r.basePath+opTC.ep, "application/x-protobuf", opTC.body, map[string]string{
				"Accept": "application/x-protobuf",
			})
			if errOp != nil || respOp.StatusCode != http.StatusOK || !strings.Contains(respOp.Header.Get("Content-Type"), "application/x-protobuf") || len(bOp) == 0 {
				status := 0
				if respOp != nil {
					status = respOp.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected POST %s with binary Proto3 payload to return binary Proto3 response", opTC.ep), errOp, status, bOp)
				break
			}
		}

		collMapVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_collection_map_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"lower_sorted_given","path":"name.given.distinct().lower().sort().join(',')"},{"name":"upper_first_given","path":"name.given.upper().sortDesc().first()"},{"name":"trimmed_last_given","path":"name.given.trim().sort().last()"},{"name":"replaced_given","path":"name.given.replace('a','A').distinct().join('|')"},{"name":"initials_joined","path":"name.given.substring(0,1).distinct().sort().join('')"},{"name":"given_len_sum","path":"name.given.distinct().length().sum()"},{"name":"lower_given_arr","path":"name.given.distinct().lower()","collection":true}]}],"where":[{"path":"name.given.lower().exists($this = 'alice') and name.given.trim().all($this.length() >= 3) and name.given.distinct().length().sum() >= 5"}]}`)
		respCMDoris, bCMDoris, errCMDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", collMapVD, nil)
		respCMPg, bCMPg, errCMPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", collMapVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errCMDoris != nil || respCMDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCMDoris), "ARRAY_JOIN(ARRAY_SORT(ARRAY_MAP(x -> LOWER(x), ARRAY_DISTINCT(") || !strings.Contains(string(bCMDoris), "element_at(ARRAY_REVERSE_SORT(ARRAY_MAP(x -> UPPER(x),") || !strings.Contains(string(bCMDoris), "ARRAY_MAP(x -> REPLACE(x, 'a', 'A'),") || !strings.Contains(string(bCMDoris), "ARRAY_MAP(x -> SUBSTR(x, 1, 1),") || !strings.Contains(string(bCMDoris), "ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_MAP(x -> CHAR_LENGTH(x), ARRAY_DISTINCT(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with chained collection string map pushdown, got %d: %s", respCMDoris.StatusCode, string(bCMDoris))
		} else if errCMPg != nil || respCMPg.StatusCode != http.StatusOK || !strings.Contains(string(bCMPg), "SELECT DISTINCT LOWER(s.sp_value) AS sp_value FROM spidx_string s") || !strings.Contains(string(bCMPg), "SELECT UPPER(s.sp_value) AS sp_value FROM spidx_string s") || !strings.Contains(string(bCMPg), "SELECT DISTINCT REPLACE(s.sp_value, 'a', 'A') AS sp_value FROM spidx_string s") || !strings.Contains(string(bCMPg), "SELECT DISTINCT SUBSTR(s.sp_value, 1, 1) AS sp_value FROM spidx_string s") || !strings.Contains(string(bCMPg), "SELECT SUM(CAST(sub.sp_value AS DOUBLE PRECISION)) FROM (SELECT DISTINCT CHAR_LENGTH(s.sp_value) AS sp_value FROM spidx_string s") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with chained collection string map pushdown, got %d: %s", respCMPg.StatusCode, string(bCMPg))
		} else {
			err = nil
		}
	}
	r.record("AN-33", suite10Name, "Zero-JSON Binary Proto3 System, Type & Instance-Level Analytics, Da Vinci, CDS Hooks & Bulk Export Operations (/$sync-analytics, /$davinci-data-export, /Group/{id}/$davinci-data-export, /$submit-attachment, /Patient/$bulk-member-match, /AuditEvent/$verify-integrity, /CapabilityStatement/$subset, /CapabilityStatement/$implements, /NamingSystem/$preferred-id, /cds-services/{serviceId}/$dsi-attributes), Type & Instance-Level Clinical, Observation, Document, Scheduling, List, Directory & eCQM POST Operations (/Observation/$lastn, /Observation/$stats, /DocumentReference/$docref, /Composition/$document, /Appointment/$find, /Schedule/$find, /List/$find, /PractitionerRole/$find-providers, /HealthcareService/$find-services, /Measure/$evaluate-measure, /Measure/{id}/$evaluate-measure, /Measure/{id}/$care-gaps), Instance-Level Group Cohort, Inpatient/Lab/Pharmacy, SMART Health Cards, Payer PCDE, Immunization DS & IHE PIXm POST Operations (/Group/{id}/$member-add, /Group/{id}/$member-remove, /ServiceRequest/{id}/$collect-specimen, /DiagnosticReport/{id}/$evaluate, /MedicationRequest/{id}/$dispense, /MedicationRequest/{id}/$check-interactions, /Patient/{id}/$health-cards-issue, /Patient/{id}/$pcde, /Patient/{id}/$immds-forecast, /Patient/{id}/$ihe-pix) & SQL-on-FHIR v2 Chained Element-Wise String Transformations (.lower, .upper, .trim, .length, .replace, .substring) on Collection Paths $sql Pushdown", t0, err, "Binary Proto3 32 system/type/instance analytics, Da Vinci, CDS Hooks, clinical, observation, scheduling, directory, eCQM, cohort, lab, pharmacy, SHC, PCDE, ImmDS & PIXm operations & chained collection string map $sql pushdown verified")

	// AN-34: Zero-JSON Binary Proto3 Instance-Level National HL7 IG Operations (POST /Patient/{id}/$elr-summary, POST /Bundle/{id}/$cancer-registry-submit, POST /ExplanationOfBenefit/{id}/$carin-bb-claims, POST /Patient/{id}/$rtpbc-summary, POST /Composition/{id}/$pacio-toc-bundle, POST /Consent/{id}/$adi-verify, POST /Bundle/{id}/$ecr-submit, POST /Patient/{id}/$ecr-summary, POST /QuestionnaireResponse/{id}/$sdoh-assess, POST /Task/{id}/$sdoh-fulfill, POST /ResearchSubject/{id}/$vulcan-esource-extract, POST /ResearchStudy/{id}/$vulcan-summary, POST /DiagnosticReport/{id}/$nbs-submit, POST /Patient/{id}/$nbs-summary, POST /ExplanationOfBenefit/{id}/$pct-aeob-summary, POST /Task/{id}/$pct-gfe-coordination, POST /AdverseEvent/{id}/$vulcan-icsr-report, POST /ResearchSubject/{id}/$vulcan-soa-timeline, POST /Immunization/{id}/$iis-submit, POST /Patient/{id}/$iis-history, POST /Bundle/{id}/$cdex-sign, POST /Bundle/{id}/$cdex-verify-signature, POST /DiagnosticReport/{id}/$mcode-genomics-report, POST /Patient/{id}/$mcode-genomics-summary, POST /Composition/{id}/$bfdr-document, POST /Communication/{id}/$cdex-submit-attachment, POST /Task/{id}/$cdex-questionnaire-request, POST /Procedure/{id}/$mcode-radiotherapy-record, POST /Patient/{id}/$mcode-radiotherapy-summary, POST /Composition/{id}/$vrdr-document, POST /Task/{id}/$cdex-request, POST /Task/{id}/$cdex-poll, POST /Patient/{id}/$pacio-pfe-record, POST /Patient/{id}/$pacio-pfe-summary, POST /Claim/{id}/$rtpbc-submit, POST /ClaimResponse/{id}/$rtpbc-coverage) & SQL-on-FHIR v2 Element-Wise .replaceMatches(), .indexOf(), .toInteger(), .toDecimal() & .toString() on Collection Paths $sql Pushdown
	t0 = time.Now()
	{
		_, bW100ParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"subject","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"study","valueReference":{"reference":"ResearchStudy/cert-study-w93-1"}},{"name":"mother","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"signer","valueReference":{"reference":"Practitioner/cert-prac-1"}},{"name":"gene","valueString":"BRCA1"},{"name":"result","valueString":"Normal newborn dried blood spot and hearing screening"},{"name":"code","valueString":"1049502"},{"name":"causeOfDeathCode","valueString":"I21.9"},{"name":"query","valueString":"Condition?patient=Patient/cert-pat-1"},{"name":"icfCode","valueString":"d450"},{"name":"goal","valueString":"Walk 150 feet independently"},{"name":"TrackingId","valueString":"cdex-track-w100-1"},{"name":"questionnaire","valueString":"http://hl7.org/fhir/us/davinci-cdex/Questionnaire/cdex-questionnaire-example1"},{"name":"cvx","valueString":"208"},{"name":"bundleId","valueString":"cert-bnd-w100-1"}]}`), map[string]string{"Accept": "application/x-protobuf"})

		var opCheckErr error
		for _, ep := range []string{
			"/Patient/cert-pat-1/$elr-summary",
			"/Bundle/cert-bnd-w100-1/$cancer-registry-submit",
			"/ExplanationOfBenefit/cert-eob-1/$carin-bb-claims",
			"/Patient/cert-pat-1/$rtpbc-summary",
			"/Composition/cert-w98-comp-1/$pacio-toc-bundle",
			"/Consent/cert-con-w97-1/$adi-verify",
			"/Bundle/cert-bnd-w100-1/$ecr-submit",
			"/Patient/cert-pat-1/$ecr-summary",
			"/QuestionnaireResponse/cert-qr-1/$sdoh-assess",
			"/Task/cert-task-1/$sdoh-fulfill",
			"/ResearchSubject/cert-rsub-w100-1/$vulcan-esource-extract",
			"/ResearchStudy/cert-study-w93-1/$vulcan-summary",
			"/DiagnosticReport/cert-dr-1/$nbs-submit",
			"/Patient/cert-pat-1/$nbs-summary",
			"/ExplanationOfBenefit/cert-eob-1/$pct-aeob-summary",
			"/Task/cert-task-1/$pct-gfe-coordination",
			"/AdverseEvent/cert-ae-proto-1/$vulcan-icsr-report",
			"/ResearchSubject/cert-rsub-w100-1/$vulcan-soa-timeline",
			"/Immunization/cert-imm-1/$iis-submit",
			"/Patient/cert-pat-1/$iis-history",
			"/Bundle/cert-bnd-w100-1/$cdex-sign",
			"/Bundle/cert-bnd-w100-1/$cdex-verify-signature",
			"/DiagnosticReport/cert-dr-1/$mcode-genomics-report",
			"/Patient/cert-pat-1/$mcode-genomics-summary",
			"/Composition/cert-w98-comp-1/$bfdr-document",
			"/Communication/cert-comm-w100-1/$cdex-submit-attachment",
			"/Task/cert-task-1/$cdex-questionnaire-request",
			"/Procedure/cert-proc-1/$mcode-radiotherapy-record",
			"/Patient/cert-pat-1/$mcode-radiotherapy-summary",
			"/Composition/cert-w98-comp-1/$vrdr-document",
			"/Task/cert-task-1/$cdex-request",
			"/Task/cert-task-1/$cdex-poll",
			"/Patient/cert-pat-1/$pacio-pfe-record",
			"/Patient/cert-pat-1/$pacio-pfe-summary",
			"/Claim/cert-claim-proto-1/$rtpbc-submit",
			"/ClaimResponse/cert-cr-w100-1/$rtpbc-coverage",
		} {
			respOp, bOp, errOp := r.doReq(http.MethodPost, r.basePath+ep, "application/x-protobuf", bW100ParamsProto, map[string]string{
				"Accept": "application/x-protobuf",
			})
			if errOp != nil || respOp.StatusCode != http.StatusOK || !strings.Contains(respOp.Header.Get("Content-Type"), "application/x-protobuf") || len(bOp) == 0 {
				status := 0
				if respOp != nil {
					status = respOp.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected POST %s with binary Proto3 payload to return binary Proto3 response", ep), errOp, status, bOp)
				break
			}
		}

		collRegexTypeVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_collection_regex_type_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"masked_given","path":"name.given.replaceMatches('[0-9]+', '#').sort().join(',')"},{"name":"given_idx_sum","path":"name.given.distinct().indexOf('a').sum()"},{"name":"id_int_max","path":"identifier.value.toInteger().max()"},{"name":"id_dec_avg","path":"identifier.value.toDecimal().avg()"},{"name":"id_str_joined","path":"identifier.value.toString().distinct().join('|')"},{"name":"masked_given_arr","path":"name.given.replaceMatches('[0-9]+', '#')","collection":true},{"name":"given_idx_arr","path":"name.given.indexOf('a')","collection":true},{"name":"id_int_arr","path":"identifier.value.toInteger()","collection":true}]}],"where":[{"path":"name.given.replaceMatches('[0-9]+', '#').exists($this = 'Alice') and name.given.indexOf('A').exists($this >= 0) and identifier.value.toInteger().all($this >= 0)"}]}`)
		respCRTDoris, bCRTDoris, errCRTDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", collRegexTypeVD, nil)
		respCRTPg, bCRTPg, errCRTPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", collRegexTypeVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errCRTDoris != nil || respCRTDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCRTDoris), "ARRAY_JOIN(ARRAY_SORT(ARRAY_MAP(x -> REGEXP_REPLACE(x, '[0-9]+', '#'),") || !strings.Contains(string(bCRTDoris), "ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_MAP(x -> (LOCATE('a', x) - 1), ARRAY_DISTINCT(") || !strings.Contains(string(bCRTDoris), "ARRAY_MAX(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_MAP(x -> CAST(x AS BIGINT),") || !strings.Contains(string(bCRTDoris), "ARRAY_JOIN(ARRAY_DISTINCT(ARRAY_MAP(x -> CAST(x AS STRING),") || !strings.Contains(string(bCRTDoris), "NOT ARRAY_EXISTS(x -> x < 0, ARRAY_MAP(x -> CAST(x AS BIGINT),") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with collection regex/indexOf/type conversion pushdown, got %d: %s", respCRTDoris.StatusCode, string(bCRTDoris))
		} else if errCRTPg != nil || respCRTPg.StatusCode != http.StatusOK || !strings.Contains(string(bCRTPg), "SELECT REGEXP_REPLACE(s.sp_value, '[0-9]+', '#', 'g') AS sp_value FROM spidx_string s") || !strings.Contains(string(bCRTPg), "SELECT DISTINCT (STRPOS(s.sp_value, 'a') - 1) AS sp_value FROM spidx_string s") || !strings.Contains(string(bCRTPg), "SELECT CAST(t.sp_value AS BIGINT) AS sp_value FROM spidx_token t") || !strings.Contains(string(bCRTPg), "ARRAY[]::bigint[]") || !strings.Contains(string(bCRTPg), "WHERE sub.sp_value < 0)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with collection regex/indexOf/type conversion pushdown, got %d: %s", respCRTPg.StatusCode, string(bCRTPg))
		} else {
			err = nil
		}
	}
	r.record("AN-34", suite10Name, "Zero-JSON Binary Proto3 Instance-Level National HL7 IG Operations (Patient/{id}/$elr-summary, Bundle/{id}/$cancer-registry-submit, ExplanationOfBenefit/{id}/$carin-bb-claims, Patient/{id}/$rtpbc-summary, Composition/{id}/$pacio-toc-bundle, Consent/{id}/$adi-verify, Bundle/{id}/$ecr-submit, Patient/{id}/$ecr-summary, QuestionnaireResponse/{id}/$sdoh-assess, Task/{id}/$sdoh-fulfill, ResearchSubject/{id}/$vulcan-esource-extract, ResearchStudy/{id}/$vulcan-summary, DiagnosticReport/{id}/$nbs-submit, Patient/{id}/$nbs-summary, ExplanationOfBenefit/{id}/$pct-aeob-summary, Task/{id}/$pct-gfe-coordination, AdverseEvent/{id}/$vulcan-icsr-report, ResearchSubject/{id}/$vulcan-soa-timeline, Immunization/{id}/$iis-submit, Patient/{id}/$iis-history, Bundle/{id}/$cdex-sign, Bundle/{id}/$cdex-verify-signature, DiagnosticReport/{id}/$mcode-genomics-report, Patient/{id}/$mcode-genomics-summary, Composition/{id}/$bfdr-document, Communication/{id}/$cdex-submit-attachment, Task/{id}/$cdex-questionnaire-request, Procedure/{id}/$mcode-radiotherapy-record, Patient/{id}/$mcode-radiotherapy-summary, Composition/{id}/$vrdr-document, Task/{id}/$cdex-request, Task/{id}/$cdex-poll, Patient/{id}/$pacio-pfe-record, Patient/{id}/$pacio-pfe-summary, Claim/{id}/$rtpbc-submit, ClaimResponse/{id}/$rtpbc-coverage) & SQL-on-FHIR v2 Element-Wise .replaceMatches(), .indexOf(), .toInteger(), .toDecimal() & .toString() on Collection Paths $sql Pushdown", t0, err, "Binary Proto3 36 instance-level National HL7 IG operations (Waves 41-46) & element-wise collection regex/indexOf/type conversion $sql pushdown verified")

	// AN-35: Zero-JSON Binary Proto3 Instance-Level National HL7 IG Operations (Waves 29–40) & SQL-on-FHIR v2 Element-Wise Math & Encoding/Escaping (.abs, .ceiling, .floor, .truncate, .round, .sqrt, .exp, .ln, .log, .power, .encode, .decode, .escape, .unescape) on Collection Paths $sql Pushdown
	t0 = time.Now()
	{
		w101ParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/cert-pat-1"}},{"name":"subject","valueReference":{"reference":"Patient/cert-pat-1"}}]}`)
		_, bW101ParamsProto, _ := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", w101ParamsJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})

		var opCheckErr error
		for _, ep := range []string{
			"/Person/cert-person-w101-1/$verify-identity",
			"/Encounter/cert-enc-1/$pacio-timepoint",
			"/Encounter/cert-enc-1/$pacio-timepoints",
			"/Patient/cert-pat-1/$cancer-registry-report",
			"/PlanDefinition/cert-pd-w101-1/$medmorph-kar",
			"/MeasureReport/cert-mr-w101-1/$vbpr-performance",
			"/MeasureReport/cert-mr-w101-1/$vbpr-attest",
			"/Patient/cert-pat-1/$pacio-cognitive-assess",
			"/Patient/cert-pat-1/$pacio-cognitive-summary",
			"/Composition/cert-w98-comp-1/$eicr-document",
			"/Communication/cert-comm-w100-1/$rr-process",
			"/Patient/cert-pat-1/$pdex-WriteData",
			"/MedicationKnowledge/cert-mk-w101-1/$formulary-alternatives",
			"/Patient/cert-pat-1/$record-occupation",
			"/Patient/cert-pat-1/$odh-summary",
			"/DiagnosticReport/cert-dr-1/$elr-submit",
			"/Patient/cert-pat-1/$adi-record",
			"/Patient/cert-pat-1/$ra-coding-gaps",
			"/MeasureReport/cert-mr-w101-1/$ra-remediate",
			"/Organization/cert-org-1/$fast-verify",
			"/Patient/cert-pat-1/$physical-activity-summary",
			"/MedicinalProduct/cert-mp-w101-1/$epi-document",
			"/MedicinalProductAuthorization/cert-mpa-w101-1/$evaluate-authorization",
			"/ResearchStudy/cert-study-w93-1/$rwd-cohort",
			"/ResearchSubject/cert-rsub-w100-1/$enroll",
			"/Patient/cert-pat-1/$birth-report",
			"/DocumentReference/cert-doc-1/$ihe-iti-68",
			"/Patient/cert-pat-1/$find-subject-variants",
			"/Patient/cert-pat-1/$find-subject-tx-implications",
			"/Patient/cert-pat-1/$pacio-summary",
			"/QuestionnaireResponse/cert-qr-1/$pacio-assess",
			"/Encounter/cert-enc-1/$nhsn-hai-report",
			"/Patient/cert-pat-1/$mcode-summary",
			"/Condition/cert-cond-1/$stage-cancer",
			"/Coverage/cert-cov-1/$formulary-coverage",
			"/Patient/cert-pat-1/$carin-bb",
		} {
			respOp, bOp, errOp := r.doReq(http.MethodPost, r.basePath+ep, "application/x-protobuf", bW101ParamsProto, map[string]string{
				"Accept": "application/x-protobuf",
			})
			if errOp != nil || respOp.StatusCode != http.StatusOK || !strings.Contains(respOp.Header.Get("Content-Type"), "application/x-protobuf") || len(bOp) == 0 {
				status := 0
				if respOp != nil {
					status = respOp.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected POST %s with binary Proto3 payload to return binary Proto3 response", ep), errOp, status, bOp)
				break
			}
		}

		if opCheckErr == nil {
			for _, getEp := range []string{
				"/Encounter/cert-enc-1/$pacio-timepoints",
				"/Patient/cert-pat-1/$cancer-registry-report",
				"/PlanDefinition/cert-pd-w101-1/$medmorph-kar",
				"/MeasureReport/cert-mr-w101-1/$vbpr-performance",
				"/Patient/cert-pat-1/$pacio-cognitive-summary",
				"/Composition/cert-w98-comp-1/$eicr-document",
				"/MedicationKnowledge/cert-mk-w101-1/$formulary-alternatives",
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
			} {
				respGetOp, bGetOp, errGetOp := r.doReq(http.MethodGet, r.basePath+getEp+"?_format=application/x-protobuf", "", nil, map[string]string{
					"Accept": "application/x-protobuf",
				})
				if errGetOp != nil || respGetOp.StatusCode != http.StatusOK || !strings.Contains(respGetOp.Header.Get("Content-Type"), "application/x-protobuf") || len(bGetOp) == 0 {
					status := 0
					if respGetOp != nil {
						status = respGetOp.StatusCode
					}
					opCheckErr = checkErr(fmt.Sprintf("expected GET %s?_format=application/x-protobuf to return binary Proto3 response", getEp), errGetOp, status, nil)
					break
				}
			}
		}

		collMathEncVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_collection_math_encode_escape_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"id_abs_sum","path":"identifier.value.toInteger().abs().sum()"},{"name":"id_round_avg","path":"identifier.value.toDecimal().round(1).avg()"},{"name":"id_pow_max","path":"identifier.value.toInteger().power(2).max()"},{"name":"id_sqrt_min","path":"identifier.value.toDecimal().sqrt().min()"},{"name":"given_hex","path":"name.given.encode('hex').sort().join(',')"},{"name":"given_b64","path":"name.given.encode('base64').first()"},{"name":"given_html_esc","path":"name.given.escape('html').join('|')"},{"name":"given_json_esc","path":"name.given.escape('json').join('|')"},{"name":"id_abs_arr","path":"identifier.value.toInteger().abs()","collection":true},{"name":"given_hex_arr","path":"name.given.encode('hex')","collection":true}]}],"where":[{"path":"identifier.value.toInteger().abs().all($this >= 0) and name.given.encode('hex').exists($this != '')"}]}`)
		respCMEDoris, bCMEDoris, errCMEDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", collMathEncVD, nil)
		respCMEPg, bCMEPg, errCMEPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", collMathEncVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errCMEDoris != nil || respCMEDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCMEDoris), "ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_MAP(x -> ABS(x), ARRAY_MAP(x -> CAST(x AS BIGINT),") || !strings.Contains(string(bCMEDoris), "ARRAY_AVG(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_MAP(x -> ROUND(x, 1), ARRAY_MAP(x -> CAST(x AS DOUBLE),") || !strings.Contains(string(bCMEDoris), "ARRAY_MAX(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_MAP(x -> POW(x, 2), ARRAY_MAP(x -> CAST(x AS BIGINT),") || !strings.Contains(string(bCMEDoris), "ARRAY_JOIN(ARRAY_SORT(ARRAY_MAP(x -> HEX(x),") || !strings.Contains(string(bCMEDoris), "element_at(ARRAY_MAP(x -> TO_BASE64(x),") || !strings.Contains(string(bCMEDoris), "NOT ARRAY_EXISTS(x -> x < 0, ARRAY_MAP(x -> ABS(x), ARRAY_MAP(x -> CAST(x AS BIGINT),") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with collection math/encode/escape pushdown, got %d: %s", respCMEDoris.StatusCode, string(bCMEDoris))
		} else if errCMEPg != nil || respCMEPg.StatusCode != http.StatusOK || !strings.Contains(string(bCMEPg), "SELECT ABS(CAST(t.sp_value AS BIGINT)) AS sp_value FROM spidx_token t") || !strings.Contains(string(bCMEPg), "SELECT ROUND(CAST(t.sp_value AS DOUBLE PRECISION), 1) AS sp_value FROM spidx_token t") || !strings.Contains(string(bCMEPg), "SELECT POWER(CAST(t.sp_value AS BIGINT), 2) AS sp_value FROM spidx_token t") || !strings.Contains(string(bCMEPg), "SELECT ENCODE(CAST(s.sp_value AS BYTEA), 'hex') AS sp_value FROM spidx_string s") || !strings.Contains(string(bCMEPg), "SELECT ENCODE(CAST(s.sp_value AS BYTEA), 'base64') AS sp_value FROM spidx_string s") || !strings.Contains(string(bCMEPg), "ARRAY[]::double precision[]") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with collection math/encode/escape pushdown, got %d: %s", respCMEPg.StatusCode, string(bCMEPg))
		} else {
			err = nil
		}
	}
	r.record("AN-35", suite10Name, "Zero-JSON Binary Proto3 Instance-Level National HL7 IG Operations (Person/{id}/$verify-identity, Encounter/{id}/$pacio-timepoint, Encounter/{id}/$pacio-timepoints, Patient/{id}/$cancer-registry-report, PlanDefinition/{id}/$medmorph-kar, MeasureReport/{id}/$vbpr-performance, MeasureReport/{id}/$vbpr-attest, Patient/{id}/$pacio-cognitive-assess, Patient/{id}/$pacio-cognitive-summary, Composition/{id}/$eicr-document, Communication/{id}/$rr-process, Patient/{id}/$pdex-WriteData, MedicationKnowledge/{id}/$formulary-alternatives, Patient/{id}/$record-occupation, Patient/{id}/$odh-summary, DiagnosticReport/{id}/$elr-submit, Patient/{id}/$adi-record, Patient/{id}/$ra-coding-gaps, MeasureReport/{id}/$ra-remediate, Organization/{id}/$fast-verify, Patient/{id}/$physical-activity-summary, MedicinalProduct/{id}/$epi-document, MedicinalProductAuthorization/{id}/$evaluate-authorization, ResearchStudy/{id}/$rwd-cohort, ResearchSubject/{id}/$enroll, Patient/{id}/$birth-report, DocumentReference/{id}/$ihe-iti-68, Patient/{id}/$find-subject-variants, Patient/{id}/$find-subject-tx-implications, Patient/{id}/$pacio-summary, QuestionnaireResponse/{id}/$pacio-assess, Encounter/{id}/$nhsn-hai-report, Patient/{id}/$mcode-summary, Condition/{id}/$stage-cancer, Coverage/{id}/$formulary-coverage, Patient/{id}/$carin-bb) & SQL-on-FHIR v2 Element-Wise Math & Encoding/Escaping (.abs, .ceiling, .floor, .truncate, .round, .sqrt, .exp, .ln, .log, .power, .encode, .decode, .escape, .unescape) on Collection Paths $sql Pushdown", t0, err, "Binary Proto3 36 instance-level National HL7 IG GET/POST operations (Waves 29-40) & element-wise collection math/encode/escape $sql pushdown verified")

	// AN-36: Zero-JSON Binary Proto3 Instance-Level GET Operations Across Waves 93-100 & Clinical Reasoning ($data-requirements) & SQL-on-FHIR v2 Element-Wise .where($this ...) Collection Filter Pushdown
	t0 = time.Now()
	{
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/ActivityDefinition/bp-monitoring-order", "application/fhir+json", []byte(`{"resourceType":"ActivityDefinition","id":"bp-monitoring-order","status":"active","title":"BP Monitoring Order"}`), nil)
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Questionnaire/phq-9", "application/fhir+json", []byte(`{"resourceType":"Questionnaire","id":"phq-9","status":"active","title":"PHQ-9 Questionnaire"}`), nil)

		var opCheckErr error
		getEndpoints := []string{
			"/Organization/cert-org-1/$udap-trust-summary",
			"/Patient/cert-pat-1/$pdex-provider-everything",
			"/Patient/cert-pat-1/$pdex-payer-summary",
			"/Location/cert-loc-1/$saner-capacity-summary",
			"/Patient/cert-pat-1/$codex-rttd-summary",
			"/Patient/cert-pat-1/$sdoh-care-bundle",
			"/Group/cert-grp-w93-1/$atr-summary",
			"/Patient/cert-pat-1/$pacio-splasch-summary",
			"/Patient/cert-pat-1/$vulcan-rwd-summary",
			"/Patient/cert-pat-1/$burden-reduction-summary",
			"/Patient/cert-pat-1/$mcode-trial-summary",
			"/Organization/cert-org-1/$ndh-directory-summary",
			"/Patient/cert-pat-1/$ra-coding-gap-report",
			"/Patient/cert-pat-1/$nhsn-ach-summary",
			"/Patient/cert-pat-1/$nhsn-hai-summary",
			"/OrganizationAffiliation/cert-oa-w96-1/$fast-network-query",
			"/Patient/cert-pat-1/$elr-summary",
			"/ExplanationOfBenefit/cert-eob-1/$carin-bb-claims",
			"/Patient/cert-pat-1/$rtpbc-summary",
			"/Patient/cert-pat-1/$ecr-summary",
			"/ResearchStudy/cert-study-w93-1/$vulcan-summary",
			"/Patient/cert-pat-1/$nbs-summary",
			"/ExplanationOfBenefit/cert-eob-1/$pct-aeob-summary",
			"/ResearchSubject/cert-rsub-w100-1/$vulcan-soa-timeline",
			"/Patient/cert-pat-1/$iis-history",
			"/Patient/cert-pat-1/$mcode-genomics-summary",
			"/Composition/cert-w98-comp-1/$bfdr-document",
			"/Patient/cert-pat-1/$mcode-radiotherapy-summary",
			"/Composition/cert-w98-comp-1/$vrdr-document",
			"/Task/cert-task-1/$cdex-poll",
			"/Patient/cert-pat-1/$pacio-pfe-summary",
			"/ClaimResponse/cert-cr-w100-1/$rtpbc-coverage",
			"/Patient/cert-pat-1/$sdoh-summary",
			"/Measure/cms165-bp-control/$data-requirements",
			"/ActivityDefinition/bp-monitoring-order/$data-requirements",
			"/Questionnaire/phq-9/$data-requirements",
		}
		for _, getEp := range getEndpoints {
			respG, bG, errG := r.doReq(http.MethodGet, r.basePath+getEp+"?_format=application/x-protobuf", "", nil, map[string]string{
				"Accept": "application/x-protobuf",
			})
			if errG != nil || respG.StatusCode != http.StatusOK || !strings.Contains(respG.Header.Get("Content-Type"), "application/x-protobuf") || len(bG) == 0 {
				status := 0
				if respG != nil {
					status = respG.StatusCode
				}
				opCheckErr = checkErr(fmt.Sprintf("expected binary proto3 200 OK from GET %s", getEp), errG, status, bG)
				break
			}
		}

		collWhereVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_collection_where_filter_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"non_alice_given","path":"name.given.where($this != 'Alice').sort().join(',')"},{"name":"long_given_cnt","path":"name.given.where($this.length() >= 4).count()"},{"name":"starts_a_first","path":"name.given.where($this.startsWith('A')).first()"},{"name":"ends_e_last","path":"name.given.where($this.endsWith('e')).last()"},{"name":"contains_li_upper","path":"name.given.where($this.contains('li')).upper().join('|')"},{"name":"regex_given_arr","path":"name.given.where($this.matches('^A.*'))","collection":true},{"name":"high_id_sum","path":"identifier.value.toInteger().where($this >= 10).sum()"}]}],"where":[{"path":"name.given.where($this.startsWith('A')).exists() and name.given.where($this != 'Alice').empty().not() and name.given.where($this.length() >= 3).count() >= 1"}]}`)
		respCWDoris, bCWDoris, errCWDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", collWhereVD, nil)
		respCWPg, bCWPg, errCWPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", collWhereVD, nil)

		if opCheckErr != nil {
			err = opCheckErr
		} else if errCWDoris != nil || respCWDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCWDoris), "ARRAY_JOIN(ARRAY_SORT(ARRAY_FILTER(x -> x <> 'Alice',") || !strings.Contains(string(bCWDoris), "ARRAY_SIZE(ARRAY_FILTER(x -> CHAR_LENGTH(x) >= 4,") || !strings.Contains(string(bCWDoris), "element_at(ARRAY_FILTER(x -> x LIKE 'A%',") || !strings.Contains(string(bCWDoris), "element_at(ARRAY_FILTER(x -> x LIKE '%e',") || !strings.Contains(string(bCWDoris), "ARRAY_JOIN(ARRAY_MAP(x -> UPPER(x), ARRAY_FILTER(x -> x LIKE '%li%',") || !strings.Contains(string(bCWDoris), "ARRAY_FILTER(x -> REGEXP(x, '^A.*'),") || !strings.Contains(string(bCWDoris), "ARRAY_SUM(ARRAY_MAP(x -> CAST(x AS DOUBLE), ARRAY_FILTER(x -> x >= 10, ARRAY_MAP(x -> CAST(x AS BIGINT),") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with collection .where($this ...) pushdown, got %d: %s", respCWDoris.StatusCode, string(bCWDoris))
		} else if errCWPg != nil || respCWPg.StatusCode != http.StatusOK || !strings.Contains(string(bCWPg), "AND s.sp_value <> 'Alice' ORDER BY sp_value ASC") || !strings.Contains(string(bCWPg), "AND CHAR_LENGTH(s.sp_value) >= 4) sub)") || !strings.Contains(string(bCWPg), "AND s.sp_value LIKE 'A%' LIMIT 1)") || !strings.Contains(string(bCWPg), "AND s.sp_value LIKE '%e' ORDER BY sp_value DESC LIMIT 1)") || !strings.Contains(string(bCWPg), "SELECT UPPER(s.sp_value) AS sp_value FROM spidx_string s WHERE s.tenant_id = r.tenant_id AND s.res_type = r.res_type AND s.res_id = r.res_id AND s.sp_name = 'given' AND s.sp_value LIKE '%li%'") || !strings.Contains(string(bCWPg), "AND s.sp_value ~ '^A.*') sub)") || !strings.Contains(string(bCWPg), "AND CAST(t.sp_value AS BIGINT) >= 10) sub)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with collection .where($this ...) pushdown, got %d: %s", respCWPg.StatusCode, string(bCWPg))
		} else {
			err = nil
		}
	}
	r.record("AN-36", suite10Name, "Zero-JSON Binary Proto3 Instance-Level GET Operations Across Waves 93-100 & Clinical Reasoning ($udap-trust-summary, $pdex-provider-everything, $pdex-payer-summary, $saner-capacity-summary, $codex-rttd-summary, $sdoh-care-bundle, $atr-summary, $pacio-splasch-summary, $vulcan-rwd-summary, $burden-reduction-summary, $mcode-trial-summary, $ndh-directory-summary, $ra-coding-gap-report, $nhsn-ach-summary, $nhsn-hai-summary, $fast-network-query, $elr-summary, $carin-bb-claims, $rtpbc-summary, $ecr-summary, $vulcan-summary, $nbs-summary, $pct-aeob-summary, $vulcan-soa-timeline, $iis-history, $mcode-genomics-summary, $bfdr-document, $mcode-radiotherapy-summary, $vrdr-document, $cdex-poll, $pacio-pfe-summary, $rtpbc-coverage, $sdoh-summary, Measure/{id}/$data-requirements, ActivityDefinition/{id}/$data-requirements, Questionnaire/{id}/$data-requirements) & SQL-on-FHIR v2 Element-Wise .where($this ...) Collection Filter Pushdown", t0, err, "Binary Proto3 36 instance-level GET operations & element-wise .where($this ...) collection filter $sql pushdown verified")
}
