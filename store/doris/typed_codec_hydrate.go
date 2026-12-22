package doris

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/pkg/fhirutil"
)

// ============================================================================
// Protoreflect Lossless Reconstructor (Doris Rows -> google.fhir Proto3)
// ============================================================================

func applyElementRowsToMessage(pm protoreflect.Message, elems []dorisschema.FhirResourceElementRowDoris) {
	// Identify any google.protobuf.Any prefixes (e.g. "contained[0]", "parameter[2].resource",
	// "entry[0].resource.composition.contained[0]") by finding all "*.@type" markers.
	anyTypeURLs := make(map[string]string)
	for _, el := range elems {
		if strings.HasSuffix(el.FieldPath, ".@type") && el.ValString != nil {
			prefix := strings.TrimSuffix(el.FieldPath, ".@type")
			anyTypeURLs[prefix] = *el.ValString
		}
	}

	normal := make([]dorisschema.FhirResourceElementRowDoris, 0, len(elems))
	anyRawB64 := make(map[string]string)
	anyFields := make(map[string][]dorisschema.FhirResourceElementRowDoris)

	// Sort prefixes longest-first so nested Any matches its immediate parent Any first.
	anyPrefixes := make([]string, 0, len(anyTypeURLs))
	for p := range anyTypeURLs {
		anyPrefixes = append(anyPrefixes, p)
	}
	sort.Slice(anyPrefixes, func(i, j int) bool {
		if len(anyPrefixes[i]) != len(anyPrefixes[j]) {
			return len(anyPrefixes[i]) > len(anyPrefixes[j])
		}
		return anyPrefixes[i] < anyPrefixes[j]
	})

	for _, el := range elems {
		matchedPrefix := ""
		for _, p := range anyPrefixes {
			if el.FieldPath == p+".@type" || el.FieldPath == p+".@bytes" || strings.HasPrefix(el.FieldPath, p+".") {
				matchedPrefix = p
				break
			}
		}
		if matchedPrefix != "" {
			rest := strings.TrimPrefix(el.FieldPath, matchedPrefix+".")
			switch rest {
			case "@type":
			case "@bytes":
				if el.ValString != nil {
					anyRawB64[matchedPrefix] = *el.ValString
				}
			default:
				sub := el
				sub.FieldPath = rest
				anyFields[matchedPrefix] = append(anyFields[matchedPrefix], sub)
			}
			continue
		}
		normal = append(normal, el)
	}

	sort.Slice(normal, func(i, j int) bool { return normal[i].FieldPath < normal[j].FieldPath })
	for _, el := range normal {
		setElementPathOnMessage(pm, el.FieldPath, el)
	}

	// Build Any messages shortest-prefix-first? No: longest-prefix-first! Wait:
	// If nested Any is inside outer Any's subFields, wait — we matched longest-first above,
	// so outer Any didn't receive nested Any's fields if nested Any was separate.
	// Better: process shortest-prefix-first on outer messages by nesting, OR match SHORTEST
	// prefix first and recurse into applyElementRowsToMessage!
	// Look: if we match SHORTEST prefix first, outer Any gets ALL its nested Any fields,
	// and calling applyElementRowsToMessage recursively handles arbitrary nesting depth!
	_ = anyPrefixes
	if len(anyTypeURLs) > 0 {
		// Re-group using shortest matching prefix so recursion handles nested Any cleanly.
		outerPrefixes := make([]string, 0, len(anyTypeURLs))
		for _, p := range anyPrefixes {
			hasAncestor := false
			for _, other := range anyPrefixes {
				if other != p && strings.HasPrefix(p, other+".") {
					hasAncestor = true
					break
				}
			}
			if !hasAncestor {
				outerPrefixes = append(outerPrefixes, p)
			}
		}
		sort.Strings(outerPrefixes)
		outerFields := make(map[string][]dorisschema.FhirResourceElementRowDoris)
		for _, el := range elems {
			for _, p := range outerPrefixes {
				if el.FieldPath == p+".@bytes" {
					break
				}
				if el.FieldPath != p+".@type" && strings.HasPrefix(el.FieldPath, p+".") {
					sub := el
					sub.FieldPath = strings.TrimPrefix(el.FieldPath, p+".")
					outerFields[p] = append(outerFields[p], sub)
					break
				}
			}
		}
		for _, p := range outerPrefixes {
			typeURL := anyTypeURLs[p]
			anyMsg := ensureElementPathMessage(pm, p)
			if anyMsg == nil || !anyMsg.IsValid() {
				continue
			}
			anyMD := anyMsg.Descriptor()
			if tuFD := anyMD.Fields().ByName("type_url"); tuFD != nil {
				anyMsg.Set(tuFD, protoreflect.ValueOfString(typeURL))
			}
			rt := typeURL
			if dot := strings.LastIndexByte(typeURL, '.'); dot >= 0 && dot+1 < len(typeURL) {
				rt = typeURL[dot+1:]
			}
			var rawBytes []byte
			if b64, ok := anyRawB64[p]; ok {
				rawBytes, _ = base64.StdEncoding.DecodeString(b64)
			} else if subMD := fhirutil.AllR4ResourceDescriptors()[rt]; subMD != nil {
				subDyn := dynamicpb.NewMessage(subMD)
				applyElementRowsToMessage(subDyn.ProtoReflect(), outerFields[p])
				rawBytes, _ = proto.Marshal(subDyn)
			}
			if valFD := anyMD.Fields().ByName("value"); valFD != nil && len(rawBytes) > 0 {
				anyMsg.Set(valFD, protoreflect.ValueOfBytes(rawBytes))
			}
		}
	}
}

func setElementPathOnMessage(pm protoreflect.Message, path string, el dorisschema.FhirResourceElementRowDoris) {
	if pm == nil || !pm.IsValid() || path == "" {
		return
	}
	parts := strings.Split(path, ".")
	cur := pm
	for i := 0; i < len(parts); i++ {
		seg := parts[i]
		name := seg
		listIdx := -1
		if lb := strings.IndexByte(seg, '['); lb >= 0 && strings.HasSuffix(seg, "]") {
			name = seg[:lb]
			if parsed, err := strconv.Atoi(seg[lb+1 : len(seg)-1]); err == nil {
				listIdx = parsed
			}
		}
		fd := cur.Descriptor().Fields().ByName(protoreflect.Name(name))
		if fd == nil {
			return
		}
		isLeaf := i == len(parts)-1
		if isLeaf {
			if el.ValueKind == "EMPTY_MSG" && (fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind) {
				if fd.IsList() && listIdx >= 0 {
					l := cur.Mutable(fd).List()
					for l.Len() <= listIdx {
						l.Append(l.NewElement())
					}
				} else if !fd.IsList() {
					_ = cur.Mutable(fd)
				}
				return
			}
			val, ok := decodeElementLeafValue(fd, el)
			if !ok {
				return
			}
			if fd.IsList() && listIdx >= 0 {
				l := cur.Mutable(fd).List()
				for l.Len() <= listIdx {
					l.Append(l.NewElement())
				}
				l.Set(listIdx, val)
			} else {
				cur.Set(fd, val)
			}
			return
		}

		// Intermediate message step
		if fd.Kind() != protoreflect.MessageKind && fd.Kind() != protoreflect.GroupKind {
			return
		}
		if fd.IsList() && listIdx >= 0 {
			l := cur.Mutable(fd).List()
			for l.Len() <= listIdx {
				l.Append(l.NewElement())
			}
			cur = l.Get(listIdx).Message()
		} else {
			cur = cur.Mutable(fd).Message()
		}
	}
}

func decodeElementLeafValue(fd protoreflect.FieldDescriptor, el dorisschema.FhirResourceElementRowDoris) (protoreflect.Value, bool) {
	switch fd.Kind() {
	case protoreflect.BoolKind:
		if el.ValBool != nil {
			return protoreflect.ValueOfBool(*el.ValBool), true
		}
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		if el.ValInt != nil {
			return protoreflect.ValueOfInt32(int32(*el.ValInt)), true
		}
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		if el.ValInt != nil {
			return protoreflect.ValueOfInt64(*el.ValInt), true
		}
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		if el.ValString != nil {
			if u, err := strconv.ParseUint(*el.ValString, 10, 32); err == nil {
				return protoreflect.ValueOfUint32(uint32(u)), true
			}
		} else if el.ValInt != nil {
			return protoreflect.ValueOfUint32(uint32(*el.ValInt)), true
		}
	case protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		if el.ValString != nil {
			if u, err := strconv.ParseUint(*el.ValString, 10, 64); err == nil {
				return protoreflect.ValueOfUint64(u), true
			}
		} else if el.ValInt != nil {
			return protoreflect.ValueOfUint64(uint64(*el.ValInt)), true
		}
	case protoreflect.FloatKind:
		if el.ValDouble != nil {
			return protoreflect.ValueOfFloat32(float32(*el.ValDouble)), true
		}
	case protoreflect.DoubleKind:
		if el.ValDouble != nil {
			return protoreflect.ValueOfFloat64(*el.ValDouble), true
		}
	case protoreflect.StringKind:
		if el.ValString != nil {
			return protoreflect.ValueOfString(*el.ValString), true
		}
	case protoreflect.BytesKind:
		if el.ValString != nil {
			b, err := base64.StdEncoding.DecodeString(*el.ValString)
			if err == nil {
				return protoreflect.ValueOfBytes(b), true
			}
		}
	case protoreflect.EnumKind:
		if el.ValEnum != nil {
			if ev := fd.Enum().Values().ByName(protoreflect.Name(*el.ValEnum)); ev != nil {
				return protoreflect.ValueOfEnum(ev.Number()), true
			}
			if n, err := strconv.Atoi(*el.ValEnum); err == nil {
				return protoreflect.ValueOfEnum(protoreflect.EnumNumber(n)), true
			}
		}
	}
	return protoreflect.Value{}, false
}

func applyExtensionRowsToMessage(
	pm protoreflect.Message,
	exts []dorisschema.FhirExtensionRowDoris,
	extOverflow map[string][]dorisschema.FhirResourceElementRowDoris,
) {
	// Sort so top-level extensions precede nested ones and ordinals are ascending.
	sorted := make([]dorisschema.FhirExtensionRowDoris, 0, len(exts))
	for _, e := range exts {
		if !e.IsDeleted {
			sorted = append(sorted, e)
		}
	}
	sort.Slice(sorted, func(i, j int) bool {
		if sorted[i].ElementPath != sorted[j].ElementPath {
			return sorted[i].ElementPath < sorted[j].ElementPath
		}
		if sorted[i].ExtKind != sorted[j].ExtKind {
			return sorted[i].ExtKind < sorted[j].ExtKind
		}
		di := strings.Count(sorted[i].ParentOrdinalPath, ".")
		dj := strings.Count(sorted[j].ParentOrdinalPath, ".")
		if sorted[i].ParentOrdinalPath == "" {
			di = -1
		}
		if sorted[j].ParentOrdinalPath == "" {
			dj = -1
		}
		if di != dj {
			return di < dj
		}
		if sorted[i].ParentOrdinalPath != sorted[j].ParentOrdinalPath {
			return sorted[i].ParentOrdinalPath < sorted[j].ParentOrdinalPath
		}
		return sorted[i].Ordinal < sorted[j].Ordinal
	})

	for _, e := range sorted {
		if applyExtensionWalkingAny(pm, e, extOverflow) {
			continue
		}
		target := ensureElementPathMessage(pm, e.ElementPath)
		if target == nil || !target.IsValid() {
			continue
		}
		if e.ExtKind == "element_id" {
			if e.ValString != nil {
				setPrimString(target, "id", *e.ValString)
			}
			continue
		}

		// Navigate parent_ordinal_path on target to find owning message for extension list.
		owner := target
		if e.ParentOrdinalPath != "" {
			if e.ExtKind == "modifier_extension" {
				// First hop uses modifier_extension, deeper hops use extension
				hops := strings.Split(e.ParentOrdinalPath, ".")
				for hIdx, hop := range hops {
					ord, err := strconv.Atoi(hop)
					if err != nil {
						owner = nil
						break
					}
					listName := "extension"
					if hIdx == 0 {
						listName = "modifier_extension"
					}
					lFD := owner.Descriptor().Fields().ByName(protoreflect.Name(listName))
					if lFD == nil || !lFD.IsList() {
						owner = nil
						break
					}
					l := owner.Mutable(lFD).List()
					for l.Len() <= ord {
						l.Append(l.NewElement())
					}
					owner = l.Get(ord).Message()
				}
			} else {
				for _, hop := range strings.Split(e.ParentOrdinalPath, ".") {
					ord, err := strconv.Atoi(hop)
					if err != nil {
						owner = nil
						break
					}
					lFD := owner.Descriptor().Fields().ByName("extension")
					if lFD == nil || !lFD.IsList() {
						owner = nil
						break
					}
					l := owner.Mutable(lFD).List()
					for l.Len() <= ord {
						l.Append(l.NewElement())
					}
					owner = l.Get(ord).Message()
				}
			}
		}
		if owner == nil || !owner.IsValid() {
			continue
		}
		listName := "extension"
		if e.ParentOrdinalPath == "" && e.ExtKind == "modifier_extension" {
			listName = "modifier_extension"
		}
		lFD := owner.Descriptor().Fields().ByName(protoreflect.Name(listName))
		if lFD == nil || !lFD.IsList() {
			continue
		}
		l := owner.Mutable(lFD).List()
		for l.Len() <= int(e.Ordinal) {
			l.Append(l.NewElement())
		}
		extMsg := l.Get(int(e.Ordinal)).Message()
		hydrateExtensionMessage(extMsg, e)
		extKey := fmt.Sprintf("%s|%s|%s|%d", e.ElementPath, e.ExtKind, e.ParentOrdinalPath, e.Ordinal)
		if ov, ok := extOverflow[extKey]; ok && len(ov) > 0 {
			sort.Slice(ov, func(i, j int) bool { return ov[i].FieldPath < ov[j].FieldPath })
			for _, subEl := range ov {
				setElementPathOnMessage(extMsg, subEl.FieldPath, subEl)
			}
		}
	}
}

func applyExtensionWalkingAny(pm protoreflect.Message, e dorisschema.FhirExtensionRowDoris, extOverflow map[string][]dorisschema.FhirResourceElementRowDoris) bool {
	if pm == nil || !pm.IsValid() || e.ElementPath == "" {
		return false
	}
	parts := strings.Split(e.ElementPath, ".")
	cur := pm
	for i, seg := range parts {
		name := seg
		listIdx := -1
		if lb := strings.IndexByte(seg, '['); lb >= 0 && strings.HasSuffix(seg, "]") {
			name = seg[:lb]
			if parsed, err := strconv.Atoi(seg[lb+1 : len(seg)-1]); err == nil {
				listIdx = parsed
			}
		}
		fd := cur.Descriptor().Fields().ByName(protoreflect.Name(name))
		if fd == nil || (fd.Kind() != protoreflect.MessageKind && fd.Kind() != protoreflect.GroupKind) {
			return false
		}
		if fd.IsList() {
			if listIdx < 0 {
				return false
			}
			l := cur.Mutable(fd).List()
			if listIdx >= l.Len() {
				return false
			}
			cur = l.Get(listIdx).Message()
		} else {
			if !cur.Has(fd) {
				return false
			}
			cur = cur.Mutable(fd).Message()
		}
		if string(cur.Descriptor().FullName()) == "google.protobuf.Any" {
			tuFD := cur.Descriptor().Fields().ByName("type_url")
			valFD := cur.Descriptor().Fields().ByName("value")
			if tuFD == nil || valFD == nil {
				return true
			}
			typeURL := cur.Get(tuFD).String()
			rt := typeURL
			if dot := strings.LastIndexByte(typeURL, '.'); dot >= 0 && dot+1 < len(typeURL) {
				rt = typeURL[dot+1:]
			}
			subMD := fhirutil.AllR4ResourceDescriptors()[rt]
			if subMD == nil {
				return true
			}
			subDyn := dynamicpb.NewMessage(subMD)
			_ = proto.Unmarshal(cur.Get(valFD).Bytes(), subDyn)
			subExt := e
			subExt.ElementPath = strings.Join(parts[i+1:], ".")
			oldKey := fmt.Sprintf("%s|%s|%s|%d", e.ElementPath, e.ExtKind, e.ParentOrdinalPath, e.Ordinal)
			newKey := fmt.Sprintf("%s|%s|%s|%d", subExt.ElementPath, e.ExtKind, e.ParentOrdinalPath, e.Ordinal)
			remapped := make(map[string][]dorisschema.FhirResourceElementRowDoris)
			if ov, ok := extOverflow[oldKey]; ok {
				remapped[newKey] = ov
			}
			applyExtensionRowsToMessage(subDyn.ProtoReflect(), []dorisschema.FhirExtensionRowDoris{subExt}, remapped)
			if marshaled, err := proto.Marshal(subDyn); err == nil {
				cur.Set(valFD, protoreflect.ValueOfBytes(marshaled))
			}
			return true
		}
	}
	return false
}

func hydrateExtensionMessage(extMsg protoreflect.Message, e dorisschema.FhirExtensionRowDoris) {
	if e.URL != "" {
		setPrimString(extMsg, "url", e.URL)
	}
	if e.ElementID != nil && *e.ElementID != "" {
		setPrimString(extMsg, "id", *e.ElementID)
	}
	if e.ValueType == nil || *e.ValueType == "" {
		return
	}
	vType := *e.ValueType
	valFD := extMsg.Descriptor().Fields().ByName("value")
	if valFD == nil {
		return
	}
	valMsg := extMsg.Mutable(valFD).Message()
	choiceFD := valMsg.Descriptor().Fields().ByName(protoreflect.Name(vType))
	if choiceFD == nil || choiceFD.Kind() != protoreflect.MessageKind {
		return
	}
	sub := valMsg.Mutable(choiceFD).Message()
	switch vType {
	case "string_value", "code", "uri", "url", "canonical", "id", "oid", "uuid", "markdown", "decimal":
		if e.ValString != nil {
			setStringValue(sub, *e.ValString)
		}
	case "base64_binary":
		if e.ValString != nil {
			if b, err := base64.StdEncoding.DecodeString(*e.ValString); err == nil {
				setBytesValue(sub, b)
			}
		}
	case "boolean":
		if e.ValBoolean != nil {
			setBoolValue(sub, *e.ValBoolean)
		}
	case "integer", "positive_int", "unsigned_int":
		if e.ValInt != nil {
			setIntValue(sub, *e.ValInt)
		}
	case "date", "date_time", "instant":
		if e.ValDatetime != nil {
			prec := derefStr(e.ValDatePrecision)
			tz := derefStr(e.ValDateTz)
			setTemporalParts(sub, *e.ValDatetime, prec, tz)
		}
	case "time":
		if e.ValString != nil {
			if us, err := strconv.ParseInt(*e.ValString, 10, 64); err == nil {
				setTimeParts(sub, us, derefStr(e.ValDatePrecision))
			}
		}
	case "coding":
		if e.ValCodeSystem != nil {
			setPrimString(sub, "system", *e.ValCodeSystem)
		}
		if e.ValCode != nil {
			setPrimString(sub, "code", *e.ValCode)
		}
		if e.ValCodeDisplay != nil {
			setPrimString(sub, "display", *e.ValCodeDisplay)
		}
	case "codeable_concept":
		if e.ValString != nil {
			setPrimString(sub, "text", *e.ValString)
		}
		if e.ValCodeSystem != nil || e.ValCode != nil || e.ValCodeDisplay != nil {
			if codFD := sub.Descriptor().Fields().ByName("coding"); codFD != nil && codFD.IsList() {
				cList := sub.Mutable(codFD).List()
				c0 := cList.AppendMutable().Message()
				if e.ValCodeSystem != nil {
					setPrimString(c0, "system", *e.ValCodeSystem)
				}
				if e.ValCode != nil {
					setPrimString(c0, "code", *e.ValCode)
				}
				if e.ValCodeDisplay != nil {
					setPrimString(c0, "display", *e.ValCodeDisplay)
				}
			}
		}
	case "quantity", "age", "distance", "duration", "count":
		if e.ValString != nil {
			if vFD := sub.Descriptor().Fields().ByName("value"); vFD != nil {
				setStringValue(sub.Mutable(vFD).Message(), *e.ValString)
			}
		}
		if e.ValCodeSystem != nil {
			setPrimString(sub, "system", *e.ValCodeSystem)
		}
		if e.ValCode != nil {
			setPrimString(sub, "code", *e.ValCode)
		}
		if e.ValUnitCode != nil {
			setPrimString(sub, "unit", *e.ValUnitCode)
		}
	case "reference":
		if e.ValReference != nil && *e.ValReference != "" {
			setReferenceFromString(sub, *e.ValReference)
		}
		if e.ValString != nil {
			setPrimString(sub, "display", *e.ValString)
		}
	case "identifier":
		if e.ValCodeSystem != nil {
			setPrimString(sub, "system", *e.ValCodeSystem)
		}
		if e.ValString != nil {
			setPrimString(sub, "value", *e.ValString)
		}
	}
}

func ensureElementPathMessage(pm protoreflect.Message, path string) protoreflect.Message {
	if path == "" {
		return pm
	}
	cur := pm
	for _, seg := range strings.Split(path, ".") {
		name := seg
		listIdx := -1
		if lb := strings.IndexByte(seg, '['); lb >= 0 && strings.HasSuffix(seg, "]") {
			name = seg[:lb]
			if parsed, err := strconv.Atoi(seg[lb+1 : len(seg)-1]); err == nil {
				listIdx = parsed
			}
		}
		fd := cur.Descriptor().Fields().ByName(protoreflect.Name(name))
		if fd == nil || (fd.Kind() != protoreflect.MessageKind && fd.Kind() != protoreflect.GroupKind) {
			return nil
		}
		if fd.IsList() {
			if listIdx < 0 {
				return nil
			}
			l := cur.Mutable(fd).List()
			for l.Len() <= listIdx {
				l.Append(l.NewElement())
			}
			cur = l.Get(listIdx).Message()
		} else {
			cur = cur.Mutable(fd).Message()
		}
	}
	return cur
}
