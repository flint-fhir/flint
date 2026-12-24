# Changelog

All notable changes to **Flint** will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [0.12.2] - 2026-12-23

### Fixed

- Eliminated orphaned PostgreSQL SQL bind arguments across 9 search filter builders in `store/postgres/search_clauses.go` and `store/postgres/search_chained.go` when empty values or malformed `:of-type` tokens produce no SQL predicates ([#339](https://github.com/flint-fhir/flint/pull/339)).
- Hardened PostgreSQL migration `006_stateless_clustering.sql` to skip unnecessary tenant `ALTER TABLE` locks when columns already exist and handle concurrent tenant schema drops (`invalid_schema_name` / `undefined_table`), refreshing `store/postgres/migrations/atlas.sum` ([#338](https://github.com/flint-fhir/flint/pull/338)).
- Eliminated a data race in `store/search_registry.go` by migrating mutable custom search-parameter sets to lock-free `atomic.Pointer[map[string]bool]`, fixed silent `pipefail` test-failure masking in `.github/workflows/ci.yml`, repaired two previously masked tests (`TestFilterUCUMContentBulkUntilAndGroupEverythingWave13` and `TestDoris4xDDLHardConstraints`), and bounded Postgres test connection pools ([#336](https://github.com/flint-fhir/flint/pull/336)).
- Enabled Apache Doris session partial updates for typed FHIR tables and updated Doris property-test projections for the 29-table typed core schema ([#244](https://github.com/flint-fhir/flint/pull/244), [#261](https://github.com/flint-fhir/flint/pull/261)).
- Hardened conformance CI workflows against third-party `apt` mirror flakes ([#259](https://github.com/flint-fhir/flint/pull/259)).

### Changed

- Lazily initialized `Server.devAuth` and reused persisted cluster signing PEMs to avoid redundant startup key generation ([#257](https://github.com/flint-fhir/flint/pull/257)).
- Parallelized `CI/test` across slow `server` suites and the 3-topology live `$certify` E2E matrix (`postgres`, `sqlite-wal`, `hybrid-pg-sqlite`), reducing `CI/test` wall time to ~13–16 minutes ([#336](https://github.com/flint-fhir/flint/pull/336)).
- Completed zero-behavior-change modularization across `server/`, `store/`, `store/postgres/`, `store/sqlite/`, `store/doris/`, `fhirkit/` (`fhirkit/v0.1.2`: [#269](https://github.com/flint-fhir/flint/pull/269), [#284](https://github.com/flint-fhir/flint/pull/284), [#290](https://github.com/flint-fhir/flint/pull/290), [#305](https://github.com/flint-fhir/flint/pull/305), [#335](https://github.com/flint-fhir/flint/pull/335)), `pkg/`, `cmd/`, and `server/uscore_patch_test.go` ([#254](https://github.com/flint-fhir/flint/pull/254)–[#337](https://github.com/flint-fhir/flint/pull/337)).
- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), Touchstone `TestScript`s, `CapabilityStatement.software.version`, documentation, and public website version reporting to `0.12.2` (and `fhirkit/v0.1.2`).

## [0.12.1] - 2026-12-21

### Added

- Graceful HTTP/MLLP shutdown (`FLINT_SHUTDOWN_TIMEOUT`), explicit PostgreSQL connection pool controls (`FLINT_PG_MAX_OPEN_CONNS`, `FLINT_PG_MAX_IDLE_CONNS`, `FLINT_PG_CONN_MAX_LIFETIME`, `FLINT_PG_CONN_MAX_IDLE_TIME`), and Helm chart configuration for shutdown, pool limits, export artifacts, and hybrid outbox replay.
- Pluggable streaming Bulk Data `$export` artifact storage (`server.ExportArtifactStore` + atomic `FileExportArtifactStore`, `--export-artifact-dir` / `FLINT_EXPORT_ARTIFACT_DIR`).
- Durable `HybridStore` replication retry outbox (`ClusterStateRecord`-backed, coalesced per resource, `ReplayReplicationOutbox`, `PendingOutboxCount`, `StartOutboxReplayWorker`), wired into `Server.StartHybridOutboxWorker`, `FLINT_HYBRID_OUTBOX_INTERVAL`, Prometheus metrics (`flint_hybrid_outbox_pending`, `flint_hybrid_outbox_replayed_total`), and `$sync-analytics` (`outboxReplayed`, `outboxPending`).
- `store.ErrNotFound` sentinel error across storage backends, decoupling `server/` from `database/sql`.
- Wired `FLINT_DISALLOW_PRIVATE_WEBHOOKS` and `FLINT_SMART_REQUIRE_PKCE` across `flintd` and the Helm chart, and made `Server.disallowPrivateWebhooks` race-free (`atomic.Bool`) with a `DisallowPrivateWebhooks()` getter.
- Wired `FLINT_MAX_WS_CONNS` (also exposed in Helm as `securityPolicy.maxWSConns`) and `FLINT_MLLP_MAX_CONNS` in `flintd`, and added `(*Server).NewMLLPServerWithConfig`, `(*Server).MaxWebSocketConns`, and `(*hl7v2.MLLPServer).MaxConns`.
- Enabled SQLMesh linter, registered all external models, and added data audits and fact/dim unit tests in `analytics/` ([#251](https://github.com/flint-fhir/flint/pull/251)).

### Fixed

- Fail-closed SMART v2 scope enforcement, distributed cluster-state `Idempotency-Key` persistence, and per-resource striped locking with monotonic version ordering in `HybridStore`.
- Unwrapped wrapped `HybridStore` instances via `s.hybridStore()` in `$sync-analytics` and replayed pending outbox deletes before tenant backfill.
- Checked `rows.Err()` and closed SQL cursors immediately across PostgreSQL, SQLite, and Apache Doris store queries, and fixed `exitAfterDefer` resource cleanups in `cmd/certify` and `cmd/e2e`.
- Hardened `/$docs` against reflected XSS (strict tenant slug validation, context-aware HTML/URL/JS escaping, `X-Content-Type-Options: nosniff`), confined Bundle `GET`/`HEAD` sub-requests to the active tenant with path-traversal and absolute-URL rejection, and hardened OAuth2 `redirect_uri` validation against unsafe schemes, fragments, userinfo, and missing hosts.
- Added stored-XSS defenses (`X-Content-Type-Options: nosniff`, `Content-Security-Policy: default-src 'none'; sandbox`, and `Content-Disposition: attachment` for active web media types) and CR/LF header sanitization on raw `Binary` read/vread responses.
- Bounded all 28 remaining unbounded `io.ReadAll(r.Body)` IG handler reads with `io.LimitReader(r.Body, 4<<20)` (plus a static regression test) and added global `X-Content-Type-Options: nosniff` and `Referrer-Policy: no-referrer` response headers via `securityHeadersMiddleware`.
- Unified SSRF-safe outbound HTTP dialing (`newSafeOutboundHTTPClient` with dial-time IP validation and redirect validation) across Subscriptions, Bulk `$import` (closing redirect & DNS-rebinding SSRF), Da Vinci CRD `fhirServer` fetches (with endpoint validation and path/query escaping), and CDS Hooks JKU fetches.
- Decoupled `OIDCValidator` JWKS network refresh (`refreshMu`) from cache read/write locking (`mu`) so slow unknown-`kid` fetches never stall valid token verification across OIDC, Zitadel, and TrustDoc validators, enforced `MinRefreshInterval` cooldown on failed refreshes, and capped `auth.ParseJWT` input size at `64 KiB`.
- Capped concurrent HL7 v2 `MLLPServer` TCP connections (`MaxConns`, default `1024`), fixed a `Shutdown`/`acceptLoop` `WaitGroup.Add` race, and added bounded eviction caps to the in-memory idempotency cache (`10,000`) and storeless async `$import` jobs (`1,000`).
- Hardened `pkg/mcp` with JSON-RPC batch size capping (`MaxBatchSize = 100`), `413 Request Entity Too Large` oversize HTTP body handling, bounded TTL in-memory sessions (`10,000` / `24h`), and SSE `tenant` escaping, and bounded `pkg/shlink` in-memory link storage (`10,000`).
- Hardened `$subscriptions-ws` WebSocket handling with CSWSH `Origin` validation against `SecurityPolicy.AllowedOrigins`, `SetMaxWebSocketConns` concurrent connection capping (default `1024`, returning `503`), bounded `maxWSBindTokens` (`10,000`), and race-free `getTokenValidator()` reads.
- Bounded OTLP collector response draining in `pkg/telemetry` to `64 KiB`, guarded `enqueue` against post-shutdown span submissions, and drained `MLLPServer.Shutdown` gracefully within `FLINT_SHUTDOWN_TIMEOUT` in `flintd`.
- Decoupled `automq.Producer` Schema Registry network locking (`registerMu`) from cached reads (`schemaMu`), URL-escaped subject names, and fixed zero-ID error formatting; enforced explicit `4 MiB` ConnectRPC response limits and CR/LF `AuthHeader` rejection in `pkg/mpi`; configured PostgreSQL connection pooling and Doris `st.Close()` cleanup in `cmd/flint-mcp`.
- Unified PostgreSQL pool env parsing via `postgres.ParsePoolConfigFromEnv` across `cmd/flintd`, `cmd/worker`, and `cmd/flint-mcp`, and propagated `FLINT_TENANT_ISOLATION` and `FLINT_PG_*` settings into the Helm `worker` Deployment so API and worker pods stay aligned.
- Mounted a writable `export-artifacts` `emptyDir` volume in the Helm Deployment when `store.exportArtifactDir` is configured under `readOnlyRootFilesystem: true`, added default `resources` and `activeDeadlineSeconds: 300` to the Helm `seedJob`, and hardened `cmd/seed` with `url.PathEscape(tenant)` and a `16 MiB` response size limit.
- Hardened `fhirkit/stream` delimited Proto3 framing, fixed epoch temporal decoding, raised `fhirkit/` per-package coverage `>= 75%`, and enforced strict `fhirkit` dependency purity (`fhirkit/v0.1.1`, [#243](https://github.com/flint-fhir/flint/pull/243)).
- Fixed 4 `exitAfterDefer` signal-cleanup bugs (`cmd/flintd`, `cmd/flint-mcp`, `cmd/loadtest`, `examples/embedded-sqlite`), 2 `appendAssign` slice-aliasing issues, and 16 `concat-loop` PostgreSQL `WHERE` builders ([#252](https://github.com/flint-fhir/flint/pull/252)).

### Changed

- Split monolithic `server/plandef.go` ([#246](https://github.com/flint-fhir/flint/pull/246)), `pkg/certify/certify.go` ([#247](https://github.com/flint-fhir/flint/pull/247)), `server/openapi.go` (extracted `openapi_catalog.go`, `docs_ui.go`, `openapi_schemas.go`, and 8 `openapi_paths_*.go` builders; [#248](https://github.com/flint-fhir/flint/pull/248)), `store/doris/core_mappers.go` (7 domain mapper files; [#249](https://github.com/flint-fhir/flint/pull/249)), `fhirkit/validation/validator.go` (5 modular profile and invariant files; [#250](https://github.com/flint-fhir/flint/pull/250)), `server/server.go`, `server/sqlonfhir.go`, `server/terminology_tx.go`, `server/ig_public_health_pacio.go`, `server/ig_exchange_directory.go`, `server/ig_public_health_waves45_50.go`, `server/ig_clinical_cards_crd.go`, `server/ig_specialty_clinical.go`, `server/ig_davinci_claims.go`, `server/inferno_v070_ops.go`, `server/ig_cms0057_udap_waves51_54.go`, `server/subscription.go`, `store/doris/store.go`, `store/sqlite/store.go`, `store/doris/direct_sql.go`, and `store/postgres/search.go` into focused domain files.
- Expanded `golangci-lint` enforcement to **23/23** enabled linters across root and `fhirkit/` (`asciicheck`, `bidichk`, `bodyclose`, `copyloopvar`, `durationcheck`, `errcheck` ([#245](https://github.com/flint-fhir/flint/pull/245)), `errorlint`, `fatcontext`, `gocheckcompilerdirectives`, `gocritic` ([#252](https://github.com/flint-fhir/flint/pull/252)), `govet`, `ineffassign`, `makezero`, `mirror`, `noctx` ([#246](https://github.com/flint-fhir/flint/pull/246)), `perfsprint` ([#252](https://github.com/flint-fhir/flint/pull/252)), `reassign`, `rowserrcheck`, `sqlclosecheck`, `staticcheck`, `unconvert`, `unused`, `wastedassign`).
- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), Touchstone `TestScript`s, `CapabilityStatement.software.version`, documentation, and public website version reporting to `0.12.1` (and `fhirkit/v0.1.1`).

## [0.12.0] - 2026-12-10

### Added

- Upgraded `ReassignPatientRecords` for lossless patient merge/unmerge and exposed S2S endpoints (`store/doris/`, `server/`, [#240](https://github.com/flint-fhir/flint/pull/240)).
- Added `RefreshAnalyticsViews` RPC and FHIR `$refresh-analytics-views` operation (`store/doris/`, `server/`, [#241](https://github.com/flint-fhir/flint/pull/241)).

## [0.11.0] - 2026-12-10

### Added

- **Lightweight `fhirkit` R4 Submodule & Delimited Proto3 Bulk Import ([#236](https://github.com/flint-fhir/flint/pull/236)) (`fhirkit/`, `server/`)**:
  - Extracted the zero-storage FHIR R4 JSON/XML/Proto3 codec and validation primitives into the standalone `fhirkit` Go submodule (`fhirkit/v0.1.0`) and added delimited Proto3 `$import` bulk ingestion support.
- **Zitadel JWT-Bearer `TenantTokenSource` & Strict APID Write Boundary ([#237](https://github.com/flint-fhir/flint/pull/237)) (`pkg/mpi/`, `server/`, `cmd/flintd/`)**:
  - Added stdlib OAuth2 JWT-bearer `TenantTokenSource` (`grant_type=urn:ietf:params:oauth:grant-type:jwt-bearer`, RS256 client assertion, per-tenant cache + singleflight deduplication) for outbound `Patient/$match` S2S authentication.
  - Added fail-closed `FLINT_REQUIRE_CANONICAL_APID`, `FLINT_TRUSTED_INGESTION_ROLES`, and `FLINT_AZRA_OWNED_WRITABLE_TYPES` write-boundary enforcement to guarantee canonical `urn:azra:apid` colocation integrity.
- **Apache Doris Read-Path Scaling ([#238](https://github.com/flint-fhir/flint/pull/238)) (`store/doris/`)**:
  - Pushed SQL `COUNT(*)` + `ORDER BY ... LIMIT ? OFFSET ?` pre-hydration pagination in `searchSQL` (including instant `_summary=count` and out-of-range offset short-circuiting).
  - Added `HASH(patient_id)` bucket pruning (`patient_id = ?` / `patient_id IN (?, ?)`) for single-patient searches and `Patient` compartments, plus lossless superset SQL pre-filters for `Patient.birth_date`, `Observation.effective_start`/`effective_end`, and unitless `Observation.value_quantity`.
  - Parallelized `Patient/$everything` across all 24 patient-scoped tables via bounded `errgroup` (`SetLimit(8)`) with bucket pruning.

### Fixed

- **CI & Conformance Hardening ([#232](https://github.com/flint-fhir/flint/pull/232))**:
  - Hardened WebSocket frame parsing for fuzzing and stabilized the Strict HL7 Java Validator + TLS conformance workflow.

### Changed

- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), Touchstone `TestScript`s, `CapabilityStatement.software.version`, documentation, and public website version reporting to `0.11.0`.

## [0.10.0] - 2026-12-08

### Added

- **Apache Doris Write-Scaling Hardening — Phase 1 ([#233](https://github.com/flint-fhir/flint/pull/233)) (`store/doris/`, `cmd/flintd/`)**:
  - Replaced pod-global `txMu` with per-tenant striped locks (`txStripes [64]sync.RWMutex`) so a transaction `Bundle` on one tenant does not serialize concurrent writes on unrelated tenants.
  - Parallelized `flushEncodedBatchSQL` using `errgroup` across independent tables within three ordering stages (Stage 1: sidecar tables; Stage 2: primary core and `fhir_resource_index` tables; Stage 3: `fhir_resource_history` after primary commit).
  - Added buffered/batched `fhir_audit_event` writes (`AuditBufferConfig`, `WithAuditBuffer`, `FlushAuditBuffer`, `AuditBufferStats`, flush-on-read in `ReadAuditEvent`/`QueryAuditEvents`, graceful `Close()` drain), enabled by default in `flintd` (`FLINT_DORIS_AUDIT_BUFFER`, `FLINT_DORIS_AUDIT_FLUSH_INTERVAL`, `FLINT_DORIS_AUDIT_BATCH_SIZE`, `FLINT_DORIS_AUDIT_QUEUE_SIZE`).
  - Added Postgres-backed `ClusterStateBackend` (`PostgresClusterStateBackend`) for `fhir_cluster_state` (OAuth2 auth codes, refresh tokens, revocations, replay nonces, cluster state), wired when `FLINT_DORIS_LOCK_POSTGRES_DSN` is set.
- **Native Apache Doris HTTP Stream Load — Phase 2 ([#234](https://github.com/flint-fhir/flint/pull/234)) (`store/doris/`, `cmd/flintd/`)**:
  - Added NDJSON HTTP Stream Load transport (`StreamLoadConfig`, `WithStreamLoad`, `StreamLoadStats`, `FLINT_DORIS_HTTP_ADDR`, `FLINT_DORIS_STREAM_LOAD_TIMEOUT`, `FLINT_DORIS_STREAM_LOAD_BATCH_THRESHOLD`) with FE `307`/`308` -> BE Basic Auth redirect preservation, `sql.Null*`/`driver.Valuer` UTC formatting, non-nil JSON arrays, and automatic `sync_mode`/`async_mode`/labeled routing (with MySQL `INSERT` fallback when `FLINT_DORIS_HTTP_ADDR` is unset).
  - Added transient `-235`/5xx retry with exponential backoff and idempotent `Label Already Exists` (`VISIBLE`/`FINISHED`) recovery.

### Changed

- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), Touchstone `TestScript`s, `CapabilityStatement.software.version`, documentation, and public website version reporting to `0.10.0`.

## [0.9.0] - 2026-12-04

### Added

- **Zero-Blob Typed Columnar Apache Doris 4.x Storage (`store/doris/`)**:
  - Eliminated `resource_proto_hex` blob storage in Apache Doris in favor of `39` zero-JSON, zero-blob (`0` `JSON`/`VARIANT`/`STRUCT` columns) typed columnar Unique Key Merge-on-Write (MoW) tables: `29` core clinical/directory tables, `2` hot child tables (`fhir_patient_identifier`, `fhir_observation_component`), `4` colocated lossless structural/extension/fallback tables (`fhir_extension`, `fhir_resource_index`, `fhir_resource_element`, `fhir_resource_history`), `2` operational tables (`fhir_audit_event`, `fhir_export_job`), and `2` cluster coordination tables (`fhir_cluster_secret`, `fhir_cluster_state`) with `USING INVERTED` indexes and Doris Async Materialized View (MTMV) compatibility.
- **Azra APID Colocation & Lossless Patient Unmerge (`store/doris/`)**:
  - Colocated all patient-scoped Doris tables in `azra_patient_group` on canonical `patient_id` (`urn:azra:apid`), added immutable `origin_source_record_id` and monotonic `publication_generation` columns, and implemented `ReassignPatientRecords` for lossless patient unmerge across shared SQL planes.
- **Pluggable `Patient/$match` MPI Delegation (`pkg/mpi/`, `server/`, `cmd/flintd/`, `deploy/helm/flint/`)**:
  - Added the `server.PatientMatcher` interface (defaulting to Flint's built-in matcher) with optional ConnectRPC and gRPC delegation to an external Master Patient Index service via `FLINT_PATIENT_MATCHER_*` / `--patient-matcher-*` and Helm chart values.
- **Direct SQL Search Pushdown & Write-Path Hardening ([#228](https://github.com/flint-fhir/flint/pull/228), [#229](https://github.com/flint-fhir/flint/pull/229)) (`store/doris/`)**:
  - Pushed bare tokens, multi-`AND` filters, and `_lastUpdated` into Apache Doris Direct SQL, batched transaction bundle writes, and added bounded retries for transient Doris `-235` compaction pressure.
- **Live Apache Doris 4.1.5 41/41 HL7 Inferno Certification**:
  - Verified all `41/41` official HL7 Inferno conformance suites (`37` headless US Regulatory/US Core/ONC g10/Da Vinci/CARIN/IPS/IPA/Bulk/SMART + `4` AU Core v1/v2, AU PS v1, FAST Security) with `0` failures and `0` errors against live Apache Doris 4.1.5, alongside async MTMV validation (`SyncWithBaseTables: 1`).

### Fixed

- Wrapped Doris `ARRAY<...>` select projections in `to_json(col) AS col` so inner double quotes over the MySQL driver wire protocol decode reliably (`store/doris/`).
- Parsed Doris `DATEV2` (`birth_date`) values returned as RFC3339 / `time.Time.String()` strings under `parseTime=true` in `core_mappers.go` (`store/doris/`).
- Added `excludeNotForUI` filtering and `excludeNotForUI` / `filter` expansion parameter emission in `ValueSet/$expand` (`server/terminology_tx.go`), keeping **20/20** `hl7.fhir.uv.tx-ecosystem#current` `txTests` suites passing.

### Changed

- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), Touchstone `TestScript`s, OpenAPI 3.1.0, `CapabilityStatement.software.version`, documentation, and public website version reporting to `0.9.0`.

## [0.8.1] - 2026-12-01

### Added

- **Prometheus HTTP Latency Histograms, Go Runtime & SQL DB Pool Metrics ([#226](https://github.com/flint-fhir/flint/pull/226)) (`server/observability.go`, `store/`)**:
  - Added `flint_http_request_duration_seconds` histogram (with low-cardinality `operation` labels excluding operational probes), `flint_http_requests_by_operation_total`, `flint_http_requests_in_flight`, Go runtime gauges/counters (`flint_go_*`), and storage-agnostic `store.DBPoolStats` / `store.DBStatsProvider` connection pool metrics (`flint_db_pool_*`) across PostgreSQL, SQLite, and Apache Doris.
- **Apache Doris 4.x DDL Grammar & Constraint Regression Tests ([#220](https://github.com/flint-fhir/flint/pull/220)) (`store/doris/`)**:
  - Added DDL grammar and constraint regression tests protecting Doris 4.x schema migrations.

### Fixed

- **Bundle `urn:uuid` Reference Resolution on Conditional Create & Update ([#224](https://github.com/flint-fhir/flint/pull/224), [#225](https://github.com/flint-fhir/flint/pull/225)) (`server/`)**:
  - Resolved `urn:uuid` references to the existing resource matched by conditional `POST` (`If-None-Exist`) and conditional `PUT` bundle entries, and skipped no-op hybrid replication when an entry matches unchanged.

### Changed

- **Touchstone Cloud Conformance CI & README Conformance Scoreboard ([#221](https://github.com/flint-fhir/flint/pull/221), [#222](https://github.com/flint-fhir/flint/pull/222), [#223](https://github.com/flint-fhir/flint/pull/223)) (`.github/workflows/touchstone-conformance.yml`, `README.md`)**:
  - Gated Touchstone Cloud conformance runs to `main`, `workflow_dispatch`, and nightly schedules, added optional ephemeral Tailscale Funnel sandbox wiring, and surfaced the full conformance scoreboard and CI workflow badges in `README.md`.
- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), Touchstone `TestScript`s, OpenAPI 3.1.0, `CapabilityStatement.software.version`, documentation, and public website version reporting to `0.8.1`.

## [0.8.0] - 2026-11-30

### Added

- **Native `flintd` TLS 1.2+ Listener & Strict HL7 Inferno CI with Official Java HL7 Validator ([#212](https://github.com/flint-fhir/flint/pull/212)) (`cmd/flintd/`, `deploy/inferno/`, `.github/workflows/inferno-strict.yml`)**:
  - Added `--tls-cert-file` / `FLINT_TLS_CERT_FILE` and `--tls-key-file` / `FLINT_TLS_KEY_FILE` TLS 1.2+ termination to `cmd/flintd`.
  - Added `.github/workflows/inferno-strict.yml` running `infernocommunity/inferno-resource-validator:latest` with `INFERNO_DISABLE_TLS_TEST=false` against live TLS `flintd` across `core-regulatory` and `cms-0057-f` suites with 0 failures on both PostgreSQL and SQLite.

- **Full HL7 FHIR R4 Terminology Server Ecosystem Conformance — 20/20 Official `txTests` Suites ([#213](https://github.com/flint-fhir/flint/pull/213)) (`server/terminology.go`, `server/terminology_tx.go`, `server/terminology_tx_conformance_test.go`, `deploy/tx-tests/`, `.github/workflows/tx-conformance.yml`)**:
  - Implemented full HL7 R4 Terminology Server `txTests` conformance (`$lookup`, `$validate-code`, `$expand`, `$translate`, `$batch-validate-code`, `$subsumes`, designation/language handling, inactive/experimental/unknown code semantics) passing **20/20** official `validator_cli.jar txTests` v7.0.8 suites with 0 failures.

- **HL7 AU Patient Summary (`au_ps_v100`) & FAST Security (`fast_security`) Conformance — 41 Live HL7 Inferno Suites ([#214](https://github.com/flint-fhir/flint/pull/214)) (`server/`, `pkg/validation/`, `deploy/inferno/au_core/`)**:
  - Added `Patient/{id}/$summary?profile=http://hl7.org.au/fhir/ps/StructureDefinition/au-ps-bundle` support (`Social History`, `custodian`, `attester`, `meta.profile`), 17 AU PS `supportedProfile` entries, and AU PS profile validation rules, passing **41** live HL7 Inferno suites with 0 failures across `au_core_v100`, `au_core_v200`, `au_ps_v100`, and `fast_security`.

- **Legacy & Document Interop Conformance CI — HL7 C-CDA R2.1/4.0.0, Java HAPI HL7 v2.5.1 & IHE MHD v4.2.5 ([#215](https://github.com/flint-fhir/flint/pull/215)) (`deploy/legacy-conformance/`, `.github/workflows/legacy-interop-conformance.yml`)**:
  - Added live CI validating `$ccda`/`$import-ccda` against `hl7.cda.us.ccda#4.0.0` + HL7 R4/US Core 7.0.0, `$ingest-hl7v2` ER7 `ACK`s with Java HAPI 2.5.1 `DefaultValidation`, and `$iti-65`/`$iti-67`/`$ihe-iti-68` against `ihe.iti.mhd#4.2.5`.

- **AEGIS Touchstone Conformance Harness, CI Workflow & Expanded Connectathon `TestScript` Corpus ([#216](https://github.com/flint-fhir/flint/pull/216)) (`deploy/touchstone/`, `.github/workflows/touchstone-conformance.yml`, `server/testdata/testscripts-r4/ts-09..ts-12`)**:
  - Added 4 strict HL7 FHIR R4 Connectathon `TestScript` suites (`ts-09`..`ts-12`: basic CRUD/search/`vread`/`_history`, terminology `$lookup`/`$validate-code`/`$expand`/`$translate`/`$batch-validate-code`, `$patch`/`$everything`/IPS+AU PS `$summary`/`$validate`, Subscription `$status`/`$shlink`/`ViewDefinition/$run`/`$ccda`), expanding `TestOfficialHL7R4TestScriptCorpus` to `>= 12` suites validated with HL7 `validator_cli.jar` v7.0.8.
  - Added Python Touchstone Cloud & Local RESTful API runner (`deploy/touchstone/touchstone_client.py`), mock HTTP unit tests (`test_touchstone_client.py`), runnable conformance script (`run_touchstone_conformance.sh`), and CI workflow (`.github/workflows/touchstone-conformance.yml`).

### Fixed

- Fixed Apache Doris 4.1.x migration startup failure by using string literal `DEFAULT "false"` for `BOOLEAN` column defaults in `store/doris/schema.go` ([#217](https://github.com/flint-fhir/flint/pull/217)).
- Fixed C-CDA R2.1 export/import section conformance (`pkg/ccda/`), HL7 v2.5.1 `v2-0003`/`HL70064` mapping (`pkg/hl7v2/mapper.go`), IHE MHD `$iti-67` `fullUrl` UUID handling (`server/plandef.go`), CarePlan narrative / Must-Support strict Java Validator findings (`cmd/seed/`, `server/`), and PostgreSQL test driver isolation (`server/uscore_patch_test.go`, `server/conformance_hl7_testscript_corpus_test.go`).

### Changed

- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), Touchstone `TestScript`s, OpenAPI 3.1.0, `CapabilityStatement.software.version`, documentation, and public website version reporting to `0.8.0`.

## [0.7.3] - 2026-11-28

### Security

- **Per-Issuer `roleToScopes` Isolation in `TrustDocValidator` (`pkg/auth/validator_trustdoc.go`)**:
  - When a `TrustIssuer` explicitly defines `roleToScopes` (non-`nil`, including an empty map `{}`), `NewTrustDocValidator` now isolates that issuer to **only** its explicit `roleToScopes` map instead of merging document-level and global `FLINT_OIDC_ROLE_TO_SCOPES` mappings.
  - Issuers omitting `roleToScopes` (`nil`) preserve full backwards compatibility by inheriting `cfg.RoleToScopes` and `Document.RoleToScopes`, preventing global human IdP role names (e.g. Zitadel roles) from accidentally granting scopes to workload issuers such as OpenBao.
  - Added unit and fail-closed HTTP E2E regression tests (`TestTrustDocValidatorPerIssuerRoleToScopesIsolation` in `pkg/auth/validator_trustdoc_test.go`, `TestSecurityHardening_OpenBaoPerIssuerRoleToScopesIsolation` in `server/security_hardening_test.go`).

### Changed

- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), OpenAPI 3.1.0, `CapabilityStatement.software.version`, and public website version reporting to `0.7.3`.

## [0.7.2] - 2026-11-24

### Fixed

- **Unscoped Flat FHIR Discovery Routes & HTTP Method Guards (`server/server.go`, `server/middleware.go`, `server/tenant_routing.go`, `server/bundle.go`, `server/ratelimit.go`, `server/cdshooks_jwt.go`)**:
  - Registered flat `/fhir/r4/metadata` and `/fhir/r4/.well-known/*` discovery endpoints (`smart-configuration`, `openid-configuration`, `jwks.json`, `udap`, `service-base-urls`, `smart-brands.json`) and exempted `GET`/`HEAD`/`OPTIONS /fhir/r4/metadata` from authentication and `X-Azra-Tenant-Id` requirements when `FLINT_REQUIRE_AUTH=true` and `FLINT_REQUIRE_TENANT_HEADER=true`, fixing unscoped `CapabilityStatement` checks such as `CheckCapabilities()` / worker preflight probes.
  - Restricted `isPublicEndpoint` and `isDiscoveryFHIRPath` bypasses to `GET`, `HEAD`, and `OPTIONS` (except `oauth2` and `shlink`) and rejected `POST /fhir/r4/{tenant}` targeting reserved discovery/operational segments (`metadata`, `.well-known*`, `healthz`, `readyz`, `metrics`, `openapi.json`, `$docs`, `cds-services`, `$install-ig`, `$load-ig`, `$igs`, `$subscriptions-ws`) with HTTP `405 Method Not Allowed`.
  - Extended `server/security_hardening_test.go` (`TestSecurityHardening_OpenBaoWorkloadSubjectClaimAndTenantHeader`) to verify unscoped `GET /fhir/r4/metadata`, flat `.well-known/smart-configuration`, reserved `POST` rejections, strict `urn:uuid:` transaction bundles, and `Idempotency-Key` replay.

### Changed

- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), OpenAPI 3.1.0, `CapabilityStatement.software.version`, and public website version reporting to `0.7.2`.

## [0.7.1] - 2026-11-24

### Added

- **Configurable Workload Identity Claim & Per-Issuer CA Pinning (`pkg/auth/validator_trustdoc.go`)**:
  - **`TrustClaims.subjectClaim`**: Optional claim name on any `TrustClaims` shape (e.g. `"workload"` for OpenBao workload OIDC JWTs where `sub` is a per-entity UUID) used to match `principals` allowlists and populate `SecurityContext.principal_id` while preserving cryptographic `sub` for `AuditEvent` provenance. Missing, blank, or non-string configured `subjectClaim` values fail closed with `ErrClaimsShape`.
  - **`TrustIssuer.caCertFile`**: Optional PEM CA certificate file path per trusted issuer, building an isolated `*x509.CertPool` on that issuer's JWKS HTTP client (`https://` `jwksUrl` only, rejecting whitespace-only paths, missing/invalid PEMs, inline `jwks`, and `http://` URLs with `ErrTrustDocInvalid`) while keeping system roots untouched for other issuers.
  - Added unit and end-to-end hardening coverage (`TestTrustDocValidatorSubjectClaimAndCACertFile` in `pkg/auth/validator_trustdoc_test.go`, `TestSecurityHardening_OpenBaoWorkloadSubjectClaimAndTenantHeader` in `server/security_hardening_test.go`).

### Changed

- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), OpenAPI 3.1.0, `CapabilityStatement.software.version`, and public website version reporting to `0.7.1`.

## [0.7.0] - 2026-11-20

### Added

- **Apache Doris Production Readiness — Pure-Go MySQL Driver, Stateless Direct SQL, `tenant_<slug>` Database Isolation, `SET_VAR` Governance & Multi-Replica `RowLocker` ([#206](https://github.com/flint-fhir/flint/issues/206)) (`store/doris/`, `cmd/flintd/`, `cmd/flint-mcp/`, `cmd/loadtest/`)**:
  - **Pure-Go MySQL Wire Driver & Doris FE Connection Hardening (`store/doris/connect.go`)**: Bundled `github.com/go-sql-driver/mysql` (`CGO_ENABLED=0`), added `NormalizeDSN` (`interpolateParams=true`, `parseTime=true`, `loc=UTC`, handshake `group_commit`, connection/I/O timeouts, optional `FLINT_DORIS_REQUIRE_NON_ROOT` principal guard), `ConfigurePool`, statement-level `ResourceLimits` (`SELECT /*+ SET_VAR(workload_group, compute_group, exec_mem_limit, parallel_pipeline_task_num, query_timeout) */` via `InjectSelectSetVarHint`), and connection-pinned `group_commit` execution.
  - **Auto List Partitioning, `tenant_<slug>` DB Isolation & Configurable Replication (`store/doris/schema.go`)**: Updated `fhir_resource` to `AUTO PARTITION BY LIST (res_type)` (preserving the 13 hot partitions while supporting all 146 FHIR R4 resource types), added configurable `replication_num` (`FLINT_DORIS_REPLICATION_NUM`), split tenant-scoped vs. cluster-global DDLs (`TenantSchemaDDL` / `ClusterSchemaDDL`), and added `tenant_<slug>` database-per-tenant isolation (`FLINT_DORIS_TENANT_ISOLATION=database|shared`, `FLINT_DORIS_AUTO_PROVISION`, qualified table references without pooled `USE <db>`).
  - **Stateless Direct Doris SQL & Pluggable Multi-Replica `RowLocker` (`store/doris/direct_sql.go`, `store/doris/locker.go`)**: Persisted `ARRAY<VARCHAR>` inverted-index columns (`string_tokens`, `code_tokens`, `reference_tokens`, `uri_tokens`) and routed reads, lossless `array_contains` search pushdown, version history, `$everything`/compartment/$graph/$stats/$export/cohort counts, `Reindex`/`Expunge`/`Purge`, `AuditEvent` records, `ExportJob` state, `ClusterSecret`/`ClusterState` CAS, and OAuth2/PKCE/nonce state directly to Doris SQL when `db != nil`. Added `RowLocker` (`MemoryRowLocker` and `PostgresRowLocker` over UNLOGGED `flint_doris_row_locks` leases via `FLINT_DORIS_LOCK_POSTGRES_DSN`).

- **Production Security Hardening, Generic Multi-Issuer Auth (`TrustDocValidator`), Tenant Header Routing, Cluster Idempotency & Clinical Safeguards ([#204](https://github.com/flint-fhir/flint/issues/204)) (`proto/flint/auth/v1/auth.proto`, `pkg/auth/`, `pkg/audit/`, `store/`, `server/`, `cmd/flintd/`)**:
  - **Multi-Issuer & Multi-Tenant Auth (`pkg/auth/`, `proto/flint/auth/v1/auth.proto`)**: Extended `SecurityContext` with `TenantGrant` per-tenant maps, `issuer`, RFC 8693 `actor_subject`/`actor_issuer`, `operator_cross_tenant`, `principal_id`, `auth_scheme`, `roles`, and `platform_tenant`. Fixed Zitadel cross-tenant role leakage so roles in one organization never elevate permissions in another. Added generic **`TrustDocValidator`** (`FLINT_IDENTITY_TRUST_FILE` / `PLATFORM_IDENTITY_TRUST_FILE`, supporting `grantMap`, `list`, and `none` claim shapes, workload `TrustPrincipal` allowlists, nested `act` delegation claims, JWKS key rotation, RSA >= 2048-bit & public-only key enforcement), extended JWT signature verification (`RS256/384/512`, `PS256/384/512`, `ES256/384/512`, `P-521`, `HS256`), and added `FLINT_OIDC_JWKS_URL`, `FLINT_OIDC_SIGNING_ALGS`, and `FLINT_OIDC_ROLE_TO_SCOPES`.
  - **Fail-Closed Controls, Tenant Header Routing & Safeguards (`server/`, `cmd/flintd/`)**: Added runtime `SecurityPolicy` (`FLINT_REQUIRE_AUTH`, `FLINT_REQUIRE_TENANT_CLAIM`, `FLINT_DISABLE_UNAUTH_ENDPOINTS`, `FLINT_ALLOWED_ORIGINS` CORS allowlist), configurable `X-Azra-Tenant-Id` header + flat `/fhir/r4/...` door routing (`FLINT_TENANT_HEADER`, `FLINT_REQUIRE_TENANT_HEADER`, `TenantSlugResolver`, preserving flat `Location` headers & `Bundle.link` URLs and rejecting conflicting path vs. header tenants), tenant-scoped `Idempotency-Key` / `X-Idempotency-Key` persistence across replicas via `ClusterStateRecord` (`409 Conflict` on payload mismatch, `X-Idempotency-Replayed: true`), locked referential integrity (`FLINT_LOCK_REFERENTIAL_INTEGRITY`), local-only reference confinement (`FLINT_LOCAL_REFERENCES_ONLY`), configurable Bundle byte & entry bounds (`FLINT_MAX_BUNDLE_BYTES`, `FLINT_MAX_BUNDLE_ENTRIES`), resource type deny-lists (`FLINT_DENIED_RESOURCE_TYPES`), and per-tenant token-bucket rate limiting (`FLINT_RATE_LIMIT_RPS`, `FLINT_RATE_LIMIT_BURST`, `429 Retry-After`).
  - **Enriched `AuditEvent` Attribution (`store/`, `pkg/audit/`)**: Extended `store.AuditRecord` with `AgentIssuer`, `ActorSubject`, `ActorIssuer`, `OperatorCrossTenant`, and `RequestID` via lossless metadata encoding/hydration across PostgreSQL, SQLite WAL, and Apache Doris (zero DDL migrations) and emitted multi-agent RFC 8693 `AuditEvent` provenance + extended SHA-256 digest coverage.

- **Upstream Reference & International HL7 Conformance Expansion (`32 -> 39` Live HL7 Inferno Suites, HL7 AU Core v1.0.0/v2.0.0, ONC Service Base URLs & SMART User-Access Brands) (`server/service_base_url.go`, `server/middleware.go`, `store/`, `pkg/validation/`, `cmd/seed/`, `deploy/inferno/`, `.github/workflows/inferno.yml`)**:
  - Added unauthenticated **ONC HTI-1 Service Base URL (`GET /.well-known/service-base-urls`)** and **HL7 SMART App Launch STU2.2 User-Access Brands (`GET /.well-known/smart-brands.json`)** discovery Bundles (plus `/fhir/r4/{tenant}/.well-known/*` tenant routes, `ETag`/`Cache-Control`, `Access-Control-Allow-Origin: *`, `Endpoint`/`Organization` hierarchy, `OpenAPI`/`ConformanceMatrix` metadata, and `user-access-brands-bundle`/`user-access-brand`/`user-access-endpoint` validation) alongside global **`corsMiddleware`** for SMART STU2.2 (`OPTIONS` preflight & CORS headers).
  - Expanded **HL7 AU Core v1.0.0 & v2.0.0** server conformance: indexed AU Patient extensions (`indigenous-status`, `gender-identity` across AU/R4/US Core extension URLs), `MedicationStatement?effective` and `Condition` date search parameter metadata, all 25 AU Core + `au-diagnosticreport` profile validators, and deterministic `-suite aucore` seeding (`cmd/seed/aucore_bundles.go`).
  - Expanded automated headless HL7 Inferno CI from **`32 -> 39` live suites** across both `--store=postgres` and `--store=sqlite`: added **`service_base_url`**, **`smart_access_brands`**, **`smart_stu2_2`**, **`us_core_v501`**, and **`c4bb_v110`** in `deploy/inferno/headless/`, plus an isolated **`au_core_v100` & `au_core_v200`** runner (`deploy/inferno/au_core/`, `deploy/inferno/run-au-core.sh`).
  - Hardened upstream **SQL-on-FHIR v2** (`TestOfficialSQLOnFHIRv2ComplianceSuite` executing all 22 official suites on both PostgreSQL and live SQLite, plus expanded live Zero-JSON `$sql` vs `$run` equivalence for `forEach`, `forEachOrNull`, `getReferenceKey`, and `unionAll`) and **HL7 FHIRPath R4** (`tests-fhir-r4.xml` + positive HTTP `/$fhirpath` JSON, XML, and `?mode=inferno` verification).

- **Legacy Clinical Bridge — Pure-Go HL7 v2.x (`MLLP` & `$ingest-hl7v2`) & Bidirectional C-CDA R2.1 (`$import-ccda` & `Patient/$ccda`) (`pkg/hl7v2/`, `pkg/ccda/`, `server/hl7v2_ops.go`, `server/ccda_ops.go`, `cmd/flintd/`, `pkg/certify/`)**:
  - Added pure-Go, zero-external-dependency **HL7 v2.x (`v2.3`–`v2.8`) ER7 parser/serializer, `ACK`/`NACK` (`AA`/`AE`/`AR` + `ERR`) responder, and MLLP v1 (`0x0B ... 0x1C 0x0D`) TCP server** (`--mllp-addr` / `FLINT_MLLP_ADDR`, `--mllp-tenant` / `FLINT_MLLP_TENANT`), alongside `POST /fhir/r4/{tenant}/$ingest-hl7v2` (raw `x-application/hl7-v2+er7` and FHIR JSON/XML/Proto3 `Parameters`), deterministically and idempotently mapping `ADT^A01/A03/A04/A08`, `ORU^R01`, `VXU^V04`, and `ORM^O01` into ACID FHIR R4 `transaction` `Bundle`s with `Provenance`, SMART v2 scope enforcement on HTTP, ASTM E2147 `AuditEvent` logging, OpenTelemetry `MLLP INGEST` spans, and Prometheus counters (`flint_hl7v2_*`), verified against NIST HL7 v2.5.1 gold vectors.
  - Added pure-Go, XXE/DOCTYPE/ENTITY- and nesting-depth-hardened **C-CDA R2.1 CCD XML ↔ FHIR R4 bidirectional converter** (`pkg/ccda/`): `POST /fhir/r4/{tenant}/$import-ccda` (raw `application/cda+xml`, `Parameters` JSON/XML/Proto3, `Binary`, `DocumentReference`, plus `?persist=false` document mode) and `GET|POST /fhir/r4/{tenant}/Patient/{id}/$ccda` / `Patient/$ccda` (`application/cda+xml` or FHIR `Parameters` + `DocumentReference`) covering Patient header + all 8 core clinical CCD sections (`Problems`, `Allergies`, `Medications`, `Immunizations`, `Results`, `Vital Signs`, `Procedures`, `Encounters`), verified against ONC `§170.315(b)(1)` CCD gold specimens.
  - Expanded the automated `$certify` conformance harness (`142 -> 144` checks across 10 suites) with **`HL7V2-01`** and **`CCDA-01`**, added Hegel PBTs (`pkg/hl7v2/property_test.go`, `pkg/ccda/property_test.go`), and wired **`FuzzHL7v2Parser`** and **`FuzzCCDAParser`** into CI and scheduled fuzzing (`.github/workflows/ci.yml`, `.github/workflows/fuzz.yml`).
- **Horizontal Stateless Multi-Replica Clustering, OpenTelemetry (`OTLP/HTTP`) Distributed Tracing & Production OCI Helm Chart (`pkg/telemetry/`, `store/tracing.go`, `server/telemetry.go`, `deploy/helm/flint/`, `pkg/certify/`)**:
  - Eliminated all remaining node-local protocol state across `server/` by backing cluster secrets, sessions, and nonces through `store.Store` (`postgres` migration `006_stateless_clustering.sql`, `sqlite` WAL, `doris`, and `HybridStore`): automatic shared `RS256` (SMART OAuth2 JWT), `ES256` (SMART Health Cards), and X.509 UDAP Root CA secret convergence (`GetOrCreateClusterSecret` + `FLINT_SIGNING_KEY_PEM` / `FLINT_SHC_SIGNING_KEY_PEM`), EHR `/oauth2/launch` contexts, dynamic OAuth2 & UDAP client registrations/JWKs/trust anchors, atomic `ClaimNonce` (`jti`) replay protection across SMART `private_key_jwt`, UDAP, and CDS Hooks 2.0, complete `OAuthRefreshTokenRecord` rotation with zero RAM replay and `grant_id` cascade revocation, `in-progress`/`completed`/`failed` async Bulk `$export` & `$import` job states, `$mcp` sessions, optimistic-CAS `$shlink` records (`maxViews` & passcode lockout), WebSocket `Subscription/$bind-ws` (`wsbt-...`) single-use tokens, and `ViewDefinition` CRUD—verified by a multi-replica `Node A <-> Node B` round-robin load-balancer proxy running all **142/142 `$certify` checks** (`server/cluster_otel_test.go`).
  - Added pure-Go **OpenTelemetry (`OTLP/HTTP` v1 Binary Protobuf & JSON) Distributed Tracing** (`pkg/telemetry`, `store/tracing.go`, `--otlp-endpoint` / `FLINT_OTLP_ENDPOINT`, `--otlp-protocol`, `--otlp-sample-ratio`, `--otlp-service-name`, `--otlp-headers` / standard `OTEL_*` env vars): W3C Trace Context Level 1 (`traceparent` / `tracestate`) extraction and outbound HTTP (`pkg/txclient`) + Kafka/AutoMQ (`automq`) header propagation, `SpanKindServer` → `store.*` parent/child spans, `X-Trace-Id` response correlation, trace-correlated `slog` (`trace_id`, `span_id`), ASTM E2147 `AuditEvent` `trace-context` extensions (preserving SHA-256 hash-chain integrity), and Prometheus `flint_otlp_spans_*` metrics.
  - Added a production **OCI Helm Chart (`deploy/helm/flint`)** supporting multi-replica stateless deployments, hardened non-root `readOnlyRootFilesystem` security contexts, `/healthz` & `/readyz` probes, `PodDisruptionBudget`, `HorizontalPodAutoscaler`, zone topology spread constraints, external `existingSecret` credential mounts, OpenTelemetry & Prometheus `ServiceMonitor`, optional `flint-worker`, and post-install `seed` Job—verified in CI via `helm lint --strict`, `helm template`, and `kubeconform -strict`, and published to `oci://ghcr.io/flint-fhir/charts` in `.github/workflows/release.yml`.
  - Expanded the automated `$certify` conformance harness (`140 -> 142` checks across 10 suites) with **`CLUSTER-01`** and **`OTEL-01`**.
- **SMART-Authorized FHIR Model Context Protocol (MCP) Server & HL7 SMART Health Links (`pkg/mcp/`, `pkg/shlink/`, `server/mcp.go`, `server/shlink.go`, `cmd/flint-mcp/`, `pkg/certify/`)**:
  - Added a **SMART-on-FHIR v2 Authorized Model Context Protocol (MCP) Server** supporting both **Streamable HTTP** (`POST|GET|DELETE /fhir/r4/{tenant}/$mcp`, MCP `2025-03-26` + `2024-11-05`, `Mcp-Session-Id`, JSON-RPC 2.0 single/batch & SSE framing) and **standalone stdio CLI** (`cmd/flint-mcp` over `--store=sqlite|postgres|doris` with `--token` or `--scopes`/`--patient` flags and clean `os.Stderr` logging).
  - Exposed **9 clinical MCP tools** (`fhir_search`, `fhir_read`, `patient_summary_ips`, `patient_everything`, `run_view_definition`, `evaluate_measure`, `cds_hooks_invoke`, `validate_resource`, `create_or_update_resource`), `fhir://{tenant}/...` resources (`metadata`, `smart-configuration`, `{resourceType}/{id}`), and clinical prompts (`clinical_chart_review`, `care_gap_closure_brief`), enforcing 100% SMART v2 OAuth2 scope, patient compartment, and granular `?category=` sub-resource isolation plus ASTM E2147 `AuditEvent` (`mcp:<tool>`, `mcp:resources/read`) trails.
  - Added full **HL7 SMART Health Links (SHLinks)** issuance and zero-knowledge recipient exchange: `POST /fhir/r4/{tenant}/Patient/{id}/$shlink` (and type-level `POST /Patient/$shlink`), `POST /fhir/r4/{tenant}/Patient/{id}/$shlink-revoke`, `POST /shlink/{id}/manifest`, and `GET /shlink/{id}/content/{item}` (`application/jose`) with RFC 7516 `alg:"dir"` + `enc:"A256GCM"` compact JWE encryption, optional raw DEFLATE (`zip:"DEF"`) compression with 16 MiB zip-bomb bounds, salted constant-time passcode verification with 5-strike brute-force lockout (`429 Too Many Requests`), `exp` & `maxViews` lifecycle enforcement (`410 Gone`), `shlink:/` base64url payloads, and pure-Go ISO/IEC 18004 SVG QR code generation.
  - Expanded the automated `$certify` conformance harness (`138 -> 140` checks across 10 suites) with **`MCP-01`** and **`SHL-01`**, backed by Hegel property-based tests (`pkg/mcp/mcp_test.go`, `pkg/shlink/shlink_test.go`, `server/mcp_shlink_test.go`).
- **Expanded Headless HL7 Inferno Conformance (`20 -> 32` Live Suites) & Specialty IG `TestScript` Corpus (`ts-05`..`ts-08`) (`server/inferno_v070_ops.go`, `pkg/auth/mock.go`, `pkg/validation/validator.go`, `store/`, `cmd/seed/`, `deploy/inferno/`, `server/testdata/testscripts-r4/`)**:
  - Added **12 new live headless HL7 Inferno suites** across 9 official `inferno-framework` gems (`32` total suites on both `--store=postgres` and `--store=sqlite`):
    - **`us_quality_core_test_kit` (`us_quality_core_v050` & `us_quality_core_v100_ballot` — USCDI+ Quality V1 & Draft V2)**: Added positive & negation clinical quality profiles (`AdverseEvent`, `Communication`, `DeviceRequest` R5 backport `doNotPerform` modifier extension, `FamilyMemberHistory`, `ImagingStudy`, `MedicationAdministration`, `NutritionOrder`, `Task`, plus `not-done`/`declined`/`cancelled`/`do-not-perform` negation profiles), `do-not-perform` / `recorded-date` / `effective-time` / `event` / `topic` / `Task?patient=` search extraction, 131 `us-quality-core-*` profile validators, and `-suite usqc` seeding.
    - **`smart_health_cards_test_kit` (`smart_health_cards`) & `shc_vaccination_test_kit` (`shc_vaccination`)**: Upgraded `Patient/{id}/$health-cards-issue` and added `GET /Patient/{id}/$health-cards.smart-health-card` with RFC 7515 `ES256` (`P-256` ECDSA IEEE P1363 + RFC 7638 JWK thumbprint `kid` in `/.well-known/jwks.json`), raw RFC 1951 DEFLATE (`zip: "DEF"`) payload compression, data-minimized `resource:N` COVID-19 CVX immunization & lab bundles, and numeric `shc:/` QR chunk verification.
    - **`smart_scheduling_links_test_kit` (`smart_scheduling_links`)**: Added unauthenticated `GET /$bulk-publish` manifest and `GET /$bulk-publish-file/{Location|Schedule|Slot}.ndjson` streaming (`vaccine-location` with CDC VTrckS PINs, `vaccine-schedule`, and `vaccine-slot` booking extensions).
    - **`smart_udap_harmonization_test_kit` (`smart_udap_harmonization`)**: Added full SMART v2 + UDAP Tiered OAuth harmonization (`fhirContext`, `intent`, `tenant`, `patient`, `encounter`, `need_patient_banner`, `smart_style_url`, OIDC `fhirUser`, and UDAP X.509 `private_key_jwt` refresh token rotation with and without scope parameters).
    - **`uds_plus_test_kit` (`uds_plus` — HRSA UDS+ v2.0.0)**: Added HIPAA Safe Harbor de-identified `Parameters` import manifest (`GET /$uds-plus-manifest`), 16 NDJSON data streams (`GET /$uds-plus-ndjson/{stream}`), and 20 individual profile endpoints (`GET /$uds-plus-resource/{slug}`).
    - **`cancer_pathology_data_sharing_test_kit` (`cpds_data_access` & `cpds_report_generation`)**: Added US Core v5.0.1 profile/cohort support (`-suite cpds`) and `GET/POST /Patient/{id}/$pathology-exchange-bundle` (`us-pathology-exchange-bundle` with DataAbsentReason extension/CodeSystem & `missingData=hide` support).
    - **`cancer_registry_reporting_test_kit` (`ccrr_ehr` & `ccrr_v100_report_generation`)**: Added mCODE v3.0.0 EHR data access (`-suite ccrr`, `Primary`/`Secondary` cancer conditions, TNM staging, cancer `MedicationRequest`/`MedicationAdministration`, radiotherapy course summary) and upgraded `Patient/{id}/$cancer-registry-report` (`ccrr-content-bundle` across all 15 `Composition` sections including ODH `odh-UsualWork`).
    - **`at_home_in_vitro_test_kit` (`at_home_test_kit`)**: Added `GET/POST /Patient/{id}/$home-lab-report` generating HL7 At-Home In-Vitro Test Report (`Bundle-at-home-in-vitro-test`) `R01` message Bundles.
  - Expanded the vendored declarative HL7 R4 `TestScript` conformance corpus (`server/testdata/testscripts-r4/ts-05..ts-08`, `8` suites total) covering **Da Vinci CDex** (`$cdex-submit-attachment`, `$cdex-request`, `$cdex-poll`, `$cdex-sign`, `$cdex-verify-signature`), **Da Vinci ATR** (`$member-add`, `$member-remove`, `$confirm-attribution-list`, `$atr-summary`, `$davinci-data-export`), **Da Vinci DEQM & PCT** (`$submit-data`, `$collect-data`, `$care-gaps`, `$gfe-submit`, `$pct-aeob-summary`), and **IHE MHD, PACIO & CodeX mCODE** (`$iti-65`, `$iti-67`, `$ihe-iti-68`, `$pacio-pfe-record`, `$pacio-cognitive-assess`, `$adi-document`, `$stage-cancer`, `$mcode-genomics-report`, `$mcode-summary`) across JSON and XML wire formats on SQLite and PostgreSQL.

### Changed

- Synchronized runtime, container, OCI Helm chart (`deploy/helm/flint/Chart.yaml`), installer, analytics (`analytics/pyproject.toml` & `analytics/uv.lock`), OpenAPI 3.1.0, `CapabilityStatement.software.version`, and public website version reporting to `0.7.0`.

## [0.6.0] - 2026-11-17

### Added

- **Upstream HL7 `FHIR/fhir-test-cases` R4 Conformance Vectors & Expanded `TestScript` Corpus (`pkg/fhirxml/testdata/hl7-r4`, `pkg/validation/testdata/hl7-r4`, `server/testdata/patch-r4`, `server/testdata/testscripts-r4`, `server/testscript_ops.go`)**:
  - Vendored official upstream HL7 `FHIR/fhir-test-cases` R4 canonical `XML <-> JSON` specimen pairs & standalone R4 XML resources (`17` XML + `48` JSON examples across 45+ resource types, including `observation-decimal` extreme `Decimal` trailing-zero / `10^18` / `1e-245` / `-1e245` precision, primitive extensions, contained resources, and XML comments), positive & negative R4 `StructureDefinition`/invariant/choice `[x]` validation vectors (`bundle-with-no-type.json`, `obs-6`, `obs-7`, `pat-1`, `dom-3`, `bdl-3`), and official RFC 6902 (`json-patch-tests.json`) + HL7 R4 FHIRPath Patch (`fhir-patch-tests.xml`, 32 cases) suites with zero external network dependencies.
  - Enhanced `TestScript/$evaluate` (`server/testscript_ops.go`) with native `application/fhir+xml` request/response serialization & deserialization, dynamic `${variable}` interpolation inside fixture bodies, and `validateProfileId` assertions, and added a 4-suite declarative HL7 R4 `TestScript` corpus (`server/testdata/testscripts-r4/*.json`) covering conditional CRUD (`If-None-Exist`, conditional `PUT`/`DELETE`), `If-Match` optimistic locking (`200` & `412`), FHIRPath `PATCH`, `_history`/`vread`, forward-chained & reverse-chained (`_has`) search, `_include`/`_revinclude`, atomic `transaction` `urn:uuid:` rewriting & rollback isolation, `batch` Bundles, `$validate`, `$everything`, `Measure/$evaluate-measure`, and `XML <-> JSON` wire parity across SQLite and PostgreSQL.
- **HL7 UDAP Security v1.0.0 (`udap_security_test_kit`), Da Vinci CRD v2.0.1/v2.2.1 (`davinci_crd_test_kit`) & Da Vinci DTR v2.0.1/v2.2.0 (`davinci_dtr_test_kit`) Headless Inferno Conformance (`server/udap.go`, `server/crd_dtr.go`, `pkg/auth/jwt.go`, `pkg/validation/`, `deploy/inferno/`)**:
  - Added full **HL7 UDAP Security v1.0.0** (`udap_security`) X.509 PKI & OAuth 2.0 server conformance: RS256 `x5c`-signed `signed_metadata` on `GET /.well-known/udap` and `GET /fhir/r4/{tenant}/.well-known/udap`, server Root CA & CRL distribution (`GET /oauth2/udap-ca.pem`, `GET /oauth2/udap.crl`), dynamic trust anchor registration (`POST /oauth2/udap-trust-anchor`), RFC 7591 / UDAP `software_statement` Dynamic Client Registration (`201 Created` / `200 OK` update / cancellation / SAN & trust-chain verification), B2B `client_credentials` (`hl7-b2b` extension & `jti` replay protection), and `authorization_code` X.509 `private_key_jwt` authentication.
  - Added full **HL7 Da Vinci Coverage Requirements Discovery (CRD) v2.0.1 & v2.2.1** (`crd_server` & `crd_server_v221`) conformance: `RS384` + `ES384` CDS Hooks 2.0 Client JWS verification, all 6 CRD CDS Hooks (`crd-appointment-book`, `crd-encounter-start`, `crd-encounter-discharge`, `crd-order-dispatch`, `crd-order-select`, `crd-order-sign`), `davinci-crd.version` & `davinci-crd.configuration-options` (`coverage-info`, `external-reference`, `instructions`), `ext-coverage-information` `systemActions` covering all 16 Must-Support sub-extensions, CRD Logical Model `$validate` support (`CRDHooksRequest`, `CRDHooksResponse*`), and all 4 v2.2.1 Specific Coverage Responses (`technical`, `no-member-found`, `coverage-not-found`, `no-active-coverage`).
  - Added full **HL7 Da Vinci Documentation Templates and Rules (DTR) v2.0.1 & v2.2.0** (`dtr_payer_server` & `dtr_payer_server_v220`) conformance: `POST /Questionnaire/$questionnaire-package` (`coverage` + `questionnaire`/`context`/`order` slices, standard & adaptive `DTR-QPackageBundle` assembly, CQL + ELM `Library` & `alternativeExpression`, contained safe XHTML `Binary`, and unexpanded `ValueSet/$expand` integration), multi-step `POST /Questionnaire/$next-question` adaptive progression, and `POST /Questionnaire/$log-questionnaire-errors`, expanding automated CI to **20 live HL7 Inferno suites** across PostgreSQL and SQLite.
- **CARIN Blue Button v2.0.0 (`carin_for_blue_button_test_kit`), Da Vinci PDex v2.0.0 (`davinci_pdex_test_kit`) & Da Vinci PAS v2.2.1 (`davinci_pas_test_kit`) Headless Inferno Conformance (`server/`, `store/`, `pkg/validation/`, `cmd/seed/`, `deploy/inferno/`)**:
  - Added full **CARIN IG for Blue Button v2.0.0** (`c4bb_v200`) server conformance: `ExplanationOfBenefit` search parameter extraction (`service-date`, `service-start-date`, `billable-period-start`, `payee`, `care-team`, `provider`, `insurer`, `coverage`, `_include=ExplanationOfBenefit:*`), all 5 C4BB EOB subtype profiles (`Inpatient-Institutional`, `Outpatient-Institutional`, `Oral`, `Pharmacy`, `Professional-NonClinician`), SMART v1 `.read` scope discovery, and `-suite c4bb` cohort seeding.
  - Added full **HL7 Da Vinci Payer Data Exchange (PDex) v2.0.0** (`pdex_payer_server`) conformance: strict 1-parameter HRex `hrex-parameters-member-match-out` (`MemberIdentifier`) output on `POST /Patient/$member-match`, 422 `OperationOutcome` zero- and multi-match verification, `Patient/$everything` & `Patient/$export` workflow integration, `pdex-priorauthorization` / `pdex-device` / `pdex-medicationdispense` / `pdex-provenance` + US Core v3.1.1 profile support, and `-suite pdex` cohort seeding.
  - Added full **HL7 Da Vinci Prior Authorization Support (PAS) v2.2.1** (`davinci_pas_server_suite_v221`) conformance: `PASSubscriptionTopic` (`org-identifier=` filter criteria) rest-hook registration, `POST /Claim/$submit` returning `profile-pas-response-bundle` `collection` `Bundle`s (`A1` Certified, `A3` Not Certified, `A4` Pending with asynchronous finalized `A1` rest-hook `event-notification` `Bundle` delivery, 4-step `profile-claim-update` add/modify/cancel sequences, and full `CommunicationRequest`/`Task` Must-Support synthesis), `POST /Claim/$inquire` returning `Parameters` (`return` -> `profile-pas-inquiry-response-bundle` with `spec-47` replaced authorization number & `spec-44` DAR support), and HTTP 400 `OperationOutcome` validation on malformed/empty `Bundle` inputs.
- **HL7 International Patient Summary (`ips_test_kit`), Da Vinci Plan-Net (`davinci_plan_net_test_kit`) & US Drug Formulary (`davinci_us_drug_formulary_test_kit`) Headless Inferno Conformance (`server/ips_davinci.go`, `store/`, `cmd/seed`, `deploy/inferno/`)**:
  - Upgraded `Patient/{id}/$summary` (`Bundle-uv-ips` / `Composition-uv-ips`) with absolute `Bundle.entry.fullUrl` URIs, RFC 4122 `urn:uuid:` document identifiers, `Composition.text`, problem-list `Condition` filtering, and 1-hop target reference closure, passing `ips_test_kit` (`ips_v110`) headlessly on PostgreSQL and SQLite.
  - Added full Da Vinci PDex Plan-Net v1.1.0 (`davinci_plan_net_server_v110`) and US Drug Formulary v2.0.1 (`davinci_us_drug_formulary_v201`) search parameter extraction (`PractitionerRole?network`, `Organization?coverage-area`, `InsurancePlan?formulary-coverage` / `plan-type` / `coverage-type`, `Basic?formulary` / `status` / `period` / `pharmacy-benefit-type` / `drug-tier`, `MedicationKnowledge?drug-name` / `doseform`, polymorphic `Location?partof.*` forward chaining, `HealthcareService?service-category` / `service-type`, `OrganizationAffiliation?primary-organization` / `service`), `CapabilityStatement` profile/`instantiates` advertisement, and deterministic `-suite plannet` / `-suite formulary` cohorts in `cmd/seed`.
- **HL7 FHIR R4 eCQM / Da Vinci DEQM `Measure/$evaluate-measure` Stratifiers, Supplemental Data & Report Modes (`server/cqm_stratifiers_sde.go`, `server/cqm_cds.go`)**:
  - Added single-component (`Measure.group.stratifier.criteria` → `stratum.value`) and multi-component (`Measure.group.stratifier.component[]` → `stratum.component[]`) FHIRPath cohort stratification enforcing the FHIR R4 `value.exists() xor component.exists()` invariant, per-stratum population counts (`initial-population`, `denominator`, `denominator-exclusion`, `denominator-exception`, `numerator`, `numerator-exclusion`), and proportion `measureScore` calculation.
  - Added `Measure.supplementalData` (`sde-sex`, `sde-race`, `sde-ethnicity`, `sde-payer`, and custom FHIRPath SDEs) evaluation emitting summarized `Observation` resources (`cqf-measureInfo` extension + `component[count].valueInteger`) in `MeasureReport.contained` linked via `extension-criteriaReference` in `MeasureReport.evaluatedResource`.
  - Added full `reportType=individual`, `reportType=subject-list` (contained `List` resources per group population and per stratum population), `reportType=summary`, and `subject=Group/{id}` cohort filtering across FHIR JSON, FHIR R4 XML (`application/fhir+xml`), and binary Proto3 (`application/x-protobuf`) wire formats, backed by Hegel stratifier partition conservation and `subject-list` bijection property tests (`server/ecqm_stratifiers_sde_test.go`).
- **HL7 Da Vinci HRex `Patient/$member-match` & CDS Hooks 2.0 Cryptographic JWS Verification (`server/ips_davinci.go`, `server/cdshooks_jwt.go`, `pkg/auth/jwt.go`, `cmd/flintd`)**:
  - Upgraded `POST /fhir/r4/{tenant}/Patient/$member-match` to full Da Vinci HRex STU 1.0/1.1 conformance supporting `MemberPatient`, `CoverageToMatch`, optional `CoverageToLink` persistence, and optional `Consent` active/permit/period validation & persistence, deterministic DOB/coverage conflict guards, `422 Unprocessable Entity` on zero or ambiguous multi-matches, JSON/XML/Proto3 wire negotiation, and ASTM E2147 `AuditEvent` patient attribution.
  - Added RFC 7515 asymmetric `ES256`, `ES384`, and `RS256` CDS Client JWS caller verification (`iss`, `aud`, `exp`, `iat`, atomic `jti` replay cache, static `FLINT_CDS_HOOKS_JWKS_JSON` trust anchors, SSRF-hardened `FLINT_CDS_HOOKS_JKU_ALLOWLIST` dynamic `jku` fetching with TTL cache, and `FLINT_CDS_HOOKS_REQUIRE_JWT` strict mode) across all CDS Hooks 2.0 discovery, invocation, `$dsi-attributes`, and `/feedback` endpoints with ASTM E2147 `AuditEvent` logging on verification failures.
- **Expanded Headless HL7 Inferno Conformance CI — US Core v8.0.0, ONC `(g)(10)` HTI-1 & Subscriptions R5 Backport ([`.github/workflows/inferno.yml`](.github/workflows/inferno.yml), [`deploy/inferno/headless/`](deploy/inferno/headless/))**:
  - Added **US Core Server v8.0.0 (USCDI v5)** (`us_core_v800` in `us_core_test_kit ~> 1.2`), including `us-core-adi-documentreference` and `us-core-observation-adi-documentation` profile validation, `CapabilityStatement` advertisement, and deterministic cohort fixtures (`cmd/seed`).
  - Added **ONC § 170.315(g)(10) Standardized API Certification** (`g10_certification` in `onc_certification_g10_test_kit ~> 8.1`) across standalone/EHR launches, token revocation, invalid `aud`/PKCE rejection, SMART v2 fine-grained scopes, asymmetric launch, and Bulk Data v2.0.0.
  - Added **HL7 Subscriptions R5 Backport IG v1.1.0 FHIR R4 Server Suite** (`subscriptions_r5_backport_r4_server` in `subscriptions_test_kit ~> 0.13`) verifying live `rest-hook` handshake/heartbeat/event-notification `Bundle` delivery, `CapabilityStatement` topic discovery, `$status`, and invalid subscription rejection across PostgreSQL and SQLite.
- **Stateful Differential & Wire-Isomorphism Property-Based Testing (`store/`, `pkg/fhirxml`, `pkg/txclient`, `server/`)**:
  - Added `hegel.RunStateful` differential state-machine verification across `postgres`, `sqlite` (including `LoadFromDB` crash recovery), `doris`, and `HybridStore`, plus UCUM and `_filter` Boolean algebra PBTs (`store/differential_property_test.go`).
  - Added 4-way lossless `FHIR JSON <-> FHIR R4 XML <-> google/fhir Proto3` wire isomorphism PBTs (including exact `Decimal` trailing-zero lexeme preservation) and DTD/ENTITY XXE rejection (`pkg/fhirxml/property_test.go`, `pkg/fhirutil/json_codec.go`).
  - Added live SQL-on-FHIR v2 `ViewDefinition/$run` vs `ViewDefinition/$sql?dialect=sqlite` differential execution oracle, FHIRPath Kleene 3-valued logic laws, RFC 6455 WebSocket framing/fragmentation PBTs, Patch/Transaction atomicity PBTs, and `pkg/txclient` stateful LRU/TTL cache verification.
- **Continuous Native Fuzzing, Concurrency Contention, `govulncheck` & XML `$certify` Hardening (`.github/workflows/ci.yml`, `.github/workflows/fuzz.yml`, `server/concurrency_hardening_test.go`, `pkg/certify`)**:
  - Wired `FuzzXMLRoundTrip` and `FuzzWebSocketFrames` into CI alongside a scheduled deep-fuzz workflow, `govulncheck ./...` static vulnerability gate, parallel `-race` optimistic locking (`If-Match` / `CreateOnly` / `If-None-Exist`) contention tests, and `application/fhir+xml` `$certify` checks.

### Changed

- Synchronized runtime, container, installer, analytics, OpenAPI 3.1.0, `CapabilityStatement.software.version`, and public website version reporting to `0.6.0`.

### Fixed

- Fixed `google.fhir.r4.core.Time` primitive wrapper recognition (`<availableStartTime value="..."/>`) and `Narrative.div` literal newline/tab XHTML serialization in `pkg/fhirxml`, enforced polymorphic `choice[x]` mutual exclusion + `Bundle.type` (`1..1`) + base `Device.type` (`0..1`) in `pkg/validation`, and made `ApplyFHIRPatch` (`server/patch.go`) descriptor-aware for scalar vs repeating fields (e.g., `Patient.contact.name` `0..1` vs `Patient.name` `0..*`) and empty `Parameters` no-op diffs.
- Wrapped `sqlite.Store.ExecuteTransactionBundle` in an explicit ACID `sql.Tx` and synchronized SQLite SQL table deletes in `PurgePatientCompartment` and `ExpungeResources` so aborted bundle rollbacks and `LoadFromDB` crash recovery match in-memory state identically (`store/sqlite/store.go`).
- Fixed prefix `not(expr)` evaluation in `evalFHIRPathExpr` (`ViewDefinition/$run`) to match `ViewDefinition/$sql` `NOT (...)` transpilation (`server/fhirpath_engine.go`).

## [0.5.0] - 2026-11-14

### Added

- **Bidirectional HL7 FHIR R4 XML Wire Format (`pkg/fhirxml`, `server/xml_wire.go`)**:
  - Added pure-Go, zero-external-dependency HL7 FHIR R4 XML (`http://hl7.org/fhir`) ↔ FHIR JSON / `google/fhir` Proto3 transcoder (`pkg/fhirxml`) covering all 146 R4 resource types, `value="..."` primitive attributes, shadow `_field` primitive `id`/`extension` elements, `Extension.url` XML attributes, raw `Narrative.div` XHTML (`http://www.w3.org/1999/xhtml`), inline `<contained>` and `<Bundle><entry><resource>` wrappers, polymorphic `[x]` choice elements, deterministic `StructureDefinition` element ordering, XXE/DOCTYPE/ENTITY & depth-limit hardening, and round-trip fuzzing (`FuzzXMLRoundTrip`).
  - Wired end-to-end HTTP content negotiation (`Accept: application/fhir+xml`, `application/xml`, `text/xml` with `;q=` quality factors, `Content-Type` fallback, and `?_format=xml|application/fhir+xml`) across CRUD, `vread`, `_history`, Search, `batch`/`transaction` `Bundle`, `PATCH`, `$validate`, `$convert`, terminology operations, `PlanDefinition/$apply`, `OperationOutcome` diagnostics, and `CapabilityStatement.format`.
- **Real-Time FHIR R4 & R5 Backport Subscriptions Push Streaming — WebSockets & CloudEvents v1.0 (`server/subscriptions.go`)**:
  - Added pure-Go RFC 6455 WebSocket `Subscription` channel (`channel.type = "websocket"`) on `GET /fhir/r4/$subscriptions-ws` and `GET /fhir/r4/{tenant}/$subscriptions-ws`, supporting direct `bind <id>` and R5 Backport token-bound `bind : <token>` (`Subscription/$bind-ws` & `$get-ws-binding-token`), initial `bound <id>` / `handshake` `SubscriptionStatus` frames, periodic `ping <id>` keepalive heartbeats, real-time R5 Backport `history` notification `Bundle` (`empty`, `id-only`, `full-resource`) push delivery, and tenant isolation.
  - Added CNCF CloudEvents v1.0 (`application/cloudevents+json` and `application/cloudevents-batch+json`) `rest-hook` webhook envelope formatting (`specversion: "1.0"`, `type: "org.hl7.fhir.r4.subscription.<ResourceType>"`, `source`, `subject`, `datacontenttype`, `data`) with `flint_subscription_ws_active_connections` and `flint_subscription_ws_messages_sent_total` Prometheus metrics.
- **External FHIR R4 Terminology Server Federation (`pkg/txclient`, `server/terminology.go`)**:
  - Added thread-safe, bounded-timeout external FHIR R4 terminology federation client (`pkg/txclient`) with in-memory LRU + TTL caching (`--tx-server-url` / `FLINT_TX_SERVER_URL`, `--tx-timeout` / `FLINT_TX_TIMEOUT`, `--tx-cache-ttl` / `FLINT_TX_CACHE_TTL`, `--tx-cache-max-entries` / `FLINT_TX_CACHE_MAX_ENTRIES`, `--tx-auth-header` / `FLINT_TX_AUTH_HEADER`, `--tx-fail-open` / `FLINT_TX_FAIL_OPEN`).
  - Wired transparent upstream fallback delegation across `ValueSet/$expand`, `ValueSet/$validate-code`, `CodeSystem/$lookup`, `CodeSystem/$validate-code`, `CodeSystem/$subsumes`, `:in` / `:not-in` terminology search modifiers, and `strength: "required"` `ElementDefinition.binding` `ValueSet` validation when code systems or value sets are not locally loaded, plus `flint_tx_federation_requests_total` and `flint_tx_federation_cache_hits_total` Prometheus metrics.
- **Full HL7 Inferno SMART App Launch STU2 Conformance (`deploy/inferno/headless/run_suites.rb`, `server/smart.go`)**:
  - Automated headless OAuth2/PKCE (`S256`) browser-redirect, EHR launch (`/oauth2/launch`), OpenID Connect `id_token` (`fhirUser`), refresh token rotation & downscoping, token introspection/revocation, and confidential asymmetric `ES384` `private_key_jwt` standalone launch execution in HL7 Inferno CI (`smart_stu2` 60/60 + `smart_stu2_asymmetric` 20/20 — **896 passing leaf tests** across PostgreSQL and SQLite).

### Changed

- Synchronized runtime version reporting (`0.5.0`) across `flintd --version`, `CapabilityStatement.software.version`, OpenAPI 3.1.0 `info.version`, `Dockerfile`, `analytics/pyproject.toml`, `install.sh`, `README.md`, and `site/`.

### Fixed

- Bootstrapped public [`flint-fhir/homebrew-tap`](https://github.com/flint-fhir/homebrew-tap) (`brew install flint-fhir/tap/flint`) and fixed job-level `env: HOMEBREW_TAP_TOKEN` conditional evaluation in [`.github/workflows/release.yml`](.github/workflows/release.yml).

## [0.4.0] - 2026-11-13

### Added

- **HL7 FHIR R4 NPM (`.tgz`) Implementation Guide Package Loader (`pkg/igloader`, `server/ig_ops.go`)**:
  - Added pure-Go `.tgz` / `package/` HL7 NPM archive loader (`pkg/igloader`) with streaming decompression caps, path-traversal/symlink rejection, `fhirVersions` compatibility checks (`4.0.x`), SHA-256 package digests, and native Go fuzzing (`FuzzLoadTGZBytes`).
  - Added startup CLI flags (`--ig-package`, `--ig-load-examples`) and environment variables (`FLINT_IG_PACKAGES`, `FLINT_IG_LOAD_EXAMPLES`, `FLINT_IG_TENANT`, `FLINT_ALLOW_LOCAL_IG_PATH_INSTALL`) to boot `flintd` with pre-installed national, specialty, or custom enterprise IGs.
  - Added runtime HTTP operations (`POST /fhir/r4/{tenant}/$install-ig`, `POST /fhir/r4/{tenant}/$load-ig`, `GET /fhir/r4/{tenant}/$igs`) with automatic `StructureDefinition` validator registration, `CodeSystem`/`ValueSet` terminology indexing, `PlanDefinition`/`ActivityDefinition`/`Library`/`Questionnaire`/`Measure` artifact persistence, custom `SearchParameter` compilation & optional historical `$reindex`, live `CapabilityStatement.implementationGuide` / `rest.resource.supportedProfile` advertisement, and ASTM E2147 `AuditEvent` recording.
  - Added exact versioned `url|version` `StructureDefinition` profile resolution and `strength: "required"` `ElementDefinition.binding` `ValueSet` membership enforcement during `$validate` and profile-constrained writes.
- **Full FHIR R4 Structural, FHIRPath Semantic & Referential Integrity Conformance**:
  - Added compile-time FHIRPath R4 AST semantic type-checking (`ValidateSemantics`) enforcing `StructureDefinition` element existence and operator compatibility prior to runtime evaluation.
  - Added `StructureDefinition` element slicing & discriminator validation (`value`, `pattern`, `type`, `profile`, `exists`, plus `slicing.rules = "closed"` rejection and per-slice `min`/`max` cardinality enforcement).
  - Added strict referential integrity mode (`--referential-integrity=strict` / `FLINT_REFERENTIAL_INTEGRITY=strict`) rejecting dangling local references on write (`422 Unprocessable Entity`), enforcing intra-transaction `Bundle` reference ordering, and blocking deletes of inbound-referenced targets (`409 Conflict`) unless `?_cascade=delete` is requested.
  - Expanded headless **HL7 Inferno Conformance CI** ([`.github/workflows/inferno.yml`](.github/workflows/inferno.yml), [`deploy/inferno/headless/run_suites.rb`](deploy/inferno/headless/run_suites.rb)) to execute **US Core Server v7.0.0** (USCDI v4 — all 26 profiles) and **HL7 International Patient Access (IPA) v1.0.0** alongside US Core v6.1.0, SMART App Launch STU2, and Bulk Data v2.0.0 on both PostgreSQL and SQLite.
- **Pure-Go Embedded SDK, Homebrew Tap & Zero-Dependency POSIX Installer**:
  - Added [`examples/embedded-sqlite/`](examples/embedded-sqlite/) demonstrating `CGO_ENABLED=0` library embedding of `server.Server` + `store/sqlite` inside standard `net/http` Go applications (verified in CI).
  - Added SHA-256 verified POSIX `install.sh` installer and automated multi-arch (`darwin/arm64`, `darwin/amd64`, `linux/arm64`, `linux/amd64`) GitHub Release archive & Homebrew tap (`flint-fhir/tap/flint`) publishing in [`.github/workflows/release.yml`](.github/workflows/release.yml).

### Changed

- **Physical Decoupling of Storage Domain & Search Extractors (`store/`, `gen/go/searchidx/`)**:
  - Relocated all backend-neutral domain models, search parameter parsers, compartment definitions, and `proto2type`-generated search index extractors out of `store/postgres` into `store/` and `gen/go/searchidx/`, eliminating cross-backend package imports from `server/`, `store/sqlite/`, and `store/doris/`.
- Synchronized runtime version reporting (`0.4.0`) across `flintd --version`, `CapabilityStatement.software.version`, OpenAPI 3.1.0 `info.version`, `Dockerfile`, `analytics/pyproject.toml`, `README.md`, and `site/`.

### Fixed

- Enforced mean systolic (`96608-5`) and mean diastolic (`96609-3`) LOINC component code validation on `us-core-average-blood-pressure` `Observation` resources.

## [0.3.0] - 2026-11-11

### Added

- **Decoupled FHIR R4 API Layer & Pluggable Storage Architecture (`store/`)**:
  - Cleanly separated the storage-agnostic FHIR R4 HTTP/clinical API layer (`server/`, `pkg/*`) from physical persistence via [`store.Store`](store/store.go) (operational CRUD/Search/History/Audit/OAuth2/Export contract), [`store.AnalyticalStore`](store/store.go) (columnar OLAP pushdown contract), and [`store.HybridStore`](store/hybrid.go) (real-time dual-plane OLTP→OLAP replication and `POST /fhir/r4/{tenant}/$sync-analytics` historical backfill).
  - **Embedded SQLite WAL Backend (`store/sqlite`)**: Pure-Go (`CGO_ENABLED=0`), zero-external-dependency operational and analytical backend (`--store=sqlite`, `--sqlite-dsn=flint.db` or `:memory:`) with 100% API and certification parity.
  - **Apache Doris MPP Backend (`store/doris`)**: Cloud-native Unique Key Merge-on-Write (MoW) columnar + `ARRAY<VARCHAR>` inverted-index backend with 13 zero-blob US Core resource tables (`VARBINARY` Proto3 + typed columns), runnable standalone (`--store=doris`) or paired as an OLAP replica (`--store=postgres --analytics-store=doris`).
  - **Hybrid Operational + Analytical Mode (`--analytics-store=doris|sqlite`)**: Sub-10ms ACID transactions on PostgreSQL paired with real-time replicated OLAP pushdown for `Observation/$stats`, Bulk Data `$export`, and population cohort counts.
- **Zero-JSON Binary Protobuf HTTP Wire Transport**:
  - End-to-end `application/x-protobuf` and `application/fhir+protobuf` (`google.fhir.r4.core.*`) content negotiation across CRUD, Search `Bundle`, `batch`/`transaction` `Bundle`, Conditional operations, and `PATCH`, plus binary load-testing support (`cmd/loadtest -wire=proto`).
- **HL7 SQL-on-FHIR v2 Engine (`ViewDefinition`)**:
  - In-memory `protoreflect` tabular runner (`ViewDefinition/$run` supporting `json`, `ndjson`, `csv`, and `tsv` output formats) and Bulk Data v2 export integration (`ViewDefinition/$export`).
  - Zero-JSON multi-dialect SQL compiler (`ViewDefinition/$sql?dialect=postgres|sqlite|doris`) supporting `select`, `column`, nested `forEach` / `forEachOrNull` (including scalar unnesting over FHIRPath `split()` and `toChars()`), `unionAll`, `where`, `constant`, `ofType()`, `extension()`, `getResourceKey()`, and `getReferenceKey()`.
- **35+ National & Specialty HL7 Implementation Guides & 130+ Clinical Operations**:
  - Expanded built-in IG and clinical operations coverage across US Core v6.1.0 & v7.0.0 (USCDI v3 & v4), ONC `(g)(10)` & HTI-1 `(b)(11)`, SMART App Launch v2.0.0 & Backend Services (`private_key_jwt`), UDAP Dynamic Registration, Da Vinci (HRex, PDex, CRD, DTR, PAS, CDex, ATR, DEQM, PCT, PCDE, Alerts, Risk Adjustment), CARIN Blue Button, ONC FAST NDH, Gravity SDOH, CodeX mCODE, PACIO, Vulcan RWD/eSource/ePI, Public Health (eCR, ELR, IIS, SANER, NHSN), HL7 IPS (`$summary`), HL7 IPA, Subscriptions Backport (`$status`, `$events`), HL7 SDC (`$populate`, `$extract`), Clinical Reasoning (`PlanDefinition/$apply`, `ActivityDefinition/$apply`, `Library/$evaluate`), CDS Hooks v2.0, and `TestScript/$evaluate`.
- **137-Check Automated Conformance & Certification Suite (`$certify`) & Upstream HL7 Test Harnesses**:
  - Expanded [`pkg/certify`](pkg/certify/certify.go), `cmd/certify`, and `GET|POST /fhir/r4/{tenant}/$certify` to **137 checks across 10 conformance suites**, verified identically across PostgreSQL, SQLite WAL, Apache Doris, and HybridStore topologies.
  - Wired all **22 official `FHIR/sql-on-fhir-v2` JSON test suites (144/144 tests)** against `ViewDefinition/$run` and verified live `ViewDefinition/$sql` compiled SQL execution parity on SQLite (`modernc.org/sqlite`) and PostgreSQL.
  - Wired the full **HL7 FHIRPath R4 `tests-fhir-r4.xml` specification corpus (1,050+ runtime vectors)** and **Synthea R4 US Core multi-patient `Bundle` parity** across all 5 runtime topologies (`postgres`, file-backed `sqlite` WAL, `doris`, `hybrid-postgres+doris`, and `hybrid-postgres+sqlite`).
  - Added headless **HL7 Inferno Conformance CI** ([`.github/workflows/inferno.yml`](.github/workflows/inferno.yml), [`deploy/inferno/headless/`](deploy/inferno/headless/)) executing official `us_core_test_kit` (`v6.1.0`), `smart_app_launch_test_kit` (`STU2` Backend Services `ES384` `private_key_jwt` + RFC 7591 `/oauth2/register`), and `bulk_data_test_kit` (`v2.0.0`) against live `flintd` on both PostgreSQL and SQLite.
- **Architecture Documentation**:
  - Added [`docs/architecture.md`](docs/architecture.md) detailing the strict architectural boundary between Flint's FHIR R4 API layer and its pluggable storage & analytical plane.

### Fixed

- Aligned `Taskfile.yaml` `run-sqlite` environment variables (`FLINT_STORE_BACKEND=sqlite FLINT_SQLITE_DSN=flint.db`) and `README.md` configuration tables with `cmd/flintd` CLI/env resolution.
- Synchronized runtime version reporting (`0.3.0`) across `flintd --version`, `CapabilityStatement.software.version` (`GET /fhir/r4/metadata`), OpenAPI 3.1.0 `info.version` (`GET /fhir/r4/openapi.json`), `Dockerfile`, and `analytics/pyproject.toml`.

## [0.2.0] - 2026-04-06

### Added

- **Physical Schema-per-Tenant Isolation (`--tenant-isolation=schema`)**:
  - Dedicated `tenant_<slug>` PostgreSQL schemas isolating `fhir_resources`, `_history`, `spidx_*` search indexes, `AuditEvent` logs, and Bulk `$export` jobs per tenant, alongside shared-table PostgreSQL RLS mode (`--tenant-isolation=shared`) and per-transaction role switching (`FLINT_TENANT_ROLE_SWITCH`).

## [0.1.0] - 2026-03-31

### Added

- Initial open-source release of **Flint FHIR R4 Server**:
  - `google/fhir` R4 Protocol Buffer canonical persistence (`BYTEA`, zero JSONB) and 6 HAPI-style covering `spidx_*` B-tree search tables.
  - Core FHIR R4 CRUD, versioning (`ETag` / `If-Match`), `Bundle` (`batch` / `transaction`), SMART on FHIR v2 JWT auth, ASTM E2147 `AuditEvent` logging, Bulk Data `$export`, OpenAPI 3.1.0 & `$docs` sandbox, and optional AutoMQ → Apache Iceberg → SQLMesh CDC lakehouse add-ons.
