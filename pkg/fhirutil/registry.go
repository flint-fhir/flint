package fhirutil

import (
	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

// AllR4ResourceDescriptors returns the protobuf MessageDescriptor for every official HL7 FHIR R4 resource type.
func AllR4ResourceDescriptors() map[string]protoreflect.MessageDescriptor {
	return codec.AllR4ResourceDescriptors()
}

// ContainedResourceDescriptor returns the google.fhir.r4.core.ContainedResource descriptor.
func ContainedResourceDescriptor() protoreflect.MessageDescriptor {
	return codec.ContainedResourceDescriptor()
}

// BundleDescriptor returns the google.fhir.r4.core.Bundle descriptor.
func BundleDescriptor() protoreflect.MessageDescriptor {
	return codec.BundleDescriptor()
}

// ContainedResourceFieldByType returns the oneof FieldDescriptor inside google.fhir.r4.core.ContainedResource.
func ContainedResourceFieldByType(resType string) protoreflect.FieldDescriptor {
	return codec.ContainedResourceFieldByType(resType)
}

// AllR4ResourceTypes returns the alphabetically sorted list of all official HL7 FHIR R4 resource type names.
func AllR4ResourceTypes() []string {
	return codec.AllR4ResourceTypes()
}

// USCoreResourceTypes returns the 26 official HL7 US Core v6.1.0 & v7.0.0 resource types.
func USCoreResourceTypes() []string {
	return codec.USCoreResourceTypes()
}
