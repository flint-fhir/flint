package stream_test

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	codespb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/codes_go_proto"
	dtpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/datatypes_go_proto"
	bcrpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/bundle_and_contained_resource_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"
	"google.golang.org/protobuf/encoding/protodelim"
	"google.golang.org/protobuf/proto"

	"github.com/flint-fhir/flint/fhirkit/codec"
	"github.com/flint-fhir/flint/fhirkit/stream"
)

func TestStream_NDJSONAndProtoDelimRoundTrip_Over64KiB(t *testing.T) {
	// Include a >64 KiB Observation note to verify no bufio.Scanner 64 KiB cap exists.
	bigText := strings.Repeat("clinical-finding-", 6000) // ~102 KiB
	ndjsonInput := "\n" +
		`{"resourceType":"Patient","id":"p1","gender":"female","name":[{"family":"Lovelace","given":["Ada"]}]}` + "\n\n" +
		fmt.Sprintf(`{"resourceType":"Observation","id":"o1","status":"final","code":{"coding":[{"system":"http://loinc.org","code":"8867-4"}]},"valueString":%q}`, bigText) + "\n"

	ndReader := stream.NewNDJSONReader(strings.NewReader(ndjsonInput), 0)
	var protoBuf bytes.Buffer
	pbWriter := stream.NewProtoDelimWriter(&protoBuf)

	var count int
	for {
		resType, msg, err := ndReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("NDJSONReader.Next failed: %v", err)
		}
		count++
		if err := pbWriter.WriteResource(resType, msg); err != nil {
			t.Fatalf("ProtoDelimWriter.WriteResource(%s) failed: %v", resType, err)
		}
	}
	if count != 2 {
		t.Fatalf("expected 2 NDJSON resources, got %d", count)
	}

	// Verify protodelim wire compatibility by reading first frame with official protodelim.UnmarshalFrom.
	wireCopy := bytes.NewReader(protoBuf.Bytes())
	var firstCR bcrpb.ContainedResource
	if err := protodelim.UnmarshalFrom(wireCopy, &firstCR); err != nil {
		t.Fatalf("protodelim.UnmarshalFrom failed: %v", err)
	}
	if rt, _, err := codec.UnwrapContained(&firstCR); err != nil || rt != "Patient" {
		t.Fatalf("expected Patient from protodelim, got (%q, %v)", rt, err)
	}

	// Read all frames via ProtoDelimReader and re-emit NDJSON via NDJSONWriter.
	pbReader := stream.NewProtoDelimReader(bytes.NewReader(protoBuf.Bytes()), 0)
	var rtNDJSON bytes.Buffer
	ndWriter := stream.NewNDJSONWriter(&rtNDJSON)
	var gotTypes []string
	for {
		rt, wire, err := pbReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("ProtoDelimReader.Next failed: %v", err)
		}
		gotTypes = append(gotTypes, rt)
		msg, err := codec.UnmarshalProto(rt, wire)
		if err != nil {
			t.Fatal(err)
		}
		if err := ndWriter.Write(rt, msg); err != nil {
			t.Fatal(err)
		}
	}
	if len(gotTypes) != 2 || gotTypes[0] != "Patient" || gotTypes[1] != "Observation" {
		t.Fatalf("unexpected frame types: %v", gotTypes)
	}
	if !strings.Contains(rtNDJSON.String(), bigText) {
		t.Fatalf("round-tripped NDJSON lost >64 KiB payload")
	}
}

func TestStream_BoundsAndTruncatedFrames(t *testing.T) {
	// NDJSON line exceeding maxRecordBytes returns ErrRecordTooLarge.
	bigLine := fmt.Sprintf(`{"resourceType":"Patient","id":"p1","name":[{"family":%q}]}`, strings.Repeat("X", 2048))
	r := stream.NewNDJSONReader(strings.NewReader(bigLine), 512)
	if _, _, err := r.Next(); !errors.Is(err, stream.ErrRecordTooLarge) {
		t.Fatalf("expected ErrRecordTooLarge for NDJSON, got %v", err)
	}

	// ProtoDelimReader rejects declared size > maxRecordBytes before allocating.
	var hugeHeader [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(hugeHeader[:], 1<<40)
	prHuge := stream.NewProtoDelimReader(bytes.NewReader(hugeHeader[:n]), 1024)
	if _, err := prHuge.NextContained(); !errors.Is(err, stream.ErrRecordTooLarge) {
		t.Fatalf("expected ErrRecordTooLarge for huge varint, got %v", err)
	}

	// Truncated frame payload returns io.ErrUnexpectedEOF.
	var trunc bytes.Buffer
	m := binary.PutUvarint(hugeHeader[:], 20)
	trunc.Write(hugeHeader[:m])
	trunc.WriteString("short")
	prTrunc := stream.NewProtoDelimReader(&trunc, 1024)
	if _, err := prTrunc.NextContained(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected io.ErrUnexpectedEOF, got %v", err)
	}

	// Large declared frame (8 MiB, under DefaultMaxRecordBytes) with short payload returns io.ErrUnexpectedEOF without eager OOM.
	var largeTrunc bytes.Buffer
	k := binary.PutUvarint(hugeHeader[:], 8*1024*1024)
	largeTrunc.Write(hugeHeader[:k])
	largeTrunc.WriteString("tiny")
	prLargeTrunc := stream.NewProtoDelimReader(&largeTrunc, 0)
	if _, err := prLargeTrunc.NextContained(); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("expected io.ErrUnexpectedEOF for large truncated frame, got %v", err)
	}

	// WriteContained(nil) returns an error.
	var sink bytes.Buffer
	if err := stream.NewProtoDelimWriter(&sink).WriteContained(nil); err == nil {
		t.Fatal("expected error for WriteContained(nil)")
	}

	// NDJSONReader.NextContained round-trip and clean EOF.
	ndc := stream.NewNDJSONReaderWithType(strings.NewReader("{\"resourceType\":\"Patient\",\"id\":\"c1\"}\r\n"), "Patient", 0)
	cr, err := ndc.NextContained()
	if err != nil {
		t.Fatalf("NextContained failed: %v", err)
	}
	if rt, _, err := codec.UnwrapContained(cr); err != nil || rt != "Patient" {
		t.Fatalf("unexpected NextContained result: (%q, %v)", rt, err)
	}
	if _, err := ndc.NextContained(); !errors.Is(err, io.EOF) {
		t.Fatalf("expected io.EOF from NextContained, got %v", err)
	}
}

func TestStream_SplitBundle(t *testing.T) {
	bundle := &bcrpb.Bundle{
		Type: &bcrpb.Bundle_TypeCode{Value: codespb.BundleTypeCode_TRANSACTION},
	}
	for i := 0; i < 5; i++ {
		pat := &patpb.Patient{
			Id: &dtpb.Id{Value: fmt.Sprintf("pat-%d", i)},
			Name: []*dtpb.HumanName{{
				Family: &dtpb.String{Value: strings.Repeat("F", 100)},
			}},
		}
		cr, err := codec.WrapContained("Patient", pat)
		if err != nil {
			t.Fatal(err)
		}
		bundle.Entry = append(bundle.Entry, &bcrpb.Bundle_Entry{
			Resource: cr,
		})
	}

	// Split by maxEntries=2
	chunks, err := stream.SplitBundle(bundle, 2, 0)
	if err != nil {
		t.Fatalf("SplitBundle(maxEntries=2) failed: %v", err)
	}
	if len(chunks) != 3 || len(chunks[0].Entry) != 2 || len(chunks[1].Entry) != 2 || len(chunks[2].Entry) != 1 {
		t.Fatalf("unexpected chunk entry counts: %d", len(chunks))
	}
	for _, ch := range chunks {
		if ch.GetType().GetValue() != codespb.BundleTypeCode_TRANSACTION {
			t.Fatalf("chunk lost Bundle.Type: %v", ch.GetType())
		}
	}

	// Split by maxBytes allowing 2 entries per chunk
	twoEntrySize := proto.Size(&bcrpb.Bundle{
		Type:  bundle.Type,
		Entry: bundle.Entry[:2],
	})
	byBytes, err := stream.SplitBundle(bundle, 0, twoEntrySize)
	if err != nil {
		t.Fatalf("SplitBundle(maxBytes) failed: %v", err)
	}
	if len(byBytes) != 3 {
		t.Fatalf("expected 3 byte-bounded chunks, got %d", len(byBytes))
	}
	for i, ch := range byBytes {
		if proto.Size(ch) > twoEntrySize {
			t.Fatalf("chunk %d size %d > %d", i, proto.Size(ch), twoEntrySize)
		}
	}

	// Single entry exceeding maxBytes returns ErrRecordTooLarge.
	if _, err := stream.SplitBundle(bundle, 0, 10); !errors.Is(err, stream.ErrRecordTooLarge) {
		t.Fatalf("expected ErrRecordTooLarge, got %v", err)
	}

	// Nil and empty bundle edge cases.
	if _, err := stream.SplitBundle(nil, 2, 0); err == nil {
		t.Fatal("expected error for SplitBundle(nil)")
	}
	emptyChunks, err := stream.SplitBundle(&bcrpb.Bundle{Type: bundle.Type}, 2, 1024)
	if err != nil || len(emptyChunks) != 1 || len(emptyChunks[0].Entry) != 0 {
		t.Fatalf("unexpected empty SplitBundle result: (%d, %v)", len(emptyChunks), err)
	}
}
