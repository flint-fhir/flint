package doris

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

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
