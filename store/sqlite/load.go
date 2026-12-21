package sqlite

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"

	"github.com/flint-fhir/flint/store"
)

// LoadFromDB hydrates the in-memory resource, history, spidx_*, audit, OAuth, cluster, and export job indexes
// from the persisted SQLite WAL tables on server startup or restart.
func (s *Store) LoadFromDB(ctx context.Context) error {
	if s == nil || s.db == nil {
		return nil
	}
	wl := s.writeLock()
	wl.Lock()
	defer wl.Unlock()
	return s.loadFromDBInternal(ctx, true)
}

func (s *Store) queryAuditsFromDB(ctx context.Context) (map[string][]store.AuditRecord, error) {
	audits := make(map[string][]store.AuditRecord)
	auditRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, audit_id, recorded, action, subtype_code, outcome, COALESCE(outcome_desc, ''), COALESCE(http_method, ''), COALESCE(http_status, 0), COALESCE(request_uri, ''), COALESCE(agent_subject, ''), COALESCE(agent_patient, ''), COALESCE(client_ip, ''), COALESCE(entity_type, ''), COALESCE(entity_id, ''), COALESCE(entity_version, ''), COALESCE(trace_id, ''), COALESCE(span_id, '') FROM fhir_audit_event`)
	if err != nil {
		return nil, fmt.Errorf("sqlite load fhir_audit_event: %w", err)
	}
	defer func() { _ = auditRows.Close() }()
	for auditRows.Next() {
		var rec store.AuditRecord
		var recStr string
		if err := auditRows.Scan(
			&rec.TenantID, &rec.AuditID, &recStr, &rec.Action, &rec.SubtypeCode, &rec.Outcome,
			&rec.OutcomeDesc, &rec.HTTPMethod, &rec.HTTPStatus, &rec.RequestURI,
			&rec.AgentSubject, &rec.AgentPatient, &rec.ClientIP, &rec.EntityType,
			&rec.EntityID, &rec.EntityVersion, &rec.TraceID, &rec.SpanID,
		); err != nil {
			return nil, fmt.Errorf("sqlite scan fhir_audit_event: %w", err)
		}
		rec.Recorded, _ = time.Parse(time.RFC3339Nano, recStr)
		store.HydrateAuditOutcomeMetadata(&rec)
		audits[rec.TenantID] = append(audits[rec.TenantID], rec)
	}
	if err := auditRows.Err(); err != nil {
		return nil, fmt.Errorf("sqlite iterate fhir_audit_event: %w", err)
	}
	return audits, nil
}

func (s *Store) loadFromDBInternal(ctx context.Context, includeAudits bool) error {
	resources := make(map[string]sqliteEntry)
	history := make(map[string][]store.ResourceRecord)
	var audits map[string][]store.AuditRecord
	exportJobs := make(map[string]store.ExportJobRecord)

	if err := func() error {
		resRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, res_type, res_id, res_version, is_deleted, last_updated, COALESCE(idempotency_key, ''), resource_proto FROM fhir_resource`)
		if err != nil {
			return fmt.Errorf("sqlite load fhir_resource: %w", err)
		}
		defer func() { _ = resRows.Close() }()
		for resRows.Next() {
			var (
				tenantID, resType, resID, lastUpdStr, idemKey string
				resVersion, isDelInt                          int
				protoBytes                                    []byte
			)
			if err := resRows.Scan(&tenantID, &resType, &resID, &resVersion, &isDelInt, &lastUpdStr, &idemKey, &protoBytes); err != nil {
				return fmt.Errorf("sqlite scan fhir_resource: %w", err)
			}
			lu, _ := time.Parse(time.RFC3339Nano, lastUpdStr)
			isDeleted := isDelInt != 0
			var idx *store.SearchIndexes
			if !isDeleted {
				idx = &store.SearchIndexes{}
			}
			key := resKey(tenantID, resType, resID)
			resources[key] = sqliteEntry{
				tenantID:       tenantID,
				resType:        resType,
				resID:          resID,
				resVersion:     resVersion,
				isDeleted:      isDeleted,
				lastUpdated:    lu,
				idempotencyKey: idemKey,
				resourceProto:  append([]byte(nil), protoBytes...),
				indexes:        idx,
			}
		}
		if err := resRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate fhir_resource: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	if err := func() error {
		histRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, res_type, res_id, res_version, is_deleted, last_updated, resource_proto FROM fhir_resource_history ORDER BY res_version ASC`)
		if err != nil {
			return fmt.Errorf("sqlite load fhir_resource_history: %w", err)
		}
		defer func() { _ = histRows.Close() }()
		for histRows.Next() {
			var (
				tenantID, resType, resID, lastUpdStr string
				resVersion, isDelInt                 int
				protoBytes                           []byte
			)
			if err := histRows.Scan(&tenantID, &resType, &resID, &resVersion, &isDelInt, &lastUpdStr, &protoBytes); err != nil {
				return fmt.Errorf("sqlite scan fhir_resource_history: %w", err)
			}
			lu, _ := time.Parse(time.RFC3339Nano, lastUpdStr)
			key := resKey(tenantID, resType, resID)
			history[key] = append(history[key], store.ResourceRecord{
				TenantID:      tenantID,
				ResType:       resType,
				ResID:         resID,
				ResVersion:    resVersion,
				LastUpdated:   lu,
				ResourceProto: append([]byte(nil), protoBytes...),
				IsDeleted:     isDelInt != 0,
			})
		}
		if err := histRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate fhir_resource_history: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	if err := func() error {
		strRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, res_type, res_id, sp_name, sp_value FROM spidx_string`)
		if err != nil {
			return fmt.Errorf("sqlite load spidx_string: %w", err)
		}
		defer func() { _ = strRows.Close() }()
		for strRows.Next() {
			var tenantID, resType, resID, spName, spValue string
			if err := strRows.Scan(&tenantID, &resType, &resID, &spName, &spValue); err != nil {
				return fmt.Errorf("sqlite scan spidx_string: %w", err)
			}
			key := resKey(tenantID, resType, resID)
			if e, ok := resources[key]; ok && !e.isDeleted && e.indexes != nil {
				e.indexes.Strings = append(e.indexes.Strings, store.SpidxString{SpName: spName, SpValue: spValue})
			}
		}
		if err := strRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate spidx_string: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	if err := func() error {
		tokRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, res_type, res_id, sp_name, sp_system, sp_value FROM spidx_token`)
		if err != nil {
			return fmt.Errorf("sqlite load spidx_token: %w", err)
		}
		defer func() { _ = tokRows.Close() }()
		for tokRows.Next() {
			var tenantID, resType, resID, spName, spSystem, spValue string
			if err := tokRows.Scan(&tenantID, &resType, &resID, &spName, &spSystem, &spValue); err != nil {
				return fmt.Errorf("sqlite scan spidx_token: %w", err)
			}
			key := resKey(tenantID, resType, resID)
			if e, ok := resources[key]; ok && !e.isDeleted && e.indexes != nil {
				e.indexes.Tokens = append(e.indexes.Tokens, store.SpidxToken{SpName: spName, SpSystem: spSystem, SpValue: spValue})
			}
		}
		if err := tokRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate spidx_token: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	if err := func() error {
		dateRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, res_type, res_id, sp_name, sp_low, sp_high FROM spidx_date`)
		if err != nil {
			return fmt.Errorf("sqlite load spidx_date: %w", err)
		}
		defer func() { _ = dateRows.Close() }()
		for dateRows.Next() {
			var tenantID, resType, resID, spName, spLowStr, spHighStr string
			if err := dateRows.Scan(&tenantID, &resType, &resID, &spName, &spLowStr, &spHighStr); err != nil {
				return fmt.Errorf("sqlite scan spidx_date: %w", err)
			}
			low, _ := time.Parse(time.RFC3339Nano, spLowStr)
			high, _ := time.Parse(time.RFC3339Nano, spHighStr)
			key := resKey(tenantID, resType, resID)
			if e, ok := resources[key]; ok && !e.isDeleted && e.indexes != nil {
				e.indexes.Dates = append(e.indexes.Dates, store.SpidxDate{SpName: spName, SpLow: low, SpHigh: high})
			}
		}
		if err := dateRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate spidx_date: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	if err := func() error {
		refRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, res_type, res_id, sp_name, target_type, target_id FROM spidx_reference`)
		if err != nil {
			return fmt.Errorf("sqlite load spidx_reference: %w", err)
		}
		defer func() { _ = refRows.Close() }()
		for refRows.Next() {
			var tenantID, resType, resID, spName, targetType, targetID string
			if err := refRows.Scan(&tenantID, &resType, &resID, &spName, &targetType, &targetID); err != nil {
				return fmt.Errorf("sqlite scan spidx_reference: %w", err)
			}
			key := resKey(tenantID, resType, resID)
			if e, ok := resources[key]; ok && !e.isDeleted && e.indexes != nil {
				e.indexes.References = append(e.indexes.References, store.SpidxReference{SpName: spName, TargetType: targetType, TargetID: targetID})
			}
		}
		if err := refRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate spidx_reference: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	if err := func() error {
		qtyRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, res_type, res_id, sp_name, sp_system, sp_code, sp_value FROM spidx_quantity`)
		if err != nil {
			return fmt.Errorf("sqlite load spidx_quantity: %w", err)
		}
		defer func() { _ = qtyRows.Close() }()
		for qtyRows.Next() {
			var tenantID, resType, resID, spName, spSystem, spCode string
			var spValue float64
			if err := qtyRows.Scan(&tenantID, &resType, &resID, &spName, &spSystem, &spCode, &spValue); err != nil {
				return fmt.Errorf("sqlite scan spidx_quantity: %w", err)
			}
			key := resKey(tenantID, resType, resID)
			if e, ok := resources[key]; ok && !e.isDeleted && e.indexes != nil {
				e.indexes.Quantities = append(e.indexes.Quantities, store.SpidxQuantity{SpName: spName, SpSystem: spSystem, SpCode: spCode, SpValue: spValue})
			}
		}
		if err := qtyRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate spidx_quantity: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	if err := func() error {
		uriRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, res_type, res_id, sp_name, sp_value FROM spidx_uri`)
		if err != nil {
			return fmt.Errorf("sqlite load spidx_uri: %w", err)
		}
		defer func() { _ = uriRows.Close() }()
		for uriRows.Next() {
			var tenantID, resType, resID, spName, spValue string
			if err := uriRows.Scan(&tenantID, &resType, &resID, &spName, &spValue); err != nil {
				return fmt.Errorf("sqlite scan spidx_uri: %w", err)
			}
			key := resKey(tenantID, resType, resID)
			if e, ok := resources[key]; ok && !e.isDeleted && e.indexes != nil {
				e.indexes.URIs = append(e.indexes.URIs, store.SpidxURI{SpName: spName, SpValue: spValue})
			}
		}
		if err := uriRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate spidx_uri: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	for k, e := range resources {
		if !e.isDeleted {
			e.patientID, e.encounterID = extractCompartmentLinks(e.resType, e.resID, e.indexes)
			resources[k] = e
		}
	}

	if includeAudits {
		loadedAudits, err := s.queryAuditsFromDB(ctx)
		if err != nil {
			return err
		}
		audits = loadedAudits
	}

	if err := func() error {
		jobRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, job_id, COALESCE(patient_id, ''), COALESCE(status, 'complete'), COALESCE(err_msg, ''), COALESCE(output_format, ''), COALESCE(cancel_requested, 0), COALESCE(request_url, ''), created_at, COALESCE(types_order, ''), COALESCE(counts, ''), COALESCE(files_b64, ''), combined FROM fhir_export_job`)
		if err != nil {
			return fmt.Errorf("sqlite load fhir_export_job: %w", err)
		}
		defer func() { _ = jobRows.Close() }()
		for jobRows.Next() {
			var job store.ExportJobRecord
			var createdStr, typesRaw, countsRaw, filesRaw string
			var cancelInt int
			if err := jobRows.Scan(
				&job.TenantID, &job.ID, &job.PatientID, &job.Status, &job.Err, &job.OutputFormat,
				&cancelInt, &job.RequestURL, &createdStr, &typesRaw, &countsRaw, &filesRaw, &job.Combined,
			); err != nil {
				return fmt.Errorf("sqlite scan fhir_export_job: %w", err)
			}
			job.CancelRequested = cancelInt != 0
			job.CreatedAt, _ = time.Parse(time.RFC3339Nano, createdStr)
			if typesRaw != "" {
				_ = json.Unmarshal([]byte(typesRaw), &job.TypesOrder)
			}
			if countsRaw != "" {
				_ = json.Unmarshal([]byte(countsRaw), &job.Counts)
			}
			if filesRaw != "" {
				var enc map[string]string
				if json.Unmarshal([]byte(filesRaw), &enc) == nil {
					job.Files = make(map[string][]byte, len(enc))
					for k, b64 := range enc {
						if dec, dErr := base64.StdEncoding.DecodeString(b64); dErr == nil {
							job.Files[k] = dec
						}
					}
				}
			}
			exportJobs[job.TenantID+"|"+job.ID] = job
		}
		if err := jobRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate fhir_export_job: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	clusterSecrets := make(map[string][]byte)
	if err := func() error {
		secRows, sErr := s.db.QueryContext(ctx, `SELECT secret_key, secret_bytes FROM fhir_cluster_secret`)
		if sErr != nil {
			return nil
		}
		defer func() { _ = secRows.Close() }()
		for secRows.Next() {
			var k string
			var b []byte
			if secRows.Scan(&k, &b) == nil {
				clusterSecrets[k] = append([]byte(nil), b...)
			}
		}
		if err := secRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate fhir_cluster_secret: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	clusterStates := make(map[string]store.ClusterStateRecord)
	if err := func() error {
		stRows, stErr := s.db.QueryContext(ctx, `SELECT namespace, state_key, tenant_id, secondary_key, value_blob, version, COALESCE(expires_at, ''), updated_at FROM fhir_cluster_state`)
		if stErr != nil {
			return nil
		}
		defer func() { _ = stRows.Close() }()
		for stRows.Next() {
			var rec store.ClusterStateRecord
			var expStr, updStr string
			if stRows.Scan(&rec.Namespace, &rec.Key, &rec.TenantID, &rec.SecondaryKey, &rec.Value, &rec.Version, &expStr, &updStr) == nil {
				rec.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updStr)
				if expStr != "" {
					if t, pErr := time.Parse(time.RFC3339Nano, expStr); pErr == nil {
						rec.ExpiresAt = &t
					}
				}
				clusterStates[clusterStateMapKey(rec.Namespace, rec.Key)] = rec
			}
		}
		if err := stRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate fhir_cluster_state: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	authCodes := make(map[string]store.OAuthAuthCodeRecord)
	if err := func() error {
		acRows, acErr := s.db.QueryContext(ctx, `SELECT code_hash, client_id, redirect_uri, scope, code_challenge, code_challenge_method, patient_id, encounter_id, tenant_id, nonce, fhir_user, extra_claims_text, expires_at FROM fhir_oauth_auth_code`)
		if acErr != nil {
			return nil
		}
		defer func() { _ = acRows.Close() }()
		for acRows.Next() {
			var h, expStr string
			var rec store.OAuthAuthCodeRecord
			if acRows.Scan(
				&h, &rec.ClientID, &rec.RedirectURI, &rec.Scope, &rec.CodeChallenge, &rec.CodeChallengeMethod,
				&rec.PatientID, &rec.EncounterID, &rec.TenantID, &rec.Nonce, &rec.FhirUser, &rec.ExtraClaimsJSON, &expStr,
			) == nil {
				rec.ExpiresAt, _ = time.Parse(time.RFC3339Nano, expStr)
				authCodes[h] = rec
			}
		}
		if err := acRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate fhir_oauth_auth_code: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	refreshTokens := make(map[string]store.OAuthRefreshTokenRecord)
	if err := func() error {
		rtRows, rtErr := s.db.QueryContext(ctx, `SELECT token_hash, subject, grant_id, client_id, tenant_id, patient_id, encounter_id, scope, nonce, fhir_user, extra_claims_text, expires_at FROM fhir_oauth_refresh_token`)
		if rtErr != nil {
			return nil
		}
		defer func() { _ = rtRows.Close() }()
		for rtRows.Next() {
			var h, expStr string
			var rec store.OAuthRefreshTokenRecord
			if rtRows.Scan(
				&h, &rec.Subject, &rec.GrantID, &rec.ClientID, &rec.TenantID, &rec.PatientID, &rec.EncounterID,
				&rec.Scope, &rec.Nonce, &rec.FhirUser, &rec.ExtraClaimsJSON, &expStr,
			) == nil {
				rec.ExpiresAt, _ = time.Parse(time.RFC3339Nano, expStr)
				refreshTokens[h] = rec
			}
		}
		if err := rtRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate fhir_oauth_refresh_token: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	revokedTokens := make(map[string]time.Time)
	if err := func() error {
		rvRows, rvErr := s.db.QueryContext(ctx, `SELECT token_hash, expires_at FROM fhir_oauth_revoked_token`)
		if rvErr != nil {
			return nil
		}
		defer func() { _ = rvRows.Close() }()
		for rvRows.Next() {
			var h, expStr string
			if rvRows.Scan(&h, &expStr) == nil {
				if exp, pErr := time.Parse(time.RFC3339Nano, expStr); pErr == nil {
					revokedTokens[h] = exp
				}
			}
		}
		if err := rvRows.Err(); err != nil {
			return fmt.Errorf("sqlite iterate fhir_oauth_revoked_token: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	var loadedEpoch int64
	if seq, ok := s.readDBEpoch(ctx); ok {
		loadedEpoch = seq
	}
	var loadedAuditEpoch int64
	if includeAudits {
		if aSeq, ok := s.readDBMetaSeq(ctx, "audit_epoch"); ok {
			loadedAuditEpoch = aSeq
		}
	}

	s.mu.Lock()
	s.resources = resources
	s.history = history
	if includeAudits {
		s.audits = audits
		s.localAuditEpoch = loadedAuditEpoch
	}
	s.exportJobs = exportJobs
	s.clusterSecrets = clusterSecrets
	s.clusterStates = clusterStates
	s.authCodes = authCodes
	s.refreshTokens = refreshTokens
	s.revokedTokens = revokedTokens
	s.localEpoch = loadedEpoch
	s.mu.Unlock()
	return nil
}
