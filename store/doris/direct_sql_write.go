package doris

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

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
	canonicalAPID, _, err := s.resolveCanonicalPatientIDForInputSQL(ctx, input.TenantID, input.ResType, input.ResID, input.ResourceProto, input.SearchIndexes)
	if err != nil {
		return nil, fmt.Errorf("doris resolve canonical patient id: %w", err)
	}

	enc, err := EncodeResourceToDoris(input, int(newVersion), now, false, "ACTIVE", canonicalAPID, prevOrigin, newPubGen)
	if err != nil {
		return nil, err
	}

	if exists && curStub != nil && !curStub.isDeleted {
		if err := s.archiveCoreStubToElementsSQL(ctx, input.TenantID, *curStub, newPubGen); err != nil {
			return nil, fmt.Errorf("doris archive history elements: %w", err)
		}
	}
	if err := s.flushEncodedBatchSQL(ctx, input.TenantID, []*EncodedResource{enc}); err != nil {
		return nil, err
	}
	// Tombstone old patient_id bucket AFTER flush succeeds (prevents vanishing on flush error).
	if exists && curStub != nil && prevPatID != "" && prevPatID != enc.PatientID {
		if err := s.persistAPIDChangeTombstoneSQL(ctx, input.TenantID, *curStub, newVersion, now, newPubGen); err != nil {
			return nil, fmt.Errorf("doris apid change tombstone: %w", err)
		}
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
	changedPrev := make(map[string]rowStub)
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
				var apidErr error
				canonicalAPID, _, apidErr = s.resolveCanonicalPatientIDForInputSQL(ctx, in.TenantID, in.ResType, in.ResID, in.ResourceProto, in.SearchIndexes)
				if apidErr != nil {
					return apidErr
				}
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
		if exists && prevPatID != "" && prevPatID != enc.PatientID {
			if _, seen := changedPrev[key]; !seen {
				changedPrev[key] = prevStub
			}
		}
		existingStubs[key] = stubFromEncodedResource(enc)
		encoded = append(encoded, enc)
	}
	if err := s.flushEncodedBatchSQL(ctx, tenantID, encoded); err != nil {
		return err
	}
	for key, prevStub := range changedPrev {
		cur := existingStubs[key]
		if cur.patientID != "" && cur.patientID != prevStub.patientID {
			if err := s.persistAPIDChangeTombstoneSQL(ctx, tenantID, prevStub, cur.resVersion, now, cur.publicationGeneration); err != nil {
				return err
			}
		}
	}
	return nil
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
