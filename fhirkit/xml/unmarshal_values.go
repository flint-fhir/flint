package fhirxml

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func decodePrimitiveElement(
	dec *xml.Decoder,
	elemName string,
	attrs []xml.Attr,
	primMD protoreflect.MessageDescriptor,
	depth int,
	useJSONNumber bool,
) (any, map[string]any, bool, error) {
	var rawVal string
	var hasVal bool
	var idAttr string

	for _, a := range attrs {
		if isIgnoredXMLNSAttr(a) {
			continue
		}
		if a.Name.Space != "" {
			return nil, nil, false, fmt.Errorf("unexpected namespaced attribute %s:%s on <%s>", a.Name.Space, a.Name.Local, elemName)
		}
		switch a.Name.Local {
		case "value":
			if a.Value == "" {
				return nil, nil, false, fmt.Errorf("empty value attribute on primitive element <%s>", elemName)
			}
			rawVal = a.Value
			hasVal = true
		case "id":
			if a.Value == "" {
				return nil, nil, false, fmt.Errorf("empty id attribute on primitive element <%s>", elemName)
			}
			idAttr = a.Value
		default:
			return nil, nil, false, fmt.Errorf("unexpected XML attribute %q on primitive element <%s>", a.Name.Local, elemName)
		}
	}

	var exts []any
	extDesc := extensionDescriptor()
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, nil, false, fmt.Errorf("malformed XML inside <%s>: %w", elemName, err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			return nil, nil, false, errors.New("XML DTD/DOCTYPE/ENTITY directives are forbidden")
		case xml.Comment, xml.ProcInst:
			continue
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return nil, nil, false, fmt.Errorf("unexpected character data inside primitive <%s>; use value=\"...\" attribute", elemName)
			}
		case xml.StartElement:
			if t.Name.Local != "extension" || (t.Name.Space != "" && t.Name.Space != FHIRNamespace) {
				return nil, nil, false, fmt.Errorf("unexpected child element <%s> inside primitive <%s>", t.Name.Local, elemName)
			}
			em, err := decodeComplexElement(dec, "extension", t.Attr, extDesc, depth+1, useJSONNumber)
			if err != nil {
				return nil, nil, false, err
			}
			exts = append(exts, em)
		case xml.EndElement:
			if !hasVal && idAttr == "" && len(exts) == 0 {
				return nil, nil, false, fmt.Errorf("empty FHIR XML primitive element <%s> must have value, id, or extension", elemName)
			}
			var typedVal any
			if hasVal {
				var convErr error
				typedVal, convErr = parseTypedPrimitiveValue(elemName, rawVal, primMD, useJSONNumber)
				if convErr != nil {
					return nil, nil, false, convErr
				}
			}
			var extOut map[string]any
			if idAttr != "" || len(exts) > 0 {
				extOut = make(map[string]any)
				if idAttr != "" {
					extOut["id"] = idAttr
				}
				if len(exts) > 0 {
					extOut["extension"] = exts
				}
			}
			return typedVal, extOut, hasVal, nil
		}
	}
}

func parseTypedPrimitiveValue(elemName, raw string, primMD protoreflect.MessageDescriptor, useJSONNumber bool) (any, error) {
	if primMD == nil {
		return raw, nil
	}
	switch string(primMD.FullName()) {
	case "google.fhir.r4.core.Boolean":
		switch raw {
		case "true":
			return true, nil
		case "false":
			return false, nil
		default:
			return nil, fmt.Errorf("invalid FHIR boolean value %q on <%s>", raw, elemName)
		}

	case "google.fhir.r4.core.Integer":
		if !integerSyntaxRe.MatchString(raw) {
			return nil, fmt.Errorf("invalid FHIR integer value %q on <%s>", raw, elemName)
		}
		n, err := strconv.ParseInt(raw, 10, 32)
		if err != nil {
			return nil, fmt.Errorf("FHIR integer overflow %q on <%s>: %w", raw, elemName, err)
		}
		if useJSONNumber {
			return json.Number(raw), nil
		}
		return float64(n), nil

	case "google.fhir.r4.core.PositiveInt":
		if !posIntSyntaxRe.MatchString(raw) {
			return nil, fmt.Errorf("invalid FHIR positiveInt value %q on <%s>", raw, elemName)
		}
		cleaned := strings.TrimPrefix(raw, "+")
		n, err := strconv.ParseInt(cleaned, 10, 32)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("FHIR positiveInt out of range %q on <%s>", raw, elemName)
		}
		if useJSONNumber {
			return json.Number(cleaned), nil
		}
		return float64(n), nil

	case "google.fhir.r4.core.UnsignedInt":
		if !uIntSyntaxRe.MatchString(raw) {
			return nil, fmt.Errorf("invalid FHIR unsignedInt value %q on <%s>", raw, elemName)
		}
		n, err := strconv.ParseInt(raw, 10, 32)
		if err != nil || n < 0 {
			return nil, fmt.Errorf("FHIR unsignedInt out of range %q on <%s>", raw, elemName)
		}
		if useJSONNumber {
			return json.Number(raw), nil
		}
		return float64(n), nil

	case "google.fhir.r4.core.Decimal":
		if !decimalSyntaxRe.MatchString(raw) {
			return nil, fmt.Errorf("invalid FHIR decimal value %q on <%s>", raw, elemName)
		}
		f, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return nil, fmt.Errorf("FHIR decimal out of range %q on <%s>: %w", raw, elemName, err)
		}
		if useJSONNumber {
			return json.Number(raw), nil
		}
		return f, nil

	default:
		return raw, nil
	}
}

func decodeComplexElement(
	dec *xml.Decoder,
	elemName string,
	attrs []xml.Attr,
	subMD protoreflect.MessageDescriptor,
	depth int,
	useJSONNumber bool,
) (map[string]any, error) {
	isExt := isExtensionMessage(subMD) || elemName == "extension" || elemName == "modifierExtension"
	var idAttr, urlAttr string
	var hasURL bool

	for _, a := range attrs {
		if isIgnoredXMLNSAttr(a) {
			continue
		}
		if a.Name.Space != "" {
			return nil, fmt.Errorf("unexpected namespaced attribute %s:%s on <%s>", a.Name.Space, a.Name.Local, elemName)
		}
		switch a.Name.Local {
		case "id":
			if a.Value == "" {
				return nil, fmt.Errorf("empty id attribute on element <%s>", elemName)
			}
			idAttr = a.Value
		case "url":
			if !isExt {
				return nil, fmt.Errorf("unexpected url attribute on non-extension element <%s>", elemName)
			}
			if a.Value == "" {
				return nil, fmt.Errorf("empty url attribute on extension element <%s>", elemName)
			}
			urlAttr = a.Value
			hasURL = true
		default:
			return nil, fmt.Errorf("unexpected XML attribute %q on element <%s>", a.Name.Local, elemName)
		}
	}

	effectiveMD := subMD
	if isExt && effectiveMD == nil {
		effectiveMD = extensionDescriptor()
	}

	m, err := decodeMessageChildren(dec, effectiveMD, false, depth, useJSONNumber)
	if err != nil {
		return nil, err
	}
	if idAttr != "" {
		m["id"] = idAttr
	}
	if hasURL {
		m["url"] = urlAttr
	}
	if len(m) == 0 {
		return nil, fmt.Errorf("empty FHIR XML element <%s> must have value, id, url, or child elements", elemName)
	}
	return m, nil
}

func decodeUntypedChildElement(
	dec *xml.Decoder,
	elemName string,
	attrs []xml.Attr,
	parent map[string]any,
	untypedPrimKeys *[]string,
	untypedPrimVals map[string][]any,
	untypedPrimExts map[string][]any,
	untypedKinds map[string]string,
	depth int,
	useJSONNumber bool,
) error {
	if elemName == "contained" {
		inlineRes, err := decodeInlineResourceWrapper(dec, elemName, attrs, depth, useJSONNumber)
		if err != nil {
			return err
		}
		arr, _ := parent[elemName].([]any)
		parent[elemName] = append(arr, inlineRes)
		return nil
	}
	if elemName == "extension" || elemName == "modifierExtension" {
		em, err := decodeComplexElement(dec, elemName, attrs, extensionDescriptor(), depth, useJSONNumber)
		if err != nil {
			return err
		}
		arr, _ := parent[elemName].([]any)
		parent[elemName] = append(arr, em)
		return nil
	}

	if hasAttr(attrs, "value") {
		if prev := untypedKinds[elemName]; prev != "" && prev != "primitive" {
			return fmt.Errorf("conflicting primitive and complex XML representations for <%s>", elemName)
		}
		untypedKinds[elemName] = "primitive"
		val, extMap, hasVal, err := decodePrimitiveElement(dec, elemName, attrs, nil, depth, useJSONNumber)
		if err != nil {
			return err
		}
		if _, seen := untypedPrimVals[elemName]; !seen {
			*untypedPrimKeys = append(*untypedPrimKeys, elemName)
		}
		if hasVal {
			untypedPrimVals[elemName] = append(untypedPrimVals[elemName], val)
		} else {
			untypedPrimVals[elemName] = append(untypedPrimVals[elemName], nil)
		}
		if len(extMap) > 0 {
			untypedPrimExts[elemName] = append(untypedPrimExts[elemName], extMap)
		} else {
			untypedPrimExts[elemName] = append(untypedPrimExts[elemName], nil)
		}
		return nil
	}

	if prev := untypedKinds[elemName]; prev != "" && prev != "complex" {
		return fmt.Errorf("conflicting primitive and complex XML representations for <%s>", elemName)
	}
	untypedKinds[elemName] = "complex"

	if (elemName == "resource" || elemName == "outcome") && !hasAttr(attrs, "id") {
		inlineRes, err := decodeInlineResourceWrapper(dec, elemName, attrs, depth, useJSONNumber)
		if err != nil {
			return err
		}
		if _, exists := parent[elemName]; exists {
			return fmt.Errorf("duplicate inline resource element <%s>", elemName)
		}
		parent[elemName] = inlineRes
		return nil
	}

	m, err := decodeComplexElement(dec, elemName, attrs, nil, depth, useJSONNumber)
	if err != nil {
		return err
	}
	appendOrSetUntyped(parent, elemName, m)
	return nil
}

func appendOrSetUntyped(parent map[string]any, key string, val any) {
	existing, exists := parent[key]
	if !exists {
		parent[key] = val
		return
	}
	if arr, ok := existing.([]any); ok {
		parent[key] = append(arr, val)
		return
	}
	parent[key] = []any{existing, val}
}

func readRawXHTMLDiv(dec *xml.Decoder, rootStart xml.StartElement, depth int) (string, error) {
	if depth > maxXMLDepth {
		return "", fmt.Errorf("maximum XHTML nesting depth (%d) exceeded", maxXMLDepth)
	}
	var buf bytes.Buffer
	writeXHTMLStartTag(&buf, rootStart, true)

	curDepth := 1
	for curDepth > 0 {
		tok, err := dec.Token()
		if err != nil {
			return "", fmt.Errorf("malformed XHTML inside Narrative <div>: %w", err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			return "", errors.New("XML DTD/DOCTYPE/ENTITY directives inside Narrative <div> are forbidden")
		case xml.Comment, xml.ProcInst:
			continue
		case xml.CharData:
			writeEscapedXHTMLText(&buf, t)
		case xml.StartElement:
			curDepth++
			if depth+curDepth > maxXMLDepth {
				return "", fmt.Errorf("maximum XHTML nesting depth (%d) exceeded", maxXMLDepth)
			}
			if !isValidXMLIdent(t.Name.Local) {
				return "", fmt.Errorf("invalid XHTML tag <%s>", t.Name.Local)
			}
			writeXHTMLStartTag(&buf, t, false)
		case xml.EndElement:
			buf.WriteString("</")
			buf.WriteString(t.Name.Local)
			buf.WriteByte('>')
			curDepth--
		}
	}
	return buf.String(), nil
}

func writeXHTMLStartTag(buf *bytes.Buffer, start xml.StartElement, isRootDiv bool) {
	buf.WriteByte('<')
	buf.WriteString(start.Name.Local)
	if isRootDiv {
		buf.WriteString(` xmlns="`)
		buf.WriteString(XHTMLNamespace)
		buf.WriteByte('"')
	}
	for _, a := range start.Attr {
		if a.Name.Local == "xmlns" || a.Name.Space == "xmlns" {
			continue
		}
		if isRootDiv && a.Name.Space == xmlSchemaInstanceNamespace {
			continue
		}
		if !isValidXMLIdent(a.Name.Local) {
			continue
		}
		buf.WriteByte(' ')
		buf.WriteString(a.Name.Local)
		buf.WriteString(`="`)
		writeEscapedAttr(buf, a.Value)
		buf.WriteByte('"')
	}
	buf.WriteByte('>')
}
