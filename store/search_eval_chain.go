package store

import "strings"

// MatchChainedParam evaluates single-hop and multi-hop chained search parameters
// (e.g. subject:Patient.name=Smith or subject:Patient.organization:Organization.name=General).
func MatchChainedParam(
	tenantID string,
	idx *SearchIndexes,
	ch ChainedParam,
	lookup ResourceLookupFunc,
	listTenant TenantResourcesFunc,
) bool {
	if idx == nil {
		return false
	}
	hops := ch.Hops
	if len(hops) == 0 {
		hops = []ChainedHop{{
			RefParam:   ch.RefParam,
			TargetType: ch.TargetType,
		}}
	}
	return matchChainedHops(tenantID, idx, hops, ch, lookup, listTenant)
}

func matchChainedHops(
	tenantID string,
	idx *SearchIndexes,
	hops []ChainedHop,
	ch ChainedParam,
	lookup ResourceLookupFunc,
	listTenant TenantResourcesFunc,
) bool {
	if idx == nil || len(hops) == 0 {
		return false
	}
	hop := hops[0]
	for _, ref := range idx.References {
		if ref.SpName != hop.RefParam {
			continue
		}
		if hop.TargetType != "" && ref.TargetType != "" && !strings.EqualFold(hop.TargetType, ref.TargetType) {
			continue
		}
		targets := resolveReferencedTargets(tenantID, hop.TargetType, ref.TargetType, ref.TargetID, lookup, listTenant)
		for _, target := range targets {
			if len(hops) > 1 {
				if matchChainedHops(tenantID, target.Indexes, hops[1:], ch, lookup, listTenant) {
					return true
				}
			} else if matchChainedLeaf(tenantID, target, ch, lookup, listTenant) {
				return true
			}
		}
	}
	return false
}

func resolveReferencedTargets(
	tenantID, wantType, refTargetType, refTargetID string,
	lookup ResourceLookupFunc,
	listTenant TenantResourcesFunc,
) []IndexedResourceView {
	if refTargetID == "" {
		return nil
	}
	effectiveType := wantType
	if effectiveType == "" {
		effectiveType = refTargetType
	}
	if effectiveType != "" && lookup != nil {
		if v, ok := lookup(tenantID, effectiveType, refTargetID); ok {
			return []IndexedResourceView{v}
		}
		return nil
	}
	if listTenant == nil {
		return nil
	}
	var out []IndexedResourceView
	for _, v := range listTenant(tenantID) {
		if v.ResID == refTargetID && (effectiveType == "" || strings.EqualFold(v.ResType, effectiveType)) {
			out = append(out, v)
		}
	}
	return out
}

func matchChainedLeaf(
	tenantID string,
	target IndexedResourceView,
	ch ChainedParam,
	lookup ResourceLookupFunc,
	listTenant TenantResourcesFunc,
) bool {
	targetBase, targetMod, _ := strings.Cut(ch.TargetParam, ":")
	if ch.TargetModifier != "" {
		targetMod = ch.TargetModifier
	}
	spKey := targetBase
	if targetMod != "" {
		spKey = targetBase + ":" + targetMod
	}
	paramType := ch.ParamType
	if targetBase == "_lastUpdated" {
		paramType = "date"
	} else if paramType == "" {
		if targetBase == "_id" {
			paramType = "id"
		} else {
			paramType = SearchParamCategory(spKey)
		}
	}
	switch paramType {
	case "id":
		return matchIDCSV(target.ResID, ch.Value)
	case "string":
		return MatchIndexString(target.Indexes, spKey, ch.Value)
	case "token":
		return MatchIndexToken(target.Indexes, spKey, ch.Value)
	case "date":
		dOp, err := ParseDateOp(ch.Value)
		if err != nil {
			return false
		}
		if targetBase == "_lastUpdated" {
			return MatchTimestampOp(target.LastUpdated, dOp)
		}
		return MatchDateParam(target.Indexes, targetBase, dOp)
	case "quantity":
		qOp, err := ParseQuantityOp(ch.Value)
		if err != nil {
			return false
		}
		return MatchQuantityParam(target.Indexes, targetBase, qOp)
	case "uri":
		return MatchIndexURI(target.Indexes, spKey, ch.Value)
	case "reference":
		return MatchIndexReference(tenantID, target.Indexes, spKey, ch.Value, lookup, listTenant)
	default:
		return MatchIndexString(target.Indexes, spKey, ch.Value) || MatchIndexToken(target.Indexes, spKey, ch.Value)
	}
}

func matchIDCSV(resID, raw string) bool {
	for part := range strings.SplitSeq(raw, ",") {
		cleaned := strings.TrimSpace(part)
		if slash := strings.LastIndexByte(cleaned, '/'); slash != -1 {
			cleaned = cleaned[slash+1:]
		}
		if cleaned == resID {
			return true
		}
	}
	return false
}

// MatchIndexString evaluates a FHIR string search parameter (including :exact, :contains, :text) against idx.
func MatchIndexString(idx *SearchIndexes, spName, rawStr string) bool {
	if idx == nil {
		return false
	}
	baseName := strings.Split(spName, ":")[0]
	exact := strings.HasSuffix(spName, ":exact")
	contains := strings.HasSuffix(spName, ":contains") || strings.HasSuffix(spName, ":text")
	isText := strings.HasSuffix(spName, ":text")
	for _, item := range SplitSearchORValues(rawStr) {
		unescaped := UnescapeFHIRSearchString(item)
		needle := strings.ToLower(strings.TrimSpace(unescaped))
		if exact {
			needle = strings.TrimSpace(unescaped)
		}
		for _, st := range idx.Strings {
			if st.SpName != baseName && (!isText || st.SpName != baseName+":text") {
				continue
			}
			if exact {
				if st.SpValue == needle || strings.EqualFold(st.SpValue, needle) {
					return true
				}
				continue
			}
			val := strings.ToLower(strings.TrimSpace(st.SpValue))
			if contains && strings.Contains(val, needle) {
				return true
			}
			if !contains && strings.HasPrefix(val, needle) {
				return true
			}
		}
	}
	return false
}

// MatchIndexToken evaluates a FHIR token search parameter (including :not, :of-type, :text) against idx.
func MatchIndexToken(idx *SearchIndexes, spName, rawVal string) bool {
	if strings.HasSuffix(spName, ":text") {
		return MatchIndexString(idx, spName, rawVal)
	}
	baseName := spName
	negate := false
	if strings.HasSuffix(baseName, ":not") {
		baseName = strings.TrimSuffix(baseName, ":not")
		negate = true
	}
	isOfType := strings.HasSuffix(baseName, ":of-type")
	matched := false
	if idx != nil {
		for item := range strings.SplitSeq(rawVal, ",") {
			item = strings.TrimSpace(item)
			if isOfType {
				if parts := strings.SplitN(item, "|", 3); len(parts) == 3 {
					sys := parts[0] + "|" + parts[1]
					code := parts[2]
					for _, t := range idx.Tokens {
						if t.SpName == baseName && t.SpSystem == sys && t.SpValue == code {
							matched = true
							break
						}
					}
					if matched {
						break
					}
				}
				continue
			}
			sys := ""
			code := item
			hasSys := false
			if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
				sys, code = parts[0], parts[1]
				hasSys = true
			}
			for _, t := range idx.Tokens {
				if t.SpName != baseName {
					continue
				}
				if hasSys {
					if code == "" {
						if t.SpSystem == sys {
							matched = true
							break
						}
					} else if t.SpSystem == sys && t.SpValue == code {
						matched = true
						break
					}
				} else if strings.EqualFold(t.SpValue, code) {
					matched = true
					break
				}
			}
			if matched {
				break
			}
		}
	}
	if negate {
		return !matched
	}
	return matched
}

// MatchIndexURI evaluates a FHIR URI search parameter (including :below and :above) against idx.
func MatchIndexURI(idx *SearchIndexes, spName, rawURI string) bool {
	if idx == nil {
		return false
	}
	baseName, mod, _ := strings.Cut(spName, ":")
	for item := range strings.SplitSeq(rawURI, ",") {
		want := strings.TrimSpace(item)
		for _, u := range idx.URIs {
			if u.SpName != baseName {
				continue
			}
			switch mod {
			case "below":
				if strings.HasPrefix(u.SpValue, strings.TrimSuffix(want, "/")) {
					return true
				}
			case "above":
				if strings.HasPrefix(strings.TrimSuffix(want, "/"), strings.TrimSuffix(u.SpValue, "/")) {
					return true
				}
			default:
				if u.SpValue == want {
					return true
				}
			}
		}
	}
	return false
}

// MatchIndexReference evaluates a FHIR reference search parameter (including :identifier) against idx.
func MatchIndexReference(
	tenantID string,
	idx *SearchIndexes,
	spName, rawRef string,
	lookup ResourceLookupFunc,
	listTenant TenantResourcesFunc,
) bool {
	if idx == nil {
		return false
	}
	if strings.HasSuffix(spName, ":identifier") {
		if MatchIndexToken(idx, spName, rawRef) {
			return true
		}
		baseName := strings.TrimSuffix(spName, ":identifier")
		for _, r := range idx.References {
			if r.SpName != baseName {
				continue
			}
			for _, target := range resolveReferencedTargets(tenantID, "", r.TargetType, r.TargetID, lookup, listTenant) {
				if MatchIndexToken(target.Indexes, "identifier", rawRef) {
					return true
				}
			}
		}
		return false
	}
	baseName, wantType, hasTypeMod := strings.Cut(spName, ":")
	for item := range strings.SplitSeq(rawRef, ",") {
		item = strings.TrimSpace(item)
		targetID := item
		var itemType string
		if slash := strings.LastIndexByte(item, '/'); slash != -1 {
			prefix := item[:slash]
			if slash2 := strings.LastIndexByte(prefix, '/'); slash2 != -1 {
				itemType = prefix[slash2+1:]
			} else {
				itemType = prefix
			}
			targetID = item[slash+1:]
		}
		if hasTypeMod && wantType != "" && itemType == "" {
			itemType = wantType
		}
		for _, r := range idx.References {
			if r.SpName != baseName {
				continue
			}
			if itemType != "" && r.TargetType != "" && !strings.EqualFold(r.TargetType, itemType) {
				continue
			}
			if r.TargetID == targetID {
				return true
			}
		}
	}
	return false
}

// MatchHasParam evaluates a reverse-chaining _has parameter (including nested _has Child chains).
func MatchHasParam(
	tenantID, resType, resID string,
	hp HasParam,
	lookup ResourceLookupFunc,
	listTenant TenantResourcesFunc,
) bool {
	if listTenant == nil {
		return false
	}
	for _, cand := range listTenant(tenantID) {
		if hp.SourceType != "" && !strings.EqualFold(cand.ResType, hp.SourceType) {
			continue
		}
		if cand.Indexes == nil {
			continue
		}
		linksToTarget := false
		for _, ref := range cand.Indexes.References {
			if ref.SpName != hp.RefParam {
				continue
			}
			if ref.TargetID == resID && (ref.TargetType == "" || resType == "" || strings.EqualFold(ref.TargetType, resType)) {
				linksToTarget = true
				break
			}
		}
		if !linksToTarget {
			continue
		}
		if hp.Child != nil {
			if MatchHasParam(tenantID, cand.ResType, cand.ResID, *hp.Child, lookup, listTenant) {
				return true
			}
			continue
		}
		searchBase, searchMod, _ := strings.Cut(hp.SearchParam, ":")
		leafCh := ChainedParam{
			TargetParam:    searchBase,
			TargetModifier: searchMod,
			ParamType:      hp.ParamType,
			Value:          hp.Value,
		}
		if matchChainedLeaf(tenantID, cand, leafCh, lookup, listTenant) {
			return true
		}
	}
	return false
}
