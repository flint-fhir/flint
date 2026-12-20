-- Flint FHIR Server: Postgres Operational Store
-- Migration 007: Partial active-resource index and text_pattern_ops prefix index
--
-- Improves active resource listing/search by skipping soft-deleted tombstones
-- and enables index scans for FHIR default string prefix queries (LIKE 'prefix%')
-- under non-C collations.

CREATE INDEX IF NOT EXISTS idx_fhir_resource_active_type
    ON fhir_resource (tenant_id, res_type, last_updated DESC)
    WHERE is_deleted = FALSE;

CREATE INDEX IF NOT EXISTS idx_spidx_string_prefix
    ON spidx_string (tenant_id, res_type, sp_name, sp_value text_pattern_ops);
