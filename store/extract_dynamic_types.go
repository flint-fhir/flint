package store

import (
	"strings"
	"time"

	"google.golang.org/protobuf/reflect/protoreflect"

	"github.com/flint-fhir/flint/pkg/fhirutil"
)

func extractWrappedString(msg protoreflect.Message) string {
	if !msg.IsValid() {
		return ""
	}
	valFD := msg.Descriptor().Fields().ByName("value")
	if valFD == nil || !msg.Has(valFD) || valFD.Kind() != protoreflect.StringKind {
		return ""
	}
	return msg.Get(valFD).String()
}

func extractEnumWrapper(msg protoreflect.Message) (string, bool) {
	if !msg.IsValid() {
		return "", false
	}
	valFD := msg.Descriptor().Fields().ByName("value")
	if valFD == nil || valFD.Kind() != protoreflect.EnumKind || !msg.Has(valFD) {
		return "", false
	}
	enumNum := msg.Get(valFD).Enum()
	if enumNum == 0 {
		return "", false
	}
	ev := valFD.Enum().Values().ByNumber(enumNum)
	if ev == nil {
		return "", false
	}
	return strings.ToLower(strings.ReplaceAll(string(ev.Name()), "_", "-")), true
}

func extractIdentifier(msg protoreflect.Message) (string, string) {
	var sys, val string
	if sysFD := msg.Descriptor().Fields().ByName("system"); sysFD != nil && msg.Has(sysFD) {
		sys = extractWrappedString(msg.Get(sysFD).Message())
	}
	if valFD := msg.Descriptor().Fields().ByName("value"); valFD != nil && msg.Has(valFD) {
		val = extractWrappedString(msg.Get(valFD).Message())
	}
	return sys, val
}

func extractCodingToken(idx *SearchIndexes, tenantID, resType, resID string, codingMsg protoreflect.Message, spNames []string) {
	var sys, code, display string
	if sysFD := codingMsg.Descriptor().Fields().ByName("system"); sysFD != nil && codingMsg.Has(sysFD) {
		sys = extractWrappedString(codingMsg.Get(sysFD).Message())
	}
	if codeFD := codingMsg.Descriptor().Fields().ByName("code"); codeFD != nil && codingMsg.Has(codeFD) {
		code = extractWrappedString(codingMsg.Get(codeFD).Message())
	}
	if dispFD := codingMsg.Descriptor().Fields().ByName("display"); dispFD != nil && codingMsg.Has(dispFD) {
		display = fhirutil.NormalizeString(extractWrappedString(codingMsg.Get(dispFD).Message()))
	}
	for _, spName := range spNames {
		if code != "" {
			idx.Tokens = append(idx.Tokens, SpidxToken{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   spName,
				SpSystem: sys,
				SpValue:  code,
			})
		}
		if display != "" {
			idx.Strings = append(idx.Strings, SpidxString{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   spName + ":text",
				SpValue:  display,
			})
		}
	}
}

func extractCodingTextStrings(idx *SearchIndexes, tenantID, resType, resID string, codingMsg protoreflect.Message, spNames []string) {
	if !codingMsg.IsValid() {
		return
	}
	if dispFD := codingMsg.Descriptor().Fields().ByName("display"); dispFD != nil && codingMsg.Has(dispFD) {
		if display := fhirutil.NormalizeString(extractWrappedString(codingMsg.Get(dispFD).Message())); display != "" {
			for _, spName := range spNames {
				idx.Strings = append(idx.Strings, SpidxString{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   spName + ":text",
					SpValue:  display,
				})
			}
		}
	}
}

func extractCodeableConceptTextStrings(idx *SearchIndexes, tenantID, resType, resID string, ccMsg protoreflect.Message, spNames []string) {
	if !ccMsg.IsValid() {
		return
	}
	if codingFD := ccMsg.Descriptor().Fields().ByName("coding"); codingFD != nil && ccMsg.Has(codingFD) {
		list := ccMsg.Get(codingFD).List()
		for i := 0; i < list.Len(); i++ {
			extractCodingTextStrings(idx, tenantID, resType, resID, list.Get(i).Message(), spNames)
		}
	}
	if txtFD := ccMsg.Descriptor().Fields().ByName("text"); txtFD != nil && ccMsg.Has(txtFD) {
		if txt := fhirutil.NormalizeString(extractWrappedString(ccMsg.Get(txtFD).Message())); txt != "" {
			for _, spName := range spNames {
				idx.Strings = append(idx.Strings, SpidxString{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   spName + ":text",
					SpValue:  txt,
				})
			}
		}
	}
}

func extractCodeableConceptTokens(idx *SearchIndexes, tenantID, resType, resID string, ccMsg protoreflect.Message, spNames []string) {
	codingFD := ccMsg.Descriptor().Fields().ByName("coding")
	if codingFD != nil && ccMsg.Has(codingFD) {
		list := ccMsg.Get(codingFD).List()
		for i := 0; i < list.Len(); i++ {
			extractCodingToken(idx, tenantID, resType, resID, list.Get(i).Message(), spNames)
		}
	}
	if txtFD := ccMsg.Descriptor().Fields().ByName("text"); txtFD != nil && ccMsg.Has(txtFD) {
		if txt := fhirutil.NormalizeString(extractWrappedString(ccMsg.Get(txtFD).Message())); txt != "" {
			for _, spName := range spNames {
				idx.Strings = append(idx.Strings, SpidxString{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   spName + ":text",
					SpValue:  txt,
				})
			}
		}
	}
}

func extractIdentifierOfTypeTokens(idx *SearchIndexes, tenantID, resType, resID string, idMsg protoreflect.Message, spName string) {
	if idx == nil || !idMsg.IsValid() {
		return
	}
	_, val := extractIdentifier(idMsg)
	val = strings.TrimSpace(val)
	if val == "" {
		return
	}
	typeFD := idMsg.Descriptor().Fields().ByName("type")
	if typeFD == nil || !idMsg.Has(typeFD) || typeFD.Kind() != protoreflect.MessageKind {
		return
	}
	typeMsg := idMsg.Get(typeFD).Message()
	if !typeMsg.IsValid() {
		return
	}
	codingFD := typeMsg.Descriptor().Fields().ByName("coding")
	if codingFD == nil || !typeMsg.Has(codingFD) {
		return
	}
	list := typeMsg.Get(codingFD).List()
	for i := 0; i < list.Len(); i++ {
		codingMsg := list.Get(i).Message()
		if !codingMsg.IsValid() {
			continue
		}
		var typeSys, typeCode string
		if sysFD := codingMsg.Descriptor().Fields().ByName("system"); sysFD != nil && codingMsg.Has(sysFD) {
			typeSys = strings.TrimSpace(extractWrappedString(codingMsg.Get(sysFD).Message()))
		}
		if codeFD := codingMsg.Descriptor().Fields().ByName("code"); codeFD != nil && codingMsg.Has(codeFD) {
			typeCode = strings.TrimSpace(extractWrappedString(codingMsg.Get(codeFD).Message()))
		}
		if typeCode != "" {
			idx.Tokens = append(idx.Tokens, SpidxToken{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   spName + ":of-type",
				SpSystem: typeSys + "|" + typeCode,
				SpValue:  val,
			})
		}
	}
}

func appendTokenTextFromMessage(idx *SearchIndexes, tenantID, resType, resID string, msg protoreflect.Message, parentField string, depth int) {
	if idx == nil || !msg.IsValid() || depth > 2 {
		return
	}
	if depth == 0 && !strings.Contains(resID, "#") {
		extractExtensionsContainedAndCustomFromRoot(idx, tenantID, resType, resID, msg)
		if resType == "ExplanationOfBenefit" {
			extractExplanationOfBenefitDates(idx, tenantID, resType, resID, msg)
		}
	}
	msg.Range(func(fd protoreflect.FieldDescriptor, val protoreflect.Value) bool {
		fieldName := string(fd.Name())
		switch fieldName {
		case "text":
			if depth == 0 && fd.Kind() == protoreflect.MessageKind && !fd.IsList() {
				extractNarrativeFromMessage(idx, tenantID, resType, resID, val.Message())
			}
			return true
		case "id", "meta", "implicit_rules", "language", "contained", "extension", "modifier_extension":
			return true
		}
		if fd.Kind() != protoreflect.MessageKind {
			return true
		}
		visitMsg := func(subMsg protoreflect.Message) {
			if !subMsg.IsValid() {
				return
			}
			switch string(subMsg.Descriptor().FullName()) {
			case "google.fhir.r4.core.Identifier":
				spName := "identifier"
				if fieldName == "accession_identifier" {
					spName = "accession"
				}
				if typeFD := subMsg.Descriptor().Fields().ByName("type"); typeFD != nil && subMsg.Has(typeFD) && typeFD.Kind() == protoreflect.MessageKind {
					extractCodeableConceptTextStrings(idx, tenantID, resType, resID, subMsg.Get(typeFD).Message(), []string{spName})
				}
				extractIdentifierOfTypeTokens(idx, tenantID, resType, resID, subMsg, spName)
			case "google.fhir.r4.core.CodeableConcept":
				spNames := mapCodeableConceptSpNames(resType, fieldName, parentField)
				extractCodeableConceptTextStrings(idx, tenantID, resType, resID, subMsg, spNames)
			case "google.fhir.r4.core.Coding":
				spNames := mapCodeableConceptSpNames(resType, fieldName, parentField)
				extractCodingTextStrings(idx, tenantID, resType, resID, subMsg, spNames)
			case "google.fhir.r4.core.ContactPoint":
				extractContactPointTokens(idx, tenantID, resType, resID, subMsg)
			default:
				nextParent := fieldName
				if parentField != "" {
					nextParent = parentField
				}
				appendTokenTextFromMessage(idx, tenantID, resType, resID, subMsg, nextParent, depth+1)
			}
		}
		if fd.IsList() {
			list := val.List()
			for i := 0; i < list.Len(); i++ {
				visitMsg(list.Get(i).Message())
			}
			return true
		}
		visitMsg(val.Message())
		return true
	})
}

func extractReferenceIndex(idx *SearchIndexes, tenantID, resType, resID string, refMsg protoreflect.Message, spNames []string) {
	if identFD := refMsg.Descriptor().Fields().ByName("identifier"); identFD != nil && refMsg.Has(identFD) && identFD.Kind() == protoreflect.MessageKind {
		sys, val := extractIdentifier(refMsg.Get(identFD).Message())
		if val != "" {
			seenLogical := make(map[string]bool)
			addLogical := func(name string) {
				key := name + ":identifier"
				if seenLogical[key] {
					return
				}
				seenLogical[key] = true
				idx.Tokens = append(idx.Tokens, SpidxToken{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   key,
					SpSystem: sys,
					SpValue:  val,
				})
			}
			for _, spName := range spNames {
				addLogical(spName)
				switch spName {
				case "subject", "beneficiary":
					addLogical("patient")
				case "patient":
					addLogical("subject")
				}
			}
		}
	}

	var targetType, targetID string
	refMsg.Range(func(fd protoreflect.FieldDescriptor, v protoreflect.Value) bool {
		name := string(fd.Name())
		if name == "uri" && fd.Kind() == protoreflect.MessageKind {
			raw := extractWrappedString(v.Message())
			if parts := strings.SplitN(raw, "/", 2); len(parts) == 2 {
				targetType = parts[0]
				targetID = parts[1]
				if histIdx := strings.Index(targetID, "/_history/"); histIdx != -1 {
					targetID = targetID[:histIdx]
				}
				return false
			}
		}
		if strings.HasSuffix(name, "_id") && fd.Kind() == protoreflect.MessageKind {
			idVal := extractWrappedString(v.Message())
			if idVal != "" {
				if histIdx := strings.Index(idVal, "/_history/"); histIdx != -1 {
					idVal = idVal[:histIdx]
				}
				targetType = snakeToPascal(strings.TrimSuffix(name, "_id"))
				targetID = idVal
				return false
			}
		}
		return true
	})

	if targetID == "" {
		return
	}
	for _, spName := range spNames {
		idx.References = append(idx.References, SpidxReference{
			TenantID:   tenantID,
			ResType:    resType,
			ResID:      resID,
			SpName:     spName,
			TargetType: targetType,
			TargetID:   targetID,
		})
	}
	// If any reference directly targets a Patient (e.g., Beneficiary on Coverage, Patient on RelatedPerson/Goal/CarePlan/DocumentReference),
	// also index under "patient" so Patient compartment queries and ?patient= work uniformly.
	if targetType == "Patient" {
		hasPatient := false
		for _, spName := range spNames {
			if spName == "patient" || spName == "subject" {
				hasPatient = true
				break
			}
		}
		if !hasPatient {
			idx.References = append(idx.References, SpidxReference{
				TenantID:   tenantID,
				ResType:    resType,
				ResID:      resID,
				SpName:     "patient",
				TargetType: "Patient",
				TargetID:   targetID,
			})
		}
	}
}

func extractHumanNameStrings(idx *SearchIndexes, tenantID, resType, resID string, nameMsg protoreflect.Message) {
	if famFD := nameMsg.Descriptor().Fields().ByName("family"); famFD != nil && nameMsg.Has(famFD) {
		if fam := fhirutil.NormalizeString(extractWrappedString(nameMsg.Get(famFD).Message())); fam != "" {
			idx.Strings = append(idx.Strings,
				SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: "family", SpValue: fam},
				SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: "name", SpValue: fam},
			)
		}
	}
	if givFD := nameMsg.Descriptor().Fields().ByName("given"); givFD != nil && nameMsg.Has(givFD) {
		list := nameMsg.Get(givFD).List()
		for i := 0; i < list.Len(); i++ {
			if giv := fhirutil.NormalizeString(extractWrappedString(list.Get(i).Message())); giv != "" {
				idx.Strings = append(idx.Strings,
					SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: "given", SpValue: giv},
					SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: "name", SpValue: giv},
				)
			}
		}
	}
	if txtFD := nameMsg.Descriptor().Fields().ByName("text"); txtFD != nil && nameMsg.Has(txtFD) {
		if txt := fhirutil.NormalizeString(extractWrappedString(nameMsg.Get(txtFD).Message())); txt != "" {
			idx.Strings = append(idx.Strings,
				SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: "name", SpValue: txt},
			)
		}
	}
}

func extractContactPointTokens(idx *SearchIndexes, tenantID, resType, resID string, cpMsg protoreflect.Message) {
	if idx == nil || !cpMsg.IsValid() {
		return
	}
	var sys, val, use string
	if sysFD := cpMsg.Descriptor().Fields().ByName("system"); sysFD != nil && cpMsg.Has(sysFD) && sysFD.Kind() == protoreflect.MessageKind {
		sys, _ = extractEnumWrapper(cpMsg.Get(sysFD).Message())
	}
	if valFD := cpMsg.Descriptor().Fields().ByName("value"); valFD != nil && cpMsg.Has(valFD) && valFD.Kind() == protoreflect.MessageKind {
		val = strings.TrimSpace(extractWrappedString(cpMsg.Get(valFD).Message()))
	}
	if useFD := cpMsg.Descriptor().Fields().ByName("use"); useFD != nil && cpMsg.Has(useFD) && useFD.Kind() == protoreflect.MessageKind {
		use, _ = extractEnumWrapper(cpMsg.Get(useFD).Message())
	}
	if val != "" {
		idx.Tokens = append(idx.Tokens, SpidxToken{
			TenantID: tenantID,
			ResType:  resType,
			ResID:    resID,
			SpName:   "telecom",
			SpSystem: sys,
			SpValue:  val,
		})
	}
	if use != "" {
		idx.Tokens = append(idx.Tokens, SpidxToken{
			TenantID: tenantID,
			ResType:  resType,
			ResID:    resID,
			SpName:   "telecom-use",
			SpValue:  use,
		})
	}
}

func extractAddressStrings(idx *SearchIndexes, tenantID, resType, resID string, addrMsg protoreflect.Message) {
	addStr := func(spName, raw string) {
		norm := fhirutil.NormalizeString(raw)
		if norm == "" {
			return
		}
		if spName != "" && spName != "address" {
			idx.Strings = append(idx.Strings,
				SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: spName, SpValue: norm},
			)
		}
		idx.Strings = append(idx.Strings,
			SpidxString{TenantID: tenantID, ResType: resType, ResID: resID, SpName: "address", SpValue: norm},
		)
	}
	if fd := addrMsg.Descriptor().Fields().ByName("line"); fd != nil && addrMsg.Has(fd) && fd.IsList() {
		list := addrMsg.Get(fd).List()
		for i := 0; i < list.Len(); i++ {
			addStr("address", extractWrappedString(list.Get(i).Message()))
		}
	}
	if fd := addrMsg.Descriptor().Fields().ByName("city"); fd != nil && addrMsg.Has(fd) {
		addStr("address-city", extractWrappedString(addrMsg.Get(fd).Message()))
	}
	if fd := addrMsg.Descriptor().Fields().ByName("district"); fd != nil && addrMsg.Has(fd) {
		addStr("address", extractWrappedString(addrMsg.Get(fd).Message()))
	}
	if fd := addrMsg.Descriptor().Fields().ByName("state"); fd != nil && addrMsg.Has(fd) {
		addStr("address-state", extractWrappedString(addrMsg.Get(fd).Message()))
	}
	if fd := addrMsg.Descriptor().Fields().ByName("postal_code"); fd != nil && addrMsg.Has(fd) {
		addStr("address-postalcode", extractWrappedString(addrMsg.Get(fd).Message()))
	}
	if fd := addrMsg.Descriptor().Fields().ByName("country"); fd != nil && addrMsg.Has(fd) {
		addStr("address-country", extractWrappedString(addrMsg.Get(fd).Message()))
	}
	if fd := addrMsg.Descriptor().Fields().ByName("text"); fd != nil && addrMsg.Has(fd) {
		addStr("address", extractWrappedString(addrMsg.Get(fd).Message()))
	}
}

func extractTemporalTime(msg protoreflect.Message) (time.Time, bool) {
	valFD := msg.Descriptor().Fields().ByName("value_us")
	if valFD == nil || valFD.Kind() != protoreflect.Int64Kind {
		return time.Time{}, false
	}
	if !msg.Has(valFD) {
		precFD := msg.Descriptor().Fields().ByName("precision")
		if precFD == nil || !msg.Has(precFD) {
			return time.Time{}, false
		}
		return time.UnixMicro(0).UTC(), true
	}
	return time.UnixMicro(msg.Get(valFD).Int()).UTC(), true
}

func extractPeriodTimes(msg protoreflect.Message) (time.Time, time.Time, bool) {
	var startT, endT time.Time
	var hasStart, hasEnd bool
	if sFD := msg.Descriptor().Fields().ByName("start"); sFD != nil && msg.Has(sFD) {
		startT, hasStart = extractTemporalTime(msg.Get(sFD).Message())
	}
	if eFD := msg.Descriptor().Fields().ByName("end"); eFD != nil && msg.Has(eFD) {
		endT, hasEnd = extractTemporalTime(msg.Get(eFD).Message())
	}
	if !hasStart && !hasEnd {
		return time.Time{}, time.Time{}, false
	}
	if !hasStart {
		startT = endT
	}
	if !hasEnd {
		endT = startT
	}
	return startT, endT, true
}

func extractExplanationOfBenefitDates(idx *SearchIndexes, tenantID, resType, resID string, msg protoreflect.Message) {
	if idx == nil || !msg.IsValid() {
		return
	}
	md := msg.Descriptor()
	if bpFD := md.Fields().ByName("billable_period"); bpFD != nil && msg.Has(bpFD) && bpFD.Kind() == protoreflect.MessageKind {
		bpMsg := msg.Get(bpFD).Message()
		if startT, endT, ok := extractPeriodTimes(bpMsg); ok {
			idx.Dates = append(idx.Dates, SpidxDate{
				TenantID: tenantID,
				ResType:  resType,
				ResID:    resID,
				SpName:   "service-date",
				SpLow:    startT,
				SpHigh:   endT,
			})
		}
		if sFD := bpMsg.Descriptor().Fields().ByName("start"); sFD != nil && bpMsg.Has(sFD) && sFD.Kind() == protoreflect.MessageKind {
			if st, ok := extractTemporalTime(bpMsg.Get(sFD).Message()); ok {
				idx.Dates = append(idx.Dates,
					SpidxDate{
						TenantID: tenantID,
						ResType:  resType,
						ResID:    resID,
						SpName:   "service-start-date",
						SpLow:    st,
						SpHigh:   st,
					},
					SpidxDate{
						TenantID: tenantID,
						ResType:  resType,
						ResID:    resID,
						SpName:   "billable-period-start",
						SpLow:    st,
						SpHigh:   st,
					},
				)
			}
		}
	}

	itemFD := md.Fields().ByName("item")
	if itemFD == nil || !msg.Has(itemFD) || !itemFD.IsList() || itemFD.Kind() != protoreflect.MessageKind {
		return
	}
	items := msg.Get(itemFD).List()
	for i := 0; i < items.Len(); i++ {
		itemMsg := items.Get(i).Message()
		if !itemMsg.IsValid() {
			continue
		}
		servFD := itemMsg.Descriptor().Fields().ByName("serviced")
		if servFD == nil || !itemMsg.Has(servFD) || servFD.Kind() != protoreflect.MessageKind {
			continue
		}
		servMsg := itemMsg.Get(servFD).Message()
		if !servMsg.IsValid() {
			continue
		}
		if dFD := servMsg.Descriptor().Fields().ByName("date"); dFD != nil && servMsg.Has(dFD) && dFD.Kind() == protoreflect.MessageKind {
			if dt, ok := extractTemporalTime(servMsg.Get(dFD).Message()); ok {
				idx.Dates = append(idx.Dates,
					SpidxDate{
						TenantID: tenantID,
						ResType:  resType,
						ResID:    resID,
						SpName:   "service-date",
						SpLow:    dt,
						SpHigh:   dt,
					},
					SpidxDate{
						TenantID: tenantID,
						ResType:  resType,
						ResID:    resID,
						SpName:   "service-start-date",
						SpLow:    dt,
						SpHigh:   dt,
					},
				)
			}
		}
		if pFD := servMsg.Descriptor().Fields().ByName("period"); pFD != nil && servMsg.Has(pFD) && pFD.Kind() == protoreflect.MessageKind {
			pMsg := servMsg.Get(pFD).Message()
			if startT, endT, ok := extractPeriodTimes(pMsg); ok {
				idx.Dates = append(idx.Dates, SpidxDate{
					TenantID: tenantID,
					ResType:  resType,
					ResID:    resID,
					SpName:   "service-date",
					SpLow:    startT,
					SpHigh:   endT,
				})
			}
			if sFD := pMsg.Descriptor().Fields().ByName("start"); sFD != nil && pMsg.Has(sFD) && sFD.Kind() == protoreflect.MessageKind {
				if st, ok := extractTemporalTime(pMsg.Get(sFD).Message()); ok {
					idx.Dates = append(idx.Dates, SpidxDate{
						TenantID: tenantID,
						ResType:  resType,
						ResID:    resID,
						SpName:   "service-start-date",
						SpLow:    st,
						SpHigh:   st,
					})
				}
			}
		}
	}
}
