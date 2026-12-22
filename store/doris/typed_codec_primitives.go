package doris

import (
	"fmt"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/pkg/fhirutil"
)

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
