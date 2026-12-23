package store

import (
	"fmt"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/fhirutil"
)

func extractContainedResourcesFromRoot(idx *SearchIndexes, tenantID, resType, resID string, msg protoreflect.Message) {
	if idx == nil || !msg.IsValid() || resID == "" {
		return
	}
	containedFD := msg.Descriptor().Fields().ByName("contained")
	if containedFD == nil || !msg.Has(containedFD) || !containedFD.IsList() {
		return
	}
	list := msg.Get(containedFD).List()
	if list.Len() == 0 {
		return
	}

	r4Descs := fhirutil.AllR4ResourceDescriptors()
	containedTypeByID := make(map[string]string, list.Len())
	containedIdxByID := make(map[string]*SearchIndexes, list.Len())

	for i := 0; i < list.Len(); i++ {
		anyMsg := list.Get(i).Message()
		if !anyMsg.IsValid() {
			continue
		}
		typeURLFD := anyMsg.Descriptor().Fields().ByName("type_url")
		valFD := anyMsg.Descriptor().Fields().ByName("value")
		if typeURLFD == nil || valFD == nil || !anyMsg.Has(typeURLFD) || !anyMsg.Has(valFD) {
			continue
		}
		typeURL := anyMsg.Get(typeURLFD).String()
		valBytes := anyMsg.Get(valFD).Bytes()
		if len(valBytes) == 0 {
			continue
		}
		var containedResType string
		if dotIdx := strings.LastIndexByte(typeURL, '.'); dotIdx != -1 && dotIdx+1 < len(typeURL) {
			containedResType = typeURL[dotIdx+1:]
		} else if slashIdx := strings.LastIndexByte(typeURL, '/'); slashIdx != -1 && slashIdx+1 < len(typeURL) {
			containedResType = typeURL[slashIdx+1:]
		}
		containedMD := r4Descs[containedResType]
		if containedMD == nil {
			continue
		}
		containedMsg := dynamicpb.NewMessage(containedMD)
		if err := proto.Unmarshal(valBytes, containedMsg); err != nil {
			continue
		}
		var containedID string
		if idFD := containedMD.Fields().ByName("id"); idFD != nil && containedMsg.Has(idFD) {
			containedID = strings.TrimPrefix(strings.TrimSpace(extractWrappedString(containedMsg.Get(idFD).Message())), "#")
		}
		if containedID == "" {
			containedID = fmt.Sprintf("contained-%d", i+1)
		}
		syntheticID := resType + "/" + resID + "#" + containedID
		cIdx := &SearchIndexes{}
		extractFromMessage(cIdx, tenantID, containedResType, syntheticID, containedMsg, "", 0)

		idx.Strings = append(idx.Strings, cIdx.Strings...)
		idx.Tokens = append(idx.Tokens, cIdx.Tokens...)
		idx.Dates = append(idx.Dates, cIdx.Dates...)
		idx.Quantities = append(idx.Quantities, cIdx.Quantities...)
		idx.References = append(idx.References, cIdx.References...)
		idx.URIs = append(idx.URIs, cIdx.URIs...)

		// Also index contained strings and tokens under the parent resource for _content full-text search
		for _, sRow := range cIdx.Strings {
			if sRow.SpValue != "" {
				idx.Strings = append(idx.Strings, SpidxString{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   "_content",
					SpValue:  sRow.SpValue,
				})
			}
		}
		for _, tRow := range cIdx.Tokens {
			if tRow.SpValue != "" {
				idx.Tokens = append(idx.Tokens, SpidxToken{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   "_content",
					SpSystem: tRow.SpSystem,
					SpValue:  tRow.SpValue,
				})
			}
		}

		containedTypeByID[containedID] = containedResType
		containedIdxByID[containedID] = cIdx
	}

	if len(containedTypeByID) > 0 {
		extractFragmentReferencesFromMessage(idx, tenantID, resType, resID, msg, "", 0, containedTypeByID, containedIdxByID)
	}
}

func extractFragmentReferencesFromMessage(
	idx *SearchIndexes,
	tenantID, resType, resID string,
	msg protoreflect.Message,
	parentField string,
	depth int,
	containedTypeByID map[string]string,
	containedIdxByID map[string]*SearchIndexes,
) {
	if !msg.IsValid() || depth > 2 {
		return
	}
	msg.Range(func(fd protoreflect.FieldDescriptor, val protoreflect.Value) bool {
		if fd.Kind() != protoreflect.MessageKind {
			return true
		}
		fieldName := string(fd.Name())
		switch fieldName {
		case "id", "meta", "text", "contained", "extension", "modifier_extension":
			return true
		}
		visit := func(subMsg protoreflect.Message) {
			if !subMsg.IsValid() {
				return
			}
			if string(subMsg.Descriptor().FullName()) == "google.fhir.r4.core.Reference" {
				var localID string
				if uriFD := subMsg.Descriptor().Fields().ByName("uri"); uriFD != nil && subMsg.Has(uriFD) {
					raw := strings.TrimSpace(extractWrappedString(subMsg.Get(uriFD).Message()))
					if strings.HasPrefix(raw, "#") {
						localID = strings.TrimPrefix(raw, "#")
					}
				}
				if localID == "" {
					if fragFD := subMsg.Descriptor().Fields().ByName("fragment"); fragFD != nil && subMsg.Has(fragFD) {
						localID = strings.TrimPrefix(strings.TrimSpace(extractWrappedString(subMsg.Get(fragFD).Message())), "#")
					}
				}
				if localID == "" {
					return
				}
				spNames := mapReferenceSpNames(resType, fieldName, parentField)
				targetType := containedTypeByID[localID]
				if targetType == "" && len(spNames) > 0 {
					targetType = inferChainedTargetType(spNames[0])
				}
				syntheticID := resType + "/" + resID + "#" + localID
				for _, spName := range spNames {
					idx.References = append(idx.References,
						SpidxReference{
							TenantID:   tenantID,
							ResType:    resType,
							ResID:      resID,
							SpName:     spName,
							TargetType: targetType,
							TargetID:   syntheticID,
						},
						SpidxReference{
							TenantID:   tenantID,
							ResType:    resType,
							ResID:      resID,
							SpName:     spName,
							TargetType: targetType,
							TargetID:   "#" + localID,
						},
						SpidxReference{
							TenantID:   tenantID,
							ResType:    resType,
							ResID:      resID,
							SpName:     spName,
							TargetType: targetType,
							TargetID:   localID,
						},
					)
					if spName == "medication" {
						if cIdx := containedIdxByID[localID]; cIdx != nil {
							for _, tok := range cIdx.Tokens {
								if tok.SpName == "code" {
									idx.Tokens = append(idx.Tokens, SpidxToken{
										TenantID: tenantID,
										ResType:  resType,
										ResID:    resID,
										SpName:   "code",
										SpSystem: tok.SpSystem,
										SpValue:  tok.SpValue,
									})
								}
							}
							for _, str := range cIdx.Strings {
								if str.SpName == "code:text" {
									idx.Strings = append(idx.Strings, SpidxString{
										TenantID: tenantID,
										ResType:  resType,
										ResID:    resID,
										SpName:   "code:text",
										SpValue:  str.SpValue,
									})
								}
							}
						}
					}
				}
				return
			}
			nextParent := fieldName
			if parentField != "" {
				nextParent = parentField
			}
			extractFragmentReferencesFromMessage(idx, tenantID, resType, resID, subMsg, nextParent, depth+1, containedTypeByID, containedIdxByID)
		}
		if fd.IsList() {
			list := val.List()
			for i := 0; i < list.Len(); i++ {
				visit(list.Get(i).Message())
			}
		} else {
			visit(val.Message())
		}
		return true
	})
}
