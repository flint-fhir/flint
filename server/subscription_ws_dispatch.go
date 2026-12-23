package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/audit"
	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
	"github.com/google/uuid"
)

type persistedWSBindToken struct {
	Token           string            `json:"token"`
	Tenant          string            `json:"tenant"`
	SubscriptionIDs []string          `json:"subscriptionIds"`
	ExpiresAt       time.Time         `json:"expiresAt"`
	HasSecCtx       bool              `json:"hasSecCtx"`
	Subject         string            `json:"subject,omitempty"`
	TenantID        string            `json:"tenantId,omitempty"`
	PatientID       string            `json:"patientId,omitempty"`
	EncounterID     string            `json:"encounterId,omitempty"`
	RawScopes       []string          `json:"rawScopes,omitempty"`
	Claims          map[string]string `json:"claims,omitempty"`
}

func (s *Server) mintClusterWSBindToken(ctx context.Context, tenant string, subIDs []string, secCtx *auth.SecurityContext, now time.Time) wsBindToken {
	if s.subWSHub == nil {
		s.subWSHub = newSubscriptionWSHub()
	}
	tok := s.subWSHub.mintBindToken(tenant, subIDs, secCtx, now)
	if s.store != nil {
		s.subWSHub.mu.Lock()
		delete(s.subWSHub.tokens, tok.token)
		s.subWSHub.mu.Unlock()

		pTok := persistedWSBindToken{
			Token:           tok.token,
			Tenant:          tok.tenant,
			SubscriptionIDs: tok.subscriptionIDs,
			ExpiresAt:       tok.expiresAt.UTC(),
		}
		if secCtx != nil {
			pTok.HasSecCtx = true
			pTok.Subject = secCtx.GetSubject()
			pTok.TenantID = secCtx.GetTenantId()
			pTok.PatientID = secCtx.GetPatientId()
			pTok.EncounterID = secCtx.GetEncounterId()
			pTok.Claims = secCtx.GetClaims()
			for _, sc := range secCtx.GetScopes() {
				if sc.GetRaw() != "" {
					pTok.RawScopes = append(pTok.RawScopes, sc.GetRaw())
				}
			}
		}
		if rawJSON, err := json.Marshal(pTok); err == nil {
			exp := tok.expiresAt.UTC()
			_, _ = s.store.PutClusterState(ctx, store.ClusterStateRecord{
				Namespace: "ws_bind_token",
				Key:       tok.token,
				TenantID:  tenant,
				Value:     rawJSON,
				ExpiresAt: &exp,
			})
		}
	}
	return tok
}

func (s *Server) consumeClusterWSBindToken(ctx context.Context, tenant, token string, now time.Time) (wsBindToken, error) {
	if s.store != nil {
		rec, found, err := s.store.ConsumeClusterState(ctx, "ws_bind_token", token)
		if err != nil || !found || rec == nil {
			return wsBindToken{}, fmt.Errorf("invalid or unknown WebSocket binding token")
		}
		var pTok persistedWSBindToken
		if json.Unmarshal(rec.Value, &pTok) != nil {
			return wsBindToken{}, fmt.Errorf("corrupted WebSocket binding token")
		}
		if !pTok.ExpiresAt.After(now) {
			return wsBindToken{}, fmt.Errorf("WebSocket binding token has expired")
		}
		if pTok.Tenant != tenant {
			return wsBindToken{}, fmt.Errorf("WebSocket binding token tenant %q cannot bind to tenant %q", pTok.Tenant, tenant)
		}
		var secCtx *auth.SecurityContext
		if pTok.HasSecCtx {
			secCtx = &auth.SecurityContext{
				Subject:     pTok.Subject,
				TenantId:    pTok.TenantID,
				PatientId:   pTok.PatientID,
				EncounterId: pTok.EncounterID,
				Scopes:      auth.ParseScopes(strings.Join(pTok.RawScopes, " ")),
				Claims:      pTok.Claims,
			}
		}
		return wsBindToken{
			token:           pTok.Token,
			tenant:          pTok.Tenant,
			subscriptionIDs: pTok.SubscriptionIDs,
			secCtx:          secCtx,
			expiresAt:       pTok.ExpiresAt,
		}, nil
	}
	return s.subWSHub.consumeBindToken(tenant, token, now)
}

func (s *Server) bindWSWithToken(r *http.Request, ws *wsSubscriberConn, rawTok string) error {
	now := time.Now().UTC()
	tok, err := s.consumeClusterWSBindToken(context.WithoutCancel(r.Context()), ws.tenant, rawTok, now)
	if err != nil {
		return err
	}
	s.subWSHub.mu.RLock()
	defaultHB := s.subWSHub.defaultHeartbeat
	s.subWSHub.mu.RUnlock()

	for _, subID := range tok.subscriptionIDs {
		subMap, _, _, errMsg := s.loadAndValidateWebSocketSubscription(context.WithoutCancel(r.Context()), ws.tenant, subID, now)
		if errMsg != "" {
			return errors.New(errMsg)
		}
		contentMode, _ := extractSubscriptionChannelContentMode(subMap)
		hb := extractSubscriptionHeartbeatPeriod(subMap, defaultHB)
		binding := &wsSubscriptionBinding{
			subID:           subID,
			contentMode:     contentMode,
			legacyPing:      false,
			heartbeatPeriod: hb,
			lastHeartbeat:   now,
			secCtx:          tok.secCtx,
		}
		s.subWSHub.bindConnSubscription(ws, binding)
		s.recordWSBindAuditEvent(r, ws.tenant, subID, tok.secCtx)

		handshakeBundle := s.buildSubscriptionNotificationBundle(ws.tenant, subID, "active", "handshake", "empty", nil)
		if err := ws.writeJSON(handshakeBundle); err != nil {
			return err
		}
	}
	return nil
}

func (s *Server) bindWSLegacyOrHandshake(r *http.Request, ws *wsSubscriberConn, subID string, secCtx *auth.SecurityContext, sendBoundText bool) error {
	if subID == "" {
		return fmt.Errorf("missing Subscription ID in bind command")
	}
	now := time.Now().UTC()
	subMap, _, _, errMsg := s.loadAndValidateWebSocketSubscription(context.WithoutCancel(r.Context()), ws.tenant, subID, now)
	if errMsg != "" {
		return errors.New(errMsg)
	}
	contentMode, explicitPayload := extractSubscriptionChannelContentMode(subMap)
	s.subWSHub.mu.RLock()
	defaultHB := s.subWSHub.defaultHeartbeat
	s.subWSHub.mu.RUnlock()
	hb := extractSubscriptionHeartbeatPeriod(subMap, defaultHB)

	binding := &wsSubscriptionBinding{
		subID:           subID,
		contentMode:     contentMode,
		legacyPing:      sendBoundText && !explicitPayload,
		heartbeatPeriod: hb,
		lastHeartbeat:   now,
		secCtx:          secCtx,
	}
	s.subWSHub.bindConnSubscription(ws, binding)
	s.recordWSBindAuditEvent(r, ws.tenant, subID, secCtx)

	if sendBoundText {
		return ws.writeText("bound " + subID)
	}
	handshakeBundle := s.buildSubscriptionNotificationBundle(ws.tenant, subID, "active", "handshake", "empty", nil)
	return ws.writeJSON(handshakeBundle)
}

func (s *Server) recordWSBindAuditEvent(r *http.Request, tenant, subID string, secCtx *auth.SecurityContext) {
	if s.auditRecorder == nil {
		return
	}
	subject := "anonymous"
	patientID := ""
	if secCtx != nil {
		if secCtx.GetSubject() != "" {
			subject = secCtx.GetSubject()
		}
		patientID = cleanID(secCtx.GetPatientId())
	}
	rec := store.AuditRecord{
		TenantID:     tenant,
		AuditID:      uuid.NewString(),
		Recorded:     time.Now().UTC(),
		Action:       audit.ActionExecute,
		SubtypeCode:  "subscriptions-ws-bind",
		Outcome:      audit.OutcomeSuccess,
		OutcomeDesc:  "101 Switching Protocols",
		HTTPMethod:   http.MethodGet,
		HTTPStatus:   http.StatusSwitchingProtocols,
		RequestURI:   r.URL.RequestURI(),
		AgentSubject: subject,
		AgentPatient: patientID,
		ClientIP:     extractClientIP(r),
		EntityType:   "Subscription",
		EntityID:     subID,
	}
	_ = s.auditRecorder.Record(context.WithoutCancel(r.Context()), rec)
}

func (s *Server) runWSHeartbeatLoop(ws *wsSubscriberConn) {
	s.subWSHub.mu.RLock()
	baseInterval := s.subWSHub.defaultHeartbeat
	s.subWSHub.mu.RUnlock()

	tickDur := 250 * time.Millisecond
	if baseInterval > 0 && baseInterval/2 < tickDur {
		tickDur = max(baseInterval/2, 15*time.Millisecond)
	}
	ticker := time.NewTicker(tickDur)
	defer ticker.Stop()

	for {
		select {
		case <-ws.done:
			return
		case now := <-ticker.C:
			var due []*wsSubscriptionBinding
			ws.mu.Lock()
			for _, b := range ws.bindings {
				if b.legacyPing || b.heartbeatPeriod <= 0 {
					continue
				}
				if now.Sub(b.lastHeartbeat) >= b.heartbeatPeriod {
					b.lastHeartbeat = now
					cp := *b
					due = append(due, &cp)
				}
			}
			ws.mu.Unlock()

			for _, b := range due {
				hbBundle := s.buildSubscriptionNotificationBundle(ws.tenant, b.subID, "active", "heartbeat", "empty", nil)
				if err := ws.writeJSON(hbBundle); err != nil {
					s.subWSHub.unregisterConn(ws)
					return
				}
			}
		}
	}
}

func (s *Server) wsSubscriberAllowedForEvent(secCtx *auth.SecurityContext, tenant, resType, resID string, resourceProto []byte, idx *store.SearchIndexes) bool {
	if secCtx == nil {
		return true
	}
	if !auth.Allows(secCtx, resType, auth.ActionRead) && !auth.Allows(secCtx, resType, auth.ActionSearch) {
		return false
	}
	if constraints, constrained := auth.ScopeQueryConstraints(secCtx, resType, auth.ActionRead); constrained && len(resourceProto) > 0 {
		if !s.resourceSatisfiesScopeConstraints(tenant, resType, resID, resourceProto, constraints) {
			return false
		}
	}
	if auth.IsPatientRestricted(secCtx) {
		allowedPat := cleanID(secCtx.GetPatientId())
		if allowedPat == "" {
			return false
		}
		if strings.EqualFold(resType, "Patient") {
			return cleanID(resID) == allowedPat
		}
		if !store.IsPatientCompartmentResourceType(resType) {
			return false
		}
		return store.IndexesBelongToPatientCompartment(resType, resID, idx, allowedPat)
	}
	return true
}

func (s *Server) dispatchWebSocketSubscription(
	tenant, subID, status string,
	ev subscriptionEventRecord,
	resourceProto []byte,
	idx *store.SearchIndexes,
) {
	if s.subWSHub == nil {
		return
	}
	conns := s.subWSHub.subscribersFor(tenant, subID)
	if len(conns) == 0 {
		return
	}
	eventsSlice := []subscriptionEventRecord{ev}
	for _, ws := range conns {
		b := ws.getBinding(subID)
		if b == nil {
			continue
		}
		if !s.wsSubscriberAllowedForEvent(b.secCtx, tenant, ev.ResType, ev.ResID, resourceProto, idx) {
			continue
		}
		var sendErr error
		if b.legacyPing {
			sendErr = ws.writeText("ping " + subID)
		} else {
			bundle := s.buildSubscriptionNotificationBundle(tenant, subID, status, "event-notification", b.contentMode, eventsSlice)
			sendErr = ws.writeJSON(bundle)
		}
		if sendErr != nil {
			s.recordSubscriptionDelivery(tenant, subID, false, sendErr.Error())
			if s.metrics != nil {
				s.metrics.subscriptionDeliveryErrorsTotal.Add(1)
			}
			s.subWSHub.unregisterConn(ws)
			continue
		}
		s.recordSubscriptionDelivery(tenant, subID, true, "")
		if s.metrics != nil {
			s.metrics.subscriptionsDeliveredTotal.Add(1)
		}
	}
}

func (s *Server) syncSubscriptionWebSocketLifecycle(tenant, subID string, resourceProto []byte) {
	if s.subWSHub == nil || subID == "" {
		return
	}
	if len(resourceProto) == 0 {
		s.subWSHub.unbindAllForSubscription(tenant, subID)
		return
	}
	subMap, err := s.protoToFHIRMap("Subscription", resourceProto)
	if err != nil {
		return
	}
	status, _ := subMap["status"].(string)
	if subscriptionIsExpired(subMap, time.Now().UTC()) || !strings.EqualFold(status, "active") {
		s.subWSHub.unbindAllForSubscription(tenant, subID)
	}
}

func (s *Server) buildSubscriptionNotificationBundle(
	tenant, subID, status, notificationType, contentMode string,
	matched []subscriptionEventRecord,
) map[string]any {
	stats := s.getSubscriptionDeliveryStats(tenant, subID)
	totalEvents := stats.eventsDelivered
	if n := len(stats.events); n > 0 && stats.events[n-1].EventNumber > totalEvents {
		totalEvents = stats.events[n-1].EventNumber
	}

	statusParams := []map[string]any{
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
			"valueCode": notificationType,
		},
		{
			"name":        "events-since-subscription-start",
			"valueString": strconv.FormatInt(totalEvents, 10),
		},
		{
			"name":         "events-in-notification",
			"valueInteger": len(matched),
		},
	}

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
					"reference": ev.ResType + "/" + ev.ResID,
				},
			})
		}
		statusParams = append(statusParams, map[string]any{
			"name": "notification-event",
			"part": parts,
		})
	}

	statusRes := map[string]any{
		"resourceType": "Parameters",
		"id":           subID + "-" + notificationType + "-status",
		"parameter":    statusParams,
	}
	if notificationType == "event-notification" {
		statusRes["id"] = subID + "-events-status"
	}

	entries := []map[string]any{
		{
			"fullUrl":  fmt.Sprintf("Subscription/%s/$status", subID),
			"resource": statusRes,
			"request": map[string]any{
				"method": "GET",
				"url":    fmt.Sprintf("Subscription/%s/$status", subID),
			},
			"response": map[string]any{
				"status": "200 OK",
			},
		},
	}

	if contentMode != "empty" {
		for _, ev := range matched {
			method := "PUT"
			respStatus := "200 OK"
			if ev.Action == "delete" {
				method = "DELETE"
				respStatus = "204 No Content"
			}
			entry := map[string]any{
				"fullUrl": ev.ResType + "/" + ev.ResID,
				"request": map[string]any{
					"method": method,
					"url":    ev.ResType + "/" + ev.ResID,
				},
				"response": map[string]any{
					"status": respStatus,
				},
			}
			if ev.Action != "delete" {
				if contentMode == "full-resource" && ev.Resource != nil {
					entry["resource"] = ev.Resource
				} else if contentMode == "id-only" {
					entry["resource"] = map[string]any{
						"resourceType": ev.ResType,
						"id":           ev.ResID,
						"meta": map[string]any{
							"versionId":   strconv.Itoa(ev.ResVersion),
							"lastUpdated": ev.Timestamp.UTC().Format(time.RFC3339),
						},
					}
				}
			} else if contentMode == "id-only" {
				entry["resource"] = map[string]any{
					"resourceType": ev.ResType,
					"id":           ev.ResID,
					"meta": map[string]any{
						"versionId":   strconv.Itoa(ev.ResVersion),
						"lastUpdated": ev.Timestamp.UTC().Format(time.RFC3339),
					},
				}
			}
			entries = append(entries, entry)
		}
	}

	return map[string]any{
		"resourceType": "Bundle",
		"type":         "history",
		"timestamp":    time.Now().UTC().Format(time.RFC3339),
		"total":        len(matched),
		"entry":        entries,
	}
}
