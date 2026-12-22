package store

import (
	"context"
	"fmt"
	"strings"
	"time"
)

// Search executes FHIR R4 search queries against the primary operational store.
func (h *HybridStore) Search(ctx context.Context, params SearchParams) (*SearchResults, error) {
	return h.primary.Search(ctx, params)
}

// PatientEverything assembles a Patient compartment bundle from the primary store.
func (h *HybridStore) PatientEverything(ctx context.Context, params PatientEverythingParams) (*SearchResults, error) {
	return h.primary.PatientEverything(ctx, params)
}

// EncounterEverything assembles an Encounter compartment bundle from the primary store.
func (h *HybridStore) EncounterEverything(ctx context.Context, params EncounterEverythingParams) (*SearchResults, error) {
	return h.primary.EncounterEverything(ctx, params)
}

// GroupEverything assembles a Group cohort bundle from the primary store.
func (h *HybridStore) GroupEverything(ctx context.Context, params GroupEverythingParams) (*SearchResults, error) {
	return h.primary.GroupEverything(ctx, params)
}

// BelongsToPatientCompartment checks compartment membership on the primary store.
func (h *HybridStore) BelongsToPatientCompartment(ctx context.Context, tenantID, resType, resID, patientID string) (bool, error) {
	return h.primary.BelongsToPatientCompartment(ctx, tenantID, resType, resID, patientID)
}

// SearchPatientMatchCandidates searches MPI patient candidates on the primary store.
func (h *HybridStore) SearchPatientMatchCandidates(ctx context.Context, params PatientMatchCandidateParams) ([]SearchResult, error) {
	return h.primary.SearchPatientMatchCandidates(ctx, params)
}

// ResourceGraph traverses GraphDefinition links on the primary store.
func (h *HybridStore) ResourceGraph(ctx context.Context, params ResourceGraphParams) (*SearchResults, error) {
	return h.primary.ResourceGraph(ctx, params)
}

// AggregateMeta aggregates profiles, security labels, and tags on the primary store.
func (h *HybridStore) AggregateMeta(ctx context.Context, tenantID, resType string) (*AggregatedMeta, error) {
	return h.primary.AggregateMeta(ctx, tenantID, resType)
}

// ExportResources exports resources from the analytical replica if available, otherwise from the primary store.
func (h *HybridStore) ExportResources(ctx context.Context, params ExportParams) ([]SearchResult, error) {
	if !IsNil(h.replica) {
		return h.replica.ExportResources(ctx, params)
	}
	return h.primary.ExportResources(ctx, params)
}

// StreamExportResources streams export resources from the analytical replica if available.
func (h *HybridStore) StreamExportResources(ctx context.Context, params ExportParams, emit func(SearchResult) error) error {
	if h.analytical != nil {
		return h.analytical.StreamAnalyticalExport(ctx, params, emit)
	}
	return h.primary.StreamExportResources(ctx, params, emit)
}

// SaveExportJob persists a bulk export job record on the primary store and replica.
func (h *HybridStore) SaveExportJob(ctx context.Context, job ExportJobRecord) error {
	if err := h.primary.SaveExportJob(ctx, job); err != nil {
		return err
	}
	if !IsNil(h.replica) {
		_ = h.replica.SaveExportJob(ctx, job)
	}
	return nil
}

// GetExportJob retrieves a bulk export job record from the primary store.
func (h *HybridStore) GetExportJob(ctx context.Context, tenantID, jobID string) (*ExportJobRecord, error) {
	return h.primary.GetExportJob(ctx, tenantID, jobID)
}

// DeleteExportJob deletes a bulk export job record from both primary and replica stores.
func (h *HybridStore) DeleteExportJob(ctx context.Context, tenantID, jobID string) (bool, error) {
	deleted, err := h.primary.DeleteExportJob(ctx, tenantID, jobID)
	if err != nil {
		return false, err
	}
	if !IsNil(h.replica) {
		_, _ = h.replica.DeleteExportJob(ctx, tenantID, jobID)
	}
	return deleted, nil
}

// WriteAuditEvent writes a security AuditEvent to the primary store and replicates to the analytical store.
func (h *HybridStore) WriteAuditEvent(ctx context.Context, rec AuditRecord) error {
	if err := h.primary.WriteAuditEvent(ctx, rec); err != nil {
		return err
	}
	if !IsNil(h.replica) {
		_ = h.replica.WriteAuditEvent(ctx, rec)
	}
	return nil
}

// ReadAuditEvent reads a security AuditEvent from the primary store.
func (h *HybridStore) ReadAuditEvent(ctx context.Context, tenantID, auditID string) (*AuditRecord, error) {
	return h.primary.ReadAuditEvent(ctx, tenantID, auditID)
}

// QueryAuditEvents queries security AuditEvents from the primary store.
func (h *HybridStore) QueryAuditEvents(ctx context.Context, params AuditQueryParams) ([]AuditRecord, int, error) {
	return h.primary.QueryAuditEvents(ctx, params)
}

// SaveAuthCode persists an OAuth2 authorization code on the primary store.
func (h *HybridStore) SaveAuthCode(ctx context.Context, rawCode string, rec OAuthAuthCodeRecord) error {
	return h.primary.SaveAuthCode(ctx, rawCode, rec)
}

// ConsumeAuthCode atomically consumes an OAuth2 authorization code on the primary store.
func (h *HybridStore) ConsumeAuthCode(ctx context.Context, rawCode string) (OAuthAuthCodeRecord, bool, error) {
	return h.primary.ConsumeAuthCode(ctx, rawCode)
}

// SaveRefreshToken persists an OAuth2 refresh token on the primary store.
func (h *HybridStore) SaveRefreshToken(ctx context.Context, rawToken string, rec OAuthRefreshTokenRecord) error {
	return h.primary.SaveRefreshToken(ctx, rawToken, rec)
}

// PeekRefreshToken looks up an unexpired OAuth2 refresh token on the primary store without consuming it.
func (h *HybridStore) PeekRefreshToken(ctx context.Context, rawToken string) (OAuthRefreshTokenRecord, bool, error) {
	return h.primary.PeekRefreshToken(ctx, rawToken)
}

// ConsumeRefreshToken atomically consumes an OAuth2 refresh token on the primary store.
func (h *HybridStore) ConsumeRefreshToken(ctx context.Context, rawToken string) (OAuthRefreshTokenRecord, bool, error) {
	return h.primary.ConsumeRefreshToken(ctx, rawToken)
}

// RevokeToken records a revoked OAuth2 token on the primary store.
func (h *HybridStore) RevokeToken(ctx context.Context, rawToken string, ttl time.Duration) error {
	return h.primary.RevokeToken(ctx, rawToken, ttl)
}

// IsTokenRevoked checks whether an OAuth2 token is revoked on the primary store.
func (h *HybridStore) IsTokenRevoked(ctx context.Context, rawToken string) (bool, error) {
	return h.primary.IsTokenRevoked(ctx, rawToken)
}

// ClaimNonce atomically claims a replay-protection nonce on the primary store.
func (h *HybridStore) ClaimNonce(ctx context.Context, nonceKey string, ttl time.Duration) (bool, error) {
	return h.primary.ClaimNonce(ctx, nonceKey, ttl)
}

// GetOrCreateClusterSecret retrieves or initializes a cluster-wide secret on the primary store.
func (h *HybridStore) GetOrCreateClusterSecret(ctx context.Context, key string, generate func() ([]byte, error)) ([]byte, error) {
	return h.primary.GetOrCreateClusterSecret(ctx, key, generate)
}

// PutClusterState upserts a cluster state record on the primary store.
func (h *HybridStore) PutClusterState(ctx context.Context, rec ClusterStateRecord) (ClusterStateRecord, error) {
	return h.primary.PutClusterState(ctx, rec)
}

// GetClusterState reads an unexpired cluster state record from the primary store.
func (h *HybridStore) GetClusterState(ctx context.Context, namespace, key string) (*ClusterStateRecord, bool, error) {
	return h.primary.GetClusterState(ctx, namespace, key)
}

// GetClusterStateBySecondary reads an unexpired cluster state record by secondary key from the primary store.
func (h *HybridStore) GetClusterStateBySecondary(ctx context.Context, namespace, secondaryKey string) (*ClusterStateRecord, bool, error) {
	return h.primary.GetClusterStateBySecondary(ctx, namespace, secondaryKey)
}

// CompareAndSwapClusterState atomically updates a cluster state record at expectedVersion on the primary store.
func (h *HybridStore) CompareAndSwapClusterState(ctx context.Context, expectedVersion int64, rec ClusterStateRecord) (ClusterStateRecord, bool, error) {
	return h.primary.CompareAndSwapClusterState(ctx, expectedVersion, rec)
}

// ConsumeClusterState atomically deletes and returns an unexpired cluster state record on the primary store.
func (h *HybridStore) ConsumeClusterState(ctx context.Context, namespace, key string) (*ClusterStateRecord, bool, error) {
	return h.primary.ConsumeClusterState(ctx, namespace, key)
}

// DeleteClusterState deletes a cluster state record on the primary store.
func (h *HybridStore) DeleteClusterState(ctx context.Context, namespace, key string) (bool, error) {
	return h.primary.DeleteClusterState(ctx, namespace, key)
}

// ListClusterStates lists unexpired cluster state records from the primary store.
func (h *HybridStore) ListClusterStates(ctx context.Context, namespace, tenantID string) ([]ClusterStateRecord, error) {
	return h.primary.ListClusterStates(ctx, namespace, tenantID)
}

// BackendName returns the analytical backend identifier (e.g. "doris" or "sqlite").
func (h *HybridStore) BackendName() string {
	if h.analytical != nil {
		return strings.TrimSpace(h.analytical.BackendName())
	}
	return string(BackendPostgres)
}

// EvaluateObservationStats delegates statistical aggregation to the analytical store.
func (h *HybridStore) EvaluateObservationStats(ctx context.Context, params ObservationStatsParams) (*ObservationStatsResult, error) {
	if h.analytical != nil {
		return h.analytical.EvaluateObservationStats(ctx, params)
	}
	return &ObservationStatsResult{}, nil
}

// StreamAnalyticalExport delegates streaming bulk export to the analytical store.
func (h *HybridStore) StreamAnalyticalExport(ctx context.Context, params ExportParams, emit func(SearchResult) error) error {
	if h.analytical != nil {
		return h.analytical.StreamAnalyticalExport(ctx, params, emit)
	}
	return h.primary.StreamExportResources(ctx, params, emit)
}

// EvaluateCohortCounts delegates population cohort counts to the analytical store.
func (h *HybridStore) EvaluateCohortCounts(ctx context.Context, tenantID string, resourceTypes []string) (map[string]int, error) {
	if h.analytical != nil {
		return h.analytical.EvaluateCohortCounts(ctx, tenantID, resourceTypes)
	}
	return map[string]int{}, nil
}

// ReassignPatientRecords delegates patient compartment merge/unmerge to the primary
// store and/or analytical replica when they implement PatientReassigner.
func (h *HybridStore) ReassignPatientRecords(ctx context.Context, params PatientReassignParams) (PatientReassignResult, error) {
	if h == nil {
		return PatientReassignResult{}, fmt.Errorf("%w: hybrid store is nil", ErrNotImplemented)
	}
	pReassigner, pOK := h.primary.(PatientReassigner)
	if IsNil(pReassigner) {
		pOK = false
	}
	rReassigner, rOK := h.replica.(PatientReassigner)
	if IsNil(rReassigner) {
		rOK = false
	}
	if !pOK && !rOK {
		return PatientReassignResult{}, fmt.Errorf("%w: neither primary nor replica store implements PatientReassigner", ErrNotImplemented)
	}
	if pOK {
		res, err := pReassigner.ReassignPatientRecords(ctx, params)
		if err != nil {
			return res, err
		}
		if rOK {
			repRes, rErr := rReassigner.ReassignPatientRecords(ctx, params)
			h.recordWriteReplication(rErr, uint64(max(repRes.MovedRows, 0)))
		}
		return res, nil
	}
	return rReassigner.ReassignPatientRecords(ctx, params)
}

// RefreshAnalyticsMTMVs delegates analytical materialized view refreshes to the
// analytical replica (or primary if replica is nil). Non-Doris stores return an empty no-op.
func (h *HybridStore) RefreshAnalyticsMTMVs(ctx context.Context, tenantID string, views []string, force bool) (*RefreshAnalyticsViewsResult, error) {
	if h == nil {
		return &RefreshAnalyticsViewsResult{}, nil
	}
	if !IsNil(h.replica) {
		return h.replica.RefreshAnalyticsMTMVs(ctx, tenantID, views, force)
	}
	if !IsNil(h.primary) {
		return h.primary.RefreshAnalyticsMTMVs(ctx, tenantID, views, force)
	}
	return &RefreshAnalyticsViewsResult{}, nil
}
