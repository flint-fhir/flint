package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

const (
	txIssueTypeSystem              = "http://hl7.org/fhir/tools/CodeSystem/tx-issue-type"
	txOperationOutcomeMessageIDExt = "http://hl7.org/fhir/StructureDefinition/operationoutcome-message-id"
	r5ExtVSComposeProperty         = "http://hl7.org/fhir/5.0/StructureDefinition/extension-ValueSet.compose.property"
	r5ExtVSFilterOp                = "http://hl7.org/fhir/5.0/StructureDefinition/extension-ValueSet.compose.include.filter.op"
	r6ExtVSFilterOp                = "http://hl7.org/fhir/6.0/StructureDefinition/extension-ValueSet.compose.include.filter.op"
	r5ExtVSExpansionProperty       = "http://hl7.org/fhir/5.0/StructureDefinition/extension-ValueSet.expansion.property"
	r5ExtVSExpansionContainsProp   = "http://hl7.org/fhir/5.0/StructureDefinition/extension-ValueSet.expansion.contains.property"
	fhirConceptPropsBase           = "http://hl7.org/fhir/concept-properties#"
	hl7TermMaintInfraSystem        = "http://terminology.hl7.org/CodeSystem/hl7TermMaintInfra"
)

// txDesignation holds a single CodeSystem concept designation entry.
type txDesignation struct {
	Language   string
	Use        map[string]any
	Value      string
	Source     string
	Extensions []map[string]any
}

// txPropertyValue holds a typed CodeSystem concept property entry, preserving multi-valued properties.
type txPropertyValue struct {
	Code       string
	ValueType  string // e.g. valueCode, valueString, valueUri, valueBoolean, valueInteger, valueDecimal, valueDateTime, valueCoding
	RawValue   any
	StrValue   string
	ExpandOnly bool
}

// txDeclaredProp describes a declared CodeSystem property definition.
type txDeclaredProp struct {
	Code        string
	URI         string
	Description string
	Type        string
}

// txCodeSystemMeta holds metadata parsed from a FHIR CodeSystem resource.
type txCodeSystemMeta struct {
	ID               string
	URL              string
	Version          string
	Name             string
	Title            string
	Status           string
	StandardsStatus  string
	Experimental     *bool
	Language         string
	Content          string
	CaseSensitive    *bool
	HierarchyMeaning string
	Supplements      string
	DeclaredProps    []txDeclaredProp
}

func (m txCodeSystemMeta) propURI(code string) string {
	for _, dp := range m.DeclaredProps {
		if strings.EqualFold(dp.Code, code) {
			return dp.URI
		}
	}
	return ""
}

func (m txCodeSystemMeta) canonicalPropName(filterProp string) string {
	low := strings.ToLower(strings.TrimSpace(filterProp))
	if uri := m.propURI(filterProp); uri != "" {
		switch uri {
		case fhirConceptPropsBase + "notSelectable":
			return "notSelectable"
		case fhirConceptPropsBase + "inactive":
			return "inactive"
		case fhirConceptPropsBase + "deprecated":
			return "deprecated"
		case fhirConceptPropsBase + "status":
			return "status"
		default:
			return "custom:" + low
		}
	}
	for _, dp := range m.DeclaredProps {
		switch dp.URI {
		case fhirConceptPropsBase + "notSelectable":
			if low == "notselectable" || strings.EqualFold(dp.Code, filterProp) {
				return "notSelectable"
			}
		case fhirConceptPropsBase + "inactive":
			if low == "inactive" || strings.EqualFold(dp.Code, filterProp) {
				return "inactive"
			}
		case fhirConceptPropsBase + "deprecated":
			if low == "deprecated" || strings.EqualFold(dp.Code, filterProp) {
				return "deprecated"
			}
		case fhirConceptPropsBase + "status":
			if low == "status" || strings.EqualFold(dp.Code, filterProp) {
				return "status"
			}
		}
	}
	if low == "notselectable" {
		return "notSelectable"
	}
	return low
}

func (m txCodeSystemMeta) isCaseSensitive() bool {
	if m.CaseSensitive == nil {
		return true
	}
	return *m.CaseSensitive
}

func (m txCodeSystemMeta) canonical() string {
	if m.URL != "" && m.Version != "" {
		return m.URL + "|" + m.Version
	}
	return m.URL
}

// txValueSetMeta holds metadata parsed from a FHIR ValueSet resource.
type txValueSetMeta struct {
	ID              string
	URL             string
	Version         string
	Name            string
	Title           string
	Status          string
	StandardsStatus string
	Experimental    *bool
	Date            string
	Publisher       string
	Extensions      []any
	Compose         map[string]any
	Contained       []any
}

func (m txValueSetMeta) canonical() string {
	if m.URL != "" && m.Version != "" {
		return m.URL + "|" + m.Version
	}
	return m.URL
}

// txEvalError represents an FHIR terminology operation error mapped to HTTP status and OperationOutcome fields.
type txEvalError struct {
	HTTPStatus  int
	IssueCode   string
	TxIssueType string
	MessageID   string
	Message     string
	Location    string
	Expression  string
}

func (e *txEvalError) Error() string {
	return e.Message
}

func (e *txEvalError) toOperationOutcome() map[string]any {
	issue := map[string]any{
		"severity": "error",
		"code":     firstNonEmpty(e.IssueCode, "processing"),
	}
	if e.MessageID != "" {
		issue["extension"] = []map[string]any{
			{
				"url":         txOperationOutcomeMessageIDExt,
				"valueString": e.MessageID,
			},
		}
	}
	details := map[string]any{
		"text": e.Message,
	}
	if e.TxIssueType != "" {
		details["coding"] = []map[string]any{
			{
				"system": txIssueTypeSystem,
				"code":   e.TxIssueType,
			},
		}
	}
	issue["details"] = details
	if e.Location != "" {
		issue["location"] = []string{e.Location}
	}
	if e.Expression != "" {
		issue["expression"] = []string{e.Expression}
	}
	return map[string]any{
		"resourceType": "OperationOutcome",
		"issue":        []map[string]any{issue},
	}
}

func writeTxEvalError(w http.ResponseWriter, r *http.Request, err *txEvalError) {
	status := err.HTTPStatus
	if status == 0 {
		status = http.StatusBadRequest
	}
	out := err.toOperationOutcome()
	if okXML, _ := wantsXMLResponse(r); okXML && writeFHIRXMLMap(w, r, status, out) {
		return
	}
	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(status)
	if r == nil || r.Method != http.MethodHead {
		_ = json.NewEncoder(w).Encode(out)
	}
}

// txRequestParams holds structured request parameters parsed from URL query and/or FHIR Parameters/Resource body.
type txRequestParams struct {
	Values          map[string]string
	Multi           map[string][]string
	Explicit        map[string]bool
	InlineResource  map[string]any
	TxResources     []map[string]any
	Coding          map[string]any
	CodeableConcept map[string]any
	CodingA         map[string]any
	CodingB         map[string]any
	Validations     []map[string]any
	AcceptLanguage  string
}

type txContextKey struct{}

// txEvalContext carries request-scoped tx-resources, version overrides, and expansion trace state through context.
type txEvalContext struct {
	TxResources            []map[string]any
	SystemVersion          map[string]string
	ForceSystemVersion     map[string]string
	CheckSystemVersion     map[string]string
	DefaultValueSetVersion map[string]string
	ValueSetVersion        string
	DisplayLanguage        string
	RequestedSupplements   []string
	ContainedVS            map[string]map[string]any
	VisitedVS              map[string]bool
	UsedCodeSystems        []string
	UsedValueSets          []string
	UsedSupplements        []string
	UsedFragments          []string
	WarningDeprecated      []string
	WarningWithdrawn       []string
	WarningExperimental    []string
	WarningDraft           []string
	DeclaredProps          map[string]txDeclaredProp
	DeclaredPropOrder      []string
}

func withTxEvalContext(ctx context.Context, ec *txEvalContext) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, txContextKey{}, ec)
}

func txEvalContextFrom(ctx context.Context) *txEvalContext {
	if ctx == nil {
		return nil
	}
	ec, _ := ctx.Value(txContextKey{}).(*txEvalContext)
	return ec
}

func (ec *txEvalContext) recordDeclaredProps(props []txDeclaredProp) {
	if ec == nil || len(props) == 0 {
		return
	}
	if ec.DeclaredProps == nil {
		ec.DeclaredProps = make(map[string]txDeclaredProp)
	}
	for _, dp := range props {
		if dp.Code == "" {
			continue
		}
		if _, exists := ec.DeclaredProps[dp.Code]; !exists {
			ec.DeclaredPropOrder = append(ec.DeclaredPropOrder, dp.Code)
		}
		ec.DeclaredProps[dp.Code] = dp
	}
}

func (ec *txEvalContext) recordUsedCodeSystem(canon string) {
	if ec == nil || canon == "" {
		return
	}
	for _, existing := range ec.UsedCodeSystems {
		if existing == canon {
			return
		}
	}
	ec.UsedCodeSystems = append(ec.UsedCodeSystems, canon)
}

func (ec *txEvalContext) recordUsedValueSet(canon string) {
	if ec == nil || canon == "" {
		return
	}
	for _, existing := range ec.UsedValueSets {
		if existing == canon {
			return
		}
	}
	ec.UsedValueSets = append(ec.UsedValueSets, canon)
}

func (ec *txEvalContext) recordStatusWarnings(canon, status, stdStatus string, exp *bool) {
	if ec == nil || canon == "" {
		return
	}
	stLow := strings.ToLower(strings.TrimSpace(status))
	ssLow := strings.ToLower(strings.TrimSpace(stdStatus))
	if ssLow == "withdrawn" {
		ec.WarningWithdrawn = appendUniqueString(ec.WarningWithdrawn, canon)
	}
	if ssLow == "deprecated" || stLow == "retired" {
		ec.WarningDeprecated = appendUniqueString(ec.WarningDeprecated, canon)
	}
	if exp != nil && *exp {
		ec.WarningExperimental = appendUniqueString(ec.WarningExperimental, canon)
	}
	if stLow == "draft" || ssLow == "draft" {
		ec.WarningDraft = appendUniqueString(ec.WarningDraft, canon)
	}
}

func extractStandardsStatusExt(resMap map[string]any) string {
	rawExt, ok := resMap["extension"].([]any)
	if !ok {
		return ""
	}
	for _, re := range rawExt {
		if em, ok := re.(map[string]any); ok {
			if strField(em, "url") == "http://hl7.org/fhir/StructureDefinition/structuredefinition-standards-status" {
				if v := strField(em, "valueCode"); v != "" {
					return v
				}
			}
		}
	}
	return ""
}
