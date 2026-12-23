package server

import (
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	backportSubscriptionProfileURL        = "http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-subscription"
	backportNotificationBundleProfileURL  = "http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-subscription-notification-r4"
	backportSubscriptionStatusProfileURL  = "http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-subscription-status-r4"
	backportFilterCriteriaExtURL          = "http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/backport-filter-criteria"
	backportCapStatementTopicCanonicalURL = "http://hl7.org/fhir/uv/subscriptions-backport/StructureDefinition/capabilitystatement-subscriptiontopic-canonical"
	pasSubscriptionTopicURL               = "http://hl7.org/fhir/us/davinci-pas/SubscriptionTopic/PASSubscriptionTopic"
)

var supportedBackportTopics = map[string]string{
	"https://inferno.healthit.gov/suites/custom/subscriptions_r5_backport_r4_client/topics/patient-admission": "Encounter",
	"http://inferno.healthit.gov/suites/custom/subscriptions_r5_backport_r4_client/topics/patient-admission":  "Encounter",
	"https://flint-fhir.io/fhir/SubscriptionTopic/encounter-complete":                                         "Encounter",
	"https://flint-fhir.io/fhir/SubscriptionTopic/encounter-start":                                            "Encounter",
	"https://flint-fhir.io/fhir/SubscriptionTopic/observation-vital-signs":                                    "Observation",
	"http://example.org/FHIR/SubscriptionTopic/encounter-complete":                                            "Encounter",
	"http://example.org/FHIR/R5/SubscriptionTopic/encounter-start":                                            "Encounter",
	"http://hl7.org/fhir/uv/subscriptions-backport/SubscriptionTopic/r5-encounter-complete":                   "Encounter",
	"http://hl7.org/SubscriptionTopic/admission":                                                              "Encounter",
	"http://example.org/FHIR/SubscriptionTopic/observation-vital-signs":                                       "Observation",
	pasSubscriptionTopicURL: "Bundle",
}

func (s *Server) buildSubscriptionTopicExtensions() []map[string]any {
	topics := make([]string, 0, len(supportedBackportTopics))
	for k := range supportedBackportTopics {
		if strings.Contains(k, "example.org/") {
			continue
		}
		topics = append(topics, k)
	}
	sort.Strings(topics)
	exts := make([]map[string]any, 0, len(topics))
	for _, t := range topics {
		exts = append(exts, map[string]any{
			"url":            backportCapStatementTopicCanonicalURL,
			"valueCanonical": t,
		})
	}
	return exts
}

func (s *Server) recordTenantFHIRBaseURL(r *http.Request, tenant string) {
	if r == nil || strings.TrimSpace(tenant) == "" {
		return
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	host := strings.TrimSpace(r.Host)
	if fwdHost := strings.TrimSpace(r.Header.Get("X-Forwarded-Host")); fwdHost != "" {
		host = fwdHost
	}
	if host == "" {
		return
	}
	base := fmt.Sprintf("%s://%s/fhir/r4/%s", scheme, host, strings.TrimSpace(tenant))
	s.subBaseURLMu.Lock()
	if s.subTenantBaseURL == nil {
		s.subTenantBaseURL = make(map[string]string)
	}
	s.subTenantBaseURL[tenant] = base
	s.subBaseURLMu.Unlock()
}

func (s *Server) resolveTenantFHIRBaseURL(tenant string) string {
	s.subBaseURLMu.RLock()
	base := s.subTenantBaseURL[tenant]
	s.subBaseURLMu.RUnlock()
	if base != "" {
		return strings.TrimRight(base, "/")
	}
	if s.smartConfig != nil && strings.TrimSpace(s.smartConfig.Issuer) != "" {
		return strings.TrimRight(strings.TrimSpace(s.smartConfig.Issuer), "/")
	}
	if strings.TrimSpace(tenant) == "" {
		tenant = "default"
	}
	return "http://127.0.0.1:8080/fhir/r4/" + tenant
}

func isBackportSubscription(subMap map[string]any) bool {
	if subMap == nil {
		return false
	}
	if meta, ok := subMap["meta"].(map[string]any); ok {
		if profs, ok := meta["profile"].([]any); ok {
			for _, p := range profs {
				if ps, _ := p.(string); strings.Contains(ps, "subscriptions-backport") {
					return true
				}
			}
		}
	}
	if criteria, _ := subMap["criteria"].(string); strings.HasPrefix(strings.TrimSpace(criteria), "http://") || strings.HasPrefix(strings.TrimSpace(criteria), "https://") {
		return true
	}
	return false
}

func findCrossVersionExtensionURL(v any) string {
	switch val := v.(type) {
	case map[string]any:
		for k, child := range val {
			if k == "extension" {
				if arr, ok := child.([]any); ok {
					for _, it := range arr {
						if em, ok := it.(map[string]any); ok {
							if u, _ := em["url"].(string); isCrossVersionFHIRExtensionURL(u) {
								return u
							}
						}
					}
				}
			}
			if found := findCrossVersionExtensionURL(child); found != "" {
				return found
			}
		}
	case []any:
		for _, child := range val {
			if found := findCrossVersionExtensionURL(child); found != "" {
				return found
			}
		}
	}
	return ""
}

func isCrossVersionFHIRExtensionURL(rawURL string) bool {
	u := strings.TrimSpace(rawURL)
	for _, prefix := range []string{"http://hl7.org/fhir/", "https://hl7.org/fhir/"} {
		if rest, ok := strings.CutPrefix(u, prefix); ok {
			slash := strings.IndexByte(rest, '/')
			if slash > 0 {
				verSeg := rest[:slash]
				if dot := strings.IndexByte(verSeg, '.'); dot > 0 && dot < len(verSeg)-1 {
					allDigits := true
					for i := range len(verSeg) {
						if i == dot {
							continue
						}
						if verSeg[i] < '0' || verSeg[i] > '9' {
							allDigits = false
							break
						}
					}
					if allDigits {
						return true
					}
				}
			}
		}
	}
	return false
}

func extractBackportFilterCriteria(subMap map[string]any) []string {
	var out []string
	critMeta, _ := subMap["_criteria"].(map[string]any)
	if critMeta == nil {
		return nil
	}
	exts, _ := critMeta["extension"].([]any)
	for _, it := range exts {
		em, _ := it.(map[string]any)
		u, _ := em["url"].(string)
		if u == backportFilterCriteriaExtURL || strings.HasSuffix(u, "/backport-filter-criteria") {
			if vs, _ := em["valueString"].(string); strings.TrimSpace(vs) != "" {
				out = append(out, strings.TrimSpace(vs))
			}
		}
	}
	return out
}

func normalizeBackportFilterString(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.Contains(trimmed, "?") {
		return trimmed
	}
	eqIdx := strings.IndexByte(trimmed, '=')
	dotIdx := strings.IndexByte(trimmed, '.')
	if dotIdx > 0 && (eqIdx == -1 || dotIdx < eqIdx) {
		return trimmed[:dotIdx] + "?" + trimmed[dotIdx+1:]
	}
	return trimmed
}

type subscriptionEventRecord struct {
	EventNumber int64
	Timestamp   time.Time
	ResType     string
	ResID       string
	ResVersion  int
	Action      string
	Resource    map[string]any
}

type subscriptionDeliveryStats struct {
	eventsDelivered int64
	deliveryErrors  int64
	lastDeliveredAt time.Time
	lastError       string
	events          []subscriptionEventRecord
}

func (s *Server) recordSubscriptionEventWithAction(tenant, subID, resType, resID string, resVersion int, lastUpdated time.Time, resourceProto []byte, action string) subscriptionEventRecord {
	if subID == "" {
		return subscriptionEventRecord{}
	}
	if action == "" {
		if resVersion <= 1 {
			action = "create"
		} else {
			action = "update"
		}
	}
	ts := lastUpdated.UTC()
	if ts.IsZero() {
		ts = time.Now().UTC()
	}
	var resMap map[string]any
	if action != "delete" && len(resourceProto) > 0 {
		if m, err := s.protoToFHIRMapWithMeta(resType, resourceProto, resVersion, ts); err == nil {
			resMap = m
		}
	}
	if resMap == nil && action != "delete" {
		resMap = map[string]any{
			"resourceType": resType,
			"id":           resID,
			"meta": map[string]any{
				"versionId":   strconv.Itoa(resVersion),
				"lastUpdated": ts.Format(time.RFC3339),
			},
		}
	}

	key := tenant + "/" + subID
	s.subStatsMu.Lock()
	defer s.subStatsMu.Unlock()
	if s.subStats == nil {
		s.subStats = make(map[string]*subscriptionDeliveryStats)
	}
	st, ok := s.subStats[key]
	if !ok {
		st = &subscriptionDeliveryStats{}
		s.subStats[key] = st
	}
	nextNum := int64(1)
	if n := len(st.events); n > 0 {
		nextNum = st.events[n-1].EventNumber + 1
	}
	ev := subscriptionEventRecord{
		EventNumber: nextNum,
		Timestamp:   ts,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  resVersion,
		Action:      action,
		Resource:    resMap,
	}
	st.events = append(st.events, ev)
	if len(st.events) > 500 {
		st.events = st.events[len(st.events)-500:]
	}
	return ev
}

func (s *Server) recordSubscriptionMapEvent(tenant, subID, resType, resID, action string, resMap map[string]any) subscriptionEventRecord {
	if subID == "" {
		return subscriptionEventRecord{}
	}
	if action == "" {
		action = "create"
	}
	ts := time.Now().UTC()
	key := tenant + "/" + subID
	s.subStatsMu.Lock()
	defer s.subStatsMu.Unlock()
	if s.subStats == nil {
		s.subStats = make(map[string]*subscriptionDeliveryStats)
	}
	st, ok := s.subStats[key]
	if !ok {
		st = &subscriptionDeliveryStats{}
		s.subStats[key] = st
	}
	nextNum := int64(1)
	if n := len(st.events); n > 0 {
		nextNum = st.events[n-1].EventNumber + 1
	}
	ev := subscriptionEventRecord{
		EventNumber: nextNum,
		Timestamp:   ts,
		ResType:     resType,
		ResID:       resID,
		ResVersion:  1,
		Action:      action,
		Resource:    resMap,
	}
	st.events = append(st.events, ev)
	if len(st.events) > 500 {
		st.events = st.events[len(st.events)-500:]
	}
	return ev
}

func (s *Server) recordSubscriptionDelivery(tenant, subID string, delivered bool, errMsg string) {
	if subID == "" {
		return
	}
	key := tenant + "/" + subID
	s.subStatsMu.Lock()
	defer s.subStatsMu.Unlock()
	if s.subStats == nil {
		s.subStats = make(map[string]*subscriptionDeliveryStats)
	}
	st, ok := s.subStats[key]
	if !ok {
		st = &subscriptionDeliveryStats{}
		s.subStats[key] = st
	}
	if delivered {
		st.eventsDelivered++
		st.lastDeliveredAt = time.Now().UTC()
		st.lastError = ""
	} else {
		st.deliveryErrors++
		st.lastError = errMsg
	}
}

func (s *Server) getSubscriptionDeliveryStats(tenant, subID string) subscriptionDeliveryStats {
	key := tenant + "/" + subID
	s.subStatsMu.RLock()
	defer s.subStatsMu.RUnlock()
	if s.subStats == nil {
		return subscriptionDeliveryStats{}
	}
	if st, ok := s.subStats[key]; ok && st != nil {
		cp := *st
		if len(st.events) > 0 {
			cp.events = make([]subscriptionEventRecord, len(st.events))
			copy(cp.events, st.events)
		}
		return cp
	}
	return subscriptionDeliveryStats{}
}
