package postgres

import (
	"fmt"
	"strings"
)

func (b *searchQueryBuilder) appendCompositeFilters(params SearchParams) {
	// 6d. Composite token$quantity search parameters (code-value-quantity, component-code-value-quantity, combo-code-value-quantity)
	for _, orGroup := range params.CompositeTokenQuantities {
		var orParts []string
		for _, cp := range orGroup {
			switch cp.ParamName {
			case "component-code-value-quantity":
				compKey := "comp-cvq:" + cp.TokenCode
				if cp.TokenSystem != "" {
					compKey = "comp-cvq:" + cp.TokenSystem + "|" + cp.TokenCode
				}
				spIdx := len(b.args) + 1
				b.args = append(b.args, compKey)
				qCond, qArgs := buildQuantityCondition("cq", cp.Quantity, len(b.args))
				b.args = append(b.args, qArgs...)
				orParts = append(orParts, fmt.Sprintf(
					"EXISTS (SELECT 1 FROM spidx_quantity cq WHERE cq.tenant_id = r.tenant_id AND cq.res_type = r.res_type AND cq.res_id = r.res_id AND cq.sp_name = $%d AND %s)",
					spIdx, qCond,
				))
			case "combo-code-value-quantity":
				compKey := "comp-cvq:" + cp.TokenCode
				if cp.TokenSystem != "" {
					compKey = "comp-cvq:" + cp.TokenSystem + "|" + cp.TokenCode
				}
				spCompIdx := len(b.args) + 1
				b.args = append(b.args, compKey)
				qCompCond, qCompArgs := buildQuantityCondition("cq1", cp.Quantity, len(b.args))
				b.args = append(b.args, qCompArgs...)

				var tokCond string
				if cp.TokenSystem != "" {
					tokCond = fmt.Sprintf("(ct.sp_system = $%d AND ct.sp_value = $%d)", len(b.args)+1, len(b.args)+2)
					b.args = append(b.args, cp.TokenSystem, cp.TokenCode)
				} else {
					tokCond = fmt.Sprintf("(ct.sp_value = $%d)", len(b.args)+1)
					b.args = append(b.args, cp.TokenCode)
				}
				qTopCond, qTopArgs := buildQuantityCondition("cq2", cp.Quantity, len(b.args))
				b.args = append(b.args, qTopArgs...)
				orParts = append(orParts, fmt.Sprintf(
					"(EXISTS (SELECT 1 FROM spidx_quantity cq1 WHERE cq1.tenant_id = r.tenant_id AND cq1.res_type = r.res_type AND cq1.res_id = r.res_id AND cq1.sp_name = $%d AND %s) OR EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_quantity cq2 ON cq2.tenant_id = ct.tenant_id AND cq2.res_type = ct.res_type AND cq2.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cq2.sp_name = 'value-quantity' AND %s))",
					spCompIdx, qCompCond, tokCond, qTopCond,
				))
			default: // code-value-quantity
				var tokCond string
				if cp.TokenSystem != "" {
					tokCond = fmt.Sprintf("(ct.sp_system = $%d AND ct.sp_value = $%d)", len(b.args)+1, len(b.args)+2)
					b.args = append(b.args, cp.TokenSystem, cp.TokenCode)
				} else {
					tokCond = fmt.Sprintf("(ct.sp_value = $%d)", len(b.args)+1)
					b.args = append(b.args, cp.TokenCode)
				}
				qCond, qArgs := buildQuantityCondition("cq", cp.Quantity, len(b.args))
				b.args = append(b.args, qArgs...)
				orParts = append(orParts, fmt.Sprintf(
					"EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_quantity cq ON cq.tenant_id = ct.tenant_id AND cq.res_type = ct.res_type AND cq.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cq.sp_name = 'value-quantity' AND %s)",
					tokCond, qCond,
				))
			}
		}
		if len(orParts) > 0 {
			b.whereExtraBuf.WriteString(" AND (")
			b.whereExtraBuf.WriteString(strings.Join(orParts, " OR "))
			b.whereExtraBuf.WriteByte(')')
		}
	}

	// 6e. Composite token$token, token$date, and token$string search parameters
	for _, orGroup := range params.CompositeTokenTokens {
		var orParts []string
		for _, cp := range orGroup {
			buildValTokCond := func(alias string) string {
				if cp.ValueSystem != "" {
					cond := fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", alias, len(b.args)+1, alias, len(b.args)+2)
					b.args = append(b.args, cp.ValueSystem, cp.ValueCode)
					return cond
				}
				cond := fmt.Sprintf("(%s.sp_value = $%d)", alias, len(b.args)+1)
				b.args = append(b.args, cp.ValueCode)
				return cond
			}
			buildCodeTokCond := func(alias string) string {
				if cp.TokenSystem != "" {
					cond := fmt.Sprintf("(%s.sp_system = $%d AND %s.sp_value = $%d)", alias, len(b.args)+1, alias, len(b.args)+2)
					b.args = append(b.args, cp.TokenSystem, cp.TokenCode)
					return cond
				}
				cond := fmt.Sprintf("(%s.sp_value = $%d)", alias, len(b.args)+1)
				b.args = append(b.args, cp.TokenCode)
				return cond
			}
			switch cp.ParamName {
			case "component-code-value-concept":
				compKey := "comp-cvc:" + cp.TokenCode
				if cp.TokenSystem != "" {
					compKey = "comp-cvc:" + cp.TokenSystem + "|" + cp.TokenCode
				}
				spIdx := len(b.args) + 1
				b.args = append(b.args, compKey)
				valCond := buildValTokCond("cvc")
				orParts = append(orParts, fmt.Sprintf(
					"EXISTS (SELECT 1 FROM spidx_token cvc WHERE cvc.tenant_id = r.tenant_id AND cvc.res_type = r.res_type AND cvc.res_id = r.res_id AND cvc.sp_name = $%d AND %s)",
					spIdx, valCond,
				))
			case "combo-code-value-concept":
				compKey := "comp-cvc:" + cp.TokenCode
				if cp.TokenSystem != "" {
					compKey = "comp-cvc:" + cp.TokenSystem + "|" + cp.TokenCode
				}
				spCompIdx := len(b.args) + 1
				b.args = append(b.args, compKey)
				compValCond := buildValTokCond("cvc1")
				codeCond := buildCodeTokCond("ct")
				topValCond := buildValTokCond("cvc2")
				orParts = append(orParts, fmt.Sprintf(
					"(EXISTS (SELECT 1 FROM spidx_token cvc1 WHERE cvc1.tenant_id = r.tenant_id AND cvc1.res_type = r.res_type AND cvc1.res_id = r.res_id AND cvc1.sp_name = $%d AND %s) OR EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_token cvc2 ON cvc2.tenant_id = ct.tenant_id AND cvc2.res_type = ct.res_type AND cvc2.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cvc2.sp_name = 'value-concept' AND %s))",
					spCompIdx, compValCond, codeCond, topValCond,
				))
			default: // code-value-concept
				codeCond := buildCodeTokCond("ct")
				valCond := buildValTokCond("cvc")
				orParts = append(orParts, fmt.Sprintf(
					"EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_token cvc ON cvc.tenant_id = ct.tenant_id AND cvc.res_type = ct.res_type AND cvc.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cvc.sp_name = 'value-concept' AND %s)",
					codeCond, valCond,
				))
			}
		}
		if len(orParts) > 0 {
			b.whereExtraBuf.WriteString(" AND (")
			b.whereExtraBuf.WriteString(strings.Join(orParts, " OR "))
			b.whereExtraBuf.WriteByte(')')
		}
	}

	for _, orGroup := range params.CompositeTokenDates {
		var orParts []string
		for _, cp := range orGroup {
			var tokCond string
			if cp.TokenSystem != "" {
				tokCond = fmt.Sprintf("(ct.sp_system = $%d AND ct.sp_value = $%d)", len(b.args)+1, len(b.args)+2)
				b.args = append(b.args, cp.TokenSystem, cp.TokenCode)
			} else {
				tokCond = fmt.Sprintf("(ct.sp_value = $%d)", len(b.args)+1)
				b.args = append(b.args, cp.TokenCode)
			}
			dCond, dArgs := buildDateCondition("cd", cp.Date, len(b.args))
			b.args = append(b.args, dArgs...)
			orParts = append(orParts, fmt.Sprintf(
				"EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_date cd ON cd.tenant_id = ct.tenant_id AND cd.res_type = ct.res_type AND cd.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cd.sp_name = 'value-date' AND %s)",
				tokCond, dCond,
			))
		}
		if len(orParts) > 0 {
			b.whereExtraBuf.WriteString(" AND (")
			b.whereExtraBuf.WriteString(strings.Join(orParts, " OR "))
			b.whereExtraBuf.WriteByte(')')
		}
	}

	for _, orGroup := range params.CompositeTokenStrings {
		var orParts []string
		for _, cp := range orGroup {
			var tokCond string
			if cp.TokenSystem != "" {
				tokCond = fmt.Sprintf("(ct.sp_system = $%d AND ct.sp_value = $%d)", len(b.args)+1, len(b.args)+2)
				b.args = append(b.args, cp.TokenSystem, cp.TokenCode)
			} else {
				tokCond = fmt.Sprintf("(ct.sp_value = $%d)", len(b.args)+1)
				b.args = append(b.args, cp.TokenCode)
			}
			valIdx := len(b.args) + 1
			b.args = append(b.args, escapeLikePattern(strings.ToLower(strings.TrimSpace(cp.Value)))+"%")
			orParts = append(orParts, fmt.Sprintf(
				`EXISTS (SELECT 1 FROM spidx_token ct JOIN spidx_string cs ON cs.tenant_id = ct.tenant_id AND cs.res_type = ct.res_type AND cs.res_id = ct.res_id WHERE ct.tenant_id = r.tenant_id AND ct.res_type = r.res_type AND ct.res_id = r.res_id AND ct.sp_name = 'code' AND %s AND cs.sp_name = 'value-string' AND cs.sp_value LIKE $%d ESCAPE '\')`,
				tokCond, valIdx,
			))
		}
		if len(orParts) > 0 {
			b.whereExtraBuf.WriteString(" AND (")
			b.whereExtraBuf.WriteString(strings.Join(orParts, " OR "))
			b.whereExtraBuf.WriteByte(')')
		}
	}
}
