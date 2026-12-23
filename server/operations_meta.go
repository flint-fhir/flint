package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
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

// handleMeta implements GET /{tenant}/$meta, GET /{tenant}/{resourceType}/$meta,
// and GET /{tenant}/{resourceType}/{id}/$meta per HL7 FHIR R4 OperationDefinition/Resource-meta.
func (s *Server) handleMeta(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")

	if s.store == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	// 1. Instance-level: GET /{tenant}/{resourceType}/{id}/$meta
	if resType != "" && resID != "" {
		rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
		if errors.Is(err, store.ErrNotFound) {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("%s/%s not found", resType, resID))
			return
		}
		if errors.Is(err, store.ErrResourceDeleted) {
			writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("%s/%s has been deleted", resType, resID))
			return
		}
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read resource meta")
			return
		}
		if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, resType, resID, rec.ResourceProto) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("insufficient granular scope to read %s/%s $meta", resType, resID))
			return
		}
		resMap, err := s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to serialize resource meta")
			return
		}
		metaObj, _ := resMap["meta"].(map[string]any)
		if metaObj == nil {
			metaObj = make(map[string]any)
		}
		s.writeMetaParametersResponse(w, r, metaObj)
		return
	}

	// 2. Type-level or System-level $meta: aggregate distinct profiles, security labels, and tags
	var targetTypes []string
	if resType != "" {
		if _, ok := s.protoRegistry[resType]; !ok {
			writeOperationOutcome(w, http.StatusBadRequest, "not-supported", fmt.Sprintf("resource type %s not registered", resType))
			return
		}
		targetTypes = []string{resType}
	} else {
		targetTypes = fhirutil.USCoreResourceTypes()
	}

	seenProfiles := make(map[string]bool)
	var profiles []string
	seenSecurity := make(map[string]bool)
	var securities []map[string]any
	seenTags := make(map[string]bool)
	var tags []map[string]any

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	patientRestricted := hasSecCtx && auth.IsPatientRestricted(secCtx)
	allowedPatientID := ""
	if patientRestricted {
		allowedPatientID = cleanID(secCtx.GetPatientId())
	}

	for _, rt := range targetTypes {
		if hasSecCtx {
			if !auth.Allows(secCtx, rt, auth.ActionRead) && !auth.Allows(secCtx, rt, auth.ActionSearch) {
				continue
			}
			if patientRestricted && !strings.EqualFold(rt, "Patient") && !store.IsPatientCompartmentResourceType(rt) {
				continue
			}
		}
		for _, prof := range usCoreSupportedProfiles(rt) {
			if !seenProfiles[prof] {
				seenProfiles[prof] = true
				profiles = append(profiles, prof)
			}
		}
		sp := store.SearchParams{
			TenantID: tenant,
			ResType:  rt,
			Count:    100,
		}
		if patientRestricted && allowedPatientID != "" {
			if strings.EqualFold(rt, "Patient") {
				sp.ID = allowedPatientID
			} else if store.IsPatientCompartmentResourceType(rt) {
				sp.References = map[string]string{"patient": "Patient/" + allowedPatientID}
				sp.ReferenceFilters = map[string][]string{"patient": {"Patient/" + allowedPatientID}}
			}
		}
		sr, err := s.store.Search(r.Context(), sp)
		if err != nil {
			continue
		}
		for _, rec := range sr.Matches {
			if hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, rt, rec.ResID, rec.ResourceProto) {
				continue
			}
			resMap, err := s.protoToFHIRMapWithMeta(rt, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
			if err != nil {
				continue
			}
			metaMap, _ := resMap["meta"].(map[string]any)
			if metaMap == nil {
				continue
			}
			if rawProfs, ok := metaMap["profile"].([]any); ok {
				for _, p := range rawProfs {
					if ps, ok := p.(string); ok && ps != "" && !seenProfiles[ps] {
						seenProfiles[ps] = true
						profiles = append(profiles, ps)
					}
				}
			}
			if rawSecs, ok := metaMap["security"].([]any); ok {
				for _, sec := range rawSecs {
					if sm, ok := sec.(map[string]any); ok {
						key := codingDedupeKey(sm)
						if key != "|" && !seenSecurity[key] {
							seenSecurity[key] = true
							securities = append(securities, sm)
						}
					}
				}
			}
			if rawTags, ok := metaMap["tag"].([]any); ok {
				for _, tg := range rawTags {
					if tm, ok := tg.(map[string]any); ok {
						key := codingDedupeKey(tm)
						if key != "|" && !seenTags[key] {
							seenTags[key] = true
							tags = append(tags, tm)
						}
					}
				}
			}
		}
	}

	if !hasSecCtx && s.store != nil {
		if agg, err := s.store.AggregateMeta(r.Context(), tenant, resType); err == nil && agg != nil {
			for _, p := range agg.Profiles {
				if p != "" && !seenProfiles[p] {
					seenProfiles[p] = true
					profiles = append(profiles, p)
				}
			}
			for _, sec := range agg.Security {
				key := sec.System + "|" + sec.Code
				if key != "|" && !seenSecurity[key] {
					seenSecurity[key] = true
					m := map[string]any{"code": sec.Code}
					if sec.System != "" {
						m["system"] = sec.System
					}
					securities = append(securities, m)
				}
			}
			for _, tg := range agg.Tags {
				key := tg.System + "|" + tg.Code
				if key != "|" && !seenTags[key] {
					seenTags[key] = true
					m := map[string]any{"code": tg.Code}
					if tg.System != "" {
						m["system"] = tg.System
					}
					tags = append(tags, m)
				}
			}
		}
	}

	metaOut := make(map[string]any)
	if len(profiles) > 0 {
		metaOut["profile"] = profiles
	}
	if len(securities) > 0 {
		metaOut["security"] = securities
	}
	if len(tags) > 0 {
		metaOut["tag"] = tags
	}
	s.writeMetaParametersResponse(w, r, metaOut)
}

// handleMetaAdd implements POST /fhir/r4/{tenant}/{resourceType}/{id}/$meta-add.
func (s *Server) handleMetaAdd(w http.ResponseWriter, r *http.Request) {
	s.mutateInstanceMeta(w, r, false)
}

// handleMetaDelete implements POST /fhir/r4/{tenant}/{resourceType}/{id}/$meta-delete.
func (s *Server) handleMetaDelete(w http.ResponseWriter, r *http.Request) {
	s.mutateInstanceMeta(w, r, true)
}

func (s *Server) mutateInstanceMeta(w http.ResponseWriter, r *http.Request, isDelete bool) {
	tenant := r.PathValue("tenant")
	resType := r.PathValue("resourceType")
	resID := r.PathValue("id")

	md, ok := s.protoRegistry[resType]
	if !ok {
		writeOperationOutcome(w, http.StatusBadRequest, "not-supported", fmt.Sprintf("resource type %s not registered", resType))
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 2*1024*1024))
	if err != nil || len(body) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "non-empty Parameters body required for $meta operation")
		return
	}

	deltaMeta, err := s.extractInputValueMeta(r, body)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "required", err.Error())
		return
	}

	rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, resType, resID)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("%s/%s not found", resType, resID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("%s/%s has been deleted", resType, resID))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read resource")
		return
	}
	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionUpdate); constrained {
			if !s.resourceSatisfiesScopeConstraints(tenant, resType, resID, rec.ResourceProto, constraints) {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("insufficient granular SMART v2 scope to mutate meta of %s/%s", resType, resID))
				return
			}
		}
	}

	resMap, err := s.protoToFHIRMapWithMeta(resType, rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to deserialize current resource")
		return
	}

	curMeta, _ := resMap["meta"].(map[string]any)
	if curMeta == nil {
		curMeta = make(map[string]any)
	}

	if isDelete {
		applyMetaDelete(curMeta, deltaMeta)
	} else {
		applyMetaAdd(curMeta, deltaMeta)
	}
	resMap["meta"] = curMeta

	updatedRawJSON, err := json.Marshal(resMap)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to marshal updated resource")
		return
	}

	normalizedBody, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, updatedRawJSON)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("invalid meta update: %v", err))
		return
	}

	msg := dynamicpb.NewMessage(md)
	unmarshaler := protojson.UnmarshalOptions{DiscardUnknown: true}
	if err := unmarshaler.Unmarshal(normalizedBody, msg); err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "structure", fmt.Sprintf("invalid meta proto: %v", err))
		return
	}

	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to marshal updated proto")
		return
	}

	var idx *store.SearchIndexes
	if extractor, hasExtractor := s.extractors[resType]; hasExtractor {
		idx, _ = extractor(tenant, resID, protoBytes)
	}
	if strings.EqualFold(resType, "Provenance") {
		s.enrichProvenancePatientIndex(r.Context(), tenant, resID, idx)
	}

	newRec, err := s.store.WriteResourceWithMeta(r.Context(), store.ResourceInput{
		TenantID:      tenant,
		ResType:       resType,
		ResID:         resID,
		ResourceProto: protoBytes,
		SearchIndexes: idx,
	})
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to persist updated resource meta")
		return
	}

	s.publishCDC(r.Context(), automq.Message{
		TenantID:  tenant,
		ResType:   resType,
		ResID:     resID,
		ProtoData: protoBytes,
		Op:        "U",
	})

	finalMap, err := s.protoToFHIRMapWithMeta(resType, protoBytes, newRec.ResVersion, newRec.LastUpdated)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to serialize updated resource meta")
		return
	}
	finalMeta, _ := finalMap["meta"].(map[string]any)
	if finalMeta == nil {
		finalMeta = curMeta
	}

	w.Header().Set("ETag", store.FormatETag(newRec.ResVersion))
	w.Header().Set("Last-Modified", newRec.LastUpdated.UTC().Format(http.TimeFormat))
	s.writeMetaParametersResponse(w, r, finalMeta)
}

func (s *Server) extractInputValueMeta(r *http.Request, body []byte) (map[string]any, error) {
	var payload map[string]any
	if isProtoContentType(r) {
		m, err := s.protoToFHIRMapWithMeta("Parameters", body, 0, time.Time{})
		if err != nil {
			return nil, fmt.Errorf("invalid Protobuf Parameters body: %w", err)
		}
		if m == nil {
			return nil, fmt.Errorf("invalid Protobuf Parameters body: empty message")
		}
		m["resourceType"] = "Parameters"
		payload = m
	} else if isXMLContentType(r) {
		var xmlErr error
		payload, xmlErr = decodeXMLBodyToFHIRMap(body)
		if xmlErr != nil {
			return nil, fmt.Errorf("invalid XML body: %w", xmlErr)
		}
	} else {
		if err := json.Unmarshal(body, &payload); err != nil {
			return nil, fmt.Errorf("invalid JSON body: %w", err)
		}
	}
	if payload["resourceType"] == "Parameters" {
		if params, ok := payload["parameter"].([]any); ok {
			for _, rawParam := range params {
				if pm, ok := rawParam.(map[string]any); ok && pm["name"] == "meta" {
					if vm, ok := pm["valueMeta"].(map[string]any); ok {
						return vm, nil
					}
				}
			}
		}
		return nil, fmt.Errorf("parameters resource must contain a parameter with name='meta' and a valueMeta object")
	}
	if vm, ok := payload["meta"].(map[string]any); ok {
		return vm, nil
	}
	return nil, fmt.Errorf("request body must be a FHIR Parameters resource with valueMeta")
}

func applyMetaAdd(curMeta, addMeta map[string]any) {
	// 1. Merge profile array
	if addProfs, ok := addMeta["profile"].([]any); ok && len(addProfs) > 0 {
		existing, _ := curMeta["profile"].([]any)
		seen := make(map[string]bool, len(existing))
		for _, p := range existing {
			if ps, ok := p.(string); ok {
				seen[ps] = true
			}
		}
		for _, p := range addProfs {
			if ps, ok := p.(string); ok && ps != "" && !seen[ps] {
				seen[ps] = true
				existing = append(existing, ps)
			}
		}
		curMeta["profile"] = existing
	}

	// 2. Merge security array
	if addSec, ok := addMeta["security"].([]any); ok && len(addSec) > 0 {
		curMeta["security"] = mergeCodingSlices(curMeta["security"], addSec)
	}

	// 3. Merge tag array
	if addTag, ok := addMeta["tag"].([]any); ok && len(addTag) > 0 {
		curMeta["tag"] = mergeCodingSlices(curMeta["tag"], addTag)
	}
}

func applyMetaDelete(curMeta, delMeta map[string]any) {
	// 1. Remove matching profile URIs
	if delProfs, ok := delMeta["profile"].([]any); ok && len(delProfs) > 0 {
		removeSet := make(map[string]bool, len(delProfs))
		for _, p := range delProfs {
			if ps, ok := p.(string); ok && ps != "" {
				removeSet[ps] = true
			}
		}
		if existing, ok := curMeta["profile"].([]any); ok {
			kept := make([]any, 0, len(existing))
			for _, p := range existing {
				if ps, ok := p.(string); ok && !removeSet[ps] {
					kept = append(kept, ps)
				}
			}
			if len(kept) > 0 {
				curMeta["profile"] = kept
			} else {
				delete(curMeta, "profile")
			}
		}
	}

	// 2. Remove matching security codings
	if delSec, ok := delMeta["security"].([]any); ok && len(delSec) > 0 {
		kept := removeCodingSlices(curMeta["security"], delSec)
		if len(kept) > 0 {
			curMeta["security"] = kept
		} else {
			delete(curMeta, "security")
		}
	}

	// 3. Remove matching tag codings
	if delTag, ok := delMeta["tag"].([]any); ok && len(delTag) > 0 {
		kept := removeCodingSlices(curMeta["tag"], delTag)
		if len(kept) > 0 {
			curMeta["tag"] = kept
		} else {
			delete(curMeta, "tag")
		}
	}
}

func mergeCodingSlices(existingRaw any, additions []any) []any {
	existing, _ := existingRaw.([]any)
	seen := make(map[string]bool, len(existing))
	for _, item := range existing {
		if m, ok := item.(map[string]any); ok {
			seen[codingDedupeKey(m)] = true
		}
	}
	for _, item := range additions {
		if m, ok := item.(map[string]any); ok {
			key := codingDedupeKey(m)
			if key != "|" && !seen[key] {
				seen[key] = true
				existing = append(existing, m)
			}
		}
	}
	return existing
}

func removeCodingSlices(existingRaw any, removals []any) []any {
	existing, _ := existingRaw.([]any)
	if len(existing) == 0 {
		return nil
	}
	removeKeys := make(map[string]bool, len(removals))
	removeCodesOnly := make(map[string]bool, len(removals))
	for _, item := range removals {
		if m, ok := item.(map[string]any); ok {
			sys := strings.TrimSpace(stringField(m, "system"))
			code := strings.TrimSpace(stringField(m, "code"))
			if sys == "" && code != "" {
				removeCodesOnly[code] = true
			} else if code != "" {
				removeKeys[sys+"|"+code] = true
			}
		}
	}
	kept := make([]any, 0, len(existing))
	for _, item := range existing {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		code := strings.TrimSpace(stringField(m, "code"))
		if removeKeys[codingDedupeKey(m)] || removeCodesOnly[code] {
			continue
		}
		kept = append(kept, m)
	}
	return kept
}

func codingDedupeKey(m map[string]any) string {
	return strings.TrimSpace(stringField(m, "system")) + "|" + strings.TrimSpace(stringField(m, "code"))
}

func (s *Server) writeMetaParametersResponse(w http.ResponseWriter, r *http.Request, metaObj map[string]any) {
	resp := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{
				"name":      "return",
				"valueMeta": metaObj,
			},
		},
	}
	s.writeTerminologyResourceResponse(w, r, "Parameters", resp)
}
