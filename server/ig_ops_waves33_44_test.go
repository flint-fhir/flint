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

func TestMCODEFormularyAndIHEMHDWave33(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave33-test"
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
		{"/Patient/pat-w33-1", `{
			"resourceType": "Patient",
			"id": "pat-w33-1",
			"active": true,
			"gender": "female",
			"birthDate": "1967-04-12",
			"name": [{"family": "Curie", "given": ["Marie"]}]
		}`},
		{"/Condition/cond-w33-1", `{
			"resourceType": "Condition",
			"id": "cond-w33-1",
			"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
			"code": {"coding": [{"system": "http://snomed.info/sct", "code": "254837009", "display": "Malignant neoplasm of breast"}]},
			"subject": {"reference": "Patient/pat-w33-1"}
		}`},
		{"/Coverage/cov-w33-1", `{
			"resourceType": "Coverage",
			"id": "cov-w33-1",
			"status": "active",
			"beneficiary": {"reference": "Patient/pat-w33-1"},
			"payor": [{"display": "USDF Gold Plan"}]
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

	// 1. HL7 mCODE Oncology: POST /Condition/cond-w33-1/$stage-cancer & GET /Patient/pat-w33-1/$mcode-summary
	stageBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "tCategory", "valueString": "cT3"},
			{"name": "nCategory", "valueString": "cN2"},
			{"name": "mCategory", "valueString": "cM0"}
		]
	}`
	stageReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Condition/cond-w33-1/$stage-cancer", strings.NewReader(stageBody))
	stageReq.Header.Set("Content-Type", "application/fhir+json")
	stageRec := httptest.NewRecorder()
	pgH.ServeHTTP(stageRec, stageReq)
	if stageRec.Code != http.StatusOK ||
		!strings.Contains(stageRec.Body.String(), `"Stage IIIB"`) ||
		!strings.Contains(stageRec.Body.String(), `"21908-9"`) ||
		!strings.Contains(stageRec.Body.String(), "mcode-tnm-clinical-stage-group") {
		t.Fatalf("POST /Condition/cond-w33-1/$stage-cancer expected Stage IIIB and mcode-tnm-clinical-stage-group (21908-9), got %d: %s", stageRec.Code, stageRec.Body.String())
	}

	mcodeReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w33-1/$mcode-summary", nil)
	mcodeRec := httptest.NewRecorder()
	pgH.ServeHTTP(mcodeRec, mcodeReq)
	if mcodeRec.Code != http.StatusOK ||
		!strings.Contains(mcodeRec.Body.String(), "mcode-patient-bundle") ||
		!strings.Contains(mcodeRec.Body.String(), "mcode-primary-cancer-condition") ||
		!strings.Contains(mcodeRec.Body.String(), `"Stage IIIB"`) {
		t.Fatalf("GET /Patient/pat-w33-1/$mcode-summary expected mcode-patient-bundle with Stage IIIB, got %d: %s", mcodeRec.Code, mcodeRec.Body.String())
	}

	// 2. HL7 Da Vinci PDex US Drug Formulary: GET /MedicationKnowledge/$formulary-lookup & GET /Coverage/cov-w33-1/$formulary-coverage
	flReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/MedicationKnowledge/$formulary-lookup?code=1049502&planId=usdf-platinum-2026", nil)
	flRec := httptest.NewRecorder()
	pgH.ServeHTTP(flRec, flReq)
	if flRec.Code != http.StatusOK ||
		!strings.Contains(flRec.Body.String(), `"valueCode":"5-specialty"`) ||
		!strings.Contains(flRec.Body.String(), "usdf-FormularyDrug") {
		t.Fatalf("GET /MedicationKnowledge/$formulary-lookup expected 5-specialty and usdf-FormularyDrug, got %d: %s", flRec.Code, flRec.Body.String())
	}

	fcReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Coverage/cov-w33-1/$formulary-coverage?code=860975", nil)
	fcRec := httptest.NewRecorder()
	pgH.ServeHTTP(fcRec, fcReq)
	if fcRec.Code != http.StatusOK ||
		!strings.Contains(fcRec.Body.String(), `"valueCode":"3-preferred-brand"`) ||
		!strings.Contains(fcRec.Body.String(), `"valueBoolean":true`) {
		t.Fatalf("GET /Coverage/cov-w33-1/$formulary-coverage expected 3-preferred-brand and covered=true, got %d: %s", fcRec.Code, fcRec.Body.String())
	}

	// 3. IHE MHD v4.2.1: POST /Bundle/$iti-65 (Provide Document Bundle) & GET /DocumentReference/$iti-67 (Find Document References)
	iti65Body := `{
		"resourceType": "Bundle",
		"type": "transaction",
		"entry": [
			{
				"resource": {
					"resourceType": "List",
					"id": "mhd-sub-w33-1",
					"status": "current",
					"mode": "working",
					"title": "IHE MHD SubmissionSet"
				}
			},
			{
				"resource": {
					"resourceType": "DocumentReference",
					"id": "mhd-doc-w33-1",
					"status": "current",
					"subject": {"reference": "Patient/pat-w33-1"},
					"content": [{"attachment": {"contentType": "application/pdf", "url": "Binary/mhd-bin-w33-1"}}]
				}
			}
		]
	}`
	iti65Req := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Bundle/$iti-65", strings.NewReader(iti65Body))
	iti65Req.Header.Set("Content-Type", "application/fhir+json")
	iti65Rec := httptest.NewRecorder()
	pgH.ServeHTTP(iti65Rec, iti65Req)
	if iti65Rec.Code != http.StatusOK ||
		!strings.Contains(iti65Rec.Body.String(), "IHE.MHD.Minimal.ProvideBundleResponse") ||
		!strings.Contains(iti65Rec.Body.String(), "DocumentReference/mhd-doc-w33-1") {
		t.Fatalf("POST /Bundle/$iti-65 expected ProvideBundleResponse with DocumentReference/mhd-doc-w33-1, got %d: %s", iti65Rec.Code, iti65Rec.Body.String())
	}

	iti67Req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/DocumentReference/$iti-67?patient=Patient/pat-w33-1&status=current", nil)
	iti67Rec := httptest.NewRecorder()
	pgH.ServeHTTP(iti67Rec, iti67Req)
	if iti67Rec.Code != http.StatusOK ||
		!strings.Contains(iti67Rec.Body.String(), "IHE.MHD.FindDocumentReferencesComprehensiveResponseMessage") ||
		!strings.Contains(iti67Rec.Body.String(), `"mhd-doc-w33-1"`) {
		t.Fatalf("GET /DocumentReference/$iti-67 expected FindDocumentReferencesComprehensiveResponseMessage with mhd-doc-w33-1, got %d: %s", iti67Rec.Code, iti67Rec.Body.String())
	}
}

func TestClinicalGenomicsPACIOAndNHSNWave34(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave34-test"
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
		{"/Patient/pat-w34-1", `{
			"resourceType": "Patient",
			"id": "pat-w34-1",
			"active": true,
			"gender": "female",
			"birthDate": "1951-08-20",
			"name": [{"family": "Franklin", "given": ["Rosalind"]}]
		}`},
		{"/QuestionnaireResponse/qr-w34-1", `{
			"resourceType": "QuestionnaireResponse",
			"id": "qr-w34-1",
			"status": "completed",
			"subject": {"reference": "Patient/pat-w34-1"}
		}`},
		{"/Encounter/enc-w34-1", `{
			"resourceType": "Encounter",
			"id": "enc-w34-1",
			"status": "in-progress",
			"class": {"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "IMP"},
			"subject": {"reference": "Patient/pat-w34-1"}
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

	// 1. HL7 Clinical Genomics v3.0.0: GET /Patient/pat-w34-1/$find-subject-variants & $find-subject-tx-implications
	cgVarReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w34-1/$find-subject-variants?genes=BRCA1", nil)
	cgVarRec := httptest.NewRecorder()
	pgH.ServeHTTP(cgVarRec, cgVarReq)
	if cgVarRec.Code != http.StatusOK ||
		!strings.Contains(cgVarRec.Body.String(), `"69548-6"`) ||
		!strings.Contains(cgVarRec.Body.String(), `"BRCA1"`) ||
		!strings.Contains(cgVarRec.Body.String(), `"LA6668-3"`) {
		t.Fatalf("GET /Patient/pat-w34-1/$find-subject-variants expected variant 69548-6 with BRCA1 and LA6668-3, got %d: %s", cgVarRec.Code, cgVarRec.Body.String())
	}

	cgTxReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w34-1/$find-subject-tx-implications?treatments=Olaparib", nil)
	cgTxRec := httptest.NewRecorder()
	pgH.ServeHTTP(cgTxRec, cgTxReq)
	if cgTxRec.Code != http.StatusOK ||
		!strings.Contains(cgTxRec.Body.String(), `"51963-7"`) ||
		!strings.Contains(cgTxRec.Body.String(), `"Olaparib"`) ||
		!strings.Contains(cgTxRec.Body.String(), "therapeutic-implication") {
		t.Fatalf("GET /Patient/pat-w34-1/$find-subject-tx-implications expected 51963-7 with Olaparib, got %d: %s", cgTxRec.Code, cgTxRec.Body.String())
	}

	// 2. HL7 PACIO Post-Acute Care v2.0.0: POST /QuestionnaireResponse/qr-w34-1/$pacio-assess & GET /Patient/pat-w34-1/$pacio-summary
	pacioAssBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "bimsScore", "valueInteger": 15},
			{"name": "functionalCode", "valueCode": "06"}
		]
	}`
	pacioAssReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/QuestionnaireResponse/qr-w34-1/$pacio-assess", strings.NewReader(pacioAssBody))
	pacioAssReq.Header.Set("Content-Type", "application/fhir+json")
	pacioAssRec := httptest.NewRecorder()
	pgH.ServeHTTP(pacioAssRec, pacioAssReq)
	if pacioAssRec.Code != http.StatusOK ||
		!strings.Contains(pacioAssRec.Body.String(), `"83254-3"`) ||
		!strings.Contains(pacioAssRec.Body.String(), `"52491-8"`) ||
		!strings.Contains(pacioAssRec.Body.String(), `"valueInteger":15`) {
		t.Fatalf("POST /QuestionnaireResponse/qr-w34-1/$pacio-assess expected Section GG (83254-3) and BIMS 15 (52491-8), got %d: %s", pacioAssRec.Code, pacioAssRec.Body.String())
	}

	pacioSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w34-1/$pacio-summary", nil)
	pacioSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(pacioSumRec, pacioSumReq)
	if pacioSumRec.Code != http.StatusOK ||
		!strings.Contains(pacioSumRec.Body.String(), "pacio-fs-bundle") ||
		!strings.Contains(pacioSumRec.Body.String(), `"83254-3"`) ||
		!strings.Contains(pacioSumRec.Body.String(), `"52491-8"`) {
		t.Fatalf("GET /Patient/pat-w34-1/$pacio-summary expected pacio-fs-bundle with 83254-3 and 52491-8, got %d: %s", pacioSumRec.Code, pacioSumRec.Body.String())
	}

	// 3. CDC NHSN HAI / dQM v1.1.0: POST /Encounter/enc-w34-1/$nhsn-hai-report & GET /Measure/$nhsn-acute-care
	nhsnRepReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Encounter/enc-w34-1/$nhsn-hai-report", nil)
	nhsnRepRec := httptest.NewRecorder()
	pgH.ServeHTTP(nhsnRepRec, nhsnRepReq)
	if nhsnRepRec.Code != http.StatusOK ||
		!strings.Contains(nhsnRepRec.Body.String(), `"haiDetected"`) ||
		!strings.Contains(nhsnRepRec.Body.String(), "nhsn-hai-aur-measure") {
		t.Fatalf("POST /Encounter/enc-w34-1/$nhsn-hai-report expected haiDetected and nhsn-hai-aur-measure MeasureReport, got %d: %s", nhsnRepRec.Code, nhsnRepRec.Body.String())
	}

	nhsnMeasReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Measure/$nhsn-acute-care", nil)
	nhsnMeasRec := httptest.NewRecorder()
	pgH.ServeHTTP(nhsnMeasRec, nhsnMeasReq)
	if nhsnMeasRec.Code != http.StatusOK || !strings.Contains(nhsnMeasRec.Body.String(), "nhsn-hai-aur-measure") {
		t.Fatalf("GET /Measure/$nhsn-acute-care expected nhsn-hai-aur-measure, got %d: %s", nhsnMeasRec.Code, nhsnMeasRec.Body.String())
	}
}

func TestVulcanBFDRAndIHEPDQmWave35(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave35-test"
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
		{"/Patient/pat-w35-1", `{
			"resourceType": "Patient",
			"id": "pat-w35-1",
			"active": true,
			"gender": "female",
			"birthDate": "2026-10-28",
			"name": [{"family": "Apgar", "given": ["Virginia"]}]
		}`},
		{"/ResearchStudy/study-w35-1", `{
			"resourceType": "ResearchStudy",
			"id": "study-w35-1",
			"status": "active",
			"title": "Vulcan Oncology RWD Cohort Trial"
		}`},
		{"/DocumentReference/doc-w35-1", `{
			"resourceType": "DocumentReference",
			"id": "doc-w35-1",
			"status": "current",
			"type": {"coding": [{"system": "http://loinc.org", "code": "34117-2"}]},
			"subject": {"reference": "Patient/pat-w35-1"},
			"content": [
				{
					"attachment": {
						"contentType": "text/plain",
						"url": "Binary/bin-w35-1"
					}
				}
			]
		}`},
		{"/Binary/bin-w35-1", `{
			"resourceType": "Binary",
			"id": "bin-w35-1",
			"contentType": "text/plain",
			"data": "SGVsbG8gSUhFIE1IRCBJVEktNjg="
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

	// 1. HL7 Vulcan RWD & Schedule of Activities v1.0.0: GET /ResearchStudy/study-w35-1/$rwd-cohort & POST /ResearchSubject/sub-w35-1/$enroll
	rwdReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ResearchStudy/study-w35-1/$rwd-cohort", nil)
	rwdRec := httptest.NewRecorder()
	pgH.ServeHTTP(rwdRec, rwdReq)
	if rwdRec.Code != http.StatusOK ||
		!strings.Contains(rwdRec.Body.String(), `"cohortGroup"`) ||
		!strings.Contains(rwdRec.Body.String(), "vulcan-rwd-cohort-study-w35-1") {
		t.Fatalf("GET /ResearchStudy/study-w35-1/$rwd-cohort expected cohortGroup vulcan-rwd-cohort-study-w35-1, got %d: %s", rwdRec.Code, rwdRec.Body.String())
	}

	enrollBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w35-1"},
			{"name": "study", "valueString": "ResearchStudy/study-w35-1"}
		]
	}`
	enrollReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/ResearchSubject/sub-w35-1/$enroll", strings.NewReader(enrollBody))
	enrollReq.Header.Set("Content-Type", "application/fhir+json")
	enrollRec := httptest.NewRecorder()
	pgH.ServeHTTP(enrollRec, enrollReq)
	if enrollRec.Code != http.StatusOK ||
		!strings.Contains(enrollRec.Body.String(), `"on-study"`) ||
		!strings.Contains(enrollRec.Body.String(), "SoACarePlan") {
		t.Fatalf("POST /ResearchSubject/sub-w35-1/$enroll expected on-study ResearchSubject and SoACarePlan, got %d: %s", enrollRec.Code, enrollRec.Body.String())
	}

	// 2. HL7 Vital Records BFDR v1.1.0: POST /Patient/pat-w35-1/$birth-report & GET /Composition/$bfdr-summary
	birthBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "birthWeightGrams", "valueDecimal": 3450},
			{"name": "apgar5Min", "valueInteger": 10}
		]
	}`
	birthReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w35-1/$birth-report", strings.NewReader(birthBody))
	birthReq.Header.Set("Content-Type", "application/fhir+json")
	birthRec := httptest.NewRecorder()
	pgH.ServeHTTP(birthRec, birthReq)
	if birthRec.Code != http.StatusOK ||
		!strings.Contains(birthRec.Body.String(), `"8339-4"`) ||
		!strings.Contains(birthRec.Body.String(), `"9274-2"`) ||
		!strings.Contains(birthRec.Body.String(), `"68998-4"`) {
		t.Fatalf("POST /Patient/pat-w35-1/$birth-report expected birth weight (8339-4), Apgar (9274-2), and BFDR Composition (68998-4), got %d: %s", birthRec.Code, birthRec.Body.String())
	}

	bfdrSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Composition/$bfdr-summary?patient=Patient/pat-w35-1", nil)
	bfdrSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(bfdrSumRec, bfdrSumReq)
	if bfdrSumRec.Code != http.StatusOK ||
		!strings.Contains(bfdrSumRec.Body.String(), "Bundle-document-live-birth-report") ||
		!strings.Contains(bfdrSumRec.Body.String(), `"68998-4"`) {
		t.Fatalf("GET /Composition/$bfdr-summary expected Bundle-document-live-birth-report with 68998-4, got %d: %s", bfdrSumRec.Code, bfdrSumRec.Body.String())
	}

	// 3. IHE PDQm v3.0.0 & MHD ITI-68: GET /Patient/$ihe-pdqm & GET /DocumentReference/doc-w35-1/$ihe-iti-68
	pdqmReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/$ihe-pdqm?family=Apgar", nil)
	pdqmRec := httptest.NewRecorder()
	pgH.ServeHTTP(pdqmRec, pdqmReq)
	if pdqmRec.Code != http.StatusOK ||
		!strings.Contains(pdqmRec.Body.String(), "IHE.PDQm.QueryPatientResourceResponseMessage") ||
		!strings.Contains(pdqmRec.Body.String(), "IHE.PDQm.Patient") {
		t.Fatalf("GET /Patient/$ihe-pdqm expected IHE.PDQm.QueryPatientResourceResponseMessage and IHE.PDQm.Patient, got %d: %s", pdqmRec.Code, pdqmRec.Body.String())
	}

	iti68Req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/DocumentReference/doc-w35-1/$ihe-iti-68", nil)
	iti68Rec := httptest.NewRecorder()
	pgH.ServeHTTP(iti68Rec, iti68Req)
	if iti68Rec.Code != http.StatusOK ||
		!strings.Contains(iti68Rec.Body.String(), `"documentReference"`) ||
		!strings.Contains(iti68Rec.Body.String(), "SGVsbG8gSUhFIE1IRCBJVEktNjg=") {
		t.Fatalf("GET /DocumentReference/doc-w35-1/$ihe-iti-68 expected documentReference and Binary payload, got %d: %s", iti68Rec.Code, iti68Rec.Body.String())
	}
}

func TestFASTNDHPhysicalActivityAndVulcanEPIWave36(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave36-test"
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
		{"/Patient/pat-w36-1", `{
			"resourceType": "Patient",
			"id": "pat-w36-1",
			"active": true,
			"gender": "female",
			"birthDate": "1980-05-14",
			"name": [{"family": "Bannister", "given": ["Roger"]}]
		}`},
		{"/Organization/org-w36-1", `{
			"resourceType": "Organization",
			"id": "org-w36-1",
			"active": true,
			"name": "National Directory Health System",
			"identifier": [{"system": "http://hl7.org/fhir/sid/us-npi", "value": "1992837465"}]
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

	// 1. HL7 FAST National Healthcare Directory v1.0.0: GET /Endpoint/$fast-endpoint-query & POST /Organization/org-w36-1/$fast-verify
	epReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Endpoint/$fast-endpoint-query?connectionType=hl7-fhir-rest", nil)
	epRec := httptest.NewRecorder()
	pgH.ServeHTTP(epRec, epReq)
	if epRec.Code != http.StatusOK ||
		!strings.Contains(epRec.Body.String(), "ndh-Endpoint") ||
		!strings.Contains(epRec.Body.String(), "hl7-fhir-rest") {
		t.Fatalf("GET /Endpoint/$fast-endpoint-query expected ndh-Endpoint Bundle with hl7-fhir-rest, got %d: %s", epRec.Code, epRec.Body.String())
	}

	verReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Organization/org-w36-1/$fast-verify", nil)
	verRec := httptest.NewRecorder()
	pgH.ServeHTTP(verRec, verReq)
	if verRec.Code != http.StatusOK ||
		!strings.Contains(verRec.Body.String(), "ndh-VerificationResult") ||
		!strings.Contains(verRec.Body.String(), `"attested"`) {
		t.Fatalf("POST /Organization/org-w36-1/$fast-verify expected ndh-VerificationResult with status=attested, got %d: %s", verRec.Code, verRec.Body.String())
	}

	// 2. HL7 Physical Activity v1.0.0: GET /Patient/pat-w36-1/$physical-activity-summary & POST /ServiceRequest/$physical-activity-referral
	paSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w36-1/$physical-activity-summary", nil)
	paSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(paSumRec, paSumReq)
	if paSumRec.Code != http.StatusOK ||
		!strings.Contains(paSumRec.Body.String(), `"89555-7"`) ||
		!strings.Contains(paSumRec.Body.String(), `"68516-4"`) ||
		!strings.Contains(paSumRec.Body.String(), `"82290-8"`) {
		t.Fatalf("GET /Patient/pat-w36-1/$physical-activity-summary expected EVS LOINC 89555-7, 68516-4, and 82290-8, got %d: %s", paSumRec.Code, paSumRec.Body.String())
	}

	paRefBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w36-1"}
		]
	}`
	paRefReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/ServiceRequest/$physical-activity-referral", strings.NewReader(paRefBody))
	paRefReq.Header.Set("Content-Type", "application/fhir+json")
	paRefRec := httptest.NewRecorder()
	pgH.ServeHTTP(paRefRec, paRefReq)
	if paRefRec.Code != http.StatusOK ||
		!strings.Contains(paRefRec.Body.String(), `"390893007"`) ||
		!strings.Contains(paRefRec.Body.String(), "pa-task-for-referral-management") {
		t.Fatalf("POST /ServiceRequest/$physical-activity-referral expected SNOMED 390893007 and pa-task-for-referral-management, got %d: %s", paRefRec.Code, paRefRec.Body.String())
	}

	// 3. HL7 Vulcan ePI & Regulatory Authorization v1.0.0: GET /MedicinalProduct/$epi-document & POST /MedicinalProductAuthorization/$evaluate-authorization
	epiDocReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/MedicinalProduct/$epi-document?name=Olaparib", nil)
	epiDocRec := httptest.NewRecorder()
	pgH.ServeHTTP(epiDocRec, epiDocReq)
	if epiDocRec.Code != http.StatusOK ||
		!strings.Contains(epiDocRec.Body.String(), "Bundle-uv-epi") ||
		!strings.Contains(epiDocRec.Body.String(), `"69719-3"`) {
		t.Fatalf("GET /MedicinalProduct/$epi-document expected Bundle-uv-epi with LOINC 69719-3, got %d: %s", epiDocRec.Code, epiDocRec.Body.String())
	}

	epiAuthBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "subject", "valueString": "MedicinalProduct/epi-mp-olaparib-150"},
			{"name": "jurisdiction", "valueCode": "US"}
		]
	}`
	epiAuthReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/MedicinalProductAuthorization/$evaluate-authorization", strings.NewReader(epiAuthBody))
	epiAuthReq.Header.Set("Content-Type", "application/fhir+json")
	epiAuthRec := httptest.NewRecorder()
	pgH.ServeHTTP(epiAuthRec, epiAuthReq)
	if epiAuthRec.Code != http.StatusOK ||
		!strings.Contains(epiAuthRec.Body.String(), "RegulatedAuthorization-uv-epi") ||
		!strings.Contains(epiAuthRec.Body.String(), `"valueBoolean":true`) {
		t.Fatalf("POST /MedicinalProductAuthorization/$evaluate-authorization expected RegulatedAuthorization-uv-epi and authorized=true, got %d: %s", epiAuthRec.Code, epiAuthRec.Body.String())
	}
}

func TestELRPACIOADIAndDaVinciRAWave37(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave37-test"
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
		{"/Patient/pat-w37-1", `{
			"resourceType": "Patient",
			"id": "pat-w37-1",
			"active": true,
			"gender": "female",
			"birthDate": "1962-11-03",
			"name": [{"family": "Saunders", "given": ["Cicely"]}]
		}`},
		{"/Observation/obs-w37-lab-1", `{
			"resourceType": "Observation",
			"id": "obs-w37-lab-1",
			"status": "final",
			"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "laboratory"}]}],
			"code": {"coding": [{"system": "http://loinc.org", "code": "94500-6", "display": "SARS-CoV-2 (COVID-19) RNA [Presence] in Respiratory specimen by NAA with probe detection"}]},
			"subject": {"reference": "Patient/pat-w37-1"},
			"effectiveDateTime": "2026-06-01T08:30:00Z",
			"valueCodeableConcept": {"coding": [{"system": "http://snomed.info/sct", "code": "260373001", "display": "Detected"}]}
		}`},
		{"/DiagnosticReport/dr-w37-1", `{
			"resourceType": "DiagnosticReport",
			"id": "dr-w37-1",
			"status": "final",
			"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v2-0074", "code": "LAB"}]}],
			"code": {"coding": [{"system": "http://loinc.org", "code": "94500-6", "display": "SARS-CoV-2 (COVID-19) RNA panel"}]},
			"subject": {"reference": "Patient/pat-w37-1"},
			"effectiveDateTime": "2026-06-01T08:30:00Z",
			"issued": "2026-06-01T09:00:00Z",
			"result": [{"reference": "Observation/obs-w37-lab-1"}]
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

	// 1. HL7 Public Health ELR v1.0.0: POST /DiagnosticReport/dr-w37-1/$elr-submit & GET /Observation/$reportable-labs
	elrSubReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/DiagnosticReport/dr-w37-1/$elr-submit", nil)
	elrSubRec := httptest.NewRecorder()
	pgH.ServeHTTP(elrSubRec, elrSubReq)
	if elrSubRec.Code != http.StatusOK ||
		!strings.Contains(elrSubRec.Body.String(), "elr-MessageHeader") ||
		!strings.Contains(elrSubRec.Body.String(), `"11502-2"`) {
		t.Fatalf("POST /DiagnosticReport/dr-w37-1/$elr-submit expected elr-MessageHeader with LOINC 11502-2, got %d: %s", elrSubRec.Code, elrSubRec.Body.String())
	}

	repLabsReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Observation/$reportable-labs?patient=Patient/pat-w37-1", nil)
	repLabsRec := httptest.NewRecorder()
	pgH.ServeHTTP(repLabsRec, repLabsReq)
	if repLabsRec.Code != http.StatusOK ||
		!strings.Contains(repLabsRec.Body.String(), `"94500-6"`) ||
		!strings.Contains(repLabsRec.Body.String(), `"260373001"`) {
		t.Fatalf("GET /Observation/$reportable-labs expected SARS-CoV-2 LOINC 94500-6 and SNOMED 260373001, got %d: %s", repLabsRec.Code, repLabsRec.Body.String())
	}

	// 2. HL7 PACIO Advance Directives Interoperability (ADI v1.0.0): POST /Patient/pat-w37-1/$adi-record & GET /Composition/$adi-document
	adiRecBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "preference", "valueString": "Comfort-focused care at home"}
		]
	}`
	adiRecReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w37-1/$adi-record", strings.NewReader(adiRecBody))
	adiRecReq.Header.Set("Content-Type", "application/fhir+json")
	adiRecRec := httptest.NewRecorder()
	pgH.ServeHTTP(adiRecRec, adiRecReq)
	if adiRecRec.Code != http.StatusOK ||
		!strings.Contains(adiRecRec.Body.String(), "PADI-Consent") ||
		!strings.Contains(adiRecRec.Body.String(), `"75773-2"`) ||
		!strings.Contains(adiRecRec.Body.String(), `"42348-3"`) {
		t.Fatalf("POST /Patient/pat-w37-1/$adi-record expected PADI-Consent, LOINC 75773-2, and LOINC 42348-3, got %d: %s", adiRecRec.Code, adiRecRec.Body.String())
	}

	adiDocReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Composition/$adi-document?patient=Patient/pat-w37-1", nil)
	adiDocRec := httptest.NewRecorder()
	pgH.ServeHTTP(adiDocRec, adiDocReq)
	if adiDocRec.Code != http.StatusOK ||
		!strings.Contains(adiDocRec.Body.String(), "PADI-AdvanceDirectiveBundle") ||
		!strings.Contains(adiDocRec.Body.String(), `"42348-3"`) {
		t.Fatalf("GET /Composition/$adi-document expected PADI-AdvanceDirectiveBundle with LOINC 42348-3, got %d: %s", adiDocRec.Code, adiDocRec.Body.String())
	}

	// 3. HL7 Da Vinci Risk Adjustment v2.0.0: GET /Patient/pat-w37-1/$ra-coding-gaps & POST /MeasureReport/ra-mr-pat-w37-1/$ra-remediate
	raGapsReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w37-1/$ra-coding-gaps", nil)
	raGapsRec := httptest.NewRecorder()
	pgH.ServeHTTP(raGapsRec, raGapsReq)
	if raGapsRec.Code != http.StatusOK ||
		!strings.Contains(raGapsRec.Body.String(), "ra-measurereport") ||
		!strings.Contains(raGapsRec.Body.String(), "CMS-HCC 18") {
		t.Fatalf("GET /Patient/pat-w37-1/$ra-coding-gaps expected ra-measurereport and CMS-HCC 18, got %d: %s", raGapsRec.Code, raGapsRec.Body.String())
	}

	raRemBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w37-1"},
			{"name": "action", "valueCode": "confirm"},
			{"name": "icd10Code", "valueCode": "E11.22"}
		]
	}`
	raRemReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/MeasureReport/ra-mr-pat-w37-1/$ra-remediate", strings.NewReader(raRemBody))
	raRemReq.Header.Set("Content-Type", "application/fhir+json")
	raRemRec := httptest.NewRecorder()
	pgH.ServeHTTP(raRemRec, raRemReq)
	if raRemRec.Code != http.StatusOK ||
		!strings.Contains(raRemRec.Body.String(), `"confirmedCondition"`) ||
		!strings.Contains(raRemRec.Body.String(), `"E11.22"`) {
		t.Fatalf("POST /MeasureReport/ra-mr-pat-w37-1/$ra-remediate expected confirmedCondition and ICD-10 E11.22, got %d: %s", raRemRec.Code, raRemRec.Body.String())
	}
}

func TestEICRPDexAndODHWave38(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave38-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	patBody := `{
		"resourceType": "Patient",
		"id": "pat-w38-1",
		"active": true,
		"gender": "female",
		"birthDate": "1978-08-22",
		"name": [{"family": "Ramazzini", "given": ["Bernardino"]}]
	}`
	putReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Patient/pat-w38-1", strings.NewReader(patBody))
	putReq.Header.Set("Content-Type", "application/fhir+json")
	putRec := httptest.NewRecorder()
	pgH.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK && putRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Patient/pat-w38-1 expected 200/201, got %d: %s", putRec.Code, putRec.Body.String())
	}

	// 1. HL7 Public Health eCR v2.1.1: GET /Composition/$eicr-document & POST /Communication/$rr-process
	eicrReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Composition/$eicr-document?patient=Patient/pat-w38-1", nil)
	eicrRec := httptest.NewRecorder()
	pgH.ServeHTTP(eicrRec, eicrReq)
	if eicrRec.Code != http.StatusOK ||
		!strings.Contains(eicrRec.Body.String(), "eicr-document-bundle") ||
		!strings.Contains(eicrRec.Body.String(), `"55751-2"`) {
		t.Fatalf("GET /Composition/$eicr-document expected eicr-document-bundle and LOINC 55751-2, got %d: %s", eicrRec.Code, eicrRec.Body.String())
	}

	rrBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w38-1"},
			{"name": "conditionCode", "valueCode": "840539006"}
		]
	}`
	rrReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Communication/$rr-process", strings.NewReader(rrBody))
	rrReq.Header.Set("Content-Type", "application/fhir+json")
	rrRec := httptest.NewRecorder()
	pgH.ServeHTTP(rrRec, rrReq)
	if rrRec.Code != http.StatusOK ||
		!strings.Contains(rrRec.Body.String(), "rr-communication") ||
		!strings.Contains(rrRec.Body.String(), `"88085-6"`) ||
		!strings.Contains(rrRec.Body.String(), `"reportable-condition-confirmed"`) {
		t.Fatalf("POST /Communication/$rr-process expected rr-communication (88085-6) and reportable-condition-confirmed, got %d: %s", rrRec.Code, rrRec.Body.String())
	}

	// 2. HL7 Da Vinci PDex v2.0.0 & USDF v2.0.1: POST /Patient/pat-w38-1/$pdex-WriteData & GET /MedicationKnowledge/$formulary-alternatives
	pdexBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "sourcePayer", "valueString": "Organization/payer-acme-1"}
		]
	}`
	pdexReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w38-1/$pdex-WriteData", strings.NewReader(pdexBody))
	pdexReq.Header.Set("Content-Type", "application/fhir+json")
	pdexRec := httptest.NewRecorder()
	pgH.ServeHTTP(pdexRec, pdexReq)
	if pdexRec.Code != http.StatusOK ||
		!strings.Contains(pdexRec.Body.String(), "pdex-provenance") ||
		!strings.Contains(pdexRec.Body.String(), `"Transmitter"`) {
		t.Fatalf("POST /Patient/pat-w38-1/$pdex-WriteData expected pdex-provenance with Transmitter agent, got %d: %s", pdexRec.Code, pdexRec.Body.String())
	}

	altReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/MedicationKnowledge/$formulary-alternatives?code=860975", nil)
	altRec := httptest.NewRecorder()
	pgH.ServeHTTP(altRec, altReq)
	if altRec.Code != http.StatusOK ||
		!strings.Contains(altRec.Body.String(), "usdf-FormularyDrug") ||
		!strings.Contains(altRec.Body.String(), `"860975"`) {
		t.Fatalf("GET /MedicationKnowledge/$formulary-alternatives expected usdf-FormularyDrug with RxNorm 860975, got %d: %s", altRec.Code, altRec.Body.String())
	}

	// 3. HL7 ODH v1.3.0: POST /Patient/pat-w38-1/$record-occupation & GET /Patient/pat-w38-1/$odh-summary
	occBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "occupation", "valueString": "Flight Nurse (SOC 29-1141)"}
		]
	}`
	occReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w38-1/$record-occupation", strings.NewReader(occBody))
	occReq.Header.Set("Content-Type", "application/fhir+json")
	occRec := httptest.NewRecorder()
	pgH.ServeHTTP(occRec, occReq)
	if occRec.Code != http.StatusOK ||
		!strings.Contains(occRec.Body.String(), "odh-PastOrPresentJob") ||
		!strings.Contains(occRec.Body.String(), `"11341-5"`) ||
		!strings.Contains(occRec.Body.String(), `"74165-2"`) ||
		!strings.Contains(occRec.Body.String(), `"87511-2"`) {
		t.Fatalf("POST /Patient/pat-w38-1/$record-occupation expected ODH LOINC 11341-5, 74165-2, and 87511-2, got %d: %s", occRec.Code, occRec.Body.String())
	}

	odhSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w38-1/$odh-summary", nil)
	odhSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(odhSumRec, odhSumReq)
	if odhSumRec.Code != http.StatusOK ||
		!strings.Contains(odhSumRec.Body.String(), "odh-PastOrPresentJob") ||
		!strings.Contains(odhSumRec.Body.String(), "odh-CombatZonePeriod") {
		t.Fatalf("GET /Patient/pat-w38-1/$odh-summary expected odh-PastOrPresentJob and odh-CombatZonePeriod, got %d: %s", odhSumRec.Code, odhSumRec.Body.String())
	}
}

func TestCCRRVBPRAndPACIOCSWave39(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave39-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	patBody := `{
		"resourceType": "Patient",
		"id": "pat-w39-1",
		"active": true,
		"gender": "female",
		"birthDate": "1955-03-19",
		"name": [{"family": "Folstein", "given": ["Marshal"]}]
	}`
	putReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Patient/pat-w39-1", strings.NewReader(patBody))
	putReq.Header.Set("Content-Type", "application/fhir+json")
	putRec := httptest.NewRecorder()
	pgH.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK && putRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Patient/pat-w39-1 expected 200/201, got %d: %s", putRec.Code, putRec.Body.String())
	}

	// 1. HL7 CCRR v1.0.0 & MedMorph KAR v1.0.0: GET /Patient/pat-w39-1/$cancer-registry-report & GET /PlanDefinition/$medmorph-kar
	ccrrReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w39-1/$cancer-registry-report", nil)
	ccrrRec := httptest.NewRecorder()
	pgH.ServeHTTP(ccrrRec, ccrrReq)
	if ccrrRec.Code != http.StatusOK ||
		!strings.Contains(ccrrRec.Body.String(), "ccrr-content-bundle") ||
		!strings.Contains(ccrrRec.Body.String(), `"72134-0"`) {
		t.Fatalf("GET /Patient/pat-w39-1/$cancer-registry-report expected ccrr-content-bundle and LOINC 72134-0, got %d: %s", ccrrRec.Code, ccrrRec.Body.String())
	}

	karReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/PlanDefinition/$medmorph-kar", nil)
	karRec := httptest.NewRecorder()
	pgH.ServeHTTP(karRec, karReq)
	if karRec.Code != http.StatusOK ||
		!strings.Contains(karRec.Body.String(), "us-ph-specification-bundle") ||
		!strings.Contains(karRec.Body.String(), "us-ph-plandefinition") {
		t.Fatalf("GET /PlanDefinition/$medmorph-kar expected us-ph-specification-bundle and us-ph-plandefinition, got %d: %s", karRec.Code, karRec.Body.String())
	}

	// 2. HL7 Da Vinci VBPR v1.0.0: GET /MeasureReport/$vbpr-performance & POST /MeasureReport/vbp-mr-2026-q1/$vbpr-attest
	vbprReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/MeasureReport/$vbpr-performance", nil)
	vbprRec := httptest.NewRecorder()
	pgH.ServeHTTP(vbprRec, vbprReq)
	if vbprRec.Code != http.StatusOK ||
		!strings.Contains(vbprRec.Body.String(), "vbp-measurereport") ||
		!strings.Contains(vbprRec.Body.String(), `"pay-for-performance"`) {
		t.Fatalf("GET /MeasureReport/$vbpr-performance expected vbp-measurereport with pay-for-performance, got %d: %s", vbprRec.Code, vbprRec.Body.String())
	}

	attReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/MeasureReport/vbp-mr-2026-q1/$vbpr-attest", nil)
	attRec := httptest.NewRecorder()
	pgH.ServeHTTP(attRec, attReq)
	if attRec.Code != http.StatusOK ||
		!strings.Contains(attRec.Body.String(), `"attested"`) ||
		!strings.Contains(attRec.Body.String(), `"provenance"`) {
		t.Fatalf("POST /MeasureReport/vbp-mr-2026-q1/$vbpr-attest expected attested status and provenance, got %d: %s", attRec.Code, attRec.Body.String())
	}

	// 3. HL7 PACIO Cognitive Status v1.0.0: POST /Patient/pat-w39-1/$pacio-cognitive-assess & GET /Patient/pat-w39-1/$pacio-cognitive-summary
	csBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "bimsScore", "valueInteger": 14}
		]
	}`
	csReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w39-1/$pacio-cognitive-assess", strings.NewReader(csBody))
	csReq.Header.Set("Content-Type", "application/fhir+json")
	csRec := httptest.NewRecorder()
	pgH.ServeHTTP(csRec, csReq)
	if csRec.Code != http.StatusOK ||
		!strings.Contains(csRec.Body.String(), `"cognitively-intact"`) ||
		!strings.Contains(csRec.Body.String(), `"52491-8"`) {
		t.Fatalf("POST /Patient/pat-w39-1/$pacio-cognitive-assess expected cognitively-intact and BIMS LOINC 52491-8, got %d: %s", csRec.Code, csRec.Body.String())
	}

	csSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w39-1/$pacio-cognitive-summary", nil)
	csSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(csSumRec, csSumReq)
	if csSumRec.Code != http.StatusOK ||
		!strings.Contains(csSumRec.Body.String(), "pacio-cs-Observation") ||
		!strings.Contains(csSumRec.Body.String(), "pacio-cs-QuestionnaireResponse") {
		t.Fatalf("GET /Patient/pat-w39-1/$pacio-cognitive-summary expected pacio-cs-Observation and pacio-cs-QuestionnaireResponse, got %d: %s", csSumRec.Code, csSumRec.Body.String())
	}
}

func TestCarinRTPBCFASTIdentityAndPACIORTWave40(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave40-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	patBody := `{
		"resourceType": "Patient",
		"id": "pat-w40-1",
		"active": true,
		"gender": "female",
		"birthDate": "1968-11-04",
		"name": [{"family": "Banting", "given": ["Frederick"]}]
	}`
	putReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Patient/pat-w40-1", strings.NewReader(patBody))
	putReq.Header.Set("Content-Type", "application/fhir+json")
	putRec := httptest.NewRecorder()
	pgH.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK && putRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Patient/pat-w40-1 expected 200/201, got %d: %s", putRec.Code, putRec.Body.String())
	}

	// 1. HL7 CARIN RTPBC v2.0.0: POST /Claim/$rtpbc-submit & GET /ClaimResponse/$rtpbc-coverage
	rtpbcBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w40-1"},
			{"name": "medicationCode", "valueCode": "860975"},
			{"name": "copay", "valueDecimal": 12.50}
		]
	}`
	rtpbcReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Claim/$rtpbc-submit", strings.NewReader(rtpbcBody))
	rtpbcReq.Header.Set("Content-Type", "application/fhir+json")
	rtpbcRec := httptest.NewRecorder()
	pgH.ServeHTTP(rtpbcRec, rtpbcReq)
	if rtpbcRec.Code != http.StatusOK ||
		!strings.Contains(rtpbcRec.Body.String(), "rtpbc-response-claimresponse") ||
		!strings.Contains(rtpbcRec.Body.String(), `"patient-pay"`) ||
		!strings.Contains(rtpbcRec.Body.String(), `"formularyAlternative"`) {
		t.Fatalf("POST /Claim/$rtpbc-submit expected rtpbc-response-claimresponse, patient-pay, and formularyAlternative, got %d: %s", rtpbcRec.Code, rtpbcRec.Body.String())
	}

	covReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ClaimResponse/$rtpbc-coverage?patient=Patient/pat-w40-1", nil)
	covRec := httptest.NewRecorder()
	pgH.ServeHTTP(covRec, covReq)
	if covRec.Code != http.StatusOK ||
		!strings.Contains(covRec.Body.String(), "rtpbc-response-claimresponse") {
		t.Fatalf("GET /ClaimResponse/$rtpbc-coverage expected rtpbc-response-claimresponse Bundle, got %d: %s", covRec.Code, covRec.Body.String())
	}

	// 2. HL7 FAST Digital Identity v2.0.0: POST /Patient/$idi-match & POST /Person/person-w40-1/$verify-identity
	idiReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/$idi-match", nil)
	idiRec := httptest.NewRecorder()
	pgH.ServeHTTP(idiRec, idiReq)
	if idiRec.Code != http.StatusOK ||
		!strings.Contains(idiRec.Body.String(), `"score":0.99`) ||
		!strings.Contains(idiRec.Body.String(), "pat-w40-1") {
		t.Fatalf("POST /Patient/$idi-match expected score 0.99 and pat-w40-1, got %d: %s", idiRec.Code, idiRec.Body.String())
	}

	verReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Person/person-w40-1/$verify-identity", nil)
	verRec := httptest.NewRecorder()
	pgH.ServeHTTP(verRec, verReq)
	if verRec.Code != http.StatusOK ||
		!strings.Contains(verRec.Body.String(), `"IAL2-AAL2"`) ||
		!strings.Contains(verRec.Body.String(), `"level3"`) ||
		!strings.Contains(verRec.Body.String(), `"VerificationResult"`) {
		t.Fatalf("POST /Person/person-w40-1/$verify-identity expected IAL2-AAL2, level3, and VerificationResult, got %d: %s", verRec.Code, verRec.Body.String())
	}

	// 3. HL7 PACIO Re-Assessment Timepoints v1.0.0: POST /Encounter/enc-w40-1/$pacio-timepoint & GET /Encounter/enc-w40-1/$pacio-timepoints
	tpReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Encounter/enc-w40-1/$pacio-timepoint", nil)
	tpRec := httptest.NewRecorder()
	pgH.ServeHTTP(tpRec, tpReq)
	if tpRec.Code != http.StatusOK ||
		!strings.Contains(tpRec.Body.String(), "pacio-rt-reassessment-timepoint-encounter") ||
		!strings.Contains(tpRec.Body.String(), "pacio-rt-clinical-impression") {
		t.Fatalf("POST /Encounter/enc-w40-1/$pacio-timepoint expected pacio-rt-reassessment-timepoint-encounter and pacio-rt-clinical-impression, got %d: %s", tpRec.Code, tpRec.Body.String())
	}

	tpsReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Encounter/enc-w40-1/$pacio-timepoints", nil)
	tpsRec := httptest.NewRecorder()
	pgH.ServeHTTP(tpsRec, tpsReq)
	if tpsRec.Code != http.StatusOK ||
		!strings.Contains(tpsRec.Body.String(), "pacio-rt-reassessment-timepoint-encounter") ||
		!strings.Contains(tpsRec.Body.String(), "pacio-rt-clinical-impression") {
		t.Fatalf("GET /Encounter/enc-w40-1/$pacio-timepoints expected pacio-rt-reassessment-timepoint-encounter and pacio-rt-clinical-impression, got %d: %s", tpsRec.Code, tpsRec.Body.String())
	}
}

func TestVRDRCDexPollAndPACIOPFEWave41(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave41-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	patBody := `{
		"resourceType": "Patient",
		"id": "pat-w41-1",
		"active": true,
		"gender": "female",
		"birthDate": "1945-06-15",
		"name": [{"family": "Graunt", "given": ["John"]}]
	}`
	putReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Patient/pat-w41-1", strings.NewReader(patBody))
	putReq.Header.Set("Content-Type", "application/fhir+json")
	putRec := httptest.NewRecorder()
	pgH.ServeHTTP(putRec, putReq)
	if putRec.Code != http.StatusOK && putRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Patient/pat-w41-1 expected 200/201, got %d: %s", putRec.Code, putRec.Body.String())
	}

	// 1. HL7 VRDR v2.2.0: GET /Composition/$vrdr-document & POST /Bundle/$vrdr-submit
	vrdrDocReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Composition/$vrdr-document?patient=Patient/pat-w41-1", nil)
	vrdrDocRec := httptest.NewRecorder()
	pgH.ServeHTTP(vrdrDocRec, vrdrDocReq)
	if vrdrDocRec.Code != http.StatusOK ||
		!strings.Contains(vrdrDocRec.Body.String(), "vrdr-death-certificate-document") ||
		!strings.Contains(vrdrDocRec.Body.String(), `"64297-5"`) ||
		!strings.Contains(vrdrDocRec.Body.String(), `"69449-7"`) {
		t.Fatalf("GET /Composition/$vrdr-document expected vrdr-death-certificate-document, LOINC 64297-5, and 69449-7, got %d: %s", vrdrDocRec.Code, vrdrDocRec.Body.String())
	}

	vrdrSubBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w41-1"},
			{"name": "causeOfDeathCode", "valueCode": "I21.9"}
		]
	}`
	vrdrSubReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Bundle/$vrdr-submit", strings.NewReader(vrdrSubBody))
	vrdrSubReq.Header.Set("Content-Type", "application/fhir+json")
	vrdrSubRec := httptest.NewRecorder()
	pgH.ServeHTTP(vrdrSubRec, vrdrSubReq)
	if vrdrSubRec.Code != http.StatusOK ||
		!strings.Contains(vrdrSubRec.Body.String(), "vrdr-cause-of-death-coded-bundle") ||
		!strings.Contains(vrdrSubRec.Body.String(), `"http://nchs.cdc.gov/vrdr_coding"`) ||
		!strings.Contains(vrdrSubRec.Body.String(), `"I21.9"`) {
		t.Fatalf("POST /Bundle/$vrdr-submit expected vrdr-cause-of-death-coded-bundle, vrdr_coding, and I21.9, got %d: %s", vrdrSubRec.Code, vrdrSubRec.Body.String())
	}

	// 2. HL7 Da Vinci CDex v2.0.0 & HRex v1.0.0: POST /Task/$cdex-request & GET /Task/cdex-task-pat-w41-1/$cdex-poll
	cdexBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w41-1"},
			{"name": "query", "valueString": "Condition?patient=Patient/pat-w41-1"}
		]
	}`
	cdexReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Task/$cdex-request", strings.NewReader(cdexBody))
	cdexReq.Header.Set("Content-Type", "application/fhir+json")
	cdexRec := httptest.NewRecorder()
	pgH.ServeHTTP(cdexRec, cdexReq)
	if cdexRec.Code != http.StatusOK ||
		!strings.Contains(cdexRec.Body.String(), "cdex-task-data-request") ||
		!strings.Contains(cdexRec.Body.String(), `"data-request-query"`) {
		t.Fatalf("POST /Task/$cdex-request expected cdex-task-data-request and data-request-query, got %d: %s", cdexRec.Code, cdexRec.Body.String())
	}

	pollReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Task/cdex-task-pat-w41-1/$cdex-poll", nil)
	pollRec := httptest.NewRecorder()
	pgH.ServeHTTP(pollRec, pollReq)
	if pollRec.Code != http.StatusOK ||
		!strings.Contains(pollRec.Body.String(), "cdex-task-data-request") ||
		!strings.Contains(pollRec.Body.String(), "hrex-provenance") {
		t.Fatalf("GET /Task/cdex-task-pat-w41-1/$cdex-poll expected cdex-task-data-request and hrex-provenance, got %d: %s", pollRec.Code, pollRec.Body.String())
	}

	// 3. HL7 PACIO PFE v1.0.0: POST /Patient/pat-w41-1/$pacio-pfe-record & GET /Patient/pat-w41-1/$pacio-pfe-summary
	pfeBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "icfCode", "valueCode": "d450"},
			{"name": "goal", "valueString": "Walk 150 feet independently with cane"}
		]
	}`
	pfeReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w41-1/$pacio-pfe-record", strings.NewReader(pfeBody))
	pfeReq.Header.Set("Content-Type", "application/fhir+json")
	pfeRec := httptest.NewRecorder()
	pgH.ServeHTTP(pfeRec, pfeReq)
	if pfeRec.Code != http.StatusOK ||
		!strings.Contains(pfeRec.Body.String(), "pacio-pfe-observation-single") ||
		!strings.Contains(pfeRec.Body.String(), "pacio-pfe-goal") ||
		!strings.Contains(pfeRec.Body.String(), `"89392-5"`) {
		t.Fatalf("POST /Patient/pat-w41-1/$pacio-pfe-record expected pacio-pfe-observation-single, pacio-pfe-goal, and LOINC 89392-5, got %d: %s", pfeRec.Code, pfeRec.Body.String())
	}

	pfeSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w41-1/$pacio-pfe-summary", nil)
	pfeSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(pfeSumRec, pfeSumReq)
	if pfeSumRec.Code != http.StatusOK ||
		!strings.Contains(pfeSumRec.Body.String(), "pacio-pfe-observation-single") ||
		!strings.Contains(pfeSumRec.Body.String(), "pacio-pfe-goal") {
		t.Fatalf("GET /Patient/pat-w41-1/$pacio-pfe-summary expected pacio-pfe-observation-single and pacio-pfe-goal, got %d: %s", pfeSumRec.Code, pfeSumRec.Body.String())
	}
}

func TestBFDRCDexAndMCODERadiotherapyWave42(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave42-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Metadata & OpenAPI discovery
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	metaRec := httptest.NewRecorder()
	pgH.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK ||
		!strings.Contains(metaRec.Body.String(), "bfdr-document") ||
		!strings.Contains(metaRec.Body.String(), "bfdr-submit") ||
		!strings.Contains(metaRec.Body.String(), "cdex-submit-attachment") ||
		!strings.Contains(metaRec.Body.String(), "cdex-questionnaire-request") ||
		!strings.Contains(metaRec.Body.String(), "mcode-radiotherapy-record") ||
		!strings.Contains(metaRec.Body.String(), "mcode-radiotherapy-summary") {
		t.Fatalf("CapabilityStatement missing Wave 42 operations: %s", metaRec.Body.String())
	}

	oaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/openapi.json", nil)
	oaRec := httptest.NewRecorder()
	pgH.ServeHTTP(oaRec, oaReq)
	if oaRec.Code != http.StatusOK ||
		!strings.Contains(oaRec.Body.String(), "/Composition/$bfdr-document") ||
		!strings.Contains(oaRec.Body.String(), "/Bundle/$bfdr-submit") ||
		!strings.Contains(oaRec.Body.String(), "/Communication/$cdex-submit-attachment") ||
		!strings.Contains(oaRec.Body.String(), "/Task/$cdex-questionnaire-request") ||
		!strings.Contains(oaRec.Body.String(), "/Procedure/$mcode-radiotherapy-record") ||
		!strings.Contains(oaRec.Body.String(), "/Patient/{id}/$mcode-radiotherapy-summary") {
		t.Fatalf("OpenAPI missing Wave 42 paths: %s", oaRec.Body.String())
	}

	// 1. HL7 Public Health BFDR v1.1.0: GET /Composition/$bfdr-document & POST /Bundle/$bfdr-submit
	bfdrDocReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Composition/$bfdr-document?patient=Patient/pat-w42-child-1", nil)
	bfdrDocRec := httptest.NewRecorder()
	pgH.ServeHTTP(bfdrDocRec, bfdrDocReq)
	if bfdrDocRec.Code != http.StatusOK ||
		!strings.Contains(bfdrDocRec.Body.String(), "Bundle-document-live-birth-report") ||
		!strings.Contains(bfdrDocRec.Body.String(), `"68998-4"`) ||
		!strings.Contains(bfdrDocRec.Body.String(), `"8339-4"`) {
		t.Fatalf("GET /Composition/$bfdr-document expected Bundle-document-live-birth-report, LOINC 68998-4, and 8339-4, got %d: %s", bfdrDocRec.Code, bfdrDocRec.Body.String())
	}

	bfdrSubBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w42-child-1"},
			{"name": "birthWeightGrams", "valueDecimal": 3520},
			{"name": "gestationalAgeWeeks", "valueDecimal": 40}
		]
	}`
	bfdrSubReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Bundle/$bfdr-submit", strings.NewReader(bfdrSubBody))
	bfdrSubReq.Header.Set("Content-Type", "application/fhir+json")
	bfdrSubRec := httptest.NewRecorder()
	pgH.ServeHTTP(bfdrSubRec, bfdrSubReq)
	if bfdrSubRec.Code != http.StatusOK ||
		!strings.Contains(bfdrSubRec.Body.String(), "Bundle-ack-live-birth") ||
		!strings.Contains(bfdrSubRec.Body.String(), "http://nchs.cdc.gov/bfdr_acknowledgement") {
		t.Fatalf("POST /Bundle/$bfdr-submit expected Bundle-ack-live-birth and bfdr_acknowledgement, got %d: %s", bfdrSubRec.Code, bfdrSubRec.Body.String())
	}

	// 2. HL7 Da Vinci CDex v2.0.0: POST /Communication/$cdex-submit-attachment & POST /Task/$cdex-questionnaire-request
	cdexAttBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w42-1"},
			{"name": "TrackingId", "valueString": "TRACK-W42-001"}
		]
	}`
	cdexAttReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Communication/$cdex-submit-attachment", strings.NewReader(cdexAttBody))
	cdexAttReq.Header.Set("Content-Type", "application/fhir+json")
	cdexAttRec := httptest.NewRecorder()
	pgH.ServeHTTP(cdexAttRec, cdexAttReq)
	if cdexAttRec.Code != http.StatusOK ||
		!strings.Contains(cdexAttRec.Body.String(), "cdex-attachment-communication") ||
		!strings.Contains(cdexAttRec.Body.String(), `"TRACK-W42-001"`) {
		t.Fatalf("POST /Communication/$cdex-submit-attachment expected cdex-attachment-communication and TRACK-W42-001, got %d: %s", cdexAttRec.Code, cdexAttRec.Body.String())
	}

	cdexQBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w42-1"},
			{"name": "questionnaire", "valueCanonical": "http://hl7.org/fhir/us/davinci-cdex/Questionnaire/cdex-questionnaire-example1"}
		]
	}`
	cdexQReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Task/$cdex-questionnaire-request", strings.NewReader(cdexQBody))
	cdexQReq.Header.Set("Content-Type", "application/fhir+json")
	cdexQRec := httptest.NewRecorder()
	pgH.ServeHTTP(cdexQRec, cdexQReq)
	if cdexQRec.Code != http.StatusOK ||
		!strings.Contains(cdexQRec.Body.String(), "cdex-task-data-request") ||
		!strings.Contains(cdexQRec.Body.String(), `"data-request-questionnaire"`) ||
		!strings.Contains(cdexQRec.Body.String(), `"questionnaire-response"`) {
		t.Fatalf("POST /Task/$cdex-questionnaire-request expected cdex-task-data-request, data-request-questionnaire, and questionnaire-response, got %d: %s", cdexQRec.Code, cdexQRec.Body.String())
	}

	// 3. HL7 CodeX / mCODE v3.0.0 Radiotherapy: POST /Procedure/$mcode-radiotherapy-record & GET /Patient/pat-w42-1/$mcode-radiotherapy-summary
	rtBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w42-1"},
			{"name": "totalDoseCGy", "valueDecimal": 5000},
			{"name": "fractionsDelivered", "valueInteger": 25}
		]
	}`
	rtReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Procedure/$mcode-radiotherapy-record", strings.NewReader(rtBody))
	rtReq.Header.Set("Content-Type", "application/fhir+json")
	rtRec := httptest.NewRecorder()
	pgH.ServeHTTP(rtRec, rtReq)
	if rtRec.Code != http.StatusOK ||
		!strings.Contains(rtRec.Body.String(), "mcode-radiotherapy-course-summary") ||
		!strings.Contains(rtRec.Body.String(), `"1217123003"`) {
		t.Fatalf("POST /Procedure/$mcode-radiotherapy-record expected mcode-radiotherapy-course-summary and SNOMED 1217123003, got %d: %s", rtRec.Code, rtRec.Body.String())
	}

	rtSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w42-1/$mcode-radiotherapy-summary", nil)
	rtSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(rtSumRec, rtSumReq)
	if rtSumRec.Code != http.StatusOK ||
		!strings.Contains(rtSumRec.Body.String(), "mcode-radiotherapy-course-summary") ||
		!strings.Contains(rtSumRec.Body.String(), "mcode-primary-cancer-condition") {
		t.Fatalf("GET /Patient/pat-w42-1/$mcode-radiotherapy-summary expected mcode-radiotherapy-course-summary and mcode-primary-cancer-condition, got %d: %s", rtSumRec.Code, rtSumRec.Body.String())
	}
}

func TestIISCDexSignatureAndMCODEGenomicsWave43(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave43-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Metadata & OpenAPI discovery
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	metaRec := httptest.NewRecorder()
	pgH.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK ||
		!strings.Contains(metaRec.Body.String(), "iis-submit") ||
		!strings.Contains(metaRec.Body.String(), "iis-history") ||
		!strings.Contains(metaRec.Body.String(), "cdex-sign") ||
		!strings.Contains(metaRec.Body.String(), "cdex-verify-signature") ||
		!strings.Contains(metaRec.Body.String(), "mcode-genomics-report") ||
		!strings.Contains(metaRec.Body.String(), "mcode-genomics-summary") {
		t.Fatalf("CapabilityStatement missing Wave 43 operations: %s", metaRec.Body.String())
	}

	oaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/openapi.json", nil)
	oaRec := httptest.NewRecorder()
	pgH.ServeHTTP(oaRec, oaReq)
	if oaRec.Code != http.StatusOK ||
		!strings.Contains(oaRec.Body.String(), "/Immunization/$iis-submit") ||
		!strings.Contains(oaRec.Body.String(), "/Patient/{id}/$iis-history") ||
		!strings.Contains(oaRec.Body.String(), "/Bundle/$cdex-sign") ||
		!strings.Contains(oaRec.Body.String(), "/Bundle/$cdex-verify-signature") ||
		!strings.Contains(oaRec.Body.String(), "/DiagnosticReport/$mcode-genomics-report") ||
		!strings.Contains(oaRec.Body.String(), "/Patient/{id}/$mcode-genomics-summary") {
		t.Fatalf("OpenAPI missing Wave 43 paths: %s", oaRec.Body.String())
	}

	// 1. HL7 IIS / ImmDS v2.0.0: POST /Immunization/$iis-submit & GET /Patient/pat-w43-1/$iis-history
	iisBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w43-1"},
			{"name": "cvx", "valueCode": "208"}
		]
	}`
	iisReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Immunization/$iis-submit", strings.NewReader(iisBody))
	iisReq.Header.Set("Content-Type", "application/fhir+json")
	iisRec := httptest.NewRecorder()
	pgH.ServeHTTP(iisRec, iisReq)
	if iisRec.Code != http.StatusOK ||
		!strings.Contains(iisRec.Body.String(), "immds-immunizationevaluation") ||
		!strings.Contains(iisRec.Body.String(), "immds-immunizationrecommendation") {
		t.Fatalf("POST /Immunization/$iis-submit expected immds-immunizationevaluation and immds-immunizationrecommendation, got %d: %s", iisRec.Code, iisRec.Body.String())
	}

	iisHistReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w43-1/$iis-history", nil)
	iisHistRec := httptest.NewRecorder()
	pgH.ServeHTTP(iisHistRec, iisHistReq)
	if iisHistRec.Code != http.StatusOK ||
		!strings.Contains(iisHistRec.Body.String(), "immds-immunizationevaluation") ||
		!strings.Contains(iisHistRec.Body.String(), "immds-immunizationrecommendation") {
		t.Fatalf("GET /Patient/pat-w43-1/$iis-history expected immds-immunizationevaluation and immds-immunizationrecommendation, got %d: %s", iisHistRec.Code, iisHistRec.Body.String())
	}

	// 2. HL7 Da Vinci CDex v2.0.0 Digital Signatures: POST /Bundle/$cdex-sign & POST /Bundle/$cdex-verify-signature
	sigBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "bundleId", "valueString": "cdex-sig-w43-1"},
			{"name": "signer", "valueString": "Practitioner/pract-w43-1"}
		]
	}`
	sigReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Bundle/$cdex-sign", strings.NewReader(sigBody))
	sigReq.Header.Set("Content-Type", "application/fhir+json")
	sigRec := httptest.NewRecorder()
	pgH.ServeHTTP(sigRec, sigReq)
	if sigRec.Code != http.StatusOK ||
		!strings.Contains(sigRec.Body.String(), "cdex-signature-bundle") ||
		!strings.Contains(sigRec.Body.String(), `"application/jose"`) {
		t.Fatalf("POST /Bundle/$cdex-sign expected cdex-signature-bundle and application/jose, got %d: %s", sigRec.Code, sigRec.Body.String())
	}

	verReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Bundle/cdex-sig-w43-1/$cdex-verify-signature", strings.NewReader(sigRec.Body.String()))
	verReq.Header.Set("Content-Type", "application/fhir+json")
	verRec := httptest.NewRecorder()
	pgH.ServeHTTP(verRec, verReq)
	if verRec.Code != http.StatusOK ||
		!strings.Contains(verRec.Body.String(), `"valueBoolean":true`) ||
		!strings.Contains(verRec.Body.String(), `"1.2.840.10065.1.12.1.1"`) {
		t.Fatalf("POST /Bundle/cdex-sig-w43-1/$cdex-verify-signature expected verified=true and ASTM signature code, got %d: %s", verRec.Code, verRec.Body.String())
	}

	// 3. HL7 CodeX / mCODE v3.0.0 Cancer Genomics: POST /DiagnosticReport/$mcode-genomics-report & GET /Patient/pat-w43-1/$mcode-genomics-summary
	genBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w43-1"},
			{"name": "gene", "valueString": "BRCA1"}
		]
	}`
	genReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/DiagnosticReport/$mcode-genomics-report", strings.NewReader(genBody))
	genReq.Header.Set("Content-Type", "application/fhir+json")
	genRec := httptest.NewRecorder()
	pgH.ServeHTTP(genRec, genReq)
	if genRec.Code != http.StatusOK ||
		!strings.Contains(genRec.Body.String(), "mcode-cancer-genomics-report") ||
		!strings.Contains(genRec.Body.String(), `"81247-9"`) {
		t.Fatalf("POST /DiagnosticReport/$mcode-genomics-report expected mcode-cancer-genomics-report and LOINC 81247-9, got %d: %s", genRec.Code, genRec.Body.String())
	}

	genSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w43-1/$mcode-genomics-summary", nil)
	genSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(genSumRec, genSumReq)
	if genSumRec.Code != http.StatusOK ||
		!strings.Contains(genSumRec.Body.String(), "mcode-cancer-genomics-report") ||
		!strings.Contains(genSumRec.Body.String(), "mcode-genomic-variant") ||
		!strings.Contains(genSumRec.Body.String(), "mcode-tumor-marker") {
		t.Fatalf("GET /Patient/pat-w43-1/$mcode-genomics-summary expected mcode-cancer-genomics-report, mcode-genomic-variant, and mcode-tumor-marker, got %d: %s", genSumRec.Code, genSumRec.Body.String())
	}
}

func TestNBSPCTAEOBAndVulcanICSRWave44(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave44-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Metadata & OpenAPI discovery
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	metaRec := httptest.NewRecorder()
	pgH.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK ||
		!strings.Contains(metaRec.Body.String(), "nbs-submit") ||
		!strings.Contains(metaRec.Body.String(), "nbs-summary") ||
		!strings.Contains(metaRec.Body.String(), "pct-aeob-summary") ||
		!strings.Contains(metaRec.Body.String(), "pct-gfe-coordination") ||
		!strings.Contains(metaRec.Body.String(), "vulcan-icsr-report") ||
		!strings.Contains(metaRec.Body.String(), "vulcan-soa-timeline") {
		t.Fatalf("CapabilityStatement missing Wave 44 operations: %s", metaRec.Body.String())
	}

	oaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/openapi.json", nil)
	oaRec := httptest.NewRecorder()
	pgH.ServeHTTP(oaRec, oaReq)
	if oaRec.Code != http.StatusOK ||
		!strings.Contains(oaRec.Body.String(), "/DiagnosticReport/$nbs-submit") ||
		!strings.Contains(oaRec.Body.String(), "/Patient/{id}/$nbs-summary") ||
		!strings.Contains(oaRec.Body.String(), "/ExplanationOfBenefit/$pct-aeob-summary") ||
		!strings.Contains(oaRec.Body.String(), "/Task/$pct-gfe-coordination") ||
		!strings.Contains(oaRec.Body.String(), "/AdverseEvent/$vulcan-icsr-report") ||
		!strings.Contains(oaRec.Body.String(), "/ResearchSubject/{id}/$vulcan-soa-timeline") {
		t.Fatalf("OpenAPI missing Wave 44 paths: %s", oaRec.Body.String())
	}

	// 1. HL7 Public Health NBS / EHDI v1.0.0: POST /DiagnosticReport/$nbs-submit & GET /Patient/pat-w44-1/$nbs-summary
	nbsBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w44-1"},
			{"name": "result", "valueString": "Pass bilateral OAE hearing screen and normal dried blood spot panel"}
		]
	}`
	nbsReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/DiagnosticReport/$nbs-submit", strings.NewReader(nbsBody))
	nbsReq.Header.Set("Content-Type", "application/fhir+json")
	nbsRec := httptest.NewRecorder()
	pgH.ServeHTTP(nbsRec, nbsReq)
	if nbsRec.Code != http.StatusOK ||
		!strings.Contains(nbsRec.Body.String(), `"54089-8"`) ||
		!strings.Contains(nbsRec.Body.String(), `"440500007"`) {
		t.Fatalf("POST /DiagnosticReport/$nbs-submit expected LOINC 54089-8 and SNOMED 440500007, got %d: %s", nbsRec.Code, nbsRec.Body.String())
	}

	nbsSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w44-1/$nbs-summary", nil)
	nbsSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(nbsSumRec, nbsSumReq)
	if nbsSumRec.Code != http.StatusOK ||
		!strings.Contains(nbsSumRec.Body.String(), `"54089-8"`) ||
		!strings.Contains(nbsSumRec.Body.String(), `"440500007"`) {
		t.Fatalf("GET /Patient/pat-w44-1/$nbs-summary expected LOINC 54089-8 and SNOMED 440500007, got %d: %s", nbsSumRec.Code, nbsSumRec.Body.String())
	}

	// 2. HL7 Da Vinci PCT v2.0.0: GET /ExplanationOfBenefit/$pct-aeob-summary & POST /Task/$pct-gfe-coordination
	aeobReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ExplanationOfBenefit/$pct-aeob-summary?patient=Patient/pat-w44-1", nil)
	aeobRec := httptest.NewRecorder()
	pgH.ServeHTTP(aeobRec, aeobReq)
	if aeobRec.Code != http.StatusOK ||
		!strings.Contains(aeobRec.Body.String(), "davinci-pct-aeob-packet") ||
		!strings.Contains(aeobRec.Body.String(), "davinci-pct-aeob") {
		t.Fatalf("GET /ExplanationOfBenefit/$pct-aeob-summary expected davinci-pct-aeob-packet and davinci-pct-aeob, got %d: %s", aeobRec.Code, aeobRec.Body.String())
	}

	gfeCoordBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w44-1"}
		]
	}`
	gfeCoordReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Task/$pct-gfe-coordination", strings.NewReader(gfeCoordBody))
	gfeCoordReq.Header.Set("Content-Type", "application/fhir+json")
	gfeCoordRec := httptest.NewRecorder()
	pgH.ServeHTTP(gfeCoordRec, gfeCoordReq)
	if gfeCoordRec.Code != http.StatusOK ||
		!strings.Contains(gfeCoordRec.Body.String(), "davinci-pct-gfe-coordination-task") ||
		!strings.Contains(gfeCoordRec.Body.String(), `"gfe-coordination-task"`) {
		t.Fatalf("POST /Task/$pct-gfe-coordination expected davinci-pct-gfe-coordination-task and gfe-coordination-task, got %d: %s", gfeCoordRec.Code, gfeCoordRec.Body.String())
	}

	// 3. HL7 Vulcan ICSR & SOA: POST /AdverseEvent/$vulcan-icsr-report & GET /ResearchSubject/subj-w44-1/$vulcan-soa-timeline
	icsrBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w44-1"},
			{"name": "study", "valueString": "ResearchStudy/study-w44-1"}
		]
	}`
	icsrReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/AdverseEvent/$vulcan-icsr-report", strings.NewReader(icsrBody))
	icsrReq.Header.Set("Content-Type", "application/fhir+json")
	icsrRec := httptest.NewRecorder()
	pgH.ServeHTTP(icsrRec, icsrReq)
	if icsrRec.Code != http.StatusOK ||
		!strings.Contains(icsrRec.Body.String(), "icsr-bundle") ||
		!strings.Contains(icsrRec.Body.String(), "vulcan-adverse-event-clinical-research") ||
		!strings.Contains(icsrRec.Body.String(), `"85893-6"`) {
		t.Fatalf("POST /AdverseEvent/$vulcan-icsr-report expected icsr-bundle, vulcan-adverse-event-clinical-research, and LOINC 85893-6, got %d: %s", icsrRec.Code, icsrRec.Body.String())
	}

	soaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ResearchSubject/subj-w44-1/$vulcan-soa-timeline?patient=Patient/pat-w44-1", nil)
	soaRec := httptest.NewRecorder()
	pgH.ServeHTTP(soaRec, soaReq)
	if soaRec.Code != http.StatusOK ||
		!strings.Contains(soaRec.Body.String(), "vulcan-soa-study-visit-plan") ||
		!strings.Contains(soaRec.Body.String(), "vulcan-soa-encounter") {
		t.Fatalf("GET /ResearchSubject/subj-w44-1/$vulcan-soa-timeline expected vulcan-soa-study-visit-plan and vulcan-soa-encounter, got %d: %s", soaRec.Code, soaRec.Body.String())
	}
}
