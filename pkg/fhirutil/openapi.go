package fhirutil

import (
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

// ProtoDescriptorToOpenAPISchema compiles a google/fhir R4 MessageDescriptor into an OpenAPI 3.1.0 JSON Schema.
func ProtoDescriptorToOpenAPISchema(resType string, md protoreflect.MessageDescriptor, requiredFields []string) map[string]any {
	return codec.ProtoDescriptorToOpenAPISchema(resType, md, requiredFields)
}
