package mcp

import (
	"fmt"
	"strings"
)

// BuiltinTools returns all 9 SMART-authorized FHIR R4 clinical MCP tool definitions.
func BuiltinTools() []ToolDefinition {
	ro := ToolAnnotations{ReadOnlyHint: true, IdempotentHint: true}
	rw := ToolAnnotations{ReadOnlyHint: false, DestructiveHint: false, IdempotentHint: true}
	return []ToolDefinition{
		{
			Name:        "fhir_search",
			Description: "Search FHIR R4 resources within the authorized tenant and SMART compartment/granular scopes.",
			Annotations: ro,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"resourceType"},
				"properties": map[string]any{
					"resourceType": map[string]any{"type": "string", "description": "FHIR R4 resource type (e.g. Patient, Observation, Condition)"},
					"query":        map[string]any{"type": "object", "description": "FHIR search parameter key/value map (e.g. {\"patient\":\"pat-1\",\"category\":\"vital-signs\"})"},
					"count":        map[string]any{"type": "integer", "description": "Optional _count page size limit"},
				},
			},
		},
		{
			Name:        "fhir_read",
			Description: "Read a single FHIR R4 resource by resourceType and logical id.",
			Annotations: ro,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"resourceType", "id"},
				"properties": map[string]any{
					"resourceType": map[string]any{"type": "string"},
					"id":           map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "patient_summary_ips",
			Description: "Generate an HL7 International Patient Summary (Patient/{id}/$summary) document Bundle.",
			Annotations: ro,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"patientId"},
				"properties": map[string]any{
					"patientId": map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "patient_everything",
			Description: "Retrieve the longitudinal patient compartment Bundle (Patient/{id}/$everything).",
			Annotations: ro,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"patientId"},
				"properties": map[string]any{
					"patientId": map[string]any{"type": "string"},
					"types":     map[string]any{"type": "string", "description": "Optional comma-separated _type filter"},
					"since":     map[string]any{"type": "string", "description": "Optional ISO-8601 _since timestamp"},
				},
			},
		},
		{
			Name:        "run_view_definition",
			Description: "Execute an HL7 SQL-on-FHIR v2 ViewDefinition ($run) projection into tabular rows.",
			Annotations: ro,
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"viewDefinitionId": map[string]any{"type": "string", "description": "Saved ViewDefinition logical ID"},
					"viewDefinition":   map[string]any{"type": "object", "description": "Inline ViewDefinition FHIR resource"},
					"patientId":        map[string]any{"type": "string", "description": "Optional Patient ID filter"},
				},
			},
		},
		{
			Name:        "evaluate_measure",
			Description: "Evaluate a Clinical Quality Measure (Measure/{id}/$evaluate-measure).",
			Annotations: ro,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"measureId"},
				"properties": map[string]any{
					"measureId":   map[string]any{"type": "string"},
					"subject":     map[string]any{"type": "string", "description": "Optional Patient/{id} subject"},
					"periodStart": map[string]any{"type": "string", "description": "Measurement period start (YYYY-MM-DD)"},
					"periodEnd":   map[string]any{"type": "string", "description": "Measurement period end (YYYY-MM-DD)"},
					"reportType":  map[string]any{"type": "string", "description": "individual, subject-list, or summary"},
				},
			},
		},
		{
			Name:        "cds_hooks_invoke",
			Description: "Invoke a CDS Hooks 2.0 clinical decision support service for an authorized patient.",
			Annotations: ro,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"serviceId", "patientId"},
				"properties": map[string]any{
					"serviceId":   map[string]any{"type": "string"},
					"patientId":   map[string]any{"type": "string"},
					"encounterId": map[string]any{"type": "string"},
					"hook":        map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "validate_resource",
			Description: "Validate a FHIR R4 resource against base R4 and Implementation Guide StructureDefinitions ($validate).",
			Annotations: ro,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"resource"},
				"properties": map[string]any{
					"resource": map[string]any{"type": "object"},
					"profile":  map[string]any{"type": "string"},
				},
			},
		},
		{
			Name:        "create_or_update_resource",
			Description: "Create (POST) or update (PUT) a FHIR R4 resource subject to SMART write scopes and validation.",
			Annotations: rw,
			InputSchema: map[string]any{
				"type":     "object",
				"required": []string{"resource"},
				"properties": map[string]any{
					"resource": map[string]any{"type": "object"},
					"ifMatch":  map[string]any{"type": "string", "description": "Optional ETag (e.g. W/\"1\") for optimistic concurrency"},
				},
			},
		},
	}
}

// BuiltinResources returns static MCP resource descriptors for the given tenant.
func BuiltinResources(tenant string) []ResourceDefinition {
	if strings.TrimSpace(tenant) == "" {
		tenant = "default"
	}
	return []ResourceDefinition{
		{
			URI:         fmt.Sprintf("fhir://%s/metadata", tenant),
			Name:        "FHIR R4 CapabilityStatement",
			Description: "Server conformance metadata, supported profiles, search parameters, and operations",
			MimeType:    "application/fhir+json",
		},
		{
			URI:         fmt.Sprintf("fhir://%s/smart-configuration", tenant),
			Name:        "SMART on FHIR v2 Configuration",
			Description: "OAuth2 endpoints, PKCE methods, scopes, and SMART capabilities",
			MimeType:    "application/json",
		},
	}
}

// BuiltinResourceTemplates returns MCP URI templates for point-reading FHIR resources.
func BuiltinResourceTemplates() []ResourceTemplate {
	return []ResourceTemplate{
		{
			URITemplate: "fhir://{tenant}/{resourceType}/{id}",
			Name:        "FHIR R4 Resource by ID",
			Description: "Read any authorized FHIR R4 resource in a tenant compartment",
			MimeType:    "application/fhir+json",
		},
	}
}

// BuiltinPrompts returns built-in clinical workflow prompts.
func BuiltinPrompts() []PromptDefinition {
	return []PromptDefinition{
		{
			Name:        "clinical_chart_review",
			Description: "Synthesize a structured longitudinal chart review from the patient's IPS summary",
			Arguments: []PromptArgument{
				{Name: "patientId", Description: "Target Patient logical ID", Required: true},
				{Name: "focus", Description: "Optional clinical specialty or chief complaint focus", Required: false},
			},
		},
		{
			Name:        "care_gap_closure_brief",
			Description: "Review open quality measure care gaps and active conditions for a patient",
			Arguments: []PromptArgument{
				{Name: "patientId", Description: "Target Patient logical ID", Required: true},
			},
		},
	}
}
