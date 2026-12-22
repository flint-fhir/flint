package server

import (
	"sort"
	"strings"
	"sync"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/pkg/fhirutil"
)

type fhirModelFieldInfo struct {
	types  []string
	isList bool
}

type fhirModelTypeInfo struct {
	name             string
	parent           string
	fields           map[string]fhirModelFieldInfo
	disallowedChoice map[string]string // e.g. "valueQuantity" -> "value"
}

type fhirModelRegistry struct {
	types            map[string]*fhirModelTypeInfo
	descendantsCache sync.Map // string -> []string
}

var (
	globalFHIRModelOnce sync.Once
	globalFHIRModel     *fhirModelRegistry
)

var protoWrapperToFHIRPrimitive = map[string]string{
	"Boolean":      "boolean",
	"Integer":      "integer",
	"Integer64":    "integer64",
	"String":       "string",
	"Decimal":      "decimal",
	"Uri":          "uri",
	"Url":          "url",
	"Canonical":    "canonical",
	"Base64Binary": "base64Binary",
	"Instant":      "instant",
	"Date":         "date",
	"DateTime":     "dateTime",
	"Time":         "time",
	"Code":         "code",
	"Oid":          "oid",
	"Id":           "id",
	"Markdown":     "markdown",
	"UnsignedInt":  "unsignedInt",
	"PositiveInt":  "positiveInt",
	"Uuid":         "uuid",
	"Xhtml":        "xhtml",
}

func getFHIRModelRegistry() *fhirModelRegistry {
	globalFHIRModelOnce.Do(func() {
		globalFHIRModel = buildFHIRModelRegistry()
	})
	return globalFHIRModel
}

func buildFHIRModelRegistry() *fhirModelRegistry {
	reg := &fhirModelRegistry{
		types: make(map[string]*fhirModelTypeInfo, 512),
	}

	// Base abstract & synthetic FHIRPath types
	reg.types["Base"] = &fhirModelTypeInfo{
		name:             "Base",
		parent:           "Any",
		fields:           map[string]fhirModelFieldInfo{},
		disallowedChoice: map[string]string{},
	}
	reg.types["Element"] = &fhirModelTypeInfo{
		name:   "Element",
		parent: "Base",
		fields: map[string]fhirModelFieldInfo{
			"id":        {types: []string{"string"}, isList: false},
			"extension": {types: []string{"Extension"}, isList: true},
		},
		disallowedChoice: map[string]string{},
	}
	reg.types["BackboneElement"] = &fhirModelTypeInfo{
		name:   "BackboneElement",
		parent: "Element",
		fields: map[string]fhirModelFieldInfo{
			"modifierExtension": {types: []string{"Extension"}, isList: true},
		},
		disallowedChoice: map[string]string{},
	}
	reg.types["Resource"] = &fhirModelTypeInfo{
		name:   "Resource",
		parent: "Base",
		fields: map[string]fhirModelFieldInfo{
			"id":            {types: []string{"id"}, isList: false},
			"meta":          {types: []string{"Meta"}, isList: false},
			"implicitRules": {types: []string{"uri"}, isList: false},
			"language":      {types: []string{"code"}, isList: false},
		},
		disallowedChoice: map[string]string{},
	}
	reg.types["DomainResource"] = &fhirModelTypeInfo{
		name:   "DomainResource",
		parent: "Resource",
		fields: map[string]fhirModelFieldInfo{
			"text":              {types: []string{"Narrative"}, isList: false},
			"contained":         {types: []string{"Resource"}, isList: true},
			"extension":         {types: []string{"Extension"}, isList: true},
			"modifierExtension": {types: []string{"Extension"}, isList: true},
		},
		disallowedChoice: map[string]string{},
	}
	reg.types["System.TypeInfo"] = &fhirModelTypeInfo{
		name:   "System.TypeInfo",
		parent: "Any",
		fields: map[string]fhirModelFieldInfo{
			"namespace": {types: []string{"System.String"}, isList: false},
			"name":      {types: []string{"System.String"}, isList: false},
		},
		disallowedChoice: map[string]string{},
	}

	// Register all FHIR primitive types (inherit from Element)
	for prim, parent := range knownFHIRPrimitiveTypes {
		if _, exists := reg.types[prim]; !exists {
			reg.types[prim] = &fhirModelTypeInfo{
				name:             prim,
				parent:           parent,
				fields:           map[string]fhirModelFieldInfo{},
				disallowedChoice: map[string]string{},
			}
		}
	}

	// Walk all compiled R4 protobuf descriptors (resources, datatypes, nested BackboneElements)
	allDescs := fhirutil.AllR4ResourceDescriptors()
	for _, md := range allDescs {
		reg.registerMessageDescriptor(md, true)
	}

	// Ensure Quantity profile subtypes exist and inherit Quantity's fields via parent chain
	for ct, parent := range knownFHIRComplexTypes {
		if existing, ok := reg.types[ct]; ok {
			if existing.parent == "" {
				existing.parent = parent
			}
		} else {
			reg.types[ct] = &fhirModelTypeInfo{
				name:             ct,
				parent:           parent,
				fields:           map[string]fhirModelFieldInfo{},
				disallowedChoice: map[string]string{},
			}
		}
	}

	// ViewDefinition (SQL-on-FHIR v2 custom logical resource supported by Flint)
	if _, ok := reg.types["ViewDefinition"]; !ok {
		reg.types["ViewDefinition"] = &fhirModelTypeInfo{
			name:   "ViewDefinition",
			parent: "DomainResource",
			fields: map[string]fhirModelFieldInfo{
				"url":      {types: []string{"uri"}, isList: false},
				"name":     {types: []string{"string"}, isList: false},
				"status":   {types: []string{"code"}, isList: false},
				"resource": {types: []string{"code"}, isList: false},
				"constant": {types: []string{"BackboneElement"}, isList: true},
				"select":   {types: []string{"BackboneElement"}, isList: true},
				"where":    {types: []string{"BackboneElement"}, isList: true},
			},
			disallowedChoice: map[string]string{},
		}
	}

	return reg
}

func descriptorFHIRTypeName(md protoreflect.MessageDescriptor) (string, bool) {
	if md == nil {
		return "", false
	}
	full := string(md.FullName())
	const prefix = "google.fhir.r4.core."
	rest := strings.TrimPrefix(full, prefix)
	if rest == "ContainedResource" {
		return "Resource", false
	}
	if !strings.Contains(rest, ".") {
		if prim, isPrim := protoWrapperToFHIRPrimitive[rest]; isPrim {
			return prim, false
		}
	}
	// Bound code wrapper messages (e.g. Patient.GenderCode, Observation.StatusCode) have an Enum "value" field
	if valFD := md.Fields().ByName("value"); valFD != nil && valFD.Kind() == protoreflect.EnumKind {
		return "code", false
	}
	// Primitive wrapper messages with value_us or scalar value
	if md.Fields().ByName("value_us") != nil {
		if prim, ok := protoWrapperToFHIRPrimitive[string(md.Name())]; ok {
			return prim, false
		}
		return "dateTime", false
	}
	if valFD := md.Fields().ByName("value"); valFD != nil && valFD.Kind() != protoreflect.MessageKind {
		if prim, ok := protoWrapperToFHIRPrimitive[string(md.Name())]; ok {
			return prim, false
		}
		switch valFD.Kind() {
		case protoreflect.BoolKind:
			return "boolean", false
		case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Uint32Kind:
			return "integer", false
		case protoreflect.StringKind:
			return "string", false
		default:
			return "string", false
		}
	}
	return rest, true
}

func normalizeProtoJSONFieldName(jsonName string) string {
	switch jsonName {
	case "classValue":
		return "class"
	case "stringValue":
		return "string"
	default:
		return jsonName
	}
}

func (r *fhirModelRegistry) registerMessageDescriptor(md protoreflect.MessageDescriptor, isTopResource bool) string {
	typeName, isComplexOrResource := descriptorFHIRTypeName(md)
	if !isComplexOrResource || typeName == "" {
		return typeName
	}
	if _, exists := r.types[typeName]; exists {
		return typeName
	}

	parent := "BackboneElement"
	if isTopResource || knownFHIRResourceTypes[typeName] {
		if typeName == "Bundle" || typeName == "Parameters" || typeName == "Binary" {
			parent = "Resource"
		} else {
			parent = "DomainResource"
		}
	} else if p, ok := knownFHIRComplexTypes[typeName]; ok {
		parent = p
	}

	info := &fhirModelTypeInfo{
		name:             typeName,
		parent:           parent,
		fields:           make(map[string]fhirModelFieldInfo),
		disallowedChoice: make(map[string]string),
	}
	r.types[typeName] = info

	fields := md.Fields()
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		fieldName := normalizeProtoJSONFieldName(fd.JSONName())
		if fd.Kind() != protoreflect.MessageKind || fd.Message() == nil {
			var scalarType string
			switch fd.Kind() {
			case protoreflect.BoolKind:
				scalarType = "boolean"
			case protoreflect.Int32Kind, protoreflect.Sint32Kind, protoreflect.Int64Kind:
				scalarType = "integer"
			default:
				scalarType = "string"
			}
			info.fields[fieldName] = fhirModelFieldInfo{types: []string{scalarType}, isList: fd.IsList()}
			continue
		}

		fmd := fd.Message()
		if fmd.Oneofs().ByName("choice") != nil {
			var choiceTypes []string
			choiceFields := fmd.Fields()
			for j := 0; j < choiceFields.Len(); j++ {
				cfd := choiceFields.Get(j)
				optName := normalizeProtoJSONFieldName(cfd.JSONName())
				if len(optName) > 0 {
					expanded := fieldName + strings.ToUpper(optName[:1]) + optName[1:]
					info.disallowedChoice[expanded] = fieldName
				}
				if cfd.Kind() == protoreflect.MessageKind && cfd.Message() != nil {
					ct := r.registerMessageDescriptor(cfd.Message(), false)
					if ct != "" {
						choiceTypes = appendUniqueType(choiceTypes, ct)
					}
				}
			}
			info.fields[fieldName] = fhirModelFieldInfo{types: choiceTypes, isList: fd.IsList()}
			continue
		}

		childType := r.registerMessageDescriptor(fmd, false)
		if childType != "" {
			// Refine date/instant ambiguity where needed ( matches schemas.go )
			info.fields[fieldName] = fhirModelFieldInfo{types: []string{childType}, isList: fd.IsList()}
		}
	}

	return typeName
}

func (r *fhirModelRegistry) lookupFieldOnType(typeName, field string) ([]string, string, bool) {
	if strings.HasPrefix(typeName, "System.") && typeName != "System.TypeInfo" {
		if typeName == "System.Quantity" {
			typeName = "Quantity"
		} else {
			return nil, "", false
		}
	}
	visited := make(map[string]bool, 8)
	cur := typeName
	for cur != "" && !visited[cur] {
		visited[cur] = true
		ti, ok := r.types[cur]
		if !ok {
			if p, okP := knownFHIRPrimitiveTypes[cur]; okP {
				cur = p
				continue
			}
			if p, okC := knownFHIRComplexTypes[cur]; okC {
				cur = p
				continue
			}
			break
		}
		if baseChoice, bad := ti.disallowedChoice[field]; bad {
			return nil, baseChoice, false
		}
		if fi, hasField := ti.fields[field]; hasField {
			return fi.types, "", true
		}
		cur = ti.parent
	}
	return nil, "", false
}

func (r *fhirModelRegistry) directChildTypes(typeName string) []string {
	var out []string
	visited := make(map[string]bool, 8)
	cur := typeName
	for cur != "" && !visited[cur] {
		visited[cur] = true
		ti, ok := r.types[cur]
		if !ok {
			break
		}
		for _, fi := range ti.fields {
			for _, ft := range fi.types {
				out = appendUniqueType(out, ft)
			}
		}
		cur = ti.parent
	}
	return out
}

func (r *fhirModelRegistry) descendantTypes(typeName string) []string {
	if cached, ok := r.descendantsCache.Load(typeName); ok {
		return cached.([]string)
	}
	seen := make(map[string]bool, 64)
	var queue []string
	for _, ct := range r.directChildTypes(typeName) {
		if !seen[ct] {
			seen[ct] = true
			queue = append(queue, ct)
		}
	}
	for len(queue) > 0 {
		head := queue[0]
		queue = queue[1:]
		if head == "Resource" || head == "Any" {
			seen["Any"] = true
			continue
		}
		for _, ct := range r.directChildTypes(head) {
			if !seen[ct] {
				seen[ct] = true
				queue = append(queue, ct)
			}
		}
	}
	res := make([]string, 0, len(seen))
	for t := range seen {
		res = append(res, t)
	}
	sort.Strings(res)
	r.descendantsCache.Store(typeName, res)
	return res
}

func (r *fhirModelRegistry) lookupFieldWildcard(field string) ([]string, bool) {
	var out []string
	for _, ti := range r.types {
		if fi, ok := ti.fields[field]; ok {
			for _, ft := range fi.types {
				out = appendUniqueType(out, ft)
			}
		}
	}
	if len(out) == 0 {
		return nil, false
	}
	sort.Strings(out)
	return out, true
}
