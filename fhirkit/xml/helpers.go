package fhirxml

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

// =============================================================================
// Descriptor & Type Helpers
// =============================================================================

func fhirElementName(fd protoreflect.FieldDescriptor) string {
	if string(fd.Name()) == "class_value" {
		return "class"
	}
	return fd.JSONName()
}

func choiceJSONKey(choiceFD, subFD protoreflect.FieldDescriptor) string {
	suffix := subFD.JSONName()
	if suffix == "stringValue" {
		suffix = "string"
	}
	return choiceFD.JSONName() + strings.ToUpper(suffix[:1]) + suffix[1:]
}

func findXMLFieldDescriptor(fields protoreflect.FieldDescriptors, name string) protoreflect.FieldDescriptor {
	if fd := fields.ByJSONName(name); fd != nil {
		return fd
	}
	if fd := fields.ByName(protoreflect.Name(name)); fd != nil {
		return fd
	}
	if fd := fields.ByJSONName(name + "Value"); fd != nil {
		return fd
	}
	if fd := fields.ByName(protoreflect.Name(name + "_value")); fd != nil {
		return fd
	}
	return nil
}

func isExtensionMessage(md protoreflect.MessageDescriptor) bool {
	return md != nil && string(md.FullName()) == "google.fhir.r4.core.Extension"
}

func isPrimitiveWrapperDescriptor(md protoreflect.MessageDescriptor) bool {
	if md == nil {
		return false
	}
	fullName := string(md.FullName())
	if !strings.HasPrefix(fullName, "google.fhir.r4.core.") || fullName == "google.fhir.r4.core.Xhtml" {
		return false
	}
	switch fullName {
	case "google.fhir.r4.core.Date", "google.fhir.r4.core.DateTime", "google.fhir.r4.core.Instant", "google.fhir.r4.core.Time":
		return true
	}
	valFD := md.Fields().ByName("value")
	if valFD == nil || valFD.Kind() == protoreflect.MessageKind {
		return false
	}
	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		switch string(fields.Get(i).Name()) {
		case "value", "id", "extension":
		default:
			return false
		}
	}
	return true
}

func validateResourceRootAttrs(attrs []xml.Attr) error {
	for _, a := range attrs {
		if isIgnoredXMLNSAttr(a) {
			continue
		}
		return fmt.Errorf("unexpected XML attribute %q on FHIR resource element", a.Name.Local)
	}
	return nil
}

func isIgnoredXMLNSAttr(a xml.Attr) bool {
	if a.Name.Local == "xmlns" && a.Name.Space == "" {
		return true
	}
	if a.Name.Space == "xmlns" {
		return true
	}
	if a.Name.Space == xmlSchemaInstanceNamespace && (a.Name.Local == "schemaLocation" || a.Name.Local == "noNamespaceSchemaLocation") {
		return true
	}
	return false
}

func getAttrValue(attrs []xml.Attr, local string) string {
	for _, a := range attrs {
		if a.Name.Space == "" && a.Name.Local == local {
			return a.Value
		}
	}
	return ""
}

func hasAttr(attrs []xml.Attr, local string) bool {
	for _, a := range attrs {
		if a.Name.Space == "" && a.Name.Local == local {
			return true
		}
	}
	return false
}

func isValidXMLIdent(s string) bool {
	if len(s) == 0 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		isAlpha := (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z')
		isDigit := c >= '0' && c <= '9'
		if i == 0 {
			if !isAlpha {
				return false
			}
			continue
		}
		if !isAlpha && !isDigit && c != '_' && c != '-' && c != '.' {
			return false
		}
	}
	return true
}

func writeEscapedXHTMLText(buf *bytes.Buffer, b []byte) {
	for _, c := range b {
		switch c {
		case '&':
			buf.WriteString("&amp;")
		case '<':
			buf.WriteString("&lt;")
		case '>':
			buf.WriteString("&gt;")
		case '\r':
			buf.WriteString("&#xD;")
		default:
			buf.WriteByte(c)
		}
	}
}

func writeEscapedAttr(buf *bytes.Buffer, s string) {
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '&':
			buf.WriteString("&amp;")
		case '<':
			buf.WriteString("&lt;")
		case '>':
			buf.WriteString("&gt;")
		case '"':
			buf.WriteString("&quot;")
		case '\t':
			buf.WriteString("&#x9;")
		case '\n':
			buf.WriteString("&#xA;")
		case '\r':
			buf.WriteString("&#xD;")
		default:
			buf.WriteByte(s[i])
		}
	}
}

func formatPrimitiveString(val any) (string, bool) {
	if val == nil {
		return "", false
	}
	switch v := val.(type) {
	case string:
		return v, true
	case bool:
		return strconv.FormatBool(v), true
	case json.Number:
		s := v.String()
		return s, s != ""
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64), true
	case float32:
		return strconv.FormatFloat(float64(v), 'f', -1, 32), true
	case int:
		return strconv.Itoa(v), true
	case int64:
		return strconv.FormatInt(v, 10), true
	case int32:
		return strconv.FormatInt(int64(v), 10), true
	case uint:
		return strconv.FormatUint(uint64(v), 10), true
	case uint64:
		return strconv.FormatUint(v, 10), true
	case uint32:
		return strconv.FormatUint(uint64(v), 10), true
	default:
		return fmt.Sprint(v), true
	}
}

func toStringAnyMap(v any) (map[string]any, bool) {
	if v == nil {
		return nil, false
	}
	if m, ok := v.(map[string]any); ok {
		return m, true
	}
	if rm, ok := v.(json.RawMessage); ok && len(rm) > 0 {
		dec := json.NewDecoder(bytes.NewReader(rm))
		dec.UseNumber()
		var out map[string]any
		if dec.Decode(&out) == nil && out != nil {
			return out, true
		}
	}
	if ms, ok := v.(map[string]string); ok {
		out := make(map[string]any, len(ms))
		for k, val := range ms {
			out[k] = val
		}
		return out, true
	}
	return nil, false
}

func toAnySlice(v any) ([]any, bool) {
	if v == nil {
		return nil, false
	}
	switch s := v.(type) {
	case []any:
		return s, true
	case []map[string]any:
		out := make([]any, len(s))
		for i := range s {
			out[i] = s[i]
		}
		return out, true
	case []map[string]string:
		out := make([]any, len(s))
		for i := range s {
			m := make(map[string]any, len(s[i]))
			for k, val := range s[i] {
				m[k] = val
			}
			out[i] = m
		}
		return out, true
	case []string:
		out := make([]any, len(s))
		for i := range s {
			out[i] = s[i]
		}
		return out, true
	case []int:
		out := make([]any, len(s))
		for i := range s {
			out[i] = s[i]
		}
		return out, true
	case []float64:
		out := make([]any, len(s))
		for i := range s {
			out[i] = s[i]
		}
		return out, true
	case []bool:
		out := make([]any, len(s))
		for i := range s {
			out[i] = s[i]
		}
		return out, true
	default:
		return nil, false
	}
}
