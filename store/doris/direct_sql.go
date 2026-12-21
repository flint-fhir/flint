package doris

import (
	"context"
	"errors"
	"fmt"
	"sort"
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

func (s *Store) writeUnlockedSQL(ctx context.Context, input store.ResourceInput, beforeMutate func(tenantID, resType, resID string) error) (*store.ResourceRecord, error) {
	curStub, err := s.readCurrentRowStubSQL(ctx, input.TenantID, input.ResType, input.ResID)
	exists := true
	if errors.Is(err, store.ErrNotFound) {
		exists = false
		curStub = nil
	} else if err != nil {
		return nil, err
	}

	var (
		curVersion int32
		curDeleted bool
		prevOrigin string
		prevPubGen int64
		prevPatID  string
	)
	if exists && curStub != nil {
		curVersion = curStub.resVersion
		curDeleted = curStub.isDeleted
		prevOrigin = curStub.originSourceRecordID
		prevPubGen = curStub.publicationGeneration
		prevPatID = curStub.patientID
	}

	created := false
	if !exists {
		created = true
		if input.ExpectedVersion > 0 {
			return nil, fmt.Errorf("%w: resource does not exist (expected version %d)", store.ErrVersionConflict, input.ExpectedVersion)
		}
	} else {
		if curDeleted {
			created = true
		} else if input.CreateOnly {
			return nil, fmt.Errorf("%w: %s/%s already exists", store.ErrResourceAlreadyExists, input.ResType, input.ResID)
		}
		if input.ExpectedVersion > 0 && (curDeleted || int(curVersion) != input.ExpectedVersion) {
			return nil, fmt.Errorf("%w: expected version %d, current version %d", store.ErrVersionConflict, input.ExpectedVersion, curVersion)
		}
	}

	if beforeMutate != nil {
		if err := beforeMutate(input.TenantID, input.ResType, input.ResID); err != nil {
			return nil, err
		}
	}

	newVersion := curVersion + 1
	now := time.Now().UTC()
	newPubGen := ComputePublicationGeneration(input.PublicationGeneration, prevPubGen, now)
	canonicalAPID, _ := s.resolveCanonicalPatientIDForInputSQL(ctx, input.TenantID, input.ResType, input.ResID, input.ResourceProto, input.SearchIndexes)

	enc, err := EncodeResourceToDoris(input, int(newVersion), now, false, "ACTIVE", canonicalAPID, prevOrigin, newPubGen)
	if err != nil {
		return nil, err
	}

	if exists && curStub != nil && !curStub.isDeleted {
		if err := s.archiveCoreStubToElementsSQL(ctx, input.TenantID, *curStub, newPubGen); err != nil {
			return nil, fmt.Errorf("doris archive history elements: %w", err)
		}
	}
	if exists && prevPatID != "" && prevPatID != enc.PatientID && strings.EqualFold(input.ResType, "Patient") {
		if err := s.persistPatientAPIDTombstoneSQL(ctx, input.TenantID, prevPatID, input.ResID, prevOrigin, newVersion, now, newPubGen); err != nil {
			return nil, fmt.Errorf("doris patient apid tombstone: %w", err)
		}
	}
	if err := s.flushEncodedBatchSQL(ctx, input.TenantID, []*EncodedResource{enc}); err != nil {
		return nil, err
	}

	return &store.ResourceRecord{
		TenantID:      input.TenantID,
		ResType:       input.ResType,
		ResID:         input.ResID,
		ResVersion:    int(newVersion),
		LastUpdated:   now,
		ResourceProto: append([]byte(nil), input.ResourceProto...),
		IsDeleted:     false,
		Created:       created,
	}, nil
}

func (s *Store) prefetchStubsByTableSQL(ctx context.Context, tenantID string, inputs []store.ResourceInput) (map[string]rowStub, error) {
	byTable := make(map[string][]string)
	tableResType := make(map[string]string)
	seen := make(map[string]struct{})
	for _, in := range inputs {
		tblName, isCore := ResolveTableForResourceType(in.ResType)
		if isCore {
			tableResType[tblName] = in.ResType
		}
		k := tblName + "|" + in.ResID
		if _, ok := seen[k]; !ok {
			seen[k] = struct{}{}
			byTable[tblName] = append(byTable[tblName], in.ResID)
		}
	}

	out := make(map[string]rowStub, len(inputs))
	for tblName, ids := range byTable {
		tblRef, err := s.tenantTableRef(ctx, tenantID, tblName)
		if err != nil {
			return nil, err
		}
		rtOverride := tableResType[tblName]
		for start := 0; start < len(ids); start += dorisWriteChunkSize {
			chunk := ids[start:min(start+dorisWriteChunkSize, len(ids))]
			ph, args := buildInPlaceholders(tenantID, chunk)
			where := fmt.Sprintf("tenant_id = ? AND record_status != 'MERGED_OUT' AND res_id IN (%s)", ph)
			stubs, err := s.scanRowStubsFromTableSQL(ctx, tenantID, tblRef, rtOverride, where, args, "ORDER BY publication_generation DESC, res_version DESC")
			if err != nil {
				return nil, err
			}
			for _, st := range stubs {
				k := resKey(st.tenantID, st.resType, st.resID)
				if prev, ok := out[k]; !ok || st.publicationGeneration > prev.publicationGeneration {
					out[k] = st
				}
			}
		}
	}
	return out, nil
}

func (s *Store) writeBatchSQL(ctx context.Context, inputs []store.ResourceInput) error {
	tenantID := inputs[0].TenantID
	if s.rowLocker != nil {
		seenKeys := make(map[string]struct{}, len(inputs))
		lockKeys := make([]string, 0, len(inputs))
		for _, in := range inputs {
			lk := "res:" + resKey(in.TenantID, in.ResType, in.ResID)
			if _, ok := seenKeys[lk]; !ok {
				seenKeys[lk] = struct{}{}
				lockKeys = append(lockKeys, lk)
			}
		}
		sort.Strings(lockKeys)
		releases := make([]func(), 0, len(lockKeys))
		defer func() {
			for i := len(releases) - 1; i >= 0; i-- {
				releases[i]()
			}
		}()
		for _, lk := range lockKeys {
			rel, err := s.acquireRowLock(ctx, lk)
			if err != nil {
				return err
			}
			releases = append(releases, rel)
		}
	}

	existingStubs, err := s.prefetchStubsByTableSQL(ctx, tenantID, inputs)
	if err != nil {
		return err
	}

	pendingAPID := make(map[string]string)
	for _, in := range inputs {
		if strings.EqualFold(in.ResType, "Patient") {
			apid := ExtractCanonicalAPID(in.ResourceProto)
			if apid == "" {
				apid = in.ResID
			}
			pendingAPID[in.ResID] = apid
		}
	}

	now := time.Now().UTC()
	encoded := make([]*EncodedResource, 0, len(inputs))
	for _, in := range inputs {
		key := resKey(in.TenantID, in.ResType, in.ResID)
		prevStub, exists := existingStubs[key]
		curVersion := int32(0)
		prevOrigin := ""
		var prevPubGen int64
		prevPatID := ""
		if exists {
			curVersion = prevStub.resVersion
			prevOrigin = prevStub.originSourceRecordID
			prevPubGen = prevStub.publicationGeneration
			prevPatID = prevStub.patientID
		}
		newVer := curVersion + 1
		newPubGen := ComputePublicationGeneration(in.PublicationGeneration, prevPubGen, now)
		var canonicalAPID string
		if strings.EqualFold(in.ResType, "Patient") {
			canonicalAPID = pendingAPID[in.ResID]
		} else {
			patRefID, _ := extractPrimaryRefs(in.ResType, in.ResID, in.SearchIndexes, nil)
			if apid, ok := pendingAPID[patRefID]; ok {
				canonicalAPID = apid
			} else {
				canonicalAPID, _ = s.resolveCanonicalPatientIDForInputSQL(ctx, in.TenantID, in.ResType, in.ResID, in.ResourceProto, in.SearchIndexes)
			}
		}
		enc, err := EncodeResourceToDoris(in, int(newVer), now, false, "ACTIVE", canonicalAPID, prevOrigin, newPubGen)
		if err != nil {
			return err
		}
		if exists && !prevStub.isDeleted {
			if err := s.archiveCoreStubToElementsSQL(ctx, tenantID, prevStub, newPubGen); err != nil {
				return err
			}
		}
		if exists && prevPatID != "" && prevPatID != enc.PatientID && strings.EqualFold(in.ResType, "Patient") {
			if err := s.persistPatientAPIDTombstoneSQL(ctx, tenantID, prevPatID, in.ResID, prevOrigin, newVer, now, newPubGen); err != nil {
				return err
			}
		}
		existingStubs[key] = stubFromEncodedResource(enc)
		encoded = append(encoded, enc)
	}
	return s.flushEncodedBatchSQL(ctx, tenantID, encoded)
}

func (s *Store) deleteUnlockedSQL(ctx context.Context, tenantID, resType, resID string, expectedVersion int, beforeMutate func(tenantID, resType, resID string) error) (*store.ResourceRecord, error) {
	curStub, err := s.readCurrentRowStubSQL(ctx, tenantID, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		if expectedVersion > 0 {
			return nil, fmt.Errorf("%w: resource does not exist (expected version %d)", store.ErrVersionConflict, expectedVersion)
		}
		return nil, store.ErrNotFound
	}
	if err != nil {
		return nil, err
	}

	if expectedVersion > 0 && (curStub.isDeleted || int(curStub.resVersion) != expectedVersion) {
		return nil, fmt.Errorf("%w: expected version %d, current version %d", store.ErrVersionConflict, expectedVersion, curStub.resVersion)
	}
	if curStub.isDeleted {
		return &store.ResourceRecord{
			TenantID:    tenantID,
			ResType:     resType,
			ResID:       resID,
			ResVersion:  int(curStub.resVersion),
			LastUpdated: curStub.lastUpdated,
			IsDeleted:   true,
		}, nil
	}

	if beforeMutate != nil {
		if err := beforeMutate(tenantID, resType, resID); err != nil {
			return nil, err
		}
	}

	newVersion := curStub.resVersion + 1
	now := time.Now().UTC()
	newPubGen := ComputePublicationGeneration(0, curStub.publicationGeneration, now)
	if err := s.archiveCoreStubToElementsSQL(ctx, tenantID, *curStub, newPubGen); err != nil {
		return nil, err
	}

	tombEnc, err := EncodeResourceToDoris(
		store.ResourceInput{
			TenantID:             tenantID,
			ResType:              resType,
			ResID:                resID,
			OriginSourceRecordID: curStub.originSourceRecordID,
		},
		int(newVersion),
		now,
		true,
		"DELETED",
		curStub.patientID,
		curStub.originSourceRecordID,
		newPubGen,
	)
	if err != nil {
		return nil, err
	}
	if err := s.flushEncodedBatchSQL(ctx, tenantID, []*EncodedResource{tombEnc}); err != nil {
		return nil, fmt.Errorf("doris tombstone upsert: %w", err)
	}

	return &store.ResourceRecord{
		TenantID:    tenantID,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  int(newVersion),
		LastUpdated: now,
		IsDeleted:   true,
	}, nil
}

func isUnconditionalBundleWrite(op store.BundleOperation) bool {
	if op.OpType == store.BundleOpDelete || strings.EqualFold(op.Method, "DELETE") {
		return false
	}
	if strings.EqualFold(op.Method, "POST") && op.IfNoneExist != nil {
		return false
	}
	if strings.EqualFold(op.Method, "PUT") && op.ConditionalParams != nil && op.BuildWriteInput != nil {
		return false
	}
	return strings.TrimSpace(op.Input.TenantID) != "" && strings.TrimSpace(op.Input.ResID) != ""
}

func (s *Store) executeTransactionBundleSQL(ctx context.Context, ops []store.BundleOperation) ([]store.BundleOpResult, error) {
	type snapTarget struct {
		tenantID string
		resType  string
		resID    string
		prev     *storedEntry
	}
	snaps := make(map[string]snapTarget)
	captureSnapFromStub := func(tenantID, resType, resID string, stub *rowStub) error {
		k := resKey(tenantID, resType, resID)
		if _, seen := snaps[k]; seen {
			return nil
		}
		if stub == nil {
			snaps[k] = snapTarget{tenantID: tenantID, resType: resType, resID: resID, prev: nil}
			return nil
		}
		hydrated, err := s.hydrateRowStubsSQL(ctx, tenantID, []rowStub{*stub}, store.DefaultIndexExtractors())
		if err != nil {
			return err
		}
		if len(hydrated) == 0 {
			snaps[k] = snapTarget{tenantID: tenantID, resType: resType, resID: resID, prev: nil}
			return nil
		}
		cp := hydrated[0]
		snaps[k] = snapTarget{tenantID: tenantID, resType: resType, resID: resID, prev: &cp}
		return nil
	}
	beforeMutate := func(tenantID, resType, resID string) error {
		k := resKey(tenantID, resType, resID)
		if _, seen := snaps[k]; seen {
			return nil
		}
		stub, err := s.readCurrentRowStubSQL(ctx, tenantID, resType, resID)
		if errors.Is(err, store.ErrNotFound) {
			snaps[k] = snapTarget{tenantID: tenantID, resType: resType, resID: resID, prev: nil}
			return nil
		}
		if err != nil {
			return err
		}
		return captureSnapFromStub(tenantID, resType, resID, stub)
	}

	rollback := func() {
		for _, snap := range snaps {
			primTblName, isCore := ResolveTableForResourceType(snap.resType)
			primTbl, _ := s.tenantTableRef(ctx, snap.tenantID, primTblName)
			histTbl, _ := s.tenantTableRef(ctx, snap.tenantID, "fhir_resource_history")
			extTbl, _ := s.tenantTableRef(ctx, snap.tenantID, "fhir_extension")
			elemTbl, _ := s.tenantTableRef(ctx, snap.tenantID, "fhir_resource_element")
			patIDTbl, _ := s.tenantTableRef(ctx, snap.tenantID, "fhir_patient_identifier")
			obsCompTbl, _ := s.tenantTableRef(ctx, snap.tenantID, "fhir_observation_component")

			if snap.prev == nil {
				if isCore {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), snap.tenantID, snap.resID)
				} else {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), snap.tenantID, snap.resType, snap.resID)
				}
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl), snap.tenantID, snap.resType, snap.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl), snap.tenantID, snap.resType, snap.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl), snap.tenantID, snap.resType, snap.resID)
				if strings.EqualFold(snap.resType, "Patient") {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, patIDTbl), snap.tenantID, snap.resID)
				} else if strings.EqualFold(snap.resType, "Observation") {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, obsCompTbl), snap.tenantID, snap.resID)
				}
				continue
			}
			prev := *snap.prev
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version > ?`, histTbl), snap.tenantID, snap.resType, snap.resID, prev.stub.resVersion)
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version > ?`, extTbl), snap.tenantID, snap.resType, snap.resID, prev.stub.resVersion)
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version > ?`, elemTbl), snap.tenantID, snap.resType, snap.resID, prev.stub.resVersion)
			if isCore {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), snap.tenantID, snap.resID)
			} else {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), snap.tenantID, snap.resType, snap.resID)
			}
			if prev.encoded != nil {
				prev.encoded.HistoryRow = dorisschema.FhirResourceHistoryRowDoris{
					PatientID:             prev.stub.patientID,
					ResID:                 prev.stub.resID,
					TenantID:              prev.stub.tenantID,
					ResType:               prev.stub.resType,
					ResVersion:            prev.stub.resVersion,
					FhirPatientRefID:      prev.stub.fhirPatientRefID,
					IsDeleted:             prev.stub.isDeleted,
					RecordStatus:          prev.stub.recordStatus,
					LastUpdated:           prev.stub.lastUpdated,
					OriginSourceRecordID:  prev.stub.originSourceRecordID,
					PublicationGeneration: prev.stub.publicationGeneration,
				}
				_ = s.flushEncodedBatchSQL(ctx, snap.tenantID, []*EncodedResource{prev.encoded})
			}
		}
	}

	results := make([]store.BundleOpResult, 0, len(ops))
	for i := 0; i < len(ops); {
		if isUnconditionalBundleWrite(ops[i]) {
			tenantID := ops[i].Input.TenantID
			runSeen := make(map[string]struct{})
			j := i
			for j < len(ops) && isUnconditionalBundleWrite(ops[j]) && ops[j].Input.TenantID == tenantID {
				k := resKey(ops[j].Input.TenantID, ops[j].Input.ResType, ops[j].Input.ResID)
				if _, seen := runSeen[k]; seen {
					break
				}
				runSeen[k] = struct{}{}
				j++
			}

			runInputs := make([]store.ResourceInput, 0, j-i)
			pendingAPID := make(map[string]string)
			for idx := i; idx < j; idx++ {
				runInputs = append(runInputs, ops[idx].Input)
				if strings.EqualFold(ops[idx].Input.ResType, "Patient") {
					apid := ExtractCanonicalAPID(ops[idx].Input.ResourceProto)
					if apid == "" {
						apid = ops[idx].Input.ResID
					}
					pendingAPID[ops[idx].Input.ResID] = apid
				}
			}

			prefetched, err := s.prefetchStubsByTableSQL(ctx, tenantID, runInputs)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] prefetch %s/%s: %w", i, ops[i].Input.ResType, ops[i].Input.ResID, err)
			}

			now := time.Now().UTC()
			batchEncoded := make([]*EncodedResource, 0, j-i)
			runResults := make([]store.BundleOpResult, 0, j-i)
			for idx := i; idx < j; idx++ {
				op := ops[idx]
				in := op.Input
				k := resKey(in.TenantID, in.ResType, in.ResID)
				prevStub, exists := prefetched[k]

				var (
					created    bool
					curVersion int32
					curDeleted bool
					prevOrigin string
					prevPubGen int64
					prevPatID  string
				)
				if !exists {
					created = true
					if in.ExpectedVersion > 0 {
						rollback()
						return nil, fmt.Errorf("entry[%d] resource %s/%s: %w: resource does not exist (expected version %d)", idx, in.ResType, in.ResID, store.ErrVersionConflict, in.ExpectedVersion)
					}
				} else {
					curVersion = prevStub.resVersion
					curDeleted = prevStub.isDeleted
					prevOrigin = prevStub.originSourceRecordID
					prevPubGen = prevStub.publicationGeneration
					prevPatID = prevStub.patientID
					if curDeleted {
						created = true
					} else if in.CreateOnly {
						rollback()
						return nil, fmt.Errorf("entry[%d] resource %s/%s: %w: %s/%s already exists", idx, in.ResType, in.ResID, store.ErrResourceAlreadyExists, in.ResType, in.ResID)
					}
					if in.ExpectedVersion > 0 && (curDeleted || int(curVersion) != in.ExpectedVersion) {
						rollback()
						return nil, fmt.Errorf("entry[%d] resource %s/%s: %w: expected version %d, current version %d", idx, in.ResType, in.ResID, store.ErrVersionConflict, in.ExpectedVersion, curVersion)
					}
				}

				newVersion := curVersion + 1
				newPubGen := ComputePublicationGeneration(in.PublicationGeneration, prevPubGen, now)
				var canonicalAPID string
				if strings.EqualFold(in.ResType, "Patient") {
					canonicalAPID = pendingAPID[in.ResID]
				} else {
					patRefID, _ := extractPrimaryRefs(in.ResType, in.ResID, in.SearchIndexes, nil)
					if apid, ok := pendingAPID[patRefID]; ok {
						canonicalAPID = apid
					} else {
						canonicalAPID, _ = s.resolveCanonicalPatientIDForInputSQL(ctx, in.TenantID, in.ResType, in.ResID, in.ResourceProto, in.SearchIndexes)
					}
				}
				enc, err := EncodeResourceToDoris(in, int(newVersion), now, false, "ACTIVE", canonicalAPID, prevOrigin, newPubGen)
				if err != nil {
					rollback()
					return nil, fmt.Errorf("entry[%d] encode %s/%s: %w", idx, in.ResType, in.ResID, err)
				}
				if exists && !curDeleted {
					if err := captureSnapFromStub(in.TenantID, in.ResType, in.ResID, &prevStub); err != nil {
						rollback()
						return nil, err
					}
					if err := s.archiveCoreStubToElementsSQL(ctx, tenantID, prevStub, newPubGen); err != nil {
						rollback()
						return nil, err
					}
				} else {
					_ = captureSnapFromStub(in.TenantID, in.ResType, in.ResID, nil)
				}
				if exists && prevPatID != "" && prevPatID != enc.PatientID && strings.EqualFold(in.ResType, "Patient") {
					if err := s.persistPatientAPIDTombstoneSQL(ctx, tenantID, prevPatID, in.ResID, prevOrigin, newVersion, now, newPubGen); err != nil {
						rollback()
						return nil, err
					}
				}
				batchEncoded = append(batchEncoded, enc)

				rec := store.ResourceRecord{
					TenantID:      in.TenantID,
					ResType:       in.ResType,
					ResID:         in.ResID,
					ResVersion:    int(newVersion),
					LastUpdated:   now,
					ResourceProto: append([]byte(nil), in.ResourceProto...),
					IsDeleted:     false,
					Created:       created,
				}
				status := "200 OK"
				if strings.EqualFold(op.Method, "POST") || rec.Created {
					status = "201 Created"
				}
				runResults = append(runResults, store.BundleOpResult{
					Status:        status,
					ResType:       rec.ResType,
					ResID:         rec.ResID,
					ResVersion:    rec.ResVersion,
					LastUpdated:   rec.LastUpdated,
					ResourceProto: rec.ResourceProto,
					Record:        &rec,
					Created:       rec.Created,
				})
			}

			if err := s.flushEncodedBatchSQL(ctx, tenantID, batchEncoded); err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] resource %s/%s: %w", i, ops[i].Input.ResType, ops[i].Input.ResID, err)
			}

			results = append(results, runResults...)
			i = j
			continue
		}

		idx := i
		op := ops[idx]
		i++
		if op.OpType == store.BundleOpDelete || strings.EqualFold(op.Method, "DELETE") {
			targetID := op.Input.ResID
			if op.ConditionalParams != nil {
				condParams := *op.ConditionalParams
				condParams.Count = 2
				condParams.Offset = 0
				sr, err := s.searchSQL(ctx, condParams)
				if err != nil {
					rollback()
					return nil, fmt.Errorf("entry[%d] conditional delete search %s: %w", idx, op.Input.ResType, err)
				}
				if sr.Total > 1 {
					rollback()
					return nil, fmt.Errorf("entry[%d] conditional delete %s: %w: matched %d existing resources", idx, op.Input.ResType, store.ErrPreconditionFailed, sr.Total)
				}
				if sr.Total == 0 || len(sr.Matches) == 0 {
					if op.Input.ExpectedVersion > 0 {
						rollback()
						return nil, fmt.Errorf("entry[%d] conditional delete %s: %w: resource does not exist (expected version %d)", idx, op.Input.ResType, store.ErrVersionConflict, op.Input.ExpectedVersion)
					}
					results = append(results, store.BundleOpResult{
						Status:  "204 No Content",
						ResType: op.Input.ResType,
					})
					continue
				}
				targetID = sr.Matches[0].ResID
				if op.VerifyDeleteMatch != nil {
					if err := op.VerifyDeleteMatch(targetID); err != nil {
						rollback()
						return nil, fmt.Errorf("entry[%d] conditional delete %s/%s: %w", idx, op.Input.ResType, targetID, err)
					}
				}
			}
			rec, err := s.deleteUnlockedSQL(ctx, op.Input.TenantID, op.Input.ResType, targetID, op.Input.ExpectedVersion, beforeMutate)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				rollback()
				return nil, fmt.Errorf("entry[%d] delete %s/%s: %w", idx, op.Input.ResType, targetID, err)
			}
			ver := 0
			var lastUpd time.Time
			if rec != nil {
				ver = rec.ResVersion
				lastUpd = rec.LastUpdated
			}
			results = append(results, store.BundleOpResult{
				Status:      "204 No Content",
				ResType:     op.Input.ResType,
				ResID:       targetID,
				ResVersion:  ver,
				LastUpdated: lastUpd,
				Record:      rec,
			})
			continue
		}

		if strings.EqualFold(op.Method, "POST") && op.IfNoneExist != nil {
			sr, err := s.searchSQL(ctx, *op.IfNoneExist)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional create %s: %w", idx, op.Input.ResType, err)
			}
			if sr.Total > 1 {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional create %s: %w: If-None-Exist matched %d existing %s resources", idx, op.Input.ResType, store.ErrPreconditionFailed, sr.Total, op.Input.ResType)
			}
			var (
				rec     *store.ResourceRecord
				created bool
			)
			if sr.Total == 1 && len(sr.Matches) == 1 {
				rec, err = s.readResourceWithMetaSQL(ctx, op.Input.TenantID, op.Input.ResType, sr.Matches[0].ResID)
			} else {
				rec, err = s.writeUnlockedSQL(ctx, op.Input, beforeMutate)
				created = true
			}
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional create %s: %w", idx, op.Input.ResType, err)
			}
			status := "200 OK"
			if created {
				status = "201 Created"
			}
			results = append(results, store.BundleOpResult{
				Status:        status,
				ResType:       rec.ResType,
				ResID:         rec.ResID,
				ResVersion:    rec.ResVersion,
				LastUpdated:   rec.LastUpdated,
				ResourceProto: rec.ResourceProto,
				Record:        rec,
				Created:       created,
			})
			continue
		}

		writeInput := op.Input
		if strings.EqualFold(op.Method, "PUT") && op.ConditionalParams != nil && op.BuildWriteInput != nil {
			condParams := *op.ConditionalParams
			condParams.Count = 2
			condParams.Offset = 0
			sr, err := s.searchSQL(ctx, condParams)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional update %s: %w", idx, op.Input.ResType, err)
			}
			if sr.Total > 1 {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional update %s: %w: conditional update matched %d existing %s resources", idx, op.Input.ResType, store.ErrPreconditionFailed, sr.Total, op.Input.ResType)
			}
			matchedID := ""
			isExisting := false
			if sr.Total == 1 && len(sr.Matches) == 1 {
				matchedID = sr.Matches[0].ResID
				isExisting = true
			}
			built, err := op.BuildWriteInput(matchedID, isExisting)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional update %s: %w", idx, op.Input.ResType, err)
			}
			rec, err := s.writeUnlockedSQL(ctx, built, beforeMutate)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional update %s: %w", idx, op.Input.ResType, err)
			}
			status := "200 OK"
			if rec.Created {
				status = "201 Created"
			}
			results = append(results, store.BundleOpResult{
				Status:        status,
				ResType:       rec.ResType,
				ResID:         rec.ResID,
				ResVersion:    rec.ResVersion,
				LastUpdated:   rec.LastUpdated,
				ResourceProto: rec.ResourceProto,
				Record:        rec,
				Created:       rec.Created,
			})
			continue
		}

		if strings.TrimSpace(writeInput.TenantID) == "" {
			rollback()
			return nil, fmt.Errorf("entry[%d] resource %s/%s: %w", idx, writeInput.ResType, writeInput.ResID, store.ErrNoTenant)
		}
		rec, err := s.writeUnlockedSQL(ctx, writeInput, beforeMutate)
		if err != nil {
			rollback()
			return nil, fmt.Errorf("entry[%d] resource %s/%s: %w", idx, writeInput.ResType, writeInput.ResID, err)
		}
		status := "200 OK"
		if strings.EqualFold(op.Method, "POST") || rec.Created {
			status = "201 Created"
		}
		results = append(results, store.BundleOpResult{
			Status:        status,
			ResType:       rec.ResType,
			ResID:         rec.ResID,
			ResVersion:    rec.ResVersion,
			LastUpdated:   rec.LastUpdated,
			ResourceProto: rec.ResourceProto,
			Record:        rec,
			Created:       rec.Created,
		})
	}
	return results, nil
}
