package server

import (
	"fmt"

	"github.com/flint-fhir/flint/store"
)

func addOpenAPIResourcePaths(paths map[string]any, resOrder []string) {
	spDefs := resourceSearchParamDefs()
	for _, rt := range resOrder {
		queryParams := []map[string]any{
			{"name": "_id", "in": "query", "description": "Logical resource ID", "schema": map[string]any{"type": "string"}},
			{"name": "_lastUpdated", "in": "query", "description": "Last updated timestamp with optional FHIR comparator (ge, le, gt, lt)", "schema": map[string]any{"type": "string"}},
			{"name": "_profile", "in": "query", "description": "Resource profile canonical URL (supports :below, :above, :missing)", "schema": map[string]any{"type": "string"}},
			{"name": "_tag", "in": "query", "description": "Resource meta.tag token (system|code, supports :not, :missing)", "schema": map[string]any{"type": "string"}},
			{"name": "_security", "in": "query", "description": "Resource meta.security label token (system|code, supports :not, :missing)", "schema": map[string]any{"type": "string"}},
			{"name": "_source", "in": "query", "description": "Resource meta.source URI (supports :below, :above, :missing)", "schema": map[string]any{"type": "string"}},
			{"name": "_count", "in": "query", "description": "Page size (default 100)", "schema": map[string]any{"type": "integer"}},
			{"name": "_offset", "in": "query", "description": "Pagination offset", "schema": map[string]any{"type": "integer"}},
			{"name": "_sort", "in": "query", "description": "Comma-separated sort fields with optional '-' descending prefix (e.g. -date,_id)", "schema": map[string]any{"type": "string"}},
			{"name": "_total", "in": "query", "description": "Total count mode (accurate or none)", "schema": map[string]any{"type": "string", "enum": []string{"accurate", "none"}}},
			{"name": "_summary", "in": "query", "description": "Summary projection mode (true, text, data, count, false)", "schema": map[string]any{"type": "string", "enum": []string{"true", "text", "data", "count", "false"}}},
			{"name": "_elements", "in": "query", "description": "Comma-separated top-level FHIR elements to project (adds SUBSETTED tag)", "schema": map[string]any{"type": "string"}},
			{"name": "_include", "in": "query", "description": "Forward reference include (e.g. Observation:patient)", "schema": map[string]any{"type": "string"}},
			{"name": "_revinclude", "in": "query", "description": "Reverse reference include (e.g. Observation:patient)", "schema": map[string]any{"type": "string"}},
			{"name": "_include:iterate", "in": "query", "description": "Iterative multi-hop forward reference include", "schema": map[string]any{"type": "string"}},
			{"name": "_revinclude:iterate", "in": "query", "description": "Iterative multi-hop reverse reference include", "schema": map[string]any{"type": "string"}},
			{"name": "_has", "in": "query", "description": "Reverse chained search filter (e.g. _has:Observation:patient:code=8867-4)", "schema": map[string]any{"type": "string"}},
			{"name": "_list", "in": "query", "description": "Cohort membership search against a FHIR List or Group ID", "schema": map[string]any{"type": "string"}},
			{"name": "_filter", "in": "query", "description": "FHIR R4 boolean search filter expression (and, or, not, parentheses, eq, ne, co, sw, ew, gt, lt, ge, le, sa, eb, ap, pr, po, ss, sb, in, ni, re)", "schema": map[string]any{"type": "string"}},
			{"name": "_content", "in": "query", "description": "Full-text search across indexed string and token display values", "schema": map[string]any{"type": "string"}},
			{"name": "_text", "in": "query", "description": "Narrative text.div search", "schema": map[string]any{"type": "string"}},
		}
		seenParam := map[string]bool{"_id": true, "_lastUpdated": true, "_profile": true, "_tag": true, "_security": true, "_source": true, "_filter": true, "_content": true, "_text": true}
		for _, sp := range mergeCustomSearchParams(rt, spDefs[rt]) {
			if seenParam[sp["name"]] {
				continue
			}
			seenParam[sp["name"]] = true
			queryParams = append(queryParams, map[string]any{
				"name":        sp["name"],
				"in":          "query",
				"description": fmt.Sprintf("FHIR %s search parameter (%s)", sp["type"], sp["name"]),
				"schema":      map[string]any{"type": "string"},
			})
		}

		paths["/"+rt] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Search %s resources via covering spidx_* indexes", rt),
				"operationId": "search" + rt,
				"parameters":  queryParams,
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of " + rt + " resources"},
				},
			},
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Create %s resource (supports If-None-Exist conditional create and X-Provenance header)", rt),
				"operationId": "create" + rt,
				"parameters": []map[string]any{
					{"name": "If-None-Exist", "in": "header", "required": false, "description": "FHIR conditional create search query (e.g. identifier=http://hospital.example.org/mrn|MRN-001)", "schema": map[string]any{"type": "string"}},
					{"name": "X-Provenance", "in": "header", "required": false, "description": "Automatically record US Core Provenance (true or JSON/base64 Provenance template)", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"201": map[string]any{"description": "Created " + rt + " (with ETag, Location, and optional X-Provenance-Location headers)"},
					"200": map[string]any{"description": "Idempotent match via If-None-Exist"},
					"400": map[string]any{"description": "Validation failure OperationOutcome"},
					"412": map[string]any{"description": "Multiple matches for If-None-Exist"},
				},
			},
			"put": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Conditional Update %s via search query parameters", rt),
				"operationId": "conditionalUpdate" + rt,
				"parameters":  queryParams,
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated single matching " + rt},
					"201": map[string]any{"description": "Created new " + rt + " (zero matches)"},
					"412": map[string]any{"description": "Precondition failed (multiple matches or If-Match conflict)"},
				},
			},
			"patch": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Conditional Patch %s via search query parameters (RFC 6902, RFC 7396, or FHIRPath Patch Parameters)", rt),
				"operationId": "conditionalPatch" + rt,
				"parameters":  queryParams,
				"responses": map[string]any{
					"200": map[string]any{"description": "Patched single matching " + rt},
					"404": map[string]any{"description": "Zero matching " + rt + " resources"},
					"412": map[string]any{"description": "Precondition failed (multiple matches or If-Match conflict)"},
				},
			},
			"delete": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Conditional Delete %s via search query parameters", rt),
				"operationId": "conditionalDelete" + rt,
				"parameters":  queryParams,
				"responses": map[string]any{
					"204": map[string]any{"description": "Deleted matching " + rt + " (or no-op if zero matches)"},
					"412": map[string]any{"description": "Precondition failed (multiple matches)"},
				},
			},
		}

		paths["/"+rt+"/_search"] = map[string]any{
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Search %s resources via POST form body or query parameters", rt),
				"operationId": "postSearch" + rt,
				"parameters":  queryParams,
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of " + rt + " resources"},
				},
			},
		}

		paths["/"+rt+"/_history"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("List type-level version history for all %s resources (supports _since, _at, _list, _summary, _elements)", rt),
				"operationId": "typeHistory" + rt,
				"parameters": []map[string]any{
					{"name": "_count", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_offset", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_since", "in": "query", "description": "ISO-8601 lower bound timestamp", "schema": map[string]any{"type": "string"}},
					{"name": "_at", "in": "query", "description": "Point-in-time or period currency filter (with optional comparator prefix eq, lt, le, gt, ge)", "schema": map[string]any{"type": "string"}},
					{"name": "_list", "in": "query", "description": "Cohort List or Group ID filter", "schema": map[string]any{"type": "string"}},
					{"name": "_summary", "in": "query", "description": "Summary projection mode (true, text, data, count, false)", "schema": map[string]any{"type": "string"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated top-level elements to project", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "History Bundle (type: history)"},
				},
			},
		}

		if store.IsCompartmentType(rt) {
			paths["/"+rt+"/{id}/*"] = map[string]any{
				"get": map[string]any{
					"tags":        []string{rt},
					"summary":     fmt.Sprintf("Wildcard multi-type search across all resources in %s/{id} compartment", rt),
					"operationId": "searchWildcard" + rt + "Compartment",
					"parameters": []map[string]any{
						{"name": "id", "in": "path", "required": true, "description": rt + " logical ID", "schema": map[string]any{"type": "string"}},
						{"name": "_type", "in": "query", "required": false, "description": "Optional comma-separated FHIR resource types", "schema": map[string]any{"type": "string"}},
						{"name": "_count", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
						{"name": "_offset", "in": "query", "required": false, "schema": map[string]any{"type": "integer"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Searchset Bundle of resources in " + rt + "/{id} compartment"},
					},
				},
			}
			paths["/"+rt+"/{id}/*/_search"] = map[string]any{
				"post": map[string]any{
					"tags":        []string{rt},
					"summary":     fmt.Sprintf("Wildcard multi-type search across all resources in %s/{id} compartment (POST _search)", rt),
					"operationId": "postSearchWildcard" + rt + "Compartment",
					"parameters": []map[string]any{
						{"name": "id", "in": "path", "required": true, "description": rt + " logical ID", "schema": map[string]any{"type": "string"}},
					},
					"responses": map[string]any{
						"200": map[string]any{"description": "Searchset Bundle of resources in " + rt + "/{id} compartment"},
					},
				},
			}
		}

		if store.IsPatientCompartmentResourceType(rt) {
			compParams := append([]map[string]any{
				{"name": "id", "in": "path", "required": true, "description": "Patient logical ID", "schema": map[string]any{"type": "string"}},
			}, queryParams...)
			paths["/Patient/{id}/"+rt] = map[string]any{
				"get": map[string]any{
					"tags":        []string{"Patient", rt},
					"summary":     fmt.Sprintf("Search %s resources within Patient/{id} compartment", rt),
					"operationId": "searchPatientCompartment" + rt,
					"parameters":  compParams,
					"responses": map[string]any{
						"200": map[string]any{"description": "Searchset Bundle of " + rt + " resources for Patient/{id}"},
					},
				},
			}
		}

		paths["/"+rt+"/{id}"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Read %s by ID (supports If-None-Match and If-Modified-Since conditional read)", rt),
				"operationId": "read" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "If-None-Match", "in": "header", "required": false, "description": `Expected version ETag (e.g. W/"1" or *) for conditional read`, "schema": map[string]any{"type": "string"}},
					{"name": "If-Modified-Since", "in": "header", "required": false, "description": "HTTP-date or RFC3339 timestamp for conditional read", "schema": map[string]any{"type": "string"}},
					{"name": "_summary", "in": "query", "required": false, "description": "Summary projection mode (true, text, data, false)", "schema": map[string]any{"type": "string"}},
					{"name": "_elements", "in": "query", "required": false, "description": "Comma-separated top-level elements to project", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": rt + " resource with weak ETag and Last-Modified headers"},
					"304": map[string]any{"description": "Not Modified (Conditional Read satisfied)"},
					"404": map[string]any{"description": "Not found"},
					"410": map[string]any{"description": "Soft-deleted tombstone"},
				},
			},
			"put": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Update or Create-on-Update %s (supports If-Match CAS and X-Provenance)", rt),
				"operationId": "update" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "If-Match", "in": "header", "required": false, "description": `Expected version ETag (e.g. W/"1") for optimistic concurrency control`, "schema": map[string]any{"type": "string"}},
					{"name": "X-Provenance", "in": "header", "required": false, "description": "Automatically record US Core Provenance (true or JSON/base64 Provenance template)", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated " + rt},
					"201": map[string]any{"description": "Created " + rt},
					"412": map[string]any{"description": "If-Match version conflict"},
				},
			},
			"patch": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Patch %s via JSON Patch (RFC 6902) or JSON Merge Patch (RFC 7396)", rt),
				"operationId": "patch" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "If-Match", "in": "header", "required": false, "description": `Expected version ETag (e.g. W/"1") for optimistic concurrency control`, "schema": map[string]any{"type": "string"}},
					{"name": "X-Provenance", "in": "header", "required": false, "description": "Automatically record US Core Provenance (true or JSON/base64 Provenance template)", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Patched " + rt},
					"400": map[string]any{"description": "Malformed patch or StructureDefinition validation error"},
					"412": map[string]any{"description": "If-Match version conflict"},
					"422": map[string]any{"description": "JSON Patch test or path precondition failed"},
				},
			},
			"delete": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Soft-delete %s and clear search indexes (supports If-Match CAS)", rt),
				"operationId": "delete" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "If-Match", "in": "header", "required": false, "description": `Expected version ETag (e.g. W/"1") for optimistic concurrency control`, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"204": map[string]any{"description": "Deleted (tombstone version recorded in _history)"},
					"412": map[string]any{"description": "If-Match version conflict"},
				},
			},
		}

		paths["/"+rt+"/{id}/_history"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("List version history for %s/{id} (supports _since, _at, _list, _summary, _elements)", rt),
				"operationId": "history" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "_count", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_offset", "in": "query", "schema": map[string]any{"type": "integer"}},
					{"name": "_since", "in": "query", "description": "ISO-8601 lower bound timestamp", "schema": map[string]any{"type": "string"}},
					{"name": "_at", "in": "query", "description": "Point-in-time or period currency filter (with optional comparator prefix eq, lt, le, gt, ge)", "schema": map[string]any{"type": "string"}},
					{"name": "_list", "in": "query", "description": "Cohort List or Group ID filter", "schema": map[string]any{"type": "string"}},
					{"name": "_summary", "in": "query", "description": "Summary projection mode (true, text, data, count, false)", "schema": map[string]any{"type": "string"}},
					{"name": "_elements", "in": "query", "description": "Comma-separated top-level elements to project", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "History Bundle"},
				},
			},
		}

		paths["/"+rt+"/{id}/_history/{vid}"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Read specific version (vread) of %s/{id} (supports _summary and _elements projection)", rt),
				"operationId": "vread" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "vid", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "_summary", "in": "query", "required": false, "description": "Summary projection mode (true, text, data, false)", "schema": map[string]any{"type": "string"}},
					{"name": "_elements", "in": "query", "required": false, "description": "Comma-separated top-level elements to project", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": rt + " historical version"},
					"410": map[string]any{"description": "Deleted tombstone version"},
				},
			},
		}

		paths["/"+rt+"/$validate"] = map[string]any{
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Validate %s resource against StructureDefinition, US Core profiles, & ValueSets", rt),
				"operationId": "validate" + rt,
				"parameters": []map[string]any{
					{"name": "profile", "in": "query", "required": false, "description": "StructureDefinition canonical URL (e.g. http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient)", "schema": map[string]any{"type": "string"}},
					{"name": "mode", "in": "query", "required": false, "description": "Validation mode (create, update, delete)", "schema": map[string]any{"type": "string", "enum": []string{"create", "update", "delete"}}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome validation result"},
				},
			},
		}

		paths["/"+rt+"/{id}/$validate"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Validate stored %s/{id} instance against StructureDefinition, US Core profiles, & ValueSets", rt),
				"operationId": "validateInstanceGet" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "profile", "in": "query", "required": false, "description": "StructureDefinition canonical URL", "schema": map[string]any{"type": "string"}},
					{"name": "mode", "in": "query", "required": false, "description": "Validation mode (create, update, delete)", "schema": map[string]any{"type": "string", "enum": []string{"create", "update", "delete"}}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome validation result"},
					"404": map[string]any{"description": rt + " not found"},
				},
			},
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Validate %s/{id} instance against StructureDefinition, US Core profiles, & ValueSets (POST)", rt),
				"operationId": "validateInstancePost" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "profile", "in": "query", "required": false, "description": "StructureDefinition canonical URL", "schema": map[string]any{"type": "string"}},
					{"name": "mode", "in": "query", "required": false, "description": "Validation mode (create, update, delete)", "schema": map[string]any{"type": "string", "enum": []string{"create", "update", "delete"}}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome validation result"},
				},
			},
		}

		paths["/"+rt+"/$diff"] = map[string]any{
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Compute structural FHIR Parameters diff between two %s resources ($diff)", rt),
				"operationId": "typeDiff" + rt,
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters patch document"},
				},
			},
		}

		paths["/"+rt+"/{id}/$diff"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Compare historical versions of %s/{id} and return a FHIR Parameters patch ($diff)", rt),
				"operationId": "instanceDiffGet" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "fromVersion", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
					{"name": "version", "in": "query", "required": false, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters patch document"},
					"404": map[string]any{"description": rt + " or version not found"},
				},
			},
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Compare historical versions of %s/{id} ($diff, POST Parameters)", rt),
				"operationId": "instanceDiffPost" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters patch document"},
				},
			},
		}

		paths["/"+rt+"/{id}/$graph"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Assemble a clinical resource graph starting at %s/{id} via GraphDefinition ($graph)", rt),
				"operationId": "instanceGraphGet" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
					{"name": "graph", "in": "query", "required": false, "description": "GraphDefinition ID, name, or canonical URL (e.g. us-core-patient-care-graph)", "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing " + rt + "/{id} and all GraphDefinition-linked resources"},
					"404": map[string]any{"description": rt + " or GraphDefinition not found"},
				},
			},
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Assemble a clinical resource graph starting at %s/{id} via inline GraphDefinition or Parameters ($graph)", rt),
				"operationId": "instanceGraphPost" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Collection Bundle containing " + rt + "/{id} and all GraphDefinition-linked resources"},
					"422": map[string]any{"description": "GraphDefinition start type mismatch"},
				},
			},
		}

		paths["/"+rt+"/$expunge"] = map[string]any{
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Physically expunge soft-deleted %s resources and/or historical versions ($expunge)", rt),
				"operationId": "typeExpunge" + rt,
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome summarizing expunged records"},
				},
			},
		}

		paths["/"+rt+"/{id}/$expunge"] = map[string]any{
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Physically expunge %s/{id} versions or deleted state ($expunge)", rt),
				"operationId": "instanceExpunge" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome summarizing expunged records"},
				},
			},
		}

		paths["/"+rt+"/$reindex"] = map[string]any{
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Rebuild spidx_* covering search indexes for all active %s resources ($reindex)", rt),
				"operationId": "typeReindex" + rt,
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome summarizing reindexed resources"},
				},
			},
		}

		paths["/"+rt+"/{id}/$reindex"] = map[string]any{
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Rebuild spidx_* covering search indexes for %s/{id} ($reindex)", rt),
				"operationId": "instanceReindex" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "OperationOutcome summarizing reindexed resource"},
				},
			},
		}

		paths["/"+rt+"/$meta"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Type-level summary of profiles, tags, and security labels for %s ($meta)", rt),
				"operationId": "typeMeta" + rt,
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (return.valueMeta)"},
				},
			},
		}

		paths["/"+rt+"/{id}/$meta"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Retrieve profile, tag, and security metadata for %s/{id} ($meta)", rt),
				"operationId": "instanceMeta" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "FHIR Parameters (return.valueMeta)"},
				},
			},
		}

		paths["/"+rt+"/{id}/$meta-add"] = map[string]any{
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Add profile, tag, or security labels to %s/{id} ($meta-add)", rt),
				"operationId": "metaAdd" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated FHIR Parameters (return.valueMeta)"},
				},
			},
		}

		paths["/"+rt+"/{id}/$meta-delete"] = map[string]any{
			"post": map[string]any{
				"tags":        []string{rt},
				"summary":     fmt.Sprintf("Remove profile, tag, or security labels from %s/{id} ($meta-delete)", rt),
				"operationId": "metaDelete" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Updated FHIR Parameters (return.valueMeta)"},
				},
			},
		}

		paths["/"+rt+"/{id}/$provenance"] = map[string]any{
			"get": map[string]any{
				"tags":        []string{rt, "Provenance"},
				"summary":     fmt.Sprintf("Retrieve US Core Provenance lineage Bundle targeting %s/{id} ($provenance)", rt),
				"operationId": "instanceProvenance" + rt,
				"parameters": []map[string]any{
					{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "Searchset Bundle of Provenance resources targeting " + rt + "/{id}"},
				},
			},
		}
	}
}

func addOpenAPILegacyBridgeAndIGPaths(paths map[string]any) {
	paths["/$install-ig"] = map[string]any{
		"post": map[string]any{
			"tags":        []string{"ImplementationGuide", "System"},
			"summary":     "Install one or more HL7 FHIR R4 NPM (.tgz) Implementation Guide packages ($install-ig)",
			"operationId": "systemInstallIG",
			"parameters": []map[string]any{
				{"name": "loadExamples", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
				{"name": "reindex", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
				{"name": "persist", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
			},
			"responses": map[string]any{
				"200": map[string]any{"description": "FHIR Parameters summarizing installed IG packages, artifact counts, persisted resources, and reindexed resources"},
			},
		},
	}

	paths["/$load-ig"] = map[string]any{
		"post": map[string]any{
			"tags":        []string{"ImplementationGuide", "System"},
			"summary":     "Alias for $install-ig to install HL7 FHIR R4 NPM (.tgz) Implementation Guide packages ($load-ig)",
			"operationId": "systemLoadIG",
			"responses": map[string]any{
				"200": map[string]any{"description": "FHIR Parameters summarizing installed IG packages"},
			},
		},
	}

	paths["/$igs"] = map[string]any{
		"get": map[string]any{
			"tags":        []string{"ImplementationGuide", "System"},
			"summary":     "List installed HL7 FHIR R4 Implementation Guide packages and registered conformance artifact counts ($igs)",
			"operationId": "systemListIGs",
			"responses": map[string]any{
				"200": map[string]any{"description": "FHIR Parameters listing installed IG packages"},
			},
		},
	}

	paths["/$ingest-hl7v2"] = map[string]any{
		"post": map[string]any{
			"tags":        []string{"HL7v2", "System"},
			"summary":     "Ingest an HL7 v2.x ER7 message (ADT, ORU, VXU, ORM) into atomic FHIR R4 resources and return an AA/AE/AR ACK ($ingest-hl7v2)",
			"operationId": "systemIngestHL7v2",
			"responses": map[string]any{
				"200": map[string]any{"description": "FHIR Parameters containing AA ACK and persisted transaction Bundle (or raw x-application/hl7-v2+er7 ACK)"},
				"400": map[string]any{"description": "Malformed ER7 or unsupported message type with MSA|AR| NACK"},
				"413": map[string]any{"description": "HL7 v2 payload exceeds maximum size limit"},
			},
		},
	}

	paths["/$import-ccda"] = map[string]any{
		"post": map[string]any{
			"tags":        []string{"CCDA", "System"},
			"summary":     "Import and convert an XXE-hardened HL7 C-CDA R2.1 CCD XML document into FHIR R4 resources ($import-ccda)",
			"operationId": "systemImportCCDA",
			"parameters": []map[string]any{
				{"name": "persist", "in": "query", "required": false, "schema": map[string]any{"type": "boolean"}},
				{"name": "mode", "in": "query", "required": false, "schema": map[string]any{"type": "string", "enum": []string{"transaction", "document"}}},
			},
			"responses": map[string]any{
				"200": map[string]any{"description": "Committed transaction-response Bundle (or non-persisted document Bundle when persist=false)"},
				"400": map[string]any{"description": "Invalid C-CDA XML or rejected DOCTYPE/ENTITY XXE payload"},
				"413": map[string]any{"description": "C-CDA payload exceeds maximum size limit"},
			},
		},
	}

	paths["/Patient/$ccda"] = map[string]any{
		"get": map[string]any{
			"tags":        []string{"Patient", "CCDA"},
			"summary":     "Export a patient's FHIR R4 compartment as an HL7 C-CDA R2.1 Continuity of Care Document ($ccda)",
			"operationId": "patientTypeCCDAGet",
			"parameters": []map[string]any{
				{"name": "patient", "in": "query", "required": true, "schema": map[string]any{"type": "string"}},
			},
			"responses": map[string]any{
				"200": map[string]any{"description": "HL7 C-CDA R2.1 CCD XML (application/cda+xml) or FHIR Parameters wrapping DocumentReference"},
				"400": map[string]any{"description": "Missing patient identifier"},
				"404": map[string]any{"description": "Patient not found"},
			},
		},
		"post": map[string]any{
			"tags":        []string{"Patient", "CCDA"},
			"summary":     "Export a patient's FHIR R4 compartment as an HL7 C-CDA R2.1 Continuity of Care Document via POST Parameters ($ccda)",
			"operationId": "patientTypeCCDAPost",
			"responses": map[string]any{
				"200": map[string]any{"description": "HL7 C-CDA R2.1 CCD XML (application/cda+xml) or FHIR Parameters wrapping DocumentReference"},
				"400": map[string]any{"description": "Missing patient identifier"},
				"404": map[string]any{"description": "Patient not found"},
			},
		},
	}

	paths["/Patient/{id}/$ccda"] = map[string]any{
		"get": map[string]any{
			"tags":        []string{"Patient", "CCDA"},
			"summary":     "Export Patient/{id} FHIR R4 compartment as an HL7 C-CDA R2.1 Continuity of Care Document ($ccda)",
			"operationId": "patientInstanceCCDAGet",
			"parameters": []map[string]any{
				{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
			},
			"responses": map[string]any{
				"200": map[string]any{"description": "HL7 C-CDA R2.1 CCD XML (application/cda+xml) or FHIR Parameters wrapping DocumentReference"},
				"404": map[string]any{"description": "Patient not found"},
			},
		},
		"post": map[string]any{
			"tags":        []string{"Patient", "CCDA"},
			"summary":     "Export Patient/{id} FHIR R4 compartment as an HL7 C-CDA R2.1 Continuity of Care Document via POST Parameters ($ccda)",
			"operationId": "patientInstanceCCDAPost",
			"parameters": []map[string]any{
				{"name": "id", "in": "path", "required": true, "schema": map[string]any{"type": "string"}},
			},
			"responses": map[string]any{
				"200": map[string]any{"description": "HL7 C-CDA R2.1 CCD XML (application/cda+xml) or FHIR Parameters wrapping DocumentReference"},
				"404": map[string]any{"description": "Patient not found"},
			},
		},
	}
}
