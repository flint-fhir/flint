package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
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

func newTxRequestParams() txRequestParams {
	return txRequestParams{
		Values:   make(map[string]string),
		Multi:    make(map[string][]string),
		Explicit: make(map[string]bool),
	}
}

func parseVersionOverrides(vals []string) map[string]string {
	if len(vals) == 0 {
		return nil
	}
	m := make(map[string]string, len(vals))
	for _, item := range vals {
		for part := range strings.SplitSeq(item, ",") {
			part = strings.TrimSpace(part)
			if part == "" {
				continue
			}
			if u, v, ok := strings.Cut(part, "|"); ok {
				u = strings.TrimSpace(u)
				v = strings.TrimSpace(v)
				if u != "" && v != "" {
					m[u] = v
				}
			}
		}
	}
	return m
}

func (s *Server) extractTerminologyRequest(r *http.Request, defaultResType string) txRequestParams {
	req := newTxRequestParams()
	if r == nil {
		return req
	}
	if al := strings.TrimSpace(r.Header.Get("Accept-Language")); al != "" {
		req.AcceptLanguage = al
	}
	for k, vals := range r.URL.Query() {
		if len(vals) > 0 {
			req.Explicit[k] = true
			req.Values[k] = strings.TrimSpace(vals[0])
			for _, v := range vals {
				trimmed := strings.TrimSpace(v)
				if trimmed != "" {
					req.Multi[k] = append(req.Multi[k], trimmed)
				}
			}
		}
	}
	if r.Method == http.MethodPost && r.Body != nil {
		bodyBytes, err := io.ReadAll(io.LimitReader(r.Body, 8*1024*1024))
		if err == nil && len(bodyBytes) > 0 {
			var root map[string]any
			if isProtoContentType(r) {
				if pm, pErr := s.protoToFHIRMapWithMeta("Parameters", bodyBytes, 0, time.Time{}); pErr == nil {
					if params, ok := pm["parameter"].([]any); ok && len(params) > 0 {
						root = pm
					}
				}
				if root == nil && defaultResType != "" {
					if rm, rErr := s.protoToFHIRMapWithMeta(defaultResType, bodyBytes, 0, time.Time{}); rErr == nil {
						root = rm
					}
				}
			} else if isXMLContentType(r) {
				root, _ = decodeXMLBodyToFHIRMap(bodyBytes)
			} else {
				_ = json.Unmarshal(bodyBytes, &root)
			}
			if root != nil {
				mergeRootIntoTxRequest(&req, root)
			}
		}
	}
	return req
}

func mergeRootIntoTxRequest(req *txRequestParams, root map[string]any) {
	if root == nil {
		return
	}
	rt, _ := root["resourceType"].(string)
	switch rt {
	case "Parameters":
		params, _ := root["parameter"].([]any)
		for _, p := range params {
			pm, ok := p.(map[string]any)
			if !ok {
				continue
			}
			name, _ := pm["name"].(string)
			name = strings.TrimSpace(name)
			if name == "" {
				continue
			}
			req.Explicit[name] = true
			for _, vk := range []string{"valueUri", "valueCanonical", "valueCode", "valueString", "valueId", "valueUrl"} {
				if sVal, ok := pm[vk].(string); ok {
					trimmed := strings.TrimSpace(sVal)
					req.Values[name] = trimmed
					if trimmed != "" {
						req.Multi[name] = append(req.Multi[name], trimmed)
						if name == "sourceCode" && req.Values["code"] == "" {
							req.Values["code"] = trimmed
						} else if name == "sourceSystem" && req.Values["system"] == "" {
							req.Values["system"] = trimmed
						}
					}
				}
			}
			switch iVal := pm["valueInteger"].(type) {
			case float64:
				sv := strconv.Itoa(int(iVal))
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			case int:
				sv := strconv.Itoa(iVal)
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			case int64:
				sv := strconv.FormatInt(iVal, 10)
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			case int32:
				sv := strconv.Itoa(int(iVal))
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			}
			if bVal, ok := pm["valueBoolean"].(bool); ok {
				sv := strconv.FormatBool(bVal)
				req.Values[name] = sv
				req.Multi[name] = append(req.Multi[name], sv)
			}
			switch name {
			case "valueSet", "conceptMap", "codeSystem":
				if resMap, ok := pm["resource"].(map[string]any); ok {
					req.InlineResource = resMap
				}
			case "tx-resource":
				if resMap, ok := pm["resource"].(map[string]any); ok {
					req.TxResources = append(req.TxResources, resMap)
				}
			case "validation":
				if resMap, ok := pm["resource"].(map[string]any); ok {
					req.Validations = append(req.Validations, resMap)
				}
			case "coding", "sourceCoding":
				if codingMap, ok := pm["valueCoding"].(map[string]any); ok {
					req.Coding = codingMap
					if sys, _ := codingMap["system"].(string); sys != "" && req.Values["system"] == "" {
						req.Values["system"] = sys
					}
					if ver, _ := codingMap["version"].(string); ver != "" && req.Values["version"] == "" {
						req.Values["version"] = ver
					}
					if code, _ := codingMap["code"].(string); code != "" && req.Values["code"] == "" {
						req.Values["code"] = code
					}
					if disp, ok := codingMap["display"].(string); ok && req.Values["display"] == "" {
						req.Values["display"] = disp
					}
				}
			case "codeableConcept", "sourceCodeableConcept":
				if ccMap, ok := pm["valueCodeableConcept"].(map[string]any); ok {
					req.CodeableConcept = ccMap
					if codings, ok := ccMap["coding"].([]any); ok && len(codings) > 0 {
						if codingMap, ok := codings[0].(map[string]any); ok {
							if sys, _ := codingMap["system"].(string); sys != "" && req.Values["system"] == "" {
								req.Values["system"] = sys
							}
							if code, _ := codingMap["code"].(string); code != "" && req.Values["code"] == "" {
								req.Values["code"] = code
							}
							if disp, _ := codingMap["display"].(string); disp != "" && req.Values["display"] == "" {
								req.Values["display"] = disp
							}
						}
					}
				}
			case "codingA", "codingB":
				if codingMap, ok := pm["valueCoding"].(map[string]any); ok {
					if name == "codingA" {
						req.CodingA = codingMap
						if code, _ := codingMap["code"].(string); code != "" && req.Values["codeA"] == "" {
							req.Values["codeA"] = code
						}
					} else {
						req.CodingB = codingMap
						if code, _ := codingMap["code"].(string); code != "" && req.Values["codeB"] == "" {
							req.Values["codeB"] = code
						}
					}
					if sys, _ := codingMap["system"].(string); sys != "" && req.Values["system"] == "" {
						req.Values["system"] = sys
					}
					if ver, _ := codingMap["version"].(string); ver != "" && req.Values["version"] == "" {
						req.Values["version"] = ver
					}
				}
			}
		}
	case "ValueSet", "ConceptMap", "CodeSystem":
		req.InlineResource = root
	}
}

func (req txRequestParams) evalContext() *txEvalContext {
	dispLang := strings.TrimSpace(req.Values["displayLanguage"])
	if dispLang == "" && req.AcceptLanguage != "" {
		// Parse Accept-Language primary subtag (ignore weights)
		first, _, _ := strings.Cut(req.AcceptLanguage, ",")
		first, _, _ = strings.Cut(first, ";")
		dispLang = strings.TrimSpace(first)
	}
	reqSupps := make([]string, 0, len(req.Multi["useSupplement"])+len(req.Multi["supplement"]))
	for _, s := range req.Multi["useSupplement"] {
		for part := range strings.SplitSeq(s, ",") {
			if t := strings.TrimSpace(part); t != "" {
				reqSupps = appendUniqueString(reqSupps, t)
			}
		}
	}
	for _, s := range req.Multi["supplement"] {
		for part := range strings.SplitSeq(s, ",") {
			if t := strings.TrimSpace(part); t != "" {
				reqSupps = appendUniqueString(reqSupps, t)
			}
		}
	}
	return &txEvalContext{
		TxResources:            req.TxResources,
		SystemVersion:          parseVersionOverrides(req.Multi["system-version"]),
		ForceSystemVersion:     parseVersionOverrides(req.Multi["force-system-version"]),
		CheckSystemVersion:     parseVersionOverrides(req.Multi["check-system-version"]),
		DefaultValueSetVersion: parseVersionOverrides(req.Multi["default-valueset-version"]),
		ValueSetVersion:        strings.TrimSpace(req.Values["valueSetVersion"]),
		DisplayLanguage:        dispLang,
		RequestedSupplements:   reqSupps,
		ContainedVS:            make(map[string]map[string]any),
		VisitedVS:              make(map[string]bool),
		DeclaredProps:          make(map[string]txDeclaredProp),
	}
}

// canonicalSplit splits a FHIR canonical reference ("url|version") into url and version.
func canonicalSplit(u string) (string, string) {
	u = strings.TrimSpace(u)
	if base, ver, ok := strings.Cut(u, "|"); ok {
		return strings.TrimSpace(base), strings.TrimSpace(ver)
	}
	return u, ""
}

// parseCodeSystemMap extracts rich metadata and hierarchical concepts from a FHIR CodeSystem resource map.
func parseCodeSystemMap(csMap map[string]any, fallbackURL string) (txCodeSystemMeta, []terminologyConcept) {
	meta := txCodeSystemMeta{
		ID:               strField(csMap, "id"),
		URL:              firstNonEmpty(strField(csMap, "url"), fallbackURL),
		Version:          strField(csMap, "version"),
		Name:             strField(csMap, "name"),
		Title:            strField(csMap, "title"),
		Status:           strField(csMap, "status"),
		StandardsStatus:  extractStandardsStatusExt(csMap),
		Language:         strField(csMap, "language"),
		Content:          strings.ToLower(strings.TrimSpace(strField(csMap, "content"))),
		HierarchyMeaning: strField(csMap, "hierarchyMeaning"),
		Supplements:      strField(csMap, "supplements"),
	}
	if expVal, ok := csMap["experimental"].(bool); ok {
		meta.Experimental = &expVal
	}
	if meta.Name == "" {
		meta.Name = meta.Title
	}
	if csVal, ok := csMap["caseSensitive"].(bool); ok {
		meta.CaseSensitive = &csVal
	}
	if rawDeclared, ok := csMap["property"].([]any); ok {
		for _, rp := range rawDeclared {
			pm, ok := rp.(map[string]any)
			if !ok {
				continue
			}
			meta.DeclaredProps = append(meta.DeclaredProps, txDeclaredProp{
				Code:        strField(pm, "code"),
				URI:         strField(pm, "uri"),
				Description: strField(pm, "description"),
				Type:        strField(pm, "type"),
			})
		}
	}

	var concepts []terminologyConcept
	childToParents := make(map[string][]string)
	parentToChildren := make(map[string][]string)

	var walk func(list []any, parentCode string)
	walk = func(list []any, parentCode string) {
		for _, item := range list {
			cm, ok := item.(map[string]any)
			if !ok {
				continue
			}
			code := strField(cm, "code")
			disp := strField(cm, "display")
			def := strField(cm, "definition")

			var parents []string
			if parentCode != "" {
				parents = append(parents, parentCode)
				parentToChildren[parentCode] = append(parentToChildren[parentCode], code)
			}

			var designations []txDesignation
			if rawDesig, ok := cm["designation"].([]any); ok {
				for _, rd := range rawDesig {
					dm, ok := rd.(map[string]any)
					if !ok {
						continue
					}
					d := txDesignation{
						Language: strField(dm, "language"),
						Value:    strField(dm, "value"),
					}
					if u, ok := dm["use"].(map[string]any); ok {
						d.Use = u
					}
					if rawDExt, ok := dm["extension"].([]any); ok {
						for _, rde := range rawDExt {
							if em, ok := rde.(map[string]any); ok {
								if !strings.Contains(strField(em, "url"), "unknown-extension") {
									d.Extensions = append(d.Extensions, em)
								}
							}
						}
					}
					if d.Value != "" {
						designations = append(designations, d)
					}
				}
			}

			var props map[string]string
			var typedProps []txPropertyValue
			var abstract, inactive bool
			var explicitNS, explicitInact, explicitDepr *bool
			var status, explicitStatus string

			if rawProps, ok := cm["property"].([]any); ok {
				for _, rp := range rawProps {
					pm, ok := rp.(map[string]any)
					if !ok {
						continue
					}
					pCode := strField(pm, "code")
					valType, rawVal, strVal := extractTypedPropertyValue(pm)
					if pCode != "" && valType != "" {
						if props == nil {
							props = make(map[string]string)
						}
						props[pCode] = strVal
						typedProps = append(typedProps, txPropertyValue{
							Code:      pCode,
							ValueType: valType,
							RawValue:  rawVal,
							StrValue:  strVal,
						})
						declURI := meta.propURI(pCode)
						pLow := strings.ToLower(pCode)
						switch {
						case pLow == "parent" || pLow == "subsumedby" || declURI == fhirConceptPropsBase+"parent":
							if strVal != "" {
								parents = appendUniqueString(parents, strVal)
								parentToChildren[strVal] = appendUniqueString(parentToChildren[strVal], code)
							}
						case pLow == "child" || declURI == fhirConceptPropsBase+"child":
							if code != "" && strVal != "" {
								childToParents[strVal] = appendUniqueString(childToParents[strVal], code)
								parentToChildren[code] = appendUniqueString(parentToChildren[code], strVal)
							}
						case declURI == fhirConceptPropsBase+"notSelectable" || (declURI == "" && (pLow == "notselectable" || pLow == "abstract")):
							if b, ok := rawVal.(bool); ok {
								bv := b
								explicitNS = &bv
								if b {
									abstract = true
								}
							}
						case declURI == fhirConceptPropsBase+"inactive" || (declURI == "" && pLow == "inactive"):
							if b, ok := rawVal.(bool); ok {
								bv := b
								explicitInact = &bv
								if b {
									inactive = true
								}
							}
						case declURI == fhirConceptPropsBase+"deprecated" || (declURI == "" && pLow == "deprecated"):
							if b, ok := rawVal.(bool); ok {
								bv := b
								explicitDepr = &bv
							}
						case declURI == fhirConceptPropsBase+"status" || (declURI == "" && pLow == "status"):
							status = strVal
							explicitStatus = strVal
							low := strings.ToLower(strVal)
							if low == "retired" || low == "inactive" {
								inactive = true
							}
						}
					}
				}
			}

			var conceptExts []map[string]any
			if rawExts, ok := cm["extension"].([]any); ok {
				for _, re := range rawExts {
					em, ok := re.(map[string]any)
					if !ok {
						continue
					}
					switch strField(em, "url") {
					case "http://hl7.org/fhir/StructureDefinition/codesystem-conceptOrder", "http://hl7.org/fhir/StructureDefinition/valueset-conceptOrder":
						var fVal float64
						switch v := em["valueInteger"].(type) {
						case float64:
							fVal = v
						case int:
							fVal = float64(v)
						}
						typedProps = append(typedProps, txPropertyValue{Code: "order", ValueType: "valueDecimal", RawValue: fVal, StrValue: strconv.FormatFloat(fVal, 'f', -1, 64), ExpandOnly: true})
					case "http://hl7.org/fhir/StructureDefinition/codesystem-label", "http://hl7.org/fhir/StructureDefinition/valueset-label":
						if lbl := strField(em, "valueString"); lbl != "" {
							typedProps = append(typedProps, txPropertyValue{Code: "label", ValueType: "valueString", RawValue: lbl, StrValue: lbl, ExpandOnly: true})
						}
					case "http://hl7.org/fhir/StructureDefinition/itemWeight":
						if wv, ok := em["valueDecimal"].(float64); ok {
							typedProps = append(typedProps, txPropertyValue{Code: "weight", ValueType: "valueDecimal", RawValue: wv, StrValue: strconv.FormatFloat(wv, 'f', -1, 64), ExpandOnly: true})
						}
					case "http://hl7.org/fhir/StructureDefinition/structuredefinition-standards-status":
						if sv := strField(em, "valueCode"); sv != "" {
							status = sv
						}
					case "http://hl7.org/fhir/StructureDefinition/rendering-style", "http://hl7.org/fhir/StructureDefinition/rendering-xhtml":
						conceptExts = append(conceptExts, em)
					}
				}
			}

			if status == "" {
				if explicitInact != nil && *explicitInact {
					status = "inactive"
					explicitStatus = "inactive"
				} else if explicitDepr != nil && *explicitDepr {
					status = "deprecated"
					explicitStatus = "deprecated"
				}
			}
			if explicitStatus == "" && status != "" {
				explicitStatus = status
			}

			if code != "" {
				concepts = append(concepts, terminologyConcept{
					System:                meta.URL,
					Version:               meta.Version,
					Code:                  code,
					Display:               disp,
					Language:              meta.Language,
					Definition:            def,
					Abstract:              abstract,
					Inactive:              inactive,
					Status:                status,
					ExplicitNotSelectable: explicitNS,
					ExplicitInactive:      explicitInact,
					ExplicitDeprecated:    explicitDepr,
					ExplicitStatus:        explicitStatus,
					TreeParent:            parentCode,
					Parents:               parents,
					Properties:            props,
					TypedProps:            typedProps,
					Designations:          designations,
					Extensions:            conceptExts,
				})
			}
			if children, ok := cm["concept"].([]any); ok {
				walk(children, code)
			}
		}
	}
	if rootConcepts, ok := csMap["concept"].([]any); ok {
		walk(rootConcepts, "")
	}
	for i := range concepts {
		if extraP, ok := childToParents[concepts[i].Code]; ok {
			for _, p := range extraP {
				concepts[i].Parents = appendUniqueString(concepts[i].Parents, p)
			}
		}
		if children, ok := parentToChildren[concepts[i].Code]; ok {
			concepts[i].ChildCodes = appendUniqueStrings(concepts[i].ChildCodes, children)
		}
	}
	return meta, concepts
}

func appendUniqueStrings(dst, items []string) []string {
	for _, it := range items {
		dst = appendUniqueString(dst, it)
	}
	return dst
}

func strField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	v, _ := m[key].(string)
	return strings.TrimSpace(v)
}

func extractTypedPropertyValue(pm map[string]any) (string, any, string) {
	for _, vk := range []string{"valueCode", "valueString", "valueUri", "valueDateTime"} {
		if sVal, ok := pm[vk].(string); ok {
			return vk, sVal, sVal
		}
	}
	if bVal, ok := pm["valueBoolean"].(bool); ok {
		return "valueBoolean", bVal, strconv.FormatBool(bVal)
	}
	switch nVal := pm["valueInteger"].(type) {
	case float64:
		return "valueInteger", int(nVal), strconv.Itoa(int(nVal))
	case int:
		return "valueInteger", nVal, strconv.Itoa(nVal)
	}
	if fVal, ok := pm["valueDecimal"].(float64); ok {
		return "valueDecimal", fVal, strconv.FormatFloat(fVal, 'f', -1, 64)
	}
	if cVal, ok := pm["valueCoding"].(map[string]any); ok {
		code := strField(cVal, "code")
		return "valueCoding", cVal, code
	}
	return "", nil, ""
}

// resolveCodeSystemFull finds a CodeSystem from inline, tx-resource, store, IG, or built-ins,
// enforces check/force version constraints, applies supplements, and returns rich metadata & concepts.
func (s *Server) resolveCodeSystemFull(ctx context.Context, tenant, csID, csURL string, inlineCS map[string]any) (txCodeSystemMeta, []terminologyConcept, *txEvalError) {
	ec := txEvalContextFrom(ctx)
	baseURL, reqVersion := canonicalSplit(csURL)

	// Apply force-system-version / system-version overrides
	if ec != nil && baseURL != "" {
		if fv := ec.ForceSystemVersion[baseURL]; fv != "" {
			reqVersion = fv
		} else if reqVersion == "" && ec.SystemVersion[baseURL] != "" {
			reqVersion = ec.SystemVersion[baseURL]
		}
	}

	var csMap map[string]any
	systemKnownOtherVer := false
	if inlineCS != nil && inlineCS["resourceType"] == "CodeSystem" {
		csMap = inlineCS
	}

	// Map well-known ID aliases whenever an explicit instance ID is given
	if csID != "" {
		builtInByID := map[string]string{
			"administrative-gender":       "http://hl7.org/fhir/administrative-gender",
			"loinc":                       "http://loinc.org",
			"snomed-ct":                   "http://snomed.info/sct",
			"sct":                         "http://snomed.info/sct",
			"snomed":                      "http://snomed.info/sct",
			"rxnorm":                      "http://www.nlm.nih.gov/research/umls/rxnorm",
			"observation-status":          "http://hl7.org/fhir/observation-status",
			"publication-status":          "http://hl7.org/fhir/publication-status",
			"condition-clinical":          "http://terminology.hl7.org/CodeSystem/condition-clinical",
			"allergyintolerance-clinical": "http://terminology.hl7.org/CodeSystem/allergyintolerance-clinical",
			"observation-category":        "http://terminology.hl7.org/CodeSystem/observation-category",
		}
		if bURL, ok := builtInByID[strings.ToLower(strings.TrimSpace(csID))]; ok {
			baseURL = bURL
		}
	}

	// Search request-scoped tx-resources
	if csMap == nil && ec != nil && len(ec.TxResources) > 0 {
		csMap = findCodeSystemInList(ec.TxResources, csID, baseURL, reqVersion)
		if csMap == nil && reqVersion != "" && baseURL != "" {
			if findCodeSystemInList(ec.TxResources, csID, baseURL, "") != nil {
				systemKnownOtherVer = true
			}
		}
	}

	// Search tenant store by explicit instance ID first
	if csMap == nil && csID != "" && s.store != nil {
		if rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "CodeSystem", csID); err == nil {
			if m, mErr := s.protoToFHIRMapWithMeta("CodeSystem", rec.ResourceProto, rec.ResVersion, rec.LastUpdated); mErr == nil {
				csMap = m
			}
		}
	}
	// Search IG repository (by instance ID first when csID is set)
	if csMap == nil && csID != "" {
		if igCS := s.lookupIGCodeSystem(csID, ""); igCS != nil {
			csMap = igCS
		}
	}
	if csMap == nil && baseURL != "" && s.store != nil {
		csMap = s.searchCodeSystemInStore(ctx, tenant, baseURL, reqVersion)
		if csMap == nil && reqVersion != "" {
			if s.searchCodeSystemInStore(ctx, tenant, baseURL, "") != nil {
				systemKnownOtherVer = true
			}
		}
	}

	// Search IG repository by canonical URL
	if csMap == nil && csURL != "" {
		if igCS := s.lookupIGCodeSystem("", csURL); igCS != nil {
			igVer := strField(igCS, "version")
			if reqVersion == "" || igVer == reqVersion {
				csMap = igCS
			} else {
				systemKnownOtherVer = true
			}
		}
	}

	if csMap != nil {
		meta, concepts := parseCodeSystemMap(csMap, baseURL)
		// Validate check-system-version if specified
		if ec != nil && meta.URL != "" {
			if chkVer := ec.CheckSystemVersion[meta.URL]; chkVer != "" && meta.Version != "" && meta.Version != chkVer {
				return txCodeSystemMeta{}, nil, &txEvalError{
					HTTPStatus:  http.StatusUnprocessableEntity,
					IssueCode:   "invalid",
					TxIssueType: "version-error",
					MessageID:   "MSG_VERSION_NO_MATCH",
					Message:     fmt.Sprintf("CodeSystem %s version %q does not match required check-system-version %q", meta.URL, meta.Version, chkVer),
				}
			}
		}
		// If a specific CodeSystem version was requested and the resolved map doesn't match
		if reqVersion != "" && meta.Version != "" && meta.Version != reqVersion {
			return txCodeSystemMeta{}, nil, &txEvalError{
				HTTPStatus:  http.StatusNotFound,
				IssueCode:   "not-found",
				TxIssueType: "not-found",
				MessageID:   "UNKNOWN_CODESYSTEM_VERSION",
				Message:     fmt.Sprintf("A definition for CodeSystem '%s' version '%s' could not be found", firstNonEmpty(meta.URL, baseURL), reqVersion),
			}
		}
		// Apply any requested CodeSystem supplements
		if ec != nil && meta.URL != "" && meta.Content != "supplement" && len(ec.RequestedSupplements) > 0 {
			var suppErr *txEvalError
			concepts, suppErr = s.applyCodeSystemSupplements(ctx, ec, meta, concepts)
			if suppErr != nil {
				return txCodeSystemMeta{}, nil, suppErr
			}
		}
		if ec != nil && meta.URL != "" {
			ec.recordUsedCodeSystem(meta.canonical())
			ec.recordDeclaredProps(meta.DeclaredProps)
			ec.recordStatusWarnings(meta.canonical(), meta.Status, meta.StandardsStatus, meta.Experimental)
			if meta.Content == "fragment" {
				ec.UsedFragments = appendUniqueString(ec.UsedFragments, meta.canonical())
			}
		}
		return meta, concepts, nil
	}

	if csDef, ok := builtInCodeSystems[baseURL]; ok {
		ver := firstNonEmpty(reqVersion, "4.0.1")
		meta := txCodeSystemMeta{
			URL:     csDef.URL,
			Version: ver,
			Name:    csDef.Name,
			Status:  "active",
			Content: "complete",
		}
		if ec != nil {
			ec.recordUsedCodeSystem(meta.canonical())
		}
		return meta, csDef.Concepts, nil
	}

	if reqVersion != "" && baseURL != "" && systemKnownOtherVer {
		return txCodeSystemMeta{}, nil, &txEvalError{
			HTTPStatus:  http.StatusNotFound,
			IssueCode:   "not-found",
			TxIssueType: "not-found",
			MessageID:   "UNKNOWN_CODESYSTEM_VERSION",
			Message:     fmt.Sprintf("A definition for CodeSystem '%s' version '%s' could not be found", baseURL, reqVersion),
		}
	}

	return txCodeSystemMeta{}, nil, &txEvalError{
		HTTPStatus:  http.StatusNotFound,
		IssueCode:   "not-found",
		TxIssueType: "not-found",
		MessageID:   "UNKNOWN_CODESYSTEM",
		Message:     fmt.Sprintf("A definition for CodeSystem '%s' could not be found, so the code cannot be validated", firstNonEmpty(csURL, csID)),
	}
}

func findCodeSystemInList(list []map[string]any, csID, baseURL, reqVersion string) map[string]any {
	var bestNoVer map[string]any
	for _, res := range list {
		if res == nil || res["resourceType"] != "CodeSystem" {
			continue
		}
		content := strings.ToLower(strField(res, "content"))
		rURL := strField(res, "url")
		rID := strField(res, "id")
		rVer := strField(res, "version")

		if content == "supplement" && csID == "" {
			continue
		}
		if csID != "" && rID == csID && baseURL == "" {
			return res
		}
		if baseURL != "" && rURL == baseURL {
			if reqVersion != "" {
				if rVer == reqVersion {
					return res
				}
				continue
			}
			bestNoVer = res
		}
	}
	return bestNoVer
}

func (s *Server) searchCodeSystemInStore(ctx context.Context, tenant, baseURL, reqVersion string) map[string]any {
	sr, err := s.store.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "CodeSystem",
		URIs:     map[string]string{"url": baseURL},
		Count:    20,
	})
	if err != nil || len(sr.Matches) == 0 {
		sr, err = s.store.Search(ctx, store.SearchParams{
			TenantID: tenant,
			ResType:  "CodeSystem",
			Tokens:   map[string]string{"url": baseURL},
			Count:    20,
		})
	}
	if err != nil || len(sr.Matches) == 0 {
		return nil
	}
	var fallback map[string]any
	for _, res := range sr.Matches {
		m, convErr := s.protoToFHIRMapWithMeta("CodeSystem", res.ResourceProto, res.ResVersion, res.LastUpdated)
		if convErr != nil {
			continue
		}
		if strings.EqualFold(strField(m, "content"), "supplement") {
			continue
		}
		mv := strField(m, "version")
		if reqVersion != "" {
			if mv == reqVersion {
				return m
			}
			continue
		}
		if fallback == nil {
			fallback = m
		}
	}
	return fallback
}

func (s *Server) applyCodeSystemSupplements(ctx context.Context, ec *txEvalContext, baseMeta txCodeSystemMeta, baseConcepts []terminologyConcept) ([]terminologyConcept, *txEvalError) {
	out := make([]terminologyConcept, len(baseConcepts))
	copy(out, baseConcepts)
	idxByCode := make(map[string]int, len(out))
	for i, c := range out {
		key := c.Code
		if !baseMeta.isCaseSensitive() {
			key = strings.ToLower(key)
		}
		idxByCode[key] = i
	}

	findSupplementResource := func(canonRef string) map[string]any {
		reqURL, reqVer := canonicalSplit(canonRef)
		var fallback map[string]any
		for _, res := range ec.TxResources {
			if res == nil || res["resourceType"] != "CodeSystem" {
				continue
			}
			if !strings.EqualFold(strField(res, "content"), "supplement") {
				continue
			}
			rURL := strField(res, "url")
			rVer := strField(res, "version")
			if rURL != reqURL {
				continue
			}
			if reqVer != "" {
				if rVer == reqVer {
					return res
				}
				continue
			}
			fallback = res
		}
		if fallback != nil {
			return fallback
		}
		if s.store != nil && reqURL != "" {
			sr, err := s.store.Search(ctx, store.SearchParams{TenantID: "default", ResType: "CodeSystem", URIs: map[string]string{"url": reqURL}, Count: 10})
			if err == nil {
				for _, match := range sr.Matches {
					if m, mErr := s.protoToFHIRMapWithMeta("CodeSystem", match.ResourceProto, match.ResVersion, match.LastUpdated); mErr == nil {
						if strings.EqualFold(strField(m, "content"), "supplement") && (reqVer == "" || strField(m, "version") == reqVer) {
							return m
						}
					}
				}
			}
		}
		return nil
	}

	applied := make(map[string]bool)
	for _, reqSupp := range ec.RequestedSupplements {
		res := findSupplementResource(reqSupp)
		if res == nil {
			return nil, &txEvalError{
				HTTPStatus:  http.StatusNotFound,
				IssueCode:   "not-found",
				TxIssueType: "not-found",
				MessageID:   "VALUESET_SUPPLEMENT_MISSING",
				Message:     fmt.Sprintf("Required supplement not found: %s", reqSupp),
			}
		}
		suppTargetURL, suppTargetVer := canonicalSplit(strField(res, "supplements"))
		if suppTargetURL != baseMeta.URL {
			continue
		}
		if suppTargetVer != "" && baseMeta.Version != "" && suppTargetVer != baseMeta.Version {
			continue
		}
		suppMeta, suppConcepts := parseCodeSystemMap(res, baseMeta.URL)
		suppCanon := suppMeta.canonical()
		if applied[suppCanon] {
			continue
		}
		applied[suppCanon] = true
		ec.UsedSupplements = appendUniqueString(ec.UsedSupplements, suppCanon)
		ec.recordDeclaredProps(suppMeta.DeclaredProps)
		for _, sc := range suppConcepts {
			key := sc.Code
			if !baseMeta.isCaseSensitive() {
				key = strings.ToLower(key)
			}
			i, exists := idxByCode[key]
			if !exists {
				continue
			}
			if sc.Display != "" && out[i].Display == "" {
				out[i].Display = sc.Display
			}
			if len(sc.Designations) > 0 {
				for _, sd := range sc.Designations {
					sdCopy := sd
					sdCopy.Source = suppCanon
					out[i].Designations = append(out[i].Designations, sdCopy)
				}
			}
			if len(sc.Extensions) > 0 {
				for _, se := range sc.Extensions {
					sURL := strField(se, "url")
					replaced := false
					for idx, existing := range out[i].Extensions {
						if strField(existing, "url") == sURL {
							out[i].Extensions[idx] = se
							replaced = true
							break
						}
					}
					if !replaced {
						out[i].Extensions = append(out[i].Extensions, se)
					}
				}
			}
			if len(sc.TypedProps) > 0 {
				for _, stp := range sc.TypedProps {
					replaced := false
					for idx, etp := range out[i].TypedProps {
						if strings.EqualFold(etp.Code, stp.Code) && (stp.Code == "order" || stp.Code == "label" || stp.Code == "weight") {
							out[i].TypedProps[idx] = stp
							replaced = true
							break
						}
					}
					if !replaced {
						out[i].TypedProps = append(out[i].TypedProps, stp)
					}
				}
				if out[i].Properties == nil {
					out[i].Properties = make(map[string]string)
				}
				for k, v := range sc.Properties {
					out[i].Properties[k] = v
				}
			}
		}
	}
	return out, nil
}
