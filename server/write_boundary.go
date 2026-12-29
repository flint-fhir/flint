package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/fhirkit/codec"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// CanonicalAPIDSystem is the HL7 FHIR Identifier.system URI for Azra canonical patient IDs.
const CanonicalAPIDSystem = "urn:azra:apid"

var (
	errWriteBoundaryForbidden = errors.New("write boundary: caller lacks trusted ingestion role for resource type")
	errCanonicalAPIDRequired  = errors.New("write boundary: canonical urn:azra:apid identifier required")
)

func writeBoundaryOutcome(err error) (statusCode int, issueCode string) {
	switch {
	case errors.Is(err, errWriteBoundaryForbidden):
		return http.StatusForbidden, "forbidden"
	case errors.Is(err, errCanonicalAPIDRequired):
		return http.StatusUnprocessableEntity, "business-rule"
	default:
		return http.StatusInternalServerError, "exception"
	}
}

func (s *Server) enforceWriteBoundaryRole(secCtx *auth.SecurityContext, tenant, resType string) error {
	cp, _ := s.getCompiledPolicy()
	if !cp.policy.RequireCanonicalAPID || secCtx == nil {
		return nil
	}
	if _, owned := cp.azraOwnedWritableTypes[strings.ToLower(strings.TrimSpace(resType))]; owned {
		return nil
	}
	if len(cp.trustedIngestionRoles) > 0 {
		if hasTrustedIngestionRole(secCtx, tenant, cp.trustedIngestionRoles) {
			return nil
		}
		return fmt.Errorf("%w: %s writes require a trusted ingestion role", errWriteBoundaryForbidden, resType)
	}
	if hasSystemWriteScope(secCtx, resType) {
		return nil
	}
	return fmt.Errorf("%w: %s writes require system/* write scope", errWriteBoundaryForbidden, resType)
}

func hasTrustedIngestionRole(secCtx *auth.SecurityContext, tenant string, trusted map[string]struct{}) bool {
	if sub := strings.TrimSpace(secCtx.GetSubject()); sub != "" {
		if _, ok := trusted[sub]; ok {
			return true
		}
	}
	if pid := strings.TrimSpace(secCtx.GetPrincipalId()); pid != "" {
		if _, ok := trusted[pid]; ok {
			return true
		}
	}
	for _, role := range secCtx.GetRoles() {
		if _, ok := trusted[strings.TrimSpace(role)]; ok {
			return true
		}
	}
	grants := secCtx.GetTenantGrants()
	for _, key := range []string{strings.TrimSpace(tenant), strings.TrimSpace(secCtx.GetTenantId())} {
		if key == "" {
			continue
		}
		if grant, ok := grants[key]; ok && grant != nil {
			for _, role := range grant.GetRoles() {
				if _, ok := trusted[strings.TrimSpace(role)]; ok {
					return true
				}
			}
		}
	}
	return false
}

func hasSystemWriteScope(secCtx *auth.SecurityContext, resType string) bool {
	for _, sc := range secCtx.GetScopes() {
		if sc == nil || sc.GetContext() != auth.ScopeContextSystem {
			continue
		}
		rt := sc.GetResourceType()
		if rt != "*" && !strings.EqualFold(rt, resType) {
			continue
		}
		if slices.Contains(sc.GetActions(), auth.ActionCreate) || slices.Contains(sc.GetActions(), auth.ActionUpdate) {
			return true
		}
	}
	return false
}

func (s *Server) enforceWriteBoundary(
	ctx context.Context,
	secCtx *auth.SecurityContext,
	tenant, resType string,
	msg protoreflect.Message,
	protoBytes []byte,
	txPatientsWithAPID map[string]bool,
	txDeletes map[string]bool,
) error {
	cp, _ := s.getCompiledPolicy()
	if !cp.policy.RequireCanonicalAPID || secCtx == nil {
		return nil
	}
	if err := s.enforceWriteBoundaryRole(secCtx, tenant, resType); err != nil {
		return err
	}

	if msg == nil && len(protoBytes) > 0 {
		if md, ok := s.protoRegistry[resType]; ok {
			dynMsg := dynamicpb.NewMessage(md)
			if err := proto.Unmarshal(protoBytes, dynMsg); err == nil {
				msg = dynMsg
			}
		}
	}

	if strings.EqualFold(resType, "Patient") {
		if msg == nil || codec.ExtractIdentifierBySystem(msg, CanonicalAPIDSystem) == "" {
			return fmt.Errorf("%w: Patient resource must carry a non-empty %s identifier", errCanonicalAPIDRequired, CanonicalAPIDSystem)
		}
		return nil
	}

	if !store.IsPatientCompartmentResourceType(resType) {
		return nil
	}

	patientID := s.extractPatientRefIDFromProto(msg)
	if patientID == "" {
		return fmt.Errorf("%w: %s resource must reference a local Patient/{id}", errCanonicalAPIDRequired, resType)
	}

	return s.verifyReferencedPatientAPID(ctx, tenant, resType, patientID, txPatientsWithAPID, txDeletes)
}

func (s *Server) verifyReferencedPatientAPID(
	ctx context.Context,
	tenant, resType, patientID string,
	txPatientsWithAPID map[string]bool,
	txDeletes map[string]bool,
) error {
	if txPatientsWithAPID != nil && txPatientsWithAPID[patientID] {
		return nil
	}
	if txDeletes != nil && txDeletes["Patient/"+patientID] {
		return fmt.Errorf("%w: %s references Patient/%s which is deleted in this transaction", errCanonicalAPIDRequired, resType, patientID)
	}
	if s.store == nil {
		return fmt.Errorf("%w: cannot verify Patient/%s canonical APID without active store", errCanonicalAPIDRequired, patientID)
	}
	rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "Patient", patientID)
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrResourceDeleted) || rec == nil || rec.IsDeleted {
		return fmt.Errorf("%w: %s references non-existent Patient/%s", errCanonicalAPIDRequired, resType, patientID)
	}
	if err != nil {
		return fmt.Errorf("verify Patient/%s canonical APID: %w", patientID, err)
	}
	patMD, ok := s.protoRegistry["Patient"]
	if !ok {
		return fmt.Errorf("%w: Patient descriptor unavailable to verify Patient/%s", errCanonicalAPIDRequired, patientID)
	}
	patMsg := dynamicpb.NewMessage(patMD)
	if err := proto.Unmarshal(rec.ResourceProto, patMsg); err != nil {
		return fmt.Errorf("%w: decode Patient/%s to verify %s", errCanonicalAPIDRequired, patientID, CanonicalAPIDSystem)
	}
	if codec.ExtractIdentifierBySystem(patMsg, CanonicalAPIDSystem) == "" {
		return fmt.Errorf("%w: referenced Patient/%s lacks canonical %s identifier", errCanonicalAPIDRequired, patientID, CanonicalAPIDSystem)
	}
	return nil
}

func (s *Server) extractPatientRefIDFromProto(msg protoreflect.Message) string {
	if msg == nil || !msg.IsValid() {
		return ""
	}
	fields := msg.Descriptor().Fields()
	for _, name := range []protoreflect.Name{"subject", "patient", "beneficiary", "individual", "for", "for_value"} {
		fd := fields.ByName(name)
		if fd == nil || !msg.Has(fd) || fd.Kind() != protoreflect.MessageKind {
			continue
		}
		if fd.IsList() {
			list := msg.Get(fd).List()
			for i := 0; i < list.Len(); i++ {
				target, ok := s.parseLocalReferenceFromProtoRef(list.Get(i).Message())
				if ok && strings.EqualFold(target.targetType, "Patient") && target.targetID != "" {
					return target.targetID
				}
			}
			continue
		}
		target, ok := s.parseLocalReferenceFromProtoRef(msg.Get(fd).Message())
		if ok && strings.EqualFold(target.targetType, "Patient") && target.targetID != "" {
			return target.targetID
		}
	}
	return ""
}

func hasCanonicalPatientAPID(msg protoreflect.Message) bool {
	return msg != nil && codec.ExtractIdentifierBySystem(msg, CanonicalAPIDSystem) != ""
}
