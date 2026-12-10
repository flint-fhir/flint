package codec

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	bcrpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/bundle_and_contained_resource_go_proto"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

var (
	// ErrUnknownResourceType indicates a FHIR R4 resourceType not compiled into google/fhir R4 ContainedResource.
	ErrUnknownResourceType = errors.New("codec: unsupported FHIR R4 resourceType")
	// ErrEmptyContainedResource indicates a ContainedResource with no populated resource field.
	ErrEmptyContainedResource = errors.New("codec: empty ContainedResource")
)

var refusedServedTypes = map[string]bool{
	"Resource":              true,
	"DomainResource":        true,
	"SearchParameter":       true,
	"StructureDefinition":   true,
	"Questionnaire":         true,
	"CapabilityStatement":   true,
	"CompartmentDefinition": true,
	"OperationDefinition":   true,
	"Library":               true,
	"ConceptMap":            true,
	"CodeSystem":            true,
	"ValueSet":              true,
	"NamingSystem":          true,
	"StructureMap":          true,
	"AuditEvent":            true,
}

// DescriptorByType returns the google/fhir R4 protobuf MessageDescriptor for resType.
func DescriptorByType(resType string) (protoreflect.MessageDescriptor, bool) {
	md, ok := AllR4ResourceDescriptors()[strings.TrimSpace(resType)]
	return md, ok
}

// UnmarshalJSON parses flat HL7 FHIR R4 JSON into a dynamicpb.Message backed by google/fhir R4 descriptors.
// When expectedResType is empty, resourceType is read from the JSON payload.
func UnmarshalJSON(expectedResType string, rawJSON []byte) (string, *dynamicpb.Message, error) {
	var header struct {
		ResourceType string `json:"resourceType"`
	}
	if err := json.Unmarshal(rawJSON, &header); err != nil {
		return "", nil, fmt.Errorf("codec: decode FHIR JSON header: %w", err)
	}
	resType := strings.TrimSpace(header.ResourceType)
	if resType == "" {
		resType = strings.TrimSpace(expectedResType)
	} else if expectedResType != "" && resType != expectedResType {
		return "", nil, fmt.Errorf("codec: resourceType %q does not match expected %q", resType, expectedResType)
	}
	if resType == "" {
		return "", nil, errors.New("codec: missing resourceType")
	}

	md, ok := DescriptorByType(resType)
	if !ok {
		return "", nil, fmt.Errorf("%w: %q", ErrUnknownResourceType, resType)
	}

	normJSON, err := NormalizeFHIRJSONToProtoJSON(md, rawJSON)
	if err != nil {
		return "", nil, fmt.Errorf("codec: normalize %s JSON: %w", resType, err)
	}

	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(normJSON, msg); err != nil {
		return "", nil, fmt.Errorf("codec: unmarshal %s protojson: %w", resType, err)
	}
	return resType, msg, nil
}

// MarshalJSON encodes any google/fhir R4 proto.Message (concrete or dynamic) into standard flat HL7 FHIR R4 JSON.
func MarshalJSON(resType string, msg proto.Message) ([]byte, error) {
	if msg == nil {
		return nil, errors.New("codec: nil proto message")
	}
	pm := msg.ProtoReflect()
	if resType == "" {
		resType = string(pm.Descriptor().Name())
	}
	md, ok := DescriptorByType(resType)
	if !ok {
		md = pm.Descriptor()
	}
	wire, err := proto.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("codec: marshal %s proto: %w", resType, err)
	}
	return DenormalizeProtoJSONToFHIRJSON(md, resType, wire, 0, time.Time{})
}

// UnmarshalProto decodes binary Proto3 wire bytes for resType into a dynamicpb.Message.
func UnmarshalProto(resType string, wire []byte) (*dynamicpb.Message, error) {
	md, ok := DescriptorByType(resType)
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownResourceType, resType)
	}
	msg := dynamicpb.NewMessage(md)
	if err := proto.Unmarshal(wire, msg); err != nil {
		return nil, fmt.Errorf("codec: unmarshal %s proto: %w", resType, err)
	}
	return msg, nil
}

// MarshalProto encodes a FHIR R4 proto.Message to canonical binary Proto3 wire bytes.
func MarshalProto(msg proto.Message) ([]byte, error) {
	if msg == nil {
		return nil, errors.New("codec: nil proto message")
	}
	return proto.Marshal(msg)
}

// WrapContained wraps any google/fhir R4 proto.Message (concrete or *dynamicpb.Message)
// into a *bcrpb.ContainedResource without panicking on concrete vs dynamic type differences.
func WrapContained(resType string, msg proto.Message) (*bcrpb.ContainedResource, error) {
	if msg == nil {
		return nil, errors.New("codec: nil proto message")
	}
	if resType == "" {
		resType = string(msg.ProtoReflect().Descriptor().Name())
	}
	crField := ContainedResourceFieldByType(resType)
	if crField == nil {
		return nil, fmt.Errorf("%w: %q", ErrUnknownResourceType, resType)
	}

	cr := &bcrpb.ContainedResource{}
	dst := cr.ProtoReflect().Mutable(crField).Message()
	if reflect.TypeOf(msg) == reflect.TypeOf(dst.Interface()) {
		proto.Merge(dst.Interface(), msg)
		return cr, nil
	}
	wire, err := proto.Marshal(msg)
	if err != nil {
		return nil, fmt.Errorf("codec: marshal %s for ContainedResource: %w", resType, err)
	}
	if err := proto.Unmarshal(wire, dst.Interface()); err != nil {
		return nil, fmt.Errorf("codec: unmarshal %s into ContainedResource: %w", resType, err)
	}
	return cr, nil
}

// UnwrapContained extracts the active resourceType and protoreflect.Message from cr.
func UnwrapContained(cr *bcrpb.ContainedResource) (string, protoreflect.Message, error) {
	if cr == nil {
		return "", nil, ErrEmptyContainedResource
	}
	pm := cr.ProtoReflect()
	oneofs := pm.Descriptor().Oneofs()
	for i := 0; i < oneofs.Len(); i++ {
		if fd := pm.WhichOneof(oneofs.Get(i)); fd != nil && fd.Message() != nil {
			return string(fd.Message().Name()), pm.Get(fd).Message(), nil
		}
	}
	return "", nil, ErrEmptyContainedResource
}

// ExtractIdentifierBySystem returns the trimmed value of the first Identifier on pm
// whose system equals system (supporting repeated and singular identifier fields).
func ExtractIdentifierBySystem(pm protoreflect.Message, system string) string {
	if pm == nil || !pm.IsValid() || system == "" {
		return ""
	}
	idFD := pm.Descriptor().Fields().ByName("identifier")
	if idFD == nil || !pm.Has(idFD) {
		return ""
	}
	readValue := func(item protoreflect.Message) (string, bool) {
		if item == nil || !item.IsValid() {
			return "", false
		}
		if readWrappedString(item, "system") == system {
			val := strings.TrimSpace(readWrappedString(item, "value"))
			if val != "" {
				return val, true
			}
		}
		return "", false
	}
	if idFD.IsList() {
		list := pm.Get(idFD).List()
		for i := 0; i < list.Len(); i++ {
			if val, ok := readValue(list.Get(i).Message()); ok {
				return val
			}
		}
		return ""
	}
	if idFD.Kind() == protoreflect.MessageKind {
		val, _ := readValue(pm.Get(idFD).Message())
		return val
	}
	return ""
}

func readWrappedString(pm protoreflect.Message, fieldName protoreflect.Name) string {
	fd := pm.Descriptor().Fields().ByName(fieldName)
	if fd == nil || fd.Kind() != protoreflect.MessageKind || !pm.Has(fd) {
		return ""
	}
	sub := pm.Get(fd).Message()
	valFD := sub.Descriptor().Fields().ByName("value")
	if valFD == nil || valFD.Kind() != protoreflect.StringKind {
		return ""
	}
	return sub.Get(valFD).String()
}

// ServedResourceTypes returns the sorted list of clinical/operational FHIR R4 resource types
// served by the platform FHIR API (excluding abstract base and conformance/metadata resources).
func ServedResourceTypes() []string {
	all := AllR4ResourceTypes()
	out := make([]string, 0, len(all))
	for _, rt := range all {
		if !refusedServedTypes[rt] {
			out = append(out, rt)
		}
	}
	slices.Sort(out)
	return out
}
