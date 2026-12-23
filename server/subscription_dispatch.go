package server

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/flint-fhir/flint/store"
)

func (s *Server) dispatchPASBundleNotification(ctx context.Context, tenant, bundleID, claimRespID string, pasRespBundle map[string]any, orgIdentifiers []string) {
	if s.store == nil || pasRespBundle == nil {
		return
	}
	sr, err := s.store.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "Subscription",
		Tokens:   map[string]string{"status": "active"},
		Count:    100,
	})
	if err != nil || sr == nil || len(sr.Matches) == 0 {
		return
	}
	now := time.Now().UTC()
	for _, subRes := range sr.Matches {
		subMap, mErr := s.protoToFHIRMapWithMeta("Subscription", subRes.ResourceProto, subRes.ResVersion, subRes.LastUpdated)
		if mErr != nil || subMap == nil {
			continue
		}
		if subscriptionIsExpired(subMap, now) {
			continue
		}
		criteria := strings.TrimSpace(stringField(subMap, "criteria"))
		if criteria != pasSubscriptionTopicURL {
			continue
		}
		filterMatched := true
		for _, rawF := range extractBackportFilterCriteria(subMap) {
			trimmedF := strings.TrimSpace(rawF)
			for _, pfx := range []string{"org-identifier=", "identifier="} {
				if wantOrg, ok := strings.CutPrefix(trimmedF, pfx); ok && wantOrg != "" && len(orgIdentifiers) > 0 {
					foundOrg := false
					for _, got := range orgIdentifiers {
						if strings.EqualFold(strings.TrimSpace(got), wantOrg) {
							foundOrg = true
							break
						}
					}
					if !foundOrg {
						filterMatched = false
					}
				}
			}
		}
		if !filterMatched {
			continue
		}

		channel, _ := subMap["channel"].(map[string]any)
		if channel == nil {
			continue
		}
		chType := strings.TrimSpace(stringField(channel, "type"))
		endpoint := strings.TrimSpace(stringField(channel, "endpoint"))
		if !strings.EqualFold(chType, "rest-hook") || endpoint == "" {
			continue
		}
		if vErr := ValidateSubscriptionEndpoint(endpoint, s.disallowPrivateWebhooks.Load()); vErr != nil {
			s.recordSubscriptionDelivery(tenant, subRes.ResID, false, vErr.Error())
			continue
		}
		payloadType := strings.TrimSpace(stringField(channel, "payload"))
		if payloadType == "" {
			payloadType = "application/fhir+json"
		}
		var headers []string
		if rawHeaders, ok := channel["header"].([]any); ok {
			for _, h := range rawHeaders {
				if hs, ok := h.(string); ok && strings.TrimSpace(hs) != "" {
					headers = append(headers, hs)
				}
			}
		}
		contentMode, explicitContent := extractSubscriptionChannelContentMode(subMap)
		if !explicitContent {
			contentMode = "full-resource"
		}
		focusType := "Bundle"
		focusID := bundleID
		if contentMode == "id-only" && claimRespID != "" {
			focusType = "ClaimResponse"
			focusID = claimRespID
		}
		ev := s.recordSubscriptionMapEvent(tenant, subRes.ResID, focusType, focusID, "create", pasRespBundle)
		fhirBase := s.resolveTenantFHIRBaseURL(tenant)
		notifBundle := s.buildBackportNotificationBundle(fhirBase, tenant, subRes.ResID, pasSubscriptionTopicURL, "active", "event-notification", contentMode, []subscriptionEventRecord{ev})
		bodyBytes, _ := json.Marshal(notifBundle)
		for attempt := range 12 {
			if ctx.Err() != nil {
				break
			}
			if attempt > 0 {
				retryTimer := time.NewTimer(350 * time.Millisecond)
				select {
				case <-ctx.Done():
					retryTimer.Stop()
					return
				case <-retryTimer.C:
				}
			}
			if s.deliverRestHookWithStatus(ctx, tenant, subRes.ResID, endpoint, payloadType, headers, bodyBytes, true) {
				break
			}
		}
	}
}

// dispatchSubscriptions evaluates active FHIR R4 Subscriptions in tenant against
// a newly created or updated resource and dispatches rest-hook and WebSocket notifications.
func (s *Server) dispatchSubscriptions(ctx context.Context, tenant, resType, resID string, resourceProto []byte, resVersion int, lastUpdated time.Time, idx *store.SearchIndexes) {
	action := "update"
	if resVersion <= 1 {
		action = "create"
	}
	s.dispatchSubscriptionsWithAction(ctx, tenant, resType, resID, resourceProto, resVersion, lastUpdated, idx, action)
}

// dispatchSubscriptionDelete evaluates active FHIR R4 Subscriptions in tenant against
// a soft-deleted resource (matching Subscription.criteria against the resource's prior version)
// and unbinds WebSocket streams when a Subscription itself is deleted.
func (s *Server) dispatchSubscriptionDelete(ctx context.Context, tenant, resType, resID string, resVersion int, lastUpdated time.Time) {
	if strings.EqualFold(resType, "Subscription") {
		s.cancelBackportHeartbeat(tenant, resID)
		s.syncSubscriptionWebSocketLifecycle(tenant, resID, nil)
		return
	}
	if s.store == nil || strings.EqualFold(resType, "AuditEvent") {
		return
	}
	sr, err := s.store.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "Subscription",
		Tokens:   map[string]string{"status": "active"},
		Count:    1,
	})
	if err != nil || sr == nil || len(sr.Matches) == 0 {
		return
	}
	var prevProto []byte
	var idx *store.SearchIndexes
	if history, _, hErr := s.store.ListResourceHistory(ctx, tenant, resType, resID, 5, 0); hErr == nil {
		for _, h := range history {
			if len(h.ResourceProto) > 0 {
				prevProto = h.ResourceProto
				if extractor, ok := s.extractors[resType]; ok {
					idx, _ = extractor(tenant, resID, prevProto)
				}
				break
			}
		}
	}
	if lastUpdated.IsZero() {
		lastUpdated = time.Now().UTC()
	}
	s.dispatchSubscriptionsWithAction(ctx, tenant, resType, resID, prevProto, resVersion, lastUpdated, idx, "delete")
}

func buildCloudEventNotification(
	tenant, subID, resType, resID string,
	resVersion int,
	lastUpdated time.Time,
	action, contentMode string,
	resMap map[string]any,
) map[string]any {
	ts := lastUpdated.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	if action == "" {
		action = "update"
	}
	ce := map[string]any{
		"specversion":     "1.0",
		"id":              uuid.NewString(),
		"source":          fmt.Sprintf("/fhir/r4/%s/Subscription/%s", tenant, subID),
		"type":            "org.hl7.fhir.r4.subscription-notification",
		"subject":         fmt.Sprintf("%s/%s", resType, resID),
		"time":            ts.UTC().Format(time.RFC3339),
		"datacontenttype": "application/fhir+json",
		"fhiraction":      action,
	}
	switch contentMode {
	case "empty":
		// Omit data payload per empty content mode
	case "id-only":
		ce["data"] = map[string]any{
			"resourceType": resType,
			"id":           resID,
			"meta": map[string]any{
				"versionId":   strconv.Itoa(resVersion),
				"lastUpdated": ts.UTC().Format(time.RFC3339),
			},
		}
	default:
		if action == "delete" || resMap == nil {
			ce["data"] = map[string]any{
				"resourceType": resType,
				"id":           resID,
				"meta": map[string]any{
					"versionId":   strconv.Itoa(resVersion),
					"lastUpdated": ts.UTC().Format(time.RFC3339),
				},
			}
		} else {
			ce["data"] = resMap
		}
	}
	return ce
}

func (s *Server) dispatchSubscriptionsWithAction(ctx context.Context, tenant, resType, resID string, resourceProto []byte, resVersion int, lastUpdated time.Time, idx *store.SearchIndexes, action string) {
	if strings.EqualFold(resType, "Subscription") {
		s.syncSubscriptionWebSocketLifecycle(tenant, resID, resourceProto)
		s.syncBackportSubscriptionLifecycle(ctx, tenant, resID, resourceProto, resVersion, lastUpdated)
		return
	}
	if s.store == nil || strings.EqualFold(resType, "AuditEvent") {
		return
	}

	sr, err := s.store.Search(ctx, store.SearchParams{
		TenantID: tenant,
		ResType:  "Subscription",
		Tokens:   map[string]string{"status": "active"},
		Count:    100,
	})
	if err != nil || sr == nil || len(sr.Matches) == 0 {
		return
	}

	if idx == nil && len(resourceProto) > 0 {
		if extractor, ok := s.extractors[resType]; ok {
			idx, _ = extractor(tenant, resID, resourceProto)
		}
	}

	now := time.Now().UTC()
	for _, subRes := range sr.Matches {
		subMap, err := s.protoToFHIRMapWithMeta("Subscription", subRes.ResourceProto, subRes.ResVersion, subRes.LastUpdated)
		if err != nil {
			continue
		}

		if subscriptionIsExpired(subMap, now) {
			continue
		}

		criteria, _ := subMap["criteria"].(string)
		if !subscriptionMatchesSubscriptionMap(subMap, resType, resID, lastUpdated, idx) {
			continue
		}

		ev := s.recordSubscriptionEventWithAction(tenant, subRes.ResID, resType, resID, resVersion, lastUpdated, resourceProto, action)

		channel, _ := subMap["channel"].(map[string]any)
		if channel == nil {
			continue
		}
		chType, _ := channel["type"].(string)
		if strings.EqualFold(strings.TrimSpace(chType), "websocket") {
			status, _ := subMap["status"].(string)
			if status == "" {
				status = "active"
			}
			s.dispatchWebSocketSubscription(tenant, subRes.ResID, status, ev, resourceProto, idx)
			continue
		}

		endpoint, _ := channel["endpoint"].(string)
		if !strings.EqualFold(chType, "rest-hook") || strings.TrimSpace(endpoint) == "" {
			continue
		}
		if err := ValidateSubscriptionEndpoint(endpoint, s.disallowPrivateWebhooks.Load()); err != nil {
			s.recordSubscriptionDelivery(tenant, subRes.ResID, false, err.Error())
			if s.metrics != nil {
				s.metrics.subscriptionDeliveryErrorsTotal.Add(1)
			}
			if s.logger != nil {
				s.logger.Warn("subscription rest-hook blocked by SSRF check", "endpoint", endpoint, "error", err)
			}
			continue
		}

		payloadType, _ := channel["payload"].(string)
		var headers []string
		if rawHeaders, ok := channel["header"].([]any); ok {
			for _, h := range rawHeaders {
				if hs, ok := h.(string); ok && strings.TrimSpace(hs) != "" {
					headers = append(headers, hs)
				}
			}
		}

		var bodyBytes []byte
		lowerPayload := strings.ToLower(strings.TrimSpace(payloadType))
		mediaPayload := lowerPayload
		if semi := strings.IndexByte(mediaPayload, ';'); semi >= 0 {
			mediaPayload = strings.TrimSpace(mediaPayload[:semi])
		}
		contentMode, explicitContent := extractSubscriptionChannelContentMode(subMap)
		if !explicitContent && mediaPayload != "" {
			contentMode = "full-resource"
		}

		switch {
		case mediaPayload == "application/cloudevents+json":
			ce := buildCloudEventNotification(tenant, subRes.ResID, resType, resID, resVersion, lastUpdated, action, contentMode, ev.Resource)
			bodyBytes, _ = json.Marshal(ce)
			payloadType = "application/cloudevents+json; charset=utf-8"
		case mediaPayload == "application/cloudevents-batch+json":
			ce := buildCloudEventNotification(tenant, subRes.ResID, resType, resID, resVersion, lastUpdated, action, contentMode, ev.Resource)
			bodyBytes, _ = json.Marshal([]map[string]any{ce})
			payloadType = "application/cloudevents-batch+json; charset=utf-8"
		case isBackportSubscription(subMap) && (mediaPayload == "" || strings.Contains(mediaPayload, "json")):
			fhirBase := s.resolveTenantFHIRBaseURL(tenant)
			bundle := s.buildBackportNotificationBundle(fhirBase, tenant, subRes.ResID, criteria, "active", "event-notification", contentMode, []subscriptionEventRecord{ev})
			bodyBytes, _ = json.Marshal(bundle)
			if strings.TrimSpace(payloadType) == "" {
				payloadType = "application/fhir+json"
			}
		case mediaPayload == "empty" || (explicitContent && contentMode == "empty"):
			bodyBytes = nil
		case mediaPayload == "id-only" || (explicitContent && contentMode == "id-only") || (action == "delete" && strings.Contains(mediaPayload, "json")):
			bodyBytes, _ = json.Marshal(map[string]any{
				"resourceType": resType,
				"id":           resID,
				"meta": map[string]any{
					"versionId":   strconv.Itoa(resVersion),
					"lastUpdated": ev.Timestamp.UTC().Format(time.RFC3339),
				},
			})
			payloadType = "application/fhir+json; charset=utf-8"
		case strings.Contains(lowerPayload, "proto"):
			bodyBytes = resourceProto
		case strings.Contains(lowerPayload, "json"):
			if len(resourceProto) > 0 {
				if jb, err := s.protoToJSONWithMeta(resType, resourceProto, resVersion, lastUpdated); err == nil {
					bodyBytes = jb
				}
			}
		}

		subID := subRes.ResID
		// Dispatch webhook asynchronously via bounded worker semaphore so write latency is never blocked
		if s.subSem != nil {
			select {
			case s.subSem <- struct{}{}:
				sid, ep, pt, hdrs, body := subID, endpoint, payloadType, headers, bodyBytes
				started := s.startBackgroundWorker(func() {
					defer func() { <-s.subSem }()
					asyncCtx, cancel := s.deriveBackgroundContext(ctx)
					defer cancel()
					s.deliverRestHook(asyncCtx, tenant, sid, ep, pt, hdrs, body)
				})
				if !started {
					<-s.subSem
				}
			default:
				s.recordSubscriptionDelivery(tenant, subID, false, "subscription delivery queue full")
				if s.metrics != nil {
					s.metrics.subscriptionDeliveryErrorsTotal.Add(1)
				}
				if s.logger != nil {
					s.logger.Warn("subscription rest-hook queue full; dropping notification", "endpoint", endpoint)
				}
			}
		} else {
			sid, ep, pt, hdrs, body := subID, endpoint, payloadType, headers, bodyBytes
			s.startBackgroundWorker(func() {
				asyncCtx, cancel := s.deriveBackgroundContext(ctx)
				defer cancel()
				s.deliverRestHook(asyncCtx, tenant, sid, ep, pt, hdrs, body)
			})
		}
	}
}

func subscriptionMatchesSubscriptionMap(subMap map[string]any, resType, resID string, lastUpdated time.Time, idx *store.SearchIndexes) bool {
	criteria, _ := subMap["criteria"].(string)
	trimmed := strings.TrimSpace(criteria)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, "http://") || strings.HasPrefix(trimmed, "https://") {
		topicTarget, ok := supportedBackportTopics[trimmed]
		if !ok || !strings.EqualFold(topicTarget, resType) {
			return false
		}
		filters := extractBackportFilterCriteria(subMap)
		if len(filters) == 0 {
			return true
		}
		for _, f := range filters {
			norm := normalizeBackportFilterString(f)
			if !subscriptionMatchesResourceWithMeta(norm, resType, resID, lastUpdated, idx) {
				return false
			}
		}
		return true
	}
	filters := extractBackportFilterCriteria(subMap)
	if !subscriptionMatchesResourceWithMeta(trimmed, resType, resID, lastUpdated, idx) {
		return false
	}
	for _, f := range filters {
		norm := normalizeBackportFilterString(f)
		if !subscriptionMatchesResourceWithMeta(norm, resType, resID, lastUpdated, idx) {
			return false
		}
	}
	return true
}
