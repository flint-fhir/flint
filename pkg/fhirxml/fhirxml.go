// Package fhirxml implements a pure-Go bidirectional codec between canonical
// HL7 FHIR R4 JSON/maps and HL7 FHIR R4 XML (application/fhir+xml).
// Re-exports github.com/flint-fhir/flint/fhirkit/xml.
package fhirxml

import fhirkitxml "github.com/flint-fhir/flint/fhirkit/xml"

const (
	// FHIRNamespace is the canonical HL7 FHIR XML namespace URI.
	FHIRNamespace = fhirkitxml.FHIRNamespace
	// XHTMLNamespace is the canonical W3C XHTML namespace URI for Narrative.div.
	XHTMLNamespace = fhirkitxml.XHTMLNamespace
)

// MarshalFHIRJSON transcodes canonical HL7 FHIR R4 JSON bytes into HL7 FHIR R4 XML bytes.
func MarshalFHIRJSON(jsonBytes []byte) ([]byte, error) {
	return fhirkitxml.MarshalFHIRJSON(jsonBytes)
}

// MarshalFHIRMap serializes an in-memory HL7 FHIR R4 resource map into HL7 FHIR R4 XML bytes.
func MarshalFHIRMap(resource map[string]any) ([]byte, error) {
	return fhirkitxml.MarshalFHIRMap(resource)
}

// UnmarshalFHIRJSON transcodes HL7 FHIR R4 XML bytes into canonical HL7 FHIR R4 JSON bytes.
func UnmarshalFHIRJSON(xmlBytes []byte) ([]byte, error) {
	return fhirkitxml.UnmarshalFHIRJSON(xmlBytes)
}

// UnmarshalFHIRMap decodes HL7 FHIR R4 XML bytes into an in-memory HL7 FHIR R4 resource map.
func UnmarshalFHIRMap(xmlBytes []byte) (map[string]any, error) {
	return fhirkitxml.UnmarshalFHIRMap(xmlBytes)
}
