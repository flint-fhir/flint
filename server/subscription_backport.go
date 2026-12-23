package server

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/dynamicpb"

	"github.com/flint-fhir/flint/pkg/fhirutil"
	"github.com/flint-fhir/flint/store"
)

func (s *Server) cancelBackportHeartbeat(tenant, subID string) {
	key := tenant + "/" + subID
	s.subBaseURLMu.Lock()
	if s.subHbCancel != nil {
		if fn, ok := s.subHbCancel[key]; ok {
			fn()
			delete(s.subHbCancel, key)
		}
	}
	s.subBaseURLMu.Unlock()
}

func (s *Server) syncBackportSubscriptionLifecycle(ctx context.Context, tenant, subID string, resourceProto []byte, resVersion int, lastUpdated time.Time) {
	if s.store == nil || len(resourceProto) == 0 {
		s.cancelBackportHeartbeat(tenant, subID)
		return
	}
	subMap, err := s.protoToFHIRMapWithMeta("Subscription", resourceProto, resVersion, lastUpdated)
	if err != nil || !isBackportSubscription(subMap) {
		return
	}
	status := strings.ToLower(strings.TrimSpace(stringField(subMap, "status")))
	ch, _ := subMap["channel"].(map[string]any)
	chType := strings.ToLower(strings.TrimSpace(stringField(ch, "type")))
	endpoint := strings.TrimSpace(stringField(ch, "endpoint"))
	if chType != "rest-hook" || endpoint == "" || subscriptionIsExpired(subMap, time.Now().UTC()) || (status != "requested" && status != "active") {
		s.cancelBackportHeartbeat(tenant, subID)
		return
	}
	if status != "requested" {
		return
	}

	s.cancelBackportHeartbeat(tenant, subID)
	payloadType := strings.TrimSpace(stringField(ch, "payload"))
	if payloadType == "" {
		payloadType = "application/fhir+json"
	}
	var headers []string
	if rawHeaders, ok := ch["header"].([]any); ok {
		for _, h := range rawHeaders {
			if hs, ok := h.(string); ok && strings.TrimSpace(hs) != "" {
				headers = append(headers, hs)
			}
		}
	}
	criteria := strings.TrimSpace(stringField(subMap, "criteria"))
	contentMode, explicitContent := extractSubscriptionChannelContentMode(subMap)
	if !explicitContent {
		contentMode = "full-resource"
	}
	hbPeriod := extractSubscriptionHeartbeatPeriod(subMap, 0)
	fhirBase := s.resolveTenantFHIRBaseURL(tenant)

	hbCtx, hbCancel := s.deriveBackgroundContext(ctx)
	key := tenant + "/" + subID
	s.subBaseURLMu.Lock()
	if s.subHbCancel == nil {
		s.subHbCancel = make(map[string]context.CancelFunc)
	}
	s.subHbCancel[key] = hbCancel
	s.subBaseURLMu.Unlock()

	started := s.startBackgroundWorker(func() {
		// Brief delay allows synchronous REST callers (e.g. HL7 Inferno NotificationDeliveryTest)
		// to receive the 201 Created ("requested") response and arm their webhook listener.
		timer := time.NewTimer(250 * time.Millisecond)
		select {
		case <-hbCtx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}

		hsBundle := s.buildBackportNotificationBundle(fhirBase, tenant, subID, criteria, "requested", "handshake", contentMode, nil)
		hsBytes, _ := json.Marshal(hsBundle)
		ok := s.deliverRestHookWithStatus(hbCtx, tenant, subID, endpoint, payloadType, headers, hsBytes, false)
		if !ok {
			_ = s.updateStoredSubscriptionStatus(hbCtx, tenant, subID, "error", "rest-hook handshake failed")
			return
		}
		_ = s.updateStoredSubscriptionStatus(hbCtx, tenant, subID, "active", "")

		if hbPeriod <= 0 {
			return
		}
		ticker := time.NewTicker(hbPeriod)
		defer ticker.Stop()
		for {
			select {
			case <-hbCtx.Done():
				return
			case <-ticker.C:
				rec, rErr := s.store.ReadResourceWithMeta(hbCtx, tenant, "Subscription", subID)
				if rErr != nil {
					return
				}
				curMap, mErr := s.protoToFHIRMapWithMeta("Subscription", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
				if mErr != nil || subscriptionIsExpired(curMap, time.Now().UTC()) || !strings.EqualFold(stringField(curMap, "status"), "active") {
					return
				}
				hbBundle := s.buildBackportNotificationBundle(fhirBase, tenant, subID, criteria, "active", "heartbeat", contentMode, nil)
				hbBytes, _ := json.Marshal(hbBundle)
				s.deliverRestHookWithStatus(hbCtx, tenant, subID, endpoint, payloadType, headers, hbBytes, false)
			}
		}
	})
	if !started {
		s.cancelBackportHeartbeat(tenant, subID)
	}
}

func (s *Server) updateStoredSubscriptionStatus(ctx context.Context, tenant, subID, newStatus, errMsg string) error {
	if s.store == nil {
		return nil
	}
	md, ok := s.protoRegistry["Subscription"]
	if !ok {
		return nil
	}
	rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "Subscription", subID)
	if err != nil {
		return err
	}
	subMap, err := s.protoToFHIRMap("Subscription", rec.ResourceProto)
	if err != nil {
		return err
	}
	subMap["id"] = subID
	subMap["status"] = newStatus
	if errMsg != "" {
		subMap["error"] = errMsg
	} else {
		delete(subMap, "error")
	}
	rawJSON, err := json.Marshal(subMap)
	if err != nil {
		return err
	}
	normJSON, err := fhirutil.NormalizeFHIRJSONToProtoJSON(md, rawJSON)
	if err != nil {
		return err
	}
	msg := dynamicpb.NewMessage(md)
	if err := (protojson.UnmarshalOptions{DiscardUnknown: true}).Unmarshal(normJSON, msg); err != nil {
		return err
	}
	setProtoResourceID(msg, subID)
	protoBytes, err := proto.Marshal(msg)
	if err != nil {
		return err
	}
	var idx *store.SearchIndexes
	if extractor, hasExt := s.extractors["Subscription"]; hasExt {
		idx, _ = extractor(tenant, subID, protoBytes)
	}
	_, err = s.store.WriteResourceWithMeta(ctx, store.ResourceInput{
		TenantID:      tenant,
		ResType:       "Subscription",
		ResID:         subID,
		ResourceProto: protoBytes,
		SearchIndexes: idx,
	})
	return err
}

func (s *Server) buildBackportNotificationBundle(
	fhirBase, tenant, subID, topicCanonical, status, notificationType, contentMode string,
	matched []subscriptionEventRecord,
) map[string]any {
	fhirBase = strings.TrimRight(strings.TrimSpace(fhirBase), "/")
	if fhirBase == "" {
		fhirBase = s.resolveTenantFHIRBaseURL(tenant)
	}
	stats := s.getSubscriptionDeliveryStats(tenant, subID)
	totalEvents := stats.eventsDelivered
	if n := len(stats.events); n > 0 && stats.events[n-1].EventNumber > totalEvents {
		totalEvents = stats.events[n-1].EventNumber
	}
	if notificationType == "handshake" {
		totalEvents = 0
	}

	statusParams := []map[string]any{
		{
			"name": "subscription",
			"valueReference": map[string]any{
				"reference": fhirBase + "/Subscription/" + subID,
			},
		},
	}
	if topicCanonical != "" && (strings.HasPrefix(topicCanonical, "http://") || strings.HasPrefix(topicCanonical, "https://")) && contentMode != "empty" {
		statusParams = append(statusParams, map[string]any{
			"name":           "topic",
			"valueCanonical": topicCanonical,
		})
	}
	statusParams = append(statusParams,
		map[string]any{
			"name":      "status",
			"valueCode": status,
		},
		map[string]any{
			"name":      "type",
			"valueCode": notificationType,
		},
		map[string]any{
			"name":        "events-since-subscription-start",
			"valueString": strconv.FormatInt(totalEvents, 10),
		},
	)

	if notificationType == "event-notification" {
		for _, ev := range matched {
			parts := []map[string]any{
				{
					"name":        "event-number",
					"valueString": strconv.FormatInt(ev.EventNumber, 10),
				},
				{
					"name":         "timestamp",
					"valueInstant": ev.Timestamp.UTC().Format(time.RFC3339),
				},
			}
			if contentMode != "empty" {
				parts = append(parts, map[string]any{
					"name": "focus",
					"valueReference": map[string]any{
						"reference": fhirBase + "/" + ev.ResType + "/" + ev.ResID,
					},
				})
			}
			statusParams = append(statusParams, map[string]any{
				"name": "notification-event",
				"part": parts,
			})
		}
	}

	statusID := uuid.NewString()
	statusRes := map[string]any{
		"resourceType": "Parameters",
		"id":           statusID,
		"meta": map[string]any{
			"profile": []string{backportSubscriptionStatusProfileURL},
		},
		"parameter": statusParams,
	}

	entries := []map[string]any{
		{
			"fullUrl":  "urn:uuid:" + statusID,
			"resource": statusRes,
			"request": map[string]any{
				"method": "GET",
				"url":    fhirBase + "/Subscription/" + subID + "/$status",
			},
			"response": map[string]any{
				"status": "200",
			},
		},
	}

	if notificationType == "event-notification" && contentMode != "empty" {
		for _, ev := range matched {
			reqMethod := "PUT"
			reqURL := ev.ResType + "/" + ev.ResID
			respStatus := "200"
			switch ev.Action {
			case "create":
				reqMethod = "POST"
				reqURL = ev.ResType
				respStatus = "201"
			case "delete":
				reqMethod = "DELETE"
				respStatus = "204"
			}
			entry := map[string]any{
				"fullUrl": fhirBase + "/" + ev.ResType + "/" + ev.ResID,
				"request": map[string]any{
					"method": reqMethod,
					"url":    reqURL,
				},
				"response": map[string]any{
					"status": respStatus,
				},
			}
			if contentMode == "full-resource" && ev.Action != "delete" && ev.Resource != nil {
				entry["resource"] = ev.Resource
			}
			entries = append(entries, entry)
		}
	}

	return map[string]any{
		"resourceType": "Bundle",
		"id":           uuid.NewString(),
		"meta": map[string]any{
			"profile": []string{backportNotificationBundleProfileURL},
		},
		"type":      "history",
		"timestamp": time.Now().UTC().Format(time.RFC3339),
		"entry":     entries,
	}
}
