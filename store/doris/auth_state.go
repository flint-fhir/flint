package doris

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"time"

	"github.com/flint-fhir/flint/store"
)

// WriteAuditEvent persists a HIPAA / ONC AuditRecord to Doris.
func (s *Store) WriteAuditEvent(ctx context.Context, rec store.AuditRecord) error {
	if rec.Recorded.IsZero() {
		rec.Recorded = time.Now().UTC()
	}
	if rec.AgentSubject == "" {
		rec.AgentSubject = "anonymous"
	}
	outcomeDesc := store.EncodeAuditOutcomeDesc(rec)
	store.HydrateAuditOutcomeMetadata(&rec)
	if !s.DirectSQL() {
		s.mu.Lock()
		s.audits[rec.TenantID] = append(s.audits[rec.TenantID], rec)
		s.mu.Unlock()
	}

	if s.auditBuf != nil && s.auditBuf.enqueue(auditRecordToRow(rec, outcomeDesc)) {
		return nil
	}

	auditTbl, err := s.tenantTableRef(ctx, rec.TenantID, "fhir_audit_event")
	if err != nil {
		return err
	}
	stmt := fmt.Sprintf(`INSERT INTO %s (tenant_id, audit_id, recorded, action, subtype_code, outcome, outcome_desc, http_method, http_status, request_uri, agent_subject, agent_patient, client_ip, entity_type, entity_id, entity_version, trace_id, span_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, auditTbl)
	return s.execDorisSQL(ctx, stmt,
		rec.TenantID, rec.AuditID, rec.Recorded, rec.Action, rec.SubtypeCode, rec.Outcome, outcomeDesc,
		rec.HTTPMethod, rec.HTTPStatus, rec.RequestURI, rec.AgentSubject, rec.AgentPatient,
		rec.ClientIP, rec.EntityType, rec.EntityID, rec.EntityVersion, rec.TraceID, rec.SpanID,
	)
}

// ReadAuditEvent reads a single AuditRecord by (tenant_id, audit_id).
func (s *Store) ReadAuditEvent(ctx context.Context, tenantID, auditID string) (*store.AuditRecord, error) {
	if s.DirectSQL() {
		if s.auditBuf != nil {
			if err := s.auditBuf.flush(ctx); err != nil {
				return nil, err
			}
		}
		return s.readAuditEventSQL(ctx, tenantID, auditID)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, rec := range s.audits[tenantID] {
		if rec.AuditID == auditID {
			cp := rec
			return &cp, nil
		}
	}
	return nil, store.ErrNotFound
}

// QueryAuditEvents searches persisted AuditRecords ordered by recorded descending.
func (s *Store) QueryAuditEvents(ctx context.Context, params store.AuditQueryParams) ([]store.AuditRecord, int, error) {
	if s.DirectSQL() {
		if s.auditBuf != nil {
			if err := s.auditBuf.flush(ctx); err != nil {
				return nil, 0, err
			}
		}
		return s.queryAuditEventsSQL(ctx, params)
	}
	s.mu.RLock()
	var matched []store.AuditRecord
	for _, rec := range s.audits[params.TenantID] {
		if params.Action != "" && rec.Action != params.Action {
			continue
		}
		if params.SubtypeCode != "" && rec.SubtypeCode != params.SubtypeCode {
			continue
		}
		if params.Outcome != "" && rec.Outcome != params.Outcome {
			continue
		}
		if params.AgentSubject != "" && rec.AgentSubject != params.AgentSubject {
			continue
		}
		if params.AgentPatient != "" && rec.AgentPatient != params.AgentPatient {
			continue
		}
		if params.EntityType != "" && rec.EntityType != params.EntityType {
			continue
		}
		if params.EntityID != "" && rec.EntityID != params.EntityID {
			continue
		}
		matched = append(matched, rec)
	}
	s.mu.RUnlock()

	sort.Slice(matched, func(i, j int) bool {
		if !matched[i].Recorded.Equal(matched[j].Recorded) {
			return matched[i].Recorded.After(matched[j].Recorded)
		}
		return matched[i].AuditID > matched[j].AuditID
	})
	total := len(matched)
	count := params.Count
	if count <= 0 {
		count = 100
	}
	offset := max(params.Offset, 0)
	if offset >= total {
		return []store.AuditRecord{}, total, nil
	}
	return matched[offset:min(offset+count, total)], total, nil
}

func hashToken(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// SaveAuthCode stores an OAuth2 authorization code.
func (s *Store) SaveAuthCode(ctx context.Context, rawCode string, rec store.OAuthAuthCodeRecord) error {
	if rawCode == "" {
		return nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.saveAuthCodeSQL(ctx, rawCode, rec)
	}
	s.mu.Lock()
	s.authCodes[hashToken(rawCode)] = rec
	s.mu.Unlock()
	return nil
}

// ConsumeAuthCode atomically consumes an unexpired OAuth2 authorization code.
func (s *Store) ConsumeAuthCode(ctx context.Context, rawCode string) (store.OAuthAuthCodeRecord, bool, error) {
	if rawCode == "" {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.consumeAuthCodeSQL(ctx, rawCode)
	}
	h := hashToken(rawCode)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.authCodes[h]
	if !ok {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	delete(s.authCodes, h)
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	return rec, true, nil
}

// SaveRefreshToken stores an OAuth2 refresh token.
func (s *Store) SaveRefreshToken(ctx context.Context, rawToken string, rec store.OAuthRefreshTokenRecord) error {
	if rawToken == "" {
		return nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.saveRefreshTokenSQL(ctx, rawToken, rec)
	}
	s.mu.Lock()
	s.refreshTokens[hashToken(rawToken)] = rec
	s.mu.Unlock()
	return nil
}

// PeekRefreshToken looks up an unexpired OAuth2 refresh token without consuming it.
func (s *Store) PeekRefreshToken(ctx context.Context, rawToken string) (store.OAuthRefreshTokenRecord, bool, error) {
	if rawToken == "" {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.peekRefreshTokenSQL(ctx, rawToken)
	}
	h := hashToken(rawToken)
	s.mu.RLock()
	rec, ok := s.refreshTokens[h]
	s.mu.RUnlock()
	if !ok {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	return rec, true, nil
}

// ConsumeRefreshToken atomically consumes an unexpired OAuth2 refresh token.
func (s *Store) ConsumeRefreshToken(ctx context.Context, rawToken string) (store.OAuthRefreshTokenRecord, bool, error) {
	if rawToken == "" {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.consumeRefreshTokenSQL(ctx, rawToken)
	}
	h := hashToken(rawToken)
	s.mu.Lock()
	defer s.mu.Unlock()
	rec, ok := s.refreshTokens[h]
	if !ok {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	delete(s.refreshTokens, h)
	if !rec.ExpiresAt.IsZero() && time.Now().UTC().After(rec.ExpiresAt) {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	return rec, true, nil
}

// RevokeToken records an OAuth2 token revocation.
func (s *Store) RevokeToken(ctx context.Context, rawToken string, ttl time.Duration) error {
	if rawToken == "" {
		return nil
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.revokeTokenSQL(ctx, rawToken, ttl)
	}
	h := hashToken(rawToken)
	s.mu.Lock()
	delete(s.refreshTokens, h)
	s.revokedTokens[h] = time.Now().UTC().Add(ttl)
	s.mu.Unlock()
	return nil
}

// IsTokenRevoked checks whether rawToken has been revoked.
func (s *Store) IsTokenRevoked(ctx context.Context, rawToken string) (bool, error) {
	if rawToken == "" {
		return false, nil
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.isTokenRevokedSQL(ctx, rawToken)
	}
	h := hashToken(rawToken)
	s.mu.RLock()
	exp, ok := s.revokedTokens[h]
	s.mu.RUnlock()
	if !ok {
		return false, nil
	}
	return time.Now().UTC().Before(exp), nil
}

// ClaimNonce atomically claims a single-use cryptographic replay nonce.
func (s *Store) ClaimNonce(ctx context.Context, nonceKey string, ttl time.Duration) (bool, error) {
	if nonceKey == "" {
		return false, nil
	}
	if ttl <= 0 {
		ttl = 10 * time.Minute
	}
	if s.DirectSQL() || s.clusterState != nil {
		return s.claimNonceSQL(ctx, nonceKey, ttl)
	}
	rel, err := s.acquireRowLock(ctx, "nonce:"+nonceKey)
	if err != nil {
		return false, err
	}
	defer rel()
	h := hashToken("nonce:" + nonceKey)
	now := time.Now().UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	if exp, ok := s.revokedTokens[h]; ok && now.Before(exp) {
		return false, nil
	}
	s.revokedTokens[h] = now.Add(ttl)
	return true, nil
}

func cloneDorisClusterState(rec store.ClusterStateRecord) store.ClusterStateRecord {
	cp := rec
	if rec.Value != nil {
		cp.Value = append([]byte(nil), rec.Value...)
	}
	if rec.ExpiresAt != nil {
		t := rec.ExpiresAt.UTC()
		cp.ExpiresAt = &t
	}
	return cp
}

func isDorisClusterStateExpired(rec store.ClusterStateRecord, now time.Time) bool {
	return rec.ExpiresAt != nil && !rec.ExpiresAt.IsZero() && !rec.ExpiresAt.After(now)
}

func dorisClusterStateKey(namespace, key string) string {
	return namespace + "|" + key
}

// GetOrCreateClusterSecret retrieves or initializes a cluster-wide secret in Doris.
func (s *Store) GetOrCreateClusterSecret(ctx context.Context, key string, generate func() ([]byte, error)) ([]byte, error) {
	if key == "" {
		if generate != nil {
			return generate()
		}
		return nil, nil
	}
	if s.DirectSQL() {
		return s.getOrCreateClusterSecretSQL(ctx, key, generate)
	}
	rel, err := s.acquireRowLock(ctx, "secret:"+key)
	if err != nil {
		return nil, err
	}
	defer rel()
	s.mu.RLock()
	if existing, ok := s.clusterSecrets[key]; ok && len(existing) > 0 {
		cp := append([]byte(nil), existing...)
		s.mu.RUnlock()
		return cp, nil
	}
	s.mu.RUnlock()

	if generate == nil {
		return nil, store.ErrNotFound
	}
	genBytes, err := generate()
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	if existing, ok := s.clusterSecrets[key]; ok && len(existing) > 0 {
		cp := append([]byte(nil), existing...)
		s.mu.Unlock()
		return cp, nil
	}
	stored := append([]byte(nil), genBytes...)
	s.clusterSecrets[key] = stored
	s.mu.Unlock()

	secretTbl, err := s.clusterTableRef("fhir_cluster_secret")
	if err != nil {
		return nil, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (secret_key, secret_bytes_hex, created_at) VALUES (?, ?, ?)`, secretTbl),
		key, hex.EncodeToString(stored), time.Now().UTC())
	return append([]byte(nil), stored...), nil
}

// PutClusterState upserts a versioned cluster state entry in Doris (or configured ClusterStateBackend).
func (s *Store) PutClusterState(ctx context.Context, rec store.ClusterStateRecord) (store.ClusterStateRecord, error) {
	if rec.Namespace == "" || rec.Key == "" {
		return rec, nil
	}
	if s.clusterState != nil {
		return s.clusterState.PutClusterState(ctx, rec)
	}
	if s.DirectSQL() {
		return s.putClusterStateSQL(ctx, rec)
	}
	rel, err := s.acquireRowLock(ctx, "cs:"+rec.Namespace+":"+rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	defer rel()
	now := time.Now().UTC()
	mapKey := dorisClusterStateKey(rec.Namespace, rec.Key)

	s.mu.Lock()
	ver := int64(1)
	if prev, ok := s.clusterStates[mapKey]; ok {
		ver = prev.Version + 1
	}
	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = ver
	stored.UpdatedAt = now
	s.clusterStates[mapKey] = stored
	s.mu.Unlock()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return store.ClusterStateRecord{}, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, csTbl),
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, hex.EncodeToString(stored.Value), stored.Version, nullableTimeArg(stored.ExpiresAt), stored.UpdatedAt)
	return cloneDorisClusterState(stored), nil
}

// GetClusterState retrieves an unexpired cluster state entry by (namespace, key).
func (s *Store) GetClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || key == "" {
		return nil, false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.GetClusterState(ctx, namespace, key)
	}
	if s.DirectSQL() {
		return s.getClusterStateSQL(ctx, namespace, key)
	}
	now := time.Now().UTC()
	s.mu.RLock()
	rec, ok := s.clusterStates[dorisClusterStateKey(namespace, key)]
	s.mu.RUnlock()
	if !ok || isDorisClusterStateExpired(rec, now) {
		return nil, false, nil
	}
	cp := cloneDorisClusterState(rec)
	return &cp, true, nil
}

// GetClusterStateBySecondary retrieves the latest unexpired cluster state entry by (namespace, secondaryKey).
func (s *Store) GetClusterStateBySecondary(ctx context.Context, namespace, secondaryKey string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || secondaryKey == "" {
		return nil, false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.GetClusterStateBySecondary(ctx, namespace, secondaryKey)
	}
	if s.DirectSQL() {
		return s.getClusterStateBySecondarySQL(ctx, namespace, secondaryKey)
	}
	now := time.Now().UTC()
	var best *store.ClusterStateRecord
	s.mu.RLock()
	for _, rec := range s.clusterStates {
		if rec.Namespace != namespace || rec.SecondaryKey != secondaryKey || isDorisClusterStateExpired(rec, now) {
			continue
		}
		if best == nil || rec.UpdatedAt.After(best.UpdatedAt) || (rec.UpdatedAt.Equal(best.UpdatedAt) && rec.Key < best.Key) {
			cp := cloneDorisClusterState(rec)
			best = &cp
		}
	}
	s.mu.RUnlock()
	if best == nil {
		return nil, false, nil
	}
	return best, true, nil
}

// CompareAndSwapClusterState atomically inserts (when expectedVersion == 0) or updates
// (when current version == expectedVersion) an unexpired cluster state entry.
func (s *Store) CompareAndSwapClusterState(ctx context.Context, expectedVersion int64, rec store.ClusterStateRecord) (store.ClusterStateRecord, bool, error) {
	if rec.Namespace == "" || rec.Key == "" {
		return store.ClusterStateRecord{}, false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.CompareAndSwapClusterState(ctx, expectedVersion, rec)
	}
	if s.DirectSQL() {
		return s.compareAndSwapClusterStateSQL(ctx, expectedVersion, rec)
	}
	rel, err := s.acquireRowLock(ctx, "cs:"+rec.Namespace+":"+rec.Key)
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	defer rel()
	now := time.Now().UTC()
	mapKey := dorisClusterStateKey(rec.Namespace, rec.Key)

	s.mu.Lock()
	existing, exists := s.clusterStates[mapKey]
	if exists && isDorisClusterStateExpired(existing, now) {
		delete(s.clusterStates, mapKey)
		exists = false
	}
	if expectedVersion == 0 {
		if exists {
			s.mu.Unlock()
			return store.ClusterStateRecord{}, false, nil
		}
	} else {
		if !exists || existing.Version != expectedVersion {
			s.mu.Unlock()
			return store.ClusterStateRecord{}, false, nil
		}
	}
	stored := cloneDorisClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = expectedVersion + 1
	stored.UpdatedAt = now
	s.clusterStates[mapKey] = stored
	s.mu.Unlock()

	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return store.ClusterStateRecord{}, false, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`INSERT INTO %s (namespace, state_key, tenant_id, secondary_key, value_hex, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, csTbl),
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, hex.EncodeToString(stored.Value), stored.Version, nullableTimeArg(stored.ExpiresAt), stored.UpdatedAt)
	return cloneDorisClusterState(stored), true, nil
}

// ConsumeClusterState atomically deletes and returns an unexpired cluster state entry.
func (s *Store) ConsumeClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || key == "" {
		return nil, false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.ConsumeClusterState(ctx, namespace, key)
	}
	if s.DirectSQL() {
		return s.consumeClusterStateSQL(ctx, namespace, key)
	}
	rel, err := s.acquireRowLock(ctx, "cs:"+namespace+":"+key)
	if err != nil {
		return nil, false, err
	}
	defer rel()
	now := time.Now().UTC()
	mapKey := dorisClusterStateKey(namespace, key)
	s.mu.Lock()
	rec, ok := s.clusterStates[mapKey]
	if ok {
		delete(s.clusterStates, mapKey)
	}
	s.mu.Unlock()
	if !ok || isDorisClusterStateExpired(rec, now) {
		return nil, false, nil
	}
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return nil, false, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE namespace = ? AND state_key = ?`, csTbl), namespace, key)
	cp := cloneDorisClusterState(rec)
	return &cp, true, nil
}

// DeleteClusterState deletes a cluster state entry by (namespace, key).
func (s *Store) DeleteClusterState(ctx context.Context, namespace, key string) (bool, error) {
	if namespace == "" || key == "" {
		return false, nil
	}
	if s.clusterState != nil {
		return s.clusterState.DeleteClusterState(ctx, namespace, key)
	}
	if s.DirectSQL() {
		return s.deleteClusterStateSQL(ctx, namespace, key)
	}
	mapKey := dorisClusterStateKey(namespace, key)
	s.mu.Lock()
	_, ok := s.clusterStates[mapKey]
	delete(s.clusterStates, mapKey)
	s.mu.Unlock()
	csTbl, err := s.clusterTableRef("fhir_cluster_state")
	if err != nil {
		return ok, err
	}
	_ = s.execDorisSQL(ctx, fmt.Sprintf(`DELETE FROM %s WHERE namespace = ? AND state_key = ?`, csTbl), namespace, key)
	return ok, nil
}

// ListClusterStates lists unexpired cluster state entries in namespace (optionally filtered by tenantID).
func (s *Store) ListClusterStates(ctx context.Context, namespace, tenantID string) ([]store.ClusterStateRecord, error) {
	if namespace == "" {
		return nil, nil
	}
	if s.clusterState != nil {
		return s.clusterState.ListClusterStates(ctx, namespace, tenantID)
	}
	if s.DirectSQL() {
		return s.listClusterStatesSQL(ctx, namespace, tenantID)
	}
	now := time.Now().UTC()
	var out []store.ClusterStateRecord
	s.mu.RLock()
	for _, rec := range s.clusterStates {
		if rec.Namespace != namespace || isDorisClusterStateExpired(rec, now) {
			continue
		}
		if tenantID != "" && rec.TenantID != tenantID {
			continue
		}
		out = append(out, cloneDorisClusterState(rec))
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out, nil
}
