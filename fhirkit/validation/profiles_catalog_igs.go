package validation

func init() {
	registerProfileSpecs(map[string]usCoreProfileSpec{
		// HL7 Da Vinci Coverage Requirements Discovery (CRD) v2.0.1 / v2.2.1 profiles
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-appointment": {
			Slug:           "crd-profile-appointment",
			ResourceType:   "Appointment",
			RequiredFields: []string{"status", "participant"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-appointment-no-order": {
			Slug:           "crd-profile-appointment-no-order",
			ResourceType:   "Appointment",
			RequiredFields: []string{"status", "participant"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-appointment-with-order": {
			Slug:           "crd-profile-appointment-with-order",
			ResourceType:   "Appointment",
			RequiredFields: []string{"status", "basedOn", "participant"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-communicationrequest": {
			Slug:           "crd-profile-communicationrequest",
			ResourceType:   "CommunicationRequest",
			RequiredFields: []string{"status", "payload"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-coverage": {
			Slug:           "crd-profile-coverage",
			ResourceType:   "Coverage",
			RequiredFields: []string{"status", "beneficiary", "payor"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-device": {
			Slug:           "crd-profile-device",
			ResourceType:   "Device",
			RequiredFields: []string{"type"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-devicerequest": {
			Slug:           "crd-profile-devicerequest",
			ResourceType:   "DeviceRequest",
			RequiredFields: []string{"status", "intent", "code[x]", "subject"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-encounter": {
			Slug:           "crd-profile-encounter",
			ResourceType:   "Encounter",
			RequiredFields: []string{"status", "class", "subject"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-location": {
			Slug:           "crd-profile-location",
			ResourceType:   "Location",
			RequiredFields: []string{"status|name|address"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-medication": {
			Slug:           "crd-profile-medication",
			ResourceType:   "Medication",
			RequiredFields: []string{"code"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-medicationrequest": {
			Slug:           "crd-profile-medicationrequest",
			ResourceType:   "MedicationRequest",
			RequiredFields: []string{"status", "intent", "medication[x]", "subject"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-nutritionorder": {
			Slug:           "crd-profile-nutritionorder",
			ResourceType:   "NutritionOrder",
			RequiredFields: []string{"status", "intent", "patient", "dateTime"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-organization": {
			Slug:           "crd-profile-organization",
			ResourceType:   "Organization",
			RequiredFields: []string{"active", "name"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-patient": {
			Slug:           "crd-profile-patient",
			ResourceType:   "Patient",
			RequiredFields: []string{"identifier", "name"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-practitioner": {
			Slug:           "crd-profile-practitioner",
			ResourceType:   "Practitioner",
			RequiredFields: []string{"identifier", "name"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-practitionerrole": {
			Slug:           "crd-profile-practitionerrole",
			ResourceType:   "PractitionerRole",
			RequiredFields: []string{"practitioner|organization|code|specialty"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-servicerequest": {
			Slug:           "crd-profile-servicerequest",
			ResourceType:   "ServiceRequest",
			RequiredFields: []string{"status", "intent", "code", "subject"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-task": {
			Slug:           "crd-profile-task",
			ResourceType:   "Task",
			RequiredFields: []string{"status", "intent", "code"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-taskdispatch": {
			Slug:           "crd-profile-taskdispatch",
			ResourceType:   "Task",
			RequiredFields: []string{"status", "intent", "code"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-taskquestionnaire": {
			Slug:           "crd-profile-taskquestionnaire",
			ResourceType:   "Task",
			RequiredFields: []string{"status", "intent", "code"},
		},
		"http://hl7.org/fhir/us/davinci-crd/StructureDefinition/profile-visionprescription": {
			Slug:           "crd-profile-visionprescription",
			ResourceType:   "VisionPrescription",
			RequiredFields: []string{"status", "created", "patient", "dateWritten", "prescriber", "lensSpecification"},
		},
		// HL7 Da Vinci Documentation Templates and Rules (DTR) v2.0.1 / v2.2.0 & HL7 SDC profiles
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-qpackage-input-parameters": {
			Slug:           "dtr-qpackage-input-parameters",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-qpackage-output-parameters": {
			Slug:           "dtr-qpackage-output-parameters",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/DTR-QPackageBundle": {
			Slug:           "DTR-QPackageBundle",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "timestamp", "entry"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-qpackage-bundle": {
			Slug:           "dtr-qpackage-bundle",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "timestamp", "entry"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-base-questionnaire": {
			Slug:           "dtr-base-questionnaire",
			ResourceType:   "Questionnaire",
			RequiredFields: []string{"url", "version", "title", "status", "subjectType"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-std-questionnaire": {
			Slug:           "dtr-std-questionnaire",
			ResourceType:   "Questionnaire",
			RequiredFields: []string{"url", "version", "title", "status", "subjectType", "item"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaire-adapt": {
			Slug:           "dtr-questionnaire-adapt",
			ResourceType:   "Questionnaire",
			RequiredFields: []string{"url", "status"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaire-adapt-search": {
			Slug:           "dtr-questionnaire-adapt-search",
			ResourceType:   "Questionnaire",
			RequiredFields: []string{"url", "version", "title", "status", "subjectType"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaireresponse": {
			Slug:           "dtr-questionnaireresponse",
			ResourceType:   "QuestionnaireResponse",
			RequiredFields: []string{"questionnaire", "status", "subject"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-questionnaireresponse-adapt": {
			Slug:           "dtr-questionnaireresponse-adapt",
			ResourceType:   "QuestionnaireResponse",
			RequiredFields: []string{"questionnaire", "status", "subject"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-next-question-input-parameters": {
			Slug:           "dtr-next-question-input-parameters",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-next-question-output-parameters": {
			Slug:           "dtr-next-question-output-parameters",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		"http://hl7.org/fhir/us/davinci-dtr/StructureDefinition/dtr-log-errors-input-parameters": {
			Slug:           "dtr-log-errors-input-parameters",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		"http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire": {
			Slug:           "sdc-questionnaire",
			ResourceType:   "Questionnaire",
			RequiredFields: []string{"status"},
		},
		"http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-adapt": {
			Slug:           "sdc-questionnaire-adapt",
			ResourceType:   "Questionnaire",
			RequiredFields: []string{"status"},
		},
		"http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-adapt-srch": {
			Slug:           "sdc-questionnaire-adapt-srch",
			ResourceType:   "Questionnaire",
			RequiredFields: []string{"status"},
		},
		"http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaire-populate-exp": {
			Slug:           "sdc-questionnaire-populate-exp",
			ResourceType:   "Questionnaire",
			RequiredFields: []string{"status"},
		},
		"http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaireresponse": {
			Slug:           "sdc-questionnaireresponse",
			ResourceType:   "QuestionnaireResponse",
			RequiredFields: []string{"status"},
		},
		"http://hl7.org/fhir/uv/sdc/StructureDefinition/sdc-questionnaireresponse-adapt": {
			Slug:           "sdc-questionnaireresponse-adapt",
			ResourceType:   "QuestionnaireResponse",
			RequiredFields: []string{"questionnaire", "status"},
		},
		"http://hl7.org/fhir/uv/sdc/StructureDefinition/parameters-questionnaire-next-question-in": {
			Slug:           "parameters-questionnaire-next-question-in",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		"http://hl7.org/fhir/uv/sdc/StructureDefinition/parameters-questionnaire-next-question-out": {
			Slug:           "parameters-questionnaire-next-question-out",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		// US Core v5.0.1 & v9.0.0 additional profile URLs
		"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-social-history": {
			Slug:           "us-core-observation-social-history",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-imaging": {
			Slug:           "us-core-observation-imaging",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://hl7.org/fhir/us/core/StructureDefinition/us-core-observation-clinical-test": {
			Slug:           "us-core-observation-clinical-test",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://hl7.org/fhir/us/core/StructureDefinition/us-core-device": {
			Slug:           "us-core-device",
			ResourceType:   "Device",
			RequiredFields: []string{"type", "patient"},
		},
		"http://hl7.org/fhir/us/core/StructureDefinition/us-core-familymemberhistory": {
			Slug:           "us-core-familymemberhistory",
			ResourceType:   "FamilyMemberHistory",
			RequiredFields: []string{"status", "patient", "relationship"},
		},
		// SMART Scheduling Links IG profiles
		"http://fhir-registry.smarthealthit.org/StructureDefinition/vaccine-location": {
			Slug:           "vaccine-location",
			ResourceType:   "Location",
			RequiredFields: []string{"name", "telecom", "address"},
		},
		"http://fhir-registry.smarthealthit.org/StructureDefinition/vaccine-schedule": {
			Slug:           "vaccine-schedule",
			ResourceType:   "Schedule",
			RequiredFields: []string{"actor", "serviceType"},
		},
		"http://fhir-registry.smarthealthit.org/StructureDefinition/vaccine-slot": {
			Slug:           "vaccine-slot",
			ResourceType:   "Slot",
			RequiredFields: []string{"schedule", "status", "start", "end"},
		},
		// SMART Health Cards: Vaccination & Testing IG profiles
		"http://hl7.org/fhir/uv/smarthealthcards-vaccination/StructureDefinition/vaccination-credential-bundle": {
			Slug:           "vaccination-credential-bundle",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "entry"},
		},
		"http://hl7.org/fhir/uv/smarthealthcards-vaccination/StructureDefinition/vaccination-credential-bundle-dm": {
			Slug:           "vaccination-credential-bundle-dm",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "entry"},
		},
		"http://hl7.org/fhir/uv/smarthealthcards-vaccination/StructureDefinition/covid19-laboratory-bundle": {
			Slug:           "covid19-laboratory-bundle",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "entry"},
		},
		"http://hl7.org/fhir/uv/smarthealthcards-vaccination/StructureDefinition/covid19-laboratory-bundle-dm": {
			Slug:           "covid19-laboratory-bundle-dm",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "entry"},
		},
		// HRSA Uniform Data System (UDS+) IG v2.0.0 profiles
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-import-manifest": {
			Slug:           "uds-plus-import-manifest",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/de-identified-uds-plus-patient": {
			Slug:           "de-identified-uds-plus-patient",
			ResourceType:   "Patient",
			RequiredFields: []string{"gender"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/de-identified-uds-plus-relatedperson": {
			Slug:           "de-identified-uds-plus-relatedperson",
			ResourceType:   "RelatedPerson",
			RequiredFields: []string{"patient", "relationship"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-coverage": {
			Slug:           "uds-plus-coverage",
			ResourceType:   "Coverage",
			RequiredFields: []string{"status", "type", "beneficiary", "payor"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-diagnosis": {
			Slug:           "uds-plus-diagnosis",
			ResourceType:   "Condition",
			RequiredFields: []string{"code", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-encounter": {
			Slug:           "uds-plus-encounter",
			ResourceType:   "Encounter",
			RequiredFields: []string{"status", "class", "type", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-procedure": {
			Slug:           "uds-plus-procedure",
			ResourceType:   "Procedure",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-immunization": {
			Slug:           "uds-plus-immunization",
			ResourceType:   "Immunization",
			RequiredFields: []string{"status", "vaccineCode", "patient", "occurrence[x]"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-location": {
			Slug:           "uds-plus-location",
			ResourceType:   "Location",
			RequiredFields: []string{"name"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-allergyintolerance": {
			Slug:           "uds-plus-allergyintolerance",
			ResourceType:   "AllergyIntolerance",
			RequiredFields: []string{"code", "patient"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-adverseevent": {
			Slug:           "uds-plus-adverseevent",
			ResourceType:   "AdverseEvent",
			RequiredFields: []string{"actuality", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/de-identified-uds-plus-income-observation": {
			Slug:           "de-identified-uds-plus-income-observation",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-lab-observation": {
			Slug:           "uds-plus-lab-observation",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-clinical-result-observation": {
			Slug:           "uds-plus-clinical-result-observation",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-observation": {
			Slug:           "uds-plus-observation",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-medicationrequest": {
			Slug:           "uds-plus-medicationrequest",
			ResourceType:   "MedicationRequest",
			RequiredFields: []string{"status", "intent", "medication[x]", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-medicationstatement": {
			Slug:           "uds-plus-medicationstatement",
			ResourceType:   "MedicationStatement",
			RequiredFields: []string{"status", "medication[x]", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-servicerequest": {
			Slug:           "uds-plus-servicerequest",
			ResourceType:   "ServiceRequest",
			RequiredFields: []string{"status", "intent", "code", "subject"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-deidentify-operation-data-urls-parameter": {
			Slug:           "uds-plus-deidentify-operation-data-urls-parameter",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		"http://fhir.org/guides/hrsa/uds-plus/StructureDefinition/uds-plus-patient-reporting-parameters": {
			Slug:           "uds-plus-patient-reporting-parameters",
			ResourceType:   "Parameters",
			RequiredFields: []string{"parameter"},
		},
		// HL7 mCODE v3.0.0, Central Cancer Registry Reporting (CCRR) v1.0.0, ODH & US PH Library profiles
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-patient": {
			Slug:           "mcode-cancer-patient",
			ResourceType:   "Patient",
			RequiredFields: []string{"identifier", "name"},
		},
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-primary-cancer-condition": {
			Slug:           "mcode-primary-cancer-condition",
			ResourceType:   "Condition",
			RequiredFields: []string{"code", "subject"},
		},
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-secondary-cancer-condition": {
			Slug:           "mcode-secondary-cancer-condition",
			ResourceType:   "Condition",
			RequiredFields: []string{"code", "subject"},
		},
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-related-medication-request": {
			Slug:           "mcode-cancer-related-medication-request",
			ResourceType:   "MedicationRequest",
			RequiredFields: []string{"status", "intent", "medication[x]", "subject"},
		},
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-cancer-related-medication-administration": {
			Slug:           "mcode-cancer-related-medication-administration",
			ResourceType:   "MedicationAdministration",
			RequiredFields: []string{"status", "medication[x]", "subject", "effective[x]"},
		},
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-stage-group": {
			Slug:           "mcode-tnm-stage-group",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-primary-tumor-category": {
			Slug:           "mcode-tnm-primary-tumor-category",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-regional-nodes-category": {
			Slug:           "mcode-tnm-regional-nodes-category",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-tnm-distant-metastases-category": {
			Slug:           "mcode-tnm-distant-metastases-category",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://hl7.org/fhir/us/mcode/StructureDefinition/mcode-radiotherapy-course-summary": {
			Slug:           "mcode-radiotherapy-course-summary",
			ResourceType:   "Procedure",
			RequiredFields: []string{"status", "code", "subject", "performed[x]"},
		},
		"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/ccrr-content-bundle": {
			Slug:           "ccrr-content-bundle",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "entry"},
		},
		"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/ccrr-composition": {
			Slug:           "ccrr-composition",
			ResourceType:   "Composition",
			RequiredFields: []string{"identifier", "status", "type", "subject", "encounter", "date", "author", "title", "section"},
		},
		"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/central-cancer-registry-primary-cancer-condition": {
			Slug:           "central-cancer-registry-primary-cancer-condition",
			ResourceType:   "Condition",
			RequiredFields: []string{"code", "subject"},
		},
		"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/ccrr-medication-statement": {
			Slug:           "ccrr-medication-statement",
			ResourceType:   "MedicationStatement",
			RequiredFields: []string{"status", "medication[x]", "subject"},
		},
		"http://hl7.org/fhir/us/central-cancer-registry-reporting/StructureDefinition/ccrr-service-request": {
			Slug:           "ccrr-service-request",
			ResourceType:   "ServiceRequest",
			RequiredFields: []string{"status", "intent", "code", "subject"},
		},
		"http://hl7.org/fhir/us/odh/StructureDefinition/odh-UsualWork": {
			Slug:           "odh-UsualWork",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject", "effective[x]", "value[x]", "component"},
		},
		"http://hl7.org/fhir/us/odh/StructureDefinition/odh-PastOrPresentJob": {
			Slug:           "odh-PastOrPresentJob",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://hl7.org/fhir/us/ph-library/StructureDefinition/us-ph-encounter": {
			Slug:           "us-ph-encounter",
			ResourceType:   "Encounter",
			RequiredFields: []string{"status", "class", "type", "subject"},
		},
		"http://hl7.org/fhir/us/ph-library/StructureDefinition/us-ph-organization": {
			Slug:           "us-ph-organization",
			ResourceType:   "Organization",
			RequiredFields: []string{"active", "name"},
		},
		// HL7 Cancer Pathology Data Sharing (CPDS) v1.0.1 profiles
		"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-exchange-bundle": {
			Slug:           "us-pathology-exchange-bundle",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "timestamp", "entry"},
		},
		"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-diagnostic-report": {
			Slug:           "us-pathology-diagnostic-report",
			ResourceType:   "DiagnosticReport",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-specimen": {
			Slug:           "us-pathology-specimen",
			ResourceType:   "Specimen",
			RequiredFields: []string{"identifier", "accessionIdentifier", "type", "subject", "collection", "container"},
		},
		"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-service-request": {
			Slug:           "us-pathology-service-request",
			ResourceType:   "ServiceRequest",
			RequiredFields: []string{"status", "intent", "category", "code", "subject"},
		},
		"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-related-practitioner-role": {
			Slug:           "us-pathology-related-practitioner-role",
			ResourceType:   "PractitionerRole",
			RequiredFields: []string{"practitioner|organization|code|specialty"},
		},
		"http://hl7.org/fhir/us/cancer-reporting/StructureDefinition/us-pathology-related-practitioner": {
			Slug:           "us-pathology-related-practitioner",
			ResourceType:   "Practitioner",
			RequiredFields: []string{"identifier", "name"},
		},
		// HL7 At-Home In-Vitro Test Report v1.0.0 profiles
		"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Bundle-at-home-in-vitro-test": {
			Slug:           "Bundle-at-home-in-vitro-test",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "entry"},
			CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
				if extractStringOrWrapped(resMap["type"]) != "message" {
					outcome.AddError(CodeInvalid, "Bundle-at-home-in-vitro-test requires Bundle.type == 'message'", "Bundle.type")
				}
			},
		},
		"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/MessageHeader-at-home-in-vitro-test-results": {
			Slug:           "MessageHeader-at-home-in-vitro-test-results",
			ResourceType:   "MessageHeader",
			RequiredFields: []string{"source"},
		},
		"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/DiagnosticReport-at-home-in-vitro-results": {
			Slug:           "DiagnosticReport-at-home-in-vitro-results",
			ResourceType:   "DiagnosticReport",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Patient-at-home-in-vitro-test": {
			Slug:           "Patient-at-home-in-vitro-test",
			ResourceType:   "Patient",
			RequiredFields: []string{"identifier", "name"},
		},
		"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Observation-at-home-in-vitro-test-result": {
			Slug:           "Observation-at-home-in-vitro-test-result",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Specimen-at-home-in-vitro-test": {
			Slug:           "Specimen-at-home-in-vitro-test",
			ResourceType:   "Specimen",
			RequiredFields: []string{"type", "subject"},
		},
		"http://hl7.org/fhir/us/home-lab-report/StructureDefinition/Device-at-home-in-vitro-test": {
			Slug:           "Device-at-home-in-vitro-test",
			ResourceType:   "Device",
			RequiredFields: []string{"deviceName"},
		},
		// HL7 SMART App Launch STU2.2 User-Access Brands profiles
		"http://hl7.org/fhir/smart-app-launch/StructureDefinition/user-access-brands-bundle": {
			Slug:           "user-access-brands-bundle",
			ResourceType:   "Bundle",
			RequiredFields: []string{"type", "timestamp", "entry"},
			CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
				if extractStringOrWrapped(resMap["type"]) != "collection" {
					outcome.AddError(CodeInvalid, "user-access-brands-bundle requires Bundle.type == 'collection'", "Bundle.type")
				}
			},
		},
		"http://hl7.org/fhir/smart-app-launch/StructureDefinition/user-access-brand": {
			Slug:           "user-access-brand",
			ResourceType:   "Organization",
			RequiredFields: []string{"active", "name"},
		},
		"http://hl7.org/fhir/smart-app-launch/StructureDefinition/user-access-endpoint": {
			Slug:           "user-access-endpoint",
			ResourceType:   "Endpoint",
			RequiredFields: []string{"status", "connectionType", "payloadType", "address"},
		},
		// HL7 AU Core v1.0.0 & v2.0.0 profiles
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-patient": {
			Slug:           "au-core-patient",
			ResourceType:   "Patient",
			RequiredFields: []string{"name"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-allergyintolerance": {
			Slug:           "au-core-allergyintolerance",
			ResourceType:   "AllergyIntolerance",
			RequiredFields: []string{"code", "patient"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-condition": {
			Slug:           "au-core-condition",
			ResourceType:   "Condition",
			RequiredFields: []string{"code", "subject"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-encounter": {
			Slug:           "au-core-encounter",
			ResourceType:   "Encounter",
			RequiredFields: []string{"status", "class", "subject"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-immunization": {
			Slug:           "au-core-immunization",
			ResourceType:   "Immunization",
			RequiredFields: []string{"status", "vaccineCode", "patient", "occurrence[x]"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-location": {
			Slug:           "au-core-location",
			ResourceType:   "Location",
			RequiredFields: []string{"name"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-medication": {
			Slug:           "au-core-medication",
			ResourceType:   "Medication",
			RequiredFields: []string{"code"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-medicationrequest": {
			Slug:           "au-core-medicationrequest",
			ResourceType:   "MedicationRequest",
			RequiredFields: []string{"status", "intent", "medication[x]", "subject"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-medicationstatement": {
			Slug:           "au-core-medicationstatement",
			ResourceType:   "MedicationStatement",
			RequiredFields: []string{"status", "medication[x]", "subject"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-organization": {
			Slug:           "au-core-organization",
			ResourceType:   "Organization",
			RequiredFields: []string{"name"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-practitioner": {
			Slug:           "au-core-practitioner",
			ResourceType:   "Practitioner",
			RequiredFields: []string{"name"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-practitionerrole": {
			Slug:           "au-core-practitionerrole",
			ResourceType:   "PractitionerRole",
			RequiredFields: []string{"practitioner|organization|code|specialty"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-procedure": {
			Slug:           "au-core-procedure",
			ResourceType:   "Procedure",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-relatedperson": {
			Slug:           "au-core-relatedperson",
			ResourceType:   "RelatedPerson",
			RequiredFields: []string{"patient"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-healthcareservice": {
			Slug:           "au-core-healthcareservice",
			ResourceType:   "HealthcareService",
			RequiredFields: []string{"name"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-bodyweight": {
			Slug:           "au-core-bodyweight",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-bloodpressure": {
			Slug:           "au-core-bloodpressure",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-bodyheight": {
			Slug:           "au-core-bodyheight",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-bodytemp": {
			Slug:           "au-core-bodytemp",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-heartrate": {
			Slug:           "au-core-heartrate",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-waistcircum": {
			Slug:           "au-core-waistcircum",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-resprate": {
			Slug:           "au-core-resprate",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-diagnosticresult": {
			Slug:           "au-core-diagnosticresult",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-diagnosticresult-path": {
			Slug:           "au-core-diagnosticresult-path",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://hl7.org.au/fhir/core/StructureDefinition/au-core-smokingstatus": {
			Slug:           "au-core-smokingstatus",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://hl7.org.au/fhir/StructureDefinition/au-diagnosticreport": {
			Slug:           "au-diagnosticreport",
			ResourceType:   "DiagnosticReport",
			RequiredFields: []string{"status", "code", "subject"},
		},
		// HL7 AU Patient Summary (AU PS) v1.0.0 profiles
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-bundle": {
			Slug:           "au-ps-bundle",
			ResourceType:   "Bundle",
			RequiredFields: []string{"identifier", "type", "timestamp", "entry"},
			CustomCheck: func(resType string, resMap map[string]any, outcome *Outcome) {
				if bType, _ := resMap["type"].(string); bType != "document" {
					outcome.AddError(CodeInvalid, "AU PS au-ps-bundle requires Bundle.type = 'document'", "Bundle.type")
				}
				entries, _ := resMap["entry"].([]any)
				if len(entries) == 0 {
					outcome.AddError(CodeRequired, "AU PS au-ps-bundle requires Composition as first entry", "Bundle.entry")
					return
				}
				firstEntry, _ := entries[0].(map[string]any)
				firstRes, _ := firstEntry["resource"].(map[string]any)
				if rt, _ := firstRes["resourceType"].(string); rt != "Composition" {
					outcome.AddError(CodeInvalid, "AU PS au-ps-bundle first entry must be a Composition resource", "Bundle.entry[0].resource")
				}
			},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-composition": {
			Slug:           "au-ps-composition",
			ResourceType:   "Composition",
			RequiredFields: []string{"status", "type", "subject", "date", "author", "title", "section"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-patient": {
			Slug:           "au-ps-patient",
			ResourceType:   "Patient",
			RequiredFields: []string{"name"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-allergyintolerance": {
			Slug:           "au-ps-allergyintolerance",
			ResourceType:   "AllergyIntolerance",
			RequiredFields: []string{"code", "patient"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-condition": {
			Slug:           "au-ps-condition",
			ResourceType:   "Condition",
			RequiredFields: []string{"code", "subject"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-encounter": {
			Slug:           "au-ps-encounter",
			ResourceType:   "Encounter",
			RequiredFields: []string{"status", "class", "subject"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-immunization": {
			Slug:           "au-ps-immunization",
			ResourceType:   "Immunization",
			RequiredFields: []string{"status", "vaccineCode", "patient", "occurrence[x]"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-medication": {
			Slug:           "au-ps-medication",
			ResourceType:   "Medication",
			RequiredFields: []string{"code"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-medicationrequest": {
			Slug:           "au-ps-medicationrequest",
			ResourceType:   "MedicationRequest",
			RequiredFields: []string{"status", "intent", "medication[x]", "subject"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-medicationstatement": {
			Slug:           "au-ps-medicationstatement",
			ResourceType:   "MedicationStatement",
			RequiredFields: []string{"status", "medication[x]", "subject"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-diagnosticresult-path": {
			Slug:           "au-ps-diagnosticresult-path",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-smokingstatus": {
			Slug:           "au-ps-smokingstatus",
			ResourceType:   "Observation",
			RequiredFields: []string{"status", "category", "code", "subject", "effective[x]"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-organization": {
			Slug:           "au-ps-organization",
			ResourceType:   "Organization",
			RequiredFields: []string{"name"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-practitioner": {
			Slug:           "au-ps-practitioner",
			ResourceType:   "Practitioner",
			RequiredFields: []string{"name"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-practitionerrole": {
			Slug:           "au-ps-practitionerrole",
			ResourceType:   "PractitionerRole",
			RequiredFields: []string{"practitioner|organization|code|specialty"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-procedure": {
			Slug:           "au-ps-procedure",
			ResourceType:   "Procedure",
			RequiredFields: []string{"status", "code", "subject"},
		},
		"http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-relatedperson": {
			Slug:           "au-ps-relatedperson",
			ResourceType:   "RelatedPerson",
			RequiredFields: []string{"patient"},
		},
	})
}
