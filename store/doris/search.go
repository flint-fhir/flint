package doris

import (
	"context"
	"slices"
	"sort"
	"strings"
	"time"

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

func matchesEverythingFilters(resType string, lastUpdated time.Time, allowedTypes []string, since, until *time.Time) bool {
	if len(allowedTypes) > 0 {
		found := false
		for _, rt := range allowedTypes {
			if strings.EqualFold(rt, resType) {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	if since != nil && lastUpdated.Before(*since) {
		return false
	}
	if until != nil && lastUpdated.After(*until) {
		return false
	}
	return true
}

func paginateEverythingIncludes(includes []store.SearchResult, offset, count int) ([]store.SearchResult, int) {
	sort.Slice(includes, func(i, j int) bool {
		if !includes[i].LastUpdated.Equal(includes[j].LastUpdated) {
			return includes[i].LastUpdated.After(includes[j].LastUpdated)
		}
		return includes[i].ResID < includes[j].ResID
	})
	compTotal := len(includes)
	if count <= 0 {
		count = 100
	}
	if count > store.MaxSearchCount {
		count = store.MaxSearchCount
	}
	off := max(offset, 0)
	if off >= compTotal {
		return []store.SearchResult{}, compTotal
	}
	return includes[off:min(off+count, compTotal)], compTotal
}

// PatientEverything returns the target Patient and all compartment-linked resources.
func (s *Store) PatientEverything(ctx context.Context, params store.PatientEverythingParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.patientEverythingSQL(ctx, params)
	}
	patRec, err := s.ReadResourceWithMeta(ctx, params.TenantID, "Patient", params.PatientID)
	if err != nil {
		return nil, err
	}
	var matches []store.SearchResult
	if matchesEverythingFilters("Patient", patRec.LastUpdated, params.ResourceTypes, params.Since, params.Until) {
		matches = append(matches, store.SearchResult{
			ResType:       "Patient",
			ResID:         patRec.ResID,
			ResVersion:    patRec.ResVersion,
			LastUpdated:   patRec.LastUpdated,
			ResourceProto: patRec.ResourceProto,
		})
	}
	bucketPatID := params.PatientID
	fhirPatID := params.PatientID
	s.mu.RLock()
	compKeys := map[string]bool{
		resKey(params.TenantID, "Patient", params.PatientID): true,
	}
	refTargets := make(map[string]bool)
	if patEntry, ok := s.resources[resKey(params.TenantID, "Patient", params.PatientID)]; ok {
		if patEntry.stub.patientID != "" {
			bucketPatID = patEntry.stub.patientID
		}
		if patEntry.stub.resID != "" {
			fhirPatID = patEntry.stub.resID
		}
		if patEntry.indexes != nil {
			for _, ref := range patEntry.indexes.References {
				if ref.TargetType != "" && ref.TargetID != "" {
					refTargets[resKey(params.TenantID, ref.TargetType, ref.TargetID)] = true
				}
			}
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || entry.stub.recordStatus == "MERGED_OUT" || entry.stub.resType == "Patient" {
			continue
		}
		inComp := entry.stub.patientID == bucketPatID ||
			(entry.stub.fhirPatientRefID == fhirPatID && (entry.stub.patientID == "" || entry.stub.patientID == fhirPatID))
		if inComp {
			compKeys[key] = true
			if entry.indexes != nil {
				for _, ref := range entry.indexes.References {
					if ref.TargetType != "" && ref.TargetID != "" {
						refTargets[resKey(params.TenantID, ref.TargetType, ref.TargetID)] = true
					}
				}
			}
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || compKeys[key] || entry.stub.resType == "Patient" {
			continue
		}
		if refTargets[key] {
			compKeys[key] = true
			continue
		}
		if entry.stub.resType == "Provenance" && entry.indexes != nil {
			for _, ref := range entry.indexes.References {
				if compKeys[resKey(params.TenantID, ref.TargetType, ref.TargetID)] {
					compKeys[key] = true
					break
				}
			}
		}
	}
	var includes []store.SearchResult
	for key := range compKeys {
		entry, ok := s.resources[key]
		if !ok || entry.stub.resType == "Patient" {
			continue
		}
		if !matchesEverythingFilters(entry.stub.resType, entry.stub.lastUpdated, params.ResourceTypes, params.Since, params.Until) {
			continue
		}
		includes = append(includes, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	s.mu.RUnlock()
	pagedIncludes, compTotal := paginateEverythingIncludes(includes, params.Offset, params.Count)
	return &store.SearchResults{
		Matches:  matches,
		Includes: pagedIncludes,
		Total:    len(matches) + compTotal,
	}, nil
}

// EncounterEverything returns the target Encounter and all compartment-linked resources.
func (s *Store) EncounterEverything(ctx context.Context, params store.EncounterEverythingParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.encounterEverythingSQL(ctx, params)
	}
	encRec, err := s.ReadResourceWithMeta(ctx, params.TenantID, "Encounter", params.EncounterID)
	if err != nil {
		return nil, err
	}
	var matches []store.SearchResult
	if matchesEverythingFilters("Encounter", encRec.LastUpdated, params.ResourceTypes, params.Since, params.Until) {
		matches = append(matches, store.SearchResult{
			ResType:       "Encounter",
			ResID:         encRec.ResID,
			ResVersion:    encRec.ResVersion,
			LastUpdated:   encRec.LastUpdated,
			ResourceProto: encRec.ResourceProto,
		})
	}
	focalKey := resKey(params.TenantID, "Encounter", params.EncounterID)
	s.mu.RLock()
	compKeys := map[string]bool{focalKey: true}
	refTargets := make(map[string]bool)
	if encEntry, ok := s.resources[focalKey]; ok && encEntry.indexes != nil {
		for _, ref := range encEntry.indexes.References {
			if ref.TargetType != "" && ref.TargetID != "" {
				refTargets[resKey(params.TenantID, ref.TargetType, ref.TargetID)] = true
			}
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || key == focalKey {
			continue
		}
		if entry.stub.encounterID == params.EncounterID {
			compKeys[key] = true
			if entry.indexes != nil {
				for _, ref := range entry.indexes.References {
					if ref.TargetType != "" && ref.TargetID != "" {
						refTargets[resKey(params.TenantID, ref.TargetType, ref.TargetID)] = true
					}
				}
			}
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || compKeys[key] {
			continue
		}
		if refTargets[key] {
			compKeys[key] = true
		}
	}
	var includes []store.SearchResult
	for key := range compKeys {
		if key == focalKey {
			continue
		}
		entry, ok := s.resources[key]
		if !ok || !matchesEverythingFilters(entry.stub.resType, entry.stub.lastUpdated, params.ResourceTypes, params.Since, params.Until) {
			continue
		}
		includes = append(includes, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	s.mu.RUnlock()
	pagedIncludes, compTotal := paginateEverythingIncludes(includes, params.Offset, params.Count)
	return &store.SearchResults{
		Matches:  matches,
		Includes: pagedIncludes,
		Total:    len(matches) + compTotal,
	}, nil
}

// GroupEverything returns the focal Group and cohort resources.
func (s *Store) GroupEverything(ctx context.Context, params store.GroupEverythingParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.groupEverythingSQL(ctx, params)
	}
	var matches []store.SearchResult
	if grpRec, err := s.ReadResourceWithMeta(ctx, params.TenantID, "Group", params.GroupID); err == nil {
		if matchesEverythingFilters("Group", grpRec.LastUpdated, params.ResourceTypes, params.Since, params.Until) {
			matches = append(matches, store.SearchResult{
				ResType:       "Group",
				ResID:         grpRec.ResID,
				ResVersion:    grpRec.ResVersion,
				LastUpdated:   grpRec.LastUpdated,
				ResourceProto: grpRec.ResourceProto,
			})
		}
	} else if !params.AllPatients {
		return nil, err
	}
	patientSet := make(map[string]bool, len(params.PatientIDs))
	for _, pid := range params.PatientIDs {
		patientSet[pid] = true
	}
	s.mu.RLock()
	var includes []store.SearchResult
	for _, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || entry.stub.resType == "Group" {
			continue
		}
		inCohort := params.AllPatients || patientSet[entry.stub.patientID] || patientSet[entry.stub.fhirPatientRefID] || (entry.stub.resType == "Patient" && patientSet[entry.stub.resID])
		if !inCohort || !matchesEverythingFilters(entry.stub.resType, entry.stub.lastUpdated, params.ResourceTypes, params.Since, params.Until) {
			continue
		}
		includes = append(includes, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	s.mu.RUnlock()
	pagedIncludes, compTotal := paginateEverythingIncludes(includes, params.Offset, params.Count)
	return &store.SearchResults{
		Matches:  matches,
		Includes: pagedIncludes,
		Total:    len(matches) + compTotal,
	}, nil
}

// BelongsToPatientCompartment checks whether a resource belongs to patientID's compartment.
func (s *Store) BelongsToPatientCompartment(ctx context.Context, tenantID, resType, resID, patientID string) (bool, error) {
	if strings.EqualFold(resType, "Patient") {
		return resID == patientID, nil
	}
	if !store.IsPatientCompartmentResourceType(resType) {
		return true, nil
	}
	if s.DirectSQL() {
		return s.belongsToPatientCompartmentSQL(ctx, tenantID, resType, resID, patientID)
	}
	key := resKey(tenantID, resType, resID)
	s.mu.RLock()
	entry, ok := s.resources[key]
	if !ok || entry.stub.isDeleted || entry.stub.recordStatus == "MERGED_OUT" {
		s.mu.RUnlock()
		return false, nil
	}
	if entry.stub.patientID == patientID {
		s.mu.RUnlock()
		return true, nil
	}
	if patEntry, pOK := s.resources[resKey(tenantID, "Patient", patientID)]; pOK && !patEntry.stub.isDeleted && patEntry.stub.recordStatus != "MERGED_OUT" && patEntry.stub.patientID != "" {
		if entry.stub.patientID == patEntry.stub.patientID {
			s.mu.RUnlock()
			return true, nil
		}
	}
	inComp := entry.stub.fhirPatientRefID == patientID && (entry.stub.patientID == "" || entry.stub.patientID == patientID)
	s.mu.RUnlock()
	return inComp, nil
}

// SearchPatientMatchCandidates returns candidate Patient resources for $match and $member-match.
func (s *Store) SearchPatientMatchCandidates(ctx context.Context, params store.PatientMatchCandidateParams) ([]store.SearchResult, error) {
	if s.DirectSQL() {
		return s.searchPatientMatchCandidatesSQL(ctx, params)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []store.SearchResult
	for _, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || entry.stub.resType != "Patient" {
			continue
		}
		if params.RestrictedPatientID != "" && entry.stub.resID != params.RestrictedPatientID {
			continue
		}
		out = append(out, store.SearchResult{
			ResType:       "Patient",
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.protoBytes(),
		})
	}
	return out, nil
}

// ResourceGraph traverses GraphDefinition links starting from (ResourceType, ResourceID).
func (s *Store) ResourceGraph(ctx context.Context, params store.ResourceGraphParams) (*store.SearchResults, error) {
	if s.DirectSQL() {
		return s.resourceGraphSQL(ctx, params)
	}
	focal, err := s.ReadResourceWithMeta(ctx, params.TenantID, params.ResourceType, params.ResourceID)
	if err != nil {
		return nil, err
	}
	matches := []store.SearchResult{{
		ResType:       focal.ResType,
		ResID:         focal.ResID,
		ResVersion:    focal.ResVersion,
		LastUpdated:   focal.LastUpdated,
		ResourceProto: focal.ResourceProto,
	}}
	focalKey := resKey(params.TenantID, params.ResourceType, params.ResourceID)
	s.mu.RLock()
	seen := map[string]bool{focalKey: true}
	if focalEntry, ok := s.resources[focalKey]; ok && focalEntry.indexes != nil {
		for _, ref := range focalEntry.indexes.References {
			s.appendIncludeByTargetLocked(params.TenantID, ref.TargetType, ref.TargetID, seen, &matches)
		}
	}
	for key, entry := range s.resources {
		if entry.stub.tenantID != params.TenantID || entry.stub.isDeleted || seen[key] {
			continue
		}
		linked := (strings.EqualFold(params.ResourceType, "Patient") && (entry.stub.patientID == params.ResourceID || entry.stub.fhirPatientRefID == params.ResourceID)) ||
			(strings.EqualFold(params.ResourceType, "Encounter") && entry.stub.encounterID == params.ResourceID)
		if !linked && entry.indexes != nil {
			for _, ref := range entry.indexes.References {
				if ref.TargetID == params.ResourceID && (ref.TargetType == "" || strings.EqualFold(ref.TargetType, params.ResourceType)) {
					linked = true
					break
				}
			}
		}
		if linked {
			seen[key] = true
			matches = append(matches, store.SearchResult{
				ResType:       entry.stub.resType,
				ResID:         entry.stub.resID,
				ResVersion:    int(entry.stub.resVersion),
				LastUpdated:   entry.stub.lastUpdated,
				ResourceProto: entry.protoBytes(),
			})
		}
	}
	s.mu.RUnlock()
	return &store.SearchResults{
		Matches: matches,
		Total:   len(matches),
	}, nil
}

// AggregateMeta returns distinct _profile, _tag, and _security values across active resources.
func (s *Store) AggregateMeta(ctx context.Context, tenantID, resType string) (*store.AggregatedMeta, error) {
	if s.DirectSQL() {
		return s.aggregateMetaSQL(ctx, tenantID, resType)
	}
	out := &store.AggregatedMeta{}
	profSeen := make(map[string]bool)
	tagSeen := make(map[string]bool)
	secSeen := make(map[string]bool)

	s.mu.RLock()
	for _, entry := range s.resources {
		if entry.stub.tenantID != tenantID || entry.stub.isDeleted {
			continue
		}
		if resType != "" && entry.stub.resType != resType {
			continue
		}
		if entry.indexes == nil {
			continue
		}
		for _, u := range entry.indexes.URIs {
			if u.SpName == "_profile" && u.SpValue != "" && !profSeen[u.SpValue] {
				profSeen[u.SpValue] = true
				out.Profiles = append(out.Profiles, u.SpValue)
			}
		}
		for _, t := range entry.indexes.Tokens {
			key := t.SpSystem + "|" + t.SpValue
			if t.SpName == "_tag" && !tagSeen[key] {
				tagSeen[key] = true
				out.Tags = append(out.Tags, store.MetaCodingPair{System: t.SpSystem, Code: t.SpValue})
			} else if t.SpName == "_security" && !secSeen[key] {
				secSeen[key] = true
				out.Security = append(out.Security, store.MetaCodingPair{System: t.SpSystem, Code: t.SpValue})
			}
		}
	}
	s.mu.RUnlock()
	sort.Strings(out.Profiles)
	return out, nil
}
