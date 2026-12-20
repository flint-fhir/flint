package doris

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

func appendUniqueString(dst []string, vals ...string) []string {
	for _, v := range vals {
		if v == "" || slices.Contains(dst, v) {
			continue
		}
		dst = append(dst, v)
	}
	return dst
}

func mergeSearchFilterValues(multi map[string][]string, single map[string]string) map[string][]string {
	if len(multi) == 0 && len(single) == 0 {
		return nil
	}
	out := make(map[string][]string, len(multi)+len(single))
	for k, vals := range multi {
		for _, v := range vals {
			if v != "" {
				out[k] = appendUniqueString(out[k], v)
			}
		}
	}
	for k, v := range single {
		if v != "" {
			out[k] = appendUniqueString(out[k], v)
		}
	}
	return out
}

func approximateDateBounds(low, high time.Time) (time.Time, time.Time) {
	effHigh := high
	if !effHigh.After(low) {
		effHigh = low
	}
	span := effHigh.Sub(low)
	distFromNow := time.Since(low).Abs()
	margin := max(span/10, distFromNow/10, 30*24*time.Hour)
	return low.Add(-margin), effHigh.Add(margin)
}

func buildDorisTimestampCondition(colExpr string, op store.DateOp) (string, []any) {
	low := op.Value.UTC()
	high := op.High.UTC()
	if high.IsZero() && low.Hour() == 0 && low.Minute() == 0 && low.Second() == 0 && low.Nanosecond() == 0 {
		high = low.Add(24 * time.Hour)
	}
	switch op.Prefix {
	case "lt", "eb":
		return colExpr + " < ?", []any{low}
	case "le":
		if high.After(low) {
			return colExpr + " < ?", []any{high}
		}
		return colExpr + " <= ?", []any{low}
	case "gt", "sa":
		if high.After(low) {
			return colExpr + " >= ?", []any{high}
		}
		return colExpr + " > ?", []any{low}
	case "ge":
		return colExpr + " >= ?", []any{low}
	case "ne":
		if high.After(low) {
			return fmt.Sprintf("(%s < ? OR %s >= ?)", colExpr, colExpr), []any{low, high}
		}
		return colExpr + " != ?", []any{low}
	case "ap":
		apLow, apHigh := approximateDateBounds(low, high)
		return fmt.Sprintf("(%s >= ? AND %s <= ?)", colExpr, colExpr), []any{apLow, apHigh}
	default: // "", "eq"
		if high.After(low) {
			return fmt.Sprintf("(%s >= ? AND %s < ?)", colExpr, colExpr), []any{low, high}
		}
		return colExpr + " = ?", []any{low}
	}
}

func appendDorisOfTypeTokenCondition(conds []string, args []any, spKey, rawVal string) ([]string, []any) {
	var orParts []string
	var orArgs []any
	for item := range strings.SplitSeq(rawVal, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		parts := strings.SplitN(item, "|", 3)
		if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
			return conds, args
		}
		orParts = append(orParts, "array_contains(code_tokens, ?)")
		orArgs = append(orArgs, spKey+"="+parts[0]+"|"+parts[1]+"|"+parts[2])
	}
	if len(orParts) > 0 {
		conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
		args = append(args, orArgs...)
	}
	return conds, args
}

func dorisTokenCandidatesForItem(spName, item string) ([]string, bool) {
	isEnum := store.IsEnumTokenParam(spName)
	if sys, code, hasPipe := strings.Cut(item, "|"); hasPipe {
		// System-only queries ("sys|") are not indexed as bare system tokens; let Go evaluate them.
		if code == "" {
			return nil, false
		}
		codes := appendUniqueString(nil, code)
		if isEnum {
			normVal := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
			upperVal := strings.ToUpper(strings.ReplaceAll(code, "-", "_"))
			codes = appendUniqueString(codes, normVal, upperVal)
		}
		var out []string
		for _, c := range codes {
			if sys != "" {
				out = appendUniqueString(out, spName+"="+sys+"|"+c)
			}
			// Include bare token form to preserve enum system-optional fallback semantics.
			if sys == "" || isEnum {
				out = appendUniqueString(out, spName+"=|"+c)
			}
		}
		return out, true
	}

	vals := appendUniqueString(nil, item, strings.ToLower(item), strings.ToUpper(item))
	if isEnum {
		normVal := strings.ToLower(strings.ReplaceAll(item, "_", "-"))
		upperVal := strings.ToUpper(strings.ReplaceAll(item, "-", "_"))
		vals = appendUniqueString(vals, normVal, upperVal)
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		out = appendUniqueString(out, spName+"=|"+v)
	}
	return out, true
}

func appendDorisTokenConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.TokenFilters, params.Tokens)
	for _, spKey := range slices.Sorted(maps.Keys(merged)) {
		if strings.HasSuffix(spKey, ":of-type") {
			for _, rawVal := range merged[spKey] {
				conds, args = appendDorisOfTypeTokenCondition(conds, args, spKey, rawVal)
			}
			continue
		}
		if strings.Contains(spKey, ":") {
			continue
		}
		for _, rawVal := range merged[spKey] {
			var orParts []string
			var orArgs []any
			canPush := true
			for item := range strings.SplitSeq(rawVal, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				cands, ok := dorisTokenCandidatesForItem(spKey, item)
				if !ok {
					canPush = false
					break
				}
				for _, tok := range cands {
					orParts = append(orParts, "array_contains(code_tokens, ?)")
					orArgs = append(orArgs, tok)
				}
			}
			if canPush && len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

func appendDorisReferenceConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.ReferenceFilters, params.References)
	for _, spName := range slices.Sorted(maps.Keys(merged)) {
		if strings.ContainsAny(spName, ":.") {
			continue
		}
		for _, rawRef := range merged[spName] {
			var orParts []string
			var orArgs []any
			for item := range strings.SplitSeq(rawRef, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				orParts = append(orParts, "array_contains(reference_tokens, ?)")
				orArgs = append(orArgs, spName+"="+item)
				if slash := strings.LastIndexByte(item, '/'); slash != -1 {
					orParts = append(orParts, "array_contains(reference_tokens, ?)")
					orArgs = append(orArgs, spName+"="+item[slash+1:])
				}
			}
			if len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

func appendDorisURIConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.URIFilters, params.URIs)
	for _, spName := range slices.Sorted(maps.Keys(merged)) {
		if strings.Contains(spName, ":") {
			continue
		}
		for _, rawURI := range merged[spName] {
			var orParts []string
			var orArgs []any
			for item := range strings.SplitSeq(rawURI, ",") {
				want := strings.TrimSpace(item)
				if want == "" {
					continue
				}
				orParts = append(orParts, "array_contains(uri_tokens, ?)")
				orArgs = append(orArgs, spName+"="+want)
			}
			if len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

func appendDorisExactStringConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.StringFilters, params.Strings)
	for _, spKey := range slices.Sorted(maps.Keys(merged)) {
		if !strings.HasSuffix(spKey, ":exact") {
			continue
		}
		baseName := strings.TrimSuffix(spKey, ":exact")
		if strings.Contains(baseName, ":") {
			continue
		}
		for _, rawStr := range merged[spKey] {
			var orParts []string
			var orArgs []any
			for _, item := range store.SplitSearchORValues(rawStr) {
				needle := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(item)))
				if needle == "" {
					continue
				}
				orParts = append(orParts, "array_contains(string_tokens, ?)")
				orArgs = append(orArgs, baseName+"="+needle)
			}
			if len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

type searchTableTarget struct {
	tableName string
	resType   string // non-empty for single core table
	resTypes  []string
	isCore    bool
}

func resolveSearchTableTargets(resType string, resTypes []string) []searchTableTarget {
	if resType != "" {
		tbl, isCore := ResolveTableForResourceType(resType)
		rtOverride := ""
		if isCore {
			rtOverride = resType
		}
		return []searchTableTarget{{
			tableName: tbl,
			resType:   rtOverride,
			resTypes:  []string{resType},
			isCore:    isCore,
		}}
	}
	if len(resTypes) > 0 {
		var targets []searchTableTarget
		seenCore := make(map[string]bool)
		var rareTypes []string
		for _, rt := range resTypes {
			if rt == "" {
				continue
			}
			tbl, isCore := ResolveTableForResourceType(rt)
			if isCore {
				if !seenCore[tbl] {
					seenCore[tbl] = true
					targets = append(targets, searchTableTarget{
						tableName: tbl,
						resType:   rt,
						resTypes:  []string{rt},
						isCore:    true,
					})
				}
			} else {
				rareTypes = append(rareTypes, rt)
			}
		}
		if len(rareTypes) > 0 {
			targets = append(targets, searchTableTarget{
				tableName: "fhir_resource_index",
				resTypes:  rareTypes,
				isCore:    false,
			})
		}
		return targets
	}

	targets := make([]searchTableTarget, 0, len(coreTableSpecsOrdered)+1)
	for _, spec := range AllCoreTableSpecs() {
		targets = append(targets, searchTableTarget{
			tableName: spec.TableName,
			resType:   spec.ResType,
			resTypes:  []string{spec.ResType},
			isCore:    true,
		})
	}
	targets = append(targets, searchTableTarget{
		tableName: "fhir_resource_index",
		isCore:    false,
	})
	return targets
}

func buildDirectSearchWhereSQL(isCore bool, resTypes []string, params store.SearchParams) (string, []any) {
	conds := []string{"tenant_id = ?", "is_deleted = FALSE"}
	args := []any{params.TenantID}

	if !isCore {
		if len(resTypes) == 1 {
			conds = append(conds, "res_type = ?")
			args = append(args, resTypes[0])
		} else if len(resTypes) > 1 {
			ph := make([]string, len(resTypes))
			for i, rt := range resTypes {
				ph[i] = "?"
				args = append(args, rt)
			}
			conds = append(conds, "res_type IN ("+strings.Join(ph, ", ")+")")
		}
	}

	if params.ID != "" {
		var ids []string
		for part := range strings.SplitSeq(params.ID, ",") {
			cleaned := strings.TrimSpace(part)
			if slash := strings.LastIndexByte(cleaned, '/'); slash != -1 {
				cleaned = cleaned[slash+1:]
			}
			if cleaned != "" {
				ids = append(ids, cleaned)
			}
		}
		if len(ids) == 1 {
			conds = append(conds, "res_id = ?")
			args = append(args, ids[0])
		} else if len(ids) > 1 {
			ph := make([]string, len(ids))
			for i, id := range ids {
				ph[i] = "?"
				args = append(args, id)
			}
			conds = append(conds, "res_id IN ("+strings.Join(ph, ", ")+")")
		}
	}

	for _, op := range params.LastUpdated {
		c, cArgs := buildDorisTimestampCondition("last_updated", op)
		conds = append(conds, c)
		args = append(args, cArgs...)
	}

	conds, args = appendDorisTokenConditions(conds, args, params)
	conds, args = appendDorisReferenceConditions(conds, args, params)
	conds, args = appendDorisURIConditions(conds, args, params)
	conds, args = appendDorisExactStringConditions(conds, args, params)

	return strings.Join(conds, " AND "), args
}

func (s *Store) listTenantEntriesSQL(ctx context.Context, tenantID string) ([]storedEntry, error) {
	extractors := store.DefaultIndexExtractors()
	var allStubs []rowStub
	for _, tgt := range resolveSearchTableTargets("", nil) {
		tblRef, err := s.tenantTableRef(ctx, tenantID, tgt.tableName)
		if err != nil {
			return nil, err
		}
		stubs, err := s.scanRowStubsFromTableSQL(
			ctx, tenantID, tblRef, tgt.resType,
			"tenant_id = ? AND is_deleted = FALSE", []any{tenantID}, "",
		)
		if err != nil {
			return nil, err
		}
		allStubs = append(allStubs, stubs...)
	}
	return s.hydrateRowStubsSQL(ctx, tenantID, allStubs, extractors)
}

type sqlViewCache struct {
	ctx        context.Context
	s          *Store
	byKey      map[string]storedEntry
	missing    map[string]bool
	tenantAll  []store.IndexedResourceView
	allFetched bool
	extractors map[string]store.IndexExtractorFunc
}

func newSQLViewCache(ctx context.Context, s *Store, seed []storedEntry) *sqlViewCache {
	c := &sqlViewCache{
		ctx:        ctx,
		s:          s,
		byKey:      make(map[string]storedEntry, len(seed)),
		missing:    make(map[string]bool),
		extractors: store.DefaultIndexExtractors(),
	}
	for _, entry := range seed {
		c.byKey[resKey(entry.stub.tenantID, entry.stub.resType, entry.stub.resID)] = entry
	}
	return c
}

func (c *sqlViewCache) lookup(tenantID, resType, resID string) (store.IndexedResourceView, bool) {
	if resID == "" {
		return store.IndexedResourceView{}, false
	}
	if resType != "" {
		k := resKey(tenantID, resType, resID)
		if entry, ok := c.byKey[k]; ok && !entry.stub.isDeleted {
			return toIndexedView(entry), true
		}
		for _, entry := range c.byKey {
			if entry.stub.tenantID == tenantID && !entry.stub.isDeleted && entry.stub.resID == resID && strings.EqualFold(entry.stub.resType, resType) {
				return toIndexedView(entry), true
			}
		}
		if c.missing[k] || c.allFetched {
			return store.IndexedResourceView{}, false
		}
		stub, err := c.s.readCurrentRowStubSQL(c.ctx, tenantID, resType, resID)
		if err != nil || stub.isDeleted {
			c.missing[k] = true
			return store.IndexedResourceView{}, false
		}
		entries, err := c.s.hydrateRowStubsSQL(c.ctx, tenantID, []rowStub{*stub}, c.extractors)
		if err != nil || len(entries) == 0 {
			return store.IndexedResourceView{}, false
		}
		c.byKey[resKey(tenantID, entries[0].stub.resType, entries[0].stub.resID)] = entries[0]
		return toIndexedView(entries[0]), true
	}

	for _, entry := range c.byKey {
		if entry.stub.tenantID == tenantID && !entry.stub.isDeleted && entry.stub.resID == resID {
			return toIndexedView(entry), true
		}
	}
	if c.allFetched {
		return store.IndexedResourceView{}, false
	}
	for _, tgt := range resolveSearchTableTargets("", nil) {
		tblRef, err := c.s.tenantTableRef(c.ctx, tenantID, tgt.tableName)
		if err != nil {
			continue
		}
		stubs, err := c.s.scanRowStubsFromTableSQL(
			c.ctx, tenantID, tblRef, tgt.resType,
			"tenant_id = ? AND res_id = ? AND is_deleted = FALSE", []any{tenantID, resID}, "LIMIT 1",
		)
		if err == nil && len(stubs) > 0 {
			entries, hErr := c.s.hydrateRowStubsSQL(c.ctx, tenantID, stubs[:1], c.extractors)
			if hErr == nil && len(entries) > 0 {
				c.byKey[resKey(tenantID, entries[0].stub.resType, entries[0].stub.resID)] = entries[0]
				return toIndexedView(entries[0]), true
			}
		}
	}
	return store.IndexedResourceView{}, false
}

func (c *sqlViewCache) listTenantViews(tenantID string) []store.IndexedResourceView {
	if c.allFetched {
		return c.tenantAll
	}
	entries, err := c.s.listTenantEntriesSQL(c.ctx, tenantID)
	if err != nil {
		return nil
	}
	out := make([]store.IndexedResourceView, 0, len(entries))
	for _, entry := range entries {
		c.byKey[resKey(entry.stub.tenantID, entry.stub.resType, entry.stub.resID)] = entry
		out = append(out, toIndexedView(entry))
	}
	c.tenantAll = out
	c.allFetched = true
	return out
}

func (c *sqlViewCache) matchRefInStub(tenantID string, entry storedEntry, spName, rawRef string) bool {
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
			view, ok := c.lookup(tenantID, r.TargetType, r.TargetID)
			if !ok {
				continue
			}
			targetEntry, exists := c.byKey[resKey(view.TenantID, view.ResType, view.ResID)]
			if exists && matchTokenInStub(targetEntry.stub, targetEntry.indexes, "identifier", rawRef) {
				return true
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

func (c *sqlViewCache) matchesSearchParams(entry storedEntry, params store.SearchParams) bool {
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
		if !c.matchRefInStub(params.TenantID, entry, spName, ref) {
			return false
		}
	}
	for spName, refs := range params.ReferenceFilters {
		for _, r := range refs {
			if !c.matchRefInStub(params.TenantID, entry, spName, r) {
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
	return store.EvaluateAdvancedSearchParams(toIndexedView(entry), params, c.lookup, c.listTenantViews)
}

func (s *Store) searchSQL(ctx context.Context, params store.SearchParams) (*store.SearchResults, error) {
	targets := resolveSearchTableTargets(params.ResType, params.ResTypes)
	var allStubs []rowStub
	for _, tgt := range targets {
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, tgt.tableName)
		if err != nil {
			return nil, err
		}
		whereSQL, whereArgs := buildDirectSearchWhereSQL(tgt.isCore, tgt.resTypes, params)
		stubs, err := s.scanRowStubsFromTableSQL(ctx, params.TenantID, tblRef, tgt.resType, whereSQL, whereArgs, "ORDER BY last_updated DESC, res_id ASC")
		if err != nil {
			return nil, err
		}
		allStubs = append(allStubs, stubs...)
	}

	extractors := store.DefaultIndexExtractors()
	candidates, err := s.hydrateRowStubsSQL(ctx, params.TenantID, allStubs, extractors)
	if err != nil {
		return nil, err
	}

	cache := newSQLViewCache(ctx, s, candidates)
	var matches []store.SearchResult
	for _, entry := range candidates {
		if !cache.matchesSearchParams(entry, params) {
			continue
		}
		matches = append(matches, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.rawProto,
		})
	}
	store.SortSearchResults(params.TenantID, matches, params.Sort, cache.lookup)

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
		includes = store.ResolveSearchIncludes(
			params.TenantID,
			matches,
			params.Includes,
			params.RevIncludes,
			cache.lookup,
			cache.listTenantViews,
		)
	}

	return &store.SearchResults{
		Matches:  matches,
		Includes: includes,
		Total:    total,
	}, nil
}

func (s *Store) patientEverythingSQL(ctx context.Context, params store.PatientEverythingParams) (*store.SearchResults, error) {
	bucketPatID, fhirPatID, patEntry, err := s.resolvePatientCompartmentBucketSQL(ctx, params.TenantID, params.PatientID)
	if err != nil {
		return nil, err
	}
	var matches []store.SearchResult
	if patEntry != nil && matchesEverythingFilters("Patient", patEntry.stub.lastUpdated, params.ResourceTypes, params.Since, params.Until) {
		matches = append(matches, store.SearchResult{
			ResType:       "Patient",
			ResID:         patEntry.stub.resID,
			ResVersion:    int(patEntry.stub.resVersion),
			LastUpdated:   patEntry.stub.lastUpdated,
			ResourceProto: patEntry.rawProto,
		})
	}

	// Query all 23 non-Patient colocated core tables + fhir_resource_index on (patient_id OR fhir_patient_ref_id).
	var compStubs []rowStub
	for _, spec := range AllCoreTableSpecs() {
		if !spec.PatientScoped || spec.ResType == "Patient" {
			continue
		}
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, spec.TableName)
		if err != nil {
			return nil, err
		}
		stubs, err := s.scanRowStubsFromTableSQL(
			ctx, params.TenantID, tblRef, spec.ResType,
			"tenant_id = ? AND is_deleted = FALSE AND (patient_id = ? OR fhir_patient_ref_id = ?)",
			[]any{params.TenantID, bucketPatID, fhirPatID}, "",
		)
		if err != nil {
			return nil, err
		}
		compStubs = append(compStubs, stubs...)
	}
	idxTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_index")
	if err != nil {
		return nil, err
	}
	idxStubs, err := s.scanRowStubsFromTableSQL(
		ctx, params.TenantID, idxTbl, "",
		"tenant_id = ? AND is_deleted = FALSE AND (patient_id = ? OR fhir_patient_ref_id = ?)",
		[]any{params.TenantID, bucketPatID, fhirPatID}, "",
	)
	if err != nil {
		return nil, err
	}
	compStubs = append(compStubs, idxStubs...)

	extractors := store.DefaultIndexExtractors()
	compEntries, err := s.hydrateRowStubsSQL(ctx, params.TenantID, compStubs, extractors)
	if err != nil {
		return nil, err
	}

	byKey := make(map[string]storedEntry, len(compEntries)+1)
	if patEntry != nil {
		byKey[resKey(params.TenantID, "Patient", fhirPatID)] = *patEntry
	}
	for _, entry := range compEntries {
		byKey[resKey(entry.stub.tenantID, entry.stub.resType, entry.stub.resID)] = entry
	}

	focalKey := resKey(params.TenantID, "Patient", fhirPatID)
	compKeys := map[string]bool{focalKey: true}
	type typeAndID struct {
		resType string
		resID   string
	}
	refTargets := make(map[typeAndID]bool)
	collectRefs := func(entry storedEntry) {
		if entry.indexes == nil {
			return
		}
		for _, ref := range entry.indexes.References {
			if ref.TargetType != "" && ref.TargetID != "" && !strings.EqualFold(ref.TargetType, "Patient") {
				refTargets[typeAndID{ref.TargetType, ref.TargetID}] = true
			}
		}
	}
	if patEntry != nil {
		collectRefs(*patEntry)
	}
	for k, entry := range byKey {
		if entry.stub.resType == "Patient" {
			continue
		}
		compKeys[k] = true
		collectRefs(entry)
	}

	// Fetch directly referenced supporting resources (e.g. Practitioner, Organization, Medication, Location).
	var missingInputs []store.ResourceInput
	for tid := range refTargets {
		k := resKey(params.TenantID, tid.resType, tid.resID)
		if _, exists := byKey[k]; !exists {
			missingInputs = append(missingInputs, store.ResourceInput{
				TenantID: params.TenantID,
				ResType:  tid.resType,
				ResID:    tid.resID,
			})
		}
	}
	if len(missingInputs) > 0 {
		refStubMap, err := s.prefetchStubsByTableSQL(ctx, params.TenantID, missingInputs)
		if err != nil {
			return nil, err
		}
		var refStubs []rowStub
		for _, st := range refStubMap {
			if !st.isDeleted {
				refStubs = append(refStubs, st)
			}
		}
		if len(refStubs) > 0 {
			refEntries, err := s.hydrateRowStubsSQL(ctx, params.TenantID, refStubs, extractors)
			if err != nil {
				return nil, err
			}
			for _, re := range refEntries {
				k := resKey(re.stub.tenantID, re.stub.resType, re.stub.resID)
				byKey[k] = re
				compKeys[k] = true
			}
		}
	}

	// Include Provenance resources in fhir_resource_index referencing any compartment resource.
	provStubs, err := s.scanRowStubsFromTableSQL(
		ctx, params.TenantID, idxTbl, "Provenance",
		"tenant_id = ? AND res_type = 'Provenance' AND is_deleted = FALSE",
		[]any{params.TenantID}, "",
	)
	if err == nil && len(provStubs) > 0 {
		provEntries, pErr := s.hydrateRowStubsSQL(ctx, params.TenantID, provStubs, extractors)
		if pErr == nil {
			for _, pe := range provEntries {
				k := resKey(pe.stub.tenantID, pe.stub.resType, pe.stub.resID)
				if compKeys[k] || pe.indexes == nil {
					continue
				}
				for _, ref := range pe.indexes.References {
					if compKeys[resKey(params.TenantID, ref.TargetType, ref.TargetID)] {
						byKey[k] = pe
						compKeys[k] = true
						break
					}
				}
			}
		}
	}

	var includes []store.SearchResult
	for key := range compKeys {
		entry, ok := byKey[key]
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
			ResourceProto: entry.rawProto,
		})
	}
	pagedIncludes, compTotal := paginateEverythingIncludes(includes, params.Offset, params.Count)
	return &store.SearchResults{
		Matches:  matches,
		Includes: pagedIncludes,
		Total:    len(matches) + compTotal,
	}, nil
}

func (s *Store) encounterEverythingSQL(ctx context.Context, params store.EncounterEverythingParams) (*store.SearchResults, error) {
	encRec, err := s.readResourceWithMetaSQL(ctx, params.TenantID, "Encounter", params.EncounterID)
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

	entries, err := s.listTenantEntriesSQL(ctx, params.TenantID)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]storedEntry, len(entries))
	for _, entry := range entries {
		byKey[resKey(entry.stub.tenantID, entry.stub.resType, entry.stub.resID)] = entry
	}
	focalKey := resKey(params.TenantID, "Encounter", params.EncounterID)
	compKeys := map[string]bool{focalKey: true}
	refTargets := make(map[string]bool)
	if encEntry, ok := byKey[focalKey]; ok && encEntry.indexes != nil {
		for _, ref := range encEntry.indexes.References {
			if ref.TargetType != "" && ref.TargetID != "" {
				refTargets[resKey(params.TenantID, ref.TargetType, ref.TargetID)] = true
			}
		}
	}
	for key, entry := range byKey {
		if key == focalKey {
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
	for key := range byKey {
		if compKeys[key] {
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
		entry, ok := byKey[key]
		if !ok || !matchesEverythingFilters(entry.stub.resType, entry.stub.lastUpdated, params.ResourceTypes, params.Since, params.Until) {
			continue
		}
		includes = append(includes, store.SearchResult{
			ResType:       entry.stub.resType,
			ResID:         entry.stub.resID,
			ResVersion:    int(entry.stub.resVersion),
			LastUpdated:   entry.stub.lastUpdated,
			ResourceProto: entry.rawProto,
		})
	}
	pagedIncludes, compTotal := paginateEverythingIncludes(includes, params.Offset, params.Count)
	return &store.SearchResults{
		Matches:  matches,
		Includes: pagedIncludes,
		Total:    len(matches) + compTotal,
	}, nil
}

func (s *Store) groupEverythingSQL(ctx context.Context, params store.GroupEverythingParams) (*store.SearchResults, error) {
	var matches []store.SearchResult
	if grpRec, err := s.readResourceWithMetaSQL(ctx, params.TenantID, "Group", params.GroupID); err == nil {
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
	entries, err := s.listTenantEntriesSQL(ctx, params.TenantID)
	if err != nil {
		return nil, err
	}
	var includes []store.SearchResult
	for _, entry := range entries {
		if entry.stub.resType == "Group" {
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
			ResourceProto: entry.rawProto,
		})
	}
	pagedIncludes, compTotal := paginateEverythingIncludes(includes, params.Offset, params.Count)
	return &store.SearchResults{
		Matches:  matches,
		Includes: pagedIncludes,
		Total:    len(matches) + compTotal,
	}, nil
}

func (s *Store) belongsToPatientCompartmentSQL(ctx context.Context, tenantID, resType, resID, patientID string) (bool, error) {
	stub, err := s.readCurrentRowStubSQL(ctx, tenantID, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if stub.isDeleted {
		return false, nil
	}
	if stub.patientID == patientID || stub.fhirPatientRefID == patientID {
		return true, nil
	}
	// Resolve Patient's canonical APID in case caller passed Patient.id while child stores canonical patient_id.
	patStub, pErr := s.readCurrentRowStubSQL(ctx, tenantID, "Patient", patientID)
	if pErr == nil && patStub != nil && !patStub.isDeleted && patStub.patientID != "" {
		return stub.patientID == patStub.patientID, nil
	}
	return false, nil
}

func (s *Store) searchPatientMatchCandidatesSQL(ctx context.Context, params store.PatientMatchCandidateParams) ([]store.SearchResult, error) {
	patTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_patient")
	if err != nil {
		return nil, err
	}
	conds := []string{"tenant_id = ?", "is_deleted = FALSE", "record_status != 'MERGED_OUT'"}
	args := []any{params.TenantID}
	if params.RestrictedPatientID != "" {
		conds = append(conds, "(res_id = ? OR patient_id = ?)")
		args = append(args, params.RestrictedPatientID, params.RestrictedPatientID)
	}
	stubs, err := s.scanRowStubsFromTableSQL(ctx, params.TenantID, patTbl, "Patient", strings.Join(conds, " AND "), args, "")
	if err != nil {
		return nil, err
	}
	entries, err := s.hydrateRowStubsSQL(ctx, params.TenantID, stubs, nil)
	if err != nil {
		return nil, err
	}
	out := make([]store.SearchResult, 0, len(entries))
	for _, e := range entries {
		out = append(out, store.SearchResult{
			ResType:       "Patient",
			ResID:         e.stub.resID,
			ResVersion:    int(e.stub.resVersion),
			LastUpdated:   e.stub.lastUpdated,
			ResourceProto: e.rawProto,
		})
	}
	return out, nil
}

func (s *Store) resourceGraphSQL(ctx context.Context, params store.ResourceGraphParams) (*store.SearchResults, error) {
	focal, err := s.readResourceWithMetaSQL(ctx, params.TenantID, params.ResourceType, params.ResourceID)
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

	entries, err := s.listTenantEntriesSQL(ctx, params.TenantID)
	if err != nil {
		return nil, err
	}
	byKey := make(map[string]storedEntry, len(entries))
	for _, entry := range entries {
		byKey[resKey(entry.stub.tenantID, entry.stub.resType, entry.stub.resID)] = entry
	}
	focalKey := resKey(params.TenantID, params.ResourceType, params.ResourceID)
	seen := map[string]bool{focalKey: true}
	appendTarget := func(targetType, targetID string) {
		if targetID == "" {
			return
		}
		if targetType != "" {
			k := resKey(params.TenantID, targetType, targetID)
			if seen[k] {
				return
			}
			if entry, ok := byKey[k]; ok {
				seen[k] = true
				matches = append(matches, store.SearchResult{
					ResType:       entry.stub.resType,
					ResID:         entry.stub.resID,
					ResVersion:    int(entry.stub.resVersion),
					LastUpdated:   entry.stub.lastUpdated,
					ResourceProto: entry.rawProto,
				})
			}
			return
		}
		for k, entry := range byKey {
			if entry.stub.resID == targetID && !seen[k] {
				seen[k] = true
				matches = append(matches, store.SearchResult{
					ResType:       entry.stub.resType,
					ResID:         entry.stub.resID,
					ResVersion:    int(entry.stub.resVersion),
					LastUpdated:   entry.stub.lastUpdated,
					ResourceProto: entry.rawProto,
				})
			}
		}
	}

	if focalEntry, ok := byKey[focalKey]; ok && focalEntry.indexes != nil {
		for _, ref := range focalEntry.indexes.References {
			appendTarget(ref.TargetType, ref.TargetID)
		}
	}
	for k, entry := range byKey {
		if seen[k] {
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
			seen[k] = true
			matches = append(matches, store.SearchResult{
				ResType:       entry.stub.resType,
				ResID:         entry.stub.resID,
				ResVersion:    int(entry.stub.resVersion),
				LastUpdated:   entry.stub.lastUpdated,
				ResourceProto: entry.rawProto,
			})
		}
	}
	return &store.SearchResults{
		Matches: matches,
		Total:   len(matches),
	}, nil
}

func (s *Store) aggregateMetaSQL(ctx context.Context, tenantID, resType string) (*store.AggregatedMeta, error) {
	targets := resolveSearchTableTargets(resType, nil)
	var allStubs []rowStub
	for _, tgt := range targets {
		tblRef, err := s.tenantTableRef(ctx, tenantID, tgt.tableName)
		if err != nil {
			return nil, err
		}
		where := "tenant_id = ? AND is_deleted = FALSE"
		args := []any{tenantID}
		if !tgt.isCore && resType != "" {
			where += " AND res_type = ?"
			args = append(args, resType)
		}
		stubs, err := s.scanRowStubsFromTableSQL(ctx, tenantID, tblRef, tgt.resType, where, args, "")
		if err != nil {
			return nil, err
		}
		allStubs = append(allStubs, stubs...)
	}

	out := &store.AggregatedMeta{}
	profSeen := make(map[string]bool)
	tagSeen := make(map[string]bool)
	secSeen := make(map[string]bool)

	for _, st := range allStubs {
		for _, tok := range st.uriTokens {
			if spName, uriVal, ok := strings.Cut(tok, "="); ok && spName == "_profile" && uriVal != "" && !profSeen[uriVal] {
				profSeen[uriVal] = true
				out.Profiles = append(out.Profiles, uriVal)
			}
		}
		for _, tok := range st.codeTokens {
			spName, rest, ok := strings.Cut(tok, "=")
			if !ok {
				continue
			}
			sys, code, hasPipe := strings.Cut(rest, "|")
			if !hasPipe || code == "" {
				continue
			}
			pairKey := sys + "|" + code
			if spName == "_tag" && !tagSeen[pairKey] {
				tagSeen[pairKey] = true
				out.Tags = append(out.Tags, store.MetaCodingPair{System: sys, Code: code})
			} else if spName == "_security" && !secSeen[pairKey] {
				secSeen[pairKey] = true
				out.Security = append(out.Security, store.MetaCodingPair{System: sys, Code: code})
			}
		}
	}
	sort.Strings(out.Profiles)
	return out, nil
}
