package fhirxml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/flint-fhir/flint/fhirkit/codec"
	"google.golang.org/protobuf/reflect/protoreflect"
)

// =============================================================================
// XML -> FHIR JSON / Map Unmarshaler
// =============================================================================

func unmarshalXMLInternal(xmlBytes []byte, useJSONNumber bool) (map[string]any, error) {
	trimmed := bytes.TrimPrefix(xmlBytes, []byte("\xef\xbb\xbf"))
	trimmed = bytes.TrimSpace(trimmed)
	if len(trimmed) == 0 {
		return nil, errors.New("empty FHIR XML payload")
	}

	dec := xml.NewDecoder(bytes.NewReader(trimmed))
	dec.Strict = true

	tok, err := nextRootToken(dec)
	if err != nil {
		if errors.Is(err, io.EOF) {
			return nil, errors.New("empty FHIR XML document")
		}
		return nil, err
	}
	start, ok := tok.(xml.StartElement)
	if !ok {
		return nil, errors.New("expected root XML element")
	}

	if start.Name.Space != "" && start.Name.Space != FHIRNamespace {
		return nil, fmt.Errorf("invalid root XML namespace %q; expected %q", start.Name.Space, FHIRNamespace)
	}
	resType := start.Name.Local
	if !isValidXMLIdent(resType) {
		return nil, fmt.Errorf("invalid root FHIR resourceType %q", resType)
	}
	if err := validateResourceRootAttrs(start.Attr); err != nil {
		return nil, err
	}

	md := codec.AllR4ResourceDescriptors()[resType]
	rootMap, err := decodeMessageChildren(dec, md, true, 1, useJSONNumber)
	if err != nil {
		return nil, err
	}
	rootMap["resourceType"] = resType

	// Verify no trailing root elements or directives after root closing tag.
	for {
		tailTok, tailErr := dec.Token()
		if errors.Is(tailErr, io.EOF) {
			break
		}
		if tailErr != nil {
			return nil, fmt.Errorf("invalid trailing XML content: %w", tailErr)
		}
		switch t := tailTok.(type) {
		case xml.Directive:
			return nil, errors.New("XML DTD/DOCTYPE/ENTITY directives are forbidden")
		case xml.StartElement:
			return nil, fmt.Errorf("unexpected second root XML element <%s>", t.Name.Local)
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return nil, errors.New("unexpected trailing character data after root XML element")
			}
		}
	}

	return rootMap, nil
}

func nextRootToken(dec *xml.Decoder) (xml.Token, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("malformed XML: %w", err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			return nil, errors.New("XML DTD/DOCTYPE/ENTITY directives are forbidden")
		case xml.Comment, xml.ProcInst:
			continue
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return nil, errors.New("unexpected character data before root XML element")
			}
		case xml.StartElement:
			return xml.CopyToken(t), nil
		default:
			return nil, errors.New("unexpected XML token before root element")
		}
	}
}

func nextNonTriviaToken(dec *xml.Decoder) (xml.Token, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		switch t := tok.(type) {
		case xml.Directive:
			return nil, errors.New("XML DTD/DOCTYPE/ENTITY directives are forbidden")
		case xml.Comment, xml.ProcInst:
			continue
		case xml.CharData:
			if strings.TrimSpace(string(t)) == "" {
				continue
			}
			return xml.CopyToken(t), nil
		default:
			return xml.CopyToken(t), nil
		}
	}
}

type resolvedXMLField struct {
	jsonKey          string
	choiceGroup      string
	subMD            protoreflect.MessageDescriptor
	isList           bool
	isInlineResource bool
	isPrimitive      bool
	known            bool
}

func resolveXMLChildField(md protoreflect.MessageDescriptor, childName string) resolvedXMLField {
	if md == nil {
		return resolvedXMLField{jsonKey: childName}
	}

	if string(md.FullName()) == "google.fhir.r4.core.Reference" && childName == "reference" {
		return resolvedXMLField{
			jsonKey:     "reference",
			subMD:       stringWrapperDescriptor(),
			isPrimitive: true,
			known:       true,
		}
	}

	fields := md.Fields()
	if fd := findXMLFieldDescriptor(fields, childName); fd != nil {
		if fd.Kind() == protoreflect.MessageKind && fd.Message().Oneofs().ByName("choice") != nil {
			// A bare choice base name (e.g. <value> instead of <valueString>) is not a direct FHIR element.
			return resolvedXMLField{jsonKey: childName}
		}
		var subMD protoreflect.MessageDescriptor
		var isInline, isPrim bool
		if fd.Kind() == protoreflect.MessageKind {
			subMD = fd.Message()
			fullName := string(subMD.FullName())
			isInline = fullName == "google.fhir.r4.core.ContainedResource" || fullName == "google.protobuf.Any"
			isPrim = isPrimitiveWrapperDescriptor(subMD)
		}
		return resolvedXMLField{
			jsonKey:          fhirElementName(fd),
			subMD:            subMD,
			isList:           fd.IsList(),
			isInlineResource: isInline,
			isPrimitive:      isPrim,
			known:            true,
		}
	}

	// Check FHIR choice[x] fields on md.
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		if fd.Kind() != protoreflect.MessageKind || fd.Message().Oneofs().ByName("choice") == nil {
			continue
		}
		prefix := fd.JSONName()
		if !strings.HasPrefix(childName, prefix) || len(childName) <= len(prefix) {
			continue
		}
		suffix := childName[len(prefix):]
		if suffix[0] < 'A' || suffix[0] > 'Z' {
			continue
		}
		choiceFieldJSON := strings.ToLower(suffix[:1]) + suffix[1:]
		choiceFields := fd.Message().Oneofs().ByName("choice").Fields()
		subFD := findXMLFieldDescriptor(choiceFields, choiceFieldJSON)
		if subFD == nil && choiceFieldJSON == "string" {
			subFD = findXMLFieldDescriptor(choiceFields, "stringValue")
		}
		if subFD != nil && subFD.Kind() == protoreflect.MessageKind {
			subMD := subFD.Message()
			return resolvedXMLField{
				jsonKey:     childName,
				choiceGroup: prefix,
				subMD:       subMD,
				isList:      false,
				isPrimitive: isPrimitiveWrapperDescriptor(subMD),
				known:       true,
			}
		}
	}

	return resolvedXMLField{jsonKey: childName}
}

func decodeMessageChildren(
	dec *xml.Decoder,
	md protoreflect.MessageDescriptor,
	isResource bool,
	depth int,
	useJSONNumber bool,
) (map[string]any, error) {
	if depth > maxXMLDepth {
		return nil, fmt.Errorf("maximum FHIR XML nesting depth (%d) exceeded", maxXMLDepth)
	}

	out := make(map[string]any)
	var primListKeys []string
	primListVals := make(map[string][]any)
	primListExts := make(map[string][]any)
	var untypedPrimKeys []string
	untypedPrimVals := make(map[string][]any)
	untypedPrimExts := make(map[string][]any)
	untypedKinds := make(map[string]string)
	seenScalars := make(map[string]bool)
	seenChoices := make(map[string]string)

	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("malformed XML: %w", err)
		}

		switch t := tok.(type) {
		case xml.Directive:
			return nil, errors.New("XML DTD/DOCTYPE/ENTITY directives are forbidden")
		case xml.Comment, xml.ProcInst:
			continue
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return nil, errors.New("unexpected character data inside FHIR XML element; primitive values must use value=\"...\" attribute")
			}
		case xml.EndElement:
			for _, k := range primListKeys {
				vals := primListVals[k]
				exts := primListExts[k]
				hasAnyVal := false
				for _, v := range vals {
					if v != nil {
						hasAnyVal = true
						break
					}
				}
				hasAnyExt := false
				for _, e := range exts {
					if e != nil {
						hasAnyExt = true
						break
					}
				}
				if hasAnyVal {
					out[k] = vals
				}
				if hasAnyExt {
					out["_"+k] = exts
				}
			}
			for _, k := range untypedPrimKeys {
				vals := untypedPrimVals[k]
				exts := untypedPrimExts[k]
				if len(vals) == 1 {
					if vals[0] != nil {
						out[k] = vals[0]
					}
					if exts[0] != nil {
						out["_"+k] = exts[0]
					}
					continue
				}
				hasAnyVal := false
				for _, v := range vals {
					if v != nil {
						hasAnyVal = true
						break
					}
				}
				hasAnyExt := false
				for _, e := range exts {
					if e != nil {
						hasAnyExt = true
						break
					}
				}
				if hasAnyVal {
					out[k] = vals
				}
				if hasAnyExt {
					out["_"+k] = exts
				}
			}
			return out, nil

		case xml.StartElement:
			childName := t.Name.Local
			if !isValidXMLIdent(childName) {
				return nil, fmt.Errorf("invalid XML element name %q", childName)
			}

			// Handle Narrative.div inline XHTML (<div xmlns="http://www.w3.org/1999/xhtml">...</div>).
			isNarrativeDiv := childName == "div" &&
				((md != nil && string(md.FullName()) == "google.fhir.r4.core.Narrative") ||
					(md == nil && t.Name.Space == XHTMLNamespace))
			if isNarrativeDiv {
				if hasAttr(t.Attr, "value") {
					return nil, errors.New("unexpected value attribute on Narrative <div>")
				}
				if t.Name.Space != "" && t.Name.Space != XHTMLNamespace && t.Name.Space != FHIRNamespace {
					return nil, fmt.Errorf("invalid namespace %q on Narrative <div>", t.Name.Space)
				}
				if seenScalars["div"] {
					return nil, errors.New("duplicate FHIR XML element <div>")
				}
				seenScalars["div"] = true
				if hasAttr(t.Attr, "id") && getAttrValue(t.Attr, "id") == "" {
					return nil, errors.New("empty id attribute on Narrative <div>")
				}
				idAttr := getAttrValue(t.Attr, "id")
				divHTML, err := readRawXHTMLDiv(dec, t, depth+1)
				if err != nil {
					return nil, err
				}
				out["div"] = divHTML
				if idAttr != "" {
					out["_div"] = map[string]any{"id": idAttr}
				}
				continue
			}

			if t.Name.Space != "" && t.Name.Space != FHIRNamespace {
				return nil, fmt.Errorf("invalid XML namespace %q on element <%s>", t.Name.Space, childName)
			}

			rf := resolveXMLChildField(md, childName)
			if rf.choiceGroup != "" {
				if prev, dup := seenChoices[rf.choiceGroup]; dup {
					return nil, fmt.Errorf("conflicting choice[x] elements <%s> and <%s>", prev, childName)
				}
				seenChoices[rf.choiceGroup] = childName
			}

			if rf.known {
				if !rf.isList {
					if seenScalars[rf.jsonKey] {
						return nil, fmt.Errorf("duplicate non-repeating FHIR XML element <%s>", childName)
					}
					seenScalars[rf.jsonKey] = true
				}

				if rf.isInlineResource {
					inlineRes, err := decodeInlineResourceWrapper(dec, childName, t.Attr, depth+1, useJSONNumber)
					if err != nil {
						return nil, err
					}
					if rf.isList {
						arr, _ := out[rf.jsonKey].([]any)
						out[rf.jsonKey] = append(arr, inlineRes)
					} else {
						out[rf.jsonKey] = inlineRes
					}
					continue
				}

				if rf.isPrimitive {
					pVal, pExt, hasVal, err := decodePrimitiveElement(dec, childName, t.Attr, rf.subMD, depth+1, useJSONNumber)
					if err != nil {
						return nil, err
					}
					if rf.isList {
						if _, seen := primListVals[rf.jsonKey]; !seen {
							primListKeys = append(primListKeys, rf.jsonKey)
						}
						if hasVal {
							primListVals[rf.jsonKey] = append(primListVals[rf.jsonKey], pVal)
						} else {
							primListVals[rf.jsonKey] = append(primListVals[rf.jsonKey], nil)
						}
						if len(pExt) > 0 {
							primListExts[rf.jsonKey] = append(primListExts[rf.jsonKey], pExt)
						} else {
							primListExts[rf.jsonKey] = append(primListExts[rf.jsonKey], nil)
						}
					} else {
						if hasVal {
							out[rf.jsonKey] = pVal
						}
						if len(pExt) > 0 {
							out["_"+rf.jsonKey] = pExt
						}
					}
					continue
				}

				// Known complex / BackboneElement / Extension child
				cMap, err := decodeComplexElement(dec, childName, t.Attr, rf.subMD, depth+1, useJSONNumber)
				if err != nil {
					return nil, err
				}
				if rf.isList {
					arr, _ := out[rf.jsonKey].([]any)
					out[rf.jsonKey] = append(arr, cMap)
				} else {
					out[rf.jsonKey] = cMap
				}
				continue
			}

			// Unknown or untyped element fallback (preserves unknown fields so $validate reports exact FHIRPath errors).
			if err := decodeUntypedChildElement(dec, childName, t.Attr, out, &untypedPrimKeys, untypedPrimVals, untypedPrimExts, untypedKinds, depth+1, useJSONNumber); err != nil {
				return nil, err
			}
		}
	}
}

func decodeInlineResourceWrapper(dec *xml.Decoder, wrapperName string, attrs []xml.Attr, depth int, useJSONNumber bool) (map[string]any, error) {
	if err := validateResourceRootAttrs(attrs); err != nil {
		return nil, fmt.Errorf("invalid attribute on <%s>: %w", wrapperName, err)
	}
	var resMap map[string]any
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, fmt.Errorf("malformed XML inside <%s>: %w", wrapperName, err)
		}
		switch t := tok.(type) {
		case xml.Directive:
			return nil, errors.New("XML DTD/DOCTYPE/ENTITY directives are forbidden")
		case xml.Comment, xml.ProcInst:
			continue
		case xml.CharData:
			if strings.TrimSpace(string(t)) != "" {
				return nil, fmt.Errorf("unexpected character data inside <%s>", wrapperName)
			}
		case xml.StartElement:
			if resMap != nil {
				return nil, fmt.Errorf("multiple inline resources inside <%s>", wrapperName)
			}
			if t.Name.Space != "" && t.Name.Space != FHIRNamespace {
				return nil, fmt.Errorf("invalid namespace %q on inline resource <%s>", t.Name.Space, t.Name.Local)
			}
			rt := t.Name.Local
			if !isValidXMLIdent(rt) {
				return nil, fmt.Errorf("invalid inline resourceType %q", rt)
			}
			if err := validateResourceRootAttrs(t.Attr); err != nil {
				return nil, err
			}
			subMD := codec.AllR4ResourceDescriptors()[rt]
			m, err := decodeMessageChildren(dec, subMD, true, depth+1, useJSONNumber)
			if err != nil {
				return nil, err
			}
			m["resourceType"] = rt
			resMap = m
		case xml.EndElement:
			if resMap == nil {
				return nil, fmt.Errorf("empty inline resource wrapper <%s>", wrapperName)
			}
			return resMap, nil
		}
	}
}
