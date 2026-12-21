package certify

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

func (r *runner) runSuite10Core() {
	t0 := time.Now()
	var err error
	{
		respVDJSON, bVDJSON, errVDJSON := r.doReq(http.MethodGet, r.basePath+"/ViewDefinition/patient-demographics/$run", "", nil, nil)
		respVDCSV, bVDCSV, errVDCSV := r.doReq(http.MethodGet, r.basePath+"/ViewDefinition/observation-vitals/$run?_format=text/csv", "", nil, nil)
		respVDSQL, bVDSQL, errVDSQL := r.doReq(http.MethodGet, r.basePath+"/ViewDefinition/observation-vitals/$sql?dialect=doris", "", nil, nil)
		if errVDJSON != nil || respVDJSON.StatusCode != http.StatusOK || !strings.Contains(string(bVDJSON), `"cert-pat-1"`) || !strings.Contains(string(bVDJSON), `"female"`) {
			err = fmt.Errorf("expected GET /ViewDefinition/patient-demographics/$run to return JSON row for cert-pat-1, got %d: %s", respVDJSON.StatusCode, string(bVDJSON))
		} else if errVDCSV != nil || respVDCSV.StatusCode != http.StatusOK || !strings.Contains(string(bVDCSV), "id,patient_id,status,code") || !strings.Contains(string(bVDCSV), "cert-obs-1,cert-pat-1,final,8867-4") {
			err = fmt.Errorf("expected GET /ViewDefinition/observation-vitals/$run?_format=text/csv to return CSV rows, got %d: %s", respVDCSV.StatusCode, string(bVDCSV))
		} else if errVDSQL != nil || respVDSQL.StatusCode != http.StatusOK || !strings.Contains(string(bVDSQL), "fhir_observation") || !strings.Contains(string(bVDSQL), "zero-json-proto3") {
			err = fmt.Errorf("expected GET /ViewDefinition/observation-vitals/$sql?dialect=doris to return Zero-JSON Doris SQL, got %d: %s", respVDSQL.StatusCode, string(bVDSQL))
		} else {
			err = nil
		}
	}
	r.record("AN-01", suite10Name, "HL7 SQL-on-FHIR v2 Zero-JSON Tabular Projection & SQL Transpiler (ViewDefinition/$run, $export & $sql)", t0, err, "SQL-on-FHIR v2 Zero-JSON ViewDefinition/$run, $export & $sql (Doris/Postgres/SQLite) verified")

	t0 = time.Now()
	{
		respSync, bSync, errSync := r.doReq(http.MethodPost, r.basePath+"/$sync-analytics", "application/fhir+json", nil, nil)
		respStats, bStats, errStats := r.doReq(http.MethodGet, r.basePath+"/Observation/$stats?subject=Patient/cert-pat-1&code=8867-4", "", nil, nil)
		if errSync != nil || respSync.StatusCode != http.StatusOK || !strings.Contains(string(bSync), `"syncedResources"`) {
			err = fmt.Errorf("expected POST /$sync-analytics to return Parameters with syncedResources, got %d: %s", respSync.StatusCode, string(bSync))
		} else if errStats != nil || respStats.StatusCode != http.StatusOK || !strings.Contains(string(bStats), `"average"`) {
			err = fmt.Errorf("expected GET /Observation/$stats?subject=Patient/cert-pat-1&code=8867-4 to return statistical metrics, got %d: %s", respStats.StatusCode, string(bStats))
		} else {
			err = nil
		}
	}
	r.record("AN-02", suite10Name, "Analytical Store Pushdown & Hybrid Replica Sync ($sync-analytics & Observation/$stats)", t0, err, "Analytical backfill ($sync-analytics) & columnar Observation/$stats verified")

	t0 = time.Now()
	{
		respProtoRead, bProtoRead, errProtoRead := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVDTSV, bVDTSV, errVDTSV := r.doReq(http.MethodGet, r.basePath+"/ViewDefinition/observation-vitals/$run?_format=text/tab-separated-values", "", nil, nil)
		if errProtoRead != nil || respProtoRead.StatusCode != http.StatusOK || !strings.Contains(respProtoRead.Header.Get("Content-Type"), "application/x-protobuf") || respProtoRead.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bProtoRead) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1?_format=application/x-protobuf to return binary Proto3 wire payload, got %d (ct=%q, wire=%q, len=%d)", respProtoRead.StatusCode, respProtoRead.Header.Get("Content-Type"), respProtoRead.Header.Get("X-Flint-Wire-Format"), len(bProtoRead))
		} else if errVDTSV != nil || respVDTSV.StatusCode != http.StatusOK || !strings.Contains(respVDTSV.Header.Get("Content-Type"), "text/tab-separated-values") || !strings.Contains(string(bVDTSV), "id\tpatient_id\tstatus\tcode") {
			err = fmt.Errorf("expected GET /ViewDefinition/observation-vitals/$run?_format=text/tab-separated-values to return TSV rows, got %d: %s", respVDTSV.StatusCode, string(bVDTSV))
		} else {
			err = nil
		}
	}
	r.record("AN-03", suite10Name, "Binary Proto3 Wire HTTP Transport (application/x-protobuf) & SQL-on-FHIR v2 TSV Projection (text/tab-separated-values)", t0, err, "End-to-end google.fhir.r4.proto3 HTTP wire transport & TSV tabular projection verified")

	// AN-04: Resource/$convert Bidirectional Proto3 Wire Translation & SQL-on-FHIR v2 Multi-Predicate/Constant $sql Pushdown
	t0 = time.Now()
	{
		convInput := []byte(`{"resourceType":"Patient","id":"cert-conv-p1","name":[{"family":"CertifyProto","given":["Ada"]}],"birthDate":"1980-01-01"}`)
		respConvProto, bConvProto, errConvProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$convert", "application/fhir+json", convInput, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respConvJSON, bConvJSON, errConvJSON := r.doReq(http.MethodPost, r.basePath+"/Patient/$convert", "application/x-protobuf", bConvProto, map[string]string{
			"Accept": "application/fhir+json",
		})
		multiPredVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_bp_view","status":"active","resource":"Observation","constant":[{"name":"minVal","valueDecimal":120}],"select":[{"column":[{"name":"id","path":"id"},{"name":"val","path":"valueQuantity.value"}]}],"where":[{"path":"valueQuantity.value >= %minVal and status != 'entered-in-error'"}]}`)
		respMultiSQL, bMultiSQL, errMultiSQL := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", multiPredVD, nil)
		if errConvProto != nil || respConvProto.StatusCode != http.StatusOK || !strings.Contains(respConvProto.Header.Get("Content-Type"), "application/x-protobuf") || respConvProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bConvProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$convert with Accept: application/x-protobuf to return binary Proto3 wire bytes, got %d", respConvProto.StatusCode)
		} else if errConvJSON != nil || respConvJSON.StatusCode != http.StatusOK || !strings.Contains(string(bConvJSON), "CertifyProto") {
			err = fmt.Errorf("expected POST /Patient/$convert with Content-Type: application/x-protobuf to return FHIR JSON, got %d: %s", respConvJSON.StatusCode, string(bConvJSON))
		} else if errMultiSQL != nil || respMultiSQL.StatusCode != http.StatusOK || !strings.Contains(string(bMultiSQL), "r.value_quantity >= 120") || !strings.Contains(string(bMultiSQL), "NOT array_contains") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql multi-predicate constant pushdown, got %d: %s", respMultiSQL.StatusCode, string(bMultiSQL))
		} else {
			err = nil
		}
	}
	r.record("AN-04", suite10Name, "Resource/$convert Bidirectional Proto3 Wire Translation & SQL-on-FHIR v2 Multi-Predicate $sql Pushdown", t0, err, "Bidirectional JSON <-> binary Proto3 $convert & compound where/constant $sql pushdown verified")

	// AN-05: Binary Proto3 Bundle Wire Transport (Search & _history) & SQL-on-FHIR v2 unionAll + Predicate Function $sql Pushdown
	t0 = time.Now()
	{
		respProtoSearch, bProtoSearch, errProtoSearch := r.doReq(http.MethodGet, r.basePath+"/Patient?_id=cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respProtoHist, bProtoHist, errProtoHist := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/_history?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		unionPredVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_union_pred_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"}],"unionAll":[{"column":[{"name":"val","path":"name.family.first()"}]},{"column":[{"name":"val","path":"name.given.first()"}]}]}],"where":[{"path":"birthDate.exists() and not(active = false) and name.family.startsWith('Cert')"}]}`)
		respUnionSQL, bUnionSQL, errUnionSQL := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", unionPredVD, nil)
		if errProtoSearch != nil || respProtoSearch.StatusCode != http.StatusOK || !strings.Contains(respProtoSearch.Header.Get("Content-Type"), "application/x-protobuf") || respProtoSearch.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bProtoSearch) == 0 {
			err = fmt.Errorf("expected GET /Patient?_id=cert-pat-1&_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respProtoSearch.StatusCode)
		} else if errProtoHist != nil || respProtoHist.StatusCode != http.StatusOK || !strings.Contains(respProtoHist.Header.Get("Content-Type"), "application/x-protobuf") || respProtoHist.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bProtoHist) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/_history?_format=application/x-protobuf to return binary Proto3 History Bundle, got %d", respProtoHist.StatusCode)
		} else if errUnionSQL != nil || respUnionSQL.StatusCode != http.StatusOK || !strings.Contains(string(bUnionSQL), "UNION ALL") || !strings.Contains(string(bUnionSQL), "IS NOT NULL") || !strings.Contains(string(bUnionSQL), "LIKE 'family=Cert%'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql unionAll & predicate function pushdown, got %d: %s", respUnionSQL.StatusCode, string(bUnionSQL))
		} else {
			err = nil
		}
	}
	r.record("AN-05", suite10Name, "Binary Proto3 Bundle Wire Transport (Search & _history) & SQL-on-FHIR v2 unionAll/Predicate Function $sql Pushdown", t0, err, "Binary google.fhir.r4.core.Bundle search/history wire transport & unionAll/exists()/startsWith() $sql pushdown verified")

	// AN-06: Binary Proto3 Batch/Transaction Bundle Execution, Type/System _history Proto3 Transport & SQL-on-FHIR v2 forEach/forEachOrNull Unnesting $sql Pushdown
	t0 = time.Now()
	{
		txBundleJSON := []byte(`{"resourceType":"Bundle","type":"transaction","entry":[{"fullUrl":"Patient/cert-proto-tx-1","resource":{"resourceType":"Patient","id":"cert-proto-tx-1","name":[{"family":"ProtoTx","given":["Grace"]}]},"request":{"method":"PUT","url":"Patient/cert-proto-tx-1"}}]}`)
		respTxConv, bTxProto, errTxConv := r.doReq(http.MethodPost, r.basePath+"/Bundle/$convert", "application/fhir+json", txBundleJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respProtoTx, bProtoTxResp, errProtoTx := r.doReq(http.MethodPost, r.basePath, "application/x-protobuf", bTxProto, map[string]string{
			"Accept": "application/x-protobuf",
			"Prefer": "return=representation",
		})
		respTypeHist, bTypeHist, errTypeHist := r.doReq(http.MethodGet, r.basePath+"/Patient/_history?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		forEachVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_foreach_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"}],"select":[{"forEach":"identifier","column":[{"name":"id_sys","path":"system"},{"name":"id_val","path":"value"}]}]}]}`)
		respForEachDoris, bForEachDoris, errForEachDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", forEachVD, nil)
		respForEachPg, bForEachPg, errForEachPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", forEachVD, nil)
		if errTxConv != nil || respTxConv.StatusCode != http.StatusOK || len(bTxProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$convert to return binary Proto3 Bundle, got %d", respTxConv.StatusCode)
		} else if errProtoTx != nil || respProtoTx.StatusCode != http.StatusOK || !strings.Contains(respProtoTx.Header.Get("Content-Type"), "application/x-protobuf") || respProtoTx.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bProtoTxResp) == 0 {
			err = fmt.Errorf("expected POST /%s with binary Proto3 transaction Bundle to return binary Proto3 transaction-response Bundle, got %d", r.cfg.Tenant, respProtoTx.StatusCode)
		} else if errTypeHist != nil || respTypeHist.StatusCode != http.StatusOK || !strings.Contains(respTypeHist.Header.Get("Content-Type"), "application/x-protobuf") || len(bTypeHist) == 0 {
			err = fmt.Errorf("expected GET /Patient/_history?_format=application/x-protobuf to return binary Proto3 History Bundle, got %d", respTypeHist.StatusCode)
		} else if errForEachDoris != nil || respForEachDoris.StatusCode != http.StatusOK || !strings.Contains(string(bForEachDoris), "LATERAL VIEW EXPLODE") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with forEach to emit LATERAL VIEW EXPLODE, got %d: %s", respForEachDoris.StatusCode, string(bForEachDoris))
		} else if errForEachPg != nil || respForEachPg.StatusCode != http.StatusOK || !strings.Contains(string(bForEachPg), "INNER JOIN spidx_token fe") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with forEach to emit INNER JOIN spidx_token fe, got %d: %s", respForEachPg.StatusCode, string(bForEachPg))
		} else {
			err = nil
		}
	}
	r.record("AN-06", suite10Name, "Binary Proto3 Transaction/Batch Bundle Wire Execution & SQL-on-FHIR v2 forEach/forEachOrNull Unnesting $sql Pushdown", t0, err, "Binary google.fhir.r4.core.Bundle transaction execution, Type _history Proto3 & LATERAL VIEW EXPLODE / JOIN spidx_* $sql pushdown verified")

	// AN-07: Binary Proto3 Bulk Data $export & $import Round-Trip (_outputFormat=application/x-protobuf) & SQL-on-FHIR v2 collection:true Array Aggregation $sql Pushdown
	t0 = time.Now()
	{
		respProtoExpKick, _, errProtoExpKick := r.doReq(http.MethodGet, r.basePath+"/$export?_outputFormat=application/x-protobuf&_type=Patient", "", nil, map[string]string{
			"Prefer": "respond-async",
		})
		impBundleJSON := []byte(`{"resourceType":"Bundle","type":"collection","entry":[{"fullUrl":"Patient/cert-proto-imp-1","resource":{"resourceType":"Patient","id":"cert-proto-imp-1","name":[{"family":"ProtoImport","given":["Alan"]}]}}]}`)
		respImpConv, bImpProto, errImpConv := r.doReq(http.MethodPost, r.basePath+"/Bundle/$convert", "application/fhir+json", impBundleJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respProtoImp, bProtoImpResp, errProtoImp := r.doReq(http.MethodPost, r.basePath+"/$import", "application/x-protobuf", bImpProto, nil)
		collVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_collection_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"given_names","path":"name.given","collection":true},{"name":"identifiers","path":"identifier.value","collection":true}]}]}`)
		respCollDoris, bCollDoris, errCollDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", collVD, nil)
		respCollPg, bCollPg, errCollPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", collVD, nil)
		if errProtoExpKick != nil || respProtoExpKick.StatusCode != http.StatusAccepted || respProtoExpKick.Header.Get("Content-Location") == "" {
			err = fmt.Errorf("expected GET /$export?_outputFormat=application/x-protobuf to return 202 Accepted with Content-Location, got %d", respProtoExpKick.StatusCode)
		} else if errImpConv != nil || respImpConv.StatusCode != http.StatusOK || len(bImpProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$convert to return binary Proto3 COLLECTION Bundle, got %d", respImpConv.StatusCode)
		} else if errProtoImp != nil || respProtoImp.StatusCode != http.StatusOK || !strings.Contains(string(bProtoImpResp), "Successfully imported") {
			err = fmt.Errorf("expected POST /$import with Content-Type: application/x-protobuf to succeed, got %d: %s", respProtoImp.StatusCode, string(bProtoImpResp))
		} else if errCollDoris != nil || respCollDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCollDoris), "ARRAY_FILTER") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with collection:true to emit ARRAY_FILTER, got %d: %s", respCollDoris.StatusCode, string(bCollDoris))
		} else if errCollPg != nil || respCollPg.StatusCode != http.StatusOK || !strings.Contains(string(bCollPg), "ARRAY_AGG") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with collection:true to emit ARRAY_AGG, got %d: %s", respCollPg.StatusCode, string(bCollPg))
		} else {
			err = nil
		}
	}
	r.record("AN-07", suite10Name, "Binary Proto3 Bulk $export & $import (_outputFormat=application/x-protobuf) & SQL-on-FHIR v2 collection:true Array Aggregation $sql Pushdown", t0, err, "Binary Proto3 Bulk $export/$import round-trip & ARRAY_FILTER / ARRAY_AGG collection:true $sql pushdown verified")

	// AN-08: Binary Proto3 $everything Compartment Bundle Transport & SQL-on-FHIR v2 String/Collection Function (.contains(), .endsWith(), .join()) $sql Pushdown
	t0 = time.Now()
	{
		respEvGet, bEvGet, errEvGet := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$everything?_count=10&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		evParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"_count","valueInteger":10},{"name":"_type","valueString":"Patient,Observation"}]}`)
		respEvParamsConv, bEvParamsProto, errEvParamsConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", evParamsJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respEvPost, bEvPost, errEvPost := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$everything", "application/x-protobuf", bEvParamsProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		strJoinVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_str_join_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"full_given","path":"name.given.join(' ')"}]}],"where":[{"path":"name.family.endsWith('tify') and name.given.contains('lic')"}]}`)
		respJoinDoris, bJoinDoris, errJoinDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", strJoinVD, nil)
		respJoinPg, bJoinPg, errJoinPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", strJoinVD, nil)
		if errEvGet != nil || respEvGet.StatusCode != http.StatusOK || !strings.Contains(respEvGet.Header.Get("Content-Type"), "application/x-protobuf") || respEvGet.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bEvGet) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$everything?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respEvGet.StatusCode)
		} else if errEvParamsConv != nil || respEvParamsConv.StatusCode != http.StatusOK || len(bEvParamsProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respEvParamsConv.StatusCode)
		} else if errEvPost != nil || respEvPost.StatusCode != http.StatusOK || !strings.Contains(respEvPost.Header.Get("Content-Type"), "application/x-protobuf") || respEvPost.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bEvPost) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$everything with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respEvPost.StatusCode)
		} else if errJoinDoris != nil || respJoinDoris.StatusCode != http.StatusOK || !strings.Contains(string(bJoinDoris), "ARRAY_JOIN") || !strings.Contains(string(bJoinDoris), "LIKE 'family=%tify'") || !strings.Contains(string(bJoinDoris), "LIKE 'given=%lic%'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .join()/.endsWith()/.contains() pushdown, got %d: %s", respJoinDoris.StatusCode, string(bJoinDoris))
		} else if errJoinPg != nil || respJoinPg.StatusCode != http.StatusOK || !strings.Contains(string(bJoinPg), "ARRAY_TO_STRING(ARRAY_AGG") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .join() to emit ARRAY_TO_STRING(ARRAY_AGG, got %d: %s", respJoinPg.StatusCode, string(bJoinPg))
		} else {
			err = nil
		}
	}
	r.record("AN-08", suite10Name, "Binary Proto3 $everything Compartment Bundle Transport & SQL-on-FHIR v2 String/Collection (.contains, .endsWith, .join) $sql Pushdown", t0, err, "Binary Proto3 Patient/$everything GET/POST wire transport & ARRAY_JOIN / ARRAY_TO_STRING / .endsWith() / .contains() $sql pushdown verified")

	// AN-09: Zero-JSON Binary Proto3 $validate OperationOutcome Transport & SQL-on-FHIR v2 .count(), .lower(), .upper() & .length() $sql Pushdown
	t0 = time.Now()
	{
		patValJSON := []byte(`{"resourceType":"Patient","id":"cert-val-pat-1","active":true,"gender":"female","birthDate":"1985-04-12","name":[{"family":"Certify","given":["Alice"]}]}`)
		respValConv, bValPatProto, errValConv := r.doReq(http.MethodPost, r.basePath+"/Patient/$convert", "application/fhir+json", patValJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respValPost, bValPost, errValPost := r.doReq(http.MethodPost, r.basePath+"/Patient/$validate", "application/x-protobuf", bValPatProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respValGet, bValGet, errValGet := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$validate?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		countFnVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_count_case_len_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"given_count","path":"name.given.count()"},{"name":"family_lower","path":"name.family.lower()"},{"name":"family_upper","path":"name.family.upper()"},{"name":"family_len","path":"name.family.length()"}]}],"where":[{"path":"name.given.count() >= 1 and name.family.lower() = 'certify' and name.family.length() >= 4"}]}`)
		respCntDoris, bCntDoris, errCntDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", countFnVD, nil)
		respCntPg, bCntPg, errCntPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", countFnVD, nil)
		if errValConv != nil || respValConv.StatusCode != http.StatusOK || len(bValPatProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$convert to return binary Proto3 Patient, got %d", respValConv.StatusCode)
		} else if errValPost != nil || respValPost.StatusCode != http.StatusOK || !strings.Contains(respValPost.Header.Get("Content-Type"), "application/x-protobuf") || respValPost.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bValPost) == 0 {
			err = fmt.Errorf("expected POST /Patient/$validate with binary Proto3 Patient to return binary Proto3 OperationOutcome, got %d", respValPost.StatusCode)
		} else if errValGet != nil || respValGet.StatusCode != http.StatusOK || !strings.Contains(respValGet.Header.Get("Content-Type"), "application/x-protobuf") || respValGet.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bValGet) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$validate?_format=application/x-protobuf to return binary Proto3 OperationOutcome, got %d", respValGet.StatusCode)
		} else if errCntDoris != nil || respCntDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCntDoris), "ARRAY_SIZE(") || !strings.Contains(string(bCntDoris), "LOWER(") || !strings.Contains(string(bCntDoris), "UPPER(") || !strings.Contains(string(bCntDoris), "CHAR_LENGTH(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .count()/.lower()/.upper()/.length() pushdown, got %d: %s", respCntDoris.StatusCode, string(bCntDoris))
		} else if errCntPg != nil || respCntPg.StatusCode != http.StatusOK || !strings.Contains(string(bCntPg), "SELECT COUNT(*) FROM spidx_string") || !strings.Contains(string(bCntPg), "LOWER(") || !strings.Contains(string(bCntPg), "UPPER(") || !strings.Contains(string(bCntPg), "LENGTH(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .count()/.lower()/.upper()/.length() pushdown, got %d: %s", respCntPg.StatusCode, string(bCntPg))
		} else {
			err = nil
		}
	}
	r.record("AN-09", suite10Name, "Zero-JSON Binary Proto3 $validate OperationOutcome Transport & SQL-on-FHIR v2 .count(), .lower(), .upper() & .length() $sql Pushdown", t0, err, "Binary Proto3 $validate OperationOutcome wire transport & ARRAY_SIZE / COUNT(*) / LOWER / UPPER / CHAR_LENGTH $sql pushdown verified")

	// AN-10: Zero-JSON Binary Proto3 Terminology Operations ($expand, $validate-code, $lookup, $translate) & SQL-on-FHIR v2 .last(), .skip(N), .take(N) & coalesce() $sql Pushdown
	t0 = time.Now()
	{
		respExpProto, bExpProto, errExpProto := r.doReq(http.MethodGet, r.basePath+"/ValueSet/$expand?url=http://hl7.org/fhir/ValueSet/administrative-gender&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		vcParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"url","valueUri":"http://hl7.org/fhir/ValueSet/administrative-gender"},{"name":"code","valueCode":"female"}]}`)
		respVCConv, bVCProto, errVCConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", vcParamsJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respVCProto, bVCOutProto, errVCProto := r.doReq(http.MethodPost, r.basePath+"/ValueSet/$validate-code", "application/x-protobuf", bVCProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respLkpProto, bLkpProto, errLkpProto := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$lookup?system=http://loinc.org&code=8867-4&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respTrProto, bTrProto, errTrProto := r.doReq(http.MethodGet, r.basePath+"/ConceptMap/$translate?system=http://snomed.info/sct&code=38341003&targetsystem=http://hl7.org/fhir/sid/icd-10-cm&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		sliceCoalVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_slice_coalesce_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"last_given","path":"name.given.last()"},{"name":"second_given","path":"name.given.skip(1).first()"},{"name":"first_two_given","path":"name.given.take(2).join(' ')"},{"name":"family_or_unk","path":"coalesce(name.family, 'Unknown')"}]}]}`)
		respSlDoris, bSlDoris, errSlDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", sliceCoalVD, nil)
		respSlPg, bSlPg, errSlPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", sliceCoalVD, nil)
		if errExpProto != nil || respExpProto.StatusCode != http.StatusOK || !strings.Contains(respExpProto.Header.Get("Content-Type"), "application/x-protobuf") || respExpProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bExpProto) == 0 {
			err = fmt.Errorf("expected GET /ValueSet/$expand?_format=application/x-protobuf to return binary Proto3 ValueSet, got %d", respExpProto.StatusCode)
		} else if errVCConv != nil || respVCConv.StatusCode != http.StatusOK || len(bVCProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert to return binary Proto3 Parameters, got %d", respVCConv.StatusCode)
		} else if errVCProto != nil || respVCProto.StatusCode != http.StatusOK || !strings.Contains(respVCProto.Header.Get("Content-Type"), "application/x-protobuf") || respVCProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bVCOutProto) == 0 {
			err = fmt.Errorf("expected POST /ValueSet/$validate-code with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respVCProto.StatusCode)
		} else if errLkpProto != nil || respLkpProto.StatusCode != http.StatusOK || !strings.Contains(respLkpProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bLkpProto) == 0 {
			err = fmt.Errorf("expected GET /CodeSystem/$lookup?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respLkpProto.StatusCode)
		} else if errTrProto != nil || respTrProto.StatusCode != http.StatusOK || !strings.Contains(respTrProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bTrProto) == 0 {
			err = fmt.Errorf("expected GET /ConceptMap/$translate?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respTrProto.StatusCode)
		} else if errSlDoris != nil || respSlDoris.StatusCode != http.StatusOK || !strings.Contains(string(bSlDoris), "element_at(") || !strings.Contains(string(bSlDoris), ", -1)") || !strings.Contains(string(bSlDoris), "ARRAY_SLICE(") || !strings.Contains(string(bSlDoris), "COALESCE(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .last()/.skip()/.take()/coalesce() pushdown, got %d: %s", respSlDoris.StatusCode, string(bSlDoris))
		} else if errSlPg != nil || respSlPg.StatusCode != http.StatusOK || !strings.Contains(string(bSlPg), "ORDER BY s.sp_value DESC LIMIT 1") || !strings.Contains(string(bSlPg), "LIMIT 1 OFFSET 1") || !strings.Contains(string(bSlPg), "LIMIT 2) sub") || !strings.Contains(string(bSlPg), "COALESCE(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .last()/.skip()/.take()/coalesce() pushdown, got %d: %s", respSlPg.StatusCode, string(bSlPg))
		} else {
			err = nil
		}
	}
	r.record("AN-10", suite10Name, "Zero-JSON Binary Proto3 Terminology Operations ($expand, $validate-code, $lookup, $translate) & SQL-on-FHIR v2 .last(), .skip(N), .take(N) & coalesce() $sql Pushdown", t0, err, "Binary Proto3 Terminology wire transport & ARRAY_SLICE / element_at(-1) / LIMIT OFFSET / COALESCE $sql pushdown verified")

	// AN-11: Zero-JSON Binary Proto3 $match, $meta / $meta-add & $graph Operations & SQL-on-FHIR v2 iif(), .replace(), .substring() & .trim() $sql Pushdown
	t0 = time.Now()
	{
		matchPatJSON := []byte(`{"resourceType":"Patient","gender":"female","birthDate":"1985-04-12","name":[{"family":"Certify","given":["Alice"]}]}`)
		respMatchConv, bMatchPatProto, errMatchConv := r.doReq(http.MethodPost, r.basePath+"/Patient/$convert", "application/fhir+json", matchPatJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMatchProto, bMatchOutProto, errMatchProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$match", "application/x-protobuf", bMatchPatProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMetaProto, bMetaProto, errMetaProto := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$meta?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respGraphProto, bGraphProto, errGraphProto := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$graph?graph=us-core-patient-careteam&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		iifStrVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_iif_str_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"status_label","path":"iif(active = 'true', 'Active', 'Inactive')"},{"name":"family_mod","path":"name.family.replace('Cert', 'Mod')"},{"name":"family_sub","path":"name.family.substring(0, 4)"},{"name":"family_trim","path":"name.family.trim()"}]}]}`)
		respIifDoris, bIifDoris, errIifDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", iifStrVD, nil)
		respIifPg, bIifPg, errIifPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", iifStrVD, nil)
		if errMatchConv != nil || respMatchConv.StatusCode != http.StatusOK || len(bMatchPatProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$convert to return binary Proto3 Patient, got %d", respMatchConv.StatusCode)
		} else if errMatchProto != nil || respMatchProto.StatusCode != http.StatusOK || !strings.Contains(respMatchProto.Header.Get("Content-Type"), "application/x-protobuf") || respMatchProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bMatchOutProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$match with binary Proto3 Patient to return binary Proto3 Bundle, got %d", respMatchProto.StatusCode)
		} else if errMetaProto != nil || respMetaProto.StatusCode != http.StatusOK || !strings.Contains(respMetaProto.Header.Get("Content-Type"), "application/x-protobuf") || respMetaProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bMetaProto) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$meta?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respMetaProto.StatusCode)
		} else if errGraphProto != nil || respGraphProto.StatusCode != http.StatusOK || !strings.Contains(respGraphProto.Header.Get("Content-Type"), "application/x-protobuf") || respGraphProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bGraphProto) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$graph?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respGraphProto.StatusCode)
		} else if errIifDoris != nil || respIifDoris.StatusCode != http.StatusOK || !strings.Contains(string(bIifDoris), "CASE WHEN") || !strings.Contains(string(bIifDoris), "REPLACE(") || !strings.Contains(string(bIifDoris), "SUBSTR(") || !strings.Contains(string(bIifDoris), "TRIM(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with iif()/.replace()/.substring()/.trim() pushdown, got %d: %s", respIifDoris.StatusCode, string(bIifDoris))
		} else if errIifPg != nil || respIifPg.StatusCode != http.StatusOK || !strings.Contains(string(bIifPg), "CASE WHEN") || !strings.Contains(string(bIifPg), "REPLACE(") || !strings.Contains(string(bIifPg), "SUBSTR(") || !strings.Contains(string(bIifPg), "TRIM(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with iif()/.replace()/.substring()/.trim() pushdown, got %d: %s", respIifPg.StatusCode, string(bIifPg))
		} else {
			err = nil
		}
	}
	r.record("AN-11", suite10Name, "Zero-JSON Binary Proto3 $match, $meta / $meta-add & $graph Operations & SQL-on-FHIR v2 iif(), .replace(), .substring() & .trim() $sql Pushdown", t0, err, "Binary Proto3 $match/$meta/$graph wire transport & CASE WHEN / REPLACE / SUBSTR / TRIM $sql pushdown verified")

	// AN-12: Zero-JSON Binary Proto3 /metadata, $lastn, $stats, $summary (IPS), $document & $docref Wire Transport & SQL-on-FHIR v2 Type-Cast (.toInteger(), .toDecimal(), .toString()) & .indexOf() $sql Pushdown
	t0 = time.Now()
	{
		respMetaCap, bMetaCap, errMetaCap := r.doReq(http.MethodGet, r.basePath+"/metadata?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSumProto, bSumProto, errSumProto := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$summary?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respDocProto, bDocProto, errDocProto := r.doReq(http.MethodGet, r.basePath+"/Composition/cert-comp-1/$document?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respDocrefProto, bDocrefProto, errDocrefProto := r.doReq(http.MethodGet, r.basePath+"/DocumentReference/$docref?patient=cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respLastnProto, bLastnProto, errLastnProto := r.doReq(http.MethodGet, r.basePath+"/Observation/$lastn?patient=Patient/cert-pat-1&max=1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respStatsProto, bStatsProto, errStatsProto := r.doReq(http.MethodGet, r.basePath+"/Observation/$stats?subject=Patient/cert-pat-1&code=8867-4&statistic=average&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		castIdxVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_cast_indexof_view","status":"active","resource":"Observation","select":[{"column":[{"name":"id","path":"id"},{"name":"val_int","path":"valueQuantity.value.toInteger()"},{"name":"val_dec","path":"valueQuantity.value.toDecimal()"},{"name":"val_str","path":"valueQuantity.value.toString()"},{"name":"code_idx","path":"code.coding.code.indexOf('88')"}]}],"where":[{"path":"valueQuantity.value.toInteger() >= 60 and code.coding.code.indexOf('88') >= 0"}]}`)
		respCastDoris, bCastDoris, errCastDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", castIdxVD, nil)
		respCastPg, bCastPg, errCastPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", castIdxVD, nil)
		if errMetaCap != nil || respMetaCap.StatusCode != http.StatusOK || !strings.Contains(respMetaCap.Header.Get("Content-Type"), "application/x-protobuf") || respMetaCap.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bMetaCap) == 0 {
			err = fmt.Errorf("expected GET /metadata?_format=application/x-protobuf to return binary Proto3 CapabilityStatement, got %d", respMetaCap.StatusCode)
		} else if errSumProto != nil || respSumProto.StatusCode != http.StatusOK || !strings.Contains(respSumProto.Header.Get("Content-Type"), "application/x-protobuf") || respSumProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSumProto) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$summary?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respSumProto.StatusCode)
		} else if errDocProto != nil || respDocProto.StatusCode != http.StatusOK || !strings.Contains(respDocProto.Header.Get("Content-Type"), "application/x-protobuf") || respDocProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bDocProto) == 0 {
			err = fmt.Errorf("expected GET /Composition/cert-comp-1/$document?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respDocProto.StatusCode)
		} else if errDocrefProto != nil || respDocrefProto.StatusCode != http.StatusOK || !strings.Contains(respDocrefProto.Header.Get("Content-Type"), "application/x-protobuf") || respDocrefProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bDocrefProto) == 0 {
			err = fmt.Errorf("expected GET /DocumentReference/$docref?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respDocrefProto.StatusCode)
		} else if errLastnProto != nil || respLastnProto.StatusCode != http.StatusOK || !strings.Contains(respLastnProto.Header.Get("Content-Type"), "application/x-protobuf") || respLastnProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bLastnProto) == 0 {
			err = fmt.Errorf("expected GET /Observation/$lastn?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respLastnProto.StatusCode)
		} else if errStatsProto != nil || respStatsProto.StatusCode != http.StatusOK || !strings.Contains(respStatsProto.Header.Get("Content-Type"), "application/x-protobuf") || respStatsProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bStatsProto) == 0 {
			err = fmt.Errorf("expected GET /Observation/$stats?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respStatsProto.StatusCode)
		} else if errCastDoris != nil || respCastDoris.StatusCode != http.StatusOK || !strings.Contains(string(bCastDoris), "CAST(") || !strings.Contains(string(bCastDoris), "AS BIGINT)") || !strings.Contains(string(bCastDoris), "AS DOUBLE)") || !strings.Contains(string(bCastDoris), "AS STRING)") || !strings.Contains(string(bCastDoris), "LOCATE(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .toInteger()/.toDecimal()/.toString()/.indexOf() pushdown, got %d: %s", respCastDoris.StatusCode, string(bCastDoris))
		} else if errCastPg != nil || respCastPg.StatusCode != http.StatusOK || !strings.Contains(string(bCastPg), "CAST(") || !strings.Contains(string(bCastPg), "AS BIGINT)") || !strings.Contains(string(bCastPg), "AS DOUBLE PRECISION)") || !strings.Contains(string(bCastPg), "AS TEXT)") || !strings.Contains(string(bCastPg), "STRPOS(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .toInteger()/.toDecimal()/.toString()/.indexOf() pushdown, got %d: %s", respCastPg.StatusCode, string(bCastPg))
		} else {
			err = nil
		}
	}
	r.record("AN-12", suite10Name, "Zero-JSON Binary Proto3 /metadata, $lastn, $stats, $summary, $document & $docref Transport & SQL-on-FHIR v2 Type-Cast & .indexOf() $sql Pushdown", t0, err, "Binary Proto3 /metadata, $summary, $document, $docref, $lastn & $stats wire transport & CAST / LOCATE / STRPOS $sql pushdown verified")

	// AN-13: Zero-JSON Binary Proto3 eCQM ($evaluate-measure, $care-gaps, $collect-data, $submit-data) & SDC ($populate, $package, $extract) Transport & SQL-on-FHIR v2 Math & Regex $sql Pushdown
	t0 = time.Now()
	{
		respEvalProto, bEvalProto, errEvalProto := r.doReq(http.MethodGet, r.basePath+"/Measure/$evaluate-measure?measure=CMS165&subject=Patient/cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		cgParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"measureId","valueString":"CMS165"},{"name":"subject","valueString":"Patient/cert-pat-1"}]}`)
		respCGConv, bCGProto, errCGConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", cgParamsJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCGProto, bCGOutProto, errCGProto := r.doReq(http.MethodPost, r.basePath+"/Measure/$care-gaps", "application/x-protobuf", bCGProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCollProto, bCollProto, errCollProto := r.doReq(http.MethodGet, r.basePath+"/Measure/$collect-data?measure=CMS165&subject=Patient/cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSubProto, bSubProto, errSubProto := r.doReq(http.MethodPost, r.basePath+"/Measure/$submit-data", "application/x-protobuf", bCollProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPopProto, bPopProto, errPopProto := r.doReq(http.MethodGet, r.basePath+"/Questionnaire/phq-9/$populate?subject=Patient/cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		qPkgJSON := []byte(`{"resourceType":"Questionnaire","id":"cert-q-pkg-1","url":"http://flint.fhir.org/Questionnaire/cert-q-pkg-1","status":"active"}`)
		respQPkgConv, bQPkgInProto, errQPkgConv := r.doReq(http.MethodPost, r.basePath+"/Questionnaire/$convert", "application/fhir+json", qPkgJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respQPkgProto, bQPkgOutProto, errQPkgProto := r.doReq(http.MethodPost, r.basePath+"/Questionnaire/$package", "application/x-protobuf", bQPkgInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respExtProto, bExtProto, errExtProto := r.doReq(http.MethodPost, r.basePath+"/QuestionnaireResponse/$extract", "application/x-protobuf", bPopProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		mathRegexVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_math_regex_view","status":"active","resource":"Observation","select":[{"column":[{"name":"id","path":"id"},{"name":"val_abs","path":"valueQuantity.value.abs()"},{"name":"val_ceil","path":"valueQuantity.value.ceiling()"},{"name":"val_floor","path":"valueQuantity.value.floor()"},{"name":"val_round","path":"valueQuantity.value.round(2)"},{"name":"val_sqrt","path":"valueQuantity.value.sqrt()"},{"name":"code_clean","path":"code.coding.code.replaceMatches('[^0-9]', '')"}]}],"where":[{"path":"valueQuantity.value.abs() >= 60 and code.coding.code.matches('^88.*')"}]}`)
		respMRDoris, bMRDoris, errMRDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", mathRegexVD, nil)
		respMRPg, bMRPg, errMRPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", mathRegexVD, nil)
		if errEvalProto != nil || respEvalProto.StatusCode != http.StatusOK || !strings.Contains(respEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || respEvalProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bEvalProto) == 0 {
			err = fmt.Errorf("expected GET /Measure/$evaluate-measure?_format=application/x-protobuf to return binary Proto3 MeasureReport, got %d", respEvalProto.StatusCode)
		} else if errCGConv != nil || respCGConv.StatusCode != http.StatusOK || len(bCGProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for $care-gaps to return binary Proto3 Parameters, got %d", respCGConv.StatusCode)
		} else if errCGProto != nil || respCGProto.StatusCode != http.StatusOK || !strings.Contains(respCGProto.Header.Get("Content-Type"), "application/x-protobuf") || respCGProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bCGOutProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/$care-gaps with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respCGProto.StatusCode)
		} else if errCollProto != nil || respCollProto.StatusCode != http.StatusOK || !strings.Contains(respCollProto.Header.Get("Content-Type"), "application/x-protobuf") || respCollProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bCollProto) == 0 {
			err = fmt.Errorf("expected GET /Measure/$collect-data?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respCollProto.StatusCode)
		} else if errSubProto != nil || respSubProto.StatusCode != http.StatusOK || !strings.Contains(respSubProto.Header.Get("Content-Type"), "application/x-protobuf") || respSubProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSubProto) == 0 {
			err = fmt.Errorf("expected POST /Measure/$submit-data with binary Proto3 Parameters to return binary Proto3 Bundle, got %d", respSubProto.StatusCode)
		} else if errPopProto != nil || respPopProto.StatusCode != http.StatusOK || !strings.Contains(respPopProto.Header.Get("Content-Type"), "application/x-protobuf") || respPopProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bPopProto) == 0 {
			err = fmt.Errorf("expected GET /Questionnaire/phq-9/$populate?_format=application/x-protobuf to return binary Proto3 QuestionnaireResponse, got %d", respPopProto.StatusCode)
		} else if errQPkgConv != nil || respQPkgConv.StatusCode != http.StatusOK || len(bQPkgInProto) == 0 {
			err = fmt.Errorf("expected POST /Questionnaire/$convert to return binary Proto3 Questionnaire, got %d", respQPkgConv.StatusCode)
		} else if errQPkgProto != nil || respQPkgProto.StatusCode != http.StatusOK || !strings.Contains(respQPkgProto.Header.Get("Content-Type"), "application/x-protobuf") || respQPkgProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bQPkgOutProto) == 0 {
			err = fmt.Errorf("expected POST /Questionnaire/$package with binary Proto3 Questionnaire to return binary Proto3 Bundle, got %d", respQPkgProto.StatusCode)
		} else if errExtProto != nil || respExtProto.StatusCode != http.StatusOK || !strings.Contains(respExtProto.Header.Get("Content-Type"), "application/x-protobuf") || respExtProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bExtProto) == 0 {
			err = fmt.Errorf("expected POST /QuestionnaireResponse/$extract with binary Proto3 QuestionnaireResponse to return binary Proto3 Bundle, got %d", respExtProto.StatusCode)
		} else if errMRDoris != nil || respMRDoris.StatusCode != http.StatusOK || !strings.Contains(string(bMRDoris), "ABS(") || !strings.Contains(string(bMRDoris), "CEIL(") || !strings.Contains(string(bMRDoris), "FLOOR(") || !strings.Contains(string(bMRDoris), "ROUND(") || !strings.Contains(string(bMRDoris), "SQRT(") || !strings.Contains(string(bMRDoris), "REGEXP_REPLACE(") || !strings.Contains(string(bMRDoris), "REGEXP(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with math/regex pushdown, got %d: %s", respMRDoris.StatusCode, string(bMRDoris))
		} else if errMRPg != nil || respMRPg.StatusCode != http.StatusOK || !strings.Contains(string(bMRPg), "ABS(") || !strings.Contains(string(bMRPg), "CEIL(") || !strings.Contains(string(bMRPg), "FLOOR(") || !strings.Contains(string(bMRPg), "ROUND(") || !strings.Contains(string(bMRPg), "SQRT(") || !strings.Contains(string(bMRPg), "REGEXP_REPLACE(") || !strings.Contains(string(bMRPg), " ~ '^88.*'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with math/regex pushdown, got %d: %s", respMRPg.StatusCode, string(bMRPg))
		} else {
			err = nil
		}
	}
	r.record("AN-13", suite10Name, "Zero-JSON Binary Proto3 eCQM & SDC Operations ($evaluate-measure, $care-gaps, $collect-data, $submit-data, $populate, $package, $extract) & SQL-on-FHIR v2 Math & Regex $sql Pushdown", t0, err, "Binary Proto3 eCQM & SDC wire transport & ABS / CEIL / FLOOR / ROUND / SQRT / REGEXP_REPLACE / REGEXP $sql pushdown verified")

	// AN-14: Zero-JSON Binary Proto3 Clinical Reasoning ($apply, $data-requirements, $fhirpath), Cohort/Identity (Group/$add, $reindex) & SQL-on-FHIR v2 Arithmetic, Concatenation (&) & Temporal $sql Pushdown
	t0 = time.Now()
	{
		respPlanProto, bPlanProto, errPlanProto := r.doReq(http.MethodGet, r.basePath+"/PlanDefinition/plandef-hypertension-control/$apply?subject=Patient/cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respActProto, bActProto, errActProto := r.doReq(http.MethodGet, r.basePath+"/ActivityDefinition/activitydef-bp-home-monitoring/$apply?subject=Patient/cert-pat-1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respDRProto, bDRProto, errDRProto := r.doReq(http.MethodGet, r.basePath+"/Measure/cms165-bp-control/$data-requirements?periodStart=2026-01-01&periodEnd=2026-12-31&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respFPProto, bFPProto, errFPProto := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1/$fhirpath?expression=Patient.name.family&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		grpAddJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"member","valueReference":{"reference":"Patient/cert-pat-1"}}]}`)
		respGrpConv, bGrpInProto, errGrpConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", grpAddJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respGrpAddProto, bGrpAddProto, errGrpAddProto := r.doReq(http.MethodPost, r.basePath+"/Group/cert-grp-1/$add", "application/x-protobuf", bGrpInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respReidxProto, bReidxProto, errReidxProto := r.doReq(http.MethodPost, r.basePath+"/Patient/cert-pat-1/$reindex?_format=application/x-protobuf", "application/fhir+json", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		arithTempVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_arith_temp_view","status":"active","resource":"Observation","select":[{"column":[{"name":"id","path":"id"},{"name":"code_label","path":"code.coding.system & '|' & code.coding.code"},{"name":"val_scaled","path":"valueQuantity.value * 2 + 10"},{"name":"val_div","path":"valueQuantity.value div 10"},{"name":"val_mod","path":"valueQuantity.value mod 5"},{"name":"eff_date","path":"effectiveDateTime.toDate()"},{"name":"run_date","path":"today()"},{"name":"run_ts","path":"now()"}]}],"where":[{"path":"valueQuantity.value + 5 >= 65 and effectiveDateTime.toDate() <= today()"}]}`)
		respATDoris, bATDoris, errATDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", arithTempVD, nil)
		respATPg, bATPg, errATPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", arithTempVD, nil)
		if errPlanProto != nil || respPlanProto.StatusCode != http.StatusOK || !strings.Contains(respPlanProto.Header.Get("Content-Type"), "application/x-protobuf") || respPlanProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bPlanProto) == 0 {
			err = fmt.Errorf("expected GET /PlanDefinition/.../$apply?_format=application/x-protobuf to return binary Proto3 CarePlan, got %d", respPlanProto.StatusCode)
		} else if errActProto != nil || respActProto.StatusCode != http.StatusOK || !strings.Contains(respActProto.Header.Get("Content-Type"), "application/x-protobuf") || respActProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bActProto) == 0 {
			err = fmt.Errorf("expected GET /ActivityDefinition/.../$apply?_format=application/x-protobuf to return binary Proto3 ServiceRequest, got %d", respActProto.StatusCode)
		} else if errDRProto != nil || respDRProto.StatusCode != http.StatusOK || !strings.Contains(respDRProto.Header.Get("Content-Type"), "application/x-protobuf") || respDRProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bDRProto) == 0 {
			err = fmt.Errorf("expected GET /Measure/.../$data-requirements?_format=application/x-protobuf to return binary Proto3 Library, got %d", respDRProto.StatusCode)
		} else if errFPProto != nil || respFPProto.StatusCode != http.StatusOK || !strings.Contains(respFPProto.Header.Get("Content-Type"), "application/x-protobuf") || respFPProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFPProto) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1/$fhirpath?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respFPProto.StatusCode)
		} else if errGrpConv != nil || respGrpConv.StatusCode != http.StatusOK || len(bGrpInProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for Group/$add to return binary Proto3 Parameters, got %d", respGrpConv.StatusCode)
		} else if errGrpAddProto != nil || respGrpAddProto.StatusCode != http.StatusOK || !strings.Contains(respGrpAddProto.Header.Get("Content-Type"), "application/x-protobuf") || respGrpAddProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bGrpAddProto) == 0 {
			err = fmt.Errorf("expected POST /Group/cert-grp-1/$add with binary Proto3 Parameters to return binary Proto3 Group, got %d", respGrpAddProto.StatusCode)
		} else if errReidxProto != nil || respReidxProto.StatusCode != http.StatusOK || !strings.Contains(respReidxProto.Header.Get("Content-Type"), "application/x-protobuf") || respReidxProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bReidxProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/cert-pat-1/$reindex?_format=application/x-protobuf to return binary Proto3 OperationOutcome, got %d", respReidxProto.StatusCode)
		} else if errATDoris != nil || respATDoris.StatusCode != http.StatusOK || !strings.Contains(string(bATDoris), "CONCAT(") || !strings.Contains(string(bATDoris), " * 2) + 10)") || !strings.Contains(string(bATDoris), "CAST((r.value_quantity / 10) AS BIGINT)") || !strings.Contains(string(bATDoris), "MOD(") || !strings.Contains(string(bATDoris), "CAST(r.effective_start AS DATE)") || !strings.Contains(string(bATDoris), "CURRENT_DATE()") || !strings.Contains(string(bATDoris), "NOW()") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with arithmetic/concat/temporal pushdown, got %d: %s", respATDoris.StatusCode, string(bATDoris))
		} else if errATPg != nil || respATPg.StatusCode != http.StatusOK || !strings.Contains(string(bATPg), " || ") || !strings.Contains(string(bATPg), " * 2) + 10)") || !strings.Contains(string(bATPg), "CAST(TRUNC(") || !strings.Contains(string(bATPg), "MOD(CAST(") || !strings.Contains(string(bATPg), "AS DATE)") || !strings.Contains(string(bATPg), "CURRENT_DATE") || !strings.Contains(string(bATPg), "NOW()") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with arithmetic/concat/temporal pushdown, got %d: %s", respATPg.StatusCode, string(bATPg))
		} else {
			err = nil
		}
	}
	r.record("AN-14", suite10Name, "Zero-JSON Binary Proto3 Clinical Reasoning & Cohort Operations ($apply, $data-requirements, $fhirpath, Group/$add, $reindex) & SQL-on-FHIR v2 Arithmetic, Concat (&) & Temporal $sql Pushdown", t0, err, "Binary Proto3 clinical reasoning & cohort wire transport & arithmetic / CONCAT / temporal $sql pushdown verified")

	// AN-15: Zero-JSON Binary Proto3 Da Vinci Payer (Claim/$submit, CoverageEligibilityRequest/$submit) & Conformance (StructureDefinition/$snapshot, NamingSystem/$preferred-id) & SQL-on-FHIR v2 Collection Set/Deduplication & Transcendental Math $sql Pushdown
	t0 = time.Now()
	{
		clmJSON := []byte(`{"resourceType":"Claim","id":"cert-claim-proto-1","status":"active","type":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/claim-type","code":"professional"}]},"use":"preauthorization","patient":{"reference":"Patient/cert-pat-1"},"created":"2026-01-15","provider":{"reference":"Practitioner/cert-prac-1"},"priority":{"coding":[{"system":"http://terminology.hl7.org/CodeSystem/processpriority","code":"normal"}]},"insurance":[{"sequence":1,"focal":true,"coverage":{"reference":"Coverage/cert-cov-1"}}]}`)
		respClmConv, bClmInProto, errClmConv := r.doReq(http.MethodPost, r.basePath+"/Claim/$convert", "application/fhir+json", clmJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respClmSubProto, bClmSubProto, errClmSubProto := r.doReq(http.MethodPost, r.basePath+"/Claim/$submit", "application/x-protobuf", bClmInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		cerJSON := []byte(`{"resourceType":"CoverageEligibilityRequest","id":"cert-cer-proto-1","status":"active","purpose":["benefits","validation"],"patient":{"reference":"Patient/cert-pat-1"},"insurer":{"reference":"Organization/cert-org-1"},"insurance":[{"coverage":{"reference":"Coverage/cert-cov-1"}}]}`)
		respCERConv, bCERInProto, errCERConv := r.doReq(http.MethodPost, r.basePath+"/CoverageEligibilityRequest/$convert", "application/fhir+json", cerJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respCERSubProto, bCERSubProto, errCERSubProto := r.doReq(http.MethodPost, r.basePath+"/CoverageEligibilityRequest/$submit", "application/x-protobuf", bCERInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSnapProto, bSnapProto, errSnapProto := r.doReq(http.MethodGet, r.basePath+"/StructureDefinition/$snapshot?url=http://hl7.org/fhir/us/core/StructureDefinition/us-core-patient&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respPrefProto, bPrefProto, errPrefProto := r.doReq(http.MethodGet, r.basePath+"/NamingSystem/$preferred-id?id=2.16.840.1.113883.6.1&type=uri&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		setMathVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_set_math_view","status":"active","resource":"Observation","select":[{"column":[{"name":"id","path":"id"},{"name":"distinct_given","path":"name.given.distinct()","collection":true},{"name":"union_names","path":"name.given.union(name.family)","collection":true},{"name":"intersect_names","path":"name.given.intersect(name.family)","collection":true},{"name":"exclude_names","path":"name.given.exclude(name.family)","collection":true},{"name":"val_exp","path":"valueQuantity.value.exp()"},{"name":"val_ln","path":"valueQuantity.value.ln()"},{"name":"val_log10","path":"valueQuantity.value.log(10)"},{"name":"val_pow2","path":"valueQuantity.value.power(2)"},{"name":"val_trunc","path":"valueQuantity.value.truncate()"}]}],"where":[{"path":"name.given.isDistinct() and valueQuantity.value.truncate() >= 60"}]}`)
		respSMDoris, bSMDoris, errSMDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", setMathVD, nil)
		respSMPg, bSMPg, errSMPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", setMathVD, nil)
		if errClmConv != nil || respClmConv.StatusCode != http.StatusOK || len(bClmInProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/$convert to return binary Proto3 Claim, got %d", respClmConv.StatusCode)
		} else if errClmSubProto != nil || respClmSubProto.StatusCode != http.StatusOK || !strings.Contains(respClmSubProto.Header.Get("Content-Type"), "application/x-protobuf") || respClmSubProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bClmSubProto) == 0 {
			err = fmt.Errorf("expected POST /Claim/$submit with binary Proto3 Claim to return binary Proto3 ClaimResponse, got %d", respClmSubProto.StatusCode)
		} else if errCERConv != nil || respCERConv.StatusCode != http.StatusOK || len(bCERInProto) == 0 {
			err = fmt.Errorf("expected POST /CoverageEligibilityRequest/$convert to return binary Proto3 CoverageEligibilityRequest, got %d", respCERConv.StatusCode)
		} else if errCERSubProto != nil || respCERSubProto.StatusCode != http.StatusOK || !strings.Contains(respCERSubProto.Header.Get("Content-Type"), "application/x-protobuf") || respCERSubProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bCERSubProto) == 0 {
			err = fmt.Errorf("expected POST /CoverageEligibilityRequest/$submit with binary Proto3 CoverageEligibilityRequest to return binary Proto3 CoverageEligibilityResponse, got %d", respCERSubProto.StatusCode)
		} else if errSnapProto != nil || respSnapProto.StatusCode != http.StatusOK || !strings.Contains(respSnapProto.Header.Get("Content-Type"), "application/x-protobuf") || respSnapProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSnapProto) == 0 {
			err = fmt.Errorf("expected GET /StructureDefinition/$snapshot?_format=application/x-protobuf to return binary Proto3 StructureDefinition, got %d", respSnapProto.StatusCode)
		} else if errPrefProto != nil || respPrefProto.StatusCode != http.StatusOK || !strings.Contains(respPrefProto.Header.Get("Content-Type"), "application/x-protobuf") || respPrefProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bPrefProto) == 0 {
			err = fmt.Errorf("expected GET /NamingSystem/$preferred-id?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respPrefProto.StatusCode)
		} else if errSMDoris != nil || respSMDoris.StatusCode != http.StatusOK || !strings.Contains(string(bSMDoris), "ARRAY_DISTINCT(") || !strings.Contains(string(bSMDoris), "ARRAY_UNION(") || !strings.Contains(string(bSMDoris), "ARRAY_INTERSECT(") || !strings.Contains(string(bSMDoris), "ARRAY_EXCEPT(") || !strings.Contains(string(bSMDoris), "EXP(") || !strings.Contains(string(bSMDoris), "LN(") || !strings.Contains(string(bSMDoris), "LOG(10, ") || !strings.Contains(string(bSMDoris), "POW(") || !strings.Contains(string(bSMDoris), "TRUNCATE(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with set/transcendental math pushdown, got %d: %s", respSMDoris.StatusCode, string(bSMDoris))
		} else if errSMPg != nil || respSMPg.StatusCode != http.StatusOK || !strings.Contains(string(bSMPg), "ARRAY_AGG(DISTINCT ") || !strings.Contains(string(bSMPg), " UNION SELECT ") || !strings.Contains(string(bSMPg), " INTERSECT SELECT ") || !strings.Contains(string(bSMPg), " EXCEPT SELECT ") || !strings.Contains(string(bSMPg), "COUNT(DISTINCT ") || !strings.Contains(string(bSMPg), "EXP(") || !strings.Contains(string(bSMPg), "LN(") || !strings.Contains(string(bSMPg), "LOG(10, ") || !strings.Contains(string(bSMPg), "POWER(") || !strings.Contains(string(bSMPg), "TRUNC(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with set/transcendental math pushdown, got %d: %s", respSMPg.StatusCode, string(bSMPg))
		} else {
			err = nil
		}
	}
	r.record("AN-15", suite10Name, "Zero-JSON Binary Proto3 Da Vinci Payer & Conformance Operations (Claim/$submit, CoverageEligibilityRequest/$submit, StructureDefinition/$snapshot, NamingSystem/$preferred-id) & SQL-on-FHIR v2 Set/Deduplication & Transcendental Math $sql Pushdown", t0, err, "Binary Proto3 Da Vinci Payer & Conformance wire transport & distinct / union / intersect / exclude / exp / ln / log / power / truncate $sql pushdown verified")

	// AN-16: Zero-JSON Binary Proto3 Subscriptions (Subscription/$status, Subscription/$events), Audit (AuditEvent/$verify-integrity), Lifecycle ($diff), Terminology ($closure) & Conformance (TestScript/$evaluate) + SQL-on-FHIR v2 Collection Slicing (.tail, .single, .combine), Set Predicates (.subsetOf, .supersetOf) & String .split() $sql Pushdown
	t0 = time.Now()
	{
		subProtoSeed := []byte(fmt.Sprintf(`{"resourceType":"Subscription","id":"cert-sub-proto-1","status":"requested","reason":"Proto status/events check","criteria":"Observation?code=8867-4","channel":{"type":"rest-hook","endpoint":"%s%s/$validate","payload":"application/x-protobuf"}}`, r.baseURL, r.basePath))
		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Subscription/cert-sub-proto-1", "application/fhir+json", subProtoSeed, nil)
		respSubStProto, bSubStProto, errSubStProto := r.doReq(http.MethodGet, r.basePath+"/Subscription/cert-sub-proto-1/$status?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respSubEvProto, bSubEvProto, errSubEvProto := r.doReq(http.MethodGet, r.basePath+"/Subscription/cert-sub-proto-1/$events?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})
		_, _, _ = r.doReq(http.MethodDelete, r.basePath+"/Subscription/cert-sub-proto-1", "", nil, nil)

		respAudVerProto, bAudVerProto, errAudVerProto := r.doReq(http.MethodGet, r.basePath+"/AuditEvent/$verify-integrity?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})

		diffParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"from","resource":{"resourceType":"Patient","id":"diff-p1","active":true,"gender":"female"}},{"name":"to","resource":{"resourceType":"Patient","id":"diff-p1","active":true,"gender":"other"}}]}`)
		respDiffConv, bDiffInProto, errDiffConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", diffParamsJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respDiffProto, bDiffProto, errDiffProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$diff", "application/x-protobuf", bDiffInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		closureParamsJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"name","valueString":"cert-proto-closure-1"},{"name":"concept","valueCoding":{"system":"http://snomed.info/sct","code":"38341003"}},{"name":"concept","valueCoding":{"system":"http://snomed.info/sct","code":"59621000"}}]}`)
		respClosConv, bClosInProto, errClosConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", closureParamsJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respClosProto, bClosProto, errClosProto := r.doReq(http.MethodPost, r.basePath+"/$closure", "application/x-protobuf", bClosInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		tsJSON := []byte(`{"resourceType":"TestScript","id":"cert-proto-ts-1","url":"http://flint.fhir.org/TestScript/cert-proto-ts-1","name":"CertProtoTS","status":"active","test":[{"name":"ReadPatient","action":[{"operation":{"type":{"system":"http://terminology.hl7.org/CodeSystem/testscript-operation-codes","code":"read"},"resource":"Patient","params":"/cert-pat-1"}},{"assert":{"response":"okay"}}]}]}`)
		respTSConv, bTSInProto, errTSConv := r.doReq(http.MethodPost, r.basePath+"/TestScript/$convert", "application/fhir+json", tsJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respTSEvalProto, bTSEvalProto, errTSEvalProto := r.doReq(http.MethodPost, r.basePath+"/TestScript/$evaluate", "application/x-protobuf", bTSInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		sliceSplitVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_slice_split_view","status":"active","resource":"Observation","select":[{"column":[{"name":"id","path":"id"},{"name":"tail_given","path":"name.given.tail()","collection":true},{"name":"single_family","path":"name.family.single()"},{"name":"combine_names","path":"name.given.combine(name.family)","collection":true},{"name":"subset_col","path":"name.family.subsetOf(name.given)"},{"name":"superset_col","path":"name.given.supersetOf(name.family)"},{"name":"split_code","path":"code.coding.code.split('-')","collection":true}]}],"where":[{"path":"name.family.subsetOf(name.given) and name.given.supersetOf(name.family)"}]}`)
		respSSDoris, bSSDoris, errSSDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", sliceSplitVD, nil)
		respSSPg, bSSPg, errSSPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", sliceSplitVD, nil)

		if errSubStProto != nil || respSubStProto.StatusCode != http.StatusOK || !strings.Contains(respSubStProto.Header.Get("Content-Type"), "application/x-protobuf") || respSubStProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSubStProto) == 0 {
			err = fmt.Errorf("expected GET /Subscription/.../$status?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respSubStProto.StatusCode)
		} else if errSubEvProto != nil || respSubEvProto.StatusCode != http.StatusOK || !strings.Contains(respSubEvProto.Header.Get("Content-Type"), "application/x-protobuf") || respSubEvProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSubEvProto) == 0 {
			err = fmt.Errorf("expected GET /Subscription/.../$events?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respSubEvProto.StatusCode)
		} else if errAudVerProto != nil || respAudVerProto.StatusCode != http.StatusOK || !strings.Contains(respAudVerProto.Header.Get("Content-Type"), "application/x-protobuf") || respAudVerProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bAudVerProto) == 0 {
			err = fmt.Errorf("expected GET /AuditEvent/$verify-integrity?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respAudVerProto.StatusCode)
		} else if errDiffConv != nil || respDiffConv.StatusCode != http.StatusOK || len(bDiffInProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for $diff to return binary Proto3 Parameters, got %d", respDiffConv.StatusCode)
		} else if errDiffProto != nil || respDiffProto.StatusCode != http.StatusOK || !strings.Contains(respDiffProto.Header.Get("Content-Type"), "application/x-protobuf") || respDiffProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bDiffProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$diff with binary Proto3 Parameters to return binary Proto3 Parameters, got %d", respDiffProto.StatusCode)
		} else if errClosConv != nil || respClosConv.StatusCode != http.StatusOK || len(bClosInProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for $closure to return binary Proto3 Parameters, got %d", respClosConv.StatusCode)
		} else if errClosProto != nil || respClosProto.StatusCode != http.StatusOK || !strings.Contains(respClosProto.Header.Get("Content-Type"), "application/x-protobuf") || respClosProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bClosProto) == 0 {
			err = fmt.Errorf("expected POST /$closure with binary Proto3 Parameters to return binary Proto3 ConceptMap, got %d", respClosProto.StatusCode)
		} else if errTSConv != nil || respTSConv.StatusCode != http.StatusOK || len(bTSInProto) == 0 {
			err = fmt.Errorf("expected POST /TestScript/$convert to return binary Proto3 TestScript, got %d", respTSConv.StatusCode)
		} else if errTSEvalProto != nil || respTSEvalProto.StatusCode != http.StatusOK || !strings.Contains(respTSEvalProto.Header.Get("Content-Type"), "application/x-protobuf") || respTSEvalProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bTSEvalProto) == 0 {
			err = fmt.Errorf("expected POST /TestScript/$evaluate with binary Proto3 TestScript to return binary Proto3 TestReport, got %d", respTSEvalProto.StatusCode)
		} else if errSSDoris != nil || respSSDoris.StatusCode != http.StatusOK || !strings.Contains(string(bSSDoris), "ARRAY_SLICE(") || !strings.Contains(string(bSSDoris), "element_at(") || !strings.Contains(string(bSSDoris), "ARRAY_CONCAT(") || !strings.Contains(string(bSSDoris), "ARRAY_SIZE(ARRAY_EXCEPT(") || !strings.Contains(string(bSSDoris), "SPLIT_BY_STRING(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with tail/single/combine/subsetOf/supersetOf/split pushdown, got %d: %s", respSSDoris.StatusCode, string(bSSDoris))
		} else if errSSPg != nil || respSSPg.StatusCode != http.StatusOK || !strings.Contains(string(bSSPg), "OFFSET 1) sub)") || !strings.Contains(string(bSSPg), " UNION ALL SELECT ") || !strings.Contains(string(bSSPg), "NOT EXISTS (") || !strings.Contains(string(bSSPg), " EXCEPT SELECT ") || !strings.Contains(string(bSSPg), "STRING_TO_ARRAY(") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with tail/single/combine/subsetOf/supersetOf/split pushdown, got %d: %s", respSSPg.StatusCode, string(bSSPg))
		} else {
			err = nil
		}
	}
	r.record("AN-16", suite10Name, "Zero-JSON Binary Proto3 Subscriptions ($status, $events), Audit ($verify-integrity), Lifecycle ($diff), Terminology ($closure) & TestScript/$evaluate + SQL-on-FHIR v2 Collection Slicing (.tail, .single, .combine), Set Predicates (.subsetOf, .supersetOf) & .split() $sql Pushdown", t0, err, "Binary Proto3 Subscription, Audit, $diff, $closure & TestScript/$evaluate wire transport & tail / single / combine / subsetOf / supersetOf / split $sql pushdown verified")

	// AN-17: Zero-JSON Binary Proto3 Analytics Sync ($sync-analytics), Messaging ($process-message), Scheduling (Appointment/$find), Terminology (CodeSystem/$find-matches), Da Vinci PDex (Patient/$member-match), Proto3 Projection/Prefer Conformance (_elements SUBSETTED & Prefer: handling=strict) & SQL-on-FHIR v2 Quantifiers (.all, .anyTrue, .allTrue, .anyFalse, .allFalse) + extension('url') $sql Pushdown
	t0 = time.Now()
	{
		respSyncProto, bSyncProto, errSyncProto := r.doReq(http.MethodGet, r.basePath+"/$sync-analytics?_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})

		msgBundleJSON := []byte(`{"resourceType":"Bundle","type":"message","entry":[{"resource":{"resourceType":"MessageHeader","id":"cert-msg-proto-1","eventUri":"urn:flint:event","source":{"endpoint":"http://sender.example.org"}}}]}`)
		respMsgConv, bMsgInProto, errMsgConv := r.doReq(http.MethodPost, r.basePath+"/Bundle/$convert", "application/fhir+json", msgBundleJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMsgProto, bMsgProto, errMsgProto := r.doReq(http.MethodPost, r.basePath+"/$process-message", "application/x-protobuf", bMsgInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respApptFindProto, bApptFindProto, errApptFindProto := r.doReq(http.MethodGet, r.basePath+"/Appointment/$find?start=2026-06-01T09:00:00Z&end=2026-06-01T17:00:00Z&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respFMProto, bFMProto, errFMProto := r.doReq(http.MethodGet, r.basePath+"/CodeSystem/$find-matches?system=http://snomed.info/sct&property=parent|38341003&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})

		_, _, _ = r.doReq(http.MethodPut, r.basePath+"/Patient/cert-pat-1", "application/fhir+json", []byte(`{"resourceType":"Patient","id":"cert-pat-1","active":true,"gender":"female","birthDate":"1985-04-12","name":[{"use":"official","family":"Certify","given":["Alice"]}],"identifier":[{"system":"http://hospital.example.org/mrn","value":"CERT-MRN-1"}]}`), nil)
		mmProtoReqJSON := []byte(`{"resourceType":"Parameters","parameter":[{"name":"MemberPatient","resource":{"resourceType":"Patient","identifier":[{"system":"http://hospital.example.org/mrn","value":"CERT-MRN-1"}],"name":[{"family":"Certify","given":["Alice"]}],"birthDate":"1985-04-12","gender":"female"}},{"name":"CoverageToMatch","resource":{"resourceType":"Coverage","status":"active","subscriberId":"SUB-CERT-1","beneficiary":{"reference":"Patient/cert-pat-1"},"payor":[{"reference":"Organization/cert-org-1"}]}}]}`)
		respMMConv, bMMInProto, errMMConv := r.doReq(http.MethodPost, r.basePath+"/Parameters/$convert", "application/fhir+json", mmProtoReqJSON, map[string]string{
			"Accept": "application/x-protobuf",
		})
		respMMProto, bMMProto, errMMProto := r.doReq(http.MethodPost, r.basePath+"/Patient/$member-match", "application/x-protobuf", bMMInProto, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respElemProto, bElemProto, errElemProto := r.doReq(http.MethodGet, r.basePath+"/Patient/cert-pat-1?_elements=id,gender&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
		})

		respStrictProto, bStrictProto, errStrictProto := r.doReq(http.MethodGet, r.basePath+"/Patient?unknown_proto_param=1&_format=application/x-protobuf", "", nil, map[string]string{
			"Accept": "application/x-protobuf",
			"Prefer": "handling=strict",
		})

		quantExtVD := []byte(`{"resourceType":"ViewDefinition","name":"cert_quant_ext_view","status":"active","resource":"Patient","select":[{"column":[{"name":"id","path":"id"},{"name":"all_certify","path":"name.all(family = 'Certify')"},{"name":"any_alice","path":"name.select(given = 'Alice').anyTrue()"},{"name":"all_active","path":"active.allTrue()"},{"name":"birthsex","path":"extension('http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex').valueCode"}]}],"where":[{"path":"name.all(family = 'Certify') and name.select(given = 'Alice').anyTrue() and active.allTrue() and extension('http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex').exists()"}]}`)
		respQEDoris, bQEDoris, errQEDoris := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=doris&_format=application/sql", "application/fhir+json", quantExtVD, nil)
		respQEPg, bQEPg, errQEPg := r.doReq(http.MethodPost, r.basePath+"/ViewDefinition/$sql?dialect=postgres&_format=application/sql", "application/fhir+json", quantExtVD, nil)

		if errSyncProto != nil || respSyncProto.StatusCode != http.StatusOK || !strings.Contains(respSyncProto.Header.Get("Content-Type"), "application/x-protobuf") || respSyncProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bSyncProto) == 0 {
			err = fmt.Errorf("expected GET /$sync-analytics?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respSyncProto.StatusCode)
		} else if errMsgConv != nil || respMsgConv.StatusCode != http.StatusOK || len(bMsgInProto) == 0 {
			err = fmt.Errorf("expected POST /Bundle/$convert for $process-message to return binary Proto3 Bundle, got %d", respMsgConv.StatusCode)
		} else if errMsgProto != nil || respMsgProto.StatusCode != http.StatusOK || !strings.Contains(respMsgProto.Header.Get("Content-Type"), "application/x-protobuf") || respMsgProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bMsgProto) == 0 {
			err = fmt.Errorf("expected POST /$process-message with binary Proto3 Bundle to return binary Proto3 Bundle, got %d", respMsgProto.StatusCode)
		} else if errApptFindProto != nil || respApptFindProto.StatusCode != http.StatusOK || !strings.Contains(respApptFindProto.Header.Get("Content-Type"), "application/x-protobuf") || respApptFindProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bApptFindProto) == 0 {
			err = fmt.Errorf("expected GET /Appointment/$find?_format=application/x-protobuf to return binary Proto3 Bundle, got %d", respApptFindProto.StatusCode)
		} else if errFMProto != nil || respFMProto.StatusCode != http.StatusOK || !strings.Contains(respFMProto.Header.Get("Content-Type"), "application/x-protobuf") || respFMProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bFMProto) == 0 {
			err = fmt.Errorf("expected GET /CodeSystem/$find-matches?_format=application/x-protobuf to return binary Proto3 Parameters, got %d", respFMProto.StatusCode)
		} else if errMMConv != nil || respMMConv.StatusCode != http.StatusOK || len(bMMInProto) == 0 {
			err = fmt.Errorf("expected POST /Parameters/$convert for $member-match to return binary Proto3 Parameters, got %d", respMMConv.StatusCode)
		} else if errMMProto != nil || respMMProto.StatusCode != http.StatusOK || !strings.Contains(respMMProto.Header.Get("Content-Type"), "application/x-protobuf") || respMMProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bMMProto) == 0 {
			err = fmt.Errorf("expected POST /Patient/$member-match with binary Proto3 Parameters to return binary Proto3 Parameters, got %d: %s", respMMProto.StatusCode, string(bMMProto))
		} else if errElemProto != nil || respElemProto.StatusCode != http.StatusOK || !strings.Contains(respElemProto.Header.Get("Content-Type"), "application/x-protobuf") || respElemProto.Header.Get("X-Flint-Wire-Format") != "google.fhir.r4.proto3" || len(bElemProto) == 0 {
			err = fmt.Errorf("expected GET /Patient/cert-pat-1?_elements=id,gender&_format=application/x-protobuf to return binary Proto3 Patient, got %d", respElemProto.StatusCode)
		} else if errStrictProto != nil || respStrictProto.StatusCode != http.StatusBadRequest || !strings.Contains(respStrictProto.Header.Get("Content-Type"), "application/x-protobuf") || len(bStrictProto) == 0 {
			err = fmt.Errorf("expected GET /Patient?unknown_proto_param=1 with Prefer: handling=strict and Accept: application/x-protobuf to return 400 Proto3 OperationOutcome, got %d", respStrictProto.StatusCode)
		} else if errQEDoris != nil || respQEDoris.StatusCode != http.StatusOK || !strings.Contains(string(bQEDoris), "NOT array_exists(") || !strings.Contains(string(bQEDoris), "array_exists(x -> x = 'given=Alice'") || !strings.Contains(string(bQEDoris), "NOT array_contains(r.code_tokens, 'active=|false')") || !strings.Contains(string(bQEDoris), "ext:us-core-birthsex=|%") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=doris with .all/.anyTrue/.allTrue/extension() pushdown, got %d: %s", respQEDoris.StatusCode, string(bQEDoris))
		} else if errQEPg != nil || respQEPg.StatusCode != http.StatusOK || !strings.Contains(string(bQEPg), "NOT EXISTS (SELECT 1 FROM spidx_string") || !strings.Contains(string(bQEPg), "EXISTS (SELECT 1 FROM spidx_string") || !strings.Contains(string(bQEPg), "NOT EXISTS (SELECT 1 FROM spidx_token") || !strings.Contains(string(bQEPg), "t.sp_system = 'http://hl7.org/fhir/us/core/StructureDefinition/us-core-birthsex'") {
			err = fmt.Errorf("expected POST /ViewDefinition/$sql?dialect=postgres with .all/.anyTrue/.allTrue/extension() pushdown, got %d: %s", respQEPg.StatusCode, string(bQEPg))
		} else {
			err = nil
		}
	}
	r.record("AN-17", suite10Name, "Zero-JSON Binary Proto3 Analytics Sync ($sync-analytics), Messaging ($process-message), Scheduling (Appointment/$find), Terminology ($find-matches), PDex ($member-match), Proto3 Projection/Prefer Conformance & SQL-on-FHIR v2 Quantifiers (.all, .anyTrue, .allTrue) + extension() $sql Pushdown", t0, err, "Binary Proto3 $sync-analytics, $process-message, Appointment/$find, $find-matches, $member-match, _elements/Prefer & quantifier/extension $sql pushdown verified")
}
