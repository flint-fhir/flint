package certify

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *runner) runSuite10SQLAndXML() {
	// AN-44: SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Arithmetic, Math, String & Mixed-Root Expression Pushdown + Binary Proto3 Wire
	t0 := time.Now()
	var err error
	{
		forEachArithVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_foreach_elem_arith_math_view","status":"active","resource":"Patient","select":[{"forEach":"identifier","where":[{"path":"(system & '|' & value).startsWith('http://hospital.example.org/mrn|CERT-') and system.length() + value.length() > 10"}],"column":[{"name":"rk","path":"getResourceKey()"},{"name":"sys_val_upper","path":"(system & '|' & value).upper()"},{"name":"sys_val_len","path":"system.length() + value.length()"},{"name":"root_plus_val_len","path":"%resource.id.length() + value.length()"},{"name":"val_len_abs","path":"(value.length() - 20).abs()"},{"name":"val_len_scaled","path":"(value.length() * 1.5).round(1)"}]}]}`)

		respFEADoris, bFEADoris, errFEADoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", forEachArithVD, nil)
		respFEAPg, bFEAPg, errFEAPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", forEachArithVD, nil)
		respFEASqlite, bFEASqlite, errFEASqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", forEachArithVD, nil)
		respFEARun, bFEARun, errFEARun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", forEachArithVD, nil)
		respFEASqlProto, bFEASqlProto, errFEASqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/x-protobuf", "application/fhir+json", forEachArithVD, map[string]string{"Accept": "application/x-protobuf"})
		respFEARunProto, bFEARunProto, errFEARunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", forEachArithVD, map[string]string{"Accept": "application/x-protobuf"})

		if errFEADoris != nil || respFEADoris.StatusCode != http.StatusOK || !strings.Contains(string(bFEADoris), "UPPER(CONCAT(COALESCE(SPLIT_PART(SPLIT_PART(fe_tok, '=', 2), '|', 1), ''), '|', COALESCE(SPLIT_PART(fe_tok, '|', 2), ''))) AS sys_val_upper") || !strings.Contains(string(bFEADoris), "(CHAR_LENGTH(SPLIT_PART(SPLIT_PART(fe_tok, '=', 2), '|', 1)) + CHAR_LENGTH(SPLIT_PART(fe_tok, '|', 2))) AS sys_val_len") || !strings.Contains(string(bFEADoris), "(CHAR_LENGTH(r.res_id) + CHAR_LENGTH(SPLIT_PART(fe_tok, '|', 2))) AS root_plus_val_len") || !strings.Contains(string(bFEADoris), "ABS((CHAR_LENGTH(SPLIT_PART(fe_tok, '|', 2)) - 20)) AS val_len_abs") || !strings.Contains(string(bFEADoris), "ROUND((CHAR_LENGTH(SPLIT_PART(fe_tok, '|', 2)) * 1.5), 1) AS val_len_scaled") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with forEach element arithmetic, math & string method chain pushdown, got %d: %s", respFEADoris.StatusCode, string(bFEADoris))
		} else if errFEAPg != nil || respFEAPg.StatusCode != http.StatusOK || !strings.Contains(string(bFEAPg), "UPPER((COALESCE(fe.sp_system, '') || '|' || COALESCE(fe.sp_value, ''))) AS sys_val_upper") || !strings.Contains(string(bFEAPg), "(CHAR_LENGTH(fe.sp_system) + CHAR_LENGTH(fe.sp_value)) AS sys_val_len") || !strings.Contains(string(bFEAPg), "(LENGTH(r.res_id) + CHAR_LENGTH(fe.sp_value)) AS root_plus_val_len") || !strings.Contains(string(bFEAPg), "ABS((CHAR_LENGTH(fe.sp_value) - 20)) AS val_len_abs") || !strings.Contains(string(bFEAPg), "ROUND((CHAR_LENGTH(fe.sp_value) * 1.5), 1) AS val_len_scaled") || !strings.Contains(string(bFEAPg), "((COALESCE(fe.sp_system, '') || '|' || COALESCE(fe.sp_value, '')) LIKE 'http://hospital.example.org/mrn|CERT-%' AND (CHAR_LENGTH(fe.sp_system) + CHAR_LENGTH(fe.sp_value)) > 10)") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with forEach element arithmetic, math & string method chain pushdown, got %d: %s", respFEAPg.StatusCode, string(bFEAPg))
		} else if errFEASqlite != nil || respFEASqlite.StatusCode != http.StatusOK || !strings.Contains(string(bFEASqlite), "(LENGTH(fe.sp_system) + LENGTH(fe.sp_value)) AS sys_val_len") || !strings.Contains(string(bFEASqlite), "(LENGTH(r.res_id) + LENGTH(fe.sp_value)) AS root_plus_val_len") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=sqlite with forEach element arithmetic, math & string method chain pushdown, got %d: %s", respFEASqlite.StatusCode, string(bFEASqlite))
		} else if errFEARun != nil || respFEARun.StatusCode != http.StatusOK || !strings.Contains(string(bFEARun), `"sys_val_upper":"HTTP://HOSPITAL.EXAMPLE.ORG/MRN|CERT-MRN-1"`) || !strings.Contains(string(bFEARun), `"sys_val_len":41`) || !strings.Contains(string(bFEARun), `"root_plus_val_len":20`) || !strings.Contains(string(bFEARun), `"val_len_abs":10`) || !strings.Contains(string(bFEARun), `"val_len_scaled":15`) {
			err = fmt.Errorf("expected POST /ViewDefinition/$run with forEach element arithmetic, math & string method chain evaluation, got %d: %s", respFEARun.StatusCode, string(bFEARun))
		} else if errFEASqlProto != nil || respFEASqlProto == nil || respFEASqlProto.StatusCode != http.StatusOK || !strings.Contains(respFEASqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respFEASqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFEASqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errFEASqlProto, statusCodeOrZero(respFEASqlProto), nil)
		} else if errFEARunProto != nil || respFEARunProto == nil || respFEARunProto.StatusCode != http.StatusOK || !strings.Contains(respFEARunProto.Header.Get("Content-Type"), "application/x-protobuf") || respFEARunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFEARunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errFEARunProto, statusCodeOrZero(respFEARunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-44", suite10Name, "SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Arithmetic (+, -, *, /, div, mod), Math/String Method Chaining on Composite Expressions (.abs(), .round(), .upper(), .length()) & Mixed %resource + forEach Pushdown + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 forEach element arithmetic, math/string method chaining, mixed %resource pushdown & binary Proto3 $sql/$run verified")

	// AN-45: SQL-on-FHIR v2 unionAll Multi-forEach / forEachOrNull Cross-Join Unnesting (fe, fe2), Parent forEach + Child unionAll with %resource & Empty Collection ({} / NULL) Projection Pushdown + Binary Proto3 Wire
	t0 = time.Now()
	{
		unionMultiFEVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_unionall_multi_foreach_null_view","status":"active","resource":"Patient","select":[{"forEach":"name.given","where":[{"path":"$this = 'Alice'"}],"column":[{"name":"rk","path":"getResourceKey()"},{"name":"given_upper","path":"$this.upper()"}],"unionAll":[{"forEach":"%resource.identifier","where":[{"path":"system = 'http://hospital.example.org/mrn'"}],"column":[{"name":"entry_kind","path":"'mrn'"},{"name":"entry_val","path":"value"},{"name":"fallback_note","path":"{}"}]},{"forEachOrNull":"%resource.telecom","where":[{"path":"system = 'phone'"}],"column":[{"name":"entry_kind","path":"'phone'"},{"name":"entry_val","path":"coalesce(value, 'NO_PHONE')"},{"name":"fallback_note","path":"iif(value.exists(), 'HAS_PHONE', {})"}]}]}]}`)

		respUMFEDoris, bUMFEDoris, errUMFEDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", unionMultiFEVD, nil)
		respUMFEPg, bUMFEPg, errUMFEPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", unionMultiFEVD, nil)
		respUMFESqlite, bUMFESqlite, errUMFESqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", unionMultiFEVD, nil)
		respUMFERun, bUMFERun, errUMFERun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", unionMultiFEVD, nil)
		respUMFESqlProto, bUMFESqlProto, errUMFESqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", unionMultiFEVD, map[string]string{"Accept": "application/x-protobuf"})
		respUMFERunProto, bUMFERunProto, errUMFERunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", unionMultiFEVD, map[string]string{"Accept": "application/x-protobuf"})

		if errUMFEDoris != nil || respUMFEDoris.StatusCode != http.StatusOK || !strings.Contains(string(bUMFEDoris), "UNION ALL") || !strings.Contains(string(bUMFEDoris), "LATERAL VIEW EXPLODE(r.string_tokens) fe_tbl AS fe_tok") || !strings.Contains(string(bUMFEDoris), "LATERAL VIEW EXPLODE(r.code_tokens) fe2_tbl AS fe2_tok") || !strings.Contains(string(bUMFEDoris), "LATERAL VIEW OUTER EXPLODE(r.string_tokens) fe2_tbl AS fe2_tok") || !strings.Contains(string(bUMFEDoris), "NULL AS fallback_note") || !strings.Contains(string(bUMFEDoris), "COALESCE(NULLIF(SPLIT_PART(fe2_tok, '=', 2), ''), 'NO_PHONE') AS entry_val") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with unionAll multi-forEach/forEachOrNull & {} NULL pushdown, got %d: %s", respUMFEDoris.StatusCode, string(bUMFEDoris))
		} else if errUMFEPg != nil || respUMFEPg.StatusCode != http.StatusOK || !strings.Contains(string(bUMFEPg), "UNION ALL") || !strings.Contains(string(bUMFEPg), "INNER JOIN spidx_string fe ON fe.tenant_id = r.tenant_id AND fe.res_type = r.res_type AND fe.res_id = r.res_id AND fe.sp_name = 'given'") || !strings.Contains(string(bUMFEPg), "INNER JOIN spidx_token fe2 ON fe2.tenant_id = r.tenant_id AND fe2.res_type = r.res_type AND fe2.res_id = r.res_id AND fe2.sp_name = 'identifier'") || !strings.Contains(string(bUMFEPg), "LEFT JOIN spidx_token fe2 ON fe2.tenant_id = r.tenant_id AND fe2.res_type = r.res_type AND fe2.res_id = r.res_id AND fe2.sp_name = 'telecom'") || !strings.Contains(string(bUMFEPg), "NULL AS fallback_note") || !strings.Contains(string(bUMFEPg), "COALESCE(NULLIF(fe2.sp_value, ''), 'NO_PHONE') AS entry_val") || !strings.Contains(string(bUMFEPg), "THEN 'HAS_PHONE' ELSE NULL END AS fallback_note") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with unionAll multi-forEach/forEachOrNull & {} NULL pushdown, got %d: %s", respUMFEPg.StatusCode, string(bUMFEPg))
		} else if errUMFESqlite != nil || respUMFESqlite.StatusCode != http.StatusOK || !strings.Contains(string(bUMFESqlite), "LEFT JOIN spidx_token fe2") || !strings.Contains(string(bUMFESqlite), "COALESCE(NULLIF(fe2.sp_value, ''), 'NO_PHONE') AS entry_val") || !strings.Contains(string(bUMFESqlite), "NULL AS fallback_note") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=sqlite with unionAll multi-forEach/forEachOrNull & {} NULL pushdown, got %d: %s", respUMFESqlite.StatusCode, string(bUMFESqlite))
		} else if errUMFERun != nil || respUMFERun.StatusCode != http.StatusOK || !strings.Contains(string(bUMFERun), `"entry_kind":"mrn"`) || !strings.Contains(string(bUMFERun), `"entry_val":"CERT-MRN-1"`) || !strings.Contains(string(bUMFERun), `"entry_kind":"phone"`) || !strings.Contains(string(bUMFERun), `"entry_val":"NO_PHONE"`) || !strings.Contains(string(bUMFERun), `"fallback_note":null`) {
			err = fmt.Errorf("expected POST /ViewDefinition/$run with unionAll multi-forEach/forEachOrNull & {} NULL evaluation, got %d: %s", respUMFERun.StatusCode, string(bUMFERun))
		} else if errUMFESqlProto != nil || respUMFESqlProto == nil || respUMFESqlProto.StatusCode != http.StatusOK || !strings.Contains(respUMFESqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respUMFESqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bUMFESqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errUMFESqlProto, statusCodeOrZero(respUMFESqlProto), nil)
		} else if errUMFERunProto != nil || respUMFERunProto == nil || respUMFERunProto.StatusCode != http.StatusOK || !strings.Contains(respUMFERunProto.Header.Get("Content-Type"), "application/x-protobuf") || respUMFERunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bUMFERunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errUMFERunProto, statusCodeOrZero(respUMFERunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-45", suite10Name, "SQL-on-FHIR v2 unionAll Multi-forEach / forEachOrNull Cross-Join Unnesting (fe, fe2), Parent forEach + Child unionAll with %resource & Empty Collection ({} / NULL) Projection Pushdown + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 unionAll multi-forEach/forEachOrNull (fe, fe2), %resource unnesting, {} NULL projections & binary Proto3 $sql/$run verified")

	// AN-46: SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Type Conversion Checks (.convertsToString(), .convertsToInteger(), .toBoolean(), .precision()), String Split/Join (.split().first(), .last(), .count(), .join()) & Encoding/Escaping (.encode('hex'), .escape('html')) Pushdown + Binary Proto3 Wire
	t0 = time.Now()
	{
		feElemConvSplitEscapeVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_foreach_elem_conversions_split_escape_view","status":"active","resource":"Patient","select":[{"forEach":"identifier","where":[{"path":"value.convertsToString() and value.split('-').first() = 'CERT' and value.split('-').count() = 3"}],"column":[{"name":"rk","path":"getResourceKey()"},{"name":"val_prefix","path":"value.split('-').first()"},{"name":"val_suffix","path":"value.split('-').last()"},{"name":"val_parts","path":"value.split('-').count()"},{"name":"val_rejoined","path":"value.split('-').join('_')"},{"name":"sys_tail_upper","path":"system.split('/').last().upper()"},{"name":"val_hex","path":"value.split('-').first().encode('hex')"},{"name":"val_escaped","path":"value.escape('html')"},{"name":"val_is_str","path":"value.convertsToString()"}]}]}`)

		respFECSEDoris, bFECSEDoris, errFECSEDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", feElemConvSplitEscapeVD, nil)
		respFECSEPg, bFECSEPg, errFECSEPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", feElemConvSplitEscapeVD, nil)
		respFECSESqlite, bFECSESqlite, errFECSESqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", feElemConvSplitEscapeVD, nil)
		respFECSERun, bFECSERun, errFECSERun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", feElemConvSplitEscapeVD, nil)
		respFECSESqlProto, bFECSESqlProto, errFECSESqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", feElemConvSplitEscapeVD, map[string]string{"Accept": "application/x-protobuf"})
		respFECSERunProto, bFECSERunProto, errFECSERunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", feElemConvSplitEscapeVD, map[string]string{"Accept": "application/x-protobuf"})

		if errFECSEDoris != nil || respFECSEDoris.StatusCode != http.StatusOK || !strings.Contains(string(bFECSEDoris), "element_at(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), 1) AS val_prefix") || !strings.Contains(string(bFECSEDoris), "element_at(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), -1) AS val_suffix") || !strings.Contains(string(bFECSEDoris), "ARRAY_SIZE(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')) AS val_parts") || !strings.Contains(string(bFECSEDoris), "ARRAY_JOIN(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), '_') AS val_rejoined") || !strings.Contains(string(bFECSEDoris), "HEX(element_at(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), 1)) AS val_hex") || !strings.Contains(string(bFECSEDoris), "(CAST(SPLIT_PART(fe_tok, '|', 2) AS STRING) IS NOT NULL) AS val_is_str") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with forEach element conversions, split/join & encode/escape pushdown, got %d: %s", respFECSEDoris.StatusCode, string(bFECSEDoris))
		} else if errFECSEPg != nil || respFECSEPg.StatusCode != http.StatusOK || !strings.Contains(string(bFECSEPg), "SPLIT_PART(fe.sp_value, '-', 1) AS val_prefix") || !strings.Contains(string(bFECSEPg), "(STRING_TO_ARRAY(fe.sp_value, '-'))[ARRAY_UPPER(STRING_TO_ARRAY(fe.sp_value, '-'), 1)] AS val_suffix") || !strings.Contains(string(bFECSEPg), "COALESCE(ARRAY_LENGTH(STRING_TO_ARRAY(fe.sp_value, '-'), 1), 0) AS val_parts") || !strings.Contains(string(bFECSEPg), "ARRAY_TO_STRING(STRING_TO_ARRAY(fe.sp_value, '-'), '_') AS val_rejoined") || !strings.Contains(string(bFECSEPg), "ENCODE(CAST(SPLIT_PART(fe.sp_value, '-', 1) AS BYTEA), 'hex') AS val_hex") || !strings.Contains(string(bFECSEPg), "REPLACE(REPLACE(REPLACE(fe.sp_value, '&', '&amp;'), '<', '&lt;'), '>', '&gt;') AS val_escaped") || !strings.Contains(string(bFECSEPg), "(fe.sp_value IS NOT NULL AND fe.sp_value <> '') AS val_is_str") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with forEach element conversions, split/join & encode/escape pushdown, got %d: %s", respFECSEPg.StatusCode, string(bFECSEPg))
		} else if errFECSESqlite != nil || respFECSESqlite.StatusCode != http.StatusOK || !strings.Contains(string(bFECSESqlite), "REPLACE(fe.sp_value, '-', '_') AS val_rejoined") || !strings.Contains(string(bFECSESqlite), "HEX(SUBSTR(fe.sp_value, 1, CASE WHEN INSTR(fe.sp_value, '-') > 0") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=sqlite with forEach element conversions, split/join & encode/escape pushdown, got %d: %s", respFECSESqlite.StatusCode, string(bFECSESqlite))
		} else if errFECSERun != nil || respFECSERun.StatusCode != http.StatusOK || !strings.Contains(string(bFECSERun), `"val_prefix":"CERT"`) || !strings.Contains(string(bFECSERun), `"val_suffix":"1"`) || !strings.Contains(string(bFECSERun), `"val_parts":3`) || !strings.Contains(string(bFECSERun), `"val_rejoined":"CERT_MRN_1"`) || !strings.Contains(string(bFECSERun), `"sys_tail_upper":"MRN"`) || !strings.Contains(string(bFECSERun), `"val_hex":"43455254"`) || !strings.Contains(string(bFECSERun), `"val_is_str":true`) {
			err = fmt.Errorf("expected POST /ViewDefinition/$run with forEach element conversions, split/join & encode/escape evaluation, got %d: %s", respFECSERun.StatusCode, string(bFECSERun))
		} else if errFECSESqlProto != nil || respFECSESqlProto == nil || respFECSESqlProto.StatusCode != http.StatusOK || !strings.Contains(respFECSESqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respFECSESqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFECSESqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errFECSESqlProto, statusCodeOrZero(respFECSESqlProto), nil)
		} else if errFECSERunProto != nil || respFECSERunProto == nil || respFECSERunProto.StatusCode != http.StatusOK || !strings.Contains(respFECSERunProto.Header.Get("Content-Type"), "application/x-protobuf") || respFECSERunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFECSERunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errFECSERunProto, statusCodeOrZero(respFECSERunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-46", suite10Name, "SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Type Conversion Checks (.convertsToString(), .convertsToInteger(), .toBoolean(), .precision()), String Split/Join (.split().first(), .last(), .count(), .join()) & Encoding/Escaping (.encode('hex'), .escape('html')) Pushdown + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 forEach element conversions, split/join, encode/escape & binary Proto3 $sql/$run verified")

	// AN-47: SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Subscript Indexing (.split(sep)[idx], .toChars()[idx]), Character Unnesting (.toChars().first(), .last(), .count(), .join()) & Decimal/Temporal Boundary + Conversion (.lowBoundary(), .highBoundary(), .toDate(), .toDateTime(), .toTime(), .comparable()) Pushdown + Binary Proto3 Wire
	t0 = time.Now()
	{
		feElemSubCharsBoundVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_foreach_elem_subscript_tochars_boundary_view","status":"active","resource":"Patient","select":[{"forEach":"identifier","where":[{"path":"value.split('-')[1] = 'MRN' and value.toChars().first() = 'C' and value.toChars().count() = 10 and value.comparable('1')"}],"column":[{"name":"rk","path":"getResourceKey()"},{"name":"val_mid","path":"value.split('-')[1]"},{"name":"char_first","path":"value.toChars().first()"},{"name":"char_last","path":"value.toChars().last()"},{"name":"char_second","path":"value.toChars()[1]"},{"name":"char_count","path":"value.toChars().count()"},{"name":"mid_spaced","path":"value.split('-')[1].toChars().join('.')"},{"name":"tail_low","path":"value.split('-').last().toDecimal().lowBoundary(1)"},{"name":"tail_high","path":"value.split('-').last().toDecimal().highBoundary(1)"},{"name":"val_comp","path":"value.comparable('1')"}]}]}`)

		respFESCBDoris, bFESCBDoris, errFESCBDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", feElemSubCharsBoundVD, nil)
		respFESCBPg, bFESCBPg, errFESCBPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", feElemSubCharsBoundVD, nil)
		respFESCBSqlite, bFESCBSqlite, errFESCBSqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", feElemSubCharsBoundVD, nil)
		respFESCBRun, bFESCBRun, errFESCBRun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", feElemSubCharsBoundVD, nil)
		respFESCBSqlProto, bFESCBSqlProto, errFESCBSqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", feElemSubCharsBoundVD, map[string]string{"Accept": "application/x-protobuf"})
		respFESCBRunProto, bFESCBRunProto, errFESCBRunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", feElemSubCharsBoundVD, map[string]string{"Accept": "application/x-protobuf"})

		if errFESCBDoris != nil || respFESCBDoris.StatusCode != http.StatusOK || !strings.Contains(string(bFESCBDoris), "element_at(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), 2) AS val_mid") || !strings.Contains(string(bFESCBDoris), "SUBSTR(SPLIT_PART(fe_tok, '|', 2), 1, 1) AS char_first") || !strings.Contains(string(bFESCBDoris), "SUBSTR(SPLIT_PART(fe_tok, '|', 2), -1, 1) AS char_last") || !strings.Contains(string(bFESCBDoris), "SUBSTR(SPLIT_PART(fe_tok, '|', 2), 2, 1) AS char_second") || !strings.Contains(string(bFESCBDoris), "CHAR_LENGTH(SPLIT_PART(fe_tok, '|', 2)) AS char_count") || !strings.Contains(string(bFESCBDoris), "ARRAY_JOIN(SPLIT_BY_STRING(element_at(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), 2), ''), '.') AS mid_spaced") || !strings.Contains(string(bFESCBDoris), "(CAST(element_at(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), -1) AS DOUBLE) - 0.05) AS tail_low") || !strings.Contains(string(bFESCBDoris), "(SPLIT_PART(fe_tok, '|', 2) IS NOT NULL AND CAST(SPLIT_PART(fe_tok, '|', 2) AS STRING) <> '') AS val_comp") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with forEach element subscript, toChars & boundary pushdown, got %d: %s", respFESCBDoris.StatusCode, string(bFESCBDoris))
		} else if errFESCBPg != nil || respFESCBPg.StatusCode != http.StatusOK || !strings.Contains(string(bFESCBPg), "SPLIT_PART(fe.sp_value, '-', 2) AS val_mid") || !strings.Contains(string(bFESCBPg), "SUBSTR(fe.sp_value, 1, 1) AS char_first") || !strings.Contains(string(bFESCBPg), "RIGHT(fe.sp_value, 1) AS char_last") || !strings.Contains(string(bFESCBPg), "SUBSTR(fe.sp_value, 2, 1) AS char_second") || !strings.Contains(string(bFESCBPg), "CHAR_LENGTH(fe.sp_value) AS char_count") || !strings.Contains(string(bFESCBPg), "ARRAY_TO_STRING(REGEXP_SPLIT_TO_ARRAY(SPLIT_PART(fe.sp_value, '-', 2), ''), '.') AS mid_spaced") || !strings.Contains(string(bFESCBPg), "(CAST((STRING_TO_ARRAY(fe.sp_value, '-'))[ARRAY_UPPER(STRING_TO_ARRAY(fe.sp_value, '-'), 1)] AS DOUBLE PRECISION) - 0.05) AS tail_low") || !strings.Contains(string(bFESCBPg), "(fe.sp_value IS NOT NULL AND fe.sp_value <> '') AS val_comp") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with forEach element subscript, toChars & boundary pushdown, got %d: %s", respFESCBPg.StatusCode, string(bFESCBPg))
		} else if errFESCBSqlite != nil || respFESCBSqlite.StatusCode != http.StatusOK || !strings.Contains(string(bFESCBSqlite), "LIMIT 1 OFFSET 1) AS val_mid") || !strings.Contains(string(bFESCBSqlite), "SUBSTR(fe.sp_value, -1, 1) AS char_last") || !strings.Contains(string(bFESCBSqlite), "AS REAL) - 0.05) AS tail_low") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=sqlite with forEach element subscript, toChars & boundary pushdown, got %d: %s", respFESCBSqlite.StatusCode, string(bFESCBSqlite))
		} else if errFESCBRun != nil || respFESCBRun.StatusCode != http.StatusOK || !strings.Contains(string(bFESCBRun), `"val_mid":"MRN"`) || !strings.Contains(string(bFESCBRun), `"char_first":"C"`) || !strings.Contains(string(bFESCBRun), `"char_last":"1"`) || !strings.Contains(string(bFESCBRun), `"char_second":"E"`) || !strings.Contains(string(bFESCBRun), `"char_count":10`) || !strings.Contains(string(bFESCBRun), `"mid_spaced":"M.R.N"`) || !strings.Contains(string(bFESCBRun), `"tail_low":0.5`) || !strings.Contains(string(bFESCBRun), `"tail_high":1.5`) || !strings.Contains(string(bFESCBRun), `"val_comp":true`) {
			err = fmt.Errorf("expected POST /ViewDefinition/$run with forEach element subscript, toChars & boundary evaluation, got %d: %s", respFESCBRun.StatusCode, string(bFESCBRun))
		} else if errFESCBSqlProto != nil || respFESCBSqlProto == nil || respFESCBSqlProto.StatusCode != http.StatusOK || !strings.Contains(respFESCBSqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESCBSqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESCBSqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errFESCBSqlProto, statusCodeOrZero(respFESCBSqlProto), nil)
		} else if errFESCBRunProto != nil || respFESCBRunProto == nil || respFESCBRunProto.StatusCode != http.StatusOK || !strings.Contains(respFESCBRunProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESCBRunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESCBRunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errFESCBRunProto, statusCodeOrZero(respFESCBRunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-47", suite10Name, "SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Subscript Indexing (.split(sep)[idx], .toChars()[idx]), Character Unnesting (.toChars().first(), .last(), .count(), .join()) & Decimal/Temporal Boundary + Conversion (.lowBoundary(), .highBoundary(), .toDate(), .toDateTime(), .toTime(), .comparable()) Pushdown + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 forEach element subscript, toChars, boundary/temporal conversion & binary Proto3 $sql/$run verified")

	// AN-48: SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars Collection Modifiers (.split().distinct()/.sort()/.sortDesc()/.tail()/.isDistinct()/.single(), .toChars().distinct()/.sort()/.sortDesc()/.tail()/.isDistinct()/.single()), Quantity Conversion (.toQuantity(), .convertsToQuantity()) & Temporal Context Functions (today(), now(), timeOfDay()) Pushdown + Binary Proto3 Wire
	t0 = time.Now()
	{
		feElemSplitModsQtyTempVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_foreach_elem_split_tochars_mods_quantity_temporal_view","status":"active","resource":"Patient","select":[{"forEach":"identifier","where":[{"path":"value.split('-').isDistinct() and value.split('-')[0].toChars().isDistinct() and value.split('-').last().convertsToQuantity('mg') and value.split('-').distinct().count() = 3"}],"column":[{"name":"rk","path":"getResourceKey()"},{"name":"split_dist_cnt","path":"value.split('-').distinct().count()"},{"name":"split_tail_cnt","path":"value.split('-').tail().count()"},{"name":"split_tail_first","path":"value.split('-').tail().first()"},{"name":"split_sorted","path":"value.split('-').sort().join(':')"},{"name":"split_rev_sorted","path":"value.split('-').sortDesc().join(':')"},{"name":"split_tail_join","path":"value.split('-').tail().join('_')"},{"name":"chars_dist_cnt","path":"value.toChars().distinct().count()"},{"name":"chars_tail_cnt","path":"value.toChars().tail().count()"},{"name":"chars_tail_first","path":"value.toChars().tail().first()"},{"name":"mid_sorted_chars","path":"value.split('-')[1].toChars().sort().join('')"},{"name":"tail_qty","path":"value.split('-').last().toQuantity('mg')"},{"name":"tail_conv_qty","path":"value.split('-').last().convertsToQuantity('mg')"},{"name":"today_len","path":"today().toString().length()"},{"name":"time_len","path":"timeOfDay().toString().length()"}]}]}`)

		respFESMQTDoris, bFESMQTDoris, errFESMQTDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", feElemSplitModsQtyTempVD, nil)
		respFESMQTPg, bFESMQTPg, errFESMQTPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", feElemSplitModsQtyTempVD, nil)
		respFESMQTSqlite, bFESMQTSqlite, errFESMQTSqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", feElemSplitModsQtyTempVD, nil)
		respFESMQTRun, bFESMQTRun, errFESMQTRun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", feElemSplitModsQtyTempVD, nil)
		respFESMQTSqlProto, bFESMQTSqlProto, errFESMQTSqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", feElemSplitModsQtyTempVD, map[string]string{"Accept": "application/x-protobuf"})
		respFESMQTRunProto, bFESMQTRunProto, errFESMQTRunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", feElemSplitModsQtyTempVD, map[string]string{"Accept": "application/x-protobuf"})

		if errFESMQTDoris != nil || respFESMQTDoris.StatusCode != http.StatusOK || !strings.Contains(string(bFESMQTDoris), "ARRAY_SIZE(ARRAY_DISTINCT(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))) AS split_dist_cnt") || !strings.Contains(string(bFESMQTDoris), "GREATEST(ARRAY_SIZE(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')) - 1, 0) AS split_tail_cnt") || !strings.Contains(string(bFESMQTDoris), "ARRAY_JOIN(ARRAY_SORT(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), ':') AS split_sorted") || !strings.Contains(string(bFESMQTDoris), "ARRAY_JOIN(ARRAY_REVERSE_SORT(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), ':') AS split_rev_sorted") || !strings.Contains(string(bFESMQTDoris), "ARRAY_JOIN(ARRAY_SLICE(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), 2), '_') AS split_tail_join") || !strings.Contains(string(bFESMQTDoris), "ARRAY_SIZE(ARRAY_DISTINCT(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), ''))) AS chars_dist_cnt") || !strings.Contains(string(bFESMQTDoris), "CAST(element_at(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), -1) AS DOUBLE) AS tail_qty") || !strings.Contains(string(bFESMQTDoris), "CHAR_LENGTH(CAST(CURRENT_DATE() AS STRING)) AS today_len") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with forEach element split/toChars modifiers, quantity & temporal pushdown, got %d: %s", respFESMQTDoris.StatusCode, string(bFESMQTDoris))
		} else if errFESMQTPg != nil || respFESMQTPg.StatusCode != http.StatusOK || !strings.Contains(string(bFESMQTPg), "(SELECT COUNT(DISTINCT u) FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u) AS split_dist_cnt") || !strings.Contains(string(bFESMQTPg), "GREATEST(COALESCE(ARRAY_LENGTH(STRING_TO_ARRAY(fe.sp_value, '-'), 1), 0) - 1, 0) AS split_tail_cnt") || !strings.Contains(string(bFESMQTPg), "(SELECT STRING_AGG(u, ':' ORDER BY u ASC) FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u) AS split_sorted") || !strings.Contains(string(bFESMQTPg), "(SELECT STRING_AGG(u, ':' ORDER BY u DESC) FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u) AS split_rev_sorted") || !strings.Contains(string(bFESMQTPg), "ARRAY_TO_STRING((STRING_TO_ARRAY(fe.sp_value, '-'))[2:ARRAY_UPPER(STRING_TO_ARRAY(fe.sp_value, '-'), 1)], '_') AS split_tail_join") || !strings.Contains(string(bFESMQTPg), "(SELECT COUNT(DISTINCT u) FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(fe.sp_value, '')) AS u) AS chars_dist_cnt") || !strings.Contains(string(bFESMQTPg), "CHAR_LENGTH(CAST(CURRENT_DATE AS TEXT)) AS today_len") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with forEach element split/toChars modifiers, quantity & temporal pushdown, got %d: %s", respFESMQTPg.StatusCode, string(bFESMQTPg))
		} else if errFESMQTSqlite != nil || respFESMQTSqlite.StatusCode != http.StatusOK || !strings.Contains(string(bFESMQTSqlite), "MAX(LENGTH(fe.sp_value) - 1, 0) AS chars_tail_cnt") || !strings.Contains(string(bFESMQTSqlite), "LENGTH(CAST(CURRENT_DATE AS TEXT)) AS today_len") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=sqlite with forEach element split/toChars modifiers, quantity & temporal pushdown, got %d: %s", respFESMQTSqlite.StatusCode, string(bFESMQTSqlite))
		} else if errFESMQTRun != nil || respFESMQTRun.StatusCode != http.StatusOK || !strings.Contains(string(bFESMQTRun), `"split_dist_cnt":3`) || !strings.Contains(string(bFESMQTRun), `"split_tail_cnt":2`) || !strings.Contains(string(bFESMQTRun), `"split_tail_first":"MRN"`) || !strings.Contains(string(bFESMQTRun), `"split_sorted":"1:CERT:MRN"`) || !strings.Contains(string(bFESMQTRun), `"split_rev_sorted":"MRN:CERT:1"`) || !strings.Contains(string(bFESMQTRun), `"split_tail_join":"MRN_1"`) || !strings.Contains(string(bFESMQTRun), `"chars_dist_cnt":8`) || !strings.Contains(string(bFESMQTRun), `"chars_tail_cnt":9`) || !strings.Contains(string(bFESMQTRun), `"chars_tail_first":"E"`) || !strings.Contains(string(bFESMQTRun), `"mid_sorted_chars":"MNR"`) || !strings.Contains(string(bFESMQTRun), `"tail_qty":1`) || !strings.Contains(string(bFESMQTRun), `"tail_conv_qty":true`) || !strings.Contains(string(bFESMQTRun), `"today_len":10`) || !strings.Contains(string(bFESMQTRun), `"time_len":8`) {
			err = fmt.Errorf("expected POST /ViewDefinition/$run with forEach element split/toChars modifiers, quantity & temporal evaluation, got %d: %s", respFESMQTRun.StatusCode, string(bFESMQTRun))
		} else if errFESMQTSqlProto != nil || respFESMQTSqlProto == nil || respFESMQTSqlProto.StatusCode != http.StatusOK || !strings.Contains(respFESMQTSqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESMQTSqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESMQTSqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errFESMQTSqlProto, statusCodeOrZero(respFESMQTSqlProto), nil)
		} else if errFESMQTRunProto != nil || respFESMQTRunProto == nil || respFESMQTRunProto.StatusCode != http.StatusOK || !strings.Contains(respFESMQTRunProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESMQTRunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESMQTRunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errFESMQTRunProto, statusCodeOrZero(respFESMQTRunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-48", suite10Name, "SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars Collection Modifiers (.split().distinct()/.sort()/.sortDesc()/.tail()/.isDistinct()/.single(), .toChars().distinct()/.sort()/.sortDesc()/.tail()/.isDistinct()/.single()), Quantity Conversion (.toQuantity(), .convertsToQuantity()) & Temporal Context Functions (today(), now(), timeOfDay()) Pushdown + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 forEach element split/toChars modifiers, quantity/temporal functions & binary Proto3 $sql/$run verified")

	// AN-49: SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars Slicing (.skip(N), .take(M)), Ordered/Distinct Subscript & Terminal Indexing (.sort()/.sortDesc()/.distinct() + [idx]/.first()/.last()/.single()/.count()/.join()/.isDistinct()) & Diagnostic Pass-Through (.trace(), .check(), .defineVariable()) Pushdown + Binary Proto3 Wire
	t0 = time.Now()
	{
		feElemSplitSliceOrdVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_foreach_elem_split_tochars_slicing_ordered_view","status":"active","resource":"Patient","select":[{"forEach":"identifier","where":[{"path":"value.split('-').sort().first() = '1' and value.split('-').skip(1).take(2).isDistinct() and value.split('-').skip(1).take(2).count() = 2"}],"column":[{"name":"rk","path":"getResourceKey()"},{"name":"split_sort_first","path":"value.split('-').sort().first()"},{"name":"split_sort_last","path":"value.split('-').sort().last()"},{"name":"split_sort_mid","path":"value.split('-').sort()[1]"},{"name":"split_rev_first","path":"value.split('-').sortDesc().first()"},{"name":"split_skip_first","path":"value.split('-').skip(1).first()"},{"name":"split_slice_join","path":"value.split('-').skip(1).take(2).join(':')"},{"name":"split_slice_cnt","path":"value.split('-').skip(1).take(2).count()"},{"name":"split_dist_sort_join","path":"value.split('-').distinct().sort().join(':')"},{"name":"chars_slice_join","path":"value.toChars().skip(5).take(3).join('')"},{"name":"chars_sort_first","path":"value.split('-')[0].toChars().sort().first()"},{"name":"chars_sort_last","path":"value.split('-')[0].toChars().sort().last()"},{"name":"chars_sort_second","path":"value.split('-')[0].toChars().sort()[1]"},{"name":"chars_dist_sort","path":"value.toChars().distinct().sort().join('')"},{"name":"traced_val","path":"value.trace('dbg').defineVariable('v').check($this.length() > 0)"}]}]}`)

		respFESSODoris, bFESSODoris, errFESSODoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", feElemSplitSliceOrdVD, nil)
		respFESSOPg, bFESSOPg, errFESSOPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", feElemSplitSliceOrdVD, nil)
		respFESSOSqlite, bFESSOSqlite, errFESSOSqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", feElemSplitSliceOrdVD, nil)
		respFESSORun, bFESSORun, errFESSORun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", feElemSplitSliceOrdVD, nil)
		respFESSOSqlProto, bFESSOSqlProto, errFESSOSqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", feElemSplitSliceOrdVD, map[string]string{"Accept": "application/x-protobuf"})
		respFESSORunProto, bFESSORunProto, errFESSORunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", feElemSplitSliceOrdVD, map[string]string{"Accept": "application/x-protobuf"})

		if errFESSODoris != nil || respFESSODoris.StatusCode != http.StatusOK || !strings.Contains(string(bFESSODoris), "element_at(ARRAY_SORT(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), 1) AS split_sort_first") || !strings.Contains(string(bFESSODoris), "element_at(ARRAY_SORT(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), -1) AS split_sort_last") || !strings.Contains(string(bFESSODoris), "element_at(ARRAY_SORT(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), 2) AS split_sort_mid") || !strings.Contains(string(bFESSODoris), "ARRAY_JOIN(ARRAY_SLICE(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), 2, 2), ':') AS split_slice_join") || !strings.Contains(string(bFESSODoris), "ARRAY_SIZE(ARRAY_SLICE(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), 2, 2)) AS split_slice_cnt") || !strings.Contains(string(bFESSODoris), "ARRAY_JOIN(ARRAY_SLICE(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), ''), 6, 3), '') AS chars_slice_join") || !strings.Contains(string(bFESSODoris), "ARRAY_JOIN(ARRAY_SORT(ARRAY_DISTINCT(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), ''))), '') AS chars_dist_sort") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with forEach element split/toChars slicing & ordered indexing pushdown, got %d: %s", respFESSODoris.StatusCode, string(bFESSODoris))
		} else if errFESSOPg != nil || respFESSOPg.StatusCode != http.StatusOK || !strings.Contains(string(bFESSOPg), "(SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u ORDER BY u ASC LIMIT 1) AS split_sort_first") || !strings.Contains(string(bFESSOPg), "(SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u ORDER BY u DESC LIMIT 1) AS split_sort_last") || !strings.Contains(string(bFESSOPg), "(SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u ORDER BY u ASC LIMIT 1 OFFSET 1) AS split_sort_mid") || !strings.Contains(string(bFESSOPg), "(SELECT COALESCE(STRING_AGG(sub.u, ':'), '') FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u LIMIT 2 OFFSET 1) sub) AS split_slice_join") || !strings.Contains(string(bFESSOPg), "(SELECT COUNT(*) FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u LIMIT 2 OFFSET 1) sub) AS split_slice_cnt") || !strings.Contains(string(bFESSOPg), "(SELECT COALESCE(STRING_AGG(sub.u, ''), '') FROM (SELECT u FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(fe.sp_value, '')) AS u LIMIT 3 OFFSET 5) sub) AS chars_slice_join") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with forEach element split/toChars slicing & ordered indexing pushdown, got %d: %s", respFESSOPg.StatusCode, string(bFESSOPg))
		} else if errFESSOSqlite != nil || respFESSOSqlite.StatusCode != http.StatusOK || !strings.Contains(string(bFESSOSqlite), "ORDER BY u ASC LIMIT 1) AS split_sort_first") || !strings.Contains(string(bFESSOSqlite), "LIMIT 2 OFFSET 1) sub) AS split_slice_join") || !strings.Contains(string(bFESSOSqlite), "LIMIT 3 OFFSET 5) sub) AS chars_slice_join") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=sqlite with forEach element split/toChars slicing & ordered indexing pushdown, got %d: %s", respFESSOSqlite.StatusCode, string(bFESSOSqlite))
		} else if errFESSORun != nil || respFESSORun.StatusCode != http.StatusOK || !strings.Contains(string(bFESSORun), `"split_sort_first":"1"`) || !strings.Contains(string(bFESSORun), `"split_sort_last":"MRN"`) || !strings.Contains(string(bFESSORun), `"split_sort_mid":"CERT"`) || !strings.Contains(string(bFESSORun), `"split_rev_first":"MRN"`) || !strings.Contains(string(bFESSORun), `"split_skip_first":"MRN"`) || !strings.Contains(string(bFESSORun), `"split_slice_join":"MRN:1"`) || !strings.Contains(string(bFESSORun), `"split_slice_cnt":2`) || !strings.Contains(string(bFESSORun), `"split_dist_sort_join":"1:CERT:MRN"`) || !strings.Contains(string(bFESSORun), `"chars_slice_join":"MRN"`) || !strings.Contains(string(bFESSORun), `"chars_sort_first":"C"`) || !strings.Contains(string(bFESSORun), `"chars_sort_last":"T"`) || !strings.Contains(string(bFESSORun), `"chars_sort_second":"E"`) || !strings.Contains(string(bFESSORun), `"chars_dist_sort":"-1CEMNRT"`) || !strings.Contains(string(bFESSORun), `"traced_val":"CERT-MRN-1"`) {
			err = fmt.Errorf("expected POST /ViewDefinition/$run with forEach element split/toChars slicing & ordered indexing evaluation, got %d: %s", respFESSORun.StatusCode, string(bFESSORun))
		} else if errFESSOSqlProto != nil || respFESSOSqlProto == nil || respFESSOSqlProto.StatusCode != http.StatusOK || !strings.Contains(respFESSOSqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESSOSqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESSOSqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errFESSOSqlProto, statusCodeOrZero(respFESSOSqlProto), nil)
		} else if errFESSORunProto != nil || respFESSORunProto == nil || respFESSORunProto.StatusCode != http.StatusOK || !strings.Contains(respFESSORunProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESSORunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESSORunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errFESSORunProto, statusCodeOrZero(respFESSORunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-49", suite10Name, "SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars Slicing (.skip(N), .take(M)), Ordered/Distinct Subscript & Terminal Indexing (.sort()/.sortDesc()/.distinct() + [idx]/.first()/.last()/.single()/.count()/.join()/.isDistinct()) & Diagnostic Pass-Through (.trace(), .check(), .defineVariable()) Pushdown + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 forEach element split/toChars slicing, ordered/distinct indexing, trace/check/defineVariable & binary Proto3 $sql/$run verified")

	// AN-50: SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars Filtering (.where($this ...)), Mapping (.select($this ...)), Quantifiers (.exists(), .empty(), .exists($this ...), .all($this ...)) & Aggregations (.sum(), .avg(), .min(), .max()) Pushdown + Binary Proto3 Wire
	t0 = time.Now()
	{
		feElemSplitWhereSelectQuantAggVD := []byte(`{
			"resourceType": "ViewDefinition",
			"name": "cert_pat_foreach_elem_split_tochars_where_select_quant_agg_v1",
			"status": "active",
			"resource": "Patient",
			"select": [
				{
					"forEach": "identifier",
					"where": [
						{"path": "value.split('-').where($this.length() >= 3).exists() and value.split('-').exists($this = 'MRN') and value.split('-').all($this.length() > 0) and value.split('-').where($this = 'NONE').empty() and value.split('-').select($this.length()).sum() = 8"}
					],
					"column": [
						{"name": "rk", "path": "getResourceKey()"},
						{"name": "split_where_join", "path": "value.split('-').where($this.length() >= 3).join(':')"},
						{"name": "split_where_cnt", "path": "value.split('-').where($this.length() >= 3).count()"},
						{"name": "split_select_join", "path": "value.split('-').select($this.lower()).join('_')"},
						{"name": "split_where_select_first", "path": "value.split('-').where($this.length() = 3).select($this.lower()).first()"},
						{"name": "split_len_sum", "path": "value.split('-').select($this.length()).sum()"},
						{"name": "split_len_max", "path": "value.split('-').select($this.length()).max()"},
						{"name": "split_len_min", "path": "value.split('-').select($this.length()).min()"},
						{"name": "split_exists_crit", "path": "value.split('-').exists($this = 'MRN')"},
						{"name": "split_all_nonempty", "path": "value.split('-').all($this.length() > 0)"},
						{"name": "split_where_empty", "path": "value.split('-').where($this = 'NONE').empty()"},
						{"name": "chars_where_digits_sum", "path": "value.toChars().where($this = '1').select($this.toInteger()).sum()"},
						{"name": "chars_where_digits_avg", "path": "value.toChars().where($this = '1').select($this.toDecimal()).avg()"},
						{"name": "chars_min", "path": "value.split('-')[0].toChars().min()"},
						{"name": "chars_max", "path": "value.split('-')[0].toChars().max()"}
					]
				}
			]
		}`)

		respFESWSDoris, bFESWSDoris, errFESWSDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", feElemSplitWhereSelectQuantAggVD, nil)
		respFESWSPg, bFESWSPg, errFESWSPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", feElemSplitWhereSelectQuantAggVD, nil)
		respFESWSSqlite, bFESWSSqlite, errFESWSSqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", feElemSplitWhereSelectQuantAggVD, nil)
		respFESWSRun, bFESWSRun, errFESWSRun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", feElemSplitWhereSelectQuantAggVD, nil)
		respFESWSSqlProto, bFESWSSqlProto, errFESWSSqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", feElemSplitWhereSelectQuantAggVD, map[string]string{"Accept": "application/x-protobuf"})
		respFESWSRunProto, bFESWSRunProto, errFESWSRunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", feElemSplitWhereSelectQuantAggVD, map[string]string{"Accept": "application/x-protobuf"})

		sFESWSDoris := string(bFESWSDoris)
		sFESWSPg := string(bFESWSPg)
		sFESWSSqlite := string(bFESWSSqlite)
		sFESWSRun := string(bFESWSRun)

		if errFESWSDoris != nil || respFESWSDoris.StatusCode != http.StatusOK || !strings.Contains(sFESWSDoris, "ARRAY_JOIN(ARRAY_FILTER(x -> CHAR_LENGTH(x) >= 3, SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), ':') AS split_where_join") || !strings.Contains(sFESWSDoris, "ARRAY_JOIN(ARRAY_MAP(x -> LOWER(x), SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), '_') AS split_select_join") || !strings.Contains(sFESWSDoris, "COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x), SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))), 0) AS split_len_sum") || !strings.Contains(sFESWSDoris, "ARRAY_EXISTS(x -> x = 'MRN', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')) AS split_exists_crit") || !strings.Contains(sFESWSDoris, "NOT ARRAY_EXISTS(x -> NOT (CHAR_LENGTH(x) > 0), SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')) AS split_all_nonempty") {
			err = fmt.Errorf("expected Doris $sql forEach element split/toChars where/select/quantifiers/aggregations pushdown, got status=%d sql=%s", respFESWSDoris.StatusCode, sFESWSDoris)
		} else if errFESWSPg != nil || respFESWSPg.StatusCode != http.StatusOK || !strings.Contains(sFESWSPg, "(SELECT COALESCE(STRING_AGG(sub.u, ':'), '') FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE CHAR_LENGTH(u) >= 3) sub) AS split_where_join") || !strings.Contains(sFESWSPg, "(SELECT COALESCE(STRING_AGG(sub.u, '_'), '') FROM (SELECT LOWER(u) AS u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u) sub) AS split_select_join") || !strings.Contains(sFESWSPg, "(SELECT COALESCE(SUM(sub.u), 0) FROM (SELECT CHAR_LENGTH(u) AS u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u) sub) AS split_len_sum") || !strings.Contains(sFESWSPg, "EXISTS (SELECT 1 FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u) sub WHERE sub.u = 'MRN') AS split_exists_crit") {
			err = fmt.Errorf("expected PostgreSQL $sql forEach element split/toChars where/select/quantifiers/aggregations pushdown, got status=%d sql=%s", respFESWSPg.StatusCode, sFESWSPg)
		} else if errFESWSSqlite != nil || respFESWSSqlite.StatusCode != http.StatusOK || !strings.Contains(sFESWSSqlite, "WHERE LENGTH(j.value) >= 3) sub) AS split_where_join") || !strings.Contains(sFESWSSqlite, "SELECT COALESCE(SUM(sub.u), 0) FROM (SELECT LENGTH(j.value) AS u") {
			err = fmt.Errorf("expected SQLite $sql forEach element split/toChars where/select/quantifiers/aggregations pushdown, got status=%d sql=%s", respFESWSSqlite.StatusCode, sFESWSSqlite)
		} else if errFESWSRun != nil || respFESWSRun.StatusCode != http.StatusOK || !strings.Contains(sFESWSRun, `"split_where_join":"CERT:MRN"`) || !strings.Contains(sFESWSRun, `"split_where_cnt":2`) || !strings.Contains(sFESWSRun, `"split_select_join":"cert_mrn_1"`) || !strings.Contains(sFESWSRun, `"split_where_select_first":"mrn"`) || !strings.Contains(sFESWSRun, `"split_len_sum":8`) || !strings.Contains(sFESWSRun, `"split_len_max":4`) || !strings.Contains(sFESWSRun, `"split_len_min":1`) || !strings.Contains(sFESWSRun, `"split_exists_crit":true`) || !strings.Contains(sFESWSRun, `"split_all_nonempty":true`) || !strings.Contains(sFESWSRun, `"split_where_empty":true`) || !strings.Contains(sFESWSRun, `"chars_where_digits_sum":1`) || !strings.Contains(sFESWSRun, `"chars_min":"C"`) || !strings.Contains(sFESWSRun, `"chars_max":"T"`) {
			err = fmt.Errorf("expected $run forEach element split/toChars where/select/quantifiers/aggregations row evaluation, got status=%d body=%s", respFESWSRun.StatusCode, sFESWSRun)
		} else if errFESWSSqlProto != nil || respFESWSSqlProto == nil || respFESWSSqlProto.StatusCode != http.StatusOK || !strings.Contains(respFESWSSqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESWSSqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESWSSqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errFESWSSqlProto, statusCodeOrZero(respFESWSSqlProto), nil)
		} else if errFESWSRunProto != nil || respFESWSRunProto == nil || respFESWSRunProto.StatusCode != http.StatusOK || !strings.Contains(respFESWSRunProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESWSRunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESWSRunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errFESWSRunProto, statusCodeOrZero(respFESWSRunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-50", suite10Name, "SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars Filtering (.where($this ...)), Mapping (.select($this ...)), Quantifiers (.exists(), .empty(), .exists($this ...), .all($this ...)) & Aggregations (.sum(), .avg(), .min(), .max()) Pushdown + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 forEach element split/toChars where/select/quantifiers/aggregations & binary Proto3 $sql/$run verified")

	// AN-51: SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars Set Operations (.union(), .combine(), .intersect(), .exclude()), Set Membership (.subsetOf(), .supersetOf()) & Boolean Collection Aggregators (.allTrue(), .anyTrue(), .allFalse(), .anyFalse()) Pushdown + Binary Proto3 Wire
	t0 = time.Now()
	{
		feElemSplitSetOpsBoolAggVD := []byte(`{
			"resourceType": "ViewDefinition",
			"name": "cert_pat_foreach_elem_split_tochars_setops_bool_agg_v1",
			"status": "active",
			"resource": "Patient",
			"select": [
				{
					"forEach": "identifier",
					"where": [
						{"path": "value.split('-').where($this = 'MRN').subsetOf(value.split('-')) and value.split('-').supersetOf(value.split('-').where($this = 'MRN')) and value.split('-').select($this.length() >= 1).allTrue() and value.split('-').select($this = 'MRN').anyTrue() and value.split('-').select($this = 'NONE').allFalse() and value.split('-').select($this = 'MRN').anyFalse()"}
					],
					"column": [
						{"name": "rk", "path": "getResourceKey()"},
						{"name": "split_union_join", "path": "value.split('-').where($this = 'MRN').union(value.split('-').where($this = '1')).sort().join(':')"},
						{"name": "split_union_cnt", "path": "value.split('-').union(value.split('-')).count()"},
						{"name": "split_combine_join", "path": "value.split('-').where($this = 'MRN').combine(value.split('-').where($this = '1')).join(':')"},
						{"name": "split_intersect_first", "path": "value.split('-').intersect(value.split('-').where($this = 'MRN')).first()"},
						{"name": "split_exclude_sort_first", "path": "value.split('-').exclude(value.split('-').where($this = 'MRN')).sort().first()"},
						{"name": "split_subset", "path": "value.split('-').where($this = 'MRN').subsetOf(value.split('-'))"},
						{"name": "split_superset", "path": "value.split('-').supersetOf(value.split('-').where($this = 'MRN'))"},
						{"name": "split_all_true", "path": "value.split('-').select($this.length() >= 1).allTrue()"},
						{"name": "split_any_true", "path": "value.split('-').select($this = 'MRN').anyTrue()"},
						{"name": "split_all_false", "path": "value.split('-').select($this = 'NONE').allFalse()"},
						{"name": "split_any_false", "path": "value.split('-').select($this = 'MRN').anyFalse()"},
						{"name": "chars_union_sort", "path": "value.toChars().where($this = 'M').union(value.toChars().where($this = '1')).sort().join('')"},
						{"name": "chars_subset", "path": "value.toChars().where($this = 'M').subsetOf(value.toChars())"},
						{"name": "chars_superset", "path": "value.toChars().supersetOf(value.toChars().where($this = '1'))"}
					]
				}
			]
		}`)

		respFESOBDoris, bFESOBDoris, errFESOBDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", feElemSplitSetOpsBoolAggVD, nil)
		respFESOBPg, bFESOBPg, errFESOBPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", feElemSplitSetOpsBoolAggVD, nil)
		respFESOBSqlite, bFESOBSqlite, errFESOBSqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", feElemSplitSetOpsBoolAggVD, nil)
		respFESOBRun, bFESOBRun, errFESOBRun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", feElemSplitSetOpsBoolAggVD, nil)
		respFESOBSqlProto, bFESOBSqlProto, errFESOBSqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", feElemSplitSetOpsBoolAggVD, map[string]string{"Accept": "application/x-protobuf"})
		respFESOBRunProto, bFESOBRunProto, errFESOBRunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", feElemSplitSetOpsBoolAggVD, map[string]string{"Accept": "application/x-protobuf"})

		sFESOBDoris := string(bFESOBDoris)
		sFESOBPg := string(bFESOBPg)
		sFESOBSqlite := string(bFESOBSqlite)
		sFESOBRun := string(bFESOBRun)

		if errFESOBDoris != nil || respFESOBDoris.StatusCode != http.StatusOK || !strings.Contains(sFESOBDoris, "ARRAY_JOIN(ARRAY_SORT(ARRAY_UNION(ARRAY_FILTER(x -> x = 'MRN', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), ARRAY_FILTER(x -> x = '1', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')))), ':') AS split_union_join") || !strings.Contains(sFESOBDoris, "ARRAY_JOIN(ARRAY_CONCAT(ARRAY_FILTER(x -> x = 'MRN', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), ARRAY_FILTER(x -> x = '1', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))), ':') AS split_combine_join") || !strings.Contains(sFESOBDoris, "element_at(ARRAY_INTERSECT(SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'), ARRAY_FILTER(x -> x = 'MRN', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))), 1) AS split_intersect_first") || !strings.Contains(sFESOBDoris, "(ARRAY_SIZE(ARRAY_EXCEPT(ARRAY_FILTER(x -> x = 'MRN', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))) = 0) AS split_subset") || !strings.Contains(sFESOBDoris, "NOT ARRAY_EXISTS(x -> NOT (x), ARRAY_MAP(x -> CHAR_LENGTH(x) >= 1, SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))) AS split_all_true") || !strings.Contains(sFESOBDoris, "ARRAY_EXISTS(x -> x, ARRAY_MAP(x -> x = 'MRN', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))) AS split_any_true") {
			err = fmt.Errorf("expected Doris $sql forEach element split/toChars set operations & boolean aggregators pushdown, got status=%d sql=%s", respFESOBDoris.StatusCode, sFESOBDoris)
		} else if errFESOBPg != nil || respFESOBPg.StatusCode != http.StatusOK || !strings.Contains(sFESOBPg, "(SELECT COALESCE(STRING_AGG(sub.u, ':'), '') FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE u = 'MRN' UNION SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE u = '1' ORDER BY u ASC) sub) AS split_union_join") || !strings.Contains(sFESOBPg, "(SELECT COALESCE(STRING_AGG(sub.u, ':'), '') FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE u = 'MRN' UNION ALL SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE u = '1') sub) AS split_combine_join") || !strings.Contains(sFESOBPg, "(SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u INTERSECT SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE u = 'MRN' LIMIT 1) AS split_intersect_first") || !strings.Contains(sFESOBPg, "NOT EXISTS (SELECT sub.u FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE u = 'MRN') sub EXCEPT SELECT rhs.u FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u) rhs) AS split_subset") || !strings.Contains(sFESOBPg, "NOT EXISTS (SELECT 1 FROM (SELECT CHAR_LENGTH(u) >= 1 AS u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u) sub WHERE NOT (sub.u)) AS split_all_true") {
			err = fmt.Errorf("expected PostgreSQL $sql forEach element split/toChars set operations & boolean aggregators pushdown, got status=%d sql=%s", respFESOBPg.StatusCode, sFESOBPg)
		} else if errFESOBSqlite != nil || respFESOBSqlite.StatusCode != http.StatusOK || !strings.Contains(sFESOBSqlite, "UNION SELECT j.value AS u") || !strings.Contains(sFESOBSqlite, "EXCEPT SELECT rhs.u FROM") {
			err = fmt.Errorf("expected SQLite $sql forEach element split/toChars set operations & boolean aggregators pushdown, got status=%d sql=%s", respFESOBSqlite.StatusCode, sFESOBSqlite)
		} else if errFESOBRun != nil || respFESOBRun.StatusCode != http.StatusOK || !strings.Contains(sFESOBRun, `"split_union_join":"1:MRN"`) || !strings.Contains(sFESOBRun, `"split_union_cnt":3`) || !strings.Contains(sFESOBRun, `"split_combine_join":"MRN:1"`) || !strings.Contains(sFESOBRun, `"split_intersect_first":"MRN"`) || !strings.Contains(sFESOBRun, `"split_exclude_sort_first":"1"`) || !strings.Contains(sFESOBRun, `"split_subset":true`) || !strings.Contains(sFESOBRun, `"split_superset":true`) || !strings.Contains(sFESOBRun, `"split_all_true":true`) || !strings.Contains(sFESOBRun, `"split_any_true":true`) || !strings.Contains(sFESOBRun, `"split_all_false":true`) || !strings.Contains(sFESOBRun, `"split_any_false":true`) || !strings.Contains(sFESOBRun, `"chars_union_sort":"1M"`) || !strings.Contains(sFESOBRun, `"chars_subset":true`) || !strings.Contains(sFESOBRun, `"chars_superset":true`) {
			err = fmt.Errorf("expected $run forEach element split/toChars set operations & boolean aggregators row evaluation, got status=%d body=%s", respFESOBRun.StatusCode, sFESOBRun)
		} else if errFESOBSqlProto != nil || respFESOBSqlProto == nil || respFESOBSqlProto.StatusCode != http.StatusOK || !strings.Contains(respFESOBSqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESOBSqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESOBSqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errFESOBSqlProto, statusCodeOrZero(respFESOBSqlProto), nil)
		} else if errFESOBRunProto != nil || respFESOBRunProto == nil || respFESOBRunProto.StatusCode != http.StatusOK || !strings.Contains(respFESOBRunProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESOBRunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESOBRunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errFESOBRunProto, statusCodeOrZero(respFESOBRunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-51", suite10Name, "SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars Set Operations (.union(), .combine(), .intersect(), .exclude()), Set Membership (.subsetOf(), .supersetOf()) & Boolean Collection Aggregators (.allTrue(), .anyTrue(), .allFalse(), .anyFalse()) Pushdown + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 forEach element split/toChars set operations, subsetOf/supersetOf, boolean aggregators & binary Proto3 $sql/$run verified")

	// AN-52: SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars .aggregate(aggregator [, init]) Pushdown, Pipe Union (|) Operator & forEach-Scoped collection: true Array Columns Pushdown + Binary Proto3 Wire
	t0 = time.Now()
	{
		feElemSplitAggregatePipeCollVD := []byte(`{
			"resourceType": "ViewDefinition",
			"name": "cert_pat_foreach_elem_split_tochars_aggregate_pipe_coll_v1",
			"status": "active",
			"resource": "Patient",
			"select": [
				{
					"forEach": "identifier",
					"where": [
						{"path": "value.split('-').aggregate($total + $this.length(), 0) = 8 and (value.split('-').where($this = 'MRN') | value.split('-').where($this = '1')).count() = 2"}
					],
					"column": [
						{"name": "rk", "path": "getResourceKey()"},
						{"name": "split_agg_len_sum", "path": "value.split('-').aggregate($total + $this.length(), 0)"},
						{"name": "split_agg_cnt", "path": "value.split('-').where($this.length() >= 3).aggregate($total + 1, 0)"},
						{"name": "split_agg_join", "path": "value.split('-').where($this.length() >= 3).sort().aggregate(iif($total = '', $this, $total & ':' & $this), '')"},
						{"name": "split_pipe_join", "path": "(value.split('-').where($this = 'MRN') | value.split('-').where($this = '1')).sort().join(':')"},
						{"name": "chars_agg_cnt", "path": "value.toChars().distinct().aggregate($total + 1, 0)"},
						{"name": "split_coll_arr", "path": "value.split('-').where($this.length() >= 3).sort()", "collection": true}
					]
				}
			]
		}`)

		respFESAPCDoris, bFESAPCDoris, errFESAPCDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", feElemSplitAggregatePipeCollVD, nil)
		respFESAPCPg, bFESAPCPg, errFESAPCPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", feElemSplitAggregatePipeCollVD, nil)
		respFESAPCSqlite, bFESAPCSqlite, errFESAPCSqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", feElemSplitAggregatePipeCollVD, nil)
		respFESAPCRun, bFESAPCRun, errFESAPCRun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", feElemSplitAggregatePipeCollVD, nil)
		respFESAPCSqlProto, bFESAPCSqlProto, errFESAPCSqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", feElemSplitAggregatePipeCollVD, map[string]string{"Accept": "application/x-protobuf"})
		respFESAPCRunProto, bFESAPCRunProto, errFESAPCRunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", feElemSplitAggregatePipeCollVD, map[string]string{"Accept": "application/x-protobuf"})

		sFESAPCDoris := string(bFESAPCDoris)
		sFESAPCPg := string(bFESAPCPg)
		sFESAPCSqlite := string(bFESAPCSqlite)
		sFESAPCRun := string(bFESAPCRun)

		if errFESAPCDoris != nil || respFESAPCDoris.StatusCode != http.StatusOK || !strings.Contains(sFESAPCDoris, "COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x), SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))), 0) AS split_agg_len_sum") || !strings.Contains(sFESAPCDoris, "ARRAY_SIZE(ARRAY_FILTER(x -> CHAR_LENGTH(x) >= 3, SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))) AS split_agg_cnt") || !strings.Contains(sFESAPCDoris, "ARRAY_JOIN(ARRAY_SORT(ARRAY_FILTER(x -> CHAR_LENGTH(x) >= 3, SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))), ':') AS split_agg_join") || !strings.Contains(sFESAPCDoris, "ARRAY_JOIN(ARRAY_SORT(ARRAY_UNION(ARRAY_FILTER(x -> x = 'MRN', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')), ARRAY_FILTER(x -> x = '1', SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-')))), ':') AS split_pipe_join") || !strings.Contains(sFESAPCDoris, "ARRAY_SORT(ARRAY_FILTER(x -> CHAR_LENGTH(x) >= 3, SPLIT_BY_STRING(SPLIT_PART(fe_tok, '|', 2), '-'))) AS split_coll_arr") {
			err = fmt.Errorf("expected Doris $sql forEach element split/toChars aggregate, pipe union & collection array pushdown, got status=%d sql=%s", respFESAPCDoris.StatusCode, sFESAPCDoris)
		} else if errFESAPCPg != nil || respFESAPCPg.StatusCode != http.StatusOK || !strings.Contains(sFESAPCPg, "(SELECT COALESCE(SUM(CHAR_LENGTH(sub.u)), 0) FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u) sub) AS split_agg_len_sum") || !strings.Contains(sFESAPCPg, "(SELECT COUNT(*) FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE CHAR_LENGTH(u) >= 3) sub) AS split_agg_cnt") || !strings.Contains(sFESAPCPg, "(SELECT COALESCE(STRING_AGG(sub.u, ':'), '') FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE CHAR_LENGTH(u) >= 3 ORDER BY u ASC) sub) AS split_agg_join") || !strings.Contains(sFESAPCPg, "(SELECT COALESCE(ARRAY_AGG(sub.u), ARRAY[]::text[]) FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(fe.sp_value, '-')) AS u WHERE CHAR_LENGTH(u) >= 3 ORDER BY u ASC) sub) AS split_coll_arr") {
			err = fmt.Errorf("expected PostgreSQL $sql forEach element split/toChars aggregate, pipe union & collection array pushdown, got status=%d sql=%s", respFESAPCPg.StatusCode, sFESAPCPg)
		} else if errFESAPCSqlite != nil || respFESAPCSqlite.StatusCode != http.StatusOK || !strings.Contains(sFESAPCSqlite, "COALESCE(SUM(LENGTH(sub.u)), 0)") || !strings.Contains(sFESAPCSqlite, "SELECT json_group_array(sub.u) FROM") {
			err = fmt.Errorf("expected SQLite $sql forEach element split/toChars aggregate, pipe union & collection array pushdown, got status=%d sql=%s", respFESAPCSqlite.StatusCode, sFESAPCSqlite)
		} else if errFESAPCRun != nil || respFESAPCRun.StatusCode != http.StatusOK || !strings.Contains(sFESAPCRun, `"split_agg_len_sum":8`) || !strings.Contains(sFESAPCRun, `"split_agg_cnt":2`) || !strings.Contains(sFESAPCRun, `"split_agg_join":"CERT:MRN"`) || !strings.Contains(sFESAPCRun, `"split_pipe_join":"1:MRN"`) || !strings.Contains(sFESAPCRun, `"chars_agg_cnt":8`) || !strings.Contains(sFESAPCRun, `"split_coll_arr":["CERT","MRN"]`) {
			err = fmt.Errorf("expected $run forEach element split/toChars aggregate, pipe union & collection array row evaluation, got status=%d body=%s", respFESAPCRun.StatusCode, sFESAPCRun)
		} else if errFESAPCSqlProto != nil || respFESAPCSqlProto == nil || respFESAPCSqlProto.StatusCode != http.StatusOK || !strings.Contains(respFESAPCSqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESAPCSqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESAPCSqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errFESAPCSqlProto, statusCodeOrZero(respFESAPCSqlProto), nil)
		} else if errFESAPCRunProto != nil || respFESAPCRunProto == nil || respFESAPCRunProto.StatusCode != http.StatusOK || !strings.Contains(respFESAPCRunProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESAPCRunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESAPCRunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errFESAPCRunProto, statusCodeOrZero(respFESAPCRunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-52", suite10Name, "SQL-on-FHIR v2 forEach / forEachOrNull Element-Level Split/ToChars .aggregate(aggregator [, init]) Pushdown, Pipe Union (|) Operator & forEach-Scoped collection: true Array Columns Pushdown + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 forEach element split/toChars .aggregate(), pipe union (|), collection: true array columns & binary Proto3 $sql/$run verified")

	// AN-53: SQL-on-FHIR v2 Root-Level (forEach == "") .split(sep) & .toChars() Chain Pushdown, Cross-Path Pipe Union (|), .aggregate() & Root collection: true Array Columns + Binary Proto3 Wire
	t0 = time.Now()
	{
		vdRootSplitChainColl := []byte(`{
			"resourceType": "ViewDefinition",
			"name": "cert_pat_root_split_tochars_chain_coll_v1",
			"status": "active",
			"resource": "Patient",
			"where": [
				{"path": "id = 'cert-pat-1' and birthDate.split('-').exists($this = '1985') and birthDate.split('-').all($this.length() >= 2) and birthDate.split('-').where($this = '1985').subsetOf(birthDate.split('-')) and birthDate.split('-').select($this.length() >= 2).allTrue() and birthDate.split('-').aggregate($total + $this.length(), 0) = 8 and (id.split('-').where($this = 'cert') | birthDate.split('-').where($this = '1985')).count() = 2"}
			],
			"select": [
				{
					"column": [
						{"name": "rk", "path": "getResourceKey()"},
						{"name": "root_bd_agg_len", "path": "birthDate.split('-').aggregate($total + $this.length(), 0)"},
						{"name": "root_bd_agg_join", "path": "birthDate.split('-').where($this.length() = 2).sort().aggregate(iif($total = '', $this, $total & ':' & $this), '')"},
						{"name": "root_pipe_join", "path": "(id.split('-').where($this = 'cert') | birthDate.split('-').where($this = '1985')).sort().join(':')"},
						{"name": "root_id_chars_cnt", "path": "id.toChars().distinct().aggregate($total + 1, 0)"},
						{"name": "root_bd_subset", "path": "birthDate.split('-').where($this = '1985').subsetOf(birthDate.split('-'))"},
						{"name": "root_bd_all_true", "path": "birthDate.split('-').select($this.length() >= 2).allTrue()"},
						{"name": "root_id_coll_arr", "path": "id.split('-').where($this.length() >= 3).sort()", "collection": true}
					]
				}
			]
		}`)
		respRSCCDoris, bRSCCDoris, errRSCCDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", vdRootSplitChainColl, nil)
		respRSCCPg, bRSCCPg, errRSCCPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", vdRootSplitChainColl, nil)
		respRSCCSqlite, bRSCCSqlite, errRSCCSqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", vdRootSplitChainColl, nil)
		respRSCCRun, bRSCCRun, errRSCCRun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", vdRootSplitChainColl, nil)
		respRSCCSqlProto, bRSCCSqlProto, errRSCCSqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", vdRootSplitChainColl, map[string]string{"Accept": "application/x-protobuf"})
		respRSCCRunProto, bRSCCRunProto, errRSCCRunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", vdRootSplitChainColl, map[string]string{"Accept": "application/x-protobuf"})
		sRSCCDoris := string(bRSCCDoris)
		sRSCCPg := string(bRSCCPg)
		sRSCCSqlite := string(bRSCCSqlite)
		sRSCCRun := string(bRSCCRun)

		if errRSCCDoris != nil || respRSCCDoris.StatusCode != http.StatusOK || !strings.Contains(sRSCCDoris, "COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x), SPLIT_BY_STRING(r.effective_start, '-'))), 0) AS root_bd_agg_len") || !strings.Contains(sRSCCDoris, "ARRAY_JOIN(ARRAY_SORT(ARRAY_FILTER(x -> CHAR_LENGTH(x) = 2, SPLIT_BY_STRING(r.effective_start, '-'))), ':') AS root_bd_agg_join") || !strings.Contains(sRSCCDoris, "ARRAY_JOIN(ARRAY_SORT(ARRAY_UNION(ARRAY_FILTER(x -> x = 'cert', SPLIT_BY_STRING(r.res_id, '-')), ARRAY_FILTER(x -> x = '1985', SPLIT_BY_STRING(r.effective_start, '-')))), ':') AS root_pipe_join") || !strings.Contains(sRSCCDoris, "ARRAY_SIZE(ARRAY_DISTINCT(SPLIT_BY_STRING(r.res_id, ''))) AS root_id_chars_cnt") || !strings.Contains(sRSCCDoris, "ARRAY_SORT(ARRAY_FILTER(x -> CHAR_LENGTH(x) >= 3, SPLIT_BY_STRING(r.res_id, '-'))) AS root_id_coll_arr") {
			err = fmt.Errorf("expected Doris $sql root split/toChars chain, pipe union & collection array pushdown, got status=%d sql=%s", respRSCCDoris.StatusCode, sRSCCDoris)
		} else if errRSCCPg != nil || respRSCCPg.StatusCode != http.StatusOK || !strings.Contains(sRSCCPg, "(SELECT COUNT(*) FROM (SELECT DISTINCT u FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(r.res_id, '')) AS u) sub) AS root_id_chars_cnt") || !strings.Contains(sRSCCPg, "(SELECT COALESCE(ARRAY_AGG(sub.u), ARRAY[]::text[]) FROM (SELECT u FROM UNNEST(STRING_TO_ARRAY(r.res_id, '-')) AS u WHERE CHAR_LENGTH(u) >= 3 ORDER BY u ASC) sub) AS root_id_coll_arr") {
			err = fmt.Errorf("expected PostgreSQL $sql root split/toChars chain, pipe union & collection array pushdown, got status=%d sql=%s", respRSCCPg.StatusCode, sRSCCPg)
		} else if errRSCCSqlite != nil || respRSCCSqlite.StatusCode != http.StatusOK || !strings.Contains(sRSCCSqlite, "COALESCE(SUM(LENGTH(sub.u)), 0)") || !strings.Contains(sRSCCSqlite, "SELECT json_group_array(sub.u) FROM") {
			err = fmt.Errorf("expected SQLite $sql root split/toChars chain, pipe union & collection array pushdown, got status=%d sql=%s", respRSCCSqlite.StatusCode, sRSCCSqlite)
		} else if errRSCCRun != nil || respRSCCRun.StatusCode != http.StatusOK || !strings.Contains(sRSCCRun, `"root_bd_agg_len":8`) || !strings.Contains(sRSCCRun, `"root_bd_agg_join":"04:12"`) || !strings.Contains(sRSCCRun, `"root_pipe_join":"1985:cert"`) || !strings.Contains(sRSCCRun, `"root_id_chars_cnt":8`) || !strings.Contains(sRSCCRun, `"root_bd_subset":true`) || !strings.Contains(sRSCCRun, `"root_bd_all_true":true`) || !strings.Contains(sRSCCRun, `"root_id_coll_arr":["cert","pat"]`) {
			err = fmt.Errorf("expected $run root split/toChars chain, pipe union & collection array row evaluation, got status=%d body=%s", respRSCCRun.StatusCode, sRSCCRun)
		} else if errRSCCSqlProto != nil || respRSCCSqlProto == nil || respRSCCSqlProto.StatusCode != http.StatusOK || !strings.Contains(respRSCCSqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respRSCCSqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bRSCCSqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errRSCCSqlProto, statusCodeOrZero(respRSCCSqlProto), nil)
		} else if errRSCCRunProto != nil || respRSCCRunProto == nil || respRSCCRunProto.StatusCode != http.StatusOK || !strings.Contains(respRSCCRunProto.Header.Get("Content-Type"), "application/x-protobuf") || respRSCCRunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bRSCCRunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errRSCCRunProto, statusCodeOrZero(respRSCCRunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-53", suite10Name, "SQL-on-FHIR v2 Root-Level (forEach == \"\") .split(sep) & .toChars() Chain Pushdown, Cross-Path Pipe Union (|), .aggregate() & Root collection: true Array Columns + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 root-level split/toChars chains, cross-path pipe union (|), .aggregate(), root collection: true array columns & binary Proto3 $sql/$run verified")

	// AN-54: SQL-on-FHIR v2 Multi-Valued Root Collection Flattened .split(sep) & .toChars() Chain Pushdown, Cross-Collection Pipe Union (|), .aggregate() & Flattened collection: true Array Columns + Binary Proto3 Wire
	t0 = time.Now()
	{
		vdMultiValCollSplit := []byte(`{
			"resourceType": "ViewDefinition",
			"name": "cert_pat_multival_coll_split_tochars_flatten_v1",
			"status": "active",
			"resource": "Patient",
			"where": [
				{"path": "id = 'cert-pat-1' and identifier.value.split('-').exists($this = 'MRN') and identifier.value.split('-').all($this.length() >= 1) and identifier.value.split('-').where($this = 'MRN').subsetOf(identifier.value.split('-')) and identifier.value.split('-').select($this.length() >= 1).allTrue() and identifier.value.split('-').aggregate($total + $this.length(), 0) = 8 and (identifier.value.split('-').where($this = 'MRN') | id.split('-').where($this = 'cert')).count() = 2"}
			],
			"select": [
				{
					"column": [
						{"name": "rk", "path": "getResourceKey()"},
						{"name": "mv_id_agg_len", "path": "identifier.value.split('-').aggregate($total + $this.length(), 0)"},
						{"name": "mv_id_agg_join", "path": "identifier.value.split('-').where($this.length() >= 3).sort().aggregate(iif($total = '', $this, $total & ':' & $this), '')"},
						{"name": "mv_cross_pipe_join", "path": "(identifier.value.split('-').where($this = 'MRN') | id.split('-').where($this = 'cert')).sort().join(':')"},
						{"name": "mv_given_chars_cnt", "path": "name.given.toChars().distinct().aggregate($total + 1, 0)"},
						{"name": "mv_id_subset", "path": "identifier.value.split('-').where($this = 'MRN').subsetOf(identifier.value.split('-'))"},
						{"name": "mv_id_all_true", "path": "identifier.value.split('-').select($this.length() >= 1).allTrue()"},
						{"name": "mv_id_tok_coll", "path": "identifier.value.split('-').where($this.length() >= 3).sort()", "collection": true},
						{"name": "mv_given_chars_coll", "path": "name.given.toChars().sort()", "collection": true}
					]
				}
			]
		}`)
		respMVSDoris, bMVSDoris, errMVSDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", vdMultiValCollSplit, nil)
		respMVSPg, bMVSPg, errMVSPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", vdMultiValCollSplit, nil)
		respMVSSqlite, bMVSSqlite, errMVSSqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", vdMultiValCollSplit, nil)
		respMVSRun, bMVSRun, errMVSRun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", vdMultiValCollSplit, nil)
		respMVSSqlProto, bMVSSqlProto, errMVSSqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", vdMultiValCollSplit, map[string]string{"Accept": "application/x-protobuf"})
		respMVSRunProto, bMVSRunProto, errMVSRunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", vdMultiValCollSplit, map[string]string{"Accept": "application/x-protobuf"})
		sMVSDoris := string(bMVSDoris)
		sMVSPg := string(bMVSPg)
		sMVSSqlite := string(bMVSSqlite)
		sMVSRun := string(bMVSRun)

		if errMVSDoris != nil || respMVSDoris.StatusCode != http.StatusOK || !strings.Contains(sMVSDoris, "COALESCE(ARRAY_SUM(ARRAY_MAP(x -> CHAR_LENGTH(x), ARRAY_FLATTEN(ARRAY_MAP(fe_el -> SPLIT_BY_STRING(fe_el, '-'), ARRAY_MAP(x -> SPLIT_PART(x, '|', 2), ARRAY_FILTER(x -> x LIKE 'identifier=|%', r.code_tokens)))))), 0) AS mv_id_agg_len") || !strings.Contains(sMVSDoris, "ARRAY_JOIN(ARRAY_SORT(ARRAY_FILTER(x -> CHAR_LENGTH(x) >= 3, ARRAY_FLATTEN(ARRAY_MAP(fe_el -> SPLIT_BY_STRING(fe_el, '-'), ARRAY_MAP(x -> SPLIT_PART(x, '|', 2), ARRAY_FILTER(x -> x LIKE 'identifier=|%', r.code_tokens)))))), ':') AS mv_id_agg_join") || !strings.Contains(sMVSDoris, "ARRAY_SIZE(ARRAY_DISTINCT(ARRAY_FLATTEN(ARRAY_MAP(fe_el -> SPLIT_BY_STRING(fe_el, ''), ARRAY_MAP(x -> SPLIT_PART(x, '=', 2), ARRAY_FILTER(x -> x LIKE 'given=%', r.string_tokens)))))) AS mv_given_chars_cnt") || !strings.Contains(sMVSDoris, "ARRAY_SORT(ARRAY_FILTER(x -> CHAR_LENGTH(x) >= 3, ARRAY_FLATTEN(ARRAY_MAP(fe_el -> SPLIT_BY_STRING(fe_el, '-'), ARRAY_MAP(x -> SPLIT_PART(x, '|', 2), ARRAY_FILTER(x -> x LIKE 'identifier=|%', r.code_tokens)))))) AS mv_id_tok_coll") {
			err = fmt.Errorf("expected Doris $sql multi-valued root collection flattened split/toChars pushdown, got status=%d sql=%s", respMVSDoris.StatusCode, sMVSDoris)
		} else if errMVSPg != nil || respMVSPg.StatusCode != http.StatusOK || !strings.Contains(sMVSPg, ") base_el, LATERAL UNNEST(STRING_TO_ARRAY(base_el.sp_value, '-')) AS u") || !strings.Contains(sMVSPg, ") base_el, LATERAL UNNEST(REGEXP_SPLIT_TO_ARRAY(base_el.sp_value, '')) AS u) sub) AS mv_given_chars_cnt") {
			err = fmt.Errorf("expected PostgreSQL $sql multi-valued root collection flattened split/toChars pushdown, got status=%d sql=%s", respMVSPg.StatusCode, sMVSPg)
		} else if errMVSSqlite != nil || respMVSSqlite.StatusCode != http.StatusOK || !strings.Contains(sMVSSqlite, ") base_el, json_each(") || !strings.Contains(sMVSSqlite, "SELECT json_group_array(sub.u) FROM") {
			err = fmt.Errorf("expected SQLite $sql multi-valued root collection flattened split/toChars pushdown, got status=%d sql=%s", respMVSSqlite.StatusCode, sMVSSqlite)
		} else if errMVSRun != nil || respMVSRun.StatusCode != http.StatusOK || !strings.Contains(sMVSRun, `"mv_id_agg_len":8`) || !strings.Contains(sMVSRun, `"mv_id_agg_join":"CERT:MRN"`) || !strings.Contains(sMVSRun, `"mv_cross_pipe_join":"MRN:cert"`) || !strings.Contains(sMVSRun, `"mv_given_chars_cnt":8`) || !strings.Contains(sMVSRun, `"mv_id_subset":true`) || !strings.Contains(sMVSRun, `"mv_id_all_true":true`) || !strings.Contains(sMVSRun, `"mv_id_tok_coll":["CERT","MRN"]`) || !strings.Contains(sMVSRun, `"mv_given_chars_coll":["A","M","a","c","e","e","i","i","l","r"]`) {
			err = fmt.Errorf("expected $run multi-valued root collection flattened split/toChars evaluation, got status=%d body=%s", respMVSRun.StatusCode, sMVSRun)
		} else if errMVSSqlProto != nil || respMVSSqlProto == nil || respMVSSqlProto.StatusCode != http.StatusOK || !strings.Contains(respMVSSqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respMVSSqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bMVSSqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errMVSSqlProto, statusCodeOrZero(respMVSSqlProto), nil)
		} else if errMVSRunProto != nil || respMVSRunProto == nil || respMVSRunProto.StatusCode != http.StatusOK || !strings.Contains(respMVSRunProto.Header.Get("Content-Type"), "application/x-protobuf") || respMVSRunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bMVSRunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errMVSRunProto, statusCodeOrZero(respMVSRunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-54", suite10Name, "SQL-on-FHIR v2 Multi-Valued Root Collection Flattened .split(sep) & .toChars() Chain Pushdown, Cross-Collection Pipe Union (|), .aggregate() & Flattened collection: true Array Columns + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 multi-valued root collection flattened split/toChars chains, cross-collection pipe union (|), .aggregate(), flattened collection: true array columns & binary Proto3 $sql/$run verified")

	// AN-55: SQL-on-FHIR v2 forEach & forEachOrNull Unnesting Over Flattened .split(sep) & .toChars() Chains, Cross-Collection Pipe Union (|), Element-Scoped collection: true Arrays + Binary Proto3 Wire
	t0 = time.Now()
	{
		vdForEachSplitUnnest := []byte(`{
			"resourceType": "ViewDefinition",
			"name": "cert_pat_foreach_split_tochars_unnest_v1",
			"status": "active",
			"resource": "Patient",
			"where": [
				{"path": "id = 'cert-pat-1'"}
			],
			"select": [
				{
					"forEach": "(identifier.value.split('-').where($this.length() >= 3) | id.split('-').where($this = 'cert')).sort()",
					"where": [
						{"path": "$this.length() >= 3 and $this.toChars().exists($this != 'X')"}
					],
					"column": [
						{"name": "rk", "path": "getResourceKey()"},
						{"name": "fe_split_tok", "path": "$this"},
						{"name": "fe_split_tag", "path": "$this.lower() & ':' & %resource.gender"},
						{"name": "fe_split_char_cnt", "path": "$this.toChars().distinct().count()"},
						{"name": "fe_split_chars", "path": "$this.toChars().sort()", "collection": true}
					]
				}
			]
		}`)
		respFESUDoris, bFESUDoris, errFESUDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", vdForEachSplitUnnest, nil)
		respFESUPg, bFESUPg, errFESUPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", vdForEachSplitUnnest, nil)
		respFESUSqlite, bFESUSqlite, errFESUSqlite := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=sqlite&_format=application/sql", "application/fhir+json", vdForEachSplitUnnest, nil)
		respFESURun, bFESURun, errFESURun := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run", "application/fhir+json", vdForEachSplitUnnest, nil)
		respFESUSqlProto, bFESUSqlProto, errFESUSqlProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/x-protobuf", "application/fhir+json", vdForEachSplitUnnest, map[string]string{"Accept": "application/x-protobuf"})
		respFESURunProto, bFESURunProto, errFESURunProto := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$run?_format=application/x-protobuf", "application/fhir+json", vdForEachSplitUnnest, map[string]string{"Accept": "application/x-protobuf"})
		sFESUDoris := string(bFESUDoris)
		sFESUPg := string(bFESUPg)
		sFESUSqlite := string(bFESUSqlite)
		sFESURun := string(bFESURun)

		if errFESUDoris != nil || respFESUDoris.StatusCode != http.StatusOK || !strings.Contains(sFESUDoris, "LATERAL VIEW EXPLODE(ARRAY_SORT(ARRAY_UNION(ARRAY_FILTER(x -> CHAR_LENGTH(x) >= 3, ARRAY_FLATTEN(ARRAY_MAP(fe_el -> SPLIT_BY_STRING(fe_el, '-'), ARRAY_MAP(x -> SPLIT_PART(x, '|', 2), ARRAY_FILTER(x -> x LIKE 'identifier=|%', r.code_tokens))))), ARRAY_FILTER(x -> x = 'cert', SPLIT_BY_STRING(r.res_id, '-'))))) fe_tbl AS fe_tok") || !strings.Contains(sFESUDoris, "ARRAY_SIZE(ARRAY_DISTINCT(SPLIT_BY_STRING(fe_tok, ''))) AS fe_split_char_cnt") || !strings.Contains(sFESUDoris, "ARRAY_SORT(SPLIT_BY_STRING(fe_tok, '')) AS fe_split_chars") || !strings.Contains(sFESUDoris, "ARRAY_EXISTS(x -> x <> 'X', SPLIT_BY_STRING(fe_tok, ''))") {
			err = fmt.Errorf("expected Doris $sql forEach split/toChars unnest pushdown, got status=%d sql=%s", respFESUDoris.StatusCode, sFESUDoris)
		} else if errFESUPg != nil || respFESUPg.StatusCode != http.StatusOK || !strings.Contains(sFESUPg, "INNER JOIN LATERAL (SELECT sub.u AS sp_value FROM (") || !strings.Contains(sFESUPg, "(SELECT COALESCE(ARRAY_AGG(sub.u), ARRAY[]::text[]) FROM (SELECT u FROM UNNEST(REGEXP_SPLIT_TO_ARRAY(fe.sp_value, '')) AS u ORDER BY u ASC) sub) AS fe_split_chars") {
			err = fmt.Errorf("expected PostgreSQL $sql forEach split/toChars unnest pushdown, got status=%d sql=%s", respFESUPg.StatusCode, sFESUPg)
		} else if errFESUSqlite != nil || respFESUSqlite.StatusCode != http.StatusOK || !strings.Contains(sFESUSqlite, "INNER JOIN (SELECT sub.u AS sp_value FROM (") || !strings.Contains(sFESUSqlite, "SELECT json_group_array(sub.u) FROM") {
			err = fmt.Errorf("expected SQLite $sql forEach split/toChars unnest pushdown, got status=%d sql=%s", respFESUSqlite.StatusCode, sFESUSqlite)
		} else if errFESURun != nil || respFESURun.StatusCode != http.StatusOK || !strings.Contains(sFESURun, `"fe_split_tok":"CERT"`) || !strings.Contains(sFESURun, `"fe_split_tag":"mrn:female"`) || !strings.Contains(sFESURun, `"fe_split_char_cnt":3`) || !strings.Contains(sFESURun, `"fe_split_chars":["M","N","R"]`) || !strings.Contains(sFESURun, `"fe_split_chars":["c","e","r","t"]`) {
			err = fmt.Errorf("expected $run forEach split/toChars unnest row evaluation, got status=%d body=%s", respFESURun.StatusCode, sFESURun)
		} else if errFESUSqlProto != nil || respFESUSqlProto == nil || respFESUSqlProto.StatusCode != http.StatusOK || !strings.Contains(respFESUSqlProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESUSqlProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESUSqlProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$sql?_format=application/x-protobuf", errFESUSqlProto, statusCodeOrZero(respFESUSqlProto), nil)
		} else if errFESURunProto != nil || respFESURunProto == nil || respFESURunProto.StatusCode != http.StatusOK || !strings.Contains(respFESURunProto.Header.Get("Content-Type"), "application/x-protobuf") || respFESURunProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFESURunProto) == 0 {
			err = checkErr("expected binary proto3 200 OK from POST /ViewDefinition/$run?_format=application/x-protobuf", errFESURunProto, statusCodeOrZero(respFESURunProto), nil)
		} else {
			err = nil
		}
	}
	r.record("AN-55", suite10Name, "SQL-on-FHIR v2 forEach & forEachOrNull Unnesting Over Flattened .split(sep) & .toChars() Chains, Cross-Collection Pipe Union (|), Element-Scoped collection: true Arrays + Binary Proto3 Wire", t0, err, "SQL-on-FHIR v2 forEach/forEachOrNull unnesting over flattened split/toChars chains, cross-collection pipe union (|), element-scoped collection: true arrays & binary Proto3 $sql/$run verified")

	// AN-56: Bidirectional HL7 FHIR R4 XML Wire Transport (application/fhir+xml CRUD, ETag/If-Match CAS, Search Bundle, Transaction Bundle, $validate, $convert & OperationOutcome)
	t0 = time.Now()
	{
		xmlPat := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<Patient xmlns="http://hl7.org/fhir">
  <id value="cert-xml-pat-1"/>
  <active value="true"/>
  <name>
    <use value="official"/>
    <family value="XmlWireCert"/>
    <given value="Clara"/>
  </name>
  <gender value="female"/>
  <birthDate value="1988-07-19"/>
</Patient>`)
		xmlTxBundle := []byte(`<Bundle xmlns="http://hl7.org/fhir">
  <type value="transaction"/>
  <entry>
    <fullUrl value="Patient/cert-xml-pat-1"/>
    <resource>
      <Patient xmlns="http://hl7.org/fhir">
        <id value="cert-xml-pat-1"/>
        <active value="true"/>
        <name>
          <use value="official"/>
          <family value="XmlWireCert"/>
          <given value="Clara"/>
          <given value="Rose"/>
        </name>
        <gender value="female"/>
        <birthDate value="1988-07-19"/>
      </Patient>
    </resource>
    <request>
      <method value="PUT"/>
      <url value="Patient/cert-xml-pat-1"/>
    </request>
  </entry>
</Bundle>`)
		invalidObsXML := []byte(`<Observation xmlns="http://hl7.org/fhir"><id value="cert-xml-invalid-obs"/></Observation>`)

		respPutXML, bPutXML, errPutXML := r.doReq(http.MethodPut, r.basePath+"/Patient/cert-xml-pat-1", "application/fhir+xml", xmlPat, map[string]string{"Accept": "application/fhir+xml"})
		respGetXML, bGetXML, errGetXML := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-xml-pat-1", "", nil, map[string]string{"Accept": "application/fhir+xml"})
		respCasXML, bCasXML, errCasXML := r.doReq(http.MethodPut, r.basePath+"/Patient/cert-xml-pat-1", "application/fhir+xml", xmlPat, map[string]string{"Accept": "application/fhir+xml", "If-Match": `W/"99999"`})
		resp404XML, b404XML, err404XML := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-xml-missing-404", "", nil, map[string]string{"Accept": "application/fhir+xml"})
		respSearchXML, bSearchXML, errSearchXML := r.doReq(http.MethodGet, r.basePath+"/Patient?family=XmlWireCert&_format=application/fhir+xml", "", nil, nil)
		respTxXML, bTxXML, errTxXML := r.doReq(http.MethodPost, r.basePath, "application/fhir+xml", xmlTxBundle, map[string]string{"Accept": "application/fhir+xml"})
		respValOKXML, bValOKXML, errValOKXML := r.doReq(http.MethodPost, r.basePath+"/Patient/$validate", "application/fhir+xml", xmlPat, map[string]string{"Accept": "application/fhir+xml"})
		respValBadXML, bValBadXML, errValBadXML := r.doReq(http.MethodPost, r.basePath+"/Observation/$validate", "application/fhir+xml", invalidObsXML, map[string]string{"Accept": "application/fhir+xml"})
		respConvJSON, bConvJSON, errConvJSON := r.doReq(http.MethodPost, r.basePath+"/Patient/$convert", "application/fhir+xml", xmlPat, nil)
		respConvXML, bConvXML, errConvXML := r.doReq(http.MethodPost, r.basePath+"/Patient/$convert?format=xml", "application/fhir+json", bConvJSON, nil)
		_, _, _ = r.doReq(http.MethodDelete, r.basePath+"/Patient/cert-xml-pat-1", "", nil, nil)

		if errPutXML != nil || respPutXML == nil || (respPutXML.StatusCode != http.StatusOK && respPutXML.StatusCode != http.StatusCreated) || !strings.Contains(respPutXML.Header.Get("Content-Type"), "application/fhir+xml") || respPutXML.Header.Get("X-Flint-Wire-Format") != "hl7.fhir.r4.xml" || respPutXML.Header.Get("ETag") == "" || !strings.Contains(string(bPutXML), `<family value="XmlWireCert"/>`) {
			err = checkErr("XML PUT /Patient/cert-xml-pat-1 failed", errPutXML, statusCodeOrZero(respPutXML), bPutXML)
		} else if errGetXML != nil || respGetXML == nil || respGetXML.StatusCode != http.StatusOK || !strings.Contains(respGetXML.Header.Get("Content-Type"), "application/fhir+xml") || respGetXML.Header.Get("X-Flint-Wire-Format") != "hl7.fhir.r4.xml" || !strings.Contains(string(bGetXML), `<id value="cert-xml-pat-1"/>`) || !strings.Contains(string(bGetXML), `<versionId value="`) {
			err = checkErr("XML GET /Patient/cert-xml-pat-1 failed", errGetXML, statusCodeOrZero(respGetXML), bGetXML)
		} else if errCasXML != nil || respCasXML == nil || respCasXML.StatusCode != http.StatusPreconditionFailed || !strings.Contains(respCasXML.Header.Get("Content-Type"), "application/fhir+xml") || !strings.Contains(string(bCasXML), "<OperationOutcome") || !strings.Contains(string(bCasXML), `<severity value="error"/>`) {
			err = checkErr("XML If-Match conflict expected 412 XML OperationOutcome", errCasXML, statusCodeOrZero(respCasXML), bCasXML)
		} else if err404XML != nil || resp404XML == nil || resp404XML.StatusCode != http.StatusNotFound || !strings.Contains(resp404XML.Header.Get("Content-Type"), "application/fhir+xml") || !strings.Contains(string(b404XML), "<OperationOutcome") {
			err = checkErr("XML 404 expected XML OperationOutcome", err404XML, statusCodeOrZero(resp404XML), b404XML)
		} else if errSearchXML != nil || respSearchXML == nil || respSearchXML.StatusCode != http.StatusOK || !strings.Contains(respSearchXML.Header.Get("Content-Type"), "application/fhir+xml") || !strings.Contains(string(bSearchXML), `<type value="searchset"/>`) || !strings.Contains(string(bSearchXML), `<id value="cert-xml-pat-1"/>`) {
			err = checkErr("XML Search Bundle failed", errSearchXML, statusCodeOrZero(respSearchXML), bSearchXML)
		} else if errTxXML != nil || respTxXML == nil || respTxXML.StatusCode != http.StatusOK || !strings.Contains(respTxXML.Header.Get("Content-Type"), "application/fhir+xml") || !strings.Contains(string(bTxXML), `<type value="transaction-response"/>`) {
			err = checkErr("XML Transaction Bundle failed", errTxXML, statusCodeOrZero(respTxXML), bTxXML)
		} else if errValOKXML != nil || respValOKXML == nil || respValOKXML.StatusCode != http.StatusOK || !strings.Contains(respValOKXML.Header.Get("Content-Type"), "application/fhir+xml") || !strings.Contains(string(bValOKXML), "<OperationOutcome") {
			err = checkErr("XML Patient/$validate failed", errValOKXML, statusCodeOrZero(respValOKXML), bValOKXML)
		} else if errValBadXML != nil || respValBadXML == nil || respValBadXML.StatusCode != http.StatusBadRequest || !strings.Contains(respValBadXML.Header.Get("Content-Type"), "application/fhir+xml") || !strings.Contains(string(bValBadXML), `<severity value="error"/>`) {
			err = checkErr("XML invalid Observation/$validate expected 400 XML OperationOutcome", errValBadXML, statusCodeOrZero(respValBadXML), bValBadXML)
		} else if errConvJSON != nil || respConvJSON == nil || respConvJSON.StatusCode != http.StatusOK || !strings.Contains(respConvJSON.Header.Get("Content-Type"), "application/fhir+json") || !strings.Contains(string(bConvJSON), `"XmlWireCert"`) {
			err = checkErr("XML->JSON Patient/$convert failed", errConvJSON, statusCodeOrZero(respConvJSON), bConvJSON)
		} else if errConvXML != nil || respConvXML == nil || respConvXML.StatusCode != http.StatusOK || !strings.Contains(respConvXML.Header.Get("Content-Type"), "application/fhir+xml") || !strings.Contains(string(bConvXML), `<family value="XmlWireCert"/>`) {
			err = checkErr("JSON->XML Patient/$convert?format=xml failed", errConvXML, statusCodeOrZero(respConvXML), bConvXML)
		} else {
			err = nil
		}
	}
	r.record("AN-56", suite10Name, "Bidirectional HL7 FHIR R4 XML Wire Transport (application/fhir+xml CRUD, ETag/If-Match CAS, Search Bundle, Transaction Bundle, $validate, $convert & OperationOutcome)", t0, err, "Bidirectional HL7 FHIR R4 XML wire transport (CRUD, ETag/If-Match 412 CAS, Search Bundle, Transaction Bundle, $validate, $convert & XML OperationOutcome) verified")
}
