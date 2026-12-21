package doris

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

const (
	dorisNSOAuthAuthCode = "_oauth_auth_code"
	dorisNSOAuthRefresh  = "_oauth_refresh_token"
	dorisNSOAuthRevoked  = "_oauth_revoked_token"
	dorisNSReplayNonce   = "_replay_nonce"
)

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
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, store.ErrNotFound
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

	var total int
	if err := func() error {
		cRows, err := s.queryDorisSQL(ctx, fmt.Sprintf(`SELECT COUNT(*) FROM %s WHERE %s`, auditTbl, whereClause), args...)
		if err != nil {
			return err
		}
		defer func() { _ = cRows.Close() }()
		if cRows.Next() {
			if err := cRows.Scan(&total); err != nil {
				return err
			}
		}
		return cRows.Err()
	}(); err != nil {
		return nil, 0, err
	}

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
	defer func() { _ = rows.Close() }()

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
	defer func() { _ = rows.Close() }()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, store.ErrNotFound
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
	if err := func() error {
		rows, err := s.queryDorisSQL(ctx, fmt.Sprintf(`SELECT 1 FROM %s WHERE tenant_id = ? AND job_id = ? LIMIT 1`, jobTbl), tenantID, jobID)
		if err != nil {
			return err
		}
		defer func() { _ = rows.Close() }()
		existed = rows.Next()
		return rows.Err()
	}(); err != nil {
		return false, err
	}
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
		defer func() { _ = rows.Close() }()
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
		return nil, store.ErrNotFound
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
	defer func() { _ = rows.Close() }()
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
	defer func() { _ = rows.Close() }()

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
	defer func() { _ = rows.Close() }()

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
