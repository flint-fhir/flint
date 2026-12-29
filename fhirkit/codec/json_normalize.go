package codec

import (
	"encoding/json"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func normalizeMessageMap(md protoreflect.MessageDescriptor, m map[string]any) {
	if md == nil || m == nil {
		return
	}

	// Special handling for google.fhir.r4.core.Reference:
	// Convert standard FHIR {"reference": "Patient/123"} into google/fhir typed reference oneof
	// (e.g., {"patientId": {"value": "123"}}) so proto2type reference extractors work seamlessly.
	if string(md.FullName()) == "google.fhir.r4.core.Reference" {
		normalizeReferenceMap(md, m)
	}

	fields := md.Fields()
	// Snapshot keys to safely mutate map during iteration
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}

	for _, key := range keys {
		val, exists := m[key]
		if !exists || key == "resourceType" || val == nil {
			continue
		}
		if strings.HasPrefix(key, "_") {
			baseKey := key[1:]
			if baseKey == "" {
				continue
			}
			if baseVal, hasBase := m[baseKey]; hasBase && baseVal != nil {
				// Handled alongside m[baseKey] below.
				continue
			}
			// Standalone FHIR primitive extension ("_field" when "field" value is omitted, e.g. DataAbsentReason).
			if extMap, ok := val.(map[string]any); ok {
				if fd := findFieldDescriptor(fields, baseKey); fd != nil && fd.Kind() == protoreflect.MessageKind && !fd.IsList() {
					normalizeMessageMap(fd.Message(), extMap)
					if needsNoValueMarker(fd.Message()) {
						appendPrimitiveHasNoValueExt(extMap)
					}
					delete(m, key)
					delete(m, baseKey)
					m[fd.JSONName()] = extMap
				} else if fd == nil && normalizeChoiceField(fields, m, baseKey, extMap, true) {
					delete(m, key)
				}
			}
			continue
		}

		fd := findFieldDescriptor(fields, key)
		if fd == nil {
			// Check FHIR choice[x] fields (e.g., "valueQuantity" -> field "value" with message containing "quantity")
			if normalizeChoiceField(fields, m, key, val, false) {
				continue
			}
			continue
		}

		if fd.Kind() != protoreflect.MessageKind {
			continue
		}

		targetKey := fd.JSONName()
		msgDesc := fd.Message()
		if fd.IsList() {
			arr, ok := val.([]any)
			if !ok {
				continue
			}
			rawExtArr, _ := m["_"+key].([]any)
			for i, elem := range arr {
				var elemExt map[string]any
				if i < len(rawExtArr) {
					elemExt, _ = rawExtArr[i].(map[string]any)
				}
				if elemExt != nil {
					normalizeMessageMap(msgDesc, elemExt)
				}
				if elem == nil && elemExt != nil {
					if needsNoValueMarker(msgDesc) {
						appendPrimitiveHasNoValueExt(elemExt)
					}
					arr[i] = elemExt
				} else {
					arr[i] = normalizeSingleValue(msgDesc, elem, elemExt)
				}
			}
			delete(m, key)
			if rawExtArr != nil {
				delete(m, "_"+key)
			}
			m[targetKey] = arr
		} else {
			var extMap map[string]any
			if rawExt, ok := m["_"+key].(map[string]any); ok {
				extMap = rawExt
				normalizeMessageMap(msgDesc, extMap)
			}
			normalized := normalizeSingleValue(msgDesc, val, extMap)
			delete(m, key)
			if normalized != nil {
				m[targetKey] = normalized
			}
			if extMap != nil {
				delete(m, "_"+key)
			}
		}
	}
}

func normalizeSingleValue(msgDesc protoreflect.MessageDescriptor, val any, extMap map[string]any) any {
	if val == nil || msgDesc == nil {
		return val
	}

	fullName := string(msgDesc.FullName())

	// Handle Date / DateTime / Instant flat ISO strings or {"value": "1990-01-15"} wrappers
	if isTemporalMessage(fullName) {
		switch v := val.(type) {
		case string:
			if converted := parseTemporalToProtoMap(fullName, v, extMap); converted != nil {
				return converted
			}
		case map[string]any:
			if rawStr, ok := v["value"].(string); ok && v["valueUs"] == nil && v["value_us"] == nil {
				if converted := parseTemporalToProtoMap(fullName, rawStr, extMap); converted != nil {
					return converted
				}
			}
		}
	}

	valFD := msgDesc.Fields().ByName("value")

	switch v := val.(type) {
	case map[string]any:
		// Handle google.fhir.r4.core.ContainedResource (used in Bundle.entry.resource and Parameters.parameter.resource)
		if fullName == "google.fhir.r4.core.ContainedResource" {
			if rt, ok := v["resourceType"].(string); ok && rt != "" {
				if crFD := ContainedResourceFieldByType(rt); crFD != nil {
					delete(v, "resourceType")
					normalizeMessageMap(crFD.Message(), v)
					return map[string]any{
						crFD.JSONName(): v,
					}
				}
			}
		}
		// Handle DomainResource.contained (repeated google.protobuf.Any) from standard FHIR JSON
		if fullName == "google.protobuf.Any" {
			if rt, ok := v["resourceType"].(string); ok && rt != "" && v["@type"] == nil {
				if subMD := AllR4ResourceDescriptors()[rt]; subMD != nil {
					delete(v, "resourceType")
					normalizeMessageMap(subMD, v)
					v["@type"] = "type.googleapis.com/" + string(subMD.FullName())
					return v
				}
			}
		}
		// Already a map: if it wraps an enum in "value", normalize enum casing (e.g. "in-progress" -> "IN_PROGRESS", "CarePlan" -> "CARE_PLAN")
		if valFD != nil && valFD.Kind() == protoreflect.EnumKind {
			if s, ok := v["value"].(string); ok {
				if resolved, okEnum := resolveEnumValueString(valFD.Enum(), s); okEnum {
					v["value"] = resolved
				} else {
					delete(v, "value")
				}
			}
		}
		// If it wraps a Decimal where value is a string in google/fhir Decimal proto
		if fullName == "google.fhir.r4.core.Decimal" {
			switch num := v["value"].(type) {
			case json.Number:
				v["value"] = num.String()
			case float64:
				v["value"] = strconv.FormatFloat(num, 'f', -1, 64)
			}
		}
		mergeExtensions(v, extMap)
		normalizeMessageMap(msgDesc, v)
		return v

	case string:
		if valFD != nil {
			out := make(map[string]any)
			if valFD.Kind() == protoreflect.EnumKind {
				if resolved, okEnum := resolveEnumValueString(valFD.Enum(), v); okEnum {
					out["value"] = resolved
				}
			} else {
				out["value"] = v
			}
			mergeExtensions(out, extMap)
			if len(out) == 0 {
				return nil
			}
			return out
		}

	case bool:
		if valFD != nil {
			out := map[string]any{"value": v}
			mergeExtensions(out, extMap)
			return out
		}

	case json.Number:
		if valFD != nil {
			wrappedVal := any(v)
			if fullName == "google.fhir.r4.core.Decimal" || valFD.Kind() == protoreflect.StringKind {
				wrappedVal = v.String()
			}
			out := map[string]any{"value": wrappedVal}
			mergeExtensions(out, extMap)
			return out
		}

	case float64:
		if valFD != nil {
			wrappedVal := any(v)
			if fullName == "google.fhir.r4.core.Decimal" || valFD.Kind() == protoreflect.StringKind {
				wrappedVal = strconv.FormatFloat(v, 'f', -1, 64)
			}
			out := map[string]any{"value": wrappedVal}
			mergeExtensions(out, extMap)
			return out
		}
	}

	return val
}

func normalizeReferenceMap(md protoreflect.MessageDescriptor, m map[string]any) {
	rawRef, exists := m["reference"]
	if !exists {
		return
	}
	var refStr string
	switch v := rawRef.(type) {
	case string:
		refStr = v
	case map[string]any:
		refStr, _ = v["value"].(string)
	}
	if refStr == "" {
		return
	}

	// Split "ResourceType/id" (e.g. "Patient/pat-1")
	parts := strings.SplitN(refStr, "/", 2)
	if len(parts) == 2 && parts[0] != "" && parts[1] != "" {
		resType := parts[0]
		resID := parts[1]
		// Lowercase first letter + rest + "Id" (e.g. "Patient" -> "patientId", "Practitioner" -> "practitionerId")
		fieldJSONName := strings.ToLower(resType[:1]) + resType[1:] + "Id"
		if fd := findFieldDescriptor(md.Fields(), fieldJSONName); fd != nil {
			delete(m, "reference")
			m[fieldJSONName] = map[string]any{"value": resID}
			return
		}
	}

	// Fallback to uri field in Reference oneof
	delete(m, "reference")
	m["uri"] = map[string]any{"value": refStr}
}

const primitiveHasNoValueExtURL = "https://g.co/fhir/StructureDefinition/primitiveHasNoValue"

func needsNoValueMarker(md protoreflect.MessageDescriptor) bool {
	if !isPrimitiveWrapperDescriptor(md) {
		return false
	}
	valFD := md.Fields().ByName("value")
	if valFD == nil {
		return false
	}
	switch valFD.Kind() {
	case protoreflect.BoolKind,
		protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return true
	default:
		return false
	}
}

func appendPrimitiveHasNoValueExt(extMap map[string]any) {
	if extMap == nil {
		return
	}
	marker := map[string]any{
		"url": map[string]any{"value": primitiveHasNoValueExtURL},
		"value": map[string]any{
			"boolean": map[string]any{"value": true},
		},
	}
	if existing, ok := extMap["extension"].([]any); ok {
		extMap["extension"] = append(existing, marker)
	} else {
		extMap["extension"] = []any{marker}
	}
}

func normalizeChoiceField(fields protoreflect.FieldDescriptors, m map[string]any, key string, val any, standaloneExt bool) bool {
	// Look for a choice[x] container field whose name is a prefix of key (e.g., "valueQuantity" -> "value", "effectiveDateTime" -> "effective", "onsetDateTime" -> "onset", "deceasedBoolean" -> "deceased")
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if fd.Kind() != protoreflect.MessageKind {
			continue
		}
		prefix := fd.JSONName()
		if !strings.HasPrefix(key, prefix) || len(key) <= len(prefix) {
			continue
		}
		suffix := key[len(prefix):]
		// Suffix must start with an uppercase letter in camelCase (e.g. "Quantity", "DateTime", "Boolean")
		if suffix[0] < 'A' || suffix[0] > 'Z' {
			continue
		}
		choiceFieldJSON := strings.ToLower(suffix[:1]) + suffix[1:]
		choiceMsgDesc := fd.Message()
		if choiceMsgDesc.Oneofs().ByName("choice") == nil {
			continue
		}
		subFD := findFieldDescriptor(choiceMsgDesc.Fields(), choiceFieldJSON)
		if subFD == nil && choiceFieldJSON == "string" {
			// Also try "stringValue" for "String" choice in google/fhir
			subFD = findFieldDescriptor(choiceMsgDesc.Fields(), "stringValue")
		}
		if subFD == nil || subFD.Kind() != protoreflect.MessageKind {
			continue
		}

		var extMap map[string]any
		if !standaloneExt {
			if rawExt, ok := m["_"+key].(map[string]any); ok {
				extMap = rawExt
				normalizeMessageMap(subFD.Message(), extMap)
				delete(m, "_"+key)
			}
		}
		normalizedSub := normalizeSingleValue(subFD.Message(), val, extMap)
		if standaloneExt && needsNoValueMarker(subFD.Message()) {
			if normMap, ok := normalizedSub.(map[string]any); ok {
				appendPrimitiveHasNoValueExt(normMap)
			}
		}
		delete(m, key)
		m[prefix] = map[string]any{
			subFD.JSONName(): normalizedSub,
		}
		return true
	}
	return false
}
