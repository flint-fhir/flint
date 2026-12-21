package validation

import (
	"maps"
)

var usCoreProfileSpecs = map[string]usCoreProfileSpec{
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient": {
		Slug:           "us-core-patient",
		ResourceType:   "Patient",
		RequiredFields: []string{"identifier", "name", "gender"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if ids, ok := resMap["identifier"].([]any); ok {
				hasSysAndVal := false
				for _, it := range ids {
					if m, ok := it.(map[string]any); ok {
						if extractStringOrWrapped(m["system"]) != "" && extractStringOrWrapped(m["value"]) != "" {
							hasSysAndVal = true
							break
						}
					}
				}
				if !hasSysAndVal {
					outcome.AddError(CodeRequired,
						"US Core profile us-core-patient requires at least one identifier with both system and value",
						"Patient.identifier")
				}
			}
			if names, ok := resMap["name"].([]any); ok {
				hasNamePart := false
				for _, it := range names {
					if m, ok := it.(map[string]any); ok {
						if extractStringOrWrapped(m["family"]) != "" || (m["given"] != nil && !isEmptyValue(m["given"])) {
							hasNamePart = true
							break
						}
					}
				}
				if !hasNamePart {
					outcome.AddError(CodeRequired,
						"US Core profile us-core-patient requires at least one name with family or given",
						"Patient.name")
				}
			}
		},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-vital-signs":                                               vitalSignsSpec("us-core-vital-signs", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-heart-rate":                                                vitalSignsSpec("us-core-heart-rate", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-respiratory-rate":                                          vitalSignsSpec("us-core-respiratory-rate", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-body-temperature":                                          vitalSignsSpec("us-core-body-temperature", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-body-weight":                                               vitalSignsSpec("us-core-body-weight", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-body-height":                                               vitalSignsSpec("us-core-body-height", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-head-circumference":                                        vitalSignsSpec("us-core-head-circumference", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-bmi":                                                       vitalSignsSpec("us-core-bmi", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-pulse-oximetry":                                            vitalSignsSpec("us-core-pulse-oximetry", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-pediatric-weight-for-height":                               vitalSignsSpec("us-core-pediatric-weight-for-height", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-pediatric-bmi-for-age":                                     vitalSignsSpec("us-core-pediatric-bmi-for-age", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-pediatric-head-occipital-frontal-circumference-percentile": vitalSignsSpec("us-core-pediatric-head-occipital-frontal-circumference-percentile", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-head-circumference-percentile":                             vitalSignsSpec("us-core-head-circumference-percentile", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/pediatric-weight-for-height":                                       vitalSignsSpec("pediatric-weight-for-height", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/pediatric-bmi-for-age":                                             vitalSignsSpec("pediatric-bmi-for-age", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/head-occipital-frontal-circumference-percentile":                   vitalSignsSpec("head-occipital-frontal-circumference-percentile", nil),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-blood-pressure":                                            vitalSignsSpec("us-core-blood-pressure", checkBloodPressureComponents),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-average-blood-pressure":                                    vitalSignsSpec("us-core-average-blood-pressure", checkAverageBloodPressureComponents),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-lab": {
		Slug:           "us-core-observation-lab",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject", "value[x]|dataAbsentReason|hasMember|component"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if _, ok := resMap["category"]; ok && !categoryContainsCode(resMap, "laboratory") {
				outcome.AddError(CodeInvalid,
					"US Core profile us-core-observation-lab requires category code 'laboratory'",
					"Observation.category")
			}
		},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-smokingstatus": {
		Slug:           "us-core-smokingstatus",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "valueCodeableConcept"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-care-experience-preference": {
		Slug:           "us-core-care-experience-preference",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "effective[x]", "value[x]|dataAbsentReason"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-treatment-intervention-preference": {
		Slug:           "us-core-treatment-intervention-preference",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "effective[x]", "value[x]|dataAbsentReason"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-simple-observation": {
		Slug:           "us-core-simple-observation",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-screening-assessment": {
		Slug:           "us-core-observation-screening-assessment",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-clinical-result": {
		Slug:           "us-core-observation-clinical-result",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-sdoh-assessment": {
		Slug:           "us-core-observation-sdoh-assessment",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-occupation": {
		Slug:           "us-core-observation-occupation",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-pregnancyintent": {
		Slug:           "us-core-observation-pregnancyintent",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "effective[x]", "value[x]|dataAbsentReason"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-pregnancystatus": {
		Slug:           "us-core-observation-pregnancystatus",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "effective[x]", "value[x]|dataAbsentReason"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-sexual-orientation": {
		Slug:           "us-core-observation-sexual-orientation",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "value[x]|dataAbsentReason"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-adi-documentreference": {
		Slug:           "us-core-adi-documentreference",
		ResourceType:   "DocumentReference",
		RequiredFields: []string{"status", "type", "category", "subject", "content"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-adi-documentation": {
		Slug:           "us-core-observation-adi-documentation",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject", "value[x]|dataAbsentReason"},
	},
	// HL7 Subscriptions R5 Backport IG v1.1.0 FHIR R4 profiles
	"http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-subscription": {
		Slug:           "backport-subscription",
		ResourceType:   "Subscription",
		RequiredFields: []string{"status", "reason", "criteria", "channel"},
	},
	"http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-subscription-status-r4": {
		Slug:           "backport-subscription-status-r4",
		ResourceType:   "Parameters",
		RequiredFields: []string{"parameter"},
	},
	"http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-subscription-notification-r4": {
		Slug:           "backport-subscription-notification-r4",
		ResourceType:   "Bundle",
		RequiredFields: []string{"type", "entry"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition":                          conditionV311ProfileSpec("us-core-condition"),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition-problems-health-concerns": conditionProfileSpec("us-core-condition-problems-health-concerns"),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-condition-encounter-diagnosis":      conditionProfileSpec("us-core-condition-encounter-diagnosis"),
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-encounter": {
		Slug:           "us-core-encounter",
		ResourceType:   "Encounter",
		RequiredFields: []string{"status", "class", "type", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medicationrequest": {
		Slug:           "us-core-medicationrequest",
		ResourceType:   "MedicationRequest",
		RequiredFields: []string{"status", "intent", "medication[x]", "subject", "requester"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-allergyintolerance": {
		Slug:           "us-core-allergyintolerance",
		ResourceType:   "AllergyIntolerance",
		RequiredFields: []string{"code", "patient"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if !verificationStatusIsEnteredInError(resMap) && !hasUSCoreRequiredElement(resMap, "clinicalStatus") {
				outcome.AddError(CodeRequired,
					"US Core profile us-core-allergyintolerance requires element \"clinicalStatus\" unless verificationStatus is entered-in-error",
					"AllergyIntolerance.clinicalStatus")
			}
		},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-procedure": {
		Slug:           "us-core-procedure",
		ResourceType:   "Procedure",
		RequiredFields: []string{"status", "code", "subject", "performed[x]"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-lab": {
		Slug:           "us-core-diagnosticreport-lab",
		ResourceType:   "DiagnosticReport",
		RequiredFields: []string{"status", "category", "code", "subject", "effective[x]|issued"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-diagnosticreport-note": {
		Slug:           "us-core-diagnosticreport-note",
		ResourceType:   "DiagnosticReport",
		RequiredFields: []string{"status", "category", "code", "subject", "effective[x]|issued"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-immunization": {
		Slug:           "us-core-immunization",
		ResourceType:   "Immunization",
		RequiredFields: []string{"status", "vaccineCode", "patient", "occurrence[x]"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitioner": {
		Slug:           "us-core-practitioner",
		ResourceType:   "Practitioner",
		RequiredFields: []string{"identifier", "name"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-organization": {
		Slug:           "us-core-organization",
		ResourceType:   "Organization",
		RequiredFields: []string{"active", "name"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-documentreference": {
		Slug:           "us-core-documentreference",
		ResourceType:   "DocumentReference",
		RequiredFields: []string{"status", "type", "category", "subject", "content"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-provenance": {
		Slug:           "us-core-provenance",
		ResourceType:   "Provenance",
		RequiredFields: []string{"target", "recorded", "agent"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-careplan": {
		Slug:           "us-core-careplan",
		ResourceType:   "CarePlan",
		RequiredFields: []string{"status", "intent", "category", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-careteam": {
		Slug:           "us-core-careteam",
		ResourceType:   "CareTeam",
		RequiredFields: []string{"status", "subject", "participant"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-goal": {
		Slug:           "us-core-goal",
		ResourceType:   "Goal",
		RequiredFields: []string{"lifecycleStatus", "description", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-servicerequest": {
		Slug:           "us-core-servicerequest",
		ResourceType:   "ServiceRequest",
		RequiredFields: []string{"status", "intent", "code", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-coverage": {
		Slug:           "us-core-coverage",
		ResourceType:   "Coverage",
		RequiredFields: []string{"status", "beneficiary", "payor"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-questionnaireresponse": {
		Slug:           "us-core-questionnaireresponse",
		ResourceType:   "QuestionnaireResponse",
		RequiredFields: []string{"status", "questionnaire", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medicationdispense": {
		Slug:           "us-core-medicationdispense",
		ResourceType:   "MedicationDispense",
		RequiredFields: []string{"status", "medication[x]", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-medication": {
		Slug:           "us-core-medication",
		ResourceType:   "Medication",
		RequiredFields: []string{"code"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-implantable-device": {
		Slug:           "us-core-implantable-device",
		ResourceType:   "Device",
		RequiredFields: []string{"type", "patient"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-practitionerrole": {
		Slug:           "us-core-practitionerrole",
		ResourceType:   "PractitionerRole",
		RequiredFields: []string{"practitioner|organization|code|specialty"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-relatedperson": {
		Slug:           "us-core-relatedperson",
		ResourceType:   "RelatedPerson",
		RequiredFields: []string{"patient", "relationship", "name"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-specimen": {
		Slug:           "us-core-specimen",
		ResourceType:   "Specimen",
		RequiredFields: []string{"type", "subject"},
	},
	"http://hl7.org/fhir/us/core/StructureDefinition/us-core-location": {
		Slug:           "us-core-location",
		ResourceType:   "Location",
		RequiredFields: []string{"name"},
	},
	// Base FHIR R4 vital-signs profiles (referenced by HL7 IPA v1.0.0 & US Core)
	"http://hl7.org/fhir/StructureDefinition/vitalsigns": vitalSignsSpec("vitalsigns", nil),
	"http://hl7.org/fhir/StructureDefinition/bp":         vitalSignsSpec("bp", checkBloodPressureComponents),
	"http://hl7.org/fhir/StructureDefinition/bodyweight": vitalSignsSpec("bodyweight", nil),
	"http://hl7.org/fhir/StructureDefinition/bodyheight": vitalSignsSpec("bodyheight", nil),
	"http://hl7.org/fhir/StructureDefinition/bodytemp":   vitalSignsSpec("bodytemp", nil),
	"http://hl7.org/fhir/StructureDefinition/heartrate":  vitalSignsSpec("heartrate", nil),
	"http://hl7.org/fhir/StructureDefinition/resprate":   vitalSignsSpec("resprate", nil),
	"http://hl7.org/fhir/StructureDefinition/bmi":        vitalSignsSpec("bmi", nil),
	"http://hl7.org/fhir/StructureDefinition/oxygensat":  vitalSignsSpec("oxygensat", nil),
	"http://hl7.org/fhir/StructureDefinition/headcircum": vitalSignsSpec("headcircum", nil),
	// HL7 International Patient Access (IPA) v1.0.0 profiles
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-patient": {
		Slug:           "ipa-patient",
		ResourceType:   "Patient",
		RequiredFields: []string{"identifier"},
	},
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-allergyintolerance": {
		Slug:           "ipa-allergyintolerance",
		ResourceType:   "AllergyIntolerance",
		RequiredFields: []string{"code", "patient"},
	},
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-condition":         conditionProfileSpec("ipa-condition"),
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-problem-list-item": conditionProfileSpec("ipa-problem-list-item"),
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-documentreference": {
		Slug:           "ipa-documentreference",
		ResourceType:   "DocumentReference",
		RequiredFields: []string{"status", "type", "subject", "content"},
	},
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-immunization": {
		Slug:           "ipa-immunization",
		ResourceType:   "Immunization",
		RequiredFields: []string{"status", "vaccineCode", "patient", "occurrence[x]"},
	},
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-medication": {
		Slug:           "ipa-medication",
		ResourceType:   "Medication",
		RequiredFields: []string{"code"},
	},
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-medicationrequest": {
		Slug:           "ipa-medicationrequest",
		ResourceType:   "MedicationRequest",
		RequiredFields: []string{"status", "intent", "medication[x]", "subject"},
	},
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-medicationstatement": {
		Slug:           "ipa-medicationstatement",
		ResourceType:   "MedicationStatement",
		RequiredFields: []string{"status", "medication[x]", "subject"},
	},
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-observation": {
		Slug:           "ipa-observation",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject"},
	},
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-practitioner": {
		Slug:           "ipa-practitioner",
		ResourceType:   "Practitioner",
		RequiredFields: []string{"name"},
	},
	"http://hl7.org/fhir/uv/ipa/StructureDefinition/ipa-practitionerrole": {
		Slug:           "ipa-practitionerrole",
		ResourceType:   "PractitionerRole",
		RequiredFields: []string{"practitioner|organization|code|specialty"},
	},
	// HL7 International Patient Summary (IPS) v1.1.0 profiles
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Bundle-uv-ips": {
		Slug:           "Bundle-uv-ips",
		ResourceType:   "Bundle",
		RequiredFields: []string{"identifier", "type", "timestamp", "entry"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if bType, _ := resMap["type"].(string); bType != "document" {
				outcome.AddError(CodeInvalid, "IPS Bundle-uv-ips requires Bundle.type = 'document'", "Bundle.type")
			}
			entries, _ := resMap["entry"].([]any)
			if len(entries) == 0 {
				outcome.AddError(CodeRequired, "IPS Bundle-uv-ips requires Composition as first entry", "Bundle.entry")
				return
			}
			firstEntry, _ := entries[0].(map[string]any)
			firstRes, _ := firstEntry["resource"].(map[string]any)
			if rt, _ := firstRes["resourceType"].(string); rt != "Composition" {
				outcome.AddError(CodeInvalid, "IPS Bundle-uv-ips first entry must be a Composition resource", "Bundle.entry[0].resource")
			}
		},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Composition-uv-ips": {
		Slug:           "Composition-uv-ips",
		ResourceType:   "Composition",
		RequiredFields: []string{"status", "type", "subject", "date", "author", "title", "section"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Patient-uv-ips": {
		Slug:           "Patient-uv-ips",
		ResourceType:   "Patient",
		RequiredFields: []string{"name", "birthDate"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/AllergyIntolerance-uv-ips": {
		Slug:           "AllergyIntolerance-uv-ips",
		ResourceType:   "AllergyIntolerance",
		RequiredFields: []string{"patient"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Condition-uv-ips": {
		Slug:           "Condition-uv-ips",
		ResourceType:   "Condition",
		RequiredFields: []string{"clinicalStatus", "code", "subject"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/MedicationStatement-uv-ips": {
		Slug:           "MedicationStatement-uv-ips",
		ResourceType:   "MedicationStatement",
		RequiredFields: []string{"status", "medication[x]", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/MedicationRequest-uv-ips": {
		Slug:           "MedicationRequest-uv-ips",
		ResourceType:   "MedicationRequest",
		RequiredFields: []string{"status", "intent", "medication[x]", "subject"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Medication-uv-ips": {
		Slug:           "Medication-uv-ips",
		ResourceType:   "Medication",
		RequiredFields: []string{"code"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Immunization-uv-ips": {
		Slug:           "Immunization-uv-ips",
		ResourceType:   "Immunization",
		RequiredFields: []string{"status", "vaccineCode", "patient", "occurrence[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Procedure-uv-ips": {
		Slug:           "Procedure-uv-ips",
		ResourceType:   "Procedure",
		RequiredFields: []string{"status", "code", "subject", "performed[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/DiagnosticReport-uv-ips": {
		Slug:           "DiagnosticReport-uv-ips",
		ResourceType:   "DiagnosticReport",
		RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Device-uv-ips": {
		Slug:           "Device-uv-ips",
		ResourceType:   "Device",
		RequiredFields: []string{"type"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Device-observer-uv-ips": {
		Slug:           "Device-observer-uv-ips",
		ResourceType:   "Device",
		RequiredFields: []string{"type"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/DeviceUseStatement-uv-ips": {
		Slug:           "DeviceUseStatement-uv-ips",
		ResourceType:   "DeviceUseStatement",
		RequiredFields: []string{"status", "subject", "device"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/ImagingStudy-uv-ips": {
		Slug:           "ImagingStudy-uv-ips",
		ResourceType:   "ImagingStudy",
		RequiredFields: []string{"status", "subject"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Media-observation-uv-ips": {
		Slug:           "Media-observation-uv-ips",
		ResourceType:   "Media",
		RequiredFields: []string{"status", "subject", "content"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-alcoholuse-uv-ips": {
		Slug:           "Observation-alcoholuse-uv-ips",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-pregnancy-edd-uv-ips": {
		Slug:           "Observation-pregnancy-edd-uv-ips",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-pregnancy-outcome-uv-ips": {
		Slug:           "Observation-pregnancy-outcome-uv-ips",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-pregnancy-status-uv-ips": {
		Slug:           "Observation-pregnancy-status-uv-ips",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-tobaccouse-uv-ips": {
		Slug:           "Observation-tobaccouse-uv-ips",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-results-uv-ips": {
		Slug:           "Observation-results-uv-ips",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-results-laboratory-uv-ips": {
		Slug:           "Observation-results-laboratory-uv-ips",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-results-pathology-uv-ips": {
		Slug:           "Observation-results-pathology-uv-ips",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Observation-results-radiology-uv-ips": {
		Slug:           "Observation-results-radiology-uv-ips",
		ResourceType:   "Observation",
		RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Organization-uv-ips": {
		Slug:           "Organization-uv-ips",
		ResourceType:   "Organization",
		RequiredFields: []string{"name"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Practitioner-uv-ips": {
		Slug:           "Practitioner-uv-ips",
		ResourceType:   "Practitioner",
		RequiredFields: []string{"name"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/PractitionerRole-uv-ips": {
		Slug:           "PractitionerRole-uv-ips",
		ResourceType:   "PractitionerRole",
		RequiredFields: []string{"practitioner|organization"},
	},
	"http://hl7.org/fhir/uv/ips/StructureDefinition/Specimen-uv-ips": {
		Slug:           "Specimen-uv-ips",
		ResourceType:   "Specimen",
		RequiredFields: []string{"type", "subject"},
	},
	// HL7 Da Vinci PDex Plan-Net v1.1.0 profiles
	"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Endpoint": {
		Slug:           "plannet-Endpoint",
		ResourceType:   "Endpoint",
		RequiredFields: []string{"status", "connectionType", "payloadType", "address"},
	},
	"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-HealthcareService": {
		Slug:           "plannet-HealthcareService",
		ResourceType:   "HealthcareService",
		RequiredFields: []string{"active", "category"},
	},
	"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-InsurancePlan": {
		Slug:           "plannet-InsurancePlan",
		ResourceType:   "InsurancePlan",
		RequiredFields: []string{"status", "type", "ownedBy"},
	},
	"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Location": {
		Slug:           "plannet-Location",
		ResourceType:   "Location",
		RequiredFields: []string{"status", "name"},
	},
	"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Network": {
		Slug:           "plannet-Network",
		ResourceType:   "Organization",
		RequiredFields: []string{"active", "type", "name"},
	},
	"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Organization": {
		Slug:           "plannet-Organization",
		ResourceType:   "Organization",
		RequiredFields: []string{"active", "name"},
	},
	"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-OrganizationAffiliation": {
		Slug:           "plannet-OrganizationAffiliation",
		ResourceType:   "OrganizationAffiliation",
		RequiredFields: []string{"active"},
	},
	"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-Practitioner": {
		Slug:           "plannet-Practitioner",
		ResourceType:   "Practitioner",
		RequiredFields: []string{"active", "name"},
	},
	"http://hl7.org/fhir/us/davinci-pdex-plan-net/StructureDefinition/plannet-PractitionerRole": {
		Slug:           "plannet-PractitionerRole",
		ResourceType:   "PractitionerRole",
		RequiredFields: []string{"active"},
	},
	// HL7 Da Vinci PDex US Drug Formulary v2.0.1 profiles
	"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-PayerInsurancePlan": {
		Slug:           "usdf-PayerInsurancePlan",
		ResourceType:   "InsurancePlan",
		RequiredFields: []string{"identifier", "status", "type", "coverage", "plan"},
	},
	"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-Formulary": {
		Slug:           "usdf-Formulary",
		ResourceType:   "InsurancePlan",
		RequiredFields: []string{"identifier", "status", "type"},
	},
	"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyItem": {
		Slug:           "usdf-FormularyItem",
		ResourceType:   "Basic",
		RequiredFields: []string{"code", "subject", "extension"},
	},
	"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-FormularyDrug": {
		Slug:           "usdf-FormularyDrug",
		ResourceType:   "MedicationKnowledge",
		RequiredFields: []string{"code", "status"},
	},
	"http://hl7.org/fhir/us/davinci-drug-formulary/StructureDefinition/usdf-InsurancePlanLocation": {
		Slug:           "usdf-InsurancePlanLocation",
		ResourceType:   "Location",
		RequiredFields: []string{"address|extension"},
	},
	// HL7 CARIN IG for Blue Button (C4BB) v2.0.0 profiles
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-Patient": {
		Slug:           "C4BB-Patient",
		ResourceType:   "Patient",
		RequiredFields: []string{"identifier", "name", "gender"},
	},
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-Coverage": {
		Slug:           "C4BB-Coverage",
		ResourceType:   "Coverage",
		RequiredFields: []string{"status", "subscriberId", "beneficiary", "relationship", "payor"},
	},
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-Organization": {
		Slug:           "C4BB-Organization",
		ResourceType:   "Organization",
		RequiredFields: []string{"active", "name"},
	},
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-Practitioner": {
		Slug:           "C4BB-Practitioner",
		ResourceType:   "Practitioner",
		RequiredFields: []string{"identifier", "name"},
	},
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-RelatedPerson": {
		Slug:           "C4BB-RelatedPerson",
		ResourceType:   "RelatedPerson",
		RequiredFields: []string{"active", "patient", "relationship", "name"},
	},
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit":                           c4bbEOBProfileSpec("C4BB-ExplanationOfBenefit", "", ""),
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Inpatient-Institutional":   c4bbEOBProfileSpec("C4BB-ExplanationOfBenefit-Inpatient-Institutional", "institutional", "inpatient"),
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Outpatient-Institutional":  c4bbEOBProfileSpec("C4BB-ExplanationOfBenefit-Outpatient-Institutional", "institutional", "outpatient"),
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Oral":                      c4bbEOBProfileSpec("C4BB-ExplanationOfBenefit-Oral", "oral", ""),
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Pharmacy":                  c4bbEOBProfileSpec("C4BB-ExplanationOfBenefit-Pharmacy", "pharmacy", ""),
	"http://hl7.org/fhir/us/carin-bb/StructureDefinition/C4BB-ExplanationOfBenefit-Professional-NonClinician": c4bbEOBProfileSpec("C4BB-ExplanationOfBenefit-Professional-NonClinician", "professional", ""),
	// HL7 Da Vinci HRex v1.0.0 & Payer Data Exchange (PDex) v2.0.0 profiles
	"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-parameters-member-match-in": {
		Slug:           "hrex-parameters-member-match-in",
		ResourceType:   "Parameters",
		RequiredFields: []string{"parameter"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			params, _ := resMap["parameter"].([]any)
			hasMP := false
			hasCTM := false
			for _, rawP := range params {
				if pm, ok := rawP.(map[string]any); ok {
					switch extractStringOrWrapped(pm["name"]) {
					case "MemberPatient":
						hasMP = true
					case "CoverageToMatch":
						hasCTM = true
					}
				}
			}
			if !hasMP || !hasCTM {
				outcome.AddError(CodeRequired, "HRex hrex-parameters-member-match-in requires MemberPatient and CoverageToMatch parameters", "Parameters.parameter")
			}
		},
	},
	"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-parameters-member-match-out": {
		Slug:           "hrex-parameters-member-match-out",
		ResourceType:   "Parameters",
		RequiredFields: []string{"parameter"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			params, _ := resMap["parameter"].([]any)
			if len(params) != 1 {
				outcome.AddError(CodeInvalid, "HRex hrex-parameters-member-match-out requires exactly 1 MemberIdentifier parameter", "Parameters.parameter")
				return
			}
			pm, _ := params[0].(map[string]any)
			if extractStringOrWrapped(pm["name"]) != "MemberIdentifier" || pm["valueIdentifier"] == nil {
				outcome.AddError(CodeRequired, "HRex hrex-parameters-member-match-out parameter must be MemberIdentifier with valueIdentifier", "Parameters.parameter[0]")
			}
		},
	},
	"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-coverage": {
		Slug:           "hrex-coverage",
		ResourceType:   "Coverage",
		RequiredFields: []string{"status", "beneficiary", "payor"},
	},
	"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-consent": {
		Slug:           "hrex-consent",
		ResourceType:   "Consent",
		RequiredFields: []string{"status", "scope", "category", "patient", "provision"},
	},
	"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-consent": {
		Slug:           "pdex-consent",
		ResourceType:   "Consent",
		RequiredFields: []string{"status", "scope", "category", "patient", "provision"},
	},
	"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-priorauthorization": {
		Slug:           "pdex-priorauthorization",
		ResourceType:   "ExplanationOfBenefit",
		RequiredFields: []string{"status", "type", "use", "patient", "created", "insurer", "provider", "outcome", "insurance", "item"},
		CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
			if use := extractStringOrWrapped(resMap["use"]); use != "" && use != "preauthorization" {
				outcome.AddError(CodeInvalid, "PDex pdex-priorauthorization requires ExplanationOfBenefit.use = 'preauthorization'", "ExplanationOfBenefit.use")
			}
		},
	},
	"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-device": {
		Slug:           "pdex-device",
		ResourceType:   "Device",
		RequiredFields: []string{"type", "patient"},
	},
	"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-medicationdispense": {
		Slug:           "pdex-medicationdispense",
		ResourceType:   "MedicationDispense",
		RequiredFields: []string{"status", "medication[x]", "subject"},
	},
	"http://hl7.org/fhir/us/davinci-pdex/StructureDefinition/pdex-provenance": {
		Slug:           "pdex-provenance",
		ResourceType:   "Provenance",
		RequiredFields: []string{"target", "recorded", "agent"},
	},
	// HL7 Da Vinci Prior Authorization Support (PAS) v2.0.1 / v2.2.1 profiles
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-subscription": {
		Slug:           "profile-subscription",
		ResourceType:   "Subscription",
		RequiredFields: []string{"status", "reason", "criteria", "channel"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-pas-request-bundle":          pasBundleProfileSpec("profile-pas-request-bundle", true),
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-pas-response-bundle":         pasBundleProfileSpec("profile-pas-response-bundle", false),
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-pas-inquiry-request-bundle":  pasBundleProfileSpec("profile-pas-inquiry-request-bundle", true),
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-pas-inquiry-response-bundle": pasBundleProfileSpec("profile-pas-inquiry-response-bundle", false),
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claim": {
		Slug:           "profile-claim",
		ResourceType:   "Claim",
		RequiredFields: []string{"identifier", "status", "type", "use", "patient", "created", "insurer", "provider", "priority", "insurance", "item"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claim-update": {
		Slug:           "profile-claim-update",
		ResourceType:   "Claim",
		RequiredFields: []string{"identifier", "status", "type", "use", "patient", "created", "insurer", "provider", "priority", "insurance"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claim-inquiry": {
		Slug:           "profile-claim-inquiry",
		ResourceType:   "Claim",
		RequiredFields: []string{"status", "type", "use", "patient", "created", "insurer", "provider", "priority", "insurance"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claimresponse": {
		Slug:           "profile-claimresponse",
		ResourceType:   "ClaimResponse",
		RequiredFields: []string{"identifier", "status", "type", "use", "patient", "created", "insurer", "outcome"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-claiminquiryresponse": {
		Slug:           "profile-claiminquiryresponse",
		ResourceType:   "ClaimResponse",
		RequiredFields: []string{"identifier", "status", "type", "use", "patient", "created", "insurer", "outcome"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-communicationrequest": {
		Slug:           "profile-communicationrequest",
		ResourceType:   "CommunicationRequest",
		RequiredFields: []string{"status", "category", "payload"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-task": {
		Slug:           "profile-task",
		ResourceType:   "Task",
		RequiredFields: []string{"status", "intent", "code"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-insurer": {
		Slug:           "profile-insurer",
		ResourceType:   "Organization",
		RequiredFields: []string{"identifier", "active", "type", "name"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-requestor": {
		Slug:           "profile-requestor",
		ResourceType:   "Organization",
		RequiredFields: []string{"identifier", "active", "type", "name"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-beneficiary": {
		Slug:           "profile-beneficiary",
		ResourceType:   "Patient",
		RequiredFields: []string{"identifier", "name"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-subscriber": {
		Slug:           "profile-subscriber",
		ResourceType:   "Patient",
		RequiredFields: []string{"identifier", "name"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-coverage": {
		Slug:           "profile-coverage",
		ResourceType:   "Coverage",
		RequiredFields: []string{"status", "beneficiary", "payor"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-encounter": {
		Slug:           "profile-encounter",
		ResourceType:   "Encounter",
		RequiredFields: []string{"status", "class", "subject"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-practitioner": {
		Slug:           "profile-practitioner",
		ResourceType:   "Practitioner",
		RequiredFields: []string{"identifier", "name"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-practitionerrole": {
		Slug:           "profile-practitionerrole",
		ResourceType:   "PractitionerRole",
		RequiredFields: []string{"practitioner|organization|code|specialty"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-location": {
		Slug:           "profile-location",
		ResourceType:   "Location",
		RequiredFields: []string{"name|address"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-servicerequest": {
		Slug:           "profile-servicerequest",
		ResourceType:   "ServiceRequest",
		RequiredFields: []string{"status", "intent", "code", "subject"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-devicerequest": {
		Slug:           "profile-devicerequest",
		ResourceType:   "DeviceRequest",
		RequiredFields: []string{"status", "intent", "subject"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-medicationrequest": {
		Slug:           "profile-medicationrequest",
		ResourceType:   "MedicationRequest",
		RequiredFields: []string{"status", "intent", "medication[x]", "subject"},
	},
	"http://hl7.org/fhir/us/davinci-pas/StructureDefinition/profile-nutritionorder": {
		Slug:           "profile-nutritionorder",
		ResourceType:   "NutritionOrder",
		RequiredFields: []string{"status", "intent", "patient", "dateTime"},
	},
	// HL7 Da Vinci HRex v1.1.0 / v1.2.0 additional profiles
	"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-practitioner": {
		Slug:           "hrex-practitioner",
		ResourceType:   "Practitioner",
		RequiredFields: []string{"identifier", "name"},
	},
	"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-practitionerrole": {
		Slug:           "hrex-practitionerrole",
		ResourceType:   "PractitionerRole",
		RequiredFields: []string{"practitioner|organization|code|specialty"},
	},
	"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-organization": {
		Slug:           "hrex-organization",
		ResourceType:   "Organization",
		RequiredFields: []string{"active", "name"},
	},
	"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-patient-demographics": {
		Slug:           "hrex-patient-demographics",
		ResourceType:   "Patient",
		RequiredFields: []string{"name"},
	},
	"http://hl7.org/fhir/us/davinci-hrex/StructureDefinition/hrex-task-data-request": {
		Slug:           "hrex-task-data-request",
		ResourceType:   "Task",
		RequiredFields: []string{"status", "intent", "code"},
	},
}

func registerProfileSpecs(specs map[string]usCoreProfileSpec) {
	maps.Copy(usCoreProfileSpecs, specs)
}
