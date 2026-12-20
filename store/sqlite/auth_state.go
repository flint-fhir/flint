package sqlite

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"time"

	"github.com/flint-fhir/flint/store"
)

// WriteAuditEvent persists a HIPAA / ONC AuditRecord to SQLite.
func (s *Store) WriteAuditEvent(ctx context.Context, rec store.AuditRecord) error {
	if rec.Recorded.IsZero() {
		rec.Recorded = time.Now().UTC()
	}
	if rec.AgentSubject == "" {
		rec.AgentSubject = "anonymous"
	}
	outcomeDesc := store.EncodeAuditOutcomeDesc(rec)
	store.HydrateAuditOutcomeMetadata(&rec)

	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncAuditsLocked(ctx)

	s.mu.Lock()
	s.audits[rec.TenantID] = append(s.audits[rec.TenantID], rec)
	s.mu.Unlock()

	stmt := `INSERT INTO fhir_audit_event (tenant_id, audit_id, recorded, action, subtype_code, outcome, outcome_desc, http_method, http_status, request_uri, agent_subject, agent_patient, client_ip, entity_type, entity_id, entity_version, trace_id, span_id) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (tenant_id, audit_id) DO NOTHING`
	if err := s.execSQLite(ctx, stmt,
		rec.TenantID, rec.AuditID, rec.Recorded.Format(time.RFC3339Nano), rec.Action, rec.SubtypeCode, rec.Outcome, outcomeDesc,
		rec.HTTPMethod, rec.HTTPStatus, rec.RequestURI, rec.AgentSubject, rec.AgentPatient,
		rec.ClientIP, rec.EntityType, rec.EntityID, rec.EntityVersion, rec.TraceID, rec.SpanID,
	); err != nil {
		return err
	}
	s.bumpAuditEpochLocked(ctx)
	return nil
}

// ReadAuditEvent reads a single AuditRecord by (tenant_id, audit_id).
func (s *Store) ReadAuditEvent(ctx context.Context, tenantID, auditID string) (*store.AuditRecord, error) {
	s.syncAuditsIfStale(ctx)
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
	s.syncAuditsIfStale(ctx)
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
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	h := hashToken(rawCode)
	s.mu.Lock()
	s.authCodes[h] = rec
	s.mu.Unlock()

	_ = s.execSQLite(ctx, `INSERT INTO fhir_oauth_auth_code (code_hash, client_id, redirect_uri, scope, code_challenge, code_challenge_method, patient_id, encounter_id, tenant_id, nonce, fhir_user, extra_claims_text, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (code_hash) DO UPDATE SET client_id = excluded.client_id, redirect_uri = excluded.redirect_uri, scope = excluded.scope, code_challenge = excluded.code_challenge, code_challenge_method = excluded.code_challenge_method, patient_id = excluded.patient_id, encounter_id = excluded.encounter_id, tenant_id = excluded.tenant_id, nonce = excluded.nonce, fhir_user = excluded.fhir_user, extra_claims_text = excluded.extra_claims_text, expires_at = excluded.expires_at`,
		h, rec.ClientID, rec.RedirectURI, rec.Scope, rec.CodeChallenge, rec.CodeChallengeMethod,
		rec.PatientID, rec.EncounterID, rec.TenantID, rec.Nonce, rec.FhirUser, rec.ExtraClaimsJSON, rec.ExpiresAt.UTC().Format(time.RFC3339Nano))
	s.bumpEpochLocked(ctx)
	return nil
}

// ConsumeAuthCode atomically consumes an unexpired OAuth2 authorization code.
func (s *Store) ConsumeAuthCode(ctx context.Context, rawCode string) (store.OAuthAuthCodeRecord, bool, error) {
	if rawCode == "" {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	h := hashToken(rawCode)
	s.mu.Lock()
	rec, ok := s.authCodes[h]
	if ok {
		delete(s.authCodes, h)
	}
	s.mu.Unlock()
	if !ok {
		return store.OAuthAuthCodeRecord{}, false, nil
	}
	_ = s.execSQLite(ctx, `DELETE FROM fhir_oauth_auth_code WHERE code_hash = ?`, h)
	s.bumpEpochLocked(ctx)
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
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	h := hashToken(rawToken)
	s.mu.Lock()
	s.refreshTokens[h] = rec
	s.mu.Unlock()

	_ = s.execSQLite(ctx, `INSERT INTO fhir_oauth_refresh_token (token_hash, subject, grant_id, client_id, tenant_id, patient_id, encounter_id, scope, nonce, fhir_user, extra_claims_text, expires_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (token_hash) DO UPDATE SET subject = excluded.subject, grant_id = excluded.grant_id, client_id = excluded.client_id, tenant_id = excluded.tenant_id, patient_id = excluded.patient_id, encounter_id = excluded.encounter_id, scope = excluded.scope, nonce = excluded.nonce, fhir_user = excluded.fhir_user, extra_claims_text = excluded.extra_claims_text, expires_at = excluded.expires_at`,
		h, rec.Subject, rec.GrantID, rec.ClientID, rec.TenantID, rec.PatientID, rec.EncounterID,
		rec.Scope, rec.Nonce, rec.FhirUser, rec.ExtraClaimsJSON, rec.ExpiresAt.UTC().Format(time.RFC3339Nano))
	s.bumpEpochLocked(ctx)
	return nil
}

// PeekRefreshToken looks up an unexpired OAuth2 refresh token without consuming it.
func (s *Store) PeekRefreshToken(ctx context.Context, rawToken string) (store.OAuthRefreshTokenRecord, bool, error) {
	if rawToken == "" {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	s.syncIfStale(ctx)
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
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	h := hashToken(rawToken)
	s.mu.Lock()
	rec, ok := s.refreshTokens[h]
	if ok {
		delete(s.refreshTokens, h)
	}
	s.mu.Unlock()
	if !ok {
		return store.OAuthRefreshTokenRecord{}, false, nil
	}
	_ = s.execSQLite(ctx, `DELETE FROM fhir_oauth_refresh_token WHERE token_hash = ?`, h)
	s.bumpEpochLocked(ctx)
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
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	h := hashToken(rawToken)
	exp := time.Now().UTC().Add(ttl)
	s.mu.Lock()
	delete(s.refreshTokens, h)
	s.revokedTokens[h] = exp
	s.mu.Unlock()

	_ = s.execSQLite(ctx, `DELETE FROM fhir_oauth_refresh_token WHERE token_hash = ?`, h)
	_ = s.execSQLite(ctx, `INSERT INTO fhir_oauth_revoked_token (token_hash, expires_at) VALUES (?, ?) ON CONFLICT (token_hash) DO UPDATE SET expires_at = excluded.expires_at`,
		h, exp.Format(time.RFC3339Nano))
	s.bumpEpochLocked(ctx)
	return nil
}

// IsTokenRevoked checks whether rawToken has been revoked.
func (s *Store) IsTokenRevoked(ctx context.Context, rawToken string) (bool, error) {
	if rawToken == "" {
		return false, nil
	}
	s.syncIfStale(ctx)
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
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	h := hashToken("nonce:" + nonceKey)
	now := time.Now().UTC()
	exp := now.Add(ttl)
	s.mu.Lock()
	if curExp, ok := s.revokedTokens[h]; ok && now.Before(curExp) {
		s.mu.Unlock()
		return false, nil
	}
	s.revokedTokens[h] = exp
	s.mu.Unlock()

	_ = s.execSQLite(ctx, `INSERT INTO fhir_oauth_revoked_token (token_hash, expires_at) VALUES (?, ?) ON CONFLICT (token_hash) DO UPDATE SET expires_at = excluded.expires_at`,
		h, exp.Format(time.RFC3339Nano))
	s.bumpEpochLocked(ctx)
	return true, nil
}

func cloneClusterState(rec store.ClusterStateRecord) store.ClusterStateRecord {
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

func isClusterStateExpired(rec store.ClusterStateRecord, now time.Time) bool {
	return rec.ExpiresAt != nil && !rec.ExpiresAt.IsZero() && !rec.ExpiresAt.After(now)
}

// GetOrCreateClusterSecret retrieves or initializes a cluster-wide secret in SQLite.
func (s *Store) GetOrCreateClusterSecret(ctx context.Context, key string, generate func() ([]byte, error)) ([]byte, error) {
	if key == "" {
		if generate != nil {
			return generate()
		}
		return nil, nil
	}
	s.syncIfStale(ctx)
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

	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	s.mu.Lock()
	if existing, ok := s.clusterSecrets[key]; ok && len(existing) > 0 {
		cp := append([]byte(nil), existing...)
		s.mu.Unlock()
		return cp, nil
	}
	stored := append([]byte(nil), genBytes...)
	s.clusterSecrets[key] = stored
	s.mu.Unlock()

	_ = s.execSQLite(ctx, `INSERT INTO fhir_cluster_secret (secret_key, secret_bytes, created_at) VALUES (?, ?, ?) ON CONFLICT (secret_key) DO NOTHING`,
		key, stored, time.Now().UTC().Format(time.RFC3339Nano))
	s.bumpEpochLocked(ctx)
	return append([]byte(nil), stored...), nil
}

func clusterStateMapKey(namespace, key string) string {
	return namespace + "|" + key
}

// PutClusterState upserts a versioned cluster state entry in SQLite.
func (s *Store) PutClusterState(ctx context.Context, rec store.ClusterStateRecord) (store.ClusterStateRecord, error) {
	if rec.Namespace == "" || rec.Key == "" {
		return rec, nil
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	now := time.Now().UTC()
	mapKey := clusterStateMapKey(rec.Namespace, rec.Key)

	s.mu.Lock()
	ver := int64(1)
	if prev, ok := s.clusterStates[mapKey]; ok {
		ver = prev.Version + 1
	}
	stored := cloneClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = ver
	stored.UpdatedAt = now
	s.clusterStates[mapKey] = stored
	s.mu.Unlock()

	var expStr any
	if stored.ExpiresAt != nil && !stored.ExpiresAt.IsZero() {
		expStr = stored.ExpiresAt.UTC().Format(time.RFC3339Nano)
	}
	_ = s.execSQLite(ctx, `INSERT INTO fhir_cluster_state (namespace, state_key, tenant_id, secondary_key, value_blob, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (namespace, state_key) DO UPDATE SET tenant_id = excluded.tenant_id, secondary_key = excluded.secondary_key, value_blob = excluded.value_blob, version = excluded.version, expires_at = excluded.expires_at, updated_at = excluded.updated_at`,
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, stored.Value, stored.Version, expStr, stored.UpdatedAt.Format(time.RFC3339Nano))
	s.bumpEpochLocked(ctx)
	return cloneClusterState(stored), nil
}

// GetClusterState retrieves an unexpired cluster state entry by (namespace, key).
func (s *Store) GetClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || key == "" {
		return nil, false, nil
	}
	s.syncIfStale(ctx)
	now := time.Now().UTC()
	s.mu.RLock()
	rec, ok := s.clusterStates[clusterStateMapKey(namespace, key)]
	s.mu.RUnlock()
	if !ok || isClusterStateExpired(rec, now) {
		return nil, false, nil
	}
	cp := cloneClusterState(rec)
	return &cp, true, nil
}

// GetClusterStateBySecondary retrieves the latest unexpired cluster state entry by (namespace, secondaryKey).
func (s *Store) GetClusterStateBySecondary(ctx context.Context, namespace, secondaryKey string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || secondaryKey == "" {
		return nil, false, nil
	}
	s.syncIfStale(ctx)
	now := time.Now().UTC()
	var best *store.ClusterStateRecord
	s.mu.RLock()
	for _, rec := range s.clusterStates {
		if rec.Namespace != namespace || rec.SecondaryKey != secondaryKey || isClusterStateExpired(rec, now) {
			continue
		}
		if best == nil || rec.UpdatedAt.After(best.UpdatedAt) || (rec.UpdatedAt.Equal(best.UpdatedAt) && rec.Key < best.Key) {
			cp := cloneClusterState(rec)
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
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	now := time.Now().UTC()
	mapKey := clusterStateMapKey(rec.Namespace, rec.Key)

	s.mu.Lock()
	existing, exists := s.clusterStates[mapKey]
	if exists && isClusterStateExpired(existing, now) {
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
	stored := cloneClusterState(rec)
	if stored.Value == nil {
		stored.Value = []byte{}
	}
	stored.Version = expectedVersion + 1
	stored.UpdatedAt = now
	s.clusterStates[mapKey] = stored
	s.mu.Unlock()

	var expStr any
	if stored.ExpiresAt != nil && !stored.ExpiresAt.IsZero() {
		expStr = stored.ExpiresAt.UTC().Format(time.RFC3339Nano)
	}
	_ = s.execSQLite(ctx, `INSERT INTO fhir_cluster_state (namespace, state_key, tenant_id, secondary_key, value_blob, version, expires_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (namespace, state_key) DO UPDATE SET tenant_id = excluded.tenant_id, secondary_key = excluded.secondary_key, value_blob = excluded.value_blob, version = excluded.version, expires_at = excluded.expires_at, updated_at = excluded.updated_at`,
		stored.Namespace, stored.Key, stored.TenantID, stored.SecondaryKey, stored.Value, stored.Version, expStr, stored.UpdatedAt.Format(time.RFC3339Nano))
	s.bumpEpochLocked(ctx)
	return cloneClusterState(stored), true, nil
}

// ConsumeClusterState atomically deletes and returns an unexpired cluster state entry.
func (s *Store) ConsumeClusterState(ctx context.Context, namespace, key string) (*store.ClusterStateRecord, bool, error) {
	if namespace == "" || key == "" {
		return nil, false, nil
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	now := time.Now().UTC()
	mapKey := clusterStateMapKey(namespace, key)
	s.mu.Lock()
	rec, ok := s.clusterStates[mapKey]
	if ok {
		delete(s.clusterStates, mapKey)
	}
	s.mu.Unlock()
	if !ok {
		return nil, false, nil
	}
	_ = s.execSQLite(ctx, `DELETE FROM fhir_cluster_state WHERE namespace = ? AND state_key = ?`, namespace, key)
	s.bumpEpochLocked(ctx)
	if isClusterStateExpired(rec, now) {
		return nil, false, nil
	}
	cp := cloneClusterState(rec)
	return &cp, true, nil
}

// DeleteClusterState deletes a cluster state entry by (namespace, key).
func (s *Store) DeleteClusterState(ctx context.Context, namespace, key string) (bool, error) {
	if namespace == "" || key == "" {
		return false, nil
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	s.syncBeforeWriteLocked(ctx)

	mapKey := clusterStateMapKey(namespace, key)
	s.mu.Lock()
	_, ok := s.clusterStates[mapKey]
	delete(s.clusterStates, mapKey)
	s.mu.Unlock()
	_ = s.execSQLite(ctx, `DELETE FROM fhir_cluster_state WHERE namespace = ? AND state_key = ?`, namespace, key)
	if ok {
		s.bumpEpochLocked(ctx)
	}
	return ok, nil
}

// ListClusterStates lists unexpired cluster state entries in namespace (optionally filtered by tenantID).
func (s *Store) ListClusterStates(ctx context.Context, namespace, tenantID string) ([]store.ClusterStateRecord, error) {
	if namespace == "" {
		return nil, nil
	}
	s.syncIfStale(ctx)
	now := time.Now().UTC()
	var out []store.ClusterStateRecord
	s.mu.RLock()
	for _, rec := range s.clusterStates {
		if rec.Namespace != namespace || isClusterStateExpired(rec, now) {
			continue
		}
		if tenantID != "" && rec.TenantID != tenantID {
			continue
		}
		out = append(out, cloneClusterState(rec))
	}
	s.mu.RUnlock()
	sort.Slice(out, func(i, j int) bool {
		return out[i].Key < out[j].Key
	})
	return out, nil
}
