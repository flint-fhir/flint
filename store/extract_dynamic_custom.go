package store

import (
	"strings"

	"google.golang.org/protobuf/reflect/protoreflect"
)

func extractCustomSearchParamsFromMessage(idx *SearchIndexes, tenantID, resType, resID string, msg protoreflect.Message, customDefs []CustomSearchParamDef) {
	if !msg.IsValid() || len(customDefs) == 0 {
		return
	}
	for _, def := range customDefs {
		if def.Code == "" || def.Expression == "" {
			continue
		}
		for branch := range strings.SplitSeq(def.Expression, "|") {
			branch = strings.TrimSpace(branch)
			if branch == "" {
				continue
			}
			// Strip outer parentheses if any
			for strings.HasPrefix(branch, "(") && strings.HasSuffix(branch, ")") {
				branch = strings.TrimSpace(branch[1 : len(branch)-1])
			}
			segments := splitFHIRPathSegments(branch)
			if len(segments) == 0 {
				continue
			}
			first := segments[0]
			if len(first) > 0 && first[0] >= 'A' && first[0] <= 'Z' {
				if !strings.EqualFold(first, resType) && first != "Resource" && first != "DomainResource" {
					continue
				}
				segments = segments[1:]
			}
			if len(segments) == 0 {
				continue
			}
			// Root-level extension.where(url=...) is already extracted by extractExtensionsFromMessage
			if (segments[0] == "extension" || segments[0] == "modifierExtension") && len(segments) <= 2 {
				continue
			}
			walkCustomPathAndExtract(idx, tenantID, resType, resID, msg, segments, def)
		}
	}
}

func splitFHIRPathSegments(expr string) []string {
	var out []string
	var cur strings.Builder
	depth := 0
	var quote byte
	for i := 0; i < len(expr); i++ {
		c := expr[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			cur.WriteByte(c)
			continue
		}
		if c == '\'' || c == '"' {
			quote = c
			cur.WriteByte(c)
			continue
		}
		if c == '(' {
			depth++
			cur.WriteByte(c)
			continue
		}
		if c == ')' {
			if depth > 0 {
				depth--
			}
			cur.WriteByte(c)
			continue
		}
		if c == '.' && depth == 0 {
			if s := strings.TrimSpace(cur.String()); s != "" {
				out = append(out, s)
			}
			cur.Reset()
			continue
		}
		cur.WriteByte(c)
	}
	if s := strings.TrimSpace(cur.String()); s != "" {
		out = append(out, s)
	}
	return out
}

func walkCustomPathAndExtract(idx *SearchIndexes, tenantID, resType, resID string, curMsg protoreflect.Message, segments []string, def CustomSearchParamDef) {
	if !curMsg.IsValid() {
		return
	}
	if len(segments) == 0 {
		extractTypedValueIntoSpName(idx, tenantID, resType, resID, curMsg, "", "", "", def.Code, def.Type)
		return
	}

	seg := strings.TrimSpace(segments[0])
	rest := segments[1:]

	// Support .where(url='...') predicate on extension
	if strings.HasPrefix(seg, "where(") {
		urlFilter := parseWhereURLFilter(seg)
		if urlFilter != "" && !strings.EqualFold(extractExtensionURL(curMsg), urlFilter) {
			return
		}
		walkCustomPathAndExtract(idx, tenantID, resType, resID, curMsg, rest, def)
		return
	}
	if strings.HasPrefix(seg, "extension(") && strings.HasSuffix(seg, ")") {
		urlFilter := strings.Trim(strings.TrimSpace(seg[len("extension("):len(seg)-1]), `"'`)
		for _, extFieldName := range []string{"extension", "modifier_extension"} {
			fd := curMsg.Descriptor().Fields().ByName(protoreflect.Name(extFieldName))
			if fd == nil || !curMsg.Has(fd) || !fd.IsList() {
				continue
			}
			list := curMsg.Get(fd).List()
			for i := 0; i < list.Len(); i++ {
				extMsg := list.Get(i).Message()
				if strings.EqualFold(extractExtensionURL(extMsg), urlFilter) {
					if len(rest) == 0 {
						extractExtensionValuesIntoIndex(idx, tenantID, resType, resID, extMsg, urlFilter, def.Code, def.Type, 0)
					} else {
						walkCustomPathAndExtract(idx, tenantID, resType, resID, extMsg, rest, def)
					}
				}
			}
		}
		return
	}

	// Strip FHIRPath .as(Type) or [x] suffix
	cleanSeg := strings.TrimSuffix(seg, "[x]")
	if openIdx := strings.IndexByte(cleanSeg, '('); openIdx != -1 {
		cleanSeg = strings.TrimSpace(cleanSeg[:openIdx])
	}

	md := curMsg.Descriptor()
	fd := findProtoFieldByFHIRPathSegment(md, cleanSeg)
	if fd == nil {
		// Check if curMsg is a choice[x] wrapper (has oneof "choice") and step into its active choice field
		if md.Oneofs().ByName("choice") != nil {
			curMsg.Range(func(cfd protoreflect.FieldDescriptor, cval protoreflect.Value) bool {
				if cfd.Kind() == protoreflect.MessageKind {
					walkCustomPathAndExtract(idx, tenantID, resType, resID, cval.Message(), segments, def)
				}
				return true
			})
		}
		return
	}
	if !curMsg.Has(fd) || fd.Kind() != protoreflect.MessageKind {
		return
	}

	stepInto := func(childMsg protoreflect.Message) {
		if !childMsg.IsValid() {
			return
		}
		// Unwrap choice[x] wrapper automatically when at leaf or when next segment targets inner fields
		if childMsg.Descriptor().Oneofs().ByName("choice") != nil {
			childMsg.Range(func(cfd protoreflect.FieldDescriptor, cval protoreflect.Value) bool {
				if cfd.Kind() == protoreflect.MessageKind {
					walkCustomPathAndExtract(idx, tenantID, resType, resID, cval.Message(), rest, def)
				}
				return true
			})
			return
		}
		walkCustomPathAndExtract(idx, tenantID, resType, resID, childMsg, rest, def)
	}

	if fd.IsList() {
		list := curMsg.Get(fd).List()
		for i := 0; i < list.Len(); i++ {
			stepInto(list.Get(i).Message())
		}
	} else {
		stepInto(curMsg.Get(fd).Message())
	}
}

func findProtoFieldByFHIRPathSegment(md protoreflect.MessageDescriptor, seg string) protoreflect.FieldDescriptor {
	if md == nil || seg == "" {
		return nil
	}
	fields := md.Fields()
	if fd := fields.ByJSONName(seg); fd != nil {
		return fd
	}
	if fd := fields.ByName(protoreflect.Name(seg)); fd != nil {
		return fd
	}
	snake := strings.ReplaceAll(camelToKebab(seg), "-", "_")
	if fd := fields.ByName(protoreflect.Name(snake)); fd != nil {
		return fd
	}
	if fd := fields.ByName(protoreflect.Name(snake + "_value")); fd != nil {
		return fd
	}
	// Choice[x] prefix match (e.g., "valueQuantity" or "medicationCodeableConcept" -> "value" or "medication")
	for i := 0; i < fields.Len(); i++ {
		fd := fields.Get(i)
		prefix := fd.JSONName()
		if strings.HasPrefix(seg, prefix) && len(seg) > len(prefix) && seg[len(prefix)] >= 'A' && seg[len(prefix)] <= 'Z' {
			if fd.Kind() == protoreflect.MessageKind && fd.Message().Oneofs().ByName("choice") != nil {
				return fd
			}
		}
	}
	return nil
}

func parseWhereURLFilter(whereSeg string) string {
	for _, quote := range []byte{'\'', '"'} {
		first := strings.IndexByte(whereSeg, quote)
		if first != -1 {
			last := strings.LastIndexByte(whereSeg, quote)
			if last > first {
				return strings.TrimSpace(whereSeg[first+1 : last])
			}
		}
	}
	return ""
}
