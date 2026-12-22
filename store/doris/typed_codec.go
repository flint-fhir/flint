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
