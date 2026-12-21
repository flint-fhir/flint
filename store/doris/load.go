package doris

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/flint-fhir/flint/gen/go/dorisschema"
	"github.com/flint-fhir/flint/store"
)

func parseDorisBool(v any) bool {
	switch val := v.(type) {
	case bool:
		return val
	case int64:
		return val != 0
	case int:
		return val != 0
	case []byte:
		str := strings.TrimSpace(strings.ToLower(string(val)))
		return str == "1" || str == "true"
	case string:
		str := strings.TrimSpace(strings.ToLower(val))
		return str == "1" || str == "true"
	default:
		return false
	}
}

func parseDorisTime(v any) time.Time {
	switch val := v.(type) {
	case time.Time:
		return val.UTC()
	case []byte:
		return parseDorisTimeString(string(val))
	case string:
		return parseDorisTimeString(val)
	default:
		return time.Time{}
	}
}

func parseDorisTimeString(raw string) time.Time {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05.999999999Z07:00",
		"2006-01-02 15:04:05.999999",
		"2006-01-02 15:04:05",
		"2006-01-02 15:04:05.999999999 -0700 MST",
		"2006-01-02 15:04:05 -0700 MST",
	} {
		if t, err := time.Parse(layout, raw); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

// LoadFromDB hydrates the in-memory resource, history, inverted-index, audit, and export job
// state from the persisted zero-blob Apache Doris Unique Key Merge-on-Write tables on startup
// when DirectSQL is disabled (legacy in-memory cache mode). In stateless DirectSQL mode it is a no-op.
func (s *Store) LoadFromDB(ctx context.Context) error {
	if s == nil || s.db == nil || s.directSQL {
		return nil
	}

	extractors := store.DefaultIndexExtractors()
	resources := make(map[string]storedEntry)
	history := make(map[string][]store.ResourceRecord)
	audits := make(map[string][]store.AuditRecord)
	exportJobs := make(map[string]store.ExportJobRecord)

	var stubs []rowStub
	for _, spec := range AllCoreTableSpecs() {
		sample := spec.NewRow()
		cols := formatDorisSelectList(sample.Columns(), sample.Values())
		q := fmt.Sprintf(`SELECT %s FROM %s WHERE record_status != 'MERGED_OUT'`, cols, spec.TableName)
		if err := func() error {
			rows, err := s.db.QueryContext(ctx, q)
			if err != nil {
				return fmt.Errorf("doris load %s: %w", spec.TableName, err)
			}
			defer func() { _ = rows.Close() }()
			for rows.Next() {
				cr := spec.NewRow()
				if err := cr.ScanRow(rows); err != nil {
					return fmt.Errorf("doris scan %s: %w", spec.TableName, err)
				}
				stubs = append(stubs, rowStubFromCore(spec.ResType, cr))
			}
			if err := rows.Err(); err != nil {
				return fmt.Errorf("doris iterate %s: %w", spec.TableName, err)
			}
			return nil
		}(); err != nil {
			return err
		}
	}

	var sampleIdx dorisschema.FhirResourceIndexRowDoris
	idxQ := fmt.Sprintf(`SELECT %s FROM fhir_resource_index WHERE record_status != 'MERGED_OUT'`, formatDorisSelectList(sampleIdx.Columns(), sampleIdx.Values()))
	if err := func() error {
		idxRows, err := s.db.QueryContext(ctx, idxQ)
		if err != nil {
			return fmt.Errorf("doris load fhir_resource_index: %w", err)
		}
		defer func() { _ = idxRows.Close() }()
		for idxRows.Next() {
			var ir dorisschema.FhirResourceIndexRowDoris
			if err := ir.ScanRow(idxRows); err != nil {
				return fmt.Errorf("doris scan fhir_resource_index: %w", err)
			}
			stubs = append(stubs, rowStubFromIndex(&ir))
		}
		if err := idxRows.Err(); err != nil {
			return fmt.Errorf("doris iterate fhir_resource_index: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	// Group stubs by tenantID for batched sidecar hydration without holding locks.
	stubsByTenant := make(map[string][]rowStub)
	for _, st := range stubs {
		stubsByTenant[st.tenantID] = append(stubsByTenant[st.tenantID], st)
	}
	for tenantID, tStubs := range stubsByTenant {
		hydrated, err := s.hydrateRowStubsSQL(ctx, tenantID, tStubs, extractors)
		if err != nil {
			return fmt.Errorf("doris hydrate tenant %s: %w", tenantID, err)
		}
		for _, entry := range hydrated {
			if entry.encoded != nil {
				entry.encoded.RawProto = nil
			}
			entry.rawProto = nil
			resources[resKey(entry.stub.tenantID, entry.stub.resType, entry.stub.resID)] = entry
		}
	}

	var sampleHist dorisschema.FhirResourceHistoryRowDoris
	histQ := fmt.Sprintf(`SELECT %s FROM fhir_resource_history ORDER BY res_version ASC`, formatDorisIdentList(sampleHist.Columns()))
	var histItems []dorisschema.FhirResourceHistoryRowDoris
	if err := func() error {
		histRows, err := s.db.QueryContext(ctx, histQ)
		if err != nil {
			return fmt.Errorf("doris load fhir_resource_history: %w", err)
		}
		defer func() { _ = histRows.Close() }()
		for histRows.Next() {
			var hr dorisschema.FhirResourceHistoryRowDoris
			if err := hr.ScanRow(histRows); err != nil {
				return fmt.Errorf("doris scan fhir_resource_history: %w", err)
			}
			histItems = append(histItems, hr)
		}
		if err := histRows.Err(); err != nil {
			return fmt.Errorf("doris iterate fhir_resource_history: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	for _, hr := range histItems {
		rec, err := s.reconstructHistoricalVersionSQL(ctx, hr.TenantID, hr.ResType, hr.ResID, hr.ResVersion, hr.IsDeleted, hr.LastUpdated)
		if err != nil {
			return fmt.Errorf("doris reconstruct history %s/%s v%d: %w", hr.ResType, hr.ResID, hr.ResVersion, err)
		}
		k := resKey(hr.TenantID, hr.ResType, hr.ResID)
		history[k] = append(history[k], rec)
	}

	if err := func() error {
		auditRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, audit_id, recorded, action, subtype_code, outcome, COALESCE(outcome_desc, ''), COALESCE(http_method, ''), COALESCE(http_status, 0), COALESCE(request_uri, ''), COALESCE(agent_subject, ''), COALESCE(agent_patient, ''), COALESCE(client_ip, ''), COALESCE(entity_type, ''), COALESCE(entity_id, ''), COALESCE(entity_version, ''), COALESCE(trace_id, ''), COALESCE(span_id, '') FROM fhir_audit_event`)
		if err != nil {
			return fmt.Errorf("doris load fhir_audit_event: %w", err)
		}
		defer func() { _ = auditRows.Close() }()
		for auditRows.Next() {
			var rec store.AuditRecord
			var rawRecorded any
			if err := auditRows.Scan(
				&rec.TenantID, &rec.AuditID, &rawRecorded, &rec.Action, &rec.SubtypeCode, &rec.Outcome,
				&rec.OutcomeDesc, &rec.HTTPMethod, &rec.HTTPStatus, &rec.RequestURI,
				&rec.AgentSubject, &rec.AgentPatient, &rec.ClientIP, &rec.EntityType,
				&rec.EntityID, &rec.EntityVersion, &rec.TraceID, &rec.SpanID,
			); err != nil {
				return fmt.Errorf("doris scan fhir_audit_event: %w", err)
			}
			rec.Recorded = parseDorisTime(rawRecorded)
			store.HydrateAuditOutcomeMetadata(&rec)
			audits[rec.TenantID] = append(audits[rec.TenantID], rec)
		}
		if err := auditRows.Err(); err != nil {
			return fmt.Errorf("doris iterate fhir_audit_event: %w", err)
		}
		return nil
	}(); err != nil {
		return err
	}

	jobRows, err := s.db.QueryContext(ctx, `SELECT tenant_id, job_id, COALESCE(patient_id, ''), COALESCE(status, 'complete'), COALESCE(err_msg, ''), COALESCE(output_format, ''), COALESCE(cancel_requested, FALSE), COALESCE(request_url, ''), created_at, COALESCE(types_order, ''), COALESCE(counts, ''), COALESCE(files_b64, '') FROM fhir_export_job`)
	if err != nil {
		return fmt.Errorf("doris load fhir_export_job: %w", err)
	}
	defer func() { _ = jobRows.Close() }()
	for jobRows.Next() {
		var (
			job                              store.ExportJobRecord
			rawCancel, rawCreated            any
			typesJSON, countsJSON, filesJSON string
		)
		if err := jobRows.Scan(
			&job.TenantID, &job.ID, &job.PatientID, &job.Status, &job.Err, &job.OutputFormat,
			&rawCancel, &job.RequestURL, &rawCreated, &typesJSON, &countsJSON, &filesJSON,
		); err != nil {
			return fmt.Errorf("doris scan fhir_export_job: %w", err)
		}
		job.CancelRequested = parseDorisBool(rawCancel)
		job.CreatedAt = parseDorisTime(rawCreated)
		decodeExportJobFields(&job, typesJSON, countsJSON, filesJSON)
		exportJobs[job.TenantID+"|"+job.ID] = job
	}
	if err := jobRows.Err(); err != nil {
		return fmt.Errorf("doris iterate fhir_export_job: %w", err)
	}

	s.mu.Lock()
	s.resources = resources
	s.history = history
	s.audits = audits
	s.exportJobs = exportJobs
	s.mu.Unlock()
	return nil
}
