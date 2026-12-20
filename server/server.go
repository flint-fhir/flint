// Package server implements Flint's storage-agnostic HL7 FHIR R4 REST API and
// clinical interoperability layer.
//
// The API layer handles wire-format negotiation (FHIR JSON, HL7 FHIR R4 XML, NDJSON,
// CSV/TSV, and zero-JSON binary google/fhir Proto3 over HTTP), SMART on FHIR v2 authorization,
// ASTM E2147 AuditEvent recording, StructureDefinition/ValueSet/FHIRPath validation,
// ACID Bundle orchestration, UCUM search normalization, 35+ National HL7 IGs, and
// HL7 SQL-on-FHIR v2 evaluation/transpilation. Persistence and OLAP pushdown are
// strictly delegated through store.Store and optional store.AnalyticalStore interfaces
// (backed at runtime by PostgreSQL, embedded SQLite WAL, Apache Doris, or HybridStore).
package server

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"log/slog"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"

	allpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/allergy_intolerance_go_proto"
	condpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/condition_go_proto"
	diagpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/diagnostic_report_go_proto"
	encpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/encounter_go_proto"
	immpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/immunization_go_proto"
	locpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/location_go_proto"
	medreqpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/medication_request_go_proto"
	obspb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/observation_go_proto"
	orgpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/organization_go_proto"
	patpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/patient_go_proto"
	pracpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/practitioner_go_proto"
	procpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/procedure_go_proto"
	specpb "github.com/google/fhir/go/proto/google/fhir/proto/r4/core/resources/specimen_go_proto"

	"github.com/flint-fhir/flint/pkg/audit"
	"github.com/flint-fhir/flint/pkg/auth"
	automq "github.com/flint-fhir/flint/pkg/cdc"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/pkg/mcp"
	"github.com/flint-fhir/flint/pkg/shlink"
	"github.com/flint-fhir/flint/pkg/telemetry"
	"github.com/flint-fhir/flint/pkg/txclient"
	"github.com/flint-fhir/flint/pkg/validation"
	"github.com/flint-fhir/flint/store"
)

// Version is the semantic version of the Flint FHIR R4 API & Interoperability engine.
const Version = "0.11.0"

var idSeq atomic.Uint64

// Server is the Flint FHIR REST API server.
type Server struct {
	primaryStore    store.Store
	baseStore       store.Store
	store           store.Store
	analyticalStore store.AnalyticalStore
	tracer          *telemetry.Tracer
	logger          *slog.Logger
	// protoRegistry maps FHIR resource type names to proto message descriptors.
	// Used to unmarshal proto bytes back to proto messages for JSON conversion.
	protoRegistry              map[string]protoreflect.MessageDescriptor
	extractors                 map[string]store.IndexExtractorFunc
	smartConfig                *SMARTConfig
	tokenValidator             auth.TokenValidator
	devAuth                    *auth.MockTokenValidator
	oauthMu                    sync.Mutex
	oauthCodes                 map[string]authCodeEntry
	refreshTokens              map[string]refreshTokenEntry
	revokedTokens              map[string]time.Time
	validator                  validation.Validator
	matcherMu                  sync.RWMutex
	patientMatcher             PatientMatcher
	auditRecorder              audit.Recorder
	cdcPublisher               automq.Publisher
	exportMu                   sync.RWMutex
	exportJobs                 map[string]*exportJob
	exportArtifacts            ExportArtifactStore
	importMu                   sync.RWMutex
	importJobs                 map[string]*importJob
	viewDefsMu                 sync.RWMutex
	viewDefs                   map[string]map[string]sqlOnFHIRViewDefinition
	subSem                     chan struct{}
	subStatsMu                 sync.RWMutex
	subStats                   map[string]*subscriptionDeliveryStats
	subWSHub                   *subscriptionWSHub
	subBaseURLMu               sync.RWMutex
	subTenantBaseURL           map[string]string
	subHbCancel                map[string]context.CancelFunc
	disallowPrivateWebhooks    atomic.Bool
	clientJWKs                 map[string]auth.JWK
	clientJWKSets              map[string]auth.JWKSet
	clientSecrets              map[string]string
	launchContexts             map[string]launchContextEntry
	requireRegisteredClientJWK bool
	requirePKCE                bool
	cdsHooksMu                 sync.RWMutex
	requireCDSHooksJWT         bool
	cdsClientJWKS              map[string]auth.JWKSet
	cdsAllowedJKUPrefixes      []string
	cdsJKUCache                map[string]cdsJKUCacheEntry
	cdsJTIReplay               map[string]time.Time
	cdsHTTPClient              *http.Client
	udapMu                     sync.RWMutex
	udapRootCert               *x509.Certificate
	udapRootKey                *rsa.PrivateKey
	udapRootPEM                []byte
	udapTrustAnchors           []*x509.Certificate
	udapServerCerts            map[string]udapServerLeaf
	udapClients                map[string]udapClientEntry
	udapClientsByISS           map[string]string
	referentialIntegrity       atomic.Int32
	igMu                       sync.RWMutex
	igState                    *igRegistryState
	allowLocalIGPaths          bool
	routerOnce                 sync.Once
	internalRouter             http.Handler
	mcpOnce                    sync.Once
	mcpServer                  *mcp.Server
	shlinks                    *shlink.Manager
	metrics                    *serverMetrics
	txClient                   *txclient.Client
	securityMu                 sync.RWMutex
	compiledPolicy             compiledSecurityPolicy
	rateLimiter                *tenantRateLimiter
	idemMem                    idemMemCache
	bgMu                       sync.Mutex
	bgCtx                      context.Context
	bgCancel                   context.CancelFunc
	bgWG                       sync.WaitGroup
	closed                     atomic.Bool
}

// New creates a new FHIR server backed by any pluggable store.Store implementation
// (such as *postgres.Store, *doris.Store, or *sqlite.Store). If st also implements
// store.AnalyticalStore, it is automatically registered as the server's analytical engine.
func New(st store.Store, logger *slog.Logger) *Server {
	if store.IsNil(st) {
		st = nil
	}
	var auditRec audit.Recorder
	var analytical store.AnalyticalStore
	if st != nil {
		auditRec = audit.NewStoreRecorder(st)
		if as, ok := st.(store.AnalyticalStore); ok && !store.IsNil(as) {
			analytical = as
		}
	} else {
		auditRec = audit.NewMemoryRecorder()
	}
	devAuth, _ := auth.NewMockTokenValidator("", "")
	valEngine := validation.NewEngine(validation.DefaultOptions())
	valEngine.SetFHIRPathEvaluator(evalFHIRPath)
	bgCtx, bgCancel := context.WithCancel(context.Background())
	srv := &Server{
		primaryStore:     st,
		baseStore:        st,
		store:            st,
		analyticalStore:  analytical,
		logger:           logger,
		protoRegistry:    make(map[string]protoreflect.MessageDescriptor),
		extractors:       store.DefaultIndexExtractors(),
		devAuth:          devAuth,
		oauthCodes:       make(map[string]authCodeEntry),
		refreshTokens:    make(map[string]refreshTokenEntry),
		revokedTokens:    make(map[string]time.Time),
		clientJWKs:       make(map[string]auth.JWK),
		clientJWKSets:    make(map[string]auth.JWKSet),
		clientSecrets:    make(map[string]string),
		launchContexts:   make(map[string]launchContextEntry),
		cdsClientJWKS:    make(map[string]auth.JWKSet),
		cdsJKUCache:      make(map[string]cdsJKUCacheEntry),
		cdsJTIReplay:     make(map[string]time.Time),
		udapServerCerts:  make(map[string]udapServerLeaf),
		udapClients:      make(map[string]udapClientEntry),
		udapClientsByISS: make(map[string]string),
		validator:        valEngine,
		auditRecorder:    auditRec,
		exportJobs:       make(map[string]*exportJob),
		subSem:           make(chan struct{}, 32),
		subWSHub:         newSubscriptionWSHub(),
		shlinks:          shlink.NewManager(),
		metrics:          newServerMetrics(),
		bgCtx:            bgCtx,
		bgCancel:         bgCancel,
	}
	srv.bootstrapClusterSigningKeys()
	if st != nil {
		srv.shlinks.SetBackendStore(&serverSHLinkStore{srv: srv})
	}
	valEngine.SetValueSetValidator(srv.validateCodeAgainstKnownValueSet)
	valEngine.SetCustomProfileResolver(srv.resolveClusterStructureDefinition)
	return srv
}

func (s *Server) deriveBackgroundContext(reqCtx context.Context) (context.Context, context.CancelFunc) {
	base := context.WithoutCancel(reqCtx)
	ctx, cancel := context.WithCancel(base)
	if s.bgCtx != nil {
		stop := context.AfterFunc(s.bgCtx, cancel)
		return ctx, func() {
			stop()
			cancel()
		}
	}
	return ctx, cancel
}

func (s *Server) startBackgroundWorker(fn func()) bool {
	s.bgMu.Lock()
	if s.closed.Load() {
		s.bgMu.Unlock()
		return false
	}
	s.bgWG.Add(1)
	s.bgMu.Unlock()
	go func() {
		defer s.bgWG.Done()
		fn()
	}()
	return true
}

// Shutdown gracefully cancels background workers (async Bulk $export jobs, rest-hook
// Subscription deliveries, and hijacked WebSocket $subscriptions-ws connections) and
// waits for them to drain until ctx expires.
func (s *Server) Shutdown(ctx context.Context) error {
	if s == nil {
		return nil
	}
	s.bgMu.Lock()
	firstClose := s.closed.CompareAndSwap(false, true)
	s.bgMu.Unlock()
	if firstClose {
		if s.bgCancel != nil {
			s.bgCancel()
		}
		if s.subWSHub != nil {
			s.subWSHub.closeAll()
		}
		s.cancelAllExportJobs()
	}
	done := make(chan struct{})
	go func() {
		s.bgWG.Wait()
		close(done)
	}()
	var waitErr error
	if ctx == nil {
		<-done
	} else {
		select {
		case <-done:
		case <-ctx.Done():
			waitErr = ctx.Err()
		}
	}
	if firstClose && s.tracer != nil {
		tCtx := ctx
		if tCtx == nil {
			tCtx = context.Background()
		}
		_ = s.tracer.Shutdown(tCtx)
	}
	return waitErr
}

// Close cancels and drains all background server workers and hijacked WebSocket streams.
func (s *Server) Close() error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return s.Shutdown(ctx)
}

// Store returns the configured operational store.Store.
func (s *Server) Store() store.Store {
	return s.store
}

// SetAnalyticalStore configures an optional columnar AnalyticalStore (such as *doris.Store
// or *sqlite.Store) for hybrid OLTP + OLAP deployments (--store=postgres --analytics-store=doris).
// When as also implements store.Store and is distinct from the primary operational store,
// s.store is automatically wrapped in a *store.HybridStore so all committed mutations
// replicate to the analytical store in real time.
func (s *Server) SetAnalyticalStore(as store.AnalyticalStore) {
	if store.IsNil(as) {
		s.analyticalStore = nil
		s.baseStore = s.primaryStore
		s.refreshStoreWiring()
		return
	}
	if asStore, ok := as.(store.Store); ok && !store.IsNil(asStore) && s.primaryStore != nil && any(asStore) != any(s.primaryStore) {
		hyb := store.NewHybridStore(s.primaryStore, asStore)
		s.baseStore = hyb
		s.analyticalStore = hyb
		s.refreshStoreWiring()
		return
	}
	s.baseStore = s.primaryStore
	s.analyticalStore = as
	s.refreshStoreWiring()
}

// AnalyticalStore returns the configured AnalyticalStore, or nil if none is active.
func (s *Server) AnalyticalStore() store.AnalyticalStore {
	return s.analyticalStore
}

// StartHybridOutboxWorker starts the background replication outbox retry worker
// when a HybridStore is active. The worker stops automatically on Server.Shutdown
// or Server.Close, or earlier when the returned stop function is called.
func (s *Server) StartHybridOutboxWorker(interval time.Duration) func() {
	if s == nil {
		return func() {}
	}
	hyb := s.hybridStore()
	if hyb == nil {
		return func() {}
	}
	s.bgMu.Lock()
	if s.closed.Load() {
		s.bgMu.Unlock()
		return func() {}
	}
	wCtx, cancel := context.WithCancel(s.bgCtx)
	stopWorker := hyb.StartOutboxReplayWorker(wCtx, interval)
	s.bgWG.Add(1)
	s.bgMu.Unlock()

	done := make(chan struct{})
	go func() {
		defer s.bgWG.Done()
		defer close(done)
		<-wCtx.Done()
		stopWorker()
	}()

	var once sync.Once
	return func() {
		once.Do(func() {
			cancel()
			<-done
		})
	}
}

// RegisterDefaultResourceTypes registers all ~146 official HL7 FHIR R4 resource types
// compiled in google/fhir R4 ContainedResource (including all 26 US Core v6.1.0 & v7.0.0 types).
func RegisterDefaultResourceTypes(srv *Server) {
	for resType, md := range fhirutil.AllR4ResourceDescriptors() {
		srv.protoRegistry[resType] = md
	}
	srv.RegisterResourceType("Patient", &patpb.Patient{})
	srv.RegisterResourceType("Condition", &condpb.Condition{})
	srv.RegisterResourceType("Encounter", &encpb.Encounter{})
	srv.RegisterResourceType("Observation", &obspb.Observation{})
	srv.RegisterResourceType("Practitioner", &pracpb.Practitioner{})
	srv.RegisterResourceType("MedicationRequest", &medreqpb.MedicationRequest{})
	srv.RegisterResourceType("AllergyIntolerance", &allpb.AllergyIntolerance{})
	srv.RegisterResourceType("Procedure", &procpb.Procedure{})
	srv.RegisterResourceType("DiagnosticReport", &diagpb.DiagnosticReport{})
	srv.RegisterResourceType("Immunization", &immpb.Immunization{})
	srv.RegisterResourceType("Organization", &orgpb.Organization{})
	srv.RegisterResourceType("Specimen", &specpb.Specimen{})
	srv.RegisterResourceType("Location", &locpb.Location{})
}

// SetPatientMatcher configures a pluggable PatientMatcher for Patient/$match delegation.
// Passing nil resets Patient/$match to Flint's built-in matcher.
func (s *Server) SetPatientMatcher(m PatientMatcher) {
	s.matcherMu.Lock()
	s.patientMatcher = m
	s.matcherMu.Unlock()
}

// SetCDCPublisher configures the optional AutoMQ / Kafka CDC publisher for lakehouse streaming.
func (s *Server) SetCDCPublisher(p automq.Publisher) {
	s.cdcPublisher = p
}

// CDCPublisher returns the configured AutoMQ / Kafka CDC publisher, or nil if disabled.
func (s *Server) CDCPublisher() automq.Publisher {
	return s.cdcPublisher
}

func (s *Server) publishCDC(ctx context.Context, msgs ...automq.Message) {
	if s.cdcPublisher == nil || len(msgs) == 0 {
		return
	}
	if err := s.cdcPublisher.Publish(ctx, msgs); err != nil {
		if s.metrics != nil {
			s.metrics.cdcPublishErrorsTotal.Add(1)
		}
		if s.logger != nil {
			s.logger.Warn("failed to publish CDC event to AutoMQ", "error", err, "count", len(msgs))
		}
		return
	}
	if s.metrics != nil {
		s.metrics.cdcPublishedTotal.Add(uint64(len(msgs)))
	}
}

// SetAuditRecorder configures the HIPAA / ONC security audit event recorder.
func (s *Server) SetAuditRecorder(r audit.Recorder) {
	s.auditRecorder = r
}

// AuditRecorder returns the active security audit event recorder.
func (s *Server) AuditRecorder() audit.Recorder {
	return s.auditRecorder
}

// SetValidator configures the FHIR StructureDefinition and ValueSet validator.
// Passing nil disables validation.
func (s *Server) SetValidator(v validation.Validator) {
	if eng, ok := v.(*validation.Engine); ok && eng != nil {
		eng.SetFHIRPathEvaluator(evalFHIRPath)
		eng.SetValueSetValidator(s.validateCodeAgainstKnownValueSet)
	}
	s.validator = v
}

// SetTokenValidator configures the SMART on FHIR bearer token validator.
// When set, all non-public FHIR endpoints require valid tokens and matching scopes.
func (s *Server) SetTokenValidator(v auth.TokenValidator) {
	s.securityMu.Lock()
	s.tokenValidator = v
	s.securityMu.Unlock()
}

func (s *Server) getTokenValidator() auth.TokenValidator {
	s.securityMu.RLock()
	tv := s.tokenValidator
	s.securityMu.RUnlock()
	return tv
}

// EnableDevTokenEnforcement requires valid SMART on FHIR bearer tokens issued by Flint's
// built-in OAuth2 server on all non-public FHIR endpoints (without requiring an external IdP).
func (s *Server) EnableDevTokenEnforcement() {
	if s.devAuth != nil {
		s.SetTokenValidator(s.devAuth)
	}
}

// RegisterResourceType registers a proto message type for a FHIR resource type.
// This allows the server to unmarshal proto bytes and convert to JSON.
func (s *Server) RegisterResourceType(resType string, msg proto.Message) {
	s.protoRegistry[resType] = msg.ProtoReflect().Descriptor()
}

// RegisterIndexExtractor registers a search index extractor function for a resource type.
func (s *Server) RegisterIndexExtractor(resType string, fn store.IndexExtractorFunc) {
	s.extractors[resType] = fn
}

// Handler returns the HTTP handler for the FHIR API.
func (s *Server) Handler() http.Handler {
	return s.telemetryMiddleware(
		s.metricsMiddleware(
			s.securityHeadersMiddleware(
				s.corsMiddleware(
					s.tenantRoutingMiddleware(
						s.xmlNegotiationMiddleware(
							s.auditMiddleware(
								s.authMiddleware(
									s.rateLimitMiddleware(
										s.idempotencyMiddleware(s.fhirRouter()),
									),
								),
							),
						),
					),
				),
			),
		),
	)
}
