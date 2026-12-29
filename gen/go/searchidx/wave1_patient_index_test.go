package searchidx

import (
	"testing"

	"github.com/google/fhir/go/proto/google/fhir/proto/r4/core/codes_go_proto"
	"github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	patient_go_proto "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"
)

func TestWave1PatientSearchIndexDeceasedFalseAndTelecomValue(t *testing.T) {
	pat := &patient_go_proto.Patient{
		Id: &datatypes_go_proto.Id{Value: "pat-1"},
		Deceased: &patient_go_proto.Patient_DeceasedX{
			Choice: &patient_go_proto.Patient_DeceasedX_Boolean{
				Boolean: &datatypes_go_proto.Boolean{Value: false},
			},
		},
		Telecom: []*datatypes_go_proto.ContactPoint{
			{
				System: &datatypes_go_proto.ContactPoint_SystemCode{
					Value: codes_go_proto.ContactPointSystemCode_PHONE,
				},
				Value: &datatypes_go_proto.String{Value: "555-0199"},
			},
			{
				System: &datatypes_go_proto.ContactPoint_SystemCode{
					Value: codes_go_proto.ContactPointSystemCode_EMAIL,
				},
				Value: &datatypes_go_proto.String{Value: "alice@example.org"},
			},
		},
	}

	idx := ExtractPatientIndexes("t1", pat)

	var gotDeceased []string
	var gotTelecom []string
	for _, tok := range idx.Tokens {
		switch tok.SpName {
		case "deceased":
			gotDeceased = append(gotDeceased, tok.SpValue)
		case "telecom":
			gotTelecom = append(gotTelecom, tok.SpValue)
		}
	}

	if len(gotDeceased) != 1 || gotDeceased[0] != "false" {
		t.Fatalf("expected deceased=[\"false\"], got %q", gotDeceased)
	}
	if len(gotTelecom) != 2 || gotTelecom[0] != "555-0199" || gotTelecom[1] != "alice@example.org" {
		t.Fatalf("expected telecom=[\"555-0199\" \"alice@example.org\"], got %q", gotTelecom)
	}
}
