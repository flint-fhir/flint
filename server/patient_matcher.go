package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	mpiv1 "github.com/flint-fhir/flint/gen/go/flint/mpi/v1"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/pkg/mpi"
	"github.com/flint-fhir/flint/store"
)

// ErrPatientMatcherUnavailable indicates a fail-closed remote PatientMatcher error.
var ErrPatientMatcherUnavailable = errors.New("external patient matcher unavailable")

// PatientMatchRequest represents the normalized inputs to Patient/$match delegation.
type PatientMatchRequest struct {
	TenantID            string
	TemplatePatient     map[string]any
	PatientProto        []byte
	OnlyCertainMatches  bool
	Count               int
	RestrictedPatientID string
}

// PatientMatchCandidate represents a scored Patient match candidate returned by a PatientMatcher.
type PatientMatchCandidate struct {
	PatientID     string
	APID          string
	Score         float64
	MatchGrade    string
	Source        string
	ResourceProto []byte
	ResVersion    int
	LastUpdated   time.Time
}

// PatientMatcher is the pluggable SPI for HL7 FHIR Patient/$match identity resolution.
// Standalone OSS deployments use BuiltinPatientMatcher, whereas federated Azra deployments
// can register a ConnectRPC/gRPC adapter delegating to patient-identity-service.
type PatientMatcher interface {
	MatchPatients(ctx context.Context, req PatientMatchRequest) ([]PatientMatchCandidate, error)
}

// BuiltinPatientMatcher executes Patient/$match scoring against the local Flint store.
type BuiltinPatientMatcher struct {
	server *Server
}

// NewBuiltinPatientMatcher constructs the default in-process PatientMatcher for s.
func NewBuiltinPatientMatcher(s *Server) *BuiltinPatientMatcher {
	return &BuiltinPatientMatcher{server: s}
}

// MatchPatients evaluates candidate Patients in the configured store using Flint's
// weighted deterministic/probabilistic scoring rules.
func (m *BuiltinPatientMatcher) MatchPatients(ctx context.Context, req PatientMatchRequest) ([]PatientMatchCandidate, error) {
	if m == nil || m.server == nil || m.server.store == nil {
		return nil, errors.New("builtin patient matcher: store is not configured")
	}
	targetDemo := extractPatientDemographics(req.TemplatePatient)
	var candIdentifiers []string
	for _, idKey := range targetDemo.identifiers {
		if idKey.code != "" {
			candIdentifiers = append(candIdentifiers, idKey.code)
		}
	}
	candParams := store.PatientMatchCandidateParams{
		TenantID:            req.TenantID,
		Identifiers:         candIdentifiers,
		Families:            targetDemo.families,
		Givens:              targetDemo.givens,
		BirthDate:           targetDemo.birthDate,
		RestrictedPatientID: req.RestrictedPatientID,
		Limit:               500,
	}
	candidates, err := m.server.store.SearchPatientMatchCandidates(ctx, candParams)
	if err != nil {
		return nil, err
	}

	out := make([]PatientMatchCandidate, 0, len(candidates))
	secCtx, hasSecCtx := auth.FromContext(ctx)
	for _, rec := range candidates {
		if hasSecCtx && !m.server.resourceAllowedByGranularScope(secCtx, req.TenantID, "Patient", rec.ResID, rec.ResourceProto) {
			continue
		}
		candMap, err := m.server.protoToFHIRMapWithMeta("Patient", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if err != nil {
			continue
		}
		candDemo := extractPatientDemographics(candMap)
		score := scorePatientCandidate(targetDemo, candDemo)
		if score < 0.20 {
			continue
		}
		if req.OnlyCertainMatches && score < 0.80 {
			continue
		}
		out = append(out, PatientMatchCandidate{
			PatientID:     rec.ResID,
			Score:         score,
			MatchGrade:    matchGradeForScore(score),
			Source:        "flint-builtin",
			ResourceProto: rec.ResourceProto,
			ResVersion:    rec.ResVersion,
			LastUpdated:   rec.LastUpdated,
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Score != out[j].Score {
			return out[i].Score > out[j].Score
		}
		return out[i].PatientID < out[j].PatientID
	})
	if req.Count > 0 && len(out) > req.Count {
		out = out[:req.Count]
	}
	return out, nil
}

// RemotePatientMatcherAdapter bridges *mpi.RemoteMatcher into the server's PatientMatcher SPI
// with optional fail-open fallback to the built-in matcher.
type RemotePatientMatcherAdapter struct {
	server   *Server
	remote   *mpi.RemoteMatcher
	fallback PatientMatcher
}

// NewRemotePatientMatcherAdapter constructs a PatientMatcher backed by a remote ConnectRPC/gRPC MPI.
func NewRemotePatientMatcherAdapter(s *Server, remote *mpi.RemoteMatcher, fallback PatientMatcher) *RemotePatientMatcherAdapter {
	return &RemotePatientMatcherAdapter{
		server:   s,
		remote:   remote,
		fallback: fallback,
	}
}

// MatchPatients delegates Patient/$match to the external MPI endpoint, falling back to
// BuiltinPatientMatcher only when FailOpen is explicitly enabled.
func (a *RemotePatientMatcherAdapter) MatchPatients(ctx context.Context, req PatientMatchRequest) ([]PatientMatchCandidate, error) {
	if a == nil || a.remote == nil {
		return nil, ErrPatientMatcherUnavailable
	}
	demo := extractPatientDemographics(req.TemplatePatient)
	pbIDs := make([]*mpiv1.MatchIdentifier, 0, len(demo.identifiers))
	for _, k := range demo.identifiers {
		pbIDs = append(pbIDs, &mpiv1.MatchIdentifier{System: k.system, Value: k.code})
	}
	patientProto := req.PatientProto
	if len(patientProto) == 0 && len(req.TemplatePatient) > 0 {
		if b, err := a.encodeTemplatePatientProto(req.TemplatePatient); err == nil {
			patientProto = b
		}
	}

	matcherTenantID := resolveMatcherTenantID(ctx, req.TenantID)
	pbReq := &mpiv1.MatchPatientsRequest{
		TenantId:            matcherTenantID,
		PatientProto:        patientProto,
		OnlyCertainMatches:  req.OnlyCertainMatches,
		Count:               int32(req.Count),
		RestrictedPatientId: req.RestrictedPatientID,
		Demographics: &mpiv1.PatientDemographics{
			Identifiers: pbIDs,
			FamilyNames: demo.families,
			GivenNames:  demo.givens,
			BirthDate:   demo.birthDate,
			Gender:      demo.gender,
			PostalCodes: demo.postalCodes,
			Telecoms:    demo.telecoms,
		},
	}

	resp, err := a.remote.MatchPatients(ctx, pbReq)
	if err != nil {
		if a.remote.FailOpen() && a.fallback != nil {
			if a.server != nil && a.server.logger != nil {
				a.server.logger.Warn("remote patient matcher failed, falling back to builtin", "error", err, "tenant", req.TenantID)
			}
			return a.fallback.MatchPatients(ctx, req)
		}
		return nil, fmt.Errorf("%w: %v", ErrPatientMatcherUnavailable, err)
	}

	out := make([]PatientMatchCandidate, 0, len(resp.GetCandidates()))
	for _, c := range resp.GetCandidates() {
		pid := strings.TrimPrefix(strings.TrimSpace(c.GetPatientId()), "Patient/")
		apid := strings.TrimSpace(c.GetApid())
		if pid == "" && apid == "" {
			continue
		}
		out = append(out, PatientMatchCandidate{
			PatientID:  pid,
			APID:       apid,
			Score:      c.GetScore(),
			MatchGrade: strings.TrimSpace(c.GetMatchGrade()),
			Source:     strings.TrimSpace(c.GetSource()),
		})
	}
	return out, nil
}

func (a *RemotePatientMatcherAdapter) encodeTemplatePatientProto(pat map[string]any) ([]byte, error) {
	md := fhirutil.AllR4ResourceDescriptors()["Patient"]
	if md == nil {
		return nil, errors.New("patient descriptor unavailable")
	}
	rawJSON, err := json.Marshal(pat)
	if err != nil {
		return nil, err
	}
	normJSON, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON)
	if err != nil {
		return nil, err
	}
	dyn := dynamicpb.NewMessage(md)
	if err := protojson.Unmarshal(normJSON, dyn); err != nil {
		return nil, err
	}
	return proto.Marshal(dyn)
}

func resolveMatcherTenantID(ctx context.Context, fallbackTenantID string) string {
	if rc, ok := tenantRouteFromContext(ctx); ok && rc.rawTenant != "" && rc.rawTenant != rc.canonicalTenant {
		return rc.rawTenant
	}
	if secCtx, ok := auth.FromContext(ctx); ok && secCtx != nil {
		claims := secCtx.GetClaims()
		if v := strings.TrimSpace(claims["active_tenant"]); v != "" {
			return v
		}
		if v := strings.TrimSpace(claims[auth.ZitadelClaimOrgID]); v != "" {
			return v
		}
		if v := strings.TrimSpace(claims["urn:zitadel:iam:user:resourceowner:id"]); v != "" {
			grants := secCtx.GetTenantGrants()
			if len(grants) == 0 || grants[v] != nil {
				return v
			}
		}
		if grants := secCtx.GetTenantGrants(); len(grants) == 1 {
			for k := range grants {
				if trimmed := strings.TrimSpace(k); trimmed != "" {
					return trimmed
				}
			}
		}
	}
	return fallbackTenantID
}

func (s *Server) effectivePatientMatcher() PatientMatcher {
	s.matcherMu.RLock()
	m := s.patientMatcher
	s.matcherMu.RUnlock()
	if m != nil {
		return m
	}
	return NewBuiltinPatientMatcher(s)
}
