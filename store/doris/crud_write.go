package doris

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"
)

// WriteResource writes a single FHIR resource to Doris Unique Key MoW storage.
func (s *Store) WriteResource(ctx context.Context, input store.ResourceInput) error {
	_, err := s.WriteResourceWithMeta(ctx, input)
	return err
}

// WriteResourceWithMeta writes a single FHIR resource, enforcing ExpectedVersion (If-Match)
// and CreateOnly semantics via RowLocker (when attached) and the sharded concurrency coordinator
// before flushing to Doris.
func (s *Store) WriteResourceWithMeta(ctx context.Context, input store.ResourceInput) (*store.ResourceRecord, error) {
	if strings.TrimSpace(input.TenantID) == "" {
		return nil, store.ErrNoTenant
	}
	txMu := s.tenantTxMu(input.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(input.TenantID, input.ResType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "res:"+resKey(input.TenantID, input.ResType, input.ResID))
	if err != nil {
		return nil, err
	}
	defer rel()

	return s.writeUnlocked(ctx, input)
}

func (s *Store) resolveInMemoryCanonicalAPIDLocked(tenantID, resType, resID string, protoBytes []byte, idx *store.SearchIndexes) string {
	if strings.EqualFold(resType, "Patient") {
		apid := ExtractCanonicalAPID(protoBytes)
		if apid == "" {
			apid = resID
		}
		return apid
	}
	var pm protoreflect.Message
	if idx == nil && len(protoBytes) > 0 {
		if md := fhirutil.AllR4ResourceDescriptors()[resType]; md != nil {
			dyn := dynamicpb.NewMessage(md)
			if err := proto.Unmarshal(protoBytes, dyn); err == nil {
				pm = dyn.ProtoReflect()
			}
		}
	}
	patRefID, _ := extractPrimaryRefs(resType, resID, idx, pm)
	if patRefID == "" {
		return ""
	}
	if patEntry, ok := s.resources[resKey(tenantID, "Patient", patRefID)]; ok && patEntry.stub.patientID != "" {
		return patEntry.stub.patientID
	}
	return patRefID
}

func (s *Store) writeUnlocked(ctx context.Context, input store.ResourceInput) (*store.ResourceRecord, error) {
	if s.DirectSQL() {
		return s.writeUnlockedSQL(ctx, input, nil)
	}
	key := resKey(input.TenantID, input.ResType, input.ResID)

	s.mu.Lock()
	existing, exists := s.resources[key]
	curVersion := 0
	curDeleted := false
	prevOrigin := ""
	var prevPubGen int64
	prevPatientID := ""
	if exists {
		curVersion = int(existing.stub.resVersion)
		curDeleted = existing.stub.isDeleted
		prevOrigin = existing.stub.originSourceRecordID
		prevPubGen = existing.stub.publicationGeneration
		prevPatientID = existing.stub.patientID
	}

	created := false
	if !exists {
		created = true
		if input.ExpectedVersion > 0 {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w: resource does not exist (expected version %d)", store.ErrVersionConflict, input.ExpectedVersion)
		}
	} else {
		if curDeleted {
			created = true
		} else if input.CreateOnly {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w: %s/%s already exists", store.ErrResourceAlreadyExists, input.ResType, input.ResID)
		}
		if input.ExpectedVersion > 0 && (curDeleted || curVersion != input.ExpectedVersion) {
			s.mu.Unlock()
			return nil, fmt.Errorf("%w: expected version %d, current version %d", store.ErrVersionConflict, input.ExpectedVersion, curVersion)
		}
	}

	newVersion := curVersion + 1
	now := time.Now().UTC()
	newPubGen := ComputePublicationGeneration(input.PublicationGeneration, prevPubGen, now)
	canonicalAPID := s.resolveInMemoryCanonicalAPIDLocked(input.TenantID, input.ResType, input.ResID, input.ResourceProto, input.SearchIndexes)

	enc, err := EncodeResourceToDoris(input, newVersion, now, false, "ACTIVE", canonicalAPID, prevOrigin, newPubGen)
	if err != nil {
		s.mu.Unlock()
		return nil, err
	}
	rawCopy := append([]byte(nil), input.ResourceProto...)
	enc.RawProto = nil // never store raw proto blob on encoded entry
	rec := store.ResourceRecord{
		TenantID:      input.TenantID,
		ResType:       input.ResType,
		ResID:         input.ResID,
		ResVersion:    newVersion,
		LastUpdated:   now,
		ResourceProto: rawCopy,
		IsDeleted:     false,
		Created:       created,
	}

	s.resources[key] = storedEntry{
		stub:    stubFromEncodedResource(enc),
		encoded: enc,
		indexes: cloneSearchIndexes(input.SearchIndexes),
	}
	s.history[key] = append(s.history[key], rec)
	s.mu.Unlock()

	if s.db != nil {
		if exists && !curDeleted {
			_ = s.archiveCoreStubToElementsSQL(ctx, input.TenantID, existing.stub, newPubGen)
		}
		if prevPatientID != "" && prevPatientID != enc.PatientID && strings.EqualFold(input.ResType, "Patient") {
			if err := s.persistPatientAPIDTombstoneSQL(ctx, input.TenantID, prevPatientID, input.ResID, prevOrigin, int32(newVersion), now, newPubGen); err != nil {
				return nil, err
			}
		}
		if err := s.flushEncodedBatchSQL(ctx, input.TenantID, []*EncodedResource{enc}); err != nil {
			return nil, err
		}
	}

	return &rec, nil
}

// WriteBatch writes multiple FHIR resources using multi-row Doris Group Commit batching.
func (s *Store) WriteBatch(ctx context.Context, inputs []store.ResourceInput) error {
	if len(inputs) == 0 {
		return nil
	}
	tenantID := strings.TrimSpace(inputs[0].TenantID)
	if tenantID == "" {
		return store.ErrNoTenant
	}
	hasPrecond := false
	for _, in := range inputs {
		if in.TenantID != inputs[0].TenantID {
			return store.ErrCrossTenantBatch
		}
		if in.CreateOnly || in.ExpectedVersion > 0 {
			hasPrecond = true
		}
	}
	if len(inputs) == 1 || hasPrecond {
		for _, in := range inputs {
			if _, err := s.WriteResourceWithMeta(ctx, in); err != nil {
				return err
			}
		}
		return nil
	}

	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlockStripes := s.lockBatchStripes(inputs)
	defer unlockStripes()
	if s.DirectSQL() {
		return s.writeBatchSQL(ctx, inputs)
	}

	now := time.Now().UTC()
	encoded := make([]*EncodedResource, 0, len(inputs))

	s.mu.Lock()
	for _, input := range inputs {
		key := resKey(input.TenantID, input.ResType, input.ResID)
		existing, exists := s.resources[key]
		curVersion := 0
		prevOrigin := ""
		var prevPubGen int64
		if exists {
			curVersion = int(existing.stub.resVersion)
			prevOrigin = existing.stub.originSourceRecordID
			prevPubGen = existing.stub.publicationGeneration
		}
		created := !exists || existing.stub.isDeleted
		newVersion := curVersion + 1
		newPubGen := ComputePublicationGeneration(input.PublicationGeneration, prevPubGen, now)
		canonicalAPID := s.resolveInMemoryCanonicalAPIDLocked(input.TenantID, input.ResType, input.ResID, input.ResourceProto, input.SearchIndexes)

		enc, err := EncodeResourceToDoris(input, newVersion, now, false, "ACTIVE", canonicalAPID, prevOrigin, newPubGen)
		if err != nil {
			s.mu.Unlock()
			return err
		}
		enc.RawProto = nil
		rec := store.ResourceRecord{
			TenantID:      input.TenantID,
			ResType:       input.ResType,
			ResID:         input.ResID,
			ResVersion:    newVersion,
			LastUpdated:   now,
			ResourceProto: append([]byte(nil), input.ResourceProto...),
			IsDeleted:     false,
			Created:       created,
		}
		s.resources[key] = storedEntry{
			stub:    stubFromEncodedResource(enc),
			encoded: enc,
			indexes: cloneSearchIndexes(input.SearchIndexes),
		}
		s.history[key] = append(s.history[key], rec)
		encoded = append(encoded, enc)
	}
	s.mu.Unlock()

	if s.db != nil {
		return s.flushEncodedBatchSQL(ctx, inputs[0].TenantID, encoded)
	}
	return nil
}

// ConditionalCreateResource evaluates an If-None-Exist search query under the distributed RowLocker
// and sharded concurrency coordinator, preventing TOCTOU duplicate creation races on Apache Doris.
func (s *Store) ConditionalCreateResource(ctx context.Context, input store.ResourceInput, condParams store.SearchParams) (*store.ResourceRecord, bool, error) {
	txMu := s.tenantTxMu(input.TenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(input.TenantID, input.ResType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "cond:"+input.TenantID+":"+input.ResType)
	if err != nil {
		return nil, false, err
	}
	defer rel()

	return s.conditionalCreateUnlocked(ctx, input, condParams)
}

func (s *Store) conditionalCreateUnlocked(ctx context.Context, input store.ResourceInput, condParams store.SearchParams) (*store.ResourceRecord, bool, error) {
	sr, err := s.Search(ctx, condParams)
	if err != nil {
		return nil, false, err
	}
	if sr.Total > 1 {
		return nil, false, fmt.Errorf("%w: If-None-Exist matched %d existing %s resources", store.ErrPreconditionFailed, sr.Total, input.ResType)
	}
	if sr.Total == 1 && len(sr.Matches) == 1 {
		rec, err := s.ReadResourceWithMeta(ctx, input.TenantID, input.ResType, sr.Matches[0].ResID)
		if err != nil {
			return nil, false, err
		}
		return rec, false, nil
	}
	rec, err := s.writeUnlocked(ctx, input)
	if err != nil {
		return nil, false, err
	}
	return rec, true, nil
}

// ConditionalUpdateResource evaluates a conditional search query under the concurrency coordinator.
func (s *Store) ConditionalUpdateResource(
	ctx context.Context,
	tenantID, resType string,
	condParams store.SearchParams,
	buildInput func(matchedID string, isExisting bool) (store.ResourceInput, error),
) (*store.ResourceRecord, error) {
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(tenantID, resType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "cond:"+tenantID+":"+resType)
	if err != nil {
		return nil, err
	}
	defer rel()

	return s.conditionalUpdateUnlocked(ctx, resType, condParams, buildInput)
}

func (s *Store) conditionalUpdateUnlocked(
	ctx context.Context,
	resType string,
	condParams store.SearchParams,
	buildInput func(matchedID string, isExisting bool) (store.ResourceInput, error),
) (*store.ResourceRecord, error) {
	condParams.Count = 2
	condParams.Offset = 0
	sr, err := s.Search(ctx, condParams)
	if err != nil {
		return nil, err
	}
	if sr.Total > 1 {
		return nil, fmt.Errorf("%w: conditional update matched %d existing %s resources", store.ErrPreconditionFailed, sr.Total, resType)
	}
	matchedID := ""
	isExisting := false
	if sr.Total == 1 && len(sr.Matches) == 1 {
		matchedID = sr.Matches[0].ResID
		isExisting = true
	}
	input, err := buildInput(matchedID, isExisting)
	if err != nil {
		return nil, err
	}
	return s.writeUnlocked(ctx, input)
}

// ConditionalDeleteResource evaluates a single-match conditional delete.
func (s *Store) ConditionalDeleteResource(
	ctx context.Context,
	tenantID, resType string,
	condParams store.SearchParams,
	verifyMatch func(matchedID string) error,
) (*store.ResourceRecord, error) {
	recs, err := s.ConditionalDeleteResources(ctx, tenantID, resType, condParams, 1, verifyMatch)
	if err != nil {
		return nil, err
	}
	if len(recs) == 0 {
		return nil, nil
	}
	return &recs[0], nil
}

// ConditionalDeleteResources evaluates a conditional delete under the concurrency coordinator.
func (s *Store) ConditionalDeleteResources(
	ctx context.Context,
	tenantID, resType string,
	condParams store.SearchParams,
	maxCount int,
	verifyMatch func(matchedID string) error,
) ([]store.ResourceRecord, error) {
	txMu := s.tenantTxMu(tenantID)
	txMu.RLock()
	defer txMu.RUnlock()
	unlock := s.lockTenantResourceType(tenantID, resType)
	defer unlock()
	rel, err := s.acquireRowLock(ctx, "cond:"+tenantID+":"+resType)
	if err != nil {
		return nil, err
	}
	defer rel()

	if maxCount <= 1 {
		condParams.Count = 2
	} else {
		condParams.Count = maxCount
	}
	condParams.Offset = 0
	sr, err := s.Search(ctx, condParams)
	if err != nil {
		return nil, err
	}
	if maxCount <= 1 && sr.Total > 1 {
		return nil, fmt.Errorf("%w: conditional delete matched %d existing %s resources", store.ErrPreconditionFailed, sr.Total, resType)
	}
	if sr.Total == 0 || len(sr.Matches) == 0 {
		if condParams.ExpectedVersion > 0 {
			return nil, fmt.Errorf("%w: conditional delete matched 0 resources (expected version %d)", store.ErrVersionConflict, condParams.ExpectedVersion)
		}
		return nil, nil
	}

	var deleted []store.ResourceRecord
	for _, m := range sr.Matches {
		if verifyMatch != nil {
			if err := verifyMatch(m.ResID); err != nil {
				return nil, err
			}
		}
		rec, err := s.deleteUnlocked(ctx, tenantID, resType, m.ResID, condParams.ExpectedVersion)
		if err != nil {
			return nil, err
		}
		if rec != nil {
			deleted = append(deleted, *rec)
		}
	}
	return deleted, nil
}

// ExecuteTransactionBundle executes a sequence of Bundle operations with a snapshot-based
// compensating rollback log so failed transactions cleanly restore prior state on Doris.
func (s *Store) ExecuteTransactionBundle(ctx context.Context, ops []store.BundleOperation) ([]store.BundleOpResult, error) {
	if len(ops) == 0 {
		return []store.BundleOpResult{}, nil
	}
	tenantID := ops[0].Input.TenantID
	for _, op := range ops {
		if op.Input.TenantID != tenantID {
			return nil, store.ErrCrossTenantBatch
		}
	}

	txMu := s.tenantTxMu(tenantID)
	txMu.Lock()
	defer txMu.Unlock()
	rel, err := s.acquireRowLock(ctx, "tx:"+tenantID)
	if err != nil {
		return nil, err
	}
	defer rel()
	if s.DirectSQL() {
		return s.executeTransactionBundleSQL(ctx, ops)
	}

	// Capture state snapshot for compensating rollback on failure
	s.mu.RLock()
	snapResources := make(map[string]storedEntry, len(s.resources))
	for k, v := range s.resources {
		snapResources[k] = v
	}
	snapHistory := make(map[string][]store.ResourceRecord, len(s.history))
	for k, v := range s.history {
		cp := make([]store.ResourceRecord, len(v))
		copy(cp, v)
		snapHistory[k] = cp
	}
	s.mu.RUnlock()

	rollback := func() {
		s.mu.Lock()
		currentResources := s.resources
		s.resources = snapResources
		s.history = snapHistory
		s.mu.Unlock()

		for k, cur := range currentResources {
			if cur.stub.tenantID == "" {
				continue
			}
			histTbl, _ := s.tenantTableRef(ctx, cur.stub.tenantID, "fhir_resource_history")
			extTbl, _ := s.tenantTableRef(ctx, cur.stub.tenantID, "fhir_extension")
			elemTbl, _ := s.tenantTableRef(ctx, cur.stub.tenantID, "fhir_resource_element")
			primTblName, isCore := ResolveTableForResourceType(cur.stub.resType)
			primTbl, _ := s.tenantTableRef(ctx, cur.stub.tenantID, primTblName)

			prev, hadPrev := snapResources[k]
			if !hadPrev {
				if isCore {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), cur.stub.tenantID, cur.stub.resID)
				} else {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), cur.stub.tenantID, cur.stub.resType, cur.stub.resID)
				}
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, histTbl), cur.stub.tenantID, cur.stub.resType, cur.stub.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, extTbl), cur.stub.tenantID, cur.stub.resType, cur.stub.resID)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, elemTbl), cur.stub.tenantID, cur.stub.resType, cur.stub.resID)
				continue
			}
			if cur.stub.resVersion != prev.stub.resVersion || cur.stub.isDeleted != prev.stub.isDeleted {
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version > ?`, histTbl), prev.stub.tenantID, prev.stub.resType, prev.stub.resID, prev.stub.resVersion)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version > ?`, extTbl), prev.stub.tenantID, prev.stub.resType, prev.stub.resID, prev.stub.resVersion)
				_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ? AND res_version > ?`, elemTbl), prev.stub.tenantID, prev.stub.resType, prev.stub.resID, prev.stub.resVersion)
				if isCore {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_id = ?`, primTbl), prev.stub.tenantID, prev.stub.resID)
				} else {
					_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = ? AND res_type = ? AND res_id = ?`, primTbl), prev.stub.tenantID, prev.stub.resType, prev.stub.resID)
				}
				if prev.encoded != nil {
					_ = s.flushEncodedBatchSQL(ctx, prev.stub.tenantID, []*EncodedResource{prev.encoded})
				}
			}
		}
	}

	results := make([]store.BundleOpResult, 0, len(ops))
	for i, op := range ops {
		if op.OpType == store.BundleOpDelete || strings.EqualFold(op.Method, "DELETE") {
			targetID := op.Input.ResID
			if op.ConditionalParams != nil {
				condParams := *op.ConditionalParams
				condParams.Count = 2
				condParams.Offset = 0
				sr, err := s.Search(ctx, condParams)
				if err != nil {
					rollback()
					return nil, fmt.Errorf("entry[%d] conditional delete search %s: %w", i, op.Input.ResType, err)
				}
				if sr.Total > 1 {
					rollback()
					return nil, fmt.Errorf("entry[%d] conditional delete %s: %w: matched %d existing resources", i, op.Input.ResType, store.ErrPreconditionFailed, sr.Total)
				}
				if sr.Total == 0 || len(sr.Matches) == 0 {
					if op.Input.ExpectedVersion > 0 {
						rollback()
						return nil, fmt.Errorf("entry[%d] conditional delete %s: %w: resource does not exist (expected version %d)", i, op.Input.ResType, store.ErrVersionConflict, op.Input.ExpectedVersion)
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
						return nil, fmt.Errorf("entry[%d] conditional delete %s/%s: %w", i, op.Input.ResType, targetID, err)
					}
				}
			}
			rec, err := s.deleteUnlocked(ctx, op.Input.TenantID, op.Input.ResType, targetID, op.Input.ExpectedVersion)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				rollback()
				return nil, fmt.Errorf("entry[%d] delete %s/%s: %w", i, op.Input.ResType, targetID, err)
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
			rec, created, err := s.conditionalCreateUnlocked(ctx, op.Input, *op.IfNoneExist)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional create %s: %w", i, op.Input.ResType, err)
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
			rec, err := s.conditionalUpdateUnlocked(ctx, op.Input.ResType, *op.ConditionalParams, op.BuildWriteInput)
			if err != nil {
				rollback()
				return nil, fmt.Errorf("entry[%d] conditional update %s: %w", i, op.Input.ResType, err)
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
			return nil, fmt.Errorf("entry[%d] resource %s/%s: %w", i, writeInput.ResType, writeInput.ResID, store.ErrNoTenant)
		}
		rec, err := s.writeUnlocked(ctx, writeInput)
		if err != nil {
			rollback()
			return nil, fmt.Errorf("entry[%d] resource %s/%s: %w", i, writeInput.ResType, writeInput.ResID, err)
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
