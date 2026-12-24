package server_test

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/flint-fhir/flint/server"
	"github.com/flint-fhir/flint/store/postgres"
)

func TestFilterUCUMContentBulkUntilAndGroupEverythingWave13(t *testing.T) {
	srv := server.New(nil, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(srv)
	h := srv.Handler()

	// 1. Verify ParseFilterExpr and ValidateSearchQuery for _filter, _content, _text, and quantity ap/sa/eb
	expr, err := postgres.ParseFilterExpr(`(code eq http://loinc.org|8867-4 or code eq http://loinc.org|29463-7) and status ne "cancelled" and not (value-quantity lt 50|http://unitsofmeasure.org|kg)`)
	if err != nil || expr.Kind != "and" {
		t.Fatalf("expected ParseFilterExpr to parse nested boolean expression, got kind=%q err=%v", expr.Kind, err)
	}
	if _, err := postgres.ParseFilterExpr(`code invalidop "val"`); err == nil {
		t.Fatalf("expected ParseFilterExpr to reject unknown operator")
	}
	if _, err := postgres.ParseFilterExpr(`(code eq "123"`); err == nil {
		t.Fatalf("expected ParseFilterExpr to reject unclosed parenthesis")
	}
	if qOp, err := postgres.ParseQuantityOp("ap70|http://unitsofmeasure.org|kg"); err != nil || qOp.Prefix != "ap" || qOp.Value != 70 || qOp.Code != "kg" {
		t.Fatalf("expected ParseQuantityOp to parse ap70|http://unitsofmeasure.org|kg, got %+v, err=%v", qOp, err)
	}

	// 2. Verify /metadata CapabilityStatement and /openapi.json advertise _filter, _content, _text, Group/$everything, and $export _until/_elements
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/demo/metadata", nil)
	metaRec := httptest.NewRecorder()
	h.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK {
		t.Fatalf("GET /metadata got %d", metaRec.Code)
	}
	metaBody := metaRec.Body.String()
	for _, needle := range []string{`"_filter"`, `"_content"`, `"_text"`, `"http://hl7.org/fhir/OperationDefinition/Group-everything"`} {
		if !strings.Contains(metaBody, needle) {
			t.Errorf("expected CapabilityStatement to contain %s", needle)
		}
	}

	oaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/demo/openapi.json", nil)
	oaRec := httptest.NewRecorder()
	h.ServeHTTP(oaRec, oaReq)
	if oaRec.Code != http.StatusOK {
		t.Fatalf("GET /openapi.json got %d", oaRec.Code)
	}
	oaBody := oaRec.Body.String()
	for _, needle := range []string{`"/Group/{id}/$everything"`, `"_filter"`, `"_content"`, `"_text"`, `"_until"`} {
		if !strings.Contains(oaBody, needle) {
			t.Errorf("expected OpenAPI spec to contain %s", needle)
		}
	}

	// 3. End-to-End PostgreSQL Verification
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}
	tenant := "test-wave13-e2e"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	putRes := func(resType, id, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/"+resType+"/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s/%s failed (%d): %s", resType, id, rec.Code, rec.Body.String())
		}
	}

	// Seed Patient, narrative Condition, weight & temperature Observations, and a cohort Group
	putRes("Patient", "pat-w13-1", `{
		"resourceType": "Patient",
		"id": "pat-w13-1",
		"active": true,
		"gender": "female",
		"birthDate": "1985-04-12",
		"name": [{"family": "Chalmers", "given": ["Alice"]}],
		"text": {
			"status": "generated",
			"div": "<div xmlns=\"http://www.w3.org/1999/xhtml\"> Longitudinal cardiology cohort patient <b>Alice Chalmers</b> </div>"
		}
	}`)
	putRes("Patient", "pat-w13-2", `{
		"resourceType": "Patient",
		"id": "pat-w13-2",
		"active": true,
		"gender": "male",
		"birthDate": "1978-09-20",
		"name": [{"family": "Baggins", "given": ["Bilbo"]}]
	}`)
	putRes("Condition", "cond-w13-1", `{
		"resourceType": "Condition",
		"id": "cond-w13-1",
		"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
		"verificationStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}]},
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-category", "code": "problem-list-item"}]}],
		"code": {"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Essential hypertension"}]},
		"subject": {"reference": "Patient/pat-w13-1"},
		"text": {
			"status": "generated",
			"div": "<div xmlns=\"http://www.w3.org/1999/xhtml\">Refractory nocturnal migraine aura with photophobia</div>"
		}
	}`)
	// Weight Observation stored as 70 kg
	putRes("Observation", "obs-w13-weight", `{
		"resourceType": "Observation",
		"id": "obs-w13-weight",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "29463-7", "display": "Body weight"}]},
		"subject": {"reference": "Patient/pat-w13-1"},
		"effectiveDateTime": "2026-03-01T10:00:00Z",
		"valueQuantity": {"value": 70.0, "unit": "kg", "system": "http://unitsofmeasure.org", "code": "kg"}
	}`)
	// Temperature Observation stored as 37 Cel
	putRes("Observation", "obs-w13-temp", `{
		"resourceType": "Observation",
		"id": "obs-w13-temp",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "8310-5", "display": "Body temperature"}]},
		"subject": {"reference": "Patient/pat-w13-1"},
		"effectiveDateTime": "2026-03-02T10:00:00Z",
		"valueQuantity": {"value": 37.0, "unit": "Cel", "system": "http://unitsofmeasure.org", "code": "Cel"}
	}`)
	putRes("Group", "grp-w13-1", `{
		"resourceType": "Group",
		"id": "grp-w13-1",
		"active": true,
		"type": "person",
		"actual": true,
		"name": "Wave 13 Cohort",
		"member": [
			{"entity": {"reference": "Patient/pat-w13-1"}}
		]
	}`)

	// 3a. Verify _text and _content full-text / narrative search
	for _, tc := range []struct {
		query   string
		wantID  string
		exclude string
	}{
		{"/Condition?_text=photophobia", `"cond-w13-1"`, ""},
		{"/Condition?_content=photophobia", `"cond-w13-1"`, ""},
		{"/Condition?_content=hypertension", `"cond-w13-1"`, ""},
		{"/Patient?_text=cardiology", `"pat-w13-1"`, `"pat-w13-2"`},
	} {
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+tc.query, nil)
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.wantID) {
			t.Errorf("GET %s expected 200 OK containing %s, got %d: %s", tc.query, tc.wantID, rec.Code, rec.Body.String())
		}
		if tc.exclude != "" && strings.Contains(rec.Body.String(), tc.exclude) {
			t.Errorf("GET %s expected to exclude %s, got %s", tc.query, tc.exclude, rec.Body.String())
		}
	}

	// 3b. Verify Canonical UCUM Quantity Conversion & ap / sa / eb prefixes
	for _, tc := range []struct {
		desc   string
		query  string
		wantID string
	}{
		{"kg stored, queried as 70000 g", "/Observation?code=29463-7&value-quantity=70000|http://unitsofmeasure.org|g", `"obs-w13-weight"`},
		{"kg stored, queried as gt150 [lb_av] (70 kg ≈ 154.32 lb)", "/Observation?code=29463-7&value-quantity=gt150|http://unitsofmeasure.org|[lb_av]", `"obs-w13-weight"`},
		{"kg stored, queried with ap72 (±10%)", "/Observation?code=29463-7&value-quantity=ap72|http://unitsofmeasure.org|kg", `"obs-w13-weight"`},
		{"kg stored, queried with sa65", "/Observation?code=29463-7&value-quantity=sa65|http://unitsofmeasure.org|kg", `"obs-w13-weight"`},
		{"kg stored, queried with eb75", "/Observation?code=29463-7&value-quantity=eb75|http://unitsofmeasure.org|kg", `"obs-w13-weight"`},
		{"composite code-value-quantity with UCUM g conversion", "/Observation?code-value-quantity=http://loinc.org|29463-7$70000|http://unitsofmeasure.org|g", `"obs-w13-weight"`},
		{"Cel stored (37 °C), queried as ap98.6 [degF]", "/Observation?code=8310-5&value-quantity=ap98.6|http://unitsofmeasure.org|[degF]", `"obs-w13-temp"`},
		{"Cel stored (37 °C = 310.15 K), queried as gt300 K", "/Observation?code=8310-5&value-quantity=gt300|http://unitsofmeasure.org|K", `"obs-w13-temp"`},
	} {
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+tc.query, nil)
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.wantID) {
			t.Errorf("%s (%s) expected 200 OK containing %s, got %d: %s", tc.desc, tc.query, tc.wantID, rec.Code, rec.Body.String())
		}
	}

	// 3c. Verify FHIR R4 _filter boolean search expressions (and, or, not, parentheses, co, sw, ew, eq, ne, gt, ap, pr, re, chained)
	for _, tc := range []struct {
		desc    string
		resType string
		filter  string
		wantID  string
		exclude string
	}{
		{
			"boolean OR + AND + NOT on Patient",
			"Patient",
			`(family sw "Chal" or family eq "NonExistent") and gender eq "female" and not (gender eq "male")`,
			`"pat-w13-1"`,
			`"pat-w13-2"`,
		},
		{
			"string co / ew andbirthDate ge/le on Patient",
			"Patient",
			`family co "alm" and family ew "mers" and birthdate ge 1980-01-01 and birthdate le 1990-12-31`,
			`"pat-w13-1"`,
			`"pat-w13-2"`,
		},
		{
			"quantity UCUM conversion + chained patient.name inside _filter on Observation",
			"Observation",
			`(code eq http://loinc.org|29463-7 and value-quantity eq 70000|http://unitsofmeasure.org|g) and subject:Patient.family eq "Chalmers" and status pr true`,
			`"obs-w13-weight"`,
			`"obs-w13-temp"`,
		},
	} {
		req := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/"+tc.resType+"?_filter="+url.QueryEscape(tc.filter), nil)
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.wantID) {
			t.Errorf("_filter %s expected 200 OK containing %s, got %d: %s", tc.desc, tc.wantID, rec.Code, rec.Body.String())
		}
		if tc.exclude != "" && strings.Contains(rec.Body.String(), tc.exclude) {
			t.Errorf("_filter %s expected to exclude %s, got %s", tc.desc, tc.exclude, rec.Body.String())
		}
	}

	// 3d. Verify Group/{id}/$everything cohort operation + _until & _elements on $everything and $export
	grpEvReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Group/grp-w13-1/$everything?_until=2099-12-31&_elements=Patient.name,Observation.code", nil)
	grpEvRec := httptest.NewRecorder()
	pgH.ServeHTTP(grpEvRec, grpEvReq)
	if grpEvRec.Code != http.StatusOK {
		t.Fatalf("GET /Group/grp-w13-1/$everything got %d: %s", grpEvRec.Code, grpEvRec.Body.String())
	}
	grpEvBody := grpEvRec.Body.String()
	for _, want := range []string{`Group/grp-w13-1"`, `Patient/pat-w13-1"`, `Observation/obs-w13-weight"`, `Condition/cond-w13-1"`, `"SUBSETTED"`} {
		if !strings.Contains(grpEvBody, want) {
			t.Errorf("expected Group/grp-w13-1/$everything to contain %s, got %s", want, grpEvBody)
		}
	}
	if strings.Contains(grpEvBody, `Patient/pat-w13-2"`) {
		t.Errorf("expected Group/grp-w13-1/$everything to exclude non-member pat-w13-2")
	}

	// Group/$everything with _until in the past (2000-01-01) should exclude clinical compartment resources created today
	grpEvPastReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Group/grp-w13-1/$everything?_until=2000-01-01", nil)
	grpEvPastRec := httptest.NewRecorder()
	pgH.ServeHTTP(grpEvPastRec, grpEvPastReq)
	if grpEvPastRec.Code != http.StatusOK || strings.Contains(grpEvPastRec.Body.String(), `Observation/obs-w13-weight"`) {
		t.Errorf("expected Group/$everything?_until=2000-01-01 to exclude obs-w13-weight, got %d: %s", grpEvPastRec.Code, grpEvPastRec.Body.String())
	}

	// Group/$export with _until=2099-12-31&_elements=Patient.name,Observation.code
	grpExpReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Group/grp-w13-1/$export?_until=2099-12-31&_elements=Patient.name,Observation.code", nil)
	grpExpRec := httptest.NewRecorder()
	pgH.ServeHTTP(grpExpRec, grpExpReq)
	if grpExpRec.Code != http.StatusOK {
		t.Fatalf("GET /Group/grp-w13-1/$export got %d: %s", grpExpRec.Code, grpExpRec.Body.String())
	}
	grpExpBody := grpExpRec.Body.String()
	if !strings.Contains(grpExpBody, `"pat-w13-1"`) || !strings.Contains(grpExpBody, `"obs-w13-weight"`) || !strings.Contains(grpExpBody, `"SUBSETTED"`) {
		t.Errorf("expected Group/$export with _until and _elements to include pat-w13-1, obs-w13-weight, and SUBSETTED tag, got %s", grpExpBody)
	}
	if strings.Contains(grpExpBody, `"birthDate"`) {
		t.Errorf("expected Group/$export?_elements=Patient.name,Observation.code to strip Patient.birthDate, got %s", grpExpBody)
	}

	// Group/$export with _until=2000-01-01 should yield 0 NDJSON lines
	grpExpPastReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Group/grp-w13-1/$export?_until=2000-01-01", nil)
	grpExpPastRec := httptest.NewRecorder()
	pgH.ServeHTTP(grpExpPastRec, grpExpPastReq)
	if grpExpPastRec.Code != http.StatusOK || strings.TrimSpace(grpExpPastRec.Body.String()) != "" {
		t.Errorf("expected empty NDJSON on Group/$export?_until=2000-01-01, got %d: %q", grpExpPastRec.Code, grpExpPastRec.Body.String())
	}

	// Invalid _until earlier than _since must return 400 Bad Request
	badUntilReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/$export?_since=2026-06-01&_until=2026-01-01", nil)
	badUntilRec := httptest.NewRecorder()
	pgH.ServeHTTP(badUntilRec, badUntilReq)
	if badUntilRec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request when _until < _since, got %d: %s", badUntilRec.Code, badUntilRec.Body.String())
	}
}

func TestCustomSearchParamReindexPlanDefApplyAndEverythingDatesWave14(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "test-wave14-e2e"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	putRes := func(resType, id, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/"+resType+"/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s/%s failed (%d): %s", resType, id, rec.Code, rec.Body.String())
		}
	}

	// 1. Seed a Patient with US Core race, ethnicity, birthsex extensions AND a custom extension (vip-tier) BEFORE the custom SearchParameter is registered
	putRes("Patient", "pat-w14-1", `{
		"resourceType": "Patient",
		"id": "pat-w14-1",
		"active": true,
		"gender": "female",
		"birthDate": "1980-06-15",
		"name": [{"family": "Kowalski", "given": ["Elena"]}],
		"maritalStatus": {
			"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v3-MaritalStatus", "code": "M", "display": "Married"}]
		},
		"extension": [
			{
				"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-race",
				"extension": [
					{"url": "ombCategory", "valueCoding": {"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2106-3", "display": "White"}},
					{"url": "text", "valueString": "White"}
				]
			},
			{
				"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-ethnicity",
				"extension": [
					{"url": "ombCategory", "valueCoding": {"system": "urn:oid:2.16.840.1.113883.6.238", "code": "2186-5", "display": "Not Hispanic or Latino"}},
					{"url": "text", "valueString": "Not Hispanic or Latino"}
				]
			},
			{
				"url": "http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex",
				"valueCode": "F"
			},
			{
				"url": "http://hospital.example.org/StructureDefinition/vip-tier",
				"valueCode": "platinum"
			}
		]
	}`)

	// 1a. Built-in US Core extension search parameters (race, ethnicity, birthsex) work out-of-the-box
	usCoreReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient?race=2106-3&ethnicity=2186-5&birthsex=F", nil)
	usCoreRec := httptest.NewRecorder()
	pgH.ServeHTTP(usCoreRec, usCoreReq)
	if usCoreRec.Code != http.StatusOK || !strings.Contains(usCoreRec.Body.String(), `"pat-w14-1"`) {
		t.Fatalf("expected US Core extension search (?race=2106-3&ethnicity=2186-5&birthsex=F) to match pat-w14-1, got %d: %s", usCoreRec.Code, usCoreRec.Body.String())
	}

	// 2. Register runtime custom SearchParameters (vip-tier extension + marital-status field)
	putRes("SearchParameter", "sp-vip-tier", `{
		"resourceType": "SearchParameter",
		"id": "sp-vip-tier",
		"url": "http://hospital.example.org/SearchParameter/Patient-vip-tier",
		"name": "PatientVIPTier",
		"status": "active",
		"description": "Search Patients by hospital VIP tier extension",
		"code": "vip-tier",
		"base": ["Patient"],
		"type": "token",
		"expression": "Patient.extension.where(url='http://hospital.example.org/StructureDefinition/vip-tier')"
	}`)
	putRes("SearchParameter", "sp-marital-status", `{
		"resourceType": "SearchParameter",
		"id": "sp-marital-status",
		"url": "http://hl7.org/fhir/SearchParameter/Patient-marital-status",
		"name": "PatientMaritalStatus",
		"status": "active",
		"description": "Search Patients by maritalStatus",
		"code": "marital-status",
		"base": ["Patient"],
		"type": "token",
		"expression": "Patient.maritalStatus"
	}`)

	// 2a. Trigger $reindex on Patient so pre-existing pat-w14-1 is indexed under the newly registered SearchParameters
	reidxReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/$reindex", nil)
	reidxRec := httptest.NewRecorder()
	pgH.ServeHTTP(reidxRec, reidxReq)
	if reidxRec.Code != http.StatusOK || !strings.Contains(reidxRec.Body.String(), `"Reindexed 1 resource(s)"`) {
		t.Fatalf("POST /Patient/$reindex expected 200 OK with Reindexed 1 resource(s), got %d: %s", reidxRec.Code, reidxRec.Body.String())
	}

	// 2b. Search using the newly reindexed custom SearchParameters (and inside _filter)
	vipReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient?vip-tier=platinum&marital-status=M", nil)
	vipRec := httptest.NewRecorder()
	pgH.ServeHTTP(vipRec, vipReq)
	if vipRec.Code != http.StatusOK || !strings.Contains(vipRec.Body.String(), `"pat-w14-1"`) {
		t.Fatalf("GET /Patient?vip-tier=platinum&marital-status=M expected pat-w14-1 after $reindex, got %d: %s", vipRec.Code, vipRec.Body.String())
	}

	// 2c. Verify CapabilityStatement (/metadata) and OpenAPI (/openapi.json) advertise custom SearchParameters and $reindex / $apply
	metaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/metadata", nil)
	metaRec := httptest.NewRecorder()
	pgH.ServeHTTP(metaRec, metaReq)
	if metaRec.Code != http.StatusOK || !strings.Contains(metaRec.Body.String(), `"vip-tier"`) || !strings.Contains(metaRec.Body.String(), `"reindex"`) || !strings.Contains(metaRec.Body.String(), `"apply"`) {
		t.Errorf("expected /metadata to advertise vip-tier, reindex, and apply, got %d", metaRec.Code)
	}
	oaReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/openapi.json", nil)
	oaRec := httptest.NewRecorder()
	pgH.ServeHTTP(oaRec, oaReq)
	if oaRec.Code != http.StatusOK || !strings.Contains(oaRec.Body.String(), `"vip-tier"`) || !strings.Contains(oaRec.Body.String(), `"/PlanDefinition/$apply"`) || !strings.Contains(oaRec.Body.String(), `"/$reindex"`) {
		t.Errorf("expected /openapi.json to advertise vip-tier, /PlanDefinition/$apply, and /$reindex, got %d", oaRec.Code)
	}

	// 3. Seed clinical Condition, dated Observations, Encounter, Group, and MedicationRequest with inline contained Medication (#med-inline-1)
	putRes("Condition", "cond-w14-htn", `{
		"resourceType": "Condition",
		"id": "cond-w14-htn",
		"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
		"verificationStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}]},
		"code": {"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Essential hypertension"}]},
		"subject": {"reference": "Patient/pat-w14-1"},
		"onsetDateTime": "2026-03-10"
	}`)
	putRes("Encounter", "enc-w14-1", `{
		"resourceType": "Encounter",
		"id": "enc-w14-1",
		"status": "finished",
		"class": {"system": "http://terminology.hl7.org/CodeSystem/v3-ActCode", "code": "AMB"},
		"subject": {"reference": "Patient/pat-w14-1"},
		"period": {"start": "2026-03-15T09:00:00Z", "end": "2026-03-15T10:00:00Z"}
	}`)
	putRes("Observation", "obs-w14-jan", `{
		"resourceType": "Observation",
		"id": "obs-w14-jan",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4", "display": "Heart rate"}]},
		"subject": {"reference": "Patient/pat-w14-1"},
		"encounter": {"reference": "Encounter/enc-w14-1"},
		"effectiveDateTime": "2026-01-10T08:00:00Z",
		"valueQuantity": {"value": 68.0, "unit": "/min", "system": "http://unitsofmeasure.org", "code": "/min"}
	}`)
	putRes("Observation", "obs-w14-mar", `{
		"resourceType": "Observation",
		"id": "obs-w14-mar",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "85354-9", "display": "Blood pressure panel"}]},
		"subject": {"reference": "Patient/pat-w14-1"},
		"encounter": {"reference": "Encounter/enc-w14-1"},
		"effectiveDateTime": "2026-03-15T09:30:00Z",
		"valueQuantity": {"value": 148.0, "unit": "mmHg", "system": "http://unitsofmeasure.org", "code": "mm[Hg]"}
	}`)
	putRes("MedicationRequest", "medreq-w14-contained", `{
		"resourceType": "MedicationRequest",
		"id": "medreq-w14-contained",
		"status": "active",
		"intent": "order",
		"contained": [
			{
				"resourceType": "Medication",
				"id": "med-inline-1",
				"code": {
					"coding": [{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "314076", "display": "Lisinopril 10 MG Oral Tablet"}],
					"text": "Lisinopril 10 MG Oral Tablet"
				}
			}
		],
		"medicationReference": {"reference": "#med-inline-1"},
		"subject": {"reference": "Patient/pat-w14-1"},
		"authoredOn": "2026-03-15T09:45:00Z"
	}`)

	// 3a. Verify contained resource round-trip and chained search (?medication.code=314076 and ?_content=Lisinopril)
	readMedReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/MedicationRequest/medreq-w14-contained", nil)
	readMedRec := httptest.NewRecorder()
	pgH.ServeHTTP(readMedRec, readMedReq)
	if readMedRec.Code != http.StatusOK || !strings.Contains(readMedRec.Body.String(), `"#med-inline-1"`) || !strings.Contains(readMedRec.Body.String(), `"resourceType":"Medication"`) {
		t.Fatalf("GET /MedicationRequest/medreq-w14-contained expected round-tripped contained Medication and #med-inline-1 reference, got %d: %s", readMedRec.Code, readMedRec.Body.String())
	}

	chainContainedReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/MedicationRequest?medication.code=314076&_content=Lisinopril", nil)
	chainContainedRec := httptest.NewRecorder()
	pgH.ServeHTTP(chainContainedRec, chainContainedReq)
	if chainContainedRec.Code != http.StatusOK || !strings.Contains(chainContainedRec.Body.String(), `"medreq-w14-contained"`) {
		t.Fatalf("GET /MedicationRequest?medication.code=314076&_content=Lisinopril expected medreq-w14-contained via inline #med-inline-1 index, got %d: %s", chainContainedRec.Code, chainContainedRec.Body.String())
	}

	// 4. Verify $everything clinical start & end date filtering on Patient, Encounter, and Group
	patEvMarReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w14-1/$everything?start=2026-03-01&end=2026-03-31", nil)
	patEvMarRec := httptest.NewRecorder()
	pgH.ServeHTTP(patEvMarRec, patEvMarReq)
	if patEvMarRec.Code != http.StatusOK {
		t.Fatalf("GET /Patient/pat-w14-1/$everything?start=2026-03-01&end=2026-03-31 got %d: %s", patEvMarRec.Code, patEvMarRec.Body.String())
	}
	patEvMarBody := patEvMarRec.Body.String()
	if !strings.Contains(patEvMarBody, `/Patient/pat-w14-1"`) || !strings.Contains(patEvMarBody, `/Observation/obs-w14-mar"`) || !strings.Contains(patEvMarBody, `/Condition/cond-w14-htn"`) {
		t.Errorf("expected March $everything window to include Patient/pat-w14-1, obs-w14-mar, and cond-w14-htn, got %s", patEvMarBody)
	}
	if strings.Contains(patEvMarBody, `/Observation/obs-w14-jan"`) {
		t.Errorf("expected March $everything window to exclude January obs-w14-jan, got %s", patEvMarBody)
	}

	encEvJanReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Encounter/enc-w14-1/$everything?start=2026-01-01&end=2026-01-31", nil)
	encEvJanRec := httptest.NewRecorder()
	pgH.ServeHTTP(encEvJanRec, encEvJanReq)
	if encEvJanRec.Code != http.StatusOK || !strings.Contains(encEvJanRec.Body.String(), `/Observation/obs-w14-jan"`) || strings.Contains(encEvJanRec.Body.String(), `/Observation/obs-w14-mar"`) {
		t.Errorf("expected January Encounter/$everything window to include obs-w14-jan and exclude obs-w14-mar, got %d: %s", encEvJanRec.Code, encEvJanRec.Body.String())
	}

	badEvDateReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w14-1/$everything?start=2026-04-01&end=2026-03-01", nil)
	badEvDateRec := httptest.NewRecorder()
	pgH.ServeHTTP(badEvDateRec, badEvDateReq)
	if badEvDateRec.Code != http.StatusBadRequest {
		t.Errorf("expected 400 Bad Request when $everything end < start, got %d", badEvDateRec.Code)
	}

	// 5. Verify PlanDefinition/$apply and ActivityDefinition/$apply (built-in and custom stored definitions)
	planApplyReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/PlanDefinition/plandef-hypertension-control/$apply?subject=Patient/pat-w14-1&encounter=Encounter/enc-w14-1", nil)
	planApplyRec := httptest.NewRecorder()
	pgH.ServeHTTP(planApplyRec, planApplyReq)
	if planApplyRec.Code != http.StatusOK {
		t.Fatalf("GET /PlanDefinition/plandef-hypertension-control/$apply got %d: %s", planApplyRec.Code, planApplyRec.Body.String())
	}
	planApplyBody := planApplyRec.Body.String()
	for _, want := range []string{`"resourceType":"CarePlan"`, `"RequestGroup"`, `"ServiceRequest"`, `"MedicationRequest"`, `"Patient/pat-w14-1"`, `"314076"`} {
		if !strings.Contains(planApplyBody, want) {
			t.Errorf("expected PlanDefinition/$apply CarePlan to contain %s, got %s", want, planApplyBody)
		}
	}

	// POST /PlanDefinition/$apply with return=bundle
	postPlanParams := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "planDefinition", "valueCanonical": "http://flint.fhir.org/PlanDefinition/plandef-hypertension-control"},
			{"name": "subject", "valueString": "Patient/pat-w14-1"},
			{"name": "return", "valueCode": "bundle"}
		]
	}`
	postPlanReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/PlanDefinition/$apply", strings.NewReader(postPlanParams))
	postPlanReq.Header.Set("Content-Type", "application/fhir+json")
	postPlanRec := httptest.NewRecorder()
	pgH.ServeHTTP(postPlanRec, postPlanReq)
	if postPlanRec.Code != http.StatusOK || !strings.Contains(postPlanRec.Body.String(), `"resourceType":"Bundle"`) || !strings.Contains(postPlanRec.Body.String(), `"CarePlan"`) {
		t.Fatalf("POST /PlanDefinition/$apply (return=bundle) expected 200 OK Bundle with CarePlan, got %d: %s", postPlanRec.Code, postPlanRec.Body.String())
	}

	// ActivityDefinition/$apply
	actApplyReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/ActivityDefinition/activitydef-hba1c-lab-order/$apply?subject=Patient/pat-w14-1&encounter=Encounter/enc-w14-1", nil)
	actApplyRec := httptest.NewRecorder()
	pgH.ServeHTTP(actApplyRec, actApplyReq)
	if actApplyRec.Code != http.StatusOK || !strings.Contains(actApplyRec.Body.String(), `"resourceType":"ServiceRequest"`) || !strings.Contains(actApplyRec.Body.String(), `"4548-4"`) {
		t.Fatalf("GET /ActivityDefinition/activitydef-hba1c-lab-order/$apply expected ServiceRequest with LOINC 4548-4, got %d: %s", actApplyRec.Code, actApplyRec.Body.String())
	}
}

func TestDataRequirementsFHIRPathClosureAndSubscriptionEventsWave15(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave15-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()
	putRes := func(resType, id, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/"+resType+"/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s/%s expected 200/201, got %d: %s", resType, id, rec.Code, rec.Body.String())
		}
	}

	// 1. Terminology $closure maintenance (init -> add parent & child -> version=0 full resynchronization)
	closureInit := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "name", "valueString": "htn-closure-table"}
		]
	}`
	clReq1 := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$closure", strings.NewReader(closureInit))
	clReq1.Header.Set("Content-Type", "application/fhir+json")
	clRec1 := httptest.NewRecorder()
	pgH.ServeHTTP(clRec1, clReq1)
	if clRec1.Code != http.StatusOK || !strings.Contains(clRec1.Body.String(), `"version":"1"`) {
		t.Fatalf("POST /$closure init expected 200 OK with version 1, got %d: %s", clRec1.Code, clRec1.Body.String())
	}

	closureAdd := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "name", "valueString": "htn-closure-table"},
			{"name": "concept", "valueCoding": {"system": "http://snomed.info/sct", "code": "38341003"}},
			{"name": "concept", "valueCoding": {"system": "http://snomed.info/sct", "code": "59621000"}}
		]
	}`
	clReq2 := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$closure", strings.NewReader(closureAdd))
	clReq2.Header.Set("Content-Type", "application/fhir+json")
	clRec2 := httptest.NewRecorder()
	pgH.ServeHTTP(clRec2, clReq2)
	if clRec2.Code != http.StatusOK || !strings.Contains(clRec2.Body.String(), `"subsumes"`) || !strings.Contains(clRec2.Body.String(), `"59621000"`) {
		t.Fatalf("POST /$closure add concepts expected subsumes relation between 38341003 and 59621000, got %d: %s", clRec2.Code, clRec2.Body.String())
	}

	closureResync := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "name", "valueString": "htn-closure-table"},
			{"name": "version", "valueString": "0"}
		]
	}`
	clReq3 := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$closure", strings.NewReader(closureResync))
	clReq3.Header.Set("Content-Type", "application/fhir+json")
	clRec3 := httptest.NewRecorder()
	pgH.ServeHTTP(clRec3, clReq3)
	if clRec3.Code != http.StatusOK || !strings.Contains(clRec3.Body.String(), `"subsumes"`) {
		t.Fatalf("POST /$closure version=0 resync expected full ConceptMap with subsumes, got %d: %s", clRec3.Code, clRec3.Body.String())
	}

	// 2. Clinical Reasoning $data-requirements on Measure, PlanDefinition, and Library
	drReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Measure/cms165-bp-control/$data-requirements?periodStart=2026-01-01&periodEnd=2026-12-31", nil)
	drRec := httptest.NewRecorder()
	pgH.ServeHTTP(drRec, drReq)
	if drRec.Code != http.StatusOK {
		t.Fatalf("GET /Measure/cms165-bp-control/$data-requirements got %d: %s", drRec.Code, drRec.Body.String())
	}
	for _, want := range []string{`"resourceType":"Library"`, `"module-definition"`, `"dataRequirement"`, `"85354-9"`, `"38341003"`, `"2026-01-01"`} {
		if !strings.Contains(drRec.Body.String(), want) {
			t.Errorf("expected $data-requirements Library to contain %s, got %s", want, drRec.Body.String())
		}
	}

	pdDrReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/PlanDefinition/plandef-hypertension-control/$data-requirements", nil)
	pdDrRec := httptest.NewRecorder()
	pgH.ServeHTTP(pdDrRec, pdDrReq)
	if pdDrRec.Code != http.StatusOK || !strings.Contains(pdDrRec.Body.String(), `"MedicationRequest"`) {
		t.Fatalf("GET /PlanDefinition/plandef-hypertension-control/$data-requirements expected MedicationRequest dataRequirement, got %d: %s", pdDrRec.Code, pdDrRec.Body.String())
	}

	// 3. Seed Patient and Blood Pressure Observation and evaluate $fhirpath (stored instance + inline POST)
	putRes("Patient", "pat-w15-1", `{
		"resourceType": "Patient",
		"id": "pat-w15-1",
		"active": true,
		"name": [{"use": "official", "family": "Rivera", "given": ["Elena", "Maria"]}],
		"gender": "female",
		"birthDate": "1979-08-22"
	}`)
	putRes("Observation", "obs-w15-bp", `{
		"resourceType": "Observation",
		"id": "obs-w15-bp",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "85354-9", "display": "Blood pressure panel"}]},
		"subject": {"reference": "Patient/pat-w15-1"},
		"effectiveDateTime": "2026-04-10T10:00:00Z",
		"component": [
			{
				"code": {"coding": [{"system": "http://loinc.org", "code": "8480-6", "display": "Systolic blood pressure"}]},
				"valueQuantity": {"value": 146.0, "unit": "mmHg", "system": "http://unitsofmeasure.org", "code": "mm[Hg]"}
			},
			{
				"code": {"coding": [{"system": "http://loinc.org", "code": "8462-4", "display": "Diastolic blood pressure"}]},
				"valueQuantity": {"value": 92.0, "unit": "mmHg", "system": "http://unitsofmeasure.org", "code": "mm[Hg]"}
			}
		]
	}`)

	fpReq1 := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w15-1/$fhirpath?expression=Patient.name.where(use='official').given.first()", nil)
	fpRec1 := httptest.NewRecorder()
	pgH.ServeHTTP(fpRec1, fpReq1)
	if fpRec1.Code != http.StatusOK || !strings.Contains(fpRec1.Body.String(), `"valueString":"Elena"`) {
		t.Fatalf("GET /Patient/pat-w15-1/$fhirpath expected valueString:Elena, got %d: %s", fpRec1.Code, fpRec1.Body.String())
	}

	fpReq2 := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Observation/obs-w15-bp/$fhirpath?expression=Observation.component.where(code.coding.code='8480-6').valueQuantity.value>=140", nil)
	fpRec2 := httptest.NewRecorder()
	pgH.ServeHTTP(fpRec2, fpReq2)
	if fpRec2.Code != http.StatusOK || !strings.Contains(fpRec2.Body.String(), `"valueBoolean":true`) {
		t.Fatalf("GET /Observation/obs-w15-bp/$fhirpath comparison >=140 expected valueBoolean:true, got %d: %s", fpRec2.Code, fpRec2.Body.String())
	}

	// 4. Subscription/{id}/$events notification replay (HL7 Subscriptions R5 Backport)
	putRes("Subscription", "sub-w15-vitals", `{
		"resourceType": "Subscription",
		"id": "sub-w15-vitals",
		"status": "active",
		"reason": "Replay vital-signs observations",
		"criteria": "Observation?category=vital-signs",
		"channel": {
			"type": "rest-hook",
			"endpoint": "https://hooks.hospital.example.org/fhir/notify",
			"payload": "application/fhir+json"
		}
	}`)
	// Trigger two matching vital-signs Observations
	putRes("Observation", "obs-w15-hr-1", `{
		"resourceType": "Observation",
		"id": "obs-w15-hr-1",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4", "display": "Heart rate"}]},
		"subject": {"reference": "Patient/pat-w15-1"},
		"effectiveDateTime": "2026-04-10T10:05:00Z",
		"valueQuantity": {"value": 74.0, "unit": "/min", "system": "http://unitsofmeasure.org", "code": "/min"}
	}`)
	putRes("Observation", "obs-w15-hr-2", `{
		"resourceType": "Observation",
		"id": "obs-w15-hr-2",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4", "display": "Heart rate"}]},
		"subject": {"reference": "Patient/pat-w15-1"},
		"effectiveDateTime": "2026-04-10T10:10:00Z",
		"valueQuantity": {"value": 78.0, "unit": "/min", "system": "http://unitsofmeasure.org", "code": "/min"}
	}`)

	evReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Subscription/sub-w15-vitals/$events?eventsSinceNumber=1&eventsUntilNumber=2&content=full-resource", nil)
	evRec := httptest.NewRecorder()
	pgH.ServeHTTP(evRec, evReq)
	if evRec.Code != http.StatusOK {
		t.Fatalf("GET /Subscription/sub-w15-vitals/$events got %d: %s", evRec.Code, evRec.Body.String())
	}
	evBody := evRec.Body.String()
	for _, want := range []string{`"type":"history"`, `"event-notification"`, `"notification-event"`, `"Observation/obs-w15-hr-1"`, `"Observation/obs-w15-hr-2"`} {
		if !strings.Contains(evBody, want) {
			t.Errorf("expected Subscription/$events Bundle to contain %s, got %s", want, evBody)
		}
	}

	// Verify content=empty omits resource entries and only includes the SubscriptionStatus Parameters entry
	evEmptyReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Subscription/sub-w15-vitals/$events?eventsSinceNumber=2&eventsUntilNumber=2&content=empty", nil)
	evEmptyRec := httptest.NewRecorder()
	pgH.ServeHTTP(evEmptyRec, evEmptyReq)
	if evEmptyRec.Code != http.StatusOK || strings.Contains(evEmptyRec.Body.String(), `"Observation/obs-w15-hr-1"`) || !strings.Contains(evEmptyRec.Body.String(), `"events-in-notification"`) {
		t.Errorf("expected Subscription/$events?content=empty to return only SubscriptionStatus Parameters for event 2, got %d: %s", evEmptyRec.Code, evEmptyRec.Body.String())
	}
}

func TestCollectDataSubmitDataGroupAddRemoveAndBinaryNegotiationWave16(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave16-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	putRes := func(resType, id, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/"+resType+"/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s/%s expected 200/201, got %d: %s", resType, id, rec.Code, rec.Body.String())
		}
	}

	// 1. Seed Patient & Condition, then run Measure/$collect-data and feed its output directly into Measure/$submit-data
	putRes("Patient", "pat-w16-1", `{
		"resourceType": "Patient",
		"id": "pat-w16-1",
		"active": true,
		"name": [{"use": "official", "family": "Vance", "given": ["Marcus"]}],
		"gender": "male",
		"birthDate": "1974-11-03"
	}`)
	putRes("Condition", "cond-w16-htn", `{
		"resourceType": "Condition",
		"id": "cond-w16-htn",
		"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
		"verificationStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-ver-status", "code": "confirmed"}]},
		"code": {"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}]},
		"subject": {"reference": "Patient/pat-w16-1"}
	}`)

	cdReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Measure/cms165-bp-control/$collect-data?subject=Patient/pat-w16-1&periodStart=2026-01-01&periodEnd=2026-12-31", nil)
	cdRec := httptest.NewRecorder()
	pgH.ServeHTTP(cdRec, cdReq)
	if cdRec.Code != http.StatusOK {
		t.Fatalf("GET /Measure/cms165-bp-control/$collect-data got %d: %s", cdRec.Code, cdRec.Body.String())
	}
	cdBody := cdRec.Body.String()
	for _, want := range []string{`"resourceType":"Parameters"`, `"name":"measureReport"`, `"type":"data-collection"`, `"Patient/pat-w16-1"`, `"Condition/cond-w16-htn"`} {
		if !strings.Contains(cdBody, want) {
			t.Errorf("expected Measure/$collect-data Parameters to contain %s, got %s", want, cdBody)
		}
	}

	// Submit collected Parameters payload to POST /Measure/cms165-bp-control/$submit-data in a receiving tenant
	sdReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Measure/cms165-bp-control/$submit-data", strings.NewReader(cdBody))
	sdReq.Header.Set("Content-Type", "application/fhir+json")
	sdRec := httptest.NewRecorder()
	pgH.ServeHTTP(sdRec, sdReq)
	if sdRec.Code != http.StatusOK || !strings.Contains(sdRec.Body.String(), `"type":"transaction-response"`) || !strings.Contains(sdRec.Body.String(), `"MeasureReport/collect-data-cms165-bp-control-pat-w16-1"`) {
		t.Fatalf("POST /Measure/cms165-bp-control/$submit-data expected transaction-response Bundle with persisted MeasureReport, got %d: %s", sdRec.Code, sdRec.Body.String())
	}

	// 2. Group/{id}/$add and Group/{id}/$remove dynamic cohort operations
	putRes("Patient", "pat-w16-2", `{
		"resourceType": "Patient",
		"id": "pat-w16-2",
		"active": true,
		"name": [{"use": "official", "family": "Chen", "given": ["Sophia"]}],
		"gender": "female",
		"birthDate": "1988-05-19"
	}`)
	putRes("Group", "grp-w16-htn", `{
		"resourceType": "Group",
		"id": "grp-w16-htn",
		"active": true,
		"type": "person",
		"actual": true,
		"name": "Hypertension Cohort",
		"member": [
			{"entity": {"reference": "Patient/pat-w16-1"}}
		]
	}`)

	addBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "member", "valueReference": {"reference": "Patient/pat-w16-2"}}
		]
	}`
	addReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Group/grp-w16-htn/$add", strings.NewReader(addBody))
	addReq.Header.Set("Content-Type", "application/fhir+json")
	addRec := httptest.NewRecorder()
	pgH.ServeHTTP(addRec, addReq)
	if addRec.Code != http.StatusOK || !strings.Contains(addRec.Body.String(), `"Patient/pat-w16-2"`) || !strings.Contains(addRec.Body.String(), `"quantity":2`) {
		t.Fatalf("POST /Group/grp-w16-htn/$add expected both members and quantity:2, got %d: %s", addRec.Code, addRec.Body.String())
	}

	rmBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "member", "valueReference": {"reference": "Patient/pat-w16-1"}}
		]
	}`
	rmReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Group/grp-w16-htn/$remove", strings.NewReader(rmBody))
	rmReq.Header.Set("Content-Type", "application/fhir+json")
	rmRec := httptest.NewRecorder()
	pgH.ServeHTTP(rmRec, rmReq)
	if rmRec.Code != http.StatusOK || strings.Contains(rmRec.Body.String(), `"Patient/pat-w16-1"`) || !strings.Contains(rmRec.Body.String(), `"Patient/pat-w16-2"`) || !strings.Contains(rmRec.Body.String(), `"quantity":1`) {
		t.Fatalf("POST /Group/grp-w16-htn/$remove expected only pat-w16-2 and quantity:1, got %d: %s", rmRec.Code, rmRec.Body.String())
	}

	// 3. Native Binary media-type streaming on GET /Binary/{id}
	// "Hello FHIR Binary!" in base64 is "SGVsbG8gRkhJUiBCaW5hcnkh"
	putRes("Binary", "bin-w16-note", `{
		"resourceType": "Binary",
		"id": "bin-w16-note",
		"contentType": "text/plain",
		"securityContext": {"reference": "DocumentReference/doc-w16-1"},
		"data": "SGVsbG8gRkhJUiBCaW5hcnkh"
	}`)

	// 3a. Request with Accept: text/plain -> streams raw decoded bytes and X-Security-Context header
	binRawReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Binary/bin-w16-note", nil)
	binRawReq.Header.Set("Accept", "text/plain")
	binRawRec := httptest.NewRecorder()
	pgH.ServeHTTP(binRawRec, binRawReq)
	if binRawRec.Code != http.StatusOK || binRawRec.Header().Get("Content-Type") != "text/plain" || binRawRec.Header().Get("X-Security-Context") != "DocumentReference/doc-w16-1" || binRawRec.Body.String() != "Hello FHIR Binary!" {
		t.Fatalf("GET /Binary/bin-w16-note (Accept: text/plain) expected raw 'Hello FHIR Binary!' and X-Security-Context header, got status=%d ct=%q sec=%q body=%q",
			binRawRec.Code, binRawRec.Header().Get("Content-Type"), binRawRec.Header().Get("X-Security-Context"), binRawRec.Body.String())
	}

	// 3b. Request with Accept: application/fhir+json -> returns standard FHIR JSON Binary resource
	binJSONReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Binary/bin-w16-note", nil)
	binJSONReq.Header.Set("Accept", "application/fhir+json")
	binJSONRec := httptest.NewRecorder()
	pgH.ServeHTTP(binJSONRec, binJSONReq)
	if binJSONRec.Code != http.StatusOK || !strings.Contains(binJSONRec.Body.String(), `"resourceType":"Binary"`) || !strings.Contains(binJSONRec.Body.String(), `"SGVsbG8gRkhJUiBCaW5hcnkh"`) {
		t.Fatalf("GET /Binary/bin-w16-note (Accept: application/fhir+json) expected FHIR JSON Binary resource, got %d: %s", binJSONRec.Code, binJSONRec.Body.String())
	}
}

func TestObservationLastNStatsAndPatientMergeWave17(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave17-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	putRes := func(resType, id, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/"+resType+"/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s/%s expected 200/201, got %d: %s", resType, id, rec.Code, rec.Body.String())
		}
	}

	// 1. Seed Patient + longitudinal vital-signs Observations across multiple codes & timestamps
	putRes("Patient", "pat-w17-target", `{
		"resourceType": "Patient",
		"id": "pat-w17-target",
		"active": true,
		"name": [{"use": "official", "family": "Sterling", "given": ["Elena"]}],
		"gender": "female",
		"birthDate": "1980-03-22"
	}`)
	putRes("Observation", "obs-hr-old", `{
		"resourceType": "Observation",
		"id": "obs-hr-old",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4", "display": "Heart rate"}]},
		"subject": {"reference": "Patient/pat-w17-target"},
		"effectiveDateTime": "2026-01-10T08:00:00Z",
		"valueQuantity": {"value": 60.0, "unit": "/min", "system": "http://unitsofmeasure.org", "code": "/min"}
	}`)
	putRes("Observation", "obs-hr-mid", `{
		"resourceType": "Observation",
		"id": "obs-hr-mid",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4", "display": "Heart rate"}]},
		"subject": {"reference": "Patient/pat-w17-target"},
		"effectiveDateTime": "2026-02-10T08:00:00Z",
		"valueQuantity": {"value": 70.0, "unit": "/min", "system": "http://unitsofmeasure.org", "code": "/min"}
	}`)
	putRes("Observation", "obs-hr-latest", `{
		"resourceType": "Observation",
		"id": "obs-hr-latest",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4", "display": "Heart rate"}]},
		"subject": {"reference": "Patient/pat-w17-target"},
		"effectiveDateTime": "2026-03-10T08:00:00Z",
		"valueQuantity": {"value": 80.0, "unit": "/min", "system": "http://unitsofmeasure.org", "code": "/min"}
	}`)
	putRes("Observation", "obs-wt-latest", `{
		"resourceType": "Observation",
		"id": "obs-wt-latest",
		"status": "final",
		"category": [{"coding": [{"system": "http://terminology.hl7.org/CodeSystem/observation-category", "code": "vital-signs"}]}],
		"code": {"coding": [{"system": "http://loinc.org", "code": "29463-7", "display": "Body weight"}]},
		"subject": {"reference": "Patient/pat-w17-target"},
		"effectiveDateTime": "2026-03-11T09:00:00Z",
		"valueQuantity": {"value": 64.5, "unit": "kg", "system": "http://unitsofmeasure.org", "code": "kg"}
	}`)

	// 1a. Verify GET /Observation/$lastn?patient=Patient/pat-w17-target&category=vital-signs&max=1 returns 1 latest per distinct code (obs-hr-latest and obs-wt-latest, not obs-hr-old/mid)
	lnReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Observation/$lastn?patient=Patient/pat-w17-target&category=vital-signs&max=1", nil)
	lnRec := httptest.NewRecorder()
	pgH.ServeHTTP(lnRec, lnReq)
	if lnRec.Code != http.StatusOK {
		t.Fatalf("GET /Observation/$lastn got %d: %s", lnRec.Code, lnRec.Body.String())
	}
	lnBody := lnRec.Body.String()
	if !strings.Contains(lnBody, `"obs-hr-latest"`) || !strings.Contains(lnBody, `"obs-wt-latest"`) || strings.Contains(lnBody, `"obs-hr-old"`) || strings.Contains(lnBody, `"obs-hr-mid"`) {
		t.Fatalf("expected Observation/$lastn max=1 to contain obs-hr-latest and obs-wt-latest only, got %s", lnBody)
	}

	// 2. Verify GET /Observation/$stats?subject=Patient/pat-w17-target&code=8867-4&statistic=average&statistic=min&statistic=max&statistic=median&statistic=count&statistic=sum
	stReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Observation/$stats?subject=Patient/pat-w17-target&code=8867-4&statistic=average&statistic=min&statistic=max&statistic=median&statistic=count&statistic=sum", nil)
	stRec := httptest.NewRecorder()
	pgH.ServeHTTP(stRec, stReq)
	if stRec.Code != http.StatusOK {
		t.Fatalf("GET /Observation/$stats got %d: %s", stRec.Code, stRec.Body.String())
	}
	stBody := stRec.Body.String()
	for _, want := range []string{`"resourceType":"Parameters"`, `"name":"statistic"`, `"code":"average"`, `"value":70`, `"code":"min"`, `"value":60`, `"code":"max"`, `"value":80`, `"code":"median"`, `"code":"sum"`, `"value":210`} {
		if !strings.Contains(stBody, want) {
			t.Errorf("expected Observation/$stats response to contain %s, got %s", want, stBody)
		}
	}

	// 3. Verify POST /Patient/$merge re-links duplicate Patient compartment resources and updates survivorship links
	putRes("Patient", "pat-w17-dup", `{
		"resourceType": "Patient",
		"id": "pat-w17-dup",
		"active": true,
		"name": [{"use": "official", "family": "Sterling", "given": ["Elena"]}],
		"gender": "female",
		"birthDate": "1980-03-22"
	}`)
	putRes("Condition", "cond-w17-dup", `{
		"resourceType": "Condition",
		"id": "cond-w17-dup",
		"clinicalStatus": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "active"}]},
		"code": {"coding": [{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertensive disorder"}]},
		"subject": {"reference": "Patient/pat-w17-dup"}
	}`)

	mergePayload := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "source-patient", "valueReference": {"reference": "Patient/pat-w17-dup"}},
			{"name": "target-patient", "valueReference": {"reference": "Patient/pat-w17-target"}}
		]
	}`
	mReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Patient/$merge", strings.NewReader(mergePayload))
	mReq.Header.Set("Content-Type", "application/fhir+json")
	mRec := httptest.NewRecorder()
	pgH.ServeHTTP(mRec, mReq)
	if mRec.Code != http.StatusOK {
		t.Fatalf("POST /Patient/$merge got %d: %s", mRec.Code, mRec.Body.String())
	}
	mBody := mRec.Body.String()
	for _, want := range []string{`"resourceType":"Parameters"`, `"name":"outcome"`, `"name":"result"`, `"name":"task"`, `"replaces"`, `"Patient/pat-w17-dup"`} {
		if !strings.Contains(mBody, want) {
			t.Errorf("expected Patient/$merge response to contain %s, got %s", want, mBody)
		}
	}

	// Verify source patient is now active:false with replaced-by link to Patient/pat-w17-target
	srcGetReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Patient/pat-w17-dup", nil)
	srcGetRec := httptest.NewRecorder()
	pgH.ServeHTTP(srcGetRec, srcGetReq)
	if srcGetRec.Code != http.StatusOK || !strings.Contains(srcGetRec.Body.String(), `"active":false`) || !strings.Contains(srcGetRec.Body.String(), `"replaced-by"`) || !strings.Contains(srcGetRec.Body.String(), `"Patient/pat-w17-target"`) {
		t.Fatalf("expected source Patient/pat-w17-dup to be inactive with replaced-by link to Patient/pat-w17-target, got %d: %s", srcGetRec.Code, srcGetRec.Body.String())
	}

	// Verify Condition/cond-w17-dup was re-linked to Patient/pat-w17-target and is searchable under patient=Patient/pat-w17-target
	condGetReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Condition?patient=Patient/pat-w17-target", nil)
	condGetRec := httptest.NewRecorder()
	pgH.ServeHTTP(condGetRec, condGetReq)
	if condGetRec.Code != http.StatusOK || !strings.Contains(condGetRec.Body.String(), `"cond-w17-dup"`) {
		t.Fatalf("expected Condition?patient=Patient/pat-w17-target to return re-linked cond-w17-dup, got %d: %s", condGetRec.Code, condGetRec.Body.String())
	}
}

func TestAppointmentSchedulingCapabilityImplementsAndSnapshotWave18(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave18-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	putRes := func(resType, id, body string) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/"+resType+"/"+id, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/fhir+json")
		rec := httptest.NewRecorder()
		pgH.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
			t.Fatalf("PUT %s/%s expected 200/201, got %d: %s", resType, id, rec.Code, rec.Body.String())
		}
	}

	// 1. Seed Practitioner, Patient, Schedule, and free Slot, then run Appointment/$find -> $hold -> $book
	putRes("Practitioner", "prac-w18-1", `{
		"resourceType": "Practitioner",
		"id": "prac-w18-1",
		"active": true,
		"name": [{"family": "Cardio", "given": ["Clara"]}]
	}`)
	putRes("Patient", "pat-w18-1", `{
		"resourceType": "Patient",
		"id": "pat-w18-1",
		"active": true,
		"name": [{"family": "Walker", "given": ["Liam"]}],
		"gender": "male",
		"birthDate": "1979-08-14"
	}`)
	putRes("Schedule", "sched-w18-1", `{
		"resourceType": "Schedule",
		"id": "sched-w18-1",
		"active": true,
		"specialty": [{"coding": [{"system": "http://snomed.info/sct", "code": "394579002", "display": "Cardiology"}]}],
		"actor": [{"reference": "Practitioner/prac-w18-1"}]
	}`)
	putRes("Slot", "slot-w18-1", `{
		"resourceType": "Slot",
		"id": "slot-w18-1",
		"schedule": {"reference": "Schedule/sched-w18-1"},
		"status": "free",
		"start": "2026-05-01T09:00:00Z",
		"end": "2026-05-01T09:30:00Z"
	}`)

	// 1a. Appointment/$find
	findReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Appointment/$find?start=2026-05-01T00:00:00Z&end=2026-05-02T00:00:00Z&specialty=394579002&practitioner=Practitioner/prac-w18-1", nil)
	findRec := httptest.NewRecorder()
	pgH.ServeHTTP(findRec, findReq)
	if findRec.Code != http.StatusOK || !strings.Contains(findRec.Body.String(), `"proposed-slot-w18-1"`) || !strings.Contains(findRec.Body.String(), `"Slot/slot-w18-1"`) {
		t.Fatalf("GET /Appointment/$find expected proposed-slot-w18-1 and Slot/slot-w18-1, got %d: %s", findRec.Code, findRec.Body.String())
	}

	// 1b. Appointment/$hold -> transitions Slot/slot-w18-1 to busy-tentative and Appointment to pending
	holdBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "appt-id", "valueString": "proposed-slot-w18-1"},
			{"name": "patient-id", "valueString": "Patient/pat-w18-1"}
		]
	}`
	holdReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Appointment/$hold", strings.NewReader(holdBody))
	holdReq.Header.Set("Content-Type", "application/fhir+json")
	holdRec := httptest.NewRecorder()
	pgH.ServeHTTP(holdRec, holdReq)
	if holdRec.Code != http.StatusOK || !strings.Contains(holdRec.Body.String(), `"status":"pending"`) || !strings.Contains(holdRec.Body.String(), `"busy-tentative"`) {
		t.Fatalf("POST /Appointment/$hold expected pending Appointment and busy-tentative Slot, got %d: %s", holdRec.Code, holdRec.Body.String())
	}

	// 1c. Appointment/$book -> transitions Slot/slot-w18-1 from busy-tentative to busy and Appointment to booked
	bookBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "appt-id", "valueString": "appt-slot-w18-1"},
			{"name": "patient-id", "valueString": "Patient/pat-w18-1"},
			{"name": "comment", "valueString": "Annual cardiology follow-up"}
		]
	}`
	bookReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Appointment/$book", strings.NewReader(bookBody))
	bookReq.Header.Set("Content-Type", "application/fhir+json")
	bookRec := httptest.NewRecorder()
	pgH.ServeHTTP(bookRec, bookReq)
	if bookRec.Code != http.StatusOK || !strings.Contains(bookRec.Body.String(), `"status":"booked"`) || !strings.Contains(bookRec.Body.String(), `"Annual cardiology follow-up"`) {
		t.Fatalf("POST /Appointment/$book expected booked Appointment, got %d: %s", bookRec.Code, bookRec.Body.String())
	}

	// 1d. Re-booking the already-busy Slot/slot-w18-1 must return 422 Unprocessable Entity
	conflictReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Appointment/$book", strings.NewReader(bookBody))
	conflictReq.Header.Set("Content-Type", "application/fhir+json")
	conflictRec := httptest.NewRecorder()
	pgH.ServeHTTP(conflictRec, conflictReq)
	if conflictRec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 Unprocessable Entity when booking already-busy Slot, got %d: %s", conflictRec.Code, conflictRec.Body.String())
	}

	// 2. CapabilityStatement/$subset and CapabilityStatement/$implements
	subReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/CapabilityStatement/$subset?resource=Patient,Appointment", nil)
	subRec := httptest.NewRecorder()
	pgH.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK || !strings.Contains(subRec.Body.String(), `"SUBSETTED"`) || strings.Contains(subRec.Body.String(), `"type":"Immunization"`) {
		t.Fatalf("GET /CapabilityStatement/$subset?resource=Patient,Appointment expected SUBSETTED CapabilityStatement without Immunization, got %d: %s", subRec.Code, subRec.Body.String())
	}

	implBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{
				"name": "resource",
				"resource": {
					"resourceType": "CapabilityStatement",
					"status": "active",
					"kind": "requirements",
					"fhirVersion": "4.0.1",
					"rest": [
						{
							"mode": "server",
							"resource": [
								{
									"type": "Patient",
									"interaction": [{"code": "read"}, {"code": "search-type"}],
									"searchParam": [{"name": "identifier", "type": "token"}, {"name": "family", "type": "string"}]
								}
							]
						}
					]
				}
			}
		]
	}`
	implReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/CapabilityStatement/$implements", strings.NewReader(implBody))
	implReq.Header.Set("Content-Type", "application/fhir+json")
	implRec := httptest.NewRecorder()
	pgH.ServeHTTP(implRec, implReq)
	if implRec.Code != http.StatusOK || !strings.Contains(implRec.Body.String(), `"valueBoolean":true`) {
		t.Fatalf("POST /CapabilityStatement/$implements expected valueBoolean:true, got %d: %s", implRec.Code, implRec.Body.String())
	}

	// 3. StructureDefinition/$snapshot (both via GET url and POST custom differential)
	snapPostBody := `{
		"resourceType": "StructureDefinition",
		"id": "custom-cardio-obs",
		"url": "http://example.org/fhir/StructureDefinition/custom-cardio-obs",
		"name": "CustomCardioObservation",
		"status": "active",
		"kind": "resource",
		"abstract": false,
		"type": "Observation",
		"baseDefinition": "http://hl7.org/fhir/StructureDefinition/Observation",
		"derivation": "constraint",
		"differential": {
			"element": [
				{
					"id": "Observation.effectiveDateTime",
					"path": "Observation.effectiveDateTime",
					"min": 1,
					"max": "1",
					"mustSupport": true
				}
			]
		}
	}`
	snapReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/StructureDefinition/$snapshot", strings.NewReader(snapPostBody))
	snapReq.Header.Set("Content-Type", "application/fhir+json")
	snapRec := httptest.NewRecorder()
	pgH.ServeHTTP(snapRec, snapReq)
	if snapRec.Code != http.StatusOK || !strings.Contains(snapRec.Body.String(), `"snapshot"`) || !strings.Contains(snapRec.Body.String(), `"Observation.status"`) || !strings.Contains(snapRec.Body.String(), `"Observation.effectiveDateTime"`) {
		t.Fatalf("POST /StructureDefinition/$snapshot expected synthesized snapshot containing Observation.status and differential override Observation.effectiveDateTime, got %d: %s", snapRec.Code, snapRec.Body.String())
	}
}

func TestProcessMessageStructureMapTransformAndPreferredIDWave19(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave19-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. POST /$process-message with a FHIR message Bundle (MessageHeader + Patient + Observation)
	msgBundle := `{
		"resourceType": "Bundle",
		"id": "msg-bundle-w19-1",
		"type": "message",
		"entry": [
			{
				"fullUrl": "MessageHeader/mh-w19-1",
				"resource": {
					"resourceType": "MessageHeader",
					"id": "mh-w19-1",
					"eventCoding": {
						"system": "http://terminology.hl7.org/CodeSystem/v2-0003",
						"code": "ORU_R01",
						"display": "Unsolicited observational report"
					},
					"source": {
						"name": "Lab Instrument Gateway",
						"endpoint": "https://lab.example.org/fhir"
					},
					"focus": [
						{"reference": "Patient/pat-w19-1"},
						{"reference": "Observation/obs-w19-1"}
					]
				}
			},
			{
				"fullUrl": "Patient/pat-w19-1",
				"resource": {
					"resourceType": "Patient",
					"id": "pat-w19-1",
					"active": true,
					"name": [{"family": "Mercer", "given": ["Diana"]}],
					"gender": "female",
					"birthDate": "1991-12-04"
				}
			},
			{
				"fullUrl": "Observation/obs-w19-1",
				"resource": {
					"resourceType": "Observation",
					"id": "obs-w19-1",
					"status": "final",
					"code": {"coding": [{"system": "http://loinc.org", "code": "4548-4", "display": "Hemoglobin A1c"}]},
					"subject": {"reference": "Patient/pat-w19-1"},
					"valueQuantity": {"value": 5.8, "unit": "%", "system": "http://unitsofmeasure.org", "code": "%"}
				}
			}
		]
	}`
	pmReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/$process-message", strings.NewReader(msgBundle))
	pmReq.Header.Set("Content-Type", "application/fhir+json")
	pmRec := httptest.NewRecorder()
	pgH.ServeHTTP(pmRec, pmReq)
	if pmRec.Code != http.StatusOK {
		t.Fatalf("POST /$process-message got %d: %s", pmRec.Code, pmRec.Body.String())
	}
	pmBody := pmRec.Body.String()
	for _, want := range []string{`"type":"message"`, `"ack-mh-w19-1"`, `"identifier":"mh-w19-1"`, `"code":"ok"`, `"Patient/pat-w19-1"`, `"Observation/obs-w19-1"`} {
		if !strings.Contains(pmBody, want) {
			t.Errorf("expected $process-message acknowledgment Bundle to contain %s, got %s", want, pmBody)
		}
	}

	// Verify persisted Observation/obs-w19-1 is readable in the store
	obsGetReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Observation/obs-w19-1", nil)
	obsGetRec := httptest.NewRecorder()
	pgH.ServeHTTP(obsGetRec, obsGetReq)
	if obsGetRec.Code != http.StatusOK || !strings.Contains(obsGetRec.Body.String(), `"4548-4"`) {
		t.Fatalf("expected persisted Observation/obs-w19-1 after $process-message, got %d: %s", obsGetRec.Code, obsGetRec.Body.String())
	}

	// 2. POST /StructureMap/$transform with inline StructureMap rules mapping Patient -> RelatedPerson
	transformBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{
				"name": "source",
				"resource": {
					"resourceType": "StructureMap",
					"id": "smap-pat-to-rel",
					"url": "http://example.org/fhir/StructureMap/pat-to-rel",
					"name": "PatientToRelatedPerson",
					"status": "active",
					"structure": [
						{"url": "http://hl7.org/fhir/StructureDefinition/Patient", "mode": "source", "alias": "Patient"},
						{"url": "http://hl7.org/fhir/StructureDefinition/RelatedPerson", "mode": "target", "alias": "RelatedPerson"}
					],
					"group": [
						{
							"name": "main",
							"typeMode": "none",
							"input": [
								{"name": "src", "type": "Patient", "mode": "source"},
								{"name": "tgt", "type": "RelatedPerson", "mode": "target"}
							],
							"rule": [
								{
									"name": "copyName",
									"source": [{"context": "src", "element": "name"}],
									"target": [{"context": "tgt", "element": "name", "transform": "copy"}]
								},
								{
									"name": "copyGender",
									"source": [{"context": "src", "element": "gender"}],
									"target": [{"context": "tgt", "element": "gender", "transform": "copy"}]
								},
								{
									"name": "copyBirthDate",
									"source": [{"context": "src", "element": "birthDate"}],
									"target": [{"context": "tgt", "element": "birthDate", "transform": "copy"}]
								}
							]
						}
					]
				}
			},
			{
				"name": "content",
				"resource": {
					"resourceType": "Patient",
					"id": "pat-w19-1",
					"name": [{"family": "Mercer", "given": ["Diana"]}],
					"gender": "female",
					"birthDate": "1991-12-04"
				}
			}
		]
	}`
	trReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/StructureMap/$transform", strings.NewReader(transformBody))
	trReq.Header.Set("Content-Type", "application/fhir+json")
	trRec := httptest.NewRecorder()
	pgH.ServeHTTP(trRec, trReq)
	if trRec.Code != http.StatusOK || !strings.Contains(trRec.Body.String(), `"resourceType":"RelatedPerson"`) || !strings.Contains(trRec.Body.String(), `"Mercer"`) || !strings.Contains(trRec.Body.String(), `"1991-12-04"`) {
		t.Fatalf("POST /StructureMap/$transform expected RelatedPerson with Mercer and 1991-12-04, got %d: %s", trRec.Code, trRec.Body.String())
	}

	// 3. GET /NamingSystem/$preferred-id (both OID->URI and URI->OID)
	nsReq1 := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/NamingSystem/$preferred-id?id=2.16.840.1.113883.6.96&type=uri", nil)
	nsRec1 := httptest.NewRecorder()
	pgH.ServeHTTP(nsRec1, nsReq1)
	if nsRec1.Code != http.StatusOK || !strings.Contains(nsRec1.Body.String(), `"http://snomed.info/sct"`) {
		t.Fatalf("GET /NamingSystem/$preferred-id OID->URI expected http://snomed.info/sct, got %d: %s", nsRec1.Code, nsRec1.Body.String())
	}

	nsReq2 := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/NamingSystem/$preferred-id?id=http://loinc.org&type=oid", nil)
	nsRec2 := httptest.NewRecorder()
	pgH.ServeHTTP(nsRec2, nsReq2)
	if nsRec2.Code != http.StatusOK || !strings.Contains(nsRec2.Body.String(), `"2.16.840.1.113883.6.1"`) {
		t.Fatalf("GET /NamingSystem/$preferred-id URI->OID expected 2.16.840.1.113883.6.1, got %d: %s", nsRec2.Code, nsRec2.Body.String())
	}
}

func TestClaimInquireQuestionnairePackageAndFindMatchesWave20(t *testing.T) {
	db := openTestPostgres(t)
	defer db.Close()
	ctx := t.Context()
	if err := postgres.RunMigrations(ctx, db); err != nil {
		t.Fatalf("run migrations: %v", err)
	}

	tenant := "wave20-test"
	cleanup := func() { _ = postgres.PurgeTenant(ctx, db, tenant) }
	cleanup()
	defer cleanup()

	pgStore := postgres.New(db)
	pgSrv := server.New(pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	server.RegisterDefaultResourceTypes(pgSrv)
	pgH := pgSrv.Handler()

	// 1. Submit a PAS Claim via POST /Claim/$submit, then query via GET /Claim/{id}/$inquire and POST /Claim/$inquire
	claimJSON := `{
		"resourceType": "Claim",
		"id": "claim-w20-1",
		"status": "active",
		"type": {
			"coding": [{"system": "http://terminology.hl7.org/CodeSystem/claim-type", "code": "professional"}]
		},
		"use": "preauthorization",
		"patient": {"reference": "Patient/pat-w20-1"},
		"created": "2026-10-27",
		"provider": {"reference": "Practitioner/prac-w20-1"},
		"priority": {"coding": [{"code": "normal"}]},
		"insurance": [{"sequence": 1, "focal": true, "coverage": {"reference": "Coverage/cov-w20-1"}}]
	}`
	subReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Claim/$submit", strings.NewReader(claimJSON))
	subReq.Header.Set("Content-Type", "application/fhir+json")
	subRec := httptest.NewRecorder()
	pgH.ServeHTTP(subRec, subReq)
	if subRec.Code != http.StatusOK && subRec.Code != http.StatusCreated {
		t.Fatalf("POST /Claim/$submit expected 200/201, got %d: %s", subRec.Code, subRec.Body.String())
	}

	inqReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Claim/claim-w20-1/$inquire", nil)
	inqRec := httptest.NewRecorder()
	pgH.ServeHTTP(inqRec, inqReq)
	if inqRec.Code != http.StatusOK || !strings.Contains(inqRec.Body.String(), `"ClaimResponse"`) || !strings.Contains(inqRec.Body.String(), `"complete"`) {
		t.Fatalf("GET /Claim/claim-w20-1/$inquire expected 200 OK with adjudicated ClaimResponse, got %d: %s", inqRec.Code, inqRec.Body.String())
	}

	inqPostBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "patient", "valueString": "Patient/pat-w20-1"}
		]
	}`
	inqPostReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/Claim/$inquire", strings.NewReader(inqPostBody))
	inqPostReq.Header.Set("Content-Type", "application/fhir+json")
	inqPostRec := httptest.NewRecorder()
	pgH.ServeHTTP(inqPostRec, inqPostReq)
	if inqPostRec.Code != http.StatusOK || !strings.Contains(inqPostRec.Body.String(), `"ClaimResponse"`) {
		t.Fatalf("POST /Claim/$inquire expected 200 OK with ClaimResponse, got %d: %s", inqPostRec.Code, inqPostRec.Body.String())
	}

	// 2. Create a DTR Questionnaire referencing a CQF Library and an answerValueSet, then invoke GET /Questionnaire/{id}/$package
	qJSON := `{
		"resourceType": "Questionnaire",
		"id": "q-dtr-w20",
		"url": "http://flint.fhir.org/Questionnaire/q-dtr-w20",
		"status": "active",
		"title": "DTR Home Oxygen Therapy Prior Authorization",
		"extension": [
			{
				"url": "http://hl7.org/fhir/StructureDefinition/cqf-library",
				"valueCanonical": "http://flint.fhir.org/Library/HomeOxygenRuleLib"
			}
		],
		"item": [
			{
				"linkId": "1",
				"text": "Primary Diagnosis",
				"type": "choice",
				"answerValueSet": "http://hl7.org/fhir/ValueSet/condition-clinical"
			}
		]
	}`
	putQReq := httptest.NewRequest(http.MethodPut, "/fhir/r4/"+tenant+"/Questionnaire/q-dtr-w20", strings.NewReader(qJSON))
	putQReq.Header.Set("Content-Type", "application/fhir+json")
	putQRec := httptest.NewRecorder()
	pgH.ServeHTTP(putQRec, putQReq)
	if putQRec.Code != http.StatusOK && putQRec.Code != http.StatusCreated {
		t.Fatalf("PUT /Questionnaire/q-dtr-w20 expected 200/201, got %d: %s", putQRec.Code, putQRec.Body.String())
	}

	pkgReq := httptest.NewRequest(http.MethodGet, "/fhir/r4/"+tenant+"/Questionnaire/q-dtr-w20/$package", nil)
	pkgRec := httptest.NewRecorder()
	pgH.ServeHTTP(pkgRec, pkgReq)
	if pkgRec.Code != http.StatusOK ||
		!strings.Contains(pkgRec.Body.String(), `"Questionnaire/q-dtr-w20"`) ||
		!strings.Contains(pkgRec.Body.String(), `"HomeOxygenRuleLib"`) ||
		!strings.Contains(pkgRec.Body.String(), `"http://hl7.org/fhir/ValueSet/condition-clinical"`) {
		t.Fatalf("GET /Questionnaire/q-dtr-w20/$package expected Bundle with Questionnaire, Library, and ValueSet, got %d: %s", pkgRec.Code, pkgRec.Body.String())
	}

	// 3. POST /CodeSystem/$find-matches with structured property filters
	fmBody := `{
		"resourceType": "Parameters",
		"parameter": [
			{"name": "system", "valueUri": "http://loinc.org"},
			{
				"name": "property",
				"part": [
					{"name": "code", "valueCode": "parent"},
					{"name": "value", "valueCode": "85354-9"}
				]
			}
		]
	}`
	fmReq := httptest.NewRequest(http.MethodPost, "/fhir/r4/"+tenant+"/CodeSystem/$find-matches", strings.NewReader(fmBody))
	fmReq.Header.Set("Content-Type", "application/fhir+json")
	fmRec := httptest.NewRecorder()
	pgH.ServeHTTP(fmRec, fmReq)
	if fmRec.Code != http.StatusOK || !strings.Contains(fmRec.Body.String(), `"8480-6"`) || !strings.Contains(fmRec.Body.String(), `"8462-4"`) {
		t.Fatalf("POST /CodeSystem/$find-matches expected LOINC children 8480-6 and 8462-4 of 85354-9, got %d: %s", fmRec.Code, fmRec.Body.String())
	}
}
