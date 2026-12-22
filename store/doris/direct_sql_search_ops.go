package doris

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/flint-fhir/flint/store"
)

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
	if errors.Is(err, store.ErrNotFound) {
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
