package server

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/flint-fhir/flint/pkg/auth"
	"github.com/flint-fhir/flint/store"
	"github.com/google/uuid"
)

func computeWebSocketAcceptKey(clientKey string) string {
	sum := sha1.Sum([]byte(strings.TrimSpace(clientKey) + wsHandshakeGUID))
	return base64.StdEncoding.EncodeToString(sum[:])
}

func headerContainsToken(hdrVal, wantToken string) bool {
	for part := range strings.SplitSeq(hdrVal, ",") {
		if strings.EqualFold(strings.TrimSpace(part), wantToken) {
			return true
		}
	}
	return false
}

func upgradeWebSocket(w http.ResponseWriter, r *http.Request, tenant string) (*wsSubscriberConn, error) {
	if r.Method != http.MethodGet {
		writeOperationOutcome(w, http.StatusMethodNotAllowed, "not-supported", "WebSocket subscription endpoint requires HTTP GET")
		return nil, fmt.Errorf("invalid method %s", r.Method)
	}
	if !headerContainsToken(strings.Join(r.Header.Values("Connection"), ","), "upgrade") ||
		!strings.EqualFold(strings.TrimSpace(r.Header.Get("Upgrade")), "websocket") {
		writeOperationOutcome(w, http.StatusBadRequest, "invalid", "missing RFC 6455 Upgrade: websocket headers")
		return nil, fmt.Errorf("missing Upgrade: websocket header")
	}
	if strings.TrimSpace(r.Header.Get("Sec-WebSocket-Version")) != "13" {
		w.Header().Set("Sec-WebSocket-Version", "13")
		writeOperationOutcome(w, http.StatusUpgradeRequired, "not-supported", "Sec-WebSocket-Version must be 13")
		return nil, fmt.Errorf("unsupported Sec-WebSocket-Version")
	}
	wsKey := strings.TrimSpace(r.Header.Get("Sec-WebSocket-Key"))
	if wsKey == "" {
		writeOperationOutcome(w, http.StatusBadRequest, "required", "missing Sec-WebSocket-Key header")
		return nil, fmt.Errorf("missing Sec-WebSocket-Key")
	}

	var (
		conn  net.Conn
		bufrw *bufio.ReadWriter
		err   error
	)
	if hj, ok := w.(http.Hijacker); ok {
		conn, bufrw, err = hj.Hijack()
	} else {
		rc := http.NewResponseController(w)
		conn, bufrw, err = rc.Hijack()
	}
	if err != nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "HTTP connection does not support WebSocket hijacking")
		return nil, err
	}

	_ = conn.SetDeadline(time.Time{})
	acceptKey := computeWebSocketAcceptKey(wsKey)

	var subProtocol string
	for _, protoHdr := range r.Header.Values("Sec-WebSocket-Protocol") {
		for cand := range strings.SplitSeq(protoHdr, ",") {
			cand = strings.TrimSpace(cand)
			if strings.EqualFold(cand, "fhir-subscriptions-ws") {
				subProtocol = cand
				break
			}
		}
	}

	var resp strings.Builder
	resp.WriteString("HTTP/1.1 101 Switching Protocols\r\n")
	resp.WriteString("Upgrade: websocket\r\n")
	resp.WriteString("Connection: Upgrade\r\n")
	resp.WriteString("Sec-WebSocket-Accept: " + acceptKey + "\r\n")
	if subProtocol != "" {
		resp.WriteString("Sec-WebSocket-Protocol: " + subProtocol + "\r\n")
	}
	resp.WriteString("\r\n")

	if _, err := bufrw.WriteString(resp.String()); err != nil {
		_ = conn.Close()
		return nil, err
	}
	if err := bufrw.Flush(); err != nil {
		_ = conn.Close()
		return nil, err
	}

	return &wsSubscriberConn{
		id:       uuid.NewString(),
		tenant:   tenant,
		conn:     conn,
		bufrw:    bufrw,
		done:     make(chan struct{}),
		bindings: make(map[string]*wsSubscriptionBinding),
	}, nil
}

func extractSubscriptionChannelContentMode(subMap map[string]any) (contentMode string, explicit bool) {
	ch, _ := subMap["channel"].(map[string]any)
	if ch == nil {
		return "empty", false
	}
	checkExtSlice := func(raw any) string {
		arr, _ := raw.([]any)
		for _, item := range arr {
			em, _ := item.(map[string]any)
			u, _ := em["url"].(string)
			if u == backportPayloadContentExtURL || strings.HasSuffix(u, "/backport-payload-content") {
				if vc, _ := em["valueCode"].(string); vc != "" {
					return strings.ToLower(strings.TrimSpace(vc))
				}
				if vs, _ := em["valueString"].(string); vs != "" {
					return strings.ToLower(strings.TrimSpace(vs))
				}
			}
		}
		return ""
	}
	if payloadMeta, ok := ch["_payload"].(map[string]any); ok {
		if cm := checkExtSlice(payloadMeta["extension"]); cm == "empty" || cm == "id-only" || cm == "full-resource" {
			return cm, true
		}
	}
	if cm := checkExtSlice(ch["extension"]); cm == "empty" || cm == "id-only" || cm == "full-resource" {
		return cm, true
	}

	rawPayload, _ := ch["payload"].(string)
	lowerPayload := strings.ToLower(strings.TrimSpace(rawPayload))
	if semi := strings.IndexByte(lowerPayload, ';'); semi >= 0 {
		lowerPayload = strings.TrimSpace(lowerPayload[:semi])
	}
	switch lowerPayload {
	case "":
		return "empty", false
	case "empty":
		return "empty", true
	case "id-only":
		return "id-only", true
	case "full-resource":
		return "full-resource", true
	default:
		if strings.Contains(lowerPayload, "json") || strings.Contains(lowerPayload, "xml") {
			return "full-resource", true
		}
		return "empty", false
	}
}

func extractSubscriptionHeartbeatPeriod(subMap map[string]any, fallback time.Duration) time.Duration {
	ch, _ := subMap["channel"].(map[string]any)
	if ch != nil {
		if arr, ok := ch["extension"].([]any); ok {
			for _, item := range arr {
				em, _ := item.(map[string]any)
				u, _ := em["url"].(string)
				if u == backportHeartbeatExtURL || strings.HasSuffix(u, "/backport-heartbeat-period") {
					if v, ok := em["valueUnsignedInt"].(float64); ok && v > 0 {
						return time.Duration(v * float64(time.Second))
					}
					if v, ok := em["valueInteger"].(float64); ok && v > 0 {
						return time.Duration(v * float64(time.Second))
					}
				}
			}
		}
	}
	return fallback
}

// handleSubscriptionBindWS handles GET/POST /fhir/r4/{tenant}/Subscription/$bind-ws,
// /fhir/r4/{tenant}/Subscription/{id}/$bind-ws, and their $get-ws-binding-token aliases
// per the HL7 FHIR Subscriptions R5 Backport IG.
func (s *Server) handleSubscriptionBindWS(w http.ResponseWriter, r *http.Request) {
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if tenant == "" {
		tenant = "default"
	}
	if resType := r.PathValue("resourceType"); resType != "" && !strings.EqualFold(resType, "Subscription") {
		writeOperationOutcome(w, http.StatusNotFound, "not-found",
			fmt.Sprintf("$bind-ws is only supported on Subscription resources (got %s)", resType))
		return
	}
	secCtx, hasSecCtx := auth.FromContext(r.Context())
	if hasSecCtx {
		if !auth.Allows(secCtx, "Subscription", auth.ActionRead) && !auth.Allows(secCtx, "Subscription", auth.ActionSearch) {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "insufficient scope to bind Subscription WebSocket")
			return
		}
	}
	if s.store == nil {
		writeOperationOutcome(w, http.StatusInternalServerError, "exception", "operational store is not configured")
		return
	}

	seenIDs := make(map[string]bool)
	var subIDs []string
	addSubID := func(raw string) {
		for part := range strings.SplitSeq(raw, ",") {
			cleaned := cleanID(strings.TrimSpace(part))
			if cleaned != "" && !seenIDs[cleaned] {
				seenIDs[cleaned] = true
				subIDs = append(subIDs, cleaned)
			}
		}
	}

	if pathID := strings.TrimSpace(r.PathValue("id")); pathID != "" {
		addSubID(pathID)
	}
	for _, qid := range r.URL.Query()["id"] {
		addSubID(qid)
	}
	for _, qids := range r.URL.Query()["ids"] {
		addSubID(qids)
	}

	if r.Method == http.MethodPost && r.Body != nil && r.ContentLength != 0 {
		if body, err := io.ReadAll(io.LimitReader(r.Body, 1*1024*1024)); err == nil && len(bytes.TrimSpace(body)) > 0 {
			if raw, err := s.decodeOperationBodyMap(r, body, "Parameters"); err == nil {
				if paramsArr, ok := raw["parameter"].([]any); ok {
					for _, p := range paramsArr {
						pm, _ := p.(map[string]any)
						name, _ := pm["name"].(string)
						if name == "id" || name == "ids" || name == "subscription" {
							if sVal, ok := pm["valueString"].(string); ok {
								addSubID(sVal)
							} else if iVal, ok := pm["valueId"].(string); ok {
								addSubID(iVal)
							} else if uVal, ok := pm["valueUri"].(string); ok {
								addSubID(uVal)
							} else if refMap, ok := pm["valueReference"].(map[string]any); ok {
								if refStr, ok := refMap["reference"].(string); ok {
									addSubID(refStr)
								}
							}
						}
					}
				}
			}
		}
	}

	if len(subIDs) == 0 {
		writeOperationOutcome(w, http.StatusBadRequest, "required",
			"Subscription/$bind-ws requires at least one Subscription ID via path {id}, ?id=, or Parameters(ids)")
		return
	}

	now := time.Now().UTC()
	for _, sid := range subIDs {
		subMap, statusCode, issueCode, errMsg := s.loadAndValidateWebSocketSubscription(r.Context(), tenant, sid, now)
		if errMsg != "" {
			writeOperationOutcome(w, statusCode, issueCode, errMsg)
			return
		}
		_ = subMap
	}

	tok := s.mintClusterWSBindToken(r.Context(), tenant, subIDs, secCtx, now)

	wsScheme := "ws"
	if r.TLS != nil || strings.EqualFold(strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")), "https") {
		wsScheme = "wss"
	}
	host := strings.TrimSpace(r.Host)
	if host == "" {
		host = "localhost:8080"
	}
	wsURL := fmt.Sprintf("%s://%s/fhir/r4/%s/$subscriptions-ws", wsScheme, host, tenant)

	params := []map[string]any{
		{
			"name":        "token",
			"valueString": tok.token,
		},
		{
			"name":         "expiration",
			"valueInstant": tok.expiresAt.UTC().Format(time.RFC3339),
		},
		{
			"name":     "websocket-url",
			"valueUrl": wsURL,
		},
	}
	for _, sid := range subIDs {
		params = append(params, map[string]any{
			"name":        "subscription",
			"valueString": sid,
		})
	}

	s.writeOperationResponse(w, r, http.StatusOK, "Parameters", map[string]any{
		"resourceType": "Parameters",
		"parameter":    params,
	})
}

func (s *Server) loadAndValidateWebSocketSubscription(ctx context.Context, tenant, subID string, now time.Time) (map[string]any, int, string, string) {
	if s.store == nil {
		return nil, http.StatusInternalServerError, "exception", "operational store is not configured"
	}
	rec, err := s.store.ReadResourceWithMeta(ctx, tenant, "Subscription", subID)
	if errors.Is(err, store.ErrNotFound) {
		return nil, http.StatusNotFound, "not-found", fmt.Sprintf("Subscription/%s not found", subID)
	}
	if errors.Is(err, store.ErrResourceDeleted) {
		return nil, http.StatusGone, "deleted", fmt.Sprintf("Subscription/%s has been deleted", subID)
	}
	if err != nil {
		return nil, http.StatusInternalServerError, "exception", "failed to read Subscription"
	}
	subMap, err := s.protoToFHIRMapWithMeta("Subscription", rec.ResourceProto, rec.ResVersion, rec.LastUpdated)
	if err != nil {
		return nil, http.StatusInternalServerError, "exception", "failed to decode Subscription"
	}
	status, _ := subMap["status"].(string)
	if subscriptionIsExpired(subMap, now) {
		status = "off"
	}
	if !strings.EqualFold(status, "active") {
		return nil, http.StatusUnprocessableEntity, "business-rule",
			fmt.Sprintf("Subscription/%s is not active (status=%q)", subID, status)
	}
	ch, _ := subMap["channel"].(map[string]any)
	chType, _ := ch["type"].(string)
	if !strings.EqualFold(strings.TrimSpace(chType), "websocket") {
		return nil, http.StatusBadRequest, "invalid",
			fmt.Sprintf("Subscription/%s channel.type is %q (expected \"websocket\")", subID, chType)
	}
	return subMap, http.StatusOK, "", ""
}

// handleSubscriptionsWS handles GET /fhir/r4/{tenant}/$subscriptions-ws and GET /fhir/r4/$subscriptions-ws,
// upgrading the HTTP connection to an RFC 6455 WebSocket stream for FHIR R4 & R5 Backport Subscriptions.
func (s *Server) handleSubscriptionsWS(w http.ResponseWriter, r *http.Request) {
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if tenant == "" {
		tenant = strings.TrimSpace(r.URL.Query().Get("tenant"))
	}
	if tenant == "" {
		tenant = "default"
	}

	upgradeSecCtx, hasUpgradeSecCtx := auth.FromContext(r.Context())
	if hasUpgradeSecCtx && upgradeSecCtx != nil {
		if len(upgradeSecCtx.GetTenantGrants()) > 0 || (upgradeSecCtx.GetTenantId() != "" && upgradeSecCtx.GetTenantId() != "default") {
			resolved, tErr := resolveRequestTenantSecurityContext(r.Context(), upgradeSecCtx, tenant)
			if tErr != nil {
				writeOperationOutcome(w, http.StatusForbidden, "forbidden",
					fmt.Sprintf("token cannot subscribe to tenant %s: %v", tenant, tErr))
				return
			}
			upgradeSecCtx = resolved
		} else if tenant != "default" && upgradeSecCtx.GetTenantId() != "" && upgradeSecCtx.GetTenantId() != tenant && !upgradeSecCtx.GetOperatorCrossTenant() {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden",
				fmt.Sprintf("token tenant %s cannot subscribe to tenant %s", upgradeSecCtx.GetTenantId(), tenant))
			return
		}
	}
	if s.subWSHub == nil {
		s.subWSHub = newSubscriptionWSHub()
	}

	if s.closed.Load() {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "transient", "server shutting down")
		return
	}
	if origin := strings.TrimSpace(r.Header.Get("Origin")); origin != "" {
		if allow, restricted, _ := s.checkCORSOrigin(origin); restricted && !allow {
			writeOperationOutcome(w, http.StatusForbidden, "forbidden", "WebSocket origin is not permitted by CORS policy")
			return
		}
	}
	if !s.subWSHub.tryReserveConn() {
		writeOperationOutcome(w, http.StatusServiceUnavailable, "throttled", "maximum concurrent WebSocket subscriptions reached")
		return
	}

	ws, err := upgradeWebSocket(w, r, tenant)
	if err != nil {
		s.subWSHub.releaseReservedConn()
		return
	}
	s.bgMu.Lock()
	if s.closed.Load() {
		s.bgMu.Unlock()
		s.subWSHub.releaseReservedConn()
		ws.close()
		return
	}
	s.bgWG.Add(1)
	s.bgMu.Unlock()
	defer s.bgWG.Done()

	s.subWSHub.registerReservedConn(ws)
	defer s.subWSHub.unregisterConn(ws)

	if !s.startBackgroundWorker(func() { s.runWSHeartbeatLoop(ws) }) {
		return
	}

	requiresTokenBinding := s.getTokenValidator() != nil && !hasUpgradeSecCtx
	if qSub := cleanID(strings.TrimSpace(r.URL.Query().Get("subscription"))); qSub != "" && !requiresTokenBinding {
		_ = s.bindWSLegacyOrHandshake(r, ws, qSub, upgradeSecCtx, false)
	}

	for {
		if requiresTokenBinding && ws.boundCount() == 0 {
			s.subWSHub.mu.RLock()
			waitDur := s.subWSHub.initialBindTimeout
			s.subWSHub.mu.RUnlock()
			if waitDur <= 0 {
				waitDur = defaultWSInitialBindWait
			}
			_ = ws.conn.SetReadDeadline(time.Now().Add(waitDur))
		} else {
			_ = ws.conn.SetReadDeadline(time.Time{})
		}

		opcode, payload, readErr := ws.readMessage()
		if readErr != nil {
			return
		}
		if opcode != wsOpText {
			continue
		}

		cmd := strings.TrimSpace(string(payload))
		if cmd == "" {
			continue
		}
		lowerCmd := strings.ToLower(cmd)

		switch {
		case lowerCmd == "ping":
			_ = ws.writeText("pong")

		case strings.HasPrefix(lowerCmd, "bind-with-token:"):
			rawTok := strings.TrimSpace(cmd[len("bind-with-token:"):])
			if err := s.bindWSWithToken(r, ws, rawTok); err != nil {
				_ = ws.writeJSON(map[string]any{
					"resourceType": "OperationOutcome",
					"issue": []map[string]any{
						{
							"severity":    "error",
							"code":        "security",
							"diagnostics": err.Error(),
						},
					},
				})
				if requiresTokenBinding && ws.boundCount() == 0 {
					ws.writeClose(1008, "invalid binding token")
					return
				}
			}

		case strings.HasPrefix(lowerCmd, "bind ") || strings.HasPrefix(lowerCmd, "bind:"):
			var arg string
			if strings.HasPrefix(lowerCmd, "bind:") {
				arg = strings.TrimSpace(cmd[len("bind:"):])
			} else {
				arg = strings.TrimSpace(cmd[len("bind "):])
			}
			if arg != "" && (strings.HasPrefix(arg, "wsbt-") || s.subWSHub.hasBindToken(arg)) {
				if err := s.bindWSWithToken(r, ws, arg); err != nil {
					_ = ws.writeJSON(map[string]any{
						"resourceType": "OperationOutcome",
						"issue": []map[string]any{
							{
								"severity":    "error",
								"code":        "security",
								"diagnostics": err.Error(),
							},
						},
					})
					if requiresTokenBinding && ws.boundCount() == 0 {
						ws.writeClose(1008, "invalid binding token")
						return
					}
				}
				continue
			}

			if requiresTokenBinding {
				_ = ws.writeJSON(map[string]any{
					"resourceType": "OperationOutcome",
					"issue": []map[string]any{
						{
							"severity":    "error",
							"code":        "login",
							"diagnostics": "unauthenticated WebSocket connection requires bind-with-token from Subscription/$bind-ws",
						},
					},
				})
				ws.writeClose(1008, "authentication required")
				return
			}

			subID := cleanID(arg)
			if err := s.bindWSLegacyOrHandshake(r, ws, subID, upgradeSecCtx, true); err != nil {
				_ = ws.writeJSON(map[string]any{
					"resourceType": "OperationOutcome",
					"issue": []map[string]any{
						{
							"severity":    "error",
							"code":        "invalid",
							"diagnostics": err.Error(),
						},
					},
				})
			}

		case strings.HasPrefix(lowerCmd, "unbind ") || strings.HasPrefix(lowerCmd, "unbind:"):
			var subArg string
			if strings.HasPrefix(lowerCmd, "unbind:") {
				subArg = strings.TrimSpace(cmd[len("unbind:"):])
			} else {
				subArg = strings.TrimSpace(cmd[len("unbind "):])
			}
			subID := cleanID(subArg)
			if subID != "" && s.subWSHub.unbindConnSubscription(ws, subID) {
				_ = ws.writeText("unbound " + subID)
			}

		default:
			_ = ws.writeJSON(map[string]any{
				"resourceType": "OperationOutcome",
				"issue": []map[string]any{
					{
						"severity":    "error",
						"code":        "not-supported",
						"diagnostics": fmt.Sprintf("unsupported WebSocket command %q", cmd),
					},
				},
			})
		}
	}
}
