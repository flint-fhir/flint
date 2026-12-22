package postgres

import (
	"context"
	"database/sql"
	"fmt"
	"net/url"
	"strings"
	"unicode"

	"github.com/lib/pq"
)

// ResourceGraph executes a FHIR R4 Resource/$graph traversal starting at (ResourceType, ResourceID)
// and following forward and reverse GraphDefinition links across spidx_reference and search indexes.
func (s *Store) ResourceGraph(ctx context.Context, params ResourceGraphParams) (*SearchResults, error) {
	links := params.Links
	if len(links) == 0 {
		links = DefaultGraphLinksForResource(params.ResourceType)
	}

	var out *SearchResults
	err := s.withTenantTx(ctx, params.TenantID, func(tx *sql.Tx) error {
		focalRec, err := s.readResourceWithMetaInTx(ctx, tx, params.TenantID, params.ResourceType, params.ResourceID)
		if err != nil {
			return err
		}

		focalMatch := SearchResult{
			ResType:       focalRec.ResType,
			ResID:         focalRec.ResID,
			ResVersion:    focalRec.ResVersion,
			LastUpdated:   focalRec.LastUpdated,
			ResourceProto: focalRec.ResourceProto,
		}
		seen := map[string]bool{
			focalMatch.ResType + "/" + focalMatch.ResID: true,
		}
		results := []SearchResult{focalMatch}

		if err := s.traverseGraphLinks(ctx, tx, params.TenantID, []SearchResult{focalMatch}, links, seen, &results, 0); err != nil {
			return err
		}

		out = &SearchResults{
			Matches: results,
			Total:   len(results),
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) traverseGraphLinks(
	ctx context.Context,
	tx *sql.Tx,
	tenantID string,
	sources []SearchResult,
	links []GraphLink,
	seen map[string]bool,
	results *[]SearchResult,
	depth int,
) error {
	if depth >= 5 || len(sources) == 0 || len(links) == 0 {
		return nil
	}

	idsByType := make(map[string][]string)
	var sourceTypes []string
	for _, src := range sources {
		if src.ResType == "" || src.ResID == "" {
			continue
		}
		if _, ok := idsByType[src.ResType]; !ok {
			sourceTypes = append(sourceTypes, src.ResType)
		}
		idsByType[src.ResType] = append(idsByType[src.ResType], src.ResID)
	}

	for _, link := range links {
		spNames := mapGraphPathToSpNames(link.Path)
		targets := link.Target
		if len(targets) == 0 {
			targets = []GraphTarget{{}}
		}

		for _, target := range targets {
			var targetMatches []SearchResult
			targetSeen := make(map[string]bool)
			addTargetMatch := func(r SearchResult) {
				key := r.ResType + "/" + r.ResID
				if !targetSeen[key] {
					targetSeen[key] = true
					targetMatches = append(targetMatches, r)
				}
				if !seen[key] {
					seen[key] = true
					*results = append(*results, r)
				}
			}

			rawParams := strings.TrimSpace(target.Params)
			if rawParams == "*={ref}" {
				for _, sType := range sourceTypes {
					sIDs := idsByType[sType]
					query := `
						SELECT DISTINCT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto
						FROM spidx_reference rf
						JOIN fhir_resource r ON r.tenant_id = rf.tenant_id AND r.res_type = rf.res_type AND r.res_id = rf.res_id AND r.is_deleted = FALSE
						WHERE rf.tenant_id = $1 AND rf.target_id = ANY($2) AND (rf.target_type = $3 OR rf.target_type = '')
					`
					qArgs := []any{tenantID, pq.Array(sIDs), sType}
					if target.Type != "" {
						query += " AND r.res_type = $4"
						qArgs = append(qArgs, target.Type)
					}
					query += " ORDER BY r.res_type, r.res_id LIMIT 1000"
					if err := func() error {
						rows, err := tx.QueryContext(ctx, query, qArgs...)
						if err != nil {
							return fmt.Errorf("graph reverse wildcard query: %w", err)
						}
						defer func() { _ = rows.Close() }()
						for rows.Next() {
							var r SearchResult
							if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
								return err
							}
							addTargetMatch(r)
						}
						return rows.Err()
					}(); err != nil {
						return err
					}
				}
			} else if rawParams != "" {
				for _, src := range sources {
					refVal := src.ResType + "/" + src.ResID
					expanded := strings.ReplaceAll(rawParams, "{ref}", refVal)
					if !strings.Contains(expanded, "=") {
						expanded = expanded + "=" + refVal
					}
					q, err := url.ParseQuery(expanded)
					if err != nil {
						continue
					}
					sp := BuildSearchParamsFromQuery(tenantID, target.Type, q)
					sp.Count = MaxSearchCount
					sr, err := s.searchWithExecutor(ctx, tx, sp)
					if err != nil {
						return fmt.Errorf("graph target search (%s?%s): %w", target.Type, expanded, err)
					}
					for _, m := range sr.Matches {
						addTargetMatch(m)
					}
				}
			} else {
				for _, sType := range sourceTypes {
					sIDs := idsByType[sType]
					query := `
						SELECT DISTINCT r.res_type, r.res_id, r.res_version, r.last_updated, r.resource_proto
						FROM spidx_reference rf
						JOIN fhir_resource r ON r.tenant_id = rf.tenant_id AND (r.res_type = rf.target_type OR rf.target_type = '') AND r.res_id = rf.target_id AND r.is_deleted = FALSE
						WHERE rf.tenant_id = $1 AND rf.res_type = $2 AND rf.res_id = ANY($3)
					`
					qArgs := []any{tenantID, sType, pq.Array(sIDs)}
					if len(spNames) > 0 {
						query += fmt.Sprintf(" AND rf.sp_name = ANY($%d)", len(qArgs)+1)
						qArgs = append(qArgs, pq.Array(spNames))
					}
					if target.Type != "" {
						query += fmt.Sprintf(" AND r.res_type = $%d", len(qArgs)+1)
						qArgs = append(qArgs, target.Type)
					}
					query += " ORDER BY r.res_type, r.res_id LIMIT 1000"
					if err := func() error {
						rows, err := tx.QueryContext(ctx, query, qArgs...)
						if err != nil {
							return fmt.Errorf("graph forward reference query: %w", err)
						}
						defer func() { _ = rows.Close() }()
						for rows.Next() {
							var r SearchResult
							if err := rows.Scan(&r.ResType, &r.ResID, &r.ResVersion, &r.LastUpdated, &r.ResourceProto); err != nil {
								return err
							}
							addTargetMatch(r)
						}
						return rows.Err()
					}(); err != nil {
						return err
					}
				}
			}

			if len(target.Link) > 0 && len(targetMatches) > 0 {
				if err := s.traverseGraphLinks(ctx, tx, tenantID, targetMatches, target.Link, seen, results, depth+1); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func mapGraphPathToSpNames(rawPath string) []string {
	p := strings.TrimSpace(rawPath)
	if p == "" || p == "*" {
		return nil
	}
	if dotIdx := strings.IndexByte(p, '.'); dotIdx != -1 {
		first := p[:dotIdx]
		if len(first) > 0 && unicode.IsUpper(rune(first[0])) {
			p = p[dotIdx+1:]
		}
	}
	p = strings.TrimSuffix(p, "[x]")

	switch p {
	case "managingOrganization", "serviceProvider", "custodian", "organization", "service-provider":
		return []string{"organization", "service-provider", "custodian"}
	case "generalPractitioner", "general-practitioner":
		return []string{"general-practitioner", "practitioner"}
	case "participant.individual", "participant.actor", "participant.member", "participant", "practitioner":
		return []string{"practitioner", "participant"}
	case "subject", "patient", "beneficiary":
		return []string{"patient", "subject", "beneficiary"}
	case "encounter", "context":
		return []string{"encounter"}
	case "performer", "performer.actor":
		return []string{"performer", "practitioner"}
	case "location", "location.location":
		return []string{"location"}
	case "result":
		return []string{"result"}
	case "specimen":
		return []string{"specimen"}
	case "basedOn", "based-on":
		return []string{"based-on"}
	case "partOf", "part-of", "partof":
		return []string{"partof", "part-of"}
	case "reasonReference", "reason-reference":
		return []string{"reason-reference"}
	case "medication", "medicationReference":
		return []string{"medication"}
	case "requester":
		return []string{"requester"}
	case "author":
		return []string{"author"}
	case "item", "entry.item", "member", "entity":
		return []string{"item", "member", "entity"}
	default:
		if dotIdx := strings.LastIndexByte(p, '.'); dotIdx != -1 {
			p = p[dotIdx+1:]
		}
		kebab := camelToKebab(p)
		if kebab == p {
			return []string{p}
		}
		return []string{kebab, p}
	}
}

func camelToKebab(s string) string {
	var b strings.Builder
	for i, r := range s {
		if unicode.IsUpper(r) {
			if i > 0 {
				b.WriteByte('-')
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
