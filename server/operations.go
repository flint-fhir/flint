package server

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"sort"
	"strings"
	"time"

	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/reflect/protoreflect"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

type patientDemographics struct {
	identifiers []codingKey
	families    []string
	givens      []string
	birthDate   string
	gender      string
	postalCodes []string
	telecoms    []string
}

type codingKey struct {
	system string
	code   string
}

func extractPatientDemographics(pat map[string]any) patientDemographics {
	var d patientDemographics
	if rawIDs, ok := pat["identifier"].([]any); ok {
		for _, item := range rawIDs {
			if m, ok := item.(map[string]any); ok {
				sys := strings.ToLower(strings.TrimSpace(stringField(m, "system")))
				val := strings.ToLower(strings.TrimSpace(stringField(m, "value")))
				if val != "" {
					d.identifiers = append(d.identifiers, codingKey{system: sys, code: val})
				}
			}
		}
	}
	if rawNames, ok := pat["name"].([]any); ok {
		for _, item := range rawNames {
			if m, ok := item.(map[string]any); ok {
				if fam := strings.ToLower(strings.TrimSpace(stringField(m, "family"))); fam != "" {
					d.families = append(d.families, fam)
				}
				if givs, ok := m["given"].([]any); ok {
					for _, g := range givs {
						if gs, ok := g.(string); ok {
							if trimmed := strings.ToLower(strings.TrimSpace(gs)); trimmed != "" {
								d.givens = append(d.givens, trimmed)
							}
						}
					}
				}
			}
		}
	}
	d.birthDate = strings.TrimSpace(stringField(pat, "birthDate"))
	d.gender = strings.ToLower(strings.TrimSpace(stringField(pat, "gender")))
	if rawAddrs, ok := pat["address"].([]any); ok {
		for _, item := range rawAddrs {
			if m, ok := item.(map[string]any); ok {
				if pc := strings.ToLower(strings.TrimSpace(stringField(m, "postalCode"))); pc != "" {
					d.postalCodes = append(d.postalCodes, pc)
				}
			}
		}
	}
	if rawTel, ok := pat["telecom"].([]any); ok {
		for _, item := range rawTel {
			if m, ok := item.(map[string]any); ok {
				if v := normalizeTelecomValue(stringField(m, "value")); v != "" {
					d.telecoms = append(d.telecoms, v)
				}
			}
		}
	}
	return d
}

func (d patientDemographics) isEmpty() bool {
	return len(d.identifiers) == 0 &&
		len(d.families) == 0 &&
		len(d.givens) == 0 &&
		d.birthDate == "" &&
		d.gender == "" &&
		len(d.postalCodes) == 0 &&
		len(d.telecoms) == 0
}

func normalizeTelecomValue(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if strings.Contains(s, "@") {
		return s
	}
	var b strings.Builder
	for _, r := range s {
		if r >= '0' && r <= '9' {
			b.WriteRune(r)
		}
	}
	return b.String()
}

func stringField(m map[string]any, key string) string {
	if m == nil {
		return ""
	}
	if s, ok := m[key].(string); ok {
		return s
	}
	return ""
}

func scorePatientCandidate(target, cand patientDemographics) float64 {
	score := 0.0

	// 1. Identifier match (+0.50)
	idMatched := false
	for _, tid := range target.identifiers {
		for _, cid := range cand.identifiers {
			if tid.code == cid.code && (tid.system == "" || cid.system == "" || tid.system == cid.system) {
				idMatched = true
				break
			}
		}
		if idMatched {
			break
		}
	}
	if idMatched {
		score += 0.50
	}

	// 2. Family name match (+0.15)
	famMatched := false
	for _, tf := range target.families {
		for _, cf := range cand.families {
			if tf == cf {
				famMatched = true
				break
			}
		}
		if famMatched {
			break
		}
	}
	if famMatched {
		score += 0.15
	}

	// 3. Given name match (+0.10 exact, +0.05 prefix/initial)
	givenScore := 0.0
	for _, tg := range target.givens {
		for _, cg := range cand.givens {
			if tg == cg {
				givenScore = 0.10
				break
			}
			if strings.HasPrefix(tg, cg) || strings.HasPrefix(cg, tg) {
				if givenScore < 0.05 {
					givenScore = 0.05
				}
			}
		}
		if givenScore == 0.10 {
			break
		}
	}
	score += givenScore

	// 4. BirthDate match (+0.15 exact, -0.10 mismatch if both present)
	if target.birthDate != "" && cand.birthDate != "" {
		if target.birthDate == cand.birthDate {
			score += 0.15
		}
	}

	// 5. Gender match (+0.05)
	if target.gender != "" && cand.gender != "" && target.gender == cand.gender {
		score += 0.05
	}

	// 6. PostalCode or Telecom match (+0.05)
	contactMatched := false
	for _, tpc := range target.postalCodes {
		for _, cpc := range cand.postalCodes {
			if tpc == cpc {
				contactMatched = true
				break
			}
		}
	}
	if !contactMatched {
		for _, tt := range target.telecoms {
			for _, ct := range cand.telecoms {
				if tt != "" && tt == ct {
					contactMatched = true
					break
				}
			}
		}
	}
	if contactMatched {
		score += 0.05
	}

	// Bonus when deterministic demographics (family + given + birthDate) all align
	// even if MRN/identifier was not supplied in the query template:
	if !idMatched && famMatched && givenScore == 0.10 && target.birthDate != "" && target.birthDate == cand.birthDate {
		score += 0.40
	}

	if score > 0.99 {
		score = 0.99
	}
	return math.Round(score*100) / 100
}

func matchGradeForScore(score float64) string {
	switch {
	case score >= 0.80:
		return "certain"
	case score >= 0.50:
		return "probable"
	default:
		return "possible"
	}
}

// handlePatientMatch implements POST /fhir/r4/{tenant}/Patient/$match
// per HL7 FHIR R4 OperationDefinition/Patient-match (MPI probabilistic/deterministic matching).
func (s *Server) handlePatientMatch(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	if s.store == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 5*1024*1024))
	if err != nil || len(body) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Patient/$match requires a non-empty Parameters JSON body")
		return
	}

	var payload map[string]any
	var templateProto []byte
	if isProtoContentType(r) {
		templateProto = append([]byte(nil), body...)
		if m, pErr := s.protoToFHIRMapWithMeta("Parameters", body, 0, time.Time{}); pErr == nil && m != nil {
			if rawParams, ok := m["parameter"].([]any); ok && len(rawParams) > 0 {
				if firstMap, ok := rawParams[0].(map[string]any); ok {
					if name, _ := firstMap["name"].(string); name != "" {
						m["resourceType"] = "Parameters"
						payload = m
						templateProto = nil
					}
				}
			}
		}
		if payload == nil {
			m, pErr := s.protoToFHIRMapWithMeta("Patient", body, 0, time.Time{})
			if pErr != nil || m == nil {
				writeOperationOutcome(w, http.StatusBadRequest, "structure", "invalid Protobuf in Patient/$match body")
				return
			}
			m["resourceType"] = "Patient"
			payload = m
		}
	} else if isXMLContentType(r) {
		var xmlErr error
		payload, xmlErr = decodeXMLBodyToFHIRMap(body)
		if xmlErr != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure", "invalid XML in Patient/$match body")
			return
		}
	} else {
		if err := json.Unmarshal(body, &payload); err != nil {
			writeOperationOutcome(w, http.StatusBadRequest, "structure", "invalid JSON in Patient/$match body")
			return
		}
	}

	var templatePatient map[string]any
	onlyCertain := false
	maxCount := 20

	switch payload["resourceType"] {
	case "Parameters":
		if params, ok := payload["parameter"].([]any); ok {
			for _, rawParam := range params {
				pm, ok := rawParam.(map[string]any)
				if !ok {
					continue
				}
				switch pm["name"] {
				case "resource":
					if res, ok := pm["resource"].(map[string]any); ok {
						if patSub, ok := res["patient"].(map[string]any); ok {
							patSub["resourceType"] = "Patient"
							templatePatient = patSub
						} else {
							templatePatient = res
						}
					}
				case "onlyCertainMatches":
					if b, ok := pm["valueBoolean"].(bool); ok {
						onlyCertain = b
					}
				case "count":
					if n, ok := pm["valueInteger"].(float64); ok && int(n) > 0 {
						maxCount = int(n)
					} else if n, ok := pm["valueInteger"].(int); ok && n > 0 {
						maxCount = n
					}
				}
			}
		}
	case "Patient":
		templatePatient = payload
	default:
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "Patient/$match body must be a FHIR Parameters resource")
		return
	}

	if templatePatient == nil || templatePatient["resourceType"] != "Patient" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Patient/$match requires a parameter named 'resource' containing a Patient resource")
		return
	}

	targetDemo := extractPatientDemographics(templatePatient)
	if targetDemo.isEmpty() {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "Patient/$match template Patient must contain at least one demographic attribute (identifier, name, birthDate, gender, address, or telecom)")
		return
	}

	restrictedPatID := ""
	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx && auth.IsPatientRestricted(secCtx) {
		restrictedPatID = cleanID(secCtx.GetPatientId())
	}

	rawCandidates, err := s.effectivePatientMatcher().MatchPatients(r.Context(), PatientMatchRequest{
		TenantID:            tenant,
		TemplatePatient:     templatePatient,
		PatientProto:        templateProto,
		OnlyCertainMatches:  onlyCertain,
		Count:               maxCount,
		RestrictedPatientID: restrictedPatID,
	})
	if err != nil {
		s.logger.Error("patient $match failed", "error", err, "tenant", tenant)
		statusCode := http.StatusInternalServerError
		msg := "failed to evaluate Patient/$match candidates"
		if errors.Is(err, ErrPatientMatcherUnavailable) {
			statusCode = http.StatusBadGateway
			msg = "external Patient/$match service unavailable"
		}
		writeOperationOutcome(w, statusCode, "exception", msg)
		return
	}

	type scoredCandidate struct {
		id       string
		score    float64
		grade    string
		resource map[string]any
		rec      store.SearchResult
	}
	var matches []scoredCandidate
	seenID := make(map[string]bool, len(rawCandidates))

	for _, c := range rawCandidates {
		if onlyCertain && c.Score < 0.80 {
			continue
		}
		if restrictedPatID != "" && c.PatientID != "" && c.PatientID != restrictedPatID {
			continue
		}

		resID := strings.TrimPrefix(strings.TrimSpace(c.PatientID), "Patient/")
		protoBytes := c.ResourceProto
		resVersion := c.ResVersion
		lastUpdated := c.LastUpdated

		if len(protoBytes) == 0 {
			if resID != "" {
				rec, rErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Patient", resID)
				if rErr != nil || rec == nil || rec.IsDeleted {
					continue
				}
				protoBytes = rec.ResourceProto
				resVersion = rec.ResVersion
				lastUpdated = rec.LastUpdated
			} else if c.APID != "" {
				sr, sErr := s.store.Search(r.Context(), store.SearchParams{
					TenantID: tenant,
					ResType:  "Patient",
					Tokens:   map[string]string{"identifier": "urn:azra:apid|" + c.APID},
					Count:    1,
				})
				if sErr != nil || sr == nil || len(sr.Matches) == 0 {
					continue
				}
				m0 := sr.Matches[0]
				resID = m0.ResID
				protoBytes = m0.ResourceProto
				resVersion = m0.ResVersion
				lastUpdated = m0.LastUpdated
			}
		}

		if resID == "" || seenID[resID] || len(protoBytes) == 0 {
			continue
		}
		if restrictedPatID != "" && resID != restrictedPatID {
			continue
		}
		if hasSecCtx && !s.resourceAllowedByGranularScope(secCtx, tenant, "Patient", resID, protoBytes) {
			continue
		}
		candMap, mErr := s.protoToFHIRMapWithMeta("Patient", protoBytes, resVersion, lastUpdated)
		if mErr != nil {
			continue
		}
		seenID[resID] = true
		grade := strings.TrimSpace(c.MatchGrade)
		if grade == "" {
			grade = matchGradeForScore(c.Score)
		}
		matches = append(matches, scoredCandidate{
			id:       resID,
			score:    c.Score,
			grade:    grade,
			resource: candMap,
			rec: store.SearchResult{
				ResType:       "Patient",
				ResID:         resID,
				ResVersion:    resVersion,
				LastUpdated:   lastUpdated,
				ResourceProto: protoBytes,
			},
		})
	}

	sort.Slice(matches, func(i, j int) bool {
		if matches[i].score != matches[j].score {
			return matches[i].score > matches[j].score
		}
		return matches[i].id < matches[j].id
	})

	if len(matches) > maxCount {
		matches = matches[:maxCount]
	}

	if okProto, protoCT := wantsProtoResponse(r); okProto {
		if bundleDesc := fhirutil.BundleDescriptor(); bundleDesc != nil {
			bundleMsg := dynamicpb.NewMessage(bundleDesc)
			setProtoEnumWrapper(bundleMsg, "type", "SEARCHSET")
			setProtoUint32Wrapper(bundleMsg, "total", uint32(len(matches)))
			if entryFD := bundleDesc.Fields().ByName("entry"); entryFD != nil && entryFD.IsList() {
				entryList := bundleMsg.Mutable(entryFD).List()
				for _, m := range matches {
					entryMsg := entryList.NewElement().Message()
					setProtoStringWrapper(entryMsg, "full_url", "Patient/"+m.id)
					s.setBundleEntryProtoResource(entryMsg, "Patient", m.id, m.rec.ResourceProto, m.rec.ResVersion, m.rec.LastUpdated)
					if searchFD := entryMsg.Descriptor().Fields().ByName("search"); searchFD != nil && searchFD.Kind() == protoreflect.MessageKind {
						searchMsg := entryMsg.Mutable(searchFD).Message()
						setProtoEnumWrapper(searchMsg, "mode", "MATCH")
						setProtoStringWrapper(searchMsg, "score", fmt.Sprintf("%.2f", m.score))
					}
					entryList.Append(protoreflect.ValueOfMessage(entryMsg))
				}
			}
			if protoBundleBytes, err := proto.Marshal(bundleMsg); err == nil {
				w.Header().Set("Content-Type", protoCT)
				w.Header().Set("X-Flint-Wire-Format", "google.fhir.r4.proto3")
				w.Header().Set("X-Flint-Storage-Model", "zero-json-proto3")
				w.Header().Set("X-Flint-Execution-Mode", "zero-json-protoreflect")
				w.WriteHeader(http.StatusOK)
				if r.Method != http.MethodHead {
					_, _ = w.Write(protoBundleBytes)
				}
				return
			}
		}
	}

	entries := make([]map[string]any, 0, len(matches))
	for _, m := range matches {
		entries = append(entries, map[string]any{
			"fullUrl":  "Patient/" + m.id,
			"resource": m.resource,
			"search": map[string]any{
				"mode":  "match",
				"score": m.score,
				"extension": []map[string]any{
					{
						"url":       "http://hl7.org/fhir/StructureDefinition/match-grade",
						"valueCode": m.grade,
					},
				},
			},
		})
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "searchset",
		"total":        len(entries),
		"entry":        entries,
	}

	if okXML, _ := wantsXMLResponse(r); okXML && writeFHIRXMLMap(w, r, http.StatusOK, bundle) {
		return
	}

	w.Header().Set("Content-Type", "application/fhir+json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(bundle)
}
