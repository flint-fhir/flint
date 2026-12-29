package hl7v2_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/flint-fhir/flint/pkg/hl7v2"
)

func TestWave1HL7v2RejectsMultiplePIDSegments(t *testing.T) {
	raw := "MSH|^~\\&|SND|FAC|RCV|FAC|20260101120000||ORU^R01|MSG-MULTI-PID|P|2.5.1\r" +
		"PID|1||MRN-1^^^FAC^MR||Doe^Alice||19800101|F\r" +
		"OBR|1|O1|F1|2345-7^Glucose^LN\r" +
		"OBX|1|NM|2345-7^Glucose^LN||95|mg/dL\r" +
		"PID|2||MRN-2^^^FAC^MR||Smith^Bob||19750202|M\r" +
		"OBR|2|O2|F2|2345-7^Glucose^LN\r" +
		"OBX|2|NM|2345-7^Glucose^LN||250|mg/dL\r"

	msg, err := hl7v2.Parse(raw)
	require.NoError(t, err)

	_, err = hl7v2.MapToFHIRBundle(msg, hl7v2.MapOptions{})
	require.ErrorIs(t, err, hl7v2.ErrMultiplePIDSegments)
}
