package doris

import (
	"strconv"
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
)

func nonNilStrArr(in []string) dorisschema.DorisStringArray {
	if len(in) == 0 {
		return dorisschema.DorisStringArray{}
	}
	return dorisschema.DorisStringArray(in)
}

func readPrimBool(pm protoreflect.Message, fieldName string) (bool, bool) {
	if pm == nil || !pm.IsValid() {
		return false, false
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return false, false
	}
	return readBoolValue(pm.Get(fd).Message())
}

func setPrimBool(pm protoreflect.Message, fieldName string, val bool) {
	if pm == nil || !pm.IsValid() {
		return
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	setBoolValue(pm.Mutable(fd).Message(), val)
}

func readPrimInt(pm protoreflect.Message, fieldName string) (int64, bool) {
	if pm == nil || !pm.IsValid() {
		return 0, false
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return 0, false
	}
	return readIntValue(pm.Get(fd).Message())
}

func setPrimInt(pm protoreflect.Message, fieldName string, val int64) {
	if pm == nil || !pm.IsValid() {
		return
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	setIntValue(pm.Mutable(fd).Message(), val)
}

func readEnumCode(pm protoreflect.Message, fieldName string) string {
	if pm == nil || !pm.IsValid() {
		return ""
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return ""
	}
	return readEnumValue(pm.Get(fd).Message())
}

func readEnumValue(sub protoreflect.Message) string {
	if sub == nil || !sub.IsValid() {
		return ""
	}
	vFD := sub.Descriptor().Fields().ByName("value")
	if vFD == nil {
		return ""
	}
	if vFD.Kind() == protoreflect.StringKind {
		return sub.Get(vFD).String()
	}
	if vFD.Kind() == protoreflect.EnumKind {
		if ev := vFD.Enum().Values().ByNumber(sub.Get(vFD).Enum()); ev != nil && ev.Number() != 0 {
			return strings.ToLower(strings.ReplaceAll(string(ev.Name()), "_", "-"))
		}
	}
	return ""
}

func setEnumCode(pm protoreflect.Message, fieldName, code string) {
	if pm == nil || !pm.IsValid() || code == "" {
		return
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	sub := pm.Mutable(fd).Message()
	vFD := sub.Descriptor().Fields().ByName("value")
	if vFD == nil {
		return
	}
	if vFD.Kind() == protoreflect.StringKind {
		sub.Set(vFD, protoreflect.ValueOfString(code))
		return
	}
	if vFD.Kind() == protoreflect.EnumKind {
		enumName := strings.ToUpper(strings.ReplaceAll(code, "-", "_"))
		if ev := vFD.Enum().Values().ByName(protoreflect.Name(enumName)); ev != nil {
			sub.Set(vFD, protoreflect.ValueOfEnum(ev.Number()))
		}
	}
}

func firstCCCode(pm protoreflect.Message, fieldName string) string {
	_, code := firstCCSysCode(pm, fieldName)
	if code == nil {
		return ""
	}
	return *code
}

func firstCCSysCode(pm protoreflect.Message, fieldName string) (*string, *string) {
	if pm == nil || !pm.IsValid() {
		return nil, nil
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return nil, nil
	}
	cc := pm.Get(fd).Message()
	codFD := cc.Descriptor().Fields().ByName("coding")
	if codFD == nil || !cc.Has(codFD) {
		return nil, nil
	}
	cl := cc.Get(codFD).List()
	if cl.Len() == 0 {
		return nil, nil
	}
	c0 := cl.Get(0).Message()
	var sysPtr, codePtr *string
	if s := readPrimString(c0, "system"); s != "" {
		sysPtr = &s
	}
	if c := readPrimString(c0, "code"); c != "" {
		codePtr = &c
	}
	return sysPtr, codePtr
}

func extractCCPrimaryAndAll(pm protoreflect.Message, fieldName string) (disp *string, all []string) {
	if pm == nil || !pm.IsValid() {
		return nil, nil
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return nil, nil
	}
	cc := pm.Get(fd).Message()
	if txt := readPrimString(cc, "text"); txt != "" {
		disp = &txt
	}
	codFD := cc.Descriptor().Fields().ByName("coding")
	if codFD == nil || !cc.Has(codFD) {
		return disp, nil
	}
	cl := cc.Get(codFD).List()
	for i := 0; i < cl.Len(); i++ {
		c := cl.Get(i).Message()
		sys := readPrimString(c, "system")
		code := readPrimString(c, "code")
		if disp == nil {
			if d := readPrimString(c, "display"); d != "" {
				disp = &d
			}
		}
		if code != "" {
			all = append(all, sys+"|"+code)
		}
	}
	return disp, all
}

func extractCCListCodes(pm protoreflect.Message, fieldName string) []string {
	if pm == nil || !pm.IsValid() {
		return nil
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !fd.IsList() || !pm.Has(fd) {
		return nil
	}
	var out []string
	l := pm.Get(fd).List()
	for i := 0; i < l.Len(); i++ {
		cc := l.Get(i).Message()
		if codFD := cc.Descriptor().Fields().ByName("coding"); codFD != nil && cc.Has(codFD) {
			cl := cc.Get(codFD).List()
			for j := 0; j < cl.Len(); j++ {
				if c := readPrimString(cl.Get(j).Message(), "code"); c != "" {
					out = append(out, c)
				}
			}
		}
	}
	return out
}

func readQuantityNum(pm protoreflect.Message, fieldName string) (float64, bool) {
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) {
		return 0, false
	}
	q := pm.Get(fd).Message()
	vFD := q.Descriptor().Fields().ByName("value")
	if vFD == nil || !q.Has(vFD) {
		return 0, false
	}
	raw := readStringValue(q.Get(vFD).Message())
	f, err := strconv.ParseFloat(raw, 64)
	return f, err == nil
}

func extractRefField(pm protoreflect.Message, fieldName string) (string, bool) {
	if pm == nil || !pm.IsValid() {
		return "", false
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !pm.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return "", false
	}
	return extractRefMessage(pm.Get(fd).Message())
}

func extractRefList(pm protoreflect.Message, fieldName string) []string {
	if pm == nil || !pm.IsValid() {
		return nil
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || !fd.IsList() || !pm.Has(fd) {
		return nil
	}
	l := pm.Get(fd).List()
	var out []string
	for i := 0; i < l.Len(); i++ {
		if ref, _ := extractRefMessage(l.Get(i).Message()); ref != "" {
			out = append(out, ref)
		}
	}
	return out
}

func extractRefMessage(refMsg protoreflect.Message) (string, bool) {
	s, _ := extractReferenceStringAndKind(refMsg)
	return s, refHasOnlySimpleTarget(refMsg)
}

func extractReferenceStringAndKind(refMsg protoreflect.Message) (string, string) {
	if refMsg == nil || !refMsg.IsValid() {
		return "", ""
	}
	oneof := refMsg.Descriptor().Oneofs().ByName("reference")
	if oneof == nil {
		return "", ""
	}
	active := refMsg.WhichOneof(oneof)
	if active == nil {
		return "", ""
	}
	kind := string(active.Name())
	sub := refMsg.Get(active).Message()
	val := readStringValue(sub)
	switch kind {
	case "uri":
		return val, kind
	case "fragment":
		return "#" + val, kind
	case "resource_id":
		return val, kind
	default:
		if val == "" {
			return "", kind
		}
		if opts := active.Options(); opts != nil {
			// Typed ReferenceId field: derive FHIR resource type from field name (e.g. patient_id -> Patient)
			resType := snakeIDToPascal(strings.TrimSuffix(kind, "_id"))
			if resType != "" {
				return resType + "/" + val, kind
			}
		}
		return val, kind
	}
}

func refHasOnlySimpleTarget(refMsg protoreflect.Message) bool {
	if refMsg == nil || !refMsg.IsValid() {
		return false
	}
	for _, extra := range []string{"id", "extension", "type", "identifier", "display"} {
		if fd := refMsg.Descriptor().Fields().ByName(protoreflect.Name(extra)); fd != nil && refMsg.Has(fd) {
			return false
		}
	}
	oneof := refMsg.Descriptor().Oneofs().ByName("reference")
	if oneof == nil {
		return false
	}
	active := refMsg.WhichOneof(oneof)
	if active == nil {
		return false
	}
	if active.Name() == "uri" || active.Name() == "fragment" || active.Name() == "resource_id" {
		return false
	}
	sub := refMsg.Get(active).Message()
	if histFD := sub.Descriptor().Fields().ByName("history"); histFD != nil && sub.Has(histFD) {
		return false
	}
	return readStringValue(sub) != ""
}

func markSimpleRefCovered(fd protoreflect.FieldDescriptor, parent protoreflect.Message, path string, cov map[string]bool) {
	if fd == nil || !parent.Has(fd) {
		return
	}
	markSimpleRefCoveredMsg(parent.Get(fd).Message(), path, cov)
}

func markSimpleRefCoveredMsg(refMsg protoreflect.Message, path string, cov map[string]bool) {
	oneof := refMsg.Descriptor().Oneofs().ByName("reference")
	if oneof == nil {
		return
	}
	active := refMsg.WhichOneof(oneof)
	if active == nil {
		return
	}
	cov[path+"."+string(active.Name())+".value"] = true
}

func setRefField(pm protoreflect.Message, fieldName, refStr string) {
	if pm == nil || !pm.IsValid() || refStr == "" {
		return
	}
	fd := pm.Descriptor().Fields().ByName(protoreflect.Name(fieldName))
	if fd == nil || fd.Kind() != protoreflect.MessageKind {
		return
	}
	setReferenceFromString(pm.Mutable(fd).Message(), refStr)
}

func setReferenceFromString(refMsg protoreflect.Message, refStr string) {
	if refMsg == nil || !refMsg.IsValid() || refStr == "" {
		return
	}
	if strings.HasPrefix(refStr, "#") {
		setPrimString(refMsg, "fragment", strings.TrimPrefix(refStr, "#"))
		return
	}
	if slash := strings.IndexByte(refStr, '/'); slash > 0 && !strings.Contains(refStr, "://") {
		resType := refStr[:slash]
		resID := refStr[slash+1:]
		if !strings.Contains(resID, "/") {
			fieldName := pascalToSnake(resType) + "_id"
			if fd := refMsg.Descriptor().Fields().ByName(protoreflect.Name(fieldName)); fd != nil {
				setPrimString(refMsg, fieldName, resID)
				return
			}
		}
	}
	setPrimString(refMsg, "uri", refStr)
}

func snakeIDToPascal(s string) string {
	parts := strings.Split(s, "_")
	var b strings.Builder
	for _, p := range parts {
		if p == "" {
			continue
		}
		b.WriteString(strings.ToUpper(p[:1]) + p[1:])
	}
	return b.String()
}

func pascalToSnake(s string) string {
	var b strings.Builder
	for i, r := range s {
		if r >= 'A' && r <= 'Z' {
			if i > 0 {
				b.WriteByte('_')
			}
			b.WriteRune(r + ('a' - 'A'))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
