package codec_test

import (
	"encoding/json"
	"slices"
	"testing"

	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"
	"google.golang.org/protobuf/proto"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

func TestCodec_JSONProtoAndContainedRoundTrip(t *testing.T) {
	rawPatient := []byte(`{
		"resourceType": "Patient",
		"id": "pat-codec-1",
		"active": true,
		"gender": "female",
		"birthDate": "1990-05-15",
		"identifier": [
			{"system": "http://hospital.example.org/mrn", "value": "MRN-100"},
			{"system": "urn:azra:apid", "value": "apid-999"}
		],
		"name": [{"family": "Curie", "given": ["Marie"]}]
	}`)

	resType, dynMsg, err := codec.UnmarshalJSON("", rawPatient)
	if err != nil {
		t.Fatalf("UnmarshalJSON failed: %v", err)
	}
	if resType != "Patient" {
		t.Fatalf("resType = %q, want Patient", resType)
	}
	if got := codec.ExtractIdentifierBySystem(dynMsg.ProtoReflect(), "urn:azra:apid"); got != "apid-999" {
		t.Fatalf("ExtractIdentifierBySystem(urn:azra:apid) = %q, want apid-999", got)
	}
	if got := codec.ExtractIdentifierBySystem(dynMsg.ProtoReflect(), "urn:missing"); got != "" {
		t.Fatalf("ExtractIdentifierBySystem(missing) = %q, want empty", got)
	}

	// Dynamic message -> binary Proto3 -> UnmarshalProto -> ContainedResource -> Unwrap -> MarshalJSON
	wire, err := codec.MarshalProto(dynMsg)
	if err != nil {
		t.Fatalf("MarshalProto failed: %v", err)
	}
	reloaded, err := codec.UnmarshalProto("Patient", wire)
	if err != nil {
		t.Fatalf("UnmarshalProto failed: %v", err)
	}
	cr, err := codec.WrapContained("Patient", reloaded)
	if err != nil {
		t.Fatalf("WrapContained(dynamicpb) failed: %v", err)
	}
	gotType, unwrapped, err := codec.UnwrapContained(cr)
	if err != nil {
		t.Fatalf("UnwrapContained failed: %v", err)
	}
	if gotType != "Patient" {
		t.Fatalf("UnwrapContained type = %q, want Patient", gotType)
	}
	if got := codec.ExtractIdentifierBySystem(unwrapped, "http://hospital.example.org/mrn"); got != "MRN-100" {
		t.Fatalf("ExtractIdentifierBySystem(mrn) = %q, want MRN-100", got)
	}

	// Concrete proto -> WrapContained
	concrete := &patpb.Patient{}
	if err := proto.Unmarshal(wire, concrete); err != nil {
		t.Fatalf("proto.Unmarshal concrete Patient failed: %v", err)
	}
	crConcrete, err := codec.WrapContained("", concrete)
	if err != nil {
		t.Fatalf("WrapContained(concrete) failed: %v", err)
	}
	if cType, _, err := codec.UnwrapContained(crConcrete); err != nil || cType != "Patient" {
		t.Fatalf("UnwrapContained(concrete) = (%q, %v)", cType, err)
	}

	rtJSON, err := codec.MarshalJSON("Patient", dynMsg)
	if err != nil {
		t.Fatalf("MarshalJSON failed: %v", err)
	}
	var m map[string]any
	if err := json.Unmarshal(rtJSON, &m); err != nil {
		t.Fatalf("json.Unmarshal failed: %v", err)
	}
	if m["resourceType"] != "Patient" || m["id"] != "pat-codec-1" || m["birthDate"] != "1990-05-15" {
		t.Fatalf("unexpected round-trip JSON: %+v", m)
	}
}

func TestCodec_ServedResourceTypesAndErrors(t *testing.T) {
	served := codec.ServedResourceTypes()
	if len(served) < 100 {
		t.Fatalf("expected >100 served resource types, got %d", len(served))
	}
	if !slices.Contains(served, "Patient") || !slices.Contains(served, "Observation") {
		t.Fatalf("served list missing Patient/Observation")
	}
	for _, refused := range []string{"StructureDefinition", "CapabilityStatement", "AuditEvent", "ValueSet"} {
		if slices.Contains(served, refused) {
			t.Errorf("ServedResourceTypes must exclude %q", refused)
		}
	}

	if _, _, err := codec.UnmarshalJSON("Patient", []byte(`{"resourceType":"Observation"}`)); err == nil {
		t.Fatalf("expected error on resourceType mismatch")
	}
	if _, _, err := codec.UnmarshalJSON("", []byte(`{"resourceType":"FakeResource"}`)); err == nil {
		t.Fatalf("expected error on unknown resourceType")
	}
	if _, err := codec.UnmarshalProto("FakeResource", []byte{1, 2}); err == nil {
		t.Fatalf("expected error on unknown UnmarshalProto resourceType")
	}
	if _, _, err := codec.UnwrapContained(nil); err == nil {
		t.Fatalf("expected error on nil ContainedResource")
	}
}

func TestCodec_OpenAPISchema(t *testing.T) {
	md, ok := codec.DescriptorByType("Observation")
	if !ok {
		t.Fatal("DescriptorByType(Observation) not found")
	}
	schema := codec.ProtoDescriptorToOpenAPISchema("Observation", md, []string{"status", "code"})
	props, ok := schema["properties"].(map[string]any)
	if !ok {
		t.Fatal("missing properties")
	}
	if _, ok := props["valueQuantity"]; !ok {
		t.Fatal("expected flattened choice[x] valueQuantity property")
	}
	if _, ok := props["status"]; !ok {
		t.Fatal("expected status property")
	}
}
