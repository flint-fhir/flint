package codec

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	annotationspb "github.com/google/fhir/go/proto/google/fhir/proto/annotations_go_proto"
)

// NormalizeFHIRJSONToProtoJSON normalizes incoming FHIR JSON (supporting both standard
// flat HL7 FHIR R4 JSON and google/fhir wrapped protojson) into the structure expected
// by protojson.Unmarshal for a given google/fhir R4 MessageDescriptor.
func NormalizeFHIRJSONToProtoJSON(md protoreflect.MessageDescriptor, rawJSON []byte) ([]byte, error) {
	dec := json.NewDecoder(bytes.NewReader(rawJSON))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, err
	}
	normalizeMessageMap(md, root)
	return json.Marshal(root)
}

// ProtoBytesToFHIRMap decodes google/fhir binary wire protobuf bytes directly into an
// in-memory flat HL7 FHIR R4 map[string]any using protoreflect without any intermediate
// JSON / protojson text serialization or json.Unmarshal round-trip.
func ProtoBytesToFHIRMap(md protoreflect.MessageDescriptor, resType string, inputBytes []byte, version int, lastUpdated time.Time) (map[string]any, error) {
	return protoBytesToFHIRMapInternal(md, resType, inputBytes, version, lastUpdated, false)
}

func protoBytesToFHIRMapInternal(md protoreflect.MessageDescriptor, resType string, inputBytes []byte, version int, lastUpdated time.Time, preserveDecimals bool) (map[string]any, error) {
	var m map[string]any
	trimmed := bytes.TrimSpace(inputBytes)
	if (len(trimmed) == 0 || trimmed[0] != '{') && md != nil {
		msg := dynamicpb.NewMessage(md)
		if err := proto.Unmarshal(inputBytes, msg); err != nil {
			return nil, fmt.Errorf("unmarshal %s proto: %w", resType, err)
		}
		m = protoReflectToMap(msg.ProtoReflect())
	} else {
		if preserveDecimals {
			dec := json.NewDecoder(bytes.NewReader(inputBytes))
			dec.UseNumber()
			if err := dec.Decode(&m); err != nil {
				return nil, err
			}
		} else if err := json.Unmarshal(inputBytes, &m); err != nil {
			return nil, err
		}
	}

	if md != nil {
		denormalizeMessageMapWithOpts(md, m, preserveDecimals)
	} else {
		denormalizeUntypedMap(m)
	}
	if resType != "" {
		m["resourceType"] = resType
	}
	if version > 0 || !lastUpdated.IsZero() {
		metaMap, ok := m["meta"].(map[string]any)
		if !ok || metaMap == nil {
			metaMap = make(map[string]any)
		}
		if version > 0 {
			metaMap["versionId"] = strconv.Itoa(version)
		}
		if !lastUpdated.IsZero() {
			metaMap["lastUpdated"] = lastUpdated.UTC().Format(time.RFC3339)
		}
		m["meta"] = metaMap
	}
	return m, nil
}

func protoReflectToMap(pm protoreflect.Message) map[string]any {
	if pm == nil {
		return nil
	}
	md := pm.Descriptor()
	if string(md.FullName()) == "google.protobuf.Any" {
		typeURLFD := md.Fields().ByName("type_url")
		valueFD := md.Fields().ByName("value")
		if typeURLFD != nil && valueFD != nil {
			typeURL := pm.Get(typeURLFD).String()
			rawBytes := pm.Get(valueFD).Bytes()
			var rt string
			if dotIdx := strings.LastIndexByte(typeURL, '.'); dotIdx != -1 && dotIdx+1 < len(typeURL) {
				rt = typeURL[dotIdx+1:]
			}
			if subMD := AllR4ResourceDescriptors()[rt]; subMD != nil {
				subMsg := dynamicpb.NewMessage(subMD)
				if err := proto.Unmarshal(rawBytes, subMsg); err == nil {
					subMap := protoReflectToMap(subMsg.ProtoReflect())
					subMap["@type"] = typeURL
					return subMap
				}
			}
		}
	}

	out := make(map[string]any)
	pm.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		key := fd.JSONName()
		if fd.IsList() {
			l := v.List()
			arr := make([]any, l.Len())
			for i := 0; i < l.Len(); i++ {
				arr[i] = protoReflectValueToAny(fd, l.Get(i))
			}
			out[key] = arr
			return true
		}
		out[key] = protoReflectValueToAny(fd, v)
		return true
	})
	return out
}

func protoReflectValueToAny(fd protoreflect.FieldDescriptor, v protoreflect.Value) any {
	switch fd.Kind() {
	case protoreflect.BoolKind:
		return v.Bool()
	case protoreflect.EnumKind:
		if ev := fd.Enum().Values().ByNumber(v.Enum()); ev != nil {
			return string(ev.Name())
		}
		return strconv.Itoa(int(v.Enum()))
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		return float64(v.Int())
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return strconv.FormatInt(v.Int(), 10)
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return float64(v.Uint())
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		return strconv.FormatUint(v.Uint(), 10)
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		return v.Float()
	case protoreflect.StringKind:
		return v.String()
	case protoreflect.BytesKind:
		return base64.StdEncoding.EncodeToString(v.Bytes())
	case protoreflect.MessageKind, protoreflect.GroupKind:
		return protoReflectToMap(v.Message())
	default:
		return v.Interface()
	}
}

// DenormalizeProtoJSONToFHIRJSON converts google/fhir binary proto bytes or protojson output
// into standard flat HL7 FHIR R4 JSON (unwrapping primitive wrappers, formatting temporal
// fields as ISO-8601 strings, converting typed Reference fields to {"reference": "Type/id"},
// flattening choice[x] containers like valueQuantity/effectiveDateTime, and injecting
// resourceType and server meta.versionId / meta.lastUpdated).
func DenormalizeProtoJSONToFHIRJSON(md protoreflect.MessageDescriptor, resType string, inputBytes []byte, version int, lastUpdated time.Time) ([]byte, error) {
	m, err := protoBytesToFHIRMapInternal(md, resType, inputBytes, version, lastUpdated, true)
	if err != nil {
		return inputBytes, err
	}
	return json.Marshal(m)
}

// InjectResourceType ensures a protojson-marshaled FHIR resource includes "resourceType".
func InjectResourceType(resType string, protoJSONBytes []byte) ([]byte, error) {
	return DenormalizeProtoJSONToFHIRJSON(nil, resType, protoJSONBytes, 0, time.Time{})
}

// RewriteURNReferences recursively replaces intra-bundle urn:uuid:... reference strings
// in a raw FHIR JSON resource using the provided urnToTarget map (e.g., "urn:uuid:..." -> "Patient/123").
func RewriteURNReferences(rawJSON []byte, urnToTarget map[string]string) ([]byte, error) {
	if len(urnToTarget) == 0 || len(rawJSON) == 0 {
		return rawJSON, nil
	}
	var root any
	if err := json.Unmarshal(rawJSON, &root); err != nil {
		return rawJSON, err
	}
	if rewriteURNNode(root, urnToTarget, "") {
		return json.Marshal(root)
	}
	return rawJSON, nil
}

func rewriteURNNode(node any, urnToTarget map[string]string, parentKey string) bool {
	changed := false
	switch v := node.(type) {
	case map[string]any:
		for k, child := range v {
			if s, ok := child.(string); ok {
				if resolved, exists := urnToTarget[s]; exists {
					if k == "id" || (k == "value" && parentKey == "id") {
						if slashIdx := strings.LastIndex(resolved, "/"); slashIdx != -1 {
							resolved = resolved[slashIdx+1:]
						}
					}
					v[k] = resolved
					changed = true
				}
			} else if rewriteURNNode(child, urnToTarget, k) {
				changed = true
			}
		}
	case []any:
		for _, elem := range v {
			if rewriteURNNode(elem, urnToTarget, parentKey) {
				changed = true
			}
		}
	}
	return changed
}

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
					delete(m, key)
					delete(m, baseKey)
					m[fd.JSONName()] = extMap
				} else if fd == nil && normalizeChoiceField(fields, m, baseKey, extMap) {
					delete(m, key)
				}
			}
			continue
		}

		fd := findFieldDescriptor(fields, key)
		if fd == nil {
			// Check FHIR choice[x] fields (e.g., "valueQuantity" -> field "value" with message containing "quantity")
			if normalizeChoiceField(fields, m, key, val) {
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

func normalizeChoiceField(fields protoreflect.FieldDescriptors, m map[string]any, key string, val any) bool {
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

		normalizedSub := normalizeSingleValue(subFD.Message(), val, nil)
		delete(m, key)
		m[prefix] = map[string]any{
			subFD.JSONName(): normalizedSub,
		}
		return true
	}
	return false
}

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
						denormSub := denormalizeSingleValueWithOpts(subFD.Message(), subVal, preserveDecimals)
						suffixName := subFD.JSONName()
						if suffixName == "stringValue" {
							suffixName = "string"
						}
						flatKey := fd.JSONName() + strings.ToUpper(suffixName[:1]) + suffixName[1:]
						delete(m, key)
						m[flatKey] = denormSub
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
		if len(vMap) == 0 && valFD.Kind() == protoreflect.BoolKind {
			return false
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

func formatProtoTemporalToISO(vMap map[string]any) string {
	_, hasTZ := vMap["timezone"]
	if !hasTZ {
		if rawStr, ok := vMap["valueUs"].(string); ok {
			if us, err := strconv.ParseInt(rawStr, 10, 64); err == nil && us >= 0 && us < 86_400_000_000 {
				return formatProtoTemporalToISOWithType("google.fhir.r4.core.Time", vMap)
			}
		}
	}
	return formatProtoTemporalToISOWithType("", vMap)
}

func formatProtoTemporalToISOWithType(fullName string, vMap map[string]any) string {
	precision, _ := vMap["precision"].(string)
	var us int64
	switch raw := vMap["valueUs"].(type) {
	case string:
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			return ""
		}
		us = parsed
	case float64:
		us = int64(raw)
	default:
		// Proto3 omits value_us == 0 (Unix epoch 1970-01-01T00:00:00Z) on the wire;
		// preserve it when precision is explicitly set.
		if precision == "" {
			return ""
		}
	}

	t := time.UnixMicro(us).UTC()
	if fullName == "google.fhir.r4.core.Time" {
		switch precision {
		case "MILLISECOND":
			return t.Format("15:04:05.000")
		case "MICROSECOND":
			return t.Format("15:04:05.000000")
		default:
			return t.Format("15:04:05")
		}
	}
	switch precision {
	case "YEAR":
		return t.Format("2006")
	case "MONTH":
		return t.Format("2006-01")
	case "DAY":
		return t.Format("2006-01-02")
	case "SECOND":
		return t.Format("2006-01-02T15:04:05Z")
	case "MILLISECOND", "MICROSECOND":
		return t.Format(time.RFC3339Nano)
	default:
		if t.Hour() == 0 && t.Minute() == 0 && t.Second() == 0 && t.Nanosecond() == 0 {
			return t.Format("2006-01-02")
		}
		return t.Format(time.RFC3339)
	}
}

func findFieldDescriptor(fields protoreflect.FieldDescriptors, jsonKey string) protoreflect.FieldDescriptor {
	if fd := fields.ByJSONName(jsonKey); fd != nil {
		return fd
	}
	if fd := fields.ByName(protoreflect.Name(jsonKey)); fd != nil {
		return fd
	}
	// Support google/fhir suffixed field names such as classValue <-> class_value ("class")
	if strings.HasSuffix(jsonKey, "Value") {
		base := jsonKey[:len(jsonKey)-5]
		if fd := fields.ByJSONName(base); fd != nil {
			return fd
		}
		if fd := fields.ByName(protoreflect.Name(base + "_value")); fd != nil {
			return fd
		}
	}
	if fd := fields.ByJSONName(jsonKey + "Value"); fd != nil {
		return fd
	}
	if fd := fields.ByName(protoreflect.Name(jsonKey + "_value")); fd != nil {
		return fd
	}
	return nil
}

func isPrimitiveWrapperDescriptor(md protoreflect.MessageDescriptor) bool {
	if md == nil {
		return false
	}
	fullName := string(md.FullName())
	if !strings.HasPrefix(fullName, "google.fhir.r4.core.") {
		return false
	}
	if isTemporalMessage(fullName) {
		return true
	}
	valFD := md.Fields().ByName("value")
	if valFD == nil || valFD.Kind() == protoreflect.MessageKind {
		return false
	}
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		switch string(fields.Get(i).Name()) {
		case "value", "id", "extension":
		default:
			return false
		}
	}
	return true
}

func denormalizePrimitiveWrapperWithOpts(msgDesc protoreflect.MessageDescriptor, val any, preserveDecimals bool) (any, map[string]any, bool) {
	vMap, ok := val.(map[string]any)
	if !ok {
		return val, nil, val != nil
	}

	var extOut map[string]any
	if rawID, hasID := vMap["id"]; hasID && rawID != nil {
		extOut = make(map[string]any)
		if idFD := msgDesc.Fields().ByName("id"); idFD != nil && idFD.Kind() == protoreflect.MessageKind {
			extOut["id"] = denormalizeSingleValueWithOpts(idFD.Message(), rawID, preserveDecimals)
		} else {
			extOut["id"] = rawID
		}
	}
	if rawExt, hasExt := vMap["extension"].([]any); hasExt && len(rawExt) > 0 {
		if extOut == nil {
			extOut = make(map[string]any)
		}
		extFD := msgDesc.Fields().ByName("extension")
		denormExts := make([]any, len(rawExt))
		for i, item := range rawExt {
			if extFD != nil && extFD.Kind() == protoreflect.MessageKind {
				denormExts[i] = denormalizeSingleValueWithOpts(extFD.Message(), item, preserveDecimals)
			} else {
				denormExts[i] = item
			}
		}
		extOut["extension"] = denormExts
	}

	stripped := make(map[string]any, len(vMap))
	for k, v := range vMap {
		if k == "id" || k == "extension" {
			continue
		}
		stripped[k] = v
	}

	fullName := string(msgDesc.FullName())
	if isTemporalMessage(fullName) {
		if formatted := formatProtoTemporalToISOWithType(fullName, stripped); formatted != "" {
			return formatted, extOut, true
		}
		return nil, extOut, false
	}

	valFD := msgDesc.Fields().ByName("value")
	if valFD != nil && valFD.Kind() != protoreflect.MessageKind {
		if _, hasVal := stripped["value"]; hasVal {
			return denormalizeSingleValueWithOpts(msgDesc, stripped, preserveDecimals), extOut, true
		}
		if len(stripped) == 0 && len(extOut) == 0 && valFD.Kind() == protoreflect.BoolKind {
			return false, nil, true
		}
		return nil, extOut, false
	}

	return denormalizeSingleValueWithOpts(msgDesc, stripped, preserveDecimals), extOut, len(stripped) > 0
}

func resolveEnumValueString(ed protoreflect.EnumDescriptor, s string) (string, bool) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return "", false
	}
	cand := strings.ToUpper(strings.ReplaceAll(trimmed, "-", "_"))
	if ed == nil {
		return cand, true
	}
	vals := ed.Values()
	if vals.ByName(protoreflect.Name(cand)) != nil {
		return cand, true
	}
	compactTarget := strings.ReplaceAll(strings.ReplaceAll(trimmed, "-", ""), "_", "")
	for i := 0; i < vals.Len(); i++ {
		ev := vals.Get(i)
		evName := string(ev.Name())
		if evOpts := ev.Options(); evOpts != nil && proto.HasExtension(evOpts, annotationspb.E_FhirOriginalCode) {
			if orig, okOrig := proto.GetExtension(evOpts, annotationspb.E_FhirOriginalCode).(string); okOrig && strings.EqualFold(orig, trimmed) {
				return evName, true
			}
		}
		if strings.EqualFold(strings.ReplaceAll(evName, "_", ""), compactTarget) {
			return evName, true
		}
	}
	return "", false
}

func isTemporalMessage(fullName string) bool {
	switch fullName {
	case "google.fhir.r4.core.Date", "google.fhir.r4.core.DateTime", "google.fhir.r4.core.Instant", "google.fhir.r4.core.Time":
		return true
	default:
		return false
	}
}

func parseTemporalToProtoMap(fullName, s string, extMap map[string]any) map[string]any {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}

	if fullName == "google.fhir.r4.core.Time" {
		t, err := time.Parse("15:04:05.999999999", s)
		if err != nil {
			t, err = time.Parse("15:04:05", s)
		}
		if err != nil {
			return nil
		}
		precision := "SECOND"
		if dotIdx := strings.IndexByte(s, '.'); dotIdx != -1 {
			fracLen := len(s) - dotIdx - 1
			if fracLen > 3 {
				precision = "MICROSECOND"
			} else {
				precision = "MILLISECOND"
			}
		}
		us := int64(t.Hour())*3_600_000_000 + int64(t.Minute())*60_000_000 + int64(t.Second())*1_000_000 + int64(t.Nanosecond())/1000
		out := map[string]any{
			"valueUs":   strconv.FormatInt(us, 10),
			"precision": precision,
		}
		mergeExtensions(out, extMap)
		return out
	}

	var t time.Time
	var precision string
	var err error

	switch {
	case len(s) == 4:
		t, err = time.Parse("2006", s)
		precision = "YEAR"
	case len(s) == 7:
		t, err = time.Parse("2006-01", s)
		precision = "MONTH"
	case len(s) == 10:
		t, err = time.Parse("2006-01-02", s)
		precision = "DAY"
	default:
		t, err = time.Parse(time.RFC3339Nano, s)
		if err != nil {
			t, err = time.Parse("2006-01-02T15:04:05", s)
		}
		precision = "SECOND"
		if strings.Contains(s, ".") {
			precision = "MILLISECOND"
			if fullName == "google.fhir.r4.core.Instant" {
				precision = "MICROSECOND"
			}
		}
	}
	if err != nil {
		return nil
	}

	out := map[string]any{
		"valueUs":   strconv.FormatInt(t.UTC().UnixMicro(), 10),
		"precision": precision,
		"timezone":  "UTC",
	}
	mergeExtensions(out, extMap)
	return out
}

func mergeExtensions(target map[string]any, extMap map[string]any) {
	for k, v := range extMap {
		if _, exists := target[k]; !exists {
			target[k] = v
		}
	}
}
