package fhirxml

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"sort"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/fhirkit/codec"
)

func writeResourceElement(buf *bytes.Buffer, resType string, md protoreflect.MessageDescriptor, m map[string]any, rootNS bool, depth int) error {
	if depth > maxXMLDepth {
		return fmt.Errorf("maximum FHIR XML nesting depth (%d) exceeded", maxXMLDepth)
	}
	if !isValidXMLIdent(resType) {
		return fmt.Errorf("invalid XML element name %q", resType)
	}

	var children bytes.Buffer
	if err := writeMessageChildren(&children, md, m, true, depth+1); err != nil {
		return err
	}

	buf.WriteByte('<')
	buf.WriteString(resType)
	if rootNS {
		buf.WriteString(` xmlns="`)
		buf.WriteString(FHIRNamespace)
		buf.WriteByte('"')
	}
	if children.Len() == 0 {
		buf.WriteString("/>")
		return nil
	}
	buf.WriteByte('>')
	buf.Write(children.Bytes())
	buf.WriteString("</")
	buf.WriteString(resType)
	buf.WriteByte('>')
	return nil
}

func writeMessageChildren(buf *bytes.Buffer, md protoreflect.MessageDescriptor, m map[string]any, isResource bool, depth int) error {
	if depth > maxXMLDepth {
		return fmt.Errorf("maximum FHIR XML nesting depth (%d) exceeded", maxXMLDepth)
	}
	if len(m) == 0 {
		return nil
	}

	emitted := map[string]bool{
		"resourceType": true,
	}
	if !isResource {
		emitted["id"] = true
		emitted["_id"] = true
	}
	if isExtensionMessage(md) {
		emitted["url"] = true
		emitted["_url"] = true
	}

	if md != nil && string(md.FullName()) == "google.fhir.r4.core.Reference" {
		refOrder := []struct {
			name   string
			subMD  protoreflect.MessageDescriptor
			isList bool
		}{
			{"extension", extensionDescriptor(), true},
			{"reference", stringWrapperDescriptor(), false},
			{"type", md.Fields().ByName("type").Message(), false},
			{"identifier", md.Fields().ByName("identifier").Message(), false},
			{"display", md.Fields().ByName("display").Message(), false},
		}
		for _, item := range refOrder {
			emitted[item.name] = true
			emitted["_"+item.name] = true
			val, hasVal := m[item.name]
			extVal, hasExt := m["_"+item.name]
			if (!hasVal || val == nil) && (!hasExt || extVal == nil) {
				continue
			}
			if err := writeFieldValue(buf, item.name, item.subMD, item.isList, val, extVal, depth); err != nil {
				return err
			}
		}
	} else if md != nil {
		fields := md.Fields()
		for i := 0; i < fields.Len(); i++ {
			fd := fields.Get(i)
			elemName := fhirElementName(fd)
			if emitted[elemName] {
				continue
			}

			if fd.Kind() == protoreflect.MessageKind && fd.Message().Oneofs().ByName("choice") != nil {
				choiceFields := fd.Message().Oneofs().ByName("choice").Fields()
				for j := 0; j < choiceFields.Len(); j++ {
					subFD := choiceFields.Get(j)
					flatKey := choiceJSONKey(fd, subFD)
					emitted[flatKey] = true
					emitted["_"+flatKey] = true
					val, hasVal := m[flatKey]
					extVal, hasExt := m["_"+flatKey]
					if (!hasVal || val == nil) && (!hasExt || extVal == nil) {
						continue
					}
					if err := writeFieldValue(buf, flatKey, subFD.Message(), false, val, extVal, depth); err != nil {
						return err
					}
				}
				continue
			}

			emitted[elemName] = true
			emitted["_"+elemName] = true
			val, hasVal := m[elemName]
			if !hasVal && elemName == "class" {
				val, hasVal = m["classValue"]
				emitted["classValue"] = true
			}
			extVal, hasExt := m["_"+elemName]
			if (!hasVal || val == nil) && (!hasExt || extVal == nil) {
				continue
			}

			var subMD protoreflect.MessageDescriptor
			if fd.Kind() == protoreflect.MessageKind {
				subMD = fd.Message()
			}
			if err := writeFieldValue(buf, elemName, subMD, fd.IsList(), val, extVal, depth); err != nil {
				return err
			}
		}
	}

	// Deterministic fallback for any custom/unknown elements or untyped maps.
	var extraKeys []string
	seenExtra := make(map[string]bool)
	for k, v := range m {
		if emitted[k] || v == nil {
			continue
		}
		baseKey := k
		if strings.HasPrefix(k, "_") && len(k) > 1 {
			baseKey = k[1:]
			if emitted[baseKey] {
				continue
			}
		}
		if !seenExtra[baseKey] {
			seenExtra[baseKey] = true
			extraKeys = append(extraKeys, baseKey)
		}
	}
	sort.Strings(extraKeys)
	for _, k := range extraKeys {
		if err := writeUntypedFieldValue(buf, k, m[k], m["_"+k], depth); err != nil {
			return err
		}
	}

	return nil
}

func writeFieldValue(
	buf *bytes.Buffer,
	elemName string,
	msgDesc protoreflect.MessageDescriptor,
	isList bool,
	val any,
	extVal any,
	depth int,
) error {
	if !isValidXMLIdent(elemName) {
		return fmt.Errorf("invalid XML element name %q", elemName)
	}

	if msgDesc != nil {
		fullName := string(msgDesc.FullName())
		if fullName == "google.fhir.r4.core.Xhtml" {
			return writeXHTMLDiv(buf, val, extVal)
		}
		if fullName == "google.fhir.r4.core.ContainedResource" || fullName == "google.protobuf.Any" {
			if isList {
				items, ok := toAnySlice(val)
				if !ok {
					return nil
				}
				for _, item := range items {
					subMap, ok := toStringAnyMap(item)
					if !ok {
						continue
					}
					if err := writeInlineResourceWrapper(buf, elemName, subMap, depth); err != nil {
						return err
					}
				}
				return nil
			}
			subMap, ok := toStringAnyMap(val)
			if !ok {
				return nil
			}
			return writeInlineResourceWrapper(buf, elemName, subMap, depth)
		}
		if isPrimitiveWrapperDescriptor(msgDesc) {
			return writePrimitiveField(buf, elemName, isList, val, extVal, depth)
		}
	}

	if msgDesc == nil {
		return writeUntypedFieldValue(buf, elemName, val, extVal, depth)
	}

	if isList {
		items, ok := toAnySlice(val)
		if !ok {
			if singleMap, okMap := toStringAnyMap(val); okMap {
				return writeComplexElement(buf, elemName, msgDesc, singleMap, depth)
			}
			return nil
		}
		for _, item := range items {
			subMap, ok := toStringAnyMap(item)
			if !ok {
				continue
			}
			if err := writeComplexElement(buf, elemName, msgDesc, subMap, depth); err != nil {
				return err
			}
		}
		return nil
	}

	subMap, ok := toStringAnyMap(val)
	if !ok {
		return writePrimitiveField(buf, elemName, false, val, extVal, depth)
	}
	return writeComplexElement(buf, elemName, msgDesc, subMap, depth)
}

func writeUntypedFieldValue(buf *bytes.Buffer, elemName string, val any, extVal any, depth int) error {
	if !isValidXMLIdent(elemName) {
		return fmt.Errorf("invalid XML element name %q", elemName)
	}
	if elemName == "div" {
		if s, ok := val.(string); ok && strings.Contains(s, "<") {
			return writeXHTMLDiv(buf, val, extVal)
		}
	}
	if elemName == "contained" {
		if items, ok := toAnySlice(val); ok {
			for _, item := range items {
				if subMap, okMap := toStringAnyMap(item); okMap {
					if err := writeInlineResourceWrapper(buf, elemName, subMap, depth); err != nil {
						return err
					}
				}
			}
			return nil
		}
	}
	if elemName == "extension" || elemName == "modifierExtension" {
		return writeFieldValue(buf, elemName, extensionDescriptor(), true, val, extVal, depth)
	}
	if subMap, ok := toStringAnyMap(val); ok {
		if rt, _ := subMap["resourceType"].(string); rt != "" && (elemName == "resource" || elemName == "outcome") {
			return writeInlineResourceWrapper(buf, elemName, subMap, depth)
		}
		return writeComplexElement(buf, elemName, nil, subMap, depth)
	}
	if items, ok := toAnySlice(val); ok {
		hasMap := false
		for _, item := range items {
			if _, okMap := toStringAnyMap(item); okMap {
				hasMap = true
				break
			}
		}
		if hasMap {
			for _, item := range items {
				if subMap, okMap := toStringAnyMap(item); okMap {
					if err := writeComplexElement(buf, elemName, nil, subMap, depth); err != nil {
						return err
					}
				}
			}
			return nil
		}
		return writePrimitiveField(buf, elemName, true, val, extVal, depth)
	}
	return writePrimitiveField(buf, elemName, false, val, extVal, depth)
}

func writeInlineResourceWrapper(buf *bytes.Buffer, wrapperName string, subMap map[string]any, depth int) error {
	rt, _ := subMap["resourceType"].(string)
	rt = strings.TrimSpace(rt)
	if rt == "" {
		return fmt.Errorf("missing resourceType inside inline <%s> wrapper", wrapperName)
	}
	subMD := codec.AllR4ResourceDescriptors()[rt]
	buf.WriteByte('<')
	buf.WriteString(wrapperName)
	buf.WriteByte('>')
	if err := writeResourceElement(buf, rt, subMD, subMap, false, depth+1); err != nil {
		return err
	}
	buf.WriteString("</")
	buf.WriteString(wrapperName)
	buf.WriteByte('>')
	return nil
}

func writeComplexElement(buf *bytes.Buffer, elemName string, msgDesc protoreflect.MessageDescriptor, subMap map[string]any, depth int) error {
	if len(subMap) == 0 {
		return nil
	}
	isExt := isExtensionMessage(msgDesc) || elemName == "extension" || elemName == "modifierExtension"
	idAttr, _ := subMap["id"].(string)
	var urlAttr string
	var hasURL bool
	if isExt {
		if u, ok := subMap["url"].(string); ok {
			urlAttr = u
			hasURL = true
		}
	}

	var children bytes.Buffer
	effectiveDesc := msgDesc
	if isExt && effectiveDesc == nil {
		effectiveDesc = extensionDescriptor()
	}
	if err := writeMessageChildren(&children, effectiveDesc, subMap, false, depth+1); err != nil {
		return err
	}
	if idAttr == "" && !hasURL && children.Len() == 0 {
		return nil
	}

	buf.WriteByte('<')
	buf.WriteString(elemName)
	if idAttr != "" {
		buf.WriteString(` id="`)
		writeEscapedAttr(buf, idAttr)
		buf.WriteByte('"')
	}
	if hasURL {
		buf.WriteString(` url="`)
		writeEscapedAttr(buf, urlAttr)
		buf.WriteByte('"')
	}
	if children.Len() == 0 {
		buf.WriteString("/>")
		return nil
	}
	buf.WriteByte('>')
	buf.Write(children.Bytes())
	buf.WriteString("</")
	buf.WriteString(elemName)
	buf.WriteByte('>')
	return nil
}

func writePrimitiveField(buf *bytes.Buffer, elemName string, isList bool, val any, extVal any, depth int) error {
	if isList {
		valSlice, _ := toAnySlice(val)
		extSlice, _ := toAnySlice(extVal)
		n := max(len(valSlice), len(extSlice))
		for i := 0; i < n; i++ {
			var vItem, eItem any
			if i < len(valSlice) {
				vItem = valSlice[i]
			}
			if i < len(extSlice) {
				eItem = extSlice[i]
			}
			if err := writeSinglePrimitive(buf, elemName, vItem, eItem, depth); err != nil {
				return err
			}
		}
		return nil
	}
	return writeSinglePrimitive(buf, elemName, val, extVal, depth)
}

func writeSinglePrimitive(buf *bytes.Buffer, elemName string, val any, extVal any, depth int) error {
	valStr, hasVal := formatPrimitiveString(val)
	var idAttr string
	var exts []any
	if extMap, ok := toStringAnyMap(extVal); ok {
		idAttr, _ = extMap["id"].(string)
		exts, _ = toAnySlice(extMap["extension"])
	}
	if !hasVal && idAttr == "" && len(exts) == 0 {
		return nil
	}

	buf.WriteByte('<')
	buf.WriteString(elemName)
	if idAttr != "" {
		buf.WriteString(` id="`)
		writeEscapedAttr(buf, idAttr)
		buf.WriteByte('"')
	}
	if hasVal {
		buf.WriteString(` value="`)
		writeEscapedAttr(buf, valStr)
		buf.WriteByte('"')
	}
	if len(exts) == 0 {
		buf.WriteString("/>")
		return nil
	}
	buf.WriteByte('>')
	extDesc := extensionDescriptor()
	for _, rawExt := range exts {
		if em, ok := toStringAnyMap(rawExt); ok {
			if err := writeComplexElement(buf, "extension", extDesc, em, depth+1); err != nil {
				return err
			}
		}
	}
	buf.WriteString("</")
	buf.WriteString(elemName)
	buf.WriteByte('>')
	return nil
}

func writeXHTMLDiv(buf *bytes.Buffer, val any, extVal any) error {
	rawDiv, _ := val.(string)
	rawDiv = strings.TrimSpace(rawDiv)
	var idAttr string
	if extMap, ok := toStringAnyMap(extVal); ok {
		idAttr, _ = extMap["id"].(string)
	}
	if rawDiv == "" {
		if idAttr == "" {
			return nil
		}
		buf.WriteString(`<div xmlns="`)
		buf.WriteString(XHTMLNamespace)
		buf.WriteString(`" id="`)
		writeEscapedAttr(buf, idAttr)
		buf.WriteString(`"/>`)
		return nil
	}

	// Parse rawDiv through a strict XML decoder so malformed XHTML or DTDs cannot break output XML.
	dec := xml.NewDecoder(strings.NewReader(rawDiv))
	dec.Strict = true
	tok, err := nextNonTriviaToken(dec)
	if err == nil {
		if start, ok := tok.(xml.StartElement); ok && start.Name.Local == "div" {
			if idAttr != "" && getAttrValue(start.Attr, "id") == "" {
				start.Attr = append(start.Attr, xml.Attr{Name: xml.Name{Local: "id"}, Value: idAttr})
			}
			rendered, rErr := readRawXHTMLDiv(dec, start, 1)
			if rErr == nil {
				// Ensure no trailing unparsed tokens follow </div>.
				if _, tailErr := nextNonTriviaToken(dec); errors.Is(tailErr, io.EOF) {
					buf.WriteString(rendered)
					return nil
				}
			}
		}
	}

	// Fallback: wrap plain text safely inside <div xmlns="http://www.w3.org/1999/xhtml">...</div>.
	buf.WriteString(`<div xmlns="`)
	buf.WriteString(XHTMLNamespace)
	buf.WriteByte('"')
	if idAttr != "" {
		buf.WriteString(` id="`)
		writeEscapedAttr(buf, idAttr)
		buf.WriteByte('"')
	}
	buf.WriteByte('>')
	writeEscapedXHTMLText(buf, []byte(rawDiv))
	buf.WriteString("</div>")
	return nil
}
