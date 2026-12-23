package validation

import "github.com/flint-fhir/flint/fhirkit/codec"

// DefaultSchemas returns StructureDefinition validation schemas for all ~146 official
// HL7 FHIR R4 resource types (derived from compiled protobuf descriptors) overlaid with
// US Core v6.1.0 & v7.0.0 required element and ValueSet bindings across all 26 US Core types.
func DefaultSchemas() map[string]ResourceSchema {
	usCoreOverrides := map[string]ResourceSchema{
		"Patient": {
			ResourceType: "Patient",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "active", "name", "telecom", "gender",
				"birthDate", "deceased", "deceasedBoolean", "deceasedDateTime", "address",
				"maritalStatus", "multipleBirth", "multipleBirthBoolean", "multipleBirthInteger",
				"photo", "contact", "communication", "generalPractitioner",
				"managingOrganization", "link",
			}),
			RequiredFields: []string{}, // Patient has no mandatory 1..1 fields in base FHIR R4
			CodeBindings: map[string]map[string]bool{
				"gender": AdministrativeGenderValueSet,
			},
			ValueSetURIs: map[string]string{
				"gender": "http://hl7.org/fhir/valueset/administrative-gender",
			},
		},

		"Observation": {
			ResourceType: "Observation",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "basedOn", "partOf", "status", "category", "code",
				"subject", "focus", "encounter", "effective", "effectiveDateTime", "effectivePeriod",
				"effectiveTiming", "effectiveInstant", "issued", "performer", "value",
				"valueQuantity", "valueCodeableConcept", "valueString", "valueBoolean",
				"valueInteger", "valueRange", "valueRatio", "valueSampledData",
				"valueTime", "valueDateTime", "valuePeriod", "dataAbsentReason",
				"interpretation", "note", "bodySite", "method", "specimen",
				"device", "referenceRange", "hasMember", "derivedFrom", "component",
			}),
			RequiredFields: []string{"status", "code"},
			CodeBindings: map[string]map[string]bool{
				"status": ObservationStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/observation-status",
			},
		},

		"Condition": {
			ResourceType: "Condition",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "clinicalStatus", "verificationStatus", "category",
				"severity", "code", "bodySite", "subject", "encounter", "onset",
				"onsetDateTime", "onsetAge", "onsetPeriod", "onsetRange", "onsetString",
				"abatement", "abatementDateTime", "abatementAge", "abatementPeriod", "abatementRange",
				"abatementString", "recordedDate", "recorder", "asserter", "stage",
				"evidence", "note",
			}),
			RequiredFields: []string{"subject"},
			CodeBindings: map[string]map[string]bool{
				"clinicalStatus":     ConditionClinicalStatusValueSet,
				"verificationStatus": ConditionVerificationStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"clinicalStatus":     "http://hl7.org/fhir/valueset/condition-clinical",
				"verificationStatus": "http://hl7.org/fhir/valueset/condition-ver-status",
			},
		},

		"Encounter": {
			ResourceType: "Encounter",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "status", "statusHistory", "class", "classValue", "classHistory",
				"type", "serviceType", "priority", "subject", "episodeOfCare",
				"basedOn", "participant", "appointment", "period", "length",
				"reasonCode", "reasonReference", "diagnosis", "account",
				"hospitalization", "location", "serviceProvider", "partOf",
			}),
			RequiredFields: []string{"status", "class"},
			CodeBindings: map[string]map[string]bool{
				"status": EncounterStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/encounter-status",
			},
		},

		"Practitioner": {
			ResourceType: "Practitioner",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "active", "name", "telecom", "address", "gender",
				"birthDate", "photo", "qualification", "communication",
			}),
			RequiredFields: []string{},
			CodeBindings: map[string]map[string]bool{
				"gender": AdministrativeGenderValueSet,
			},
			ValueSetURIs: map[string]string{
				"gender": "http://hl7.org/fhir/valueset/administrative-gender",
			},
		},

		"MedicationRequest": {
			ResourceType: "MedicationRequest",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "status", "statusReason", "intent", "category", "priority",
				"doNotPerform", "reported", "reportedBoolean", "reportedReference",
				"medication", "medicationCodeableConcept", "medicationReference",
				"subject", "encounter", "supportingInformation", "authoredOn", "requester",
				"performer", "performerType", "recorder", "reasonCode", "reasonReference",
				"instantiatesCanonical", "instantiatesUri", "basedOn", "groupIdentifier",
				"courseOfTherapyType", "insurance", "note", "dosageInstruction",
				"dispenseRequest", "substitution", "priorPrescription", "detectedIssue",
				"eventHistory",
			}),
			RequiredFields: []string{"status", "intent", "medication", "subject"},
			CodeBindings: map[string]map[string]bool{
				"status":   MedicationRequestStatusValueSet,
				"intent":   MedicationRequestIntentValueSet,
				"priority": RequestPriorityValueSet,
			},
			ValueSetURIs: map[string]string{
				"status":   "http://hl7.org/fhir/valueset/medicationrequest-status",
				"intent":   "http://hl7.org/fhir/valueset/medicationrequest-intent",
				"priority": "http://hl7.org/fhir/valueset/request-priority",
			},
		},

		"AllergyIntolerance": {
			ResourceType: "AllergyIntolerance",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "clinicalStatus", "verificationStatus", "type", "category",
				"criticality", "code", "patient", "encounter", "onset",
				"onsetDateTime", "onsetAge", "onsetPeriod", "onsetRange", "onsetString",
				"recordedDate", "recorder", "asserter", "lastOccurrence", "note", "reaction",
			}),
			RequiredFields: []string{"patient"},
			CodeBindings: map[string]map[string]bool{
				"clinicalStatus":     AllergyIntoleranceClinicalStatusValueSet,
				"verificationStatus": AllergyIntoleranceVerificationStatusValueSet,
				"type":               AllergyIntoleranceTypeValueSet,
				"criticality":        AllergyIntoleranceCriticalityValueSet,
			},
			ValueSetURIs: map[string]string{
				"clinicalStatus":     "http://hl7.org/fhir/valueset/allergyintolerance-clinical",
				"verificationStatus": "http://hl7.org/fhir/valueset/allergyintolerance-verification",
				"type":               "http://hl7.org/fhir/valueset/allergy-intolerance-type",
				"criticality":        "http://hl7.org/fhir/valueset/allergy-intolerance-criticality",
			},
		},

		"Procedure": {
			ResourceType: "Procedure",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "instantiatesCanonical", "instantiatesUri", "basedOn", "partOf",
				"status", "statusReason", "category", "code", "subject", "encounter",
				"performed", "performedDateTime", "performedPeriod", "performedString",
				"performedAge", "performedRange", "recorder", "asserter", "performer",
				"location", "reasonCode", "reasonReference", "bodySite", "outcome",
				"report", "complication", "complicationDetail", "followUp", "note",
				"focalDevice", "usedReference", "usedCode",
			}),
			RequiredFields: []string{"status", "subject"},
			CodeBindings: map[string]map[string]bool{
				"status": ProcedureStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/event-status",
			},
		},

		"DiagnosticReport": {
			ResourceType: "DiagnosticReport",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "basedOn", "status", "category", "code", "subject",
				"encounter", "effective", "effectiveDateTime", "effectivePeriod",
				"issued", "performer", "resultsInterpreter", "specimen", "result",
				"imagingStudy", "media", "conclusion", "conclusionCode", "presentedForm",
			}),
			RequiredFields: []string{"status", "code"},
			CodeBindings: map[string]map[string]bool{
				"status": DiagnosticReportStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/diagnostic-report-status",
			},
		},

		"Immunization": {
			ResourceType: "Immunization",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "status", "statusReason", "vaccineCode", "patient",
				"encounter", "occurrence", "occurrenceDateTime", "occurrenceString",
				"recorded", "primarySource", "reportOrigin", "location", "manufacturer",
				"lotNumber", "expirationDate", "site", "route", "doseQuantity",
				"performer", "note", "reasonCode", "reasonReference", "isSubpotent",
				"subpotentReason", "education", "programEligibility", "fundingSource",
				"reaction", "protocolApplied",
			}),
			RequiredFields: []string{"status", "vaccineCode", "patient", "occurrence"},
			CodeBindings: map[string]map[string]bool{
				"status": ImmunizationStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/immunization-status",
			},
		},

		"Organization": {
			ResourceType: "Organization",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "active", "type", "name", "alias", "telecom",
				"address", "partOf", "contact", "endpoint",
			}),
			RequiredFields: []string{},
			CodeBindings:   map[string]map[string]bool{},
			ValueSetURIs:   map[string]string{},
		},

		"Specimen": {
			ResourceType: "Specimen",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "accessionIdentifier", "status", "type", "subject",
				"receivedTime", "parent", "request", "collection", "processing",
				"container", "condition", "note",
			}),
			RequiredFields: []string{"type", "subject"},
			CodeBindings: map[string]map[string]bool{
				"status": SpecimenStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/specimen-status",
			},
		},

		"Location": {
			ResourceType: "Location",
			AllowedFields: buildFieldMap(commonResourceFields, []string{
				"identifier", "status", "operationalStatus", "name", "alias",
				"description", "mode", "type", "telecom", "address", "physicalType",
				"position", "managingOrganization", "partOf", "hoursOfOperation",
				"availabilityExceptions", "endpoint",
			}),
			RequiredFields: []string{"name"},
			CodeBindings: map[string]map[string]bool{
				"status": LocationStatusValueSet,
				"mode":   LocationModeValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/location-status",
				"mode":   "http://hl7.org/fhir/valueset/location-mode",
			},
		},

		"DocumentReference": {
			ResourceType:   "DocumentReference",
			RequiredFields: []string{"status", "type", "subject", "content"},
			CodeBindings: map[string]map[string]bool{
				"status": DocumentReferenceStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/document-reference-status",
			},
		},

		"Provenance": {
			ResourceType:   "Provenance",
			RequiredFields: []string{"target", "recorded", "agent"},
			CodeBindings:   map[string]map[string]bool{},
			ValueSetURIs:   map[string]string{},
		},

		"CarePlan": {
			ResourceType:   "CarePlan",
			RequiredFields: []string{"status", "intent", "subject"},
			CodeBindings: map[string]map[string]bool{
				"status": CarePlanStatusValueSet,
				"intent": CarePlanIntentValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/request-status",
				"intent": "http://hl7.org/fhir/valueset/care-plan-intent",
			},
		},

		"CareTeam": {
			ResourceType:   "CareTeam",
			RequiredFields: []string{"subject"},
			CodeBindings: map[string]map[string]bool{
				"status": CareTeamStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/care-team-status",
			},
		},

		"Goal": {
			ResourceType:   "Goal",
			RequiredFields: []string{"lifecycleStatus", "description", "subject"},
			CodeBindings: map[string]map[string]bool{
				"lifecycleStatus": GoalLifecycleStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"lifecycleStatus": "http://hl7.org/fhir/valueset/goal-status",
			},
		},

		"ServiceRequest": {
			ResourceType:   "ServiceRequest",
			RequiredFields: []string{"status", "intent", "code", "subject"},
			CodeBindings: map[string]map[string]bool{
				"status":   ServiceRequestStatusValueSet,
				"intent":   ServiceRequestIntentValueSet,
				"priority": RequestPriorityValueSet,
			},
			ValueSetURIs: map[string]string{
				"status":   "http://hl7.org/fhir/valueset/request-status",
				"intent":   "http://hl7.org/fhir/valueset/request-intent",
				"priority": "http://hl7.org/fhir/valueset/request-priority",
			},
		},

		"Coverage": {
			ResourceType:   "Coverage",
			RequiredFields: []string{"status", "beneficiary", "payor"},
			CodeBindings: map[string]map[string]bool{
				"status": CoverageStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/fm-status",
			},
		},

		"QuestionnaireResponse": {
			ResourceType:   "QuestionnaireResponse",
			RequiredFields: []string{"status"},
			CodeBindings: map[string]map[string]bool{
				"status": QuestionnaireResponseStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/questionnaire-answers-status",
			},
		},

		"MedicationDispense": {
			ResourceType:   "MedicationDispense",
			RequiredFields: []string{"status", "medication", "subject"},
			CodeBindings: map[string]map[string]bool{
				"status": MedicationDispenseStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/medicationdispense-status",
			},
		},

		"Medication": {
			ResourceType:   "Medication",
			RequiredFields: []string{"code"},
			CodeBindings: map[string]map[string]bool{
				"status": MedicationStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/medication-status",
			},
		},

		"Device": {
			ResourceType:   "Device",
			RequiredFields: []string{}, // Device.type is 0..1 in base FHIR R4 (1..1 in us-core-implantable-device)
			CodeBindings: map[string]map[string]bool{
				"status": DeviceStatusValueSet,
			},
			ValueSetURIs: map[string]string{
				"status": "http://hl7.org/fhir/valueset/device-status",
			},
		},

		"Bundle": {
			ResourceType:   "Bundle",
			RequiredFields: []string{"type"},
		},

		"PractitionerRole": {
			ResourceType:   "PractitionerRole",
			RequiredFields: []string{},
			CodeBindings:   map[string]map[string]bool{},
			ValueSetURIs:   map[string]string{},
		},

		"RelatedPerson": {
			ResourceType:   "RelatedPerson",
			RequiredFields: []string{"patient"},
			CodeBindings: map[string]map[string]bool{
				"gender": AdministrativeGenderValueSet,
			},
			ValueSetURIs: map[string]string{
				"gender": "http://hl7.org/fhir/valueset/administrative-gender",
			},
		},
	}

	allDescs := codec.AllR4ResourceDescriptors()
	schemas := make(map[string]ResourceSchema, len(allDescs))
	for resType, md := range allDescs {
		det := deriveProtoSchemaDetails(md)
		if override, ok := usCoreOverrides[resType]; ok {
			for k := range override.AllowedFields {
				det.allowedFields[k] = true
			}
			for k, v := range override.CodeBindings {
				det.codeBindings[k] = v
			}
			for k, v := range override.ValueSetURIs {
				det.valueSetURIs[k] = v
			}
			override.Descriptor = md
			override.AllowedFields = det.allowedFields
			override.CodeBindings = det.codeBindings
			override.ValueSetURIs = det.valueSetURIs
			override.DateFields = det.dateFields
			override.DateTimeFields = det.dateTimeFields
			override.InstantFields = det.instantFields
			override.ChoiceGroups = det.choiceGroups
			override.ChildDescriptors = det.childDescriptors
			schemas[resType] = override
		} else {
			schemas[resType] = ResourceSchema{
				ResourceType:     resType,
				Descriptor:       md,
				AllowedFields:    det.allowedFields,
				RequiredFields:   []string{},
				CodeBindings:     det.codeBindings,
				ValueSetURIs:     det.valueSetURIs,
				DateFields:       det.dateFields,
				DateTimeFields:   det.dateTimeFields,
				InstantFields:    det.instantFields,
				ChoiceGroups:     det.choiceGroups,
				ChildDescriptors: det.childDescriptors,
			}
		}
	}
	for resType, override := range usCoreOverrides {
		if _, exists := schemas[resType]; !exists {
			schemas[resType] = override
		}
	}
	return schemas
}
