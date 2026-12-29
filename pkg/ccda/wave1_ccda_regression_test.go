package ccda_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/pkg/ccda"
)

func TestWave1CCDAAuthorNPIAndClinicalStatuses(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)

	// 1. No Practitioner -> nullFlavor="NI", never hardcoded 1234567890.
	noPracXML, err := ccda.ConvertBundleToCCDA(map[string]any{
		"resourceType": "Bundle",
		"entry": []any{
			map[string]any{
				"resource": map[string]any{
					"resourceType": "Patient",
					"id":           "p-1",
					"name":         []any{map[string]any{"family": "Doe", "given": []any{"Jane"}}},
				},
			},
		},
	}, ccda.ExportOptions{Now: now})
	require.NoError(t, err)
	assert.NotContains(t, string(noPracXML), `1234567890`)
	assert.Contains(t, string(noPracXML), `<id root="2.16.840.1.113883.4.6" nullFlavor="NI"/>`)

	// 2. Practitioner with real NPI + inactive/resolved Condition (no abatementDateTime)
	//    + inactive AllergyIntolerance + not-done/stopped Procedures round-trip.
	bundle := map[string]any{
		"resourceType": "Bundle",
		"entry": []any{
			map[string]any{
				"resource": map[string]any{
					"resourceType": "Patient",
					"id":           "p-2",
					"name":         []any{map[string]any{"family": "Smith", "given": []any{"Alex"}}},
					"birthDate":    "1980-01-01",
				},
			},
			map[string]any{
				"resource": map[string]any{
					"resourceType": "Practitioner",
					"id":           "prac-1",
					"identifier": []any{
						map[string]any{"system": "http://hl7.org/fhir/sid/us-npi", "value": "9876543210"},
					},
					"name": []any{map[string]any{"family": "House", "given": []any{"Gregory"}}},
				},
			},
			map[string]any{
				"resource": map[string]any{
					"resourceType": "Condition",
					"id":           "cond-inactive",
					"clinicalStatus": map[string]any{
						"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "inactive"}},
					},
					"code":    map[string]any{"coding": []any{map[string]any{"system": "http://snomed.info/sct", "code": "38341003", "display": "Hypertension"}}},
					"subject": map[string]any{"reference": "Patient/p-2"},
				},
			},
			map[string]any{
				"resource": map[string]any{
					"resourceType": "Condition",
					"id":           "cond-resolved",
					"clinicalStatus": map[string]any{
						"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/condition-clinical", "code": "resolved"}},
					},
					"code":    map[string]any{"coding": []any{map[string]any{"system": "http://snomed.info/sct", "code": "44054006", "display": "Diabetes"}}},
					"subject": map[string]any{"reference": "Patient/p-2"},
				},
			},
			map[string]any{
				"resource": map[string]any{
					"resourceType": "AllergyIntolerance",
					"id":           "all-resolved",
					"clinicalStatus": map[string]any{
						"coding": []any{map[string]any{"system": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", "code": "resolved"}},
					},
					"code":    map[string]any{"coding": []any{map[string]any{"system": "http://www.nlm.nih.gov/research/umls/rxnorm", "code": "7980", "display": "Penicillin"}}},
					"patient": map[string]any{"reference": "Patient/p-2"},
				},
			},
			map[string]any{
				"resource": map[string]any{
					"resourceType": "Procedure",
					"id":           "proc-notdone",
					"status":       "not-done",
					"code":         map[string]any{"coding": []any{map[string]any{"system": "http://snomed.info/sct", "code": "80146002", "display": "Appendectomy"}}},
					"subject":      map[string]any{"reference": "Patient/p-2"},
				},
			},
			map[string]any{
				"resource": map[string]any{
					"resourceType": "Procedure",
					"id":           "proc-stopped",
					"status":       "stopped",
					"code":         map[string]any{"coding": []any{map[string]any{"system": "http://snomed.info/sct", "code": "387713003", "display": "Surgical procedure"}}},
					"subject":      map[string]any{"reference": "Patient/p-2"},
				},
			},
		},
	}

	xmlBytes, err := ccda.ConvertBundleToCCDA(bundle, ccda.ExportOptions{Now: now})
	require.NoError(t, err)
	xmlStr := string(xmlBytes)
	assert.Contains(t, xmlStr, `<id root="2.16.840.1.113883.4.6" extension="9876543210"/>`)
	assert.NotContains(t, xmlStr, `1234567890`)
	assert.Contains(t, xmlStr, `negationInd="true"`)

	res, err := ccda.ConvertToFHIR(xmlBytes, ccda.ImportOptions{Mode: "transaction", Now: now})
	require.NoError(t, err)

	condStatuses := map[string]string{}
	allStatuses := map[string]string{}
	procStatuses := map[string]string{}
	for _, rawEntry := range res.Bundle["entry"].([]any) {
		r := rawEntry.(map[string]any)["resource"].(map[string]any)
		switch r["resourceType"] {
		case "Condition":
			c := r["code"].(map[string]any)["coding"].([]any)[0].(map[string]any)["code"].(string)
			st := r["clinicalStatus"].(map[string]any)["coding"].([]any)[0].(map[string]any)["code"].(string)
			condStatuses[c] = st
		case "AllergyIntolerance":
			c := r["code"].(map[string]any)["coding"].([]any)[0].(map[string]any)["code"].(string)
			st := r["clinicalStatus"].(map[string]any)["coding"].([]any)[0].(map[string]any)["code"].(string)
			allStatuses[c] = st
		case "Procedure":
			c := r["code"].(map[string]any)["coding"].([]any)[0].(map[string]any)["code"].(string)
			procStatuses[c] = r["status"].(string)
		}
	}
	assert.Equal(t, "inactive", condStatuses["38341003"])
	assert.Equal(t, "resolved", condStatuses["44054006"])
	assert.Equal(t, "resolved", allStatuses["7980"])
	assert.Equal(t, "not-done", procStatuses["80146002"])
	assert.Equal(t, "stopped", procStatuses["387713003"])
}

func TestWave1CCDANullFlavorIDsAndNegationInd(t *testing.T) {
	xmlDoc := `<?xml version="1.0" encoding="UTF-8"?>
<ClinicalDocument xmlns="urn:hl7-org:v3">
  <id root="2.16.840.1.113883.19.5" extension="doc-neg-1"/>
  <code code="34133-9" codeSystem="2.16.840.1.113883.6.1" displayName="Summarization of Episode Note"/>
  <effectiveTime value="20260601120000"/>
  <recordTarget>
    <patientRole>
      <id nullFlavor="UNK"/>
      <id root="2.16.840.1.113883.19.5" extension="REAL-MRN-42"/>
      <patient>
        <name><family>Neg</family><given>Test</given></name>
        <administrativeGenderCode code="F" codeSystem="2.16.840.1.113883.5.1"/>
        <birthTime value="19900101"/>
      </patient>
    </patientRole>
  </recordTarget>
  <component>
    <structuredBody>
      <component>
        <section>
          <templateId root="2.16.840.1.113883.10.20.22.2.5.1"/>
          <code code="11450-4" codeSystem="2.16.840.1.113883.6.1"/>
          <entry>
            <observation classCode="OBS" moodCode="EVN" negationInd="TRUE">
              <id nullFlavor="NI"/>
              <code code="55607006" codeSystem="2.16.840.1.113883.6.96"/>
              <value code="38341003" codeSystem="2.16.840.1.113883.6.96" displayName="Hypertension"/>
            </observation>
          </entry>
        </section>
      </component>
      <component>
        <section>
          <templateId root="2.16.840.1.113883.10.20.22.2.1.1"/>
          <code code="10160-0" codeSystem="2.16.840.1.113883.6.1"/>
          <entry>
            <substanceAdministration classCode="SBADM" moodCode="EVN" negationInd="true">
              <id nullFlavor="UNK"/>
              <statusCode code="active"/>
              <consumable>
                <manufacturedProduct>
                  <manufacturedMaterial>
                    <code code="860975" codeSystem="2.16.840.1.113883.6.88" displayName="Metformin"/>
                  </manufacturedMaterial>
                </manufacturedProduct>
              </consumable>
            </substanceAdministration>
          </entry>
        </section>
      </component>
      <component>
        <section>
          <templateId root="2.16.840.1.113883.10.20.22.2.7.1"/>
          <code code="47519-4" codeSystem="2.16.840.1.113883.6.1"/>
          <entry>
            <procedure classCode="PROC" moodCode="EVN" negationInd="true">
              <id nullFlavor="UNK"/>
              <code code="80146002" codeSystem="2.16.840.1.113883.6.96" displayName="Appendectomy"/>
              <statusCode code="completed"/>
            </procedure>
          </entry>
          <entry>
            <act classCode="ACT" moodCode="EVN" negationInd="true">
              <id nullFlavor="UNK"/>
              <code code="387713003" codeSystem="2.16.840.1.113883.6.96" displayName="Generic procedure"/>
              <statusCode code="completed"/>
            </act>
          </entry>
        </section>
      </component>
    </structuredBody>
  </component>
</ClinicalDocument>`

	res, err := ccda.ConvertToFHIR([]byte(xmlDoc), ccda.ImportOptions{Mode: "transaction", Now: time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)})
	require.NoError(t, err)

	var foundCond int
	var foundMed, foundProc, foundActProc map[string]any
	var pat map[string]any
	for _, rawEntry := range res.Bundle["entry"].([]any) {
		r := rawEntry.(map[string]any)["resource"].(map[string]any)
		switch r["resourceType"] {
		case "Patient":
			pat = r
		case "Condition":
			foundCond++
		case "MedicationRequest":
			foundMed = r
		case "Procedure":
			c := r["code"].(map[string]any)["coding"].([]any)[0].(map[string]any)["code"].(string)
			switch c {
			case "80146002":
				foundProc = r
			case "387713003":
				foundActProc = r
			}
		}
	}

	require.NotNil(t, pat)
	ids := pat["identifier"].([]any)
	require.Len(t, ids, 1, "nullFlavor II must be skipped")
	assert.Equal(t, "REAL-MRN-42", ids[0].(map[string]any)["value"])

	assert.Equal(t, 0, foundCond, "negated direct problem observation must be skipped")
	require.NotNil(t, foundMed)
	assert.Equal(t, "cancelled", foundMed["status"])
	assert.Equal(t, true, foundMed["doNotPerform"])
	require.NotNil(t, foundProc)
	assert.Equal(t, "not-done", foundProc["status"])
	require.NotNil(t, foundActProc)
	assert.Equal(t, "not-done", foundActProc["status"])
}
