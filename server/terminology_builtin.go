package server

type terminologyConcept struct {
	System                string            `json:"system"`
	Code                  string            `json:"code"`
	Display               string            `json:"display,omitempty"`
	Language              string            `json:"-"`
	Parents               []string          `json:"-"`
	Properties            map[string]string `json:"-"`
	Version               string            `json:"-"`
	Definition            string            `json:"-"`
	Abstract              bool              `json:"-"`
	Inactive              bool              `json:"-"`
	Status                string            `json:"-"`
	ExplicitNotSelectable *bool             `json:"-"`
	ExplicitInactive      *bool             `json:"-"`
	ExplicitDeprecated    *bool             `json:"-"`
	ExplicitStatus        string            `json:"-"`
	DeprecatedInVS        bool              `json:"-"`
	TreeParent            string            `json:"-"`
	ChildCodes            []string          `json:"-"`
	TypedProps            []txPropertyValue `json:"-"`
	Designations          []txDesignation   `json:"-"`
	Extensions            []map[string]any  `json:"-"`
}

type builtInCodeSystemDef struct {
	Name     string
	URL      string
	Concepts []terminologyConcept
}

var builtInCodeSystems = map[string]builtInCodeSystemDef{
	"http://hl7.org/fhir/administrative-gender": {
		Name: "AdministrativeGender",
		URL:  "http://hl7.org/fhir/administrative-gender",
		Concepts: []terminologyConcept{
			{System: "http://hl7.org/fhir/administrative-gender", Code: "male", Display: "Male"},
			{System: "http://hl7.org/fhir/administrative-gender", Code: "female", Display: "Female"},
			{System: "http://hl7.org/fhir/administrative-gender", Code: "other", Display: "Other"},
			{System: "http://hl7.org/fhir/administrative-gender", Code: "unknown", Display: "Unknown"},
		},
	},
	"http://hl7.org/fhir/observation-status": {
		Name: "ObservationStatus",
		URL:  "http://hl7.org/fhir/observation-status",
		Concepts: []terminologyConcept{
			{System: "http://hl7.org/fhir/observation-status", Code: "registered", Display: "Registered"},
			{System: "http://hl7.org/fhir/observation-status", Code: "preliminary", Display: "Preliminary"},
			{System: "http://hl7.org/fhir/observation-status", Code: "final", Display: "Final"},
			{System: "http://hl7.org/fhir/observation-status", Code: "amended", Display: "Amended"},
			{System: "http://hl7.org/fhir/observation-status", Code: "corrected", Display: "Corrected"},
			{System: "http://hl7.org/fhir/observation-status", Code: "cancelled", Display: "Cancelled"},
			{System: "http://hl7.org/fhir/observation-status", Code: "entered-in-error", Display: "Entered in Error"},
			{System: "http://hl7.org/fhir/observation-status", Code: "unknown", Display: "Unknown"},
		},
	},
	"http://hl7.org/fhir/publication-status": {
		Name: "PublicationStatus",
		URL:  "http://hl7.org/fhir/publication-status",
		Concepts: []terminologyConcept{
			{System: "http://hl7.org/fhir/publication-status", Code: "draft", Display: "Draft"},
			{System: "http://hl7.org/fhir/publication-status", Code: "active", Display: "Active"},
			{System: "http://hl7.org/fhir/publication-status", Code: "retired", Display: "Retired"},
			{System: "http://hl7.org/fhir/publication-status", Code: "unknown", Display: "Unknown"},
		},
	},
	"http://terminology.hl7.org/CodeSystem/condition-clinical": {
		Name: "ConditionClinicalStatusCodes",
		URL:  "http://terminology.hl7.org/CodeSystem/condition-clinical",
		Concepts: []terminologyConcept{
			{System: "http://terminology.hl7.org/CodeSystem/condition-clinical", Code: "active", Display: "Active"},
			{System: "http://terminology.hl7.org/CodeSystem/condition-clinical", Code: "recurrence", Display: "Recurrence", Parents: []string{"active"}},
			{System: "http://terminology.hl7.org/CodeSystem/condition-clinical", Code: "relapse", Display: "Relapse", Parents: []string{"active"}},
			{System: "http://terminology.hl7.org/CodeSystem/condition-clinical", Code: "inactive", Display: "Inactive"},
			{System: "http://terminology.hl7.org/CodeSystem/condition-clinical", Code: "remission", Display: "Remission", Parents: []string{"inactive"}},
			{System: "http://terminology.hl7.org/CodeSystem/condition-clinical", Code: "resolved", Display: "Resolved", Parents: []string{"inactive"}},
		},
	},
	"http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical": {
		Name: "AllergyIntoleranceClinicalStatusCodes",
		URL:  "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical",
		Concepts: []terminologyConcept{
			{System: "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", Code: "active", Display: "Active"},
			{System: "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", Code: "inactive", Display: "Inactive"},
			{System: "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical", Code: "resolved", Display: "Resolved", Parents: []string{"inactive"}},
		},
	},
	"http://terminology.hl7.org/CodeSystem/observation-category": {
		Name: "ObservationCategoryCodes",
		URL:  "http://terminology.hl7.org/CodeSystem/observation-category",
		Concepts: []terminologyConcept{
			{System: "http://terminology.hl7.org/CodeSystem/observation-category", Code: "vital-signs", Display: "Vital Signs"},
			{System: "http://terminology.hl7.org/CodeSystem/observation-category", Code: "laboratory", Display: "Laboratory"},
			{System: "http://terminology.hl7.org/CodeSystem/observation-category", Code: "social-history", Display: "Social History"},
			{System: "http://terminology.hl7.org/CodeSystem/observation-category", Code: "imaging", Display: "Imaging"},
			{System: "http://terminology.hl7.org/CodeSystem/observation-category", Code: "survey", Display: "Survey"},
		},
	},
	"http://loinc.org": {
		Name: "LOINC",
		URL:  "http://loinc.org",
		Concepts: []terminologyConcept{
			{System: "http://loinc.org", Code: "8867-4", Display: "Heart rate"},
			{System: "http://loinc.org", Code: "85354-9", Display: "Blood pressure panel with all children optional"},
			{System: "http://loinc.org", Code: "8480-6", Display: "Systolic blood pressure", Parents: []string{"85354-9"}},
			{System: "http://loinc.org", Code: "8462-4", Display: "Diastolic blood pressure", Parents: []string{"85354-9"}},
			{System: "http://loinc.org", Code: "9279-1", Display: "Respiratory rate"},
			{System: "http://loinc.org", Code: "8310-5", Display: "Body temperature"},
			{System: "http://loinc.org", Code: "29463-7", Display: "Body weight"},
			{System: "http://loinc.org", Code: "8302-2", Display: "Body height"},
			{System: "http://loinc.org", Code: "39156-5", Display: "Body mass index (BMI) [Ratio]"},
			{System: "http://loinc.org", Code: "2708-6", Display: "Oxygen saturation in Arterial blood"},
			{System: "http://loinc.org", Code: "59408-5", Display: "Oxygen saturation in Arterial blood by Pulse oximetry"},
			{System: "http://loinc.org", Code: "72166-2", Display: "Tobacco smoking status"},
			{System: "http://loinc.org", Code: "96607-7", Display: "Blood pressure panel mean systolic and mean diastolic"},
			{System: "http://loinc.org", Code: "24323-8", Display: "Comprehensive metabolic 2000 panel - Serum or Plasma"},
			{System: "http://loinc.org", Code: "4548-4", Display: "Hemoglobin A1c/Hemoglobin.total in Blood"},
			{System: "http://loinc.org", Code: "2339-0", Display: "Glucose [Mass/volume] in Blood"},
		},
	},
	"http://snomed.info/sct": {
		Name: "SNOMED_CT",
		URL:  "http://snomed.info/sct",
		Concepts: []terminologyConcept{
			{System: "http://snomed.info/sct", Code: "73211009", Display: "Diabetes mellitus"},
			{System: "http://snomed.info/sct", Code: "44054006", Display: "Diabetes mellitus type 2", Parents: []string{"73211009"}},
			{System: "http://snomed.info/sct", Code: "38341003", Display: "Hypertensive disorder, systemic arterial"},
			{System: "http://snomed.info/sct", Code: "59621000", Display: "Essential hypertension", Parents: []string{"38341003"}},
			{System: "http://snomed.info/sct", Code: "71388002", Display: "Procedure"},
			{System: "http://snomed.info/sct", Code: "29303009", Display: "Electrocardiographic procedure", Parents: []string{"71388002"}},
			{System: "http://snomed.info/sct", Code: "119297000", Display: "Blood specimen"},
			{System: "http://snomed.info/sct", Code: "108252007", Display: "Laboratory procedure", Parents: []string{"71388002"}},
		},
	},
	"http://www.nlm.nih.gov/research/umls/rxnorm": {
		Name: "RxNorm",
		URL:  "http://www.nlm.nih.gov/research/umls/rxnorm",
		Concepts: []terminologyConcept{
			{System: "http://www.nlm.nih.gov/research/umls/rxnorm", Code: "860975", Display: "24 HR Metformin hydrochloride 500 MG Extended Release Oral Tablet"},
			{System: "http://www.nlm.nih.gov/research/umls/rxnorm", Code: "197361", Display: "Amlodipine 5 MG Oral Tablet"},
			{System: "http://www.nlm.nih.gov/research/umls/rxnorm", Code: "314076", Display: "Lisinopril 10 MG Oral Tablet"},
		},
	},
}

var builtInValueSetToCodeSystem = map[string]string{
	"http://hl7.org/fhir/ValueSet/administrative-gender":            "http://hl7.org/fhir/administrative-gender",
	"http://hl7.org/fhir/ValueSet/observation-status":               "http://hl7.org/fhir/observation-status",
	"http://hl7.org/fhir/ValueSet/publication-status":               "http://hl7.org/fhir/publication-status",
	"http://hl7.org/fhir/ValueSet/condition-clinical":               "http://terminology.hl7.org/CodeSystem/condition-clinical",
	"http://hl7.org/fhir/ValueSet/allergyintolerance-clinical":      "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical",
	"http://hl7.org/fhir/ValueSet/observation-category":             "http://terminology.hl7.org/CodeSystem/observation-category",
	"http://hl7.org/fhir/ValueSet/observation-vitalsignresult":      "http://loinc.org",
	"http://hl7.org/fhir/us/core/ValueSet/us-core-vital-signs":      "http://loinc.org",
	"http://hl7.org/fhir/ValueSet/condition-code":                   "http://snomed.info/sct",
	"http://hl7.org/fhir/us/core/ValueSet/us-core-condition-code":   "http://snomed.info/sct",
	"http://hl7.org/fhir/us/core/ValueSet/us-core-procedure-code":   "http://snomed.info/sct",
	"http://hl7.org/fhir/us/core/ValueSet/us-core-medication-codes": "http://www.nlm.nih.gov/research/umls/rxnorm",
}

// partialBuiltInCodeSystems identifies built-in sample subsets of large external code systems
// where an upstream federated terminology server should be consulted on local misses or expansions.
var partialBuiltInCodeSystems = map[string]bool{
	"http://loinc.org":                            true,
	"http://snomed.info/sct":                      true,
	"http://www.nlm.nih.gov/research/umls/rxnorm": true,
}

type conceptMapEntry struct {
	SourceSystem string
	SourceCode   string
	SourceDisp   string
	TargetSystem string
	TargetCode   string
	TargetDisp   string
	Equivalence  string
	MapURL       string
}

var builtInConceptMaps = []conceptMapEntry{
	{
		SourceSystem: "http://snomed.info/sct",
		SourceCode:   "38341003",
		SourceDisp:   "Hypertensive disorder, systemic arterial",
		TargetSystem: "http://hl7.org/fhir/sid/icd-10-cm",
		TargetCode:   "I10",
		TargetDisp:   "Essential (primary) hypertension",
		Equivalence:  "equivalent",
		MapURL:       "http://hl7.org/fhir/ConceptMap/cm-snomed-to-icd10",
	},
	{
		SourceSystem: "http://snomed.info/sct",
		SourceCode:   "59621000",
		SourceDisp:   "Essential hypertension",
		TargetSystem: "http://hl7.org/fhir/sid/icd-10-cm",
		TargetCode:   "I10",
		TargetDisp:   "Essential (primary) hypertension",
		Equivalence:  "equivalent",
		MapURL:       "http://hl7.org/fhir/ConceptMap/cm-snomed-to-icd10",
	},
	{
		SourceSystem: "http://snomed.info/sct",
		SourceCode:   "44054006",
		SourceDisp:   "Diabetes mellitus type 2",
		TargetSystem: "http://hl7.org/fhir/sid/icd-10-cm",
		TargetCode:   "E11.9",
		TargetDisp:   "Type 2 diabetes mellitus without complications",
		Equivalence:  "equivalent",
		MapURL:       "http://hl7.org/fhir/ConceptMap/cm-snomed-to-icd10",
	},
	{
		SourceSystem: "http://snomed.info/sct",
		SourceCode:   "73211009",
		SourceDisp:   "Diabetes mellitus",
		TargetSystem: "http://hl7.org/fhir/sid/icd-10-cm",
		TargetCode:   "E11.9",
		TargetDisp:   "Type 2 diabetes mellitus without complications",
		Equivalence:  "wider",
		MapURL:       "http://hl7.org/fhir/ConceptMap/cm-snomed-to-icd10",
	},
	{
		SourceSystem: "http://snomed.info/sct",
		SourceCode:   "195967001",
		SourceDisp:   "Asthma",
		TargetSystem: "http://hl7.org/fhir/sid/icd-10-cm",
		TargetCode:   "J45.909",
		TargetDisp:   "Unspecified asthma, uncomplicated",
		Equivalence:  "equivalent",
		MapURL:       "http://hl7.org/fhir/ConceptMap/cm-snomed-to-icd10",
	},
	{
		SourceSystem: "http://loinc.org",
		SourceCode:   "8867-4",
		SourceDisp:   "Heart rate",
		TargetSystem: "http://snomed.info/sct",
		TargetCode:   "364075005",
		TargetDisp:   "Heart rate",
		Equivalence:  "equivalent",
		MapURL:       "http://hl7.org/fhir/ConceptMap/cm-loinc-to-snomed",
	},
	{
		SourceSystem: "http://loinc.org",
		SourceCode:   "85354-9",
		SourceDisp:   "Blood pressure panel with all children optional",
		TargetSystem: "http://snomed.info/sct",
		TargetCode:   "75367002",
		TargetDisp:   "Blood pressure",
		Equivalence:  "equivalent",
		MapURL:       "http://hl7.org/fhir/ConceptMap/cm-loinc-to-snomed",
	},
	{
		SourceSystem: "http://loinc.org",
		SourceCode:   "4548-4",
		SourceDisp:   "Hemoglobin A1c/Hemoglobin.total in Blood",
		TargetSystem: "http://snomed.info/sct",
		TargetCode:   "43396009",
		TargetDisp:   "Hemoglobin A1c measurement",
		Equivalence:  "equivalent",
		MapURL:       "http://hl7.org/fhir/ConceptMap/cm-loinc-to-snomed",
	},
}
