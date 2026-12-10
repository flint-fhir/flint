package validation

import fhirkitval "github.com/flint-fhir/flint/fhirkit/validation"

// IssueSeverity indicates how serious the validation issue is.
type IssueSeverity = fhirkitval.IssueSeverity

const (
	SeverityFatal       = fhirkitval.SeverityFatal
	SeverityError       = fhirkitval.SeverityError
	SeverityWarning     = fhirkitval.SeverityWarning
	SeverityInformation = fhirkitval.SeverityInformation
)

// IssueCode provides a categorized classification of the validation failure.
type IssueCode = fhirkitval.IssueCode

const (
	CodeStructure     = fhirkitval.CodeStructure
	CodeRequired      = fhirkitval.CodeRequired
	CodeValue         = fhirkitval.CodeValue
	CodeInvalid       = fhirkitval.CodeInvalid
	CodeInvariant     = fhirkitval.CodeInvariant
	CodeNotSupported  = fhirkitval.CodeNotSupported
	CodeInformational = fhirkitval.CodeInformational
)

// Issue represents an individual finding from the validation process.
type Issue = fhirkitval.Issue

// Outcome represents the full validation result containing one or more issues.
type Outcome = fhirkitval.Outcome

// NewOutcome creates an empty Outcome.
func NewOutcome() *Outcome {
	return fhirkitval.NewOutcome()
}
