package sqlite

import (
	"context"
	"strings"

	"github.com/flint-fhir/flint/store"
)

// Search executes a FHIR search query across the 6 spidx_* categories.
func (s *Store) Search(ctx context.Context, params store.SearchParams) (*store.SearchResults, error) {
	s.syncIfStale(ctx)
	return s.searchSynced(ctx, params)
}

func (s *Store) searchSynced(ctx context.Context, params store.SearchParams) (*store.SearchResults, error) {
	_ = s.execSQLite(ctx, `SELECT res_type, res_id, res_version, last_updated, resource_proto FROM fhir_resource WHERE tenant_id = ? AND is_deleted = 0`, params.TenantID)

	s.mu.RLock()
	var matches []store.SearchResult
	for _, entry := range s.resources {
		if !s.matchesSearchParams(entry, params) {
			continue
		}
		matches = append(matches, store.SearchResult{
			ResType:       entry.resType,
			ResID:         entry.resID,
			ResVersion:    entry.resVersion,
			LastUpdated:   entry.lastUpdated,
			ResourceProto: append([]byte(nil), entry.resourceProto...),
		})
	}
	store.SortSearchResults(params.TenantID, matches, params.Sort, s.lookupIndexedViewLocked)
	s.mu.RUnlock()

	total := len(matches)
	if strings.EqualFold(params.Summary, "count") {
		return &store.SearchResults{
			Matches: []store.SearchResult{},
			Total:   total,
		}, nil
	}

	count := params.Count
	if count <= 0 {
		count = 20
	}
	if count > store.MaxSearchCount {
		count = store.MaxSearchCount
	}
	offset := max(params.Offset, 0)
	if offset >= total {
		matches = []store.SearchResult{}
	} else {
		matches = matches[offset:min(offset+count, total)]
	}

	var includes []store.SearchResult
	if len(matches) > 0 && (len(params.Includes) > 0 || len(params.RevIncludes) > 0) {
		s.mu.RLock()
		includes = store.ResolveSearchIncludes(
			params.TenantID,
			matches,
			params.Includes,
			params.RevIncludes,
			s.lookupIndexedViewLocked,
			s.listTenantViewsLocked,
		)
		s.mu.RUnlock()
	}

	return &store.SearchResults{
		Matches:  matches,
		Includes: includes,
		Total:    total,
	}, nil
}

func toIndexedView(entry sqliteEntry) store.IndexedResourceView {
	return store.IndexedResourceView{
		TenantID:      entry.tenantID,
		ResType:       entry.resType,
		ResID:         entry.resID,
		ResVersion:    entry.resVersion,
		LastUpdated:   entry.lastUpdated,
		PatientID:     entry.patientID,
		EncounterID:   entry.encounterID,
		ResourceProto: entry.resourceProto,
		Indexes:       entry.indexes,
	}
}

func (s *Store) lookupIndexedViewLocked(tenantID, resType, resID string) (store.IndexedResourceView, bool) {
	if resType != "" {
		if entry, ok := s.resources[resKey(tenantID, resType, resID)]; ok && !entry.isDeleted {
			return toIndexedView(entry), true
		}
		for _, entry := range s.resources {
			if entry.tenantID == tenantID && !entry.isDeleted && entry.resID == resID && strings.EqualFold(entry.resType, resType) {
				return toIndexedView(entry), true
			}
		}
		return store.IndexedResourceView{}, false
	}
	for _, entry := range s.resources {
		if entry.tenantID == tenantID && !entry.isDeleted && entry.resID == resID {
			return toIndexedView(entry), true
		}
	}
	return store.IndexedResourceView{}, false
}

func (s *Store) listTenantViewsLocked(tenantID string) []store.IndexedResourceView {
	out := make([]store.IndexedResourceView, 0, len(s.resources))
	for _, entry := range s.resources {
		if entry.tenantID == tenantID && !entry.isDeleted {
			out = append(out, toIndexedView(entry))
		}
	}
	return out
}

func (s *Store) appendIncludeByTargetLocked(tenantID, targetType, targetID string, seen map[string]bool, includes *[]store.SearchResult) {
	if targetID == "" {
		return
	}
	if targetType != "" {
		key := resKey(tenantID, targetType, targetID)
		if seen[key] {
			return
		}
		if entry, ok := s.resources[key]; ok && !entry.isDeleted {
			seen[key] = true
			*includes = append(*includes, store.SearchResult{
				ResType:       entry.resType,
				ResID:         entry.resID,
				ResVersion:    entry.resVersion,
				LastUpdated:   entry.lastUpdated,
				ResourceProto: append([]byte(nil), entry.resourceProto...),
			})
		}
		return
	}
	for key, entry := range s.resources {
		if entry.tenantID == tenantID && !entry.isDeleted && entry.resID == targetID && !seen[key] {
			seen[key] = true
			*includes = append(*includes, store.SearchResult{
				ResType:       entry.resType,
				ResID:         entry.resID,
				ResVersion:    entry.resVersion,
				LastUpdated:   entry.lastUpdated,
				ResourceProto: append([]byte(nil), entry.resourceProto...),
			})
		}
	}
}

func (s *Store) matchesSearchParams(entry sqliteEntry, params store.SearchParams) bool {
	if entry.tenantID != params.TenantID || entry.isDeleted {
		return false
	}
	if params.ResType != "" && !strings.EqualFold(entry.resType, params.ResType) {
		return false
	}
	if len(params.ResTypes) > 0 {
		found := false
		for _, rt := range params.ResTypes {
			if strings.EqualFold(entry.resType, rt) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if params.ID != "" {
		matchedID := false
		for part := range strings.SplitSeq(params.ID, ",") {
			cleaned := strings.TrimSpace(part)
			if slash := strings.LastIndexByte(cleaned, '/'); slash != -1 {
				cleaned = cleaned[slash+1:]
			}
			if cleaned == entry.resID {
				matchedID = true
				break
			}
		}
		if !matchedID {
			return false
		}
	}

	for spName, val := range params.Tokens {
		if !matchToken(entry.indexes, spName, val) {
			return false
		}
	}
	for spName, vals := range params.TokenFilters {
		for _, v := range vals {
			if !matchToken(entry.indexes, spName, v) {
				return false
			}
		}
	}
	for spName, ref := range params.References {
		if !s.matchRef(params.TenantID, entry.indexes, spName, ref) {
			return false
		}
	}
	for spName, refs := range params.ReferenceFilters {
		for _, r := range refs {
			if !s.matchRef(params.TenantID, entry.indexes, spName, r) {
				return false
			}
		}
	}
	for spName, strVal := range params.Strings {
		if !matchString(entry.indexes, spName, strVal) {
			return false
		}
	}
	for spName, strVals := range params.StringFilters {
		for _, sv := range strVals {
			if !matchString(entry.indexes, spName, sv) {
				return false
			}
		}
	}
	for spName, uriVal := range params.URIs {
		if !matchURI(entry.indexes, spName, uriVal) {
			return false
		}
	}
	for spName, uriVals := range params.URIFilters {
		for _, uv := range uriVals {
			if !matchURI(entry.indexes, spName, uv) {
				return false
			}
		}
	}
	return store.EvaluateAdvancedSearchParams(toIndexedView(entry), params, s.lookupIndexedViewLocked, s.listTenantViewsLocked)
}

func matchURI(idx *store.SearchIndexes, spName, rawURI string) bool {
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

func matchToken(idx *store.SearchIndexes, spName, rawVal string) bool {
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
					if t.SpSystem == sys && t.SpValue == code {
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

func (s *Store) matchRef(tenantID string, idx *store.SearchIndexes, spName, rawRef string) bool {
	if idx == nil {
		return false
	}
	if strings.HasSuffix(spName, ":identifier") {
		if matchToken(idx, spName, rawRef) {
			return true
		}
		baseName := strings.TrimSuffix(spName, ":identifier")
		for _, r := range idx.References {
			if r.SpName != baseName {
				continue
			}
			if r.TargetType != "" {
				if target, ok := s.resources[resKey(tenantID, r.TargetType, r.TargetID)]; ok && !target.isDeleted {
					if matchToken(target.indexes, "identifier", rawRef) {
						return true
					}
				}
			} else {
				for _, target := range s.resources {
					if target.tenantID == tenantID && !target.isDeleted && target.resID == r.TargetID {
						if matchToken(target.indexes, "identifier", rawRef) {
							return true
						}
					}
				}
			}
		}
		return false
	}
	for item := range strings.SplitSeq(rawRef, ",") {
		item = strings.TrimSpace(item)
		targetID := item
		if slash := strings.LastIndexByte(item, '/'); slash != -1 {
			targetID = item[slash+1:]
		}
		for _, r := range idx.References {
			if r.SpName == spName && (r.TargetID == targetID || r.TargetType+"/"+r.TargetID == item) {
				return true
			}
		}
	}
	return false
}

func matchString(idx *store.SearchIndexes, spName, rawStr string) bool {
	if idx == nil {
		return false
	}
	baseName := strings.Split(spName, ":")[0]
	exact := strings.HasSuffix(spName, ":exact")
	contains := strings.HasSuffix(spName, ":contains") || strings.HasSuffix(spName, ":text")
	isText := strings.HasSuffix(spName, ":text")
	for _, item := range store.SplitSearchORValues(rawStr) {
		needle := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(item)))
		for _, st := range idx.Strings {
			if st.SpName != baseName && (!isText || st.SpName != baseName+":text") {
				continue
			}
			val := strings.ToLower(strings.TrimSpace(st.SpValue))
			if exact && val == needle {
				return true
			}
			if contains && strings.Contains(val, needle) {
				return true
			}
			if !exact && !contains && strings.HasPrefix(val, needle) {
				return true
			}
		}
	}
	return false
}
