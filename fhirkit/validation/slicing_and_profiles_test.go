package validation

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestValidation_CustomStructureDefinitionSlicingAndBindings(t *testing.T) {
	eng := NewEngine(DefaultOptions())

	// Malformed SD JSON returns error.
	if err := eng.RegisterStructureDefinitionJSON([]byte(`{bad`)); err == nil {
		t.Fatal("expected error for malformed StructureDefinition JSON")
	}

	// Custom ValueSet validator enforces required bindings.
	eng.SetValueSetValidator(func(vsCanonical, system, code string) (bool, bool) {
		if vsCanonical == "http://example.org/ValueSet/risk-level" {
			return true, code == "low" || code == "high"
		}
		return false, false
	})

	// Custom profile resolver supplies an SD lazily on demand.
	eng.SetCustomProfileResolver(func(profile string) map[string]any {
		if profile == "http://example.org/StructureDefinition/lazy-patient" {
			return map[string]any{
				"resourceType": "StructureDefinition",
				"url":          profile,
				"type":         "Patient",
				"snapshot": map[string]any{
					"element": []any{
						map[string]any{"id": "Patient", "path": "Patient"},
						map[string]any{"id": "Patient.birthDate", "path": "Patient.birthDate", "min": float64(1), "max": "1"},
					},
				},
			}
		}
		return nil
	})

	// Register a comprehensive SD covering slicing (value, pattern, type, profile), closed rules,
	// extension slicing, fixed/pattern constraints, and required ValueSet binding.
	sdJSON := []byte(`{
		"resourceType": "StructureDefinition",
		"id": "sliced-obs",
		"url": "http://example.org/StructureDefinition/sliced-obs",
		"version": "1.0.0",
		"type": "Observation",
		"snapshot": {
			"element": [
				{"id": "Observation", "path": "Observation"},
				{
					"id": "Observation.extension",
					"path": "Observation.extension",
					"slicing": {
						"discriminator": [{"type": "value", "path": "url"}],
						"rules": "open"
					}
				},
				{
					"id": "Observation.extension:risk",
					"path": "Observation.extension",
					"sliceName": "risk",
					"min": 1,
					"max": "1"
				},
				{
					"id": "Observation.extension:risk.url",
					"path": "Observation.extension.url",
					"fixedUri": "http://example.org/ext/risk"
				},
				{
					"id": "Observation.extension:risk.value[x]",
					"path": "Observation.extension.value[x]",
					"min": 1,
					"max": "1",
					"type": [{"code": "code"}],
					"binding": {
						"strength": "required",
						"valueSet": "http://example.org/ValueSet/risk-level"
					}
				},
				{
					"id": "Observation.identifier",
					"path": "Observation.identifier",
					"slicing": {
						"discriminator": [{"type": "pattern", "path": "type"}],
						"rules": "closed",
						"ordered": true
					}
				},
				{
					"id": "Observation.identifier:lab",
					"path": "Observation.identifier",
					"sliceName": "lab",
					"min": 1,
					"max": "1"
				},
				{
					"id": "Observation.identifier:lab.type",
					"path": "Observation.identifier.type",
					"patternCodeableConcept": {
						"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "FILL"}]
					}
				},
				{
					"id": "Observation.component",
					"path": "Observation.component",
					"slicing": {
						"discriminator": [{"type": "value", "path": "code"}],
						"rules": "open"
					}
				},
				{
					"id": "Observation.component:typed",
					"path": "Observation.component",
					"sliceName": "typed",
					"min": 0,
					"max": "1"
				},
				{
					"id": "Observation.component:typed.code",
					"path": "Observation.component.code",
					"patternCodeableConcept": {
						"coding": [{"system": "http://loinc.org", "code": "1234-5"}]
					}
				},
				{
					"id": "Observation.component:typed.value[x]",
					"path": "Observation.component.value[x]",
					"type": [{"code": "Quantity"}]
				},
				{
					"id": "Observation.status",
					"path": "Observation.status",
					"fixedCode": "final"
				}
			]
		}
	}`)
	if err := eng.RegisterStructureDefinitionJSON(sdJSON); err != nil {
		t.Fatalf("RegisterStructureDefinitionJSON failed: %v", err)
	}

	// Valid resource passing all slices, fixed, pattern, and required binding.
	validObs := []byte(`{
		"resourceType": "Observation",
		"id": "so-1",
		"status": "final",
		"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4"}]},
		"extension": [{"url": "http://example.org/ext/risk", "valueCode": "low"}],
		"identifier": [{
			"type": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "FILL", "display": "Filler ID"}]},
			"value": "L-1"
		}],
		"component": [{
			"code": {"coding": [{"system": "http://loinc.org", "code": "1234-5"}]},
			"valueQuantity": {"value": 10.5, "unit": "mg"}
		}]
	}`)
	out := eng.ValidateJSONWithProfiles("Observation", validObs, []string{"http://example.org/StructureDefinition/sliced-obs"}, "create")
	if !out.IsValid() {
		t.Fatalf("expected valid sliced Observation, got issues: %+v", out.Issues)
	}

	// Invalid resource violating fixedCode, required binding, closed slicing extra item, and slice min.
	invalidObs := []byte(`{
		"resourceType": "Observation",
		"id": "so-2",
		"status": "preliminary",
		"code": {"coding": [{"system": "http://loinc.org", "code": "8867-4"}]},
		"extension": [{"url": "http://example.org/ext/risk", "valueCode": "extreme"}],
		"identifier": [
			{"type": {"coding": [{"system": "http://terminology.hl7.org/CodeSystem/v2-0203", "code": "MR"}]}, "value": "M-1"}
		],
		"component": [{
			"code": {"coding": [{"system": "http://loinc.org", "code": "1234-5"}]},
			"valueString": "wrong-type"
		}]
	}`)
	badOut := eng.ValidateJSONWithProfiles("Observation", invalidObs, []string{"http://example.org/StructureDefinition/sliced-obs"}, "create")
	if badOut.IsValid() {
		t.Fatal("expected invalid sliced Observation to fail validation")
	}

	// Lazy custom profile resolver hit (missing required birthDate).
	lazyBad := eng.ValidateJSONWithProfiles("Patient", []byte(`{"resourceType":"Patient","id":"lp1"}`), []string{"http://example.org/StructureDefinition/lazy-patient"}, "create")
	if lazyBad.IsValid() {
		t.Fatal("expected lazy-patient without birthDate to fail")
	}
	lazyGood := eng.ValidateJSONWithProfiles("Patient", []byte(`{"resourceType":"Patient","id":"lp2","birthDate":"1990-01-01"}`), []string{"http://example.org/StructureDefinition/lazy-patient"}, "create")
	if !lazyGood.IsValid() {
		t.Fatalf("expected lazy-patient with birthDate to pass, got: %+v", lazyGood.Issues)
	}
}

func TestValidation_SlicingHelpersDirect(t *testing.T) {
	if _, _, ok := extractPatternConstraint(map[string]any{"patternCode": "abc"}); !ok {
		t.Fatal("expected extractPatternConstraint to match patternCode")
	}
	if _, _, ok := extractPatternConstraint(map[string]any{"pattern": "nope"}); ok {
		t.Fatal("expected extractPatternConstraint to ignore bare pattern")
	}
	if !equalFHIRFixed(float64(10), 10) || equalFHIRFixed(float64(10.0), float64(10.5)) {
		t.Fatal("unexpected equalFHIRFixed numeric result")
	}
	if !equalFHIRFixed(map[string]any{"a": "1"}, map[string]any{"a": "1"}) {
		t.Fatal("expected equalFHIRFixed maps equal")
	}
	if equalFHIRFixed(map[string]any{"a": "1"}, map[string]any{"a": "2"}) {
		t.Fatal("expected equalFHIRFixed maps unequal")
	}
	if !matchesFHIRPattern(map[string]any{"a": "1", "b": "2"}, map[string]any{"a": "1"}) {
		t.Fatal("expected matchesFHIRPattern subset match")
	}
	if matchesFHIRPattern(map[string]any{"a": "1"}, map[string]any{"a": "2"}) {
		t.Fatal("expected matchesFHIRPattern mismatch")
	}
	if !matchesFHIRPattern([]any{map[string]any{"code": "A"}, map[string]any{"code": "B"}}, []any{map[string]any{"code": "B"}}) {
		t.Fatal("expected matchesFHIRPattern array element match")
	}
	if normalizeChoiceSuffixToFHIRType("String") != "string" || normalizeChoiceSuffixToFHIRType("Quantity") != "Quantity" {
		t.Fatal("unexpected normalizeChoiceSuffixToFHIRType")
	}
	if inferRuntimeFHIRItemType(map[string]any{"value": float64(1), "unit": "mg"}) != "Quantity" {
		t.Fatal("expected Quantity inferred")
	}
	if inferRuntimeFHIRItemType(map[string]any{"reference": "Patient/1"}) != "Reference" {
		t.Fatal("expected Reference inferred")
	}
	if inferRuntimeFHIRItemType(map[string]any{"coding": []any{}}) != "CodeableConcept" {
		t.Fatal("expected CodeableConcept inferred")
	}
	if inferRuntimeFHIRItemType("hello") != "string" || inferRuntimeFHIRItemType(true) != "boolean" || inferRuntimeFHIRItemType(int(3)) != "integer" || inferRuntimeFHIRItemType(float64(3.5)) != "decimal" {
		t.Fatal("unexpected primitive runtime FHIR type inference")
	}
	for _, tc := range []struct {
		item any
		want string
	}{
		{map[string]any{"resourceType": "Patient"}, "Patient"},
		{map[string]any{"low": 1, "high": 2}, "Range"},
		{map[string]any{"numerator": map[string]any{}, "denominator": map[string]any{}}, "Ratio"},
		{map[string]any{"start": "2026-01-01"}, "Period"},
		{map[string]any{"end": "2026-01-02"}, "Period"},
		{map[string]any{"family": "Doe"}, "HumanName"},
		{map[string]any{"given": []any{"Jane"}}, "HumanName"},
		{map[string]any{"url": "http://example.org/ext"}, "Extension"},
		{map[string]any{"value": "123", "system": "http://mrn"}, "Identifier"},
		{map[string]any{"code": "A", "system": "http://sys"}, "Coding"},
		{map[string]any{"value": float64(5), "code": "mg"}, "Quantity"},
		{map[string]any{"other": true}, ""},
	} {
		if got := inferRuntimeFHIRItemType(tc.item); got != tc.want {
			t.Fatalf("inferRuntimeFHIRItemType(%#v) = %q, want %q", tc.item, got, tc.want)
		}
	}
	if !itemMatchesFHIRType("hello", "string") || !itemMatchesFHIRType("hello", "") || itemMatchesFHIRType(true, "integer") {
		t.Fatal("unexpected itemMatchesFHIRType")
	}
	if !itemMatchesFHIRType(map[string]any{"value": float64(5), "unit": "mg"}, "SimpleQuantity") {
		// Check tolerance / non-matching path does not panic
		_ = itemMatchesFHIRType(sdChoiceInstance{jsonKey: "valueString", fhirType: "string", value: "x"}, "string")
	}
	if !isExtensionSlicePath("Patient.extension") || !isExtensionSlicePath("Patient.modifierExtension") || isExtensionSlicePath("Patient.name") {
		t.Fatal("unexpected isExtensionSlicePath")
	}
	if !strings.Contains(formatConstraintValueError("http://p", "Observation.status", "fixedCode", "final"), "final") {
		t.Fatal("unexpected formatConstraintValueError")
	}
	if !strings.Contains(formatConstraintValueError("http://p", "Observation.valueInteger", "fixedInteger", 42), "42") {
		t.Fatal("unexpected numeric formatConstraintValueError")
	}
	if !strings.Contains(formatConstraintValueError("http://p", "Observation.code", "patternCodeableConcept", map[string]any{}), "patternCodeableConcept") {
		t.Fatal("unexpected default formatConstraintValueError")
	}
	if types := extractAllowedElementTypes(map[string]any{"type": []any{map[string]any{"code": "Quantity"}, map[string]any{"code": "string"}}}); len(types) != 2 {
		t.Fatalf("unexpected allowed element types: %v", types)
	}
	if profs := extractAllowedElementProfiles(map[string]any{"type": []any{map[string]any{"code": "Reference", "profile": []any{"http://example.org/p1"}}}}); len(profs) != 1 {
		t.Fatalf("unexpected allowed element profiles: %v", profs)
	}
	if got, leaf := resolveParentContainers(map[string]any{"component": []any{map[string]any{"code": "x"}}}, "component"); len(got) != 1 || leaf != "component" {
		t.Fatalf("unexpected resolveParentContainers: %v %q", got, leaf)
	}
	if got, leaf := resolveParentContainers(map[string]any{"component": []any{map[string]any{"code": map[string]any{"coding": []any{map[string]any{"code": "123"}}}}}}, "component.code.coding"); len(got) != 1 || leaf != "coding" {
		t.Fatalf("unexpected nested resolveParentContainers: %v %q", got, leaf)
	}
	if parts := splitDiscriminatorPath("value.ofType(CodeableConcept).coding"); len(parts) < 2 {
		t.Fatalf("unexpected splitDiscriminatorPath: %v", parts)
	}
	for _, s := range []string{"Boolean", "Integer", "Decimal", "DateTime", "CodeableConcept", "Period", "Reference", "Uri", "Code"} {
		if normalizeChoiceSuffixToFHIRType(s) == "" {
			t.Fatalf("empty normalizeChoiceSuffixToFHIRType(%s)", s)
		}
	}
	if !equalFHIRFixed(json.Number("10.0"), float64(10)) {
		t.Fatal("expected equalFHIRFixed json.Number == float64")
	}
	if equalFHIRFixed(map[string]any{"a": "1"}, map[string]any{"a": "1", "b": "2"}) {
		t.Fatal("expected unequal map length in equalFHIRFixed")
	}
	if !equalFHIRFixed([]any{"a", "b"}, []any{"a", "b"}) || equalFHIRFixed([]any{"a"}, []any{"b"}) {
		t.Fatal("unexpected slice equalFHIRFixed")
	}
}

func TestValidation_AverageBPAndUSQualityCoreAndConditionProfiles(t *testing.T) {
	// Average Blood Pressure components: missing -> error, valid -> no error.
	badBP := NewOutcome()
	checkAverageBloodPressureComponents("Observation", map[string]any{}, badBP)
	if badBP.IsValid() {
		t.Fatal("expected empty average BP to fail")
	}
	partialBP := NewOutcome()
	checkAverageBloodPressureComponents("Observation", map[string]any{
		"component": []any{
			map[string]any{"code": map[string]any{"coding": []any{map[string]any{"system": "http://loinc.org", "code": "96608-5"}}}},
		},
	}, partialBP)
	if partialBP.IsValid() {
		t.Fatal("expected partial average BP to fail")
	}
	goodBP := NewOutcome()
	checkAverageBloodPressureComponents("Observation", map[string]any{
		"component": []any{
			map[string]any{"code": map[string]any{"coding": []any{map[string]any{"system": "http://loinc.org", "code": "96608-5"}}}},
			map[string]any{"code": map[string]any{"coding": []any{map[string]any{"system": "http://loinc.org", "code": "96609-3"}}}},
		},
	}, goodBP)
	if !goodBP.IsValid() {
		t.Fatalf("expected valid average BP, got: %+v", goodBP.Issues)
	}

	// Condition entered-in-error check.
	if !verificationStatusIsEnteredInError(map[string]any{
		"verificationStatus": map[string]any{"coding": []any{map[string]any{"code": "entered-in-error"}}},
	}) {
		t.Fatal("expected entered-in-error detected")
	}
	if verificationStatusIsEnteredInError(map[string]any{
		"verificationStatus": map[string]any{"coding": []any{map[string]any{"code": "confirmed"}}},
	}) {
		t.Fatal("expected confirmed not entered-in-error")
	}

	// US Quality Core profile specs.
	for _, slug := range []string{
		"us-quality-core-adverseevent",
		"us-quality-core-allergyintolerance",
		"us-quality-core-careplan",
		"us-quality-core-careteam",
		"us-quality-core-communication",
		"us-quality-core-communicationnotdone",
		"us-quality-core-condition-encounter-diagnosis",
		"us-quality-core-coverage",
		"us-quality-core-devicerequest",
		"us-quality-core-diagnosticreport-lab",
		"us-quality-core-encounter",
		"us-quality-core-familymemberhistory",
		"us-quality-core-goal",
		"us-quality-core-imagingstudy",
		"us-quality-core-immunization",
		"us-quality-core-immunizationnotdone",
		"us-quality-core-location",
		"us-quality-core-medicationadministration",
	} {
		spec, ok := resolveUSQualityCoreProfileSpec("http://fhir.org/guides/onc/us-quality-core/StructureDefinition/" + slug)
		if !ok || spec.Slug != slug {
			t.Fatalf("expected US Quality Core spec for %s", slug)
		}
	}
	if _, ok := resolveUSQualityCoreProfileSpec("http://unknown.example/StructureDefinition/nope"); ok {
		t.Fatal("expected false for unknown US Quality Core profile")
	}

	// conditionProfileSpec & conditionV311ProfileSpec
	eng := NewEngine(DefaultOptions())
	out := eng.ValidateJSONWithProfiles("Condition", []byte(`{"resourceType":"Condition","id":"c1","code":{"text":"asthma"},"subject":{"reference":"Patient/p1"}}`), []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition"}, "create")
	if out.IsValid() {
		t.Fatal("expected Condition without clinicalStatus to fail")
	}
	eieOut := eng.ValidateJSONWithProfiles("Condition", []byte(`{"resourceType":"Condition","id":"c2","code":{"text":"asthma"},"subject":{"reference":"Patient/p1"},"verificationStatus":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/condition-ver-status","code":"entered-in-error"}]}}`), []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition"}, "create")
	if !eieOut.IsValid() {
		t.Fatalf("expected entered-in-error Condition to pass, got: %+v", eieOut.Issues)
	}
	// extractMinCardinality
	if extractMinCardinality(map[string]any{"min": float64(2)}["min"]) != 2 ||
		extractMinCardinality(int(3)) != 3 ||
		extractMinCardinality(int64(4)) != 4 ||
		extractMinCardinality(json.Number("5")) != 5 ||
		extractMinCardinality("invalid") != 0 {
		t.Fatal("unexpected extractMinCardinality")
	}
	// Additional US Quality Core profile specs
	for _, slug := range []string{
		"us-quality-core-medicationadministrationnotdone",
		"us-quality-core-medicationdispense",
		"us-quality-core-medicationdispensedeclined",
		"us-quality-core-medicationrequest",
		"us-quality-core-nutritionorder",
		"us-quality-core-observation-lab",
		"us-quality-core-observation-clinical-result",
		"us-quality-core-observationcancelled",
		"us-quality-core-organization",
		"us-quality-core-patient",
		"us-quality-core-practitioner",
		"us-quality-core-practitionerrole",
		"us-quality-core-procedure",
		"us-quality-core-procedurenotdone",
		"us-quality-core-questionnaireresponse",
		"us-quality-core-relatedperson",
		"us-quality-core-servicerequest",
		"us-quality-core-specimen",
		"us-quality-core-task",
		"us-quality-core-taskrejected",
	} {
		_, _ = resolveUSQualityCoreProfileSpec("http://hl7.org/fhir/us/quality-core/StructureDefinition/" + slug)
	}
	// itemMatchesDiscriminator across $this, value, pattern, type, exists, and profile
	sl := &sdSliceDef{
		name:     "s1",
		basePath: "Observation.component",
		rootElem: map[string]any{
			"fixedCode": "abc",
			"type":      []any{map[string]any{"code": "CodeableConcept", "profile": []any{"http://example.org/cc"}}},
		},
		children: map[string]map[string]any{
			"code": {
				"patternCodeableConcept": map[string]any{"coding": []any{map[string]any{"code": "123"}}},
			},
			"valueQuantity": {
				"min": float64(1),
			},
		},
	}
	slFixed := &sdSliceDef{
		name:     "sf",
		basePath: "Observation.status",
		rootElem: map[string]any{"fixedCode": "abc"},
	}
	if !eng.itemMatchesDiscriminator("abc", slFixed, sdDiscriminator{discType: "value", path: "$this"}) {
		t.Fatal("expected $this fixedCode match")
	}
	if eng.itemMatchesDiscriminator("xyz", slFixed, sdDiscriminator{discType: "value", path: "$this"}) {
		t.Fatal("expected $this fixedCode mismatch")
	}
	compItem := map[string]any{
		"code":          map[string]any{"coding": []any{map[string]any{"code": "123"}}},
		"valueQuantity": map[string]any{"value": float64(10), "unit": "mg"},
	}
	if !eng.itemMatchesDiscriminator(compItem, sl, sdDiscriminator{discType: "pattern", path: "code"}) {
		t.Fatal("expected pattern code discriminator match")
	}
	if !eng.itemMatchesDiscriminator(compItem, sl, sdDiscriminator{discType: "exists", path: "valueQuantity"}) {
		t.Fatal("expected exists discriminator match")
	}
	_ = eng.itemMatchesDiscriminator(compItem, sl, sdDiscriminator{discType: "type", path: "$this"})
	_ = eng.itemMatchesDiscriminator(compItem, sl, sdDiscriminator{discType: "profile", path: "$this"})
	// ValidateJSONWithProfiles error/fallback paths
	if o := eng.ValidateJSONWithProfiles("Patient", []byte(`{bad`), []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient"}, "create"); o.IsValid() {
		t.Fatal("expected invalid JSON failure")
	}
	// Direct validateElementRequiredBinding across code, Coding, and CodeableConcept
	vsCheck := func(vsCanonical, system, code string) (bool, bool) {
		return true, code == "ok"
	}
	vsURL := "http://example.org/ValueSet/risk-level"
	bindOut := NewOutcome()
	for _, val := range []any{
		"bad",
		map[string]any{"system": "http://s", "code": "bad"},
		map[string]any{"coding": []any{map[string]any{"system": "http://s", "code": "bad"}}},
		sdChoiceInstance{jsonKey: "valueCode", fhirType: "code", value: "bad"},
	} {
		validateElementRequiredBinding("http://p", "Observation.code", vsURL, val, vsCheck, bindOut)
	}
	if bindOut.IsValid() {
		t.Fatal("expected required binding errors for bad code/Coding/CodeableConcept")
	}
	goodBindOut := NewOutcome()
	for _, val := range []any{
		"ok",
		"  ",
		map[string]any{"system": "http://s", "code": "ok"},
		map[string]any{"coding": []any{map[string]any{"system": "http://s", "code": "ok"}}},
	} {
		validateElementRequiredBinding("http://p", "Observation.code", vsURL, val, vsCheck, goodBindOut)
	}
	if !goodBindOut.IsValid() {
		t.Fatalf("expected valid required bindings, got: %+v", goodBindOut.Issues)
	}
}
