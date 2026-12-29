package server

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"

	"github.com/google/uuid"
)

func (s *Server) deliverRestHook(ctx context.Context, tenant, subID, endpoint, payloadType string, headers []string, bodyBytes []byte) {
	_ = s.deliverRestHookWithStatus(ctx, tenant, subID, endpoint, payloadType, headers, bodyBytes, true)
}

func (s *Server) deliverRestHookWithStatus(ctx context.Context, tenant, subID, endpoint, payloadType string, headers []string, bodyBytes []byte, countEvent bool) bool {
	if err := ValidateSubscriptionEndpoint(endpoint, s.disallowPrivateWebhooks.Load()); err != nil {
		s.recordSubscriptionDelivery(tenant, subID, false, err.Error())
		if s.metrics != nil {
			s.metrics.subscriptionDeliveryErrorsTotal.Add(1)
		}
		return false
	}

	client, closeTransport := s.newSafeOutboundHTTPClient(3*time.Second, 0)
	defer closeTransport()

	const maxAttempts = 2
	var lastErr error
	var lastStatus int

	for attempt := range maxAttempts {
		if ctx.Err() != nil {
			return false
		}
		if attempt > 0 {
			timer := time.NewTimer(50 * time.Millisecond)
			select {
			case <-ctx.Done():
				timer.Stop()
				return false
			case <-timer.C:
			}
		}
		reqCtx, cancel := context.WithTimeout(ctx, 3*time.Second)

		var bodyReader *bytes.Reader
		if len(bodyBytes) > 0 {
			bodyReader = bytes.NewReader(bodyBytes)
		} else {
			bodyReader = bytes.NewReader(nil)
		}

		req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, endpoint, bodyReader)
		if err != nil {
			cancel()
			lastErr = err
			break
		}
		if len(bodyBytes) > 0 {
			ct := strings.TrimSpace(payloadType)
			if ct == "" {
				ct = "application/fhir+json; charset=utf-8"
			}
			req.Header.Set("Content-Type", ct)
		}
		for _, h := range headers {
			if parts := strings.SplitN(h, ":", 2); len(parts) == 2 {
				req.Header.Add(strings.TrimSpace(parts[0]), strings.TrimSpace(parts[1]))
			}
		}

		resp, err := client.Do(req)
		cancel()
		if err != nil {
			lastErr = err
			continue
		}
		_ = resp.Body.Close()
		lastStatus = resp.StatusCode
		lastErr = nil
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if countEvent {
				s.recordSubscriptionDelivery(tenant, subID, true, "")
			}
			if s.metrics != nil {
				s.metrics.subscriptionsDeliveredTotal.Add(1)
			}
			return true
		}
		if resp.StatusCode < 500 {
			break
		}
	}

	errMsg := fmt.Sprintf("HTTP %d", lastStatus)
	if lastErr != nil {
		errMsg = lastErr.Error()
	}
	s.recordSubscriptionDelivery(tenant, subID, false, errMsg)
	if s.metrics != nil {
		s.metrics.subscriptionDeliveryErrorsTotal.Add(1)
	}
	if s.logger != nil {
		s.logger.Warn("subscription rest-hook delivery failed", "endpoint", endpoint, "status", lastStatus, "error", lastErr)
	}
	return false
}

// handleSubscriptionStatus handles GET/POST /fhir/r4/{tenant}/Subscription/{id}/$status
// and GET/POST /fhir/r4/{tenant}/Subscription/$status, returning a FHIR Parameters status report
// (or a searchset Bundle of Parameters when invoked at type level without a specific id).
func (s *Server) handleSubscriptionStatus(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	if resType := r.PathValue("resourceType"); resType != "" && resType != "Subscription" {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("$status is only supported on Subscription resources (got %s)", resType))
		return
	}
	subID := strings.TrimSpace(r.PathValue("id"))
	if subID == "" {
		subID = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	if subID == "" && r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		if body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024)); err == nil && len(bytes.TrimSpace(body)) > 0 {
			if raw, err := s.decodeOperationBodyMap(r, body, "Parameters"); err == nil {
				if paramsArr, ok := raw["parameter"].([]any); ok {
					for _, p := range paramsArr {
						pm, _ := p.(map[string]any)
						name, _ := pm["name"].(string)
						if name == "id" || name == "subscription" {
							if sVal, ok := pm["valueString"].(string); ok && strings.TrimSpace(sVal) != "" {
								subID = cleanID(sVal)
								break
							}
							if cVal, ok := pm["valueId"].(string); ok && strings.TrimSpace(cVal) != "" {
								subID = cleanID(cVal)
								break
							}
							if refMap, ok := pm["valueReference"].(map[string]any); ok {
								if refStr, ok := refMap["reference"].(string); ok && strings.TrimSpace(refStr) != "" {
									subID = cleanID(refStr)
									break
								}
							}
						}
					}
				}
			}
		}
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	now := time.Now().UTC()

	if subID != "" {
		rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Subscription", subID)
		if errors.Is(err, store.ErrNotFound) {
			writeOperationOutcome(w, http.StatusNotFound, "not-found",
				fmt.Sprintf("Subscription/%s not found", subID))
			return
		}
		if errors.Is(err, store.ErrResourceDeleted) {
			writeOperationOutcome(w, http.StatusGone, "deleted",
				fmt.Sprintf("Subscription/%s has been deleted", subID))
			return
		}
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read Subscription")
			return
		}
		s.recordTenantFHIRBaseURL(r, tenant)
		subMap, mapErr := s.protoToFHIRMapWithMeta("Subscription", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
		wantsProto, _ := wantsProtoResponse(r)
		if mapErr == nil && isBackportSubscription(subMap) && !wantsProto {
			statusParams := s.buildBackportQueryStatusParameters(tenant, subID, subMap, now)
			statusID, _ := statusParams["id"].(string)
			bundle := map[string]any{
				"resourceType": "Bundle",
				"id":           uuid.NewString(),
				"type":         "searchset",
				"total":        1,
				"entry": []map[string]any{
					{
						"fullUrl":  "urn:uuid:" + statusID,
						"resource": statusParams,
						"search": map[string]any{
							"mode": "match",
						},
					},
				},
			}
			s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
			return
		}
		statusParams, err := s.buildSubscriptionStatusParameters(tenant, subID, rec.ResourceProto, rec.ResVersion, rec.LastUpdated, now)
		if err != nil {
			writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to format Subscription status")
			return
		}
		s.writeOperationResponse(w, r, http.StatusOK, "Parameters", statusParams)
		return
	}

	sr, err := s.store.Search(r.Context(), store.SearchParams{
		TenantID: tenant,
		ResType:  "Subscription",
		Count:    100,
	})
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to search Subscriptions")
		return
	}

	entries := make([]map[string]any, 0, len(sr.Matches))
	for _, m := range sr.Matches {
		statusParams, err := s.buildSubscriptionStatusParameters(tenant, m.ResID, m.ResourceProto, m.ResVersion, m.LastUpdated, now)
		if err != nil {
			continue
		}
		entries = append(entries, map[string]any{
			"fullUrl":  fmt.Sprintf("Subscription/%s/$status", m.ResID),
			"resource": statusParams,
			"search": map[string]any{
				"mode": "match",
			},
		})
	}

	bundle := map[string]any{
		"resourceType": "Bundle",
		"type":         "searchset",
		"total":        len(entries),
		"entry":        entries,
	}
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}

func (s *Server) buildBackportQueryStatusParameters(tenant, subID string, subMap map[string]any, now time.Time) map[string]any {
	fhirBase := s.resolveTenantFHIRBaseURL(tenant)
	status, _ := subMap["status"].(string)
	if status == "" {
		status = "active"
	}
	if subscriptionIsExpired(subMap, now) {
		status = "off"
	}
	criteria := strings.TrimSpace(stringField(subMap, "criteria"))
	stats := s.getSubscriptionDeliveryStats(tenant, subID)
	totalEvents := stats.eventsDelivered
	if n := len(stats.events); n > 0 && stats.events[n-1].EventNumber > totalEvents {
		totalEvents = stats.events[n-1].EventNumber
	}

	params := []map[string]any{
		{
			"name": "subscription",
			"valueReference": map[string]any{
				"reference": fhirBase + "/Subscription/" + subID,
			},
		},
	}
	if criteria != "" && (strings.HasPrefix(criteria, "http://") || strings.HasPrefix(criteria, "https://")) {
		params = append(params, map[string]any{
			"name":           "topic",
			"valueCanonical": criteria,
		})
	}
	params = append(params,
		map[string]any{
			"name":      "status",
			"valueCode": status,
		},
		map[string]any{
			"name":      "type",
			"valueCode": "query-status",
		},
		map[string]any{
			"name":        "events-since-subscription-start",
			"valueString": strconv.FormatInt(totalEvents, 10),
		},
	)
	if effectiveErr := strings.TrimSpace(stats.lastError); effectiveErr != "" {
		params = append(params, map[string]any{
			"name": "error",
			"valueCodeableConcept": map[string]any{
				"text": effectiveErr,
			},
		})
	}
	statusID := uuid.NewString()
	return map[string]any{
		"resourceType": "Parameters",
		"id":           statusID,
		"meta": map[string]any{
			"profile": []string{backportSubscriptionStatusProfileURL},
		},
		"parameter": params,
	}
}

func (s *Server) buildSubscriptionStatusParameters(
	tenant, subID string,
	resourceProto []byte,
	resVersion int,
	lastUpdated time.Time,
	now time.Time,
) (map[string]any, error) {
	subMap, err := s.protoToFHIRMapWithMeta("Subscription", resourceProto, resVersion, lastUpdated)
	if err != nil {
		return nil, err
	}

	status, _ := subMap["status"].(string)
	if subscriptionIsExpired(subMap, now) {
		status = "off"
	}
	criteria, _ := subMap["criteria"].(string)
	subErr, _ := subMap["error"].(string)

	var chType, endpoint string
	if ch, ok := subMap["channel"].(map[string]any); ok {
		chType, _ = ch["type"].(string)
		endpoint, _ = ch["endpoint"].(string)
	}

	stats := s.getSubscriptionDeliveryStats(tenant, subID)
	effectiveErr := strings.TrimSpace(stats.lastError)
	if effectiveErr == "" {
		effectiveErr = strings.TrimSpace(subErr)
	}

	params := []map[string]any{
		{
			"name": "subscription",
			"valueReference": map[string]any{
				"reference": "Subscription/" + subID,
			},
		},
		{
			"name":      "status",
			"valueCode": status,
		},
		{
			"name":      "type",
			"valueCode": "query-status",
		},
		{
			"name":        "events-since-subscription-start",
			"valueString": strconv.FormatInt(stats.eventsDelivered, 10),
		},
		{
			"name":         "events-in-notification",
			"valueInteger": 0,
		},
	}
	if criteria != "" {
		params = append(params, map[string]any{
			"name":        "criteria",
			"valueString": criteria,
		})
	}
	if chType != "" {
		params = append(params, map[string]any{
			"name":      "channel-type",
			"valueCode": chType,
		})
	}
	if endpoint != "" {
		params = append(params, map[string]any{
			"name":     "channel-endpoint",
			"valueUri": endpoint,
		})
	}
	if !stats.lastDeliveredAt.IsZero() {
		params = append(params, map[string]any{
			"name":         "last-delivered-at",
			"valueInstant": stats.lastDeliveredAt.Format(time.RFC3339),
		})
	}
	if stats.deliveryErrors > 0 {
		params = append(params, map[string]any{
			"name":         "delivery-errors",
			"valueInteger": stats.deliveryErrors,
		})
	}
	if effectiveErr != "" {
		params = append(params, map[string]any{
			"name":        "error",
			"valueString": effectiveErr,
		})
	}

	return map[string]any{
		"resourceType": "Parameters",
		"id":           subID + "-status",
		"parameter":    params,
	}, nil
}

// handleSubscriptionEvents handles GET/POST /fhir/r4/{tenant}/Subscription/{id}/$events
// and GET/POST /fhir/r4/{tenant}/Subscription/$events per the HL7 FHIR Subscriptions
// R5 Backport IG, replaying missed notification events as a history Bundle whose first
// entry is the R4 Backport SubscriptionStatus Parameters resource ("type": "event-notification").
func (s *Server) handleSubscriptionEvents(w http.ResponseWriter, r *http.Request) {
	tenant := r.PathValue("tenant")
	if resType := r.PathValue("resourceType"); resType != "" && resType != "Subscription" {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("$events is only supported on Subscription resources (got %s)", resType))
		return
	}
	if secCtx, hasSecCtx := auth.FromContext(r.Context()); hasSecCtx {
		if !auth.Allows(secCtx, "Subscription", auth.ActionRead) && !auth.Allows(secCtx, "Subscription", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to read Subscription events")
			return
		}
	}

	subID := strings.TrimSpace(r.PathValue("id"))
	if subID == "" {
		subID = strings.TrimSpace(r.URL.Query().Get("id"))
	}
	sinceStr := strings.TrimSpace(r.URL.Query().Get("eventsSinceNumber"))
	untilStr := strings.TrimSpace(r.URL.Query().Get("eventsUntilNumber"))
	contentMode := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("content")))

	if r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		if body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024)); err == nil && len(bytes.TrimSpace(body)) > 0 {
			if raw, err := s.decodeOperationBodyMap(r, body, "Parameters"); err == nil {
				if paramsArr, ok := raw["parameter"].([]any); ok {
					for _, p := range paramsArr {
						pm, _ := p.(map[string]any)
						name, _ := pm["name"].(string)
						switch name {
						case "id", "subscription":
							if subID == "" {
								if sVal, ok := pm["valueString"].(string); ok && strings.TrimSpace(sVal) != "" {
									subID = cleanID(sVal)
								} else if cVal, ok := pm["valueId"].(string); ok && strings.TrimSpace(cVal) != "" {
									subID = cleanID(cVal)
								} else if refMap, ok := pm["valueReference"].(map[string]any); ok {
									if refStr, ok := refMap["reference"].(string); ok && strings.TrimSpace(refStr) != "" {
										subID = cleanID(refStr)
									}
								}
							}
						case "eventsSinceNumber":
							if sinceStr == "" {
								if sVal, ok := pm["valueString"].(string); ok {
									sinceStr = strings.TrimSpace(sVal)
								} else if fVal, ok := pm["valueInteger"].(float64); ok {
									sinceStr = strconv.FormatInt(int64(fVal), 10)
								} else if fVal, ok := pm["valueInteger64"].(string); ok {
									sinceStr = strings.TrimSpace(fVal)
								}
							}
						case "eventsUntilNumber":
							if untilStr == "" {
								if sVal, ok := pm["valueString"].(string); ok {
									untilStr = strings.TrimSpace(sVal)
								} else if fVal, ok := pm["valueInteger"].(float64); ok {
									untilStr = strconv.FormatInt(int64(fVal), 10)
								} else if fVal, ok := pm["valueInteger64"].(string); ok {
									untilStr = strings.TrimSpace(fVal)
								}
							}
						case "content":
							if contentMode == "" {
								if cVal, ok := pm["valueCode"].(string); ok {
									contentMode = strings.ToLower(strings.TrimSpace(cVal))
								} else if sVal, ok := pm["valueString"].(string); ok {
									contentMode = strings.ToLower(strings.TrimSpace(sVal))
								}
							}
						}
					}
				}
			}
		}
	}

	if subID == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"Subscription/$events requires a Subscription {id} path parameter or subscription parameter")
		return
	}
	if contentMode != "" && contentMode != "empty" && contentMode != "id-only" && contentMode != "full-resource" {
		writeOperationOutcome(w, http.StatusBadRequest, "value",
			fmt.Sprintf("unsupported Subscription/$events content mode %q (expected empty, id-only, or full-resource)", contentMode))
		return
	}

	var sinceNum, untilNum int64
	hasSince := false
	hasUntil := false
	if sinceStr != "" {
		v, err := strconv.ParseInt(sinceStr, 10, 64)
		if err != nil || v < 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "value", "invalid eventsSinceNumber parameter")
			return
		}
		sinceNum = v
		hasSince = true
	}
	if untilStr != "" {
		v, err := strconv.ParseInt(untilStr, 10, 64)
		if err != nil || v < 0 {
			writeOperationOutcome(w, http.StatusBadRequest, "value", "invalid eventsUntilNumber parameter")
			return
		}
		untilNum = v
		hasUntil = true
	}

	if s.store == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	rec, err := s.store.ReadResourceWithMeta(r.Context(), tenant, "Subscription", subID)
	if errors.Is(err, store.ErrNotFound) {
		writeOperationOutcome(w, http.StatusNotFound, "not-found", fmt.Sprintf("Subscription/%s not found", subID))
		return
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		writeOperationOutcome(w, http.StatusGone, "deleted", fmt.Sprintf("Subscription/%s has been deleted", subID))
		return
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to read Subscription")
		return
	}

	subMap, err := s.protoToFHIRMapWithMeta("Subscription", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "failed to decode Subscription")
		return
	}

	now := time.Now().UTC()
	status, _ := subMap["status"].(string)
	if subscriptionIsExpired(subMap, now) {
		status = "off"
	}
	subContentMode, _ := extractSubscriptionChannelContentMode(subMap)
	if contentMode == "" {
		if subContentMode != "" {
			contentMode = subContentMode
		} else {
			contentMode = "full-resource"
		}
	} else if subContentMode != "" {
		// Prevent caller query param from upgrading an empty/id-only Subscription to full-resource PHI.
		contentRank := func(m string) int {
			switch m {
			case "empty":
				return 0
			case "id-only":
				return 1
			default:
				return 2
			}
		}
		if contentRank(contentMode) > contentRank(subContentMode) {
			contentMode = subContentMode
		}
	}

	secCtx, hasSecCtx := auth.FromContext(r.Context())
	stats := s.getSubscriptionDeliveryStats(tenant, subID)
	matched := make([]subscriptionEventRecord, 0, len(stats.events))
	for _, ev := range stats.events {
		if hasSince && ev.EventNumber < sinceNum {
			continue
		}
		if hasUntil && ev.EventNumber > untilNum {
			continue
		}
		if hasSecCtx && secCtx != nil {
			if ev.ResType != "" {
				if s.isResourceTypeDenied(ev.ResType) {
					continue
				}
				if !auth.Allows(secCtx, ev.ResType, auth.ActionRead) && !auth.Allows(secCtx, ev.ResType, auth.ActionSearch) {
					continue
				}
				if auth.IsPatientRestricted(secCtx) {
					allowedPat := cleanID(secCtx.GetPatientId())
					if strings.EqualFold(ev.ResType, "Patient") {
						if cleanID(ev.ResID) != allowedPat {
							continue
						}
					} else if !store.IsPatientCompartmentResourceType(ev.ResType) {
						continue
					} else if exists, allowed, cErr := s.checkExistingResourceCompartment(r.Context(), tenant, ev.ResType, ev.ResID, allowedPat); cErr != nil || !exists || !allowed {
						continue
					}
				}
				if _, constrained := auth.ScopeQueryConstraints(secCtx, ev.ResType, auth.ActionRead); constrained {
					if rec, rErr := s.store.ReadResourceWithMeta(r.Context(), tenant, ev.ResType, ev.ResID); rErr != nil || !s.resourceAllowedByGranularScope(secCtx, tenant, ev.ResType, ev.ResID, rec.ResourceProto) {
						continue
					}
				}
			}
		}
		matched = append(matched, ev)
	}

	bundle := s.buildSubscriptionNotificationBundle(tenant, subID, status, "event-notification", contentMode, matched)
	s.writeOperationResponse(w, r, http.StatusOK, "Bundle", bundle)
}
