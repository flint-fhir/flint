package server

import (
	"net/http"
	"sort"
	"strings"

	"github.com/flint-fhir/flint/pkg/fhirutil"
)

// handleMetadata returns the FHIR CapabilityStatement or, when mode=terminology, TerminologyCapabilities.
func (s *Server) handleMetadata(w http.ResponseWriter, r *http.Request) {
	if strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("mode")), "terminology") {
		tc := s.buildTerminologyCapabilities(r)
		s.writeTerminologyResourceResponse(w, r, "TerminologyCapabilities", tc)
		return
	}
	cap := s.buildCapabilityStatement(r)
	s.writeTerminologyResourceResponse(w, r, "CapabilityStatement", cap)
}

// handleVersions implements $versions reporting supported FHIR versions per HL7 TX ecosystem.
func (s *Server) handleVersions(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{
		"resourceType": "Parameters",
		"parameter": []map[string]any{
			{"name": "version", "valueCode": "4.0"},
			{"name": "default", "valueCode": "4.0"},
		},
	}
	s.writeTerminologyResourceResponse(w, r, "Parameters", out)
}

func (s *Server) buildTerminologyCapabilities(r *http.Request) map[string]any {
	tenant := ""
	if r != nil {
		tenant = strings.TrimSpace(r.PathValue("tenant"))
	}
	if tenant == "" {
		tenant = "demo"
	}
	implURL := strings.TrimRight(requestBaseURL(r), "/")
	if implURL == "" {
		implURL = "https://flint-fhir.io"
	}
	implURL += "/fhir/r4/" + tenant

	return map[string]any{
		"resourceType": "TerminologyCapabilities",
		"url":          implURL + "/metadata?mode=terminology",
		"version":      Version,
		"name":         "FlintTerminologyCapabilities",
		"title":        "Flint FHIR R4 Terminology Capabilities",
		"status":       "active",
		"date":         serviceBaseURLTimestamp,
		"kind":         "instance",
		"software": map[string]any{
			"name":        "Flint FHIR Server",
			"version":     Version,
			"releaseDate": serviceBaseURLTimestamp,
		},
		"implementation": map[string]any{
			"description": "Flint FHIR R4 Terminology Server",
			"url":         implURL,
		},
		"codeSearch": "all",
		"expansion": map[string]any{
			"hierarchical": true,
			"paging":       true,
			"incomplete":   false,
			"parameter": []map[string]any{
				{"name": "activeOnly"},
				{"name": "check-system-version"},
				{"name": "count"},
				{"name": "displayLanguage"},
				{"name": "excludeNested"},
				{"name": "force-system-version"},
				{"name": "includeDefinition"},
				{"name": "includeDesignations"},
				{"name": "offset"},
				{"name": "property"},
				{"name": "system-version"},
				{"name": "tx-resource"},
			},
		},
		"validateCode": map[string]any{
			"translations": false,
		},
		"closure": map[string]any{
			"translation": false,
		},
	}
}

func (s *Server) buildCapabilityStatement(r *http.Request) map[string]any {
	s.syncTenantCustomSearchParams(r.Context(), r.PathValue("tenant"))

	interactions := []map[string]string{
		{"code": "read"},
		{"code": "vread"},
		{"code": "update"},
		{"code": "patch"},
		{"code": "delete"},
		{"code": "history-instance"},
		{"code": "history-type"},
		{"code": "create"},
		{"code": "search-type"},
	}

	defaultSearchParams := []map[string]string{
		{"name": "_id", "type": "token"},
		{"name": "_lastUpdated", "type": "date"},
		{"name": "_profile", "type": "uri"},
		{"name": "_tag", "type": "token"},
		{"name": "_security", "type": "token"},
		{"name": "_source", "type": "uri"},
		{"name": "_filter", "type": "special"},
		{"name": "_content", "type": "string"},
		{"name": "_text", "type": "string"},
		{"name": "identifier", "type": "token"},
		{"name": "status", "type": "token"},
		{"name": "code", "type": "token"},
		{"name": "patient", "type": "reference"},
		{"name": "subject", "type": "reference"},
		{"name": "date", "type": "date"},
	}

	refPolicy := s.capabilityReferencePolicy(r)
	spDefs := resourceSearchParamDefs()
	usCoreOrder := fhirutil.USCoreResourceTypes()
	seenTypes := make(map[string]bool, len(s.protoRegistry)+2)
	resEntries := make([]map[string]any, 0, len(s.protoRegistry)+2)
	for _, rt := range usCoreOrder {
		seenTypes[rt] = true
		sp := spDefs[rt]
		if len(sp) == 0 {
			sp = defaultSearchParams
		}
		sp = mergeCustomSearchParams(rt, sp)
		supportedProfs := usCoreSupportedProfiles(rt)
		if igProfs := s.igSupportedProfilesForType(rt); len(igProfs) > 0 {
			for _, p := range igProfs {
				supportedProfs = appendUniqueString(supportedProfs, p)
			}
		}
		entry := map[string]any{
			"type":              rt,
			"profile":           "http://hl7.org/fhir/StructureDefinition/" + rt,
			"supportedProfile":  supportedProfs,
			"versioning":        "versioned-update",
			"readHistory":       true,
			"updateCreate":      true,
			"conditionalCreate": true,
			"conditionalRead":   "full-support",
			"conditionalUpdate": true,
			"conditionalDelete": "single",
			"referencePolicy":   refPolicy,
			"interaction":       interactions,
			"searchParam":       sp,
		}
		applyUSCoreResourceOperations(rt, entry)
		resEntries = append(resEntries, entry)
	}
	seenTypes["Group"] = true
	resEntries = append(resEntries, map[string]any{
		"type":              "Group",
		"profile":           "http://hl7.org/fhir/StructureDefinition/Group",
		"versioning":        "versioned-update",
		"readHistory":       true,
		"updateCreate":      true,
		"conditionalCreate": true,
		"conditionalRead":   "full-support",
		"conditionalUpdate": true,
		"conditionalDelete": "single",
		"referencePolicy":   refPolicy,
		"interaction":       interactions,
		"operation": []map[string]string{
			{
				"name":       "export",
				"definition": "http://hl7.org/fhir/uv/bulkdata/OperationDefinition/group-export",
			},
			{
				"name":       "everything",
				"definition": "http://hl7.org/fhir/OperationDefinition/Group-everything",
			},
			{
				"name":       "add",
				"definition": "http://hl7.org/fhir/OperationDefinition/Group-add",
			},
			{
				"name":       "remove",
				"definition": "http://hl7.org/fhir/OperationDefinition/Group-remove",
			},
			{
				"name":       "member-add",
				"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/member-add",
			},
			{
				"name":       "member-remove",
				"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/member-remove",
			},
			{
				"name":       "confirm-attribution-list",
				"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/confirm-attribution-list",
			},
			{
				"name":       "atr-summary",
				"definition": "http://hl7.org/fhir/us/davinci-atr/OperationDefinition/Group-atr-summary",
			},
			{
				"name":       "davinci-data-export",
				"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/DavinciDataExport",
			},
			{
				"name":       "pdex-provider-member-match",
				"definition": "http://hl7.org/fhir/us/davinci-pdex/OperationDefinition/Group-pdex-provider-member-match",
			},
		},
	})
	seenTypes["AuditEvent"] = true
	resEntries = append(resEntries, map[string]any{
		"type":        "AuditEvent",
		"profile":     "http://hl7.org/fhir/StructureDefinition/AuditEvent",
		"interaction": []map[string]string{{"code": "read"}, {"code": "search-type"}},
		"searchParam": []map[string]string{
			{"name": "action", "type": "token"},
			{"name": "subtype", "type": "token"},
			{"name": "outcome", "type": "token"},
			{"name": "agent", "type": "token"},
			{"name": "patient", "type": "reference"},
			{"name": "entity", "type": "reference"},
			{"name": "entity-type", "type": "token"},
			{"name": "entity-id", "type": "token"},
		},
		"operation": []map[string]string{
			{
				"name":       "verify-integrity",
				"definition": "http://flint.fhir.org/OperationDefinition/AuditEvent-verify-integrity",
			},
		},
	})

	for _, rt := range fhirutil.AllR4ResourceTypes() {
		if seenTypes[rt] {
			continue
		}
		if _, registered := s.protoRegistry[rt]; !registered {
			continue
		}
		sp := spDefs[rt]
		if len(sp) == 0 {
			sp = defaultSearchParams
		}
		sp = mergeCustomSearchParams(rt, sp)
		entry := map[string]any{
			"type":              rt,
			"profile":           "http://hl7.org/fhir/StructureDefinition/" + rt,
			"versioning":        "versioned-update",
			"readHistory":       true,
			"updateCreate":      true,
			"conditionalCreate": true,
			"conditionalRead":   "full-support",
			"conditionalUpdate": true,
			"conditionalDelete": "single",
			"referencePolicy":   refPolicy,
			"interaction":       interactions,
			"searchParam":       sp,
		}
		if supProfs := usCoreSupportedProfiles(rt); len(supProfs) > 0 {
			entry["supportedProfile"] = supProfs
		}
		s.applyExtendedResourceOperations(rt, entry)
		resEntries = append(resEntries, entry)
	}
	s.igMu.RLock()
	var extraIGTypes []string
	if s.igState != nil {
		for rt := range s.igState.supportedProfiles {
			if !seenTypes[rt] {
				if _, registered := s.protoRegistry[rt]; registered {
					extraIGTypes = append(extraIGTypes, rt)
				}
			}
		}
	}
	s.igMu.RUnlock()
	if len(extraIGTypes) > 0 {
		sort.Strings(extraIGTypes)
		for _, rt := range extraIGTypes {
			seenTypes[rt] = true
			sp := spDefs[rt]
			if len(sp) == 0 {
				sp = defaultSearchParams
			}
			sp = mergeCustomSearchParams(rt, sp)
			resEntries = append(resEntries, map[string]any{
				"type":              rt,
				"profile":           "http://hl7.org/fhir/StructureDefinition/" + rt,
				"supportedProfile":  s.igSupportedProfilesForType(rt),
				"versioning":        "versioned-update",
				"readHistory":       true,
				"updateCreate":      true,
				"conditionalCreate": true,
				"conditionalRead":   "full-support",
				"conditionalUpdate": true,
				"conditionalDelete": "single",
				"referencePolicy":   refPolicy,
				"interaction":       interactions,
				"searchParam":       sp,
			})
		}
	}
	smartCfg := s.resolveSMARTConfig(r)
	tenant := ""
	if r != nil {
		tenant = strings.TrimSpace(r.PathValue("tenant"))
	}
	if tenant == "" {
		tenant = "demo"
	}
	implURL := strings.TrimRight(requestBaseURL(r), "/")
	if implURL == "" {
		implURL = "https://flint-fhir.io"
	}
	implURL += "/fhir/r4/" + tenant

	cap := map[string]any{
		"resourceType": "CapabilityStatement",
		"extension": []map[string]any{
			{
				"url": "http://hl7.org/fhir/uv/application-feature/StructureDefinition/feature",
				"extension": []map[string]any{
					{
						"url":            "definition",
						"valueCanonical": "http://hl7.org/fhir/uv/tx-tests/FeatureDefinition/test-version",
					},
					{
						"url":       "value",
						"valueCode": "1.9.3",
					},
				},
			},
			{
				"url": "http://hl7.org/fhir/uv/application-feature/StructureDefinition/feature",
				"extension": []map[string]any{
					{
						"url":            "definition",
						"valueCanonical": "http://hl7.org/fhir/uv/tx-ecosystem/FeatureDefinition/CodeSystemAsParameter",
					},
					{
						"url":          "value",
						"valueBoolean": true,
					},
				},
			},
		},
		"url":         implURL + "/metadata",
		"version":     Version,
		"name":        "FlintFHIRServer",
		"title":       "Flint FHIR R4 Server",
		"status":      "active",
		"date":        serviceBaseURLTimestamp,
		"kind":        "instance",
		"fhirVersion": "4.0.1",
		"implementation": map[string]any{
			"description": "Flint FHIR R4 Server",
			"url":         implURL,
		},
		"instantiates": []string{
			"http://hl7.org/fhir/CapabilityStatement/terminology-server",
			"http://hl7.org/fhir/us/core/CapabilityStatement/us-core-server",
			"http://hl7.org/fhir/uv/ipa/CapabilityStatement/ipa-server",
			"http://hl7.org/fhir/uv/ips/CapabilityStatement/ips-server",
			"http://hl7.org/fhir/uv/bulkdata/CapabilityStatement/bulk-data",
			"http://hl7.org/fhir/us/davinci-hrex/CapabilityStatement/hrex-server",
			"http://hl7.org/fhir/us/davinci-pdex-plan-net/CapabilityStatement/plan-net",
			"http://hl7.org/fhir/us/davinci-drug-formulary/CapabilityStatement/usdf-server",
			"http://hl7.org/fhir/us/carin-bb/CapabilityStatement/c4bb",
			"http://hl7.org/fhir/us/davinci-pdex/CapabilityStatement/pdex-server",
			"http://hl7.org/fhir/us/davinci-pas/CapabilityStatement/pas-server",
			"http://hl7.org/fhir/us/davinci-dtr/CapabilityStatement/dtr-payer-service",
			"http://hl7.org/fhir/us/central-cancer-registry-reporting/CapabilityStatement/central-cancer-registry-reporting-ehr",
			"http://hl7.org/fhir/us/cancer-reporting/CapabilityStatement/pathology-data-sharing-ehr",
			"http://hl7.org/fhir/us/us-quality-core/CapabilityStatement/us-quality-core-server",
		},
		"format":      []string{"json", "application/fhir+json", "xml", "application/fhir+xml", "application/xml", "text/xml", "application/fhir+ndjson", "application/x-protobuf", "application/fhir+protobuf"},
		"patchFormat": []string{"application/json-patch+json", "application/fhir+json", "application/fhir+xml"},
		"software": map[string]any{
			"name":        "Flint FHIR Server",
			"version":     Version,
			"releaseDate": serviceBaseURLTimestamp,
		},
		"rest": []map[string]any{
			{
				"mode": "server",
				"security": map[string]any{
					"cors": true,
					"service": []map[string]any{
						{
							"coding": []map[string]string{
								{
									"system":  "http://terminology.hl7.org/CodeSystem/restful-security-service",
									"code":    "SMART-on-FHIR",
									"display": "SMART-on-FHIR",
								},
							},
							"text": "OAuth2 using SMART-on-FHIR v2.0.0 profile (see http://hl7.org/fhir/smart-app-launch)",
						},
					},
					"extension": []map[string]any{
						{
							"url": "http://fhir-registry.smarthealthit.org/StructureDefinition/oauth-uris",
							"extension": []map[string]string{
								{"url": "authorize", "valueUri": smartCfg.AuthorizationEndpoint},
								{"url": "token", "valueUri": smartCfg.TokenEndpoint},
								{"url": "introspect", "valueUri": smartCfg.IntrospectionEndpoint},
								{"url": "register", "valueUri": smartCfg.RegistrationEndpoint},
								{"url": "revoke", "valueUri": smartCfg.RevocationEndpoint},
							},
						},
					},
				},
				"resource": resEntries,
				"interaction": []map[string]string{
					{"code": "transaction"},
					{"code": "batch"},
					{"code": "search-system"},
					{"code": "history-system"},
				},
				"compartment": []string{
					"http://hl7.org/fhir/CompartmentDefinition/patient",
					"http://hl7.org/fhir/CompartmentDefinition/encounter",
					"http://hl7.org/fhir/CompartmentDefinition/practitioner",
					"http://hl7.org/fhir/CompartmentDefinition/relatedPerson",
					"http://hl7.org/fhir/CompartmentDefinition/device",
				},
				"operation": capabilityRestOperations(),
			},
		},
	}

	if igs := s.igImplementationGuideCanonicals(); len(igs) > 0 {
		cap["implementationGuide"] = igs
	}

	return cap
}
