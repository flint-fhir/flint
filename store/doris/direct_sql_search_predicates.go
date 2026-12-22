package doris

import (
	"context"
	"fmt"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/flint-fhir/flint/store"
)

func appendUniqueString(dst []string, vals ...string) []string {
	for _, v := range vals {
		if v == "" || slices.Contains(dst, v) {
			continue
		}
		dst = append(dst, v)
	}
	return dst
}

func mergeSearchFilterValues(multi map[string][]string, single map[string]string) map[string][]string {
	if len(multi) == 0 && len(single) == 0 {
		return nil
	}
	out := make(map[string][]string, len(multi)+len(single))
	for k, vals := range multi {
		for _, v := range vals {
			if v != "" {
				out[k] = appendUniqueString(out[k], v)
			}
		}
	}
	for k, v := range single {
		if v != "" {
			out[k] = appendUniqueString(out[k], v)
		}
	}
	return out
}

func approximateDateBounds(low, high time.Time) (time.Time, time.Time) {
	effHigh := high
	if !effHigh.After(low) {
		effHigh = low
	}
	span := effHigh.Sub(low)
	distFromNow := time.Since(low).Abs()
	margin := max(span/10, distFromNow/10, 30*24*time.Hour)
	return low.Add(-margin), effHigh.Add(margin)
}

func buildDorisTimestampCondition(colExpr string, op store.DateOp) (string, []any) {
	low := op.Value.UTC()
	high := op.High.UTC()
	if high.IsZero() && low.Hour() == 0 && low.Minute() == 0 && low.Second() == 0 && low.Nanosecond() == 0 {
		high = low.Add(24 * time.Hour)
	}
	switch op.Prefix {
	case "lt", "eb":
		return colExpr + " < ?", []any{low}
	case "le":
		if high.After(low) {
			return colExpr + " < ?", []any{high}
		}
		return colExpr + " <= ?", []any{low}
	case "gt", "sa":
		if high.After(low) {
			return colExpr + " >= ?", []any{high}
		}
		return colExpr + " > ?", []any{low}
	case "ge":
		return colExpr + " >= ?", []any{low}
	case "ne":
		if high.After(low) {
			return fmt.Sprintf("(%s < ? OR %s >= ?)", colExpr, colExpr), []any{low, high}
		}
		return colExpr + " != ?", []any{low}
	case "ap":
		apLow, apHigh := approximateDateBounds(low, high)
		return fmt.Sprintf("(%s >= ? AND %s <= ?)", colExpr, colExpr), []any{apLow, apHigh}
	default: // "", "eq"
		if high.After(low) {
			return fmt.Sprintf("(%s >= ? AND %s < ?)", colExpr, colExpr), []any{low, high}
		}
		return colExpr + " = ?", []any{low}
	}
}

func appendDorisOfTypeTokenCondition(conds []string, args []any, spKey, rawVal string) ([]string, []any) {
	var orParts []string
	var orArgs []any
	for item := range strings.SplitSeq(rawVal, ",") {
		item = strings.TrimSpace(item)
		if item == "" {
			continue
		}
		parts := strings.SplitN(item, "|", 3)
		if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
			return conds, args
		}
		orParts = append(orParts, "array_contains(code_tokens, ?)")
		orArgs = append(orArgs, spKey+"="+parts[0]+"|"+parts[1]+"|"+parts[2])
	}
	if len(orParts) > 0 {
		conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
		args = append(args, orArgs...)
	}
	return conds, args
}

func dorisTokenCandidatesForItem(spName, item string) ([]string, bool) {
	isEnum := store.IsEnumTokenParam(spName)
	if sys, code, hasPipe := strings.Cut(item, "|"); hasPipe {
		// System-only queries ("sys|") are not indexed as bare system tokens; let Go evaluate them.
		if code == "" {
			return nil, false
		}
		codes := appendUniqueString(nil, code)
		if isEnum {
			normVal := strings.ToLower(strings.ReplaceAll(code, "_", "-"))
			upperVal := strings.ToUpper(strings.ReplaceAll(code, "-", "_"))
			codes = appendUniqueString(codes, normVal, upperVal)
		}
		var out []string
		for _, c := range codes {
			if sys != "" {
				out = appendUniqueString(out, spName+"="+sys+"|"+c)
			}
			// Include bare token form to preserve enum system-optional fallback semantics.
			if sys == "" || isEnum {
				out = appendUniqueString(out, spName+"=|"+c)
			}
		}
		return out, true
	}

	vals := appendUniqueString(nil, item, strings.ToLower(item), strings.ToUpper(item))
	if isEnum {
		normVal := strings.ToLower(strings.ReplaceAll(item, "_", "-"))
		upperVal := strings.ToUpper(strings.ReplaceAll(item, "-", "_"))
		vals = appendUniqueString(vals, normVal, upperVal)
	}
	out := make([]string, 0, len(vals))
	for _, v := range vals {
		out = appendUniqueString(out, spName+"=|"+v)
	}
	return out, true
}

func appendDorisTokenConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.TokenFilters, params.Tokens)
	for _, spKey := range slices.Sorted(maps.Keys(merged)) {
		if strings.HasSuffix(spKey, ":of-type") {
			for _, rawVal := range merged[spKey] {
				conds, args = appendDorisOfTypeTokenCondition(conds, args, spKey, rawVal)
			}
			continue
		}
		if strings.Contains(spKey, ":") {
			continue
		}
		for _, rawVal := range merged[spKey] {
			var orParts []string
			var orArgs []any
			canPush := true
			for item := range strings.SplitSeq(rawVal, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				cands, ok := dorisTokenCandidatesForItem(spKey, item)
				if !ok {
					canPush = false
					break
				}
				for _, tok := range cands {
					orParts = append(orParts, "array_contains(code_tokens, ?)")
					orArgs = append(orArgs, tok)
				}
			}
			if canPush && len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

func appendDorisReferenceConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.ReferenceFilters, params.References)
	for _, spName := range slices.Sorted(maps.Keys(merged)) {
		if strings.ContainsAny(spName, ":.") {
			continue
		}
		for _, rawRef := range merged[spName] {
			var orParts []string
			var orArgs []any
			for item := range strings.SplitSeq(rawRef, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				orParts = append(orParts, "array_contains(reference_tokens, ?)")
				orArgs = append(orArgs, spName+"="+item)
				if slash := strings.LastIndexByte(item, '/'); slash != -1 {
					orParts = append(orParts, "array_contains(reference_tokens, ?)")
					orArgs = append(orArgs, spName+"="+item[slash+1:])
				}
			}
			if len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

func appendDorisURIConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.URIFilters, params.URIs)
	for _, spName := range slices.Sorted(maps.Keys(merged)) {
		if strings.Contains(spName, ":") {
			continue
		}
		for _, rawURI := range merged[spName] {
			var orParts []string
			var orArgs []any
			for item := range strings.SplitSeq(rawURI, ",") {
				want := strings.TrimSpace(item)
				if want == "" {
					continue
				}
				orParts = append(orParts, "array_contains(uri_tokens, ?)")
				orArgs = append(orArgs, spName+"="+want)
			}
			if len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

func appendDorisExactStringConditions(conds []string, args []any, params store.SearchParams) ([]string, []any) {
	merged := mergeSearchFilterValues(params.StringFilters, params.Strings)
	for _, spKey := range slices.Sorted(maps.Keys(merged)) {
		if !strings.HasSuffix(spKey, ":exact") {
			continue
		}
		baseName := strings.TrimSuffix(spKey, ":exact")
		if strings.Contains(baseName, ":") {
			continue
		}
		for _, rawStr := range merged[spKey] {
			var orParts []string
			var orArgs []any
			for _, item := range store.SplitSearchORValues(rawStr) {
				needle := strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(item)))
				if needle == "" {
					continue
				}
				orParts = append(orParts, "array_contains(string_tokens, ?)")
				orArgs = append(orArgs, baseName+"="+needle)
			}
			if len(orParts) > 0 {
				conds = append(conds, "("+strings.Join(orParts, " OR ")+")")
				args = append(args, orArgs...)
			}
		}
	}
	return conds, args
}

type searchTableTarget struct {
	tableName string
	resType   string // non-empty for single core table
	resTypes  []string
	isCore    bool
}

func resolveSearchTableTargets(resType string, resTypes []string) []searchTableTarget {
	if resType != "" {
		tbl, isCore := ResolveTableForResourceType(resType)
		rtOverride := ""
		if isCore {
			rtOverride = resType
		}
		return []searchTableTarget{{
			tableName: tbl,
			resType:   rtOverride,
			resTypes:  []string{resType},
			isCore:    isCore,
		}}
	}
	if len(resTypes) > 0 {
		var targets []searchTableTarget
		seenCore := make(map[string]bool)
		var rareTypes []string
		for _, rt := range resTypes {
			if rt == "" {
				continue
			}
			tbl, isCore := ResolveTableForResourceType(rt)
			if isCore {
				if !seenCore[tbl] {
					seenCore[tbl] = true
					targets = append(targets, searchTableTarget{
						tableName: tbl,
						resType:   rt,
						resTypes:  []string{rt},
						isCore:    true,
					})
				}
			} else {
				rareTypes = append(rareTypes, rt)
			}
		}
		if len(rareTypes) > 0 {
			targets = append(targets, searchTableTarget{
				tableName: "fhir_resource_index",
				resTypes:  rareTypes,
				isCore:    false,
			})
		}
		return targets
	}

	targets := make([]searchTableTarget, 0, len(coreTableSpecsOrdered)+1)
	for _, spec := range AllCoreTableSpecs() {
		targets = append(targets, searchTableTarget{
			tableName: spec.TableName,
			resType:   spec.ResType,
			resTypes:  []string{spec.ResType},
			isCore:    true,
		})
	}
	targets = append(targets, searchTableTarget{
		tableName: "fhir_resource_index",
		isCore:    false,
	})
	return targets
}

func buildDirectSearchWhereSQL(isCore bool, resTypes []string, params store.SearchParams) (string, []any) {
	conds := []string{"tenant_id = ?", "is_deleted = FALSE", "record_status != 'MERGED_OUT'"}
	args := []any{params.TenantID}

	if !isCore {
		if len(resTypes) == 1 {
			conds = append(conds, "res_type = ?")
			args = append(args, resTypes[0])
		} else if len(resTypes) > 1 {
			ph := make([]string, len(resTypes))
			for i, rt := range resTypes {
				ph[i] = "?"
				args = append(args, rt)
			}
			conds = append(conds, "res_type IN ("+strings.Join(ph, ", ")+")")
		}
	}

	if params.ID != "" {
		var ids []string
		for part := range strings.SplitSeq(params.ID, ",") {
			cleaned := strings.TrimSpace(part)
			if slash := strings.LastIndexByte(cleaned, '/'); slash != -1 {
				cleaned = cleaned[slash+1:]
			}
			if cleaned != "" {
				ids = append(ids, cleaned)
			}
		}
		if len(ids) == 1 {
			conds = append(conds, "res_id = ?")
			args = append(args, ids[0])
		} else if len(ids) > 1 {
			ph := make([]string, len(ids))
			for i, id := range ids {
				ph[i] = "?"
				args = append(args, id)
			}
			conds = append(conds, "res_id IN ("+strings.Join(ph, ", ")+")")
		}
	}

	for _, op := range params.LastUpdated {
		c, cArgs := buildDorisTimestampCondition("last_updated", op)
		conds = append(conds, c)
		args = append(args, cArgs...)
	}

	conds, args = appendDorisTokenConditions(conds, args, params)
	conds, args = appendDorisReferenceConditions(conds, args, params)
	conds, args = appendDorisURIConditions(conds, args, params)
	conds, args = appendDorisExactStringConditions(conds, args, params)

	return strings.Join(conds, " AND "), args
}

func extractPatientTargetID(rawRef string, allowUnqualified bool) (string, bool) {
	trimmed := strings.TrimSpace(rawRef)
	if trimmed == "" || strings.Contains(trimmed, ",") {
		return "", false
	}
	if slash := strings.LastIndexByte(trimmed, '/'); slash != -1 {
		prefix := strings.TrimSpace(trimmed[:slash])
		if !strings.EqualFold(prefix, "Patient") {
			return "", false
		}
		trimmed = strings.TrimSpace(trimmed[slash+1:])
	} else if !allowUnqualified {
		return "", false
	}
	if trimmed == "" {
		return "", false
	}
	return trimmed, true
}

func (s *Store) resolvePatientBucketIDsSQL(ctx context.Context, tenantID, rawRef string, allowUnqualified bool) []string {
	targetID, ok := extractPatientTargetID(rawRef, allowUnqualified)
	if !ok {
		return nil
	}
	ids := []string{targetID}
	patTbl, err := s.tenantTableRef(ctx, tenantID, "fhir_patient")
	if err != nil {
		return ids
	}
	q := fmt.Sprintf(
		`SELECT patient_id, res_id FROM %s WHERE tenant_id = ? AND (res_id = ? OR patient_id = ?) AND record_status != 'MERGED_OUT' ORDER BY publication_generation DESC, res_version DESC LIMIT 1`,
		patTbl,
	)
	rows, err := s.queryDorisSQL(ctx, q, tenantID, targetID, targetID)
	if err != nil {
		return ids
	}
	defer func() { _ = rows.Close() }()
	if rows.Next() {
		var apid, resID string
		if err := rows.Scan(&apid, &resID); err == nil {
			ids = appendUniqueString(ids, strings.TrimSpace(apid), strings.TrimSpace(resID))
		}
	}
	_ = rows.Err()
	return ids
}

func firstSinglePatientRefParam(params store.SearchParams) (string, bool) {
	merged := mergeSearchFilterValues(params.ReferenceFilters, params.References)
	if vals := merged["patient"]; len(vals) == 1 {
		if _, ok := extractPatientTargetID(vals[0], true); ok {
			return vals[0], true
		}
	}
	if vals := merged["subject"]; len(vals) == 1 {
		if _, ok := extractPatientTargetID(vals[0], false); ok {
			return vals[0], false
		}
	}
	return "", false
}

func collectDateOps(params store.SearchParams, spName string) []store.DateOp {
	var ops []store.DateOp
	if op, ok := params.Dates[spName]; ok {
		ops = append(ops, op)
	}
	ops = append(ops, params.DateFilters[spName]...)
	return ops
}

func collectQuantityOps(params store.SearchParams, spName string) []store.QuantityOp {
	var ops []store.QuantityOp
	if op, ok := params.Quantities[spName]; ok {
		ops = append(ops, op)
	}
	ops = append(ops, params.QuantityFilters[spName]...)
	return ops
}

func appendDorisTypedSearchPreFilters(conds []string, args []any, tgt searchTableTarget, params store.SearchParams) ([]string, []any) {
	if !tgt.isCore {
		return conds, args
	}
	switch tgt.resType {
	case "Patient":
		for _, op := range collectDateOps(params, "birthdate") {
			low := op.Value.UTC()
			high := op.High.UTC()
			if high.IsZero() || high.Before(low) {
				high = low
			}
			switch op.Prefix {
			case "ge", "gt", "sa":
				conds = append(conds, "birth_date >= ?")
				args = append(args, low.AddDate(0, 0, -1).Format("2006-01-02"))
			case "le", "lt", "eb":
				conds = append(conds, "(birth_date IS NULL OR birth_date <= ?)")
				args = append(args, high.AddDate(0, 0, 1).Format("2006-01-02"))
			case "", "eq":
				conds = append(conds, "(birth_date >= ? AND birth_date <= ?)")
				args = append(args, low.AddDate(0, 0, -1).Format("2006-01-02"), high.AddDate(0, 0, 1).Format("2006-01-02"))
			}
		}
	case "Observation":
		for _, op := range collectDateOps(params, "date") {
			low := op.Value.UTC()
			high := op.High.UTC()
			if high.IsZero() && low.Hour() == 0 && low.Minute() == 0 && low.Second() == 0 && low.Nanosecond() == 0 {
				high = low.Add(24 * time.Hour)
			} else if high.IsZero() || high.Before(low) {
				high = low
			}
			lowBound := low.Add(-time.Second)
			highBound := high.Add(time.Second)
			switch op.Prefix {
			case "lt", "eb":
				conds = append(conds, "(effective_start IS NULL OR COALESCE(effective_end, effective_start) < ?)")
				args = append(args, low.Add(time.Second))
			case "le":
				conds = append(conds, "(effective_start IS NULL OR effective_start <= ?)")
				args = append(args, highBound)
			case "ge", "gt", "sa":
				conds = append(conds, "(effective_start IS NULL OR COALESCE(effective_end, effective_start) >= ?)")
				args = append(args, lowBound)
			case "", "eq":
				conds = append(conds, "(effective_start IS NULL OR (effective_start >= ? AND COALESCE(effective_end, effective_start) <= ?))")
				args = append(args, lowBound, highBound)
			}
		}
		for _, op := range collectQuantityOps(params, "value-quantity") {
			// Skip numeric pruning when units are specified so cross-unit UCUM conversion stays lossless.
			if op.System != "" || op.Code != "" {
				continue
			}
			eps := math.Abs(op.Value)*1e-6 + 1e-6
			switch op.Prefix {
			case "ge", "gt", "sa":
				conds = append(conds, "(value_quantity IS NULL OR value_quantity >= ?)")
				args = append(args, op.Value-eps)
			case "le", "lt", "eb":
				conds = append(conds, "(value_quantity IS NULL OR value_quantity <= ?)")
				args = append(args, op.Value+eps)
			case "", "eq":
				margin := math.Abs(op.Value)*0.05 + 1e-3
				conds = append(conds, "(value_quantity IS NULL OR (value_quantity >= ? AND value_quantity <= ?))")
				args = append(args, op.Value-margin, op.Value+margin)
			}
		}
	}
	return conds, args
}

func (s *Store) buildDirectSearchWhereForTargetSQL(ctx context.Context, tgt searchTableTarget, params store.SearchParams) (string, []any) {
	baseSQL, args := buildDirectSearchWhereSQL(tgt.isCore, tgt.resTypes, params)
	conds := []string{baseSQL}

	// Push HASH(patient_id) bucket pruning when scoped to a single Patient or Patient compartment.
	canPrunePatientBucket := false
	rawPatRef := ""
	allowUnqualified := false
	if params.CompartmentType == "Patient" && params.CompartmentID != "" {
		if tgt.isCore && IsPatientScopedCore(tgt.resType) && tgt.resType != "Patient" {
			canPrunePatientBucket = true
			rawPatRef = params.CompartmentID
			allowUnqualified = true
		} else if tgt.tableName == "fhir_resource_index" && len(tgt.resTypes) > 0 && !slices.Contains(tgt.resTypes, "Provenance") {
			canPrunePatientBucket = true
			rawPatRef = params.CompartmentID
			allowUnqualified = true
		}
	} else if (tgt.isCore && IsPatientScopedCore(tgt.resType) && tgt.resType != "Patient") || tgt.tableName == "fhir_resource_index" {
		if ref, unqual := firstSinglePatientRefParam(params); ref != "" {
			canPrunePatientBucket = true
			rawPatRef = ref
			allowUnqualified = unqual
		}
	}
	if canPrunePatientBucket {
		bucketIDs := s.resolvePatientBucketIDsSQL(ctx, params.TenantID, rawPatRef, allowUnqualified)
		if len(bucketIDs) == 1 {
			conds = append(conds, "patient_id = ?")
			args = append(args, bucketIDs[0])
		} else if len(bucketIDs) > 1 {
			ph := make([]string, len(bucketIDs))
			for i, bid := range bucketIDs {
				ph[i] = "?"
				args = append(args, bid)
			}
			conds = append(conds, "patient_id IN ("+strings.Join(ph, ", ")+")")
		}
	}

	conds, args = appendDorisTypedSearchPreFilters(conds, args, tgt, params)
	return strings.Join(conds, " AND "), args
}

func buildDirectSearchOrderBySQL(sorts []store.SortSpec) (string, bool) {
	if len(sorts) == 0 {
		return "last_updated DESC, res_id ASC", true
	}
	parts := make([]string, 0, len(sorts)+2)
	hasLastUpdated := false
	hasResID := false
	for _, s := range sorts {
		dir := "ASC"
		if s.Desc {
			dir = "DESC"
		}
		switch s.Param {
		case "_lastUpdated":
			parts = append(parts, "last_updated "+dir)
			hasLastUpdated = true
		case "_id":
			parts = append(parts, "res_id "+dir)
			hasResID = true
		default:
			return "", false
		}
	}
	if !hasLastUpdated {
		parts = append(parts, "last_updated DESC")
	}
	if !hasResID {
		parts = append(parts, "res_id ASC")
	}
	return strings.Join(parts, ", "), true
}

func canPushFullSearchAndPaginationSQL(targets []searchTableTarget, params store.SearchParams) (string, bool) {
	if len(targets) != 1 {
		return "", false
	}
	if params.CompartmentType != "" || params.CompartmentID != "" {
		return "", false
	}
	if len(params.Dates) > 0 || len(params.DateFilters) > 0 ||
		len(params.Quantities) > 0 || len(params.QuantityFilters) > 0 ||
		len(params.Missing) > 0 || len(params.Chained) > 0 || len(params.Has) > 0 ||
		len(params.List) > 0 || len(params.Content) > 0 || len(params.Text) > 0 || len(params.Filters) > 0 ||
		len(params.CompositeTokenQuantities) > 0 || len(params.CompositeTokenTokens) > 0 ||
		len(params.CompositeTokenDates) > 0 || len(params.CompositeTokenStrings) > 0 {
		return "", false
	}

	strMerged := mergeSearchFilterValues(params.StringFilters, params.Strings)
	for spKey, vals := range strMerged {
		if !strings.HasSuffix(spKey, ":exact") {
			return "", false
		}
		baseName := strings.TrimSuffix(spKey, ":exact")
		if strings.Contains(baseName, ":") {
			return "", false
		}
		for _, rawStr := range vals {
			hasItem := false
			for _, item := range store.SplitSearchORValues(rawStr) {
				if strings.ToLower(strings.TrimSpace(store.UnescapeFHIRSearchString(item))) != "" {
					hasItem = true
					break
				}
			}
			if !hasItem {
				return "", false
			}
		}
	}

	tokMerged := mergeSearchFilterValues(params.TokenFilters, params.Tokens)
	for spKey, vals := range tokMerged {
		if strings.HasSuffix(spKey, ":of-type") {
			if strings.Contains(strings.TrimSuffix(spKey, ":of-type"), ":") {
				return "", false
			}
			for _, rawVal := range vals {
				hasItem := false
				for item := range strings.SplitSeq(rawVal, ",") {
					item = strings.TrimSpace(item)
					if item == "" {
						continue
					}
					parts := strings.SplitN(item, "|", 3)
					if len(parts) != 3 || parts[0] == "" || parts[1] == "" || parts[2] == "" {
						return "", false
					}
					hasItem = true
				}
				if !hasItem {
					return "", false
				}
			}
			continue
		}
		if strings.Contains(spKey, ":") {
			return "", false
		}
		for _, rawVal := range vals {
			hasItem := false
			for item := range strings.SplitSeq(rawVal, ",") {
				item = strings.TrimSpace(item)
				if item == "" {
					continue
				}
				// Bare tokens in Go use case-insensitive EqualFold; only push exact pipe-qualified
				// tokens or lowercase/enum items directly to SQL pagination.
				if _, code, hasPipe := strings.Cut(item, "|"); hasPipe {
					if code == "" {
						return "", false
					}
				} else if item != strings.ToLower(item) && !store.IsEnumTokenParam(spKey) {
					return "", false
				}
				if _, ok := dorisTokenCandidatesForItem(spKey, item); !ok {
					return "", false
				}
				hasItem = true
			}
			if !hasItem {
				return "", false
			}
		}
	}

	refMerged := mergeSearchFilterValues(params.ReferenceFilters, params.References)
	for spName, vals := range refMerged {
		if strings.ContainsAny(spName, ":.") {
			return "", false
		}
		for _, rawRef := range vals {
			hasItem := false
			for item := range strings.SplitSeq(rawRef, ",") {
				if strings.TrimSpace(item) != "" {
					hasItem = true
					break
				}
			}
			if !hasItem {
				return "", false
			}
		}
	}

	uriMerged := mergeSearchFilterValues(params.URIFilters, params.URIs)
	for spName, vals := range uriMerged {
		if strings.Contains(spName, ":") {
			return "", false
		}
		for _, rawURI := range vals {
			hasItem := false
			for item := range strings.SplitSeq(rawURI, ",") {
				if strings.TrimSpace(item) != "" {
					hasItem = true
					break
				}
			}
			if !hasItem {
				return "", false
			}
		}
	}

	return buildDirectSearchOrderBySQL(params.Sort)
}
