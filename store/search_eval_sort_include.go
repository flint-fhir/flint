package store

import (
	"sort"
	"strings"
	"time"
)

// MatchContentAndText evaluates _content and _text search terms against the resource's indexed strings and tokens.
func MatchContentAndText(resID string, idx *SearchIndexes, contentTerms, textTerms []string) bool {
	for _, rawTerm := range contentTerms {
		matchedAny := false
		for item := range strings.SplitSeq(rawTerm, ",") {
			needle := strings.ToLower(strings.TrimSpace(item))
			if needle == "" {
				continue
			}
			if strings.Contains(strings.ToLower(resID), needle) || indexContainsSubstring(idx, needle, false) {
				matchedAny = true
				break
			}
		}
		if !matchedAny {
			return false
		}
	}
	for _, rawTerm := range textTerms {
		matchedAny := false
		for item := range strings.SplitSeq(rawTerm, ",") {
			needle := strings.ToLower(strings.TrimSpace(item))
			if needle == "" {
				continue
			}
			if indexContainsSubstring(idx, needle, true) {
				matchedAny = true
				break
			}
		}
		if !matchedAny {
			return false
		}
	}
	return true
}

func indexContainsSubstring(idx *SearchIndexes, needle string, preferText bool) bool {
	if idx == nil {
		return false
	}
	for _, s := range idx.Strings {
		if preferText && s.SpName != "_text" && !strings.HasSuffix(s.SpName, ":text") {
			continue
		}
		if strings.Contains(strings.ToLower(s.SpValue), needle) {
			return true
		}
	}
	if preferText {
		for _, s := range idx.Strings {
			if strings.Contains(strings.ToLower(s.SpValue), needle) {
				return true
			}
		}
	}
	for _, t := range idx.Tokens {
		if strings.Contains(strings.ToLower(t.SpValue), needle) || strings.Contains(strings.ToLower(t.SpSystem), needle) {
			return true
		}
	}
	for _, u := range idx.URIs {
		if strings.Contains(strings.ToLower(u.SpValue), needle) {
			return true
		}
	}
	return false
}

// MatchList evaluates whether (resType, resID) is referenced as an item/member in all specified List or Group resources.
func MatchList(tenantID, resType, resID string, listIDs []string, lookup ResourceLookupFunc) bool {
	if lookup == nil {
		return false
	}
	for _, rawList := range listIDs {
		matchedOne := false
		for item := range strings.SplitSeq(rawList, ",") {
			listID := strings.TrimSpace(item)
			if slash := strings.LastIndexByte(listID, '/'); slash != -1 {
				listID = listID[slash+1:]
			}
			if listID == "" {
				continue
			}
			for _, containerType := range []string{"List", "Group"} {
				listView, ok := lookup(tenantID, containerType, listID)
				if !ok || listView.Indexes == nil {
					continue
				}
				for _, ref := range listView.Indexes.References {
					if (ref.SpName == "item" || ref.SpName == "member" || ref.SpName == "entity") &&
						ref.TargetID == resID &&
						(ref.TargetType == "" || strings.EqualFold(ref.TargetType, resType)) {
						matchedOne = true
						break
					}
				}
				if matchedOne {
					break
				}
			}
			if matchedOne {
				break
			}
		}
		if !matchedOne {
			return false
		}
	}
	return true
}

// MatchCompartment evaluates whether view belongs to the FHIR R4 compartment (compType, compID).
func MatchCompartment(
	tenantID string,
	view IndexedResourceView,
	compType, compID string,
	listTenant TenantResourcesFunc,
) bool {
	canonType := CanonicalCompartmentType(compType)
	if canonType == "" {
		return true
	}
	compID = strings.TrimSpace(compID)
	if slash := strings.LastIndexByte(compID, '/'); slash != -1 {
		compID = compID[slash+1:]
	}
	if strings.EqualFold(view.ResType, canonType) && view.ResID == compID {
		return true
	}
	switch canonType {
	case "Patient":
		if view.PatientID == compID {
			return true
		}
	case "Encounter":
		if view.EncounterID == compID {
			return true
		}
	}
	if view.Indexes != nil {
		for _, ref := range view.Indexes.References {
			if ref.TargetID == compID && (ref.TargetType == "" || strings.EqualFold(ref.TargetType, canonType)) {
				return true
			}
		}
		if strings.EqualFold(view.ResType, "Provenance") && listTenant != nil {
			for _, ref := range view.Indexes.References {
				if ref.SpName != "target" {
					continue
				}
				for _, cand := range listTenant(tenantID) {
					if cand.ResID == ref.TargetID && (ref.TargetType == "" || strings.EqualFold(cand.ResType, ref.TargetType)) {
						if MatchCompartment(tenantID, cand, canonType, compID, nil) {
							return true
						}
					}
				}
			}
		}
	}
	return false
}

// SortSearchResults sorts matches according to sorts (or defaults to _lastUpdated DESC, _id ASC).
func SortSearchResults(tenantID string, matches []SearchResult, sorts []SortSpec, lookup ResourceLookupFunc) {
	if len(sorts) == 0 {
		sort.Slice(matches, func(i, j int) bool {
			if !matches[i].LastUpdated.Equal(matches[j].LastUpdated) {
				return matches[i].LastUpdated.After(matches[j].LastUpdated)
			}
			return matches[i].ResID < matches[j].ResID
		})
		return
	}
	sort.SliceStable(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		for _, s := range sorts {
			cmp, missing := compareBySortSpecWithMissing(tenantID, a, b, s, lookup)
			if cmp != 0 {
				// Per FHIR R4 §3.1.1.5.1, missing/NULL values always sort LAST regardless of ASC/DESC.
				if missing {
					return cmp < 0
				}
				if s.Desc {
					return cmp > 0
				}
				return cmp < 0
			}
		}
		if !a.LastUpdated.Equal(b.LastUpdated) {
			return a.LastUpdated.After(b.LastUpdated)
		}
		return a.ResID < b.ResID
	})
}

func compareBySortSpecWithMissing(tenantID string, a, b SearchResult, s SortSpec, lookup ResourceLookupFunc) (int, bool) {
	switch s.Param {
	case "_id":
		return strings.Compare(a.ResID, b.ResID), false
	case "_lastUpdated":
		if a.LastUpdated.Before(b.LastUpdated) {
			return -1, false
		}
		if a.LastUpdated.After(b.LastUpdated) {
			return 1, false
		}
		return 0, false
	}
	if lookup == nil {
		return 0, false
	}
	va, okA := lookup(tenantID, a.ResType, a.ResID)
	vb, okB := lookup(tenantID, b.ResType, b.ResID)
	if !okA || !okB {
		return 0, false
	}
	cat := SearchParamCategory(s.Param)
	switch cat {
	case "date":
		da, hasA := minIndexDate(va.Indexes, s.Param)
		db, hasB := minIndexDate(vb.Indexes, s.Param)
		if !hasA && !hasB {
			return 0, false
		}
		if !hasA {
			return 1, true
		}
		if !hasB {
			return -1, true
		}
		if da.Before(db) {
			return -1, false
		}
		if da.After(db) {
			return 1, false
		}
		return 0, false
	case "quantity":
		qa, hasA := minIndexQuantity(va.Indexes, s.Param)
		qb, hasB := minIndexQuantity(vb.Indexes, s.Param)
		if !hasA && !hasB {
			return 0, false
		}
		if !hasA {
			return 1, true
		}
		if !hasB {
			return -1, true
		}
		if qa < qb {
			return -1, false
		}
		if qa > qb {
			return 1, false
		}
		return 0, false
	default:
		sa := minIndexLexical(va.Indexes, s.Param)
		sb := minIndexLexical(vb.Indexes, s.Param)
		if sa == "" && sb == "" {
			return 0, false
		}
		if sa == "" {
			return 1, true
		}
		if sb == "" {
			return -1, true
		}
		return strings.Compare(sa, sb), false
	}
}

func minIndexDate(idx *SearchIndexes, spName string) (time.Time, bool) {
	if idx == nil {
		return time.Time{}, false
	}
	var best time.Time
	found := false
	for _, d := range idx.Dates {
		if d.SpName == spName {
			if !found || d.SpLow.Before(best) {
				best = d.SpLow
				found = true
			}
		}
	}
	return best, found
}

func minIndexQuantity(idx *SearchIndexes, spName string) (float64, bool) {
	if idx == nil {
		return 0, false
	}
	best := 0.0
	found := false
	for _, q := range idx.Quantities {
		if q.SpName == spName {
			if !found || q.SpValue < best {
				best = q.SpValue
				found = true
			}
		}
	}
	return best, found
}

func minIndexLexical(idx *SearchIndexes, spName string) string {
	if idx == nil {
		return ""
	}
	best := ""
	consider := func(v string) {
		low := strings.ToLower(strings.TrimSpace(v))
		if low != "" && (best == "" || low < best) {
			best = low
		}
	}
	for _, s := range idx.Strings {
		if s.SpName == spName {
			consider(s.SpValue)
		}
	}
	for _, t := range idx.Tokens {
		if t.SpName == spName {
			consider(t.SpValue)
		}
	}
	for _, r := range idx.References {
		if r.SpName == spName {
			consider(r.TargetType + "/" + r.TargetID)
		}
	}
	for _, u := range idx.URIs {
		if u.SpName == spName {
			consider(u.SpValue)
		}
	}
	return best
}

// ResolveSearchIncludes resolves forward _include and reverse _revinclude (including :iterate)
// starting from the primary search matches.
func ResolveSearchIncludes(
	tenantID string,
	matches []SearchResult,
	includes, revIncludes []IncludeParam,
	lookup ResourceLookupFunc,
	listTenant TenantResourcesFunc,
) []SearchResult {
	if len(matches) == 0 || (len(includes) == 0 && len(revIncludes) == 0) {
		return nil
	}
	seen := make(map[string]bool, len(matches))
	for _, m := range matches {
		seen[tenantID+"|"+m.ResType+"|"+m.ResID] = true
	}

	var out []SearchResult
	appendWave := func(frontier []SearchResult, onlyIterate bool) []SearchResult {
		var added []SearchResult
		for _, inc := range includes {
			if onlyIterate && !inc.Iterate {
				continue
			}
			for _, m := range frontier {
				if inc.SourceType != "" && inc.SourceType != "*" && !strings.EqualFold(inc.SourceType, m.ResType) {
					continue
				}
				if lookup == nil {
					continue
				}
				mv, ok := lookup(tenantID, m.ResType, m.ResID)
				if !ok || mv.Indexes == nil {
					continue
				}
				for _, ref := range mv.Indexes.References {
					if inc.ParamName != "" && inc.ParamName != "*" && !strings.EqualFold(inc.ParamName, ref.SpName) {
						continue
					}
					if inc.TargetType != "" && inc.TargetType != "*" && ref.TargetType != "" && !strings.EqualFold(inc.TargetType, ref.TargetType) {
						continue
					}
					for _, target := range resolveReferencedTargets(tenantID, inc.TargetType, ref.TargetType, ref.TargetID, lookup, listTenant) {
						key := tenantID + "|" + target.ResType + "|" + target.ResID
						if !seen[key] {
							seen[key] = true
							sr := SearchResult{
								ResType:       target.ResType,
								ResID:         target.ResID,
								ResVersion:    target.ResVersion,
								LastUpdated:   target.LastUpdated,
								ResourceProto: append([]byte(nil), target.ResourceProto...),
							}
							out = append(out, sr)
							added = append(added, sr)
						}
					}
				}
			}
		}
		if listTenant != nil {
			allTenant := listTenant(tenantID)
			for _, rev := range revIncludes {
				if onlyIterate && !rev.Iterate {
					continue
				}
				for _, cand := range allTenant {
					if cand.Indexes == nil {
						continue
					}
					if rev.SourceType != "" && rev.SourceType != "*" && !strings.EqualFold(rev.SourceType, cand.ResType) {
						continue
					}
					key := tenantID + "|" + cand.ResType + "|" + cand.ResID
					if seen[key] {
						continue
					}
					for _, ref := range cand.Indexes.References {
						if rev.ParamName != "" && rev.ParamName != "*" && !strings.EqualFold(rev.ParamName, ref.SpName) {
							continue
						}
						matchedTarget := false
						for _, m := range frontier {
							if rev.TargetType != "" && rev.TargetType != "*" && !strings.EqualFold(rev.TargetType, m.ResType) {
								continue
							}
							if ref.TargetID == m.ResID && (ref.TargetType == "" || strings.EqualFold(ref.TargetType, m.ResType)) {
								matchedTarget = true
								break
							}
						}
						if matchedTarget {
							seen[key] = true
							sr := SearchResult{
								ResType:       cand.ResType,
								ResID:         cand.ResID,
								ResVersion:    cand.ResVersion,
								LastUpdated:   cand.LastUpdated,
								ResourceProto: append([]byte(nil), cand.ResourceProto...),
							}
							out = append(out, sr)
							added = append(added, sr)
							break
						}
					}
				}
			}
		}
		return added
	}

	frontier := appendWave(matches, false)
	for pass := 0; pass < 3 && len(frontier) > 0; pass++ {
		frontier = appendWave(frontier, true)
	}
	return out
}
