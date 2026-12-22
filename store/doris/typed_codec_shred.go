package doris

import (
	"encoding/base64"
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/pkg/fhirutil"
)

// ============================================================================
// Protoreflect Lossless Shredder (Resource -> Extension + Element Rows)
// ============================================================================

func shredMessage(
	pm protoreflect.Message,
	prefix string,
	meta *EncodedResource,
	covered map[string]bool,
	exts *[]dorisschema.FhirExtensionRowDoris,
	elems *[]dorisschema.FhirResourceElementRowDoris,
) {
	if pm == nil || !pm.IsValid() {
		return
	}
	md := pm.Descriptor()
	if string(md.FullName()) == "google.protobuf.Any" {
		shredAnyMessage(pm, prefix, meta, covered, exts, elems)
		return
	}

	// Capture FHIR element `id` (xml:id) on non-root complex/primitive messages if not covered.
	isPrimWrapper := isFHIRPrimitiveWrapper(md)
	if prefix != "" {
		if idFD := md.Fields().ByName("id"); idFD != nil && pm.Has(idFD) {
			idPath := prefix + ".id"
			if !covered[idPath+".value"] && !covered[idPath] {
				if idMsg := pm.Get(idFD).Message(); idMsg.IsValid() {
					idVal := readStringValue(idMsg)
					*exts = append(*exts, dorisschema.FhirExtensionRowDoris{
						PatientID:             meta.PatientID,
						ResID:                 meta.ResID,
						TenantID:              meta.TenantID,
						ResType:               meta.ResType,
						ResVersion:            meta.ResVersion,
						ElementPath:           prefix,
						ExtKind:               "element_id",
						ParentOrdinalPath:     "",
						Ordinal:               0,
						URL:                   "",
						ValString:             &idVal,
						OriginSourceRecordID:  meta.OriginSourceRecordID,
						PublicationGeneration: meta.PublicationGeneration,
						IsDeleted:             false,
					})
					// Also capture any extensions ON the `id` String wrapper itself!
					shredExtensionList(idMsg, idPath, "extension", "", meta, covered, exts, elems)
					shredExtensionList(idMsg, idPath, "modifier_extension", "", meta, covered, exts, elems)
				}
			}
		}
	}

	// Capture `extension` and `modifier_extension` on this element/resource.
	shredExtensionList(pm, prefix, "extension", "", meta, covered, exts, elems)
	shredExtensionList(pm, prefix, "modifier_extension", "", meta, covered, exts, elems)

	// Walk remaining fields in deterministic proto field order.
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		name := string(fd.Name())
		if name == "extension" || name == "modifier_extension" {
			continue
		}
		if prefix != "" && name == "id" {
			continue
		}
		if !pm.Has(fd) {
			continue
		}
		fieldPath := name
		if prefix != "" {
			fieldPath = prefix + "." + name
		}

		if fd.IsList() {
			list := pm.Get(fd).List()
			for idx := 0; idx < list.Len(); idx++ {
				itemPath := fieldPath + "[" + strconv.Itoa(idx) + "]"
				v := list.Get(idx)
				shredFieldValue(fd, v, itemPath, meta, covered, exts, elems, isPrimWrapper)
			}
			continue
		}

		v := pm.Get(fd)
		shredFieldValue(fd, v, fieldPath, meta, covered, exts, elems, isPrimWrapper)
	}
}

func shredFieldValue(
	fd protoreflect.FieldDescriptor,
	v protoreflect.Value,
	fieldPath string,
	meta *EncodedResource,
	covered map[string]bool,
	exts *[]dorisschema.FhirExtensionRowDoris,
	elems *[]dorisschema.FhirResourceElementRowDoris,
	parentIsPrimWrapper bool,
) {
	if fd.Kind() == protoreflect.MessageKind || fd.Kind() == protoreflect.GroupKind {
		subMsg := v.Message()
		beforeExt := len(*exts)
		beforeElem := len(*elems)
		shredMessage(subMsg, fieldPath, meta, covered, exts, elems)
		// If this message was present (e.g., an empty list item or explicit Boolean{value:false} where
		// value was default-omitted in proto3 or no child field emitted), record EMPTY_MSG unless covered
		// or already represented by an extension/element!
		if !covered[fieldPath] && len(*exts) == beforeExt && len(*elems) == beforeElem && !hasAnyCoveredPrefix(covered, fieldPath) {
			*elems = append(*elems, newElementRow(meta, fieldPath, "EMPTY_MSG", nil, nil, nil, nil, nil))
		}
		return
	}

	// Leaf scalar field!
	if covered[fieldPath] {
		return
	}
	switch fd.Kind() {
	case protoreflect.BoolKind:
		b := v.Bool()
		*elems = append(*elems, newElementRow(meta, fieldPath, "BOOL", nil, &b, nil, nil, nil))
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		n := v.Int()
		*elems = append(*elems, newElementRow(meta, fieldPath, "INT64", nil, nil, &n, nil, nil))
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind,
		protoreflect.Uint64Kind, protoreflect.Fixed64Kind:
		s := strconv.FormatUint(v.Uint(), 10)
		*elems = append(*elems, newElementRow(meta, fieldPath, "UINT64", &s, nil, nil, nil, nil))
	case protoreflect.FloatKind, protoreflect.DoubleKind:
		f := v.Float()
		*elems = append(*elems, newElementRow(meta, fieldPath, "DOUBLE", nil, nil, nil, &f, nil))
	case protoreflect.StringKind:
		s := v.String()
		*elems = append(*elems, newElementRow(meta, fieldPath, "STRING", &s, nil, nil, nil, nil))
	case protoreflect.BytesKind:
		b64 := base64.StdEncoding.EncodeToString(v.Bytes())
		*elems = append(*elems, newElementRow(meta, fieldPath, "BYTES_B64", &b64, nil, nil, nil, nil))
	case protoreflect.EnumKind:
		var evName string
		if ev := fd.Enum().Values().ByNumber(v.Enum()); ev != nil {
			evName = string(ev.Name())
		} else {
			evName = strconv.FormatInt(int64(v.Enum()), 10)
		}
		*elems = append(*elems, newElementRow(meta, fieldPath, "ENUM", nil, nil, nil, nil, &evName))
	}
	_ = parentIsPrimWrapper
}

func shredAnyMessage(
	pm protoreflect.Message,
	prefix string,
	meta *EncodedResource,
	covered map[string]bool,
	exts *[]dorisschema.FhirExtensionRowDoris,
	elems *[]dorisschema.FhirResourceElementRowDoris,
) {
	md := pm.Descriptor()
	typeURLFD := md.Fields().ByName("type_url")
	valueFD := md.Fields().ByName("value")
	if typeURLFD == nil || valueFD == nil {
		return
	}
	typeURL := pm.Get(typeURLFD).String()
	rawBytes := pm.Get(valueFD).Bytes()
	rt := typeURL
	if dot := strings.LastIndexByte(typeURL, '.'); dot >= 0 && dot+1 < len(typeURL) {
		rt = typeURL[dot+1:]
	}
	subMD := fhirutil.AllR4ResourceDescriptors()[rt]
	if subMD == nil {
		// Unknown Any type: encode value as base64 + type_url (no hex blobs).
		*elems = append(*elems, newElementRow(meta, prefix+".@type", "ANY_TYPE", &typeURL, nil, nil, nil, nil))
		b64 := base64.StdEncoding.EncodeToString(rawBytes)
		*elems = append(*elems, newElementRow(meta, prefix+".@bytes", "BYTES_B64", &b64, nil, nil, nil, nil))
		return
	}
	*elems = append(*elems, newElementRow(meta, prefix+".@type", "ANY_TYPE", &typeURL, nil, nil, nil, nil))
	subMsg := dynamicpb.NewMessage(subMD)
	if err := proto.Unmarshal(rawBytes, subMsg); err == nil {
		shredMessage(subMsg.ProtoReflect(), prefix, meta, covered, exts, elems)
	}
}

func shredExtensionList(
	pm protoreflect.Message,
	elementPath string,
	fieldName string,
	parentOrdPath string,
	meta *EncodedResource,
	covered map[string]bool,
	exts *[]dorisschema.FhirExtensionRowDoris,
	elems *[]dorisschema.FhirResourceElementRowDoris,
) {
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !fd.IsList() || !pm.Has(fd) {
		return
	}
	extKind := "extension"
	if fieldName == "modifier_extension" {
		extKind = "modifier_extension"
	}
	list := pm.Get(fd).List()
	for i := 0; i < list.Len(); i++ {
		extMsg := list.Get(i).Message()
		row := encodeSingleExtensionRow(extMsg, elementPath, extKind, parentOrdPath, int32(i), meta, elems)
		*exts = append(*exts, row)

		nextOrdPath := strconv.Itoa(i)
		if parentOrdPath != "" {
			nextOrdPath = parentOrdPath + "." + nextOrdPath
		}
		// Recurse into child extensions on this Extension
		shredExtensionList(extMsg, elementPath, "extension", nextOrdPath, meta, covered, exts, elems)
	}
}

func encodeSingleExtensionRow(
	extMsg protoreflect.Message,
	elementPath, extKind, parentOrdPath string,
	ordinal int32,
	meta *EncodedResource,
	elems *[]dorisschema.FhirResourceElementRowDoris,
) dorisschema.FhirExtensionRowDoris {
	row := dorisschema.FhirExtensionRowDoris{
		PatientID:             meta.PatientID,
		ResID:                 meta.ResID,
		TenantID:              meta.TenantID,
		ResType:               meta.ResType,
		ResVersion:            meta.ResVersion,
		ElementPath:           elementPath,
		ExtKind:               extKind,
		ParentOrdinalPath:     parentOrdPath,
		Ordinal:               ordinal,
		URL:                   readPrimString(extMsg, "url"),
		OriginSourceRecordID:  meta.OriginSourceRecordID,
		PublicationGeneration: meta.PublicationGeneration,
		IsDeleted:             false,
	}
	if idFD := extMsg.Descriptor().Fields().ByName("id"); idFD != nil && extMsg.Has(idFD) {
		elID := readPrimString(extMsg, "id")
		if elID != "" {
			row.ElementID = &elID
		}
	}

	extCov := map[string]bool{
		"url.value": true,
	}
	if row.ElementID != nil {
		extCov["id.value"] = true
	}

	if valFD := extMsg.Descriptor().Fields().ByName("value"); valFD != nil && extMsg.Has(valFD) {
		valMsg := extMsg.Get(valFD).Message()
		if choiceOneof := valMsg.Descriptor().Oneofs().ByName("choice"); choiceOneof != nil {
			if activeFD := valMsg.WhichOneof(choiceOneof); activeFD != nil {
				vType := string(activeFD.Name())
				row.ValueType = &vType
				sub := valMsg.Get(activeFD).Message()
				populateExtensionValueColumns(&row, vType, sub, extCov)
			}
		}
	}

	// Spill any uncovered extension fields (e.g. primitive extensions on url/value, non-UTC tz, rare value[x])
	overflowPrefix := fmt.Sprintf("%s%s|%s|%s|%d|", extOverflowPrefix, elementPath, extKind, parentOrdPath, ordinal)
	var dummyExts []dorisschema.FhirExtensionRowDoris
	var extElems []dorisschema.FhirResourceElementRowDoris
	shredExtensionOverflow(extMsg, "", meta, extCov, &extElems, &dummyExts)
	for _, el := range extElems {
		el.FieldPath = overflowPrefix + el.FieldPath
		*elems = append(*elems, el)
	}
	// If nested sub-elements inside Extension had primitive extensions/ids, capture them under overflow too.
	for _, de := range dummyExts {
		// Encode nested extension metadata onto overflow elements cleanly if present
		elBase := overflowPrefix + "_subext." + de.ElementPath + "." + de.ExtKind + "." + de.ParentOrdinalPath + "." + strconv.Itoa(int(de.Ordinal))
		if de.URL != "" {
			u := de.URL
			*elems = append(*elems, newElementRow(meta, elBase+".url", "STRING", &u, nil, nil, nil, nil))
		}
		if de.ValString != nil {
			*elems = append(*elems, newElementRow(meta, elBase+".val_string", "STRING", de.ValString, nil, nil, nil, nil))
		}
	}
	return row
}

func shredExtensionOverflow(
	pm protoreflect.Message,
	prefix string,
	meta *EncodedResource,
	covered map[string]bool,
	elems *[]dorisschema.FhirResourceElementRowDoris,
	dummyExts *[]dorisschema.FhirExtensionRowDoris,
) {
	if pm == nil || !pm.IsValid() {
		return
	}
	md := pm.Descriptor()
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		name := string(fd.Name())
		// Top-level Extension.extension is handled via parent_ordinal_path recursion;
		// top-level Extension.url & Extension.id primitives are covered unless they have sub-extensions.
		if prefix == "" && name == "extension" {
			continue
		}
		if !pm.Has(fd) {
			continue
		}
		fieldPath := name
		if prefix != "" {
			fieldPath = prefix + "." + name
		}
		if fd.IsList() {
			list := pm.Get(fd).List()
			for idx := 0; idx < list.Len(); idx++ {
				itemPath := fieldPath + "[" + strconv.Itoa(idx) + "]"
				shredFieldValue(fd, list.Get(idx), itemPath, meta, covered, dummyExts, elems, false)
			}
			continue
		}
		shredFieldValue(fd, pm.Get(fd), fieldPath, meta, covered, dummyExts, elems, false)
	}
}

func populateExtensionValueColumns(row *dorisschema.FhirExtensionRowDoris, vType string, sub protoreflect.Message, cov map[string]bool) {
	p := "value." + vType
	switch vType {
	case "string_value", "code", "uri", "url", "canonical", "id", "oid", "uuid", "markdown", "decimal":
		s := readStringValue(sub)
		row.ValString = &s
		cov[p+".value"] = true
	case "base64_binary":
		if b, ok := readBytesValue(sub); ok {
			s := base64.StdEncoding.EncodeToString(b)
			row.ValString = &s
			cov[p+".value"] = true
		}
	case "boolean":
		if b, ok := readBoolValue(sub); ok {
			row.ValBoolean = &b
			cov[p+".value"] = true
		}
	case "integer", "positive_int", "unsigned_int":
		if n, ok := readIntValue(sub); ok {
			row.ValInt = &n
			cov[p+".value"] = true
		}
	case "date", "date_time", "instant":
		if t, prec, tz, ok := readTemporalParts(sub); ok {
			row.ValDatetime = &t
			row.ValDatePrecision = &prec
			row.ValDateTz = &tz
			raw := formatTemporalRaw(t, prec, tz)
			row.ValString = &raw
			if t.Year() >= 1900 && t.Year() <= 2200 {
				cov[p+".value_us"] = true
				cov[p+".precision"] = true
				cov[p+".timezone"] = true
			}
		}
	case "time":
		if us, prec, ok := readTimeParts(sub); ok {
			s := strconv.FormatInt(us, 10)
			row.ValString = &s
			row.ValDatePrecision = &prec
			cov[p+".value_us"] = true
			cov[p+".precision"] = true
		}
	case "coding":
		if sys := readPrimString(sub, "system"); sys != "" {
			row.ValCodeSystem = &sys
			cov[p+".system.value"] = true
		}
		if code := readPrimString(sub, "code"); code != "" {
			row.ValCode = &code
			cov[p+".code.value"] = true
		}
		if disp := readPrimString(sub, "display"); disp != "" {
			row.ValCodeDisplay = &disp
			cov[p+".display.value"] = true
		}
	case "codeable_concept":
		if txt := readPrimString(sub, "text"); txt != "" {
			row.ValString = &txt
			cov[p+".text.value"] = true
		}
		if codFD := sub.Descriptor().Fields().ByName("coding"); codFD != nil && sub.Has(codFD) {
			codList := sub.Get(codFD).List()
			if codList.Len() > 0 {
				c0 := codList.Get(0).Message()
				if sys := readPrimString(c0, "system"); sys != "" {
					row.ValCodeSystem = &sys
					cov[p+".coding[0].system.value"] = true
				}
				if code := readPrimString(c0, "code"); code != "" {
					row.ValCode = &code
					cov[p+".coding[0].code.value"] = true
				}
				if disp := readPrimString(c0, "display"); disp != "" {
					row.ValCodeDisplay = &disp
					cov[p+".coding[0].display.value"] = true
				}
			}
		}
	case "quantity", "age", "distance", "duration", "count":
		if valFD := sub.Descriptor().Fields().ByName("value"); valFD != nil && sub.Has(valFD) {
			raw := readStringValue(sub.Get(valFD).Message())
			row.ValString = &raw
			if f, err := strconv.ParseFloat(raw, 64); err == nil {
				row.ValDouble = &f
			}
			cov[p+".value.value"] = true
		}
		if sys := readPrimString(sub, "system"); sys != "" {
			row.ValCodeSystem = &sys
			cov[p+".system.value"] = true
		}
		if code := readPrimString(sub, "code"); code != "" {
			row.ValCode = &code
			cov[p+".code.value"] = true
		}
		if unit := readPrimString(sub, "unit"); unit != "" {
			row.ValUnitCode = &unit
			cov[p+".unit.value"] = true
		}
	case "reference":
		refStr, refKind := extractReferenceStringAndKind(sub)
		if refStr != "" {
			row.ValReference = &refStr
			if refKind != "" {
				// Only mark covered when reference is simple typed ref or uri/fragment with no history/extra
				if refHasOnlySimpleTarget(sub) {
					cov[p+"."+refKind] = true
					cov[p+"."+refKind+".value"] = true
				}
			}
		}
		if disp := readPrimString(sub, "display"); disp != "" {
			row.ValString = &disp
			cov[p+".display.value"] = true
		}
	case "identifier":
		if sys := readPrimString(sub, "system"); sys != "" {
			row.ValCodeSystem = &sys
			cov[p+".system.value"] = true
		}
		if val := readPrimString(sub, "value"); val != "" {
			row.ValString = &val
			cov[p+".value.value"] = true
		}
	case "period":
		if sFD := sub.Descriptor().Fields().ByName("start"); sFD != nil && sub.Has(sFD) {
			if t, _, tz, ok := readTemporalParts(sub.Get(sFD).Message()); ok && tz == "UTC" {
				row.ValPeriodStart = &t
			}
		}
		if eFD := sub.Descriptor().Fields().ByName("end"); eFD != nil && sub.Has(eFD) {
			if t, _, tz, ok := readTemporalParts(sub.Get(eFD).Message()); ok && tz == "UTC" {
				row.ValPeriodEnd = &t
			}
		}
	}
}
