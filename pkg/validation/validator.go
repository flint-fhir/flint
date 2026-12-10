package validation

import fhirkitval "github.com/flint-fhir/flint/fhirkit/validation"

// Validator validates FHIR resources against StructureDefinitions and ValueSets.
type Validator = fhirkitval.Validator

// ProfileValidator extends Validator with US Core / StructureDefinition profile and mode validation.
type ProfileValidator = fhirkitval.ProfileValidator

// Options configures validation strictness.
type Options = fhirkitval.Options

// DefaultOptions returns standard production-grade validation options.
func DefaultOptions() Options {
	return fhirkitval.DefaultOptions()
}

// Engine implements the Validator interface.
type Engine = fhirkitval.Engine

// NewEngine creates a new validation engine with default Big 5 schemas.
func NewEngine(opts Options) *Engine {
	return fhirkitval.NewEngine(opts)
}
