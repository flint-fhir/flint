package doris

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/flint-fhir/flint/store"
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
