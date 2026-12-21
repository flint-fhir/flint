package store

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/fhirutil"
)

// NewDynamicResourceExtractor returns an IndexExtractorFunc that uses protobuf reflection
// to extract standard FHIR R4 search parameters (tokens, strings, dates, quantities, and
// references) from any of the ~146 official HL7 FHIR R4 resource types.
func NewDynamicResourceExtractor(resType string, md protoreflect.MessageDescriptor) IndexExtractorFunc {
	return func(tenantID string, resID string, protoBytes []byte) (*SearchIndexes, error) {
		msg := dynamicpb.NewMessage(md)
		if err := proto.Unmarshal(protoBytes, msg); err != nil {
			return nil, fmt.Errorf("unmarshal %s: %w", resType, err)
		}
		if resID == "" {
			if idFD := md.Fields().ByName("id"); idFD != nil && msg.Has(idFD) {
				resID = extractWrappedString(msg.Get(idFD).Message())
			}
		}

		idx := &SearchIndexes{}
		extractFromMessage(idx, tenantID, resType, resID, msg, "", 0)
		return normalizeSearchIndexes(idx), nil
	}
}

func extractFromMessage(idx *SearchIndexes, tenantID, resType, resID string, msg protoreflect.Message, parentField string, depth int) {
	if !msg.IsValid() || depth > 2 {
		return
	}
	if depth == 0 && !strings.Contains(resID, "#") {
		extractExtensionsContainedAndCustomFromRoot(idx, tenantID, resType, resID, msg)
		if resType == "ExplanationOfBenefit" {
			extractExplanationOfBenefitDates(idx, tenantID, resType, resID, msg)
		}
	}

	msg.Range(func(fd protoreflect.FieldDescriptor, val protoreflect.Value) bool {
		fieldName := string(fd.Name())
		switch fieldName {
		case "meta":
			if depth == 0 && fd.Kind() == protoreflect.MessageKind && !fd.IsList() {
				extractMetaFromMessage(idx, tenantID, resType, resID, val.Message())
			}
			return true
		case "text":
			if depth == 0 && fd.Kind() == protoreflect.MessageKind && !fd.IsList() {
				extractNarrativeFromMessage(idx, tenantID, resType, resID, val.Message())
			}
			return true
		case "id", "implicit_rules", "language", "contained", "extension", "modifier_extension":
			return true
		}

		if fd.IsList() {
			list := val.List()
			for i := 0; i < list.Len(); i++ {
				extractSingleFieldValue(idx, tenantID, resType, resID, fd, list.Get(i), fieldName, parentField, depth)
			}
			return true
		}

		extractSingleFieldValue(idx, tenantID, resType, resID, fd, val, fieldName, parentField, depth)
		return true
	})
}

func extractMetaFromMessage(idx *SearchIndexes, tenantID, resType, resID string, metaMsg protoreflect.Message) {
	if idx == nil || !metaMsg.IsValid() {
		return
	}
	md := metaMsg.Descriptor()
	if srcFD := md.Fields().ByName("source"); srcFD != nil && metaMsg.Has(srcFD) && srcFD.Kind() == protoreflect.MessageKind {
		if src := strings.TrimSpace(extractWrappedString(metaMsg.Get(srcFD).Message())); src != "" {
			idx.URIs = append(idx.URIs, SpidxURI{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   "_source",
				SpValue:  src,
			})
			idx.Tokens = append(idx.Tokens, SpidxToken{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   "_source",
				SpValue:  src,
			})
		}
	}
	if profFD := md.Fields().ByName("profile"); profFD != nil && metaMsg.Has(profFD) && profFD.IsList() {
		list := metaMsg.Get(profFD).List()
		for i := 0; i < list.Len(); i++ {
			if prof := strings.TrimSpace(extractWrappedString(list.Get(i).Message())); prof != "" {
				idx.URIs = append(idx.URIs, SpidxURI{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   "_profile",
					SpValue:  prof,
				})
				idx.Tokens = append(idx.Tokens, SpidxToken{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   "_profile",
					SpValue:  prof,
				})
			}
		}
	}
	for _, fieldSpec := range []struct {
		field  string
		spName string
	}{
		{field: "security", spName: "_security"},
		{field: "tag", spName: "_tag"},
	} {
		fd := md.Fields().ByName(protoreflect.Name(fieldSpec.field))
		if fd == nil || !metaMsg.Has(fd) || !fd.IsList() {
			continue
		}
		list := metaMsg.Get(fd).List()
		for i := 0; i < list.Len(); i++ {
			cm := list.Get(i).Message()
			if !cm.IsValid() {
				continue
			}
			var sys, code, disp string
			if sysFD := cm.Descriptor().Fields().ByName("system"); sysFD != nil && cm.Has(sysFD) {
				sys = strings.TrimSpace(extractWrappedString(cm.Get(sysFD).Message()))
			}
			if codeFD := cm.Descriptor().Fields().ByName("code"); codeFD != nil && cm.Has(codeFD) {
				code = strings.TrimSpace(extractWrappedString(cm.Get(codeFD).Message()))
			}
			if dispFD := cm.Descriptor().Fields().ByName("display"); dispFD != nil && cm.Has(dispFD) {
				disp = fhirutil.NormalizeString(extractWrappedString(cm.Get(dispFD).Message()))
			}
			if code != "" || sys != "" {
				idx.Tokens = append(idx.Tokens, SpidxToken{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   fieldSpec.spName,
					SpSystem: sys,
					SpValue:  code,
				})
			}
			if disp != "" {
				idx.Strings = append(idx.Strings, SpidxString{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   fieldSpec.spName + ":text",
					SpValue:  disp,
				})
			}
		}
	}
}

func extractSingleFieldValue(
	idx *SearchIndexes,
	tenantID, resType, resID string,
	fd protoreflect.FieldDescriptor,
	val protoreflect.Value,
	fieldName, parentField string,
	depth int,
) {
	if fd.Kind() != protoreflect.MessageKind {
		return
	}
	subMsg := val.Message()
	if !subMsg.IsValid() {
		return
	}
	fullName := string(subMsg.Descriptor().FullName())

	switch fullName {
	case "google.fhir.r4.core.Identifier":
		spName := "identifier"
		if fieldName == "accession_identifier" {
			spName = "accession"
		}
		sys, v := extractIdentifier(subMsg)
		if v != "" {
			idx.Tokens = append(idx.Tokens, SpidxToken{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   spName,
				SpSystem: sys,
				SpValue:  v,
			})
		}
		if typeFD := subMsg.Descriptor().Fields().ByName("type"); typeFD != nil && subMsg.Has(typeFD) && typeFD.Kind() == protoreflect.MessageKind {
			extractCodeableConceptTextStrings(idx, tenantID, resType, resID, subMsg.Get(typeFD).Message(), []string{spName})
		}
		extractIdentifierOfTypeTokens(idx, tenantID, resType, resID, subMsg, spName)

	case "google.fhir.r4.core.CodeableConcept":
		spNames := mapCodeableConceptSpNames(resType, fieldName, parentField)
		extractCodeableConceptTokens(idx, tenantID, resType, resID, subMsg, spNames)

	case "google.fhir.r4.core.Coding":
		spNames := mapCodeableConceptSpNames(resType, fieldName, parentField)
		extractCodingToken(idx, tenantID, resType, resID, subMsg, spNames)

	case "google.fhir.r4.core.Reference":
		spNames := mapReferenceSpNames(resType, fieldName, parentField)
		extractReferenceIndex(idx, tenantID, resType, resID, subMsg, spNames)

	case "google.fhir.r4.core.HumanName":
		if parentField == "" {
			extractHumanNameStrings(idx, tenantID, resType, resID, subMsg)
		}

	case "google.fhir.r4.core.ContactPoint":
		extractContactPointTokens(idx, tenantID, resType, resID, subMsg)

	case "google.fhir.r4.core.Address":
		extractAddressStrings(idx, tenantID, resType, resID, subMsg)

	case "google.fhir.r4.core.Date", "google.fhir.r4.core.DateTime", "google.fhir.r4.core.Instant":
		spNames := mapDateSpNames(resType, fieldName, parentField)
		if t, ok := extractTemporalTime(subMsg); ok {
			for _, spName := range spNames {
				idx.Dates = append(idx.Dates, SpidxDate{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   spName,
					SpLow:    t,
					SpHigh:   t,
				})
			}
		}

	case "google.fhir.r4.core.Period":
		spNames := mapDateSpNames(resType, fieldName, parentField)
		startT, endT, ok := extractPeriodTimes(subMsg)
		if ok {
			for _, spName := range spNames {
				idx.Dates = append(idx.Dates, SpidxDate{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   spName,
					SpLow:    startT,
					SpHigh:   endT,
				})
			}
		}

	case "google.fhir.r4.core.String", "google.fhir.r4.core.Markdown":
		s := strings.TrimSpace(extractWrappedString(subMsg))
		if s != "" {
			spNames := mapStringSpNames(fieldName, parentField)
			for _, spName := range spNames {
				idx.Strings = append(idx.Strings, SpidxString{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   spName,
					SpValue:  fhirutil.NormalizeString(s),
				})
			}
			if resType == "Coverage" && fieldName == "subscriber_id" {
				idx.Tokens = append(idx.Tokens,
					SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: "subscriber-id", SpValue: s},
					SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: "identifier", SpValue: s},
				)
			}
		}

	case "google.fhir.r4.core.Canonical", "google.fhir.r4.core.Uri", "google.fhir.r4.core.Url", "google.fhir.r4.core.Oid", "google.fhir.r4.core.Uuid":
		s := strings.TrimSpace(extractWrappedString(subMsg))
		if s != "" {
			spName := strings.ReplaceAll(fieldName, "_", "-")
			if (fieldName == "uri" || fieldName == "canonical" || fieldName == "url") && parentField != "" {
				spName = strings.ReplaceAll(parentField, "_", "-")
			}
			idx.URIs = append(idx.URIs, SpidxURI{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   spName,
				SpValue:  s,
			})
			idx.Tokens = append(idx.Tokens, SpidxToken{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   spName,
				SpValue:  s,
			})
			if resType == "ConceptMap" && (spName == "source" || spName == "target") {
				aliasName := spName + "-uri"
				idx.URIs = append(idx.URIs, SpidxURI{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   aliasName,
					SpValue:  s,
				})
				idx.Tokens = append(idx.Tokens, SpidxToken{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   aliasName,
					SpValue:  s,
				})
			}
			if spName == "questionnaire" || spName == "instantiates-canonical" {
				targetType := ""
				targetID := s
				if spName == "questionnaire" {
					targetType = "Questionnaire"
				}
				if slashIdx := strings.LastIndex(s, "/"); slashIdx != -1 && slashIdx+1 < len(s) {
					tailID := s[slashIdx+1:]
					prefix := s[:slashIdx]
					if prevSlash := strings.LastIndex(prefix, "/"); prevSlash != -1 {
						targetType = prefix[prevSlash+1:]
					} else if prefix != "" && !strings.Contains(prefix, ":") {
						targetType = prefix
					}
					idx.References = append(idx.References, SpidxReference{
						TenantID:   tenantID,
						ResType:    resType,
						ResID:      resID,
						SpName:     spName,
						TargetType: targetType,
						TargetID:   tailID,
					})
				}
				idx.References = append(idx.References, SpidxReference{
					TenantID:   tenantID,
					ResType:    resType,
					ResID:      resID,
					SpName:     spName,
					TargetType: targetType,
					TargetID:   targetID,
				})
			}
		}

	case "google.fhir.r4.core.Quantity", "google.fhir.r4.core.SimpleQuantity", "google.fhir.r4.core.Age", "google.fhir.r4.core.Duration", "google.fhir.r4.core.Distance", "google.fhir.r4.core.Count", "google.fhir.r4.core.Money":
		extractQuantityFromMessage(idx, tenantID, resType, resID, subMsg, fieldName, parentField)

	case "google.fhir.r4.core.Boolean":
		boolSpName := ""
		switch {
		case fieldName == "active":
			boolSpName = "active"
		case fieldName == "deceased" || parentField == "deceased":
			boolSpName = "deceased"
		case fieldName == "do_not_perform" && parentField == "":
			boolSpName = "do-not-perform"
		}
		if boolSpName != "" {
			if valFD := subMsg.Descriptor().Fields().ByName("value"); valFD != nil && subMsg.Has(valFD) && valFD.Kind() == protoreflect.BoolKind {
				bVal := "false"
				if subMsg.Get(valFD).Bool() {
					bVal = "true"
				}
				idx.Tokens = append(idx.Tokens, SpidxToken{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   boolSpName,
					SpValue:  bVal,
				})
			}
		}

	default:
		// Check if this is an enum wrapper message (has a single enum "value" field)
		if enumStr, ok := extractEnumWrapper(subMsg); ok {
			spNames := mapEnumSpNames(fieldName, parentField)
			for _, spName := range spNames {
				idx.Tokens = append(idx.Tokens, SpidxToken{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   spName,
					SpValue:  enumStr,
				})
			}
			return
		}
		// Recurse into choice [x] wrappers (ValueX, EffectiveX, PerformedX, OccurrenceX, MedicationX, TargetX) or backbone elements
		nextParent := fieldName
		if parentField != "" {
			nextParent = parentField
		}
		extractFromMessage(idx, tenantID, resType, resID, subMsg, nextParent, depth+1)
	}
}
