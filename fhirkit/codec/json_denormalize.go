package codec

import (
	"encoding/json"
	"strconv"
	"strings"

	annotationspb "github.com/google/fhir/go/proto/google/fhir/proto/annotations_go_proto"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
)

func denormalizeMessageMapWithOpts(md protoreflect.MessageDescriptor, m map[string]any, preserveDecimals bool) {
	if md == nil || m == nil {
		return
	}

	if string(md.FullName()) == "google.fhir.r4.core.Reference" {
		denormalizeReferenceMap(md, m)
	}

	fields := md.Fields()
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	for _, key := range keys {
		val, exists := m[key]
		if !exists || key == "resourceType" || val == nil {
			continue
		}

		fd := findFieldDescriptor(fields, key)
		if fd == nil || fd.Kind() != protoreflect.MessageKind {
			continue
		}

		msgDesc := fd.Message()
		// Check if this field is a FHIR choice[x] wrapper message (has oneof "choice")
		if msgDesc.Oneofs().ByName("choice") != nil {
			if choiceMap, ok := val.(map[string]any); ok {
				for subKey, subVal := range choiceMap {
					subFD := findFieldDescriptor(msgDesc.Fields(), subKey)
					if subFD != nil && subFD.Kind() == protoreflect.MessageKind && subFD.ContainingOneof() != nil && subFD.ContainingOneof().Name() == "choice" {
						suffixName := subFD.JSONName()
						if suffixName == "stringValue" {
							suffixName = "string"
						}
						flatKey := fd.JSONName() + strings.ToUpper(suffixName[:1]) + suffixName[1:]
						delete(m, key)
						if isPrimitiveWrapperDescriptor(subFD.Message()) {
							primVal, extOut, hasPrim := denormalizePrimitiveWrapperWithOpts(subFD.Message(), subVal, preserveDecimals)
							if hasPrim {
								m[flatKey] = primVal
							}
							if len(extOut) > 0 {
								m["_"+flatKey] = extOut
							}
						} else {
							m[flatKey] = denormalizeSingleValueWithOpts(subFD.Message(), subVal, preserveDecimals)
						}
						break
					}
				}
				continue
			}
		}

		if fd.IsList() {
			arr, ok := val.([]any)
			if !ok {
				continue
			}
			if isPrimitiveWrapperDescriptor(msgDesc) {
				var extArr []any
				hasAnyExt := false
				for i, elem := range arr {
					primVal, extOut, hasPrim := denormalizePrimitiveWrapperWithOpts(msgDesc, elem, preserveDecimals)
					if hasPrim {
						arr[i] = primVal
					} else {
						arr[i] = nil
					}
					if len(extOut) > 0 {
						hasAnyExt = true
						extArr = append(extArr, extOut)
					} else {
						extArr = append(extArr, nil)
					}
				}
				m[key] = arr
				if hasAnyExt {
					m["_"+key] = extArr
				}
				continue
			}
			for i, elem := range arr {
				arr[i] = denormalizeSingleValueWithOpts(msgDesc, elem, preserveDecimals)
			}
			m[key] = arr
		} else {
			outKey := key
			if string(fd.Name()) == "class_value" {
				outKey = "class"
			}
			if isPrimitiveWrapperDescriptor(msgDesc) {
				primVal, extOut, hasPrim := denormalizePrimitiveWrapperWithOpts(msgDesc, val, preserveDecimals)
				delete(m, key)
				if hasPrim {
					m[outKey] = primVal
				}
				if len(extOut) > 0 {
					m["_"+outKey] = extOut
				}
				continue
			}
			denormVal := denormalizeSingleValueWithOpts(msgDesc, val, preserveDecimals)
			delete(m, key)
			m[outKey] = denormVal
		}
	}
}

var untypedChoiceContainers = map[string]bool{
	"onset":         true,
	"abatement":     true,
	"effective":     true,
	"value":         true,
	"deceased":      true,
	"multipleBirth": true,
	"medication":    true,
	"reported":      true,
	"performed":     true,
	"occurrence":    true,
	"asNeeded":      true,
	"dose":          true,
	"rate":          true,
	"statusReason":  true,
}

func denormalizeUntypedMap(m map[string]any) {
	if m == nil {
		return
	}
	if typeURL, ok := m["@type"].(string); ok && typeURL != "" {
		delete(m, "@type")
		if dotIdx := strings.LastIndexByte(typeURL, '.'); dotIdx != -1 && dotIdx+1 < len(typeURL) {
			m["resourceType"] = typeURL[dotIdx+1:]
		}
	}
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	for _, k := range keys {
		val, exists := m[k]
		if !exists || val == nil {
			continue
		}
		if untypedChoiceContainers[k] {
			if choiceMap, ok := val.(map[string]any); ok && choiceMap["value"] == nil && choiceMap["valueUs"] == nil {
				flattened := false
				for subKey, subVal := range choiceMap {
					if subKey == "id" || subKey == "extension" || len(subKey) == 0 {
						continue
					}
					suffixName := subKey
					if suffixName == "stringValue" {
						suffixName = "string"
					}
					flatKey := k + strings.ToUpper(suffixName[:1]) + suffixName[1:]
					delete(m, k)
					m[flatKey] = denormalizeUntypedValue(subVal)
					flattened = true
					break
				}
				if flattened {
					continue
				}
			}
		}
		outKey := k
		if k == "classValue" || k == "class_value" {
			outKey = "class"
		}
		denorm := denormalizeUntypedValue(val)
		if outKey != k {
			delete(m, k)
		}
		m[outKey] = denorm
	}
}

func denormalizeUntypedValue(val any) any {
	switch v := val.(type) {
	case map[string]any:
		if formatted := formatProtoTemporalToISO(v); formatted != "" {
			return formatted
		}
		if rawVal, hasVal := v["value"]; hasVal && len(v) == 1 {
			return rawVal
		}
		denormalizeUntypedMap(v)
		return v
	case []any:
		for i, elem := range v {
			v[i] = denormalizeUntypedValue(elem)
		}
		return v
	default:
		return val
	}
}

func denormalizeSingleValueWithOpts(msgDesc protoreflect.MessageDescriptor, val any, preserveDecimals bool) any {
	if val == nil || msgDesc == nil {
		return val
	}
	vMap, ok := val.(map[string]any)
	if !ok {
		return val
	}

	fullName := string(msgDesc.FullName())
	if fullName == "google.fhir.r4.core.ContainedResource" {
		for subKey, subVal := range vMap {
			subFD := findFieldDescriptor(msgDesc.Fields(), subKey)
			if subFD != nil && subFD.Kind() == protoreflect.MessageKind {
				if subMap, ok := subVal.(map[string]any); ok {
					denormalizeMessageMapWithOpts(subFD.Message(), subMap, preserveDecimals)
					subMap["resourceType"] = string(subFD.Message().Name())
					return subMap
				}
			}
		}
	}
	if fullName == "google.protobuf.Any" {
		if typeURL, ok := vMap["@type"].(string); ok && typeURL != "" {
			delete(vMap, "@type")
			var rt string
			if dotIdx := strings.LastIndexByte(typeURL, '.'); dotIdx != -1 && dotIdx+1 < len(typeURL) {
				rt = typeURL[dotIdx+1:]
			}
			if subMD := AllR4ResourceDescriptors()[rt]; subMD != nil {
				denormalizeMessageMapWithOpts(subMD, vMap, preserveDecimals)
			} else {
				denormalizeUntypedMap(vMap)
			}
			if rt != "" {
				vMap["resourceType"] = rt
			}
			return vMap
		}
	}
	if isTemporalMessage(fullName) {
		if formatted := formatProtoTemporalToISOWithType(fullName, vMap); formatted != "" {
			return formatted
		}
	}

	if fullName == "google.fhir.r4.core.Decimal" {
		if rawStr, ok := vMap["value"].(string); ok {
			if num, err := strconv.ParseFloat(rawStr, 64); err == nil {
				if preserveDecimals && len(vMap) == 1 {
					return json.Number(rawStr)
				}
				if len(vMap) == 1 {
					return num
				}
			}
		}
	}

	valFD := msgDesc.Fields().ByName("value")
	if valFD != nil && valFD.Kind() != protoreflect.MessageKind {
		if rawVal, hasVal := vMap["value"]; hasVal && len(vMap) == 1 {
			if valFD.Kind() == protoreflect.EnumKind {
				if s, ok := rawVal.(string); ok {
					if strings.HasSuffix(fullName, ".MethodCode") {
						return strings.ToUpper(s)
					}
					if strings.Contains(string(valFD.Enum().FullName()), "ResourceTypeCode") {
						comp := strings.ReplaceAll(s, "_", "")
						for _, rt := range AllR4ResourceTypes() {
							if strings.EqualFold(rt, comp) {
								return rt
							}
						}
					}
					if ev := valFD.Enum().Values().ByName(protoreflect.Name(s)); ev != nil {
						if evOpts := ev.Options(); evOpts != nil && proto.HasExtension(evOpts, annotationspb.E_FhirOriginalCode) {
							if orig, okOrig := proto.GetExtension(evOpts, annotationspb.E_FhirOriginalCode).(string); okOrig && orig != "" {
								return orig
							}
						}
					}
					return strings.ToLower(strings.ReplaceAll(s, "_", "-"))
				}
			}
			if fullName == "google.fhir.r4.core.Decimal" {
				if rawStr, ok := rawVal.(string); ok {
					if num, err := strconv.ParseFloat(rawStr, 64); err == nil {
						if preserveDecimals {
							return json.Number(rawStr)
						}
						return num
					}
				}
			}
			return rawVal
		}
		if len(vMap) == 0 {
			switch valFD.Kind() {
			case protoreflect.BoolKind:
				return false
			case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
				protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
				return float64(0)
			}
		}
	}

	denormalizeMessageMapWithOpts(msgDesc, vMap, preserveDecimals)
	return vMap
}

func denormalizeReferenceMap(md protoreflect.MessageDescriptor, m map[string]any) {
	if rawURI, ok := m["uri"].(map[string]any); ok {
		if s, ok := rawURI["value"].(string); ok && s != "" {
			delete(m, "uri")
			m["reference"] = s
			return
		}
	}
	if rawFrag, ok := m["fragment"].(map[string]any); ok {
		if s, ok := rawFrag["value"].(string); ok && s != "" {
			delete(m, "fragment")
			m["reference"] = "#" + strings.TrimPrefix(s, "#")
			return
		}
	}

	refOneof := md.Oneofs().ByName("reference")
	if refOneof == nil {
		return
	}
	fields := refOneof.Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		jsonName := fd.JSONName()
		if !strings.HasSuffix(jsonName, "Id") {
			continue
		}
		if subMap, ok := m[jsonName].(map[string]any); ok {
			if idStr, ok := subMap["value"].(string); ok && idStr != "" {
				typePrefix := strings.ToUpper(jsonName[:1]) + jsonName[1:len(jsonName)-2]
				delete(m, jsonName)
				m["reference"] = typePrefix + "/" + idStr
				return
			}
		}
	}
}
