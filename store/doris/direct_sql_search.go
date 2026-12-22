package doris

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/flint-fhir/flint/store"
)

func (s *Store) countSearchMatchesSQL(ctx context.Context, tableRef, whereSQL string, args []any) (int, error) {
	q := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s`, tableRef, whereSQL)
	rows, err := s.queryDorisSQL(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	var total int
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, err
		}
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	return total, nil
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
	extractors := store.DefaultIndexExtractors()

	count := params.Count
	if count <= 0 {
		count = 20
	}
	if count > store.MaxSearchCount {
		count = store.MaxSearchCount
	}
	offset := max(params.Offset, 0)

	if orderBySQL, canPaginate := canPushFullSearchAndPaginationSQL(targets, params); canPaginate {
		tgt := targets[0]
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, tgt.tableName)
		if err != nil {
			return nil, err
		}
		whereSQL, whereArgs := s.buildDirectSearchWhereForTargetSQL(ctx, tgt, params)
		total, err := s.countSearchMatchesSQL(ctx, tblRef, whereSQL, whereArgs)
		if err != nil {
			return nil, err
		}
		if strings.EqualFold(params.Summary, "count") || total == 0 || offset >= total {
			return &store.SearchResults{
				Matches: []store.SearchResult{},
				Total:   total,
			}, nil
		}
		orderLimit := fmt.Sprintf("ORDER BY %s LIMIT %d OFFSET %d", orderBySQL, count, offset)
		pageStubs, err := s.scanRowStubsFromTableSQL(ctx, params.TenantID, tblRef, tgt.resType, whereSQL, whereArgs, orderLimit)
		if err != nil {
			return nil, err
		}
		hydrated, err := s.hydrateRowStubsSQL(ctx, params.TenantID, pageStubs, extractors)
		if err != nil {
			return nil, err
		}
		matches := make([]store.SearchResult, 0, len(hydrated))
		for _, entry := range hydrated {
			matches = append(matches, store.SearchResult{
				ResType:       entry.stub.resType,
				ResID:         entry.stub.resID,
				ResVersion:    int(entry.stub.resVersion),
				LastUpdated:   entry.stub.lastUpdated,
				ResourceProto: entry.rawProto,
			})
		}
		var includes []store.SearchResult
		if len(matches) > 0 && (len(params.Includes) > 0 || len(params.RevIncludes) > 0) {
			cache := newSQLViewCache(ctx, s, hydrated)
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

	var allStubs []rowStub
	for _, tgt := range targets {
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, tgt.tableName)
		if err != nil {
			return nil, err
		}
		whereSQL, whereArgs := s.buildDirectSearchWhereForTargetSQL(ctx, tgt, params)
		stubs, err := s.scanRowStubsFromTableSQL(ctx, params.TenantID, tblRef, tgt.resType, whereSQL, whereArgs, "ORDER BY last_updated DESC, res_id ASC")
		if err != nil {
			return nil, err
		}
		allStubs = append(allStubs, stubs...)
	}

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
