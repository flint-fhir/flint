package store

import (
	"strconv"
	"strings"
	"unicode"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/pkg/fhirutil"
)

func mapEnumSpNames(fieldName, parentField string) []string {
	base := fieldName
	if parentField != "" && (fieldName == "status" || fieldName == "code") {
		base = parentField + "_" + fieldName
	}
	switch base {
	case "status":
		return []string{"status"}
	case "doc_status":
		return []string{"docstatus"}
	case "lifecycle_status":
		return []string{"lifecycle-status", "status"}
	case "clinical_status":
		return []string{"clinical-status"}
	case "verification_status":
		return []string{"verification-status"}
	case "intent":
		return []string{"intent"}
	case "priority":
		return []string{"priority"}
	case "gender":
		return []string{"gender"}
	case "mode":
		return []string{"mode"}
	case "criticality":
		return []string{"criticality"}
	default:
		return []string{strings.ReplaceAll(fieldName, "_", "-")}
	}
}

func mapCodeableConceptSpNames(resType, fieldName, parentField string) []string {
	effective := fieldName
	if fieldName == "codeable_concept" && parentField != "" {
		effective = parentField
	}
	switch effective {
	case "code", "medication", "product":
		if resType == "Observation" && effective == "code" {
			if parentField == "component" {
				return []string{"component-code", "combo-code"}
			}
			return []string{"code", "combo-code"}
		}
		if (resType == "PractitionerRole" || resType == "OrganizationAffiliation") && effective == "code" && parentField == "" {
			return []string{"role", "code"}
		}
		return []string{"code"}
	case "vaccine_code":
		return []string{"vaccine-code", "code"}
	case "class_value", "class":
		return []string{"class"}
	case "conclusion_code", "conclusion":
		return []string{"conclusion"}
	case "performer_type":
		return []string{"intended-performertype", "performer-type"}
	case "type":
		if resType == "HealthcareService" && parentField == "" {
			return []string{"service-type", "type"}
		}
		if resType == "InsurancePlan" {
			switch parentField {
			case "":
				return []string{"type"}
			case "plan":
				return []string{"plan-type"}
			case "coverage":
				return []string{"coverage-type"}
			default:
				return nil
			}
		}
		return []string{"type"}
	case "category":
		if resType == "HealthcareService" && parentField == "" {
			return []string{"service-category", "category"}
		}
		return []string{"category"}
	case "dose_form":
		return []string{"doseform", "dose-form"}
	case "clinical_status":
		return []string{"clinical-status"}
	case "verification_status":
		return []string{"verification-status"}
	case "specialty":
		return []string{"specialty"}
	case "role":
		return []string{"role"}
	case "relationship":
		return []string{"relationship"}
	case "body_site":
		return []string{"bodysite"}
	case "value":
		if resType == "Observation" {
			return []string{"value-concept", "combo-value-concept"}
		}
		return []string{"value"}
	case "description":
		if resType == "Goal" {
			return []string{"description", "code"}
		}
		return []string{"code"}
	default:
		return []string{strings.ReplaceAll(effective, "_", "-")}
	}
}

func mapReferenceSpNames(resType, fieldName, parentField string) []string {
	if parentField == "payee" && fieldName == "party" {
		return []string{"payee"}
	}
	if parentField == "care_team" && fieldName == "provider" {
		return []string{"care-team"}
	}
	effective := fieldName
	if fieldName == "reference" && parentField != "" {
		effective = parentField
	}
	if (fieldName == "who" || fieldName == "actor" || fieldName == "member" || fieldName == "individual") && parentField != "" {
		effective = parentField + "_" + fieldName
	}
	switch effective {
	case "patient":
		return []string{"patient"}
	case "subject":
		return []string{"subject"}
	case "beneficiary":
		return []string{"beneficiary", "patient"}
	case "for_value", "for":
		return []string{"patient", "subject", "for"}
	case "encounter", "context":
		return []string{"encounter"}
	case "practitioner", "Actor", "participant_individual":
		return []string{"practitioner"}
	case "organization", "managing_organization", "service_provider", "provided_by":
		if resType == "OrganizationAffiliation" && effective == "organization" {
			return []string{"primary-organization", "organization"}
		}
		return []string{"organization"}
	case "healthcare_service":
		return []string{"service", "healthcare-service"}
	case "coverage_area":
		if resType == "InsurancePlan" && parentField != "" {
			return nil
		}
		return []string{"coverage-area"}
	case "network":
		if resType == "InsurancePlan" && parentField != "" {
			return nil
		}
		return []string{"network"}
	case "custodian":
		return []string{"custodian", "organization"}
	case "authenticator":
		return []string{"authenticator"}
	case "relates_to_target":
		return []string{"relates-to"}
	case "location":
		return []string{"location"}
	case "performer", "performer_actor":
		return []string{"performer"}
	case "participant_member", "participant_actor":
		return []string{"participant"}
	case "requester":
		return []string{"requester"}
	case "author":
		return []string{"author"}
	case "target":
		return []string{"target"}
	case "agent_who":
		return []string{"agent"}
	case "payor":
		return []string{"payor"}
	case "medication":
		return []string{"medication"}
	case "device":
		return []string{"device"}
	case "questionnaire":
		return []string{"questionnaire"}
	case "part_of":
		return []string{"partof"}
	case "based_on":
		return []string{"based-on"}
	case "item":
		return []string{"item"}
	case "entity":
		if resType == "Group" {
			return []string{"member", "entity"}
		}
		return []string{"entity"}
	default:
		return []string{strings.ReplaceAll(effective, "_", "-")}
	}
}

func mapDateSpNames(resType, fieldName, parentField string) []string {
	effective := fieldName
	if (fieldName == "date" || fieldName == "date_time" || fieldName == "period" || fieldName == "instant") && parentField != "" {
		effective = parentField
	}
	switch effective {
	case "birth_date":
		return []string{"birthdate"}
	case "authored", "authored_on":
		return []string{"authored", "authoredon", "date"}
	case "recorded":
		return []string{"recorded", "date"}
	case "issued", "created", "indexed":
		return []string{"date", effective}
	case "effective":
		return []string{"date", "period", "effective", "effective-time"}
	case "period", "performed", "occurrence", "onset", "context":
		return []string{"date", "period"}
	case "due":
		if resType == "Goal" {
			return []string{"target-date", "date"}
		}
		return []string{"date"}
	case "when_handed_over":
		return []string{"whenhandedover", "date"}
	case "when_prepared":
		return []string{"whenprepared", "date"}
	case "value":
		if resType == "Observation" {
			return []string{"value-date"}
		}
		return []string{"date", "value"}
	default:
		return []string{"date", strings.ReplaceAll(effective, "_", "-")}
	}
}

func mapStringSpNames(fieldName, parentField string) []string {
	if parentField != "" && parentField != "value" {
		return nil
	}
	switch fieldName {
	case "name", "alias", "title", "description":
		return []string{"name", fieldName}
	case "udi_carrier", "device_identifier":
		return []string{"udi-carrier"}
	case "string_value":
		if parentField == "value" {
			return []string{"value-string"}
		}
		return nil
	default:
		return nil
	}
}

func snakeToPascal(s string) string {
	parts := strings.Split(s, "_")
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]) + strings.ToLower(p[1:]))
	}
	return b.String()
}

func extractNarrativeFromMessage(idx *SearchIndexes, tenantID, resType, resID string, narrativeMsg protoreflect.Message) {
	if idx == nil || !narrativeMsg.IsValid() {
		return
	}
	divFD := narrativeMsg.Descriptor().Fields().ByName("div")
	if divFD == nil || !narrativeMsg.Has(divFD) || divFD.Kind() != protoreflect.MessageKind {
		return
	}
	rawDiv := extractWrappedString(narrativeMsg.Get(divFD).Message())
	plain := fhirutil.NormalizeString(stripHTMLTags(rawDiv))
	if plain == "" {
		return
	}
	idx.Strings = append(idx.Strings, SpidxString{
		TenantID: tenantID,
		ResType:  resType,
		ResID:    resID,
		SpName:   "_text",
		SpValue:  plain,
	})
}

func stripHTMLTags(raw string) string {
	var b strings.Builder
	inTag := false
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '<' {
			inTag = true
			b.WriteByte(' ')
			continue
		}
		if c == '>' {
			inTag = false
			b.WriteByte(' ')
			continue
		}
		if !inTag {
			b.WriteByte(c)
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

func extractQuantityFromMessage(idx *SearchIndexes, tenantID, resType, resID string, qMsg protoreflect.Message, fieldName, parentField string) {
	if idx == nil || !qMsg.IsValid() {
		return
	}
	valFD := qMsg.Descriptor().Fields().ByName("value")
	if valFD == nil || !qMsg.Has(valFD) || valFD.Kind() != protoreflect.MessageKind {
		return
	}
	valStr := extractWrappedString(qMsg.Get(valFD).Message())
	numVal, err := strconv.ParseFloat(valStr, 64)
	if err != nil {
		return
	}
	var sys, code, unit string
	if sysFD := qMsg.Descriptor().Fields().ByName("system"); sysFD != nil && qMsg.Has(sysFD) {
		sys = extractWrappedString(qMsg.Get(sysFD).Message())
	}
	if codeFD := qMsg.Descriptor().Fields().ByName("code"); codeFD != nil && qMsg.Has(codeFD) {
		code = extractWrappedString(qMsg.Get(codeFD).Message())
	}
	if unitFD := qMsg.Descriptor().Fields().ByName("unit"); unitFD != nil && qMsg.Has(unitFD) {
		unit = extractWrappedString(qMsg.Get(unitFD).Message())
	}
	primaryCode := code
	if primaryCode == "" {
		primaryCode = unit
	}

	var spNames []string
	switch {
	case parentField == "component":
		spNames = []string{"component-value-quantity", "combo-value-quantity"}
	case parentField == "value" || fieldName == "quantity" || fieldName == "value":
		spNames = []string{"value-quantity", "combo-value-quantity"}
	default:
		spNames = []string{"value-quantity", strings.ReplaceAll(fieldName, "_", "-")}
	}
	for _, spName := range spNames {
		idx.Quantities = append(idx.Quantities, SpidxQuantity{
			TenantID: tenantID,
			ResType:  resType,
			ResID:    resID,
			SpName:   spName,
			SpSystem: sys,
			SpCode:   primaryCode,
			SpValue:  numVal,
		})
		if unit != "" && unit != primaryCode {
			idx.Quantities = append(idx.Quantities, SpidxQuantity{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   spName,
				SpSystem: sys,
				SpCode:   unit,
				SpValue:  numVal,
			})
		}
	}
}

func camelToKebab(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
