// Package fhirxml implements a pure-Go bidirectional codec between canonical
// HL7 FHIR R4 JSON/maps and HL7 FHIR R4 XML (application/fhir+xml), driven by
// google/fhir R4 protobuf descriptors across all ~146 official resource types.
package fhirxml

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strings"
	"sync"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

const (
	// FHIRNamespace is the canonical HL7 FHIR XML namespace URI.
	FHIRNamespace = "http://hl7.org/fhir"
	// XHTMLNamespace is the canonical W3C XHTML namespace URI for Narrative.div.
	XHTMLNamespace = "http://www.w3.org/1999/xhtml"
	// xmlSchemaInstanceNamespace is the W3C XML Schema instance namespace (xsi:schemaLocation).
	xmlSchemaInstanceNamespace = "http://www.w3.org/2001/XMLSchema-instance"

	maxXMLDepth = 64
)

var (
	decimalSyntaxRe = regexp.MustCompile(`^-?(0|[1-9][0-9]*)(\.[0-9]+)?([eE][+-]?[0-9]+)?$`)
	integerSyntaxRe = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)
	posIntSyntaxRe  = regexp.MustCompile(`^\+?[1-9][0-9]*$`)
	uIntSyntaxRe    = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)

	cachedDescOnce sync.Once
	cachedExtDesc  protoreflect.MessageDescriptor
	cachedStrDesc  protoreflect.MessageDescriptor
)

func initCachedDescriptors() {
	cachedDescOnce.Do(func() {
		if patMD := codec.AllR4ResourceDescriptors()["Patient"]; patMD != nil {
			if extFD := patMD.Fields().ByName("extension"); extFD != nil {
				cachedExtDesc = extFD.Message()
			}
			if idFD := patMD.Fields().ByName("id"); idFD != nil {
				if idExtFD := idFD.Message().Fields().ByName("id"); idExtFD != nil {
					cachedStrDesc = idExtFD.Message()
				}
			}
		}
	})
}

func extensionDescriptor() protoreflect.MessageDescriptor {
	initCachedDescriptors()
	return cachedExtDesc
}

func stringWrapperDescriptor() protoreflect.MessageDescriptor {
	initCachedDescriptors()
	return cachedStrDesc
}

// MarshalFHIRJSON transcodes canonical HL7 FHIR R4 JSON bytes into HL7 FHIR R4 XML bytes.
// Uses json.Decoder.UseNumber() so exact FHIR Decimal trailing zeroes (e.g. 98.60) are preserved.
func MarshalFHIRJSON(jsonBytes []byte) ([]byte, error) {
	trimmed := bytes.TrimSpace(jsonBytes)
	if len(trimmed) == 0 {
		return nil, errors.New("empty FHIR JSON payload")
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	var root map[string]any
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("invalid FHIR JSON: %w", err)
	}
	if dec.More() {
		return nil, errors.New("unexpected trailing data after root FHIR JSON object")
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return nil, errors.New("unexpected trailing token after root FHIR JSON object")
	}
	return MarshalFHIRMap(root)
}

// MarshalFHIRMap serializes an in-memory HL7 FHIR R4 resource map into HL7 FHIR R4 XML bytes.
func MarshalFHIRMap(resource map[string]any) ([]byte, error) {
	if len(resource) == 0 {
		return nil, errors.New("empty FHIR resource map")
	}
	resType, _ := resource["resourceType"].(string)
	resType = strings.TrimSpace(resType)
	if resType == "" {
		return nil, errors.New("missing required resourceType in FHIR resource")
	}
	if !isValidXMLIdent(resType) {
		return nil, fmt.Errorf("invalid FHIR resourceType %q", resType)
	}

	md := codec.AllR4ResourceDescriptors()[resType]
	var buf bytes.Buffer
	buf.Grow(512)
	buf.WriteString(xml.Header)
	if err := writeResourceElement(&buf, resType, md, resource, true, 0); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// UnmarshalFHIRJSON transcodes HL7 FHIR R4 XML bytes into canonical HL7 FHIR R4 JSON bytes,
// preserving exact Decimal precision and rejecting DTD/DOCTYPE/ENTITY payloads.
func UnmarshalFHIRJSON(xmlBytes []byte) ([]byte, error) {
	m, err := unmarshalXMLInternal(xmlBytes, true)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return nil, fmt.Errorf("marshal FHIR JSON: %w", err)
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// UnmarshalFHIRMap decodes HL7 FHIR R4 XML bytes into an in-memory HL7 FHIR R4 resource map
// matching standard encoding/json Go types (float64 numbers, bool booleans, string strings).
func UnmarshalFHIRMap(xmlBytes []byte) (map[string]any, error) {
	return unmarshalXMLInternal(xmlBytes, false)
}
