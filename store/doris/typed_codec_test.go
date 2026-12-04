package doris_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"
	"hegel.dev/go/hegel"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/pkg/fhirxml"
	"github.com/flint-fhir/flint/store"
	"github.com/flint-fhir/flint/store/doris"
)

func assertProtoBijectionForJSON(t testing.TB, rawJSON []byte) {
	t.Helper()
	var probe map[string]any
	require.NoError(t, json.Unmarshal(rawJSON, &probe))
	resType, _ := probe["resourceType"].(string)
	require.NotEmpty(t, resType)
	resID, _ := probe["id"].(string)
	if resID == "" {
		resID = "vec-1"
		probe["id"] = resID
		var mErr error
		rawJSON, mErr = json.Marshal(probe)
		require.NoError(t, mErr)
	}

	md := fhirutil.AllR4ResourceDescriptors()[resType]
	require.NotNil(t, md, "unknown R4 descriptor for %s", resType)

	normBytes, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON)
	require.NoError(t, err, "NormalizeFHIRJSONToProtoJSON(%s)", resType)

	origMsg := dynamicpb.NewMessage(md)
	require.NoError(t, (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(normBytes, origMsg), "protojson.Unmarshal(%s)", resType)

	origProto, err := proto.Marshal(origMsg)
	require.NoError(t, err)

	var idx *store.SearchIndexes
	if ext := store.DefaultIndexExtractors()[resType]; ext != nil {
		idx, _ = ext("tenant-vec", resID, origProto)
	}

	enc, err := doris.EncodeResourceToDoris(store.ResourceInput{
		TenantID:      "tenant-vec",
		ResType:       resType,
		ResID:         resID,
		ResourceProto: origProto,
		SearchIndexes: idx,
	}, 1, time.Now().UTC(), false, "ACTIVE", "", "", 1001)
	require.NoError(t, err, "EncodeResourceToDoris(%s/%s)", resType, resID)

	decodedProto, err := doris.DecodeResourceFromDoris(
		resType,
		enc.CoreRow,
		enc.IndexRow,
		enc.ObsComponents,
		enc.PatientIdentifiers,
		enc.Extensions,
		enc.Elements,
	)
	require.NoError(t, err, "DecodeResourceFromDoris(%s/%s)", resType, resID)

	decodedMsg := dynamicpb.NewMessage(md)
	require.NoError(t, proto.Unmarshal(decodedProto, decodedMsg))

	origJSON, _ := protojson.Marshal(origMsg)
	decJSON, _ := protojson.Marshal(decodedMsg)
	if !proto.Equal(origMsg, decodedMsg) && string(origJSON) != string(decJSON) {
		t.Fatalf("lossless bijection failed for %s/%s (origLen=%d decLen=%d):\norig:    %s\ndecoded: %s", resType, resID, len(origProto), len(decodedProto), string(origJSON), string(decJSON))
	}

	// Also verify lazy _history archive reconstruction if core resource
	if enc.IsCore {
		archElems, err := doris.EncodeCoreRowForHistoryArchive(resType, enc.CoreRow, enc.ObsComponents, enc.PatientIdentifiers, 1002)
		require.NoError(t, err)
		allHistElems := append(append([]dorisschema.FhirResourceElementRowDoris{}, archElems...), enc.Elements...)
		histProto, err := doris.DecodeResourceFromDoris(resType, nil, nil, nil, nil, enc.Extensions, allHistElems)
		require.NoError(t, err)
		histMsg := dynamicpb.NewMessage(md)
		require.NoError(t, proto.Unmarshal(histProto, histMsg))
		histJSON, _ := protojson.Marshal(histMsg)
		if !proto.Equal(origMsg, histMsg) && string(origJSON) != string(histJSON) {
			t.Fatalf("lazy history archive bijection failed for %s/%s:\norig: %s\nhist: %s", resType, resID, string(origJSON), string(histJSON))
		}
	}
}

func TestDorisTypedCodec_OfficialHL7R4Vectors(t *testing.T) {
	xmlDir := filepath.Join("..", "..", "pkg", "fhirxml", "testdata", "hl7-r4")
	entries, err := os.ReadDir(xmlDir)
	require.NoError(t, err)

	tested := 0
	for _, ent := range entries {
		if ent.IsDir() {
			continue
		}
		ext := filepath.Ext(ent.Name())
		switch ext {
		case ".json":
			t.Run("json_"+ent.Name(), func(t *testing.T) {
				raw, err := os.ReadFile(filepath.Join(xmlDir, ent.Name()))
				require.NoError(t, err)
				assertProtoBijectionForJSON(t, raw)
			})
			tested++
		case ".xml":
			t.Run("xml_"+ent.Name(), func(t *testing.T) {
				rawXML, err := os.ReadFile(filepath.Join(xmlDir, ent.Name()))
				require.NoError(t, err)
				rawJSON, err := fhirxml.UnmarshalFHIRJSON(rawXML)
				require.NoError(t, err)
				assertProtoBijectionForJSON(t, rawJSON)
			})
			tested++
		}
	}

	posDir := filepath.Join("..", "..", "pkg", "validation", "testdata", "hl7-r4", "positive")
	if posEntries, err := os.ReadDir(posDir); err == nil {
		for _, ent := range posEntries {
			if !ent.IsDir() && filepath.Ext(ent.Name()) == ".json" {
				t.Run("pos_"+ent.Name(), func(t *testing.T) {
					raw, err := os.ReadFile(filepath.Join(posDir, ent.Name()))
					require.NoError(t, err)
					assertProtoBijectionForJSON(t, raw)
				})
				tested++
			}
		}
	}
	require.GreaterOrEqual(t, tested, 24)
}

func TestDorisTypedCodec_All29CoreAndRareR4Types(t *testing.T) {
	samples := []string{
		`{"resourceType":"Patient","id":"pat-1","implicitRules":"http://example.org/rules","language":"en-US","text":{"status":"generated","div":"<div xmlns=\"http://www.w3.org/1999/xhtml\">\n\tLine 1\n</div>"},"contained":[{"resourceType":"Organization","id":"org-sub","name":"Sub Org"}],"meta":{"source":"urn:ehr:epic","profile":["http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"],"security":[{"system":"http://terminology.hl7.org/CodeSystem/v3-Confidentiality","code":"N"}],"tag":[{"system":"urn:azra:origin-source-record-id","code":"hl7:pid:1001"}]},"extension":[{"url":"http://hl7.org/fhir/us/core/StructureDefinition/us-core-race","extension":[{"url":"ombCategory","valueCoding":{"system":"urn:oid:2.16.840.1.113883.6.238","code":"2106-3","display":"White"}},{"url":"text","valueString":"White"}]}],"identifier":[{"use":"usual","system":"urn:azra:apid","value":"apid-9001"},{"use":"official","type":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/v2-0203","code":"MR","display":"Medical Record Number"}]},"system":"http://hospital.org/mrn","value":"MRN-42","assigner":{"reference":"Organization/org-1","display":"General Hospital"}}],"active":true,"name":[{"use":"official","family":"Lovelace","given":[null,"Augusta"],"_given":[{"id":"g0","extension":[{"url":"http://example.org/ext","valueBoolean":false}]},null]}],"gender":"female","birthDate":"1980-03","_birthDate":{"extension":[{"url":"http://example.org/bday-tz","valueDateTime":"1980-03-15T10:30:00-05:00"}]},"deceasedBoolean":false,"managingOrganization":{"reference":"Organization/org-1"}}`,
		`{"resourceType":"Encounter","id":"enc-1","status":"finished","class":{"system":"http://terminology.hl7.org/CodeSystem/v3-ActCode","code":"AMB"},"subject":{"reference":"Patient/pat-1"},"period":{"start":"2025-01-10T09:00:00Z","end":"2025-01-10T10:00:00Z"}}`,
		`{"resourceType":"Condition","id":"cond-1","clinicalStatus":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/condition-clinical","code":"active"}]},"verificationStatus":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/condition-ver-status","code":"confirmed"}]},"code":{"coding":[{"system":"http://snomed.info/sct","code":"254637007","display":"Non-small cell lung cancer"}]},"subject":{"reference":"Patient/pat-1"},"encounter":{"reference":"Encounter/enc-1"}}`,
		`{"resourceType":"Observation","id":"obs-1","status":"final","category":[{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/observation-category","code":"vital-signs"}]}],"code":{"coding":[{"system":"http://loinc.org","code":"85354-9","display":"Blood pressure panel"}]},"subject":{"reference":"Patient/pat-1"},"encounter":{"reference":"Encounter/enc-1"},"effectiveDateTime":"2025-01-10T09:15:00Z","valueQuantity":{"value":12.50,"unit":"mg/dL","system":"http://unitsofmeasure.org","code":"mg/dL"},"component":[{"code":{"coding":[{"system":"http://loinc.org","code":"8480-6","display":"Systolic"}]},"valueQuantity":{"value":138.0,"unit":"mmHg","system":"http://unitsofmeasure.org","code":"mm[Hg]"}},{"code":{"coding":[{"system":"http://loinc.org","code":"8462-4","display":"Diastolic"}]},"valueQuantity":{"value":88.0,"unit":"mmHg","system":"http://unitsofmeasure.org","code":"mm[Hg]"}}]}`,
		`{"resourceType":"MedicationRequest","id":"mr-1","status":"active","intent":"order","doNotPerform":false,"medicationCodeableConcept":{"coding":[{"system":"http://www.nlm.nih.gov/research/umls/rxnorm","code":"197361"}]},"subject":{"reference":"Patient/pat-1"},"encounter":{"reference":"Encounter/enc-1"}}`,
		`{"resourceType":"DiagnosticReport","id":"dr-1","status":"final","code":{"coding":[{"system":"http://loinc.org","code":"24627-2"}]},"subject":{"reference":"Patient/pat-1"},"conclusion":"No acute findings","presentedForm":[{"contentType":"text/plain","data":"SGVsbG8="}]}`,
		`{"resourceType":"Procedure","id":"proc-1","status":"completed","code":{"coding":[{"system":"http://snomed.info/sct","code":"80146002"}]},"subject":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"AllergyIntolerance","id":"ai-1","clinicalStatus":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical","code":"active"}]},"code":{"coding":[{"system":"http://www.nlm.nih.gov/research/umls/rxnorm","code":"7980"}]},"patient":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"Immunization","id":"imm-1","status":"completed","vaccineCode":{"coding":[{"system":"http://hl7.org/fhir/sid/cvx","code":"208"}]},"patient":{"reference":"Patient/pat-1"},"occurrenceDateTime":"2025-01-10","primarySource":true,"lotNumber":"LOT-1"}`,
		`{"resourceType":"DocumentReference","id":"doc-1","status":"current","docStatus":"final","type":{"coding":[{"system":"http://loinc.org","code":"11488-4"}]},"subject":{"reference":"Patient/pat-1"},"description":"Consult Note","content":[{"attachment":{"contentType":"application/pdf","url":"gs://bucket/note.pdf","data":"JVBERi0xLjQ="}}]}`,
		`{"resourceType":"CarePlan","id":"cp-1","status":"active","intent":"plan","title":"Oncology Care Plan","subject":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"ServiceRequest","id":"sr-1","status":"active","intent":"order","code":{"coding":[{"system":"http://loinc.org","code":"24627-2"}]},"subject":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"Appointment","id":"app-1","status":"booked","description":"CT Chest Follow-up","participant":[{"actor":{"reference":"Patient/pat-1"},"status":"accepted"}]}`,
		`{"resourceType":"Specimen","id":"spec-1","status":"available","subject":{"reference":"Patient/pat-1"},"accessionIdentifier":{"system":"http://lab.org/acc","value":"ACC-9"}}`,
		`{"resourceType":"MedicationAdministration","id":"ma-1","status":"completed","medicationReference":{"reference":"Medication/med-1"},"subject":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"MedicationDispense","id":"md-1","status":"completed","medicationCodeableConcept":{"coding":[{"system":"http://www.nlm.nih.gov/research/umls/rxnorm","code":"197361"}]},"subject":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"MedicationStatement","id":"ms-1","status":"active","medicationCodeableConcept":{"coding":[{"system":"http://www.nlm.nih.gov/research/umls/rxnorm","code":"197361"}]},"subject":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"FamilyMemberHistory","id":"fmh-1","status":"completed","patient":{"reference":"Patient/pat-1"},"name":"Mother","relationship":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/v3-RoleCode","code":"MTH"}]},"condition":[{"code":{"coding":[{"system":"http://snomed.info/sct","code":"254837009"}]}}]}`,
		`{"resourceType":"Coverage","id":"cov-1","status":"active","subscriberId":"SUB-1","beneficiary":{"reference":"Patient/pat-1"},"payor":[{"reference":"Organization/org-1"}],"network":"PPO"}`,
		`{"resourceType":"Consent","id":"con-1","status":"active","scope":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/consentscope","code":"patient-privacy"}]},"category":[{"coding":[{"system":"http://loinc.org","code":"59284-0"}]}],"patient":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"Task","id":"task-1","status":"requested","intent":"order","description":"Schedule biopsy","for":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"ImagingStudy","id":"img-1","status":"available","identifier":[{"system":"urn:dicom:uid","value":"urn:oid:1.2.840.113619.2.1"}],"modality":[{"system":"http://dicom.nema.org/resources/ontology/DCM","code":"CT"}],"subject":{"reference":"Patient/pat-1"},"description":"LDCT"}`,
		`{"resourceType":"ResearchSubject","id":"rs-1","status":"on-study","study":{"reference":"ResearchStudy/study-1"},"individual":{"reference":"Patient/pat-1"},"assignedArm":"Arm A"}`,
		`{"resourceType":"Communication","id":"comm-1","status":"completed","subject":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"Practitioner","id":"prac-1","active":true,"identifier":[{"system":"http://hl7.org/fhir/sid/us-npi","value":"1234567890"}],"name":[{"family":"Curie","given":["Marie"]}],"gender":"female"}`,
		`{"resourceType":"Organization","id":"org-1","active":true,"name":"Azra Cancer Center"}`,
		`{"resourceType":"Location","id":"loc-1","status":"active","name":"Radiology Suite 2","mode":"instance"}`,
		`{"resourceType":"Medication","id":"med-1","status":"active","code":{"coding":[{"system":"http://www.nlm.nih.gov/research/umls/rxnorm","code":"197361"}]}}`,
		`{"resourceType":"PractitionerRole","id":"pr-1","active":true,"practitioner":{"reference":"Practitioner/prac-1"},"organization":{"reference":"Organization/org-1"}}`,
		// Rare R4 resource types stored in fhir_resource_index + fhir_resource_element
		`{"resourceType":"Goal","id":"goal-1","lifecycleStatus":"active","description":{"text":"Complete therapy"},"subject":{"reference":"Patient/pat-1"}}`,
		`{"resourceType":"Provenance","id":"prov-1","target":[{"reference":"Patient/pat-1"}],"recorded":"2025-01-10T10:00:00Z","agent":[{"who":{"reference":"Practitioner/prac-1"}}]}`,
		`{"resourceType":"Binary","id":"bin-1","contentType":"text/plain","data":"SGVsbG8gd29ybGQ="}`,
	}
	for _, s := range samples {
		assertProtoBijectionForJSON(t, []byte(s))
	}

	// Verify canonical APID + immutable origin_source_record_id extraction
	patJSON := []byte(samples[0])
	md := fhirutil.AllR4ResourceDescriptors()["Patient"]
	norm, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, patJSON)
	require.NoError(t, err)
	msg := dynamicpb.NewMessage(md)
	require.NoError(t, (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(norm, msg))
	b, err := proto.Marshal(msg)
	require.NoError(t, err)

	assert.Equal(t, "apid-9001", doris.ExtractCanonicalAPID(b))
	enc, err := doris.EncodeResourceToDoris(store.ResourceInput{
		TenantID:      "acme",
		ResType:       "Patient",
		ResID:         "pat-1",
		ResourceProto: b,
	}, 1, time.Now().UTC(), false, "ACTIVE", "", "", 555)
	require.NoError(t, err)
	assert.Equal(t, "apid-9001", enc.PatientID)
	assert.Equal(t, "pat-1", enc.FhirPatientRefID)
	assert.Equal(t, "hl7:pid:1001", enc.OriginSourceRecordID)
	assert.Equal(t, int64(555), enc.PublicationGeneration)
}

func TestProperty_DorisTypedCodecBijection(t *testing.T) {
	hegel.Test(t, func(ht *hegel.T) {
		resID := hegel.Draw(ht, hegel.SampledFrom([]string{"obs-pbt-1", "obs-pbt-2", "pat-pbt-3"}))
		decStr := hegel.Draw(ht, hegel.SampledFrom([]string{"12.50", "0.00700", "140", "98.6"}))
		tz := hegel.Draw(ht, hegel.SampledFrom([]string{"UTC", "-05:00", "+02:00"}))
		birthDate := hegel.Draw(ht, hegel.SampledFrom([]string{"1980", "1980-03", "1980-03-15"}))
		withExt := hegel.Draw(ht, hegel.Booleans())
		withBoolVal := hegel.Draw(ht, hegel.Booleans())

		var rawJSON []byte
		if strings.HasPrefix(resID, "pat-") {
			extSnippet := ""
			if withExt {
				extSnippet = `,"extension":[{"url":"http://example.org/e1","extension":[{"url":"sub","valueString":"v"}]}],"_birthDate":{"id":"bd-id","extension":[{"url":"http://example.org/bd","valueBoolean":false}]}`
			}
			rawJSON = []byte(`{"resourceType":"Patient","id":"` + resID + `","active":` + boolStr(withBoolVal) + `,"birthDate":"` + birthDate + `","identifier":[{"system":"urn:azra:apid","value":"apid-` + resID + `"}]` + extSnippet + `}`)
		} else {
			extSnippet := ""
			if withExt {
				extSnippet = `,"modifierExtension":[{"url":"http://example.org/m1","valueCode":"strict"}]`
			}
			rawJSON = []byte(`{"resourceType":"Observation","id":"` + resID + `","status":"final","code":{"coding":[{"system":"http://loinc.org","code":"8867-4"}]},"subject":{"reference":"Patient/p-1"},"effectiveDateTime":"2025-05-01T12:00:00` + tzSuffix(tz) + `","valueQuantity":{"value":` + decStr + `,"unit":"beats/min","system":"http://unitsofmeasure.org","code":"/min"},"component":[{"code":{"coding":[{"system":"http://loinc.org","code":"8480-6"}]},"valueString":"` + decStr + `"}]` + extSnippet + `}`)
		}

		assertProtoBijectionForJSON(t, rawJSON)
	}, hegel.WithTestCases(60))
}

func boolStr(b bool) string {
	if b {
		return "true"
	}
	return "false"
}

func tzSuffix(tz string) string {
	if tz == "UTC" {
		return "Z"
	}
	return tz
}

func TestDorisTypedCodec_DateV2ParseTimeFormats(t *testing.T) {
	rawJSON := []byte(`{"id":"pat-au-date","gender":"female","birthDate":"1988-06-15"}`)
	md := fhirutil.AllR4ResourceDescriptors()["Patient"]
	norm, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON)
	require.NoError(t, err)
	msg := dynamicpb.NewMessage(md)
	require.NoError(t, protojson.Unmarshal(norm, msg))
	origBytes, err := proto.Marshal(msg)
	require.NoError(t, err)

	enc, err := doris.EncodeResourceToDoris(store.ResourceInput{
		TenantID:      "t-date",
		ResType:       "Patient",
		ResID:         "pat-au-date",
		ResourceProto: origBytes,
	}, 1, time.Now().UTC(), false, "ACTIVE", "pat-au-date", "src-1", 1)
	require.NoError(t, err)
	patRow, ok := enc.CoreRow.(*dorisschema.FhirPatientRowDoris)
	require.True(t, ok)

	for _, scannedBD := range []string{"1988-06-15", "1988-06-15T00:00:00Z", "1988-06-15 00:00:00 +0000 UTC"} {
		cp := *patRow
		s := scannedBD
		cp.BirthDate = &s
		decBytes, decErr := doris.DecodeResourceFromDoris("Patient", &cp, nil, nil, enc.PatientIdentifiers, enc.Extensions, enc.Elements)
		require.NoError(t, decErr)
		got := dynamicpb.NewMessage(md)
		require.NoError(t, proto.Unmarshal(decBytes, got))
		assert.True(t, proto.Equal(msg, got), "scanned BirthDate=%q failed round-trip", scannedBD)
	}
}
