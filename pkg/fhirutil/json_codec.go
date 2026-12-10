package fhirutil

import (
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

// NormalizeFHIRJSONToProtoJSON normalizes incoming FHIR JSON into protojson structure.
func NormalizeFHIRJSONToProtoJSON(md protoreflect.MessageDescriptor, rawJSON []byte) ([]byte, error) {
	return codec.NormalizeFHIRJSONToProtoJSON(md, rawJSON)
}

// ProtoBytesToFHIRMap decodes google/fhir binary wire protobuf bytes directly into a flat FHIR R4 map.
func ProtoBytesToFHIRMap(md protoreflect.MessageDescriptor, resType string, inputBytes []byte, version int, lastUpdated time.Time) (map[string]any, error) {
	return codec.ProtoBytesToFHIRMap(md, resType, inputBytes, version, lastUpdated)
}

// DenormalizeProtoJSONToFHIRJSON converts google/fhir binary proto bytes or protojson output into flat FHIR R4 JSON.
func DenormalizeProtoJSONToFHIRJSON(md protoreflect.MessageDescriptor, resType string, inputBytes []byte, version int, lastUpdated time.Time) ([]byte, error) {
	return codec.DenormalizeProtoJSONToFHIRJSON(md, resType, inputBytes, version, lastUpdated)
}

// InjectResourceType ensures a protojson-marshaled FHIR resource includes "resourceType".
func InjectResourceType(resType string, protoJSONBytes []byte) ([]byte, error) {
	return codec.InjectResourceType(resType, protoJSONBytes)
}

// RewriteURNReferences recursively replaces intra-bundle urn:uuid:... reference strings.
func RewriteURNReferences(rawJSON []byte, urnToTarget map[string]string) ([]byte, error) {
	return codec.RewriteURNReferences(rawJSON, urnToTarget)
}
