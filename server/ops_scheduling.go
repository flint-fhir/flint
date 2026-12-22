package server

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
)

// =============================================================================
// HL7 FHIR R4 / Argonaut Scheduling: Appointment/$find, $hold, $book (Wave 18)
// =============================================================================

func (s *Server) handleAppointmentFind(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Appointment/$find only supports GET and POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusNotImplemented, "not-supported", "Appointment/$find requires an operational store")
		return
	}

	tenant := r.PathValue("tenant")
	q := r.URL.Query()
	startParam := strings.TrimSpace(q.Get("start"))
	endParam := strings.TrimSpace(q.Get("end"))
	specialtyParam := strings.TrimSpace(q.Get("specialty"))
	visitTypeParam := strings.TrimSpace(q.Get("visit-type"))
	if visitTypeParam == "" {
		visitTypeParam = strings.TrimSpace(q.Get("service-type"))
	}
	practitionerParam := strings.TrimSpace(q.Get("practitioner"))
	organizationParam := strings.TrimSpace(q.Get("organization"))
	locationParam := strings.TrimSpace(q.Get("location"))

	if r.Method == http.MethodPost && r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 2<<20)); err == nil && len(rawBody) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "Parameters"); err == nil && bodyMap != nil {
				if bodyMap["resourceType"] == "Parameters" {
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							val := extractParamString(pm)
							switch name {
							case "start":
								if startParam == "" {
									startParam = val
								}
							case "end":
								if endParam == "" {
									endParam = val
								}
							case "specialty":
								if specialtyParam == "" {
									specialtyParam = val
								}
							case "visit-type", "service-type":
								if visitTypeParam == "" {
									visitTypeParam = val
								}
							case "practitioner":
								if practitionerParam == "" {
									practitionerParam = val
								}
							case "organization":
								if organizationParam == "" {
									organizationParam = val
								}
							case "location":
								if locationParam == "" {
									locationParam = val
								}
							}
						}
					}
				}
			}
		}
	}

	if secCtx, ok := auth.FromContext(r.Context()); ok && secCtx != nil {
		if !auth.Allows(secCtx, "Appointment", auth.ActionRead) && !auth.Allows(secCtx, "Appointment", auth.ActionSearch) &&
			!auth.Allows(secCtx, "Slot", auth.ActionRead) && !auth.Allows(secCtx, "Slot", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for Appointment/$find")
			return
		}
	}

	var startBound, endBound time.Time
	if startParam != "" {
		if dOp, err := store.ParseDateOp(startParam); err == nil && !dOp.Value.IsZero() {
			startBound = dOp.Value
		}
	}
	if endParam != "" {
		if dOp, err := store.ParseDateOp(endParam); err == nil && !dOp.Value.IsZero() {
			endBound = dOp.Value
		}
	}

	slotRes, err := s.store.Search(r.Context(), store.SearchParams{
		TenantID: tenant,
		ResType:  "Slot",
		Count:    200,
	})
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "Slot search failed: "+err.Error())
		return
	}

	var proposedEntries []any
	var includeEntries []any
	matchCount := 0

	for _, sr := range slotRes.Matches {
		slotMap, err := s.protoToFHIRMapWithMeta("Slot", sr.ResourceProto, sr.ResVersion, sr.LastUpdated)
		if err != nil {
			continue
		}
		status, _ := slotMap["status"].(string)
		if status != "" && status != "free" {
			continue
		}

		slotStartStr, _ := slotMap["start"].(string)
		slotEndStr, _ := slotMap["end"].(string)
		if !startBound.IsZero() && slotStartStr != "" {
			if stOp, err := store.ParseDateOp(slotStartStr); err == nil && !stOp.Value.IsZero() && stOp.Value.Before(startBound) {
				continue
			}
		}
		if !endBound.IsZero() && slotEndStr != "" {
			if etOp, err := store.ParseDateOp(slotEndStr); err == nil && !etOp.Value.IsZero() && etOp.Value.After(endBound) {
				continue
			}
		}

		// Load associated Schedule if referenced
		var schedMap map[string]any
		if schedObj, ok := slotMap["schedule"].(map[string]any); ok {
			if schedRef, _ := schedObj["reference"].(string); schedRef != "" {
				schedID := cleanID(schedRef)
				if schedRec, getErr := s.store.ReadResourceWithMeta(r.Context(), tenant, "Schedule", schedID); getErr == nil {
					schedMap, _ = s.protoToFHIRMapWithMeta("Schedule", schedRec.ResourceProto, schedRec.ResVersion, schedRec.LastUpdated)
				}
			}
		}

		if specialtyParam != "" {
			if !matchesCodeableFilter(slotMap["specialty"], specialtyParam) && (schedMap == nil || !matchesCodeableFilter(schedMap["specialty"], specialtyParam)) {
				continue
			}
		}
		if visitTypeParam != "" {
			if !matchesCodeableFilter(slotMap["serviceType"], visitTypeParam) && !matchesCodeableFilter(slotMap["appointmentType"], visitTypeParam) &&
				(schedMap == nil || !matchesCodeableFilter(schedMap["serviceType"], visitTypeParam)) {
				continue
			}
		}
		if practitionerParam != "" && !scheduleHasActor(schedMap, "Practitioner", practitionerParam) {
			continue
		}
		if organizationParam != "" && !scheduleHasActor(schedMap, "Organization", organizationParam) {
			continue
		}
		if locationParam != "" && !scheduleHasActor(schedMap, "Location", locationParam) {
			continue
		}

		var participants []any
		if schedMap != nil {
			if actors, ok := schedMap["actor"].([]any); ok {
				for _, a := range actors {
					if am, ok := a.(map[string]any); ok {
						participants = append(participants, map[string]any{
							"actor":  am,
							"status": "needs-action",
						})
					}
				}
			}
		}
		if len(participants) == 0 {
			participants = []any{
				map[string]any{
					"status": "needs-action",
				},
			}
		}

		proposedAppt := map[string]any{
			"resourceType": "Appointment",
			"id":           "proposed-" + sr.ResID,
			"status":       "proposed",
			"start":        slotStartStr,
			"end":          slotEndStr,
			"slot": []any{
				map[string]any{"reference": "Slot/" + sr.ResID},
			},
			"participant": participants,
		}
		if st, ok := slotMap["serviceType"]; ok {
			proposedAppt["serviceType"] = st
		} else if schedMap != nil && schedMap["serviceType"] != nil {
			proposedAppt["serviceType"] = schedMap["serviceType"]
		}
		if sp, ok := slotMap["specialty"]; ok {
			proposedAppt["specialty"] = sp
		} else if schedMap != nil && schedMap["specialty"] != nil {
			proposedAppt["specialty"] = schedMap["specialty"]
		}

		matchCount++
		proposedEntries = append(proposedEntries, map[string]any{
			"fullUrl":  "Appointment/proposed-" + sr.ResID,
			"resource": proposedAppt,
			"search":   map[string]any{"mode": "match"},
		})
		includeEntries = append(includeEntries, map[string]any{
			"fullUrl":  "Slot/" + sr.ResID,
			"resource": slotMap,
			"search":   map[string]any{"mode": "include"},
		})
	}

	entries := make([]any, 0, len(proposedEntries)+len(includeEntries))
	entries = append(entries, proposedEntries...)
	entries = append(entries, includeEntries...)
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", map[string]any{
		"resourceType": "Bundle",
		"id":           fmt.Sprintf("appointment-find-%d", time.Now().UTC().UnixNano()),
		"type":         "searchset",
		"total":        matchCount,
		"entry":        entries,
	})
}

func matchesCodeableFilter(raw any, filter string) bool {
	if raw == nil || filter == "" {
		return false
	}
	wantSys := ""
	wantCode := strings.TrimSpace(filter)
	if idx := strings.IndexByte(wantCode, '|'); idx >= 0 {
		wantSys = strings.TrimSpace(wantCode[:idx])
		wantCode = strings.TrimSpace(wantCode[idx+1:])
	}
	checkConcept := func(cm map[string]any) bool {
		if codings, ok := cm["coding"].([]any); ok {
			for _, rawC := range codings {
				if cMap, ok := rawC.(map[string]any); ok {
					sys, _ := cMap["system"].(string)
					code, _ := cMap["code"].(string)
					if strings.EqualFold(code, wantCode) && (wantSys == "" || strings.EqualFold(sys, wantSys)) {
						return true
					}
				}
			}
		}
		if txt, _ := cm["text"].(string); txt != "" && strings.EqualFold(txt, wantCode) {
			return true
		}
		return false
	}
	switch v := raw.(type) {
	case map[string]any:
		return checkConcept(v)
	case []any:
		for _, elem := range v {
			if cm, ok := elem.(map[string]any); ok && checkConcept(cm) {
				return true
			}
		}
	}
	return false
}

func scheduleHasActor(schedMap map[string]any, actorType, target string) bool {
	if schedMap == nil {
		return false
	}
	targetID := cleanID(target)
	actors, ok := schedMap["actor"].([]any)
	if !ok {
		return false
	}
	for _, rawA := range actors {
		if am, ok := rawA.(map[string]any); ok {
			ref, _ := am["reference"].(string)
			if strings.EqualFold(cleanID(ref), targetID) || strings.EqualFold(ref, actorType+"/"+targetID) {
				return true
			}
		}
	}
	return false
}

func (s *Server) handleAppointmentHold(w http.ResponseWriter, r *http.Request) {
	s.handleAppointmentHoldOrBook(w, r, false)
}

func (s *Server) handleAppointmentBook(w http.ResponseWriter, r *http.Request) {
	s.handleAppointmentHoldOrBook(w, r, true)
}

func (s *Server) handleAppointmentHoldOrBook(w http.ResponseWriter, r *http.Request, isBook bool) {
	opName := "$hold"
	targetApptStatus := "pending"
	targetSlotStatus := "busy-tentative"
	if isBook {
		opName = "$book"
		targetApptStatus = "booked"
		targetSlotStatus = "busy"
	}

	if r.Method != http.MethodPost {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "Appointment/"+opName+" only supports POST")
		return
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusNotImplemented, "not-supported", "Appointment/"+opName+" requires an operational store")
		return
	}

	tenant := r.PathValue("tenant")
	pathApptID := strings.TrimSpace(r.PathValue("id"))

	if secCtx, ok := auth.FromContext(r.Context()); ok && secCtx != nil {
		if !auth.Allows(secCtx, "Appointment", auth.ActionCreate) && !auth.Allows(secCtx, "Appointment", auth.ActionUpdate) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope for Appointment/"+opName)
			return
		}
	}

	var apptMap map[string]any
	var slotRefs []string
	var patientRefs []string
	var comment string
	var apptIDParam string

	if r.Body != nil {
		if rawBody, err := io.ReadAll(io.LimitReader(r.Body, 4<<20)); err == nil && len(rawBody) > 0 {
			if bodyMap, err := s.decodeOperationBodyMap(r, rawBody, "Appointment"); err == nil && bodyMap != nil {
				switch bodyMap["resourceType"] {
				case "Appointment":
					apptMap = bodyMap
				case "Parameters":
					if params, ok := bodyMap["parameter"].([]any); ok {
						for _, rawP := range params {
							pm, ok := rawP.(map[string]any)
							if !ok {
								continue
							}
							name, _ := pm["name"].(string)
							switch name {
							case "appt-resource", "appointment", "resource":
								if res, ok := pm["resource"].(map[string]any); ok && res["resourceType"] == "Appointment" {
									apptMap = res
								}
							case "appt-id", "appointment-id":
								apptIDParam = extractParamString(pm)
							case "slot-id", "slot":
								if v := extractParamString(pm); v != "" {
									slotRefs = append(slotRefs, v)
								}
							case "patient-id", "patient":
								if v := extractParamString(pm); v != "" {
									patientRefs = append(patientRefs, v)
								}
							case "comment":
								comment = extractParamString(pm)
							}
						}
					}
				}
			}
		}
	}

	if apptMap == nil {
		lookupID := pathApptID
		if lookupID == "" {
			lookupID = cleanID(apptIDParam)
		}
		if lookupID != "" && !strings.HasPrefix(lookupID, "proposed-") {
			if apptRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Appointment", lookupID); err == nil {
				apptMap, _ = s.protoToFHIRMapWithMeta("Appointment", apptRec.ResourceProto, apptRec.ResVersion, apptRec.LastUpdated)
			}
		}
		if apptMap == nil && strings.HasPrefix(lookupID, "proposed-") {
			slotRefs = append(slotRefs, "Slot/"+strings.TrimPrefix(lookupID, "proposed-"))
		}
	}

	if apptMap == nil {
		apptID := pathApptID
		if apptID == "" {
			apptID = cleanID(apptIDParam)
		}
		apptMap = map[string]any{
			"resourceType": "Appointment",
			"id":           apptID,
		}
	}

	if existingSlots, ok := apptMap["slot"].([]any); ok {
		for _, rawS := range existingSlots {
			if sm, ok := rawS.(map[string]any); ok {
				if ref, _ := sm["reference"].(string); ref != "" {
					slotRefs = append(slotRefs, ref)
				}
			}
		}
	}

	seenSlots := make(map[string]bool)
	var uniqueSlotIDs []string
	for _, sr := range slotRefs {
		sid := cleanID(sr)
		if sid != "" && !seenSlots[sid] {
			seenSlots[sid] = true
			uniqueSlotIDs = append(uniqueSlotIDs, sid)
		}
	}

	// Validate and transition referenced Slots
	var slotObjs []any
	var updatedSlotEntries []any
	var firstStart, lastEnd string
	for _, sid := range uniqueSlotIDs {
		slotRec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Slot", sid)
		if err != nil {
			writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Slot/%s not found", sid))
			return
		}
		slotMap, err := s.protoToFHIRMapWithMeta("Slot", slotRec.ResourceProto, slotRec.ResVersion, slotRec.LastUpdated)
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "decode Slot/"+sid+": "+err.Error())
			return
		}
		curStatus, _ := slotMap["status"].(string)
		if curStatus == "busy" || curStatus == "busy-unavailable" || (!isBook && curStatus == "busy-tentative") {
			writeOperationOutcome(w, http.StatusUnprocessableEntity, "conflict", fmt.Sprintf("Slot/%s is not available (current status: %s)", sid, curStatus))
			return
		}
		if st, _ := slotMap["start"].(string); st != "" && firstStart == "" {
			firstStart = st
		}
		if et, _ := slotMap["end"].(string); et != "" {
			lastEnd = et
		}
		slotMap["status"] = targetSlotStatus
		slotMap["resourceType"] = "Slot"
		slotMap["id"] = sid
		_, _, _, savedSlot, err := s.upsertResourceMap(r.Context(), tenant, slotMap)
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "persist Slot/"+sid+": "+err.Error())
			return
		}
		if savedSlot != nil {
			slotMap = savedSlot
		}
		slotObjs = append(slotObjs, map[string]any{"reference": "Slot/" + sid})
		updatedSlotEntries = append(updatedSlotEntries, map[string]any{
			"fullUrl":  "Slot/" + sid,
			"resource": slotMap,
			"search":   map[string]any{"mode": "include"},
		})
	}

	apptID, _ := apptMap["id"].(string)
	if apptID == "" || strings.HasPrefix(apptID, "proposed-") {
		if len(uniqueSlotIDs) > 0 {
			apptID = "appt-" + uniqueSlotIDs[0]
		} else {
			apptID = fmt.Sprintf("appt-%d", time.Now().UTC().UnixNano())
		}
		apptMap["id"] = apptID
	}
	apptMap["resourceType"] = "Appointment"
	apptMap["status"] = targetApptStatus
	if len(slotObjs) > 0 {
		apptMap["slot"] = slotObjs
	}
	if firstStart != "" && apptMap["start"] == nil {
		apptMap["start"] = firstStart
	}
	if lastEnd != "" && apptMap["end"] == nil {
		apptMap["end"] = lastEnd
	}
	if comment != "" {
		apptMap["comment"] = comment
	}

	var participants []any
	if existingP, ok := apptMap["participant"].([]any); ok {
		participants = existingP
	}
	for _, patRef := range patientRefs {
		normPatRef := patRef
		if !strings.Contains(normPatRef, "/") {
			normPatRef = "Patient/" + normPatRef
		}
		found := false
		for _, rawP := range participants {
			if pm, ok := rawP.(map[string]any); ok {
				if actor, ok := pm["actor"].(map[string]any); ok {
					if ref, _ := actor["reference"].(string); strings.EqualFold(ref, normPatRef) {
						pm["status"] = "accepted"
						found = true
					}
				}
			}
		}
		if !found {
			participants = append(participants, map[string]any{
				"actor":  map[string]any{"reference": normPatRef},
				"status": "accepted",
			})
		}
	}
	if len(participants) == 0 {
		participants = []any{
			map[string]any{
				"status": "accepted",
			},
		}
	}
	apptMap["participant"] = participants

	_, _, _, savedAppt, err := s.upsertResourceMap(r.Context(), tenant, apptMap)
	if err != nil {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "persist Appointment: "+err.Error())
		return
	}
	if savedAppt != nil {
		apptMap = savedAppt
	}

	bundleEntries := []any{
		map[string]any{
			"fullUrl":  "Appointment/" + apptID,
			"resource": apptMap,
			"search":   map[string]any{"mode": "match"},
		},
	}
	bundleEntries = append(bundleEntries, updatedSlotEntries...)
	bundleEntries = append(bundleEntries, map[string]any{
		"resource": map[string]any{
			"resourceType": "OperationOutcome",
			"issue": []map[string]any{
				{
					"severity":    "information",
					"code":        "informational",
					"diagnostics": fmt.Sprintf("Appointment/%s transitioned to %s (%d slot(s) marked %s)", apptID, targetApptStatus, len(uniqueSlotIDs), targetSlotStatus),
				},
			},
		},
		"search": map[string]any{"mode": "outcome"},
	})

	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", map[string]any{
		"resourceType": "Bundle",
		"id":           "appointment-" + strings.TrimPrefix(opName, "$") + "-" + apptID,
		"type":         "searchset",
		"total":        1,
		"entry":        bundleEntries,
	})
}
