# Graph Report - flint  (2026-12-04)

## Corpus Check
- 464 files · ~1,418,058 words
- Verdict: corpus is large enough that graph structure adds value.

## Summary
- 6674 nodes · 21038 edges · 219 communities (158 shown, 54 thin omitted)
- Extraction: 92% EXTRACTED · 8% INFERRED · 0% AMBIGUOUS · INFERRED: 1583 edges (avg confidence: 0.85)
- Token cost: 0 input · 0 output

## Graph Freshness
- Built from commit: `52662e0d`
- Run `git rev-parse HEAD` and compare to check if the graph is stale.
- Run `graphify update .` after code changes (no API cost).

## Community Hubs (Navigation)
- ResourceRecord
- New
- net/http.Client
- PatientDemographics
- .executeBulkExport
- google.golang.org/protobuf/runtime/protoimpl.MessageState
- doris/schema.go
- SecurityContext
- net/http.Request
- ColumnOptions
- ccda/parser.go
- .evaluateValueSetFull
- time.Time
- sqlonfhir.go
- doris_tables.go
- FhirMedicationAdministrationRow
- JWKSet
- ig_ops.go
- Producer
- Flint — Decoupled FHIR R4 API & Pluggable Clinical Storage Engine
- query_duckdb.py
- query_iceberg.py
- github.com/flint-fhir/flint
- rules/graphify.md
- workflows/graphify.md
- flint-analytics
- json_codec.go
- Store
- NewStoreRecorder
- context.Context
- validator.go
- SmartScope
- testing.T
- Server
- README.md
- FhirCommunicationRow
- cqm_stratifiers_sde.go
- Contributing to Flint
- .handleBundle
- Contributor Covenant Code of Conduct
- FhirObservationComponentRow
- patch.go
- Server
- time.Duration
- New
- FhirResourceElementRow
- TestWave57PostgresCoverageHardening
- .authMiddleware
- Store
- Store
- memPGConn
- DirectoryEnvelope
- HL7 Inferno US Core v6.1.0 & ONC `(g)(10)` Certification Harness
- loader.go
- mcp/mcp.go
- google.golang.org/protobuf/types/known/timestamppb.Timestamp
- setupPatientMatchTestServer
- database/sql/driver.Tx
- HybridStore
- doris/store.go
- operations.go
- ClinicalCommonFields
- search_eval.go
- FromContext
- PatientEnvelope
- Installation & Quickstart
- search_parse.go
- google.golang.org/protobuf/reflect/protoreflect.Message
- mapper.go
- SearchIndexes
- FhirConsentRow
- run
- database/sql/driver.NamedValue
- concurrency_hardening_test.go
- core_mappers.go
- fhirpath_temporal_boundary.go
- SearchResult
- terminologyConcept
- fhirpath_semantics.go
- FhirAppointmentRow
- requestBaseURL
- FhirMedicationDispenseRow
- DorisScanner
- ClusterStateRecord
- terminology_tx.go
- e2eDeps
- database/sql/driver.Value
- FhirObservationRow
- .searchWithExecutor
- .handlePatientSHLinkIssue
- .FromProto
- Run
- SpanContext
- fhirpath_engine.go
- wsSubscriberConn
- AuditRecord
- ExtractEncounterIndexes
- hl7v2/parser.go
- FhirPatientIdentifierRow
- fhirxml.go
- evalFHIRPathFunction
- NewRemoteMatcher
- FhirPatientRow
- touchstone_client.py
- newSQLiteTrack4Server
- Changelog
- .handlePatientMemberMatch
- SearchParams
- Client
- validator_trustdoc.go
- FhirCoverageRow
- FhirConditionRow
- Tracer
- Server
- Manager
- FhirMedicationRequestRow
- observability.go
- FhirObservationComponentRowDoris
- run
- FhirPractitionerRow
- run_suites.rb
- database/sql/driver.Conn
- .mapPatient
- FhirDiagnosticReportRow
- FhirEncounterRow
- MLLPServer
- UnmarshalFHIRJSON
- FhirDocumentReferenceRow
- FhirImagingStudyRow
- FhirImmunizationRow
- FhirServiceRequestRow
- ParseJWT
- FhirProcedureRow
- FhirTaskRow
- otlp.go
- patient_matcher_grpc.pb.go
- FhirCarePlanRow
- FhirAllergyIntoleranceRow
- FhirMedicationStatementRow
- Server
- MatchPatientsRequest
- auth.go
- MockTokenValidator
- lruCache
- AllR4ResourceDescriptors
- SmartConfiguration
- Server
- core_tables.pb.go
- flatLocationResponseWriter
- .ValidateToken
- newTxConformanceTestServer
- MatchCandidate
- fuzzWSNetConn
- Message
- DefaultIndexExtractors
- Server
- .handleBulkImport
- JWK
- loadtest/main_test.go
- .executeTestScriptOperation
- MemoryPublisher
- Flint Architecture: Decoupled FHIR R4 API Layer & Pluggable Storage Plane
- locker.go
- ParsedToken
- .idempotencyMiddleware
- hegel.dev/go/hegel.TestCase
- certStubConn
- FlintTrack8Payloads
- LoadTGZBytes
- Span
- dorisSQLiteConn
- Store
- TestDynamicResourceExtractorsAndCustomSearchParams
- applyDorisAtlasSubBlock
- Server
- pas_helpers.go
- helpers.go
- conformance_fhirpath_official_test.go
- traceSlogHandler
- simPGConn
- DorisUint64Array
- google.golang.org/protobuf/reflect/protoreflect.MessageDescriptor
- Server
- install.sh
- conformance_hl7_patch_vectors_test.go
- ParseTimestamp
- testing.F
- assertGoogleFHIRProtoRoundTrip
- API Reference
- [0.5.0] - 2026-11-14
- [0.6.0] - 2026-11-17
- tenantRateLimiter
- app.js
- client.go
- run_legacy_conformance.sh
- [0.3.0] - 2026-11-11
- [0.4.0] - 2026-11-13
- [Unreleased]
- FlintTrack7Payloads
- run-au-core.sh
- run-headless.sh
- Embedded Pure-Go FHIR R4 Server (`CGO_ENABLED=0` + SQLite WAL)
- validator_bridge.rb
- ValidateHL7v2
- run_touchstone_conformance.sh
- run_tx_tests.sh
- touchstone/README.md
- fhirxml/testdata/hl7-r4/ATTRIBUTION.md
- validation/testdata/hl7-r4/ATTRIBUTION.md
- fhirpath-r4/LICENSE.md
- patch-r4/ATTRIBUTION.md
- testscripts-r4/LICENSE.md

## God Nodes (most connected - your core abstractions)
1. `writeOperationOutcome()` - 196 edges
2. `Server` - 156 edges
3. `cleanID()` - 147 edges
4. `New()` - 143 edges
5. `Server` - 132 edges
6. `RegisterDefaultResourceTypes()` - 124 edges
7. `Store` - 105 edges
8. `Store` - 105 edges
9. `FromContext()` - 104 edges
10. `extractParamString()` - 102 edges

## Surprising Connections (you probably didn't know these)
- `Run()` --calls--> `doReq()`  [INFERRED]
  pkg/certify/certify.go → server/coverage_wave56_test.go
- `buildWorkerActivities()` --references--> `Producer`  [EXTRACTED]
  cmd/worker/main.go → automq/producer.go
- `defaultE2EDeps()` --calls--> `NewProducer()`  [EXTRACTED]
  cmd/e2e/main.go → automq/producer.go
- `run()` --calls--> `NewProducer()`  [EXTRACTED]
  cmd/flintd/main.go → automq/producer.go
- `runWorker()` --calls--> `NewProducer()`  [EXTRACTED]
  cmd/worker/main.go → automq/producer.go

## Import Cycles
- None detected.

## Communities (219 total, 54 thin omitted)

### Community 0 - "ResourceRecord"
Cohesion: 0.09
Nodes (18): database/sql.Tx, hardDeleteResourceInTx(), acquireSortedResourceLocks(), bulkInsertDates(), bulkInsertQuantities(), bulkInsertReferences(), bulkInsertStrings(), bulkInsertTokens() (+10 more)

### Community 1 - "New"
Cohesion: 0.09
Nodes (91): TestSeedRun_EndToEndIntegration(), google.golang.org/protobuf/proto.Message, TestWritePostgresBatch_WithExtractors(), ParseScopes(), NewMockTokenValidator(), TestServer_BundlePatchAndConditionalCRUD(), TestServer_CertifyEndpointAndRunner(), TestServer_CriticalSecurityAndSearchHardening() (+83 more)

### Community 2 - "net/http.Client"
Cohesion: 0.08
Nodes (40): CheckResult, cliOptions, Config, Report, main(), parseCLIOptions(), runCertifyCLI(), TestParseCLIOptions() (+32 more)

### Community 3 - "PatientDemographics"
Cohesion: 0.08
Nodes (5): file_proto_flint_mpi_v1_patient_matcher_proto_init(), file_proto_flint_mpi_v1_patient_matcher_proto_rawDescGZIP(), init(), MatchIdentifier, PatientDemographics

### Community 4 - ".executeBulkExport"
Cohesion: 0.15
Nodes (10): cleanExportPatientRef(), Server, isProtoExportFormat(), isProtoExportJob(), isValidNDJSONFormat(), matchesExportTypeFilter(), parseExportRequest(), exportJob (+2 more)

### Community 5 - "google.golang.org/protobuf/runtime/protoimpl.MessageState"
Cohesion: 0.03
Nodes (12): file_proto_proto2type_options_proto_init(), init(), google.golang.org/protobuf/runtime/protoimpl.MessageState, google.golang.org/protobuf/runtime/protoimpl.SizeCache, google.golang.org/protobuf/runtime/protoimpl.UnknownFields, CheckDef, ComputedField, ForeignKeyDef (+4 more)

### Community 6 - "doris/schema.go"
Cohesion: 0.11
Nodes (38): dorisColumnSpec, dorisIndexSpec, MigrationOptions, SchemaOptions, TenantIsolationMode, TestTenantIsolationIdentifiersAndSchemaMigrations(), buildDorisArrayLiteral(), buildDorisMultiRowInsertSQL() (+30 more)

### Community 8 - "net/http.Request"
Cohesion: 0.09
Nodes (9): net/http.Request, net/http.ResponseWriter, extractParamString(), cleanID(), codeableConceptMatchesLiterals(), extractParamStringOrRef(), firstNonEmptyStr(), Server (+1 more)

### Community 9 - "ColumnOptions"
Cohesion: 0.03
Nodes (5): file_proto_proto2type_options_proto_rawDescGZIP(), ColumnOptions, FieldOptions, ForeignKey, OptionalBool

### Community 10 - "ccda/parser.go"
Cohesion: 0.05
Nodes (153): Act, AD, AssignedAuthor, AssignedCustodian, AssignedEntity, Author, BodyComponent, BoolAttr (+145 more)

### Community 11 - ".evaluateValueSetFull"
Cohesion: 0.16
Nodes (13): appendUniqueString(), firstNonEmpty(), appendUniqueStrings(), canonicalSplit(), collectContainedValueSets(), Server, isCompleteCSMeta(), parseCodeSystemMap() (+5 more)

### Community 12 - "time.Time"
Cohesion: 0.01
Nodes (46): envelopeFields, dorisValueScanner, dorisNullableTimeValue(), dorisPtrTimeValue(), dorisRequiredPtrTimeValue(), DorisStringArray, FhirAllergyIntoleranceRowDoris, FhirAppointmentRowDoris (+38 more)

### Community 13 - "sqlonfhir.go"
Cohesion: 0.06
Nodes (135): spidxCollectionModifiers, spidxElemTransform, splitCharsModChain, applySpidxElemTransforms(), applySpidxElemTransformsAndFilters(), applySplitCharsChainTransform(), bindRootSplitChainBaseExprs(), buildDorisForEachLateralClause() (+127 more)

### Community 14 - "doris_tables.go"
Cohesion: 0.04
Nodes (123): DorisEvolutionViolation, DorisIndexDescriptor, DorisLintRule, BuildDorisAlterTableSQL(), BuildDorisSchemaMigrationSQL(), BuildIcebergAlterTableSQL(), BuildIcebergSchemaMigrationSQL(), BuildStarRocksAlterTableSQL() (+115 more)

### Community 16 - "JWKSet"
Cohesion: 0.28
Nodes (7): OIDCConfig, OIDCValidator, ZitadelConfig, ZitadelValidator, JWKSet, decodeZitadelMetaString(), normalizeZitadelOrgDomain()

### Community 17 - "ig_ops.go"
Cohesion: 0.13
Nodes (14): appendUniqueConceptMap(), buildIGSummaryParameterPart(), buildInstallIGParametersResponse(), decodeBase64Payload(), extractSearchParamBases(), Server, igErrorHTTPStatus(), lookupVersionedArtifactMap() (+6 more)

### Community 18 - "Producer"
Cohesion: 0.17
Nodes (16): Config, EncodeResourceEnvelopeProto(), Producer, Message, NewProducer(), TestMemoryPublisher(), TestNewProducer(), TestProducer_ApicurioSchemaRegistryAndFraming() (+8 more)

### Community 19 - "Flint — Decoupled FHIR R4 API & Pluggable Clinical Storage Engine"
Cohesion: 0.09
Nodes (22): 1. Streaming CDC Add-On (`pkg/cdc` + `automq/`), 2. Temporal Ingestion Worker Add-On (`ingest/`, `cmd/worker/`), 3. Clinical Dimensional Lakehouse Add-On (`analytics/` — SQLMesh on DuckDB / Iceberg), Architecture: Decoupled API Layer & Pluggable Storage, Community & Contributing, Conformance & Verification Scoreboard, Copy-Pasteable API Cookbook (`curl`), Decoupled `TokenValidator` Interface (`pkg/auth`) (+14 more)

### Community 27 - "json_codec.go"
Cohesion: 0.14
Nodes (30): google.golang.org/protobuf/reflect/protoreflect.FieldDescriptors, google.golang.org/protobuf/reflect/protoreflect.Value, denormalizeMessageMapWithOpts(), denormalizePrimitiveWrapperWithOpts(), DenormalizeProtoJSONToFHIRJSON(), denormalizeReferenceMap(), denormalizeSingleValueWithOpts(), denormalizeUntypedMap() (+22 more)

### Community 28 - "Store"
Cohesion: 0.07
Nodes (18): github.com/flint-fhir/flint/store.SearchIndexes, sync.Mutex, sqliteEntry, sqliteTxKey, cloneExportJobRecord(), cloneSearchIndexes(), clusterStateMapKey(), extractCompartmentLinks() (+10 more)

### Community 29 - "NewStoreRecorder"
Cohesion: 0.15
Nodes (22): AuditStore, TestToFHIRResourceExtendedAttributionAndDigest(), ClassifyHTTPInteraction(), ClassifyHTTPOutcome(), ComputeAuditChainDigest(), ComputeRecordDigest(), NewMemoryRecorder(), NewStoreRecorder() (+14 more)

### Community 30 - "context.Context"
Cohesion: 0.08
Nodes (9): context.Context, serverMCPSessionStore, ObservationStatsParams, ObservationStatsResult, finishStoreSpan(), Store, WrapWithTracing(), tracingAnalyticalStore (+1 more)

### Community 31 - "validator.go"
Cohesion: 0.05
Nodes (71): IssueCode, Outcome, NewOutcome(), buildFieldMap(), DefaultSchemas(), deriveProtoSchemaDetails(), isPrimitiveWrapperDescriptor(), elementMatchesSingleConstraintMap() (+63 more)

### Community 32 - "SmartScope"
Cohesion: 0.07
Nodes (10): file_proto_flint_auth_v1_auth_proto_init(), file_proto_flint_auth_v1_auth_proto_rawDescGZIP(), init(), google.golang.org/protobuf/reflect/protoreflect.EnumDescriptor, google.golang.org/protobuf/reflect/protoreflect.EnumNumber, google.golang.org/protobuf/reflect/protoreflect.EnumType, resolveEnumValueString(), Action (+2 more)

### Community 33 - "testing.T"
Cohesion: 0.05
Nodes (70): TestCohortTransactionBundle_ValidatesAllResources(), TestSeedRun_SQLiteRoundTripAndUSCoreConformance(), TestSeedRun_UnitHTTP(), chartDir(), findManifest(), runHelm(), splitManifests(), TestHelmChart_LintPackageAndTemplateProfiles() (+62 more)

### Community 34 - "Server"
Cohesion: 0.05
Nodes (43): Publisher, context.CancelFunc, net/http.Handler, net/url.Values, sync/atomic.Int32, Recorder, TokenValidator, ScopeQueryConstraints() (+35 more)

### Community 35 - "README.md"
Cohesion: 0.20
Nodes (6): Healthcare & Security Architecture Principles, Information to Include, Reporting a Vulnerability, Response Timeline, Security Policy, Supported Versions

### Community 37 - "cqm_stratifiers_sde.go"
Cohesion: 0.10
Nodes (50): canonicalConcept, buildMeasurePopulation(), checkMedicationAllergyConflict(), defaultCDSOverrideReasons(), evaluatePatientForMeasure(), extractCodingsFromResource(), extractResourceTimestamp(), extractValueQuantityFloat() (+42 more)

### Community 38 - "Contributing to Flint"
Cohesion: 0.22
Nodes (9): Code Generation (`proto2type` & `buf`), Code of Conduct, Contributing to Flint, Development Environment Setup, Git Workflow & Conventional Commits, Local Development Stack, Prerequisites, Quick Start with Nix & Direnv (+1 more)

### Community 39 - ".handleBundle"
Cohesion: 0.10
Nodes (36): google.golang.org/protobuf/types/dynamicpb.Message, NormalizeFHIRJSONToProtoJSON(), bundleEntryMethodPriority(), bundleErrorResponse(), conditionalRefOutcomeCode(), Server, matchesInBundleSearchIndexes(), setContainedResourceFromFHIRMap() (+28 more)

### Community 40 - "Contributor Covenant Code of Conduct"
Cohesion: 0.17
Nodes (12): 1. Correction, 2. Warning, 3. Temporary Ban, 4. Permanent Ban, Attribution, Contributor Covenant Code of Conduct, Enforcement, Enforcement Guidelines (+4 more)

### Community 42 - "patch.go"
Cohesion: 0.22
Nodes (20): FuzzPatchEngines(), ApplyFHIRPatch(), ApplyJSONPatch(), ApplyMergePatch(), applyMergePatchMap(), deepCopyJSONValue(), extractFHIRPatchInt(), extractFHIRPatchString() (+12 more)

### Community 43 - "Server"
Cohesion: 0.06
Nodes (20): crypto/x509.Certificate, authCodeEntry, launchContextEntry, refreshTokenEntry, Server, writePublicFHIRCollectionBundle(), Server, isScopeSubset() (+12 more)

### Community 44 - "time.Duration"
Cohesion: 0.30
Nodes (15): executeLoadTest(), generateBundlePayloads(), generateProtoPayloads(), main(), parseLoadConfig(), printReport(), ratio(), runHTTPLoad() (+7 more)

### Community 45 - "New"
Cohesion: 0.06
Nodes (68): openSQLiteStore(), openStoreForLoadTest(), Config, main(), NewEmbeddedServer(), run(), serveHTTP(), TestEmbeddedServer_InMemoryEndToEnd() (+60 more)

### Community 46 - "FhirResourceElementRow"
Cohesion: 0.04
Nodes (5): file_proto_flint_doris_v1_child_and_shared_proto_init(), file_proto_flint_doris_v1_child_and_shared_proto_rawDescGZIP(), FhirResourceElementRow, FhirResourceHistoryRow, init()

### Community 47 - "TestWave57PostgresCoverageHardening"
Cohesion: 0.07
Nodes (41): buildStoreOptions(), firstEnvOrDefault(), firstEnvOrDefaultWith(), loadWorkerConfig(), main(), runWorker(), TestLoadWorkerConfigAndHelpers(), go.temporal.io/sdk/client.Client (+33 more)

### Community 48 - ".authMiddleware"
Cohesion: 0.08
Nodes (23): auditActorHolder, auditActorKeyType, auditResponseWriter, cdsClientIssuerKeyType, CDSClientIssuerFromContext(), isCDSHooksEndpoint(), isLoopbackHost(), matchesAllowedJKUPrefix() (+15 more)

### Community 49 - "Store"
Cohesion: 0.08
Nodes (13): searchTableTarget, decodeExportJobFields(), encodeExportJobFields(), Store, nullablePtrTime(), resolveSearchTableTargets(), paginateEverythingIncludes(), parseDorisBool() (+5 more)

### Community 50 - "Store"
Cohesion: 0.06
Nodes (15): GroupCommitMode, stubFromEncodedResource(), cloneDorisClusterState(), cloneSearchIndexes(), dorisClusterStateKey(), Store, TenantIsolationMode, hashToken() (+7 more)

### Community 52 - "DirectoryEnvelope"
Cohesion: 0.03
Nodes (6): file_proto_flint_doris_v1_common_proto_init(), file_proto_flint_doris_v1_common_proto_rawDescGZIP(), init(), FhirOrganizationRow, FhirPractitionerRoleRow, DirectoryEnvelope

### Community 53 - "HL7 Inferno US Core v6.1.0 & ONC `(g)(10)` Certification Harness"
Cohesion: 0.33
Nodes (5): 1. Quick Automated Certification (No Docker Required), 2. Running Official HL7 Inferno UI (`localhost:4567`), 3. Headless HL7 Inferno CLI & GitHub Actions CI (`deploy/inferno/headless`), HL7 Inferno US Core v6.1.0 & ONC `(g)(10)` Certification Harness, Independent HL7 Java Validator + Live TLS Mode (`.github/workflows/inferno-strict.yml`)

### Community 54 - "loader.go"
Cohesion: 0.14
Nodes (30): Limits, Manifest, Options, rawFileEntry, rawManifestJSON, artifactTypePriority(), boolField(), buildPackageFromEntries() (+22 more)

### Community 55 - "mcp/mcp.go"
Cohesion: 0.05
Nodes (46): encoding/json.RawMessage, io.Reader, net/http/httptest.ResponseRecorder, countingReader, ClinicalBackend, ContentBlock, PromptArgument, PromptDefinition (+38 more)

### Community 56 - "google.golang.org/protobuf/types/known/timestamppb.Timestamp"
Cohesion: 0.03
Nodes (3): FhirExtensionRow, FhirResourceIndexRow, google.golang.org/protobuf/types/known/timestamppb.Timestamp

### Community 57 - "setupPatientMatchTestServer"
Cohesion: 0.19
Nodes (15): BuiltinPatientMatcher, Server, PatientMatchCandidate, PatientMatchRequest, Server, NewBuiltinPatientMatcher(), NewRemotePatientMatcherAdapter(), postPatientMatch() (+7 more)

### Community 58 - "database/sql/driver.Tx"
Cohesion: 0.05
Nodes (14): stubDorisConn, mcpStubConn, stubSQLConn, database/sql/driver.Result, database/sql/driver.Rows, database/sql/driver.Stmt, database/sql/driver.Tx, loadStubConn (+6 more)

### Community 59 - "HybridStore"
Cohesion: 0.07
Nodes (10): txHookStore, BundleOperationType, isUnconditionalBundleWrite(), Store, HybridStore, AnalyticalStore, IsNil(), BundleOperation (+2 more)

### Community 60 - "doris/store.go"
Cohesion: 0.08
Nodes (62): initStoreBackend(), openDorisStore(), dorisSQLiteState, dorisSQLiteTestDriver, DSNOptions, Option, recordedSQLOp, ResourceLimits (+54 more)

### Community 61 - "operations.go"
Cohesion: 0.22
Nodes (15): codingKey, applyMetaAdd(), applyMetaDelete(), codingDedupeKey(), extractPatientDemographics(), matchGradeForScore(), mergeCodingSlices(), normalizeTelecomValue() (+7 more)

### Community 62 - "ClinicalCommonFields"
Cohesion: 0.04
Nodes (3): FhirFamilyMemberHistoryRow, FhirMedicationRow, ClinicalCommonFields

### Community 63 - "search_eval.go"
Cohesion: 0.11
Nodes (54): ChainedHop, ChainedParam, TestProperty_UCUMAlgebraicLaws(), ResourceLookupFunc, compareBySortSpec(), ConvertUCUMValue(), EvaluateAdvancedSearchParams(), formatSysCode() (+46 more)

### Community 64 - "FromContext"
Cohesion: 0.05
Nodes (53): github.com/flint-fhir/flint/pkg/auth.SecurityContext, Allows(), FromContext(), IsPatientRestricted(), applyInputParams, Server, sniffFirstXMLElementLocalName(), wantsFHIRWrappedCCDA() (+45 more)

### Community 66 - "Installation & Quickstart"
Cohesion: 0.25
Nodes (8): Installation & Quickstart, Option 1: Zero-Dependency Single Binary (Homebrew, Installer, or `go install` — No Docker Needed), Option 1B: Embed Flint as a Pure-Go Library (`CGO_ENABLED=0` SDK), Option 2: Docker Compose (PostgreSQL 16 + FHIR Server + Seeded US Core Cohort), Option 3: Container Image (`ghcr.io/flint-fhir/flint`), Option 4: Contributor Development Environment (Nix + `k3d` Kubernetes), Run Benchmarks & Tests, Runtime Configuration (`flintd` CLI Flags & Environment Variables)

### Community 67 - "search_parse.go"
Cohesion: 0.14
Nodes (41): CompositeTokenDateParam, CompositeTokenStringParam, CompositeTokenTokenParam, filterToken, FuzzParseFilterExpr(), FuzzSearchQueryAndIfNoneExist(), BuildSearchParamsFromQuery(), HasSearchCriteria() (+33 more)

### Community 68 - "google.golang.org/protobuf/reflect/protoreflect.Message"
Cohesion: 0.10
Nodes (55): EncodedResource, FhirExtensionRowDoris, FhirResourceElementRowDoris, google.golang.org/protobuf/reflect/protoreflect.Message, applyCoreRowToMessage(), applyEnvelopeToMessage(), applyObservationRowToProto(), applyPatientRowToProto() (+47 more)

### Community 69 - "mapper.go"
Cohesion: 0.14
Nodes (35): bundleBuilder, MapOptions, MapResult, obxBundleItem, applyOBXValue(), applyUCUMUnits(), buildOrderIdentifiers(), deterministicID() (+27 more)

### Community 70 - "SearchIndexes"
Cohesion: 0.05
Nodes (104): ExtractAllergyIntoleranceIndexes(), ExtractConditionIndexes(), ExtractDiagnosticReportIndexes(), ExtractImmunizationIndexes(), ExtractLocationIndexes(), ExtractMedicationRequestIndexes(), ExtractOrganizationIndexes(), ExtractProcedureIndexes() (+96 more)

### Community 72 - "run"
Cohesion: 0.11
Nodes (41): configureAuth(), configureCDSHooksAuth(), configurePatientMatcher(), configureSecurityPolicy(), configureTelemetry(), configureTerminologyClient(), firstNonEmpty(), listenAndServeTLS() (+33 more)

### Community 73 - "database/sql/driver.NamedValue"
Cohesion: 0.12
Nodes (32): database/sql/driver.NamedValue, github.com/flint-fhir/flint/store.SpidxDate, github.com/flint-fhir/flint/store.SpidxQuantity, github.com/flint-fhir/flint/store.SpidxReference, github.com/flint-fhir/flint/store.SpidxString, github.com/flint-fhir/flint/store.SpidxToken, github.com/flint-fhir/flint/store.SpidxURI, memAuditRec (+24 more)

### Community 74 - "concurrency_hardening_test.go"
Cohesion: 0.20
Nodes (22): backendStoreFixture, concurrencyBackendFixtures(), marshalHardeningPatientProto(), newHardeningServer(), TestConcurrency_BundlePatchDetectsConcurrentModification(), TestConcurrency_CreateOnlyStoreContention(), TestConcurrency_CrossBackendUCUMSearchParity(), TestConcurrency_DorisRollbackIsolationAndWriteBatch() (+14 more)

### Community 75 - "core_mappers.go"
Cohesion: 0.21
Nodes (55): searchTokenArrays, google.golang.org/protobuf/reflect/protoreflect.List, buildEmptyCoreRow(), buildPopulatedCoreRow(), buildResourceIndexRow(), encodeCodingTriples(), extractAllergyIntoleranceRow(), extractAppointmentRow() (+47 more)

### Community 76 - "fhirpath_temporal_boundary.go"
Cohesion: 0.13
Nodes (46): unwrapFHIRTyped(), compareFloatWithScale(), compareOrderedItems(), compareQuantitiesTri(), compareTemporalsTri(), computeNumericBoundary(), computeTemporalBoundary(), daysInMonth() (+38 more)

### Community 77 - "SearchResult"
Cohesion: 0.08
Nodes (18): GraphTarget, IncludeParam, MetaCodingPair, Store, buildEverythingClinicalDateCond(), Store, CoreResourceTableName(), DefaultGraphLinksForResource() (+10 more)

### Community 78 - "terminologyConcept"
Cohesion: 0.16
Nodes (16): regexp.Regexp, builtInCodeSystemDef, closureConceptEntry, closureTableState, conceptMapEntry, buildCodeSystemParentsMap(), deduplicateTerminologyConcepts(), extractConceptsFromValueSetMap() (+8 more)

### Community 79 - "fhirpath_semantics.go"
Cohesion: 0.12
Nodes (39): sync.Map, fhirModelFieldInfo, fhirModelRegistry, fhirModelTypeInfo, allStaticTypesTemporal(), appendUniqueType(), buildFHIRModelRegistry(), checkFHIRPathChainSemantics() (+31 more)

### Community 81 - "requestBaseURL"
Cohesion: 0.07
Nodes (29): USCoreResourceTypes(), matchesCDSAudience(), ConformanceMatrixEntry, buildDSISourceAttributes(), extractClinicalSubjectPatientID(), extractPrefetchResources(), Server, parseFlexibleDate() (+21 more)

### Community 83 - "DorisScanner"
Cohesion: 0.11
Nodes (38): DorisScanner, FhirResourceHistoryRowDoris, NewDorisValueScanner(), ScanFhirAllergyIntoleranceRowProto(), ScanFhirAppointmentRowProto(), ScanFhirCarePlanRowProto(), ScanFhirCommunicationRowProto(), ScanFhirConditionRowProto() (+30 more)

### Community 84 - "ClusterStateRecord"
Cohesion: 0.08
Nodes (8): Store, hashToken(), scanClusterStateRow(), cloneClusterState(), isClusterStateExpired(), ClusterStateRecord, OAuthAuthCodeRecord, OAuthRefreshTokenRecord

### Community 85 - "terminology_tx.go"
Cohesion: 0.13
Nodes (35): appendIssuesToParams(), buildExpansionFromEvaluation(), buildSingleValidateResult(), cmCanonical(), collectComposeProperties(), conceptMapMatchesURLVer(), displayMatchesConcept(), extractElementComment() (+27 more)

### Community 86 - "e2eDeps"
Cohesion: 0.11
Nodes (31): failingPublisher, buildDeleteCDCMessage(), runDeleteWithDeps(), buildPipelineIngestInput(), defaultE2EDeps(), envOrDefault(), headerMap(), main() (+23 more)

### Community 87 - "database/sql/driver.Value"
Cohesion: 0.05
Nodes (12): simPGRows, DorisBoolArray, DorisFloat32Array, DorisFloat64Array, DorisInt32Array, DorisInt64Array, mcpStubRows, stubSQLRows (+4 more)

### Community 89 - ".searchWithExecutor"
Cohesion: 0.16
Nodes (31): queryExecer, ucumEquivVal, ucumUnitConversion, IsEnumTokenParam(), HasParam, approximateDateBounds(), buildContentCondition(), buildDateCondition() (+23 more)

### Community 90 - ".handlePatientSHLinkIssue"
Cohesion: 0.09
Nodes (14): wantsHL7v2Response(), buildUDSPlusManifestMap(), buildUDSPlusResourcesBySlug(), Server, requestBaseOrigin(), serverSHLinkStore, shcJWSHeader, firstStringValue() (+6 more)

### Community 91 - ".FromProto"
Cohesion: 0.09
Nodes (36): FhirAllergyIntoleranceRowProtoValues(), FhirAppointmentRowProtoValues(), FhirCarePlanRowProtoValues(), FhirCommunicationRowProtoValues(), FhirConditionRowProtoValues(), FhirConsentRowProtoValues(), FhirCoverageRowProtoValues(), FhirDiagnosticReportRowProtoValues() (+28 more)

### Community 92 - "Run"
Cohesion: 0.12
Nodes (30): AUCoreTransactionBundleJSON(), CohortTransactionBundleJSON(), cohortTransactionBundleJSON(), main(), parseSeedConfig(), putEntry(), Run(), TestParseSeedConfigAndErrorBranches() (+22 more)

### Community 93 - "SpanContext"
Cohesion: 0.20
Nodes (14): ContextWithSpanContext(), ExtractHTTP(), FormatTraceParent(), FromContext(), InjectHTTP(), isLowerHex(), newRandomSpanID(), newRandomTraceID() (+6 more)

### Community 94 - "fhirpath_engine.go"
Cohesion: 0.15
Nodes (35): evalMeasurePredicate(), applyFHIRPathIndexer(), evalFHIRPathChain(), evalFHIRPathExpr(), EvalFHIRPathPredicate(), evalFHIRPathPrimaryLiteral(), evalFHIRPathStep(), EvalFHIRPathTyped() (+27 more)

### Community 95 - "wsSubscriberConn"
Cohesion: 0.13
Nodes (11): sync.RWMutex, persistedWSBindToken, computeWebSocketAcceptKey(), extractSubscriptionHeartbeatPeriod(), Server, headerContainsToken(), newSubscriptionWSHub(), upgradeWebSocket() (+3 more)

### Community 96 - "AuditRecord"
Cohesion: 0.13
Nodes (14): MemoryRecorder, StoreRecorder, database/sql.Rows, enrichAuditTraceContext(), applyAuditMetaTag(), EncodeAuditOutcomeDesc(), escapeAuditMetaValue(), HydrateAuditOutcomeMetadata() (+6 more)

### Community 97 - "ExtractEncounterIndexes"
Cohesion: 0.11
Nodes (13): ExtractEncounterIndexes(), ExtractObservationIndexes(), ExtractPatientIndexes(), ExtractPractitionerIndexes(), TestExtractConditionIndexes(), TestExtractEncounterIndexes(), TestExtractObservationIndexes(), TestExtractPatientIndexes() (+5 more)

### Community 98 - "hl7v2/parser.go"
Cohesion: 0.13
Nodes (28): bufio.Reader, Delimiters, BuildACK(), firstComp(), Message, FuzzHL7v2Parser(), loadGoldVector(), TestADTVariants_OBXTypes_VXUVXUCancel_CustomDelimiters() (+20 more)

### Community 100 - "fhirxml.go"
Cohesion: 0.18
Nodes (37): encoding/xml.Attr, encoding/xml.Decoder, encoding/xml.StartElement, encoding/xml.Token, appendOrSetUntyped(), decodeComplexElement(), decodeInlineResourceWrapper(), decodeMessageChildren() (+29 more)

### Community 101 - "evalFHIRPathFunction"
Cohesion: 0.13
Nodes (31): evalFHIRPathFunction(), isTemporalFHIRType(), toQuantityConv(), absFHIRPathValue(), choiceSuffixToFHIRType(), compareScalarForSort(), evalSortCollection(), fhirElementChildren() (+23 more)

### Community 102 - "NewRemoteMatcher"
Cohesion: 0.25
Nodes (13): Config, Mode, stubGRPCMatcherServer, NewRemoteMatcher(), normalizeGRPCTarget(), ParseMode(), TestNewRemoteMatcher_ValidationAndTargets(), TestParseMode() (+5 more)

### Community 104 - "touchstone_client.py"
Cohesion: 0.12
Nodes (22): Any, make_handler(), MockTouchstoneState, Unit tests for AEGIS Touchstone REST API client against a mock Touchstone HTTP…, TouchstoneClientTests, authenticate_touchstone(), _http_request(), launch_touchstone_execution() (+14 more)

### Community 105 - "newSQLiteTrack4Server"
Cohesion: 0.14
Nodes (28): baseURL, net/http/httptest.Server, testing.TB, containedListsByID(), customHEDISMeasureJSON(), extractPopCounts(), extractPopListRef(), fhirUnmarshalJSON() (+20 more)

### Community 106 - "Changelog"
Cohesion: 0.08
Nodes (25): [0.1.0] - 2026-03-31, [0.2.0] - 2026-04-06, [0.7.0] - 2026-11-20, [0.7.1] - 2026-11-24, [0.7.2] - 2026-11-24, [0.7.3] - 2026-11-28, [0.8.0] - 2026-11-30, [0.8.1] - 2026-12-01 (+17 more)

### Community 107 - ".handlePatientMemberMatch"
Cohesion: 0.17
Nodes (15): hrexCoverageMatch, cloneShallowFHIRMap(), collectRelativeRefsFromMap(), deterministicIPSUUID(), extractClaimFromBundle(), extractCoverageBeneficiaryPatientID(), extractPayorAssigner(), Server (+7 more)

### Community 108 - "SearchParams"
Cohesion: 0.15
Nodes (22): sqlViewCache, storedEntry, appendDorisExactStringConditions(), appendDorisOfTypeTokenCondition(), appendDorisReferenceConditions(), appendDorisTokenConditions(), appendDorisURIConditions(), appendUniqueString() (+14 more)

### Community 109 - "Client"
Cohesion: 0.22
Nodes (4): buildParametersResource(), Client, pickQueryParams(), TestProperty_TxClientCacheKeyDeterminismAndCollisionFreedom()

### Community 110 - "validator_trustdoc.go"
Cohesion: 0.28
Nodes (16): TrustDocConfig, TrustDocument, TrustDocValidator, TrustIssuer, trustIssuerRuntime, TrustPrincipal, crypto/x509.CertPool, addTrustPrincipal() (+8 more)

### Community 113 - "Tracer"
Cohesion: 0.15
Nodes (13): net/http.RoundTripper, sync/atomic.Bool, TestTracer_OTLPProtoAndJSONExport_HTTPTransportAndSlog(), Float64Ptr(), Tracer, NewHTTPTransport(), NewTracer(), NoopTracer() (+5 more)

### Community 114 - "Server"
Cohesion: 0.10
Nodes (23): net/netip.Addr, buildCloudEventNotification(), extractBackportFilterCriteria(), findCrossVersionExtensionURL(), Server, isBackportSubscription(), isCrossVersionFHIRExtensionURL(), matchSubscriptionCompositeTokenQuantity() (+15 more)

### Community 115 - "Manager"
Cohesion: 0.07
Nodes (47): DecodeAES256Key(), DecodeSHLinkURI(), DecryptCompactJWE(), EncodeSHLinkURI(), EncryptCompactJWE(), GenerateAES256Key(), buildManifestResponse(), Manager (+39 more)

### Community 117 - "observability.go"
Cohesion: 0.14
Nodes (15): strings.Builder, sync/atomic.Uint64, dbPoolMetricSample, durationHistogram, durationHistogramSnapshot, classifyDollarOp(), classifyMetricOperation(), Server (+7 more)

### Community 118 - "FhirObservationComponentRowDoris"
Cohesion: 0.07
Nodes (17): CoreRow, CoreRowMetadata, CoreTableSpec, FhirObservationComponentRowDoris, FhirPatientIdentifierRowDoris, extractCoreRowMetadata(), readEnvelopeFromCoreRow(), setCoreFlags() (+9 more)

### Community 119 - "run"
Cohesion: 0.21
Nodes (10): firstNonEmpty(), main(), parseMCPFlags(), run(), ensureMCPStubDrivers(), TestFlintMCP_StdioEndToEndWithScopedAuthAndFileSQLite(), TestFlintMCP_StoreBackendsAndOIDCTokenAuth(), TestFlintMCP_VersionAndFlagErrors() (+2 more)

### Community 121 - "run_suites.rb"
Cohesion: 0.11
Nodes (8): drive_waiting_smart_flow!(), drive_waiting_subscription_flow!(), execute_inferno_target(), find_group_in_suite(), mint_ehr_launch_token!(), resolve_wait_identifier(), suite_selected?(), trigger_subscription_encounter_event!()

### Community 122 - "database/sql/driver.Conn"
Cohesion: 0.07
Nodes (16): registerWorkerStubDrivers(), TestRunWorker_AllBranches(), stubDorisDriver, mcpStubDriver, stubSQLDriver, database/sql/driver.Conn, database/sql/driver.Driver, srvTranslateArgs() (+8 more)

### Community 123 - ".mapPatient"
Cohesion: 0.11
Nodes (14): Field, Component, Repetition, isOMBRaceCategory(), mapHL7Gender(), mapMaritalStatus(), mapNK1ToPatientContact(), mapOMBEthnicityExtension() (+6 more)

### Community 126 - "MLLPServer"
Cohesion: 0.17
Nodes (9): bufio.ReadWriter, net.Conn, net.Listener, MLLPConfig, MLLPHandlerFunc, MLLPServer, NewMLLPServer(), WriteMLLPFrame() (+1 more)

### Community 127 - "UnmarshalFHIRJSON"
Cohesion: 0.25
Nodes (15): hegel.dev/go/hegel.T, MarshalFHIRJSON(), MarshalFHIRMap(), FuzzXMLRoundTrip(), TestAll146R4ResourceTypesRoundTrip(), TestObservationDecimalPrecisionEncounterClassBundleAndParameters(), TestPatientFullRoundTripAndElementOrdering(), TestSecurityAndMalformedXMLRejection() (+7 more)

### Community 132 - "ParseJWT"
Cohesion: 0.19
Nodes (15): crypto/rsa.PrivateKey, TestSignRS256WithX5CAndSignRS384(), decodeBase64URL(), ParseJWT(), SignRS256WithX5C(), SignRS384(), mintUDAPTestChain(), newClusterRig() (+7 more)

### Community 135 - "otlp.go"
Cohesion: 0.23
Nodes (20): google.golang.org/protobuf/encoding/protowire.Number, appendBytesField(), appendFixed64Field(), appendStringField(), appendVarintField(), Bool(), encodeKeyValueProto(), EncodeOTLPJSON() (+12 more)

### Community 136 - "patient_matcher_grpc.pb.go"
Cohesion: 0.20
Nodes (10): NewPatientMatcherServiceClient(), _PatientMatcherService_MatchPatients_Handler(), RegisterPatientMatcherServiceServer(), google.golang.org/grpc.ClientConnInterface, google.golang.org/grpc.ServiceRegistrar, google.golang.org/grpc.UnaryServerInterceptor, PatientMatcherServiceClient, PatientMatcherServiceServer (+2 more)

### Community 140 - "Server"
Cohesion: 0.19
Nodes (9): localRefTarget, bundleErrorResponseWithCode(), collectExternalReferencesFromProto(), ReferentialIntegrityMode, Server, normalizeLocalTargetID(), ParseReferentialIntegrityMode(), refSnakeToPascal() (+1 more)

### Community 141 - "MatchPatientsRequest"
Cohesion: 0.12
Nodes (5): google.golang.org/grpc.ClientConn, RemoteMatcher, parseAuthHeader(), MatchPatientsRequest, MatchPatientsResponse

### Community 142 - "auth.go"
Cohesion: 0.27
Nodes (10): contextKey, ParseRoleToScopesMap(), ParseSingleScope(), ScopeMatches(), splitSystemCode(), TokenValueMatchesConstraint(), TestProperty_QueryParameterFilterInvariance(), TestProperty_SMARTV1GrammarAcceptance() (+2 more)

### Community 143 - "MockTokenValidator"
Cohesion: 0.17
Nodes (4): crypto/ecdsa.PrivateKey, crypto/ecdsa.PublicKey, crypto/rsa.PublicKey, MockTokenValidator

### Community 144 - "lruCache"
Cohesion: 0.10
Nodes (15): container/list.Element, container/list.List, sync.WaitGroup, cloneMap(), cloneSlice(), cloneValue(), newLRUCache(), TestProperty_TxClientLRUTTLStateMachine() (+7 more)

### Community 145 - "AllR4ResourceDescriptors"
Cohesion: 0.21
Nodes (15): TestBundleAndContainedResourceRegistry_And_RoundTrip(), AllR4ResourceDescriptors(), AllR4ResourceTypes(), ContainedResourceDescriptor(), ContainedResourceFieldByType(), assertProtoBijectionForJSON(), boolStr(), TestDorisTypedCodec_All29CoreAndRareR4Types() (+7 more)

### Community 148 - "core_tables.pb.go"
Cohesion: 0.04
Nodes (5): file_proto_flint_doris_v1_core_tables_proto_init(), file_proto_flint_doris_v1_core_tables_proto_rawDescGZIP(), FhirLocationRow, FhirResearchSubjectRow, init()

### Community 149 - "flatLocationResponseWriter"
Cohesion: 0.16
Nodes (9): flatLocationResponseWriter, Server, isDiscoveryFHIRPath(), isGlobalOperationalFHIRSegment(), isReservedFHIRTenantSegment(), tenantRouteFromContext(), validateTenantSegment(), tenantRouteContext (+1 more)

### Community 150 - ".ValidateToken"
Cohesion: 0.33
Nodes (9): TrustClaims, cloneScopes(), mapRolesToScopes(), mergeSmartScopes(), applyGrantMapClaims(), applyListClaims(), extractActorClaim(), optionalStringClaim() (+1 more)

### Community 151 - "newTxConformanceTestServer"
Cohesion: 0.30
Nodes (11): getJSONMap(), putJSONResource(), TestPatientSummary_AUPSProfileAndDefaultIPSParity(), TestTxConformance_HierarchyIgnoresCaseOnlyWhenCodeSystemDoes(), findParamValue(), newTxConformanceTestServer(), postTxJSON(), TestTxConformance_ExpandExcludeNotForUIAndFilterParams() (+3 more)

### Community 153 - "fuzzWSNetConn"
Cohesion: 0.20
Nodes (3): bytes.Reader, net.Addr, fuzzWSNetConn

### Community 155 - "DefaultIndexExtractors"
Cohesion: 0.10
Nodes (20): BatchStore, PublishToAutoMQInput, WriteMedplumBatchInput, WritePostgresBatchInput, buildWorkerActivities(), rowStub, github.com/flint-fhir/flint/automq.Publisher, getDefaultExtractors() (+12 more)

### Community 156 - "Server"
Cohesion: 0.22
Nodes (6): compiledSecurityPolicy, idemMemCache, compileSecurityPolicy(), SecurityPolicy, Server, TenantSlugResolver

### Community 157 - ".handleBulkImport"
Cohesion: 0.22
Nodes (11): buildDiffOperation(), buildDiffValuePart(), cloneMapForDiff(), computeFHIRParametersDiff(), diffMapsRecursive(), extractParameterString(), Server, isAsyncPrefer() (+3 more)

### Community 158 - "JWK"
Cohesion: 0.19
Nodes (18): JWTHeader, roundTripFunc, crypto.PublicKey, math/big.Int, ResolveTenantContext(), JWK, b64url(), ecPublicJWK() (+10 more)

### Community 159 - "loadtest/main_test.go"
Cohesion: 0.20
Nodes (5): registerLoadStubDriver(), TestExecuteLoadTest_HTTPStoreAndUnknownTarget(), loadStubDriver, loadStubRows, loadStubTx

### Community 160 - ".executeTestScriptOperation"
Cohesion: 0.25
Nodes (12): evalFHIRPath(), unwrapFHIRSlice(), toStringConv(), canonicalR4ResourceType(), evaluateAssertOperator(), expandVarsInAny(), extractCodingOrString(), extractStringField() (+4 more)

### Community 161 - "MemoryPublisher"
Cohesion: 0.23
Nodes (7): MemoryPublisher, Message, NewMemoryPublisher(), TestMemoryPublisher_ConcurrentPublish(), TestMemoryPublisher_PublishResetAndDefensiveCopy(), TopicSet(), mockCDCPublisher

### Community 162 - "Flint Architecture: Decoupled FHIR R4 API Layer & Pluggable Storage Plane"
Cohesion: 0.13
Nodes (15): 1. High-Level Two-Plane Architecture, 2. Why Decouple the FHIR API Layer from Storage?, 3. Plane 1: Responsibilities of the FHIR R4 API Layer (`server/`, `pkg/*`), 4.1 `store.Store` (Operational Contract), 4.2 `store.AnalyticalStore` (Optional Columnar OLAP Pushdown Contract), 4.3 `store.HybridStore` (Real-Time Dual-Plane Replication), 4.4 Physical Package Decoupling & CI Import Guard (`store/architecture_test.go`), 4.5 Stateful Differential, Property-Based & Fuzz Verification (+7 more)

### Community 163 - "locker.go"
Cohesion: 0.22
Nodes (12): memoryLockLease, MemoryRowLocker, PostgresLockerOption, PostgresRowLocker, RowLocker, BuildRowLocksTableDDL(), NewPostgresRowLocker(), randomLockOwnerID() (+4 more)

### Community 164 - "ParsedToken"
Cohesion: 0.24
Nodes (5): JWTPayload, crypto.Hash, digestForHash(), Audience, ParsedToken

### Community 165 - ".idempotencyMiddleware"
Cohesion: 0.30
Nodes (8): net/http.Header, computeIdempotencyRequestHash(), copyHeaderMap(), Server, parseIdempotencyTarget(), writeReplayedIdempotencyResponse(), idempotencyCaptureWriter, idempotencyStoredRecord

### Community 166 - "hegel.dev/go/hegel.TestCase"
Cohesion: 0.20
Nodes (9): hegel.dev/go/hegel.TestCase, shlinkLifecycleMachine, buildPatientStateInput(), classifyStoreErr(), equalPatientProtos(), TestProperty_FilterBooleanAlgebraLaws(), modelResourceVersion, namedStoreTarget (+1 more)

### Community 167 - "certStubConn"
Cohesion: 0.16
Nodes (5): certStubConn, certStubDriver, certStubTx, registerCertStubDrivers(), TestRunCertifyCLI_RemoteAndEphemeralPaths()

### Community 169 - "LoadTGZBytes"
Cohesion: 0.40
Nodes (8): tarSpecEntry, FuzzLoadTGZBytes(), LoadTGZBytes(), buildTestTGZ(), TestLoadTGZBytes_ValidPackageAndExampleFiltering(), TestManifestValidationAndFHIRVersionCompatibility(), TestPackageNilHelpersAndFallbackCanonical(), TestSecurityHardening_ArchiveTraversalSymlinksAndLimits()

### Community 171 - "dorisSQLiteConn"
Cohesion: 0.24
Nodes (5): dorisSQLiteConn, database/sql/driver.TxOptions, translateCreateTableDDL(), translateDorisNamedValues(), translateDorisSQLForSQLite()

### Community 172 - "Store"
Cohesion: 0.13
Nodes (27): sync.Once, blockingExportStore, assertTestReportAllPass(), runVendoredTestScriptCorpusOnStore(), TestOfficialHL7R4TestScriptCorpus(), reorderPrimaryStore, b64Test(), doHardeningReq() (+19 more)

### Community 173 - "TestDynamicResourceExtractorsAndCustomSearchParams"
Cohesion: 0.25
Nodes (6): registerSearchParameterMap(), TestDynamicResourceExtractorsAndCustomSearchParams(), cloneBoolMapWithKey(), CustomSearchParamsForType(), RegisterCustomSearchParam(), UnregisterCustomSearchParam()

### Community 174 - "applyDorisAtlasSubBlock"
Cohesion: 0.33
Nodes (12): applyDorisAtlasSubBlock(), findMatchingHCLBrace(), hclAttrTypeToDorisType(), indexUnquotedHCLBrace(), normalizeParsedDorisHCLType(), ParseDorisAtlasHCL(), parseDorisAtlasIndexBlock(), parseDorisAtlasTableBlock() (+4 more)

### Community 176 - "pas_helpers.go"
Cohesion: 0.29
Nodes (9): buildPASReviewActionExt(), collectEchoedEntriesFromRequest(), detectPASDecisionScenario(), extractFHIRBaseFromFullURL(), extractOrganizationIdentifiersFromEntries(), extractSubmittedItemAuthNumber(), Server, itemHasCancelledModifier() (+1 more)

### Community 177 - "helpers.go"
Cohesion: 0.20
Nodes (8): mockString, FHIRDateToTime(), T, StringValue(), StringValues(), TestFHIRDateToTime(), TestNormalizeString(), TestStringValue()

### Community 178 - "conformance_fhirpath_official_test.go"
Cohesion: 0.40
Nodes (9): assertFHIRPathOutputsMatch(), fhirOutputTypesCompatible(), normalizeQuantityOutput(), singleFHIRPathOutputMatches(), fhirPathXMLExpr, fhirPathXMLGroup, fhirPathXMLOut, fhirPathXMLTest (+1 more)

### Community 179 - "traceSlogHandler"
Cohesion: 0.24
Nodes (6): log/slog.Attr, log/slog.Handler, log/slog.Level, log/slog.Record, WrapSlogHandler(), traceSlogHandler

### Community 180 - "simPGConn"
Cohesion: 0.24
Nodes (4): simPGConn, simPGDriver, simPGLease, TestMemoryRowLocker_MutualExclusionAndTTL()

### Community 182 - "google.golang.org/protobuf/reflect/protoreflect.MessageDescriptor"
Cohesion: 0.17
Nodes (17): resolvedXMLField, google.golang.org/protobuf/reflect/protoreflect.FieldDescriptor, google.golang.org/protobuf/reflect/protoreflect.MessageDescriptor, compileProtoFieldsIntoProperties(), compileProtoMessageToSchema(), compileReferenceProtoSchema(), ProtoDescriptorToOpenAPISchema(), TestProtoDescriptorToOpenAPISchema_Big5Resources() (+9 more)

### Community 183 - "Server"
Cohesion: 0.24
Nodes (5): AsUpstreamError(), codeIsAncestorOrEqual(), Server, withTxEvalContext(), writeTxEvalError()

### Community 184 - "install.sh"
Cohesion: 0.42
Nodes (7): compute_sha256(), detect_arch(), detect_os(), fetch_file(), resolve_install_dir(), resolve_version(), install.sh script

### Community 185 - "conformance_hl7_patch_vectors_test.go"
Cohesion: 0.36
Nodes (8): encoding/xml.Name, decodeJSONMapOrAny(), normalizePatchedMap(), TestOfficialHL7R4PatchVectors(), fhirPatchInnerXML, fhirPatchXMLCase, fhirPatchXMLErr, fhirPatchXMLSuite

### Community 186 - "ParseTimestamp"
Cohesion: 0.67
Nodes (4): formatHL7Time(), atoi2(), isAllDigits(), ParseTimestamp()

### Community 187 - "testing.F"
Cohesion: 0.53
Nodes (5): testing.F, buildMaskedClientWSFrame(), FuzzFHIRPathR4Engine(), FuzzValidationAndDynamicExtraction(), FuzzWebSocketFrames()

### Community 188 - "assertGoogleFHIRProtoRoundTrip"
Cohesion: 0.67
Nodes (5): assertGoogleFHIRProtoRoundTrip(), decodeCanonicalFHIRMap(), normalizeValueForUpstreamComparison(), normalizeXHTMLForComparison(), TestOfficialHL7R4XMLVectors()

### Community 189 - "API Reference"
Cohesion: 0.40
Nodes (5): Advanced FHIR Search Engine, API Reference, Batch / Transaction Bundles, FHIR Conformance & Validation Engine (`pkg/validation`), Resource Interactions

### Community 190 - "[0.5.0] - 2026-11-14"
Cohesion: 0.50
Nodes (4): [0.5.0] - 2026-11-14, Added, Changed, Fixed

### Community 191 - "[0.6.0] - 2026-11-17"
Cohesion: 0.50
Nodes (4): [0.6.0] - 2026-11-17, Added, Changed, Fixed

### Community 193 - "tenantRateLimiter"
Cohesion: 0.33
Nodes (5): Server, isOperationalHealthPath(), newTenantRateLimiter(), tenantRateLimiter, tenantTokenBucket

### Community 195 - "app.js"
Cohesion: 0.33
Nodes (4): igCatalog, quickstartSnippets, renderIGCatalog(), setDomainFilter()

### Community 196 - "client.go"
Cohesion: 0.16
Nodes (10): BoolPtr(), extractOutcomeDiagnostics(), New(), ParseSubsumesOutcome(), ParseValidateCodeResult(), TestClientOperationsCachingAndSingleflight(), TestClientTransientAndMalformedUpstreamErrors(), TestNewValidationAndDefaults() (+2 more)

### Community 197 - "run_legacy_conformance.sh"
Cohesion: 0.70
Nodes (4): download_jar_if_missing(), resolve_use_docker(), run_java_in_env(), run_legacy_conformance.sh script

### Community 198 - "[0.3.0] - 2026-11-11"
Cohesion: 0.67
Nodes (3): [0.3.0] - 2026-11-11, Added, Fixed

### Community 199 - "[0.4.0] - 2026-11-13"
Cohesion: 0.50
Nodes (4): [0.4.0] - 2026-11-13, Added, Changed, Fixed

### Community 200 - "[Unreleased]"
Cohesion: 0.67
Nodes (3): Added, Fixed, [Unreleased]

### Community 206 - "Embedded Pure-Go FHIR R4 Server (`CGO_ENABLED=0` + SQLite WAL)"
Cohesion: 0.50
Nodes (3): Embed in Your Own Go Service, Embedded Pure-Go FHIR R4 Server (`CGO_ENABLED=0` + SQLite WAL), Run the Example

## Knowledge Gaps
- **144 isolated node(s):** `flint-analytics`, `run-au-core.sh script`, `FHIRPATH_URL`, `run-headless.sh script`, `FHIRPATH_URL` (+139 more)
  These have ≤1 connection - possible missing edges or undocumented components. (Counts symbols only; 1361 node(s) total have ≤1 connection when file, concept and rationale nodes are included.)
- **54 thin communities (<3 nodes) omitted from report** — run `graphify query` to explore isolated nodes.

## Suggested Questions
_Questions this graph is uniquely positioned to answer:_

- **Why does `Server` connect `Server` to `New`, `net/http.Client`, `ParseJWT`, `.executeBulkExport`, `net/http.Request`, `time.Time`, `sqlonfhir.go`, `MockTokenValidator`, `lruCache`, `JWKSet`, `ig_ops.go`, `DefaultIndexExtractors`, `Store`, `Server`, `JWK`, `context.Context`, `validator.go`, `testing.T`, `.handleBulkImport`, `.handleBundle`, `Server`, `Store`, `New`, `.authMiddleware`, `google.golang.org/protobuf/reflect/protoreflect.MessageDescriptor`, `mcp/mcp.go`, `setupPatientMatchTestServer`, `HybridStore`, `FromContext`, `tenantRateLimiter`, `run`, `concurrency_hardening_test.go`, `requestBaseURL`, `wsSubscriberConn`, `newSQLiteTrack4Server`, `Client`, `Tracer`, `Server`, `Manager`, `observability.go`?**
  _High betweenness centrality (0.095) - this node is a cross-community bridge._
- **Why does `SecurityContext` connect `SecurityContext` to `SmartScope`, `FromContext`, `Server`, `testing.T`, `ParseJWT`, `google.golang.org/protobuf/runtime/protoimpl.MessageState`, `MockTokenValidator`, `JWKSet`, `.ValidateToken`, `JWK`?**
  _High betweenness centrality (0.067) - this node is a cross-community bridge._
- **Why does `MatchPatientsResponse` connect `MatchPatientsRequest` to `PatientDemographics`, `google.golang.org/protobuf/runtime/protoimpl.MessageState`, `NewRemoteMatcher`, `patient_matcher_grpc.pb.go`, `MatchCandidate`?**
  _High betweenness centrality (0.031) - this node is a cross-community bridge._
- **What connects `flint-analytics`, `run-au-core.sh script`, `FHIRPATH_URL` to the rest of the system?**
  _144 weakly-connected nodes found - possible documentation gaps or missing edges._
- **Should `ResourceRecord` be split into smaller, more focused modules?**
  _Cohesion score 0.09306122448979592 - nodes in this community are weakly interconnected._
- **Should `New` be split into smaller, more focused modules?**
  _Cohesion score 0.09207338179300796 - nodes in this community are weakly interconnected._
- **Should `net/http.Client` be split into smaller, more focused modules?**
  _Cohesion score 0.08418367346938775 - nodes in this community are weakly interconnected._