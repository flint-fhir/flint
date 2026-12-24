package server_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store/postgres"
)

func TestResourceConvertListFindAndChargeItemApplyWave21(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave21-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. POST /$convert (both canonical FHIR R4 JSON and google.fhir.r4.core ProtoJSON)
	convInput := `{
		"resourceType": "Patient",
		"id": "pat-w21-1",
		"active": false,
		"name": [{"family": "Vance", "given": ["Eli"]}],
		"gender": "male",
		"birthDate": "1955-04-12"
	}`
	convReq1 := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$convert", strings.NewReader(convInput))
	convReq1.Header.Set("Content-Type", "application/fhir+json")
	convRec1 := httptest.NewRecorder()
	pgH.ServeHTTP(convRec1, convReq1)
	if convRec1.Code != http.StatusOK || !strings.Contains(convRec1.Body.String(), `"Vance"`) || !strings.Contains(convRec1.Body.String(), `"active":false`) {
		t.Fatalf("POST /$convert expected canonical Patient JSON with active:false, got %d: %s", convRec1.Code, convRec1.Body.String())
	}

	convReq2 := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/$convert?format=proto+json", strings.NewReader(convInput))
	convReq2.Header.Set("Content-Type", "application/fhir+json")
	convRec2 := httptest.NewRecorder()
	pgH.ServeHTTP(convRec2, convReq2)
	if convRec2.Code != http.StatusOK || !strings.Contains(convRec2.Header().Get("Content-Type"), "application/fhir+proto+json") {
		t.Fatalf("POST /Patient/$convert?format=proto+json expected application/fhir+proto+json, got %d (%s): %s", convRec2.Code, convRec2.Header().Get("Content-Type"), convRec2.Body.String())
	}

	// 2. Seed a Condition for Patient/pat-w21-1 and invoke GET /List/$find?patient=pat-w21-1&name=current-problems
	condJSON := `{
		"resourceType": "Condition",
		"id": "cond-w21-1",
		"clinicalStatus": {
			"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]
		},
		"code": {
			"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}]
		},
		"subject": {"reference": "Patient/pat-w21-1"}
	}`
	putCondReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Condition/cond-w21-1", strings.NewReader(condJSON))
	putCondReq.Header.Set("Content-Type", "application/fhir+json")
	putCondRec := httptest.NewRecorder()
	pgH.ServeHTTP(putCondRec, putCondReq)
	if putCondRec.Code != http.StatusOK && putCondRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Condition/cond-w21-1 expected 200/201, got %d: %s", putCondRec.Code, putCondRec.Body.String())
	}

	lfReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/List/$find?patient=pat-w21-1&name=current-problems", nil)
	lfRec := httptest.NewRecorder()
	pgH.ServeHTTP(lfRec, lfReq)
	if lfRec.Code != http.StatusOK || !strings.Contains(lfRec.Body.String(), `"Condition/cond-w21-1"`) || !strings.Contains(lfRec.Body.String(), `"11450-4"`) {
		t.Fatalf("GET /List/$find expected synthesized Current Problems List with Condition/cond-w21-1, got %d: %s", lfRec.Code, lfRec.Body.String())
	}

	// 3. POST /ChargeItem/$apply with ChargeItemDefinition pricing rules (base 200.00 - 10% discount + 5% tax = 189.00)
	ciApplyBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{
				"name": "chargeItem",
				"resource": {
					"resourceType": "ChargeItem",
					"id": "ci-w21-1",
					"status": "planned",
					"code": {"coding": [{"system": "http://www.ama-assn.org/go/cpt", "code": "99214", "display": "Office visit"}]},
					"subject": {"reference": "Patient/pat-w21-1"},
					"quantity": {"value": 1}
				}
			},
			{
				"name": "chargeItemDefinition",
				"resource": {
					"resourceType": "ChargeItemDefinition",
					"id": "cidef-w21-1",
					"url": "http://flint.fhir.org/ChargeItemDefinition/cidef-w21-1",
					"status": "active",
					"propertyGroup": [
						{
							"priceComponent": [
								{"type": "base", "amount": {"value": 200.0, "currency": "USD"}},
								{"type": "discount", "factor": 0.10},
								{"type": "tax", "factor": 0.05}
							]
						}
					]
				}
			}
		]
	}`
	ciReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/ChargeItem/$apply", strings.NewReader(ciApplyBody))
	ciReq.Header.Set("Content-Type", "application/fhir+json")
	ciRec := httptest.NewRecorder()
	pgH.ServeHTTP(ciRec, ciReq)
	if ciRec.Code != http.StatusOK || !strings.Contains(ciRec.Body.String(), `"value":189`) || !strings.Contains(ciRec.Body.String(), `"billable"`) {
		t.Fatalf("POST /ChargeItem/$apply expected priceOverride=189 USD and status=billable, got %d: %s", ciRec.Code, ciRec.Body.String())
	}
}

func TestCoverageEligibilityDataReqAndGraphDefWave22(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave22-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// Seed Patient, Organization, Coverage, and Condition
	patJSON := `{
		"resourceType": "Patient",
		"id": "pat-w22-1",
		"active": true,
		"name": [{"family": "Eligibility", "given": ["Grace"]}],
		"gender": "female",
		"birthDate": "1980-08-20"
	}`
	putPatReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Patient/pat-w22-1", strings.NewReader(patJSON))
	putPatReq.Header.Set("Content-Type", "application/fhir+json")
	putPatRec := httptest.NewRecorder()
	pgH.ServeHTTP(putPatRec, putPatReq)
	if putPatRec.Code != http.StatusOK && putPatRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Patient/pat-w22-1 expected 200/201, got %d: %s", putPatRec.Code, putPatRec.Body.String())
	}

	covJSON := `{
		"resourceType": "Coverage",
		"id": "cov-w22-1",
		"status": "active",
		"beneficiary": {"reference": "Patient/pat-w22-1"},
		"payor": [{"reference": "Organization/org-w22-1"}]
	}`
	putCovReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Coverage/cov-w22-1", strings.NewReader(covJSON))
	putCovReq.Header.Set("Content-Type", "application/fhir+json")
	putCovRec := httptest.NewRecorder()
	pgH.ServeHTTP(putCovRec, putCovReq)
	if putCovRec.Code != http.StatusOK && putCovRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Coverage/cov-w22-1 expected 200/201, got %d: %s", putCovRec.Code, putCovRec.Body.String())
	}

	condJSON := `{
		"resourceType": "Condition",
		"id": "cond-w22-1",
		"clinicalStatus": {
			"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]
		},
		"code": {
			"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}]
		},
		"subject": {"reference": "Patient/pat-w22-1"}
	}`
	putCondReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Condition/cond-w22-1", strings.NewReader(condJSON))
	putCondReq.Header.Set("Content-Type", "application/fhir+json")
	putCondRec := httptest.NewRecorder()
	pgH.ServeHTTP(putCondRec, putCondReq)
	if putCondRec.Code != http.StatusOK && putCondRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Condition/cond-w22-1 expected 200/201, got %d: %s", putCondRec.Code, putCondRec.Body.String())
	}

	// 1. POST /CoverageEligibilityRequest/$submit
	cerBody := `{
		"resourceType": "CoverageEligibilityRequest",
		"id": "cer-w22-1",
		"status": "active",
		"purpose": ["benefits", "validation"],
		"patient": {"reference": "Patient/pat-w22-1"},
		"created": "2026-10-27T12:00:00Z",
		"insurer": {"reference": "Organization/org-w22-1"},
		"insurance": [
			{"coverage": {"reference": "Coverage/cov-w22-1"}}
		]
	}`
	cerReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/CoverageEligibilityRequest/$submit", strings.NewReader(cerBody))
	cerReq.Header.Set("Content-Type", "application/fhir+json")
	cerRec := httptest.NewRecorder()
	pgH.ServeHTTP(cerRec, cerReq)
	if cerRec.Code != http.StatusOK ||
		!strings.Contains(cerRec.Body.String(), `"CoverageEligibilityResponse"`) ||
		!strings.Contains(cerRec.Body.String(), `"inforce":true`) ||
		!strings.Contains(cerRec.Body.String(), `"deductible"`) {
		t.Fatalf("POST /CoverageEligibilityRequest/$submit expected adjudicated CoverageEligibilityResponse with inforce:true and deductible, got %d: %s", cerRec.Code, cerRec.Body.String())
	}

	// Also verify instance-level POST /CoverageEligibilityRequest/cer-w22-1/$submit
	cerInstReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/CoverageEligibilityRequest/cer-w22-1/$submit", nil)
	cerInstRec := httptest.NewRecorder()
	pgH.ServeHTTP(cerInstRec, cerInstReq)
	if cerInstRec.Code != http.StatusOK || !strings.Contains(cerInstRec.Body.String(), `"CoverageEligibilityRequest/cer-w22-1"`) {
		t.Fatalf("POST /CoverageEligibilityRequest/cer-w22-1/$submit expected CoverageEligibilityResponse referencing cer-w22-1, got %d: %s", cerInstRec.Code, cerInstRec.Body.String())
	}

	// 2. GET /ActivityDefinition/$data-requirements & GET /Questionnaire/{id}/$data-requirements
	adReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ActivityDefinition/activitydef-bp-home-monitoring/$data-requirements", nil)
	adRec := httptest.NewRecorder()
	pgH.ServeHTTP(adRec, adReq)
	if adRec.Code != http.StatusOK || !strings.Contains(adRec.Body.String(), `"module-definition"`) || !strings.Contains(adRec.Body.String(), `"ServiceRequest"`) {
		t.Fatalf("GET /ActivityDefinition/activitydef-bp-home-monitoring/$data-requirements expected module-definition Library with ServiceRequest dataRequirement, got %d: %s", adRec.Code, adRec.Body.String())
	}

	qJSON := `{
		"resourceType": "Questionnaire",
		"id": "q-w22-1",
		"url": "http://flint.fhir.org/Questionnaire/q-w22-1",
		"name": "CardiologyIntakeQuestionnaire",
		"status": "active",
		"extension": [
			{
				"url": "http://hl7.org/fhir/StructureDefinition/cqf-library",
				"valueCanonical": "http://flint.fhir.org/Library/CardiologyLogic"
			}
		],
		"item": [
			{
				"linkId": "1",
				"text": "Systolic Blood Pressure",
				"type": "quantity",
				"code": [{"system": "http://loinc.org", "code": "8480-6", "display": "Systolic blood pressure"}]
			},
			{
				"linkId": "2",
				"text": "Smoking Status",
				"type": "choice",
				"answerValueSet": "http://hl7.org/fhir/us/core/ValueSet/us-core-smoking-status-observation-codes"
			}
		]
	}`
	putQReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Questionnaire/q-w22-1", strings.NewReader(qJSON))
	putQReq.Header.Set("Content-Type", "application/fhir+json")
	putQRec := httptest.NewRecorder()
	pgH.ServeHTTP(putQRec, putQReq)
	if putQRec.Code != http.StatusOK && putQRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Questionnaire/q-w22-1 expected 200/201, got %d: %s", putQRec.Code, putQRec.Body.String())
	}

	qDrReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Questionnaire/q-w22-1/$data-requirements", nil)
	qDrRec := httptest.NewRecorder()
	pgH.ServeHTTP(qDrRec, qDrReq)
	if qDrRec.Code != http.StatusOK ||
		!strings.Contains(qDrRec.Body.String(), "CardiologyLogic") ||
		!strings.Contains(qDrRec.Body.String(), "us-core-smoking-status-observation-codes") ||
		!strings.Contains(qDrRec.Body.String(), `"8480-6"`) {
		t.Fatalf("GET /Questionnaire/q-w22-1/$data-requirements expected Library with CardiologyLogic, smoking status ValueSet, and 8480-6 Observation dataRequirement, got %d: %s", qDrRec.Code, qDrRec.Body.String())
	}

	// 3. GET /GraphDefinition/{id}/$graph?start=Patient/pat-w22-1 and POST /GraphDefinition/$graph
	gdReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/GraphDefinition/us-core-patient-care-graph/$graph?start=Patient/pat-w22-1", nil)
	gdRec := httptest.NewRecorder()
	pgH.ServeHTTP(gdRec, gdReq)
	if gdRec.Code != http.StatusOK ||
		!strings.Contains(gdRec.Body.String(), `"Patient/pat-w22-1"`) ||
		!strings.Contains(gdRec.Body.String(), `"Condition/cond-w22-1"`) {
		t.Fatalf("GET /GraphDefinition/us-core-patient-care-graph/$graph?start=Patient/pat-w22-1 expected Bundle with Patient/pat-w22-1 and Condition/cond-w22-1, got %d: %s", gdRec.Code, gdRec.Body.String())
	}

	gdPostBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "graph", "valueUri": "http://hl7.org/fhir/us/core/graphdefinition/us-core-patient-care-graph"},
			{"name": "start", "valueString": "Patient/pat-w22-1"}
		]
	}`
	gdPostReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/GraphDefinition/$graph", strings.NewReader(gdPostBody))
	gdPostReq.Header.Set("Content-Type", "application/fhir+json")
	gdPostRec := httptest.NewRecorder()
	pgH.ServeHTTP(gdPostRec, gdPostReq)
	if gdPostRec.Code != http.StatusOK || !strings.Contains(gdPostRec.Body.String(), `"Condition/cond-w22-1"`) {
		t.Fatalf("POST /GraphDefinition/$graph expected Bundle with Condition/cond-w22-1, got %d: %s", gdPostRec.Code, gdPostRec.Body.String())
	}
}

func TestCDexSubmitAttachmentLibraryEvaluateAndEncounterEverythingWave23(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave23-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// Seed Patient, Encounter, Condition, Blood Pressure Observation, and CDex Task
	patJSON := `{
		"resourceType": "Patient",
		"id": "pat-w23-1",
		"active": true,
		"name": [{"family": "Hopper", "given": ["Grace"]}],
		"gender": "female",
		"birthDate": "1975-12-09"
	}`
	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w23-1", patJSON},
		{"/Encounter/enc-w23-1", `{
			"resourceType": "Encounter",
			"id": "enc-w23-1",
			"status": "finished",
			"class": {"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "AMB"},
			"subject": {"reference": "Patient/pat-w23-1"}
		}`},
		{"/Condition/cond-w23-1", `{
			"resourceType": "Condition",
			"id": "cond-w23-1",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}]},
			"subject": {"reference": "Patient/pat-w23-1"},
			"encounter": {"reference": "Encounter/enc-w23-1"}
		}`},
		{"/Observation/obs-w23-1", `{
			"resourceType": "Observation",
			"id": "obs-w23-1",
			"status": "final",
			"code": {"coding": [{"system": "http://loinc.org", "code": "85354-9"}]},
			"subject": {"reference": "Patient/pat-w23-1"},
			"encounter": {"reference": "Encounter/enc-w23-1"},
			"component": [
				{
					"code": {"coding": [{"system": "http://loinc.org", "code": "8480-6"}]},
					"valueQuantity": {"value": 124.0, "unit": "mmHg", "system": "http://unitsofmeasure.org", "code": "mm[Hg]"}
				},
				{
					"code": {"coding": [{"system": "http://loinc.org", "code": "8462-4"}]},
					"valueQuantity": {"value": 78.0, "unit": "mmHg", "system": "http://unitsofmeasure.org", "code": "mm[Hg]"}
				}
			]
		}`},
		{"/Task/task-cdex-w23", `{
			"resourceType": "Task",
			"id": "task-cdex-w23",
			"status": "in-progress",
			"intent": "order",
			"identifier": [{"system": "http://payer.example.org/cdex-tracking", "value": "TRACK-W23-001"}],
			"for": {"reference": "Patient/pat-w23-1"}
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. POST /$submit-attachment (CDex attachment submission + Task completion)
	cdexBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "TrackingId", "valueString": "TRACK-W23-001"},
			{"name": "AttachTo", "valueCode": "claim"},
			{"name": "MemberId", "valueString": "pat-w23-1"},
			{
				"name": "Attachment",
				"part": [
					{"name": "LineItem", "valueString": "1"},
					{
						"name": "Code",
						"valueCodeableConcept": {
							"coding": [{"system": "http://loinc.org", "code": "11506-3", "display": "Progress note"}]
						}
					},
					{
						"name": "Content",
						"resource": {
							"resourceType": "DocumentReference",
							"id": "doc-cdex-w23-1",
							"status": "current",
							"content": [
								{
									"attachment": {
										"contentType": "text/plain",
										"url": "https://flint.example.org/cdex/doc-cdex-w23-1.txt"
									}
								}
							]
						}
					}
				]
			}
		]
	}`
	cdexReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$submit-attachment", strings.NewReader(cdexBody))
	cdexReq.Header.Set("Content-Type", "application/fhir+json")
	cdexRec := httptest.NewRecorder()
	pgH.ServeHTTP(cdexRec, cdexReq)
	if cdexRec.Code != http.StatusOK || !strings.Contains(cdexRec.Body.String(), `"DocumentReference/doc-cdex-w23-1"`) {
		t.Fatalf("POST /$submit-attachment expected OperationOutcome with DocumentReference/doc-cdex-w23-1, got %d: %s", cdexRec.Code, cdexRec.Body.String())
	}

	// Verify Task/task-cdex-w23 transitioned to completed with output reference
	getTaskReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Task/task-cdex-w23", nil)
	getTaskRec := httptest.NewRecorder()
	pgH.ServeHTTP(getTaskRec, getTaskReq)
	if getTaskRec.Code != http.StatusOK ||
		!strings.Contains(getTaskRec.Body.String(), `"status":"completed"`) ||
		!strings.Contains(getTaskRec.Body.String(), `"DocumentReference/doc-cdex-w23-1"`) {
		t.Fatalf("GET /Task/task-cdex-w23 expected status:completed and DocumentReference/doc-cdex-w23-1 output, got %d: %s", getTaskRec.Code, getTaskRec.Body.String())
	}

	// 2. GET /Library/CMS165-Logic/$evaluate?subject=Patient/pat-w23-1
	evalReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Library/CMS165-Logic/$evaluate?subject=Patient/pat-w23-1", nil)
	evalRec := httptest.NewRecorder()
	pgH.ServeHTTP(evalRec, evalReq)
	if evalRec.Code != http.StatusOK ||
		!strings.Contains(evalRec.Body.String(), `"InNumerator"`) ||
		!strings.Contains(evalRec.Body.String(), `"LatestSystolicBP"`) ||
		!strings.Contains(evalRec.Body.String(), `124`) {
		t.Fatalf("GET /Library/CMS165-Logic/$evaluate expected InNumerator and LatestSystolicBP=124, got %d: %s", evalRec.Code, evalRec.Body.String())
	}

	// 3. GET /Encounter/$everything?id=enc-w23-1
	encEvReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Encounter/$everything?id=enc-w23-1", nil)
	encEvRec := httptest.NewRecorder()
	pgH.ServeHTTP(encEvRec, encEvReq)
	if encEvRec.Code != http.StatusOK ||
		!strings.Contains(encEvRec.Body.String(), `/Encounter/enc-w23-1"`) ||
		!strings.Contains(encEvRec.Body.String(), `/Observation/obs-w23-1"`) {
		t.Fatalf("GET /Encounter/$everything?id=enc-w23-1 expected Bundle with Encounter/enc-w23-1 and Observation/obs-w23-1, got %d: %s", encEvRec.Code, encEvRec.Body.String())
	}
}

func TestSHCHealthCardsPCDEAndResearchStudyEligibilityWave24(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave24-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w24-1", `{
			"resourceType": "Patient",
			"id": "pat-w24-1",
			"active": true,
			"gender": "female",
			"birthDate": "1985-04-12",
			"name": [{"family": "Wonderland", "given": ["Alice"]}]
		}`},
		{"/Immunization/imm-w24-1", `{
			"resourceType": "Immunization",
			"id": "imm-w24-1",
			"status": "completed",
			"vaccineCode": {"coding": [{"system": "http://hl7.org/fhir/sid/cvx", "code": "208", "display": "SARS-COV-2 (COVID-19) vaccine, mRNA, spike protein, LNP, preservative free, 30 mcg/0.3mL dose"}]},
			"patient": {"reference": "Patient/pat-w24-1"},
			"occurrenceDateTime": "2026-01-10",
			"lotNumber": "EL9262"
		}`},
		{"/Coverage/cov-w24-1", `{
			"resourceType": "Coverage",
			"id": "cov-w24-1",
			"status": "active",
			"beneficiary": {"reference": "Patient/pat-w24-1"},
			"payor": [{"display": "Acme Health Plan"}]
		}`},
		{"/CarePlan/cp-w24-1", `{
			"resourceType": "CarePlan",
			"id": "cp-w24-1",
			"status": "active",
			"intent": "plan",
			"title": "Hypertension Continuity CarePlan",
			"subject": {"reference": "Patient/pat-w24-1"}
		}`},
		{"/Condition/cond-w24-1", `{
			"resourceType": "Condition",
			"id": "cond-w24-1",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}]},
			"subject": {"reference": "Patient/pat-w24-1"}
		}`},
		{"/Group/grp-trial-w24", `{
			"resourceType": "Group",
			"id": "grp-trial-w24",
			"type": "person",
			"actual": false,
			"characteristic": [
				{
					"code": {"coding": [{"system": "http://loinc.org", "code": "46098-0", "display": "Sex"}]},
					"valueCodeableConcept": {"coding": [{"system": "http://hl7.org/fhir/administrative-gender", "code": "female"}]},
					"exclude": false
				},
				{
					"code": {"coding": [{"system": "http://snomed.info/sct", "code": "64572001", "display": "Condition"}]},
					"valueCodeableConcept": {"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}]},
					"exclude": false
				}
			]
		}`},
		{"/ResearchStudy/study-w24-1", `{
			"resourceType": "ResearchStudy",
			"id": "study-w24-1",
			"title": "Phase III Resistant Hypertension Clinical Trial",
			"status": "active",
			"enrollment": [{"reference": "Group/grp-trial-w24"}]
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. POST /Patient/pat-w24-1/$health-cards-issue
	shcBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "credentialType", "valueUri": "https://smarthealth.cards#immunization"},
			{"name": "credentialType", "valueUri": "https://smarthealth.cards#covid19"}
		]
	}`
	shcReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w24-1/$health-cards-issue", strings.NewReader(shcBody))
	shcReq.Header.Set("Content-Type", "application/fhir+json")
	shcRec := httptest.NewRecorder()
	pgH.ServeHTTP(shcRec, shcReq)
	if shcRec.Code != http.StatusOK ||
		!strings.Contains(shcRec.Body.String(), `"verifiableCredential"`) ||
		!strings.Contains(shcRec.Body.String(), `"resource:0"`) ||
		!strings.Contains(shcRec.Body.String(), `"EL9262"`) {
		t.Fatalf("POST /Patient/pat-w24-1/$health-cards-issue expected verifiableCredential and SHC Bundle with EL9262, got %d: %s", shcRec.Code, shcRec.Body.String())
	}

	// 2. GET /Patient/pat-w24-1/$pcde
	pcdeReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w24-1/$pcde", nil)
	pcdeRec := httptest.NewRecorder()
	pgH.ServeHTTP(pcdeRec, pcdeReq)
	if pcdeRec.Code != http.StatusOK ||
		!strings.Contains(pcdeRec.Body.String(), `"type":"document"`) ||
		!strings.Contains(pcdeRec.Body.String(), `"11503-0"`) ||
		!strings.Contains(pcdeRec.Body.String(), `"CarePlan/cp-w24-1"`) ||
		!strings.Contains(pcdeRec.Body.String(), `"Coverage/cov-w24-1"`) {
		t.Fatalf("GET /Patient/pat-w24-1/$pcde expected document Bundle with LOINC 11503-0, CarePlan/cp-w24-1, and Coverage/cov-w24-1, got %d: %s", pcdeRec.Code, pcdeRec.Body.String())
	}

	// 3. GET /ResearchStudy/study-w24-1/$evaluate-eligibility?patient=Patient/pat-w24-1
	eligReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ResearchStudy/study-w24-1/$evaluate-eligibility?patient=Patient/pat-w24-1", nil)
	eligRec := httptest.NewRecorder()
	pgH.ServeHTTP(eligRec, eligReq)
	if eligRec.Code != http.StatusOK ||
		!strings.Contains(eligRec.Body.String(), `"valueBoolean":true`) ||
		!strings.Contains(eligRec.Body.String(), `"ResearchSubject"`) ||
		!strings.Contains(eligRec.Body.String(), `"candidate"`) {
		t.Fatalf("GET /ResearchStudy/study-w24-1/$evaluate-eligibility expected eligible=true and candidate ResearchSubject, got %d: %s", eligRec.Code, eligRec.Body.String())
	}
}

func TestClaimPredetermineMeasureRiskAdjustmentAndScheduleFindWave25(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave25-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w25-1", `{
			"resourceType": "Patient",
			"id": "pat-w25-1",
			"active": true,
			"gender": "female",
			"birthDate": "1972-08-19",
			"name": [{"family": "Lovelace", "given": ["Ada"]}]
		}`},
		{"/Condition/cond-w25-htn", `{
			"resourceType": "Condition",
			"id": "cond-w25-htn",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}]},
			"subject": {"reference": "Patient/pat-w25-1"}
		}`},
		{"/Observation/obs-w25-a1c", `{
			"resourceType": "Observation",
			"id": "obs-w25-a1c",
			"status": "final",
			"code": {"coding": [{"system": "http://loinc.org", "code": "4548-4", "display": "Hemoglobin A1c/Hemoglobin.total in Blood"}]},
			"subject": {"reference": "Patient/pat-w25-1"},
			"valueQuantity": {"value": 7.8, "unit": "%", "system": "http://unitsofmeasure.org", "code": "%"}
		}`},
		{"/Schedule/sched-w25-1", `{
			"resourceType": "Schedule",
			"id": "sched-w25-1",
			"active": true,
			"specialty": [{"coding": [{"system": "http://snomed.info/sct", "code": "394579002", "display": "Cardiology"}]}],
			"actor": [{"reference": "Practitioner/prac-w25-1", "display": "Dr. Sarah Cardiology"}],
			"planningHorizon": {"start": "2026-06-01T09:00:00Z", "end": "2026-06-01T17:00:00Z"}
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. POST /Claim/$predetermine
	predetBody := `{
		"resourceType": "Claim",
		"id": "claim-w25-1",
		"status": "active",
		"use": "predetermination",
		"patient": {"reference": "Patient/pat-w25-1"},
		"insurer": {"reference": "Organization/org-w25-1"},
		"provider": {"reference": "Practitioner/prac-w25-1"},
		"item": [
			{
				"sequence": 1,
				"productOrService": {"coding": [{"system": "http://www.ama-assn.org/go/cpt", "code": "93306"}]},
				"net": {"value": 500.0, "currency": "USD"}
			}
		]
	}`
	predetReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Claim/$predetermine", strings.NewReader(predetBody))
	predetReq.Header.Set("Content-Type", "application/fhir+json")
	predetRec := httptest.NewRecorder()
	pgH.ServeHTTP(predetRec, predetReq)
	if predetRec.Code != http.StatusOK ||
		!strings.Contains(predetRec.Body.String(), `"resourceType":"ClaimResponse"`) ||
		!strings.Contains(predetRec.Body.String(), `"use":"predetermination"`) ||
		!strings.Contains(predetRec.Body.String(), `"PREDET-CLAIM-W25-1"`) ||
		!strings.Contains(predetRec.Body.String(), `400`) {
		t.Fatalf("POST /Claim/$predetermine expected predetermination ClaimResponse with 400 benefit and PREDET-CLAIM-W25-1, got %d: %s", predetRec.Code, predetRec.Body.String())
	}

	// 2. GET /Measure/$evaluate-risk-condition-category?subject=Patient/pat-w25-1
	raReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Measure/$evaluate-risk-condition-category?subject=Patient/pat-w25-1", nil)
	raRec := httptest.NewRecorder()
	pgH.ServeHTTP(raRec, raReq)
	if raRec.Code != http.StatusOK ||
		!strings.Contains(raRec.Body.String(), `"CMS-HCC 85 (confirmed)"`) ||
		!strings.Contains(raRec.Body.String(), `"CMS-HCC 19 (suspect)"`) {
		t.Fatalf("GET /Measure/$evaluate-risk-condition-category expected CMS-HCC 85 (confirmed) and CMS-HCC 19 (suspect), got %d: %s", raRec.Code, raRec.Body.String())
	}

	// 3. GET /Schedule/$find?specialty=394579002&actor=Practitioner/prac-w25-1
	schedReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Schedule/$find?specialty=394579002&actor=Practitioner/prac-w25-1", nil)
	schedRec := httptest.NewRecorder()
	pgH.ServeHTTP(schedRec, schedReq)
	if schedRec.Code != http.StatusOK ||
		!strings.Contains(schedRec.Body.String(), `"Schedule/sched-w25-1"`) ||
		!strings.Contains(schedRec.Body.String(), `"Slot/slot-open-sched-w25-1"`) {
		t.Fatalf("GET /Schedule/$find expected Schedule/sched-w25-1 and synthesized open Slot, got %d: %s", schedRec.Code, schedRec.Body.String())
	}
}

func TestOrderCRDAdverseEventEvaluateAndCarePlanEvaluateWave26(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave26-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w26-1", `{
			"resourceType": "Patient",
			"id": "pat-w26-1",
			"active": true,
			"gender": "female",
			"birthDate": "1980-03-14",
			"name": [{"family": "Curie", "given": ["Marie"]}]
		}`},
		{"/Coverage/cov-w26-1", `{
			"resourceType": "Coverage",
			"id": "cov-w26-1",
			"status": "active",
			"beneficiary": {"reference": "Patient/pat-w26-1"},
			"payor": [{"display": "National Health Plan"}]
		}`},
		{"/AllergyIntolerance/allergy-w26-1", `{
			"resourceType": "AllergyIntolerance",
			"id": "allergy-w26-1",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980", "display": "Penicillin G"}]},
			"patient": {"reference": "Patient/pat-w26-1"}
		}`},
		{"/MedicationRequest/medreq-w26-1", `{
			"resourceType": "MedicationRequest",
			"id": "medreq-w26-1",
			"status": "active",
			"intent": "order",
			"subject": {"reference": "Patient/pat-w26-1"},
			"medicationCodeableConcept": {"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980", "display": "Penicillin G"}]}
		}`},
		{"/AdverseEvent/ae-w26-1", `{
			"resourceType": "AdverseEvent",
			"id": "ae-w26-1",
			"actuality": "actual",
			"subject": {"reference": "Patient/pat-w26-1"},
			"severity": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/adverse-event-severity", "code": "severe"}]},
			"suspectEntity": [
				{"instance": {"reference": "MedicationRequest/medreq-w26-1"}}
			]
		}`},
		{"/Goal/goal-w26-1", `{
			"resourceType": "Goal",
			"id": "goal-w26-1",
			"lifecycleStatus": "active",
			"description": {"text": "Maintain blood pressure below 130/80 mmHg"},
			"subject": {"reference": "Patient/pat-w26-1"}
		}`},
		{"/CarePlan/cp-w26-1", `{
			"resourceType": "CarePlan",
			"id": "cp-w26-1",
			"status": "active",
			"intent": "plan",
			"subject": {"reference": "Patient/pat-w26-1"},
			"goal": [{"reference": "Goal/goal-w26-1"}]
		}`},
		{"/Observation/obs-w26-bp", `{
			"resourceType": "Observation",
			"id": "obs-w26-bp",
			"status": "final",
			"code": {"coding": [{"system": "http://loinc.org", "code": "85354-9"}]},
			"subject": {"reference": "Patient/pat-w26-1"},
			"component": [
				{
					"code": {"coding": [{"system": "http://loinc.org", "code": "8480-6"}]},
					"valueQuantity": {"value": 122.0, "unit": "mmHg", "system": "http://unitsofmeasure.org", "code": "mm[Hg]"}
				},
				{
					"code": {"coding": [{"system": "http://loinc.org", "code": "8462-4"}]},
					"valueQuantity": {"value": 76.0, "unit": "mmHg", "system": "http://unitsofmeasure.org", "code": "mm[Hg]"}
				}
			]
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. POST /MedicationRequest/medreq-w26-1/$crd
	crdReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/MedicationRequest/medreq-w26-1/$crd", nil)
	crdRec := httptest.NewRecorder()
	pgH.ServeHTTP(crdRec, crdReq)
	if crdRec.Code != http.StatusOK ||
		!strings.Contains(crdRec.Body.String(), "ext-coverage-information") ||
		!strings.Contains(crdRec.Body.String(), "dtr-specialty-rx-prior-auth") ||
		!strings.Contains(crdRec.Body.String(), `"Coverage/cov-w26-1"`) {
		t.Fatalf("POST /MedicationRequest/medreq-w26-1/$crd expected ext-coverage-information and Coverage/cov-w26-1, got %d: %s", crdRec.Code, crdRec.Body.String())
	}

	// 2. GET /AdverseEvent/ae-w26-1/$evaluate
	aeReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/AdverseEvent/ae-w26-1/$evaluate", nil)
	aeRec := httptest.NewRecorder()
	pgH.ServeHTTP(aeRec, aeReq)
	if aeRec.Code != http.StatusOK ||
		!strings.Contains(aeRec.Body.String(), `"valueCode":"certain"`) ||
		!strings.Contains(aeRec.Body.String(), `"DetectedIssue"`) ||
		!strings.Contains(aeRec.Body.String(), `"MedicationRequest/medreq-w26-1"`) {
		t.Fatalf("GET /AdverseEvent/ae-w26-1/$evaluate expected causalityAssessment=certain and DetectedIssue implicating MedicationRequest/medreq-w26-1, got %d: %s", aeRec.Code, aeRec.Body.String())
	}

	// 3. GET /CarePlan/cp-w26-1/$evaluate
	cpReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/CarePlan/cp-w26-1/$evaluate", nil)
	cpRec := httptest.NewRecorder()
	pgH.ServeHTTP(cpRec, cpReq)
	if cpRec.Code != http.StatusOK ||
		!strings.Contains(cpRec.Body.String(), `"valueCode":"achieved"`) ||
		!strings.Contains(cpRec.Body.String(), `"Goal/goal-w26-1"`) ||
		!strings.Contains(cpRec.Body.String(), `"Observation/obs-w26-bp"`) {
		t.Fatalf("GET /CarePlan/cp-w26-1/$evaluate expected achievementStatus=achieved, Goal/goal-w26-1, and Observation/obs-w26-bp, got %d: %s", cpRec.Code, cpRec.Body.String())
	}
}

func TestImmDSForecastPCTGFESubmitAndRiskAssessmentEvaluateWave27(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave27-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w27-1", `{
			"resourceType": "Patient",
			"id": "pat-w27-1",
			"active": true,
			"gender": "female",
			"birthDate": "1968-11-05",
			"name": [{"family": "Pasteur", "given": ["Louise"]}]
		}`},
		{"/Immunization/imm-w27-1", `{
			"resourceType": "Immunization",
			"id": "imm-w27-1",
			"status": "completed",
			"vaccineCode": {"coding": [{"system": "http://hl7.org/fhir/sid/cvx", "code": "208", "display": "SARS-COV-2 (COVID-19) vaccine, mRNA"}]},
			"patient": {"reference": "Patient/pat-w27-1"},
			"occurrenceDateTime": "2026-01-10"
		}`},
		{"/Condition/cond-w27-1", `{
			"resourceType": "Condition",
			"id": "cond-w27-1",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}]},
			"subject": {"reference": "Patient/pat-w27-1"}
		}`},
		{"/Coverage/cov-w27-1", `{
			"resourceType": "Coverage",
			"id": "cov-w27-1",
			"status": "active",
			"beneficiary": {"reference": "Patient/pat-w27-1"},
			"payor": [{"display": "Shield Health Plan"}]
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. GET /Patient/pat-w27-1/$immds-forecast
	immReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w27-1/$immds-forecast", nil)
	immRec := httptest.NewRecorder()
	pgH.ServeHTTP(immRec, immReq)
	if immRec.Code != http.StatusOK ||
		!strings.Contains(immRec.Body.String(), "ImmunizationEvaluation") ||
		!strings.Contains(immRec.Body.String(), "ImmunizationRecommendation") ||
		!strings.Contains(immRec.Body.String(), `"code":"complete"`) ||
		!strings.Contains(immRec.Body.String(), `"code":"due"`) {
		t.Fatalf("GET /Patient/pat-w27-1/$immds-forecast expected ImmunizationEvaluation (complete) and ImmunizationRecommendation (due), got %d: %s", immRec.Code, immRec.Body.String())
	}

	// 2. POST /Claim/$gfe-submit
	gfeBody := `{
		"resourceType": "Claim",
		"id": "gfe-w27-1",
		"status": "active",
		"use": "predetermination",
		"patient": {"reference": "Patient/pat-w27-1"},
		"item": [
			{
				"sequence": 1,
				"productOrService": {"coding": [{"system": "http://www.ama-assn.org/go/cpt", "code": "93306"}]},
				"net": {"value": 600.0, "currency": "USD"}
			}
		]
	}`
	gfeReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Claim/$gfe-submit", strings.NewReader(gfeBody))
	gfeReq.Header.Set("Content-Type", "application/fhir+json")
	gfeRec := httptest.NewRecorder()
	pgH.ServeHTTP(gfeRec, gfeReq)
	if gfeRec.Code != http.StatusOK ||
		!strings.Contains(gfeRec.Body.String(), "ExplanationOfBenefit") ||
		!strings.Contains(gfeRec.Body.String(), "davinci-pct-aeob") ||
		!strings.Contains(gfeRec.Body.String(), `480`) {
		t.Fatalf("POST /Claim/$gfe-submit expected AEOB Bundle with 480 benefit amount, got %d: %s", gfeRec.Code, gfeRec.Body.String())
	}

	// 3. GET /RiskAssessment/$evaluate?subject=Patient/pat-w27-1
	raReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/RiskAssessment/$evaluate?subject=Patient/pat-w27-1", nil)
	raRec := httptest.NewRecorder()
	pgH.ServeHTTP(raRec, raReq)
	if raRec.Code != http.StatusOK ||
		!strings.Contains(raRec.Body.String(), `"resourceType":"RiskAssessment"`) ||
		!strings.Contains(raRec.Body.String(), `"probabilityDecimal":0.14`) ||
		!strings.Contains(raRec.Body.String(), `"Condition/cond-w27-1"`) {
		t.Fatalf("GET /RiskAssessment/$evaluate expected RiskAssessment with probabilityDecimal=0.14 and Condition/cond-w27-1, got %d: %s", raRec.Code, raRec.Body.String())
	}
}

func TestCompositionDocumentATRGroupAndDrugInteractionsWave28(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave28-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w28-1", `{
			"resourceType": "Patient",
			"id": "pat-w28-1",
			"active": true,
			"gender": "female",
			"birthDate": "1979-03-22",
			"name": [{"family": "Fleming", "given": ["Alexander"]}]
		}`},
		{"/Condition/cond-w28-1", `{
			"resourceType": "Condition",
			"id": "cond-w28-1",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://snomed.info/sct", "code": "195967001", "display": "Asthma"}]},
			"subject": {"reference": "Patient/pat-w28-1"}
		}`},
		{"/Composition/comp-w28-1", `{
			"resourceType": "Composition",
			"id": "comp-w28-1",
			"status": "final",
			"type": {"coding": [{"system": "http://loinc.org", "code": "11506-3", "display": "Progress note"}]},
			"subject": {"reference": "Patient/pat-w28-1"},
			"date": "2026-02-01T09:00:00Z",
			"title": "Outpatient Pulmonary Consult",
			"section": [
				{
					"title": "Active Problems",
					"entry": [{"reference": "Condition/cond-w28-1"}]
				}
			]
		}`},
		{"/Group/grp-atr-w28", `{
			"resourceType": "Group",
			"id": "grp-atr-w28",
			"type": "person",
			"actual": true,
			"name": "Da Vinci ATR Value-Based Care Roster"
		}`},
		{"/AllergyIntolerance/allergy-w28-1", `{
			"resourceType": "AllergyIntolerance",
			"id": "allergy-w28-1",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980", "display": "Penicillin G"}]},
			"patient": {"reference": "Patient/pat-w28-1"}
		}`},
		{"/MedicationRequest/medreq-w28-1", `{
			"resourceType": "MedicationRequest",
			"id": "medreq-w28-1",
			"status": "active",
			"intent": "order",
			"medicationCodeableConcept": {"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "723", "display": "Amoxicillin 500 MG Oral Capsule"}]},
			"subject": {"reference": "Patient/pat-w28-1"}
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. GET /Composition/$document?id=comp-w28-1&persist=true
	docReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Composition/$document?id=comp-w28-1&persist=true", nil)
	docRec := httptest.NewRecorder()
	pgH.ServeHTTP(docRec, docReq)
	if docRec.Code != http.StatusOK ||
		!strings.Contains(docRec.Body.String(), `"type":"document"`) ||
		!strings.Contains(docRec.Body.String(), `"Condition/cond-w28-1"`) ||
		docRec.Header().Get("Location") == "" {
		t.Fatalf("GET /Composition/$document?id=comp-w28-1&persist=true expected persisted document Bundle with Condition/cond-w28-1, got %d: %s", docRec.Code, docRec.Body.String())
	}

	// 2. Da Vinci ATR Group/{id}/$member-add, $confirm-attribution-list, and $member-remove
	addBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "memberId", "valueReference": {"reference": "Patient/pat-w28-1"}},
			{"name": "attributionPeriod", "valuePeriod": {"start": "2026-01-01", "end": "2026-12-31"}}
		]
	}`
	addReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Group/grp-atr-w28/$member-add", strings.NewReader(addBody))
	addReq.Header.Set("Content-Type", "application/fhir+json")
	addRec := httptest.NewRecorder()
	pgH.ServeHTTP(addRec, addReq)
	if addRec.Code != http.StatusOK ||
		!strings.Contains(addRec.Body.String(), "atr-group") ||
		!strings.Contains(addRec.Body.String(), `"Patient/pat-w28-1"`) {
		t.Fatalf("POST /Group/grp-atr-w28/$member-add expected atr-group with Patient/pat-w28-1, got %d: %s", addRec.Code, addRec.Body.String())
	}

	confReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Group/grp-atr-w28/$confirm-attribution-list", nil)
	confRec := httptest.NewRecorder()
	pgH.ServeHTTP(confRec, confReq)
	if confRec.Code != http.StatusOK ||
		!strings.Contains(confRec.Body.String(), `"valueCode":"confirmed"`) ||
		!strings.Contains(confRec.Body.String(), `"valueInteger":1`) {
		t.Fatalf("GET /Group/grp-atr-w28/$confirm-attribution-list expected confirmed Parameters with activeMemberCount=1, got %d: %s", confRec.Code, confRec.Body.String())
	}

	remReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Group/grp-atr-w28/$member-remove", strings.NewReader(addBody))
	remReq.Header.Set("Content-Type", "application/fhir+json")
	remRec := httptest.NewRecorder()
	pgH.ServeHTTP(remRec, remReq)
	if remRec.Code != http.StatusOK || !strings.Contains(remRec.Body.String(), `"inactive":true`) {
		t.Fatalf("POST /Group/grp-atr-w28/$member-remove expected inactive=true, got %d: %s", remRec.Code, remRec.Body.String())
	}

	// 3. Da Vinci US Drug Formulary MedicationKnowledge/$lookup & MedicationRequest/$check-interactions
	mkReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/MedicationKnowledge/$lookup?code=723", nil)
	mkRec := httptest.NewRecorder()
	pgH.ServeHTTP(mkRec, mkReq)
	if mkRec.Code != http.StatusOK ||
		!strings.Contains(mkRec.Body.String(), "usdf-FormularyDrug") ||
		!strings.Contains(mkRec.Body.String(), "Amoxicillin 500 MG Oral Capsule") {
		t.Fatalf("GET /MedicationKnowledge/$lookup?code=723 expected usdf-FormularyDrug MedicationKnowledge, got %d: %s", mkRec.Code, mkRec.Body.String())
	}

	intReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/MedicationRequest/medreq-w28-1/$check-interactions", nil)
	intRec := httptest.NewRecorder()
	pgH.ServeHTTP(intRec, intReq)
	if intRec.Code != http.StatusOK ||
		!strings.Contains(intRec.Body.String(), `"valueCode":"interaction-detected"`) ||
		!strings.Contains(intRec.Body.String(), `"code":"DALG"`) ||
		!strings.Contains(intRec.Body.String(), `"AllergyIntolerance/allergy-w28-1"`) {
		t.Fatalf("GET /MedicationRequest/medreq-w28-1/$check-interactions expected interaction-detected with DALG DetectedIssue, got %d: %s", intRec.Code, intRec.Body.String())
	}
}

func TestDaVinciNotificationsIHEPixAndLabEvaluateWave29(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave29-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w29-1", `{
			"resourceType": "Patient",
			"id": "pat-w29-1",
			"active": true,
			"gender": "male",
			"birthDate": "1964-07-12",
			"identifier": [
				{"system": "http://hospital.example.org/mrn", "value": "MRN-W29-001"},
				{"system": "http://hl7.org/fhir/sid/us-ssn", "value": "999-29-0001"}
			],
			"name": [{"family": "Virchow", "given": ["Rudolf"]}]
		}`},
		{"/ServiceRequest/sr-w29-1", `{
			"resourceType": "ServiceRequest",
			"id": "sr-w29-1",
			"status": "active",
			"intent": "order",
			"code": {"coding": [{"system": "http://loinc.org", "code": "2823-3", "display": "Potassium [Moles/volume] in Serum or Plasma"}]},
			"subject": {"reference": "Patient/pat-w29-1"}
		}`},
		{"/Observation/obs-k-crit-w29", `{
			"resourceType": "Observation",
			"id": "obs-k-crit-w29",
			"status": "final",
			"code": {"coding": [{"system": "http://loinc.org", "code": "2823-3", "display": "Potassium [Moles/volume] in Serum or Plasma"}]},
			"subject": {"reference": "Patient/pat-w29-1"},
			"valueQuantity": {"value": 6.4, "unit": "mmol/L", "system": "http://unitsofmeasure.org", "code": "mmol/L"},
			"interpretation": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v3-ObservationInterpretation", "code": "HH", "display": "Critical high"}]}]
		}`},
		{"/DiagnosticReport/dr-w29-1", `{
			"resourceType": "DiagnosticReport",
			"id": "dr-w29-1",
			"status": "final",
			"code": {"coding": [{"system": "http://loinc.org", "code": "24323-8", "display": "Comprehensive metabolic 2000 panel"}]},
			"subject": {"reference": "Patient/pat-w29-1"},
			"result": [{"reference": "Observation/obs-k-crit-w29"}]
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. POST /$process-notification (Da Vinci Unsolicited Notification Bundle)
	notifBody := `{
		"resourceType": "Bundle",
		"id": "notif-admit-w29",
		"type": "history",
		"entry": [
			{
				"fullUrl": "MessageHeader/mh-w29-1",
				"resource": {
					"resourceType": "MessageHeader",
					"id": "mh-w29-1",
					"eventCoding": {
						"system": "http://hl7.org/fhir/us/davinci-notifications/CodeSystem/notification-event",
						"code": "notification-admit",
						"display": "Notification Admit"
					},
					"source": {"endpoint": "http://ehr.example.org/fhir"},
					"focus": [{"reference": "Encounter/enc-admit-w29"}]
				}
			},
			{
				"fullUrl": "Encounter/enc-admit-w29",
				"resource": {
					"resourceType": "Encounter",
					"id": "enc-admit-w29",
					"status": "in-progress",
					"class": {"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "IMP", "display": "inpatient encounter"},
					"subject": {"reference": "Patient/pat-w29-1"}
				}
			}
		]
	}`
	notifReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$process-notification", strings.NewReader(notifBody))
	notifReq.Header.Set("Content-Type", "application/fhir+json")
	notifRec := httptest.NewRecorder()
	pgH.ServeHTTP(notifRec, notifReq)
	if notifRec.Code != http.StatusOK ||
		!strings.Contains(notifRec.Body.String(), `"type":"message"`) ||
		!strings.Contains(notifRec.Body.String(), `"code":"ok"`) ||
		!strings.Contains(notifRec.Body.String(), `"Encounter/enc-admit-w29"`) {
		t.Fatalf("POST /$process-notification expected message Bundle with code=ok and persisted Encounter/enc-admit-w29, got %d: %s", notifRec.Code, notifRec.Body.String())
	}

	// 2. GET /Patient/$ihe-pix?sourceIdentifier=http://hospital.example.org/mrn|MRN-W29-001&targetSystem=http://hl7.org/fhir/sid/us-ssn
	pixReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/$ihe-pix?sourceIdentifier=http://hospital.example.org/mrn|MRN-W29-001&targetSystem=http://hl7.org/fhir/sid/us-ssn", nil)
	pixRec := httptest.NewRecorder()
	pgH.ServeHTTP(pixRec, pixReq)
	if pixRec.Code != http.StatusOK ||
		!strings.Contains(pixRec.Body.String(), `"Patient/pat-w29-1"`) ||
		!strings.Contains(pixRec.Body.String(), `"999-29-0001"`) {
		t.Fatalf("GET /Patient/$ihe-pix expected Parameters with Patient/pat-w29-1 and SSN 999-29-0001, got %d: %s", pixRec.Code, pixRec.Body.String())
	}

	// 3. POST /ServiceRequest/sr-w29-1/$collect-specimen
	specReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/ServiceRequest/sr-w29-1/$collect-specimen", nil)
	specRec := httptest.NewRecorder()
	pgH.ServeHTTP(specRec, specReq)
	if specRec.Code != http.StatusOK ||
		!strings.Contains(specRec.Body.String(), `"resourceType":"Specimen"`) ||
		!strings.Contains(specRec.Body.String(), `"ACC-SR-W29-1"`) {
		t.Fatalf("POST /ServiceRequest/sr-w29-1/$collect-specimen expected Specimen with ACC-SR-W29-1, got %d: %s", specRec.Code, specRec.Body.String())
	}

	// 4. GET /DiagnosticReport/dr-w29-1/$evaluate
	drEvalReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/DiagnosticReport/dr-w29-1/$evaluate", nil)
	drEvalRec := httptest.NewRecorder()
	pgH.ServeHTTP(drEvalRec, drEvalReq)
	if drEvalRec.Code != http.StatusOK ||
		!strings.Contains(drEvalRec.Body.String(), `"valueCode":"critical-alert"`) ||
		!strings.Contains(drEvalRec.Body.String(), `"code":"LAB"`) ||
		!strings.Contains(drEvalRec.Body.String(), `"Observation/obs-k-crit-w29"`) {
		t.Fatalf("GET /DiagnosticReport/dr-w29-1/$evaluate expected critical-alert Parameters with LAB DetectedIssue, got %d: %s", drEvalRec.Code, drEvalRec.Body.String())
	}
}

func TestDaVinciPDexBulkMatchADTAndDispenseWave30(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave30-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w30-1", `{
			"resourceType": "Patient",
			"id": "pat-w30-1",
			"active": true,
			"gender": "female",
			"birthDate": "1982-09-14",
			"name": [{"family": "Nightingale", "given": ["Florence"]}]
		}`},
		{"/Condition/cond-w30-1", `{
			"resourceType": "Condition",
			"id": "cond-w30-1",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://snomed.info/sct", "code": "44054006", "display": "Type 2 diabetes mellitus"}]},
			"subject": {"reference": "Patient/pat-w30-1"}
		}`},
		{"/MedicationRequest/medreq-w30-1", `{
			"resourceType": "MedicationRequest",
			"id": "medreq-w30-1",
			"status": "active",
			"intent": "order",
			"medicationCodeableConcept": {"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "860975", "display": "Metformin hydrochloride 500 MG Oral Tablet"}]},
			"subject": {"reference": "Patient/pat-w30-1"}
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. POST /Patient/$bulk-member-match & GET /Group/pdex-matched-group-1/$davinci-data-export
	bmmBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{
				"name": "MemberBundle",
				"part": [
					{
						"name": "MemberPatient",
						"resource": {
							"resourceType": "Patient",
							"name": [{"family": "Nightingale", "given": ["Florence"]}],
							"birthDate": "1982-09-14",
							"gender": "female"
						}
					}
				]
			}
		]
	}`
	bmmReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/$bulk-member-match", strings.NewReader(bmmBody))
	bmmReq.Header.Set("Content-Type", "application/fhir+json")
	bmmRec := httptest.NewRecorder()
	pgH.ServeHTTP(bmmRec, bmmReq)
	if bmmRec.Code != http.StatusOK ||
		!strings.Contains(bmmRec.Body.String(), `"Group/pdex-matched-group-1"`) ||
		!strings.Contains(bmmRec.Body.String(), `"Patient/pat-w30-1"`) {
		t.Fatalf("POST /Patient/$bulk-member-match expected Group/pdex-matched-group-1 with Patient/pat-w30-1, got %d: %s", bmmRec.Code, bmmRec.Body.String())
	}

	expReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Group/pdex-matched-group-1/$davinci-data-export", nil)
	expRec := httptest.NewRecorder()
	pgH.ServeHTTP(expRec, expReq)
	if expRec.Code != http.StatusOK ||
		!strings.Contains(expRec.Body.String(), `"type":"collection"`) ||
		!strings.Contains(expRec.Body.String(), `"Condition/cond-w30-1"`) {
		t.Fatalf("GET /Group/pdex-matched-group-1/$davinci-data-export expected collection Bundle with Condition/cond-w30-1, got %d: %s", expRec.Code, expRec.Body.String())
	}

	// 2. Inpatient ADT: POST /Encounter/$admit -> /Encounter/{id}/$transfer -> /Encounter/{id}/$discharge
	admitBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "subject", "valueReference": {"reference": "Patient/pat-w30-1"}},
			{"name": "location", "valueReference": {"reference": "Location/loc-ed-1"}}
		]
	}`
	admitReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Encounter/$admit", strings.NewReader(admitBody))
	admitReq.Header.Set("Content-Type", "application/fhir+json")
	admitRec := httptest.NewRecorder()
	pgH.ServeHTTP(admitRec, admitReq)
	if admitRec.Code != http.StatusOK ||
		!strings.Contains(admitRec.Body.String(), `"status":"in-progress"`) ||
		!strings.Contains(admitRec.Body.String(), `"Location/loc-ed-1"`) {
		t.Fatalf("POST /Encounter/$admit expected in-progress Encounter at Location/loc-ed-1, got %d: %s", admitRec.Code, admitRec.Body.String())
	}

	xferBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "location", "valueReference": {"reference": "Location/loc-icu-2"}}
		]
	}`
	xferReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Encounter/enc-admit-pat-w30-1/$transfer", strings.NewReader(xferBody))
	xferReq.Header.Set("Content-Type", "application/fhir+json")
	xferRec := httptest.NewRecorder()
	pgH.ServeHTTP(xferRec, xferReq)
	if xferRec.Code != http.StatusOK ||
		!strings.Contains(xferRec.Body.String(), `"Location/loc-icu-2"`) ||
		!strings.Contains(xferRec.Body.String(), `"status":"completed"`) {
		t.Fatalf("POST /Encounter/enc-admit-pat-w30-1/$transfer expected Location/loc-icu-2 and prior location completed, got %d: %s", xferRec.Code, xferRec.Body.String())
	}

	dischReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Encounter/enc-admit-pat-w30-1/$discharge", nil)
	dischRec := httptest.NewRecorder()
	pgH.ServeHTTP(dischRec, dischReq)
	if dischRec.Code != http.StatusOK ||
		!strings.Contains(dischRec.Body.String(), `"status":"finished"`) ||
		!strings.Contains(dischRec.Body.String(), `"18842-5"`) {
		t.Fatalf("POST /Encounter/enc-admit-pat-w30-1/$discharge expected finished Encounter and LOINC 18842-5 Discharge summary Composition, got %d: %s", dischRec.Code, dischRec.Body.String())
	}

	// 3. POST /MedicationRequest/medreq-w30-1/$dispense
	dispReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/MedicationRequest/medreq-w30-1/$dispense", nil)
	dispRec := httptest.NewRecorder()
	pgH.ServeHTTP(dispRec, dispReq)
	if dispRec.Code != http.StatusOK ||
		!strings.Contains(dispRec.Body.String(), `"resourceType":"MedicationDispense"`) ||
		!strings.Contains(dispRec.Body.String(), `"MedicationRequest/medreq-w30-1"`) {
		t.Fatalf("POST /MedicationRequest/medreq-w30-1/$dispense expected MedicationDispense referencing MedicationRequest/medreq-w30-1, got %d: %s", dispRec.Code, dispRec.Body.String())
	}
}

func TestPlanNetGravitySDOHAndConsentEvaluateWave31(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave31-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w31-1", `{
			"resourceType": "Patient",
			"id": "pat-w31-1",
			"active": true,
			"gender": "female",
			"birthDate": "1974-05-19",
			"name": [{"family": "Barton", "given": ["Clara"]}]
		}`},
		{"/Practitioner/prac-w31-1", `{
			"resourceType": "Practitioner",
			"id": "prac-w31-1",
			"active": true,
			"name": [{"family": "Osler", "given": ["William"]}]
		}`},
		{"/PractitionerRole/pr-w31-1", `{
			"resourceType": "PractitionerRole",
			"id": "pr-w31-1",
			"active": true,
			"practitioner": {"reference": "Practitioner/prac-w31-1"},
			"specialty": [{"coding": [{"system": "http://nucc.org/provider-taxonomy", "code": "207RC0000X", "display": "Cardiovascular Disease"}]}]
		}`},
		{"/Consent/con-deny-w31", `{
			"resourceType": "Consent",
			"id": "con-deny-w31",
			"status": "active",
			"scope": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/consentscope", "code": "patient-privacy"}]},
			"category": [{"coding": [{"system": "http://loinc.org", "code": "59284-0"}]}],
			"patient": {"reference": "Patient/pat-w31-1"},
			"provision": {"type": "deny"}
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. Da Vinci Plan-Net Provider Directory: PractitionerRole/$find-providers & HealthcareService/$find-services
	fpReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/PractitionerRole/$find-providers?specialty=207RC0000X", nil)
	fpRec := httptest.NewRecorder()
	pgH.ServeHTTP(fpRec, fpReq)
	if fpRec.Code != http.StatusOK ||
		!strings.Contains(fpRec.Body.String(), "plannet-PractitionerRole") ||
		!strings.Contains(fpRec.Body.String(), `"Practitioner/prac-w31-1"`) {
		t.Fatalf("GET /PractitionerRole/$find-providers expected plannet-PractitionerRole and included Practitioner/prac-w31-1, got %d: %s", fpRec.Code, fpRec.Body.String())
	}

	fsReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/HealthcareService/$find-services?specialty=207RC0000X", nil)
	fsRec := httptest.NewRecorder()
	pgH.ServeHTTP(fsRec, fsReq)
	if fsRec.Code != http.StatusOK || !strings.Contains(fsRec.Body.String(), "plannet-HealthcareService") {
		t.Fatalf("GET /HealthcareService/$find-services expected plannet-HealthcareService, got %d: %s", fsRec.Code, fsRec.Body.String())
	}

	// 2. Gravity SDOH Referral & Summary: POST /ServiceRequest/$sdoh-referral & GET /Patient/pat-w31-1/$sdoh-summary
	sdohRefBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueReference": {"reference": "Patient/pat-w31-1"}},
			{"name": "domain", "valueCode": "food-insecurity"}
		]
	}`
	sdohReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/ServiceRequest/$sdoh-referral", strings.NewReader(sdohRefBody))
	sdohReq.Header.Set("Content-Type", "application/fhir+json")
	sdohRec := httptest.NewRecorder()
	pgH.ServeHTTP(sdohRec, sdohReq)
	if sdohRec.Code != http.StatusOK ||
		!strings.Contains(sdohRec.Body.String(), "SDOHCC-ServiceRequest") ||
		!strings.Contains(sdohRec.Body.String(), "SDOHCC-TaskForReferralManagement") {
		t.Fatalf("POST /ServiceRequest/$sdoh-referral expected SDOHCC-ServiceRequest and SDOHCC-TaskForReferralManagement, got %d: %s", sdohRec.Code, sdohRec.Body.String())
	}

	sumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w31-1/$sdoh-summary", nil)
	sumRec := httptest.NewRecorder()
	pgH.ServeHTTP(sumRec, sumReq)
	if sumRec.Code != http.StatusOK ||
		!strings.Contains(sumRec.Body.String(), "SDOHCC-Bundle") ||
		!strings.Contains(sumRec.Body.String(), `"ServiceRequest/sdoh-sr-pat-w31-1"`) {
		t.Fatalf("GET /Patient/pat-w31-1/$sdoh-summary expected SDOHCC-Bundle containing ServiceRequest/sdoh-sr-pat-w31-1, got %d: %s", sumRec.Code, sumRec.Body.String())
	}

	// 3. Consent/$evaluate with active deny provision
	conReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Consent/$evaluate?patient=Patient/pat-w31-1", nil)
	conRec := httptest.NewRecorder()
	pgH.ServeHTTP(conRec, conReq)
	if conRec.Code != http.StatusOK ||
		!strings.Contains(conRec.Body.String(), `"valueCode":"deny"`) ||
		!strings.Contains(conRec.Body.String(), `"code":"R"`) ||
		!strings.Contains(conRec.Body.String(), `"Consent/con-deny-w31"`) {
		t.Fatalf("GET /Consent/$evaluate expected decision=deny and securityLabel=R for Consent/con-deny-w31, got %d: %s", conRec.Code, conRec.Body.String())
	}
}

func TestCarinBBeCRAndVRDRDeceaseWave32(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave32-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	for _, item := range []struct {
		path string
		body string
	}{
		{"/Patient/pat-w32-1", `{
			"resourceType": "Patient",
			"id": "pat-w32-1",
			"active": true,
			"gender": "male",
			"birthDate": "1958-11-03",
			"name": [{"family": "Snow", "given": ["John"]}]
		}`},
		{"/Coverage/cov-w32-1", `{
			"resourceType": "Coverage",
			"id": "cov-w32-1",
			"status": "active",
			"beneficiary": {"reference": "Patient/pat-w32-1"},
			"payor": [{"display": "CARIN Blue Button Plan"}]
		}`},
		{"/Encounter/enc-w32-1", `{
			"resourceType": "Encounter",
			"id": "enc-w32-1",
			"status": "finished",
			"class": {"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "IMP"},
			"subject": {"reference": "Patient/pat-w32-1"}
		}`},
		{"/Condition/cond-w32-1", `{
			"resourceType": "Condition",
			"id": "cond-w32-1",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://snomed.info/sct", "code": "840539006", "display": "Disease caused by 2019-nCoV"}]},
			"subject": {"reference": "Patient/pat-w32-1"}
		}`},
	} {
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+item.path, strings.NewReader(item.body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s expected 200/201, got %d: %s", item.path, rec.Code, rec.Body.String())
		}
	}

	// 1. CARIN Blue Button: GET /Patient/pat-w32-1/$carin-bb & GET /ExplanationOfBenefit/$carin-bb-summary
	cbbReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w32-1/$carin-bb", nil)
	cbbRec := httptest.NewRecorder()
	pgH.ServeHTTP(cbbRec, cbbReq)
	if cbbRec.Code != http.StatusOK ||
		!strings.Contains(cbbRec.Body.String(), "C4BB-Bundle") ||
		!strings.Contains(cbbRec.Body.String(), "C4BB-Coverage") ||
		!strings.Contains(cbbRec.Body.String(), "C4BB-ExplanationOfBenefit") {
		t.Fatalf("GET /Patient/pat-w32-1/$carin-bb expected C4BB-Bundle with C4BB-Coverage and C4BB-ExplanationOfBenefit, got %d: %s", cbbRec.Code, cbbRec.Body.String())
	}

	cbbSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ExplanationOfBenefit/$carin-bb-summary?patient=Patient/pat-w32-1", nil)
	cbbSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(cbbSumRec, cbbSumReq)
	if cbbSumRec.Code != http.StatusOK ||
		!strings.Contains(cbbSumRec.Body.String(), `"totalBenefitPaid"`) ||
		!strings.Contains(cbbSumRec.Body.String(), `"totalMemberLiability"`) {
		t.Fatalf("GET /ExplanationOfBenefit/$carin-bb-summary expected totalBenefitPaid and totalMemberLiability, got %d: %s", cbbSumRec.Code, cbbSumRec.Body.String())
	}

	// 2. HL7 Public Health eCR: POST /Encounter/enc-w32-1/$ecr-report & GET /PlanDefinition/$ersd-lookup
	ecrReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Encounter/enc-w32-1/$ecr-report", nil)
	ecrRec := httptest.NewRecorder()
	pgH.ServeHTTP(ecrRec, ecrReq)
	if ecrRec.Code != http.StatusOK ||
		!strings.Contains(ecrRec.Body.String(), `"55751-2"`) ||
		!strings.Contains(ecrRec.Body.String(), `"88085-6"`) ||
		!strings.Contains(ecrRec.Body.String(), `"Condition/cond-w32-1"`) {
		t.Fatalf("POST /Encounter/enc-w32-1/$ecr-report expected eICR Bundle (55751-2), RR Communication (88085-6), and Condition/cond-w32-1, got %d: %s", ecrRec.Code, ecrRec.Body.String())
	}

	ersdReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/PlanDefinition/$ersd-lookup", nil)
	ersdRec := httptest.NewRecorder()
	pgH.ServeHTTP(ersdRec, ersdReq)
	if ersdRec.Code != http.StatusOK || !strings.Contains(ersdRec.Body.String(), "ersd-rctc-plan-1") {
		t.Fatalf("GET /PlanDefinition/$ersd-lookup expected ersd-rctc-plan-1, got %d: %s", ersdRec.Code, ersdRec.Body.String())
	}

	// 3. HL7 VRDR Death Reporting: POST /Patient/pat-w32-1/$decease
	decBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "deceasedDateTime", "valueDateTime": "2026-03-01T14:30:00Z"},
			{"name": "causeCode", "valueCode": "410429000"}
		]
	}`
	decReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w32-1/$decease", strings.NewReader(decBody))
	decReq.Header.Set("Content-Type", "application/fhir+json")
	decRec := httptest.NewRecorder()
	pgH.ServeHTTP(decRec, decReq)
	if decRec.Code != http.StatusOK ||
		!strings.Contains(decRec.Body.String(), `"deceasedDateTime":"2026-03-01T14:30:00Z"`) ||
		!strings.Contains(decRec.Body.String(), `"64297-5"`) ||
		!strings.Contains(decRec.Body.String(), `"69453-9"`) {
		t.Fatalf("POST /Patient/pat-w32-1/$decease expected deceasedDateTime, VRDR Death Certificate (64297-5), and Cause of Death (69453-9), got %d: %s", decRec.Code, decRec.Body.String())
	}
}
