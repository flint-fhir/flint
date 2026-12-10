// Package fhirutil provides nil-safe accessors for google/fhir R4 proto types.
// Re-exports github.com/flint-fhir/flint/fhirkit/codec.
package fhirutil

import (
	"time"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

// StringValue safely extracts the string value from a google/fhir proto String message.
func StringValue(s interface{ GetValue() string }) string {
	return codec.StringValue(s)
}

// StringValues extracts string values from a slice of google/fhir proto String messages.
func StringValues[T interface{ GetValue() string }](ss []T) []string {
	return codec.StringValues(ss)
}

// NormalizeString lowercases and trims whitespace for search index storage.
func NormalizeString(s string) string {
	return codec.NormalizeString(s)
}

// FHIRDateToTime converts a FHIR date string (YYYY, YYYY-MM, or YYYY-MM-DD) to time.Time.
func FHIRDateToTime(dateStr string) time.Time {
	return codec.FHIRDateToTime(dateStr)
}
