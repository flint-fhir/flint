package postgres

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var sqlPlaceholderRe = regexp.MustCompile(`\$(\d+)`)

func assertBindArgsMatchPlaceholders(t *testing.T, params SearchParams) {
	t.Helper()

	b := &searchQueryBuilder{
		args: []any{params.TenantID, params.ResType},
	}
	b.appendCompartmentFilter(params)
	b.appendStringFilters(params)
	b.appendTokenFilters(params)
	b.appendDateFilters(params)
	b.appendQuantityFilters(params)
	b.appendReferenceFilters(params)
	b.appendURIFilters(params)
	b.appendChainedFilters(params)
	b.appendHasFilters(params)
	b.appendListFilters(params)
	b.appendCompositeFilters(params)
	b.appendMetaFilters(params)

	countSQL := fmt.Sprintf(
		"SELECT COUNT(DISTINCT (r.res_type, r.res_id)) FROM fhir_resource r %s WHERE r.tenant_id = $1 AND r.res_type = $2 AND r.is_deleted = FALSE%s",
		strings.Join(b.joins, "\n"),
		b.whereExtraBuf.String(),
	)

	seen := make(map[int]bool, len(b.args))
	for _, match := range sqlPlaceholderRe.FindAllStringSubmatch(countSQL, -1) {
		n, err := strconv.Atoi(match[1])
		if err != nil {
			t.Fatalf("parse placeholder %q: %v", match[0], err)
		}
		if n < 1 || n > len(b.args) {
			t.Fatalf("placeholder $%d out of range for %d bind args\nSQL: %s\nargs: %#v", n, len(b.args), countSQL, b.args)
		}
		seen[n] = true
	}

	for i := 1; i <= len(b.args); i++ {
		if !seen[i] {
			t.Fatalf("orphaned bind arg $%d (%#v) not referenced in SQL (got %d args)\nSQL: %s", i, b.args[i-1], len(b.args), countSQL)
		}
	}
}

func TestSearchQueryBuilder_NoOrphanedBindArgs(t *testing.T) {
	cases := []struct {
		name   string
		params SearchParams
	}{
		{
			name: "empty string filter",
			params: SearchParams{
				TenantID:      "t1",
				ResType:       "Patient",
				StringFilters: map[string][]string{"family": {"", ","}},
			},
		},
		{
			name: "empty text modifier string filter",
			params: SearchParams{
				TenantID:      "t1",
				ResType:       "Observation",
				StringFilters: map[string][]string{"code:text": {""}},
			},
		},
		{
			name: "empty token filter",
			params: SearchParams{
				TenantID:     "t1",
				ResType:      "Patient",
				TokenFilters: map[string][]string{"identifier": {""}, "status": {" , "}},
			},
		},
		{
			name: "malformed of-type token filter",
			params: SearchParams{
				TenantID:     "t1",
				ResType:      "Patient",
				TokenFilters: map[string][]string{"identifier:of-type": {"invalid-no-pipes"}},
			},
		},
		{
			name: "empty reference filter",
			params: SearchParams{
				TenantID:         "t1",
				ResType:          "Observation",
				ReferenceFilters: map[string][]string{"subject": {""}},
			},
		},
		{
			name: "empty reference identifier modifier filter",
			params: SearchParams{
				TenantID:         "t1",
				ResType:          "Observation",
				ReferenceFilters: map[string][]string{"subject:identifier": {""}},
			},
		},
		{
			name: "empty uri filter",
			params: SearchParams{
				TenantID:   "t1",
				ResType:    "ValueSet",
				URIFilters: map[string][]string{"url": {""}},
			},
		},
		{
			name: "empty chained token filter",
			params: SearchParams{
				TenantID: "t1",
				ResType:  "Observation",
				Chained: []ChainedParam{
					{
						Hops:        []ChainedHop{{RefParam: "patient", TargetType: "Patient"}},
						TargetParam: "identifier",
						ParamType:   "token",
						Value:       " , ",
					},
				},
			},
		},
		{
			name: "empty chained of-type token filter",
			params: SearchParams{
				TenantID: "t1",
				ResType:  "Observation",
				Chained: []ChainedParam{
					{
						Hops:           []ChainedHop{{RefParam: "patient", TargetType: "Patient"}},
						TargetParam:    "identifier",
						TargetModifier: "of-type",
						ParamType:      "token",
						Value:          "invalid-no-pipes",
					},
				},
			},
		},
		{
			name: "empty chained reference filter",
			params: SearchParams{
				TenantID: "t1",
				ResType:  "Observation",
				Chained: []ChainedParam{
					{
						Hops:        []ChainedHop{{RefParam: "patient", TargetType: "Patient"}},
						TargetParam: "organization",
						ParamType:   "reference",
						Value:       "",
					},
				},
			},
		},
		{
			name: "empty chained uri filter",
			params: SearchParams{
				TenantID: "t1",
				ResType:  "Observation",
				Chained: []ChainedParam{
					{
						Hops:        []ChainedHop{{RefParam: "patient", TargetType: "Patient"}},
						TargetParam: "url",
						ParamType:   "uri",
						Value:       " , ",
					},
				},
			},
		},
		{
			name: "empty chained string filter",
			params: SearchParams{
				TenantID: "t1",
				ResType:  "Observation",
				Chained: []ChainedParam{
					{
						Hops:        []ChainedHop{{RefParam: "patient", TargetType: "Patient"}},
						TargetParam: "family",
						ParamType:   "string",
						Value:       "",
					},
				},
			},
		},
		{
			name: "empty chained text string filter",
			params: SearchParams{
				TenantID: "t1",
				ResType:  "Observation",
				Chained: []ChainedParam{
					{
						Hops:           []ChainedHop{{RefParam: "patient", TargetType: "Patient"}},
						TargetParam:    "code",
						TargetModifier: "text",
						ParamType:      "string",
						Value:          " , ",
					},
				},
			},
		},
		{
			name: "combined empty and valid filters keep contiguous placeholders",
			params: SearchParams{
				TenantID: "t1",
				ResType:  "Patient",
				StringFilters: map[string][]string{
					"family":    {"", "smith"},
					"code:text": {""},
				},
				TokenFilters: map[string][]string{
					"identifier:of-type": {"bad"},
					"status":             {"active"},
				},
				ReferenceFilters: map[string][]string{
					"organization":            {""},
					"organization:identifier": {" , "},
				},
				URIFilters: map[string][]string{
					"url": {""},
				},
				Chained: []ChainedParam{
					{
						Hops:        []ChainedHop{{RefParam: "organization", TargetType: "Organization"}},
						TargetParam: "name",
						ParamType:   "string",
						Value:       "",
					},
				},
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assertBindArgsMatchPlaceholders(t, tc.params)
		})
	}
}
