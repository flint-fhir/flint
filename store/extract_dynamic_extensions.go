package store

import (
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/pkg/fhirutil"
)

func extractExtensionsContainedAndCustomFromRoot(idx *SearchIndexes, tenantID, resType, resID string, msg protoreflect.Message) {
	if idx == nil || !msg.IsValid() || resID == "" {
		return
	}
	customDefs := CustomSearchParamsForType(resType)
	extractExtensionsFromMessage(idx, tenantID, resType, resID, msg, customDefs, 0)
	extractCustomSearchParamsFromMessage(idx, tenantID, resType, resID, msg, customDefs)
	extractContainedResourcesFromRoot(idx, tenantID, resType, resID, msg)
}

func extractExtensionsFromMessage(idx *SearchIndexes, tenantID, resType, resID string, msg protoreflect.Message, customDefs []CustomSearchParamDef, depth int) {
	if !msg.IsValid() || depth > 2 {
		return
	}
	msg.Range(func(fd protoreflect.FieldDescriptor, val protoreflect.Value) bool {
		if fd.Kind() != protoreflect.MessageKind {
			return true
		}
		name := string(fd.Name())
		if name == "extension" || name == "modifier_extension" {
			if fd.IsList() {
				list := val.List()
				for i := 0; i < list.Len(); i++ {
					processSingleExtension(idx, tenantID, resType, resID, list.Get(i).Message(), customDefs)
				}
			} else {
				processSingleExtension(idx, tenantID, resType, resID, val.Message(), customDefs)
			}
			return true
		}
		if name == "id" || name == "meta" || name == "text" || name == "contained" {
			return true
		}
		if fd.IsList() {
			list := val.List()
			for i := 0; i < list.Len(); i++ {
				extractExtensionsFromMessage(idx, tenantID, resType, resID, list.Get(i).Message(), customDefs, depth+1)
			}
		} else {
			extractExtensionsFromMessage(idx, tenantID, resType, resID, val.Message(), customDefs, depth+1)
		}
		return true
	})
}

func processSingleExtension(idx *SearchIndexes, tenantID, resType, resID string, extMsg protoreflect.Message, customDefs []CustomSearchParamDef) {
	if !extMsg.IsValid() {
		return
	}
	extURL := extractExtensionURL(extMsg)
	if extURL == "" {
		return
	}

	var matched []struct {
		code string
		typ  string
	}
	switch strings.ToLower(extURL) {
	case "http://hl7.org/fhir/us/core/structuredefinition/us-core-race":
		matched = append(matched, struct{ code, typ string }{"race", "token"})
	case "http://hl7.org/fhir/us/core/structuredefinition/us-core-ethnicity":
		matched = append(matched, struct{ code, typ string }{"ethnicity", "token"})
	case "http://hl7.org/fhir/us/core/structuredefinition/us-core-birthsex":
		matched = append(matched, struct{ code, typ string }{"birthsex", "token"})
	case "http://hl7.org/fhir/5.0/structuredefinition/extension-devicerequest.donotperform":
		matched = append(matched, struct{ code, typ string }{"do-not-perform", "token"})
	case "http://hl7.org.au/fhir/structuredefinition/indigenous-status":
		matched = append(matched, struct{ code, typ string }{"indigenous-status", "token"})
	case "http://hl7.org/fhir/structuredefinition/individual-genderidentity",
		"http://hl7.org/fhir/us/core/structuredefinition/us-core-genderidentity":
		matched = append(matched, struct{ code, typ string }{"gender-identity", "token"})
	}

	lowerURL := strings.ToLower(extURL)
	for _, def := range customDefs {
		if def.Code == "" || def.Expression == "" {
			continue
		}
		if strings.Contains(strings.ToLower(def.Expression), "'"+lowerURL+"'") ||
			strings.Contains(strings.ToLower(def.Expression), `"`+lowerURL+`"`) {
			already := false
			for _, m := range matched {
				if m.code == def.Code {
					already = true
					break
				}
			}
			if !already {
				matched = append(matched, struct{ code, typ string }{def.Code, def.Type})
			}
		}
	}

	for _, m := range matched {
		extractExtensionValuesIntoIndex(idx, tenantID, resType, resID, extMsg, extURL, m.code, m.typ, 0)
	}
}

func extractExtensionURL(extMsg protoreflect.Message) string {
	if !extMsg.IsValid() {
		return ""
	}
	urlFD := extMsg.Descriptor().Fields().ByName("url")
	if urlFD == nil || !extMsg.Has(urlFD) {
		return ""
	}
	if urlFD.Kind() == protoreflect.StringKind {
		return strings.TrimSpace(extMsg.Get(urlFD).String())
	}
	if urlFD.Kind() == protoreflect.MessageKind {
		return strings.TrimSpace(extractWrappedString(extMsg.Get(urlFD).Message()))
	}
	return ""
}

func extractExtensionValuesIntoIndex(idx *SearchIndexes, tenantID, resType, resID string, extMsg protoreflect.Message, rootExtURL, spName, paramType string, depth int) {
	if !extMsg.IsValid() || depth > 3 {
		return
	}
	subURL := extractExtensionURL(extMsg)
	if valFD := extMsg.Descriptor().Fields().ByName("value"); valFD != nil && extMsg.Has(valFD) && valFD.Kind() == protoreflect.MessageKind {
		valX := extMsg.Get(valFD).Message()
		if valX.IsValid() {
			valX.Range(func(cfd protoreflect.FieldDescriptor, cval protoreflect.Value) bool {
				if cfd.Kind() != protoreflect.MessageKind {
					return true
				}
				extractTypedValueIntoSpName(idx, tenantID, resType, resID, cval.Message(), string(cfd.Name()), rootExtURL, subURL, spName, paramType)
				return true
			})
		}
	}
	if extFD := extMsg.Descriptor().Fields().ByName("extension"); extFD != nil && extMsg.Has(extFD) && extFD.IsList() {
		list := extMsg.Get(extFD).List()
		for i := 0; i < list.Len(); i++ {
			extractExtensionValuesIntoIndex(idx, tenantID, resType, resID, list.Get(i).Message(), rootExtURL, spName, paramType, depth+1)
		}
	}
}

func extractTypedValueIntoSpName(idx *SearchIndexes, tenantID, resType, resID string, vMsg protoreflect.Message, fieldName, rootExtURL, subURL, spName, paramType string) {
	if !vMsg.IsValid() || spName == "" {
		return
	}
	fullName := string(vMsg.Descriptor().FullName())
	switch fullName {
	case "google.fhir.r4.core.Coding":
		extractCodingToken(idx, tenantID, resType, resID, vMsg, []string{spName})
		if paramType == "string" {
			if dispFD := vMsg.Descriptor().Fields().ByName("display"); dispFD != nil && vMsg.Has(dispFD) {
				if disp := fhirutil.NormalizeString(extractWrappedString(vMsg.Get(dispFD).Message())); disp != "" {
					idx.Strings = append(idx.Strings, SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: disp})
				}
			}
			if codeFD := vMsg.Descriptor().Fields().ByName("code"); codeFD != nil && vMsg.Has(codeFD) {
				if code := fhirutil.NormalizeString(extractWrappedString(vMsg.Get(codeFD).Message())); code != "" {
					idx.Strings = append(idx.Strings, SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: code})
				}
			}
		}
	case "google.fhir.r4.core.CodeableConcept":
		extractCodeableConceptTokens(idx, tenantID, resType, resID, vMsg, []string{spName})
		if paramType == "string" {
			if txtFD := vMsg.Descriptor().Fields().ByName("text"); txtFD != nil && vMsg.Has(txtFD) {
				if txt := fhirutil.NormalizeString(extractWrappedString(vMsg.Get(txtFD).Message())); txt != "" {
					idx.Strings = append(idx.Strings, SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: txt})
				}
			}
		}
	case "google.fhir.r4.core.Identifier":
		sys, val := extractIdentifier(vMsg)
		if val != "" {
			idx.Tokens = append(idx.Tokens, SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpSystem: sys, SpValue: val})
			if paramType == "string" {
				idx.Strings = append(idx.Strings, SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: fhirutil.NormalizeString(val)})
			}
		}
	case "google.fhir.r4.core.Reference":
		extractReferenceIndex(idx, tenantID, resType, resID, vMsg, []string{spName})
	case "google.fhir.r4.core.Date", "google.fhir.r4.core.DateTime", "google.fhir.r4.core.Instant":
		if t, ok := extractTemporalTime(vMsg); ok {
			idx.Dates = append(idx.Dates, SpidxDate{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpLow: t, SpHigh: t})
		}
	case "google.fhir.r4.core.Period":
		if startT, endT, ok := extractPeriodTimes(vMsg); ok {
			idx.Dates = append(idx.Dates, SpidxDate{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpLow: startT, SpHigh: endT})
		}
	case "google.fhir.r4.core.Quantity", "google.fhir.r4.core.SimpleQuantity", "google.fhir.r4.core.Age", "google.fhir.r4.core.Duration", "google.fhir.r4.core.Distance", "google.fhir.r4.core.Count", "google.fhir.r4.core.Money":
		extractQuantityIntoNamedSp(idx, tenantID, resType, resID, vMsg, spName)
	case "google.fhir.r4.core.Decimal":
		valStr := strings.TrimSpace(extractWrappedString(vMsg))
		if numVal, err := strconv.ParseFloat(valStr, 64); err == nil {
			idx.Quantities = append(idx.Quantities, SpidxQuantity{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: numVal})
			idx.Tokens = append(idx.Tokens, SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: valStr})
		}
	case "google.fhir.r4.core.Integer", "google.fhir.r4.core.PositiveInt", "google.fhir.r4.core.UnsignedInt":
		if valFD := vMsg.Descriptor().Fields().ByName("value"); valFD != nil && vMsg.Has(valFD) {
			var n int64
			switch valFD.Kind() {
			case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Int64Kind:
				n = vMsg.Get(valFD).Int()
			case protoreflect.Uint32Kind, protoreflect.Uint64Kind:
				n = int64(vMsg.Get(valFD).Uint())
			}
			s := strconv.FormatInt(n, 10)
			idx.Tokens = append(idx.Tokens, SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: s})
			idx.Quantities = append(idx.Quantities, SpidxQuantity{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: float64(n)})
		}
	case "google.fhir.r4.core.Boolean":
		if valFD := vMsg.Descriptor().Fields().ByName("value"); valFD != nil && vMsg.Has(valFD) && valFD.Kind() == protoreflect.BoolKind {
			bVal := "false"
			if vMsg.Get(valFD).Bool() {
				bVal = "true"
			}
			idx.Tokens = append(idx.Tokens, SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: bVal})
		}
	case "google.fhir.r4.core.Uri", "google.fhir.r4.core.Url", "google.fhir.r4.core.Canonical", "google.fhir.r4.core.Oid", "google.fhir.r4.core.Uuid":
		u := strings.TrimSpace(extractWrappedString(vMsg))
		if u != "" {
			idx.URIs = append(idx.URIs, SpidxURI{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: u})
			idx.Tokens = append(idx.Tokens, SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: u})
			if paramType == "string" {
				idx.Strings = append(idx.Strings, SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: fhirutil.NormalizeString(u)})
			}
		}
	case "google.fhir.r4.core.String", "google.fhir.r4.core.Code", "google.fhir.r4.core.Markdown", "google.fhir.r4.core.Id":
		s := strings.TrimSpace(extractWrappedString(vMsg))
		if s == "" {
			return
		}
		norm := fhirutil.NormalizeString(s)
		switch paramType {
		case "string":
			if norm != "" {
				idx.Strings = append(idx.Strings, SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: norm})
			}
		case "uri":
			idx.URIs = append(idx.URIs, SpidxURI{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: s})
			idx.Tokens = append(idx.Tokens, SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: s})
		default: // "token"
			if subURL == "text" {
				if norm != "" {
					idx.Strings = append(idx.Strings, SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName + ":text", SpValue: norm})
				}
				return
			}
			idx.Tokens = append(idx.Tokens, SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpSystem: "", SpValue: s})
			if rootExtURL != "" {
				idx.Tokens = append(idx.Tokens, SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpSystem: rootExtURL, SpValue: s})
			}
			if norm != "" {
				idx.Strings = append(idx.Strings,
					SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: norm},
					SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName + ":text", SpValue: norm},
				)
			}
		}
	default:
		if enumStr, ok := extractEnumWrapper(vMsg); ok {
			idx.Tokens = append(idx.Tokens, SpidxToken{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: enumStr})
			if paramType == "string" {
				idx.Strings = append(idx.Strings, SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: fhirutil.NormalizeString(enumStr)})
			}
		}
	}
}

func extractQuantityIntoNamedSp(idx *SearchIndexes, tenantID, resType, resID string, qMsg protoreflect.Message, spName string) {
	if idx == nil || !qMsg.IsValid() || spName == "" {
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
