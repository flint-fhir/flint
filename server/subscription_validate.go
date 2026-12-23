package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

// SetDisallowPrivateWebhooks configures whether Subscription rest-hook endpoints
// may target loopback or RFC 1918 private network addresses. Cloud metadata and
// link-local addresses (e.g. 169.254.169.254) are always blocked unconditionally.
func (s *Server) SetDisallowPrivateWebhooks(disallow bool) {
	s.disallowPrivateWebhooks.Store(disallow)
}

// DisallowPrivateWebhooks reports whether outbound SSRF policy blocks loopback
// and RFC 1918 private network addresses.
func (s *Server) DisallowPrivateWebhooks() bool {
	return s.disallowPrivateWebhooks.Load()
}

// ValidateSubscriptionEndpoint validates a FHIR Subscription channel.endpoint URL
// against SSRF attacks (blocking non-HTTP(S) schemes, cloud metadata hosts,
// link-local 169.254.0.0/16 & fe80::/10, unspecified 0.0.0.0/::, multicast, and
// optionally loopback/RFC1918 private ranges when disallowPrivate is true).
func ValidateSubscriptionEndpoint(rawURL string, disallowPrivate bool) error {
	trimmed := strings.TrimSpace(rawURL)
	if trimmed == "" {
		return fmt.Errorf("subscription endpoint URL is empty")
	}
	u, err := url.Parse(trimmed)
	if err != nil {
		return fmt.Errorf("invalid subscription endpoint URL %q: %w", rawURL, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return fmt.Errorf("unsupported subscription endpoint scheme %q: only http and https are allowed", u.Scheme)
	}
	host := strings.ToLower(strings.TrimSpace(u.Hostname()))
	if host == "" {
		return fmt.Errorf("subscription endpoint URL %q is missing hostname", rawURL)
	}
	switch host {
	case "metadata.google.internal", "metadata.goog", "metadata", "instance-data":
		return fmt.Errorf("subscription endpoint hostname %q is blocked by SSRF policy", host)
	}
	if disallowPrivate && (host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".internal")) {
		return fmt.Errorf("subscription endpoint hostname %q is blocked by private network SSRF policy", host)
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		if err := validateWebhookIP(addr, disallowPrivate); err != nil {
			return err
		}
	}
	return nil
}

func validateWebhookIP(addr netip.Addr, disallowPrivate bool) error {
	addr = addr.Unmap()
	if addr.IsUnspecified() || addr.IsLinkLocalUnicast() || addr.IsLinkLocalMulticast() || addr.IsMulticast() {
		return fmt.Errorf("subscription endpoint IP %s is blocked by SSRF policy (link-local/metadata/unspecified)", addr.String())
	}
	if disallowPrivate && (addr.IsLoopback() || addr.IsPrivate()) {
		return fmt.Errorf("subscription endpoint IP %s is blocked by private/loopback SSRF policy", addr.String())
	}
	return nil
}

// newSafeOutboundHTTPClient builds an *http.Client that enforces SSRF IP
// validation on every resolved dial target (preventing DNS rebinding to link-local,
// cloud metadata, unspecified, multicast, or private/loopback ranges when
// disallowPrivateWebhooks is enabled) and validates or disables HTTP redirects.
// Callers should invoke the returned cleanup function to close idle connections.
func (s *Server) newSafeOutboundHTTPClient(timeout time.Duration, maxRedirects int) (*http.Client, func()) {
	disallowPrivate := s.disallowPrivateWebhooks.Load()
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	transport := &http.Transport{
		DialContext: func(dialCtx context.Context, network, addr string) (net.Conn, error) {
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupNetIP(dialCtx, "ip", host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if err := validateWebhookIP(ip, disallowPrivate); err != nil {
					return nil, err
				}
			}
			if len(ips) > 0 {
				return dialer.DialContext(dialCtx, network, net.JoinHostPort(ips[0].String(), port))
			}
			return dialer.DialContext(dialCtx, network, addr)
		},
	}
	client := &http.Client{
		Transport: transport,
		Timeout:   timeout,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if maxRedirects <= 0 {
				return http.ErrUseLastResponse
			}
			if len(via) > maxRedirects {
				return fmt.Errorf("outbound request exceeded maximum %d redirects", maxRedirects)
			}
			return ValidateSubscriptionEndpoint(req.URL.String(), disallowPrivate)
		},
	}
	return client, transport.CloseIdleConnections
}

func (s *Server) validateSubscriptionResourceJSON(resType string, rawJSON []byte) error {
	if resType != "Subscription" || len(rawJSON) == 0 {
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(rawJSON, &m); err != nil {
		return nil
	}
	if badExt := findCrossVersionExtensionURL(m); badExt != "" {
		return fmt.Errorf("unsupported cross-version extension %q on R4 Subscription", badExt)
	}
	criteria, _ := m["criteria"].(string)
	trimmedCriteria := strings.TrimSpace(criteria)
	expectedTopicResType := ""
	if trimmedCriteria != "" {
		if strings.HasPrefix(trimmedCriteria, "http://") || strings.HasPrefix(trimmedCriteria, "https://") {
			rt, ok := supportedBackportTopics[trimmedCriteria]
			if !ok {
				return fmt.Errorf("unsupported SubscriptionTopic canonical URL %q", trimmedCriteria)
			}
			expectedTopicResType = rt
		} else {
			if err := s.validateSubscriptionCriteria(trimmedCriteria); err != nil {
				return err
			}
		}
	}
	for _, rawFilter := range extractBackportFilterCriteria(m) {
		if err := s.validateBackportFilterCriteria(expectedTopicResType, rawFilter); err != nil {
			return err
		}
	}

	ch, _ := m["channel"].(map[string]any)
	if ch == nil {
		return nil
	}
	chType := strings.ToLower(strings.TrimSpace(stringField(ch, "type")))
	if chType != "" && chType != "rest-hook" && chType != "websocket" {
		return fmt.Errorf("unsupported Subscription channel.type %q: only rest-hook and websocket are supported", chType)
	}
	rawPayload := strings.TrimSpace(stringField(ch, "payload"))
	mediaPayload := strings.ToLower(rawPayload)
	if semi := strings.IndexByte(mediaPayload, ';'); semi >= 0 {
		mediaPayload = strings.TrimSpace(mediaPayload[:semi])
	}
	switch mediaPayload {
	case "", "application/fhir+json", "application/json", "application/fhir+xml", "application/xml",
		"application/cloudevents+json", "application/cloudevents-batch+json", "application/x-protobuf",
		"empty", "id-only", "full-resource":
	default:
		return fmt.Errorf("unsupported Subscription channel.payload MIME type %q", rawPayload)
	}
	if chType == "websocket" && (mediaPayload == "application/cloudevents+json" || mediaPayload == "application/cloudevents-batch+json") {
		return fmt.Errorf("unsupported Subscription channel.type %q and payload %q combination", chType, rawPayload)
	}
	if payloadMeta, ok := ch["_payload"].(map[string]any); ok {
		if exts, ok := payloadMeta["extension"].([]any); ok {
			for _, it := range exts {
				em, _ := it.(map[string]any)
				u, _ := em["url"].(string)
				if u == backportPayloadContentExtURL || strings.HasSuffix(u, "/backport-payload-content") {
					vc := strings.ToLower(strings.TrimSpace(stringField(em, "valueCode")))
					if vc == "" {
						vc = strings.ToLower(strings.TrimSpace(stringField(em, "valueString")))
					}
					if vc != "empty" && vc != "id-only" && vc != "full-resource" {
						return fmt.Errorf("unsupported backport-payload-content code %q", vc)
					}
				}
			}
		}
	}
	endpoint := strings.TrimSpace(stringField(ch, "endpoint"))
	if chType == "rest-hook" && (endpoint != "" || isBackportSubscription(m)) {
		return ValidateSubscriptionEndpoint(endpoint, s.disallowPrivateWebhooks.Load())
	}
	return nil
}

func (s *Server) validateBackportFilterCriteria(expectedResType, rawFilter string) error {
	trimmedRaw := strings.TrimSpace(rawFilter)
	if expectedResType == "Bundle" {
		// HL7 Da Vinci PAS SubscriptionTopic uses org-identifier=<non-whitespace> (v2.2.1) or identifier=<val> (v2.0.1).
		for _, prefix := range []string{"org-identifier=", "identifier="} {
			if val, ok := strings.CutPrefix(trimmedRaw, prefix); ok {
				if val != "" && !strings.ContainsAny(val, " \t\r\n") {
					return nil
				}
				return fmt.Errorf("invalid PAS backport-filter-criteria %q: expected %s<non-whitespace>", rawFilter, prefix)
			}
		}
	}
	norm := normalizeBackportFilterString(rawFilter)
	qIdx := strings.IndexByte(norm, '?')
	targetType := strings.TrimSpace(norm)
	queryPart := ""
	if qIdx != -1 {
		targetType = strings.TrimSpace(norm[:qIdx])
		queryPart = strings.TrimSpace(norm[qIdx+1:])
	}
	if targetType == "" {
		return fmt.Errorf("invalid backport-filter-criteria %q: missing resource type", rawFilter)
	}
	if expectedResType != "" && !strings.EqualFold(targetType, expectedResType) {
		return fmt.Errorf("backport-filter-criteria resource %q does not match topic target %q", targetType, expectedResType)
	}
	if len(s.protoRegistry) > 0 {
		if _, ok := s.protoRegistry[targetType]; !ok {
			return fmt.Errorf("backport-filter-criteria target resource type %q is not supported", targetType)
		}
	}
	if queryPart == "" {
		return fmt.Errorf("backport-filter-criteria %q is missing search filter parameters", rawFilter)
	}
	vals, err := url.ParseQuery(queryPart)
	if err != nil {
		return fmt.Errorf("invalid backport-filter-criteria %q: %w", rawFilter, err)
	}
	if err := store.ValidateSearchQuery(vals); err != nil {
		return fmt.Errorf("unsupported search parameter in backport-filter-criteria %q: %w", rawFilter, err)
	}
	allowedDefs := resourceSearchParamDefs()[targetType]
	for rawKey := range vals {
		baseKey := rawKey
		if cIdx := strings.IndexByte(baseKey, ':'); cIdx != -1 {
			baseKey = baseKey[:cIdx]
		}
		if dIdx := strings.IndexByte(baseKey, '.'); dIdx != -1 {
			baseKey = baseKey[:dIdx]
		}
		baseKey = strings.TrimSpace(baseKey)
		if baseKey == "_id" || baseKey == "_lastUpdated" || baseKey == "_tag" || baseKey == "_profile" || baseKey == "_security" {
			continue
		}
		matchedDef := false
		for _, def := range allowedDefs {
			if def["name"] == baseKey {
				matchedDef = true
				break
			}
		}
		if !matchedDef {
			return fmt.Errorf("unsupported search parameter %q for resource %s in backport-filter-criteria %q", baseKey, targetType, rawFilter)
		}
	}
	return nil
}

func (s *Server) validateSubscriptionCriteria(criteria string) error {
	criteria = strings.TrimSpace(criteria)
	targetType := criteria
	queryPart := ""
	if qIdx := strings.IndexByte(criteria, '?'); qIdx != -1 {
		targetType = strings.TrimSpace(criteria[:qIdx])
		queryPart = strings.TrimSpace(criteria[qIdx+1:])
	}
	if targetType == "" {
		return fmt.Errorf("subscription criteria is missing target resource type")
	}
	if len(s.protoRegistry) > 0 {
		if _, ok := s.protoRegistry[targetType]; !ok {
			return fmt.Errorf("subscription criteria target resource type %q is not supported", targetType)
		}
	}
	if queryPart != "" {
		vals, err := url.ParseQuery(queryPart)
		if err != nil {
			return fmt.Errorf("invalid subscription criteria query %q: %w", criteria, err)
		}
		if err := store.ValidateSearchQuery(vals); err != nil {
			return fmt.Errorf("invalid subscription criteria %q: %w", criteria, err)
		}
	}
	return nil
}

func subscriptionIsExpired(subMap map[string]any, now time.Time) bool {
	endRaw, _ := subMap["end"].(string)
	endRaw = strings.TrimSpace(endRaw)
	if endRaw == "" {
		return false
	}
	dOp, err := store.ParseDateOp(endRaw)
	if err != nil {
		return false
	}
	endTime := dOp.High
	if endTime.IsZero() || !endTime.After(dOp.Value) {
		endTime = dOp.Value
	}
	return !endTime.After(now)
}

// normalizeSubscriptionOnWrite transitions a newly requested FHIR R4 Subscription
// ("status": "requested") to "active" per FHIR R4 §2.46.7.1, except for HL7 R5 Backport
// rest-hook Subscriptions which remain "requested" until the async handshake succeeds.
func normalizeSubscriptionOnWrite(resType string, rawJSON []byte) []byte {
	if resType != "Subscription" || len(rawJSON) == 0 {
		return rawJSON
	}
	var m map[string]any
	if err := json.Unmarshal(rawJSON, &m); err != nil {
		return rawJSON
	}
	if status, _ := m["status"].(string); strings.EqualFold(status, "requested") {
		if subscriptionIsExpired(m, time.Now().UTC()) {
			m["status"] = "off"
		} else if isBackportSubscription(m) {
			ch, _ := m["channel"].(map[string]any)
			if strings.EqualFold(strings.TrimSpace(stringField(ch, "type")), "rest-hook") {
				return rawJSON
			}
			m["status"] = "active"
		} else {
			m["status"] = "active"
		}
		if updated, err := json.Marshal(m); err == nil {
			return updated
		}
	}
	return rawJSON
}
