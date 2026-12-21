MODEL (
  name flint_marts.fct_immunization,
  kind FULL,
  grain (tenant_id, immunization_id),
  audits (
    not_null(columns := (tenant_id, immunization_id)),
    unique_combination_of_columns(columns := (tenant_id, immunization_id))
  ),
  description 'Kimball Immunization fact table'
);

SELECT
  tenant_id,
  immunization_id,
  patient_id,
  status,
  vaccine_system,
  vaccine_code,
  occurrence_datetime,
  updated_at
FROM flint_stg.stg_immunization
