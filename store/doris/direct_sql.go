package doris

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

func nullablePtrTime(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

func mergeSearchIndexes(dst, src *store.SearchIndexes) {
	if dst == nil || src == nil {
		return
	}
	dst.Strings = append(dst.Strings, src.Strings...)
	dst.Tokens = append(dst.Tokens, src.Tokens...)
	dst.References = append(dst.References, src.References...)
	dst.URIs = append(dst.URIs, src.URIs...)
}

func (s *Store) readResourceWithMetaSQL(ctx context.Context, tenantID, resType, resID string) (*store.ResourceRecord, error) {
	stub, err := s.readCurrentRowStubSQL(ctx, tenantID, resType, resID)
	if err != nil {
		return nil, err
	}
	rec := &store.ResourceRecord{
		TenantID:    tenantID,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  int(stub.resVersion),
		LastUpdated: stub.lastUpdated,
		IsDeleted:   stub.isDeleted,
	}
	if stub.isDeleted {
		return rec, store.ErrResourceDeleted
	}
	entries, err := s.hydrateRowStubsSQL(ctx, tenantID, []rowStub{*stub}, store.DefaultIndexExtractors())
	if err != nil {
		return nil, err
	}
	if len(entries) > 0 {
		rec.ResourceProto = entries[0].rawProto
	}
	return rec, nil
}

func (s *Store) readResourceVersionSQL(ctx context.Context, tenantID, resType, resID string, version int) (*store.ResourceRecord, error) {
	histTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_resource_history")
	if err != nil {
		return nil, err
	}
	query := fmt.Sprintf(
		`SELECT is_deleted, last_updated FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version = ? AND record_status != 'MERGED_OUT' LIMIT 1`,
		histTbl,
	)
	rows, err := s.queryDorisSQL(ctx, query, tenantID, resType, resID, version)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, store.ErrNotFound
	}
	var rawDeleted, rawLastUpd any
	if err := rows.Scan(&rawDeleted, &rawLastUpd); err != nil {
		return nil, err
	}
	isDeleted := parseDorisBool(rawDeleted)
	lu := parseDorisTime(rawLastUpd)
	rec, err := s.reconstructHistoricalVersionSQL(ctx, tenantID, resType, resID, int32(version), isDeleted, lu)
	if err != nil {
		return nil, err
	}
	if isDeleted {
		return &rec, store.ErrResourceDeleted
	}
	return &rec, nil
}

func (s *Store) hydrateHistoryRowsSQL(ctx context.Context, tenantID string, histItems []dorisschema.FhirResourceHistoryRowDoris) ([]store.ResourceRecord, error) {
	if len(histItems) == 0 {
		return []store.ResourceRecord{}, nil
	}
	type verKey struct {
		resType string
		resID   string
		resVer  int32
	}
	type typeID struct {
		resType string
		resID   string
	}

	needByTable := make(map[string][]string)
	seenResID := make(map[typeID]bool)
	for _, hr := range histItems {
		if hr.IsDeleted {
			continue
		}
		k := typeID{hr.ResType, hr.ResID}
		if !seenResID[k] {
			seenResID[k] = true
			tblName, _ := ResolveTableForResourceType(hr.ResType)
			needByTable[tblName] = append(needByTable[tblName], hr.ResID)
		}
	}

	activeEntriesByKey := make(map[verKey]storedEntry)
	if len(needByTable) > 0 {
		var stubsToHydrate []rowStub
		for tblName, ids := range needByTable {
			tblRef, err := s.tenantTableRef(ctx, tenantID, tblName)
			if err != nil {
				return nil, err
			}
			resTypeOverride := ""
			for _, spec := range AllCoreTableSpecs() {
				if spec.TableName == tblName {
					resTypeOverride = spec.ResType
					break
				}
			}
			for start := 0; start < len(ids); start += dorisWriteChunkSize {
				chunk := ids[start:min(start+dorisWriteChunkSize, len(ids))]
				ph, args := buildInPlaceholders(tenantID, chunk)
				where := fmt.Sprintf("tenant_id = ? AND record_status != 'MERGED_OUT' AND res_id IN (%s)", ph)
				scanned, err := s.scanRowStubsFromTableSQL(ctx, tenantID, tblRef, resTypeOverride, where, args, "")
				if err != nil {
					return nil, err
				}
				for _, st := range scanned {
					if !st.isDeleted {
						stubsToHydrate = append(stubsToHydrate, st)
					}
				}
			}
		}
		if len(stubsToHydrate) > 0 {
			hydrated, err := s.hydrateRowStubsSQL(ctx, tenantID, stubsToHydrate, nil)
			if err != nil {
				return nil, err
			}
			for _, e := range hydrated {
				activeEntriesByKey[verKey{e.stub.resType, e.stub.resID, e.stub.resVersion}] = e
			}
		}
	}

	var histNeedIDs []string
	seenHistNeed := make(map[string]bool)
	for _, hr := range histItems {
		if hr.IsDeleted {
			continue
		}
		if _, ok := activeEntriesByKey[verKey{hr.ResType, hr.ResID, hr.ResVersion}]; !ok {
			if !seenHistNeed[hr.ResID] {
				seenHistNeed[hr.ResID] = true
				histNeedIDs = append(histNeedIDs, hr.ResID)
			}
		}
	}

	extsByKey := make(map[verKey][]dorisschema.FhirExtensionRowDoris)
	elemsByKey := make(map[verKey][]dorisschema.FhirResourceElementRowDoris)
	if len(histNeedIDs) > 0 {
		if err := s.fetchExtensionsBatchSQL(ctx, tenantID, histNeedIDs, func(r dorisschema.FhirExtensionRowDoris) {
			k := verKey{r.ResType, r.ResID, r.ResVersion}
			extsByKey[k] = append(extsByKey[k], r)
		}); err != nil {
			return nil, err
		}
		if err := s.fetchElementsBatchSQL(ctx, tenantID, histNeedIDs, func(r dorisschema.FhirResourceElementRowDoris) {
			k := verKey{r.ResType, r.ResID, r.ResVersion}
			elemsByKey[k] = append(elemsByKey[k], r)
		}); err != nil {
			return nil, err
		}
	}

	out := make([]store.ResourceRecord, 0, len(histItems))
	for _, hr := range histItems {
		rec := store.ResourceRecord{
			TenantID:    hr.TenantID,
			ResType:     hr.ResType,
			ResID:       hr.ResID,
			ResVersion:  int(hr.ResVersion),
			LastUpdated: hr.LastUpdated,
			IsDeleted:   hr.IsDeleted,
		}
		if !hr.IsDeleted {
			vk := verKey{hr.ResType, hr.ResID, hr.ResVersion}
			if ae, ok := activeEntriesByKey[vk]; ok {
				rec.ResourceProto = ae.rawProto
			} else {
				idxStub := &dorisschema.FhirResourceIndexRowDoris{
					ResType: hr.ResType,
					ResID:   hr.ResID,
				}
				protoBytes, err := DecodeResourceFromDoris(hr.ResType, nil, idxStub, nil, nil, extsByKey[vk], elemsByKey[vk])
				if err != nil {
					return nil, err
				}
				rec.ResourceProto = protoBytes
			}
		}
		out = append(out, rec)
	}
	return out, nil
}

func (s *Store) listHistoryWithParamsSQL(ctx context.Context, params store.HistoryParams) ([]store.ResourceRecord, int, error) {
	limit := params.Limit
	if limit <= 0 {
		limit = 100
	}
	if limit > store.MaxSearchCount {
		limit = store.MaxSearchCount
	}
	offset := max(params.Offset, 0)

	histTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_history")
	if err != nil {
		return nil, 0, err
	}
	conds := []string{"tenant_id = ?", "record_status != 'MERGED_OUT'"}
	args := []any{params.TenantID}
	if params.ResType != "" {
		conds = append(conds, "res_type = ?")
		args = append(args, params.ResType)
	}
	if params.ResID != "" {
		conds = append(conds, "res_id = ?")
		args = append(args, params.ResID)
	}
	if params.Since != nil && !params.Since.IsZero() {
		conds = append(conds, "last_updated >= ?")
		args = append(args, params.Since.UTC())
	}
	whereClause := strings.Join(conds, " AND ")

	countQuery := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s`, histTbl, whereClause)
	var total int
	if err := func() error {
		countRows, err := s.queryDorisSQL(ctx, countQuery, args...)
		if err != nil {
			return err
		}
		defer func() { _ = countRows.Close() }()
		if countRows.Next() {
			if err := countRows.Scan(&total); err != nil {
				return err
			}
		}
		return countRows.Err()
	}(); err != nil {
		return nil, 0, err
	}

	if offset >= total || total == 0 {
		return []store.ResourceRecord{}, total, nil
	}

	orderClause := "last_updated DESC, res_version DESC"
	if params.ResType != "" && params.ResID != "" {
		orderClause = "res_version DESC"
	}
	var sampleHist dorisschema.FhirResourceHistoryRowDoris
	listQuery := fmt.Sprintf(
		`SELECT %s FROM %s WHERE %s ORDER BY %s LIMIT %d OFFSET %d`,
		formatDorisIdentList(sampleHist.Columns()), histTbl, whereClause, orderClause, limit, offset,
	)
	rows, err := s.queryDorisSQL(ctx, listQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = rows.Close() }()

	histItems := make([]dorisschema.FhirResourceHistoryRowDoris, 0, min(limit, total-offset))
	for rows.Next() {
		var hr dorisschema.FhirResourceHistoryRowDoris
		if err := hr.ScanRow(rows); err != nil {
			return nil, 0, err
		}
		histItems = append(histItems, hr)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	out, err := s.hydrateHistoryRowsSQL(ctx, params.TenantID, histItems)
	if err != nil {
		return nil, 0, err
	}
	return out, total, nil
}
