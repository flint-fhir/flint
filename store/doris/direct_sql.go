package doris

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

const (
	dorisNSOAuthAuthCode = "_oauth_auth_code"
	dorisNSOAuthRefresh  = "_oauth_refresh_token"
	dorisNSOAuthRevoked  = "_oauth_revoked_token"
	dorisNSReplayNonce   = "_replay_nonce"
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
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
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
	countRows, err := s.queryDorisSQL(ctx, countQuery, args...)
	if err != nil {
		return nil, 0, err
	}
	var total int
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return nil, 0, err
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return nil, 0, err
	}
	_ = countRows.Close()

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
	defer rows.Close()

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
	if errors.Is(err, sql.ErrNoRows) {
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
		canonicalAPID := ""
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
	if errors.Is(err, sql.ErrNoRows) {
		if expectedVersion > 0 {
			return nil, fmt.Errorf("%w: resource does not exist (expected version %d)", store.ErrVersionConflict, expectedVersion)
		}
		return nil, sql.ErrNoRows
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
		if errors.Is(err, sql.ErrNoRows) {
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
				canonicalAPID := ""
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
			if err != nil && !errors.Is(err, sql.ErrNoRows) {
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
	conds := []string{"tenant_id = ?", "is_deleted = FALSE", "record_status != 'MERGED_OUT'"}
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

func extractPatientTargetID(rawRef string, allowUnqualified bool) (string, bool) {
	trimmed := strings.TrimSpace(rawRef)
	if trimmed == "" || strings.Contains(trimmed, ",") {
		return "", false
	}
	if slash := strings.LastIndexByte(trimmed, '/'); slash != -1 {
		prefix := strings.TrimSpace(trimmed[:slash])
		if !strings.EqualFold(prefix, "Patient") {
			return "", false
		}
		trimmed = strings.TrimSpace(trimmed[slash+1:])
	} else if !allowUnqualified {
		return "", false
	}
	if trimmed == "" {
		return "", false
	}
	return trimmed, true
}

func (s *Store) resolvePatientBucketIDsSQL(ctx context.Context, tenantID, rawRef string, allowUnqualified bool) []string {
	targetID, ok := extractPatientTargetID(rawRef, allowUnqualified)
	if !ok {
		return nil
	}
	ids := []string{targetID}
	patTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_patient")
	if err != nil {
		return ids
	}
	q := fmt.Sprintf(
		`SELECT patient_id, res_id FROM %s WHERE tenant_id = ? AND (res_id = ? OR patient_id = ?) AND record_status != 'MERGED_OUT' ORDER BY publication_generation DESC, res_version DESC LIMIT 1`,
		patTbl,
	)
	rows, err := s.queryDorisSQL(ctx, q, tenantID, targetID, targetID)
	if err != nil {
		return ids
	}
	defer rows.Close()
	if rows.Next() {
		var apid, resID string
		if err := rows.Scan(&apid, &resID); err == nil {
			ids = appendUniqueString(ids, strings.TrimSpace(apid), strings.TrimSpace(resID))
		}
	}
	return ids
}

func firstSinglePatientRefParam(params store.SearchParams) (string, bool) {
	merged := mergeSearchFilterValues(params.ReferenceFilters, params.References)
	if vals := merged["patient"]; len(vals) == 1 {
		if _, ok := extractPatientTargetID(vals[0], true); ok {
			return vals[0], true
		}
	}
	if vals := merged["subject"]; len(vals) == 1 {
		if _, ok := extractPatientTargetID(vals[0], false); ok {
			return vals[0], false
		}
	}
	return "", false
}

func collectDateOps(params store.SearchParams, spName string) []store.DateOp {
	var ops []store.DateOp
	if op, ok := params.Dates[spName]; ok {
		ops = append(ops, op)
	}
	ops = append(ops, params.DateFilters[spName]...)
	return ops
}

func collectQuantityOps(params store.SearchParams, spName string) []store.QuantityOp {
	var ops []store.QuantityOp
	if op, ok := params.Quantities[spName]; ok {
		ops = append(ops, op)
	}
	ops = append(ops, params.QuantityFilters[spName]...)
	return ops
}

func appendDorisTypedSearchPreFilters(conds []string, args []any, tgt searchTableTarget, params store.SearchParams) ([]string, []any) {
	if !tgt.isCore {
		return conds, args
	}
	switch tgt.resType {
	case "Patient":
		for _, op := range collectDateOps(params, "birthdate") {
			low := op.Value.UTC()
			high := op.High.UTC()
			if high.IsZero() || high.Before(low) {
				high = low
			}
			switch op.Prefix {
			case "ge", "gt", "sa":
				conds = append(conds, "birth_date >= ?")
				args = append(args, low.AddDate(0, 0, -1).Format("2006-01-02"))
			case "le", "lt", "eb":
				conds = append(conds, "(birth_date IS NULL OR birth_date <= ?)")
				args = append(args, high.AddDate(0, 0, 1).Format("2006-01-02"))
			case "", "eq":
				conds = append(conds, "(birth_date >= ? AND birth_date <= ?)")
				args = append(args, low.AddDate(0, 0, -1).Format("2006-01-02"), high.AddDate(0, 0, 1).Format("2006-01-02"))
			}
		}
	case "Observation":
		for _, op := range collectDateOps(params, "date") {
			low := op.Value.UTC()
			high := op.High.UTC()
			if high.IsZero() && low.Hour() == 0 && low.Minute() == 0 && low.Second() == 0 && low.Nanosecond() == 0 {
				high = low.Add(24 * time.Hour)
			} else if high.IsZero() || high.Before(low) {
				high = low
			}
			lowBound := low.Add(-time.Second)
			highBound := high.Add(time.Second)
			switch op.Prefix {
			case "lt", "eb":
				conds = append(conds, "(effective_start IS NULL OR COALESCE(effective_end, effective_start) < ?)")
				args = append(args, low.Add(time.Second))
			case "le":
				conds = append(conds, "(effective_start IS NULL OR effective_start <= ?)")
				args = append(args, highBound)
			case "ge", "gt", "sa":
				conds = append(conds, "(effective_start IS NULL OR COALESCE(effective_end, effective_start) >= ?)")
				args = append(args, lowBound)
			case "", "eq":
				conds = append(conds, "(effective_start IS NULL OR (effective_start >= ? AND COALESCE(effective_end, effective_start) <= ?))")
				args = append(args, lowBound, highBound)
			}
		}
		for _, op := range collectQuantityOps(params, "value-quantity") {
			// Skip numeric pruning when units are specified so cross-unit UCUM conversion stays lossless.
			if op.System != "" || op.Code != "" {
				continue
			}
			eps := math.Abs(op.Value)*1e-6 + 1e-6
			switch op.Prefix {
			case "ge", "gt", "sa":
				conds = append(conds, "(value_quantity IS NULL OR value_quantity >= ?)")
				args = append(args, op.Value-eps)
			case "le", "lt", "eb":
				conds = append(conds, "(value_quantity IS NULL OR value_quantity <= ?)")
				args = append(args, op.Value+eps)
			case "", "eq":
				margin := math.Abs(op.Value)*0.05 + 1e-3
				conds = append(conds, "(value_quantity IS NULL OR (value_quantity >= ? AND value_quantity <= ?))")
				args = append(args, op.Value-margin, op.Value+margin)
			}
		}
	}
	return conds, args
}

func (s *Store) buildDirectSearchWhereForTargetSQL(ctx context.Context, tgt searchTableTarget, params store.SearchParams) (string, []any) {
	baseSQL, args := buildDirectSearchWhereSQL(tgt.isCore, tgt.resTypes, params)
	conds := []string{baseSQL}

	// Push HASH(patient_id) bucket pruning when scoped to a single Patient or Patient compartment.
	canPrunePatientBucket := false
	rawPatRef := ""
	allowUnqualified := false
	if params.CompartmentType == "Patient" && params.CompartmentID != "" {
		if tgt.isCore && IsPatientScopedCore(tgt.resType) && tgt.resType != "Patient" {
			canPrunePatientBucket = true
			rawPatRef = params.CompartmentID
			allowUnqualified = true
		} else if tgt.tableName == "fhir_resource_index" && len(tgt.resTypes) > 0 && !slices.Contains(tgt.resTypes, "Provenance") {
			canPrunePatientBucket = true
			rawPatRef = params.CompartmentID
			allowUnqualified = true
		}
	} else if (tgt.isCore && IsPatientScopedCore(tgt.resType) && tgt.resType != "Patient") || tgt.tableName == "fhir_resource_index" {
		if ref, unqual := firstSinglePatientRefParam(params); ref != "" {
			canPrunePatientBucket = true
			rawPatRef = ref
			allowUnqualified = unqual
		}
	}
	if canPrunePatientBucket {
		bucketIDs := s.resolvePatientBucketIDsSQL(ctx, params.TenantID, rawPatRef, allowUnqualified)
		if len(bucketIDs) == 1 {
			conds = append(conds, "patient_id = ?")
			args = append(args, bucketIDs[0])
		} else if len(bucketIDs) > 1 {
			ph := make([]string, len(bucketIDs))
			for i, bid := range bucketIDs {
				ph[i] = "?"
				args = append(args, bid)
			}
			conds = append(conds, "patient_id IN ("+strings.Join(ph, ", ")+")")
		}
	}

	conds, args = appendDorisTypedSearchPreFilters(conds, args, tgt, params)
	return strings.Join(conds, " AND "), args
}

func buildDirectSearchOrderBySQL(sorts []store.SortSpec) (string, bool) {
	if len(sorts) == 0 {
		return "last_updated DESC, res_id ASC", true
	}
	parts := make([]string, 0, len(sorts)+2)
	hasLastUpdated := false
	hasResID := false
	for _, s := range sorts {
		dir := "ASC"
		if s.Desc {
			dir = "DESC"
		}
		switch s.Param {
		case "_lastUpdated":
			parts = append(parts, "last_updated "+dir)
			hasLastUpdated = true
		case "_id":
			parts = append(parts, "res_id "+dir)
			hasResID = true
		default:
			return "", false
		}
	}
	if !hasLastUpdated {
		parts = append(parts, "last_updated DESC")
	}
	if !hasResID {
		parts = append(parts, "res_id ASC")
	}
	return strings.Join(parts, ", "), true
}

func canPushFullSearchAndPaginationSQL(targets []searchTableTarget, params store.SearchParams) (string, bool) {
	if len(targets) != 1 {
		return "", false
	}
	if params.CompartmentType != "" || params.CompartmentID != "" {
		return "", false
	}
	if len(params.Dates) > 0 || len(params.DateFilters) > 0 ||
		len(params.Quantities) > 0 || len(params.QuantityFilters) > 0 ||
		len(params.Missing) > 0 || len(params.Chained) > 0 || len(params.Has) > 0 ||
		len(params.List) > 0 || len(params.Content) > 0 || len(params.Text) > 0 || len(params.Filters) > 0 ||
		len(params.CompositeTokenQuantities) > 0 || len(params.CompositeTokenTokens) > 0 ||
		len(params.CompositeTokenDates) > 0 || len(params.CompositeTokenStrings) > 0 {
		return "", false
	}

	strMerged := mergeSearchFilterValues(params.StringFilters, params.Strings)
	for spKey, vals := range strMerged {
		if !strings.HasSuffix(spKey, ":exact") {
			return "", false
		}
		baseName := strings.TrimSuffix(spKey, ":exact")
		if strings.Contains(baseName, ":") {
			return "", false
		}
		for _, rawStr := range vals {
			hasItem := false
			for _, item := range store.SplitSearchORValues(rawStr) {
				if strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(item))) != "" {
					hasItem = true
					break
				}
			}
			if !hasItem {
				return "", false
			}
		}
	}

	tokMerged := mergeSearchFilterValues(params.TokenFilters, params.Tokens)
	for spKey, vals := range tokMerged {
		if strings.HasSuffix(spKey, ":of-type") {
			if strings.Contains(strings.TrimSuffix(spKey, ":of-type"), ":") {
				return "", false
			}
			for _, rawVal := range vals {
				hasItem := false
				for item := range strings.SplitSeq(rawVal, ",") {
					item = strings.TrimSpace(item)
					if item == "" {
						continue
					}
					parts := strings.SplitN(item, "|", 3)
					if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
						return "", false
					}
					hasItem = true
				}
				if !hasItem {
					return "", false
				}
			}
			continue
		}
		if strings.Contains(spKey, ":") {
			return "", false
		}
		for _, rawVal := range vals {
			hasItem := false
			for item := range strings.SplitSeq(rawVal, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				// Bare tokens in Go use case-insensitive EqualFold; only push exact pipe-qualified
				// tokens or lowercase/enum items directly to SQL pagination.
				if _, code, hasPipe := strings.Cut(item, "|"); hasPipe {
					if code == "" {
						return "", false
					}
				} else if item != strings.ToLower(item) && !store.IsEnumTokenParam(spKey) {
					return "", false
				}
				if _, ok := dorisTokenCandidatesForItem(spKey, item); !ok {
					return "", false
				}
				hasItem = true
			}
			if !hasItem {
				return "", false
			}
		}
	}

	refMerged := mergeSearchFilterValues(params.ReferenceFilters, params.References)
	for spName, vals := range refMerged {
		if strings.ContainsAny(spName, ":.") {
			return "", false
		}
		for _, rawRef := range vals {
			hasItem := false
			for item := range strings.SplitSeq(rawRef, ",") {
				if strings.TrimSpace(item) != "" {
					hasItem = true
					break
				}
			}
			if !hasItem {
				return "", false
			}
		}
	}

	uriMerged := mergeSearchFilterValues(params.URIFilters, params.URIs)
	for spName, vals := range uriMerged {
		if strings.Contains(spName, ":") {
			return "", false
		}
		for _, rawURI := range vals {
			hasItem := false
			for item := range strings.SplitSeq(rawURI, ",") {
				if strings.TrimSpace(item) != "" {
					hasItem = true
					break
				}
			}
			if !hasItem {
				return "", false
			}
		}
	}

	return buildDirectSearchOrderBySQL(params.Sort)
}

func (s *Store) countSearchMatchesSQL(ctx context.Context, tableRef, whereSQL string, args []any) (int, error) {
	q := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s`, tableRef, whereSQL)
	rows, err := s.queryDorisSQL(ctx, q, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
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

	// Query all 23 non-Patient colocated core tables + fhir_resource_index in parallel with
	// HASH(patient_id) bucket pruning (patient_id = ? or patient_id IN (?, ?)).
	compWhere := "tenant_id = ? AND is_deleted = FALSE AND record_status != 'MERGED_OUT' AND patient_id = ?"
	compArgs := []any{params.TenantID, bucketPatID}
	if fhirPatID != "" && fhirPatID != bucketPatID {
		compWhere = "tenant_id = ? AND is_deleted = FALSE AND record_status != 'MERGED_OUT' AND patient_id IN (?, ?)"
		compArgs = []any{params.TenantID, bucketPatID, fhirPatID}
	}

	idxTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_index")
	if err != nil {
		return nil, err
	}
	type compScanTarget struct {
		tableName string
		resType   string
	}
	scanTargets := make([]compScanTarget, 0, 24)
	for _, spec := range AllCoreTableSpecs() {
		if !spec.PatientScoped || spec.ResType == "Patient" {
			continue
		}
		scanTargets = append(scanTargets, compScanTarget{tableName: spec.TableName, resType: spec.ResType})
	}
	scanTargets = append(scanTargets, compScanTarget{tableName: "fhir_resource_index", resType: ""})

	var (
		compStubs []rowStub
		stubsMu   sync.Mutex
	)
	g, gCtx := errgroup.WithContext(ctx)
	g.SetLimit(8)
	for _, st := range scanTargets {
		target := st
		g.Go(func() error {
			tblRef, tErr := s.tenantTableRef(gCtx, params.TenantID, target.tableName)
			if tErr != nil {
				return tErr
			}
			stubs, sErr := s.scanRowStubsFromTableSQL(gCtx, params.TenantID, tblRef, target.resType, compWhere, compArgs, "")
			if sErr != nil {
				return sErr
			}
			if len(stubs) > 0 {
				stubsMu.Lock()
				compStubs = append(compStubs, stubs...)
				stubsMu.Unlock()
			}
			return nil
		})
	}
	if err := g.Wait(); err != nil {
		return nil, err
	}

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
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if stub.isDeleted || stub.recordStatus == "MERGED_OUT" {
		return false, nil
	}
	if stub.patientID == patientID {
		return true, nil
	}
	// Resolve Patient's canonical APID in case caller passed Patient.id while child stores canonical patient_id.
	patStub, pErr := s.readCurrentRowStubSQL(ctx, tenantID, "Patient", patientID)
	if pErr == nil && patStub != nil && !patStub.isDeleted && patStub.recordStatus != "MERGED_OUT" && patStub.patientID != "" {
		if stub.patientID == patStub.patientID {
			return true, nil
		}
	}
	// Scope fhir_patient_ref_id fallback so rows explicitly bucketed under a different
	// canonical patient_id (e.g. post-unmerge) do not leak back to the old Patient.id.
	if stub.fhirPatientRefID == patientID && (stub.patientID == "" || stub.patientID == patientID) {
		return true, nil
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

func (s *Store) streamAnalyticalExportSQL(ctx context.Context, params store.ExportParams, emit func(store.SearchResult) error) error {
	targets := resolveSearchTableTargets("", params.ResourceTypes)
	var patIDs []string
	for _, pid := range params.PatientIDs {
		cleaned := strings.TrimSpace(pid)
		if slash := strings.LastIndexByte(cleaned, '/'); slash != -1 {
			cleaned = cleaned[slash+1:]
		}
		if cleaned != "" {
			patIDs = append(patIDs, cleaned)
		}
	}
	if params.PatientID != "" {
		patIDs = append(patIDs, params.PatientID)
	}

	bucketPatIDs := s.resolveExportBucketPatientIDsSQL(ctx, params.TenantID, patIDs)

	var allStubs []rowStub
	for _, tgt := range targets {
		if len(patIDs) > 0 && tgt.isCore && !IsPatientScopedCore(tgt.resType) {
			// Directory tables do not have patient_id/fhir_patient_ref_id and never match patient filters.
			continue
		}
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, tgt.tableName)
		if err != nil {
			return err
		}
		conds := []string{"tenant_id = ?", "is_deleted = FALSE", "record_status != 'MERGED_OUT'"}
		args := []any{params.TenantID}
		if !tgt.isCore && len(tgt.resTypes) > 0 {
			ph := make([]string, len(tgt.resTypes))
			for i, rt := range tgt.resTypes {
				ph[i] = "?"
				args = append(args, rt)
			}
			conds = append(conds, "res_type IN ("+strings.Join(ph, ", ")+")")
		}
		if len(patIDs) > 0 {
			bPH := make([]string, len(bucketPatIDs))
			bArgs := make([]any, len(bucketPatIDs))
			for i, pid := range bucketPatIDs {
				bPH[i] = "?"
				bArgs[i] = pid
			}
			fPH := make([]string, len(patIDs))
			fArgs := make([]any, len(patIDs))
			for i, pid := range patIDs {
				fPH[i] = "?"
				fArgs[i] = pid
			}
			// Match canonical patient_id or legacy fhir_patient_ref_id when not explicitly bucketed elsewhere.
			conds = append(conds, fmt.Sprintf(
				"(patient_id IN (%s) OR (fhir_patient_ref_id IN (%s) AND (patient_id = '' OR patient_id = fhir_patient_ref_id)))",
				strings.Join(bPH, ", "), strings.Join(fPH, ", "),
			))
			args = append(args, bArgs...)
			args = append(args, fArgs...)
		}
		if params.Since != nil {
			conds = append(conds, "last_updated >= ?")
			args = append(args, params.Since.UTC())
		}
		if params.Until != nil {
			conds = append(conds, "last_updated <= ?")
			args = append(args, params.Until.UTC())
		}
		stubs, err := s.scanRowStubsFromTableSQL(
			ctx, params.TenantID, tblRef, tgt.resType,
			strings.Join(conds, " AND "), args, "ORDER BY res_id ASC",
		)
		if err != nil {
			return err
		}
		allStubs = append(allStubs, stubs...)
	}

	sort.Slice(allStubs, func(i, j int) bool {
		if allStubs[i].resType != allStubs[j].resType {
			return allStubs[i].resType < allStubs[j].resType
		}
		return allStubs[i].resID < allStubs[j].resID
	})

	for start := 0; start < len(allStubs); start += dorisWriteChunkSize {
		chunk := allStubs[start:min(start+dorisWriteChunkSize, len(allStubs))]
		entries, err := s.hydrateRowStubsSQL(ctx, params.TenantID, chunk, nil)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := emit(store.SearchResult{
				ResType:       e.stub.resType,
				ResID:         e.stub.resID,
				ResVersion:    int(e.stub.resVersion),
				LastUpdated:   e.stub.lastUpdated,
				ResourceProto: e.rawProto,
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *Store) resolveExportBucketPatientIDsSQL(ctx context.Context, tenantID string, patIDs []string) []string {
	seen := make(map[string]bool, len(patIDs)*2)
	out := make([]string, 0, len(patIDs)*2)
	for _, pid := range patIDs {
		if pid != "" && !seen[pid] {
			seen[pid] = true
			out = append(out, pid)
		}
	}
	if len(out) == 0 {
		return out
	}
	patTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_patient")
	if err != nil {
		return out
	}
	for start := 0; start < len(patIDs); start += dorisWriteChunkSize {
		chunk := patIDs[start:min(start+dorisWriteChunkSize, len(patIDs))]
		ph, args := buildInPlaceholders(tenantID, chunk)
		q := fmt.Sprintf(
			`SELECT patient_id FROM %s WHERE tenant_id = ? AND is_deleted = FALSE AND record_status != 'MERGED_OUT' AND res_id IN (%s)`,
			patTbl, ph,
		)
		rows, err := s.queryDorisSQL(ctx, q, args...)
		if err != nil {
			continue
		}
		for rows.Next() {
			var apid string
			if err := rows.Scan(&apid); err == nil {
				apid = strings.TrimSpace(apid)
				if apid != "" && !seen[apid] {
					seen[apid] = true
					out = append(out, apid)
				}
			}
		}
		_ = rows.Close()
	}
	return out
}

func (s *Store) evaluateObservationStatsSQL(ctx context.Context, params store.ObservationStatsParams) (*store.ObservationStatsResult, error) {
	obsTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_observation")
	if err != nil {
		return nil, err
	}
	conds := []string{"tenant_id = ?", "is_deleted = FALSE", "value_quantity IS NOT NULL"}
	args := []any{params.TenantID}
	if params.PatientID != "" {
		conds = append(conds, "patient_id = ?")
		args = append(args, params.PatientID)
	}
	if params.Code != "" {
		conds = append(conds, "code = ?")
		args = append(args, params.Code)
	}
	if params.System != "" {
		conds = append(conds, "code_system = ?")
		args = append(args, params.System)
	}
	if params.Start != nil {
		conds = append(conds, "(effective_start IS NULL OR effective_start >= ?)")
		args = append(args, params.Start.UTC())
	}
	if params.End != nil {
		conds = append(conds, "(effective_end IS NULL OR effective_end <= ?)")
		args = append(args, params.End.UTC())
	}

	statsSQL := fmt.Sprintf(
		`SELECT COALESCE(code_system, ''), COALESCE(code, ''), COALESCE(value_unit_code, ''), value_quantity FROM %s WHERE %s`,
		obsTbl, strings.Join(conds, " AND "),
	)
	rows, err := s.queryDorisSQL(ctx, statsSQL, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type bucket struct {
		sys    string
		code   string
		unit   string
		values []float64
	}
	groups := make(map[string]*bucket)
	for rows.Next() {
		var sys, code, unit string
		var val float64
		if err := rows.Scan(&sys, &code, &unit, &val); err != nil {
			return nil, err
		}
		k := sys + "|" + code + "|" + unit
		b, ok := groups[k]
		if !ok {
			b = &bucket{sys: sys, code: code, unit: unit}
			groups[k] = b
		}
		b.values = append(b.values, val)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	var series []store.ObservationStatsMetrics
	for _, b := range groups {
		sort.Float64s(b.values)
		n := len(b.values)
		sum := 0.0
		for _, v := range b.values {
			sum += v
		}
		avg := sum / float64(n)
		var sqDiff float64
		for _, v := range b.values {
			d := v - avg
			sqDiff += d * d
		}
		variance := 0.0
		if n > 1 {
			variance = sqDiff / float64(n-1)
		}
		median := b.values[n/2]
		if n%2 == 0 {
			median = (b.values[n/2-1] + b.values[n/2]) / 2.0
		}
		series = append(series, store.ObservationStatsMetrics{
			Code:       b.code,
			System:     b.sys,
			Unit:       b.unit,
			Count:      n,
			TotalCount: n,
			Average:    avg,
			Min:        b.values[0],
			Max:        b.values[n-1],
			Sum:        sum,
			Median:     median,
			StdDev:     math.Sqrt(variance),
			Variance:   variance,
		})
	}
	sort.Slice(series, func(i, j int) bool {
		return series[i].Code < series[j].Code
	})
	return &store.ObservationStatsResult{Series: series}, nil
}

func (s *Store) evaluateCohortCountsSQL(ctx context.Context, tenantID string, resourceTypes []string) (map[string]int, error) {
	counts := make(map[string]int)
	targets := resolveSearchTableTargets("", resourceTypes)
	for _, tgt := range targets {
		tblRef, err := s.tenantTableRef(ctx, tenantID, tgt.tableName)
		if err != nil {
			return nil, err
		}
		if tgt.isCore {
			q := fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE tenant_id = ? AND is_deleted = FALSE`, tblRef)
			rows, err := s.queryDorisSQL(ctx, q, tenantID)
			if err != nil {
				return nil, err
			}
			var cnt int
			if rows.Next() {
				if err := rows.Scan(&cnt); err != nil {
					_ = rows.Close()
					return nil, err
				}
			}
			if err := rows.Err(); err != nil {
				_ = rows.Close()
				return nil, err
			}
			_ = rows.Close()
			if cnt > 0 {
				counts[tgt.resType] = cnt
			}
			continue
		}

		conds := []string{"tenant_id = ?", "is_deleted = FALSE"}
		args := []any{tenantID}
		if len(tgt.resTypes) > 0 {
			ph := make([]string, len(tgt.resTypes))
			for i, rt := range tgt.resTypes {
				ph[i] = "?"
				args = append(args, rt)
			}
			conds = append(conds, "res_type IN ("+strings.Join(ph, ", ")+")")
		}
		q := fmt.Sprintf(`SELECT res_type, COUNT(*) FROM %s WHERE %s GROUP BY res_type`, tblRef, strings.Join(conds, " AND "))
		rows, err := s.queryDorisSQL(ctx, q, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var rt string
			var cnt int
			if err := rows.Scan(&rt, &cnt); err != nil {
				_ = rows.Close()
				return nil, err
			}
			if cnt > 0 {
				counts[rt] = cnt
			}
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return nil, err
		}
		_ = rows.Close()
	}
	return counts, nil
}

func (s *Store) purgePatientCompartmentSQL(ctx context.Context, tenantID, patientID string, hardExpunge bool) ([]store.ResourceRecord, error) {
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	bucketPatID, fhirPatID, _, err := s.resolvePatientCompartmentBucketSQL(ctx, tenantID, patientID)
	if err != nil {
		if !errors.Is(err, store.ErrResourceDeleted) || !hardExpunge {
			return nil, err
		}
	}
	if bucketPatID == "" {
		bucketPatID = patientID
	}
	if fhirPatID == "" {
		fhirPatID = patientID
	}

	histTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_resource_history")
	if err != nil {
		return nil, err
	}
	extTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_extension")
	elemTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_resource_element")
	patIDTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_patient_identifier")
	obsCompTbl, _ := s.tenantTableRef(ctx, tenantID, "fhir_observation_component")

	var allStubs []rowStub
	for _, spec := range AllCoreTableSpecs() {
		if !spec.PatientScoped {
			continue
		}
		tblRef, err := s.tenantTableRef(ctx, tenantID, spec.TableName)
		if err != nil {
			return nil, err
		}
		stubs, err := s.scanRowStubsFromTableSQL(
			ctx, tenantID, tblRef, spec.ResType,
			"tenant_id = ? AND record_status != 'MERGED_OUT' AND (patient_id = ? OR fhir_patient_ref_id = ?)",
			[]any{tenantID, bucketPatID, fhirPatID}, "",
		)
		if err != nil {
			return nil, err
		}
		allStubs = append(allStubs, stubs...)
	}
	idxTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_resource_index")
	if err != nil {
		return nil, err
	}
	idxStubs, err := s.scanRowStubsFromTableSQL(
		ctx, tenantID, idxTbl, "",
		"tenant_id = ? AND record_status != 'MERGED_OUT' AND (patient_id = ? OR fhir_patient_ref_id = ?)",
		[]any{tenantID, bucketPatID, fhirPatID}, "",
	)
	if err != nil {
		return nil, err
	}
	allStubs = append(allStubs, idxStubs...)

	now := time.Now().UTC()
	var purged []store.ResourceRecord
	var tombstones []*EncodedResource
	for _, st := range allStubs {
		if hardExpunge {
			tblName, isCore := ResolveTableForResourceType(st.resType)
			primTbl, _ := s.tenantTableRef(ctx, tenantID, tblName)
			if isCore {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), tenantID, st.resID)
			} else {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), tenantID, st.resType, st.resID)
			}
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl), tenantID, st.resType, st.resID)
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl), tenantID, st.resType, st.resID)
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl), tenantID, st.resType, st.resID)
			if strings.EqualFold(st.resType, "Patient") {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, patIDTbl), tenantID, st.resID)
			} else if strings.EqualFold(st.resType, "Observation") {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, obsCompTbl), tenantID, st.resID)
			}
			purged = append(purged, store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     st.resType,
				ResID:       st.resID,
				ResVersion:  int(st.resVersion),
				LastUpdated: now,
				IsDeleted:   true,
			})
		} else if !st.isDeleted {
			newVer := st.resVersion + 1
			newPubGen := ComputePublicationGeneration(0, st.publicationGeneration, now)
			if err := s.archiveCoreStubToElementsSQL(ctx, tenantID, st, newPubGen); err != nil {
				return nil, err
			}
			tombEnc, err := EncodeResourceToDoris(store.ResourceInput{
				TenantID:             tenantID,
				ResType:              st.resType,
				ResID:                st.resID,
				OriginSourceRecordID: st.originSourceRecordID,
			}, int(newVer), now, true, "DELETED", st.patientID, st.originSourceRecordID, newPubGen)
			if err != nil {
				return nil, err
			}
			tombstones = append(tombstones, tombEnc)
			purged = append(purged, store.ResourceRecord{
				TenantID:    tenantID,
				ResType:     st.resType,
				ResID:       st.resID,
				ResVersion:  int(newVer),
				LastUpdated: now,
				IsDeleted:   true,
			})
		}
	}
	if !hardExpunge && len(tombstones) > 0 {
		if err := s.flushEncodedBatchSQL(ctx, tenantID, tombstones); err != nil {
			return nil, err
		}
	}
	return purged, nil
}

func (s *Store) expungeResourcesSQL(ctx context.Context, params store.ExpungeParams) (int, error) {
	txMu := s.tenantTxMu(params.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	if !params.ExpungeDeletedResources && !params.ExpungePreviousVersions && !params.ExpungeEverything {
		params.ExpungeDeletedResources = true
	}
	histTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_history")
	if err != nil {
		return 0, err
	}
	extTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_extension")
	elemTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_resource_element")
	patIDTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_patient_identifier")
	obsCompTbl, _ := s.tenantTableRef(ctx, params.TenantID, "fhir_observation_component")

	targets := resolveSearchTableTargets(params.ResType, nil)
	var allStubs []rowStub
	for _, tgt := range targets {
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, tgt.tableName)
		if err != nil {
			return 0, err
		}
		conds := []string{"tenant_id = ?", "record_status != 'MERGED_OUT'"}
		args := []any{params.TenantID}
		if !tgt.isCore && params.ResType != "" {
			conds = append(conds, "res_type = ?")
			args = append(args, params.ResType)
		}
		if params.ResID != "" {
			conds = append(conds, "res_id = ?")
			args = append(args, params.ResID)
		}
		stubs, err := s.scanRowStubsFromTableSQL(ctx, params.TenantID, tblRef, tgt.resType, strings.Join(conds, " AND "), args, "")
		if err != nil {
			return 0, err
		}
		allStubs = append(allStubs, stubs...)
	}

	expunged := 0
	for _, st := range allStubs {
		histCountQ := fmt.Sprintf(`SELECT COUNT(*), COALESCE(MAX(res_version), 0) FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl)
		cRows, err := s.queryDorisSQL(ctx, histCountQ, params.TenantID, st.resType, st.resID)
		if err != nil {
			return expunged, err
		}
		var hCount, maxVer int
		if cRows.Next() {
			_ = cRows.Scan(&hCount, &maxVer)
		}
		_ = cRows.Close()

		if params.ExpungeEverything || (params.ExpungeDeletedResources && st.isDeleted) {
			expunged += 1 + hCount
			tblName, isCore := ResolveTableForResourceType(st.resType)
			primTbl, _ := s.tenantTableRef(ctx, params.TenantID, tblName)
			if isCore {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), params.TenantID, st.resID)
			} else {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), params.TenantID, st.resType, st.resID)
			}
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl), params.TenantID, st.resType, st.resID)
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl), params.TenantID, st.resType, st.resID)
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl), params.TenantID, st.resType, st.resID)
			if strings.EqualFold(st.resType, "Patient") {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, patIDTbl), params.TenantID, st.resID)
			} else if strings.EqualFold(st.resType, "Observation") {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, obsCompTbl), params.TenantID, st.resID)
			}
			continue
		}
		if params.ExpungePreviousVersions && hCount > 1 {
			expunged += hCount - 1
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, histTbl), params.TenantID, st.resType, st.resID, maxVer)
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, extTbl), params.TenantID, st.resType, st.resID, maxVer)
			_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version < ?`, elemTbl), params.TenantID, st.resType, st.resID, maxVer)
		}
	}
	return expunged, nil
}

func (s *Store) reindexSQL(ctx context.Context, params store.ReindexParams) (*store.ReindexResult, error) {
	txMu := s.tenantTxMu(params.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	if params.ResType != "" && params.ResID != "" {
		if _, err := s.readResourceWithMetaSQL(ctx, params.TenantID, params.ResType, params.ResID); err != nil {
			return nil, err
		}
	}

	targets := resolveSearchTableTargets(params.ResType, nil)
	var allStubs []rowStub
	for _, tgt := range targets {
		tblRef, err := s.tenantTableRef(ctx, params.TenantID, tgt.tableName)
		if err != nil {
			return nil, err
		}
		conds := []string{"tenant_id = ?", "is_deleted = FALSE"}
		args := []any{params.TenantID}
		if !tgt.isCore && params.ResType != "" {
			conds = append(conds, "res_type = ?")
			args = append(args, params.ResType)
		}
		if params.ResID != "" {
			conds = append(conds, "res_id = ?")
			args = append(args, params.ResID)
		}
		stubs, err := s.scanRowStubsFromTableSQL(ctx, params.TenantID, tblRef, tgt.resType, strings.Join(conds, " AND "), args, "")
		if err != nil {
			return nil, err
		}
		allStubs = append(allStubs, stubs...)
	}

	entries, err := s.hydrateRowStubsSQL(ctx, params.TenantID, allStubs, store.DefaultIndexExtractors())
	if err != nil {
		return nil, err
	}

	out := &store.ReindexResult{
		ByResourceType: make(map[string]int),
	}
	now := time.Now().UTC()
	var updatedBatch []*EncodedResource
	for _, entry := range entries {
		extractor := params.Extractors[entry.stub.resType]
		if extractor == nil {
			continue
		}
		idx, err := extractor(params.TenantID, entry.stub.resID, entry.rawProto)
		if err != nil {
			return nil, err
		}
		newPubGen := ComputePublicationGeneration(0, entry.stub.publicationGeneration, now)
		canonicalAPID, _ := s.resolveCanonicalPatientIDForInputSQL(ctx, params.TenantID, entry.stub.resType, entry.stub.resID, entry.rawProto, idx)
		enc, err := EncodeResourceToDoris(store.ResourceInput{
			TenantID:             params.TenantID,
			ResType:              entry.stub.resType,
			ResID:                entry.stub.resID,
			IdempotencyKey:       entry.stub.idempotencyKey,
			OriginSourceRecordID: entry.stub.originSourceRecordID,
			ResourceProto:        entry.rawProto,
			SearchIndexes:        idx,
		}, int(entry.stub.resVersion), entry.stub.lastUpdated, false, "ACTIVE", canonicalAPID, entry.stub.originSourceRecordID, newPubGen)
		if err != nil {
			return nil, err
		}
		updatedBatch = append(updatedBatch, enc)
		out.ReindexedResources++
		out.ByResourceType[entry.stub.resType]++
	}
	if len(updatedBatch) > 0 {
		if err := s.flushEncodedBatchSQL(ctx, params.TenantID, updatedBatch); err != nil {
			return nil, err
		}
	}
	return out, nil
}

const dorisAuditSelectCols = `tenant_id, audit_id, recorded, action, subtype_code, outcome, COALESCE(outcome_desc, ''), COALESCE(http_method, ''), COALESCE(http_status, 0), COALESCE(request_uri, ''), COALESCE(agent_subject, ''), COALESCE(agent_patient, ''), COALESCE(client_ip, ''), COALESCE(entity_type, ''), COALESCE(entity_id, ''), COALESCE(entity_version, ''), COALESCE(trace_id, ''), COALESCE(span_id, '')`

func scanAuditRecord(rows *sql.Rows) (store.AuditRecord, error) {
	var rec store.AuditRecord
	var rawRecorded any
	if err := rows.Scan(
		&rec.TenantID, &rec.AuditID, &rawRecorded, &rec.Action, &rec.SubtypeCode, &rec.Outcome,
		&rec.OutcomeDesc, &rec.HTTPMethod, &rec.HTTPStatus, &rec.RequestURI,
		&rec.AgentSubject, &rec.AgentPatient, &rec.ClientIP, &rec.EntityType,
		&rec.EntityID, &rec.EntityVersion, &rec.TraceID, &rec.SpanID,
	); err != nil {
		return store.AuditRecord{}, err
	}
	rec.Recorded = parseDorisTime(rawRecorded)
	store.HydrateAuditOutcomeMetadata(&rec)
	return rec, nil
}

func (s *Store) readAuditEventSQL(ctx context.Context, tenantID, auditID string) (*store.AuditRecord, error) {
	auditTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_audit_event")
	if err != nil {
		return nil, err
	}
	q := fmt.Sprintf(`SELECT %s FROM %s WHERE tenant_id = ? AND audit_id = ? LIMIT 1`, dorisAuditSelectCols, auditTbl)
	rows, err := s.queryDorisSQL(ctx, q, tenantID, auditID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	rec, err := scanAuditRecord(rows)
	if err != nil {
		return nil, err
	}
	return &rec, nil
}

func (s *Store) queryAuditEventsSQL(ctx context.Context, params store.AuditQueryParams) ([]store.AuditRecord, int, error) {
	auditTbl, err := s.tenantTableRef(ctx, params.TenantID, "fhir_audit_event")
	if err != nil {
		return nil, 0, err
	}
	conds := []string{"tenant_id = ?"}
	args := []any{params.TenantID}
	if params.Action != "" {
		conds = append(conds, "action = ?")
		args = append(args, params.Action)
	}
	if params.SubtypeCode != "" {
		conds = append(conds, "subtype_code = ?")
		args = append(args, params.SubtypeCode)
	}
	if params.Outcome != "" {
		conds = append(conds, "outcome = ?")
		args = append(args, params.Outcome)
	}
	if params.AgentSubject != "" {
		conds = append(conds, "agent_subject = ?")
		args = append(args, params.AgentSubject)
	}
	if params.AgentPatient != "" {
		conds = append(conds, "agent_patient = ?")
		args = append(args, params.AgentPatient)
	}
	if params.EntityType != "" {
		conds = append(conds, "entity_type = ?")
		args = append(args, params.EntityType)
	}
	if params.EntityID != "" {
		conds = append(conds, "entity_id = ?")
		args = append(args, params.EntityID)
	}
	whereClause := strings.Join(conds, " AND ")

	cRows, err := s.queryDorisSQL(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s`, auditTbl, whereClause), args...)
	if err != nil {
		return nil, 0, err
	}
	var total int
	if cRows.Next() {
		if err := cRows.Scan(&total); err != nil {
			_ = cRows.Close()
			return nil, 0, err
		}
	}
	_ = cRows.Close()

	count := params.Count
	if count <= 0 {
		count = 100
	}
	offset := max(params.Offset, 0)
	if offset >= total || total == 0 {
		return []store.AuditRecord{}, total, nil
	}
	listSQL := fmt.Sprintf(
		`SELECT %s FROM %s WHERE %s ORDER BY recorded DESC, audit_id DESC LIMIT %d OFFSET %d`,
		dorisAuditSelectCols, auditTbl, whereClause, count, offset,
	)
	rows, err := s.queryDorisSQL(ctx, listSQL, args...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]store.AuditRecord, 0, min(count, total-offset))
	for rows.Next() {
		rec, err := scanAuditRecord(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, rec)
	}
	return out, total, rows.Err()
}

func encodeExportJobFields(job store.ExportJobRecord) (typesJSON, countsJSON, filesJSON string) {
	if len(job.TypesOrder) > 0 {
		if b, err := json.Marshal(job.TypesOrder); err == nil {
			typesJSON = string(b)
		}
	}
	if len(job.Counts) > 0 {
		if b, err := json.Marshal(job.Counts); err == nil {
			countsJSON = string(b)
		}
	}
	if len(job.Files) > 0 {
		if b, err := json.Marshal(job.Files); err == nil {
			filesJSON = string(b)
		}
	}
	return typesJSON, countsJSON, filesJSON
}

func decodeExportJobFields(job *store.ExportJobRecord, typesJSON, countsJSON, filesJSON string) {
	if strings.TrimSpace(typesJSON) != "" {
		_ = json.Unmarshal([]byte(typesJSON), &job.TypesOrder)
	}
	if strings.TrimSpace(countsJSON) != "" {
		_ = json.Unmarshal([]byte(countsJSON), &job.Counts)
	}
	if strings.TrimSpace(filesJSON) != "" {
		_ = json.Unmarshal([]byte(filesJSON), &job.Files)
	}
}

func (s *Store) saveExportJobSQL(ctx context.Context, job store.ExportJobRecord) error {
	jobTbl, err := s.tenantTableRef(ctx, job.TenantID, "fhir_export_job")
	if err != nil {
		return err
	}
	typesJSON, countsJSON, filesJSON := encodeExportJobFields(job)
	stmt := fmt.Sprintf(`INSERT INTO %s (tenant_id, job_id, patient_id, status, err_msg, output_format, cancel_requested, request_url, created_at, types_order, counts, files_b64) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, jobTbl)
	return s.execDorisSQL(ctx, stmt, job.TenantID, job.ID, job.PatientID, job.Status, job.Err, job.OutputFormat, job.CancelRequested, job.RequestURL, job.CreatedAt.UTC(), typesJSON, countsJSON, filesJSON)
}

func (s *Store) getExportJobSQL(ctx context.Context, tenantID, jobID string) (*store.ExportJobRecord, error) {
	jobTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_export_job")
	if err != nil {
		return nil, err
	}
	q := fmt.Sprintf(
		`SELECT tenant_id, job_id, COALESCE(patient_id, ''), COALESCE(status, 'complete'), COALESCE(err_msg, ''), COALESCE(output_format, ''), COALESCE(cancel_requested, FALSE), COALESCE(request_url, ''), created_at, COALESCE(types_order, ''), COALESCE(counts, ''), COALESCE(files_b64, '') FROM %s WHERE tenant_id = ? AND job_id = ? LIMIT 1`,
		jobTbl,
	)
	rows, err := s.queryDorisSQL(ctx, q, tenantID, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, sql.ErrNoRows
	}
	var (
		job                              store.ExportJobRecord
		rawCancel, rawCreated            any
		typesJSON, countsJSON, filesJSON string
	)
	if err := rows.Scan(
		&job.TenantID, &job.ID, &job.PatientID, &job.Status, &job.Err, &job.OutputFormat,
		&rawCancel, &job.RequestURL, &rawCreated, &typesJSON, &countsJSON, &filesJSON,
	); err != nil {
		return nil, err
	}
	job.CancelRequested = parseDorisBool(rawCancel)
	job.CreatedAt = parseDorisTime(rawCreated)
	decodeExportJobFields(&job, typesJSON, countsJSON, filesJSON)
	return &job, nil
}

func (s *Store) deleteExportJobSQL(ctx context.Context, tenantID, jobID string) (bool, error) {
	jobTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_export_job")
	if err != nil {
		return false, err
	}
	existed := false
	rows, err := s.queryDorisSQL(ctx, fmt.Sprintf(`SELECT 1 FROM %s WHERE tenant_id = ? AND job_id = ? LIMIT 1`, jobTbl), tenantID, jobID)
	if err != nil {
		return false, err
	}
	existed = rows.Next()
	_ = rows.Close()
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND job_id = ?`, jobTbl), tenantID, jobID); err != nil {
		return false, err
	}
	return existed, nil
}

func (s *Store) getOrCreateClusterSecretSQL(ctx context.Context, key string, generate func() ([]byte, error)) ([]byte, error) {
	secretTbl, err := s.clusterTableRef("fhir_cluster_secret")
	if err != nil {
		return nil, err
	}
	readSecret := func() ([]byte, bool, error) {
		rows, qErr := s.queryDorisSQL(ctx, fmt.Sprintf(`SELECT COALESCE(secret_bytes_hex, '') FROM %s WHERE secret_key = ? LIMIT 1`, secretTbl), key)
		if qErr != nil {
			return nil, false, qErr
		}
		defer rows.Close()
		if !rows.Next() {
			return nil, false, rows.Err()
		}
		var hexVal string
		if sErr := rows.Scan(&hexVal); sErr != nil {
			return nil, false, sErr
		}
		b, dErr := hex.DecodeString(strings.TrimSpace(hexVal))
		if dErr != nil || len(b) == 0 {
			return nil, false, nil
		}
		return b, true, nil
	}

	if b, ok, err := readSecret(); err != nil {
		return nil, err
	} else if ok {
		return b, nil
	}
	if generate == nil {
		return nil, sql.ErrNoRows
	}

	rel, err := s.acquireRowLock(ctx, "secret:"+key)
	if err != nil {
		return nil, err
	}
	defer rel()

	if b, ok, err := readSecret(); err != nil {
		return nil, err
	} else if ok {
		return b, nil
	}

	genBytes, err := generate()
	if err != nil {
		return nil, err
	}
	stored := append([]byte(nil), genBytes...)
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (secret_key, secret_bytes_hex, created_at) VALUES (?, ?, ?)`, secretTbl),
		key, hex.EncodeToString(stored), time.Now().UTC()); err != nil {
		return nil, err
	}
	return stored, nil
}

func (s *Store) readClusterStateRawSQL(ctx context.Context, csTbl, namespace, key string) (store.ClusterStateRecord, bool, error) {
	q := fmt.Sprintf(
		`SELECT tenant_id, secondary_key, value_hex, version, expires_at, updated_at FROM %s WHERE namespace = ? AND state_key = ? LIMIT 1`,
		csTbl,
	)
	rows, err := s.queryDorisSQL(ctx, q, namespace, key)
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return store.ClusterStateRecord{}, false, rows.Err()
	}
	var (
		rec                    store.ClusterStateRecord
		valueHex               string
		rawExpires, rawUpdated any
	)
	rec.Namespace = namespace
	rec.Key = key
	if err := rows.Scan(&rec.TenantID, &rec.SecondaryKey, &valueHex, &rec.Version, &rawExpires, &rawUpdated); err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	valBytes, _ := hex.DecodeString(strings.TrimSpace(valueHex))
	if valBytes == nil {
		valBytes = []byte{}
	}
	rec.Value = valBytes
	if rawExpires != nil {
		if t := parseDorisTime(rawExpires); !t.IsZero() {
			rec.ExpiresAt = &t
		}
	}
	rec.UpdatedAt = parseDorisTime(rawUpdated)
	return rec, true, nil
}

func (s *Store) putClusterStateSQL(ctx context.Context, rec store.ClusterStateRecord) (store.ClusterStateRecord, error) {
	rel, err := s.acquireRowLock(ctx, "cs:"+rec.Namespace+":"+rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	defer rel()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	existing, exists, err := s.readClusterStateRawSQL(ctx, csTbl, rec.Namespace, rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	ver := int64(1)
	if exists {
		ver = existing.Version + 1
	}
	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = ver
	stored.UpdatedAt = time.Now().UTC()
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, csTbl),
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, hex.EncodeToString(stored.Value), stored.Version, nullableTimeArg(stored.ExpiresAt), stored.UpdatedAt); err != nil {
		return store.ClusterStateRecord{}, err
	}
	return cloneDorisClusterState(stored), nil
}

func (s *Store) getClusterStateSQL(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, false, err
	}
	rec, ok, err := s.readClusterStateRawSQL(ctx, csTbl, namespace, key)
	if err != nil || !ok {
		return nil, false, err
	}
	if isDorisClusterStateExpired(rec, time.Now().UTC()) {
		return nil, false, nil
	}
	cp := cloneDorisClusterState(rec)
	return &cp, true, nil
}

func (s *Store) getClusterStateBySecondarySQL(ctx context.Context, namespace, secondaryKey string) (*store.ClusterStateRecord, bool, error) {
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, false, err
	}
	q := fmt.Sprintf(
		`SELECT state_key, tenant_id, value_hex, version, expires_at, updated_at FROM %s WHERE namespace = ? AND secondary_key = ?`,
		csTbl,
	)
	rows, err := s.queryDorisSQL(ctx, q, namespace, secondaryKey)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()

	now := time.Now().UTC()
	var best *store.ClusterStateRecord
	for rows.Next() {
		var (
			rec                    store.ClusterStateRecord
			valueHex               string
			rawExpires, rawUpdated any
		)
		rec.Namespace = namespace
		rec.SecondaryKey = secondaryKey
		if err := rows.Scan(&rec.Key, &rec.TenantID, &valueHex, &rec.Version, &rawExpires, &rawUpdated); err != nil {
			return nil, false, err
		}
		valBytes, _ := hex.DecodeString(strings.TrimSpace(valueHex))
		if valBytes == nil {
			valBytes = []byte{}
		}
		rec.Value = valBytes
		if rawExpires != nil {
			if t := parseDorisTime(rawExpires); !t.IsZero() {
				rec.ExpiresAt = &t
			}
		}
		rec.UpdatedAt = parseDorisTime(rawUpdated)
		if isDorisClusterStateExpired(rec, now) {
			continue
		}
		if best == nil || rec.UpdatedAt.After(best.UpdatedAt) || (rec.UpdatedAt.Equal(best.UpdatedAt) && rec.Key < best.Key) {
			cp := cloneDorisClusterState(rec)
			best = &cp
		}
	}
	if err := rows.Err(); err != nil {
		return nil, false, err
	}
	if best == nil {
		return nil, false, nil
	}
	return best, true, nil
}

func (s *Store) compareAndSwapClusterStateSQL(ctx context.Context, expectedVersion int64, rec store.ClusterStateRecord) (store.ClusterStateRecord, bool, error) {
	rel, err := s.acquireRowLock(ctx, "cs:"+rec.Namespace+":"+rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	defer rel()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	now := time.Now().UTC()
	existing, exists, err := s.readClusterStateRawSQL(ctx, csTbl, rec.Namespace, rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	if exists && isDorisClusterStateExpired(existing, now) {
		exists = false
	}
	if expectedVersion == 0 {
		if exists {
			return store.ClusterStateRecord{}, false, nil
		}
	} else {
		if !exists || existing.Version != expectedVersion {
			return store.ClusterStateRecord{}, false, nil
		}
	}

	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = expectedVersion + 1
	stored.UpdatedAt = now
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, csTbl),
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, hex.EncodeToString(stored.Value), stored.Version, nullableTimeArg(stored.ExpiresAt), stored.UpdatedAt); err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	return cloneDorisClusterState(stored), true, nil
}

func (s *Store) consumeClusterStateSQL(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	rel, err := s.acquireRowLock(ctx, "cs:"+namespace+":"+key)
	if err != nil {
		return nil, false, err
	}
	defer rel()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, false, err
	}
	rec, ok, err := s.readClusterStateRawSQL(ctx, csTbl, namespace, key)
	if err != nil || !ok {
		return nil, false, err
	}
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE namespace = ? AND state_key = ?`, csTbl), namespace, key); err != nil {
		return nil, false, err
	}
	if isDorisClusterStateExpired(rec, time.Now().UTC()) {
		return nil, false, nil
	}
	cp := cloneDorisClusterState(rec)
	return &cp, true, nil
}

func (s *Store) deleteClusterStateSQL(ctx context.Context, namespace, key string) (bool, error) {
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return false, err
	}
	_, ok, err := s.readClusterStateRawSQL(ctx, csTbl, namespace, key)
	if err != nil {
		return false, err
	}
	if err := s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE namespace = ? AND state_key = ?`, csTbl), namespace, key); err != nil {
		return false, err
	}
	return ok, nil
}

func (s *Store) listClusterStatesSQL(ctx context.Context, namespace, tenantID string) ([]store.ClusterStateRecord, error) {
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, err
	}
	conds := []string{"namespace = ?"}
	args := []any{namespace}
	if tenantID != "" {
		conds = append(conds, "tenant_id = ?")
		args = append(args, tenantID)
	}
	q := fmt.Sprintf(
		`SELECT state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at FROM %s WHERE %s ORDER BY state_key ASC`,
		csTbl, strings.Join(conds, " AND "),
	)
	rows, err := s.queryDorisSQL(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	now := time.Now().UTC()
	var out []store.ClusterStateRecord
	for rows.Next() {
		var (
			rec                    store.ClusterStateRecord
			valueHex               string
			rawExpires, rawUpdated any
		)
		rec.Namespace = namespace
		if err := rows.Scan(&rec.Key, &rec.TenantID, &rec.SecondaryKey, &valueHex, &rec.Version, &rawExpires, &rawUpdated); err != nil {
			return nil, err
		}
		valBytes, _ := hex.DecodeString(strings.TrimSpace(valueHex))
		if valBytes == nil {
			valBytes = []byte{}
		}
		rec.Value = valBytes
		if rawExpires != nil {
			if t := parseDorisTime(rawExpires); !t.IsZero() {
				rec.ExpiresAt = &t
			}
		}
		rec.UpdatedAt = parseDorisTime(rawUpdated)
		if isDorisClusterStateExpired(rec, now) {
			continue
		}
		out = append(out, rec)
	}
	return out, rows.Err()
}

func (s *Store) saveAuthCodeSQL(ctx context.Context, rawCode string, rec store.OAuthAuthCodeRecord) error {
	payload, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = s.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace: dorisNSOAuthAuthCode,
		Key:       hashToken(rawCode),
		TenantID:  rec.TenantID,
		Value:     payload,
		ExpiresAt: nullablePtrTime(rec.ExpiresAt),
	})
	return err
}

func (s *Store) consumeAuthCodeSQL(ctx context.Context, rawCode string) (store.OAuthAuthCodeRecord, bool, error) {
	cs, ok, err := s.ConsumeClusterState(ctx, dorisNSOAuthAuthCode, hashToken(rawCode))
	if err != nil || !ok || cs == nil {
		return store.OAuthAuthCodeRecord{}, false, err
	}
	var rec store.OAuthAuthCodeRecord
	if err := json.Unmarshal(cs.Value, &rec); err != nil {
		return store.OAuthAuthCodeRecord{}, false, err
	}
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	return rec, true, nil
}

func (s *Store) saveRefreshTokenSQL(ctx context.Context, rawToken string, rec store.OAuthRefreshTokenRecord) error {
	payload, err := json.Marshal(rec)
	if err != nil {
		return err
	}
	_, err = s.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace: dorisNSOAuthRefresh,
		Key:       hashToken(rawToken),
		TenantID:  rec.TenantID,
		Value:     payload,
		ExpiresAt: nullablePtrTime(rec.ExpiresAt),
	})
	return err
}

func (s *Store) peekRefreshTokenSQL(ctx context.Context, rawToken string) (store.OAuthRefreshTokenRecord, bool, error) {
	cs, ok, err := s.GetClusterState(ctx, dorisNSOAuthRefresh, hashToken(rawToken))
	if err != nil || !ok || cs == nil {
		return store.OAuthRefreshTokenRecord{}, false, err
	}
	var rec store.OAuthRefreshTokenRecord
	if err := json.Unmarshal(cs.Value, &rec); err != nil {
		return store.OAuthRefreshTokenRecord{}, false, err
	}
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	return rec, true, nil
}

func (s *Store) consumeRefreshTokenSQL(ctx context.Context, rawToken string) (store.OAuthRefreshTokenRecord, bool, error) {
	cs, ok, err := s.ConsumeClusterState(ctx, dorisNSOAuthRefresh, hashToken(rawToken))
	if err != nil || !ok || cs == nil {
		return store.OAuthRefreshTokenRecord{}, false, err
	}
	var rec store.OAuthRefreshTokenRecord
	if err := json.Unmarshal(cs.Value, &rec); err != nil {
		return store.OAuthRefreshTokenRecord{}, false, err
	}
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	return rec, true, nil
}

func (s *Store) revokeTokenSQL(ctx context.Context, rawToken string, ttl time.Duration) error {
	h := hashToken(rawToken)
	if _, err := s.DeleteClusterState(ctx, dorisNSOAuthRefresh, h); err != nil {
		return err
	}
	exp := time.Now().UTC().Add(ttl)
	_, err := s.PutClusterState(ctx, store.ClusterStateRecord{
		Namespace: dorisNSOAuthRevoked,
		Key:       h,
		Value:     []byte{1},
		ExpiresAt: &exp,
	})
	return err
}

func (s *Store) isTokenRevokedSQL(ctx context.Context, rawToken string) (bool, error) {
	_, ok, err := s.GetClusterState(ctx, dorisNSOAuthRevoked, hashToken(rawToken))
	return ok, err
}

func (s *Store) claimNonceSQL(ctx context.Context, nonceKey string, ttl time.Duration) (bool, error) {
	exp := time.Now().UTC().Add(ttl)
	_, swapped, err := s.CompareAndSwapClusterState(ctx, 0, store.ClusterStateRecord{
		Namespace: dorisNSReplayNonce,
		Key:       hashToken("nonce:" + nonceKey),
		Value:     []byte{1},
		ExpiresAt: &exp,
	})
	return swapped, err
}
