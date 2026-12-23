package validation

import (
	"regexp"
	"strings"

	annotationspb "github.com/google/fhir/go/proto/google/fhir/proto/annotations_go_proto"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// Standard FHIR R4 Primitive Format Regexes
var (
	// FHIR id regex: [A-Za-z0-9\-\.]{1,64}
	IDRegex = regexp.MustCompile(`^[A-Za-z0-9\-\.]{1,64}$`)

	// FHIR date regex: YYYY, YYYY-MM, or YYYY-MM-DD
	DateRegex = regexp.MustCompile(`^[0-9]{4}(-(0[1-9]|1[0-2])(-(0[1-9]|[12][0-9]|3[01]))?)?$`)

	// FHIR dateTime regex: YYYY, YYYY-MM, YYYY-MM-DD or full timestamp with timezone
	DateTimeRegex = regexp.MustCompile(`^[0-9]{4}(-(0[1-9]|1[0-2])(-(0[1-9]|[12][0-9]|3[01])(T([01][0-9]|2[0-3]):[0-5][0-9]:([0-5][0-9]|60)(\.[0-9]+)?(Z|(\+|\-)([01][0-9]|2[0-3]):[0-5][0-9]))?)?)?$`)

	// FHIR instant regex: full date + time + timezone required
	InstantRegex = regexp.MustCompile(`^[0-9]{4}-(0[1-9]|1[0-2])-(0[1-9]|[12][0-9]|3[01])T([01][0-9]|2[0-3]):[0-5][0-9]:([0-5][0-9]|60)(\.[0-9]+)?(Z|(\+|\-)([01][0-9]|2[0-3]):[0-5][0-9])$`)
)

// Standard Required ValueSets in FHIR R4
var (
	AdministrativeGenderValueSet = map[string]bool{
		"male": true, "female": true, "other": true, "unknown": true,
	}

	ObservationStatusValueSet = map[string]bool{
		"registered": true, "preliminary": true, "final": true,
		"amended": true, "corrected": true, "cancelled": true,
		"entered-in-error": true, "unknown": true,
	}

	ConditionClinicalStatusValueSet = map[string]bool{
		"active": true, "recurrence": true, "relapse": true,
		"inactive": true, "remission": true, "resolved": true,
	}

	ConditionVerificationStatusValueSet = map[string]bool{
		"unconfirmed": true, "provisional": true, "differential": true,
		"confirmed": true, "refuted": true, "entered-in-error": true,
	}

	EncounterStatusValueSet = map[string]bool{
		"planned": true, "arrived": true, "triaged": true,
		"in-progress": true, "onleave": true, "finished": true,
		"cancelled": true, "entered-in-error": true, "unknown": true,
	}

	MedicationRequestStatusValueSet = map[string]bool{
		"active": true, "on-hold": true, "cancelled": true, "completed": true,
		"entered-in-error": true, "stopped": true, "draft": true, "unknown": true,
	}

	MedicationRequestIntentValueSet = map[string]bool{
		"proposal": true, "plan": true, "order": true, "original-order": true,
		"reflex-order": true, "filler-order": true, "instance-order": true, "option": true,
	}

	RequestPriorityValueSet = map[string]bool{
		"routine": true, "urgent": true, "asap": true, "stat": true,
	}

	AllergyIntoleranceClinicalStatusValueSet = map[string]bool{
		"active": true, "inactive": true, "resolved": true,
	}

	AllergyIntoleranceVerificationStatusValueSet = map[string]bool{
		"unconfirmed": true, "confirmed": true, "refuted": true, "entered-in-error": true,
	}

	AllergyIntoleranceTypeValueSet = map[string]bool{
		"allergy": true, "intolerance": true,
	}

	AllergyIntoleranceCriticalityValueSet = map[string]bool{
		"low": true, "high": true, "unable-to-assess": true,
	}

	ProcedureStatusValueSet = map[string]bool{
		"preparation": true, "in-progress": true, "not-done": true, "on-hold": true,
		"stopped": true, "completed": true, "entered-in-error": true, "unknown": true,
	}

	DiagnosticReportStatusValueSet = map[string]bool{
		"registered": true, "partial": true, "preliminary": true, "final": true,
		"amended": true, "corrected": true, "appended": true, "cancelled": true,
		"entered-in-error": true, "unknown": true,
	}

	ImmunizationStatusValueSet = map[string]bool{
		"completed": true, "entered-in-error": true, "not-done": true,
	}

	SpecimenStatusValueSet = map[string]bool{
		"available": true, "unavailable": true, "unsatisfactory": true, "entered-in-error": true,
	}

	LocationStatusValueSet = map[string]bool{
		"active": true, "suspended": true, "inactive": true,
	}

	LocationModeValueSet = map[string]bool{
		"instance": true, "kind": true,
	}

	DocumentReferenceStatusValueSet = map[string]bool{
		"current": true, "superseded": true, "entered-in-error": true,
	}

	CarePlanStatusValueSet = map[string]bool{
		"draft": true, "active": true, "on-hold": true, "revoked": true,
		"completed": true, "entered-in-error": true, "unknown": true,
	}

	CarePlanIntentValueSet = map[string]bool{
		"proposal": true, "plan": true, "order": true, "option": true,
	}

	CareTeamStatusValueSet = map[string]bool{
		"proposed": true, "active": true, "suspended": true, "inactive": true, "entered-in-error": true,
	}

	GoalLifecycleStatusValueSet = map[string]bool{
		"proposed": true, "planned": true, "accepted": true, "active": true,
		"on-hold": true, "completed": true, "cancelled": true, "entered-in-error": true, "rejected": true,
	}

	ServiceRequestStatusValueSet = map[string]bool{
		"draft": true, "active": true, "on-hold": true, "revoked": true,
		"completed": true, "entered-in-error": true, "unknown": true,
	}

	ServiceRequestIntentValueSet = map[string]bool{
		"proposal": true, "plan": true, "directive": true, "order": true,
		"original-order": true, "reflex-order": true, "filler-order": true, "instance-order": true, "option": true,
	}

	CoverageStatusValueSet = map[string]bool{
		"active": true, "cancelled": true, "draft": true, "entered-in-error": true,
	}

	QuestionnaireResponseStatusValueSet = map[string]bool{
		"in-progress": true, "completed": true, "amended": true, "entered-in-error": true, "stopped": true,
	}

	MedicationDispenseStatusValueSet = map[string]bool{
		"preparation": true, "in-progress": true, "cancelled": true, "on-hold": true,
		"completed": true, "entered-in-error": true, "stopped": true, "declined": true, "unknown": true,
	}

	MedicationStatusValueSet = map[string]bool{
		"active": true, "inactive": true, "entered-in-error": true,
	}

	DeviceStatusValueSet = map[string]bool{
		"active": true, "inactive": true, "entered-in-error": true, "unknown": true,
	}
)

// ResourceSchema represents validation rules derived from a FHIR StructureDefinition.
type ResourceSchema struct {
	ResourceType     string
	Descriptor       protoreflect.MessageDescriptor
	AllowedFields    map[string]bool
	RequiredFields   []string
	CodeBindings     map[string]map[string]bool // field -> valid code set
	ValueSetURIs     map[string]string          // field -> ValueSet canonical URI
	DateFields       map[string]bool            // primitive Date fields derived from proto descriptor
	DateTimeFields   map[string]bool            // primitive DateTime fields derived from proto descriptor
	InstantFields    map[string]bool            // primitive Instant fields derived from proto descriptor
	ChoiceGroups     map[string][]string        // choice[x] base name -> concrete JSON field names
	ChildDescriptors map[string]protoreflect.MessageDescriptor
}

var commonResourceFields = []string{
	"resourceType", "id", "meta", "implicitRules", "language",
	"text", "contained", "extension", "modifierExtension",
}

var commonElementFields = []string{
	"id", "extension", "modifierExtension", "fhir_comments", "_value",
}

func buildFieldMap(fields ...[]string) map[string]bool {
	m := make(map[string]bool)
	for _, fList := range fields {
		for _, f := range fList {
			m[f] = true
		}
	}
	return m
}

type protoSchemaDetails struct {
	allowedFields    map[string]bool
	codeBindings     map[string]map[string]bool
	valueSetURIs     map[string]string
	dateFields       map[string]bool
	dateTimeFields   map[string]bool
	instantFields    map[string]bool
	choiceGroups     map[string][]string
	childDescriptors map[string]protoreflect.MessageDescriptor
}

func isPrimitiveWrapperDescriptor(md protoreflect.MessageDescriptor) bool {
	if md == nil {
		return false
	}
	if md.Fields().ByName("value_us") != nil {
		return true
	}
	if valFD := md.Fields().ByName("value"); valFD != nil && valFD.Kind() != protoreflect.MessageKind {
		return true
	}
	return false
}

func deriveProtoSchemaDetails(md protoreflect.MessageDescriptor) protoSchemaDetails {
	det := protoSchemaDetails{
		allowedFields:    buildFieldMap(commonResourceFields, commonElementFields),
		codeBindings:     make(map[string]map[string]bool),
		valueSetURIs:     make(map[string]string),
		dateFields:       make(map[string]bool),
		dateTimeFields:   make(map[string]bool),
		instantFields:    make(map[string]bool),
		choiceGroups:     make(map[string][]string),
		childDescriptors: make(map[string]protoreflect.MessageDescriptor),
	}
	if md == nil {
		return det
	}
	resTypeLower := strings.ToLower(string(md.Name()))
	oneofs := md.Oneofs()
	for i := 0; i < oneofs.Len(); i++ {
		od := oneofs.Get(i)
		det.allowedFields[string(od.Name())] = true
	}
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		jsonName := fd.JSONName()
		det.allowedFields[jsonName] = true
		if jsonName == "classValue" {
			det.allowedFields["class"] = true
		}
		if jsonName == "stringValue" {
			det.allowedFields["string"] = true
		}
		if fd.Kind() != protoreflect.MessageKind || fd.Message() == nil {
			continue
		}
		fmd := fd.Message()
		if fmd.Oneofs().ByName("choice") != nil {
			choiceFields := fmd.Fields()
			for j := 0; j < choiceFields.Len(); j++ {
				cfd := choiceFields.Get(j)
				optJSON := cfd.JSONName()
				if optJSON == "stringValue" {
					optJSON = "string"
				}
				if len(optJSON) == 0 {
					continue
				}
				choiceFieldName := jsonName + strings.ToUpper(optJSON[:1]) + optJSON[1:]
				det.allowedFields[choiceFieldName] = true
				det.choiceGroups[jsonName] = append(det.choiceGroups[jsonName], choiceFieldName)
				if cfd.Kind() == protoreflect.MessageKind && cfd.Message() != nil {
					cfmd := cfd.Message()
					switch string(cfmd.FullName()) {
					case "google.fhir.r4.core.Date":
						det.dateFields[choiceFieldName] = true
					case "google.fhir.r4.core.DateTime":
						det.dateTimeFields[choiceFieldName] = true
					case "google.fhir.r4.core.Instant":
						det.instantFields[choiceFieldName] = true
					default:
						if !isPrimitiveWrapperDescriptor(cfmd) {
							det.childDescriptors[choiceFieldName] = cfmd
						}
					}
				}
			}
			continue
		}
		if !isPrimitiveWrapperDescriptor(fmd) {
			det.childDescriptors[jsonName] = fmd
			if jsonName == "classValue" {
				det.childDescriptors["class"] = fmd
			}
		}
		if !fd.IsList() {
			switch string(fmd.FullName()) {
			case "google.fhir.r4.core.Date":
				det.dateFields[jsonName] = true
			case "google.fhir.r4.core.DateTime":
				det.dateTimeFields[jsonName] = true
			case "google.fhir.r4.core.Instant":
				if jsonName == "date" {
					det.dateTimeFields[jsonName] = true
				} else {
					det.instantFields[jsonName] = true
				}
			}
			if valFD := fmd.Fields().ByName("value"); valFD != nil && valFD.Kind() == protoreflect.EnumKind && valFD.Enum() != nil {
				enumVals := valFD.Enum().Values()
				codes := make(map[string]bool, enumVals.Len())
				for k := 0; k < enumVals.Len(); k++ {
					ev := enumVals.Get(k)
					if ev.Number() == 0 || string(ev.Name()) == "INVALID_UNINITIALIZED" {
						continue
					}
					rawName := strings.ToLower(string(ev.Name()))
					kebab := strings.ReplaceAll(rawName, "_", "-")
					codes[kebab] = true
					codes[rawName] = true
					if after, ok := strings.CutPrefix(rawName, "v_"); ok {
						codes[strings.ReplaceAll(after, "_", ".")] = true
					}
					if evOpts := ev.Options(); evOpts != nil && proto.HasExtension(evOpts, annotationspb.E_FhirOriginalCode) {
						if orig, ok := proto.GetExtension(evOpts, annotationspb.E_FhirOriginalCode).(string); ok && orig != "" {
							codes[orig] = true
							codes[strings.ToLower(orig)] = true
						}
					}
				}
				if len(codes) > 0 {
					det.codeBindings[jsonName] = codes
					det.valueSetURIs[jsonName] = "http://hl7.org/fhir/valueset/" + resTypeLower + "-" + strings.ToLower(jsonName)
				}
			}
		}
	}
	return det
}
