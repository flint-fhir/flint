package doris

import (
	"encoding/base64"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

const (
	// AzraAPIDSystem is the canonical FHIR Identifier.system carrying the Azra Patient ID.
	AzraAPIDSystem = "urn:azra:apid"
	// AzraOriginSourceSystem is the optional FHIR tag/identifier system carrying an immutable
	// upstream origin_source_record_id for cross-source HL7/FHIR unmerge lineage.
	AzraOriginSourceSystem = "urn:azra:origin-source-record-id"

	extOverflowPrefix = "ext:"
)

// EncodedResource holds the 100% lossless, zero-JSON, zero-blob Apache Doris 4.x
// representation of a FHIR R4 resource ready for batched MoW persistence.
type EncodedResource struct {
	TenantID              string
	ResType               string
	ResID                 string
	PatientID             string
	FhirPatientRefID      string
	OriginSourceRecordID  string
	PublicationGeneration int64
	ResVersion            int32
	LastUpdated           time.Time
	IsDeleted             bool
	RecordStatus          string
	IdempotencyKey        string
	IsCore                bool
	TableName             string

	CoreRow            CoreRow
	IndexRow           *dorisschema.FhirResourceIndexRowDoris
	ObsComponents      []dorisschema.FhirObservationComponentRowDoris
	PatientIdentifiers []dorisschema.FhirPatientIdentifierRowDoris
	Extensions         []dorisschema.FhirExtensionRowDoris
	Elements           []dorisschema.FhirResourceElementRowDoris
	HistoryRow         dorisschema.FhirResourceHistoryRowDoris

	SearchIndexes *store.SearchIndexes
	// RawProto is kept transiently in-process (never persisted to Doris) for returning
	// ResourceRecord.ResourceProto directly after writes.
	RawProto []byte
}

// ExtractCanonicalAPID inspects a google.fhir.r4.core.Patient protobuf payload and returns
// the canonical Azra Patient ID from Patient.identifier[system="urn:azra:apid"], if present.
func ExtractCanonicalAPID(protoBytes []byte) string {
	if len(protoBytes) == 0 {
		return ""
	}
	md := fhirutil.AllR4ResourceDescriptors()["Patient"]
	if md == nil {
		return ""
	}
	msg := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(protoBytes, msg); err != nil {
		return ""
	}
	return extractAPIDFromMessage(msg.ProtoReflect())
}

func extractAPIDFromMessage(pm protoreflect.Message) string {
	if pm == nil || !pm.IsValid() {
		return ""
	}
	idFD := pm.Descriptor().Fields().ByName("identifier")
	if idFD == nil || !idFD.IsList() || !pm.Has(idFD) {
		return ""
	}
	list := pm.Get(idFD).List()
	for i := 0; i < list.Len(); i++ {
		item := list.Get(i).Message()
		sys := readPrimString(item, "system")
		if sys == AzraAPIDSystem {
			val := strings.TrimSpace(readPrimString(item, "value"))
			if val != "" && len(val) <= 64 {
				return val
			}
		}
	}
	return ""
}

// ResolvePatientBucketKey determines the Apache Doris colocate_with = "azra_patient_group"
// distribution key (`patient_id`) for a resource.
//   - Patient: canonicalAPID if present, else resID
//   - Patient-scoped clinical/rare resource with a Patient ref: canonicalAPID if resolved, else fhirPatientRefID
//   - Patient-scoped clinical resource with no Patient ref: ""
//   - Non-patient resource on shared tables: "__res:" + resID
func ResolvePatientBucketKey(resType, resID, canonicalAPID, fhirPatientRefID string, isPatientScoped bool) string {
	if strings.EqualFold(resType, "Patient") {
		if canonicalAPID != "" {
			return canonicalAPID
		}
		return resID
	}
	if isPatientScoped {
		if canonicalAPID != "" {
			return canonicalAPID
		}
		return fhirPatientRefID
	}
	if fhirPatientRefID != "" {
		if canonicalAPID != "" {
			return canonicalAPID
		}
		return fhirPatientRefID
	}
	return NonPatientBucketKey(resID)
}

// ExtractOriginSourceRecordID resolves the immutable cross-source origin_source_record_id.
// Once set on initial creation, existingOrigin is always preserved across updates, merges, and unmerges.
func ExtractOriginSourceRecordID(input store.ResourceInput, pm protoreflect.Message, existingOrigin string) string {
	if strings.TrimSpace(existingOrigin) != "" {
		return strings.TrimSpace(existingOrigin)
	}
	if strings.TrimSpace(input.OriginSourceRecordID) != "" {
		return strings.TrimSpace(input.OriginSourceRecordID)
	}
	if pm != nil && pm.IsValid() {
		if metaFD := pm.Descriptor().Fields().ByName("meta"); metaFD != nil && pm.Has(metaFD) {
			metaMsg := pm.Get(metaFD).Message()
			if tagFD := metaMsg.Descriptor().Fields().ByName("tag"); tagFD != nil && tagFD.IsList() && metaMsg.Has(tagFD) {
				tags := metaMsg.Get(tagFD).List()
				for i := 0; i < tags.Len(); i++ {
					t := tags.Get(i).Message()
					if readPrimString(t, "system") == AzraOriginSourceSystem {
						if code := strings.TrimSpace(readPrimString(t, "code")); code != "" {
							return truncateStr(code, 128)
						}
					}
				}
			}
		}
		if idFD := pm.Descriptor().Fields().ByName("identifier"); idFD != nil && idFD.IsList() && pm.Has(idFD) {
			ids := pm.Get(idFD).List()
			for i := 0; i < ids.Len(); i++ {
				idMsg := ids.Get(i).Message()
				if readPrimString(idMsg, "system") == AzraOriginSourceSystem {
					if v := strings.TrimSpace(readPrimString(idMsg, "value")); v != "" {
						return truncateStr(v, 128)
					}
				}
			}
		}
	}
	return truncateStr("fhir:"+input.TenantID+":"+input.ResType+":"+input.ResID, 128)
}

// ComputePublicationGeneration computes a monotonically increasing Doris sequence generation.
func ComputePublicationGeneration(explicitGen, prevGen int64, now time.Time) int64 {
	if explicitGen > prevGen {
		return explicitGen
	}
	if now.IsZero() {
		now = time.Now().UTC()
	}
	gen := now.UTC().UnixMicro()
	if gen <= prevGen {
		gen = prevGen + 1
	}
	return gen
}

// EncodeResourceToDoris shreds a FHIR R4 ResourceInput (binary google.fhir Proto3 + SearchIndexes)
// into 100% lossless, zero-JSON, zero-blob Doris rows.
func EncodeResourceToDoris(
	input store.ResourceInput,
	version int,
	lastUpdated time.Time,
	isDeleted bool,
	recordStatus string,
	canonicalAPID string,
	existingOrigin string,
	pubGen int64,
) (*EncodedResource, error) {
	if lastUpdated.IsZero() {
		lastUpdated = time.Now().UTC()
	} else {
		lastUpdated = lastUpdated.UTC()
	}
	if version <= 0 {
		version = 1
	}
	if recordStatus == "" {
		if isDeleted {
			recordStatus = "DELETED"
		} else {
			recordStatus = "ACTIVE"
		}
	}

	var pm protoreflect.Message
	if !isDeleted && len(input.ResourceProto) > 0 {
		md := fhirutil.AllR4ResourceDescriptors()[input.ResType]
		if md == nil {
			return nil, fmt.Errorf("doris typed codec: unknown FHIR R4 resource type %q", input.ResType)
		}
		dyn := dynamicpb.NewMessage(md)
		if err := proto.Unmarshal(input.ResourceProto, dyn); err != nil {
			return nil, fmt.Errorf("doris typed codec: unmarshal %s proto: %w", input.ResType, err)
		}
		pm = dyn.ProtoReflect()
	}

	if strings.EqualFold(input.ResType, "Patient") && canonicalAPID == "" && pm != nil {
		canonicalAPID = extractAPIDFromMessage(pm)
	}

	fhirPatRefID, encRefID := extractPrimaryRefs(input.ResType, input.ResID, input.SearchIndexes, pm)
	spec, isCore := LookupCoreTable(input.ResType)
	isPatientScoped := (spec != nil && spec.PatientScoped) || (!isCore && fhirPatRefID != "")
	patientKey := ResolvePatientBucketKey(input.ResType, input.ResID, canonicalAPID, fhirPatRefID, isPatientScoped)
	originID := ExtractOriginSourceRecordID(input, pm, existingOrigin)

	tokData := extractSearchTokenArrays(input.SearchIndexes, isDeleted)

	res := &EncodedResource{
		TenantID:              input.TenantID,
		ResType:               input.ResType,
		ResID:                 input.ResID,
		PatientID:             patientKey,
		FhirPatientRefID:      fhirPatRefID,
		OriginSourceRecordID:  originID,
		PublicationGeneration: pubGen,
		ResVersion:            int32(version),
		LastUpdated:           lastUpdated,
		IsDeleted:             isDeleted,
		RecordStatus:          recordStatus,
		IdempotencyKey:        input.IdempotencyKey,
		IsCore:                isCore,
		SearchIndexes:         input.SearchIndexes,
		RawProto:              append([]byte(nil), input.ResourceProto...),
	}
	if isCore {
		res.TableName = spec.TableName
	} else {
		res.TableName = "fhir_resource_index"
	}

	res.HistoryRow = dorisschema.FhirResourceHistoryRowDoris{
		PatientID:             patientKey,
		ResID:                 input.ResID,
		TenantID:              input.TenantID,
		ResType:               input.ResType,
		ResVersion:            int32(version),
		FhirPatientRefID:      fhirPatRefID,
		IsDeleted:             isDeleted,
		RecordStatus:          recordStatus,
		LastUpdated:           lastUpdated,
		OriginSourceRecordID:  originID,
		PublicationGeneration: pubGen,
	}

	if isDeleted || pm == nil {
		if isCore {
			res.CoreRow = buildEmptyCoreRow(spec, res, encRefID, tokData)
		} else {
			res.IndexRow = buildResourceIndexRow(res, encRefID, tokData, false)
		}
		return res, nil
	}

	covered := make(map[string]bool)
	var exts []dorisschema.FhirExtensionRowDoris
	var elems []dorisschema.FhirResourceElementRowDoris

	if isCore {
		coreRow, obsComps, patIDs := buildPopulatedCoreRow(spec, res, pm, encRefID, tokData, covered)
		res.CoreRow = coreRow
		res.ObsComponents = obsComps
		res.PatientIdentifiers = patIDs
	}

	// Walk entire protobuf tree:
	// - Every extension, modifier_extension, and primitive id goes to fhir_extension.
	// - Every field/leaf not in `covered` goes to fhir_resource_element.
	shredMessage(pm, "", res, covered, &exts, &elems)

	res.Extensions = exts
	res.Elements = elems
	hasExt := len(exts) > 0
	hasOverflow := len(elems) > 0
	hasChild := len(res.ObsComponents) > 0 || len(res.PatientIdentifiers) > 0

	if isCore {
		setCoreFlags(res.CoreRow, hasExt, hasOverflow, hasChild)
	} else {
		res.IndexRow = buildResourceIndexRow(res, encRefID, tokData, hasExt)
	}

	return res, nil
}

// DecodeResourceFromDoris reconstructs canonical google.fhir.r4.core.<Resource> binary Proto3 bytes
// from a typed core/index row plus any matching version-scoped child, extension, and element rows.
func DecodeResourceFromDoris(
	resType string,
	coreRow CoreRow,
	indexRow *dorisschema.FhirResourceIndexRowDoris,
	obsComps []dorisschema.FhirObservationComponentRowDoris,
	patIDs []dorisschema.FhirPatientIdentifierRowDoris,
	exts []dorisschema.FhirExtensionRowDoris,
	elems []dorisschema.FhirResourceElementRowDoris,
) ([]byte, error) {
	md := fhirutil.AllR4ResourceDescriptors()[resType]
	if md == nil {
		return nil, fmt.Errorf("doris typed codec: unknown FHIR R4 resource type %q", resType)
	}
	dyn := dynamicpb.NewMessage(md)
	pm := dyn.ProtoReflect()

	if coreRow != nil {
		applyCoreRowToMessage(resType, coreRow, obsComps, patIDs, pm)
	} else if indexRow != nil {
		setPrimString(pm, "id", indexRow.ResID)
	}

	// Separate normal resource element leaves from extension overflow leaves (`ext:...`).
	var normalElems []dorisschema.FhirResourceElementRowDoris
	extOverflow := make(map[string][]dorisschema.FhirResourceElementRowDoris)
	for _, el := range elems {
		if el.IsDeleted {
			continue
		}
		if strings.HasPrefix(el.FieldPath, extOverflowPrefix) {
			if idx := strings.IndexByte(el.FieldPath[len(extOverflowPrefix):], '|'); idx >= 0 {
				// key is "<element_path>|<ext_kind>|<parent_ordinal_path>|<ordinal>"
				rest := el.FieldPath[len(extOverflowPrefix):]
				// split off the 5th field (after 4th '|')
				if sep := nthIndexByte(rest, '|', 4); sep >= 0 {
					extKey := rest[:sep]
					subEl := el
					subEl.FieldPath = rest[sep+1:]
					extOverflow[extKey] = append(extOverflow[extKey], subEl)
					continue
				}
			}
		}
		normalElems = append(normalElems, el)
	}

	if len(normalElems) > 0 {
		applyElementRowsToMessage(pm, normalElems)
	}
	if len(exts) > 0 {
		applyExtensionRowsToMessage(pm, exts, extOverflow)
	}

	return proto.Marshal(dyn)
}

func nthIndexByte(s string, b byte, n int) int {
	count := 0
	for i := 0; i < len(s); i++ {
		if s[i] == b {
			count++
			if count == n {
				return i
			}
		}
	}
	return -1
}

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

// EncodeCoreRowForHistoryArchive converts an active core table row (prior to overwrite or
// soft-delete) into version-scoped fhir_resource_element rows at prevVersion so _history
// and vread remain 100% lossless with zero resource_proto_hex blobs.
func EncodeCoreRowForHistoryArchive(
	resType string,
	prevCore CoreRow,
	prevComps []dorisschema.FhirObservationComponentRowDoris,
	prevPatIDs []dorisschema.FhirPatientIdentifierRowDoris,
	pubGen int64,
) ([]dorisschema.FhirResourceElementRowDoris, error) {
	if prevCore == nil {
		return nil, nil
	}
	meta := extractCoreRowMetadata(prevCore)
	if meta.IsDeleted || meta.ResVersion <= 0 {
		return nil, nil
	}
	protoBytes, err := DecodeResourceFromDoris(resType, prevCore, nil, prevComps, prevPatIDs, nil, nil)
	if err != nil {
		return nil, err
	}
	md := fhirutil.AllR4ResourceDescriptors()[resType]
	if md == nil {
		return nil, fmt.Errorf("doris history archive: unknown resource type %q", resType)
	}
	dyn := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(protoBytes, dyn); err != nil {
		return nil, err
	}
	encMeta := &EncodedResource{
		TenantID:              meta.TenantID,
		ResType:               resType,
		ResID:                 meta.ResID,
		PatientID:             meta.PatientID,
		OriginSourceRecordID:  meta.OriginSourceRecordID,
		PublicationGeneration: pubGen,
		ResVersion:            meta.ResVersion,
	}
	var dummyExts []dorisschema.FhirExtensionRowDoris
	var elems []dorisschema.FhirResourceElementRowDoris
	emptyCov := map[string]bool{}
	shredMessage(dyn.ProtoReflect(), "", encMeta, emptyCov, &dummyExts, &elems)
	return elems, nil
}

// ============================================================================
// Small Shared Reflection & Value Helpers
// ============================================================================

func newElementRow(
	meta *EncodedResource,
	fieldPath, valueKind string,
	valStr *string,
	valBool *bool,
	valInt *int64,
	valDbl *float64,
	valEnum *string,
) dorisschema.FhirResourceElementRowDoris {
	return dorisschema.FhirResourceElementRowDoris{
		PatientID:             meta.PatientID,
		ResID:                 meta.ResID,
		TenantID:              meta.TenantID,
		ResType:               meta.ResType,
		ResVersion:            meta.ResVersion,
		FieldPath:             fieldPath,
		ValueKind:             valueKind,
		ValString:             valStr,
		ValBool:               valBool,
		ValInt:                valInt,
		ValDouble:             valDbl,
		ValEnum:               valEnum,
		OriginSourceRecordID:  meta.OriginSourceRecordID,
		PublicationGeneration: meta.PublicationGeneration,
		IsDeleted:             false,
	}
}

func hasAnyCoveredPrefix(covered map[string]bool, prefix string) bool {
	dotPrefix := prefix + "."
	bracketPrefix := prefix + "["
	for k := range covered {
		if strings.HasPrefix(k, dotPrefix) || strings.HasPrefix(k, bracketPrefix) {
			return true
		}
	}
	return false
}

func isFHIRPrimitiveWrapper(md protoreflect.MessageDescriptor) bool {
	if md == nil {
		return false
	}
	// Primitive wrappers have a `value` or `value_us` field and optional `id`/`extension`.
	return md.Fields().ByName("value") != nil || md.Fields().ByName("value_us") != nil
}

func readStringValue(pm protoreflect.Message) string {
	if pm == nil || !pm.IsValid() {
		return ""
	}
	fd := pm.Descriptor().Fields().ByName("value")
	if fd == nil {
		return ""
	}
	if fd.Kind() == protoreflect.StringKind {
		return pm.Get(fd).String()
	}
	return ""
}

func setStringValue(pm protoreflect.Message, s string) {
	if pm == nil || !pm.IsValid() {
		return
	}
	if fd := pm.Descriptor().Fields().ByName("value"); fd != nil && fd.Kind() == protoreflect.StringKind {
		pm.Set(fd, protoreflect.ValueOfString(s))
	}
}

func readBytesValue(pm protoreflect.Message) ([]byte, bool) {
	if pm == nil || !pm.IsValid() {
		return nil, false
	}
	fd := pm.Descriptor().Fields().ByName("value")
	if fd != nil && fd.Kind() == protoreflect.BytesKind && pm.Has(fd) {
		return pm.Get(fd).Bytes(), true
	}
	return nil, false
}

func setBytesValue(pm protoreflect.Message, b []byte) {
	if pm == nil || !pm.IsValid() {
		return
	}
	if fd := pm.Descriptor().Fields().ByName("value"); fd != nil && fd.Kind() == protoreflect.BytesKind {
		pm.Set(fd, protoreflect.ValueOfBytes(b))
	}
}

func readBoolValue(pm protoreflect.Message) (bool, bool) {
	if pm == nil || !pm.IsValid() {
		return false, false
	}
	fd := pm.Descriptor().Fields().ByName("value")
	if fd != nil && fd.Kind() == protoreflect.BoolKind {
		return pm.Get(fd).Bool(), true
	}
	return false, false
}

func setBoolValue(pm protoreflect.Message, b bool) {
	if pm == nil || !pm.IsValid() {
		return
	}
	if fd := pm.Descriptor().Fields().ByName("value"); fd != nil && fd.Kind() == protoreflect.BoolKind {
		pm.Set(fd, protoreflect.ValueOfBool(b))
	}
}

func readIntValue(pm protoreflect.Message) (int64, bool) {
	if pm == nil || !pm.IsValid() {
		return 0, false
	}
	fd := pm.Descriptor().Fields().ByName("value")
	if fd == nil {
		return 0, false
	}
	switch fd.Kind() {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind,
		protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		return pm.Get(fd).Int(), true
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		return int64(pm.Get(fd).Uint()), true
	}
	return 0, false
}

func setIntValue(pm protoreflect.Message, n int64) {
	if pm == nil || !pm.IsValid() {
		return
	}
	fd := pm.Descriptor().Fields().ByName("value")
	if fd == nil {
		return
	}
	switch fd.Kind() {
	case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Sfixed32Kind:
		pm.Set(fd, protoreflect.ValueOfInt32(int32(n)))
	case protoreflect.Int64Kind, protoreflect.Sint64Kind, protoreflect.Sfixed64Kind:
		pm.Set(fd, protoreflect.ValueOfInt64(n))
	case protoreflect.Uint32Kind, protoreflect.Fixed32Kind:
		pm.Set(fd, protoreflect.ValueOfUint32(uint32(n)))
	}
}

func readPrimString(pm protoreflect.Message, fieldName string) string {
	if pm == nil || !pm.IsValid() {
		return ""
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return ""
	}
	return readStringValue(pm.Get(fd).Message())
}

func setPrimString(pm protoreflect.Message, fieldName, val string) {
	if pm == nil || !pm.IsValid() || val == "" {
		return
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	setStringValue(pm.Mutable(fd).Message(), val)
}

func readTemporalParts(pm protoreflect.Message) (t time.Time, prec string, tz string, ok bool) {
	if pm == nil || !pm.IsValid() {
		return time.Time{}, "", "", false
	}
	usFD := pm.Descriptor().Fields().ByName("value_us")
	precFD := pm.Descriptor().Fields().ByName("precision")
	tzFD := pm.Descriptor().Fields().ByName("timezone")
	if usFD == nil || precFD == nil {
		return time.Time{}, "", "", false
	}
	us := pm.Get(usFD).Int()
	t = time.UnixMicro(us).UTC()
	if ev := precFD.Enum().Values().ByNumber(pm.Get(precFD).Enum()); ev != nil {
		prec = string(ev.Name())
	}
	if tzFD != nil {
		tz = pm.Get(tzFD).String()
	}
	return t, prec, tz, true
}

func setTemporalParts(pm protoreflect.Message, t time.Time, prec, tz string) {
	if pm == nil || !pm.IsValid() {
		return
	}
	if usFD := pm.Descriptor().Fields().ByName("value_us"); usFD != nil {
		pm.Set(usFD, protoreflect.ValueOfInt64(t.UTC().UnixMicro()))
	}
	if tzFD := pm.Descriptor().Fields().ByName("timezone"); tzFD != nil && tz != "" {
		pm.Set(tzFD, protoreflect.ValueOfString(tz))
	}
	if precFD := pm.Descriptor().Fields().ByName("precision"); precFD != nil && prec != "" {
		if ev := precFD.Enum().Values().ByName(protoreflect.Name(prec)); ev != nil {
			pm.Set(precFD, protoreflect.ValueOfEnum(ev.Number()))
		}
	}
}

func readTimeParts(pm protoreflect.Message) (us int64, prec string, ok bool) {
	if pm == nil || !pm.IsValid() {
		return 0, "", false
	}
	usFD := pm.Descriptor().Fields().ByName("value_us")
	precFD := pm.Descriptor().Fields().ByName("precision")
	if usFD == nil {
		return 0, "", false
	}
	us = pm.Get(usFD).Int()
	if precFD != nil {
		if ev := precFD.Enum().Values().ByNumber(pm.Get(precFD).Enum()); ev != nil {
			prec = string(ev.Name())
		}
	}
	return us, prec, true
}

func setTimeParts(pm protoreflect.Message, us int64, prec string) {
	if pm == nil || !pm.IsValid() {
		return
	}
	if usFD := pm.Descriptor().Fields().ByName("value_us"); usFD != nil {
		pm.Set(usFD, protoreflect.ValueOfInt64(us))
	}
	if precFD := pm.Descriptor().Fields().ByName("precision"); precFD != nil && prec != "" {
		if ev := precFD.Enum().Values().ByName(protoreflect.Name(prec)); ev != nil {
			pm.Set(precFD, protoreflect.ValueOfEnum(ev.Number()))
		}
	}
}

func formatTemporalRaw(t time.Time, prec, tz string) string {
	u := t.UTC()
	switch prec {
	case "YEAR":
		return u.Format("2006")
	case "MONTH":
		return u.Format("2006-01")
	case "DAY":
		return u.Format("2006-01-02")
	case "SECOND":
		return u.Format("2006-01-02T15:04:05Z")
	case "MILLISECOND":
		return u.Format("2006-01-02T15:04:05.000Z")
	default:
		_ = tz
		return u.Format(time.RFC3339Nano)
	}
}

func truncateStr(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen]
}

func derefStr(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
