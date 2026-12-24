package server_test

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	authv1 "github.com/flint-fhir/flint/gen/go/flint/auth/v1"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store/postgres"
)

func TestECRGravitySDOHAndVulcanESourceWave45(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("migrations failed: %v", err)
	}

	tenant := "wave45-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Capabilities check for Wave 45 operations
	capReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	capRec := httptest.NewRecorder()
	pgH.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusOK ||
		!strings.Contains(capRec.Body.String(), `"ecr-submit"`) ||
		!strings.Contains(capRec.Body.String(), `"ecr-summary"`) ||
		!strings.Contains(capRec.Body.String(), `"sdoh-assess"`) ||
		!strings.Contains(capRec.Body.String(), `"sdoh-fulfill"`) ||
		!strings.Contains(capRec.Body.String(), `"vulcan-esource-extract"`) ||
		!strings.Contains(capRec.Body.String(), `"vulcan-summary"`) {
		t.Fatalf("CapabilityStatement missing Wave 45 ops: %s", capRec.Body.String())
	}

	// 2. HL7 Public Health eCR v2.1.2: POST /Bundle/$ecr-submit & GET /Patient/pat-w45-1/$ecr-summary
	ecrBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w45-1"}
		]
	}`
	ecrReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Bundle/$ecr-submit", strings.NewReader(ecrBody))
	ecrReq.Header.Set("Content-Type", "application/fhir+json")
	ecrRec := httptest.NewRecorder()
	pgH.ServeHTTP(ecrRec, ecrReq)
	if ecrRec.Code != http.StatusOK ||
		!strings.Contains(ecrRec.Body.String(), `"55751-2"`) ||
		!strings.Contains(ecrRec.Body.String(), `"88085-6"`) ||
		!strings.Contains(ecrRec.Body.String(), "rr-communication") {
		t.Fatalf("POST /Bundle/$ecr-submit expected LOINC 55751-2, 88085-6, and rr-communication, got %d: %s", ecrRec.Code, ecrRec.Body.String())
	}

	ecrSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w45-1/$ecr-summary", nil)
	ecrSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(ecrSumRec, ecrSumReq)
	if ecrSumRec.Code != http.StatusOK ||
		!strings.Contains(ecrSumRec.Body.String(), `"55751-2"`) ||
		!strings.Contains(ecrSumRec.Body.String(), `"88085-6"`) {
		t.Fatalf("GET /Patient/pat-w45-1/$ecr-summary expected LOINC 55751-2 and 88085-6, got %d: %s", ecrSumRec.Code, ecrSumRec.Body.String())
	}

	// 3. HL7 Gravity Project SDOH v2.2.0: POST /QuestionnaireResponse/$sdoh-assess & POST /Task/$sdoh-fulfill
	sdohAssessBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w45-1"}
		]
	}`
	sdohAssessReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/QuestionnaireResponse/$sdoh-assess", strings.NewReader(sdohAssessBody))
	sdohAssessReq.Header.Set("Content-Type", "application/fhir+json")
	sdohAssessRec := httptest.NewRecorder()
	pgH.ServeHTTP(sdohAssessRec, sdohAssessReq)
	if sdohAssessRec.Code != http.StatusOK ||
		!strings.Contains(sdohAssessRec.Body.String(), "SDOHCC-ObservationScreeningResponse") ||
		!strings.Contains(sdohAssessRec.Body.String(), "SDOHCC-Condition") ||
		!strings.Contains(sdohAssessRec.Body.String(), "SDOHCC-Goal") {
		t.Fatalf("POST /QuestionnaireResponse/$sdoh-assess expected SDOHCC-ObservationScreeningResponse, SDOHCC-Condition, and SDOHCC-Goal, got %d: %s", sdohAssessRec.Code, sdohAssessRec.Body.String())
	}

	sdohFulfillReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Task/$sdoh-fulfill", strings.NewReader(sdohAssessBody))
	sdohFulfillReq.Header.Set("Content-Type", "application/fhir+json")
	sdohFulfillRec := httptest.NewRecorder()
	pgH.ServeHTTP(sdohFulfillRec, sdohFulfillReq)
	if sdohFulfillRec.Code != http.StatusOK ||
		!strings.Contains(sdohFulfillRec.Body.String(), "SDOHCC-TaskForReferralManagement") ||
		!strings.Contains(sdohFulfillRec.Body.String(), "SDOHCC-Procedure") {
		t.Fatalf("POST /Task/$sdoh-fulfill expected SDOHCC-TaskForReferralManagement and SDOHCC-Procedure, got %d: %s", sdohFulfillRec.Code, sdohFulfillRec.Body.String())
	}

	// 4. HL7 Vulcan eSource & RWD: POST /ResearchSubject/$vulcan-esource-extract & GET /ResearchStudy/vulcan-study-1/$vulcan-summary
	esrcReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/ResearchSubject/subj-w45-1/$vulcan-esource-extract", strings.NewReader(sdohAssessBody))
	esrcReq.Header.Set("Content-Type", "application/fhir+json")
	esrcRec := httptest.NewRecorder()
	pgH.ServeHTTP(esrcRec, esrcReq)
	if esrcRec.Code != http.StatusOK ||
		!strings.Contains(esrcRec.Body.String(), "vulcan-esource-crf-response") ||
		!strings.Contains(esrcRec.Body.String(), `"Provenance"`) {
		t.Fatalf("POST /ResearchSubject/subj-w45-1/$vulcan-esource-extract expected vulcan-esource-crf-response and Provenance, got %d: %s", esrcRec.Code, esrcRec.Body.String())
	}

	vSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ResearchStudy/vulcan-study-1/$vulcan-summary", nil)
	vSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(vSumRec, vSumReq)
	if vSumRec.Code != http.StatusOK ||
		!strings.Contains(vSumRec.Body.String(), "vulcan-study-1") ||
		!strings.Contains(vSumRec.Body.String(), "vulcan-esource-crf-response") {
		t.Fatalf("GET /ResearchStudy/vulcan-study-1/$vulcan-summary expected vulcan-study-1 and vulcan-esource-crf-response, got %d: %s", vSumRec.Code, vSumRec.Body.String())
	}
}

func TestELRCCRRCARINAndPACIOTOCWave46(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("migrations failed: %v", err)
	}

	tenant := "wave46-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. CapabilityStatement & OpenAPI check for Wave 46 operations
	capReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	capRec := httptest.NewRecorder()
	pgH.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusOK ||
		!strings.Contains(capRec.Body.String(), `"elr-summary"`) ||
		!strings.Contains(capRec.Body.String(), `"cancer-registry-submit"`) ||
		!strings.Contains(capRec.Body.String(), `"carin-bb-claims"`) ||
		!strings.Contains(capRec.Body.String(), `"rtpbc-summary"`) ||
		!strings.Contains(capRec.Body.String(), `"pacio-toc-bundle"`) ||
		!strings.Contains(capRec.Body.String(), `"adi-verify"`) {
		t.Fatalf("CapabilityStatement missing Wave 46 ops: %s", capRec.Body.String())
	}

	// 2. HL7 Public Health ELR & CCRR: GET /Patient/pat-w46-1/$elr-summary & POST /Bundle/$cancer-registry-submit
	elrReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w46-1/$elr-summary", nil)
	elrRec := httptest.NewRecorder()
	pgH.ServeHTTP(elrRec, elrReq)
	if elrRec.Code != http.StatusOK ||
		!strings.Contains(elrRec.Body.String(), `"94500-6"`) ||
		!strings.Contains(elrRec.Body.String(), "us-ph-reportable-lab-bundle") {
		t.Fatalf("GET /Patient/pat-w46-1/$elr-summary expected LOINC 94500-6 and us-ph-reportable-lab-bundle, got %d: %s", elrRec.Code, elrRec.Body.String())
	}

	ccrrBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w46-1"}
		]
	}`
	ccrrReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Bundle/$cancer-registry-submit", strings.NewReader(ccrrBody))
	ccrrReq.Header.Set("Content-Type", "application/fhir+json")
	ccrrRec := httptest.NewRecorder()
	pgH.ServeHTTP(ccrrRec, ccrrReq)
	if ccrrRec.Code != http.StatusOK ||
		!strings.Contains(ccrrRec.Body.String(), `"72134-0"`) ||
		!strings.Contains(ccrrRec.Body.String(), "ccrr-content-bundle") ||
		!strings.Contains(ccrrRec.Body.String(), "mcode-primary-cancer-condition") {
		t.Fatalf("POST /Bundle/$cancer-registry-submit expected LOINC 72134-0, ccrr-content-bundle, and mcode-primary-cancer-condition, got %d: %s", ccrrRec.Code, ccrrRec.Body.String())
	}

	// 3. HL7 CARIN Blue Button Oral/Vision Claims & RTPBC Summary
	c4bbReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ExplanationOfBenefit/$carin-bb-claims?patient=Patient/pat-w46-1", nil)
	c4bbRec := httptest.NewRecorder()
	pgH.ServeHTTP(c4bbRec, c4bbReq)
	if c4bbRec.Code != http.StatusOK ||
		!strings.Contains(c4bbRec.Body.String(), "C4BB-ExplanationOfBenefit-Oral") ||
		!strings.Contains(c4bbRec.Body.String(), "C4BB-ExplanationOfBenefit-Vision") {
		t.Fatalf("GET /ExplanationOfBenefit/$carin-bb-claims expected Oral and Vision EOB profiles, got %d: %s", c4bbRec.Code, c4bbRec.Body.String())
	}

	rtpbcReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w46-1/$rtpbc-summary", nil)
	rtpbcRec := httptest.NewRecorder()
	pgH.ServeHTTP(rtpbcRec, rtpbcReq)
	if rtpbcRec.Code != http.StatusOK ||
		!strings.Contains(rtpbcRec.Body.String(), "rtpbc-claim-response") ||
		!strings.Contains(rtpbcRec.Body.String(), "rtpbc-claim") {
		t.Fatalf("GET /Patient/pat-w46-1/$rtpbc-summary expected rtpbc-claim-response and rtpbc-claim, got %d: %s", rtpbcRec.Code, rtpbcRec.Body.String())
	}

	// 4. HL7 PACIO TOC Bundle & ADI Verify
	tocReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Composition/$pacio-toc-bundle", strings.NewReader(ccrrBody))
	tocReq.Header.Set("Content-Type", "application/fhir+json")
	tocRec := httptest.NewRecorder()
	pgH.ServeHTTP(tocRec, tocReq)
	if tocRec.Code != http.StatusOK ||
		!strings.Contains(tocRec.Body.String(), "pacio-toc-bundle") ||
		!strings.Contains(tocRec.Body.String(), `"18842-5"`) {
		t.Fatalf("POST /Composition/$pacio-toc-bundle expected pacio-toc-bundle and LOINC 18842-5, got %d: %s", tocRec.Code, tocRec.Body.String())
	}

	adiReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Consent/$adi-verify", strings.NewReader(ccrrBody))
	adiReq.Header.Set("Content-Type", "application/fhir+json")
	adiRec := httptest.NewRecorder()
	pgH.ServeHTTP(adiRec, adiReq)
	if adiRec.Code != http.StatusOK ||
		!strings.Contains(adiRec.Body.String(), "PADI-ParticipantConsent") ||
		!strings.Contains(adiRec.Body.String(), `"42348-3"`) {
		t.Fatalf("POST /Consent/$adi-verify expected PADI-ParticipantConsent and LOINC 42348-3, got %d: %s", adiRec.Code, adiRec.Body.String())
	}
}

func TestNHSNAURCodeXMCODEAndFASTNDHWave47(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("migrations failed: %v", err)
	}

	tenant := "wave47-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. CapabilityStatement check for Wave 47 operations
	capReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	capRec := httptest.NewRecorder()
	pgH.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusOK ||
		!strings.Contains(capRec.Body.String(), `"nhsn-aur-submit"`) ||
		!strings.Contains(capRec.Body.String(), `"nhsn-hai-summary"`) ||
		!strings.Contains(capRec.Body.String(), `"mcode-trial-match"`) ||
		!strings.Contains(capRec.Body.String(), `"mcode-disease-status"`) ||
		!strings.Contains(capRec.Body.String(), `"fast-network-query"`) ||
		!strings.Contains(capRec.Body.String(), `"fast-attest"`) {
		t.Fatalf("CapabilityStatement missing Wave 47 ops: %s", capRec.Body.String())
	}

	// 2. CDC NHSN HAI / AUR: POST /MeasureReport/$nhsn-aur-submit & GET /Patient/pat-w47-1/$nhsn-hai-summary
	aurBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w47-1"}
		]
	}`
	aurReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/MeasureReport/$nhsn-aur-submit", strings.NewReader(aurBody))
	aurReq.Header.Set("Content-Type", "application/fhir+json")
	aurRec := httptest.NewRecorder()
	pgH.ServeHTTP(aurRec, aurReq)
	if aurRec.Code != http.StatusOK ||
		!strings.Contains(aurRec.Body.String(), "nhsn-aur-measure-report") ||
		!strings.Contains(aurRec.Body.String(), "ach-daily-medicationadministration") ||
		!strings.Contains(aurRec.Body.String(), `"1807512"`) {
		t.Fatalf("POST /MeasureReport/$nhsn-aur-submit expected nhsn-aur-measure-report, ach-daily-medicationadministration, and RxNorm 1807512, got %d: %s", aurRec.Code, aurRec.Body.String())
	}

	haiReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w47-1/$nhsn-hai-summary", nil)
	haiRec := httptest.NewRecorder()
	pgH.ServeHTTP(haiRec, haiReq)
	if haiRec.Code != http.StatusOK ||
		!strings.Contains(haiRec.Body.String(), "nhsn-aur-measure-report") ||
		!strings.Contains(haiRec.Body.String(), "ach-daily-encounter") ||
		!strings.Contains(haiRec.Body.String(), "ach-daily-medicationadministration") {
		t.Fatalf("GET /Patient/pat-w47-1/$nhsn-hai-summary expected nhsn-aur-measure-report, ach-daily-encounter, and ach-daily-medicationadministration, got %d: %s", haiRec.Code, haiRec.Body.String())
	}

	// 3. HL7 CodeX / mCODE Oncology: POST /Patient/$mcode-trial-match & POST /Observation/$mcode-disease-status
	trialReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w47-1/$mcode-trial-match", strings.NewReader(aurBody))
	trialReq.Header.Set("Content-Type", "application/fhir+json")
	trialRec := httptest.NewRecorder()
	pgH.ServeHTTP(trialRec, trialReq)
	if trialRec.Code != http.StatusOK ||
		!strings.Contains(trialRec.Body.String(), "codex-clinical-trial-match-bundle") ||
		!strings.Contains(trialRec.Body.String(), "clinical-trial-research-study") {
		t.Fatalf("POST /Patient/pat-w47-1/$mcode-trial-match expected codex-clinical-trial-match-bundle and clinical-trial-research-study, got %d: %s", trialRec.Code, trialRec.Body.String())
	}

	dsReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Observation/$mcode-disease-status", strings.NewReader(aurBody))
	dsReq.Header.Set("Content-Type", "application/fhir+json")
	dsRec := httptest.NewRecorder()
	pgH.ServeHTTP(dsRec, dsReq)
	if dsRec.Code != http.StatusOK ||
		!strings.Contains(dsRec.Body.String(), "mcode-cancer-disease-status") ||
		!strings.Contains(dsRec.Body.String(), `"97509-4"`) ||
		!strings.Contains(dsRec.Body.String(), `"268910001"`) {
		t.Fatalf("POST /Observation/$mcode-disease-status expected mcode-cancer-disease-status, LOINC 97509-4, and SNOMED 268910001, got %d: %s", dsRec.Code, dsRec.Body.String())
	}

	// 4. ONC FAST NDH & Da Vinci Plan-Net: GET /OrganizationAffiliation/$fast-network-query & POST /HealthcareService/$fast-attest
	netReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/OrganizationAffiliation/$fast-network-query", nil)
	netRec := httptest.NewRecorder()
	pgH.ServeHTTP(netRec, netReq)
	if netRec.Code != http.StatusOK ||
		!strings.Contains(netRec.Body.String(), "ndh-OrganizationAffiliation") ||
		!strings.Contains(netRec.Body.String(), "plannet-Network") ||
		!strings.Contains(netRec.Body.String(), "ndh-Endpoint") {
		t.Fatalf("GET /OrganizationAffiliation/$fast-network-query expected ndh-OrganizationAffiliation, plannet-Network, and ndh-Endpoint, got %d: %s", netRec.Code, netRec.Body.String())
	}

	attestReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/HealthcareService/$fast-attest", strings.NewReader(aurBody))
	attestReq.Header.Set("Content-Type", "application/fhir+json")
	attestRec := httptest.NewRecorder()
	pgH.ServeHTTP(attestRec, attestReq)
	if attestRec.Code != http.StatusOK ||
		!strings.Contains(attestRec.Body.String(), "ndh-HealthcareService") ||
		!strings.Contains(attestRec.Body.String(), "ndh-Verification") {
		t.Fatalf("POST /HealthcareService/$fast-attest expected ndh-HealthcareService and ndh-Verification, got %d: %s", attestRec.Code, attestRec.Body.String())
	}
}

func TestWave48_IGOperationMethodEnforcementInstanceRoutingAndPersistence(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("migrations failed: %v", err)
	}

	tenant := "wave48-hardening"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Table-driven 405 Method Not Allowed enforcement across POST-only IG operations
	postOnlyOps := []string{
		"/DiagnosticReport/$nbs-submit",
		"/DiagnosticReport/dr-custom-1/$nbs-submit",
		"/Task/$pct-gfe-coordination",
		"/Task/task-custom-1/$pct-gfe-coordination",
		"/AdverseEvent/$vulcan-icsr-report",
		"/AdverseEvent/ae-custom-1/$vulcan-icsr-report",
		"/Bundle/$ecr-submit",
		"/Bundle/bnd-custom-1/$ecr-submit",
		"/QuestionnaireResponse/$sdoh-assess",
		"/QuestionnaireResponse/qr-custom-1/$sdoh-assess",
		"/Task/$sdoh-fulfill",
		"/Task/task-custom-2/$sdoh-fulfill",
		"/ResearchSubject/$vulcan-esource-extract",
		"/ResearchSubject/subj-custom-1/$vulcan-esource-extract",
		"/Bundle/$cancer-registry-submit",
		"/Bundle/bnd-custom-2/$cancer-registry-submit",
		"/Composition/$pacio-toc-bundle",
		"/Composition/comp-custom-1/$pacio-toc-bundle",
		"/Consent/$adi-verify",
		"/Consent/cons-custom-1/$adi-verify",
		"/MeasureReport/$nhsn-aur-submit",
		"/MeasureReport/mr-custom-1/$nhsn-aur-submit",
		"/Patient/$mcode-trial-match",
		"/Patient/pat-custom-1/$mcode-trial-match",
		"/Observation/$mcode-disease-status",
		"/Observation/obs-custom-1/$mcode-disease-status",
		"/HealthcareService/$fast-attest",
		"/HealthcareService/hs-custom-1/$fast-attest",
	}
	for _, opPath := range postOnlyOps {
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+opPath, nil)
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s expected 405 Method Not Allowed, got %d: %s", opPath, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"OperationOutcome"`) || !strings.Contains(rec.Body.String(), `"not-supported"`) {
			t.Fatalf("GET %s expected OperationOutcome with code not-supported, got: %s", opPath, rec.Body.String())
		}
	}

	// 2. Instance-level routing (/Resource/{id}/$op) + PostgreSQL round-trip persistence verification
	type persistenceCase struct {
		name           string
		method         string
		invokePath     string
		body           string
		verifyReadPath string
		expectedSubstr string
	}
	cases := []persistenceCase{
		{
			name:           "NBS Submit persists DiagnosticReport/nbs-dr-inst-99",
			method:         http.MethodPost,
			invokePath:     "/DiagnosticReport/nbs-dr-inst-99/$nbs-submit",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/DiagnosticReport/nbs-dr-inst-99",
			expectedSubstr: `"54089-8"`,
		},
		{
			name:           "Da Vinci PCT GFE Coordination persists Task/pct-coord-inst-99",
			method:         http.MethodPost,
			invokePath:     "/Task/pct-coord-inst-99/$pct-gfe-coordination",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/Task/pct-coord-inst-99",
			expectedSubstr: "davinci-pct-gfe-coordination-task",
		},
		{
			name:           "Vulcan ICSR Report persists AdverseEvent/ae-inst-99",
			method:         http.MethodPost,
			invokePath:     "/AdverseEvent/ae-inst-99/$vulcan-icsr-report",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/AdverseEvent/ae-inst-99",
			expectedSubstr: "vulcan-adverse-event-clinical-research",
		},
		{
			name:           "Gravity SDOH Assess persists Observation/sdoh-screen-obs-pat-w48-1",
			method:         http.MethodPost,
			invokePath:     "/QuestionnaireResponse/qr-inst-99/$sdoh-assess",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/Observation/sdoh-screen-obs-pat-w48-1",
			expectedSubstr: "SDOHCC-ObservationScreeningResponse",
		},
		{
			name:           "Gravity SDOH Fulfill persists Task/sdoh-task-inst-99 and Procedure/sdoh-proc-pat-w48-1",
			method:         http.MethodPost,
			invokePath:     "/Task/sdoh-task-inst-99/$sdoh-fulfill",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/Procedure/sdoh-proc-pat-w48-1",
			expectedSubstr: "SDOHCC-Procedure",
		},
		{
			name:           "Vulcan eSource Extract persists QuestionnaireResponse/vulcan-esource-crf-subj-inst-99",
			method:         http.MethodPost,
			invokePath:     "/ResearchSubject/subj-inst-99/$vulcan-esource-extract",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/QuestionnaireResponse/vulcan-esource-crf-subj-inst-99",
			expectedSubstr: "vulcan-esource-crf-response",
		},
		{
			name:           "PACIO TOC Bundle persists Composition/pacio-toc-comp-inst-99",
			method:         http.MethodPost,
			invokePath:     "/Composition/pacio-toc-comp-inst-99/$pacio-toc-bundle",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/Composition/pacio-toc-comp-inst-99",
			expectedSubstr: `"18842-5"`,
		},
		{
			name:           "PACIO ADI Verify persists Consent/adi-consent-inst-99 and Provenance/adi-prov-adi-consent-inst-99",
			method:         http.MethodPost,
			invokePath:     "/Consent/adi-consent-inst-99/$adi-verify",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/Consent/adi-consent-inst-99",
			expectedSubstr: "PADI-ParticipantConsent",
		},
		{
			name:           "CDC NHSN AUR Submit persists MeasureReport/nhsn-aur-mr-inst-99 and MedicationAdministration/nhsn-aur-ma-nhsn-aur-mr-inst-99",
			method:         http.MethodPost,
			invokePath:     "/MeasureReport/nhsn-aur-mr-inst-99/$nhsn-aur-submit",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/MeasureReport/nhsn-aur-mr-inst-99",
			expectedSubstr: "nhsn-aur-measure-report",
		},
		{
			name:           "HL7 mCODE Disease Status persists Observation/mcode-ds-inst-99",
			method:         http.MethodPost,
			invokePath:     "/Observation/mcode-ds-inst-99/$mcode-disease-status",
			body:           `{"resourceType":"Parameters","parameter":[{"name":"patient","valueString":"Patient/pat-w48-1"}]}`,
			verifyReadPath: "/Observation/mcode-ds-inst-99",
			expectedSubstr: `"97509-4"`,
		},
		{
			name:           "ONC FAST Attest persists HealthcareService/ndh-hs-inst-99 and VerificationResult/ndh-vr-ndh-hs-inst-99",
			method:         http.MethodPost,
			invokePath:     "/HealthcareService/ndh-hs-inst-99/$fast-attest",
			body:           `{}`,
			verifyReadPath: "/VerificationResult/ndh-vr-ndh-hs-inst-99",
			expectedSubstr: "ndh-Verification",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, "/fhir/r4/"+tenant+tc.invokePath, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/fhir+json")
			rec := httptest.NewRecorder()
			pgH.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("invoke %s %s failed with %d: %s", tc.method, tc.invokePath, rec.Code, rec.Body.String())
			}

			// Verify persisted resource via standard FHIR point read GET /fhir/r4/{tenant}/{Type}/{id}
			readReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+tc.verifyReadPath, nil)
			readRec := httptest.NewRecorder()
			pgH.ServeHTTP(readRec, readReq)
			if readRec.Code != http.StatusOK {
				t.Fatalf("point read GET %s after %s expected 200 OK, got %d: %s", tc.verifyReadPath, tc.invokePath, readRec.Code, readRec.Body.String())
			}
			if !strings.Contains(readRec.Body.String(), tc.expectedSubstr) {
				t.Fatalf("point read GET %s missing %s in body: %s", tc.verifyReadPath, tc.expectedSubstr, readRec.Body.String())
			}
		})
	}
}

func TestWave48_IGOperationSMARTCompartmentAndScopeIsolation(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("migrations failed: %v", err)
	}

	tenant := "wave48-smart-rbac"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)

	mockAuth, err := auth.NewMockTokenValidator("https://auth.example.com", "flint-api")
	if err != nil {
		t.Fatalf("new mock validator: %v", err)
	}
	pgSrv.SetTokenValidator(mockAuth)

	// Token 1: Patient-scoped token for pat-alice with patient/Patient.rs
	aliceToken := "token-pat-alice"
	mockAuth.RegisterStatic(aliceToken, &authv1.SecurityContext{
		Subject:   "Patient/pat-alice",
		TenantId:  tenant,
		PatientId: "pat-alice",
		Scopes:    auth.ParseScopes("patient/Patient.rs"),
	})

	// Token 2: Empty-scope token
	emptyScopeToken := "token-no-scopes"
	mockAuth.RegisterStatic(emptyScopeToken, &authv1.SecurityContext{
		Subject:  "user-no-scopes",
		TenantId: tenant,
		Scopes:   nil,
	})

	// Token 3: Non-Patient scope token (only Practitioner read)
	pracOnlyToken := "token-prac-only"
	mockAuth.RegisterStatic(pracOnlyToken, &authv1.SecurityContext{
		Subject:  "prac-user",
		TenantId: tenant,
		Scopes:   auth.ParseScopes("user/Practitioner.rs"),
	})

	pgH := pgSrv.Handler()

	patientOpsGET := []string{
		"/Patient/pat-alice/$nbs-summary",
		"/Patient/pat-alice/$ecr-summary",
		"/Patient/pat-alice/$elr-summary",
		"/Patient/pat-alice/$rtpbc-summary",
		"/Patient/pat-alice/$nhsn-hai-summary",
	}

	// 1. Unauthenticated requests must return 401 Unauthorized
	for _, p := range patientOpsGET {
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+p, nil)
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET %s expected 401, got %d: %s", p, rec.Code, rec.Body.String())
		}
	}

	// 2. Patient-scoped token for pat-alice succeeds on pat-alice's own summary operations (200 OK)
	for _, p := range patientOpsGET {
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+p, nil)
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("aliceToken GET %s expected 200 OK, got %d: %s", p, rec.Code, rec.Body.String())
		}
	}

	// 3. Cross-patient compartment access: aliceToken attempting to access pat-bob's operations MUST return 403 Forbidden
	crossPatientOps := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/Patient/pat-bob/$nbs-summary"},
		{http.MethodGet, "/Patient/pat-bob/$ecr-summary"},
		{http.MethodGet, "/Patient/pat-bob/$elr-summary"},
		{http.MethodGet, "/Patient/pat-bob/$rtpbc-summary"},
		{http.MethodGet, "/Patient/pat-bob/$nhsn-hai-summary"},
		{http.MethodPost, "/Patient/pat-bob/$mcode-trial-match"},
	}
	for _, cp := range crossPatientOps {
		req := httptest.NewRequest(cp.method, "/fhir/r4/"+tenant+cp.path, strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+aliceToken)
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("cross-patient %s %s with aliceToken expected 403 Forbidden, got %d: %s", cp.method, cp.path, rec.Code, rec.Body.String())
		}
	}

	// 4. Token without Patient scope (user/Practitioner.rs) or with 0 scopes MUST return 403 Forbidden on Patient/{id}/$op
	for _, tok := range []string{emptyScopeToken, pracOnlyToken} {
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-alice/$nhsn-hai-summary", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("GET /Patient/pat-alice/$nhsn-hai-summary with token %s expected 403 Forbidden, got %d: %s", tok, rec.Code, rec.Body.String())
		}
	}
}

func TestDaVinciRANHSNDQMAndSDOHReferralWave49(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("migrations failed: %v", err)
	}

	tenant := "wave49-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. CapabilityStatement advertisement for Wave 49 operations
	capReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	capRec := httptest.NewRecorder()
	pgH.ServeHTTP(capRec, capReq)
	if capRec.Code != http.StatusOK ||
		!strings.Contains(capRec.Body.String(), `"ra-evaluate-risk"`) ||
		!strings.Contains(capRec.Body.String(), `"ra-coding-gap-report"`) ||
		!strings.Contains(capRec.Body.String(), `"cdex-submit-attachment"`) ||
		!strings.Contains(capRec.Body.String(), `"nhsn-dqm-evaluate"`) ||
		!strings.Contains(capRec.Body.String(), `"nhsn-ach-summary"`) ||
		!strings.Contains(capRec.Body.String(), `"sdoh-referral"`) {
		t.Fatalf("CapabilityStatement missing Wave 49 ops: %s", capRec.Body.String())
	}

	// 2. 405 Method Not Allowed enforcement on GET for POST-only Wave 49 operations
	postOnlyPaths := []string{
		"/MeasureReport/$ra-evaluate-risk",
		"/MeasureReport/ra-mr-inst-49/$ra-evaluate-risk",
		"/Task/$cdex-submit-attachment",
		"/Task/cdex-task-inst-49/$cdex-submit-attachment",
		"/Measure/$nhsn-dqm-evaluate",
		"/Measure/nhsn-measure-inst-49/$nhsn-dqm-evaluate",
		"/ServiceRequest/$sdoh-referral",
		"/ServiceRequest/sdoh-sr-inst-49/$sdoh-referral",
	}
	for _, opPath := range postOnlyPaths {
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+opPath, nil)
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s expected 405 Method Not Allowed, got %d: %s", opPath, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), `"OperationOutcome"`) || !strings.Contains(rec.Body.String(), `"not-supported"`) {
			t.Fatalf("GET %s expected OperationOutcome with not-supported, got: %s", opPath, rec.Body.String())
		}
	}

	// 3. HL7 Da Vinci Risk Adjustment (RA v2.0.0) & CDex Task Attachments:
	//    POST /MeasureReport/ra-mr-inst-49/$ra-evaluate-risk + GET /Patient/pat-w49-1/$ra-coding-gap-report + POST /Task/cdex-task-inst-49/$cdex-submit-attachment
	raBody := `{"patient":"Patient/pat-w49-1","codingGapType":"suspected","hccCode":"37","conditionCode":"E11.22","riskScore":1.425}`
	raEvalReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/MeasureReport/ra-mr-inst-49/$ra-evaluate-risk", strings.NewReader(raBody))
	raEvalReq.Header.Set("Content-Type", "application/fhir+json")
	raEvalRec := httptest.NewRecorder()
	pgH.ServeHTTP(raEvalRec, raEvalReq)
	if raEvalRec.Code != http.StatusOK ||
		!strings.Contains(raEvalRec.Body.String(), "ra-measurereport") ||
		!strings.Contains(raEvalRec.Body.String(), `"ra-mr-inst-49"`) ||
		!strings.Contains(raEvalRec.Body.String(), `"suspected"`) {
		t.Fatalf("POST /MeasureReport/ra-mr-inst-49/$ra-evaluate-risk failed (%d): %s", raEvalRec.Code, raEvalRec.Body.String())
	}

	// Verify PostgreSQL round-trip persistence via standard point reads
	for _, check := range []struct {
		path   string
		substr string
	}{
		{"/MeasureReport/ra-mr-inst-49", "ra-measurereport"},
		{"/Condition/ra-cond-pat-w49-1", `"E11.22"`},
		{"/DetectedIssue/ra-issue-pat-w49-1", "ra-detectedissue"},
	} {
		rReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+check.path, nil)
		rRec := httptest.NewRecorder()
		pgH.ServeHTTP(rRec, rReq)
		if rRec.Code != http.StatusOK || !strings.Contains(rRec.Body.String(), check.substr) {
			t.Fatalf("point read GET %s expected 200 OK with %s, got %d: %s", check.path, check.substr, rRec.Code, rRec.Body.String())
		}
	}

	raGapReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w49-1/$ra-coding-gap-report", nil)
	raGapRec := httptest.NewRecorder()
	pgH.ServeHTTP(raGapRec, raGapReq)
	if raGapRec.Code != http.StatusOK ||
		!strings.Contains(raGapRec.Body.String(), "ra-condition-gap-bundle") ||
		!strings.Contains(raGapRec.Body.String(), "ra-detectedissue") ||
		!strings.Contains(raGapRec.Body.String(), `"E11.22"`) {
		t.Fatalf("GET /Patient/pat-w49-1/$ra-coding-gap-report failed (%d): %s", raGapRec.Code, raGapRec.Body.String())
	}

	cdexAttReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Task/cdex-task-inst-49/$cdex-submit-attachment", strings.NewReader(`{"patient":"Patient/pat-w49-1"}`))
	cdexAttReq.Header.Set("Content-Type", "application/fhir+json")
	cdexAttRec := httptest.NewRecorder()
	pgH.ServeHTTP(cdexAttRec, cdexAttReq)
	if cdexAttRec.Code != http.StatusOK ||
		!strings.Contains(cdexAttRec.Body.String(), "cdex-task-attachment-request") ||
		!strings.Contains(cdexAttRec.Body.String(), `"attachments-received"`) ||
		!strings.Contains(cdexAttRec.Body.String(), `"DocumentReference/cdex-att-doc-cdex-task-inst-49"`) {
		t.Fatalf("POST /Task/cdex-task-inst-49/$cdex-submit-attachment failed (%d): %s", cdexAttRec.Code, cdexAttRec.Body.String())
	}

	for _, check := range []struct {
		path   string
		substr string
	}{
		{"/Task/cdex-task-inst-49", "cdex-task-attachment-request"},
		{"/DocumentReference/cdex-att-doc-cdex-task-inst-49", `"11506-3"`},
	} {
		rReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+check.path, nil)
		rRec := httptest.NewRecorder()
		pgH.ServeHTTP(rRec, rReq)
		if rRec.Code != http.StatusOK || !strings.Contains(rRec.Body.String(), check.substr) {
			t.Fatalf("point read GET %s expected 200 OK with %s, got %d: %s", check.path, check.substr, rRec.Code, rRec.Body.String())
		}
	}

	// 4. CDC NHSN Digital Quality Measures (NHSN dQM v1.0.0 ACH Monthly Surveillance):
	//    POST /Measure/nhsn-measure-inst-49/$nhsn-dqm-evaluate + GET /Patient/pat-w49-1/$nhsn-ach-summary
	dqmEvalReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Measure/nhsn-measure-inst-49/$nhsn-dqm-evaluate", strings.NewReader(`{"patient":"Patient/pat-w49-1"}`))
	dqmEvalReq.Header.Set("Content-Type", "application/fhir+json")
	dqmEvalRec := httptest.NewRecorder()
	pgH.ServeHTTP(dqmEvalRec, dqmEvalReq)
	if dqmEvalRec.Code != http.StatusOK ||
		!strings.Contains(dqmEvalRec.Body.String(), "ach-monthly-measurereport-deid") ||
		!strings.Contains(dqmEvalRec.Body.String(), `"subject-list"`) {
		t.Fatalf("POST /Measure/nhsn-measure-inst-49/$nhsn-dqm-evaluate failed (%d): %s", dqmEvalRec.Code, dqmEvalRec.Body.String())
	}

	for _, check := range []struct {
		path   string
		substr string
	}{
		{"/Measure/nhsn-measure-inst-49", "nhsn-dqm-measure"},
		{"/MeasureReport/nhsn-dqm-mr-pat-w49-1", "ach-monthly-measurereport-deid"},
		{"/Observation/nhsn-hypo-pat-w49-1", `"14749-6"`},
		{"/Observation/nhsn-cdi-pat-w49-1", `"34713-8"`},
	} {
		rReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+check.path, nil)
		rRec := httptest.NewRecorder()
		pgH.ServeHTTP(rRec, rReq)
		if rRec.Code != http.StatusOK || !strings.Contains(rRec.Body.String(), check.substr) {
			t.Fatalf("point read GET %s expected 200 OK with %s, got %d: %s", check.path, check.substr, rRec.Code, rRec.Body.String())
		}
	}

	achSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w49-1/$nhsn-ach-summary", nil)
	achSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(achSumRec, achSumReq)
	if achSumRec.Code != http.StatusOK ||
		!strings.Contains(achSumRec.Body.String(), "ach-daily-initial-population-bundle") ||
		!strings.Contains(achSumRec.Body.String(), `"14749-6"`) ||
		!strings.Contains(achSumRec.Body.String(), `"34713-8"`) {
		t.Fatalf("GET /Patient/pat-w49-1/$nhsn-ach-summary failed (%d): %s", achSumRec.Code, achSumRec.Body.String())
	}

	// 5. HL7 Gravity Project SDOH Closed-Loop Referral & SDOHCC-Consent:
	//    POST /ServiceRequest/sdoh-sr-inst-49/$sdoh-referral + GET /Patient/pat-w49-1/$sdoh-summary
	sdohRefReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/ServiceRequest/sdoh-sr-inst-49/$sdoh-referral", strings.NewReader(`{"patient":"Patient/pat-w49-1"}`))
	sdohRefReq.Header.Set("Content-Type", "application/fhir+json")
	sdohRefRec := httptest.NewRecorder()
	pgH.ServeHTTP(sdohRefRec, sdohRefReq)
	if sdohRefRec.Code != http.StatusOK ||
		!strings.Contains(sdohRefRec.Body.String(), `"sdoh-sr-inst-49"`) ||
		!strings.Contains(sdohRefRec.Body.String(), "SDOHCC-Consent") {
		t.Fatalf("POST /ServiceRequest/sdoh-sr-inst-49/$sdoh-referral failed (%d): %s", sdohRefRec.Code, sdohRefRec.Body.String())
	}

	for _, check := range []struct {
		path   string
		substr string
	}{
		{"/ServiceRequest/sdoh-sr-inst-49", "SDOHCC-ServiceRequest"},
		{"/Consent/sdoh-consent-pat-w49-1", "SDOHCC-Consent"},
	} {
		rReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+check.path, nil)
		rRec := httptest.NewRecorder()
		pgH.ServeHTTP(rRec, rReq)
		if rRec.Code != http.StatusOK || !strings.Contains(rRec.Body.String(), check.substr) {
			t.Fatalf("point read GET %s expected 200 OK with %s, got %d: %s", check.path, check.substr, rRec.Code, rRec.Body.String())
		}
	}

	sdohSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w49-1/$sdoh-summary", nil)
	sdohSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(sdohSumRec, sdohSumReq)
	if sdohSumRec.Code != http.StatusOK ||
		!strings.Contains(sdohSumRec.Body.String(), "SDOHCC-Bundle") ||
		!strings.Contains(sdohSumRec.Body.String(), "SDOHCC-Consent") {
		t.Fatalf("GET /Patient/pat-w49-1/$sdoh-summary expected SDOHCC-Bundle and SDOHCC-Consent, got %d: %s", sdohSumRec.Code, sdohSumRec.Body.String())
	}

	// 6. SMART v2 Patient Compartment Isolation on Wave 49 Patient operations
	mockAuth, err := auth.NewMockTokenValidator("https://auth.example.com", "flint-api")
	if err != nil {
		t.Fatalf("new mock validator: %v", err)
	}
	pgSrv.SetTokenValidator(mockAuth)
	w49Token := "token-pat-w49-1"
	mockAuth.RegisterStatic(w49Token, &authv1.SecurityContext{
		Subject:   "Patient/pat-w49-1",
		TenantId:  tenant,
		PatientId: "pat-w49-1",
		Scopes:    auth.ParseScopes("patient/Patient.rs"),
	})

	for _, op := range []string{"/$ra-coding-gap-report", "/$nhsn-ach-summary"} {
		// Unauthenticated -> 401
		unauthReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w49-1"+op, nil)
		unauthRec := httptest.NewRecorder()
		pgH.ServeHTTP(unauthRec, unauthReq)
		if unauthRec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET /Patient/pat-w49-1%s expected 401, got %d", op, unauthRec.Code)
		}

		// Own patient -> 200 OK
		ownReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w49-1"+op, nil)
		ownReq.Header.Set("Authorization", "Bearer "+w49Token)
		ownRec := httptest.NewRecorder()
		pgH.ServeHTTP(ownRec, ownReq)
		if ownRec.Code != http.StatusOK {
			t.Fatalf("own patient GET /Patient/pat-w49-1%s expected 200 OK, got %d: %s", op, ownRec.Code, ownRec.Body.String())
		}

		// Cross-patient -> 403 Forbidden
		crossReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-other-999"+op, nil)
		crossReq.Header.Set("Authorization", "Bearer "+w49Token)
		crossRec := httptest.NewRecorder()
		pgH.ServeHTTP(crossRec, crossReq)
		if crossRec.Code != http.StatusForbidden {
			t.Fatalf("cross-patient GET /Patient/pat-other-999%s expected 403 Forbidden, got %d: %s", op, crossRec.Code, crossRec.Body.String())
		}
	}
}

func TestDaVinciBurdenReductionCodeXCTMAndFASTNDHWave50(t *testing.T) {
	tenant := "wave50-tenant"
	pgSrv := server.New(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Verify CapabilityStatement advertises Wave 50 operations
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	metaRec := httptest.NewRecorder()
	pgH.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK {
		t.Fatalf("GET /metadata status = %d, want 200", metaRec.Code)
	}
	metaBody := metaRec.Body.String()
	for _, opName := range []string{
		`"dtr-questionnaire-package"`,
		`"pas-inquire"`,
		`"burden-reduction-summary"`,
		`"mcode-trial-summary"`,
		`"ndh-verify"`,
		`"ndh-directory-summary"`,
	} {
		if !strings.Contains(metaBody, opName) {
			t.Fatalf("CapabilityStatement missing Wave 50 operation %s", opName)
		}
	}

	// 2. Verify 405 Method Not Allowed on GET for POST-only Wave 50 operations
	for _, path := range []string{
		"/fhir/r4/" + tenant + "/Questionnaire/$dtr-questionnaire-package",
		"/fhir/r4/" + tenant + "/Questionnaire/dtr-q-w50-1/$dtr-questionnaire-package",
		"/fhir/r4/" + tenant + "/Claim/$pas-inquire",
		"/fhir/r4/" + tenant + "/Claim/pas-claim-w50-1/$pas-inquire",
		"/fhir/r4/" + tenant + "/Patient/$mcode-trial-match",
		"/fhir/r4/" + tenant + "/Patient/pat-w50-1/$mcode-trial-match",
		"/fhir/r4/" + tenant + "/VerificationResult/$ndh-verify",
		"/fhir/r4/" + tenant + "/VerificationResult/ndh-vr-w50-1/$ndh-verify",
	} {
		getReq := httptest.NewRequest(http.MethodGet, path, nil)
		getRec := httptest.NewRecorder()
		pgH.ServeHTTP(getRec, getReq)
		if getRec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("GET %s status = %d, want 405 Method Not Allowed: %s", path, getRec.Code, getRec.Body.String())
		}
		if !strings.Contains(getRec.Body.String(), `"not-supported"`) {
			t.Fatalf("GET %s expected OperationOutcome code not-supported, got: %s", path, getRec.Body.String())
		}
	}

	// 3. Da Vinci Burden Reduction Suite ($dtr-questionnaire-package, $pas-inquire, $burden-reduction-summary)
	dtrReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Questionnaire/dtr-q-w50-1/$dtr-questionnaire-package",
		strings.NewReader(`{"patient":"Patient/pat-w50-1"}`))
	dtrReq.Header.Set("Content-Type", "application/fhir+json")
	dtrRec := httptest.NewRecorder()
	pgH.ServeHTTP(dtrRec, dtrReq)
	if dtrRec.Code != http.StatusOK {
		t.Fatalf("POST /Questionnaire/dtr-q-w50-1/$dtr-questionnaire-package status = %d: %s", dtrRec.Code, dtrRec.Body.String())
	}
	if !strings.Contains(dtrRec.Body.String(), "dtr-qpackage-bundle") || !strings.Contains(dtrRec.Body.String(), "dtr-std-questionnaire") {
		t.Fatalf("POST $dtr-questionnaire-package missing DTR profiles: %s", dtrRec.Body.String())
	}

	pasReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Claim/pas-claim-w50-1/$pas-inquire",
		strings.NewReader(`{"patient":"Patient/pat-w50-1"}`))
	pasReq.Header.Set("Content-Type", "application/fhir+json")
	pasRec := httptest.NewRecorder()
	pgH.ServeHTTP(pasRec, pasReq)
	if pasRec.Code != http.StatusOK {
		t.Fatalf("POST /Claim/pas-claim-w50-1/$pas-inquire status = %d: %s", pasRec.Code, pasRec.Body.String())
	}
	if !strings.Contains(pasRec.Body.String(), "profile-pas-inquiry-response-bundle") || !strings.Contains(pasRec.Body.String(), "Certified in total") {
		t.Fatalf("POST $pas-inquire missing PAS inquiry response profile or X12 A1 disposition: %s", pasRec.Body.String())
	}

	brSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w50-1/$burden-reduction-summary", nil)
	brSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(brSumRec, brSumReq)
	if brSumRec.Code != http.StatusOK || !strings.Contains(brSumRec.Body.String(), "burden-reduction-summary-bundle") || !strings.Contains(brSumRec.Body.String(), "ext-coverage-information") {
		t.Fatalf("GET /Patient/pat-w50-1/$burden-reduction-summary status = %d: %s", brSumRec.Code, brSumRec.Body.String())
	}

	// 4. HL7 CodeX / mCODE Oncology Clinical Trial Matching ($mcode-trial-match & $mcode-trial-summary)
	ctmMatchReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w50-1/$mcode-trial-match", nil)
	ctmMatchRec := httptest.NewRecorder()
	pgH.ServeHTTP(ctmMatchRec, ctmMatchReq)
	if ctmMatchRec.Code != http.StatusOK || !strings.Contains(ctmMatchRec.Body.String(), "codex-clinical-trial-match-bundle") {
		t.Fatalf("POST /Patient/pat-w50-1/$mcode-trial-match status = %d: %s", ctmMatchRec.Code, ctmMatchRec.Body.String())
	}

	ctmSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w50-1/$mcode-trial-summary", nil)
	ctmSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(ctmSumRec, ctmSumReq)
	if ctmSumRec.Code != http.StatusOK || !strings.Contains(ctmSumRec.Body.String(), "mcode-primary-cancer-condition") || !strings.Contains(ctmSumRec.Body.String(), "89247-1") {
		t.Fatalf("GET /Patient/pat-w50-1/$mcode-trial-summary status = %d: %s", ctmSumRec.Code, ctmSumRec.Body.String())
	}

	// 5. HL7 FAST National Healthcare Directory Primary Source Verification ($ndh-verify & $ndh-directory-summary)
	ndhVerReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/VerificationResult/ndh-vr-w50-1/$ndh-verify",
		strings.NewReader(`{"organization":"Organization/ndh-org-w50-1"}`))
	ndhVerReq.Header.Set("Content-Type", "application/fhir+json")
	ndhVerRec := httptest.NewRecorder()
	pgH.ServeHTTP(ndhVerRec, ndhVerReq)
	if ndhVerRec.Code != http.StatusOK || !strings.Contains(ndhVerRec.Body.String(), `"status":"attested"`) || !strings.Contains(ndhVerRec.Body.String(), "ndh-Verification") {
		t.Fatalf("POST /VerificationResult/ndh-vr-w50-1/$ndh-verify status = %d: %s", ndhVerRec.Code, ndhVerRec.Body.String())
	}

	ndhSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Organization/ndh-org-w50-1/$ndh-directory-summary", nil)
	ndhSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(ndhSumRec, ndhSumReq)
	if ndhSumRec.Code != http.StatusOK || !strings.Contains(ndhSumRec.Body.String(), "ndh-ExchangeBundle") {
		t.Fatalf("GET /Organization/ndh-org-w50-1/$ndh-directory-summary status = %d: %s", ndhSumRec.Code, ndhSumRec.Body.String())
	}

	// 6. SMART v2 Patient Compartment Isolation on Wave 50 operations
	mockAuth, err := auth.NewMockTokenValidator("https://auth.example.com", "flint-api")
	if err != nil {
		t.Fatalf("new mock validator: %v", err)
	}
	pgSrv.SetTokenValidator(mockAuth)
	w50Token := "token-pat-w50-1"
	mockAuth.RegisterStatic(w50Token, &authv1.SecurityContext{
		Subject:   "Patient/pat-w50-1",
		TenantId:  tenant,
		PatientId: "pat-w50-1",
		Scopes:    auth.ParseScopes("patient/Patient.rs patient/VerificationResult.cruds"),
	})

	for _, op := range []string{"/$burden-reduction-summary", "/$mcode-trial-summary"} {
		unauthReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w50-1"+op, nil)
		unauthRec := httptest.NewRecorder()
		pgH.ServeHTTP(unauthRec, unauthReq)
		if unauthRec.Code != http.StatusUnauthorized {
			t.Fatalf("unauthenticated GET /Patient/pat-w50-1%s expected 401, got %d", op, unauthRec.Code)
		}

		ownReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w50-1"+op, nil)
		ownReq.Header.Set("Authorization", "Bearer "+w50Token)
		ownRec := httptest.NewRecorder()
		pgH.ServeHTTP(ownRec, ownReq)
		if ownRec.Code != http.StatusOK {
			t.Fatalf("own patient GET /Patient/pat-w50-1%s expected 200 OK, got %d: %s", op, ownRec.Code, ownRec.Body.String())
		}

		crossReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-other-999"+op, nil)
		crossReq.Header.Set("Authorization", "Bearer "+w50Token)
		crossRec := httptest.NewRecorder()
		pgH.ServeHTTP(crossRec, crossReq)
		if crossRec.Code != http.StatusForbidden {
			t.Fatalf("cross-patient GET /Patient/pat-other-999%s expected 403 Forbidden, got %d: %s", op, crossRec.Code, crossRec.Body.String())
		}
	}

	// Patient-scoped token cannot invoke administrative $ndh-verify -> 403 Forbidden
	ndhForbReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/VerificationResult/ndh-vr-w50-1/$ndh-verify", nil)
	ndhForbReq.Header.Set("Authorization", "Bearer "+w50Token)
	ndhForbRec := httptest.NewRecorder()
	pgH.ServeHTTP(ndhForbRec, ndhForbReq)
	if ndhForbRec.Code != http.StatusForbidden {
		t.Fatalf("patient-scoped POST $ndh-verify expected 403 Forbidden, got %d: %s", ndhForbRec.Code, ndhForbRec.Body.String())
	}

	// 7. PostgreSQL point-read round-trip persistence verification when Postgres is available
	t.Run("PostgresPointReadRoundTrip", func(t *testing.T) {
		db := openTestPostgres(t)
		defer db.Close()
		ctx := t.Context()
		if err := postgres.RunMigrations(ctx, db); err != nil {
			t.Fatalf("migrations failed: %v", err)
		}
		cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
		cleanup()
		defer cleanup()

		dbStore := postgres.New(db)
		dbSrv := server.New(dbStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
		server.RegisterDefaultResourceTypes(dbSrv)
		dbH := dbSrv.Handler()

		for _, opReq := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/fhir/r4/" + tenant + "/Questionnaire/dtr-q-w50-1/$dtr-questionnaire-package", `{"patient":"Patient/pat-w50-1"}`},
			{http.MethodPost, "/fhir/r4/" + tenant + "/Claim/pas-claim-w50-1/$pas-inquire", `{"patient":"Patient/pat-w50-1"}`},
			{http.MethodGet, "/fhir/r4/" + tenant + "/Patient/pat-w50-1/$burden-reduction-summary", ""},
			{http.MethodPost, "/fhir/r4/" + tenant + "/Patient/pat-w50-1/$mcode-trial-match", ""},
			{http.MethodPost, "/fhir/r4/" + tenant + "/VerificationResult/ndh-vr-w50-1/$ndh-verify", `{"organization":"Organization/ndh-org-w50-1"}`},
			{http.MethodGet, "/fhir/r4/" + tenant + "/Organization/ndh-org-w50-1/$ndh-directory-summary", ""},
		} {
			req := httptest.NewRequest(opReq.method, opReq.path, strings.NewReader(opReq.body))
			req.Header.Set("Content-Type", "application/fhir+json")
			rec := httptest.NewRecorder()
			dbH.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s status = %d: %s", opReq.method, opReq.path, rec.Code, rec.Body.String())
			}
		}

		for _, resPath := range []string{
			"/fhir/r4/" + tenant + "/Questionnaire/dtr-q-w50-1",
			"/fhir/r4/" + tenant + "/Library/dtr-lib-pat-w50-1",
			"/fhir/r4/" + tenant + "/QuestionnaireResponse/dtr-qr-pat-w50-1",
			"/fhir/r4/" + tenant + "/Claim/pas-claim-w50-1",
			"/fhir/r4/" + tenant + "/ClaimResponse/pas-inq-resp-pas-claim-w50-1",
			"/fhir/r4/" + tenant + "/ServiceRequest/crd-sr-pat-w50-1",
			"/fhir/r4/" + tenant + "/Condition/mcode-primary-cancer-pat-w50-1",
			"/fhir/r4/" + tenant + "/Observation/mcode-ecog-pat-w50-1",
			"/fhir/r4/" + tenant + "/ResearchStudy/codex-trial-match-pat-w50-1",
			"/fhir/r4/" + tenant + "/ResearchSubject/codex-trial-subj-pat-w50-1",
			"/fhir/r4/" + tenant + "/VerificationResult/ndh-vr-w50-1",
			"/fhir/r4/" + tenant + "/Organization/ndh-org-w50-1",
			"/fhir/r4/" + tenant + "/Endpoint/ndh-ep-ndh-org-w50-1",
			"/fhir/r4/" + tenant + "/OrganizationAffiliation/ndh-oa-ndh-org-w50-1",
		} {
			ptReq := httptest.NewRequest(http.MethodGet, resPath, nil)
			ptRec := httptest.NewRecorder()
			dbH.ServeHTTP(ptRec, ptReq)
			if ptRec.Code != http.StatusOK {
				t.Fatalf("point-read GET %s expected 200 OK from Postgres store, got %d: %s", resPath, ptRec.Code, ptRec.Body.String())
			}
		}
	})
}

func TestDaVinciATRPACIOSPLASCHAndVulcanRWDWave51(t *testing.T) {
	tenant := "wave51-tenant"
	pgSrv := server.New(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Verify CapabilityStatement operation advertisements for Wave 51
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	metaRec := httptest.NewRecorder()
	pgH.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK {
		t.Fatalf("GET /metadata status = %d", metaRec.Code)
	}
	metaBody := metaRec.Body.String()
	for _, opName := range []string{
		`"confirm-attribution-list"`,
		`"atr-summary"`,
		`"pacio-splasch-record"`,
		`"pacio-splasch-summary"`,
		`"vulcan-rwd-cohort"`,
		`"vulcan-rwd-summary"`,
	} {
		if !strings.Contains(metaBody, opName) {
			t.Fatalf("CapabilityStatement missing Wave 51 operation %s", opName)
		}
	}

	// 2. Verify 405 Method Not Allowed on GET for POST-only operations
	for _, getPath := range []string{
		"/fhir/r4/" + tenant + "/Group/$confirm-attribution-list",
		"/fhir/r4/" + tenant + "/Group/atr-grp-w51-1/$confirm-attribution-list",
		"/fhir/r4/" + tenant + "/Observation/$pacio-splasch-record",
		"/fhir/r4/" + tenant + "/Observation/splasch-obs-w51-1/$pacio-splasch-record",
		"/fhir/r4/" + tenant + "/ResearchStudy/$vulcan-rwd-cohort",
		"/fhir/r4/" + tenant + "/ResearchStudy/rwd-study-w51-1/$vulcan-rwd-cohort",
	} {
		req := httptest.NewRequest(http.MethodGet, getPath, nil)
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusMethodNotAllowed || !strings.Contains(rec.Body.String(), `"not-supported"`) {
			t.Fatalf("GET %s expected 405 Method Not Allowed with not-supported OperationOutcome, got %d: %s", getPath, rec.Code, rec.Body.String())
		}
	}

	// 3. Da Vinci ATR: POST /Group/$confirm-attribution-list & GET /Group/{id}/$atr-summary
	atrReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Group/atr-grp-w51-1/$confirm-attribution-list",
		strings.NewReader(`{"resourceType":"Parameters","parameter":[{"name":"patient","valueReference":{"reference":"Patient/pat-w51-1"}},{"name":"coverage","valueReference":{"reference":"Coverage/cov-w51-1"}}]}`))
	atrReq.Header.Set("Content-Type", "application/fhir+json")
	atrRec := httptest.NewRecorder()
	pgH.ServeHTTP(atrRec, atrReq)
	if atrRec.Code != http.StatusOK ||
		!strings.Contains(atrRec.Body.String(), `"valueCode":"confirmed"`) ||
		!strings.Contains(atrRec.Body.String(), "atr-group") ||
		!strings.Contains(atrRec.Body.String(), "ext-changeType") ||
		!strings.Contains(atrRec.Body.String(), "ext-coverageReference") {
		t.Fatalf("POST /Group/atr-grp-w51-1/$confirm-attribution-list failed: %d %s", atrRec.Code, atrRec.Body.String())
	}

	atrSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Group/atr-grp-w51-1/$atr-summary?patient=Patient/pat-w51-1", nil)
	atrSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(atrSumRec, atrSumReq)
	if atrSumRec.Code != http.StatusOK ||
		!strings.Contains(atrSumRec.Body.String(), "atr-bundle") ||
		!strings.Contains(atrSumRec.Body.String(), "atr-coverage") ||
		!strings.Contains(atrSumRec.Body.String(), "atr-patient") {
		t.Fatalf("GET /Group/atr-grp-w51-1/$atr-summary failed: %d %s", atrSumRec.Code, atrSumRec.Body.String())
	}

	// 4. PACIO SPLASCH: POST /Observation/$pacio-splasch-record & GET /Patient/{id}/$pacio-splasch-summary
	splReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Observation/splasch-obs-w51-1/$pacio-splasch-record",
		strings.NewReader(`{"patient":"Patient/pat-w51-1"}`))
	splReq.Header.Set("Content-Type", "application/fhir+json")
	splRec := httptest.NewRecorder()
	pgH.ServeHTTP(splRec, splReq)
	if splRec.Code != http.StatusOK ||
		!strings.Contains(splRec.Body.String(), "splasch-DiagnosticReport") {
		t.Fatalf("POST /Observation/splasch-obs-w51-1/$pacio-splasch-record failed: %d %s", splRec.Code, splRec.Body.String())
	}

	splSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w51-1/$pacio-splasch-summary", nil)
	splSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(splSumRec, splSumReq)
	if splSumRec.Code != http.StatusOK ||
		!strings.Contains(splSumRec.Body.String(), "splasch-Bundle") ||
		!strings.Contains(splSumRec.Body.String(), "splasch-SpokenLanguageComprehensionObservation") ||
		!strings.Contains(splSumRec.Body.String(), "splasch-SwallowingObservation") ||
		!strings.Contains(splSumRec.Body.String(), `"99829-4"`) {
		t.Fatalf("GET /Patient/pat-w51-1/$pacio-splasch-summary failed: %d %s", splSumRec.Code, splSumRec.Body.String())
	}

	// 5. Vulcan RWD: POST /ResearchStudy/$vulcan-rwd-cohort & GET /Patient/{id}/$vulcan-rwd-summary
	rwdReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/ResearchStudy/rwd-study-w51-1/$vulcan-rwd-cohort",
		strings.NewReader(`{"patient":"Patient/pat-w51-1"}`))
	rwdReq.Header.Set("Content-Type", "application/fhir+json")
	rwdRec := httptest.NewRecorder()
	pgH.ServeHTTP(rwdRec, rwdReq)
	if rwdRec.Code != http.StatusOK ||
		!strings.Contains(rwdRec.Body.String(), "ResearchStudyVulcanRWD") ||
		!strings.Contains(rwdRec.Body.String(), "MedicationDispenseVulcanRWD") ||
		!strings.Contains(rwdRec.Body.String(), `"valueInteger":1`) {
		t.Fatalf("POST /ResearchStudy/rwd-study-w51-1/$vulcan-rwd-cohort failed: %d %s", rwdRec.Code, rwdRec.Body.String())
	}

	rwdSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w51-1/$vulcan-rwd-summary", nil)
	rwdSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(rwdSumRec, rwdSumReq)
	if rwdSumRec.Code != http.StatusOK ||
		!strings.Contains(rwdSumRec.Body.String(), "vulcan-rwd-bundle") ||
		!strings.Contains(rwdSumRec.Body.String(), "MedicationAdministrationVulcanRWD") ||
		!strings.Contains(rwdSumRec.Body.String(), `"860975"`) {
		t.Fatalf("GET /Patient/pat-w51-1/$vulcan-rwd-summary failed: %d %s", rwdSumRec.Code, rwdSumRec.Body.String())
	}

	// 6. SMART v2 Patient Compartment Isolation (401 unauthenticated, 200 authorized, 403 cross-patient)
	mockAuth, err := auth.NewMockTokenValidator("https://auth.example.com", "flint-api")
	if err != nil {
		t.Fatalf("new mock validator: %v", err)
	}
	pgSrv.SetTokenValidator(mockAuth)
	pat1Token := "token-pat-w51-1"
	mockAuth.RegisterStatic(pat1Token, &authv1.SecurityContext{
		Subject:   "Patient/pat-w51-1",
		TenantId:  tenant,
		PatientId: "pat-w51-1",
		Scopes:    auth.ParseScopes("patient/Patient.rs patient/Observation.cruds patient/DiagnosticReport.rs patient/Group.cruds patient/ResearchStudy.cruds patient/MedicationDispense.rs patient/MedicationAdministration.rs"),
	})

	unauthReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w51-1/$pacio-splasch-summary", nil)
	unauthRec := httptest.NewRecorder()
	pgH.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request expected 401, got %d", unauthRec.Code)
	}

	okAuthReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w51-1/$pacio-splasch-summary", nil)
	okAuthReq.Header.Set("Authorization", "Bearer "+pat1Token)
	okAuthRec := httptest.NewRecorder()
	pgH.ServeHTTP(okAuthRec, okAuthReq)
	if okAuthRec.Code != http.StatusOK {
		t.Fatalf("authorized patient request expected 200, got %d: %s", okAuthRec.Code, okAuthRec.Body.String())
	}

	for _, crossPath := range []string{
		"/fhir/r4/" + tenant + "/Patient/pat-w51-2/$pacio-splasch-summary",
		"/fhir/r4/" + tenant + "/Patient/pat-w51-2/$vulcan-rwd-summary",
		"/fhir/r4/" + tenant + "/Group/atr-grp-w51-1/$confirm-attribution-list",
	} {
		method := http.MethodGet
		if strings.HasSuffix(crossPath, "$confirm-attribution-list") {
			method = http.MethodPost
		}
		crossReq := httptest.NewRequest(method, crossPath, nil)
		crossReq.Header.Set("Authorization", "Bearer "+pat1Token)
		crossRec := httptest.NewRecorder()
		pgH.ServeHTTP(crossRec, crossReq)
		if crossRec.Code != http.StatusForbidden {
			t.Fatalf("cross-patient/admin %s %s expected 403 Forbidden, got %d: %s", method, crossPath, crossRec.Code, crossRec.Body.String())
		}
	}

	// 7. Postgres point-read round-trip when local Postgres is available
	t.Run("PostgresPointReadRoundTrip", func(t *testing.T) {
		db := openTestPostgres(t)
		defer db.Close()
		ctx := t.Context()
		if err := postgres.RunMigrations(ctx, db); err != nil {
			t.Fatalf("run migrations: %v", err)
		}
		cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
		cleanup()
		defer cleanup()

		dbStore := postgres.New(db)
		dbSrv := server.New(dbStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
		server.RegisterDefaultResourceTypes(dbSrv)
		dbH := dbSrv.Handler()

		for _, opReq := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/fhir/r4/" + tenant + "/Group/atr-grp-w51-1/$confirm-attribution-list", `{"patient":"Patient/pat-w51-1"}`},
			{http.MethodPost, "/fhir/r4/" + tenant + "/Observation/splasch-obs-w51-1/$pacio-splasch-record", `{"patient":"Patient/pat-w51-1"}`},
			{http.MethodPost, "/fhir/r4/" + tenant + "/ResearchStudy/rwd-study-w51-1/$vulcan-rwd-cohort", `{"patient":"Patient/pat-w51-1"}`},
		} {
			req := httptest.NewRequest(opReq.method, opReq.path, strings.NewReader(opReq.body))
			req.Header.Set("Content-Type", "application/fhir+json")
			rec := httptest.NewRecorder()
			dbH.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s status = %d: %s", opReq.method, opReq.path, rec.Code, rec.Body.String())
			}
		}

		for _, resPath := range []string{
			"/fhir/r4/" + tenant + "/Group/atr-grp-w51-1",
			"/fhir/r4/" + tenant + "/Patient/pat-w51-1",
			"/fhir/r4/" + tenant + "/Coverage/atr-cov-pat-w51-1",
			"/fhir/r4/" + tenant + "/Observation/splasch-obs-w51-1",
			"/fhir/r4/" + tenant + "/Observation/splasch-swallow-pat-w51-1",
			"/fhir/r4/" + tenant + "/DiagnosticReport/splasch-dr-pat-w51-1",
			"/fhir/r4/" + tenant + "/ResearchStudy/rwd-study-w51-1",
			"/fhir/r4/" + tenant + "/Group/rwd-cohort-rwd-study-w51-1",
			"/fhir/r4/" + tenant + "/MedicationDispense/rwd-md-pat-w51-1",
			"/fhir/r4/" + tenant + "/MedicationAdministration/rwd-ma-pat-w51-1",
		} {
			ptReq := httptest.NewRequest(http.MethodGet, resPath, nil)
			ptRec := httptest.NewRecorder()
			dbH.ServeHTTP(ptRec, ptReq)
			if ptRec.Code != http.StatusOK {
				t.Fatalf("point-read GET %s expected 200 OK from Postgres store, got %d: %s", resPath, ptRec.Code, ptRec.Body.String())
			}
		}
	})
}

func TestPublicHealthSANERCodeXRTTDAndGravitySDOHWave52(t *testing.T) {
	tenant := "wave52-tenant"
	pgSrv := server.New(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Verify CapabilityStatement operation advertisements for Wave 52
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	metaRec := httptest.NewRecorder()
	pgH.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK {
		t.Fatalf("GET /metadata status = %d", metaRec.Code)
	}
	metaBody := metaRec.Body.String()
	for _, opName := range []string{
		`"saner-report-capacity"`,
		`"saner-capacity-summary"`,
		`"codex-rttd-plan"`,
		`"codex-rttd-summary"`,
		`"sdoh-consent-record"`,
		`"sdoh-care-bundle"`,
	} {
		if !strings.Contains(metaBody, opName) {
			t.Fatalf("expected CapabilityStatement to advertise %s", opName)
		}
	}

	// 2. Verify 405 Method Not Allowed on GET for POST-only Wave 52 operations
	for _, postOnlyPath := range []string{
		"/fhir/r4/" + tenant + "/MeasureReport/$saner-report-capacity",
		"/fhir/r4/" + tenant + "/MeasureReport/saner-mr-w52-1/$saner-report-capacity",
		"/fhir/r4/" + tenant + "/ServiceRequest/$codex-rttd-plan",
		"/fhir/r4/" + tenant + "/ServiceRequest/rttd-sr-w52-1/$codex-rttd-plan",
		"/fhir/r4/" + tenant + "/Consent/$sdoh-consent-record",
		"/fhir/r4/" + tenant + "/Consent/sdoh-con-w52-1/$sdoh-consent-record",
	} {
		req405 := httptest.NewRequest(http.MethodGet, postOnlyPath, nil)
		rec405 := httptest.NewRecorder()
		pgH.ServeHTTP(rec405, req405)
		if rec405.Code != http.StatusMethodNotAllowed || !strings.Contains(rec405.Body.String(), `"not-supported"`) {
			t.Fatalf("GET %s expected 405 Method Not Allowed with OperationOutcome not-supported, got %d: %s", postOnlyPath, rec405.Code, rec405.Body.String())
		}
	}

	// 3. HL7 Public Health SANER: POST /MeasureReport/$saner-report-capacity & GET /Location/{id}/$saner-capacity-summary
	sanerReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/MeasureReport/saner-mr-w52-1/$saner-report-capacity",
		strings.NewReader(`{"location":"Location/saner-loc-w52-1"}`))
	sanerReq.Header.Set("Content-Type", "application/fhir+json")
	sanerRec := httptest.NewRecorder()
	pgH.ServeHTTP(sanerRec, sanerReq)
	if sanerRec.Code != http.StatusOK ||
		!strings.Contains(sanerRec.Body.String(), "PublicHealthMeasureReport") ||
		!strings.Contains(sanerRec.Body.String(), `"numTotBeds"`) ||
		!strings.Contains(sanerRec.Body.String(), `"numICUBeds"`) ||
		!strings.Contains(sanerRec.Body.String(), `"numVent"`) {
		t.Fatalf("POST /MeasureReport/saner-mr-w52-1/$saner-report-capacity failed: %d %s", sanerRec.Code, sanerRec.Body.String())
	}

	sanerSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Location/saner-loc-w52-1/$saner-capacity-summary", nil)
	sanerSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(sanerSumRec, sanerSumReq)
	if sanerSumRec.Code != http.StatusOK ||
		!strings.Contains(sanerSumRec.Body.String(), "PublicHealthBundle") ||
		!strings.Contains(sanerSumRec.Body.String(), "PublicHealthLocation") ||
		!strings.Contains(sanerSumRec.Body.String(), "PublicHealthMeasure") {
		t.Fatalf("GET /Location/saner-loc-w52-1/$saner-capacity-summary failed: %d %s", sanerSumRec.Code, sanerSumRec.Body.String())
	}

	// 4. HL7 CodeX RTTD: POST /ServiceRequest/$codex-rttd-plan & GET /Patient/{id}/$codex-rttd-summary
	rttdReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/ServiceRequest/rttd-sr-w52-1/$codex-rttd-plan",
		strings.NewReader(`{"patient":"Patient/pat-w52-1"}`))
	rttdReq.Header.Set("Content-Type", "application/fhir+json")
	rttdRec := httptest.NewRecorder()
	pgH.ServeHTTP(rttdRec, rttdReq)
	if rttdRec.Code != http.StatusOK ||
		!strings.Contains(rttdRec.Body.String(), "codexrt-radiotherapy-planned-course") ||
		!strings.Contains(rttdRec.Body.String(), `"1217123003"`) {
		t.Fatalf("POST /ServiceRequest/rttd-sr-w52-1/$codex-rttd-plan failed: %d %s", rttdRec.Code, rttdRec.Body.String())
	}

	rttdSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w52-1/$codex-rttd-summary", nil)
	rttdSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(rttdSumRec, rttdSumReq)
	if rttdSumRec.Code != http.StatusOK ||
		!strings.Contains(rttdSumRec.Body.String(), "codexrt-summary-bundle") ||
		!strings.Contains(rttdSumRec.Body.String(), "mcode-radiotherapy-volume") ||
		!strings.Contains(rttdSumRec.Body.String(), "codexrt-radiotherapy-treated-phase") ||
		!strings.Contains(rttdSumRec.Body.String(), `"228793007"`) {
		t.Fatalf("GET /Patient/pat-w52-1/$codex-rttd-summary failed: %d %s", rttdSumRec.Code, rttdSumRec.Body.String())
	}

	// 5. HL7 Gravity SDOH: POST /Consent/$sdoh-consent-record & GET /Patient/{id}/$sdoh-care-bundle
	sdohReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Consent/sdoh-con-w52-1/$sdoh-consent-record",
		strings.NewReader(`{"patient":"Patient/pat-w52-1"}`))
	sdohReq.Header.Set("Content-Type", "application/fhir+json")
	sdohRec := httptest.NewRecorder()
	pgH.ServeHTTP(sdohRec, sdohReq)
	if sdohRec.Code != http.StatusOK ||
		!strings.Contains(sdohRec.Body.String(), "SDOHCC-Consent") ||
		!strings.Contains(sdohRec.Body.String(), `"59284-0"`) {
		t.Fatalf("POST /Consent/sdoh-con-w52-1/$sdoh-consent-record failed: %d %s", sdohRec.Code, sdohRec.Body.String())
	}

	sdohSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w52-1/$sdoh-care-bundle", nil)
	sdohSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(sdohSumRec, sdohSumReq)
	if sdohSumRec.Code != http.StatusOK ||
		!strings.Contains(sdohSumRec.Body.String(), "SDOHCC-Bundle") ||
		!strings.Contains(sdohSumRec.Body.String(), "SDOHCC-Condition") ||
		!strings.Contains(sdohSumRec.Body.String(), "SDOHCC-Goal") ||
		!strings.Contains(sdohSumRec.Body.String(), `"733423003"`) {
		t.Fatalf("GET /Patient/pat-w52-1/$sdoh-care-bundle failed: %d %s", sdohSumRec.Code, sdohSumRec.Body.String())
	}

	// 6. SMART v2 Patient Compartment Isolation (401 unauthenticated, 200 authorized, 403 cross-patient & facility-level)
	mockAuth, err := auth.NewMockTokenValidator("https://auth.example.com", "flint-api")
	if err != nil {
		t.Fatalf("new mock validator: %v", err)
	}
	pgSrv.SetTokenValidator(mockAuth)
	pat1Token := "token-pat-w52-1"
	mockAuth.RegisterStatic(pat1Token, &authv1.SecurityContext{
		Subject:   "Patient/pat-w52-1",
		TenantId:  tenant,
		PatientId: "pat-w52-1",
		Scopes:    auth.ParseScopes("patient/Patient.rs patient/ServiceRequest.cruds patient/BodyStructure.rs patient/Procedure.rs patient/Consent.cruds patient/Condition.rs patient/Goal.rs patient/Location.rs patient/MeasureReport.cruds"),
	})

	unauthReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w52-1/$codex-rttd-summary", nil)
	unauthRec := httptest.NewRecorder()
	pgH.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request expected 401, got %d", unauthRec.Code)
	}

	for _, okPath := range []string{
		"/fhir/r4/" + tenant + "/Patient/pat-w52-1/$codex-rttd-summary",
		"/fhir/r4/" + tenant + "/Patient/pat-w52-1/$sdoh-care-bundle",
	} {
		okAuthReq := httptest.NewRequest(http.MethodGet, okPath, nil)
		okAuthReq.Header.Set("Authorization", "Bearer "+pat1Token)
		okAuthRec := httptest.NewRecorder()
		pgH.ServeHTTP(okAuthRec, okAuthReq)
		if okAuthRec.Code != http.StatusOK {
			t.Fatalf("authorized patient request GET %s expected 200, got %d: %s", okPath, okAuthRec.Code, okAuthRec.Body.String())
		}
	}

	for _, crossPath := range []string{
		"/fhir/r4/" + tenant + "/Patient/pat-w52-2/$codex-rttd-summary",
		"/fhir/r4/" + tenant + "/Patient/pat-w52-2/$sdoh-care-bundle",
		"/fhir/r4/" + tenant + "/Location/saner-loc-w52-1/$saner-capacity-summary",
	} {
		crossReq := httptest.NewRequest(http.MethodGet, crossPath, nil)
		crossReq.Header.Set("Authorization", "Bearer "+pat1Token)
		crossRec := httptest.NewRecorder()
		pgH.ServeHTTP(crossRec, crossReq)
		if crossRec.Code != http.StatusForbidden {
			t.Fatalf("cross-patient/facility GET %s expected 403 Forbidden, got %d: %s", crossPath, crossRec.Code, crossRec.Body.String())
		}
	}

	// 7. Postgres point-read round-trip when local Postgres is available
	t.Run("PostgresPointReadRoundTrip", func(t *testing.T) {
		db := openTestPostgres(t)
		defer db.Close()
		ctx := t.Context()
		if err := postgres.RunMigrations(ctx, db); err != nil {
			t.Fatalf("run migrations: %v", err)
		}
		cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
		cleanup()
		defer cleanup()

		dbStore := postgres.New(db)
		dbSrv := server.New(dbStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
		server.RegisterDefaultResourceTypes(dbSrv)
		dbH := dbSrv.Handler()

		for _, opReq := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/fhir/r4/" + tenant + "/MeasureReport/saner-mr-w52-1/$saner-report-capacity", `{"location":"Location/saner-loc-w52-1"}`},
			{http.MethodPost, "/fhir/r4/" + tenant + "/ServiceRequest/rttd-sr-w52-1/$codex-rttd-plan", `{"patient":"Patient/pat-w52-1"}`},
			{http.MethodPost, "/fhir/r4/" + tenant + "/Consent/sdoh-con-w52-1/$sdoh-consent-record", `{"patient":"Patient/pat-w52-1"}`},
		} {
			req := httptest.NewRequest(opReq.method, opReq.path, strings.NewReader(opReq.body))
			req.Header.Set("Content-Type", "application/fhir+json")
			rec := httptest.NewRecorder()
			dbH.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s status = %d: %s", opReq.method, opReq.path, rec.Code, rec.Body.String())
			}
		}

		for _, resPath := range []string{
			"/fhir/r4/" + tenant + "/Location/saner-loc-w52-1",
			"/fhir/r4/" + tenant + "/Measure/saner-measure-saner-loc-w52-1",
			"/fhir/r4/" + tenant + "/MeasureReport/saner-mr-w52-1",
			"/fhir/r4/" + tenant + "/ServiceRequest/rttd-sr-w52-1",
			"/fhir/r4/" + tenant + "/BodyStructure/rttd-vol-pat-w52-1",
			"/fhir/r4/" + tenant + "/Procedure/rttd-phase-pat-w52-1",
			"/fhir/r4/" + tenant + "/Consent/sdoh-con-w52-1",
			"/fhir/r4/" + tenant + "/Condition/sdoh-cond-pat-w52-1",
			"/fhir/r4/" + tenant + "/Goal/sdoh-goal-pat-w52-1",
		} {
			ptReq := httptest.NewRequest(http.MethodGet, resPath, nil)
			ptRec := httptest.NewRecorder()
			dbH.ServeHTTP(ptRec, ptReq)
			if ptRec.Code != http.StatusOK {
				t.Fatalf("point-read GET %s expected 200 OK from Postgres store, got %d: %s", resPath, ptRec.Code, ptRec.Body.String())
			}
		}
	})
}

func TestCapabilityStatementOpenAPIParityAndPublicWebsiteWave53(t *testing.T) {
	srv := server.New(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(srv)
	h := srv.Handler()

	// 1. Fetch CapabilityStatement (/fhir/r4/default/metadata)
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/default/metadata", nil)
	metaRec := httptest.NewRecorder()
	h.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK {
		t.Fatalf("GET /metadata status = %d: %s", metaRec.Code, metaRec.Body.String())
	}

	var capStmt struct {
		Rest []struct {
			Resource []struct {
				Type      string `json:"type"`
				Operation []struct {
					Name       string `json:"name"`
					Definition string `json:"definition"`
				} `json:"operation"`
			} `json:"resource"`
			Operation []struct {
				Name       string `json:"name"`
				Definition string `json:"definition"`
			} `json:"operation"`
		} `json:"rest"`
	}
	if err := json.Unmarshal(metaRec.Body.Bytes(), &capStmt); err != nil {
		t.Fatalf("unmarshal CapabilityStatement: %v", err)
	}
	if len(capStmt.Rest) == 0 {
		t.Fatalf("CapabilityStatement missing rest[0]")
	}

	// 2. Fetch OpenAPI 3.1 spec (/fhir/r4/default/openapi.json)
	oaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/default/openapi.json", nil)
	oaRec := httptest.NewRecorder()
	h.ServeHTTP(oaRec, oaReq)
	if oaRec.Code != http.StatusOK {
		t.Fatalf("GET /openapi.json status = %d: %s", oaRec.Code, oaRec.Body.String())
	}

	var oaSpec struct {
		OpenAPI string                          `json:"openapi"`
		Paths   map[string]map[string]any       `json:"paths"`
		Matrix  []server.ConformanceMatrixEntry `json:"x-flint-conformance"`
	}
	if err := json.Unmarshal(oaRec.Body.Bytes(), &oaSpec); err != nil {
		t.Fatalf("unmarshal OpenAPI spec: %v", err)
	}
	if oaSpec.OpenAPI != "3.1.0" {
		t.Fatalf("expected openapi 3.1.0, got %q", oaSpec.OpenAPI)
	}
	if len(oaSpec.Matrix) < 13 {
		t.Fatalf("expected >= 13 entries in x-flint-conformance, got %d", len(oaSpec.Matrix))
	}
	if len(oaSpec.Paths) < 350 {
		t.Fatalf("expected >= 350 paths in OpenAPI 3.1 spec, got %d", len(oaSpec.Paths))
	}

	// 3. Verify every operation advertised in CapabilityStatement has a corresponding path in OpenAPI 3.1
	for _, sysOp := range capStmt.Rest[0].Operation {
		opSuffix := "/$" + sysOp.Name
		found := false
		for p := range oaSpec.Paths {
			if p == opSuffix || strings.HasSuffix(p, opSuffix) {
				found = true
				break
			}
		}
		if !found {
			t.Errorf("operation $%s advertised in CapabilityStatement.rest[0].operation is missing from OpenAPI paths", sysOp.Name)
		}
	}

	for _, res := range capStmt.Rest[0].Resource {
		for _, op := range res.Operation {
			typePath := "/" + res.Type + "/$" + op.Name
			instPath := "/" + res.Type + "/{id}/$" + op.Name
			_, hasType := oaSpec.Paths[typePath]
			_, hasInst := oaSpec.Paths[instPath]
			if !hasType && !hasInst {
				t.Errorf("resource operation %s/$%s advertised in CapabilityStatement is missing from OpenAPI paths (checked %s and %s)", res.Type, op.Name, typePath, instPath)
			}
		}
	}

	// 4. Verify Public Website & README files exist and include up-to-date HL7 IGs & benchmarks
	requiredFiles := []struct {
		relPath  string
		mustHave []string
	}{
		{
			relPath: "../site/index.html",
			mustHave: []string{
				"Flint",
				"1,410+ / sec",
				"16× Smaller",
				"HL7 Implementation Guide",
				"--label-2:",
			},
		},
		{
			relPath: "../site/styles.css",
			mustHave: []string{
				"clamp(",
				"contain: layout style",
				"var(--label-2)",
			},
		},
		{
			relPath: "../site/app.js",
			mustHave: []string{
				"$saner-report-capacity",
				"$codex-rttd-plan",
				"$sdoh-consent-record",
				"$vulcan-rwd-cohort",
				"$pacio-splasch-record",
				"$ndh-verify",
				"$confirm-attribution-list",
				"$dtr-questionnaire-package",
				"$nhsn-dqm-evaluate",
				"$ra-evaluate-risk",
			},
		},
		{
			relPath: "../.github/workflows/pages.yml",
			mustHave: []string{
				"deploy-pages",
				"upload-pages-artifact",
				"path: ./site",
			},
		},
		{
			relPath: "../README.md",
			mustHave: []string{
				"https://flint-fhir.github.io/flint/",
				"$saner-report-capacity",
				"$codex-rttd-plan",
				"$sdoh-consent-record",
			},
		},
	}

	for _, rf := range requiredFiles {
		data, err := os.ReadFile(rf.relPath)
		if err != nil {
			t.Fatalf("read %s: %v", rf.relPath, err)
		}
		content := string(data)
		for _, needle := range rf.mustHave {
			if !strings.Contains(content, needle) {
				t.Errorf("%s is missing expected substring %q", rf.relPath, needle)
			}
		}
	}
}

func TestCMS0057PDexAndUDAPSecurityWave54(t *testing.T) {
	tenant := "wave54-tenant"
	pgSrv := server.New(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Verify CapabilityStatement operation advertisements for Wave 54
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	metaRec := httptest.NewRecorder()
	pgH.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK {
		t.Fatalf("GET /metadata status = %d", metaRec.Code)
	}
	metaBody := metaRec.Body.String()
	for _, opName := range []string{
		`"udap-register"`,
		`"udap-trust-summary"`,
		`"pdex-provider-member-match"`,
		`"pdex-provider-everything"`,
		`"pdex-payer-exchange"`,
		`"pdex-payer-summary"`,
	} {
		if !strings.Contains(metaBody, opName) {
			t.Fatalf("expected CapabilityStatement to advertise %s", opName)
		}
	}

	// 2. Verify HL7 FAST Security / UDAP v1.0.0 Discovery (/.well-known/udap)
	for _, discPath := range []string{
		"/.well-known/udap",
		"/fhir/r4/" + tenant + "/.well-known/udap",
	} {
		discReq := httptest.NewRequest(http.MethodGet, discPath, nil)
		discRec := httptest.NewRecorder()
		pgH.ServeHTTP(discRec, discReq)
		if discRec.Code != http.StatusOK ||
			!strings.Contains(discRec.Body.String(), `"udap_dcr"`) ||
			!strings.Contains(discRec.Body.String(), `"hl7-b2b"`) ||
			!strings.Contains(discRec.Body.String(), `"registration_endpoint"`) {
			t.Fatalf("GET %s failed: %d %s", discPath, discRec.Code, discRec.Body.String())
		}
	}

	// 3. Verify 405 Method Not Allowed on GET for POST-only Wave 54 operations
	for _, postOnlyPath := range []string{
		"/fhir/r4/" + tenant + "/Organization/$udap-register",
		"/fhir/r4/" + tenant + "/Organization/udap-org-w54-1/$udap-register",
		"/fhir/r4/" + tenant + "/Group/$pdex-provider-member-match",
		"/fhir/r4/" + tenant + "/Group/pdex-grp-w54-1/$pdex-provider-member-match",
		"/fhir/r4/" + tenant + "/Patient/$pdex-payer-exchange",
		"/fhir/r4/" + tenant + "/Patient/pat-w54-1/$pdex-payer-exchange",
	} {
		req405 := httptest.NewRequest(http.MethodGet, postOnlyPath, nil)
		rec405 := httptest.NewRecorder()
		pgH.ServeHTTP(rec405, req405)
		if rec405.Code != http.StatusMethodNotAllowed || !strings.Contains(rec405.Body.String(), `"not-supported"`) {
			t.Fatalf("GET %s expected 405 Method Not Allowed with OperationOutcome not-supported, got %d: %s", postOnlyPath, rec405.Code, rec405.Body.String())
		}
	}

	// 4. HL7 FAST Security / UDAP: POST /Organization/{id}/$udap-register & GET /Organization/{id}/$udap-trust-summary
	udapRegReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Organization/udap-org-w54-1/$udap-register",
		strings.NewReader(`{"client_name":"Flint Trusted Health Network","purpose_of_use":"TREAT","san":"https://trust.flint.org/fhir"}`))
	udapRegReq.Header.Set("Content-Type", "application/fhir+json")
	udapRegRec := httptest.NewRecorder()
	pgH.ServeHTTP(udapRegRec, udapRegReq)
	if udapRegRec.Code != http.StatusOK ||
		!strings.Contains(udapRegRec.Body.String(), `"udap-client-udap-org-w54-1"`) ||
		!strings.Contains(udapRegRec.Body.String(), "ndh-Organization") ||
		!strings.Contains(udapRegRec.Body.String(), "ndh-Endpoint") {
		t.Fatalf("POST /Organization/udap-org-w54-1/$udap-register failed: %d %s", udapRegRec.Code, udapRegRec.Body.String())
	}

	udapSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Organization/udap-org-w54-1/$udap-trust-summary", nil)
	udapSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(udapSumRec, udapSumReq)
	if udapSumRec.Code != http.StatusOK ||
		!strings.Contains(udapSumRec.Body.String(), "udap-trust-bundle") ||
		!strings.Contains(udapSumRec.Body.String(), "us-core-provenance") {
		t.Fatalf("GET /Organization/udap-org-w54-1/$udap-trust-summary failed: %d %s", udapSumRec.Code, udapSumRec.Body.String())
	}

	// 5. CMS-0057-F Provider Access API: POST /Group/{id}/$pdex-provider-member-match & GET /Patient/{id}/$pdex-provider-everything
	provMatchReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Group/pdex-grp-w54-1/$pdex-provider-member-match",
		strings.NewReader(`{"patient":"Patient/pat-w54-1"}`))
	provMatchReq.Header.Set("Content-Type", "application/fhir+json")
	provMatchRec := httptest.NewRecorder()
	pgH.ServeHTTP(provMatchRec, provMatchReq)
	if provMatchRec.Code != http.StatusOK ||
		!strings.Contains(provMatchRec.Body.String(), "pdex-member-match-group") ||
		!strings.Contains(provMatchRec.Body.String(), "PDexMultiMemberMatchResultCS") {
		t.Fatalf("POST /Group/pdex-grp-w54-1/$pdex-provider-member-match failed: %d %s", provMatchRec.Code, provMatchRec.Body.String())
	}

	provEvReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w54-1/$pdex-provider-everything", nil)
	provEvRec := httptest.NewRecorder()
	pgH.ServeHTTP(provEvRec, provEvReq)
	if provEvRec.Code != http.StatusOK ||
		!strings.Contains(provEvRec.Body.String(), "pdex-provider-access-bundle") ||
		!strings.Contains(provEvRec.Body.String(), "C4BB-ExplanationOfBenefit-Inpatient-Institutional") ||
		!strings.Contains(provEvRec.Body.String(), "profile-claimresponse") ||
		!strings.Contains(provEvRec.Body.String(), `"PA-CMS0057-pat-w54-1"`) {
		t.Fatalf("GET /Patient/pat-w54-1/$pdex-provider-everything failed: %d %s", provEvRec.Code, provEvRec.Body.String())
	}

	// 6. CMS-0057-F Payer-to-Payer Exchange: POST /Patient/{id}/$pdex-payer-exchange & GET /Patient/{id}/$pdex-payer-summary
	payerExReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/pat-w54-1/$pdex-payer-exchange",
		strings.NewReader(`{"patient":"Patient/pat-w54-1"}`))
	payerExReq.Header.Set("Content-Type", "application/fhir+json")
	payerExRec := httptest.NewRecorder()
	pgH.ServeHTTP(payerExRec, payerExReq)
	if payerExRec.Code != http.StatusOK ||
		!strings.Contains(payerExRec.Body.String(), `"exchanged"`) ||
		!strings.Contains(payerExRec.Body.String(), "pdex-consent") ||
		!strings.Contains(payerExRec.Body.String(), "pdex-provenance") {
		t.Fatalf("POST /Patient/pat-w54-1/$pdex-payer-exchange failed: %d %s", payerExRec.Code, payerExRec.Body.String())
	}

	payerSumReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w54-1/$pdex-payer-summary", nil)
	payerSumRec := httptest.NewRecorder()
	pgH.ServeHTTP(payerSumRec, payerSumReq)
	if payerSumRec.Code != http.StatusOK ||
		!strings.Contains(payerSumRec.Body.String(), "pdex-payer-exchange-bundle") ||
		!strings.Contains(payerSumRec.Body.String(), "C4BB-ExplanationOfBenefit-Professional-NonClinician") ||
		!strings.Contains(payerSumRec.Body.String(), `"64292-6"`) {
		t.Fatalf("GET /Patient/pat-w54-1/$pdex-payer-summary failed: %d %s", payerSumRec.Code, payerSumRec.Body.String())
	}

	// 7. SMART v2 Patient Compartment Isolation (public .well-known/udap, 401 unauthenticated, 200 authorized, 403 cross-patient & org/group)
	mockAuth, err := auth.NewMockTokenValidator("https://auth.example.com", "flint-api")
	if err != nil {
		t.Fatalf("new mock validator: %v", err)
	}
	pgSrv.SetTokenValidator(mockAuth)
	pat1Token := "token-pat-w54-1"
	mockAuth.RegisterStatic(pat1Token, &authv1.SecurityContext{
		Subject:   "Patient/pat-w54-1",
		TenantId:  tenant,
		PatientId: "pat-w54-1",
		Scopes:    auth.ParseScopes("patient/Patient.cruds patient/Consent.rs patient/Coverage.rs patient/Condition.rs patient/ExplanationOfBenefit.rs patient/ClaimResponse.rs patient/Provenance.rs patient/Group.rs patient/Organization.rs"),
	})

	pubUDAPReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/.well-known/udap", nil)
	pubUDAPRec := httptest.NewRecorder()
	pgH.ServeHTTP(pubUDAPRec, pubUDAPReq)
	if pubUDAPRec.Code != http.StatusOK {
		t.Fatalf("public GET /.well-known/udap expected 200 without token, got %d", pubUDAPRec.Code)
	}

	unauthReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w54-1/$pdex-provider-everything", nil)
	unauthRec := httptest.NewRecorder()
	pgH.ServeHTTP(unauthRec, unauthReq)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated request expected 401, got %d", unauthRec.Code)
	}

	for _, okPath := range []string{
		"/fhir/r4/" + tenant + "/Patient/pat-w54-1/$pdex-provider-everything",
		"/fhir/r4/" + tenant + "/Patient/pat-w54-1/$pdex-payer-summary",
	} {
		okAuthReq := httptest.NewRequest(http.MethodGet, okPath, nil)
		okAuthReq.Header.Set("Authorization", "Bearer "+pat1Token)
		okAuthRec := httptest.NewRecorder()
		pgH.ServeHTTP(okAuthRec, okAuthReq)
		if okAuthRec.Code != http.StatusOK {
			t.Fatalf("authorized patient request GET %s expected 200, got %d: %s", okPath, okAuthRec.Code, okAuthRec.Body.String())
		}
	}

	for _, crossPath := range []string{
		"/fhir/r4/" + tenant + "/Patient/pat-w54-2/$pdex-provider-everything",
		"/fhir/r4/" + tenant + "/Patient/pat-w54-2/$pdex-payer-summary",
		"/fhir/r4/" + tenant + "/Organization/udap-org-w54-1/$udap-trust-summary",
	} {
		crossReq := httptest.NewRequest(http.MethodGet, crossPath, nil)
		crossReq.Header.Set("Authorization", "Bearer "+pat1Token)
		crossRec := httptest.NewRecorder()
		pgH.ServeHTTP(crossRec, crossReq)
		if crossRec.Code != http.StatusForbidden {
			t.Fatalf("cross-patient/organization GET %s expected 403 Forbidden, got %d: %s", crossPath, crossRec.Code, crossRec.Body.String())
		}
	}

	// 8. Postgres point-read round-trip when local Postgres is available
	t.Run("PostgresPointReadRoundTrip", func(t *testing.T) {
		db := openTestPostgres(t)
		defer db.Close()
		ctx := t.Context()
		if err := postgres.RunMigrations(ctx, db); err != nil {
			t.Fatalf("run migrations: %v", err)
		}
		cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
		cleanup()
		defer cleanup()

		dbStore := postgres.New(db)
		dbSrv := server.New(dbStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
		server.RegisterDefaultResourceTypes(dbSrv)
		dbH := dbSrv.Handler()

		for _, opReq := range []struct {
			method string
			path   string
			body   string
		}{
			{http.MethodPost, "/fhir/r4/" + tenant + "/Organization/udap-org-w54-1/$udap-register", `{"client_name":"Flint Trusted Health Network","purpose_of_use":"TREAT"}`},
			{http.MethodPost, "/fhir/r4/" + tenant + "/Group/pdex-grp-w54-1/$pdex-provider-member-match", `{"patient":"Patient/pat-w54-1"}`},
			{http.MethodGet, "/fhir/r4/" + tenant + "/Patient/pat-w54-1/$pdex-provider-everything", ""},
			{http.MethodPost, "/fhir/r4/" + tenant + "/Patient/pat-w54-1/$pdex-payer-exchange", `{"patient":"Patient/pat-w54-1"}`},
		} {
			req := httptest.NewRequest(opReq.method, opReq.path, strings.NewReader(opReq.body))
			if opReq.method == http.MethodPost {
				req.Header.Set("Content-Type", "application/fhir+json")
			}
			rec := httptest.NewRecorder()
			dbH.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("%s %s status = %d: %s", opReq.method, opReq.path, rec.Code, rec.Body.String())
			}
		}

		for _, resPath := range []string{
			"/fhir/r4/" + tenant + "/Organization/udap-org-w54-1",
			"/fhir/r4/" + tenant + "/Endpoint/udap-ep-udap-org-w54-1",
			"/fhir/r4/" + tenant + "/Provenance/udap-prov-udap-org-w54-1",
			"/fhir/r4/" + tenant + "/Group/pdex-grp-w54-1",
			"/fhir/r4/" + tenant + "/Patient/pat-w54-1",
			"/fhir/r4/" + tenant + "/Consent/pdex-prov-consent-pat-w54-1",
			"/fhir/r4/" + tenant + "/Condition/pdex-cond-pat-w54-1",
			"/fhir/r4/" + tenant + "/ExplanationOfBenefit/pdex-eob-pat-w54-1",
			"/fhir/r4/" + tenant + "/ClaimResponse/pdex-pa-pat-w54-1",
			"/fhir/r4/" + tenant + "/Provenance/pdex-prov-pat-w54-1",
			"/fhir/r4/" + tenant + "/Consent/pdex-payer-consent-pat-w54-1",
			"/fhir/r4/" + tenant + "/Coverage/pdex-cov-pat-w54-1",
			"/fhir/r4/" + tenant + "/Condition/pdex-payer-cond-pat-w54-1",
			"/fhir/r4/" + tenant + "/ExplanationOfBenefit/pdex-payer-eob-pat-w54-1",
			"/fhir/r4/" + tenant + "/Provenance/pdex-payer-prov-pat-w54-1",
		} {
			ptReq := httptest.NewRequest(http.MethodGet, resPath, nil)
			ptRec := httptest.NewRecorder()
			dbH.ServeHTTP(ptRec, ptReq)
			if ptRec.Code != http.StatusOK {
				t.Fatalf("point-read GET %s expected 200 OK from Postgres store, got %d: %s", resPath, ptRec.Code, ptRec.Body.String())
			}
		}
	})
}
