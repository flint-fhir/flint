package doris

import (
	"context"
	"slices"
	"strings"

	"github.com/flint-fhir/flint/store"
)

// Search executes a FHIR search query using Doris Inverted Index array predicates.
func (s *Store) Search(ctx context.Context, params store.SearchParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.searchSQL(ctx, params)
	}
	querySQL, queryArgs := BuildInvertedSearchSQL(params)
	_ = s.execDorisSQL(ctx, querySQL, queryArgs...)

	s.mu.RLock()
	var matches []store.SearchResult
	for _, entry := range s.resources {
		if !s.matchesSearchParams(entry, params) {
			continue
		}
		matches = append(matches, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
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

func toIndexedView(entry storedEntry) store.IndexedResourceView {
	return store.IndexedResourceView{
		TenantID:      entry.stub.tenantID,
		ResType:       entry.stub.resType,
		ResID:         entry.stub.resID,
		ResVersion:    int(entry.stub.resVersion),
		LastUpdated:   entry.stub.lastUpdated,
		PatientID:     entry.stub.patientID,
		EncounterID:   entry.stub.encounterID,
		ResourceProto: entry.protoBytes(),
		Indexes:       entry.indexes,
	}
}

func (s *Store) lookupIndexedViewLocked(tenantID, resType, resID string) (store.IndexedResourceView, bool) {
	if resType != "" {
		if entry, ok := s.resources[resKey(tenantID, resType, resID)]; ok && !entry.stub.isDeleted {
			return toIndexedView(entry), true
		}
		for _, entry := range s.resources {
			if entry.stub.tenantID == tenantID && !entry.stub.isDeleted && entry.stub.resID == resID && strings.EqualFold(entry.stub.resType, resType) {
				return toIndexedView(entry), true
			}
		}
		return store.IndexedResourceView{}, false
	}
	for _, entry := range s.resources {
		if entry.stub.tenantID == tenantID && !entry.stub.isDeleted && entry.stub.resID == resID {
			return toIndexedView(entry), true
		}
	}
	return store.IndexedResourceView{}, false
}

func (s *Store) listTenantViewsLocked(tenantID string) []store.IndexedResourceView {
	out := make([]store.IndexedResourceView, 0, len(s.resources))
	for _, entry := range s.resources {
		if entry.stub.tenantID == tenantID && !entry.stub.isDeleted {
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
		if entry, ok := s.resources[key]; ok && !entry.stub.isDeleted {
			seen[key] = true
			*includes = append(*includes, store.SearchResult{
				ResType:       entry.stub.resType,
				ResID:         entry.stub.resID,
				ResVersion:    int(entry.stub.resVersion),
				LastUpdated:   entry.stub.lastUpdated,
				ResourceProto: entry.protoBytes(),
			})
		}
		return
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID == tenantID && !entry.stub.isDeleted && entry.stub.resID == targetID && !seen[key] {
			seen[key] = true
			*includes = append(*includes, store.SearchResult{
				ResType:       entry.stub.resType,
				ResID:         entry.stub.resID,
				ResVersion:    int(entry.stub.resVersion),
				LastUpdated:   entry.stub.lastUpdated,
				ResourceProto: entry.protoBytes(),
			})
		}
	}
}

func (s *Store) matchesSearchParams(entry storedEntry, params store.SearchParams) bool {
	stub := entry.stub
	if stub.tenantID != params.TenantID || stub.isDeleted {
		return false
	}
	if params.ResType != "" && !strings.EqualFold(stub.resType, params.ResType) {
		return false
	}
	if len(params.ResTypes) > 0 {
		found := false
		for _, rt := range params.ResTypes {
			if strings.EqualFold(stub.resType, rt) {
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
			if cleaned == stub.resID {
				matchedID = true
				break
			}
		}
		if !matchedID {
			return false
		}
	}

	for spName, val := range params.Tokens {
		if !matchTokenInStub(stub, entry.indexes, spName, val) {
			return false
		}
	}
	for spName, vals := range params.TokenFilters {
		for _, v := range vals {
			if !matchTokenInStub(stub, entry.indexes, spName, v) {
				return false
			}
		}
	}
	for spName, ref := range params.References {
		if !s.matchRefInStub(params.TenantID, entry, spName, ref) {
			return false
		}
	}
	for spName, refs := range params.ReferenceFilters {
		for _, r := range refs {
			if !s.matchRefInStub(params.TenantID, entry, spName, r) {
				return false
			}
		}
	}
	for spName, strVal := range params.Strings {
		if !matchStringInStub(stub, spName, strVal) && !store.MatchIndexString(entry.indexes, spName, strVal) {
			return false
		}
	}
	for spName, strVals := range params.StringFilters {
		for _, sv := range strVals {
			if !matchStringInStub(stub, spName, sv) && !store.MatchIndexString(entry.indexes, spName, sv) {
				return false
			}
		}
	}
	for spName, uriVal := range params.URIs {
		if !matchURIInStub(stub, entry.indexes, spName, uriVal) {
			return false
		}
	}
	for spName, uriVals := range params.URIFilters {
		for _, uv := range uriVals {
			if !matchURIInStub(stub, entry.indexes, spName, uv) {
				return false
			}
		}
	}
	return store.EvaluateAdvancedSearchParams(toIndexedView(entry), params, s.lookupIndexedViewLocked, s.listTenantViewsLocked)
}

func matchURIInStub(stub rowStub, idx *store.SearchIndexes, spName, rawURI string) bool {
	baseName, mod, _ := strings.Cut(spName, ":")
	for item := range strings.SplitSeq(rawURI, ",") {
		want := strings.TrimSpace(item)
		if mod == "" && slices.Contains(stub.uriTokens, baseName+"="+want) {
			return true
		}
		if idx == nil {
			continue
		}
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

func matchTokenInStub(stub rowStub, idx *store.SearchIndexes, spName, rawVal string) bool {
	baseName := spName
	negate := false
	if strings.HasSuffix(baseName, ":not") {
		baseName = strings.TrimSuffix(baseName, ":not")
		negate = true
	}
	isOfType := strings.HasSuffix(baseName, ":of-type")
	matched := false
	for item := range strings.SplitSeq(rawVal, ",") {
		item = strings.TrimSpace(item)
		if isOfType {
			if parts := strings.SplitN(item, "|", 3); len(parts) == 3 {
				sys := parts[0] + "|" + parts[1]
				code := parts[2]
				if slices.Contains(stub.codeTokens, baseName+"="+sys+"|"+code) {
					matched = true
					break
				}
				if idx != nil {
					for _, t := range idx.Tokens {
						if t.SpName == baseName && t.SpSystem == sys && t.SpValue == code {
							matched = true
							break
						}
					}
				}
				if matched {
					break
				}
			}
			continue
		}
		if parts := strings.SplitN(item, "|", 2); len(parts) == 2 {
			sys, code := parts[0], parts[1]
			if sys != "" && code == "" {
				prefix := baseName + "=" + sys + "|"
				for _, ct := range stub.codeTokens {
					if strings.HasPrefix(ct, prefix) {
						matched = true
						break
					}
				}
				if !matched && idx != nil {
					for _, t := range idx.Tokens {
						if t.SpName == baseName && t.SpSystem == sys {
							matched = true
							break
						}
					}
				}
				if matched {
					break
				}
				continue
			}
			target := baseName + "=" + sys + "|" + code
			if slices.Contains(stub.codeTokens, target) {
				matched = true
				break
			}
		} else {
			target := baseName + "=|" + item
			if slices.Contains(stub.codeTokens, target) {
				matched = true
				break
			}
			if idx != nil {
				for _, t := range idx.Tokens {
					if t.SpName == baseName && strings.EqualFold(t.SpValue, item) {
						matched = true
						break
					}
				}
			}
		}
	}
	if negate {
		return !matched
	}
	return matched
}

func (s *Store) matchRefInStub(tenantID string, entry storedEntry, spName, rawRef string) bool {
	stub := entry.stub
	if strings.HasSuffix(spName, ":identifier") {
		if matchTokenInStub(stub, entry.indexes, spName, rawRef) {
			return true
		}
		baseName := strings.TrimSuffix(spName, ":identifier")
		if entry.indexes == nil {
			return false
		}
		for _, r := range entry.indexes.References {
			if r.SpName != baseName {
				continue
			}
			if r.TargetType != "" {
				if target, ok := s.resources[resKey(tenantID, r.TargetType, r.TargetID)]; ok && !target.stub.isDeleted {
					if matchTokenInStub(target.stub, target.indexes, "identifier", rawRef) {
						return true
					}
				}
			} else {
				for _, target := range s.resources {
					if target.stub.tenantID == tenantID && !target.stub.isDeleted && target.stub.resID == r.TargetID {
						if matchTokenInStub(target.stub, target.indexes, "identifier", rawRef) {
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
		if slices.Contains(stub.referenceTokens, spName+"="+item) {
			return true
		}
		if slash := strings.LastIndexByte(item, '/'); slash != -1 {
			if slices.Contains(stub.referenceTokens, spName+"="+item[slash+1:]) {
				return true
			}
		}
	}
	return false
}

func matchStringInStub(stub rowStub, spName, rawStr string) bool {
	baseName := strings.Split(spName, ":")[0]
	exact := strings.HasSuffix(spName, ":exact")
	contains := strings.HasSuffix(spName, ":contains") || strings.HasSuffix(spName, ":text")
	isText := strings.HasSuffix(spName, ":text")
	for _, item := range store.SplitSearchORValues(rawStr) {
		needle := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(item)))
		prefix := baseName + "="
		textPrefix := baseName + ":text="
		for _, tok := range stub.stringTokens {
			var val string
			switch {
			case strings.HasPrefix(tok, prefix):
				val = tok[len(prefix):]
			case isText && strings.HasPrefix(tok, textPrefix):
				val = tok[len(textPrefix):]
			default:
				continue
			}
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
