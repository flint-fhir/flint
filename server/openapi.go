package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// BuildOpenAPISpec dynamically synthesizes an OpenAPI 3.1.0 specification for a Flint tenant
// directly from the registered google/fhir Protobuf MessageDescriptors (protoreflect),
// StructureDefinition required field rules, search parameters, and SMART security config.
func (s *Server) BuildOpenAPISpec(tenant string) map[string]any {
	if strings.TrimSpace(tenant) == "" {
		tenant = "demo"
	}
	baseURL := "/fhir/r4/" + tenant

	schemas, resOrder := s.buildOpenAPISchemas()

	paths := make(map[string]any, 400)
	addOpenAPICorePaths(paths)
	addOpenAPIWorkflowPaths(paths)
	addOpenAPIIGDirectoryPaths(paths)
	addOpenAPIClinicalOpsPaths(paths)
	addOpenAPIPayerCarePaths(paths)
	addOpenAPIIGClinicalPaths(paths)
	addOpenAPIIGAnalyticsPaths(paths)
	addOpenAPIResourcePaths(paths, resOrder)
	addOpenAPILegacyBridgeAndIGPaths(paths)

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "Flint FHIR R4 API & Interoperability Server",
			"version":     Version,
			"description": "Storage-agnostic HL7 FHIR R4 API & Interoperability Engine speaking FHIR JSON, HL7 FHIR R4 XML, NDJSON, CSV/TSV, and zero-JSON binary google/fhir Proto3 wire formats over pluggable store.Store & store.AnalyticalStore backends (PostgreSQL, Embedded SQLite WAL, Apache Doris MPP, and HybridStore), with SMART on FHIR v2 OAuth2/PKCE, 35+ National HL7 IGs, SQL-on-FHIR v2 ($run, $export, $sql), and 144-check automated conformance ($certify).",
			"contact": map[string]any{
				"name": "Flint FHIR Engineering",
				"url":  "https://github.com/flint-fhir/flint",
			},
		},
		"servers": []map[string]any{
			{
				"url":         baseURL,
				"description": fmt.Sprintf("Flint FHIR R4 Tenant Endpoint (%s)", tenant),
			},
		},
		"security": []map[string]any{
			{"SMARTBearerAuth": []string{}},
		},
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"SMARTBearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "JWT",
					"description":  "SMART on FHIR v1/v2 OAuth2 JWT Bearer Token (e.g. system/*.rs, user/*.cruds, patient/Observation.rs?category=vital-signs)",
				},
			},
			"schemas": schemas,
		},
		"paths":               paths,
		"x-flint-conformance": ConformanceMatrix(),
	}
}

func mergeOpenAPIPaths(dst, src map[string]any) {
	for k, v := range src {
		dst[k] = v
	}
}

// handleOpenAPI serves GET /fhir/r4/openapi.json and GET /fhir/r4/{tenant}/openapi.json.
func (s *Server) handleOpenAPI(w http.ResponseWriter, r *http.Request) {
	tenant := strings.TrimSpace(r.PathValue("tenant"))
	if tenant == "" {
		tenant = strings.TrimSpace(r.URL.Query().Get("tenant"))
	}
	if tenant == "" {
		tenant = "demo"
	}
	s.syncTenantCustomSearchParams(r.Context(), tenant)

	spec := s.BuildOpenAPISpec(tenant)
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(spec)
}
