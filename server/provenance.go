package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	automq "github.com/flint-fhir/flint/pkg/cdc"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

// xProvenanceSpec holds parsed configuration from an incoming X-Provenance HTTP header.
type xProvenanceSpec struct {
	enabled  bool
	template map[string]any
}

// parseXProvenanceHeader parses and validates the optional X-Provenance request header.
// Supports "true" / "1" / "auto", inline JSON object, or base64-encoded JSON object.
func parseXProvenanceHeader(r *http.Request) (*xProvenanceSpec, error) {
	raw := strings.TrimSpace(r.Header.Get("X-Provenance"))
	if raw == "" {
		return nil, nil
	}
	lower := strings.ToLower(raw)
	if lower == "false" || lower == "0" {
		return nil, nil
	}
	if lower == "true" || lower == "1" || lower == "auto" {
		return &xProvenanceSpec{enabled: true}, nil
	}

	jsonBytes := []byte(raw)
	if !strings.HasPrefix(raw, "{") {
		decoded, err := base64.StdEncoding.DecodeString(raw)
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(raw)
		}
		if err != nil || !strings.HasPrefix(strings.TrimSpace(string(decoded)), "{") {
			return nil, fmt.Errorf("X-Provenance header must be 'true', JSON object, or base64-encoded JSON")
		}
		jsonBytes = decoded
	}

	var tmpl map[string]any
	if err := json.Unmarshal(jsonBytes, &tmpl); err != nil {
		return nil, fmt.Errorf("malformed JSON in X-Provenance header: %w", err)
	}
	if rt, ok := tmpl["resourceType"].(string); ok && rt != "" && rt != "Provenance" {
		return nil, fmt.Errorf("X-Provenance resourceType must be 'Provenance', got %q", rt)
	}
	return &xProvenanceSpec{
		enabled:  true,
		template: tmpl,
	}, nil
}

func buildDefaultProvenanceAgent(secCtx *auth.SecurityContext, roleCode, roleDisplay string) map[string]any {
	if roleCode == "" {
		roleCode = "author"
		roleDisplay = "Author"
	}
	who := map[string]any{
		"display": "Flint FHIR System Agent",
	}
	if secCtx != nil {
		if patID := cleanID(secCtx.GetPatientId()); patID != "" && auth.IsPatientRestricted(secCtx) {
			who = map[string]any{"reference": "Patient/" + patID}
		} else if sub := strings.TrimSpace(secCtx.GetSubject()); sub != "" {
			if strings.Contains(sub, "/") {
				who = map[string]any{"reference": sub}
			} else {
				who = map[string]any{"display": sub}
			}
		}
	}
	return map[string]any{
		"type": map[string]any{
			"coding": []any{
				map[string]any{
					"system":  "http://terminology.hl7.org/CodeSystem/provenance-participant-type",
					"code":    roleCode,
					"display": roleDisplay,
				},
			},
		},
		"who": who,
	}
}

// recordAutoProvenance creates and indexes a US Core Provenance resource for a newly created
// or updated resource when requested via the X-Provenance HTTP header.
func (s *Server) recordAutoProvenance(
	r *http.Request,
	w http.ResponseWriter,
	tenant, resType, resID string,
	resVersion int,
	targetIdx *store.SearchIndexes,
	spec *xProvenanceSpec,
) {
	if spec == nil || !spec.enabled || s.store == nil {
		return
	}
	if strings.EqualFold(resType, "Provenance") || strings.EqualFold(resType, "AuditEvent") {
		return
	}

	secCtx, _ := auth.FromContext(r.Context())
	provID := fmt.Sprintf("prov-%s-%s-v%d", strings.ToLower(resType), resID, max(resVersion, 1))
	if spec.template != nil {
		if customID, _ := spec.template["id"].(string); strings.TrimSpace(customID) != "" {
			provID = strings.TrimSpace(customID)
		}
	}

	actCode := "CREATE"
	actDisplay := "create"
	if resVersion > 1 {
		actCode = "UPDATE"
		actDisplay = "revise"
	}

	provMap := map[string]any{
		"resourceType": "Provenance",
		"id":           provID,
		"meta": map[string]any{
			"profile": []string{"http://hl7.org/fhir/us/core/StructureDefinition/us-core-provenance"},
		},
		"target": []any{
			map[string]any{
				"reference": fmt.Sprintf("%s/%s", resType, resID),
			},
		},
		"recorded": time.Now().UTC().Format(time.RFC3339),
		"activity": map[string]any{
			"coding": []any{
				map[string]any{
					"system":  "http://terminology.hl7.org/CodeSystem/v3-DataOperation",
					"code":    actCode,
					"display": actDisplay,
				},
			},
		},
		"agent": []any{
			buildDefaultProvenanceAgent(secCtx, "author", "Author"),
		},
	}

	if spec.template != nil {
		if agents, ok := spec.template["agent"].([]any); ok && len(agents) > 0 {
			provMap["agent"] = agents
		}
		for _, field := range []string{"reason", "activity", "entity", "occurredDateTime", "recorded", "location", "policy"} {
			if val, exists := spec.template[field]; exists && val != nil {
				provMap[field] = val
			}
		}
	}

	patientID := extractPatientIDFromIndexes(resType, resID, targetIdx)
	if persistedID, err := s.persistSystemProvenanceMap(r.Context(), tenant, provMap, patientID); err == nil && persistedID != "" {
		w.Header().Set("X-Provenance-Location", fmt.Sprintf("/fhir/r4/%s/Provenance/%s", tenant, persistedID))
	}
}

func (s *Server) persistSystemProvenanceMap(ctx context.Context, tenant string, provMap map[string]any, patientID string) (string, error) {
	if s.store == nil {
		return "", fmt.Errorf("store not configured")
	}
	md, ok := s.protoRegistry["Provenance"]
	if !ok {
		return "", fmt.Errorf("provenance descriptor not registered")
	}
	provID, _ := provMap["id"].(string)
	if provID == "" {
		provID = "prov-" + generateID()
		provMap["id"] = provID
	}
	rawJSON, err := json.Marshal(provMap)
	if err != nil {
		return "", err
	}
	normalizedBody, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON)
	if err != nil {
		return "", err
	}
	msg := dynamicpb.NewMessage(md)
	unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := unmarshaler.Unmarshal(normalizedBody, msg); err != nil {
		return "", err
	}
	setProtoResourceID(msg, provID)
	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		return "", err
	}
	var idx *store.SearchIndexes
	if extractor, ok := s.extractors["Provenance"]; ok {
		idx, _ = extractor(tenant, provID, protoBytes)
	}
	if idx == nil {
		idx = &store.SearchIndexes{}
	}
	if patientID != "" {
		appendProvenancePatientRef(idx, tenant, provID, cleanID(patientID))
	} else {
		s.enrichProvenancePatientIndex(ctx, tenant, provID, idx)
	}

	rec, err := s.store.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      tenant,
		ResType:       "Provenance",
		ResID:         provID,
		ResourceProto: protoBytes,
		SearchIndexes: idx,
	})
	if err != nil {
		return "", err
	}
	s.publishCDC(ctx, automq.Message{
		TenantID:  tenant,
		ResType:   "Provenance",
		ResID:     provID,
		ProtoData: rec.ResourceProto,
		Op:        "U",
	})
	return provID, nil
}

func appendProvenancePatientRef(idx *store.SearchIndexes, tenant, provID, patientID string) {
	if idx == nil || patientID == "" {
		return
	}
	for _, ref := range idx.References {
		if (ref.SpName == "patient" || ref.SpName == "subject") && ref.TargetID == patientID {
			return
		}
	}
	idx.References = append(idx.References,
		store.SpidxReference{
			TenantID:   tenant,
			ResType:    "Provenance",
			ResID:      provID,
			SpName:     "patient",
			TargetType: "Patient",
			TargetID:   patientID,
		},
		store.SpidxReference{
			TenantID:   tenant,
			ResType:    "Provenance",
			ResID:      provID,
			SpName:     "subject",
			TargetType: "Patient",
			TargetID:   patientID,
		},
	)
}

// enrichProvenancePatientIndex resolves the Patient compartment for a Provenance resource
// whose target references a clinical compartment resource (e.g. Observation/obs-1) so that
// patient-compartment queries and SMART patient-scoped tokens work uniformly on Provenance.
func (s *Server) enrichProvenancePatientIndex(ctx context.Context, tenant, provID string, idx *store.SearchIndexes) {
	if idx == nil {
		return
	}
	for _, ref := range idx.References {
		if ref.TargetType == "Patient" && ref.TargetID != "" {
			appendProvenancePatientRef(idx, tenant, provID, ref.TargetID)
			return
		}
	}
	if s.store == nil {
		return
	}
	for _, ref := range idx.References {
		if ref.SpName != "target" || ref.TargetType == "" || ref.TargetID == "" {
			continue
		}
		if strings.EqualFold(ref.TargetType, "Patient") {
			appendProvenancePatientRef(idx, tenant, provID, ref.TargetID)
			return
		}
		if store.IsPatientCompartmentResourceType(ref.TargetType) {
			rec, err := s.store.ReadResourceWithMeta(ctx, tenant, ref.TargetType, ref.TargetID)
			if err != nil || rec == nil {
				continue
			}
			if extractor, ok := s.extractors[ref.TargetType]; ok && len(rec.ResourceProto) > 0 {
				tIdx, err := extractor(tenant, ref.TargetID, rec.ResourceProto)
				if err == nil {
					if patID := extractPatientIDFromIndexes(ref.TargetType, ref.TargetID, tIdx); patID != "" {
						appendProvenancePatientRef(idx, tenant, provID, patID)
						return
					}
				}
			}
		}
	}
}

// handleResourceProvenance implements GET /fhir/r4/{tenant}/{resourceType}/{id}/$provenance,
// returning a searchset Bundle of all Provenance records targeting {resourceType}/{id}.
func (s *Server) handleResourceProvenance(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")

	if _, ok := s.protoRegistry[resType]; !ok {
		writeOperationOutcome(w, http.StatusBadRequest, "not-supported",
			fmt.Sprintf("resource type %s not registered", resType))
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "exception", "store not configured")
		return
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx {
		if !auth.Allows(secCtx, "Provenance", auth.ActionRead) && !auth.Allows(secCtx, "Provenance", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient scope to read Provenance for %s/%s", resType, resID))
			return
		}
	}

	// Verify target resource exists and caller is allowed to read it
	targetRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("%s/%s not found", resType, resID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted",
			fmt.Sprintf("%s/%s has been deleted", resType, resID))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read target resource for $provenance")
		return
	}
	if hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, resType, resID, targetRec.ResourceProto) {
		writeOperationOutcome(w, http.StatusForbidden, "forbidden",
			fmt.Sprintf("insufficient granular scope to read %s/%s for $provenance", resType, resID))
		return
	}

	sp := store.SearchParams{
		TenantID:         tenant,
		ResType:          "Provenance",
		References:       map[string]string{"target": resType + "/" + resID},
		ReferenceFilters: map[string][]string{"target": {resType + "/" + resID}},
		Count:            100,
	}
	sr, err := s.store.Search(r.Context(), sp)
	if err != nil {
		s.logger.Error("$provenance search failed", "error", err, "type", resType, "id", resID)
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to query Provenance records")
		return
	}

	if hasSecCtx && len(sr.Matches) > 0 {
		filtered := make([]store.SearchResult, 0, len(sr.Matches))
		for _, m := range sr.Matches {
			if s.resourceAllowedByGranularScope(secCtx, tenant, "Provenance", m.ResID, m.ResourceProto) {
				filtered = append(filtered, m)
			}
		}
		sr.Matches = filtered
		sr.Total = len(filtered)
	}

	s.writeSearchSetBundleWithOpts(w, r, sr, sp)
}
