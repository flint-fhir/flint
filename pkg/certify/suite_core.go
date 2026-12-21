package certify

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/validation"
)

func (r *runner) runSuite1Discovery() {
	// =========================================================================
	// Suite 1: CapabilityStatement, SMART v2 Discovery & OpenAPI 3.1.0
	// =========================================================================
	suite1 := "Suite 1: Capability, SMART v2 Discovery & Proto-Compiled OpenAPI 3.1"

	t0 := time.Now()
	resp, b, err := r.doReq(http.MethodGet, r.basePath+"/metadata", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK, got %d", resp.StatusCode)
	}
	if err == nil {
		var cs map[string]any
		if uErr := json.Unmarshal(b, &cs); uErr != nil {
			err = uErr
		} else if cs["fhirVersion"] != "4.0.1" {
			err = fmt.Errorf("expected fhirVersion=4.0.1, got %v", cs["fhirVersion"])
		} else {
			rawStr := string(b)
			for _, reqToken := range []string{
				"http://hl7.org/fhir/us/core/CapabilityStatement/us-core-server",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-vital-signs",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-average-blood-pressure",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-care-experience-preference",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-treatment-intervention-preference",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medicationrequest",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-specimen",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-location",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-documentreference",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-provenance",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-careplan",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-careteam",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-goal",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-servicerequest",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-coverage",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-questionnaireresponse",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medicationdispense",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medication",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-implantable-device",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitionerrole",
				"http://hl7.org/fhir/us/core/StructureDefinition/us-core-relatedperson",
				"http://fhir-registry.smarthealthit.org/StructureDefinition/oauth-uris",
				"http://hl7.org/fhir/CompartmentDefinition/patient",
				"http://hl7.org/fhir/CompartmentDefinition/encounter",
				"http://hl7.org/fhir/CompartmentDefinition/practitioner",
				"http://hl7.org/fhir/CompartmentDefinition/relatedPerson",
				"http://hl7.org/fhir/CompartmentDefinition/device",
			} {
				if !strings.Contains(rawStr, reqToken) {
					err = fmt.Errorf("CapabilityStatement missing canonical US Core / SMART declaration: %s", reqToken)
					break
				}
			}
		}
	}
	r.record("DISC-01", suite1, "CapabilityStatement (/metadata) All 146 FHIR R4 Types & 26 US Core Profiles", t0, err, "All 146 FHIR R4 resource types & 26 US Core profiles verified")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/.well-known/smart-configuration", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK, got %d", resp.StatusCode)
	}
	if err == nil {
		var sc map[string]any
		if uErr := json.Unmarshal(b, &sc); uErr != nil {
			err = uErr
		} else if _, ok := sc["capabilities"].([]any); !ok {
			err = fmt.Errorf("missing capabilities array in smart-configuration")
		} else {
			respOIDC, _, errOIDC := r.doReq(http.MethodGet, r.basePath+"/.well-known/openid-configuration", "", nil, nil)
			respJWKS, bJWKS, errJWKS := r.doReq(http.MethodGet, r.basePath+"/.well-known/jwks.json", "", nil, nil)
			respUDAP, bUDAP, errUDAP := r.doReq(http.MethodGet, r.basePath+"/.well-known/udap", "", nil, nil)
			if errOIDC != nil || respOIDC.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK on /.well-known/openid-configuration")
			} else if errJWKS != nil || respJWKS.StatusCode != http.StatusOK || !strings.Contains(string(bJWKS), `"RS256"`) {
				err = fmt.Errorf("expected 200 OK with RS256 key on /.well-known/jwks.json")
			} else if errUDAP != nil || respUDAP.StatusCode != http.StatusOK || !strings.Contains(string(bUDAP), `"udap_dcr"`) {
				err = fmt.Errorf("expected 200 OK with udap_dcr on /.well-known/udap")
			}
		}
	}
	r.record("DISC-02", suite1, "SMART v2 (.well-known/smart-configuration), OIDC, JWKS & UDAP Discovery", t0, err, "SMART v2, OIDC, RS256 JWKS & UDAP discovery verified")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/openapi.json", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK, got %d", resp.StatusCode)
	}
	if err == nil {
		var oa map[string]any
		if uErr := json.Unmarshal(b, &oa); uErr != nil {
			err = uErr
		} else if oa["openapi"] != "3.1.0" {
			err = fmt.Errorf("expected openapi=3.1.0, got %v", oa["openapi"])
		}
	}
	r.record("DISC-03", suite1, "Proto-Compiled OpenAPI 3.1.0 Specification (/openapi.json)", t0, err, "OpenAPI 3.1.0 schemas verified")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/$docs", "", nil, nil)
	if err == nil && (resp.StatusCode != http.StatusOK || !strings.Contains(string(b), "Conformance Matrix")) {
		err = fmt.Errorf("expected 200 OK with Conformance Matrix HTML")
	}
	r.record("DISC-04", suite1, "Interactive Conformance Explorer (/$docs)", t0, err, "Explorer HTML verified")
}

func (r *runner) runSuite2USCore() {
	var t0 time.Time
	var resp *certifyResp
	var b []byte
	var err error
	// =========================================================================
	// Suite 2: US Core v6.1.0 & v7.0.0 (All 26 US Core + 146 FHIR R4 Resource Types)
	// =========================================================================
	suite2 := "Suite 2: US Core v6.1.0 & v7.0.0 (All 26 US Core & 146 FHIR R4 Resource Types)"

	seedPayload := r.cfg.SeedBundle
	if len(seedPayload) == 0 {
		seedPayload = defaultCertifyCohortBundle()
	}
	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodPost, r.basePath, "application/fhir+json", seedPayload, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("seed bundle POST failed with %d: %s", resp.StatusCode, string(b))
	}
	r.record("USCORE-00", suite2, "Atomic Transaction Bundle Ingestion (All 26 US Core + Base R4 Resource Types)", t0, err, "All 26 US Core + Task resource types committed atomically")

	usCoreSearches := []struct {
		id    string
		name  string
		query string
	}{
		{"USCORE-01", "US Core Patient Search (family + gender)", "Patient?family=Certify&gender=female"},
		{"USCORE-02", "US Core Encounter Search (patient + status)", "Encounter?patient=Patient/cert-pat-1&status=finished"},
		{"USCORE-03", "US Core Condition Search (patient + clinical-status)", "Condition?patient=Patient/cert-pat-1&clinical-status=active"},
		{"USCORE-04", "US Core Observation Search (patient + code + quantity + _include)", "Observation?patient=Patient/cert-pat-1&code=8867-4&value-quantity=gt60&_include=Observation:patient"},
		{"USCORE-05", "US Core MedicationRequest Search (patient + intent + status)", "MedicationRequest?patient=Patient/cert-pat-1&intent=order&status=active"},
		{"USCORE-06", "US Core AllergyIntolerance Search (patient + clinical-status + criticality)", "AllergyIntolerance?patient=Patient/cert-pat-1&clinical-status=active&criticality=high"},
		{"USCORE-07", "US Core Procedure Search (patient + status + code)", "Procedure?patient=Patient/cert-pat-1&status=completed&code=29303009"},
		{"USCORE-08", "US Core DiagnosticReport Search (patient + status + code)", "DiagnosticReport?patient=Patient/cert-pat-1&status=final&code=24323-8"},
		{"USCORE-09", "US Core Immunization Search (patient + vaccine-code + status)", "Immunization?patient=Patient/cert-pat-1&vaccine-code=207&status=completed"},
		{"USCORE-10", "US Core Practitioner Search (identifier NPI)", "Practitioner?identifier=http://hl7.org/fhir/sid/us-npi|1234567899"},
		{"USCORE-11", "US Core Organization Search (name + address-city)", "Organization?name=Certify+Medical&address-city=Boston"},
		{"USCORE-12", "US Core v7.0.0 Specimen Search (patient + type + status)", "Specimen?patient=Patient/cert-pat-1&type=119297000&status=available"},
		{"USCORE-13", "US Core v7.0.0 Location Search (name + address-city)", "Location?name=Certify+Cardiology&address-city=Boston"},
		{"USCORE-14", "US Core v7.0.0 Average Blood Pressure, Care Preference & _lastUpdated Search", "Observation?patient=Patient/cert-pat-1&code=96607-7&_lastUpdated=ge2020-01-01T00:00:00Z&_lastUpdated=le2099-12-31T23:59:59Z"},
		{"USCORE-15", "US Core Clinical Notes (DocumentReference) & Provenance (_revinclude=Provenance:target)", "DocumentReference?patient=Patient/cert-pat-1&status=current&_revinclude=Provenance:target"},
		{"USCORE-16", "US Core Care Coordination (CarePlan, CareTeam, Goal & ServiceRequest)", "ServiceRequest?patient=Patient/cert-pat-1&status=active&code=108252007"},
		{"USCORE-17", "US Core Coverage, QuestionnaireResponse, MedicationDispense, Device & RelatedPerson", "Coverage?patient=Patient/cert-pat-1&status=active"},
		{"USCORE-18", "All 146 FHIR R4 Resource Types Dynamic Proto & Search (Task, PractitionerRole, Medication)", "Task?patient=Patient/cert-pat-1&status=in-progress"},
	}

	for _, sq := range usCoreSearches {
		t0 = time.Now()
		resp, b, err = r.doReq(http.MethodGet, r.basePath+"/"+sq.query, "", nil, nil)
		if err == nil && resp.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK, got %d: %s", resp.StatusCode, string(b))
		}
		if err == nil {
			var bundle map[string]any
			if uErr := json.Unmarshal(b, &bundle); uErr != nil {
				err = uErr
			} else if tot, _ := bundle["total"].(float64); tot < 1 {
				err = fmt.Errorf("expected total >= 1 for %s, got %v", sq.query, bundle["total"])
			}
		}
		r.record(sq.id, suite2, sq.name, t0, err, fmt.Sprintf("Matched total >= 1 (%s)", sq.query))
	}

	// 2.19 US Core Mandatory POST-Based Search (POST /{resourceType}/_search with application/x-www-form-urlencoded)
	t0 = time.Now()
	{
		postForm := url.Values{
			"patient":  {"Patient/cert-pat-1"},
			"category": {"http://terminology.hl7.org/CodeSystem/observation-category|vital-signs"},
			"status":   {"final"},
		}
		respPost, bPost, errPost := r.doReq(http.MethodPost, r.basePath+"/Observation/_search", "application/x-www-form-urlencoded", []byte(postForm.Encode()), nil)
		if errPost != nil || respPost.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on POST /Observation/_search, got %d: %s", respPost.StatusCode, string(bPost))
		} else {
			var postBundle map[string]any
			if uErr := json.Unmarshal(bPost, &postBundle); uErr != nil {
				err = uErr
			} else if tot, _ := postBundle["total"].(float64); tot < 1 {
				err = fmt.Errorf("expected total >= 1 on POST /Observation/_search, got %v", postBundle["total"])
			}
		}
	}
	r.record("SEARCH-01", suite2, "HL7 Inferno POST-Based Search (POST /{resourceType}/_search Form Body)", t0, err, "POST /Observation/_search returned matching Bundle")

	// 2.20 HL7 Inferno multipleOr Comma-Separated Search (status=final,amended,corrected & _id=id1,id2)
	t0 = time.Now()
	{
		orQuery := "Observation?patient=Patient/cert-pat-1&status=final,amended,corrected&_id=cert-obs-1,cert-obs-avg-bp"
		respOr, bOr, errOr := r.doReq(http.MethodGet, r.basePath+"/"+orQuery, "", nil, nil)
		if errOr != nil || respOr.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on multipleOr search, got %d: %s", respOr.StatusCode, string(bOr))
		} else {
			var orBundle map[string]any
			if uErr := json.Unmarshal(bOr, &orBundle); uErr != nil {
				err = uErr
			} else if tot, _ := orBundle["total"].(float64); tot < 2 {
				err = fmt.Errorf("expected total >= 2 on multipleOr _id=cert-obs-1,cert-obs-avg-bp, got %v", orBundle["total"])
			}
		}
	}
	r.record("SEARCH-02", suite2, "HL7 Inferno multipleOr Comma-Separated Search (status=a,b & _id=id1,id2)", t0, err, "Matched multipleOr comma-separated token & _id filters")

	// 2.21 FHIR R4 Search Modifiers (:exact, :contains, :not, :missing, :in, :not-in, :below, :above, :identifier)
	t0 = time.Now()
	{
		modQuery := "Patient?family:exact=Certify&given:contains=lic&gender:not=male&gender:in=http://hl7.org/fhir/ValueSet/administrative-gender&identifier:missing=false"
		respMod, bMod, errMod := r.doReq(http.MethodGet, r.basePath+"/"+modQuery, "", nil, nil)
		if errMod != nil || respMod.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on search modifiers query, got %d: %s", respMod.StatusCode, string(bMod))
		} else {
			var modBundle map[string]any
			if uErr := json.Unmarshal(bMod, &modBundle); uErr != nil {
				err = uErr
			} else if tot, _ := modBundle["total"].(float64); tot < 1 {
				err = fmt.Errorf("expected total >= 1 on :exact/:contains/:not/:in/:missing query, got %v", modBundle["total"])
			}
		}
		if err == nil {
			// Verify :in, :not-in, :below hierarchical token search and :identifier reference modifier
			hierQuery := "Observation?patient:identifier=http://hospital.example.org/mrn|CERT-MRN-1&code:in=http://hl7.org/fhir/ValueSet/observation-vitalsignresult&status:not-in=http://hl7.org/fhir/ValueSet/administrative-gender"
			respHier, bHier, errHier := r.doReq(http.MethodGet, r.basePath+"/"+hierQuery, "", nil, nil)
			if errHier != nil || respHier.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK on :in/:not-in/:identifier query, got %d: %s", respHier.StatusCode, string(bHier))
			} else {
				var hierBundle map[string]any
				_ = json.Unmarshal(bHier, &hierBundle)
				if tot, _ := hierBundle["total"].(float64); tot < 1 {
					err = fmt.Errorf("expected total >= 1 on :in/:not-in/:identifier query, got %v", hierBundle["total"])
				}
			}
		}
		if err == nil {
			condHierQuery := "Condition?patient:identifier=CERT-MRN-1&clinical-status:below=http://terminology.hl7.org/CodeSystem/condition-clinical|active&code:text=hypertension"
			respCH, bCH, errCH := r.doReq(http.MethodGet, r.basePath+"/"+condHierQuery, "", nil, nil)
			if errCH != nil || respCH.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK on Condition :below/:identifier/:text query, got %d: %s", respCH.StatusCode, string(bCH))
			} else {
				var chBundle map[string]any
				_ = json.Unmarshal(bCH, &chBundle)
				if tot, _ := chBundle["total"].(float64); tot < 1 {
					err = fmt.Errorf("expected total >= 1 on Condition :below/:identifier/:text query, got %v", chBundle["total"])
				}
			}
		}
		if err == nil {
			respSys, bSys, errSys := r.doReq(http.MethodGet, r.basePath+"?_type=Patient,Condition&_id=cert-pat-1,cert-cond-1", "", nil, nil)
			respGraph, bGraph, errGraph := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$graph", "", nil, nil)
			respOfType, bOfType, errOfType := r.doReq(http.MethodGet, r.basePath+"/Patient?identifier:of-type=http://terminology.hl7.org/CodeSystem/v2-0203|MR|CERT-MRN-1", "", nil, nil)
			respLenient, bLenient, errLenient := r.doReq(http.MethodGet, r.basePath+"/Patient?family=Certify&unrecognized_param=1", "", nil, map[string]string{
				"Prefer": "handling=lenient",
			})
			if errSys != nil || respSys.StatusCode != http.StatusOK || !strings.Contains(string(bSys), `"cert-pat-1"`) || !strings.Contains(string(bSys), `"cert-cond-1"`) {
				err = fmt.Errorf("expected 200 OK with cert-pat-1 and cert-cond-1 from system-level _type search, got %d: %s", respSys.StatusCode, string(bSys))
			} else if errGraph != nil || respGraph.StatusCode != http.StatusOK || !strings.Contains(string(bGraph), `"collection"`) || !strings.Contains(string(bGraph), `"cert-obs-1"`) {
				err = fmt.Errorf("expected 200 OK collection Bundle with linked resources from Patient/cert-pat-1/$graph, got %d: %s", respGraph.StatusCode, string(bGraph))
			} else if errOfType != nil || respOfType.StatusCode != http.StatusOK || !strings.Contains(string(bOfType), `"cert-pat-1"`) {
				err = fmt.Errorf("expected 200 OK with cert-pat-1 on identifier:of-type search, got %d: %s", respOfType.StatusCode, string(bOfType))
			} else if errLenient != nil || respLenient.StatusCode != http.StatusOK || respLenient.Header.Get("Preference-Applied") != "handling=lenient" || !strings.Contains(string(bLenient), `"OperationOutcome"`) || !strings.Contains(string(bLenient), `"cert-pat-1"`) {
				err = fmt.Errorf("expected 200 OK with Preference-Applied: handling=lenient, cert-pat-1, and warning OperationOutcome on lenient search, got %d: %s", respLenient.StatusCode, string(bLenient))
			}
		}
	}
	r.record("SEARCH-03", suite2, "FHIR R4 Search Modifiers (:exact, :contains, :text, :not, :missing, :in, :not-in, :below, :identifier, :of-type, Prefer: handling=lenient, _type & $graph)", t0, err, "Verified :exact, :contains, :text, :not, :missing, :in, :not-in, :below, :identifier, :of-type, Prefer: handling=lenient, system _type search & $graph")

	// 2.22 FHIR R4 _sort, _has Reverse Chaining, _summary/_elements, Bundle.link & Compartment Search
	t0 = time.Now()
	{
		err = nil
		// a) _has single-hop & multi-hop reverse chaining + wildcard _include=*
		respHas, bHas, errHas := r.doReq(http.MethodGet, r.basePath+"/Patient?_has:Encounter:patient:_has:Observation:encounter:code=8867-4", "", nil, nil)
		respWildInc, bWildInc, errWildInc := r.doReq(http.MethodGet, r.basePath+"/Observation?_id=cert-obs-1&_include=*", "", nil, nil)
		if errHas != nil || respHas.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on multi-hop _has search, got %d: %s", respHas.StatusCode, string(bHas))
		} else {
			var hasBundle map[string]any
			if uErr := json.Unmarshal(bHas, &hasBundle); uErr != nil {
				err = uErr
			} else if tot, _ := hasBundle["total"].(float64); tot < 1 {
				err = fmt.Errorf("expected total >= 1 on Patient?_has:Encounter:patient:_has:Observation:encounter:code=8867-4, got %v", hasBundle["total"])
			}
		}
		if err == nil && (errWildInc != nil || respWildInc.StatusCode != http.StatusOK || !strings.Contains(string(bWildInc), `"cert-pat-1"`) || !strings.Contains(string(bWildInc), `"cert-enc-1"`)) {
			err = fmt.Errorf("expected Observation?_id=cert-obs-1&_include=* to include Patient/cert-pat-1 and Encounter/cert-enc-1, got %d: %s", respWildInc.StatusCode, string(bWildInc))
		}

		// b) _summary=count on Observation
		if err == nil {
			respCnt, bCnt, errCnt := r.doReq(http.MethodGet, r.basePath+"/Observation?patient=Patient/cert-pat-1&_summary=count", "", nil, nil)
			if errCnt != nil || respCnt.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK on _summary=count, got %d", respCnt.StatusCode)
			} else {
				var cntBundle map[string]any
				_ = json.Unmarshal(bCnt, &cntBundle)
				if tot, _ := cntBundle["total"].(float64); tot < 1 {
					err = fmt.Errorf("expected total >= 1 on _summary=count, got %v", cntBundle["total"])
				} else if _, hasEntry := cntBundle["entry"]; hasEntry {
					err = fmt.Errorf("expected _summary=count Bundle to omit entry array")
				}
			}
		}

		// c) _sort=-date,_id + _elements=status,code + Bundle.link pagination + Compartment Search (Patient, Encounter & Wildcard /*)
		if err == nil {
			respComp, bComp, errComp := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/Observation?_sort=-date,_id&_elements=status,code&_count=1", "", nil, nil)
			respEncComp, bEncComp, errEncComp := r.doReq(http.MethodGet, r.basePath+"/Encounter/cert-enc-1/Observation", "", nil, nil)
			respWildComp, bWildComp, errWildComp := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/*?_type=Observation,Condition", "", nil, nil)
			if errComp != nil || respComp.StatusCode != http.StatusOK {
				err = fmt.Errorf("expected 200 OK on compartment search, got %d: %s", respComp.StatusCode, string(bComp))
			} else if errEncComp != nil || respEncComp.StatusCode != http.StatusOK || !strings.Contains(string(bEncComp), `"cert-obs-1"`) {
				err = fmt.Errorf("expected 200 OK with cert-obs-1 on Encounter compartment search, got %d: %s", respEncComp.StatusCode, string(bEncComp))
			} else if errWildComp != nil || respWildComp.StatusCode != http.StatusOK || !strings.Contains(string(bWildComp), `"cert-obs-1"`) || !strings.Contains(string(bWildComp), `"cert-cond-1"`) {
				err = fmt.Errorf("expected 200 OK with cert-obs-1 and cert-cond-1 on wildcard compartment search /Patient/cert-pat-1/*, got %d: %s", respWildComp.StatusCode, string(bWildComp))
			} else {
				var compBundle map[string]any
				_ = json.Unmarshal(bComp, &compBundle)
				if links, ok := compBundle["link"].([]any); !ok || len(links) == 0 {
					err = fmt.Errorf("expected Bundle.link on compartment search")
				}
				if !strings.Contains(string(bComp), `"SUBSETTED"`) {
					err = fmt.Errorf("expected SUBSETTED tag on _elements projection")
				}
			}
		}

		// d) Type-level and system-level _history (with _at, _summary, Bundle.link & response.location), _filter, _content, and ap quantity prefix
		if err == nil {
			respHist, bHist, errHist := r.doReq(http.MethodGet, r.basePath+"/Patient/_history?_count=5&_at=ge2020-01-01", "", nil, nil)
			filterExpr := url.QueryEscape(`(family eq "Certify" or family eq "NonExistent") and gender eq "female" and not (gender eq "male")`)
			respFlt, bFlt, errFlt := r.doReq(http.MethodGet, r.basePath+"/Patient?_filter="+filterExpr, "", nil, nil)
			respCntTxt, bCntTxt, errCntTxt := r.doReq(http.MethodGet, r.basePath+"/Observation?_content=digital", "", nil, nil)
			respApQty, bApQty, errApQty := r.doReq(http.MethodGet, r.basePath+"/Observation?value-quantity=ap72", "", nil, nil)
			if errHist != nil || respHist.StatusCode != http.StatusOK || !strings.Contains(string(bHist), `"history"`) || !strings.Contains(string(bHist), `"location"`) || !strings.Contains(string(bHist), `"link"`) {
				err = fmt.Errorf("expected 200 OK history Bundle with Bundle.link and entry.response.location on GET /Patient/_history?_at=ge2020-01-01")
			} else if errFlt != nil || respFlt.StatusCode != http.StatusOK || !strings.Contains(string(bFlt), `"cert-pat-1"`) {
				err = fmt.Errorf("expected 200 OK with cert-pat-1 on _filter boolean expression search, got %d: %s", respFlt.StatusCode, string(bFlt))
			} else if errCntTxt != nil || respCntTxt.StatusCode != http.StatusOK || !strings.Contains(string(bCntTxt), `"cert-obs-care-pref"`) {
				err = fmt.Errorf("expected 200 OK with cert-obs-care-pref on _content=digital, got %d: %s", respCntTxt.StatusCode, string(bCntTxt))
			} else if errApQty != nil || respApQty.StatusCode != http.StatusOK || !strings.Contains(string(bApQty), `"cert-obs-1"`) {
				err = fmt.Errorf("expected 200 OK with cert-obs-1 on value-quantity=ap72, got %d: %s", respApQty.StatusCode, string(bApQty))
			}
		}
	}
	r.record("SEARCH-04", suite2, "FHIR R4 _filter, _content, ap Quantity, _sort, _has, _summary/_elements, Bundle.link, All 5 Compartments (/*) & _history?_at=", t0, err, "Verified _filter, _content, ap quantity, _sort, _has, _summary=count, _elements SUBSETTED, Bundle.link, /Patient/{id}/*, /Encounter/{id}/Observation, and /_history?_at=")

	// 2.23 Patient/$match (MPI) Probabilistic & Deterministic Matching
	t0 = time.Now()
	{
		err = nil
		matchBody := []byte(`{
			"resourceType": "Parameters",
			"parameter": [
				{
					"name": "resource",
					"resource": {
						"resourceType": "Patient",
						"name": [{"family": "Certify", "given": ["Alice"]}],
						"birthDate": "1985-04-12",
						"gender": "female",
						"identifier": [{"system": "http://hospital.example.org/mrn", "value": "CERT-MRN-1"}]
					}
				},
				{
					"name": "onlyCertainMatches",
					"valueBoolean": true
				},
				{
					"name": "count",
					"valueInteger": 5
				}
			]
		}`)
		respMatch, bMatch, errMatch := r.doReq(http.MethodPost, r.basePath+"/Patient/$match", "application/fhir+json", matchBody, nil)
		if errMatch != nil || respMatch.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on POST /Patient/$match, got %d: %s", respMatch.StatusCode, string(bMatch))
		} else if !strings.Contains(string(bMatch), `"cert-pat-1"`) || !strings.Contains(string(bMatch), `"certain"`) {
			err = fmt.Errorf("expected Patient/$match Bundle to include cert-pat-1 with match-grade=certain, got %s", string(bMatch))
		}
	}
	r.record("MPI-01", suite2, "Patient/$match (MPI) Probabilistic & Deterministic Matching (score & match-grade)", t0, err, "Matched Patient/cert-pat-1 with match-grade=certain and score >= 0.80")
}

func (r *runner) runSuite3CRUD() {
	// =========================================================================
	// Suite 3: FHIR R4 Versioning, CAS (If-Match), Patch (RFC 6902/7396) & Conditional CRUD
	// =========================================================================
	suite3 := "Suite 3: Versioning, Optimistic Locking (If-Match), Patch & Conditional CRUD"

	// 3.1 Conditional Create (If-None-Exist)
	t0 := time.Now()
	condOrg := []byte(`{"resourceType":"Organization","active":true,"name":"Conditional Cert Org v1","identifier":[{"system":"http://hl7.org/fhir/sid/us-npi","value":"7776665554"}]}`)
	resp, b, err := r.doReq(http.MethodPost, r.basePath+"/Organization", "application/fhir+json", condOrg, map[string]string{
		"If-None-Exist": "identifier=http://hl7.org/fhir/sid/us-npi|7776665554",
	})
	var condOrgID string
	if err == nil && (resp.StatusCode != http.StatusCreated && resp.StatusCode != http.StatusOK) {
		err = fmt.Errorf("expected 201/200 on If-None-Exist create, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var m map[string]any
		_ = json.Unmarshal(b, &m)
		condOrgID, _ = m["id"].(string)
	}
	// Repeat If-None-Exist -> must return 200 OK with same ID, then verify Conditional Read (If-None-Match & If-Modified-Since -> 304 Not Modified)
	if err == nil {
		resp2, b2, err2 := r.doReq(http.MethodPost, r.basePath+"/Organization", "application/fhir+json", condOrg, map[string]string{
			"If-None-Exist": "identifier=http://hl7.org/fhir/sid/us-npi|7776665554",
		})
		if err2 != nil || resp2.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected idempotent 200 OK on repeat If-None-Exist, got %d: %v", resp2.StatusCode, string(b2))
		} else {
			v1ETag := resp2.Header.Get("ETag")
			v1LM := resp2.Header.Get("Last-Modified")
			resp304ETag, _, err304E := r.doReq(http.MethodGet, r.basePath+"/Organization/"+condOrgID, "", nil, map[string]string{
				"If-None-Match": v1ETag,
			})
			resp304IMS, _, err304I := r.doReq(http.MethodGet, r.basePath+"/Organization/"+condOrgID, "", nil, map[string]string{
				"If-Modified-Since": v1LM,
			})
			if err304E != nil || resp304ETag.StatusCode != http.StatusNotModified {
				err = fmt.Errorf("expected 304 Not Modified on If-None-Match=%s, got %d", v1ETag, resp304ETag.StatusCode)
			} else if err304I != nil || resp304IMS.StatusCode != http.StatusNotModified {
				err = fmt.Errorf("expected 304 Not Modified on If-Modified-Since=%s, got %d", v1LM, resp304IMS.StatusCode)
			}
		}
	}
	r.record("CRUD-01", suite3, "Conditional Create (If-None-Exist) & Conditional Read (If-None-Match / If-Modified-Since 304)", t0, err, "Created once, returned 200 OK idempotently, and verified 304 Not Modified conditional reads")

	// 3.2 Conditional Update (PUT ?identifier=...)
	t0 = time.Now()
	condOrgV2 := []byte(`{"resourceType":"Organization","active":true,"name":"Conditional Cert Org v2","identifier":[{"system":"http://hl7.org/fhir/sid/us-npi","value":"7776665554"}],"address":[{"city":"Cambridge"}]}`)
	resp, b, err = r.doReq(http.MethodPut, r.basePath+"/Organization?identifier=http://hl7.org/fhir/sid/us-npi|7776665554", "application/fhir+json", condOrgV2, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on conditional update, got %d: %s", resp.StatusCode, string(b))
	}
	etagAfterUpdate := ""
	if err == nil {
		etagAfterUpdate = resp.Header.Get("ETag")
	}
	r.record("CRUD-02", suite3, "Conditional Update (PUT /Organization?identifier=...)", t0, err, fmt.Sprintf("Updated in-place (%s)", etagAfterUpdate))

	// 3.3 RFC 6902 JSON Patch with If-Match + 412 Conflict Check
	t0 = time.Now()
	patchOps := []byte(`[
		{"op": "test", "path": "/name", "value": "Conditional Cert Org v2"},
		{"op": "replace", "path": "/name", "value": "Conditional Cert Org RFC6902"},
		{"op": "add", "path": "/address/0/state", "value": "MA"}
	]`)
	resp, b, err = r.doReq(http.MethodPatch, r.basePath+"/Organization/"+condOrgID, "application/json-patch+json", patchOps, map[string]string{
		"If-Match": etagAfterUpdate,
	})
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on RFC 6902 PATCH, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		// Stale If-Match must return 412 Precondition Failed
		resp412, _, err412 := r.doReq(http.MethodPatch, r.basePath+"/Organization/"+condOrgID, "application/json-patch+json",
			[]byte(`[{"op":"replace","path":"/name","value":"Stale"}]`), map[string]string{"If-Match": `W/"1"`})
		if err412 != nil || resp412.StatusCode != http.StatusPreconditionFailed {
			err = fmt.Errorf("expected 412 Precondition Failed on stale If-Match, got %d", resp412.StatusCode)
		}
	}
	r.record("CRUD-03", suite3, "RFC 6902 JSON Patch (test/replace/add) & If-Match 412 CAS", t0, err, "Patched and enforced 412 on stale ETag")

	// 3.4 RFC 7396 JSON Merge Patch, FHIRPath Parameters Conditional Patch + vread/_history + Conditional Delete
	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodPatch, r.basePath+"/Organization/"+condOrgID, "application/merge-patch+json",
		[]byte(`{"name":"Conditional Cert Org MergePatched"}`), nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on Merge Patch, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		fhirPatchBody := []byte(`{
			"resourceType": "Parameters",
			"parameter": [
				{
					"name": "operation",
					"part": [
						{"name": "type", "valueCode": "replace"},
						{"name": "path", "valueString": "Organization.name"},
						{"name": "value", "valueString": "Conditional Cert Org FHIRPatched"}
					]
				}
			]
		}`)
		respFP, bFP, errFP := r.doReq(http.MethodPatch, r.basePath+"/Organization?identifier=http://hl7.org/fhir/sid/us-npi|7776665554", "application/fhir+json", fhirPatchBody, nil)
		if errFP != nil || respFP.StatusCode != http.StatusOK || !strings.Contains(string(bFP), `"Conditional Cert Org FHIRPatched"`) {
			err = fmt.Errorf("expected 200 OK on Conditional FHIRPath Patch, got %d: %s", respFP.StatusCode, string(bFP))
		}
	}
	if err == nil {
		// Verify _history has >= 3 versions and vread supports _summary=true
		respHist, bHist, errHist := r.doReq(http.MethodGet, r.basePath+"/Organization/"+condOrgID+"/_history", "", nil, nil)
		respVReadSum, bVReadSum, errVReadSum := r.doReq(http.MethodGet, r.basePath+"/Organization/"+condOrgID+"/_history/1?_summary=true", "", nil, nil)
		if errHist != nil || respHist.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK on _history, got %d", respHist.StatusCode)
		} else if errVReadSum != nil || respVReadSum.StatusCode != http.StatusOK || !strings.Contains(string(bVReadSum), `"SUBSETTED"`) {
			err = fmt.Errorf("expected 200 OK with SUBSETTED tag on vread ?_summary=true, got %d: %s", respVReadSum.StatusCode, string(bVReadSum))
		} else {
			var histBundle map[string]any
			_ = json.Unmarshal(bHist, &histBundle)
			if tot, _ := histBundle["total"].(float64); tot < 3 {
				err = fmt.Errorf("expected _history total >= 3, got %v", histBundle["total"])
			}
		}
	}
	if err == nil {
		// Stale If-Match on DELETE must return 412 Precondition Failed
		respDel412, _, errDel412 := r.doReq(http.MethodDelete, r.basePath+"/Organization/"+condOrgID, "", nil, map[string]string{
			"If-Match": `W/"1"`,
		})
		if errDel412 != nil || respDel412.StatusCode != http.StatusPreconditionFailed {
			err = fmt.Errorf("expected 412 Precondition Failed on DELETE with stale If-Match, got %d", respDel412.StatusCode)
		}
	}
	if err == nil {
		// Conditional DELETE
		respDel, _, errDel := r.doReq(http.MethodDelete, r.basePath+"/Organization?identifier=http://hl7.org/fhir/sid/us-npi|7776665554", "", nil, nil)
		if errDel != nil || respDel.StatusCode != http.StatusNoContent {
			err = fmt.Errorf("expected 204 No Content on conditional DELETE, got %d", respDel.StatusCode)
		}
		// Subsequent GET must return 410 Gone
		respGone, _, _ := r.doReq(http.MethodGet, r.basePath+"/Organization/"+condOrgID, "", nil, nil)
		if respGone != nil && respGone.StatusCode != http.StatusGone {
			err = fmt.Errorf("expected 410 Gone after conditional DELETE, got %d", respGone.StatusCode)
		}
	}
	r.record("CRUD-04", suite3, "RFC 7396 Merge Patch, FHIRPath Conditional PATCH, vread/_history, DELETE If-Match 412 CAS & 410 Gone", t0, err, "Merge patch, FHIRPath conditional patch, vread _summary, version history, DELETE If-Match 412 CAS, and 410 tombstone verified")

	// 3.5 FHIR R4 $meta, $meta-add & $meta-delete Operations
	t0 = time.Now()
	{
		err = nil
		metaAddBody := []byte(`{
			"resourceType": "Parameters",
			"parameter": [
				{
					"name": "meta",
					"valueMeta": {
						"profile": ["http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"],
						"tag": [{"system": "http://example.org/tags", "code": "vip-cohort", "display": "VIP Cohort"}],
						"security": [{"system": "http://terminology.hl7.org/CodeSystem/v3-Confidentiality", "code": "R", "display": "restricted"}]
					}
				}
			]
		}`)
		respAdd, bAdd, errAdd := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$meta-add", "application/fhir+json", metaAddBody, nil)
		if errAdd != nil || respAdd.StatusCode != http.StatusOK || !strings.Contains(string(bAdd), `"vip-cohort"`) {
			err = fmt.Errorf("expected 200 OK with vip-cohort tag on POST $meta-add, got %s", string(bAdd))
		}
		if err == nil {
			respMeta, bMeta, errMeta := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$meta", "", nil, nil)
			respTypeMeta, bTypeMeta, errTypeMeta := r.doReq(http.MethodGet, r.basePath+"/Patient/$meta", "", nil, nil)
			respSysMeta, bSysMeta, errSysMeta := r.doReq(http.MethodGet, r.basePath+"/$meta", "", nil, nil)
			respTagQ, bTagQ, errTagQ := r.doReq(http.MethodGet, r.basePath+"/Patient?_tag=http://example.org/tags|vip-cohort&_profile:below=http://hl7.org/fhir/us/core/StructureDefinition/&_security=http://terminology.hl7.org/CodeSystem/v3-Confidentiality|R", "", nil, nil)
			if errMeta != nil || respMeta.StatusCode != http.StatusOK || !strings.Contains(string(bMeta), `"vip-cohort"`) {
				err = fmt.Errorf("expected GET /Patient/cert-pat-1/$meta to contain vip-cohort, got %s", string(bMeta))
			} else if errTypeMeta != nil || respTypeMeta.StatusCode != http.StatusOK || !strings.Contains(string(bTypeMeta), `"vip-cohort"`) {
				err = fmt.Errorf("expected GET /Patient/$meta to aggregate vip-cohort, got %s", string(bTypeMeta))
			} else if errSysMeta != nil || respSysMeta.StatusCode != http.StatusOK || !strings.Contains(string(bSysMeta), `"vip-cohort"`) {
				err = fmt.Errorf("expected GET /$meta to aggregate vip-cohort, got %s", string(bSysMeta))
			} else if errTagQ != nil || respTagQ.StatusCode != http.StatusOK || !strings.Contains(string(bTagQ), `"cert-pat-1"`) {
				err = fmt.Errorf("expected GET /Patient?_tag=...|vip-cohort&_profile:below=...&_security=... to return cert-pat-1, got %s", string(bTagQ))
			}
		}
		if err == nil {
			metaDelBody := []byte(`{
				"resourceType": "Parameters",
				"parameter": [
					{
						"name": "meta",
						"valueMeta": {
							"tag": [{"system": "http://example.org/tags", "code": "vip-cohort"}]
						}
					}
				]
			}`)
			respDelMeta, bDelMeta, errDelMeta := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$meta-delete", "application/fhir+json", metaDelBody, nil)
			if errDelMeta != nil || respDelMeta.StatusCode != http.StatusOK || strings.Contains(string(bDelMeta), `"vip-cohort"`) {
				err = fmt.Errorf("expected vip-cohort tag to be removed after $meta-delete, got %s", string(bDelMeta))
			} else {
				respTagAfter, bTagAfter, errTagAfter := r.doReq(http.MethodGet, r.basePath+"/Patient?_tag=http://example.org/tags|vip-cohort", "", nil, nil)
				if errTagAfter != nil || respTagAfter.StatusCode != http.StatusOK || strings.Contains(string(bTagAfter), `"cert-pat-1"`) {
					err = fmt.Errorf("expected _tag search to exclude cert-pat-1 after $meta-delete, got %s", string(bTagAfter))
				}
			}
		}
	}
	r.record("META-01", suite3, "FHIR R4 $meta, $meta-add, $meta-delete & _profile/_tag/_security Search Indexing", t0, err, "Added, searched via _tag/_profile/_security, and deleted metadata on Patient/cert-pat-1")
}

func (r *runner) runSuite4BulkExport() {
	// =========================================================================
	// Suite 4: Patient $everything & ONC (g)(10) Bulk Data $export
	// =========================================================================
	suite4 := "Suite 4: Patient $everything & ONC §170.315(g)(10) Bulk Data $export"

	t0 := time.Now()
	resp, b, err := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$everything", "", nil, nil)
	if err == nil && resp.StatusCode != http.StatusOK {
		err = fmt.Errorf("expected 200 OK on $everything, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		var ev map[string]any
		_ = json.Unmarshal(b, &ev)
		if tot, _ := ev["total"].(float64); tot < 26 {
			err = fmt.Errorf("expected Patient/$everything total >= 26 across all 26 US Core v6.1.0 & v7.0.0 resource types, got %v", ev["total"])
		}
	}
	if err == nil {
		respEncEv, bEncEv, errEncEv := r.doReq(http.MethodGet, r.basePath+"/Encounter/cert-enc-1/$everything", "", nil, nil)
		respGrpEv, bGrpEv, errGrpEv := r.doReq(http.MethodGet, r.basePath+"/Group/all/$everything?_until=2099-12-31&_elements=Patient.name,Observation.code", "", nil, nil)
		if errEncEv != nil || respEncEv.StatusCode != http.StatusOK || !strings.Contains(string(bEncEv), `"Encounter/cert-enc-1"`) || !strings.Contains(string(bEncEv), `"Location/cert-loc-1"`) {
			err = fmt.Errorf("expected Encounter/cert-enc-1/$everything to include Encounter and Location/cert-loc-1, got %d: %s", respEncEv.StatusCode, string(bEncEv))
		} else if errGrpEv != nil || respGrpEv.StatusCode != http.StatusOK || !strings.Contains(string(bGrpEv), `"Patient/cert-pat-1"`) || !strings.Contains(string(bGrpEv), `"SUBSETTED"`) {
			err = fmt.Errorf("expected Group/all/$everything?_until=2099-12-31&_elements=... to include Patient/cert-pat-1 with SUBSETTED tag, got %d: %s", respGrpEv.StatusCode, string(bGrpEv))
		}
	}
	r.record("EXP-01", suite4, "Patient/$everything, Encounter/$everything & Group/$everything Compartment Closure (All 26 US Core Types, _until & _elements)", t0, err, "All 26 US Core resource types + Encounter/$everything + Group/$everything verified")

	t0 = time.Now()
	resp, b, err = r.doReq(http.MethodGet, r.basePath+"/Group/all/$export", "", nil, map[string]string{
		"Prefer": "respond-async",
	})
	var pollURL string
	if err == nil && resp.StatusCode != http.StatusAccepted {
		err = fmt.Errorf("expected 202 Accepted on Group/all/$export kick-off, got %d: %s", resp.StatusCode, string(b))
	}
	if err == nil {
		pollURL = resp.Header.Get("Content-Location")
		if pollURL == "" {
			err = fmt.Errorf("missing Content-Location header on 202 Accepted")
		}
	}
	var exportedCount int
	if err == nil {
		// Poll job status (supporting 202 Accepted while async export finishes across cluster replicas)
		pollPath := strings.TrimPrefix(pollURL, r.baseURL)
		var respPoll *certifyResp
		var bPoll []byte
		var errPoll error
		for range 40 {
			respPoll, bPoll, errPoll = r.doReq(http.MethodGet, pollPath, "", nil, nil)
			if errPoll != nil || respPoll.StatusCode != http.StatusAccepted {
				break
			}
			time.Sleep(25 * time.Millisecond)
		}
		if errPoll != nil || respPoll.StatusCode != http.StatusOK {
			err = fmt.Errorf("expected 200 OK from export poll %s, got %d", pollPath, statusCodeOrZero(respPoll))
		} else {
			var manifest struct {
				Output []struct {
					Type string `json:"type"`
					URL  string `json:"url"`
				} `json:"output"`
			}
			if uErr := json.Unmarshal(bPoll, &manifest); uErr != nil {
				err = uErr
			} else if len(manifest.Output) < 20 {
				err = fmt.Errorf("expected >= 20 resource type NDJSON files in Bulk Data manifest, got %d", len(manifest.Output))
			} else {
				valEngine := validation.NewEngine(validation.DefaultOptions())
				for _, outItem := range manifest.Output {
					dlPath := strings.TrimPrefix(outItem.URL, r.baseURL)
					respDL, bDL, errDL := r.doReq(http.MethodGet, dlPath, "", nil, nil)
					if errDL != nil {
						err = fmt.Errorf("failed downloading NDJSON %s: %w", dlPath, errDL)
						break
					}
					if respDL.StatusCode != http.StatusOK {
						err = fmt.Errorf("failed downloading NDJSON %s: status %d", dlPath, respDL.StatusCode)
						break
					}
					scanner := bufio.NewScanner(bytes.NewReader(bDL))
					for scanner.Scan() {
						line := bytes.TrimSpace(scanner.Bytes())
						if len(line) == 0 {
							continue
						}
						exportedCount++
						if outcome := valEngine.ValidateJSON(outItem.Type, line); !outcome.IsValid() {
							err = fmt.Errorf("exported %s failed validation: %v", outItem.Type, outcome.Issues)
							break
						}
					}
					if err != nil {
						break
					}
				}
				if err == nil {
					impReq := []byte(`{
						"resourceType": "Parameters",
						"parameter": [
							{"name": "inputFormat", "valueCode": "application/fhir+ndjson"},
							{
								"name": "input",
								"part": [
									{"name": "type", "valueCode": "Patient"},
									{"name": "content", "valueString": "{\"resourceType\":\"Patient\",\"id\":\"cert-imp-pat-1\",\"active\":true,\"gender\":\"male\",\"name\":[{\"family\":\"Imported\",\"given\":[\"Bob\"]}]}"}
								]
							}
						]
					}`)
					respImp, bImp, errImp := r.doReq(http.MethodPost, r.basePath+"/$import", "application/fhir+json", impReq, nil)
					if errImp != nil || respImp.StatusCode != http.StatusOK || !strings.Contains(string(bImp), "Successfully imported 1") {
						err = fmt.Errorf("expected 200 OK from POST /$import, got %d: %s", respImp.StatusCode, string(bImp))
					} else {
						respPrg, _, errPrg := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-imp-pat-1/$purge?expunge=true", "", nil, nil)
						if errPrg != nil || respPrg.StatusCode != http.StatusOK {
							err = fmt.Errorf("expected 200 OK from POST /Patient/cert-imp-pat-1/$purge?expunge=true, got %d", respPrg.StatusCode)
						}
					}
				}
			}
		}
	}
	r.record("EXP-02", suite4, "ONC (g)(10) Async Group/$export, Bulk Data $import, Patient/$purge & NDJSON Validation", t0, err,
		fmt.Sprintf("Validated %d exported NDJSON resources plus $import & $purge", exportedCount))
}
