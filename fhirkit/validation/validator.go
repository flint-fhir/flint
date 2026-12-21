package validation

import (
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// Validator validates FHIR resources against StructureDefinitions and ValueSets.
type Validator interface {
	ValidateJSON(expectedResType string, rawJSON []byte) *Outcome
	ValidateResource(expectedResType string, resMap map[string]any) *Outcome
}

// ProfileValidator extends Validator with US Core / StructureDefinition profile and mode validation.
type ProfileValidator interface {
	Validator
	ValidateJSONWithProfiles(expectedResType string, rawJSON []byte, profiles []string, mode string) *Outcome
	ValidateResourceWithProfiles(expectedResType string, resMap map[string]any, profiles []string, mode string) *Outcome
}

// Options configures validation strictness.
type Options struct {
	DisallowUnknownFields   bool // If true, undeclared elements cause validation errors
	EnforceRequiredElements bool // If true, 1..1 minimum cardinality fields are mandatory
	EnforceValueSets        bool // If true, required ValueSet code bindings are enforced
	EnforcePrimitiveFormats bool // If true, id, date, dateTime, and instant formats are verified
}

// DefaultOptions returns standard production-grade validation options.
func DefaultOptions() Options {
	return Options{
		DisallowUnknownFields:   true,
		EnforceRequiredElements: true,
		EnforceValueSets:        true,
		EnforcePrimitiveFormats: true,
	}
}

// Engine implements the Validator interface.
type Engine struct {
	schemas               map[string]ResourceSchema
	opts                  Options
	customMu              sync.RWMutex
	customProfiles        map[string]map[string]any
	fhirPathEval          func(root map[string]any, expr string) []any
	valueSetValidator     func(vsCanonical, system, code string) (knownVS bool, valid bool)
	customProfileResolver func(profile string) map[string]any
}

// NewEngine creates a new validation engine with default Big 5 schemas.
func NewEngine(opts Options) *Engine {
	return &Engine{
		schemas:        DefaultSchemas(),
		opts:           opts,
		customProfiles: make(map[string]map[string]any),
	}
}

// SetFHIRPathEvaluator configures an optional HL7 FHIRPath R4 evaluator used to
// evaluate StructureDefinition constraint.expression invariants during validation.
func (e *Engine) SetFHIRPathEvaluator(fn func(root map[string]any, expr string) []any) {
	e.customMu.Lock()
	defer e.customMu.Unlock()
	e.fhirPathEval = fn
}

// SetValueSetValidator configures an optional terminology resolver used to enforce
// StructureDefinition ElementDefinition.binding (strength=="required") against
// IG-loaded, stored, or built-in ValueSets.
func (e *Engine) SetValueSetValidator(fn func(vsCanonical, system, code string) (knownVS bool, valid bool)) {
	e.customMu.Lock()
	defer e.customMu.Unlock()
	e.valueSetValidator = fn
}

// SetCustomProfileResolver configures an optional cluster-aware fallback resolver
// invoked when a custom StructureDefinition profile URL/ID is not yet cached locally.
func (e *Engine) SetCustomProfileResolver(fn func(profile string) map[string]any) {
	e.customMu.Lock()
	defer e.customMu.Unlock()
	e.customProfileResolver = fn
}

// RegisterStructureDefinition registers a custom HL7 FHIR R4 StructureDefinition
// resource map (by canonical url, versioned url|version, and/or id) for runtime profile validation.
func (e *Engine) RegisterStructureDefinition(sdMap map[string]any) {
	if e == nil || sdMap == nil {
		return
	}
	e.customMu.Lock()
	defer e.customMu.Unlock()
	if e.customProfiles == nil {
		e.customProfiles = make(map[string]map[string]any)
	}
	u := strings.TrimSpace(extractStringOrWrapped(sdMap["url"]))
	ver := strings.TrimSpace(extractStringOrWrapped(sdMap["version"]))
	if u != "" {
		e.customProfiles[u] = sdMap
		if ver != "" && !strings.Contains(u, "|") {
			e.customProfiles[u+"|"+ver] = sdMap
		}
	}
	if id := strings.TrimSpace(extractStringOrWrapped(sdMap["id"])); id != "" {
		e.customProfiles["StructureDefinition/"+id] = sdMap
		e.customProfiles[id] = sdMap
	}
}

// RegisterStructureDefinitionJSON parses and registers a custom HL7 FHIR R4
// StructureDefinition JSON document for runtime profile validation.
func (e *Engine) RegisterStructureDefinitionJSON(rawJSON []byte) error {
	var sdMap map[string]any
	if err := json.Unmarshal(rawJSON, &sdMap); err != nil {
		return fmt.Errorf("unmarshal StructureDefinition JSON: %w", err)
	}
	e.RegisterStructureDefinition(sdMap)
	return nil
}

func (e *Engine) lookupCustomStructureDefinition(profile string) (map[string]any, bool) {
	if e == nil {
		return nil, false
	}
	profile = strings.TrimSpace(profile)
	if profile == "" {
		return nil, false
	}
	if sd, ok := e.lookupCachedCustomStructureDefinition(profile); ok {
		return sd, true
	}
	e.customMu.RLock()
	resolver := e.customProfileResolver
	e.customMu.RUnlock()
	if resolver != nil {
		if resolved := resolver(profile); resolved != nil {
			e.RegisterStructureDefinition(resolved)
			if sd, ok := e.lookupCachedCustomStructureDefinition(profile); ok {
				return sd, true
			}
			return resolved, true
		}
	}
	return nil, false
}

func (e *Engine) lookupCachedCustomStructureDefinition(profile string) (map[string]any, bool) {
	e.customMu.RLock()
	defer e.customMu.RUnlock()
	if e.customProfiles == nil {
		return nil, false
	}
	if sd, ok := e.customProfiles[profile]; ok {
		return sd, true
	}
	if pipeIdx := strings.IndexByte(profile, '|'); pipeIdx != -1 {
		baseProf := strings.TrimSpace(profile[:pipeIdx])
		reqVer := strings.TrimSpace(profile[pipeIdx+1:])
		if sd, ok := e.customProfiles[baseProf]; ok {
			sdVer := strings.TrimSpace(extractStringOrWrapped(sd["version"]))
			if sdVer == "" || sdVer == reqVer {
				return sd, true
			}
		}
	}
	return nil, false
}

// RegisterSchema registers or overrides a ResourceSchema in the engine.
func (e *Engine) RegisterSchema(schema ResourceSchema) {
	e.schemas[schema.ResourceType] = schema
}

// ValidateJSON validates a raw JSON byte slice for a given FHIR resource type.
func (e *Engine) ValidateJSON(expectedResType string, rawJSON []byte) *Outcome {
	outcome := NewOutcome()

	if len(rawJSON) == 0 {
		outcome.AddError(CodeStructure, "Payload body is empty")
		return outcome
	}

	var resMap map[string]any
	if err := json.Unmarshal(rawJSON, &resMap); err != nil {
		outcome.AddError(CodeStructure, fmt.Sprintf("Malformed FHIR JSON: %v", err))
		return outcome
	}

	return e.ValidateResource(expectedResType, resMap)
}

// ValidateResource validates an unmarshaled JSON map.
func (e *Engine) ValidateResource(expectedResType string, resMap map[string]any) *Outcome {
	outcome := NewOutcome()

	// 1. Verify resourceType
	rawType, ok := resMap["resourceType"]
	if !ok || rawType == nil {
		outcome.AddError(CodeRequired, "Missing 'resourceType' in resource object", expectedResType)
		return outcome
	}

	resTypeStr, ok := rawType.(string)
	if !ok || resTypeStr == "" {
		outcome.AddError(CodeStructure, "'resourceType' must be a non-empty string", expectedResType)
		return outcome
	}

	if expectedResType != "" && resTypeStr != expectedResType {
		outcome.AddError(CodeInvariant,
			fmt.Sprintf("Resource type %q does not match expected endpoint type %q", resTypeStr, expectedResType),
			resTypeStr+".resourceType")
		return outcome
	}

	// 2. Lookup Schema
	schema, ok := e.schemas[resTypeStr]
	if !ok {
		// If unknown resource type
		outcome.AddWarning(CodeNotSupported,
			fmt.Sprintf("Resource type %q is not registered for full StructureDefinition validation", resTypeStr),
			resTypeStr)
		return outcome
	}

	// 3. Disallow unknown fields
	if e.opts.DisallowUnknownFields {
		for key := range resMap {
			cleanKey := strings.TrimPrefix(key, "_")
			if !schema.AllowedFields[cleanKey] {
				outcome.AddError(CodeStructure,
					fmt.Sprintf("Unrecognized element %q for resource %s", key, resTypeStr),
					resTypeStr+"."+key)
			}
		}
	}

	// 3b. Enforce polymorphic choice[x] mutual exclusion on top-level elements
	validateChoiceGroupMutualExclusion(resTypeStr, schema.ChoiceGroups, resMap, outcome)

	// 4. Required elements check (1..1 min cardinality)
	if e.opts.EnforceRequiredElements {
		for _, reqField := range schema.RequiredFields {
			val, present := resMap[reqField]
			if !present || val == nil || isEmptyValue(val) {
				switch reqField {
				case "class":
					val, present = resMap["classValue"]
				case "medication":
					if v, ok := resMap["medicationCodeableConcept"]; ok && v != nil && !isEmptyValue(v) {
						val, present = v, true
					} else if v, ok := resMap["medicationReference"]; ok && v != nil && !isEmptyValue(v) {
						val, present = v, true
					}
				case "occurrence":
					if v, ok := resMap["occurrenceDateTime"]; ok && v != nil && !isEmptyValue(v) {
						val, present = v, true
					} else if v, ok := resMap["occurrenceString"]; ok && v != nil && !isEmptyValue(v) {
						val, present = v, true
					}
				}
			}
			if !present || val == nil || isEmptyValue(val) {
				outcome.AddError(CodeRequired,
					fmt.Sprintf("Missing required element %q on %s", reqField, resTypeStr),
					resTypeStr+"."+reqField)
			}
		}
	}

	// 5. Primitive type format checks
	if e.opts.EnforcePrimitiveFormats {
		e.validatePrimitiveFormats(resTypeStr, schema, resMap, outcome)
	}

	// 6. ValueSet code bindings check
	if e.opts.EnforceValueSets {
		e.validateCodeBindings(resTypeStr, schema, resMap, outcome)
	}

	// 7. Recursive BackboneElement, complex datatype, and embedded ContainedResource validation
	e.validateNestedChildren(resTypeStr, schema.ChildDescriptors, resMap, outcome, 0)

	// 8. Core HL7 FHIR R4 cross-element invariants (obs-6, obs-7, pat-1, dom-3, bdl-3)
	e.validateR4CoreInvariants(resTypeStr, resMap, outcome)

	// 9. Enforce any custom StructureDefinition profiles declared in meta.profile
	if metaMap, ok := resMap["meta"].(map[string]any); ok {
		if profArr, ok := metaMap["profile"].([]any); ok {
			for _, item := range profArr {
				rawProf := strings.TrimSpace(extractStringOrWrapped(item))
				if rawProf == "" {
					continue
				}
				if sdMap, ok := e.lookupCustomStructureDefinition(rawProf); ok {
					e.validateAgainstCustomStructureDefinition(rawProf, sdMap, resTypeStr, resMap, outcome)
				}
			}
		}
	}

	return outcome
}

func (e *Engine) validatePrimitiveFormats(resType string, schema ResourceSchema, resMap map[string]any, outcome *Outcome) {
	// id format
	if idVal, ok := resMap["id"]; ok && idVal != nil {
		idStr := extractStringOrWrapped(idVal)
		if idStr != "" && !IDRegex.MatchString(idStr) {
			outcome.AddError(CodeValue,
				fmt.Sprintf("Invalid resource id format %q (must match regex %s)", idStr, IDRegex.String()),
				resType+".id")
		}
	}

	checkedDate := make(map[string]bool)
	for dField := range schema.DateFields {
		checkedDate[dField] = true
		if dVal, ok := resMap[dField]; ok && dVal != nil {
			dStr := extractStringOrWrapped(dVal)
			if dStr != "" && !DateRegex.MatchString(dStr) {
				outcome.AddError(CodeValue,
					fmt.Sprintf("Invalid %s format %q (must be YYYY, YYYY-MM, or YYYY-MM-DD)", dField, dStr),
					resType+"."+dField)
			}
		}
	}
	if !checkedDate["birthDate"] {
		if bVal, ok := resMap["birthDate"]; ok && bVal != nil {
			bStr := extractStringOrWrapped(bVal)
			if bStr != "" && !DateRegex.MatchString(bStr) {
				outcome.AddError(CodeValue,
					fmt.Sprintf("Invalid birthDate format %q (must be YYYY, YYYY-MM, or YYYY-MM-DD)", bStr),
					resType+".birthDate")
			}
		}
	}

	checkedDateTime := make(map[string]bool)
	for dtField := range schema.DateTimeFields {
		checkedDateTime[dtField] = true
		if dtVal, ok := resMap[dtField]; ok && dtVal != nil {
			dtStr := extractStringOrWrapped(dtVal)
			if dtStr != "" && !DateTimeRegex.MatchString(dtStr) {
				outcome.AddError(CodeValue,
					fmt.Sprintf("Invalid %s format %q", dtField, dtStr),
					resType+"."+dtField)
			}
		}
	}
	for _, dtField := range []string{"effectiveDateTime", "authoredOn", "recordedDate", "occurrenceDateTime", "performedDateTime", "receivedTime"} {
		if checkedDateTime[dtField] {
			continue
		}
		if dtVal, ok := resMap[dtField]; ok && dtVal != nil {
			dtStr := extractStringOrWrapped(dtVal)
			if dtStr != "" && !DateTimeRegex.MatchString(dtStr) {
				outcome.AddError(CodeValue,
					fmt.Sprintf("Invalid %s format %q", dtField, dtStr),
					resType+"."+dtField)
			}
		}
	}

	checkedInstant := make(map[string]bool)
	for instField := range schema.InstantFields {
		checkedInstant[instField] = true
		if instVal, ok := resMap[instField]; ok && instVal != nil {
			instStr := extractStringOrWrapped(instVal)
			if instStr != "" && !InstantRegex.MatchString(instStr) {
				outcome.AddError(CodeValue,
					fmt.Sprintf("Invalid %s instant format %q (requires full timestamp with timezone)", instField, instStr),
					resType+"."+instField)
			}
		}
	}
	if !checkedInstant["issued"] {
		if instVal, ok := resMap["issued"]; ok && instVal != nil {
			instStr := extractStringOrWrapped(instVal)
			if instStr != "" && !InstantRegex.MatchString(instStr) {
				outcome.AddError(CodeValue,
					fmt.Sprintf("Invalid issued instant format %q (requires full timestamp with timezone)", instStr),
					resType+".issued")
			}
		}
	}
}

func isValidCodeInSet(validCodes map[string]bool, code string) bool {
	if validCodes[code] {
		return true
	}
	normalized := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
	return validCodes[normalized]
}

func (e *Engine) validateCodeBindings(resType string, schema ResourceSchema, resMap map[string]any, outcome *Outcome) {
	for field, validCodes := range schema.CodeBindings {
		val, present := resMap[field]
		if !present || val == nil {
			continue
		}

		path := resType + "." + field
		uri := schema.ValueSetURIs[field]

		switch v := val.(type) {
		case string:
			if !isValidCodeInSet(validCodes, v) {
				outcome.AddError(CodeInvalid,
					fmt.Sprintf("Code %q is not in required ValueSet %s", v, uri),
					path)
			}
		case map[string]any:
			// Check protojson wrapped value: {"value": "male"} or {"value": "MALE"}
			if wrappedVal, ok := v["value"].(string); ok {
				if !isValidCodeInSet(validCodes, wrappedVal) {
					outcome.AddError(CodeInvalid,
						fmt.Sprintf("Code %q is not in required ValueSet %s", wrappedVal, uri),
						path)
				}
				continue
			}
			// Handle CodeableConcept with coding array
			if codingList, ok := v["coding"].([]any); ok && len(codingList) > 0 {
				foundValid := false
				for _, cItem := range codingList {
					if cMap, ok := cItem.(map[string]any); ok {
						codeStr := extractStringOrWrapped(cMap["code"])
						if codeStr != "" && isValidCodeInSet(validCodes, codeStr) {
							foundValid = true
							break
						}
					}
				}
				if !foundValid {
					outcome.AddError(CodeInvalid,
						fmt.Sprintf("None of the provided codings match required ValueSet %s", uri),
						path)
				}
			} else {
				codeStr := extractStringOrWrapped(v["code"])
				if codeStr != "" && !isValidCodeInSet(validCodes, codeStr) {
					outcome.AddError(CodeInvalid,
						fmt.Sprintf("Code %q is not in required ValueSet %s", codeStr, uri),
						path)
				}
			}
		}
	}
}

func extractStringOrWrapped(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	if m, ok := v.(map[string]any); ok {
		if s, ok := m["value"].(string); ok {
			return s
		}
	}
	return ""
}

func isEmptyValue(v any) bool {
	switch val := v.(type) {
	case string:
		return val == ""
	case []any:
		return len(val) == 0
	case map[string]any:
		return len(val) == 0
	default:
		return false
	}
}

var (
	nestedDetailsMu    sync.RWMutex
	nestedDetailsCache = make(map[protoreflect.FullName]protoSchemaDetails)
)

func validateChoiceGroupMutualExclusion(
	elementPath string,
	choiceGroups map[string][]string,
	elemMap map[string]any,
	outcome *Outcome,
) {
	if len(choiceGroups) == 0 || len(elemMap) == 0 {
		return
	}
	for baseGroup, candidates := range choiceGroups {
		var present []string
		for _, cand := range candidates {
			v, hasV := elemMap[cand]
			ext, hasExt := elemMap["_"+cand]
			if (hasV && v != nil) || (hasExt && ext != nil) {
				present = append(present, cand)
			}
		}
		if len(present) > 1 {
			outcome.AddError(CodeStructure,
				fmt.Sprintf("Polymorphic choice element %s.%s[x] cannot specify multiple types simultaneously (%s)",
					elementPath, baseGroup, strings.Join(present, ", ")),
				fmt.Sprintf("%s.%s[x]", elementPath, baseGroup))
		}
	}
}

func cachedProtoSchemaDetails(md protoreflect.MessageDescriptor) protoSchemaDetails {
	if md == nil {
		return protoSchemaDetails{}
	}
	fn := md.FullName()
	nestedDetailsMu.RLock()
	det, ok := nestedDetailsCache[fn]
	nestedDetailsMu.RUnlock()
	if ok {
		return det
	}
	det = deriveProtoSchemaDetails(md)
	nestedDetailsMu.Lock()
	nestedDetailsCache[fn] = det
	nestedDetailsMu.Unlock()
	return det
}

func (e *Engine) validateNestedChildren(
	parentPath string,
	childDescs map[string]protoreflect.MessageDescriptor,
	parentMap map[string]any,
	outcome *Outcome,
	depth int,
) {
	if depth > 6 || len(childDescs) == 0 {
		return
	}
	for key, val := range parentMap {
		if val == nil {
			continue
		}
		cleanKey := strings.TrimPrefix(key, "_")
		childMD, ok := childDescs[cleanKey]
		if !ok || childMD == nil {
			continue
		}
		fieldPath := parentPath + "." + key
		if string(childMD.FullName()) == "google.fhir.r4.core.ContainedResource" || string(childMD.FullName()) == "google.protobuf.Any" {
			// Skip full resource schema check on PATCH entry payloads inside Bundles
			if reqMap, hasReq := parentMap["request"].(map[string]any); hasReq {
				if strings.EqualFold(extractStringOrWrapped(reqMap["method"]), "PATCH") {
					continue
				}
			}
			switch v := val.(type) {
			case map[string]any:
				e.validateEmbeddedResource(fieldPath, v, outcome)
			case []any:
				for idx, item := range v {
					if itemMap, ok := item.(map[string]any); ok {
						e.validateEmbeddedResource(fmt.Sprintf("%s[%d]", fieldPath, idx), itemMap, outcome)
					}
				}
			}
			continue
		}

		switch v := val.(type) {
		case map[string]any:
			e.validateComplexElement(fieldPath, childMD, v, outcome, depth+1)
		case []any:
			for idx, item := range v {
				if itemMap, ok := item.(map[string]any); ok {
					e.validateComplexElement(fmt.Sprintf("%s[%d]", fieldPath, idx), childMD, itemMap, outcome, depth+1)
				}
			}
		}
	}
}

func (e *Engine) validateEmbeddedResource(fieldPath string, resMap map[string]any, outcome *Outcome) {
	subOutcome := e.ValidateResource("", resMap)
	for _, iss := range subOutcome.Issues {
		exprs := make([]string, 0, len(iss.Expression))
		for _, ex := range iss.Expression {
			if dotIdx := strings.IndexByte(ex, '.'); dotIdx != -1 {
				exprs = append(exprs, fieldPath+ex[dotIdx:])
			} else {
				exprs = append(exprs, fieldPath)
			}
		}
		if len(exprs) == 0 {
			exprs = []string{fieldPath}
		}
		outcome.Issues = append(outcome.Issues, Issue{
			Severity:    iss.Severity,
			Code:        iss.Code,
			Diagnostics: iss.Diagnostics,
			Expression:  exprs,
		})
	}
}

func (e *Engine) validateComplexElement(
	elementPath string,
	md protoreflect.MessageDescriptor,
	elemMap map[string]any,
	outcome *Outcome,
	depth int,
) {
	if md == nil || depth > 6 {
		return
	}
	det := cachedProtoSchemaDetails(md)

	validateChoiceGroupMutualExclusion(elementPath, det.choiceGroups, elemMap, outcome)

	if e.opts.DisallowUnknownFields {
		for key := range elemMap {
			cleanKey := strings.TrimPrefix(key, "_")
			if !det.allowedFields[cleanKey] {
				outcome.AddError(CodeStructure,
					fmt.Sprintf("Unrecognized nested element %q at %s", key, elementPath),
					elementPath+"."+key)
			}
		}
	}

	if e.opts.EnforcePrimitiveFormats {
		for dField := range det.dateFields {
			if dVal, ok := elemMap[dField]; ok && dVal != nil {
				dStr := extractStringOrWrapped(dVal)
				if dStr != "" && !DateRegex.MatchString(dStr) {
					outcome.AddError(CodeValue,
						fmt.Sprintf("Invalid %s format %q at %s.%s (must be YYYY, YYYY-MM, or YYYY-MM-DD)", dField, dStr, elementPath, dField),
						elementPath+"."+dField)
				}
			}
		}
		for dtField := range det.dateTimeFields {
			if dtVal, ok := elemMap[dtField]; ok && dtVal != nil {
				dtStr := extractStringOrWrapped(dtVal)
				if dtStr != "" && !DateTimeRegex.MatchString(dtStr) {
					outcome.AddError(CodeValue,
						fmt.Sprintf("Invalid %s format %q at %s.%s", dtField, dtStr, elementPath, dtField),
						elementPath+"."+dtField)
				}
			}
		}
		for instField := range det.instantFields {
			if instVal, ok := elemMap[instField]; ok && instVal != nil {
				instStr := extractStringOrWrapped(instVal)
				if instStr != "" && !InstantRegex.MatchString(instStr) {
					outcome.AddError(CodeValue,
						fmt.Sprintf("Invalid %s instant format %q at %s.%s (requires full timestamp with timezone)", instField, instStr, elementPath, instField),
						elementPath+"."+instField)
				}
			}
		}
	}

	e.validateNestedChildren(elementPath, det.childDescriptors, elemMap, outcome, depth)
}
